package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestResolveCommits(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	c1 := commitTestFile(t, dir, "file1.txt", []byte("line 1\nline 2\n"), "commit 1")
	c2 := commitTestFile(t, dir, "file1.txt", []byte("line 1\nline 2\nline 3\n"), "commit 2")
	createTestLightweightTag(t, dir, "v0.1.0", c2)

	repoCtx := testRepoContext(dir)

	// 1. Working tree
	resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resolved.IsWorkingTree || resolved.HeadHash != c2 {
		t.Errorf("expected working tree vs c2")
	}

	// 2. CommitToHead (1 arg)
	resolved, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: c1[:7],
		ToCommit:   "HEAD",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolved.IsWorkingTree || resolved.FromHash != c1 || resolved.ToHash != c2 {
		t.Errorf("expected c1 vs c2")
	}

	// 3. Tag resolution
	resolved, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "v0.1.0",
		ToCommit:   "HEAD",
	})
	if err != nil {
		t.Fatalf("failed to resolve tag: %v", err)
	}
	if resolved.FromHash != c2 {
		t.Errorf("expected tag to resolve to c2")
	}

	// 4. Invalid ref -> ExitCode 1
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "nonexistent_ref_xyz",
	})
	if err == nil {
		t.Fatalf("expected error for nonexistent ref")
	}
	if exitErr, ok := err.(*model.ExitCodeError); !ok || exitErr.Code != 1 {
		t.Errorf("expected ExitCode 1, got %v", err)
	}

	// 5. Relative revision (HEAD~1)
	resolved, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "HEAD~1",
		ToCommit:   "HEAD",
	})
	if err != nil {
		t.Fatalf("failed to resolve relative revision HEAD~1: %v", err)
	}
	if resolved.FromHash != c1 {
		t.Errorf("expected HEAD~1 to resolve to c1")
	}
}

func TestResolveCommits_NoCommonAncestor(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	c1 := commitTestFile(t, dir, "branch1.txt", []byte("b1\n"), "commit 1")

	// Create a true orphan commit directly with an empty tree and no parents
	emptyTree := writeTestTree(t, dir)
	c2 := writeTestCommit(t, dir, emptyTree, "Test", "test@example.com", testBaseTime(), "orphan commit")

	_, err := ResolveCommits(context.Background(), testRepoContext(dir), model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  c1[:7],
		Commit2:  c2[:7],
	})
	if err == nil {
		t.Fatalf("expected error for commits with no common ancestor")
	}
	if exitErr, ok := err.(*model.ExitCodeError); !ok || exitErr.Code != 1 {
		t.Errorf("expected ExitCode 1, got %v", err)
	}
}

func TestResolveCommits_AdditionalSpecs(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	c1 := commitTestFile(t, dir, "f1.txt", []byte("1"), "commit 1")
	c2 := commitTestFile(t, dir, "f2.txt", []byte("2"), "commit 2")
	repoCtx := &RepositoryContext{RepoRoot: dir, GitDir: filepath.Join(dir, ".git"), HasWorkTree: true}

	// TwoDot
	resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecTwoDot,
		FromCommit: c1[:7],
		ToCommit:   c2[:7],
	})
	if err != nil {
		t.Fatalf("unexpected error for TwoDot: %v", err)
	}
	if resolved.FromHash != c1 || resolved.ToHash != c2 {
		t.Errorf("TwoDot resolved incorrectly")
	}

	// TwoCommits
	resolved, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecTwoCommits,
		FromCommit: c1[:7],
		ToCommit:   c2[:7],
	})
	if err != nil {
		t.Fatalf("unexpected error for TwoCommits: %v", err)
	}
	if resolved.FromHash != c1 || resolved.ToHash != c2 {
		t.Errorf("TwoCommits resolved incorrectly")
	}

	// Invalid specs
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecType(999),
	})
	if err == nil {
		t.Errorf("expected error for unknown spec type")
	}

	// TwoDot invalid from
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecTwoDot,
		FromCommit: "invalid",
		ToCommit:   c2[:7],
	})
	if err == nil {
		t.Errorf("expected error for invalid from commit")
	}

	// TwoDot invalid to
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType:   model.CommitSpecTwoDot,
		FromCommit: c1[:7],
		ToCommit:   "invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid to commit")
	}

	// ThreeDot invalid C1
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  "invalid",
		Commit2:  c2[:7],
	})
	if err == nil {
		t.Errorf("expected error for invalid c1 in threedot")
	}

	// ThreeDot invalid C2
	_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  c1[:7],
		Commit2:  "invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid c2 in threedot")
	}
}

func TestResolveCommits_WorkingTree(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	commitTestFile(t, dir, "f1.txt", []byte("1"), "commit 1")
	repoCtx := &RepositoryContext{RepoRoot: dir, GitDir: filepath.Join(dir, ".git"), HasWorkTree: true}

	resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecWorkingTree,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resolved.IsWorkingTree {
		t.Errorf("expected IsWorkingTree=true")
	}
}

func TestResolveCommits_EmptyRepo(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	repoCtx := &RepositoryContext{RepoRoot: dir, GitDir: filepath.Join(dir, ".git"), HasWorkTree: true}

	// HEAD is invalid because there are no commits
	_, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecWorkingTree,
	})
	if err == nil {
		t.Errorf("expected error resolving HEAD on empty repo")
	}
}

func TestResolveCommits_RejectsLeadingDashRef(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "init")
	runTestGit(t, dir, "tag", "v1.0.0", c1)

	ctx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	_, err = ResolveCommits(context.Background(), ctx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "--all",
	})
	if err == nil || !strings.Contains(err.Error(), "invalid revision") {
		t.Fatalf("expected invalid revision error for leading dash ref, got %v", err)
	}

	resolved, err := ResolveCommits(context.Background(), ctx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "v1.0.0",
	})
	if err != nil {
		t.Fatalf("ResolveCommits(v1.0.0): %v", err)
	}
	if resolved.FromHash != c1 || resolved.ToHash != c1 {
		t.Fatalf("resolved = %+v, want %s..%s", resolved, c1, c1)
	}
	if got := FormatComparisonRange(context.Background(), ctx, model.CommitOptions{SpecType: model.CommitSpecCommitToHead, FromCommit: "v1.0.0"}, resolved); got != "v1.0.0..HEAD (main, v1.0.0)" {
		t.Errorf("FormatComparisonRange = %q, want %q", got, "v1.0.0..HEAD (main, v1.0.0)")
	}

	_, err = ResolveCommits(context.Background(), ctx, model.CommitOptions{
		SpecType:   model.CommitSpecCommitToHead,
		FromCommit: "no-such-ref",
	})
	if err == nil || !strings.Contains(err.Error(), "revision not found") {
		t.Fatalf("expected revision not found error, got %v", err)
	}
}

type mergeBaseFixture struct {
	root        string
	base        string
	divA        string
	divB        string
	ancParent   string
	ancChild    string
	ccBaseA     string
	ccBaseB     string
	ccMerge1    string
	ccMerge2    string
	deepBase    string
	deepBranchA string
	deepBranchB string
	orphan      string
	head        string
}

func populateMergeBaseFixture(t *testing.T, dir string) mergeBaseFixture {
	t.Helper()
	var buf bytes.Buffer
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	nextTime := func() time.Time {
		ts = ts.Add(time.Minute)
		return ts
	}
	nextMark := 0
	makeCommit := func(msg string, parents ...int) int {
		nextMark++
		formatFastImportCommit(&buf, "refs/heads/main", nextMark, "Test", "test@example.com", nextTime(), msg, parents, map[string][]byte{
			"f.txt": []byte(msg + "\n"),
		})
		return nextMark
	}

	rootM := makeCommit("root")
	baseM := makeCommit("base", rootM)
	divAParentM := makeCommit("divA-parent", baseM)
	divAM := makeCommit("divA", divAParentM)
	divBParentM := makeCommit("divB-parent", baseM)
	divBM := makeCommit("divB", divBParentM)

	ancParentM := makeCommit("ancParent", rootM)
	ancMidM := makeCommit("ancMid", ancParentM)
	ancChildM := makeCommit("ancChild", ancMidM)

	// Criss-cross merge: ccBaseA and ccBaseB are both LCAs of ccMerge1 and ccMerge2.
	ccRootM := makeCommit("ccRoot")
	ccBaseAM := makeCommit("ccBaseA", ccRootM)
	ccBaseBM := makeCommit("ccBaseB", ccRootM)
	ccMerge1M := makeCommit("ccMerge1", ccBaseAM, ccBaseBM)
	ccMerge2M := makeCommit("ccMerge2", ccBaseBM, ccBaseAM)

	// Deep history (120 commits before branching).
	cur := rootM
	for i := 0; i < 120; i++ {
		cur = makeCommit(fmt.Sprintf("deep-%d", i), cur)
	}
	deepBaseM := cur
	branchA := cur
	branchB := cur
	for i := 0; i < 10; i++ {
		branchA = makeCommit(fmt.Sprintf("deep-a-%d", i), branchA)
		branchB = makeCommit(fmt.Sprintf("deep-b-%d", i), branchB)
	}

	orphanM := makeCommit("orphan")
	fmt.Fprintf(&buf, "reset refs/heads/main\nfrom :%d\ndone\n", divAM)

	marks := fastImportTestRepo(t, dir, buf.String())
	setTestSymbolicRef(t, dir, "HEAD", "refs/heads/main")

	return mergeBaseFixture{
		root:        marks[rootM],
		base:        marks[baseM],
		divA:        marks[divAM],
		divB:        marks[divBM],
		ancParent:   marks[ancParentM],
		ancChild:    marks[ancChildM],
		ccBaseA:     marks[ccBaseAM],
		ccBaseB:     marks[ccBaseBM],
		ccMerge1:    marks[ccMerge1M],
		ccMerge2:    marks[ccMerge2M],
		deepBase:    marks[deepBaseM],
		deepBranchA: marks[branchA],
		deepBranchB: marks[branchB],
		orphan:      marks[orphanM],
		head:        marks[divAM],
	}
}

func TestResolveMergeBase_NilAndSameCommitFastPath(t *testing.T) {
	t.Parallel()
	c1 := "1111111111111111111111111111111111111111"

	if got, err := resolveMergeBase(context.Background(), "", "", ""); err != nil || got != "" {
		t.Errorf("resolveMergeBase(empty, empty) = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := resolveMergeBase(context.Background(), "", c1, ""); err != nil || got != "" {
		t.Errorf("resolveMergeBase(c1, empty) = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := resolveMergeBase(context.Background(), "", "", c1); err != nil || got != "" {
		t.Errorf("resolveMergeBase(empty, c1) = (%q, %v), want (\"\", nil)", got, err)
	}

	// Same commit fast path with empty gitDir.
	if got, err := resolveMergeBase(context.Background(), "", c1, c1); err != nil || got != c1 {
		t.Errorf("same commit with empty gitDir = (%q, %v), want %s", got, err, c1)
	}

	// Same commit fast path with git absent from PATH on a filesystem repo.
	fsDir := initTestGitRepo(t)
	h := commitTestFile(t, fsDir, "a.txt", []byte("same\n"), "same")
	ctx := withMissingGit(context.Background())
	if got, err := resolveMergeBase(ctx, filepath.Join(fsDir, ".git"), h, h); err != nil || got != h {
		t.Errorf("same commit without git = (%q, %v), want %s", got, err, h)
	}
}

func TestResolveMergeBase_CLI(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)

	fsDir := initTestGitRepo(t)
	fix := populateMergeBaseFixture(t, fsDir)
	gitDir := filepath.Join(fsDir, ".git")
	repoCtx := testRepoContext(fsDir)

	cases := []struct {
		name      string
		c1        string
		c2        string
		wantAnyOf []string
	}{
		{name: "divergent branches", c1: fix.divA, c2: fix.divB, wantAnyOf: []string{fix.base}},
		{name: "c1 direct ancestor of c2", c1: fix.ancParent, c2: fix.ancChild, wantAnyOf: []string{fix.ancParent}},
		{name: "c2 direct ancestor of c1", c1: fix.ancChild, c2: fix.ancParent, wantAnyOf: []string{fix.ancParent}},
		{name: "criss-cross merge", c1: fix.ccMerge1, c2: fix.ccMerge2, wantAnyOf: []string{fix.ccBaseA, fix.ccBaseB}},
		{name: "deep history", c1: fix.deepBranchA, c2: fix.deepBranchB, wantAnyOf: []string{fix.deepBase}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveMergeBase(context.Background(), gitDir, tc.c1, tc.c2)
			if err != nil {
				t.Fatalf("resolveMergeBase failed: %v", err)
			}
			if got == "" {
				t.Fatalf("resolveMergeBase returned empty, want one of %v", tc.wantAnyOf)
			}
			matched := false
			for _, w := range tc.wantAnyOf {
				if got == w {
					matched = true
					break
				}
			}
			if !matched {
				t.Errorf("resolveMergeBase = %s, want one of %v", got, tc.wantAnyOf)
			}

			resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
				SpecType: model.CommitSpecThreeDot,
				Commit1:  tc.c1,
				Commit2:  tc.c2,
			})
			if err != nil {
				t.Fatalf("ResolveCommits(ThreeDot) failed: %v", err)
			}
			if resolved.FromHash != got {
				t.Errorf("ResolveCommits FromHash = %q, want %s", resolved.FromHash, got)
			}
			if resolved.ToHash != tc.c2 {
				t.Errorf("ResolveCommits ToHash = %q, want %s", resolved.ToHash, tc.c2)
			}
		})
	}

	t.Run("orphan commits have no common ancestor", func(t *testing.T) {
		got, err := resolveMergeBase(context.Background(), gitDir, fix.divA, fix.orphan)
		if err != nil || got != "" {
			t.Errorf("resolveMergeBase(orphan) = (%q, %v), want (\"\", nil)", got, err)
		}

		_, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  fix.divA,
			Commit2:  fix.orphan,
		})
		if err == nil {
			t.Fatalf("expected error for orphan commits")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "no common ancestor found") {
			t.Errorf("unexpected error message: %q", err.Error())
		}
	})

	t.Run("empty gitDir returns runtime error", func(t *testing.T) {
		_, err := ResolveCommits(context.Background(), &RepositoryContext{}, model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  fix.divA,
			Commit2:  fix.divB,
		})
		if err == nil {
			t.Fatalf("expected error for empty GitDir")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		_, err = resolveMergeBase(context.Background(), "", fix.divA, fix.divB)
		if err == nil || !strings.Contains(err.Error(), "failed to locate git directory for merge-base") {
			t.Errorf("unexpected error message: %v", err)
		}
	})
}

func TestResolveMergeBase_CLI_MissingGitInPath(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	fsDir := initTestGitRepo(t)
	c1 := commitTestFile(t, fsDir, "f.txt", []byte("one\n"), "c1")
	c2 := commitTestFile(t, fsDir, "f.txt", []byte("two\n"), "c2")
	repoCtx := testRepoContext(fsDir)

	ctx := withMissingGit(context.Background())
	_, err := ResolveCommits(ctx, repoCtx, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  c1,
		Commit2:  c2,
	})
	if err == nil {
		t.Fatalf("expected error when git is missing in PATH")
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
	}
	if !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("expected wrapped exec.ErrNotFound, got %v", err)
	}
	if strings.Contains(err.Error(), "no common ancestor found") {
		t.Errorf("missing git must not be reported as missing common ancestor: %q", err.Error())
	}
}

func TestResolveMergeBase_WorktreeWithBogusParentEnv(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	mainDir := initTestGitRepo(t)
	base := commitTestFile(t, mainDir, "base.txt", []byte("base\n"), "base")
	checkoutTestBranch(t, mainDir, "main", base, true)
	cMain := commitTestFile(t, mainDir, "main.txt", []byte("main\n"), "main commit")

	wtDir := addTestWorktree(t, mainDir, "feature", base)
	runTestGit(t, wtDir, "commit", "--allow-empty", "-m", "wt commit")
	cWt := runTestGit(t, wtDir, "rev-parse", "HEAD")

	bogusCtx := withBogusParentGitEnv(t, context.Background())

	ctx, err := OpenRepository(bogusCtx, wtDir)
	if err != nil {
		t.Fatalf("OpenRepository(worktree): %v", err)
	}
	resolved, err := ResolveCommits(bogusCtx, ctx, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  cMain,
		Commit2:  cWt,
	})
	if err != nil {
		t.Fatalf("ResolveCommits(ThreeDot) in worktree failed: %v", err)
	}
	if resolved.FromHash != base {
		t.Errorf("FromHash = %q, want base %s", resolved.FromHash, base)
	}
	if resolved.ToHash != cWt {
		t.Errorf("ToHash = %q, want %s", resolved.ToHash, cWt)
	}
}

type tagFixture struct {
	c1      string
	c2      string
	blobH   string
	treeH   string
	wantMap map[string][]string
}

func populateTagFixture(t *testing.T, dir string) tagFixture {
	t.Helper()
	ts := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	blobH := writeTestBlob(t, dir, []byte("hello tag world\n"))
	treeH := writeTestTree(t, dir, testTreeEntry{Mode: "100644", Type: "blob", Hash: blobH, Name: "hello.txt"})
	c1 := writeTestCommit(t, dir, treeH, "Test", "test@example.com", ts, "commit 1")
	c2 := writeTestCommit(t, dir, treeH, "Test", "test@example.com", ts.Add(time.Minute), "commit 2", c1)
	setTestRef(t, dir, "refs/heads/main", c2)
	setTestSymbolicRef(t, dir, "HEAD", "refs/heads/main")

	// Lightweight, annotated, nested, and chained tag-of-tag on c1.
	setTestRef(t, dir, "refs/tags/z-light", c1)
	annotC1 := writeTestTagObject(t, dir, "m-annot", c1, "commit", "annotated on c1")
	setTestRef(t, dir, "refs/tags/m-annot", annotC1)
	inner := writeTestTagObject(t, dir, "chain-inner", c1, "commit", "inner tag")
	outer := writeTestTagObject(t, dir, "a-chain", inner, "tag", "outer tag")
	setTestRef(t, dir, "refs/tags/a-chain", outer)
	setTestRef(t, dir, "refs/tags/release/v1.0.0", c1)
	nestedAnnot := writeTestTagObject(t, dir, "team/app/v2.0.0", c1, "commit", "nested annotated")
	setTestRef(t, dir, "refs/tags/team/app/v2.0.0", nestedAnnot)

	// Tag on c2.
	setTestRef(t, dir, "refs/tags/v2-light", c2)

	// Non-commit tags (lightweight and annotated pointing to blob and tree).
	setTestRef(t, dir, "refs/tags/blob-light", blobH)
	annotBlob := writeTestTagObject(t, dir, "blob-annot", blobH, "blob", "tag on blob")
	setTestRef(t, dir, "refs/tags/blob-annot", annotBlob)
	setTestRef(t, dir, "refs/tags/tree-light", treeH)
	annotTree := writeTestTagObject(t, dir, "tree-annot", treeH, "tree", "tag on tree")
	setTestRef(t, dir, "refs/tags/tree-annot", annotTree)

	return tagFixture{
		c1:    c1,
		c2:    c2,
		blobH: blobH,
		treeH: treeH,
		wantMap: map[string][]string{
			c1: {"a-chain", "m-annot", "release/v1.0.0", "team/app/v2.0.0", "z-light"},
			c2: {"v2-light"},
		},
	}
}

func TestCollectTagsForCommits_NilEmptyAndZeroTags(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	h := "1111111111111111111111111111111111111111"
	targets := map[string]struct{}{h: {}}

	if got := collectTagsForCommits(context.Background(), nil, targets); len(got) != 0 {
		t.Errorf("nil repoCtx returned %v, want empty map", got)
	}

	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "init")
	checkoutTestBranch(t, dir, "main", c1, true)
	gitDir := filepath.Join(dir, ".git")
	repoCtx := testRepoContext(dir)

	if got := collectTagsForCommits(context.Background(), repoCtx, nil); len(got) != 0 {
		t.Errorf("nil targetHashes returned %v, want empty map", got)
	}
	if got := collectTagsForCommits(context.Background(), repoCtx, map[string]struct{}{}); len(got) != 0 {
		t.Errorf("empty targetHashes returned %v, want empty map", got)
	}

	// Zero tags repo: git show-ref --tags -d exits 1 with empty stderr; handled cleanly (ok == true).
	cliMap, cliOK := collectTagsViaGitCLI(context.Background(), gitDir, map[string]struct{}{c1: {}})
	if !cliOK || len(cliMap) != 0 {
		t.Errorf("zero-tag collectTagsViaGitCLI = (%v, %v), want (empty, true)", cliMap, cliOK)
	}
	if got := collectTagsForCommits(context.Background(), repoCtx, map[string]struct{}{c1: {}}); len(got) != 0 {
		t.Errorf("zero-tag collectTagsForCommits = %v, want empty", got)
	}
	resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
	if err != nil {
		t.Fatalf("ResolveCommits failed: %v", err)
	}
	if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main)" {
		t.Errorf("FormatComparisonRange = %q, want %q", got, "Working Tree (main)")
	}
}

func TestCollectTagsForCommits_CLI(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)

	fsDir := initTestGitRepo(t)
	fsFix := populateTagFixture(t, fsDir)
	gitDir := filepath.Join(fsDir, ".git")
	repoCtx := testRepoContext(fsDir)

	t.Run("CLI resolves lightweight annotated chained nested and ignores non-commit tags", func(t *testing.T) {
		targets := map[string]struct{}{
			fsFix.c1: {},
			fsFix.c2: {},
		}
		got := collectTagsForCommits(context.Background(), repoCtx, targets)
		if !reflect.DeepEqual(got, fsFix.wantMap) {
			t.Fatalf("collectTagsForCommits = %v, want %v", got, fsFix.wantMap)
		}

		// FormatComparisonRange should pick the alphabetically first tag ("a-chain") on c1.
		opts := model.CommitOptions{
			SpecType:   model.CommitSpecTwoCommits,
			FromCommit: fsFix.c1,
			ToCommit:   fsFix.c2,
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		wantLabel := fsFix.c1[:7] + " (a-chain).." + fsFix.c2[:7] + " (v2-light)"
		if label := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); label != wantLabel {
			t.Errorf("FormatComparisonRange = %q, want %q", label, wantLabel)
		}
	})

	t.Run("missing git omits tags gracefully", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType:   model.CommitSpecTwoCommits,
			FromCommit: fsFix.c1,
			ToCommit:   fsFix.c2,
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}

		missingCtx := withMissingGit(context.Background())
		targets := map[string]struct{}{fsFix.c1: {}, fsFix.c2: {}}
		if got := collectTagsForCommits(missingCtx, repoCtx, targets); len(got) != 0 {
			t.Fatalf("expected empty map when git missing, got %v", got)
		}
		wantLabel := fsFix.c1[:7] + ".." + fsFix.c2[:7]
		if label := FormatComparisonRange(missingCtx, repoCtx, opts, resolved); label != wantLabel {
			t.Errorf("FormatComparisonRange = %q, want %q", label, wantLabel)
		}
	})

	t.Run("empty GitDir omits tags gracefully", func(t *testing.T) {
		targets := map[string]struct{}{fsFix.c1: {}, fsFix.c2: {}}
		if got := collectTagsForCommits(context.Background(), &RepositoryContext{}, targets); len(got) != 0 {
			t.Fatalf("expected empty map for empty GitDir, got %v", got)
		}
	})

	t.Run("collectTagsViaGitCLI returns false when git missing or gitDir invalid", func(t *testing.T) {
		badDir := t.TempDir()
		if got, ok := collectTagsViaGitCLI(context.Background(), badDir, map[string]struct{}{fsFix.c1: {}}); ok || got != nil {
			t.Errorf("invalid gitDir: got (%v, %v), want (nil, false)", got, ok)
		}

		missingCtx := withMissingGit(context.Background())
		if got, ok := collectTagsViaGitCLI(missingCtx, gitDir, map[string]struct{}{fsFix.c1: {}}); ok || got != nil {
			t.Errorf("missing git: got (%v, %v), want (nil, false)", got, ok)
		}
	})
}

func TestCollectTagsForCommits_PackedAndLooseOverride(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
	_ = commitTestFile(t, dir, "a.txt", []byte("two\n"), "commit 2")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")
	createTestAnnotatedTag(t, dir, "v1.0.0", c1, "packed original")
	createTestLightweightTag(t, dir, "stable", c1)

	runTestGit(t, dir, "pack-refs", "--all")
	// Re-create loose tag v1.0.0 pointing to c2, overriding packed ref pointing to c1.
	runTestGit(t, dir, "tag", "-f", "v1.0.0", c2)

	targets := map[string]struct{}{c1: {}, c2: {}}
	want := map[string][]string{
		c1: {"stable"},
		c2: {"v1.0.0"},
	}

	repoCtx := testRepoContext(dir)
	got := collectTagsForCommits(context.Background(), repoCtx, targets)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CLI packed+loose override = %v, want %v", got, want)
	}
}

func TestCollectTagsForCommits_WorktreeWithBogusParentEnv(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "a.txt", []byte("one\n"), "init")
	checkoutTestBranch(t, mainDir, "main", c1, true)
	createTestLightweightTag(t, mainDir, "a-packed", c1)
	createTestAnnotatedTag(t, mainDir, "b-annot", c1, "annotated in commondir")
	runTestGit(t, mainDir, "pack-refs", "--all")

	wtDir := addTestWorktree(t, mainDir, "wt-tags", c1)

	bogusCtx := withBogusParentGitEnv(t, context.Background())

	ctx, err := OpenRepository(bogusCtx, wtDir)
	if err != nil {
		t.Fatalf("OpenRepository(worktree): %v", err)
	}
	got := collectTagsForCommits(bogusCtx, ctx, map[string]struct{}{c1: {}})
	want := map[string][]string{
		c1: {"a-packed", "b-annot"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("worktree collectTagsForCommits = %v, want %v", got, want)
	}

	resolved, err := ResolveCommits(bogusCtx, ctx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
	if err != nil {
		t.Fatalf("ResolveCommits failed: %v", err)
	}
	if label := FormatComparisonRange(bogusCtx, ctx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); label != "Working Tree (wt-tags, a-packed)" {
		t.Errorf("FormatComparisonRange = %q, want %q", label, "Working Tree (wt-tags, a-packed)")
	}
}

func TestCollectTagsViaGitCLI_RefAndPeeledTagLookup(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "init")
	createTestAnnotatedTag(t, dir, "v1.0.0", c1, "annotated")
	gitDir := filepath.Join(dir, ".git")

	tagRefHash := runTestGit(t, dir, "rev-parse", "refs/tags/v1.0.0")
	got, ok := collectTagsViaGitCLI(context.Background(), gitDir, map[string]struct{}{c1: {}, tagRefHash: {}})
	if !ok {
		t.Fatalf("collectTagsViaGitCLI returned ok=false")
	}
	if !reflect.DeepEqual(got[c1], []string{"v1.0.0"}) {
		t.Errorf("got[c1] = %v, want [v1.0.0]", got[c1])
	}
	if !reflect.DeepEqual(got[tagRefHash], []string{"v1.0.0"}) {
		t.Errorf("got[tagRef] = %v, want [v1.0.0]", got[tagRefHash])
	}
}

func TestResolverCLI_ErrorContractAndDeduplication(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "base")
	c2 := commitTestFile(t, dir, "a.txt", []byte("2\n"), "tip")
	gitDir := filepath.Join(dir, ".git")
	repoCtx := testRepoContext(dir)

	t.Run("rev-parse exit 1 empty stderr reports revision not found", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "exit 1"), "git"))
		hash, err := resolveCommitHash(ctx, gitDir, "missing-ref")
		if hash != "" || err == nil {
			t.Fatalf("got (%q, %v), want (\"\", error)", hash, err)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "revision not found") {
			t.Errorf("error = %q, want substring %q", err.Error(), "revision not found")
		}
		var cmdErr *gitCommandError
		if errors.As(err, &cmdErr) {
			t.Errorf("expected revision not found message without wrapped *gitCommandError, got %v", err)
		}
	})

	t.Run("rev-parse exit 1 non-empty stderr wraps gitCommandError", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "echo 'fatal: corrupt ref' >&2\nexit 1"), "git"))
		hash, err := resolveCommitHash(ctx, gitDir, "corrupt-ref")
		if hash != "" || err == nil {
			t.Fatalf("got (%q, %v), want (\"\", error)", hash, err)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		if strings.Contains(err.Error(), "revision not found") {
			t.Errorf("error = %q, must not contain %q", err.Error(), "revision not found")
		}
		if !strings.Contains(err.Error(), "fatal: corrupt ref") {
			t.Errorf("error = %q, want stderr substring %q", err.Error(), "fatal: corrupt ref")
		}
		var cmdErr *gitCommandError
		if !errors.As(err, &cmdErr) {
			t.Errorf("expected wrapped *gitCommandError, got %T: %v", err, err)
		}
	})

	t.Run("merge-base exit 1 empty stderr returns empty string", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "exit 1"), "git"))
		base, err := resolveMergeBase(ctx, gitDir, c1, c2)
		if err != nil || base != "" {
			t.Fatalf("got (%q, %v), want (\"\", nil)", base, err)
		}
	})

	t.Run("merge-base exit 1 non-empty stderr returns runtime error", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "echo 'fatal-ish' >&2\nexit 1"), "git"))
		base, err := resolveMergeBase(ctx, gitDir, c1, c2)
		if base != "" || err == nil {
			t.Fatalf("got (%q, %v), want (\"\", error)", base, err)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
	})

	t.Run("merge-base exit 128 returns runtime error", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "exit 128"), "git"))
		base, err := resolveMergeBase(ctx, gitDir, c1, c2)
		if base != "" || err == nil {
			t.Fatalf("got (%q, %v), want (\"\", error)", base, err)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}
	})

	t.Run("merge-base non-hash stdout returns runtime error", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "echo 'not-a-hash'"), "git"))
		base, err := resolveMergeBase(ctx, gitDir, c1, c2)
		if base != "" || err == nil || !strings.Contains(err.Error(), "unexpected git merge-base output") {
			t.Fatalf("got (%q, %v), want unexpected output error", base, err)
		}
	})

	t.Run("show-ref exit 1 non-empty stderr degrades to empty tags", func(t *testing.T) {
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, "echo 'error' >&2\nexit 1"), "git"))
		got, ok := collectTagsViaGitCLI(ctx, gitDir, map[string]struct{}{c1: {}})
		if ok || got != nil {
			t.Fatalf("got (%v, %v), want (nil, false)", got, ok)
		}
		if tags := collectTagsForCommits(ctx, repoCtx, map[string]struct{}{c1: {}}); len(tags) != 0 {
			t.Fatalf("collectTagsForCommits = %v, want empty map", tags)
		}
	})

	t.Run("show-ref deduplicates identical hash and tag name", func(t *testing.T) {
		body := fmt.Sprintf("printf '%%s refs/tags/v1.0.0\\n%%s refs/tags/v1.0.0^{}\\n' %s %s", c1, c1)
		ctx := withFakeGitBin(context.Background(), filepath.Join(writeFakeGitScript(t, body), "git"))
		got, ok := collectTagsViaGitCLI(ctx, gitDir, map[string]struct{}{c1: {}})
		if !ok {
			t.Fatalf("collectTagsViaGitCLI returned ok=false")
		}
		if !reflect.DeepEqual(got[c1], []string{"v1.0.0"}) {
			t.Fatalf("got[c1] = %v, want [v1.0.0]", got[c1])
		}
	})
}

func TestResolverCLI_BareRepoWithBogusParentEnv(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	srcDir := initTestGitRepo(t)
	base := commitTestFile(t, srcDir, "a.txt", []byte("base\n"), "base")
	checkoutTestBranch(t, srcDir, "feat", base, true)
	c1 := commitTestFile(t, srcDir, "a.txt", []byte("feat\n"), "feat")
	createTestAnnotatedTag(t, srcDir, "v1.0.0", base, "base tag")
	createTestLightweightTag(t, srcDir, "v1.1.0", c1)

	bareDir := filepath.Join(t.TempDir(), "repo.git")
	runTestGit(t, "", "clone", "--bare", srcDir, bareDir)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	bareCtx, err := OpenRepository(bogusCtx, bareDir)
	if err != nil {
		t.Fatalf("OpenRepository(bareDir): %v", err)
	}
	gotBase, err := resolveMergeBase(bogusCtx, bareCtx.GitDir, c1, base)
	if err != nil || gotBase != base {
		t.Fatalf("resolveMergeBase(bare) = (%q, %v), want %s", gotBase, err, base)
	}
	tags := collectTagsForCommits(bogusCtx, bareCtx, map[string]struct{}{base: {}, c1: {}})
	if !reflect.DeepEqual(tags[base], []string{"v1.0.0"}) {
		t.Errorf("tags[base] = %v, want [v1.0.0]", tags[base])
	}
	if !reflect.DeepEqual(tags[c1], []string{"v1.1.0"}) {
		t.Errorf("tags[c1] = %v, want [v1.1.0]", tags[c1])
	}
}

func TestResolveCommits_HeadHashAndCommit1HashReuse(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	base := commitTestFile(t, dir, "base.txt", []byte("base\n"), "base")
	runTestGit(t, dir, "checkout", "-b", "branch-a")
	c1 := commitTestFile(t, dir, "a.txt", []byte("a\n"), "c1")
	createTestLightweightTag(t, dir, "v1-a", c1)
	runTestGit(t, dir, "checkout", "main")
	c2 := commitTestFile(t, dir, "b.txt", []byte("b\n"), "c2")

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	if repoCtx.HeadHash != c2 {
		t.Fatalf("OpenRepository HeadHash = %q, want %q", repoCtx.HeadHash, c2)
	}

	opts := model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  "v1-a",
		Commit2:  "HEAD",
	}
	resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
	if err != nil {
		t.Fatalf("ResolveCommits(ThreeDot): %v", err)
	}
	if resolved.FromHash != base || resolved.ToHash != c2 || resolved.Commit1Hash != c1 {
		t.Fatalf("unexpected resolved: %+v (want base=%s to=%s c1=%s)", resolved, base, c2, c1)
	}

	// Empty, invalid non-hex, and zero HeadHash fall back cleanly for manually constructed RepositoryContext.
	for name, badHead := range map[string]string{
		"empty":   "",
		"non-hex": "not-a-valid-hash",
		"zero":    strings.Repeat("0", 40),
	} {
		manualCtx := testRepoContext(dir)
		manualCtx.HeadHash = badHead
		resolvedManual, err := ResolveCommits(context.Background(), manualCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits(manualCtx/%s): %v", name, err)
		}
		if !reflect.DeepEqual(resolvedManual, resolved) {
			t.Fatalf("manualCtx/%s resolved = %+v, want %+v", name, resolvedManual, resolved)
		}
	}

	// FormatComparisonRange uses resolved.Commit1Hash even without a repoCtx.
	labelNoRepo := FormatComparisonRange(context.Background(), nil, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  c1,
		Commit2:  "HEAD",
	}, resolved)
	wantNoRepo := shortCommitHash(c1) + "...HEAD (" + shortCommitHash(c2) + ")"
	if labelNoRepo != wantNoRepo {
		t.Errorf("FormatComparisonRange(nil) = %q, want %q", labelNoRepo, wantNoRepo)
	}

	// Uppercase and surrounding-whitespace HeadHash / Commit1Hash normalize cleanly without fallback errors.
	normCtx := testRepoContext(dir)
	normCtx.HeadHash = "  " + strings.ToUpper(c2) + "  "
	resolvedNorm, err := ResolveCommits(context.Background(), normCtx, opts)
	if err != nil {
		t.Fatalf("ResolveCommits(normCtx): %v", err)
	}
	if !reflect.DeepEqual(resolvedNorm, resolved) {
		t.Fatalf("normCtx resolved = %+v, want %+v", resolvedNorm, resolved)
	}
	resolvedNormC1 := *resolved
	resolvedNormC1.Commit1Hash = "  " + strings.ToUpper(c1) + "  "
	if got := FormatComparisonRange(context.Background(), nil, model.CommitOptions{
		SpecType: model.CommitSpecThreeDot,
		Commit1:  c1,
		Commit2:  "HEAD",
	}, &resolvedNormC1); got != wantNoRepo {
		t.Errorf("FormatComparisonRange(normC1) = %q, want %q", got, wantNoRepo)
	}

	// Empty, invalid non-hex, and zero Commit1Hash fall back to resolving opts.Commit1 via git CLI.
	for name, badC1 := range map[string]string{
		"empty":   "",
		"non-hex": "not-a-valid-hash",
		"zero":    strings.Repeat("0", 40),
	} {
		resolvedFallback := *resolved
		resolvedFallback.Commit1Hash = badC1
		labelFallback := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  c1,
			Commit2:  "HEAD",
		}, &resolvedFallback)
		if !strings.HasPrefix(labelFallback, shortCommitHash(c1)+" (v1-a)...") {
			t.Errorf("FormatComparisonRange(fallback/%s) = %q, want prefix %q", name, labelFallback, shortCommitHash(c1)+" (v1-a)...")
		}
	}
}

func TestStartup_GitInvocationDeduplication(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "base.txt", []byte("base\n"), "base")
	runTestGit(t, dir, "checkout", "-b", "branch-a")
	_ = commitTestFile(t, dir, "a.txt", []byte("a\n"), "c1")
	runTestGit(t, dir, "checkout", "main")
	_ = commitTestFile(t, dir, "b.txt", []byte("b\n"), "c2")

	bareDir := filepath.Join(t.TempDir(), "bare.git")
	runTestGit(t, "", "clone", "--bare", dir, bareDir)

	logFile := filepath.Join(t.TempDir(), "git-calls.log")
	ctx := withFakeGitScript(t, context.Background(), fmt.Sprintf(`printf '%%s\n' "$*" >> %q
exec "$REAL_GIT" "$@"`, logFile))

	readCalls := func(t *testing.T) []string {
		t.Helper()
		raw, err := os.ReadFile(logFile)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			t.Fatalf("read git call log: %v", err)
		}
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" {
			return nil
		}
		return strings.Split(trimmed, "\n")
	}
	resetCalls := func(t *testing.T) {
		t.Helper()
		if err := os.Remove(logFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove git call log: %v", err)
		}
	}

	t.Run("working tree startup calls", func(t *testing.T) {
		resetCalls(t)
		repoCtx, err := OpenRepository(ctx, dir)
		if err != nil {
			t.Fatalf("OpenRepository: %v", err)
		}
		if calls := readCalls(t); len(calls) != 3 {
			t.Fatalf("OpenRepository(WT) spawned %d git calls, want 3:\n%s", len(calls), strings.Join(calls, "\n"))
		}

		resetCalls(t)
		resolved, err := ResolveCommits(ctx, repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits(WT): %v", err)
		}
		if calls := readCalls(t); len(calls) != 0 {
			t.Fatalf("ResolveCommits(WT) spawned %d git calls, want 0:\n%s", len(calls), strings.Join(calls, "\n"))
		}

		p1, err := NewFileDiffProvider(resolved, repoCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}
		defer func() { _ = p1.Close() }()
		p2, err := NewFileBlameProvider(resolved, repoCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider: %v", err)
		}
		defer func() { _ = p2.Close() }()
		p3, err := NewFileLogProvider(resolved, repoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("NewFileLogProvider: %v", err)
		}
		defer func() { _ = p3.Close() }()
		p4, err := NewRiskProvider(resolved, repoCtx, RiskOptions{})
		if err != nil {
			t.Fatalf("NewRiskProvider: %v", err)
		}
		defer func() { _ = p4.Close() }()
		p5, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
		if err != nil {
			t.Fatalf("NewCommitDiffProvider: %v", err)
		}
		defer func() { _ = p5.Close() }()

		if calls := readCalls(t); len(calls) != 0 {
			t.Fatalf("provider constructors spawned %d git calls, want 0:\n%s", len(calls), strings.Join(calls, "\n"))
		}
	})

	t.Run("bare repo startup calls", func(t *testing.T) {
		resetCalls(t)
		bareCtx, err := OpenRepository(ctx, bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare): %v", err)
		}
		if calls := readCalls(t); len(calls) != 2 {
			t.Fatalf("OpenRepository(bare) spawned %d git calls, want 2:\n%s", len(calls), strings.Join(calls, "\n"))
		}

		resetCalls(t)
		resolved, err := ResolveCommits(ctx, bareCtx, model.CommitOptions{
			SpecType:   model.CommitSpecCommitToHead,
			FromCommit: "HEAD",
		})
		if err != nil {
			t.Fatalf("ResolveCommits(HEAD..HEAD): %v", err)
		}
		if calls := readCalls(t); len(calls) != 0 {
			t.Fatalf("ResolveCommits(HEAD..HEAD) spawned %d git calls, want 0:\n%s", len(calls), strings.Join(calls, "\n"))
		}
		p, err := NewFileDiffProvider(resolved, bareCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}
		defer func() { _ = p.Close() }()
		if calls := readCalls(t); len(calls) != 0 {
			t.Fatalf("NewFileDiffProvider spawned %d git calls, want 0:\n%s", len(calls), strings.Join(calls, "\n"))
		}
	})

	t.Run("three-dot FormatComparisonRange skips rev-parse", func(t *testing.T) {
		repoCtx, err := OpenRepository(ctx, dir)
		if err != nil {
			t.Fatalf("OpenRepository: %v", err)
		}
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  "branch-a",
			Commit2:  "HEAD",
		}
		resetCalls(t)
		resolved, err := ResolveCommits(ctx, repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits(ThreeDot): %v", err)
		}
		if calls := readCalls(t); len(calls) != 2 {
			t.Fatalf("ResolveCommits(ThreeDot with Commit2=HEAD) spawned %d git calls, want 2 (rev-parse branch-a + merge-base):\n%s", len(calls), strings.Join(calls, "\n"))
		} else {
			if !strings.Contains(calls[0], "rev-parse") || strings.Contains(calls[0], "HEAD") {
				t.Errorf("unexpected first call for ThreeDot ResolveCommits: %s", calls[0])
			}
			if !strings.Contains(calls[1], "merge-base") {
				t.Errorf("unexpected second call for ThreeDot ResolveCommits: %s", calls[1])
			}
		}

		resetCalls(t)
		_ = FormatComparisonRange(ctx, repoCtx, opts, resolved)
		calls := readCalls(t)
		if len(calls) != 2 {
			t.Fatalf("FormatComparisonRange spawned %d git calls, want 2 (symbolic-ref + show-ref):\n%s", len(calls), strings.Join(calls, "\n"))
		}
		for _, c := range calls {
			if strings.Contains(c, "rev-parse") {
				t.Errorf("FormatComparisonRange unexpectedly called rev-parse: %s", c)
			}
		}
	})
}

func TestResolveCommits_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	c2 := commitTestFile(t, dir, "a.txt", []byte("1\n2\n"), "c2")
	createTestLightweightTag(t, dir, "v1.0.0", c1)

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}
	uncachedCtx := testRepoContext(dir)

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), testBaseTime())
	defer deadlineCancel()

	cases := []struct {
		name    string
		ctx     context.Context
		repoCtx *RepositoryContext
		opts    model.CommitOptions
		wantErr error
	}{
		{
			name:    "working tree cached HeadHash canceled",
			ctx:     canceledCtx,
			repoCtx: repoCtx,
			opts:    model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			wantErr: context.Canceled,
		},
		{
			name:    "working tree uncached deadline exceeded",
			ctx:     deadlineCtx,
			repoCtx: uncachedCtx,
			opts:    model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			wantErr: context.DeadlineExceeded,
		},
		{
			name:    "commit to head canceled",
			ctx:     canceledCtx,
			repoCtx: repoCtx,
			opts:    model.CommitOptions{SpecType: model.CommitSpecCommitToHead, FromCommit: c1},
			wantErr: context.Canceled,
		},
		{
			name:    "three-dot canceled",
			ctx:     canceledCtx,
			repoCtx: repoCtx,
			opts:    model.CommitOptions{SpecType: model.CommitSpecThreeDot, Commit1: c1, Commit2: c2},
			wantErr: context.Canceled,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ResolveCommits(tc.ctx, tc.repoCtx, tc.opts)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				t.Fatalf("expected raw context error, not ExitCodeError: %v", err)
			}
		})
	}

	t.Run("nil context succeeds", func(t *testing.T) {
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		res, err := ResolveCommits(nil, repoCtx, model.CommitOptions{SpecType: model.CommitSpecCommitToHead, FromCommit: c1})
		if err != nil {
			t.Fatalf("ResolveCommits(nil): %v", err)
		}
		if res.FromHash != c1 || res.ToHash != c2 {
			t.Errorf("got %+v, want from=%s to=%s", res, c1, c2)
		}
	})

	t.Run("resolveMergeBase canceled including identical hashes", func(t *testing.T) {
		if _, err := resolveMergeBase(canceledCtx, repoCtx.GitDir, c1, c1); !errors.Is(err, context.Canceled) {
			t.Fatalf("identical hashes got err=%v, want context.Canceled", err)
		} else {
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
			}
		}
		if _, err := resolveMergeBase(deadlineCtx, repoCtx.GitDir, c1, c2); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("distinct hashes got err=%v, want context.DeadlineExceeded", err)
		} else {
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
			}
		}
	})

	t.Run("FormatComparisonRange canceled degrades gracefully and nil ctx succeeds", func(t *testing.T) {
		resolved := &ResolvedCommits{FromHash: c1, ToHash: c2, HeadHash: c2}
		opts := model.CommitOptions{SpecType: model.CommitSpecTwoDot, FromCommit: c1[:7], ToCommit: "HEAD"}

		gotCanceled := FormatComparisonRange(canceledCtx, repoCtx, opts, resolved)
		wantCanceled := c1[:7] + "..HEAD (" + c2[:7] + ")"
		if gotCanceled != wantCanceled {
			t.Errorf("canceled FormatComparisonRange = %q, want %q", gotCanceled, wantCanceled)
		}

		threeDotOpts := model.CommitOptions{SpecType: model.CommitSpecThreeDot, Commit1: "main", Commit2: c2[:7]}
		threeDotResolved := &ResolvedCommits{FromHash: c1, ToHash: c2, HeadHash: c2}
		gotThreeDotCanceled := FormatComparisonRange(canceledCtx, repoCtx, threeDotOpts, threeDotResolved)
		wantThreeDotCanceled := "main..." + c2[:7]
		if gotThreeDotCanceled != wantThreeDotCanceled {
			t.Errorf("canceled ThreeDot FormatComparisonRange = %q, want %q", gotThreeDotCanceled, wantThreeDotCanceled)
		}

		//nolint:staticcheck // intentionally verifying nil ctx normalization
		gotNil := FormatComparisonRange(nil, repoCtx, opts, resolved)
		if !strings.Contains(gotNil, "v1.0.0") {
			t.Errorf("nil ctx FormatComparisonRange = %q, expected tag v1.0.0 annotation", gotNil)
		}
	})
}

func TestResolver_MidCommandCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	c2 := commitTestFile(t, dir, "a.txt", []byte("1\n2\n"), "c2")
	gitDir := filepath.Join(dir, ".git")

	cases := []struct {
		name     string
		matchArg string
		invokeFn func(ctx context.Context) error
	}{
		{
			name:     "resolveCommitHash",
			matchArg: "rev-parse",
			invokeFn: func(ctx context.Context) error {
				_, err := resolveCommitHash(ctx, gitDir, c1)
				return err
			},
		},
		{
			name:     "resolveMergeBase",
			matchArg: "merge-base",
			invokeFn: func(ctx context.Context) error {
				_, err := resolveMergeBase(ctx, gitDir, c1, c2)
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			readyFile := filepath.Join(t.TempDir(), "ready")
			baseCtx := withFakeGitScript(t, context.Background(), fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = %q ]; then
    : > %q
    exec sleep 30
  fi
done
exec "$REAL_GIT" "$@"
`, tc.matchArg, readyFile))

			ctx, cancel := context.WithCancel(baseCtx)
			defer cancel()

			errCh := make(chan error, 1)
			go func() {
				errCh <- tc.invokeFn(ctx)
			}()

			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(readyFile); err == nil {
					break
				}
				if time.Now().After(deadline) {
					cancel()
					select {
					case <-errCh:
					case <-time.After(2 * time.Second):
					}
					t.Fatalf("timed out waiting for fake git on %s", tc.matchArg)
				}
				time.Sleep(10 * time.Millisecond)
			}

			cancel()

			select {
			case err := <-errCh:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got err=%v, want context.Canceled", err)
				}
				var exitErr *model.ExitCodeError
				if errors.As(err, &exitErr) {
					t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("timed out waiting for %s to cancel", tc.name)
			}
		})
	}
}

func BenchmarkMergeBase_CLI(b *testing.B) {
	requireGitCLI(b)
	dir := initTestGitRepo(b)

	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	blob := writeTestBlob(b, dir, []byte("bench\n"))
	tree := writeTestTree(b, dir, testTreeEntry{Mode: "100644", Type: "blob", Hash: blob, Name: "f.txt"})

	var prev string
	for i := 0; i < 250; i++ {
		var parents []string
		if prev != "" {
			parents = []string{prev}
		}
		prev = writeTestCommit(b, dir, tree, "Test", "test@example.com", ts.Add(time.Duration(i)*time.Minute), fmt.Sprintf("base-%d", i), parents...)
	}
	base := prev

	c1 := base
	c2 := base
	for i := 0; i < 15; i++ {
		c1 = writeTestCommit(b, dir, tree, "Test", "test@example.com", ts.Add(time.Duration(300+i)*time.Minute), fmt.Sprintf("a-%d", i), c1)
		c2 = writeTestCommit(b, dir, tree, "Test", "test@example.com", ts.Add(time.Duration(400+i)*time.Minute), fmt.Sprintf("b-%d", i), c2)
	}
	setTestRef(b, dir, "refs/heads/main", c1)
	setTestRef(b, dir, "refs/heads/feature", c2)

	gitDir := filepath.Join(dir, ".git")
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		got, err := resolveMergeBase(context.Background(), gitDir, c1, c2)
		if err != nil || got != base {
			b.Fatalf("CLI merge-base failed: got=%q err=%v want=%s", got, err, base)
		}
	}
}

func BenchmarkCollectTags_CLI(b *testing.B) {
	requireGitCLI(b)
	dir := initTestGitRepo(b)

	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	blob := writeTestBlob(b, dir, []byte("bench tags\n"))
	tree := writeTestTree(b, dir, testTreeEntry{Mode: "100644", Type: "blob", Hash: blob, Name: "f.txt"})

	const numTags = 250
	commits := make([]string, numTags)
	for i := 0; i < numTags; i++ {
		var parents []string
		if i > 0 {
			parents = []string{commits[i-1]}
		}
		commits[i] = writeTestCommit(b, dir, tree, "Test", "test@example.com", ts.Add(time.Duration(i)*time.Minute), fmt.Sprintf("c-%d", i), parents...)
		tagName := fmt.Sprintf("v0.%d.0", i)
		tagHash := writeTestTagObject(b, dir, tagName, commits[i], "commit", "release "+tagName)
		setTestRef(b, dir, "refs/tags/"+tagName, tagHash)
	}
	setTestRef(b, dir, "refs/heads/main", commits[numTags-1])
	runTestGit(b, dir, "pack-refs", "--all")

	gitDir := filepath.Join(dir, ".git")
	targets := map[string]struct{}{
		commits[0]:         {},
		commits[numTags/2]: {},
		commits[numTags-1]: {},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, ok := collectTagsViaGitCLI(context.Background(), gitDir, targets)
		if !ok || len(got) != len(targets) {
			b.Fatalf("CLI collectTags failed: ok=%v len=%d want=%d", ok, len(got), len(targets))
		}
	}
}
