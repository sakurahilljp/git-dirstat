package gitutil

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestDiffWorkingTreeStream_AllStatus(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	addCommit(t, repo, dir, "unmodified.txt", []byte("line1\nline2\n"), "c1")
	addCommit(t, repo, dir, "modified.txt", []byte("line1\nline2\n"), "c2")
	addCommit(t, repo, dir, "modified_staged.txt", []byte("line1\nline2\n"), "c3")
	h4 := addCommit(t, repo, dir, "deleted.txt", []byte("line1\nline2\n"), "c4")

	head, err := repo.CommitObject(h4)
	if err != nil {
		t.Fatalf("failed to get head: %v", err)
	}

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get wt: %v", err)
	}

	// modify unstaged
	os.WriteFile(filepath.Join(dir, "modified.txt"), []byte("line1\nline2\nline3\n"), 0644)

	// modify staged
	os.WriteFile(filepath.Join(dir, "modified_staged.txt"), []byte("line1\nline2\nline3\n"), 0644)
	wt.Add("modified_staged.txt")

	// delete
	os.Remove(filepath.Join(dir, "deleted.txt"))

	// untracked (should be ignored by our logic)
	os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("line1\n"), 0644)

	// added to index
	os.WriteFile(filepath.Join(dir, "added.txt"), []byte("line1\nline2\n"), 0644)
	wt.Add("added.txt")

	pf := filter.NewPathFilter("", nil)

	var diffs []model.FileDiff
	err = DiffWorkingTreeStream(repo, head, dir, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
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

func setupParallelWorkingTreeRepo(t *testing.T) (string, *git.Repository, *object.Commit, map[string]model.FileDiff) {
	t.Helper()

	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("failed to init git repo: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	writeFile := func(relPath string, content []byte) {
		t.Helper()
		fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			t.Fatalf("failed to mkdir for %s: %v", relPath, err)
		}
		if err := os.WriteFile(fullPath, content, 0644); err != nil {
			t.Fatalf("failed to write %s: %v", relPath, err)
		}
	}

	writeAndStage := func(relPath string, content []byte) {
		t.Helper()
		writeFile(relPath, content)
		if _, err := wt.Add(relPath); err != nil {
			t.Fatalf("failed to stage %s: %v", relPath, err)
		}
	}

	removeFile := func(relPath string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(relPath))); err != nil {
			t.Fatalf("failed to remove %s: %v", relPath, err)
		}
	}

	// Build initial HEAD tree with deeply nested subdirectories sharing prefixes
	// to heavily exercise go-git's (*Tree).FindEntry cache.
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
		writeAndStage(relPath, content)
	}

	headHash, err := wt.Commit("initial nested tree", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "Test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("failed to commit initial tree: %v", err)
	}
	headCommit, err := repo.CommitObject(headHash)
	if err != nil {
		t.Fatalf("failed to get head commit: %v", err)
	}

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

	return dir, repo, headCommit, expected
}

func collectWorkingTreeDiffsMap(t *testing.T, repo *git.Repository, head *object.Commit, dir string, opts DiffOptions) map[string]model.FileDiff {
	t.Helper()
	got := make(map[string]model.FileDiff)
	err := DiffWorkingTreeStream(repo, head, dir, opts, func(d model.FileDiff) error {
		if prev, exists := got[d.Path]; exists {
			t.Errorf("duplicate diff emitted for %s: prev=%+v, new=%+v", d.Path, prev, d)
		}
		got[d.Path] = d
		return nil
	})
	if err != nil {
		t.Fatalf("DiffWorkingTreeStream(workers=%d) failed: %v", opts.Workers, err)
	}
	return got
}

func TestDiffWorkingTreeStream_ParallelWorkersConsistency(t *testing.T) {
	dir, repo, head, expected := setupParallelWorkingTreeRepo(t)

	workerModes := []struct {
		name    string
		workers int
	}{
		{name: "serial_1", workers: 1},
		{name: "auto_0", workers: 0},
		{name: "parallel_4", workers: 4},
	}

	var baseline map[string]model.FileDiff
	for _, tc := range workerModes {
		t.Run(tc.name, func(t *testing.T) {
			got := collectWorkingTreeDiffsMap(t, repo, head, dir, DiffOptions{Workers: tc.workers})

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

			if baseline == nil {
				baseline = got
			} else if !reflect.DeepEqual(got, baseline) {
				t.Errorf("workers=%d produced different results from baseline", tc.workers)
			}
		})
	}

	t.Run("DiffWorkingTree_wrapper", func(t *testing.T) {
		diffs, err := DiffWorkingTree(repo, head, dir)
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

func TestDiffWorkingTreeStream_ParallelWithPathFilter(t *testing.T) {
	dir, repo, head, allExpected := setupParallelWorkingTreeRepo(t)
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

	for _, workers := range []int{1, 0, 4} {
		t.Run(fmt.Sprintf("workers_%d", workers), func(t *testing.T) {
			got := collectWorkingTreeDiffsMap(t, repo, head, dir, DiffOptions{
				PathFilter: pf,
				Workers:    workers,
			})
			if !reflect.DeepEqual(got, expected) {
				t.Errorf("filtered diffs mismatch for workers=%d: got %d entries, want %d entries", workers, len(got), len(expected))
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
		})
	}
}

func TestDiffWorkingTreeStream_ParallelEarlyConsumerError(t *testing.T) {
	dir, repo, head, expected := setupParallelWorkingTreeRepo(t)
	if len(expected) < 20 {
		t.Fatalf("test setup error: expected >= 20 changed files to stress cancellation, got %d", len(expected))
	}

	sentinelErr := errors.New("stop consuming")

	cases := []struct {
		name    string
		workers int
		stopAt  int
	}{
		{name: "serial_stop_1", workers: 1, stopAt: 1},
		{name: "auto_stop_1", workers: 0, stopAt: 1},
		{name: "auto_stop_5", workers: 0, stopAt: 5},
		{name: "parallel_4_stop_1", workers: 4, stopAt: 1},
		{name: "parallel_4_stop_3", workers: 4, stopAt: 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			errCh := make(chan error, 1)
			go func() {
				errCh <- DiffWorkingTreeStream(repo, head, dir, DiffOptions{Workers: tc.workers}, func(d model.FileDiff) error {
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
				t.Fatalf("DiffWorkingTreeStream deadlocked on consumer error (workers=%d, stopAt=%d)", tc.workers, tc.stopAt)
			}

			if calls != tc.stopAt {
				t.Errorf("expected consumer to be called %d times, got %d", tc.stopAt, calls)
			}
		})
	}
}
