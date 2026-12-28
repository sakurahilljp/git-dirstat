package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestDiffWorkingTreeStream_AllStatus(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	commitTestFile(t, dir, "unmodified.txt", []byte("line1\nline2\n"), "c1")
	commitTestFile(t, dir, "modified.txt", []byte("line1\nline2\n"), "c2")
	commitTestFile(t, dir, "modified_staged.txt", []byte("line1\nline2\n"), "c3")
	headHash := commitTestFile(t, dir, "deleted.txt", []byte("line1\nline2\n"), "c4")

	// modify unstaged
	if err := os.WriteFile(filepath.Join(dir, "modified.txt"), []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// modify staged
	stageTestFile(t, dir, "modified_staged.txt", []byte("line1\nline2\nline3\n"))

	// delete
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}

	// untracked (should be ignored)
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("line1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// added to index
	stageTestFile(t, dir, "added.txt", []byte("line1\nline2\n"))

	pf := filter.NewPathFilter("", nil)

	var diffs []model.FileDiff
	err := DiffWorkingTreeStream(context.Background(), testRepoContext(dir), headHash, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
		diffs = append(diffs, d)
		return nil
	})
	if err != nil {
		t.Fatalf("DiffWorkingTreeStream failed: %v", err)
	}

	foundModified := false
	foundModifiedStaged := false
	foundAdded := false
	foundDeleted := false

	for _, d := range diffs {
		if d.Path == "modified.txt" {
			foundModified = true
			if d.Added != 1 || d.Deleted != 0 {
				t.Errorf("modified.txt: want +1 -0, got +%d -%d", d.Added, d.Deleted)
			}
		}
		if d.Path == "modified_staged.txt" {
			foundModifiedStaged = true
			if d.Added != 1 || d.Deleted != 0 {
				t.Errorf("modified_staged.txt: want +1 -0, got +%d -%d", d.Added, d.Deleted)
			}
		}
		if d.Path == "added.txt" {
			foundAdded = true
			if d.Added != 2 || d.Deleted != 0 {
				t.Errorf("added.txt: want +2 -0, got +%d -%d", d.Added, d.Deleted)
			}
		}
		if d.Path == "deleted.txt" {
			foundDeleted = true
			if d.Added != 0 || d.Deleted != 2 {
				t.Errorf("deleted.txt: want +0 -2, got +%d -%d", d.Added, d.Deleted)
			}
		}
	}

	if !foundModified {
		t.Errorf("modified.txt not found in diffs")
	}
	if !foundModifiedStaged {
		t.Errorf("modified_staged.txt not found in diffs")
	}
	if !foundAdded {
		t.Errorf("added.txt not found in diffs")
	}
	if !foundDeleted {
		t.Errorf("deleted.txt not found in diffs")
	}
}

func setupParallelWorkingTreeRepo(t *testing.T) (string, string, map[string]model.FileDiff) {
	t.Helper()

	dir := initTestGitRepo(t)

	writeFile := func(relPath string, content []byte) {
		t.Helper()
		fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatalf("failed to mkdir for %s: %v", relPath, err)
		}
		if err := os.WriteFile(fullPath, content, 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", relPath, err)
		}
	}

	writeAndStage := func(relPath string, content []byte) {
		t.Helper()
		stageTestFile(t, dir, relPath, content)
	}

	removeFile := func(relPath string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(relPath))); err != nil {
			t.Fatalf("failed to remove %s: %v", relPath, err)
		}
	}

	largeBinA := append(bytes.Repeat([]byte{0x00, 0x11, 0x22, 0x33}, 4096), 0xAA)
	largeBinB := append(bytes.Repeat([]byte{0x00, 0x11, 0x22, 0x33}, 4096), 0xBB)

	initialFiles := map[string][]byte{
		// Root files
		"root_mod.txt": []byte("root1\nroot2\n"),
		"root_del.txt": []byte("bye1\nbye2\nbye3\n"),
		"root_unm.txt": []byte("same\n"),

		// Nested text files - modified unstaged
		"src/app/core/engine.go":     []byte("package core\n\nfunc Run() {}\n"),
		"src/app/core/config.go":     []byte("package core\n\nvar Debug = false\n"),
		"src/app/core/state.go":      []byte("package core\n\ntype State struct{}\n"),
		"src/app/handlers/http.go":   []byte("package handlers\n\nfunc Serve() {}\n"),
		"src/app/handlers/health.go": []byte("package handlers\n\nfunc Ping() {}\n"),
		"src/pkg/util/strings.go":    []byte("package util\n\nfunc Trim(s string) string { return s }\n"),

		// Nested text files - modified staged
		"src/app/core/metrics.go":    []byte("package core\n\nfunc Inc() {}\n"),
		"src/app/handlers/auth.go":   []byte("package handlers\n\nfunc Auth() {}\n"),
		"src/pkg/util/paths.go":      []byte("package util\n\nfunc Clean(s string) string { return s }\n"),
		"docs/guides/api/v1/auth.md": []byte("# Auth\n\nold\n"),

		// Nested text file - staged then modified again unstaged
		"src/app/core/pipeline.go": []byte("one\ntwo\n"),

		// Nested text files - deleted
		"src/app/core/legacy.go":      []byte("line1\nline2\nline3\nline4\n"),
		"src/app/handlers/old.go":     []byte("old1\nold2\n"),
		"src/pkg/util/deprecated.go":  []byte("dep1\n"),
		"docs/guides/api/v0/intro.md": []byte("# v0\nintro\n"),

		// Nested text files - unmodified
		"src/app/core/types.go":      []byte("package core\n"),
		"src/app/handlers/common.go": []byte("package handlers\n"),
		"src/pkg/util/consts.go":     []byte("package util\n"),
		"docs/guides/api/v1/faq.md":  []byte("# FAQ\n"),

		// Nested binary files
		"assets/images/icons/same_size.bin": []byte{0x00, 0x01, 0x02, 0x03},
		"assets/images/icons/diff_size.bin": []byte{0x00, 0x01, 0x02, 0x03},
		"assets/images/icons/large.bin":     largeBinA,
		"assets/images/icons/staged.bin":    []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0x01},
		"assets/images/icons/deleted.bin":   []byte{0x7F, 0x45, 0x4C, 0x46, 0x00, 0x02},
		"assets/images/icons/unmod.bin":     []byte{0x00, 0xFF, 0xFE, 0xFD},
		"assets/conv/text_to_bin.dat":       []byte("plain text line\n"),
		"assets/conv/bin_to_text.dat":       []byte{0x00, 0x01, 0x02, 0x03},
	}

	for i := 0; i < 6; i++ {
		initialFiles[fmt.Sprintf("src/app/core/sub/worker_%d.txt", i)] = []byte("alpha\nbeta\n")
	}

	for relPath, content := range initialFiles {
		writeFile(relPath, content)
	}
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "initial nested tree")
	headHash := runTestGit(t, dir, "rev-parse", "HEAD")

	expected := map[string]model.FileDiff{}

	// Root modifications
	writeFile("root_mod.txt", []byte("root1\nroot2\nroot3\n"))
	expected["root_mod.txt"] = model.FileDiff{Path: "root_mod.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified}
	removeFile("root_del.txt")
	expected["root_del.txt"] = model.FileDiff{Path: "root_del.txt", Added: 0, Deleted: 3, Status: model.FileStatusDeleted}
	writeAndStage("root_add.txt", []byte("a\nb\n"))
	expected["root_add.txt"] = model.FileDiff{Path: "root_add.txt", Added: 2, Deleted: 0, Status: model.FileStatusAdded}

	// Modified unstaged text files
	writeFile("src/app/core/engine.go", []byte("package core\n\nfunc Run() {\n\t// run\n}\n"))
	expected["src/app/core/engine.go"] = model.FileDiff{Path: "src/app/core/engine.go", Added: 3, Deleted: 1, Status: model.FileStatusModified}
	writeFile("src/app/core/config.go", []byte("package core\n\nvar Debug = true\n"))
	expected["src/app/core/config.go"] = model.FileDiff{Path: "src/app/core/config.go", Added: 1, Deleted: 1, Status: model.FileStatusModified}
	writeFile("src/app/core/state.go", []byte("package core\n\ntype State struct{}\n// extra\n"))
	expected["src/app/core/state.go"] = model.FileDiff{Path: "src/app/core/state.go", Added: 1, Deleted: 0, Status: model.FileStatusModified}
	writeFile("src/app/handlers/http.go", []byte("package handlers\n\nfunc Serve() {}\n// v2\n// v3\n"))
	expected["src/app/handlers/http.go"] = model.FileDiff{Path: "src/app/handlers/http.go", Added: 2, Deleted: 0, Status: model.FileStatusModified}
	writeFile("src/app/handlers/health.go", []byte("package handlers\n"))
	expected["src/app/handlers/health.go"] = model.FileDiff{Path: "src/app/handlers/health.go", Added: 0, Deleted: 2, Status: model.FileStatusModified}
	writeFile("src/pkg/util/strings.go", []byte("package util\n\nfunc Trim(s string) string { return s }\n// helper\n"))
	expected["src/pkg/util/strings.go"] = model.FileDiff{Path: "src/pkg/util/strings.go", Added: 1, Deleted: 0, Status: model.FileStatusModified}

	for i := 0; i < 6; i++ {
		relPath := fmt.Sprintf("src/app/core/sub/worker_%d.txt", i)
		writeFile(relPath, []byte("alpha\nbeta\ngamma\ndelta\n"))
		expected[relPath] = model.FileDiff{Path: relPath, Added: 2, Deleted: 0, Status: model.FileStatusModified}
	}

	// Modified staged text files
	writeAndStage("src/app/core/metrics.go", []byte("package core\n\nfunc Inc() {}\nfunc Dec() {}\n"))
	expected["src/app/core/metrics.go"] = model.FileDiff{Path: "src/app/core/metrics.go", Added: 1, Deleted: 0, Status: model.FileStatusModified}
	writeAndStage("src/app/handlers/auth.go", []byte("package handlers\n\nfunc Auth() {}\nfunc Logout() {}\n"))
	expected["src/app/handlers/auth.go"] = model.FileDiff{Path: "src/app/handlers/auth.go", Added: 1, Deleted: 0, Status: model.FileStatusModified}
	writeAndStage("src/pkg/util/paths.go", []byte("package util\n\nfunc Clean(s string) string { return s }\nfunc Join() {}\n"))
	expected["src/pkg/util/paths.go"] = model.FileDiff{Path: "src/pkg/util/paths.go", Added: 1, Deleted: 0, Status: model.FileStatusModified}
	writeAndStage("docs/guides/api/v1/auth.md", []byte("# Auth\n\nnew1\nnew2\n"))
	expected["docs/guides/api/v1/auth.md"] = model.FileDiff{Path: "docs/guides/api/v1/auth.md", Added: 2, Deleted: 1, Status: model.FileStatusModified}

	// Staged then further modified unstaged
	writeAndStage("src/app/core/pipeline.go", []byte("one\ntwo\nthree\n"))
	writeFile("src/app/core/pipeline.go", []byte("one\ntwo\nthree\nfour\n"))
	expected["src/app/core/pipeline.go"] = model.FileDiff{Path: "src/app/core/pipeline.go", Added: 2, Deleted: 0, Status: model.FileStatusModified}

	// Added staged text files
	writeAndStage("src/app/core/new_core.go", []byte("package core\n// new\n"))
	expected["src/app/core/new_core.go"] = model.FileDiff{Path: "src/app/core/new_core.go", Added: 2, Deleted: 0, Status: model.FileStatusAdded}
	writeAndStage("src/app/handlers/new_handler.go", []byte("package handlers\n// a\n// b\n"))
	expected["src/app/handlers/new_handler.go"] = model.FileDiff{Path: "src/app/handlers/new_handler.go", Added: 3, Deleted: 0, Status: model.FileStatusAdded}
	writeAndStage("src/pkg/util/new_util.go", []byte("package util\n"))
	expected["src/pkg/util/new_util.go"] = model.FileDiff{Path: "src/pkg/util/new_util.go", Added: 1, Deleted: 0, Status: model.FileStatusAdded}

	// Deleted text files
	removeFile("src/app/core/legacy.go")
	expected["src/app/core/legacy.go"] = model.FileDiff{Path: "src/app/core/legacy.go", Added: 0, Deleted: 4, Status: model.FileStatusDeleted}
	removeFile("src/app/handlers/old.go")
	expected["src/app/handlers/old.go"] = model.FileDiff{Path: "src/app/handlers/old.go", Added: 0, Deleted: 2, Status: model.FileStatusDeleted}
	removeFile("src/pkg/util/deprecated.go")
	expected["src/pkg/util/deprecated.go"] = model.FileDiff{Path: "src/pkg/util/deprecated.go", Added: 0, Deleted: 1, Status: model.FileStatusDeleted}
	removeFile("docs/guides/api/v0/intro.md")
	expected["docs/guides/api/v0/intro.md"] = model.FileDiff{Path: "docs/guides/api/v0/intro.md", Added: 0, Deleted: 2, Status: model.FileStatusDeleted}

	// Untracked nested text files (must be excluded)
	writeFile("src/app/core/untracked.txt", []byte("ignore me\n"))
	writeFile("docs/guides/api/v1/untracked.md", []byte("ignore me too\n"))
	writeFile("assets/images/icons/untracked.bin", []byte{0x00, 0x09, 0x08})

	// Binary file changes
	writeFile("assets/images/icons/same_size.bin", []byte{0x00, 0x01, 0xFF, 0xFE})
	expected["assets/images/icons/same_size.bin"] = model.FileDiff{Path: "assets/images/icons/same_size.bin", IsBinary: true, Status: model.FileStatusModified}
	writeFile("assets/images/icons/diff_size.bin", []byte{0x00, 0x01, 0x02, 0x03, 0x04, 0x05})
	expected["assets/images/icons/diff_size.bin"] = model.FileDiff{Path: "assets/images/icons/diff_size.bin", IsBinary: true, Status: model.FileStatusModified}
	writeFile("assets/images/icons/large.bin", largeBinB)
	expected["assets/images/icons/large.bin"] = model.FileDiff{Path: "assets/images/icons/large.bin", IsBinary: true, Status: model.FileStatusModified}
	writeAndStage("assets/images/icons/staged.bin", []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0xFF})
	expected["assets/images/icons/staged.bin"] = model.FileDiff{Path: "assets/images/icons/staged.bin", IsBinary: true, Status: model.FileStatusModified}
	writeAndStage("assets/images/icons/added.bin", []byte{0x00, 0xDE, 0xAD, 0xBE, 0xEF})
	expected["assets/images/icons/added.bin"] = model.FileDiff{Path: "assets/images/icons/added.bin", IsBinary: true, Status: model.FileStatusAdded}
	removeFile("assets/images/icons/deleted.bin")
	expected["assets/images/icons/deleted.bin"] = model.FileDiff{Path: "assets/images/icons/deleted.bin", IsBinary: true, Status: model.FileStatusDeleted}
	writeFile("assets/conv/text_to_bin.dat", []byte{0x00, 0x01, 0x02, 0x03})
	expected["assets/conv/text_to_bin.dat"] = model.FileDiff{Path: "assets/conv/text_to_bin.dat", IsBinary: true, Status: model.FileStatusModified}
	writeFile("assets/conv/bin_to_text.dat", []byte("now plain text\n"))
	expected["assets/conv/bin_to_text.dat"] = model.FileDiff{Path: "assets/conv/bin_to_text.dat", IsBinary: true, Status: model.FileStatusModified}

	return dir, headHash, expected
}

func collectWorkingTreeDiffsMap(t *testing.T, repoCtx *RepositoryContext, headHash string, opts DiffOptions) map[string]model.FileDiff {
	t.Helper()
	got := make(map[string]model.FileDiff)
	err := DiffWorkingTreeStream(context.Background(), repoCtx, headHash, opts, func(d model.FileDiff) error {
		if prev, exists := got[d.Path]; exists {
			t.Errorf("duplicate diff emitted for %s: prev=%+v, new=%+v", d.Path, prev, d)
		}
		got[d.Path] = d
		return nil
	})
	if err != nil {
		t.Fatalf("DiffWorkingTreeStream failed: %v", err)
	}
	return got
}

func TestDiffWorkingTreeStream_Consistency(t *testing.T) {
	t.Parallel()
	dir, headHash, expected := setupParallelWorkingTreeRepo(t)
	repoCtx := testRepoContext(dir)

	t.Run("stream", func(t *testing.T) {
		got := collectWorkingTreeDiffsMap(t, repoCtx, headHash, DiffOptions{})

		if !reflect.DeepEqual(got, expected) {
			for path, wantDiff := range expected {
				if gotDiff, ok := got[path]; !ok {
					t.Errorf("missing diff for %s (want %+v)", path, wantDiff)
				} else if gotDiff != wantDiff {
					t.Errorf("diff mismatch for %s: got %+v, want %+v", path, gotDiff, wantDiff)
				}
			}
			for path, gotDiff := range got {
				if _, ok := expected[path]; !ok {
					t.Errorf("unexpected diff for %s: %+v", path, gotDiff)
				}
			}
		}
	})

	t.Run("DiffWorkingTree_wrapper", func(t *testing.T) {
		diffs, err := DiffWorkingTree(context.Background(), repoCtx, headHash)
		if err != nil {
			t.Fatalf("DiffWorkingTree failed: %v", err)
		}
		got := make(map[string]model.FileDiff, len(diffs))
		for _, d := range diffs {
			if _, exists := got[d.Path]; exists {
				t.Errorf("duplicate diff emitted by DiffWorkingTree for %s", d.Path)
			}
			got[d.Path] = d
		}
		if !reflect.DeepEqual(got, expected) {
			t.Errorf("DiffWorkingTree mismatch: got %d entries, want %d entries", len(got), len(expected))
		}
	})
}

func TestDiffWorkingTreeStream_WithPathFilter(t *testing.T) {
	t.Parallel()
	dir, headHash, allExpected := setupParallelWorkingTreeRepo(t)
	repoCtx := testRepoContext(dir)
	pf := filter.NewPathFilter("src/", []string{"src/pkg/util/**"})

	expected := make(map[string]model.FileDiff)
	for path, d := range allExpected {
		if pf.ShouldProcess(path) {
			expected[path] = d
		}
	}
	if len(expected) == 0 {
		t.Fatal("test setup error: expected filtered diffs to be non-empty")
	}

	got := collectWorkingTreeDiffsMap(t, repoCtx, headHash, DiffOptions{
		PathFilter: pf,
	})
	if !reflect.DeepEqual(got, expected) {
		t.Errorf("filtered diffs mismatch: got %d entries, want %d entries", len(got), len(expected))
		for path, wantDiff := range expected {
			if gotDiff, ok := got[path]; !ok {
				t.Errorf("missing %s (want %+v)", path, wantDiff)
			} else if gotDiff != wantDiff {
				t.Errorf("mismatch %s: got %+v, want %+v", path, gotDiff, wantDiff)
			}
		}
		for path, gotDiff := range got {
			if _, ok := expected[path]; !ok {
				t.Errorf("unexpected %s: %+v", path, gotDiff)
			}
		}
	}
}

func TestDiffWorkingTreeStream_EarlyConsumerError(t *testing.T) {
	t.Parallel()
	dir, headHash, expected := setupParallelWorkingTreeRepo(t)
	if len(expected) < 20 {
		t.Fatalf("test setup error: expected >= 20 changed files to stress cancellation, got %d", len(expected))
	}
	repoCtx := testRepoContext(dir)

	sentinelErr := errors.New("stop consuming")

	cases := []struct {
		name   string
		stopAt int
	}{
		{name: "stop_1", stopAt: 1},
		{name: "stop_3", stopAt: 3},
		{name: "stop_5", stopAt: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			errCh := make(chan error, 1)
			go func() {
				errCh <- DiffWorkingTreeStream(context.Background(), repoCtx, headHash, DiffOptions{}, func(d model.FileDiff) error {
					calls++
					if calls == tc.stopAt {
						return sentinelErr
					}
					return nil
				})
			}()

			select {
			case err := <-errCh:
				if !errors.Is(err, sentinelErr) {
					t.Fatalf("expected sentinel error %v, got %v", sentinelErr, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("DiffWorkingTreeStream deadlocked on consumer error (stopAt=%d)", tc.stopAt)
			}

			if calls != tc.stopAt {
				t.Errorf("expected consumer to be called %d times, got %d", tc.stopAt, calls)
			}
		})
	}
}

func TestDiffWorkingTree_UntrackedAndModified(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	c1 := commitTestFile(t, dir, "tracked.txt", []byte("line 1\nline 2\n"), "initial")

	// Modify tracked.txt on disk (unstaged)
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("line 1\nline 2\nline 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Add new untracked file (should be excluded)
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("should be ignored\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Add new staged file
	stageTestFile(t, dir, "staged.txt", []byte("staged content\n"))

	diffs, err := DiffWorkingTree(context.Background(), testRepoContext(dir), c1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	foundTracked := false
	foundStaged := false

	for _, d := range diffs {
		if d.Path == "untracked.txt" {
			t.Errorf("untracked.txt must not be present in working tree diff")
		}
		if d.Path == "tracked.txt" {
			foundTracked = true
			if d.Added != 1 || d.Deleted != 0 {
				t.Errorf("unexpected tracked.txt diff: %+v", d)
			}
		}
		if d.Path == "staged.txt" {
			foundStaged = true
			if d.Added != 1 || d.Deleted != 0 {
				t.Errorf("unexpected staged.txt diff: %+v", d)
			}
		}
	}

	if !foundTracked || !foundStaged {
		t.Errorf("expected tracked and staged diffs, got: %+v", diffs)
	}
}

func TestDiffWorkingTreeStream_WorktreeAndNonWorktreeGuards(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "tracked.txt", []byte("one\ntwo\n"), "init")

	t.Run("bare repo and .git directory reject working tree diff", func(t *testing.T) {
		bareDir := filepath.Join(t.TempDir(), "bare.git")
		runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
		bareCtx, err := OpenRepository(context.Background(), bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare): %v", err)
		}
		if _, err := DiffWorkingTree(context.Background(), bareCtx, c1); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
			t.Fatalf("bare DiffWorkingTree err = %v, want worktree required error", err)
		}

		dotGitCtx, err := OpenRepository(context.Background(), filepath.Join(mainDir, ".git"))
		if err != nil {
			t.Fatalf("OpenRepository(.git): %v", err)
		}
		if _, err := DiffWorkingTree(context.Background(), dotGitCtx, c1); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
			t.Fatalf(".git DiffWorkingTree err = %v, want worktree required error", err)
		}
	})

	t.Run("linked worktree combines staged and unstaged changes and excludes untracked", func(t *testing.T) {
		wtDir := addTestWorktree(t, mainDir, "wt-changes", c1)
		wtCtx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wt): %v", err)
		}
		if err := os.WriteFile(filepath.Join(wtDir, "tracked.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wtDir, "staged.txt"), []byte("staged1\nstaged2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, wtDir, "add", "staged.txt")
		if err := os.WriteFile(filepath.Join(wtDir, "untracked.txt"), []byte("ignore\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		diffs, err := DiffWorkingTree(context.Background(), wtCtx, c1)
		if err != nil {
			t.Fatalf("DiffWorkingTree(wt): %v", err)
		}
		got := collectDiffsByPath(diffs)
		want := map[string]model.FileDiff{
			"tracked.txt": {Path: "tracked.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified},
			"staged.txt":  {Path: "staged.txt", Added: 2, Deleted: 0, Status: model.FileStatusAdded},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("mode-only change and clean working tree", func(t *testing.T) {
		cleanDir := initTestGitRepo(t)
		head := commitTestFile(t, cleanDir, "run.sh", []byte("#!/bin/sh\necho hi\n"), "init")
		cleanCtx, err := OpenRepository(context.Background(), cleanDir)
		if err != nil {
			t.Fatalf("OpenRepository: %v", err)
		}
		diffs, err := DiffWorkingTree(context.Background(), cleanCtx, head)
		if err != nil || len(diffs) != 0 {
			t.Fatalf("clean working tree = (%+v, %v), want empty", diffs, err)
		}

		if runtime.GOOS == "windows" {
			t.Skip("executable mode bit test skipped on Windows")
		}
		if err := os.Chmod(filepath.Join(cleanDir, "run.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		diffs, err = DiffWorkingTree(context.Background(), cleanCtx, head)
		if err != nil {
			t.Fatalf("mode-only DiffWorkingTree: %v", err)
		}
		if len(diffs) != 1 || diffs[0].Path != "run.sh" || diffs[0].Added != 0 || diffs[0].Deleted != 0 || diffs[0].Status != model.FileStatusModified {
			t.Fatalf("mode-only got %+v, want single modified 0/0 run.sh", diffs)
		}
	})

	t.Run("invalid head hash rejected", func(t *testing.T) {
		repoCtx, err := OpenRepository(context.Background(), mainDir)
		if err != nil {
			t.Fatal(err)
		}
		if err := DiffWorkingTreeStream(context.Background(), repoCtx, "not-a-hash", DiffOptions{}, func(model.FileDiff) error { return nil }); err == nil {
			t.Errorf("expected error for invalid head hash")
		}
		if err := DiffWorkingTreeStream(context.Background(), repoCtx, strings.Repeat("0", 40), DiffOptions{}, func(model.FileDiff) error { return nil }); err == nil {
			t.Errorf("expected error for zero head hash")
		}
	})
}

func TestDiffWorkingTreeStream_ModeOnlyChange(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable mode bit tests skipped on Windows")
	}

	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "script.sh", []byte("#!/bin/sh\necho ok\n"), "init script")
	runTestGit(t, dir, "update-index", "--chmod=+x", "script.sh")
	runTestGit(t, dir, "commit", "-m", "chmod +x")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	if err := os.Chmod(filepath.Join(dir, "script.sh"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "script.sh"), 0o755) })

	var got []model.FileDiff
	err = DiffWorkingTreeStream(context.Background(), repoCtx, c2, DiffOptions{}, func(d model.FileDiff) error {
		got = append(got, d)
		return nil
	})
	if err != nil {
		t.Fatalf("DiffWorkingTreeStream: %v", err)
	}
	want := []model.FileDiff{{Path: "script.sh", Added: 0, Deleted: 0, IsBinary: false, Status: model.FileStatusModified}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestDiffWorkingTree_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n2\n"), 0o644); err != nil {
		t.Fatalf("failed to write a.txt: %v", err)
	}
	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), testBaseTime())
	defer deadlineCancel()

	t.Run("DiffWorkingTreeStream canceled", func(t *testing.T) {
		called := false
		err := DiffWorkingTreeStream(canceledCtx, repoCtx, c1, DiffOptions{}, func(model.FileDiff) error {
			called = true
			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
		if called {
			t.Errorf("consumer must not be called when ctx is canceled")
		}
	})

	t.Run("DiffWorkingTree deadline exceeded", func(t *testing.T) {
		_, err := DiffWorkingTree(deadlineCtx, repoCtx, c1)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
	})

	t.Run("nil context succeeds", func(t *testing.T) {
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		diffs, err := DiffWorkingTree(nil, repoCtx, c1)
		if err != nil {
			t.Fatalf("DiffWorkingTree(nil): %v", err)
		}
		if len(diffs) != 1 || diffs[0].Path != "a.txt" {
			t.Errorf("unexpected diffs: %+v", diffs)
		}
	})

	t.Run("mid-stream cancellation inside consumer stops immediately", func(t *testing.T) {
		_ = commitTestFile(t, dir, "b.txt", []byte("1\n"), "c2")
		if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("1\n2\n"), 0o644); err != nil {
			t.Fatalf("failed to write b.txt: %v", err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		var count int
		err := DiffWorkingTreeStream(ctx, repoCtx, c1, DiffOptions{}, func(model.FileDiff) error {
			count++
			cancel()
			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
		if count != 1 {
			t.Errorf("expected consumer to be called once, got %d", count)
		}
	})
}

func TestDiffWorkingTreeStream_TargetPathspecPushdown(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	repoCtx := testRepoContext(dir)

	commitTestFile(t, dir, "src/api/keep.go", []byte("line1\n"), "c1")
	commitTestFile(t, dir, "src/api/drop.go", []byte("line1\n"), "c2")
	commitTestFile(t, dir, "src/api/gen/reinclude.go", []byte("line1\n"), "c3")
	commitTestFile(t, dir, "src/api2/sibling.go", []byte("line1\n"), "c4")
	headHash := commitTestFile(t, dir, "dir[1]/item.go", []byte("line1\n"), "c5")

	// Mix staged and unstaged changes.
	for _, rel := range []string{"src/api/keep.go", "src/api/drop.go", "src/api/gen/reinclude.go", "src/api2/sibling.go", "dir[1]/item.go"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte("line1\nline2\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	runTestGit(t, dir, "add", "src/api/keep.go", "src/api2/sibling.go")

	collect := func(pf *filter.PathFilter) []string {
		t.Helper()
		var paths []string
		err := DiffWorkingTreeStream(context.Background(), repoCtx, headHash, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
			paths = append(paths, d.Path)
			return nil
		})
		if err != nil {
			t.Fatalf("DiffWorkingTreeStream failed: %v", err)
		}
		return paths
	}

	t.Run("normal subdir isolates sibling and applies excludes with negation", func(t *testing.T) {
		pf := filter.NewPathFilter("src/api/", []string{"drop.go", "gen/", "!src/api/gen/reinclude.go"})
		got := collect(pf)
		want := []string{"src/api/gen/reinclude.go", "src/api/keep.go"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("nonexistent target returns empty without error", func(t *testing.T) {
		if got := collect(filter.NewPathFilter("nonexistent/", nil)); len(got) != 0 {
			t.Errorf("expected empty, got %v", got)
		}
	})

	t.Run("glob bracket directory falls back safely", func(t *testing.T) {
		got := collect(filter.NewPathFilter("dir[1]/", nil))
		want := []string{"dir[1]/item.go"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

// Serial test: mutates PATH via installFakeGitScript.
func TestDiffWorkingTreeStream_PathspecArgsVerification(t *testing.T) {
	dir := initTestGitRepo(t)
	repoCtx := testRepoContext(dir)
	headHash := commitTestFile(t, dir, "src/api/a.go", []byte("1\n"), "c1")

	logFile := filepath.Join(t.TempDir(), "wt-args.log")
	quotedLogFile := "'" + strings.ReplaceAll(logFile, "'", "'\\''") + "'"
	installFakeGitScript(t, fmt.Sprintf("printf '%%s\\n' \"$*\" >> %s\nexec \"$REAL_GIT\" \"$@\"\n", quotedLogFile))

	runAndLastLine := func(pf *filter.PathFilter) string {
		t.Helper()
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatalf("truncate log: %v", err)
		}
		if err := DiffWorkingTreeStream(context.Background(), repoCtx, headHash, DiffOptions{PathFilter: pf}, func(model.FileDiff) error {
			return nil
		}); err != nil {
			t.Fatalf("DiffWorkingTreeStream failed: %v", err)
		}
		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("read log: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		return lines[len(lines)-1]
	}

	safeLine := runAndLastLine(filter.NewPathFilter("src/api/", nil))
	if !strings.HasSuffix(safeLine, " -- src/api/") {
		t.Errorf("expected pathspec pushed down after '--', got args: %q", safeLine)
	}

	metaLine := runAndLastLine(filter.NewPathFilter("dir[1]/", nil))
	if !strings.HasSuffix(metaLine, " --") {
		t.Errorf("expected metacharacter target to omit pathspec after '--', got args: %q", metaLine)
	}
}

func TestDiffWorkingTreeStream_IgnoreWhitespace(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	writeFile := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	writeAndAdd := func(rel string, data []byte) {
		t.Helper()
		writeFile(rel, data)
		runTestGit(t, dir, "add", "--", rel)
	}

	writeAndAdd("staged_ws.txt", []byte("a\nb\n"))
	writeAndAdd("unstaged_ws.txt", []byte("x\ny\n"))
	writeAndAdd("staged_crlf.txt", []byte("l1\nl2\n"))
	writeAndAdd("unstaged_crlf.txt", []byte("r1\nr2\n"))
	writeAndAdd("mixed_staged.txt", []byte("keep\n\tfoo := 1\nbar := 2\n"))
	writeAndAdd("mixed_unstaged.txt", []byte("keep\n\tval := 1\nold := 2\n"))
	writeAndAdd("staged_real_unstaged_ws.txt", []byte("hello\nworld\n"))
	writeAndAdd("blank_only.txt", []byte("p\nq\n"))
	writeAndAdd("src/ws_only.txt", []byte("s1\ns2\n"))
	writeAndAdd("src/mixed.txt", []byte("\tm1\nm2\n"))
	runTestGit(t, dir, "commit", "-m", "initial")
	headHash := runTestGit(t, dir, "rev-parse", "HEAD")

	// Staged changes
	stageTestFile(t, dir, "staged_ws.txt", []byte("a   \n\tb\n"))
	stageTestFile(t, dir, "staged_crlf.txt", []byte("l1\r\nl2\r\n"))
	stageTestFile(t, dir, "mixed_staged.txt", []byte("keep\n    foo := 1\nbaz := 3\n"))
	stageTestFile(t, dir, "src/mixed.txt", []byte("    m1\nm2-mod\n"))
	// Stage a real edit then overwrite in working tree with only whitespace diff relative to HEAD.
	stageTestFile(t, dir, "staged_real_unstaged_ws.txt", []byte("goodbye\nworld\n"))
	writeFile("staged_real_unstaged_ws.txt", []byte("  hello\nworld\t\n"))

	// Unstaged changes
	writeFile("unstaged_ws.txt", []byte("  x\ny\t\n"))
	writeFile("unstaged_crlf.txt", []byte("r1\r\nr2\r\n"))
	writeFile("mixed_unstaged.txt", []byte("keep\n    val := 1\nnew := 3\n"))
	writeFile("blank_only.txt", []byte("p\n\nq\n"))
	writeFile("src/ws_only.txt", []byte("  s1\ns2  \n"))

	repoCtx := testRepoContext(dir)

	t.Run("IgnoreWhitespace false includes staged and unstaged whitespace and CRLF changes", func(t *testing.T) {
		got := collectWorkingTreeDiffsMap(t, repoCtx, headHash, DiffOptions{IgnoreWhitespace: false})
		want := map[string]model.FileDiff{
			"staged_ws.txt":               {Path: "staged_ws.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"unstaged_ws.txt":             {Path: "unstaged_ws.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"staged_crlf.txt":             {Path: "staged_crlf.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"unstaged_crlf.txt":           {Path: "unstaged_crlf.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"mixed_staged.txt":            {Path: "mixed_staged.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"mixed_unstaged.txt":          {Path: "mixed_unstaged.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"staged_real_unstaged_ws.txt": {Path: "staged_real_unstaged_ws.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"blank_only.txt":              {Path: "blank_only.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified},
			"src/ws_only.txt":             {Path: "src/ws_only.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"src/mixed.txt":               {Path: "src/mixed.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("IgnoreWhitespace true omits ws and CRLF only and retains blank and real line counts", func(t *testing.T) {
		got := collectWorkingTreeDiffsMap(t, repoCtx, headHash, DiffOptions{IgnoreWhitespace: true})
		want := map[string]model.FileDiff{
			"mixed_staged.txt":   {Path: "mixed_staged.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
			"mixed_unstaged.txt": {Path: "mixed_unstaged.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
			"blank_only.txt":     {Path: "blank_only.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified},
			"src/mixed.txt":      {Path: "src/mixed.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("IgnoreWhitespace true combined with PathFilter", func(t *testing.T) {
		pf := filter.NewPathFilter("src/", nil)
		got := collectWorkingTreeDiffsMap(t, repoCtx, headHash, DiffOptions{PathFilter: pf, IgnoreWhitespace: true})
		want := map[string]model.FileDiff{
			"src/mixed.txt": {Path: "src/mixed.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})
}
