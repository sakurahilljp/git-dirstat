package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestNewRiskProvider_ValidationErrors(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	commit := h
	_ = commit
	nonRepoDir := t.TempDir()

	repoCtx := testRepoContext(dir)
	nonRepoCtx := &RepositoryContext{RepoRoot: nonRepoDir, GitDir: nonRepoDir, HasWorkTree: true}

	tests := []struct {
		name     string
		resolved *ResolvedCommits
		repoCtx  *RepositoryContext
		wantSub  string
	}{
		{
			name:     "nil resolved",
			resolved: nil,
			repoCtx:  repoCtx,
			wantSub:  "resolved commits must not be nil",
		},
		{
			name:     "nil repoCtx",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: commit},
			repoCtx:  nil,
			wantSub:  "repository context with git directory is required for risk analysis",
		},
		{
			name:     "whitespace gitDir",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: commit},
			repoCtx:  &RepositoryContext{RepoRoot: dir, GitDir: "   \t ", HasWorkTree: true},
			wantSub:  "repository context with git directory is required for risk analysis",
		},
		{
			name:     "working tree nil HeadCommit",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: ""},
			repoCtx:  repoCtx,
			wantSub:  "HEAD commit is required for working tree risk analysis",
		},
		{
			name:     "commit diff nil FromCommit",
			resolved: &ResolvedCommits{IsWorkingTree: false, FromHash: "", ToHash: commit},
			repoCtx:  repoCtx,
			wantSub:  "base commit is required for commit range risk analysis",
		},
		{
			name:     "commit diff nil ToCommit",
			resolved: &ResolvedCommits{IsWorkingTree: false, FromHash: commit, ToHash: ""},
			repoCtx:  repoCtx,
			wantSub:  "target commit is required for commit range risk analysis",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewRiskProvider(tc.resolved, tc.repoCtx, RiskOptions{})
			if err == nil {
				_ = p.Close()
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantSub)) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
		})
	}

	t.Run("lazy_open_non_git_repoCtx_fails_on_Load", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: commit}, nonRepoCtx, RiskOptions{})
		if err != nil {
			t.Fatalf("expected lazy NewRiskProvider to succeed, got %v", err)
		}
		defer func() { _ = p.Close() }()
		_, err = p.Load(map[string]int{"a.go": 10})
		if err == nil {
			t.Fatalf("expected Load on non-git repoCtx to fail")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "failed to analyze risk history") {
			t.Errorf("error %q does not contain %q", err.Error(), "failed to analyze risk history")
		}
	})

	t.Run("default options", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: commit}, testRepoContext(dir), RiskOptions{
			WorkingTreeDays:       0,
			WorkingTreeMaxCommits: -3,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer func() { _ = p.Close() }()
		if p.opts.WorkingTreeDays != DefaultRiskWorkingTreeDays {
			t.Errorf("WorkingTreeDays = %d, want %d", p.opts.WorkingTreeDays, DefaultRiskWorkingTreeDays)
		}
		if p.opts.WorkingTreeMaxCommits != DefaultRiskWorkingTreeMaxCommits {
			t.Errorf("WorkingTreeMaxCommits = %d, want %d", p.opts.WorkingTreeMaxCommits, DefaultRiskWorkingTreeMaxCommits)
		}
		if p.opts.Now == nil {
			t.Errorf("expected default Now clock to be non-nil")
		}
	})
}

func TestRiskProvider_CommitRangeAndThreeDot(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)

	// Ancestor & base commit (must be excluded from from..to).
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv0\n"), "fix: ancestor fix", "OldDev", "old@example.com", base)
	baseHash := addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv1\n"), "revert ancestor", "BaseDev", "base@example.com", base.Add(time.Minute))

	// Commits inside range baseHash..headHash.
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv2\n"), "feat: update core", "Alice", "alice@example.com", base.Add(2*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv3\n"), "fix: handle nil", "Alice Cap", "ALICE@EXAMPLE.COM", base.Add(3*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv4\n"), `Revert "fix: handle nil"`, "Bob", "", base.Add(4*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv5\n"), "chore: style", "bob", "", base.Add(5*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv6\n"), "chore: unknown author", "", "", base.Add(6*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv7\n"), "chore: email only", "", "carol@example.com", base.Add(7*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv8\n"), "chore: extra dave", "Dave", "dave@example.com", base.Add(8*time.Minute))
	addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv9\n"), "chore: extra eve", "Eve", "eve@example.com", base.Add(9*time.Minute))
	headHash := addCommitWithAuthor(t, dir, "pkg/core.go", []byte("package pkg\nv10\n"), "chore: extra frank", "Frank", "frank@example.com", base.Add(10*time.Minute))

	fromCommit := baseHash
	_ = fromCommit
	toCommit := headHash
	_ = toCommit

	provider, err := NewRiskProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      fromCommit,
		ToHash:        toCommit,
	}, testRepoContext(dir), RiskOptions{})
	if err != nil {
		t.Fatalf("NewRiskProvider failed: %v", err)
	}
	defer func() { _ = provider.Close() }()

	report, err := provider.Load(map[string]int{"pkg/core.go": 120})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if report.AnalyzedCommits != 9 {
		t.Errorf("AnalyzedCommits = %d, want 9", report.AnalyzedCommits)
	}
	if report.WindowLabel != "" {
		t.Errorf("commit range WindowLabel = %q, want empty", report.WindowLabel)
	}
	if report.Truncated {
		t.Errorf("commit range Truncated = true, want false")
	}

	got := report.Files["pkg/core.go"]
	// Authors: alice@example.com (2), bob (2), unknown (1), carol@example.com (1), dave@example.com (1), eve@example.com (1), frank@example.com (1) -> 7 unique.
	if got.Commits != 9 {
		t.Errorf("Commits = %d, want 9", got.Commits)
	}
	if got.Authors != 7 {
		t.Errorf("Authors = %d, want 7", got.Authors)
	}
	if got.FixCommits != 1 {
		t.Errorf("FixCommits = %d, want 1 (Revert \"fix: ...\" must not count as fix)", got.FixCommits)
	}
	if got.RevertCommits != 1 {
		t.Errorf("RevertCommits = %d, want 1", got.RevertCommits)
	}
	// Score: commits>=6 (+3) + authors>=3 (+3) + fix==1 (+2) + revert>=1 (+3) + changedLines=120 (+1) = 12 (HIGH).
	if got.Score != 12 || got.Level != model.RiskHigh {
		t.Errorf("Score/Level = (%d, %v), want (12, HIGH)", got.Score, got.Level)
	}
	wantTopAuthors := []string{"Alice Cap", "bob", "Dave", "Eve", "Frank"}
	if !reflect.DeepEqual(got.AuthorNames, wantTopAuthors) {
		t.Errorf("AuthorNames = %v, want %v (capped at 5, count desc then name asc; newest-first BFS display name)", got.AuthorNames, wantTopAuthors)
	}

	// Same commit range (from == to) and reversed range (to..from) analyze 0 commits.
	for _, tc := range []struct {
		name string
		from string
		to   string
	}{
		{name: "same_commit", from: toCommit, to: toCommit},
		{name: "reversed_range", from: toCommit, to: fromCommit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewRiskProvider(&ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      tc.from,
				ToHash:        tc.to,
			}, testRepoContext(dir), RiskOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()
			rep, err := p.Load(map[string]int{"pkg/core.go": 100})
			if err != nil {
				t.Fatal(err)
			}
			if rep.AnalyzedCommits != 0 {
				t.Errorf("AnalyzedCommits = %d, want 0", rep.AnalyzedCommits)
			}
			f := rep.Files["pkg/core.go"]
			if f.Commits != 0 || f.Score != 1 || f.Level != model.RiskLow {
				t.Errorf("file risk = %+v, want Commits=0 Score=1 LOW", f)
			}
		})
	}

	// 3-dot merge-base via ResolveCommits.
	t.Run("three_dot_merge_base", func(t *testing.T) {
		dir3, repo3 := initTempRepoForFileDiff(t)
		_ = repo3
		mb := addCommitWithAuthor(t, dir3, "x.go", []byte("base\n"), "base", "Base", "base@example.com", base)
		checkoutTestBranch(t, dir3, "feature", mb, true)
		feat1 := addCommitWithAuthor(t, dir3, "x.go", []byte("feat1\n"), "fix: feat1", "Alice", "a@example.com", base.Add(time.Minute))
		checkoutTestBranch(t, dir3, "main", mb, false)
		main1 := addCommitWithAuthor(t, dir3, "x.go", []byte("main1\n"), "revert main1", "Bob", "b@example.com", base.Add(2*time.Minute))

		resolved, err := ResolveCommits(context.Background(), testRepoContext(dir3), model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  main1,
			Commit2:  feat1,
		})
		if err != nil {
			t.Fatalf("ResolveCommits 3-dot failed: %v", err)
		}
		p, err := NewRiskProvider(resolved, testRepoContext(dir3), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		rep, err := p.Load(map[string]int{"x.go": 10})
		if err != nil {
			t.Fatal(err)
		}
		if rep.AnalyzedCommits != 1 {
			t.Fatalf("AnalyzedCommits = %d, want 1 (only feature commit after merge-base)", rep.AnalyzedCommits)
		}
		xr := rep.Files["x.go"]
		if xr.Commits != 1 || xr.Authors != 1 || xr.FixCommits != 1 || xr.RevertCommits != 0 {
			t.Errorf("x.go risk = %+v, want 1 commit, 1 author, 1 fix, 0 revert", xr)
		}
	})
}

func TestRiskProvider_DirectoryUniqueRollupAndBubbleUp(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)

	// Commit 1 touches BOTH files in pkg/a/. Must count as 1 commit & 1 author for pkg/a, pkg, and "".
	commitMultipleFiles(t, "", dir, map[string][]byte{
		"pkg/a/one.go": []byte("package a\nvar One = 1\n"),
		"pkg/a/two.go": []byte("package a\nvar Two = 2\n"),
	}, "feat: init pkg/a", "Alice", "alice@example.com", base)

	// Commit 2 touches pkg/a/one.go and pkg/b/three.go (fix commit by Bob).
	commitMultipleFiles(t, "", dir, map[string][]byte{
		"pkg/a/one.go":   []byte("package a\nvar One = 2\n"),
		"pkg/b/three.go": []byte("package b\nvar Three = 3\n"),
	}, "fix: cross-package bug", "Bob", "bob@example.com", base.Add(time.Minute))

	// Commit 3 reverts pkg/a/one.go (Carol) -> pushes pkg/a/one.go to HIGH (commits=3:+1, authors=3:+3, fix=1:+2, revert=1:+3 => score 9).
	// Wait: pkg/a/two.go has commits=1, authors=1, fix=0, revert=0, changedLines=10 => score 0 LOW.
	// pkg/b/three.go has commits=1, authors=1, fix=1 (+2), changedLines=120 (+1) => score 3 MED.
	// README.md has 0 commits in repo (changed only in commit 4 below? No, keep untracked) -> changedLines=10 => LOW.
	headHash := addCommitWithAuthor(t, dir, "pkg/a/one.go", []byte("package a\nvar One = 1\n"), "revert one", "Carol", "carol@example.com", base.Add(2*time.Minute))

	head := headHash
	_ = head
	p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		Now: func() time.Time { return base.Add(24 * time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.Load(map[string]int{
		"pkg/a/one.go":   10,
		"pkg/a/two.go":   10,
		"pkg/b/three.go": 120,
		"README.md":      10,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify file tiers.
	if f := rep.Files["pkg/a/one.go"]; f.Score != 9 || f.Level != model.RiskHigh {
		t.Errorf("pkg/a/one.go = %+v, want Score=9 HIGH", f)
	}
	if f := rep.Files["pkg/a/two.go"]; f.Score != 0 || f.Level != model.RiskLow {
		t.Errorf("pkg/a/two.go = %+v, want Score=0 LOW", f)
	}
	if f := rep.Files["pkg/b/three.go"]; f.Score != 3 || f.Level != model.RiskMedium {
		t.Errorf("pkg/b/three.go = %+v, want Score=3 MED", f)
	}
	if f := rep.Files["README.md"]; f.Commits != 0 || f.Score != 0 || f.Level != model.RiskLow {
		t.Errorf("README.md = %+v, want Commits=0 Score=0 LOW", f)
	}

	// Unique rollup for pkg/a (3 commits total, NOT 4 from two files in commit 1).
	pkgA := rep.Dirs["pkg/a"]
	if pkgA.Commits != 3 || pkgA.Authors != 3 || pkgA.FixCommits != 1 || pkgA.RevertCommits != 1 {
		t.Errorf("Dirs[pkg/a] counts = %+v, want 3c/3a/1fix/1rev", pkgA)
	}
	if pkgA.HighFiles != 1 || pkgA.MedFiles != 0 || pkgA.Score != 9 || pkgA.Level != model.RiskHigh {
		t.Errorf("Dirs[pkg/a] rollup = %+v, want High=1 Med=0 Score=9 HIGH", pkgA)
	}

	// Unique rollup for pkg/b.
	pkgB := rep.Dirs["pkg/b"]
	if pkgB.Commits != 1 || pkgB.Authors != 1 || pkgB.FixCommits != 1 || pkgB.RevertCommits != 0 {
		t.Errorf("Dirs[pkg/b] counts = %+v, want 1c/1a/1fix/0rev", pkgB)
	}
	if pkgB.HighFiles != 0 || pkgB.MedFiles != 1 || pkgB.Score != 3 || pkgB.Level != model.RiskMedium {
		t.Errorf("Dirs[pkg/b] rollup = %+v, want High=0 Med=1 Score=3 MED", pkgB)
	}

	// Unique rollup for pkg (commit 2 touched both pkg/a and pkg/b -> must count as 1, so total 3, NOT 4).
	pkgDir := rep.Dirs["pkg"]
	if pkgDir.Commits != 3 || pkgDir.Authors != 3 || pkgDir.FixCommits != 1 || pkgDir.RevertCommits != 1 {
		t.Errorf("Dirs[pkg] counts = %+v, want 3c/3a/1fix/1rev", pkgDir)
	}
	if pkgDir.HighFiles != 1 || pkgDir.MedFiles != 1 || pkgDir.Score != 9 || pkgDir.Level != model.RiskHigh {
		t.Errorf("Dirs[pkg] rollup = %+v, want High=1 Med=1 Score=9 HIGH", pkgDir)
	}

	// Root Dirs[""] matches repo-wide unique totals.
	rootDir := rep.Dirs[""]
	if rootDir.Commits != 3 || rootDir.Authors != 3 || rootDir.FixCommits != 1 || rootDir.RevertCommits != 1 {
		t.Errorf("Dirs[\"\"] counts = %+v, want 3c/3a/1fix/1rev", rootDir)
	}
	if rootDir.HighFiles != 1 || rootDir.MedFiles != 1 || rootDir.Score != 9 || rootDir.Level != model.RiskHigh {
		t.Errorf("Dirs[\"\"] rollup = %+v, want High=1 Med=1 Score=9 HIGH", rootDir)
	}

	// Test single commit touching 2 files in pkg/a specifically (verifying exact 1 commit / 1 author).
	t.Run("single_commit_two_files_same_dir", func(t *testing.T) {
		dir2, _ := initTempRepoForFileDiff(t)
		h1 := commitMultipleFiles(t, "", dir2, map[string][]byte{
			"pkg/a/x.go": []byte("x\n"),
			"pkg/a/y.go": []byte("y\n"),
		}, "feat: add x and y", "Alice", "alice@example.com", base)
		head2 := h1
		_ = head2
		p2, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head2}, testRepoContext(dir2), RiskOptions{
			Now: func() time.Time { return base.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p2.Close() }()
		rep2, err := p2.Load(map[string]int{"pkg/a/x.go": 5, "pkg/a/y.go": 5})
		if err != nil {
			t.Fatal(err)
		}
		if d := rep2.Dirs["pkg/a"]; d.Commits != 1 || d.Authors != 1 {
			t.Errorf("Dirs[pkg/a] = %+v, want Commits=1 Authors=1", d)
		}
		if d := rep2.Dirs[""]; d.Commits != 1 || d.Authors != 1 {
			t.Errorf("Dirs[\"\"] = %+v, want Commits=1 Authors=1", d)
		}
	})
}

func TestRiskProvider_MergeCommitExclusion(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)

	cRootHash := addCommitWithAuthor(t, dir, "a.go", []byte("v0\n"), "root", "Alice", "a@example.com", base)

	vMainBlob := storeBlob(t, dir, []byte("v-main\n"))
	vSideBlob := storeBlob(t, dir, []byte("v-side\n"))
	vMergeBlob := storeBlob(t, dir, []byte("v-merge\n"))

	mainTree := storeTree(t, dir, []testTreeEntry{{Name: "a.go", Mode: "100644", Type: "blob", Hash: vMainBlob}})
	sideTree := storeTree(t, dir, []testTreeEntry{{Name: "a.go", Mode: "100644", Type: "blob", Hash: vSideBlob}})
	mergeTree := storeTree(t, dir, []testTreeEntry{{Name: "a.go", Mode: "100644", Type: "blob", Hash: vMergeBlob}})

	cMainHash := createCommitObject(t, dir, mainTree, []string{cRootHash}, "main change", "Alice", "a@example.com", base.Add(time.Minute))
	cSideHash := createCommitObject(t, dir, sideTree, []string{cRootHash}, "fix: side change", "Bob", "b@example.com", base.Add(2*time.Minute))
	cMergeHash := createCommitObject(t, dir, mergeTree, []string{cMainHash, cSideHash}, "revert merge commit", "Carol", "c@example.com", base.Add(3*time.Minute))

	cRoot := cRootHash
	_ = cRoot
	cMerge := cMergeHash
	_ = cMerge

	// Working-tree mode: root, main, side counted (3); merge excluded.
	wtProvider, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: cMerge}, testRepoContext(dir), RiskOptions{
		Now: func() time.Time { return base.Add(time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wtProvider.Close() }()

	wtRep, err := wtProvider.Load(map[string]int{"a.go": 5})
	if err != nil {
		t.Fatal(err)
	}
	if wtRep.AnalyzedCommits != 3 {
		t.Errorf("working-tree AnalyzedCommits = %d, want 3 (merge excluded)", wtRep.AnalyzedCommits)
	}
	if f := wtRep.Files["a.go"]; f.Commits != 3 || f.Authors != 2 || f.FixCommits != 1 || f.RevertCommits != 0 {
		t.Errorf("working-tree a.go = %+v, want 3c/2a/1fix/0rev", f)
	}

	// Commit-diff range mode (cRoot..cMerge): main and side counted (2); root & merge excluded.
	rangeProvider, err := NewRiskProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      cRoot,
		ToHash:        cMerge,
	}, testRepoContext(dir), RiskOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rangeProvider.Close() }()

	rangeRep, err := rangeProvider.Load(map[string]int{"a.go": 5})
	if err != nil {
		t.Fatal(err)
	}
	if rangeRep.AnalyzedCommits != 2 {
		t.Errorf("range AnalyzedCommits = %d, want 2 (root & merge excluded)", rangeRep.AnalyzedCommits)
	}
	if f := rangeRep.Files["a.go"]; f.Commits != 2 || f.Authors != 2 || f.FixCommits != 1 || f.RevertCommits != 0 {
		t.Errorf("range a.go = %+v, want 2c/2a/1fix/0rev", f)
	}
}

func TestRiskProvider_RootCommitAndRename(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)

	// Root commit creates pkg/old.go.
	rootHash := addCommitWithAuthor(t, dir, "pkg/old.go", []byte("package pkg\nfunc Old() {}\n"), "initial commit", "Alice", "a@example.com", base)

	// Rename commit moves pkg/old.go -> pkg/new.go via git mv.
	runTestGit(t, dir, "mv", "pkg/old.go", "pkg/new.go")
	treeRen := runTestGit(t, dir, "write-tree")
	headHash := writeTestCommit(t, dir, treeRen, "Bob", "b@example.com", base.Add(time.Minute), "rename old to new", rootHash)
	setTestRef(t, dir, "HEAD", headHash)

	head := headHash
	_ = head
	p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		Now: func() time.Time { return base.Add(time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.Load(map[string]int{
		"pkg/old.go": 5,
		"pkg/new.go": 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.AnalyzedCommits != 2 {
		t.Errorf("AnalyzedCommits = %d, want 2", rep.AnalyzedCommits)
	}
	if f := rep.Files["pkg/old.go"]; f.Commits != 2 || f.Authors != 2 {
		t.Errorf("pkg/old.go = %+v, want 2c/2a (root create + rename From.Name)", f)
	}
	if f := rep.Files["pkg/new.go"]; f.Commits != 1 || f.Authors != 1 {
		t.Errorf("pkg/new.go = %+v, want 1c/1a (rename To.Name)", f)
	}
	if d := rep.Dirs["pkg"]; d.Commits != 2 || d.Authors != 2 {
		t.Errorf("Dirs[pkg] = %+v, want 2c/2a (deduped across rename From/To)", d)
	}
}

func TestRiskProvider_WorkingTreeWindowAndCap(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	exactCutoff := now.AddDate(0, 0, -90)

	// Strictly outside 90d cutoff (-90d - 1s): must be excluded.
	addCommitWithAuthor(t, dir, "old.go", []byte("old\n"), "outside window", "Old", "old@example.com", exactCutoff.Add(-time.Second))
	// Exactly at 90d cutoff (not Before(since)): must be included.
	addCommitWithAuthor(t, dir, "seq.go", []byte("v1\n"), "at cutoff", "Alice", "a@example.com", exactCutoff)
	addCommitWithAuthor(t, dir, "seq.go", []byte("v2\n"), "mid", "Bob", "b@example.com", now.AddDate(0, 0, -10))
	hNewest := addCommitWithAuthor(t, dir, "seq.go", []byte("v3\n"), "newest", "Carol", "c@example.com", now.AddDate(0, 0, -1))

	// Add a merge commit inside the window; it must NOT count toward WorkingTreeMaxCommits.
	baseBlob := storeBlob(t, dir, []byte("v3\n"))
	baseTree := storeTree(t, dir, []testTreeEntry{{Name: "seq.go", Mode: "100644", Type: "blob", Hash: baseBlob}})
	mergeHash := createCommitObject(t, dir, baseTree, []string{hNewest, hNewest}, "merge noop", "MergeBot", "m@example.com", now)

	head := mergeHash
	_ = head

	// Exact cap == 3 non-merge commits -> Truncated == false.
	pExact, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		WorkingTreeDays:       90,
		WorkingTreeMaxCommits: 3,
		Now:                   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pExact.Close() }()

	repExact, err := pExact.Load(map[string]int{
		"seq.go":       10,
		"old.go":       100,
		"untracked.go": 300,
	})
	if err != nil {
		t.Fatal(err)
	}
	if repExact.Truncated {
		t.Errorf("expected Truncated=false when non-merge count == cap (3)")
	}
	if repExact.WindowLabel != "last 90d" {
		t.Errorf("WindowLabel = %q, want %q", repExact.WindowLabel, "last 90d")
	}
	if repExact.AnalyzedCommits != 3 {
		t.Errorf("AnalyzedCommits = %d, want 3", repExact.AnalyzedCommits)
	}
	if f := repExact.Files["seq.go"]; f.Commits != 3 || f.Authors != 3 {
		t.Errorf("seq.go = %+v, want 3c/3a", f)
	}
	// File touched only outside window still gets NodeRisk evaluated from changedLines=100 (+1 LOW).
	if f := repExact.Files["old.go"]; f.Commits != 0 || f.Score != 1 || f.Level != model.RiskLow {
		t.Errorf("old.go = %+v, want 0c Score=1 LOW", f)
	}
	// Untracked file gets NodeRisk evaluated from changedLines=300 (+2 LOW).
	if f := repExact.Files["untracked.go"]; f.Commits != 0 || f.Score != 2 || f.Level != model.RiskLow {
		t.Errorf("untracked.go = %+v, want 0c Score=2 LOW", f)
	}

	// Cap == 2 < 3 non-merge commits -> Truncated == true.
	pCap, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		WorkingTreeDays:       90,
		WorkingTreeMaxCommits: 2,
		Now:                   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pCap.Close() }()

	repCap, err := pCap.Load(map[string]int{"seq.go": 10})
	if err != nil {
		t.Fatal(err)
	}
	if !repCap.Truncated {
		t.Errorf("expected Truncated=true when non-merge commits exceed cap (2)")
	}
	wantLabel := "last 90d, 2 commits cap"
	if repCap.WindowLabel != wantLabel {
		t.Errorf("WindowLabel = %q, want %q", repCap.WindowLabel, wantLabel)
	}
	if repCap.AnalyzedCommits != 2 {
		t.Errorf("AnalyzedCommits = %d, want 2", repCap.AnalyzedCommits)
	}
	if f := repCap.Files["seq.go"]; f.Commits != 2 {
		t.Errorf("seq.go Commits = %d, want 2", f.Commits)
	}
}

func TestRiskProvider_EmptyNormalizationCloseAndConcurrency(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "pkg/a.go", []byte("v1\n"), "init", "Alice", "a@example.com", base)
	head := h
	_ = head

	p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		Now: func() time.Time { return base.Add(time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}

	// Empty and invalid-only fileChanges return non-nil empty maps.
	for name, input := range map[string]map[string]int{
		"nil":       nil,
		"empty":     {},
		"root_only": {"": 5, ".": 10, "   ": 3},
	} {
		t.Run("empty_"+name, func(t *testing.T) {
			rep, err := p.Load(input)
			if err != nil {
				t.Fatalf("Load failed: %v", err)
			}
			if rep.Files == nil || rep.Dirs == nil {
				t.Errorf("expected non-nil Files and Dirs maps, got %+v", rep)
			}
			if len(rep.Files) != 0 || len(rep.Dirs) != 0 || rep.AnalyzedCommits != 0 || rep.WindowLabel != "" {
				t.Errorf("unexpected report for %s: %+v", name, rep)
			}
		})
	}

	// Duplicate raw paths normalize keeping max changedLines.
	t.Run("path_normalization_max_lines", func(t *testing.T) {
		rep, err := p.Load(map[string]int{
			"pkg/a.go":   10,
			"./pkg/a.go": 150,
			"/pkg/a.go":  320,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Files) != 1 {
			t.Fatalf("len(Files) = %d, want 1", len(rep.Files))
		}
		if f := rep.Files["pkg/a.go"]; f.Score != 2 || f.Level != model.RiskLow {
			t.Errorf("pkg/a.go = %+v, want Score=2 LOW (max changedLines=320)", f)
		}
	})

	// Concurrent Load calls pass under -race.
	t.Run("concurrent_load", func(t *testing.T) {
		var wg sync.WaitGroup
		errCh := make(chan error, 32)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := 0; j < 4; j++ {
					rep, err := p.Load(map[string]int{"pkg/a.go": 20})
					if err != nil {
						errCh <- fmt.Errorf("Load failed: %w", err)
						return
					}
					if rep.Files["pkg/a.go"].Commits != 1 {
						errCh <- fmt.Errorf("Commits = %d, want 1", rep.Files["pkg/a.go"].Commits)
						return
					}
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Error(err)
		}
	})

	// Close() idempotency, Load-after-Close guard, and zero-value provider safety.
	if err := p.Close(); err != nil {
		t.Errorf("first Close() failed: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Errorf("second Close() failed: %v", err)
	}
	if _, err := p.Load(map[string]int{"pkg/a.go": 10}); err == nil {
		t.Errorf("expected Load() after Close() to fail")
	} else {
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "closed") {
			t.Errorf("expected closed error, got %q", err.Error())
		}
	}
	var zero RiskProvider
	if err := zero.Close(); err != nil {
		t.Errorf("zero-value Close() failed: %v", err)
	}

	// Author display name prefers a non-empty Author.Name over an earlier email-only commit.
	t.Run("author_display_name_upgrade", func(t *testing.T) {
		upgradeDir, _ := initTempRepoForFileDiff(t)
		ts := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
		// Older commit has full Name; newer commit (visited first by newest-first walk) has empty Name.
		addCommitWithAuthor(t, upgradeDir, "pkg/u.go", []byte("v1\n"), "feat: init", "Carol", "carol@example.com", ts)
		h := addCommitWithAuthor(t, upgradeDir, "pkg/u.go", []byte("v2\n"), "feat: email only", "", "CAROL@EXAMPLE.COM", ts.Add(time.Minute))
		hc := h
		_ = hc
		up, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: hc}, testRepoContext(upgradeDir), RiskOptions{
			Now: func() time.Time { return ts.Add(2 * time.Minute) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = up.Close() }()
		rep, err := up.Load(map[string]int{"pkg/u.go": 2})
		if err != nil {
			t.Fatal(err)
		}
		names := rep.Files["pkg/u.go"].AuthorNames
		if len(names) != 1 || names[0] != "Carol" {
			t.Errorf("AuthorNames = %v, want [Carol]", names)
		}
	})

	// Missing commit hash returns runtime ExitCodeError(1).
	t.Run("missing_commit_errors", func(t *testing.T) {
		missing := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
		pWT, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: missing}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pWT.Close() }()
		if _, err := pWT.Load(map[string]int{"pkg/a.go": 10}); err == nil {
			t.Errorf("expected error for missing working-tree HEAD hash")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
			}
		}

		pRange, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: false, FromHash: missing, ToHash: head}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pRange.Close() }()
		if _, err := pRange.Load(map[string]int{"pkg/a.go": 10}); err == nil {
			t.Errorf("expected error for missing range fromHash")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
			}
		}
	})
}

func TestRiskProvider_LazyOpenAndCloseLifecycle(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "pkg/a.go", []byte("v1\n"), "init", "Alice", "a@example.com", base)
	head := h
	_ = head
	nonRepoDir := t.TempDir()

	assertClosedErr := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected closed error, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "closed") {
			t.Errorf("expected error containing %q, got %q", "closed", err.Error())
		}
	}

	t.Run("lazy_open_and_empty_early_return", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.Add(time.Hour) },
		})
		if err != nil {
			t.Fatalf("NewRiskProvider failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		for name, fc := range map[string]map[string]int{
			"nil":       nil,
			"empty":     {},
			"root_only": {"": 1, "   ": 2, ".": 3, "./": 4, "/": 5, "///": 6},
		} {
			rep, err := p.Load(fc)
			if err != nil {
				t.Fatalf("empty Load(%s) failed: %v", name, err)
			}
			if rep.Files == nil || rep.Dirs == nil || len(rep.Files) != 0 || len(rep.Dirs) != 0 {
				t.Errorf("empty Load(%s) unexpected report: %+v", name, rep)
			}
		}

		rep, err := p.Load(map[string]int{"pkg/a.go": 10})
		if err != nil {
			t.Fatalf("first non-empty Load failed: %v", err)
		}
		if rep.Files["pkg/a.go"].Commits != 1 {
			t.Errorf("pkg/a.go Commits = %d, want 1", rep.Files["pkg/a.go"].Commits)
		}
	})

	t.Run("non_repo_dir_lazy_open_failure", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, &RepositoryContext{RepoRoot: nonRepoDir, GitDir: nonRepoDir}, RiskOptions{})
		if err != nil {
			t.Fatalf("NewRiskProvider should not open repo eagerly, got %v", err)
		}
		defer func() { _ = p.Close() }()

		if _, err := p.Load(nil); err != nil {
			t.Fatalf("expected empty Load to return early without opening repo, got %v", err)
		}

		_, err = p.Load(map[string]int{"pkg/a.go": 5})
		if err == nil {
			t.Fatalf("expected error on first non-empty Load for nonRepoDir")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
		}
	})

	t.Run("close_before_first_load_prevents_load", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatalf("NewRiskProvider failed: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close before Load failed: %v", err)
		}

		_, err = p.Load(nil)
		assertClosedErr(t, err)
		_, err = p.Load(map[string]int{"pkg/a.go": 10})
		assertClosedErr(t, err)
	})

	t.Run("load_after_close_empty_and_non_empty", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.Add(time.Hour) },
		})
		if err != nil {
			t.Fatalf("NewRiskProvider failed: %v", err)
		}
		if _, err := p.Load(map[string]int{"pkg/a.go": 10}); err != nil {
			t.Fatalf("initial Load failed: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}

		_, err = p.Load(nil)
		assertClosedErr(t, err)
		_, err = p.Load(map[string]int{})
		assertClosedErr(t, err)
		_, err = p.Load(map[string]int{"pkg/a.go": 10})
		assertClosedErr(t, err)
	})
}

func TestRiskProvider_AuthorDisplayNameUpgradeAndReverse(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 7, 2, 10, 0, 0, 0, time.UTC)

	t.Run("email_only_first_then_named_upgrades", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		// Working-tree walk is newest-first: empty-name commit is visited before named commit.
		addCommitWithAuthor(t, dir, "pkg/u.go", []byte("v1\n"), "feat: named older", "Carol", "carol@example.com", ts)
		h := addCommitWithAuthor(t, dir, "pkg/u.go", []byte("v2\n"), "feat: email newer", "", "CAROL@EXAMPLE.COM", ts.Add(time.Minute))
		hc := h
		_ = hc
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: hc}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return ts.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		rep, err := p.Load(map[string]int{"pkg/u.go": 2})
		if err != nil {
			t.Fatal(err)
		}
		got := rep.Files["pkg/u.go"]
		if got.Commits != 2 || got.Authors != 1 {
			t.Errorf("Counts = %dc/%da, want 2c/1a", got.Commits, got.Authors)
		}
		if !reflect.DeepEqual(got.AuthorNames, []string{"Carol"}) {
			t.Errorf("AuthorNames = %v, want [Carol]", got.AuthorNames)
		}
	})

	t.Run("named_first_then_email_only_preserves_name", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		// Working-tree walk is newest-first: named commit is visited before email-only commit.
		addCommitWithAuthor(t, dir, "pkg/u.go", []byte("v1\n"), "feat: email older", "", "CAROL@EXAMPLE.COM", ts)
		h := addCommitWithAuthor(t, dir, "pkg/u.go", []byte("v2\n"), "feat: named newer", "Carol", "carol@example.com", ts.Add(time.Minute))
		hc := h
		_ = hc
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: hc}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return ts.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()
		rep, err := p.Load(map[string]int{"pkg/u.go": 2})
		if err != nil {
			t.Fatal(err)
		}
		got := rep.Files["pkg/u.go"]
		if got.Commits != 2 || got.Authors != 1 {
			t.Errorf("Counts = %dc/%da, want 2c/1a", got.Commits, got.Authors)
		}
		if !reflect.DeepEqual(got.AuthorNames, []string{"Carol"}) {
			t.Errorf("AuthorNames = %v, want [Carol]", got.AuthorNames)
		}
	})

	t.Run("accumulator_duplicate_hash_and_tiebreak", func(t *testing.T) {
		acc := newRiskAccumulator()
		h1 := "1111111111111111111111111111111111111111"
		h2 := "2222222222222222222222222222222222222222"
		h3 := "3333333333333333333333333333333333333333"
		h4 := "4444444444444444444444444444444444444444"

		acc.addCommit(h1, "carol@example.com", "CAROL@EXAMPLE.COM", true, false)
		// Duplicate hash must be ignored entirely.
		acc.addCommit(h1, "carol@example.com", "Ignored", false, true)
		acc.addCommit(h2, "carol@example.com", "Carol", false, false)
		// Equal commit count and identical display name fall back to key order.
		acc.addCommit(h3, "zoe@example.com", "Alex", false, false)
		acc.addCommit(h4, "amy@example.com", "Alex", false, false)

		if len(acc.commits) != 4 || acc.authorCounts["carol@example.com"] != 2 {
			t.Fatalf("unexpected counts: commits=%d carol=%d", len(acc.commits), acc.authorCounts["carol@example.com"])
		}
		if len(acc.fixCommits) != 1 || len(acc.revertCommits) != 0 {
			t.Errorf("unexpected fix/revert sets: fix=%d revert=%d", len(acc.fixCommits), len(acc.revertCommits))
		}
		if got := acc.topAuthorNames(0); got != nil {
			t.Errorf("topAuthorNames(0) = %v, want nil", got)
		}
		wantNames := []string{"Carol", "Alex", "Alex"}
		if got := acc.topAuthorNames(5); !reflect.DeepEqual(got, wantNames) {
			t.Errorf("topAuthorNames(5) = %v, want %v", got, wantNames)
		}
	})
}

func TestRiskProvider_WalkAncestorDirsAndTouchedTargetFilesEdgeCases(t *testing.T) {
	t.Parallel()
	t.Run("walkAncestorDirs_cases", func(t *testing.T) {
		tests := []struct {
			name string
			path string
			want []string
		}{
			{
				name: "deep_nested",
				path: "a/b/c/d/file.go",
				want: []string{"a/b/c/d", "a/b/c", "a/b", "a", ""},
			},
			{
				name: "deep_nested_leading_slash",
				path: "/a/b/c/d/file.go",
				want: []string{"a/b/c/d", "a/b/c", "a/b", "a", ""},
			},
			{
				name: "deep_nested_dot_slash",
				path: "./a/b/c/d/file.go",
				want: []string{"a/b/c/d", "a/b/c", "a/b", "a", ""},
			},
			{
				name: "root_file",
				path: "file.go",
				want: []string{""},
			},
			{
				name: "dot_slash_root_file",
				path: "./file.go",
				want: []string{""},
			},
			{
				name: "empty_path",
				path: "",
				want: []string{""},
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				var got []string
				walkAncestorDirs(tc.path, func(dirKey string) {
					got = append(got, dirKey)
				})
				if !reflect.DeepEqual(got, tc.want) {
					t.Errorf("walkAncestorDirs(%q) = %v, want %v", tc.path, got, tc.want)
				}
			})
		}
	})

	t.Run("extractTouchedTargetFilesZ_and_load_deep_nested_normalization", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		ts := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)

		addCommitWithAuthor(t, dir, "a/b/c/d/file.go", []byte("v1\n"), "init deep", "Alice", "alice@example.com", ts)
		addCommitWithAuthor(t, dir, "a/b/c/d/file.go", []byte("v2\n"), "fix: update deep", "Bob", "bob@example.com", ts.Add(time.Minute))
		h3 := addCommitWithAuthor(t, dir, "other.go", []byte("other\n"), "chore: unrelated", "Carol", "carol@example.com", ts.Add(2*time.Minute))

		c3 := h3
		_ = c3

		targetFiles := normalizeRiskFileChanges(map[string]int{
			"/a/b/c/d/file.go":  10,
			"./a/b/c/d/file.go": 25,
			"///":               99,
		})
		if !reflect.DeepEqual(targetFiles, map[string]int{"a/b/c/d/file.go": 25}) {
			t.Fatalf("normalizeRiskFileChanges() = %v, want {a/b/c/d/file.go: 25}", targetFiles)
		}

		got1 := extractTouchedTargetFilesZ([]byte("\x00\na/b/c/d/file.go\x00./a/b/c/d/file.go\x00other.go\x00"), targetFiles)
		if !reflect.DeepEqual(got1, []string{"a/b/c/d/file.go"}) {
			t.Errorf("extractTouchedTargetFilesZ() = %v, want [a/b/c/d/file.go]", got1)
		}

		got2 := extractTouchedTargetFilesZ([]byte("\x00\nother.go\x00"), targetFiles)
		if len(got2) != 0 {
			t.Errorf("unrelated extractTouchedTargetFilesZ() = %v, want empty", got2)
		}

		got3 := extractTouchedTargetFilesZ([]byte("\x00\n"), targetFiles)
		if len(got3) != 0 {
			t.Errorf("empty extractTouchedTargetFilesZ() = %v, want empty", got3)
		}

		// End-to-end Load verifies all 5 ancestor dir buckets get identical unique metrics.
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c3}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return ts.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		rep, err := p.Load(map[string]int{
			"/a/b/c/d/file.go":  10,
			"./a/b/c/d/file.go": 120,
		})
		if err != nil {
			t.Fatal(err)
		}
		// commits=2 (+1), authors=2 (+2), fix=1 (+2), changedLines=120 (+1) => score 6 (HIGH).
		f := rep.Files["a/b/c/d/file.go"]
		if f.Commits != 2 || f.Authors != 2 || f.FixCommits != 1 || f.Score != 6 || f.Level != model.RiskHigh {
			t.Errorf("file risk = %+v, want 2c/2a/1fix Score=6 HIGH", f)
		}
		for _, dirKey := range []string{"a/b/c/d", "a/b/c", "a/b", "a", ""} {
			d, ok := rep.Dirs[dirKey]
			if !ok {
				t.Errorf("missing ancestor dir %q in %v", dirKey, rep.Dirs)
				continue
			}
			if d.Commits != 2 || d.Authors != 2 || d.FixCommits != 1 || d.HighFiles != 1 || d.Score != 6 || d.Level != model.RiskHigh {
				t.Errorf("Dirs[%q] = %+v, want 2c/2a/1fix High=1 Score=6 HIGH", dirKey, d)
			}
		}
	})
}

func TestRiskProvider_AuthorSummaries(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)

	t.Run("aggregation_dedup_fix_revert_topdirs_and_nontarget_ignored", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo

		// Alice: 3 commits touching targets (1 feat multi-file, 1 fix multi-file, 1 Revert "fix: ...")
		// plus 1 commit touching ONLY a non-target file (must NOT count).
		// Wait: working-tree walk is newest-first, so put email-only commit NEWER than named commit
		// to verify display-name upgrade (email-only -> real name).
		commitMultipleFiles(t, "", dir, map[string][]byte{
			"pkg/tui/a.go": []byte("v1\n"),
			"pkg/tui/b.go": []byte("v1\n"),
			"README.md":    []byte("v1\n"),
			"ignored.txt":  []byte("ign1\n"),
		}, "feat: init multi", "Alice", "alice@example.com", base)
		commitMultipleFiles(t, "", dir, map[string][]byte{
			"pkg/model/m.go": []byte("v1\n"),
			"pkg/tui/a.go":   []byte("v2\n"),
		}, "fix: handle edge case", "Alice", "ALICE@EXAMPLE.COM", base.Add(time.Minute))
		// Email-only newer commit: visited first in newest-first walk; older commits upgrade Name -> "Alice".
		addCommitWithAuthor(t, dir, "pkg/gitutil/g.go", []byte("v1\n"), `Revert "fix: handle edge case"`, "", "ALICE@EXAMPLE.COM", base.Add(2*time.Minute))
		// Non-target only commit by Alice: must not increment Alice's Commits or FixCommits.
		addCommitWithAuthor(t, dir, "unrelated/only.go", []byte("u1\n"), "fix: unrelated", "Alice", "alice@example.com", base.Add(3*time.Minute))

		// Bob: 1 commit touching root file + pkg/gitutil/g.go.
		commitMultipleFiles(t, "", dir, map[string][]byte{
			"README.md":        []byte("v2\n"),
			"pkg/gitutil/g.go": []byte("v2\n"),
		}, "fix: docs and gitutil", "Bob", "bob@example.com", base.Add(4*time.Minute))

		// Carol: 1 commit touching ONLY non-target file -> must not appear in Authors at all.
		headHash := addCommitWithAuthor(t, dir, "unrelated/carol.go", []byte("c1\n"), "feat: unrelated", "Carol", "carol@example.com", base.Add(5*time.Minute))

		head := headHash
		_ = head
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.Add(24 * time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		rep, err := p.Load(map[string]int{
			"pkg/tui/a.go":     10,
			"pkg/tui/b.go":     10,
			"pkg/model/m.go":   10,
			"pkg/gitutil/g.go": 10,
			"README.md":        5,
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(rep.Authors) != 2 {
			t.Fatalf("len(Authors) = %d, want 2 (Carol touched no targets): %+v", len(rep.Authors), rep.Authors)
		}

		alice := rep.Authors[0]
		if alice.Key != "alice@example.com" || alice.Name != "Alice" || alice.Email != "ALICE@EXAMPLE.COM" {
			t.Errorf("alice identity = (%q, %q, %q), want (alice@example.com, Alice, ALICE@EXAMPLE.COM)", alice.Key, alice.Name, alice.Email)
		}
		if alice.Commits != 3 || alice.Files != 5 || alice.FixCommits != 1 || alice.RevertCommits != 1 {
			t.Errorf("alice counts = %+v, want Commits=3 Files=5 Fix=1 Revert=1", alice)
		}
		// TopDirs for Alice: pkg/tui/ has 2 unique files; (root), pkg/gitutil/, pkg/model/ each have 1.
		// Tie-break on count=1 puts "(root)" < "pkg/gitutil/" < "pkg/model/".
		wantAliceDirs := []string{"pkg/tui/", "(root)"}
		if !reflect.DeepEqual(alice.TopDirs, wantAliceDirs) {
			t.Errorf("alice.TopDirs = %v, want %v", alice.TopDirs, wantAliceDirs)
		}
		wantAliceTouched := map[string]struct{}{
			"pkg/tui/a.go":     {},
			"pkg/tui/b.go":     {},
			"pkg/model/m.go":   {},
			"pkg/gitutil/g.go": {},
			"README.md":        {},
		}
		if !reflect.DeepEqual(alice.TouchedFiles, wantAliceTouched) {
			t.Errorf("alice.TouchedFiles = %v, want %v", alice.TouchedFiles, wantAliceTouched)
		}

		bob := rep.Authors[1]
		if bob.Key != "bob@example.com" || bob.Name != "Bob" || bob.Email != "bob@example.com" {
			t.Errorf("bob identity = (%q, %q, %q), want (bob@example.com, Bob, bob@example.com)", bob.Key, bob.Name, bob.Email)
		}
		if bob.Commits != 1 || bob.Files != 2 || bob.FixCommits != 1 || bob.RevertCommits != 0 {
			t.Errorf("bob counts = %+v, want Commits=1 Files=2 Fix=1 Revert=0", bob)
		}
		wantBobDirs := []string{"(root)", "pkg/gitutil/"}
		if !reflect.DeepEqual(bob.TopDirs, wantBobDirs) {
			t.Errorf("bob.TopDirs = %v, want %v", bob.TopDirs, wantBobDirs)
		}
		wantBobTouched := map[string]struct{}{
			"README.md":        {},
			"pkg/gitutil/g.go": {},
		}
		if !reflect.DeepEqual(bob.TouchedFiles, wantBobTouched) {
			t.Errorf("bob.TouchedFiles = %v, want %v", bob.TouchedFiles, wantBobTouched)
		}
	})

	t.Run("sort_order_commits_files_name_key", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		ts := base

		// HighCommits: 2 commits, 1 file.
		addCommitWithAuthor(t, dir, "f1.go", []byte("1\n"), "c1", "Zed", "zed@example.com", ts)
		addCommitWithAuthor(t, dir, "f1.go", []byte("2\n"), "c2", "Zed", "zed@example.com", ts.Add(time.Minute))

		// Tie Commits=1, MoreFiles=2: must precede Commits=1, Files=1.
		commitMultipleFiles(t, "", dir, map[string][]byte{
			"f2.go": []byte("1\n"),
			"f3.go": []byte("1\n"),
		}, "c3", "Mike", "mike@example.com", ts.Add(2*time.Minute))

		// Tie Commits=1, Files=1, Name asc: "Alex" before "Beta".
		// Tie Commits=1, Files=1, Name="Alex": Key asc puts "a@example.com" before "z@example.com".
		addCommitWithAuthor(t, dir, "f4.go", []byte("1\n"), "c4", "Beta", "beta@example.com", ts.Add(3*time.Minute))
		addCommitWithAuthor(t, dir, "f5.go", []byte("1\n"), "c5", "Alex", "z@example.com", ts.Add(4*time.Minute))
		headHash := addCommitWithAuthor(t, dir, "f6.go", []byte("1\n"), "c6", "Alex", "a@example.com", ts.Add(5*time.Minute))

		head := headHash
		_ = head
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return ts.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		rep, err := p.Load(map[string]int{
			"f1.go": 1, "f2.go": 1, "f3.go": 1, "f4.go": 1, "f5.go": 1, "f6.go": 1,
		})
		if err != nil {
			t.Fatal(err)
		}

		wantKeys := []string{
			"zed@example.com",
			"mike@example.com",
			"a@example.com",
			"z@example.com",
			"beta@example.com",
		}
		gotKeys := make([]string, len(rep.Authors))
		for i, a := range rep.Authors {
			gotKeys[i] = a.Key
		}
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Errorf("Authors sort order = %v, want %v (full: %+v)", gotKeys, wantKeys, rep.Authors)
		}
	})

	t.Run("empty_and_no_matching_commits", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := addCommitWithAuthor(t, dir, "other.go", []byte("v1\n"), "init", "Alice", "a@example.com", base)
		h2 := addCommitWithAuthor(t, dir, "other.go", []byte("v2\n"), "update", "Bob", "b@example.com", base.Add(time.Minute))
		c1 := h1
		_ = c1
		c2 := h2
		_ = c2

		// Commit range with no target files touched.
		pRange, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: false, FromHash: c1, ToHash: c2}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pRange.Close() }()
		rep, err := pRange.Load(map[string]int{"target.go": 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Authors) != 0 {
			t.Errorf("expected empty Authors for no-matching range, got %+v", rep.Authors)
		}

		// Same commit range (from == to).
		pSame, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: false, FromHash: c2, ToHash: c2}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pSame.Close() }()
		repSame, err := pSame.Load(map[string]int{"other.go": 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(repSame.Authors) != 0 {
			t.Errorf("expected empty Authors for empty range, got %+v", repSame.Authors)
		}

		// Working-tree all commits older than 90d window.
		pOld, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.AddDate(0, 0, 91) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = pOld.Close() }()
		repOld, err := pOld.Load(map[string]int{"other.go": 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(repOld.Authors) != 0 || repOld.AnalyzedCommits != 0 {
			t.Errorf("expected empty Authors and 0 commits outside 90d window, got authors=%+v analyzed=%d", repOld.Authors, repOld.AnalyzedCommits)
		}
	})

	t.Run("default_working_tree_90d_200_commit_window", func(t *testing.T) {
		dir, repo := initTempRepoForFileDiff(t)
		_ = repo
		now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

		// Commit 0 (older than 90d) by OldAuthor, commit 1 (within 90d, pushed out by 200-commit cap)
		// by DroppedAuthor, and 200 newer commits within 90d by RecentAuthor — created via fast-import.
		var buf bytes.Buffer
		mark := 1
		formatFastImportCommit(&buf, "refs/heads/main", mark, "OldAuthor", "old@example.com", now.AddDate(0, 0, -91), "old commit", nil, map[string][]byte{
			"a.go": []byte("old\n"),
		})
		prevMark := mark
		mark++
		formatFastImportCommit(&buf, "refs/heads/main", mark, "DroppedAuthor", "dropped@example.com", now.AddDate(0, 0, -50), "dropped by cap", []int{prevMark}, map[string][]byte{
			"a.go": []byte("c1\n"),
		})
		prevMark = mark
		for i := 1; i <= 200; i++ {
			mark++
			when := now.Add(-time.Duration(201-i) * time.Minute)
			formatFastImportCommit(&buf, "refs/heads/main", mark, "RecentAuthor", "recent@example.com", when, fmt.Sprintf("chore: %d", i), []int{prevMark}, map[string][]byte{
				"a.go": []byte(fmt.Sprintf("v%d\n", i)),
			})
			prevMark = mark
		}
		buf.WriteString("done\n")
		marks := fastImportTestRepo(t, dir, buf.String())
		head := marks[prevMark]
		_ = head
		// Zero values select DefaultRiskWorkingTreeDays (90) and DefaultRiskWorkingTreeMaxCommits (200).
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return now },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		rep, err := p.Load(map[string]int{"a.go": 5})
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Truncated || rep.AnalyzedCommits != DefaultRiskWorkingTreeMaxCommits {
			t.Fatalf("Truncated=%v AnalyzedCommits=%d, want true and %d", rep.Truncated, rep.AnalyzedCommits, DefaultRiskWorkingTreeMaxCommits)
		}
		if rep.WindowLabel != "last 90d, 200 commits cap" {
			t.Errorf("WindowLabel = %q, want %q", rep.WindowLabel, "last 90d, 200 commits cap")
		}
		if len(rep.Authors) != 1 || rep.Authors[0].Key != "recent@example.com" || rep.Authors[0].Commits != 200 {
			t.Errorf("Authors = %+v, want single RecentAuthor with 200 commits", rep.Authors)
		}
	})

	t.Run("authorSummaryAccumulator_direct_edge_cases", func(t *testing.T) {
		acc := newAuthorSummaryAccumulator("alice@example.com", "ALICE@EXAMPLE.COM", "")
		if got := acc.topDirs(2); got != nil {
			t.Errorf("empty topDirs(2) = %v, want nil", got)
		}
		h1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		h2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

		acc.add(h1, "ALICE@EXAMPLE.COM", "  ", true, false, "pkg/a/one.go")
		// Same commit hash touching another file: must NOT add revert or increment commits,
		// SHOULD backfill email, upgrade display name, and record second unique file.
		acc.add(h1, "Alice", " alice@example.com ", false, true, "pkg/a/two.go")
		// Second commit touching pkg/a/one.go again must NOT inflate pkg/a/ unique file count beyond 2.
		acc.add(h2, "", "", false, true, "pkg/a/one.go")

		if acc.name != "Alice" || acc.email != "alice@example.com" {
			t.Errorf("identity = (%q, %q), want (Alice, alice@example.com)", acc.name, acc.email)
		}
		if len(acc.commits) != 2 || len(acc.fixCommits) != 1 || len(acc.revertCommits) != 1 || len(acc.files) != 2 {
			t.Errorf("counts = commits:%d fix:%d rev:%d files:%d, want 2/1/1/2",
				len(acc.commits), len(acc.fixCommits), len(acc.revertCommits), len(acc.files))
		}
		if got := acc.topDirs(0); got != nil {
			t.Errorf("topDirs(0) = %v, want nil", got)
		}
		if got := acc.topDirs(2); !reflect.DeepEqual(got, []string{"pkg/a/"}) {
			t.Errorf("topDirs(2) = %v, want [pkg/a/]", got)
		}
	})
}

func makeRiskStreamRecord(hash, authorName, authorEmail, subject string, files ...string) string {
	var b strings.Builder
	b.WriteByte(0x1e)
	b.WriteString(hash)
	b.WriteByte(0x1f)
	b.WriteString(authorName)
	b.WriteByte(0x1f)
	b.WriteString(authorEmail)
	b.WriteByte(0x1f)
	b.WriteString(subject)
	b.WriteByte(0x1f)
	if len(files) > 0 {
		b.WriteByte(0)
		b.WriteByte('\n')
		for _, f := range files {
			b.WriteString(f)
			b.WriteByte(0)
		}
	}
	return b.String()
}

func TestConsumeGitRiskStream(t *testing.T) {
	t.Parallel()
	newState := func(targets map[string]int) (map[string]*riskAccumulator, map[string]*riskAccumulator, func(string) *riskAccumulator, map[string]*authorSummaryAccumulator) {
		fileAcc := make(map[string]*riskAccumulator, len(targets))
		for fp := range targets {
			fileAcc[fp] = newRiskAccumulator()
		}
		dirAcc := make(map[string]*riskAccumulator)
		getDirAcc := func(dirKey string) *riskAccumulator {
			acc, ok := dirAcc[dirKey]
			if !ok {
				acc = newRiskAccumulator()
				dirAcc[dirKey] = acc
			}
			return acc
		}
		authorAcc := make(map[string]*authorSummaryAccumulator)
		return fileAcc, dirAcc, getDirAcc, authorAcc
	}

	t.Run("empty_stream", func(t *testing.T) {
		targets := map[string]int{"pkg/a.go": 10}
		fileAcc, dirAcc, getDirAcc, authorAcc := newState(targets)

		analyzed, truncated, err := consumeGitRiskStream(strings.NewReader(""), targets, 10, fileAcc, getDirAcc, authorAcc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if analyzed != 0 || truncated {
			t.Fatalf("got analyzed=%d truncated=%v, want 0, false", analyzed, truncated)
		}
		if len(fileAcc["pkg/a.go"].commits) != 0 || len(dirAcc) != 0 || len(authorAcc) != 0 {
			t.Errorf("expected empty accumulators, got file=%d dir=%d author=%d",
				len(fileAcc["pkg/a.go"].commits), len(dirAcc), len(authorAcc))
		}
	})

	t.Run("multiple_commits_dedup_rename_nontarget_and_unicode_spaces", func(t *testing.T) {
		const (
			h1 = "1111111111111111111111111111111111111111"
			h2 = "2222222222222222222222222222222222222222"
		)
		unicodePath := "dir with spaces/日本語.go"
		targets := map[string]int{
			"pkg/old.go": 5,
			"pkg/new.go": 5,
			unicodePath:  8,
		}
		fileAcc, dirAcc, getDirAcc, authorAcc := newState(targets)

		// Commit 1 simulates a rename (--no-renames --name-only emits both old & new),
		// duplicate file entries (raw and ./-prefixed), and a non-target file.
		// Commit 2 is the final record with NO trailing 0x1e before EOF.
		stream := makeRiskStreamRecord(
			h1, "Alice", "alice@example.com", "fix: rename and adjust",
			"pkg/old.go",
			"pkg/new.go",
			"./pkg/new.go",
			"pkg/old.go",
			"ignored/non_target.go",
		) + makeRiskStreamRecord(
			h2, "Bob", "bob@example.com", "feat: update unicode path",
			unicodePath,
			"./"+unicodePath,
			"another/ignored.txt",
		)

		analyzed, truncated, err := consumeGitRiskStream(strings.NewReader(stream), targets, 10, fileAcc, getDirAcc, authorAcc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if analyzed != 2 || truncated {
			t.Fatalf("got analyzed=%d truncated=%v, want 2, false", analyzed, truncated)
		}

		// Rename old/new each record commit h1 once (duplicates deduplicated).
		if got := len(fileAcc["pkg/old.go"].commits); got != 1 {
			t.Errorf("pkg/old.go commits = %d, want 1", got)
		}
		if got := len(fileAcc["pkg/new.go"].commits); got != 1 {
			t.Errorf("pkg/new.go commits = %d, want 1", got)
		}
		if got := len(fileAcc[unicodePath].commits); got != 1 {
			t.Errorf("%q commits = %d, want 1", unicodePath, got)
		}
		// Non-target files must be discarded.
		if _, exists := fileAcc["ignored/non_target.go"]; exists {
			t.Errorf("non-target file leaked into fileAcc")
		}
		if _, exists := dirAcc["ignored"]; exists {
			t.Errorf("non-target dir leaked into dirAcc")
		}
		if _, exists := dirAcc["another"]; exists {
			t.Errorf("non-target dir 'another' leaked into dirAcc")
		}
		// Dir bucket "pkg" must deduplicate h1 across pkg/old.go and pkg/new.go.
		if d := dirAcc["pkg"]; d == nil || len(d.commits) != 1 || len(d.authors) != 1 || len(d.fixCommits) != 1 {
			t.Errorf("dirAcc[pkg] = %+v, want 1 commit, 1 author, 1 fix", d)
		}
		if d := dirAcc["dir with spaces"]; d == nil || len(d.commits) != 1 || len(d.authors) != 1 {
			t.Errorf("dirAcc[dir with spaces] = %+v, want 1 commit, 1 author", d)
		}
		// Root dir bucket "" must hold both h1 and h2 (2 unique commits, 2 authors).
		if d := dirAcc[""]; d == nil || len(d.commits) != 2 || len(d.authors) != 2 {
			t.Errorf("dirAcc[\"\"] = %+v, want 2 commits, 2 authors", d)
		}
		// Author summaries must deduplicate duplicate entries within the same commit.
		alice := authorAcc["alice@example.com"]
		if alice == nil || len(alice.commits) != 1 || len(alice.files) != 2 || len(alice.fixCommits) != 1 {
			t.Errorf("alice = %+v, want 1 commit, 2 files, 1 fix", alice)
		}
		bob := authorAcc["bob@example.com"]
		if bob == nil || len(bob.commits) != 1 || len(bob.files) != 1 {
			t.Errorf("bob = %+v, want 1 commit, 1 file", bob)
		}
		if !reflect.DeepEqual(bob.topDirs(2), []string{"dir with spaces/"}) {
			t.Errorf("bob.topDirs = %v, want [dir with spaces/]", bob.topDirs(2))
		}
	})

	t.Run("maxCommits_exact_boundary_vs_plus_one", func(t *testing.T) {
		const (
			h1 = "1111111111111111111111111111111111111111"
			h2 = "2222222222222222222222222222222222222222"
			h3 = "3333333333333333333333333333333333333333"
		)
		targets := map[string]int{"pkg/a.go": 10, "pkg/extra.go": 10}
		twoCommits := makeRiskStreamRecord(h1, "Alice", "a@example.com", "c1", "pkg/a.go") +
			makeRiskStreamRecord(h2, "Bob", "b@example.com", "c2", "pkg/a.go")
		threeCommits := twoCommits +
			makeRiskStreamRecord(h3, "Carol", "c@example.com", "revert c3", "pkg/extra.go")

		// Exact boundary: len == maxCommits -> truncated=false, all accumulated.
		fileAcc, dirAcc, getDirAcc, authorAcc := newState(targets)
		analyzed, truncated, err := consumeGitRiskStream(strings.NewReader(twoCommits), targets, 2, fileAcc, getDirAcc, authorAcc)
		if err != nil {
			t.Fatalf("exact boundary unexpected error: %v", err)
		}
		if analyzed != 2 || truncated {
			t.Fatalf("exact boundary got analyzed=%d truncated=%v, want 2, false", analyzed, truncated)
		}
		if len(fileAcc["pkg/a.go"].commits) != 2 || len(dirAcc[""].commits) != 2 || len(authorAcc) != 2 {
			t.Errorf("exact boundary accumulators unexpected: a=%d root=%d authors=%d",
				len(fileAcc["pkg/a.go"].commits), len(dirAcc[""].commits), len(authorAcc))
		}

		// maxCommits + 1: truncated=true, extra commit NOT counted or accumulated.
		fileAcc2, dirAcc2, getDirAcc2, authorAcc2 := newState(targets)
		analyzed, truncated, err = consumeGitRiskStream(strings.NewReader(threeCommits), targets, 2, fileAcc2, getDirAcc2, authorAcc2)
		if err != nil {
			t.Fatalf("overflow unexpected error: %v", err)
		}
		if analyzed != 2 || !truncated {
			t.Fatalf("overflow got analyzed=%d truncated=%v, want 2, true", analyzed, truncated)
		}
		if len(fileAcc2["pkg/a.go"].commits) != 2 {
			t.Errorf("pkg/a.go commits = %d, want 2", len(fileAcc2["pkg/a.go"].commits))
		}
		if len(fileAcc2["pkg/extra.go"].commits) != 0 {
			t.Errorf("extra commit leaked into pkg/extra.go: %d", len(fileAcc2["pkg/extra.go"].commits))
		}
		if len(dirAcc2[""].commits) != 2 || len(dirAcc2[""].revertCommits) != 0 {
			t.Errorf("extra commit leaked into root dirAcc: commits=%d reverts=%d",
				len(dirAcc2[""].commits), len(dirAcc2[""].revertCommits))
		}
		if _, exists := authorAcc2["c@example.com"]; exists {
			t.Errorf("extra commit author Carol leaked into authorAcc")
		}
	})

	t.Run("all_malformed_stream_returns_error", func(t *testing.T) {
		targets := map[string]int{"pkg/a.go": 10}
		fileAcc, _, getDirAcc, authorAcc := newState(targets)

		analyzed, truncated, err := consumeGitRiskStream(strings.NewReader("garbage without delimiters\x1emore garbage"), targets, 10, fileAcc, getDirAcc, authorAcc)
		if err == nil {
			t.Fatalf("expected error for all-malformed stream, got nil")
		}
		if !strings.Contains(err.Error(), "unexpected git log output format") {
			t.Errorf("error = %q, want substring %q", err.Error(), "unexpected git log output format")
		}
		if analyzed != 0 || truncated {
			t.Errorf("got analyzed=%d truncated=%v, want 0, false", analyzed, truncated)
		}
	})

	t.Run("commit_with_empty_file_list_increments_analyzedCommits", func(t *testing.T) {
		const (
			h1 = "1111111111111111111111111111111111111111"
			h2 = "2222222222222222222222222222222222222222"
		)
		targets := map[string]int{"pkg/a.go": 10}
		fileAcc, dirAcc, getDirAcc, authorAcc := newState(targets)

		stream := makeRiskStreamRecord(h1, "Alice", "a@example.com", "empty commit") +
			makeRiskStreamRecord(h2, "Bob", "b@example.com", "empty commit 2")

		analyzed, truncated, err := consumeGitRiskStream(strings.NewReader(stream), targets, 10, fileAcc, getDirAcc, authorAcc)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if analyzed != 2 || truncated {
			t.Fatalf("got analyzed=%d truncated=%v, want 2, false", analyzed, truncated)
		}
		if len(fileAcc["pkg/a.go"].commits) != 0 || len(dirAcc) != 0 || len(authorAcc) != 0 {
			t.Errorf("empty-file commits should not accumulate files/dirs/authors")
		}
	})
}

func TestBuildGitRiskLogArgs(t *testing.T) {
	t.Parallel()
	fromHash := "1111111111111111111111111111111111111111"
	targetHash := "2222222222222222222222222222222222222222"

	containsArg := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	indexOfArg := func(args []string, want string) int {
		for i, a := range args {
			if a == want {
				return i
			}
		}
		return -1
	}

	t.Run("working_tree_rounds_up_nonzero_nanoseconds", func(t *testing.T) {
		since := time.Unix(1700000000, 1).UTC()
		args := buildGitRiskLogArgs(targetHash, "", true, since, 200)

		if !containsArg(args, "--since=@1700000001") {
			t.Errorf("expected --since=@1700000001, got %v", args)
		}
		nIdx := indexOfArg(args, "-n")
		if nIdx == -1 || nIdx+1 >= len(args) || args[nIdx+1] != "201" {
			t.Errorf("expected -n 201, got %v", args)
		}
		if !containsArg(args, "--no-use-mailmap") {
			t.Errorf("expected --no-use-mailmap, got %v", args)
		}
		if containsArg(args, "--no-mailmap") {
			t.Errorf("must NOT contain --no-mailmap, got %v", args)
		}
		if containsArg(args, "--no-renames") {
			t.Errorf("must NOT contain --no-renames (Git >= 2.0.0 compat), got %v", args)
		}
		if !containsArg(args, "diff.renames=false") || !containsArg(args, "--ignore-submodules=none") {
			t.Errorf("expected diff.renames=false and --ignore-submodules=none, got %v", args)
		}
		if len(args) < 2 || args[len(args)-2] != targetHash || args[len(args)-1] != "--" {
			t.Errorf("expected trailing [%s --], got %v", targetHash, args)
		}
	})

	t.Run("working_tree_exact_second_untouched_and_zero_maxCommits", func(t *testing.T) {
		since := time.Unix(1700000000, 0).UTC()
		args := buildGitRiskLogArgs(targetHash, "", true, since, 0)

		if !containsArg(args, "--since=@1700000000") {
			t.Errorf("expected exact --since=@1700000000, got %v", args)
		}
		if containsArg(args, "-n") {
			t.Errorf("expected no -n flag when maxCommits == 0, got %v", args)
		}
		if !containsArg(args, "--no-use-mailmap") || containsArg(args, "--no-mailmap") {
			t.Errorf("unexpected mailmap flags in %v", args)
		}
	})

	t.Run("commit_range_uses_two_dot_without_limit_or_since", func(t *testing.T) {
		since := time.Unix(1700000000, 500).UTC()
		args := buildGitRiskLogArgs(targetHash, fromHash, false, since, 200)

		wantRange := fromHash + ".." + targetHash
		if len(args) < 2 || args[len(args)-2] != wantRange || args[len(args)-1] != "--" {
			t.Errorf("expected trailing [%s --], got %v", wantRange, args)
		}
		if containsArg(args, "-n") {
			t.Errorf("commit range must NOT include -n, got %v", args)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "--since=") {
				t.Errorf("commit range must NOT include --since, got %v", args)
			}
		}
		if !containsArg(args, "--no-use-mailmap") || containsArg(args, "--no-mailmap") {
			t.Errorf("unexpected mailmap flags in %v", args)
		}
	})
}

func TestRiskProvider_ContextCancelCloseAndMissingGit(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 9, 10, 10, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "pkg/a.go", []byte("v1\n"), "init", "Alice", "a@example.com", base)
	head := h
	_ = head

	t.Run("pre_canceled_and_deadline_exceeded", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.Add(time.Hour) },
		})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.LoadContext(canceledCtx, map[string]int{"pkg/a.go": 10}); !errors.Is(err, context.Canceled) {
			t.Errorf("pre-canceled LoadContext err = %v, want context.Canceled", err)
		}

		deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer deadlineCancel()
		if _, err := p.LoadContext(deadlineCtx, map[string]int{"pkg/a.go": 10}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("deadline-exceeded LoadContext err = %v, want context.DeadlineExceeded", err)
		}
	})

	t.Run("close_idempotency_initialized_and_zero_value", func(t *testing.T) {
		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Close(); err != nil {
			t.Errorf("first Close() failed: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Errorf("second Close() failed: %v", err)
		}
		if _, err := p.LoadContext(context.Background(), map[string]int{"pkg/a.go": 10}); err == nil {
			t.Errorf("expected LoadContext after Close() to fail")
		}

		var zero RiskProvider
		if err := zero.Close(); err != nil {
			t.Errorf("first zero-value Close() failed: %v", err)
		}
		if err := zero.Close(); err != nil {
			t.Errorf("second zero-value Close() failed: %v", err)
		}
	})

	t.Run("missing_git_in_PATH", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())

		p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
			Now: func() time.Time { return base.Add(time.Hour) },
		})
		if err != nil {
			t.Fatalf("NewRiskProvider should not invoke git: %v", err)
		}
		defer func() { _ = p.Close() }()

		// Empty LoadContext still succeeds without invoking git.
		emptyRep, err := p.LoadContext(context.Background(), nil)
		if err != nil {
			t.Fatalf("empty LoadContext failed with missing git: %v", err)
		}
		if emptyRep.Files == nil || emptyRep.Dirs == nil || len(emptyRep.Files) != 0 || len(emptyRep.Dirs) != 0 {
			t.Errorf("unexpected empty report: %+v", emptyRep)
		}

		// First non-empty LoadContext returns ExitCodeError(1) mentioning missing git and wrapping exec.ErrNotFound.
		_, err = p.LoadContext(context.Background(), map[string]int{"pkg/a.go": 10})
		if err == nil {
			t.Fatalf("expected error on non-empty LoadContext without git in PATH")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
		}
		if !strings.Contains(err.Error(), "git executable not found in PATH") {
			t.Errorf("error %q does not contain %q", err.Error(), "git executable not found in PATH")
		}
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("error %v does not wrap exec.ErrNotFound", err)
		}
	})
}

func TestRiskProvider_CommitRangeIdenticalCommits(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "pkg/core.go", []byte("v1\n"), "fix: init", "Alice", "a@example.com", base)
	commit := h
	_ = commit

	p, err := NewRiskProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      commit,
		ToHash:        commit,
	}, testRepoContext(dir), RiskOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.Load(map[string]int{
		"pkg/core.go": 10,
		"pkg/big.go":  120,
		"root.go":     300,
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if rep.AnalyzedCommits != 0 {
		t.Errorf("AnalyzedCommits = %d, want 0", rep.AnalyzedCommits)
	}
	if rep.Truncated || rep.WindowLabel != "" || len(rep.Authors) != 0 {
		t.Errorf("unexpected metadata: truncated=%v window=%q authors=%v", rep.Truncated, rep.WindowLabel, rep.Authors)
	}

	wantFiles := map[string]struct {
		score int
		level model.RiskLevel
	}{
		"pkg/core.go": {score: 0, level: model.RiskLow},
		"pkg/big.go":  {score: 1, level: model.RiskLow},
		"root.go":     {score: 2, level: model.RiskLow},
	}
	for fp, want := range wantFiles {
		got, ok := rep.Files[fp]
		if !ok {
			t.Errorf("missing file entry %q", fp)
			continue
		}
		if got.Commits != 0 || got.Authors != 0 || got.FixCommits != 0 || got.RevertCommits != 0 || got.Score != want.score || got.Level != want.level {
			t.Errorf("Files[%q] = %+v, want 0c/0a/0fix/0rev Score=%d Level=%v", fp, got, want.score, want.level)
		}
	}
	if d := rep.Dirs["pkg"]; d.Commits != 0 || d.Score != 1 || d.Level != model.RiskLow {
		t.Errorf("Dirs[pkg] = %+v, want 0c Score=1 LOW", d)
	}
	if d := rep.Dirs[""]; d.Commits != 0 || d.Score != 2 || d.Level != model.RiskLow {
		t.Errorf("Dirs[\"\"] = %+v, want 0c Score=2 LOW", d)
	}
}

func TestRiskProvider_TruncationWithRecordSepInExtraCommit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

	// Oldest commit (cap+1th) touches a file whose tree entry name contains a literal 0x1e
	// byte so len(parts) == 5 succeeds and ReadBytes(0x1e) returns before EOF, exercising errStreamStop.
	b1 := storeBlob(t, dir, []byte("v1\n"))
	b2 := storeBlob(t, dir, []byte("v2\n"))
	b3 := storeBlob(t, dir, []byte("v3\n"))
	tExtra := storeTree(t, dir, []testTreeEntry{{Name: "extra\x1efile.go", Mode: "100644", Type: "blob", Hash: b1}})
	hExtra := createCommitObject(t, dir, tExtra, nil, "extra commit", "Alice", "a@e", now.AddDate(0, 0, -3))
	t2 := storeTree(t, dir, []testTreeEntry{{Name: "a.go", Mode: "100644", Type: "blob", Hash: b2}})
	h2 := createCommitObject(t, dir, t2, []string{hExtra}, "second", "Bob", "b@e", now.AddDate(0, 0, -2))
	t3 := storeTree(t, dir, []testTreeEntry{{Name: "a.go", Mode: "100644", Type: "blob", Hash: b3}})
	hHead := createCommitObject(t, dir, t3, []string{h2}, "newest", "Carol", "c@e", now.AddDate(0, 0, -1))
	setMasterHead(t, dir, hHead)

	head := hHead
	_ = head
	p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), RiskOptions{
		WorkingTreeDays:       90,
		WorkingTreeMaxCommits: 2,
		Now:                   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.Load(map[string]int{"a.go": 5})
	if err != nil {
		t.Fatalf("expected Truncated=true without early-stop kill error, got %v", err)
	}
	if !rep.Truncated || rep.AnalyzedCommits != 2 {
		t.Errorf("got Truncated=%v AnalyzedCommits=%d, want true/2", rep.Truncated, rep.AnalyzedCommits)
	}
	if rep.Files["a.go"].Commits != 2 {
		t.Errorf("Files[a.go].Commits = %d, want 2", rep.Files["a.go"].Commits)
	}
}

func TestNormalizeRiskFileChanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   map[string]int
		want map[string]int
	}{
		{
			name: "nil_input",
			in:   nil,
			want: nil,
		},
		{
			name: "empty_input",
			in:   map[string]int{},
			want: nil,
		},
		{
			name: "only_empty_and_invalid_paths_skipped",
			in: map[string]int{
				"":    10,
				"   ": 20,
				".":   30,
				"./":  40,
				"/":   50,
				"///": 60,
			},
			want: map[string]int{},
		},
		{
			name: "zero_line_files_preserved",
			in: map[string]int{
				"assets/logo.bin": 0,
				"empty_added.txt": 0,
				"empty_del.txt":   0,
				"tools/run.sh":    0,
			},
			want: map[string]int{
				"assets/logo.bin": 0,
				"empty_added.txt": 0,
				"empty_del.txt":   0,
				"tools/run.sh":    0,
			},
		},
		{
			name: "negative_line_counts_clamped_to_zero_and_preserved",
			in: map[string]int{
				"neg_one.go":   -1,
				"neg_large.go": -500,
			},
			want: map[string]int{
				"neg_one.go":   0,
				"neg_large.go": 0,
			},
		},
		{
			name: "duplicate_paths_keep_max_including_zero_negative_and_invalid_skipped",
			in: map[string]int{
				"":            999,
				".":           500,
				"///":         100,
				"a.go":        0,
				"./a.go":      15,
				"/a.go":       0,
				"b.go":        -10,
				"./b.go":      0,
				"c.go":        -5,
				"./c.go":      -2,
				"d.go":        -5,
				"./d.go":      7,
				"/d.go":       3,
				"e.go":        0,
				"./e.go":      0,
				"pkg/zero.go": 0,
			},
			want: map[string]int{
				"a.go":        15,
				"b.go":        0,
				"c.go":        0,
				"d.go":        7,
				"e.go":        0,
				"pkg/zero.go": 0,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeRiskFileChanges(tc.in)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("normalizeRiskFileChanges() = %#v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("normalizeRiskFileChanges() = nil, want %#v", tc.want)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("normalizeRiskFileChanges() = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("duplicate_zero_vs_positive_both_insertion_orders", func(t *testing.T) {
		input := map[string]int{
			"pkg/a.go":   0,
			"./pkg/a.go": 42,
		}
		want := map[string]int{"pkg/a.go": 42}
		// Repeated iterations exercise randomized Go map traversal across both orders (0 then 42, 42 then 0).
		for i := 0; i < 64; i++ {
			got := normalizeRiskFileChanges(input)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("iteration %d: got %v, want %v", i, got, want)
			}
		}
	})

	t.Run("duplicate_negative_vs_zero_both_insertion_orders", func(t *testing.T) {
		input := map[string]int{
			"pkg/neg.go":   -7,
			"./pkg/neg.go": 0,
		}
		want := map[string]int{"pkg/neg.go": 0}
		for i := 0; i < 64; i++ {
			got := normalizeRiskFileChanges(input)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("iteration %d: got %v, want %v", i, got, want)
			}
		}
	})
}

func TestRiskProvider_ZeroAndNegativeChangedLines(t *testing.T) {
	t.Parallel()
	dir, _ := initTempRepoForFileDiff(t)
	base := time.Date(2026, 10, 15, 10, 0, 0, 0, time.UTC)

	// Commit 1 (Alice): binary file, empty added file, empty file to be deleted, script (0644), clamped negative target, dup target.
	commitMultipleFiles(t, "", dir, map[string][]byte{
		"assets/icon.bin": {0x89, 0x50, 0x4e, 0x47, 0x00, 0x01},
		"empty_new.txt":   {},
		"empty_del.txt":   {},
		"tools/run.sh":    []byte("#!/bin/sh\necho ok\n"),
		"neg/clamped.go":  []byte("package neg\n"),
		"dup/file.go":     []byte("package dup\n"),
	}, "feat: add zero-line fixtures", "Alice", "alice@example.com", base)

	// Commit 2 (Bob): modify binary, delete empty file, mode-only chmod +x on script.
	stageTestFile(t, dir, "assets/icon.bin", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x02, 0x03})
	deleteAndStageTestFile(t, dir, "empty_del.txt")
	runTestGit(t, dir, "update-index", "--chmod=+x", "tools/run.sh")
	tree2 := runTestGit(t, dir, "write-tree")
	parent1 := runTestGit(t, dir, "rev-parse", "HEAD")
	headHash := writeTestCommit(t, dir, tree2, "Bob", "bob@example.com", base.Add(time.Minute), "fix: binary delete empty and chmod", parent1)
	setTestRef(t, dir, "HEAD", headHash)

	p, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: headHash}, testRepoContext(dir), RiskOptions{
		Now: func() time.Time { return base.Add(time.Hour) },
	})
	if err != nil {
		t.Fatalf("NewRiskProvider failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(context.Background(), map[string]int{
		"":                    99,
		".":                   50,
		"assets/icon.bin":     0,
		"empty_new.txt":       0,
		"empty_del.txt":       0,
		"tools/run.sh":        0,
		"neg/clamped.go":      -42,
		"dup/file.go":         0,
		"./dup/file.go":       350,
		"no_history_zero.bin": 0,
	})
	if err != nil {
		t.Fatalf("LoadContext failed: %v", err)
	}

	if rep.AnalyzedCommits != 2 {
		t.Errorf("AnalyzedCommits = %d, want 2", rep.AnalyzedCommits)
	}
	if len(rep.Files) != 7 {
		t.Fatalf("len(report.Files) = %d (%v), want 7", len(rep.Files), rep.Files)
	}

	// Score breakdown:
	// - 2c (+1) + 2a (+2) + 1fix (+2) + 0 lines (+0) = 5 (MED)
	// - 1c (+0) + 1a (+0) + 0fix (+0) + 0 lines (+0) = 0 (LOW)
	// - 1c (+0) + 1a (+0) + 0fix (+0) + 350 lines (+2) = 2 (LOW)
	wantFiles := map[string]model.NodeRisk{
		"assets/icon.bin":     {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium},
		"empty_new.txt":       {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, FixCommits: 0, Score: 0, Level: model.RiskLow},
		"empty_del.txt":       {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium},
		"tools/run.sh":        {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium},
		"neg/clamped.go":      {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, FixCommits: 0, Score: 0, Level: model.RiskLow},
		"dup/file.go":         {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, FixCommits: 0, Score: 2, Level: model.RiskLow},
		"no_history_zero.bin": {Commits: 0, Authors: 0, AuthorNames: nil, FixCommits: 0, Score: 0, Level: model.RiskLow},
	}
	for fp, want := range wantFiles {
		got, ok := rep.Files[fp]
		if !ok {
			t.Errorf("missing file %q in report.Files", fp)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("report.Files[%q] = %+v, want %+v", fp, got, want)
		}
	}

	wantDirs := map[string]model.NodeRisk{
		"assets": {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium, MedFiles: 1},
		"tools":  {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium, MedFiles: 1},
		"neg":    {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, FixCommits: 0, Score: 0, Level: model.RiskLow},
		"dup":    {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, FixCommits: 0, Score: 2, Level: model.RiskLow},
		"":       {Commits: 2, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, Score: 5, Level: model.RiskMedium, MedFiles: 3},
	}
	for dk, want := range wantDirs {
		got, ok := rep.Dirs[dk]
		if !ok {
			t.Errorf("missing dir %q in report.Dirs", dk)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("report.Dirs[%q] = %+v, want %+v", dk, got, want)
		}
	}

	if len(rep.Authors) != 2 {
		t.Fatalf("len(report.Authors) = %d, want 2 (%+v)", len(rep.Authors), rep.Authors)
	}
	alice := rep.Authors[0]
	if alice.Key != "alice@example.com" || alice.Commits != 1 || alice.Files != 6 || alice.FixCommits != 0 {
		t.Errorf("alice summary = %+v, want 1c/6f/0fix", alice)
	}
	bob := rep.Authors[1]
	if bob.Key != "bob@example.com" || bob.Commits != 1 || bob.Files != 3 || bob.FixCommits != 1 {
		t.Errorf("bob summary = %+v, want 1c/3f/1fix", bob)
	}
}
