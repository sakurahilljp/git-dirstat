package gitutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestProviders_RejectZeroHashesAndAcceptSHA256Format(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "a.txt", []byte("one\n"), "init")
	repoCtx := testRepoContext(dir)
	sha256 := strings.Repeat("a1b2c3d4", 8)
	zero40 := strings.Repeat("0", 40)

	// Valid-format SHA-256 hashes pass in-memory constructor validation and fail
	// only when executing git against this SHA-1 repository.
	bp, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: sha256}, repoCtx, FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider(sha256) unexpected constructor error: %v", err)
	}
	defer func() { _ = bp.Close() }()
	if _, err := bp.LoadCommit(sha256); err == nil {
		t.Errorf("FileBlameProvider.LoadCommit(sha256) expected error in SHA-1 repo, got nil")
	}

	if _, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: zero40}, repoCtx, FileBlameOptions{}); err == nil || !strings.Contains(err.Error(), "invalid HEAD commit hash") {
		t.Errorf("NewFileBlameProvider(zero40) err = %v, want invalid hash error", err)
	}
	if _, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: zero40}, repoCtx, FileDiffOptions{}); err == nil || !strings.Contains(err.Error(), "invalid HEAD commit hash") {
		t.Errorf("NewFileDiffProvider(zero40) err = %v, want invalid hash error", err)
	}
	if _, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: false, FromHash: zero40, ToHash: strings.Repeat("1", 40)}, repoCtx, FileLogOptions{}); err == nil || !strings.Contains(err.Error(), "invalid base commit hash") {
		t.Errorf("NewFileLogProvider(zero40) err = %v, want invalid hash error", err)
	}
	if _, err := NewRiskProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: zero40}, repoCtx, RiskOptions{}); err == nil || !strings.Contains(err.Error(), "invalid HEAD commit hash") {
		t.Errorf("NewRiskProvider(zero40) err = %v, want invalid hash error", err)
	}
}

func TestProviders_InternalDotDotPathSegments(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "a/file.txt", []byte("v1\n"), "c1")
	c2 := commitTestFile(t, mainDir, "a/file.txt", []byte("v2\n"), "c2")
	mainCtx := testRepoContext(mainDir)

	// Working tree mode: ExitCodeError(2)
	wtDiff, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, mainCtx, FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(wt): %v", err)
	}
	defer func() { _ = wtDiff.Close() }()
	if _, err := wtDiff.Load("a/../a/file.txt"); err == nil {
		t.Fatal("wtDiff.Load: expected input error for internal '..'")
	} else {
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("wtDiff.Load: expected ExitCodeError(2), got %v", err)
		}
	}

	wtBlame, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, mainCtx, FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider(wt): %v", err)
	}
	defer func() { _ = wtBlame.Close() }()
	if _, err := wtBlame.Load("a/../a/file.txt"); err == nil {
		t.Fatal("wtBlame.Load: expected input error for internal '..'")
	} else {
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Fatalf("wtBlame.Load: expected ExitCodeError(2), got %v", err)
		}
	}

	// Commit mode: clean no-diff / no-blame messages
	cDiff, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, mainCtx, FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(commit): %v", err)
	}
	defer func() { _ = cDiff.Close() }()
	patch, err := cDiff.Load("a/../a/file.txt")
	if err != nil || patch.Message != "No diff available for this path" {
		t.Fatalf("cDiff.Load = (%+v, %v)", patch, err)
	}

	cd, err := NewCommitDiffProvider(mainCtx, CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	defer func() { _ = cd.Close() }()
	cdPatch, err := cd.LoadCommitFilePatchWithOptions(c2, "a/../a/file.txt", false)
	if err != nil || cdPatch.Message != "No diff available for this path" {
		t.Fatalf("cd.LoadCommitFilePatchWithOptions = (%+v, %v)", cdPatch, err)
	}

	cBlame, err := NewFileBlameProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, mainCtx, FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider(commit): %v", err)
	}
	defer func() { _ = cBlame.Close() }()
	blame, err := cBlame.Load("a/../a/file.txt")
	if err != nil || blame.Message != "No blame available for this path" {
		t.Fatalf("cBlame.Load = (%+v, %v)", blame, err)
	}
}

func TestProviders_SpecialPathsSpacesUnicodeTabsAndQuotes(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("tab and quote characters in filenames are unsupported on Windows")
	}

	dir := initTestGitRepo(t)
	specialPath := "dir with spaces/tab\tname \"quoted\" 日本語.txt"
	c1 := commitTestFile(t, dir, specialPath, []byte("line1\nこんにちは\n"), "add special")
	c2 := commitTestFile(t, dir, specialPath, []byte("line1\nこんにちは\nadded\n"), "mod special")
	mustWriteFile(t, filepath.Join(dir, specialPath), []byte("line1\nこんにちは\nadded\nlocal\n"), 0o644)

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	t.Run("DiffCommitsStream and DiffWorkingTreeStream", func(t *testing.T) {
		var cDiffs []model.FileDiff
		if err := DiffCommitsStream(context.Background(), repoCtx, c1, c2, DiffOptions{}, func(d model.FileDiff) error {
			cDiffs = append(cDiffs, d)
			return nil
		}); err != nil {
			t.Fatalf("DiffCommitsStream: %v", err)
		}
		wantC := []model.FileDiff{{Path: specialPath, Added: 1, Deleted: 0, Status: model.FileStatusModified}}
		if !reflect.DeepEqual(cDiffs, wantC) {
			t.Errorf("DiffCommitsStream = %+v, want %+v", cDiffs, wantC)
		}

		var wtDiffs []model.FileDiff
		if err := DiffWorkingTreeStream(context.Background(), repoCtx, c2, DiffOptions{}, func(d model.FileDiff) error {
			wtDiffs = append(wtDiffs, d)
			return nil
		}); err != nil {
			t.Fatalf("DiffWorkingTreeStream: %v", err)
		}
		if !reflect.DeepEqual(wtDiffs, wantC) {
			t.Errorf("DiffWorkingTreeStream = %+v, want %+v", wtDiffs, wantC)
		}
	})

	t.Run("WalkCommitHistoryStream normal and fast", func(t *testing.T) {
		for _, fast := range []bool{false, true} {
			got := make(map[string][]model.FileDiff)
			err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{Fast: fast}, nil, func(hash string, ds []model.FileDiff) error {
				got[hash] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(fast=%v): %v", fast, err)
			}
			wantAdded := 1
			if fast {
				wantAdded = 0
			}
			if want := []model.FileDiff{{Path: specialPath, Added: wantAdded}}; !reflect.DeepEqual(got[c2], want) {
				t.Errorf("fast=%v c2 diffs = %+v, want %+v", fast, got[c2], want)
			}
		}
	})

	commitResolved := &ResolvedCommits{FromHash: c1, ToHash: c2}
	wtResolved := &ResolvedCommits{IsWorkingTree: true, HeadHash: c2}

	t.Run("FileDiffProvider commit and WT", func(t *testing.T) {
		cp, err := NewFileDiffProvider(commitResolved, repoCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider(commit): %v", err)
		}
		defer func() { _ = cp.Close() }()
		p, err := cp.Load(specialPath)
		if err != nil || !strings.Contains(p.Diff, "+added") {
			t.Errorf("commit FileDiff = (%+v, %v), want +added", p, err)
		}

		wtp, err := NewFileDiffProvider(wtResolved, repoCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider(WT): %v", err)
		}
		defer func() { _ = wtp.Close() }()
		wp, err := wtp.Load(specialPath)
		if err != nil || !strings.Contains(wp.Diff, "+local") {
			t.Errorf("WT FileDiff = (%+v, %v), want +local", wp, err)
		}
	})

	t.Run("CommitDiffProvider files and patch", func(t *testing.T) {
		cdp, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
		if err != nil {
			t.Fatalf("NewCommitDiffProvider: %v", err)
		}
		defer func() { _ = cdp.Close() }()
		rep, err := cdp.LoadCommitFiles(c2)
		if err != nil || rep.TotalMatched != 1 {
			t.Fatalf("LoadCommitFiles = (%+v, %v)", rep, err)
		}
		patch, err := cdp.LoadCommitFilePatch(c2, specialPath)
		if err != nil || !strings.Contains(patch.Diff, "+added") {
			t.Errorf("LoadCommitFilePatch = (%+v, %v), want +added", patch, err)
		}
	})

	t.Run("FileBlameProvider commit and WT", func(t *testing.T) {
		cbp, err := NewFileBlameProvider(commitResolved, repoCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider(commit): %v", err)
		}
		defer func() { _ = cbp.Close() }()
		cb, err := cbp.Load(specialPath)
		if err != nil || len(cb.SourceLines) != 3 {
			t.Errorf("commit FileBlame = (%+v, %v), want 3 lines", cb, err)
		}

		wbp, err := NewFileBlameProvider(wtResolved, repoCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider(WT): %v", err)
		}
		defer func() { _ = wbp.Close() }()
		wb, err := wbp.Load(specialPath)
		if err != nil || len(wb.SourceLines) != 4 || !wb.SourceLines[3].IsLocal {
			t.Errorf("WT FileBlame = (%+v, %v), want 4 lines with line 4 local", wb, err)
		}
	})

	t.Run("FileLogProvider commit and WT", func(t *testing.T) {
		clp, err := NewFileLogProvider(commitResolved, repoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("NewFileLogProvider(commit): %v", err)
		}
		defer func() { _ = clp.Close() }()
		cl, err := clp.Load(specialPath, false, true)
		if err != nil || len(cl.Entries) != 1 || cl.Entries[0].Hash != c2 {
			t.Errorf("commit FileLog = (%+v, %v), want [%s]", cl, err, c2)
		}

		wlp, err := NewFileLogProvider(wtResolved, repoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("NewFileLogProvider(WT): %v", err)
		}
		defer func() { _ = wlp.Close() }()
		wl, err := wlp.Load(specialPath, false, true)
		if err != nil || len(wl.Entries) != 2 {
			t.Errorf("WT FileLog = (%+v, %v), want 2 entries", wl, err)
		}
	})

	t.Run("RiskProvider commit and WT", func(t *testing.T) {
		crp, err := NewRiskProvider(commitResolved, repoCtx, RiskOptions{})
		if err != nil {
			t.Fatalf("NewRiskProvider(commit): %v", err)
		}
		defer func() { _ = crp.Close() }()
		cr, err := crp.Load(map[string]int{specialPath: 1})
		if err != nil || cr.Files[specialPath].Commits != 1 {
			t.Errorf("commit Risk = (%+v, %v), want Commits=1", cr.Files, err)
		}

		wrp, err := NewRiskProvider(wtResolved, repoCtx, RiskOptions{
			Now: func() time.Time { return time.Now().Add(time.Hour) },
		})
		if err != nil {
			t.Fatalf("NewRiskProvider(WT): %v", err)
		}
		defer func() { _ = wrp.Close() }()
		wr, err := wrp.Load(map[string]int{specialPath: 1})
		if err != nil || wr.Files[specialPath].Commits != 2 {
			t.Errorf("WT Risk = (%+v, %v), want Commits=2", wr.Files, err)
		}
	})
}

func TestProviders_VerifyWorkTreeAndInitErrors(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "a.txt", []byte("one\n"), "c1")
	c2 := commitTestFile(t, mainDir, "a.txt", []byte("one\ntwo\n"), "c2")
	mainCtx := testRepoContext(mainDir)

	bareDir := filepath.Join(t.TempDir(), "bare.git")
	runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
	dotGitDir := filepath.Join(mainDir, ".git")
	wtDir := addTestWorktree(t, mainDir, "wt-verify", c2)
	wtMetaDir := filepath.Join(dotGitDir, "worktrees", filepath.Base(wtDir))
	nonGitDir := t.TempDir()
	nonGitCtx := &RepositoryContext{RepoRoot: nonGitDir, GitDir: nonGitDir, HasWorkTree: true}

	t.Run("in-memory context validation rejects missing gitDir and non-worktree WT mode", func(t *testing.T) {
		wtRes := &ResolvedCommits{IsWorkingTree: true, HeadHash: c2}
		cRes := &ResolvedCommits{FromHash: c1, ToHash: c2}

		for _, badCtx := range []*RepositoryContext{nil, {}, {RepoRoot: mainDir, GitDir: "   ", HasWorkTree: true}} {
			if _, err := NewFileDiffProvider(cRes, badCtx, FileDiffOptions{}); err == nil {
				t.Errorf("NewFileDiffProvider(%+v): expected error", badCtx)
			}
			if _, err := NewFileBlameProvider(cRes, badCtx, FileBlameOptions{}); err == nil {
				t.Errorf("NewFileBlameProvider(%+v): expected error", badCtx)
			}
			if _, err := NewFileLogProvider(cRes, badCtx, FileLogOptions{}); err == nil {
				t.Errorf("NewFileLogProvider(%+v): expected error", badCtx)
			}
			if _, err := NewRiskProvider(cRes, badCtx, RiskOptions{}); err == nil {
				t.Errorf("NewRiskProvider(%+v): expected error", badCtx)
			}
			if _, err := NewCommitDiffProvider(badCtx, CommitDiffOptions{}); err == nil {
				t.Errorf("NewCommitDiffProvider(%+v): expected error", badCtx)
			}
		}

		for _, tc := range []struct {
			name string
			dir  string
		}{
			{"bare", bareDir},
			{".git", dotGitDir},
			{".git/worktrees/<name>", wtMetaDir},
		} {
			ctx, err := OpenRepository(context.Background(), tc.dir)
			if err != nil {
				t.Fatalf("OpenRepository(%s): %v", tc.name, err)
			}
			if _, err := NewFileDiffProvider(wtRes, ctx, FileDiffOptions{}); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
				t.Errorf("%s FileDiff(WT): got %v, want worktree error", tc.name, err)
			}
			if _, err := NewFileBlameProvider(wtRes, ctx, FileBlameOptions{}); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
				t.Errorf("%s FileBlame(WT): got %v, want worktree error", tc.name, err)
			}
		}
	})

	t.Run("non-git dir fails on Load instead of constructor", func(t *testing.T) {
		wtRes := &ResolvedCommits{IsWorkingTree: true, HeadHash: c2}
		cRes := &ResolvedCommits{FromHash: c1, ToHash: c2}

		for _, tc := range []struct {
			name string
			fn   func() error
		}{
			{"FileDiff WT", func() error {
				p, err := NewFileDiffProvider(wtRes, nonGitCtx, FileDiffOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load("a.txt")
				return err
			}},
			{"FileDiff commit", func() error {
				p, err := NewFileDiffProvider(cRes, nonGitCtx, FileDiffOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load("a.txt")
				return err
			}},
			{"FileBlame WT", func() error {
				p, err := NewFileBlameProvider(wtRes, nonGitCtx, FileBlameOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load("a.txt")
				return err
			}},
			{"FileBlame commit", func() error {
				p, err := NewFileBlameProvider(cRes, nonGitCtx, FileBlameOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load("a.txt")
				return err
			}},
			{"FileLog commit", func() error {
				p, err := NewFileLogProvider(cRes, nonGitCtx, FileLogOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load("a.txt", false, false)
				return err
			}},
			{"Risk WT", func() error {
				p, err := NewRiskProvider(wtRes, nonGitCtx, RiskOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.Load(map[string]int{"a.txt": 1})
				return err
			}},
			{"CommitDiff", func() error {
				p, err := NewCommitDiffProvider(nonGitCtx, CommitDiffOptions{})
				if err != nil {
					t.Fatalf("unexpected constructor error: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadCommitFiles(c2)
				return err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.fn()
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 1 {
					t.Errorf("%s: got %v, want ExitCodeError(1)", tc.name, err)
				}
			})
		}
	})

	t.Run("missing git fails on LoadContext with ExitCodeError(1) wrapping ErrNotFound", func(t *testing.T) {
		ctx := withMissingGit(context.Background())
		wtRes := &ResolvedCommits{IsWorkingTree: true, HeadHash: c2}
		cRes := &ResolvedCommits{FromHash: c1, ToHash: c2}

		for _, tc := range []struct {
			name string
			fn   func() error
		}{
			{"FileDiff WT", func() error {
				p, err := NewFileDiffProvider(wtRes, mainCtx, FileDiffOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, "a.txt", false)
				return err
			}},
			{"FileDiff commit", func() error {
				p, err := NewFileDiffProvider(cRes, mainCtx, FileDiffOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, "a.txt", false)
				return err
			}},
			{"FileBlame WT", func() error {
				p, err := NewFileBlameProvider(wtRes, mainCtx, FileBlameOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, "a.txt")
				return err
			}},
			{"FileBlame commit", func() error {
				p, err := NewFileBlameProvider(cRes, mainCtx, FileBlameOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, "a.txt")
				return err
			}},
			{"FileLog commit", func() error {
				p, err := NewFileLogProvider(cRes, mainCtx, FileLogOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, "a.txt", false, false)
				return err
			}},
			{"Risk WT", func() error {
				p, err := NewRiskProvider(wtRes, mainCtx, RiskOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadContext(ctx, map[string]int{"a.txt": 1})
				return err
			}},
			{"CommitDiff", func() error {
				p, err := NewCommitDiffProvider(mainCtx, CommitDiffOptions{})
				if err != nil {
					t.Fatalf("constructor should not spawn git: %v", err)
				}
				defer func() { _ = p.Close() }()
				_, err = p.LoadCommitFilesContext(ctx, c2)
				return err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.fn()
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 1 {
					t.Fatalf("%s: got %T (%v), want ExitCodeError(1)", tc.name, err, err)
				}
				if !errors.Is(err, exec.ErrNotFound) {
					t.Errorf("%s: err %v does not wrap exec.ErrNotFound", tc.name, err)
				}
			})
		}
	})
}

// Serial test: mutates PATH to guarantee constructors never spawn git eagerly (even without a context).
func TestProviders_ConstructorsZeroGitCalls(t *testing.T) {
	t.Setenv("PATH", writeFakeGitScript(t, "echo 'git should not be called' >&2\nexit 99"))
	repoCtx := &RepositoryContext{RepoRoot: "/nonexistent", GitDir: "/nonexistent/.git", HasWorkTree: true}
	wtRes := &ResolvedCommits{IsWorkingTree: true, HeadHash: strings.Repeat("a", 40)}
	cRes := &ResolvedCommits{FromHash: strings.Repeat("a", 40), ToHash: strings.Repeat("b", 40)}

	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"FileDiff WT", func() error {
			p, err := NewFileDiffProvider(wtRes, repoCtx, FileDiffOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"FileDiff commit", func() error {
			p, err := NewFileDiffProvider(cRes, repoCtx, FileDiffOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"FileBlame WT", func() error {
			p, err := NewFileBlameProvider(wtRes, repoCtx, FileBlameOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"FileBlame commit", func() error {
			p, err := NewFileBlameProvider(cRes, repoCtx, FileBlameOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"FileLog commit", func() error {
			p, err := NewFileLogProvider(cRes, repoCtx, FileLogOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"Risk WT", func() error {
			p, err := NewRiskProvider(wtRes, repoCtx, RiskOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
		{"CommitDiff", func() error {
			p, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
			if err != nil {
				return err
			}
			return p.Close()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(); err != nil {
				t.Fatalf("%s constructor/Close failed with fake git in PATH: %v", tc.name, err)
			}
		})
	}
}

func TestProviders_ConcurrentLoadAndCloseRace(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "pkg/app.go", []byte("package pkg\nvar V = 1\n"), "c1")
	c2 := commitTestFile(t, dir, "pkg/app.go", []byte("package pkg\nvar V = 2\nvar W = 3\n"), "c2")
	mustWriteFile(t, filepath.Join(dir, "pkg/app.go"), []byte("package pkg\nvar V = 2\nvar W = 4\nvar Z = 5\n"), 0o644)
	repoCtx := testRepoContext(dir)

	isBenignCloseErr := func(err error) bool {
		if err == nil || errors.Is(err, context.Canceled) {
			return true
		}
		var exitErr *model.ExitCodeError
		return errors.As(err, &exitErr) && exitErr.Code == 1 && strings.Contains(strings.ToLower(err.Error()), "closed")
	}

	runRace := func(t *testing.T, closer io.Closer, work func(workerID int) error) {
		t.Helper()
		const workers = 6
		start := make(chan struct{})
		errCh := make(chan error, workers*10)
		var wg sync.WaitGroup

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				<-start
				for i := 0; i < 6; i++ {
					if err := work(id); !isBenignCloseErr(err) {
						errCh <- err
						return
					}
				}
			}(w)
		}

		// Two concurrent Close calls racing with active workers.
		for c := 0; c < 2; c++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				time.Sleep(2 * time.Millisecond)
				if err := closer.Close(); err != nil {
					errCh <- fmt.Errorf("Close failed: %w", err)
				}
			}()
		}

		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Errorf("unexpected error during concurrent Load+Close: %v", err)
		}
	}

	commitRes := &ResolvedCommits{FromHash: c1, ToHash: c2}
	wtRes := &ResolvedCommits{IsWorkingTree: true, HeadHash: c2}

	t.Run("FileDiffProvider commit and WT", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			res  *ResolvedCommits
		}{{"commit", commitRes}, {"WT", wtRes}} {
			t.Run(tc.name, func(t *testing.T) {
				p, err := NewFileDiffProvider(tc.res, repoCtx, FileDiffOptions{})
				if err != nil {
					t.Fatal(err)
				}
				runRace(t, p, func(int) error {
					_, err := p.LoadContext(context.Background(), "pkg/app.go", false)
					return err
				})
			})
		}
	})

	t.Run("CommitDiffProvider", func(t *testing.T) {
		p, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
		if err != nil {
			t.Fatal(err)
		}
		runRace(t, p, func(id int) error {
			if id%2 == 0 {
				_, err := p.LoadCommitFilesContext(context.Background(), c2)
				return err
			}
			_, err := p.LoadCommitFilePatchWithOptionsContext(context.Background(), c2, "pkg/app.go", false)
			return err
		})
	})

	t.Run("FileBlameProvider commit and WT", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			res  *ResolvedCommits
		}{{"commit", commitRes}, {"WT", wtRes}} {
			t.Run(tc.name, func(t *testing.T) {
				p, err := NewFileBlameProvider(tc.res, repoCtx, FileBlameOptions{})
				if err != nil {
					t.Fatal(err)
				}
				runRace(t, p, func(id int) error {
					if id%3 == 0 {
						_, err := p.LoadCommitContext(context.Background(), c2)
						return err
					}
					_, err := p.LoadContext(context.Background(), "pkg/app.go")
					return err
				})
			})
		}
	})

	t.Run("FileLogProvider commit and WT", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			res  *ResolvedCommits
		}{{"commit", commitRes}, {"WT", wtRes}} {
			t.Run(tc.name, func(t *testing.T) {
				p, err := NewFileLogProvider(tc.res, repoCtx, FileLogOptions{})
				if err != nil {
					t.Fatal(err)
				}
				runRace(t, p, func(id int) error {
					_, err := p.LoadContext(context.Background(), "pkg/app.go", false, id%2 == 0)
					return err
				})
			})
		}
	})

	t.Run("RiskProvider commit and WT", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			res  *ResolvedCommits
		}{{"commit", commitRes}, {"WT", wtRes}} {
			t.Run(tc.name, func(t *testing.T) {
				p, err := NewRiskProvider(tc.res, repoCtx, RiskOptions{
					Now: func() time.Time { return time.Now().Add(time.Hour) },
				})
				if err != nil {
					t.Fatal(err)
				}
				runRace(t, p, func(int) error {
					_, err := p.LoadContext(context.Background(), map[string]int{"pkg/app.go": 5})
					return err
				})
			})
		}
	})
}
