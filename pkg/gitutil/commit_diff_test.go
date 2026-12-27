package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type testSig struct {
	Name  string
	Email string
	When  time.Time
}

func initTempRepoClean(t *testing.T) (string, string) {
	t.Helper()
	return initTestGitRepo(t), ""
}

func writeRepoFile(t *testing.T, repoRoot, relPath string, content []byte) {
	t.Helper()
	fullPath := filepath.Join(repoRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, content, 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", fullPath, err)
	}
}

func commitFiles(
	t *testing.T,
	_ string,
	repoRoot string,
	adds map[string][]byte,
	deletes []string,
	msg string,
	author testSig,
	allowEmpty bool,
) string {
	t.Helper()
	for rel, content := range adds {
		stageTestFile(t, repoRoot, rel, content)
	}
	for _, rel := range deletes {
		deleteAndStageTestFile(t, repoRoot, rel)
	}
	_ = allowEmpty
	treeHash := runTestGit(t, repoRoot, "write-tree")
	var parents []string
	if head := tryRevParseHEAD(repoRoot); head != "" {
		parents = append(parents, head)
	}
	h := writeTestCommit(t, repoRoot, treeHash, author.Name, author.Email, author.When, msg, parents...)
	setTestRef(t, repoRoot, "HEAD", h)
	return h
}

func collectLeafNodes(root *model.TreeNode) map[string]*model.TreeNode {
	leaves := make(map[string]*model.TreeNode)
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if !n.IsDir {
			leaves[n.Path] = n
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return leaves
}

func assertAllDirsExpanded(t *testing.T, n *model.TreeNode) {
	t.Helper()
	if n == nil {
		return
	}
	if n.IsDir {
		if !n.Expanded {
			t.Errorf("expected directory %q (depth %d) to be expanded", n.Path, n.Depth)
		}
		if n.Status != model.FileStatusUnknown {
			t.Errorf("expected directory %q status to be empty, got %q", n.Path, n.Status)
		}
		if n.IsBinary {
			t.Errorf("expected directory %q IsBinary to be false", n.Path)
		}
	}
	for _, ch := range n.Children {
		assertAllDirsExpanded(t, ch)
	}
}

func assertRuntimeErrorContains(t *testing.T, err error, wantSub string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected runtime error containing %q, got nil", wantSub)
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), wantSub) {
		t.Errorf("expected error containing %q, got %q", wantSub, err.Error())
	}
}

func TestNewCommitDiffProvider_ValidationAndLazyOpen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		repoCtx *RepositoryContext
	}{
		{name: "nil context", repoCtx: nil},
		{name: "empty gitDir", repoCtx: &RepositoryContext{}},
		{name: "whitespace gitDir", repoCtx: &RepositoryContext{GitDir: "   \t  "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewCommitDiffProvider(tc.repoCtx, CommitDiffOptions{})
			if p != nil {
				t.Errorf("expected nil provider, got %+v", p)
			}
			assertRuntimeErrorContains(t, err, "repository context with git directory is required")
		})
	}

	t.Run("lazy open defers repository access and applies defaults", func(t *testing.T) {
		nonRepo := filepath.Join(t.TempDir(), "does-not-exist")
		p, err := NewCommitDiffProvider(&RepositoryContext{RepoRoot: nonRepo, GitDir: nonRepo}, CommitDiffOptions{
			MaxFiles: -1,
			DiffOpts: FileDiffOptions{
				ContextLines: 0,
				MaxFileBytes: -10,
				MaxDiffLines: 0,
			},
		})
		if err != nil {
			t.Fatalf("expected lazy constructor to succeed on non-repo path, got %v", err)
		}
		if p.opts.MaxFiles != DefaultMaxCommitDrillFiles {
			t.Errorf("expected default MaxFiles %d, got %d", DefaultMaxCommitDrillFiles, p.opts.MaxFiles)
		}
		if p.opts.DiffOpts.ContextLines != DefaultDiffContextLines {
			t.Errorf("expected default ContextLines %d, got %d", DefaultDiffContextLines, p.opts.DiffOpts.ContextLines)
		}
		if p.opts.DiffOpts.MaxFileBytes != DefaultMaxDiffFileBytes {
			t.Errorf("expected default MaxFileBytes %d, got %d", DefaultMaxDiffFileBytes, p.opts.DiffOpts.MaxFileBytes)
		}
		if p.opts.DiffOpts.MaxDiffLines != DefaultMaxDiffLines {
			t.Errorf("expected default MaxDiffLines %d, got %d", DefaultMaxDiffLines, p.opts.DiffOpts.MaxDiffLines)
		}

		dummyHash := strings.Repeat("a", 40)
		_, err = p.LoadCommitFiles(dummyHash)
		if err == nil {
			t.Fatalf("expected LoadCommitFiles to fail on non-repo path")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
		}

		_, err = p.LoadCommitFilePatch(dummyHash, "README.md")
		if err == nil {
			t.Fatalf("expected LoadCommitFilePatch to fail on non-repo path")
		}
	})
}

func TestCommitDiffProvider_NormalCommit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 3, 2, 15, 30, 0, 0, time.UTC)
	author1 := testSig{Name: "Alice", Email: "alice@example.com", When: t1}
	author2 := testSig{Name: "Bob", Email: "bob@example.com", When: t2}

	commitFiles(t, repo, dir, map[string][]byte{
		"README.md":        []byte("line1\nline2\n"),
		"unchanged.txt":    []byte("stay\n"),
		"pkg/a/mod.go":     []byte("package a\nvar x = 1\n"),
		"pkg/b/del.go":     []byte("package b\n// remove me\n// line 3\n"),
		"pkg/bin/keep.bin": {0x00, 0x01, 0x02, 0x03},
	}, nil, "initial commit", author1, false)

	c2Msg := "feat: update files\n\nDetailed body line 1.\nDetailed body line 2.\n"
	c2 := commitFiles(t, repo, dir, map[string][]byte{
		"README.md":       []byte("line1\nline2-mod\nline3\n"),
		"pkg/a/mod.go":    []byte("package a\nvar x = 2\n"),
		"pkg/a/add.go":    []byte("package a\nfunc New() {}\n"),
		"pkg/bin/new.bin": {0x89, 'P', 'N', 'G', 0x00, 0x0d, 0x0a},
	}, []string{"pkg/b/del.go"}, c2Msg, author2, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(c2)
	if err != nil {
		t.Fatalf("LoadCommitFiles failed: %v", err)
	}

	if report.IsMerge {
		t.Errorf("expected IsMerge=false")
	}
	if report.ParentCount != 1 {
		t.Errorf("expected ParentCount=1, got %d", report.ParentCount)
	}
	if report.Truncated {
		t.Errorf("expected Truncated=false")
	}
	if report.TotalMatched != 5 {
		t.Errorf("expected TotalMatched=5, got %d", report.TotalMatched)
	}
	if report.Message != "" {
		t.Errorf("expected empty message, got %q", report.Message)
	}
	if report.Commit.Hash != c2 {
		t.Errorf("expected Hash %s, got %s", c2, report.Commit.Hash)
	}
	if report.Commit.ShortHash != c2[:7] {
		t.Errorf("expected ShortHash %s, got %s", c2[:7], report.Commit.ShortHash)
	}
	if report.Commit.AuthorName != "Bob" || report.Commit.AuthorEmail != "bob@example.com" {
		t.Errorf("unexpected author: %+v", report.Commit)
	}
	if !report.Commit.Date.Equal(t2) {
		t.Errorf("expected date %v, got %v", t2, report.Commit.Date)
	}
	if report.Commit.Message != c2Msg {
		t.Errorf("expected message %q, got %q", c2Msg, report.Commit.Message)
	}

	if report.Tree == nil || report.Tree.Root == nil {
		t.Fatalf("expected non-nil tree report")
	}
	assertAllDirsExpanded(t, report.Tree.Root)

	leaves := collectLeafNodes(report.Tree.Root)
	wantLeaves := map[string]struct {
		status   model.FileChangeStatus
		isBinary bool
		added    int
		deleted  int
	}{
		"README.md":       {status: model.FileStatusModified, added: 2, deleted: 1},
		"pkg/a/mod.go":    {status: model.FileStatusModified, added: 1, deleted: 1},
		"pkg/a/add.go":    {status: model.FileStatusAdded, added: 2, deleted: 0},
		"pkg/b/del.go":    {status: model.FileStatusDeleted, added: 0, deleted: 3},
		"pkg/bin/new.bin": {status: model.FileStatusAdded, isBinary: true, added: 0, deleted: 0},
	}
	if len(leaves) != len(wantLeaves) {
		t.Fatalf("expected %d leaves, got %d (%v)", len(wantLeaves), len(leaves), leaves)
	}
	for path, want := range wantLeaves {
		got, ok := leaves[path]
		if !ok {
			t.Errorf("missing leaf %q", path)
			continue
		}
		if got.Status != want.status || got.IsBinary != want.isBinary || got.Added != want.added || got.Deleted != want.deleted {
			t.Errorf("leaf %q = {Status:%q IsBinary:%v Added:%d Deleted:%d}, want %+v",
				path, got.Status, got.IsBinary, got.Added, got.Deleted, want)
		}
	}

	// Verify LoadCommitFilePatch for added, modified, deleted, unchanged files.
	addPatch, err := p.LoadCommitFilePatch(c2, "pkg/a/add.go")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch add failed: %v", err)
	}
	if !strings.Contains(addPatch.Diff, "+func New() {}") || !strings.Contains(addPatch.Diff, "--- /dev/null") {
		t.Errorf("unexpected add patch: %q", addPatch.Diff)
	}

	modPatch, err := p.LoadCommitFilePatch(c2, "pkg/a/mod.go")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch mod failed: %v", err)
	}
	if !strings.Contains(modPatch.Diff, "-var x = 1") || !strings.Contains(modPatch.Diff, "+var x = 2") || !strings.Contains(modPatch.Diff, "@@") {
		t.Errorf("unexpected mod patch: %q", modPatch.Diff)
	}

	delPatch, err := p.LoadCommitFilePatch(c2, "pkg/b/del.go")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch del failed: %v", err)
	}
	if !strings.Contains(delPatch.Diff, "-// remove me") || !strings.Contains(delPatch.Diff, "+++ /dev/null") {
		t.Errorf("unexpected del patch: %q", delPatch.Diff)
	}

	unchangedPatch, err := p.LoadCommitFilePatch(c2, "unchanged.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch unchanged failed: %v", err)
	}
	if unchangedPatch.Diff != "" || unchangedPatch.Message != "No textual changes" {
		t.Errorf("unexpected unchanged patch: %+v", unchangedPatch)
	}
}

func TestCommitDiffProvider_RootCommit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	author := testSig{Name: "Rooter", Email: "root@example.com", When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	rootHash := commitFiles(t, repo, dir, map[string][]byte{
		"README.md":       []byte("hello\nworld\n"),
		"src/app/main.go": []byte("package main\nfunc main() {}\n// end"),
		"assets/logo.bin": {0x00, 0xff, 0x10, 0x00},
	}, nil, "root commit", author, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(rootHash)
	if err != nil {
		t.Fatalf("LoadCommitFiles(root) failed: %v", err)
	}
	if report.IsMerge {
		t.Errorf("expected IsMerge=false for root commit")
	}
	if report.ParentCount != 0 {
		t.Errorf("expected ParentCount=0 for root commit, got %d", report.ParentCount)
	}
	if report.TotalMatched != 3 {
		t.Errorf("expected TotalMatched=3, got %d", report.TotalMatched)
	}
	assertAllDirsExpanded(t, report.Tree.Root)

	leaves := collectLeafNodes(report.Tree.Root)
	for path, node := range leaves {
		if node.Status != model.FileStatusAdded {
			t.Errorf("root commit leaf %q expected status A, got %q", path, node.Status)
		}
		if node.Deleted != 0 {
			t.Errorf("root commit leaf %q expected Deleted=0, got %d", path, node.Deleted)
		}
	}
	if leaves["README.md"].Added != 2 {
		t.Errorf("README.md Added = %d, want 2", leaves["README.md"].Added)
	}
	if leaves["src/app/main.go"].Added != 3 {
		t.Errorf("src/app/main.go Added = %d, want 3", leaves["src/app/main.go"].Added)
	}
	if !leaves["assets/logo.bin"].IsBinary || leaves["assets/logo.bin"].Added != 0 {
		t.Errorf("assets/logo.bin unexpected: %+v", leaves["assets/logo.bin"])
	}

	patch, err := p.LoadCommitFilePatch(rootHash, "src/app/main.go")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(root, src/app/main.go) failed: %v", err)
	}
	if !strings.Contains(patch.Diff, "--- /dev/null") || !strings.Contains(patch.Diff, "+package main") || !strings.Contains(patch.Diff, "+// end") {
		t.Errorf("unexpected root patch: %q", patch.Diff)
	}

	binPatch, err := p.LoadCommitFilePatch(rootHash, "assets/logo.bin")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(root, bin) failed: %v", err)
	}
	if !binPatch.IsBinary || binPatch.Diff != "" || !strings.Contains(binPatch.Message, "Binary") {
		t.Errorf("unexpected root binary patch: %+v", binPatch)
	}
}

func storeCommitDiffBlob(t *testing.T, dir string, data []byte) string {
	t.Helper()
	return writeTestBlob(t, dir, data)
}

func storeFlatTree(t *testing.T, dir string, entries []testTreeEntry) string {
	t.Helper()
	return writeTestTree(t, dir, entries...)
}

func storeCommit(t *testing.T, dir string, treeHash string, parents []string, msg string, sig testSig) string {
	t.Helper()
	return writeTestCommit(t, dir, treeHash, sig.Name, sig.Email, sig.When, msg, parents...)
}

func TestCommitDiffProvider_MergeCommit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Merger", Email: "merge@example.com", When: time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)}

	baseBlob := storeCommitDiffBlob(t, dir, []byte("base\n"))
	mainBlob := storeCommitDiffBlob(t, dir, []byte("main line\n"))
	sideBlob := storeCommitDiffBlob(t, dir, []byte("side line 1\nside line 2\n"))
	baseModBlob := storeCommitDiffBlob(t, dir, []byte("base\nmodified on side\n"))

	baseTree := storeFlatTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
	})
	mainTree := storeFlatTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
		{Name: "main.txt", Mode: "100644", Type: "blob", Hash: mainBlob},
	})
	sideTree := storeFlatTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseModBlob},
		{Name: "side.txt", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	mergeTree := storeFlatTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseModBlob},
		{Name: "main.txt", Mode: "100644", Type: "blob", Hash: mainBlob},
		{Name: "side.txt", Mode: "100644", Type: "blob", Hash: sideBlob},
	})

	baseHash := storeCommit(t, dir, baseTree, nil, "base", sig)
	mainHash := storeCommit(t, dir, mainTree, []string{baseHash}, "main commit", sig)
	sideHash := storeCommit(t, dir, sideTree, []string{baseHash}, "side commit", sig)
	mergeHash := storeCommit(t, dir, mergeTree, []string{mainHash, sideHash}, "merge side into main\n", sig)

	// Point HEAD to mergeHash so OpenRepository detects a non-empty repository.
	setTestRef(t, dir, "refs/heads/main", mergeHash)
	setTestSymbolicRef(t, dir, "HEAD", "refs/heads/main")

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(mergeHash)
	if err != nil {
		t.Fatalf("LoadCommitFiles(merge) failed: %v", err)
	}
	if !report.IsMerge {
		t.Errorf("expected IsMerge=true")
	}
	if report.ParentCount != 2 {
		t.Errorf("expected ParentCount=2, got %d", report.ParentCount)
	}
	if report.TotalMatched != 2 {
		t.Errorf("expected 2 entries diffed vs 1st parent (main), got %d", report.TotalMatched)
	}

	leaves := collectLeafNodes(report.Tree.Root)
	if _, exists := leaves["main.txt"]; exists {
		t.Errorf("did not expect main.txt in merge diff against 1st parent")
	}
	if side, ok := leaves["side.txt"]; !ok || side.Status != model.FileStatusAdded || side.Added != 2 {
		t.Errorf("unexpected side.txt leaf: %+v (ok=%v)", side, ok)
	}
	if base, ok := leaves["base.txt"]; !ok || base.Status != model.FileStatusModified || base.Added != 1 {
		t.Errorf("unexpected base.txt leaf: %+v (ok=%v)", base, ok)
	}

	sidePatch, err := p.LoadCommitFilePatch(mergeHash, "side.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(merge, side.txt) failed: %v", err)
	}
	if !strings.Contains(sidePatch.Diff, "+side line 1") {
		t.Errorf("unexpected side patch: %q", sidePatch.Diff)
	}

	mainPatch, err := p.LoadCommitFilePatch(mergeHash, "main.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(merge, main.txt) failed: %v", err)
	}
	if mainPatch.Diff != "" || mainPatch.Message != "No textual changes" {
		t.Errorf("unexpected main patch on merge commit: %+v", mainPatch)
	}
}

func TestCommitDiffProvider_BinaryFiles(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Bin", Email: "bin@example.com", When: time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)}

	commitFiles(t, repo, dir, map[string][]byte{
		"bin_mod.dat": {0x00, 0x01, 0x02, 0x03},
		"bin_del.dat": {0x00, 0x09, 0x08, 0x07},
	}, nil, "add initial binaries", sig, false)

	c2 := commitFiles(t, repo, dir, map[string][]byte{
		"bin_mod.dat": {0x00, 0xaa, 0xbb, 0xcc, 0xdd},
		"bin_add.dat": {0x89, 0x50, 0x4e, 0x47, 0x00, 0x00},
	}, []string{"bin_del.dat"}, "add/mod/del binaries", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(c2)
	if err != nil {
		t.Fatalf("LoadCommitFiles failed: %v", err)
	}

	leaves := collectLeafNodes(report.Tree.Root)
	want := map[string]model.FileChangeStatus{
		"bin_add.dat": model.FileStatusAdded,
		"bin_mod.dat": model.FileStatusModified,
		"bin_del.dat": model.FileStatusDeleted,
	}
	for path, wantStatus := range want {
		leaf, ok := leaves[path]
		if !ok {
			t.Fatalf("missing binary leaf %q", path)
		}
		if !leaf.IsBinary || leaf.Status != wantStatus || leaf.Added != 0 || leaf.Deleted != 0 {
			t.Errorf("leaf %q = %+v, want IsBinary=true Status=%q Added=0 Deleted=0", path, leaf, wantStatus)
		}

		patch, err := p.LoadCommitFilePatch(c2, path)
		if err != nil {
			t.Fatalf("LoadCommitFilePatch(%q) failed: %v", path, err)
		}
		if !patch.IsBinary || patch.Diff != "" || patch.Message != "Binary file (diff unavailable)" {
			t.Errorf("patch %q = %+v, want binary unavailable", path, patch)
		}
	}
}

func TestCommitDiffProvider_RenameMoveSplit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Mover", Email: "mover@example.com", When: time.Date(2026, 4, 3, 10, 0, 0, 0, time.UTC)}
	content := []byte("alpha\nbeta\ngamma\n")

	_ = commitFiles(t, repo, dir, map[string][]byte{
		"old/moved.txt": content,
	}, nil, "add old file", sig, false)

	c2Hash := commitFiles(t, repo, dir, map[string][]byte{
		"new/moved.txt": content,
	}, []string{"old/moved.txt"}, "move file", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(c2Hash)
	if err != nil {
		t.Fatalf("LoadCommitFiles failed: %v", err)
	}
	leaves := collectLeafNodes(report.Tree.Root)
	if oldNode, ok := leaves["old/moved.txt"]; !ok || oldNode.Status != model.FileStatusDeleted || oldNode.Deleted != 3 || oldNode.Added != 0 {
		t.Errorf("unexpected old/moved.txt leaf: %+v (ok=%v)", oldNode, ok)
	}
	if newNode, ok := leaves["new/moved.txt"]; !ok || newNode.Status != model.FileStatusAdded || newNode.Added != 3 || newNode.Deleted != 0 {
		t.Errorf("unexpected new/moved.txt leaf: %+v (ok=%v)", newNode, ok)
	}
}

func TestCommitDiffProvider_MaxFilesTruncation(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Cap", Email: "cap@example.com", When: time.Date(2026, 4, 4, 10, 0, 0, 0, time.UTC)}

	adds := make(map[string][]byte)
	for i := 0; i < 5; i++ {
		adds[fmt.Sprintf("file_%d.txt", i)] = []byte("line\n")
	}
	h := commitFiles(t, repo, dir, adds, nil, "five files", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{MaxFiles: 2})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(h)
	if err != nil {
		t.Fatalf("LoadCommitFiles failed: %v", err)
	}
	if !report.Truncated {
		t.Errorf("expected Truncated=true")
	}
	if report.TotalMatched != 5 {
		t.Errorf("expected TotalMatched=5, got %d", report.TotalMatched)
	}
	if report.Tree.Summary.TotalFiles != 2 {
		t.Errorf("expected 2 files in truncated tree, got %d", report.Tree.Summary.TotalFiles)
	}
	wantMsg := "Showing first 2 of 5 changed entries"
	if report.Message != wantMsg {
		t.Errorf("expected Message %q, got %q", wantMsg, report.Message)
	}
}

func TestCommitDiffProvider_EmptyCommit(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Empty", Email: "empty@example.com", When: time.Date(2026, 4, 5, 10, 0, 0, 0, time.UTC)}
	commitFiles(t, repo, dir, map[string][]byte{"a.txt": []byte("a\n")}, nil, "init", sig, false)
	emptyHash := commitFiles(t, repo, dir, nil, nil, "empty commit", sig, true)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(emptyHash)
	if err != nil {
		t.Fatalf("LoadCommitFiles(empty) failed: %v", err)
	}
	if report.TotalMatched != 0 || report.Truncated {
		t.Errorf("unexpected empty commit report: TotalMatched=%d Truncated=%v", report.TotalMatched, report.Truncated)
	}
	if report.Message != "No file changes in this commit" {
		t.Errorf("unexpected empty commit message: %q", report.Message)
	}
	if report.Tree.Summary.TotalFiles != 0 {
		t.Errorf("expected 0 files, got %d", report.Tree.Summary.TotalFiles)
	}
}

func TestDiffCommitsStream_StatusPropagation(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Stream", Email: "stream@example.com", When: time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC)}

	c1Hash := commitFiles(t, repo, dir, map[string][]byte{
		"mod.txt":     []byte("one\ntwo\n"),
		"del.txt":     []byte("bye\n"),
		"old/move.go": []byte("package p\nvar M = 1\n"),
		"bin_mod.bin": {0x00, 0x01, 0x02},
	}, nil, "base", sig, false)

	c2Hash := commitFiles(t, repo, dir, map[string][]byte{
		"mod.txt":     []byte("one\ntwo-changed\nthree\n"),
		"add.txt":     []byte("new\n"),
		"new/move.go": []byte("package p\nvar M = 1\n"),
		"bin_mod.bin": {0x00, 0x09, 0x08, 0x07},
	}, []string{"del.txt", "old/move.go"}, "changes", sig, false)

	got := make(map[string]model.FileDiff)
	err := DiffCommitsStream(context.Background(), testRepoContext(dir), c1Hash, c2Hash, DiffOptions{}, func(d model.FileDiff) error {
		got[d.Path] = d
		return nil
	})
	if err != nil {
		t.Fatalf("DiffCommitsStream failed: %v", err)
	}

	want := map[string]model.FileDiff{
		"add.txt":     {Path: "add.txt", Added: 1, Deleted: 0, Status: model.FileStatusAdded},
		"mod.txt":     {Path: "mod.txt", Added: 2, Deleted: 1, Status: model.FileStatusModified},
		"del.txt":     {Path: "del.txt", Added: 0, Deleted: 1, Status: model.FileStatusDeleted},
		"old/move.go": {Path: "old/move.go", Added: 0, Deleted: 2, Status: model.FileStatusDeleted},
		"new/move.go": {Path: "new/move.go", Added: 2, Deleted: 0, Status: model.FileStatusAdded},
		"bin_mod.bin": {Path: "bin_mod.bin", IsBinary: true, Status: model.FileStatusModified},
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d diffs, got %d: %+v", len(want), len(got), got)
	}
	for path, w := range want {
		g, ok := got[path]
		if !ok {
			t.Errorf("missing diff for %q", path)
			continue
		}
		if g != w {
			t.Errorf("diff %q = %+v, want %+v", path, g, w)
		}
	}
}

func TestCommitDiffProvider_ErrorCasesAndClose(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Err", Email: "err@example.com", When: time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC)}
	h := commitFiles(t, repo, dir, map[string][]byte{
		"pkg/file.go": []byte("package pkg\n"),
	}, nil, "init", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}

	// Invalid hashes
	for _, badHash := range []string{"", "   ", "not-a-hash", h[:7]} {
		t.Run("invalid_hash_"+badHash, func(t *testing.T) {
			_, err := p.LoadCommitFiles(badHash)
			assertRuntimeErrorContains(t, err, "invalid commit hash")
			_, err = p.LoadCommitFilePatch(badHash, "pkg/file.go")
			assertRuntimeErrorContains(t, err, "invalid commit hash")
		})
	}

	// Unknown valid SHA-1 hash
	unknownHash := strings.Repeat("f", 40)
	_, err = p.LoadCommitFiles(unknownHash)
	assertRuntimeErrorContains(t, err, "failed to load commit")
	_, err = p.LoadCommitFilePatch(unknownHash, "pkg/file.go")
	assertRuntimeErrorContains(t, err, "failed to load commit")

	// Empty / root / missing / directory paths in LoadCommitFilePatch
	for _, emptyPath := range []string{"", "   ", ".", "./", "/"} {
		patch, err := p.LoadCommitFilePatch(h, emptyPath)
		if err != nil {
			t.Fatalf("LoadCommitFilePatch(%q) unexpected err: %v", emptyPath, err)
		}
		if patch.Diff != "" || patch.Message != "No diff available for this path" {
			t.Errorf("LoadCommitFilePatch(%q) = %+v, want unavailable", emptyPath, patch)
		}
	}

	// Directory path in LoadCommitFilePatch
	for _, dirPath := range []string{"pkg", "pkg/"} {
		patch, err := p.LoadCommitFilePatch(h, dirPath)
		if err != nil {
			t.Fatalf("LoadCommitFilePatch(dir=%q) unexpected err: %v", dirPath, err)
		}
		if patch.Diff != "" || patch.Message != "No diff available for this path" {
			t.Errorf("LoadCommitFilePatch(dir=%q) = %+v, want unavailable", dirPath, patch)
		}
	}

	// Path traversal attempt never leaves the git tree
	outsidePath := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outsidePath, []byte("secret"), 0o644); err == nil {
		t.Cleanup(func() { _ = os.Remove(outsidePath) })
	}
	traversalPatch, err := p.LoadCommitFilePatch(h, "../secret.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(traversal) unexpected err: %v", err)
	}
	if traversalPatch.Diff != "" || traversalPatch.Message != "No diff available for this path" {
		t.Errorf("expected traversal path to be unavailable, got %+v", traversalPatch)
	}

	// Close is idempotent and rejects subsequent calls
	if err := p.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	_, err = p.LoadCommitFiles(h)
	assertRuntimeErrorContains(t, err, "commit diff provider is closed")
	_, err = p.LoadCommitFilePatch(h, "pkg/file.go")
	assertRuntimeErrorContains(t, err, "commit diff provider is closed")

	// Close before ever opening is also idempotent and rejects subsequent loads
	pUnopened, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider unopened failed: %v", err)
	}
	if err := pUnopened.Close(); err != nil {
		t.Fatalf("unopened first Close failed: %v", err)
	}
	if err := pUnopened.Close(); err != nil {
		t.Fatalf("unopened second Close failed: %v", err)
	}
	_, err = pUnopened.LoadCommitFiles(h)
	assertRuntimeErrorContains(t, err, "commit diff provider is closed")
}

func TestCommitDiffProvider_DiffOptsForwarding(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Opt", Email: "opt@example.com", When: time.Date(2026, 4, 8, 10, 0, 0, 0, time.UTC)}

	var baseLines, modLines []string
	for i := 1; i <= 20; i++ {
		baseLines = append(baseLines, fmt.Sprintf("line %02d", i))
		if i == 10 {
			modLines = append(modLines, "line 10 modified")
		} else {
			modLines = append(modLines, fmt.Sprintf("line %02d", i))
		}
	}
	largeContent := bytes.Repeat([]byte("abcdefghij\n"), 200) // 2200 bytes

	commitFiles(t, repo, dir, map[string][]byte{
		"context.txt": []byte(strings.Join(baseLines, "\n") + "\n"),
		"large.txt":   []byte("small\n"),
		"long.txt":    []byte("seed\n"),
	}, nil, "base", sig, false)

	c2 := commitFiles(t, repo, dir, map[string][]byte{
		"context.txt": []byte(strings.Join(modLines, "\n") + "\n"),
		"large.txt":   largeContent,
		"long.txt":    bytes.Repeat([]byte("added line\n"), 50),
	}, nil, "modify", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{
		DiffOpts: FileDiffOptions{
			ContextLines: 1,
			MaxFileBytes: 1024,
			MaxDiffLines: 10,
		},
	})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	// MaxFileBytes
	largePatch, err := p.LoadCommitFilePatch(c2, "large.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(large) failed: %v", err)
	}
	if !largePatch.Truncated || largePatch.Diff != "" || !strings.Contains(largePatch.Message, "File too large") {
		t.Errorf("unexpected large patch: %+v", largePatch)
	}

	// MaxDiffLines
	longPatch, err := p.LoadCommitFilePatch(c2, "long.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(long) failed: %v", err)
	}
	if !longPatch.Truncated || !strings.Contains(longPatch.Message, "diff truncated at 10 lines") {
		t.Errorf("unexpected long patch: %+v", longPatch)
	}
	if gotLines := len(strings.Split(longPatch.Diff, "\n")); gotLines != 10 {
		t.Errorf("expected 10 diff lines, got %d", gotLines)
	}

	// ContextLines = 1
	ctxPatch, err := p.LoadCommitFilePatch(c2, "context.txt")
	if err != nil {
		t.Fatalf("LoadCommitFilePatch(context) failed: %v", err)
	}
	// Verify the context lines inside the hunk body strictly match 1 before / 1 after.
	if !strings.Contains(ctxPatch.Diff, "\n line 09\n") || strings.Contains(ctxPatch.Diff, "\n line 08\n") {
		t.Errorf("expected 1 context line before change, got:\n%s", ctxPatch.Diff)
	}
	if !strings.Contains(ctxPatch.Diff, "\n line 11") || strings.Contains(ctxPatch.Diff, "\n line 12") {
		t.Errorf("expected 1 context line after change, got:\n%s", ctxPatch.Diff)
	}
}

func TestCommitDiffProvider_SpacesAndUnicodePaths(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "日本語", Email: "uni@example.com", When: time.Date(2026, 4, 9, 10, 0, 0, 0, time.UTC)}
	uniPath := "docs/日本語 ファイル.md"
	h := commitFiles(t, repo, dir, map[string][]byte{
		uniPath: []byte("こんにちは\n世界\n"),
	}, nil, "add unicode path", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	report, err := p.LoadCommitFiles(h)
	if err != nil {
		t.Fatalf("LoadCommitFiles failed: %v", err)
	}
	leaves := collectLeafNodes(report.Tree.Root)
	leaf, ok := leaves[uniPath]
	if !ok {
		t.Fatalf("missing unicode leaf %q in %v", uniPath, leaves)
	}
	if leaf.Status != model.FileStatusAdded || leaf.Added != 2 {
		t.Errorf("unexpected unicode leaf: %+v", leaf)
	}

	patch, err := p.LoadCommitFilePatch(h, uniPath)
	if err != nil {
		t.Fatalf("LoadCommitFilePatch failed: %v", err)
	}
	if !strings.Contains(patch.Diff, "+こんにちは") {
		t.Errorf("unexpected unicode patch: %q", patch.Diff)
	}
}

func TestCommitDiffProvider_ConcurrentRaceSafety(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Race", Email: "race@example.com", When: time.Date(2026, 4, 10, 10, 0, 0, 0, time.UTC)}

	rootHash := commitFiles(t, repo, dir, map[string][]byte{
		"a.txt":     []byte("line 1\nline 2\n"),
		"dir/b.txt": []byte("b1\nb2\n"),
	}, nil, "root", sig, false)

	c2Hash := commitFiles(t, repo, dir, map[string][]byte{
		"a.txt":     []byte("line 1\nline 2 mod\nline 3\n"),
		"dir/c.txt": []byte("c1\n"),
	}, []string{"dir/b.txt"}, "second", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 3; i++ {
				if _, err := p.LoadCommitFiles(rootHash); err != nil {
					errCh <- fmt.Errorf("g%d root files: %w", id, err)
					return
				}
				if _, err := p.LoadCommitFiles(c2Hash); err != nil {
					errCh <- fmt.Errorf("g%d c2 files: %w", id, err)
					return
				}
				if _, err := p.LoadCommitFilePatch(c2Hash, "a.txt"); err != nil {
					errCh <- fmt.Errorf("g%d a.txt patch: %w", id, err)
					return
				}
				if _, err := p.LoadCommitFilePatch(rootHash, "dir/b.txt"); err != nil {
					errCh <- fmt.Errorf("g%d b.txt patch: %w", id, err)
					return
				}
				if _, err := p.LoadCommitFiles("invalid"); err == nil {
					errCh <- fmt.Errorf("g%d expected error for invalid hash", id)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func TestCommitDiffProvider_LoadCommitFilePatchWithOptions_IgnoreWhitespace(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "WS", Email: "ws@example.com", When: time.Date(2026, 4, 11, 10, 0, 0, 0, time.UTC)}

	rootHash := commitFiles(t, repo, dir, map[string][]byte{
		"ws_only.go": []byte("func a() {\n\tfoo()\n}\n"),
		"mixed.go":   []byte("func b() {\n\tx := 1\n\ty := 2\n}\n"),
	}, nil, "root", sig, false)

	c2Hash := commitFiles(t, repo, dir, map[string][]byte{
		"ws_only.go": []byte("func a() {\r\n    foo()\r\n}\r\n"),
		"mixed.go":   []byte("func b() {\n    x := 1\n    y := 99\n}\n"),
	}, nil, "reformat and edit", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{
		DiffOpts: FileDiffOptions{ContextLines: 1},
	})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	// ws_only.go: normal has diff, ignoreWS has none.
	normalWS, err := p.LoadCommitFilePatch(c2Hash, "ws_only.go")
	if err != nil {
		t.Fatalf("normal ws_only: %v", err)
	}
	if normalWS.Diff == "" {
		t.Fatalf("expected normal diff for ws_only.go")
	}
	ignWS, err := p.LoadCommitFilePatchWithOptions(c2Hash, "ws_only.go", true)
	if err != nil {
		t.Fatalf("ignoreWS ws_only: %v", err)
	}
	if ignWS.Diff != "" || ignWS.Message != "No non-whitespace changes" {
		t.Errorf("unexpected ignoreWS patch for ws_only.go: %+v", ignWS)
	}

	// mixed.go: only logic change shown with original indentation and exact line numbers.
	ignMixed, err := p.LoadCommitFilePatchWithOptions(c2Hash, "mixed.go", true)
	if err != nil {
		t.Fatalf("ignoreWS mixed: %v", err)
	}
	if !strings.Contains(ignMixed.Diff, "-\ty := 2") || !strings.Contains(ignMixed.Diff, "+    y := 99") {
		t.Errorf("expected logic change with original indent, got:\n%s", ignMixed.Diff)
	}
	if strings.Contains(ignMixed.Diff, "-\tx := 1") || strings.Contains(ignMixed.Diff, "+    x := 1") {
		t.Errorf("whitespace-only line x := 1 should be hidden:\n%s", ignMixed.Diff)
	}

	// Root commit with ignoreWS still emits added lines cleanly.
	rootPatch, err := p.LoadCommitFilePatchWithOptions(rootHash, "mixed.go", true)
	if err != nil {
		t.Fatalf("root ignoreWS: %v", err)
	}
	if !strings.Contains(rootPatch.Diff, "+\tx := 1") || !strings.Contains(rootPatch.Diff, "+\ty := 2") {
		t.Errorf("unexpected root commit ignoreWS patch:\n%s", rootPatch.Diff)
	}
}

func TestCommitDiffProvider_LoadCommitFilePatchWithOptions_EdgeAndRace(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoClean(t)
	_ = repo
	sig := testSig{Name: "Edge", Email: "edge@example.com", When: time.Date(2026, 4, 12, 10, 0, 0, 0, time.UTC)}

	commitFiles(t, repo, dir, map[string][]byte{
		"deleted.go": []byte("package p\n\tvar x = 1\n"),
		"ws_only.go": []byte("package p\n\tvar y = 2\n"),
		"bin.dat":    {0x00, 0x01, 0x02, 0x03},
	}, nil, "base", sig, false)

	c2Hash := commitFiles(t, repo, dir, map[string][]byte{
		"ws_only.go": []byte("package p\r\n    var y = 2\r\n"),
		"bin.dat":    {0x00, 0x01, 0x02, 0xff},
	}, []string{"deleted.go"}, "del bin ws", sig, false)

	p, err := NewCommitDiffProvider(testRepoContext(dir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	t.Run("deleted file with ignoreWhitespace=true", func(t *testing.T) {
		patch, err := p.LoadCommitFilePatchWithOptions(c2Hash, "deleted.go", true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--- a/deleted.go", "+++ /dev/null", "-package p", "-\tvar x = 1"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("deleted file diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("binary file with ignoreWhitespace=true", func(t *testing.T) {
		patch, err := p.LoadCommitFilePatchWithOptions(c2Hash, "bin.dat", true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !patch.IsBinary || patch.Diff != "" || !strings.Contains(patch.Message, "Binary file") {
			t.Errorf("unexpected binary patch: %+v", patch)
		}
	})

	t.Run("invalid hashes and empty/dir paths with ignoreWhitespace=true", func(t *testing.T) {
		for _, badHash := range []string{"", "   ", "not-a-hash", c2Hash[:7]} {
			_, err := p.LoadCommitFilePatchWithOptions(badHash, "ws_only.go", true)
			assertRuntimeErrorContains(t, err, "invalid commit hash")
		}
		_, err := p.LoadCommitFilePatchWithOptions(strings.Repeat("e", 40), "ws_only.go", true)
		assertRuntimeErrorContains(t, err, "failed to load commit")

		for _, emptyPath := range []string{"", ".", "./", "/"} {
			patch, err := p.LoadCommitFilePatchWithOptions(c2Hash, emptyPath, true)
			if err != nil {
				t.Fatalf("%q: unexpected error: %v", emptyPath, err)
			}
			if patch.Diff != "" || patch.Message != "No diff available for this path" {
				t.Errorf("%q: unexpected patch %+v", emptyPath, patch)
			}
		}
	})

	t.Run("concurrent LoadCommitFilePatch and LoadCommitFilePatchWithOptions", func(t *testing.T) {
		var wg sync.WaitGroup
		errCh := make(chan error, 64)
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := 0; i < 3; i++ {
					normal, err := p.LoadCommitFilePatch(c2Hash, "ws_only.go")
					if err != nil {
						errCh <- fmt.Errorf("g%d normal: %w", id, err)
						return
					}
					if normal.Diff == "" {
						errCh <- fmt.Errorf("g%d expected normal diff", id)
						return
					}
					ign, err := p.LoadCommitFilePatchWithOptions(c2Hash, "ws_only.go", true)
					if err != nil {
						errCh <- fmt.Errorf("g%d ign: %w", id, err)
						return
					}
					if ign.Diff != "" || ign.Message != "No non-whitespace changes" {
						errCh <- fmt.Errorf("g%d unexpected ign patch: %+v", id, ign)
						return
					}
					if _, err := p.LoadCommitFilePatchWithOptions(c2Hash, "deleted.go", true); err != nil {
						errCh <- fmt.Errorf("g%d deleted: %w", id, err)
						return
					}
					if _, err := p.LoadCommitFilePatchWithOptions(c2Hash, "bin.dat", true); err != nil {
						errCh <- fmt.Errorf("g%d bin: %w", id, err)
						return
					}
				}
			}(g)
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Error(err)
		}
	})
}

func TestCommitDiffProvider_WorktreeBareAndCancel(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	cRoot := commitTestFile(t, mainDir, "base.txt", []byte("base1\nbase2\n"), "root")
	runTestGit(t, mainDir, "checkout", "-b", "feat")
	_ = commitTestFile(t, mainDir, "feat.txt", []byte("f1\nf2\n"), "feat")
	runTestGit(t, mainDir, "checkout", "main")
	_ = commitTestFile(t, mainDir, "main.txt", []byte("m1\n"), "main")
	runTestGit(t, mainDir, "merge", "--no-ff", "feat", "-m", "merge feat")
	cMerge := runTestGit(t, mainDir, "rev-parse", "HEAD")
	runTestGit(t, mainDir, "commit", "--allow-empty", "-m", "empty commit")
	cEmpty := runTestGit(t, mainDir, "rev-parse", "HEAD")

	bareDir := filepath.Join(t.TempDir(), "bare.git")
	runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
	wtDir := addTestWorktree(t, mainDir, "wt-cd", cMerge)

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"bare", bareDir},
		{"worktree", wtDir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoCtx, err := OpenRepository(context.Background(), tc.dir)
			if err != nil {
				t.Fatalf("OpenRepository(%s): %v", tc.name, err)
			}
			p, err := NewCommitDiffProvider(repoCtx, CommitDiffOptions{})
			if err != nil {
				t.Fatalf("NewCommitDiffProvider: %v", err)
			}
			defer func() { _ = p.Close() }()

			rootRep, err := p.LoadCommitFiles(cRoot)
			if err != nil {
				t.Fatalf("LoadCommitFiles(root): %v", err)
			}
			if rootRep.ParentCount != 0 || rootRep.IsMerge || rootRep.TotalMatched != 1 {
				t.Fatalf("root report unexpected: %+v", rootRep)
			}

			mergeRep, err := p.LoadCommitFiles(cMerge)
			if err != nil {
				t.Fatalf("LoadCommitFiles(merge): %v", err)
			}
			if !mergeRep.IsMerge || mergeRep.ParentCount != 2 || mergeRep.TotalMatched != 1 {
				t.Fatalf("merge report unexpected: %+v", mergeRep)
			}

			mergePatch, err := p.LoadCommitFilePatchWithOptions(cMerge, "feat.txt", false)
			if err != nil || !strings.Contains(mergePatch.Diff, "+f1") {
				t.Fatalf("merge patch = (%+v, %v), want +f1", mergePatch, err)
			}

			emptyRep, err := p.LoadCommitFiles(cEmpty)
			if err != nil || emptyRep.TotalMatched != 0 || emptyRep.Message != "No file changes in this commit" {
				t.Fatalf("empty report = (%+v, %v)", emptyRep, err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := p.LoadCommitFilesContext(ctx, cRoot); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context.Canceled, got %v", err)
			}
		})
	}
}

func TestCommitDiffProvider_MessageWithControlCharsAndSpoofedDiff(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	_ = commitTestFile(t, mainDir, "a.txt", []byte("one\n"), "init")
	msg := "title\x1fpart2\n\x1e:100644 100644 0000000 0000000 A\tspoof.txt\n99\t0\tspoof.txt"
	if err := os.WriteFile(filepath.Join(mainDir, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, mainDir, "add", "a.txt")
	runTestGit(t, mainDir, "commit", "-m", msg)
	cHash := runTestGit(t, mainDir, "rev-parse", "HEAD")

	p, err := NewCommitDiffProvider(testRepoContext(mainDir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadCommitFiles(cHash)
	if err != nil {
		t.Fatalf("LoadCommitFiles: %v", err)
	}
	if rep.TotalMatched != 1 {
		t.Fatalf("TotalMatched = %d, want 1 (tree=%+v)", rep.TotalMatched, rep.Tree)
	}
	if !strings.Contains(rep.Commit.Message, "\x1fpart2") || !strings.Contains(rep.Commit.Message, "\x1e:100644") {
		t.Fatalf("Commit.Message corrupted: %q", rep.Commit.Message)
	}
}

func TestCommitDiffProvider_RejectsNonCommitHashesAndCanceledContext(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "base.txt", []byte("hello\n"), "init")
	blobHash := runTestGit(t, mainDir, "rev-parse", c1+":base.txt")
	treeHash := runTestGit(t, mainDir, "rev-parse", c1+"^{tree}")

	p, err := NewCommitDiffProvider(testRepoContext(mainDir), CommitDiffOptions{})
	if err != nil {
		t.Fatalf("NewCommitDiffProvider: %v", err)
	}
	defer func() { _ = p.Close() }()

	for _, tc := range []struct{ name, hash string }{
		{"blob", blobHash},
		{"tree", treeHash},
	} {
		if _, err := p.LoadCommitFilePatchWithOptions(tc.hash, "base.txt", false); err == nil {
			t.Errorf("expected error for %s hash %s, got nil", tc.name, tc.hash)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.LoadCommitFilePatchWithOptionsContext(ctx, c1, "base.txt", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
