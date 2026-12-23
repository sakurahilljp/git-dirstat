package gitutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func defaultCommitOpts() *git.CommitOptions {
	return &git.CommitOptions{
		Author: &object.Signature{
			Name:  "Test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	}
}

func initTempRepoForFileDiff(t *testing.T) (string, *git.Repository) {
	t.Helper()
	dir, repo := createTempGitRepo(t)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir, repo
}

func mustWriteFile(t *testing.T, fullPath string, content []byte, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("failed to mkdir %s: %v", filepath.Dir(fullPath), err)
	}
	if err := os.WriteFile(fullPath, content, perm); err != nil {
		t.Fatalf("failed to write %s: %v", fullPath, err)
	}
}

func TestFileDiffProvider_NewErrors(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	commit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("failed to get commit: %v", err)
	}

	tests := []struct {
		name     string
		resolved *ResolvedCommits
		wantSub  string
	}{
		{
			name:     "nil resolved",
			resolved: nil,
			wantSub:  "resolved commits must not be nil",
		},
		{
			name: "working tree missing head commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    nil,
			},
			wantSub: "HEAD commit is required",
		},
		{
			name: "commit mode missing from commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    nil,
				ToCommit:      commit,
			},
			wantSub: "from and to commits are required",
		},
		{
			name: "commit mode missing to commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    commit,
				ToCommit:      nil,
			},
			wantSub: "from and to commits are required",
		},
		{
			name: "commit mode missing both commits",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
			},
			wantSub: "from and to commits are required",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileDiffProvider(tc.resolved, dir, FileDiffOptions{})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil (provider=%v)", tc.wantSub, p)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected runtime ExitCodeError(1), got %T: %v", err, err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("expected error containing %q, got %q", tc.wantSub, err.Error())
			}
		})
	}
}

func TestFileDiffProvider_DefaultOptions(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	commit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("failed to get commit: %v", err)
	}

	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    commit,
		ToCommit:      commit,
	}

	p, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
		ContextLines: -5,
		MaxFileBytes: 0,
		MaxDiffLines: -1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.opts.ContextLines != DefaultDiffContextLines {
		t.Errorf("ContextLines = %d, want %d", p.opts.ContextLines, DefaultDiffContextLines)
	}
	if p.opts.MaxFileBytes != DefaultMaxDiffFileBytes {
		t.Errorf("MaxFileBytes = %d, want %d", p.opts.MaxFileBytes, DefaultMaxDiffFileBytes)
	}
	if p.opts.MaxDiffLines != DefaultMaxDiffLines {
		t.Errorf("MaxDiffLines = %d, want %d", p.opts.MaxDiffLines, DefaultMaxDiffLines)
	}

	pZero, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{ContextLines: 0})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pZero.opts.ContextLines != DefaultDiffContextLines {
		t.Errorf("ContextLines(0) = %d, want %d", pZero.opts.ContextLines, DefaultDiffContextLines)
	}
}

func TestFileDiffProvider_CommitMode(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	// Base commit files
	addCommit(t, repo, dir, "modified.txt", []byte("line1\nline2\nline3\n"), "c1-mod")
	addCommit(t, repo, dir, "deleted.txt", []byte("gone1\ngone2\n"), "c1-del")
	addCommit(t, repo, dir, "unchanged.txt", []byte("same\ncontent\n"), "c1-unch")
	addCommit(t, repo, dir, "bin_from.bin", []byte{0x00, 0x01, 0x02, 0x03}, "c1-bin-from")
	addCommit(t, repo, dir, "bin_to.bin", []byte("text initially\n"), "c1-bin-to")
	addCommit(t, repo, dir, "bin_both.bin", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, "c1-bin-both")
	addCommit(t, repo, dir, "large_from.txt", []byte(strings.Repeat("a", 120)), "c1-large-from")
	addCommit(t, repo, dir, "large_to.txt", []byte("small\n"), "c1-large-to")
	addCommit(t, repo, dir, "crlf.txt", []byte("one\r\ntwo\r\n"), "c1-crlf")
	addCommit(t, repo, dir, "nonl.txt", []byte("alpha\nbeta"), "c1-nonl")
	addCommit(t, repo, dir, "many_lines.txt", []byte("old\n"), "c1-many")
	addCommit(t, repo, dir, "dir with spaces/日本語.txt", []byte("こんにちは\n"), "c1-unicode")
	fromHash := addCommit(t, repo, dir, "a/b/c/d/e/f/deep.txt", []byte("deep1\n"), "c1-deep")

	// Target commit changes
	mustWriteFile(t, filepath.Join(dir, "modified.txt"), []byte("line1\nline2-changed\nline3\nline4\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "added.txt"), []byte("new1\nnew2\n"), 0o644)
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatalf("failed to remove deleted.txt: %v", err)
	}
	mustWriteFile(t, filepath.Join(dir, "bin_from.bin"), []byte("now text\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "bin_to.bin"), []byte{0x00, 0xff, 0xfe, 0x00}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "bin_both.bin"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x02}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "large_from.txt"), []byte("small\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "large_to.txt"), []byte(strings.Repeat("b", 120)), 0o644)
	mustWriteFile(t, filepath.Join(dir, "crlf.txt"), []byte("one\r\ntwo-mod\r\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "nonl.txt"), []byte("alpha\nbeta-mod"), 0o644)

	var manyBuf strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&manyBuf, "new line %d\n", i)
	}
	mustWriteFile(t, filepath.Join(dir, "many_lines.txt"), []byte(manyBuf.String()), 0o644)
	mustWriteFile(t, filepath.Join(dir, "dir with spaces/日本語.txt"), []byte("こんにちは\n世界\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "a/b/c/d/e/f/deep.txt"), []byte("deep1\ndeep2\n"), 0o644)

	if _, err := wt.Remove("deleted.txt"); err != nil {
		t.Fatalf("failed to remove deleted.txt from index: %v", err)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("failed to stage all: %v", err)
	}
	toHash, err := wt.Commit("c2", defaultCommitOpts())
	if err != nil {
		t.Fatalf("failed to commit c2: %v", err)
	}

	fromCommit, err := repo.CommitObject(fromHash)
	if err != nil {
		t.Fatalf("failed to load fromCommit: %v", err)
	}
	toCommit, err := repo.CommitObject(toHash)
	if err != nil {
		t.Fatalf("failed to load toCommit: %v", err)
	}

	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    fromCommit,
		ToCommit:      toCommit,
	}

	provider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
		ContextLines: 3,
		MaxFileBytes: 100,
		MaxDiffLines: 10,
	})
	if err != nil {
		t.Fatalf("NewFileDiffProvider failed: %v", err)
	}

	t.Run("modified file", func(t *testing.T) {
		patch, err := provider.Load("modified.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.Path != "modified.txt" || patch.IsBinary || patch.Truncated {
			t.Errorf("unexpected metadata: %+v", patch)
		}
		for _, want := range []string{"--- a/modified.txt", "+++ b/modified.txt", "@@", "-line2", "+line2-changed", "+line4"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("added file", func(t *testing.T) {
		patch, err := provider.Load("added.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.IsBinary || patch.Truncated {
			t.Errorf("unexpected metadata: %+v", patch)
		}
		for _, want := range []string{"--- /dev/null", "+++ b/added.txt", "@@", "+new1", "+new2"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("deleted file", func(t *testing.T) {
		patch, err := provider.Load("deleted.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.IsBinary || patch.Truncated {
			t.Errorf("unexpected metadata: %+v", patch)
		}
		for _, want := range []string{"--- a/deleted.txt", "+++ /dev/null", "@@", "-gone1", "-gone2"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("unchanged file", func(t *testing.T) {
		patch, err := provider.Load("unchanged.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.Diff != "" {
			t.Errorf("expected empty diff, got:\n%s", patch.Diff)
		}
		if patch.Message != "No textual changes" {
			t.Errorf("Message = %q, want %q", patch.Message, "No textual changes")
		}
	})

	t.Run("nonexistent path", func(t *testing.T) {
		patch, err := provider.Load("does/not/exist.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.Diff != "" {
			t.Errorf("expected empty diff, got:\n%s", patch.Diff)
		}
		if !strings.Contains(patch.Message, "No diff available") {
			t.Errorf("Message = %q, want substring %q", patch.Message, "No diff available")
		}
	})

	t.Run("binary files", func(t *testing.T) {
		for _, p := range []string{"bin_from.bin", "bin_to.bin", "bin_both.bin"} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", p, err)
			}
			if !patch.IsBinary {
				t.Errorf("%s: expected IsBinary=true, got %+v", p, patch)
			}
			if patch.Diff != "" {
				t.Errorf("%s: expected empty diff for binary file, got %q", p, patch.Diff)
			}
			if !strings.Contains(patch.Message, "Binary file") {
				t.Errorf("%s: unexpected Message %q", p, patch.Message)
			}
		}
	})

	t.Run("max file bytes exceeded", func(t *testing.T) {
		for _, p := range []string{"large_from.txt", "large_to.txt"} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", p, err)
			}
			if !patch.Truncated {
				t.Errorf("%s: expected Truncated=true, got %+v", p, patch)
			}
			if patch.Diff != "" {
				t.Errorf("%s: expected empty diff when file exceeds MaxFileBytes, got %q", p, patch.Diff)
			}
			if !strings.Contains(patch.Message, "100 B") {
				t.Errorf("%s: expected byte limit in message, got %q", p, patch.Message)
			}
		}
	})

	t.Run("max diff lines truncated", func(t *testing.T) {
		largeLineProvider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
			ContextLines: 3,
			MaxFileBytes: DefaultMaxDiffFileBytes,
			MaxDiffLines: 10,
		})
		if err != nil {
			t.Fatalf("NewFileDiffProvider failed: %v", err)
		}
		patch, err := largeLineProvider.Load("many_lines.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !patch.Truncated {
			t.Errorf("expected Truncated=true, got %+v", patch)
		}
		lines := strings.Split(patch.Diff, "\n")
		if len(lines) != 10 {
			t.Errorf("expected 10 diff lines after truncation, got %d:\n%s", len(lines), patch.Diff)
		}
		if !strings.Contains(patch.Message, "truncated at 10 lines") {
			t.Errorf("unexpected truncation message: %q", patch.Message)
		}
	})

	t.Run("CRLF handling", func(t *testing.T) {
		crlfProvider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
			ContextLines: 3,
			MaxFileBytes: DefaultMaxDiffFileBytes,
			MaxDiffLines: DefaultMaxDiffLines,
		})
		if err != nil {
			t.Fatalf("NewFileDiffProvider failed: %v", err)
		}
		patch, err := crlfProvider.Load("crlf.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(patch.Diff, "-two") || !strings.Contains(patch.Diff, "+two-mod") {
			t.Errorf("CRLF diff missing expected change:\n%s", patch.Diff)
		}
	})

	t.Run("no trailing newline handling", func(t *testing.T) {
		nonlProvider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
			ContextLines: 3,
			MaxFileBytes: DefaultMaxDiffFileBytes,
			MaxDiffLines: DefaultMaxDiffLines,
		})
		if err != nil {
			t.Fatalf("NewFileDiffProvider failed: %v", err)
		}
		patch, err := nonlProvider.Load("nonl.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(patch.Diff, "-beta") || !strings.Contains(patch.Diff, "+beta-mod") {
			t.Errorf("no-trailing-newline diff missing expected change:\n%s", patch.Diff)
		}
	})

	t.Run("path normalization", func(t *testing.T) {
		for _, input := range []string{"./modified.txt", "/modified.txt", " ./modified.txt "} {
			patch, err := provider.Load(input)
			if err != nil {
				t.Fatalf("%q: unexpected error: %v", input, err)
			}
			if patch.Path != "modified.txt" {
				t.Errorf("%q: Path = %q, want %q", input, patch.Path, "modified.txt")
			}
			if !strings.Contains(patch.Diff, "+line2-changed") {
				t.Errorf("%q: expected modified diff, got:\n%s", input, patch.Diff)
			}
		}

		for _, emptyInput := range []string{"", ".", "   ", "./", "/"} {
			patch, err := provider.Load(emptyInput)
			if err != nil {
				t.Fatalf("%q: unexpected error: %v", emptyInput, err)
			}
			if patch.Diff != "" {
				t.Errorf("%q: expected empty diff, got %q", emptyInput, patch.Diff)
			}
			if !strings.Contains(patch.Message, "No diff available") {
				t.Errorf("%q: Message = %q, want substring %q", emptyInput, patch.Message, "No diff available")
			}
		}
	})

	t.Run("custom context lines", func(t *testing.T) {
		ctx1Provider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
			ContextLines: 1,
			MaxFileBytes: DefaultMaxDiffFileBytes,
			MaxDiffLines: DefaultMaxDiffLines,
		})
		if err != nil {
			t.Fatalf("NewFileDiffProvider failed: %v", err)
		}
		patch, err := ctx1Provider.Load("many_lines.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(patch.Diff, "@@") || !strings.Contains(patch.Diff, "-old") {
			t.Errorf("unexpected diff with ContextLines=1:\n%s", patch.Diff)
		}
	})

	t.Run("spaces unicode and deep paths", func(t *testing.T) {
		pUni, err := provider.Load("dir with spaces/日本語.txt")
		if err != nil {
			t.Fatalf("unicode path error: %v", err)
		}
		if !strings.Contains(pUni.Diff, "+世界") {
			t.Errorf("unicode diff missing +世界:\n%s", pUni.Diff)
		}

		pDeep, err := provider.Load("a/b/c/d/e/f/deep.txt")
		if err != nil {
			t.Fatalf("deep path error: %v", err)
		}
		if !strings.Contains(pDeep.Diff, "+deep2") {
			t.Errorf("deep diff missing +deep2:\n%s", pDeep.Diff)
		}
	})
}

func TestFileDiffProvider_WorkingTreeMode(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	addCommit(t, repo, dir, "unchanged.txt", []byte("stay\n"), "c1")
	addCommit(t, repo, dir, "mod_unstaged.txt", []byte("a\nb\n"), "c2")
	addCommit(t, repo, dir, "mod_staged.txt", []byte("x\ny\n"), "c3")
	addCommit(t, repo, dir, "deleted.txt", []byte("bye1\nbye2\n"), "c4")
	addCommit(t, repo, dir, "bin_mod.bin", []byte{0x00, 0x01, 0x02}, "c5")
	addCommit(t, repo, dir, "bin_same.bin", []byte{0x00, 0xaa, 0xbb}, "c6")
	addCommit(t, repo, dir, "text_to_bin.dat", []byte("plain text\n"), "c7")
	addCommit(t, repo, dir, "bin_to_text.dat", []byte{0x00, 0x10, 0x20}, "c8")
	addCommit(t, repo, dir, "large_head.txt", []byte(strings.Repeat("h", 120)), "c9")
	addCommit(t, repo, dir, "large_disk.txt", []byte("tiny\n"), "c10")
	headHash := addCommit(t, repo, dir, "sub/inside.txt", []byte("inside\n"), "c11")

	headCommit, err := repo.CommitObject(headHash)
	if err != nil {
		t.Fatalf("failed to load HEAD commit: %v", err)
	}

	// Working tree modifications
	mustWriteFile(t, filepath.Join(dir, "mod_unstaged.txt"), []byte("a\nb-unstaged\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "mod_staged.txt"), []byte("x\ny-staged\n"), 0o644)
	if _, err := wt.Add("mod_staged.txt"); err != nil {
		t.Fatalf("failed to stage mod_staged.txt: %v", err)
	}
	mustWriteFile(t, filepath.Join(dir, "added_tracked.txt"), []byte("added1\nadded2\n"), 0o755)
	if _, err := wt.Add("added_tracked.txt"); err != nil {
		t.Fatalf("failed to stage added_tracked.txt: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatalf("failed to remove deleted.txt: %v", err)
	}
	mustWriteFile(t, filepath.Join(dir, "bin_mod.bin"), []byte{0x00, 0x01, 0x99}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "text_to_bin.dat"), []byte{0x00, 0x02, 0x03}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "bin_to_text.dat"), []byte("now plain text\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "large_head.txt"), []byte("tiny\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "large_disk.txt"), []byte(strings.Repeat("d", 120)), 0o644)

	resolved := &ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    headCommit,
	}

	provider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
		ContextLines: 3,
		MaxFileBytes: 100,
		MaxDiffLines: 50,
	})
	if err != nil {
		t.Fatalf("NewFileDiffProvider failed: %v", err)
	}

	t.Run("modified unstaged", func(t *testing.T) {
		patch, err := provider.Load("mod_unstaged.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--- a/mod_unstaged.txt", "+++ b/mod_unstaged.txt", "-b", "+b-unstaged"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("modified staged", func(t *testing.T) {
		patch, err := provider.Load("mod_staged.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--- a/mod_staged.txt", "+++ b/mod_staged.txt", "-y", "+y-staged"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("added tracked executable file", func(t *testing.T) {
		patch, err := provider.Load("added_tracked.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--- /dev/null", "+++ b/added_tracked.txt", "+added1", "+added2"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("deleted tracked file", func(t *testing.T) {
		patch, err := provider.Load("deleted.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--- a/deleted.txt", "+++ /dev/null", "-bye1", "-bye2"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})

	t.Run("unchanged file", func(t *testing.T) {
		patch, err := provider.Load("unchanged.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if patch.Diff != "" || patch.Message != "No textual changes" {
			t.Errorf("unexpected patch: %+v", patch)
		}
	})

	t.Run("binary modified vs identical vs text transition", func(t *testing.T) {
		modPatch, err := provider.Load("bin_mod.bin")
		if err != nil {
			t.Fatalf("bin_mod.bin error: %v", err)
		}
		if !modPatch.IsBinary || modPatch.Diff != "" || !strings.Contains(modPatch.Message, "Binary file") {
			t.Errorf("bin_mod.bin unexpected patch: %+v", modPatch)
		}

		samePatch, err := provider.Load("bin_same.bin")
		if err != nil {
			t.Fatalf("bin_same.bin error: %v", err)
		}
		if samePatch.IsBinary || samePatch.Diff != "" || samePatch.Message != "No textual changes" {
			t.Errorf("bin_same.bin unexpected patch: %+v", samePatch)
		}

		for _, p := range []string{"text_to_bin.dat", "bin_to_text.dat"} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%s error: %v", p, err)
			}
			if !patch.IsBinary || patch.Diff != "" {
				t.Errorf("%s unexpected patch: %+v", p, patch)
			}
		}
	})

	t.Run("added binary file", func(t *testing.T) {
		mustWriteFile(t, filepath.Join(dir, "added_bin.bin"), []byte{0x00, 0xde, 0xad}, 0o644)
		patch, err := provider.Load("added_bin.bin")
		if err != nil {
			t.Fatalf("added_bin.bin error: %v", err)
		}
		if !patch.IsBinary || patch.Diff != "" {
			t.Errorf("added_bin.bin unexpected patch: %+v", patch)
		}
	})

	t.Run("max file bytes exceeded on head or disk", func(t *testing.T) {
		for _, p := range []string{"large_head.txt", "large_disk.txt"} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%s error: %v", p, err)
			}
			if !patch.Truncated || patch.Diff != "" || !strings.Contains(patch.Message, "100 B") {
				t.Errorf("%s unexpected patch: %+v", p, patch)
			}
		}
	})

	t.Run("nonexistent and directory path", func(t *testing.T) {
		for _, p := range []string{"nope.txt", "sub", "./", "", "."} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%q error: %v", p, err)
			}
			if patch.Diff != "" || !strings.Contains(patch.Message, "No diff available") {
				t.Errorf("%q unexpected patch: %+v", p, patch)
			}
		}
	})

	t.Run("working tree max diff lines truncated", func(t *testing.T) {
		var manyBuf strings.Builder
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&manyBuf, "wt line %d\n", i)
		}
		mustWriteFile(t, filepath.Join(dir, "wt_many.txt"), []byte(manyBuf.String()), 0o644)
		truncProvider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{
			ContextLines: 3,
			MaxFileBytes: DefaultMaxDiffFileBytes,
			MaxDiffLines: 8,
		})
		if err != nil {
			t.Fatalf("NewFileDiffProvider failed: %v", err)
		}
		patch, err := truncProvider.Load("wt_many.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !patch.Truncated {
			t.Errorf("expected Truncated=true, got %+v", patch)
		}
		if got := len(strings.Split(patch.Diff, "\n")); got != 8 {
			t.Errorf("expected 8 diff lines, got %d:\n%s", got, patch.Diff)
		}
		if !strings.Contains(patch.Message, "truncated at 8 lines") {
			t.Errorf("unexpected message: %q", patch.Message)
		}
	})

	t.Run("path normalization in working tree", func(t *testing.T) {
		for _, p := range []string{"./mod_unstaged.txt", "/mod_unstaged.txt"} {
			patch, err := provider.Load(p)
			if err != nil {
				t.Fatalf("%q error: %v", p, err)
			}
			if patch.Path != "mod_unstaged.txt" || !strings.Contains(patch.Diff, "+b-unstaged") {
				t.Errorf("%q unexpected patch: %+v", p, patch)
			}
		}
	})

	t.Run("path traversal rejected with input error", func(t *testing.T) {
		outsidePaths := []string{
			"../outside.txt",
			"./../outside.txt",
			"/../outside.txt",
			"sub/../../outside.txt",
			"..",
		}
		for _, p := range outsidePaths {
			_, err := provider.Load(p)
			if err == nil {
				t.Fatalf("expected input error for %q, got nil", p)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Errorf("%q: expected ExitCodeError(2), got %T: %v", p, err, err)
			}
			if !strings.Contains(err.Error(), "escapes repository root") {
				t.Errorf("%q: unexpected error message %q", p, err.Error())
			}
		}
	})
}

func TestFileDiffProvider_ConcurrentLoad(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	var fromHash plumbing.Hash
	for i := 0; i < 6; i++ {
		fromHash = addCommit(t, repo, dir, fmt.Sprintf("f%d.txt", i), []byte(fmt.Sprintf("base-%d\n", i)), fmt.Sprintf("init-%d", i))
	}
	for i := 0; i < 6; i++ {
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), []byte(fmt.Sprintf("base-%d\nchanged-%d\n", i, i)), 0o644)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("failed to add: %v", err)
	}
	toHash, err := wt.Commit("update-all", defaultCommitOpts())
	if err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	fromCommit, err := repo.CommitObject(fromHash)
	if err != nil {
		t.Fatalf("failed to load fromCommit: %v", err)
	}
	toCommit, err := repo.CommitObject(toHash)
	if err != nil {
		t.Fatalf("failed to load toCommit: %v", err)
	}

	// Modify working tree as well for working-tree concurrency test.
	mustWriteFile(t, filepath.Join(dir, "f0.txt"), []byte("base-0\nwt-0\n"), 0o644)

	commitProvider, err := NewFileDiffProvider(&ResolvedCommits{
		FromCommit: fromCommit,
		ToCommit:   toCommit,
	}, dir, FileDiffOptions{})
	if err != nil {
		t.Fatalf("commit provider init failed: %v", err)
	}

	wtProvider, err := NewFileDiffProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    toCommit,
	}, dir, FileDiffOptions{})
	if err != nil {
		t.Fatalf("wt provider init failed: %v", err)
	}

	const workers = 16
	const iters = 20

	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)

	for w := 0; w < workers; w++ {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % 6
				path := fmt.Sprintf("f%d.txt", idx)
				patch, loadErr := commitProvider.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("commit load %s: %w", path, loadErr)
					return
				}
				want := fmt.Sprintf("+changed-%d", idx)
				if !strings.Contains(patch.Diff, want) {
					errCh <- fmt.Errorf("commit load %s missing %q", path, want)
					return
				}
			}
		}(w)

		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % 6
				path := fmt.Sprintf("f%d.txt", idx)
				patch, loadErr := wtProvider.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("wt load %s: %w", path, loadErr)
					return
				}
				if idx == 0 && !strings.Contains(patch.Diff, "+wt-0") {
					errCh <- fmt.Errorf("wt load f0.txt missing +wt-0")
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

func TestFormatByteSize(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{2 * 1024 * 1024, "2.0 MiB"},
	}
	for _, tc := range tests {
		if got := formatByteSize(tc.n); got != tc.want {
			t.Errorf("formatByteSize(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestFileDiffProvider_WorkingTreeSymlinkEscape(t *testing.T) {
	repoDir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, repoDir, "a.txt", []byte("hello\n"), "init")
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	linkPath := filepath.Join(repoDir, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skipf("symlinks not supported in this environment: %v", err)
	}

	headCommit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("get HEAD commit: %v", err)
	}

	provider, err := NewFileDiffProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    headCommit,
	}, repoDir, FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider: %v", err)
	}

	_, err = provider.Load("escape.txt")
	if err == nil {
		t.Fatalf("expected error for symlink escaping repository root, got nil")
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 2 {
		t.Errorf("expected input ExitCodeError(2), got %v", err)
	}
}
