package gitutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func initTempRepoForFileDiff(t *testing.T) (string, string) {
	t.Helper()
	return initTestGitRepo(t), ""
}

func TestFileDiffProvider_NewErrors(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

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
				HeadHash:      "",
			},
			wantSub: "HEAD commit is required",
		},
		{
			name: "commit mode missing from commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      "",
				ToHash:        h,
			},
			wantSub: "from and to commits are required",
		},
		{
			name: "commit mode missing to commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      h,
				ToHash:        "",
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
			p, err := NewFileDiffProvider(tc.resolved, testRepoContext(dir), FileDiffOptions{})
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      h,
		ToHash:        h,
	}

	p, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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

	pZero, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{ContextLines: 0})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pZero.opts.ContextLines != DefaultDiffContextLines {
		t.Errorf("ContextLines(0) = %d, want %d", pZero.opts.ContextLines, DefaultDiffContextLines)
	}
}

func TestFileDiffProvider_CommitMode(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo

	// Base commit files
	commitTestFile(t, dir, "modified.txt", []byte("line1\nline2\nline3\n"), "c1-mod")
	commitTestFile(t, dir, "deleted.txt", []byte("gone1\ngone2\n"), "c1-del")
	commitTestFile(t, dir, "unchanged.txt", []byte("same\ncontent\n"), "c1-unch")
	commitTestFile(t, dir, "bin_from.bin", []byte{0x00, 0x01, 0x02, 0x03}, "c1-bin-from")
	commitTestFile(t, dir, "bin_to.bin", []byte("text initially\n"), "c1-bin-to")
	commitTestFile(t, dir, "bin_both.bin", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, "c1-bin-both")
	commitTestFile(t, dir, "large_from.txt", []byte(strings.Repeat("a", 120)), "c1-large-from")
	commitTestFile(t, dir, "large_to.txt", []byte("small\n"), "c1-large-to")
	commitTestFile(t, dir, "crlf.txt", []byte("one\r\ntwo\r\n"), "c1-crlf")
	commitTestFile(t, dir, "nonl.txt", []byte("alpha\nbeta"), "c1-nonl")
	commitTestFile(t, dir, "many_lines.txt", []byte("old\n"), "c1-many")
	commitTestFile(t, dir, "dir with spaces/日本語.txt", []byte("こんにちは\n"), "c1-unicode")
	fromHash := commitTestFile(t, dir, "a/b/c/d/e/f/deep.txt", []byte("deep1\n"), "c1-deep")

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

	deleteAndStageTestFile(t, dir, "deleted.txt")
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "c2")
	toHash := runTestGit(t, dir, "rev-parse", "HEAD")

	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      fromHash,
		ToHash:        toHash,
	}

	provider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
		largeLineProvider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
		crlfProvider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
		nonlProvider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
		ctx1Provider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo

	commitTestFile(t, dir, "unchanged.txt", []byte("stay\n"), "c1")
	commitTestFile(t, dir, "mod_unstaged.txt", []byte("a\nb\n"), "c2")
	commitTestFile(t, dir, "mod_staged.txt", []byte("x\ny\n"), "c3")
	commitTestFile(t, dir, "deleted.txt", []byte("bye1\nbye2\n"), "c4")
	commitTestFile(t, dir, "bin_mod.bin", []byte{0x00, 0x01, 0x02}, "c5")
	commitTestFile(t, dir, "bin_same.bin", []byte{0x00, 0xaa, 0xbb}, "c6")
	commitTestFile(t, dir, "text_to_bin.dat", []byte("plain text\n"), "c7")
	commitTestFile(t, dir, "bin_to_text.dat", []byte{0x00, 0x10, 0x20}, "c8")
	commitTestFile(t, dir, "large_head.txt", []byte(strings.Repeat("h", 120)), "c9")
	commitTestFile(t, dir, "large_disk.txt", []byte("tiny\n"), "c10")
	headHash := commitTestFile(t, dir, "sub/inside.txt", []byte("inside\n"), "c11")

	// Working tree modifications
	mustWriteFile(t, filepath.Join(dir, "mod_unstaged.txt"), []byte("a\nb-unstaged\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "mod_staged.txt"), []byte("x\ny-staged\n"), 0o644)
	runTestGit(t, dir, "add", "--", "mod_staged.txt")
	mustWriteFile(t, filepath.Join(dir, "added_tracked.txt"), []byte("added1\nadded2\n"), 0o755)
	runTestGit(t, dir, "add", "--", "added_tracked.txt")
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
		HeadHash:      headHash,
	}

	provider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
		truncProvider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo

	var fromHash string
	for i := 0; i < 6; i++ {
		fromHash = commitTestFile(t, dir, fmt.Sprintf("f%d.txt", i), []byte(fmt.Sprintf("base-%d\n", i)), fmt.Sprintf("init-%d", i))
	}
	for i := 0; i < 6; i++ {
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), []byte(fmt.Sprintf("base-%d\nchanged-%d\n", i, i)), 0o644)
	}
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "update-all")
	toHash := runTestGit(t, dir, "rev-parse", "HEAD")

	// Modify working tree as well for working-tree concurrency test.
	mustWriteFile(t, filepath.Join(dir, "f0.txt"), []byte("base-0\nwt-0\n"), 0o644)

	commitProvider, err := NewFileDiffProvider(&ResolvedCommits{
		FromHash: fromHash,
		ToHash:   toHash,
	}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("commit provider init failed: %v", err)
	}

	wtProvider, err := NewFileDiffProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      toHash,
	}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("wt provider init failed: %v", err)
	}

	const workers = 6
	const iters = 4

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
	t.Parallel()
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
	t.Parallel()
	repoDir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, repoDir, "a.txt", []byte("hello\n"), "init")
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	linkPath := filepath.Join(repoDir, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skipf("symlinks not supported in this environment: %v", err)
	}

	provider, err := NewFileDiffProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      h,
	}, testRepoContext(repoDir), FileDiffOptions{})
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

func TestFileDiffProvider_IgnoreWhitespace_Commits(t *testing.T) {
	t.Parallel()
	t.Run("whitespace-only indent, tab/space, and CRLF changes return No non-whitespace changes", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "main.go", []byte("func main() {\n\tfoo()\n  bar()\n}\n"), "c1")
		h2 := commitTestFile(t, repoDir, "main.go", []byte("func main() {\r\n    foo()\r\n\t\tbar()   \r\n}\r\n"), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		normal, err := p.Load("main.go")
		if err != nil {
			t.Fatalf("Load normal: %v", err)
		}
		if normal.Diff == "" {
			t.Fatalf("expected normal diff to be non-empty, got message %q", normal.Message)
		}

		ignWS, err := p.LoadWithOptions("main.go", true)
		if err != nil {
			t.Fatalf("LoadWithOptions ignoreWS: %v", err)
		}
		if ignWS.Diff != "" {
			t.Fatalf("expected empty diff with ignoreWS=true, got:\n%s", ignWS.Diff)
		}
		if ignWS.Message != "No non-whitespace changes" {
			t.Errorf("got message %q, want %q", ignWS.Message, "No non-whitespace changes")
		}
	})

	t.Run("mixed whitespace and logic change preserves original indentation and hunk line numbers", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		src := strings.Join([]string{
			"package p",
			"",
			"func f() int {",
			"\tx := 1",
			"\ty := 2",
			"\tz := 3",
			"\tw := 4",
			"\treturn x + y + z + w",
			"}",
			"",
		}, "\n")
		dst := strings.Join([]string{
			"package p",
			"",
			"func f() int {",
			"    x := 1",
			"    y := 2",
			"    z := 30",
			"    w := 4",
			"    return x + y + z + w",
			"}",
			"",
		}, "\n")
		h1 := commitTestFile(t, repoDir, "p.go", []byte(src), "c1")
		h2 := commitTestFile(t, repoDir, "p.go", []byte(dst), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{ContextLines: 1})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("p.go", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		if !strings.Contains(patch.Diff, "@@ -5,3 +5,3 @@") {
			t.Errorf("expected exact hunk header @@ -5,3 +5,3 @@, got:\n%s", patch.Diff)
		}
		if !strings.Contains(patch.Diff, "-\tz := 3") || !strings.Contains(patch.Diff, "+    z := 30") {
			t.Errorf("expected original indentation preserved in diff, got:\n%s", patch.Diff)
		}
		if strings.Contains(patch.Diff, "-\tx := 1") || strings.Contains(patch.Diff, "+    x := 1") {
			t.Errorf("whitespace-only line x := 1 should not appear as changed:\n%s", patch.Diff)
		}
	})

	t.Run("full-width Japanese space is preserved and detected as change", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "ja.txt", []byte("あいう\n"), "c1")
		h2 := commitTestFile(t, repoDir, "ja.txt", []byte("あ\u3000いう\n"), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("ja.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		if !strings.Contains(patch.Diff, "-あいう") || !strings.Contains(patch.Diff, "+あ\u3000いう") {
			t.Errorf("expected full-width space diff to be preserved, got:\n%s", patch.Diff)
		}
	})

	t.Run("EOF line without trailing newline matched as Equal followed by deletion", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "eof.txt", []byte("keep\nold-tail"), "c1")
		h2 := commitTestFile(t, repoDir, "eof.txt", []byte("  keep"), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("eof.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		if !strings.Contains(patch.Diff, "-old-tail") {
			t.Errorf("expected deleted tail line in diff, got:\n%s", patch.Diff)
		}
		if strings.Contains(patch.Diff, "-keep") {
			t.Errorf("expected whitespace-matched 'keep' line to stay Equal, got:\n%s", patch.Diff)
		}
	})

	t.Run("binary and oversized files remain handled safely", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "bin.dat", []byte{0x00, 0x01, 0x02}, "c1")
		h2 := commitTestFile(t, repoDir, "bin.dat", []byte{0x00, 0x01, 0x03}, "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{MaxFileBytes: 16})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		binPatch, err := p.LoadWithOptions("bin.dat", true)
		if err != nil {
			t.Fatalf("LoadWithOptions binary: %v", err)
		}
		if !binPatch.IsBinary {
			t.Errorf("expected IsBinary=true, got %+v", binPatch)
		}

		h3 := commitTestFile(t, repoDir, "big.txt", []byte(strings.Repeat("a\n", 20)), "c3")
		h4 := commitTestFile(t, repoDir, "big.txt", []byte(strings.Repeat("b\n", 20)), "c4")
		pBig, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h3, ToHash: h4}, testRepoContext(repoDir), FileDiffOptions{MaxFileBytes: 16})
		if err != nil {
			t.Fatalf("NewFileDiffProvider big: %v", err)
		}
		bigPatch, err := pBig.LoadWithOptions("big.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions big: %v", err)
		}
		if !bigPatch.Truncated || !strings.Contains(bigPatch.Message, "too large") {
			t.Errorf("expected truncated oversized file message, got %+v", bigPatch)
		}
	})
}

func TestFileDiffProvider_IgnoreWhitespace_WorkingTree(t *testing.T) {
	t.Parallel()
	repoDir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, repoDir, "wt.go", []byte("func a() {\n\treturn\n}\n"), "init")
	if err := os.WriteFile(filepath.Join(repoDir, "wt.go"), []byte("func a() {\r\n    return\r\n}\r\n"), 0o644); err != nil {
		t.Fatalf("write wt.go: %v", err)
	}

	p, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: h}, testRepoContext(repoDir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider: %v", err)
	}

	normal, err := p.Load("wt.go")
	if err != nil {
		t.Fatalf("Load normal: %v", err)
	}
	if normal.Diff == "" {
		t.Fatalf("expected non-empty normal diff")
	}

	ignWS, err := p.LoadWithOptions("wt.go", true)
	if err != nil {
		t.Fatalf("LoadWithOptions: %v", err)
	}
	if ignWS.Diff != "" || ignWS.Message != "No non-whitespace changes" {
		t.Errorf("unexpected ignoreWS working tree patch: %+v", ignWS)
	}
}

func TestFileDiffProvider_IgnoreWhitespace_EdgeCases(t *testing.T) {
	t.Parallel()
	t.Run("pure whitespace-only lines added and deleted vs reformatted", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "ws_lines.txt", []byte("alpha\n   \nbeta\n"), "c1")
		h2 := commitTestFile(t, repoDir, "ws_lines.txt", []byte("alpha\n\t\t\nbeta\n\n   \n"), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("ws_lines.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		if patch.Diff == "" {
			t.Fatalf("expected added blank/whitespace-only lines to produce a diff, got message %q", patch.Message)
		}
		if strings.Contains(patch.Diff, "-   ") || strings.Contains(patch.Diff, "+\t\t") {
			t.Errorf("expected reformatted whitespace-only line between alpha and beta to stay Equal:\n%s", patch.Diff)
		}
		if !strings.Contains(patch.Diff, "+\n") && !strings.HasSuffix(patch.Diff, "+") {
			t.Errorf("expected inserted blank line in diff:\n%s", patch.Diff)
		}
		if !strings.Contains(patch.Diff, "+   ") {
			t.Errorf("expected inserted whitespace-only line in diff:\n%s", patch.Diff)
		}

		// Deleting a whitespace-only line also surfaces as a deleted blank line.
		pRev, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h2, ToHash: h1}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider reverse: %v", err)
		}
		revPatch, err := pRev.LoadWithOptions("ws_lines.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions reverse: %v", err)
		}
		if !strings.Contains(revPatch.Diff, "-   ") {
			t.Errorf("expected deleted whitespace-only line in reverse diff:\n%s", revPatch.Diff)
		}
	})

	t.Run("empty fromContent (added) and empty toContent (deleted)", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "gone.txt", []byte("\tline1\n  line2\n"), "c1")
		deleteAndStageTestFile(t, repoDir, "gone.txt")
		mustWriteFile(t, filepath.Join(repoDir, "fresh.txt"), []byte("  new1\n\tnew2\n"), 0o644)
		mustWriteFile(t, filepath.Join(repoDir, "blank_new.txt"), []byte(""), 0o644)
		runTestGit(t, repoDir, "add", ".")
		runTestGit(t, repoDir, "commit", "-m", "c2")
		h2 := runTestGit(t, repoDir, "rev-parse", "HEAD")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		addPatch, err := p.LoadWithOptions("fresh.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions fresh.txt: %v", err)
		}
		for _, want := range []string{"--- /dev/null", "+++ b/fresh.txt", "+  new1", "+\tnew2"} {
			if !strings.Contains(addPatch.Diff, want) {
				t.Errorf("added file diff missing %q:\n%s", want, addPatch.Diff)
			}
		}

		delPatch, err := p.LoadWithOptions("gone.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions gone.txt: %v", err)
		}
		for _, want := range []string{"--- a/gone.txt", "+++ /dev/null", "-\tline1", "-  line2"} {
			if !strings.Contains(delPatch.Diff, want) {
				t.Errorf("deleted file diff missing %q:\n%s", want, delPatch.Diff)
			}
		}

		// Empty added file has normalized "" == "" so returns No non-whitespace changes.
		emptyAddPatch, err := p.LoadWithOptions("blank_new.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions blank_new.txt: %v", err)
		}
		if emptyAddPatch.Diff != "" || emptyAddPatch.Message != "No non-whitespace changes" {
			t.Errorf("unexpected empty added file patch: %+v", emptyAddPatch)
		}
	})

	t.Run("multiple separate hunks separated by whitespace-only lines", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		src := strings.Join([]string{
			"line1",
			"\tchangeA_old",
			"\tws1",
			"\tws2",
			"\tws3",
			"\tws4",
			"\tchangeB_old",
			"line8",
			"",
		}, "\n")
		dst := strings.Join([]string{
			"line1",
			"    changeA_new",
			"    ws1",
			"    ws2",
			"    ws3",
			"    ws4",
			"    changeB_new",
			"line8",
			"",
		}, "\n")
		h1 := commitTestFile(t, repoDir, "multi.go", []byte(src), "c1")
		h2 := commitTestFile(t, repoDir, "multi.go", []byte(dst), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{ContextLines: 1})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("multi.go", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		gotHunks := 0
		for _, ln := range strings.Split(patch.Diff, "\n") {
			if strings.HasPrefix(ln, "@@ ") {
				gotHunks++
			}
		}
		if gotHunks != 2 {
			t.Errorf("expected 2 separate hunks, got %d:\n%s", gotHunks, patch.Diff)
		}
		if !strings.Contains(patch.Diff, "@@ -1,3 +1,3 @@") || !strings.Contains(patch.Diff, "@@ -6,3 +6,3 @@") {
			t.Errorf("expected exact hunk headers @@ -1,3 +1,3 @@ and @@ -6,3 +6,3 @@:\n%s", patch.Diff)
		}
		if !strings.Contains(patch.Diff, "-\tchangeA_old") || !strings.Contains(patch.Diff, "+    changeA_new") ||
			!strings.Contains(patch.Diff, "-\tchangeB_old") || !strings.Contains(patch.Diff, "+    changeB_new") {
			t.Errorf("expected both logic changes in separate hunks:\n%s", patch.Diff)
		}
		for i := 1; i <= 4; i++ {
			wsLine := fmt.Sprintf("ws%d", i)
			if strings.Contains(patch.Diff, "-\t"+wsLine) || strings.Contains(patch.Diff, "+    "+wsLine) {
				t.Errorf("whitespace-only line %s should not appear as changed:\n%s", wsLine, patch.Diff)
			}
		}
	})

	t.Run("MaxDiffLines truncation with ignoreWhitespace=true", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		var oldBuf, newBuf strings.Builder
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&oldBuf, "\titem_%02d\n", i)
			fmt.Fprintf(&newBuf, "    item_%02d_changed\n", i)
		}
		h1 := commitTestFile(t, repoDir, "trunc.txt", []byte(oldBuf.String()), "c1")
		h2 := commitTestFile(t, repoDir, "trunc.txt", []byte(newBuf.String()), "c2")

		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{MaxDiffLines: 12})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		patch, err := p.LoadWithOptions("trunc.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions: %v", err)
		}
		if !patch.Truncated {
			t.Fatalf("expected Truncated=true, got %+v", patch)
		}
		if gotLines := len(strings.Split(patch.Diff, "\n")); gotLines != 12 {
			t.Errorf("expected 12 diff lines after truncation, got %d:\n%s", gotLines, patch.Diff)
		}
		if !strings.Contains(patch.Message, "truncated at 12 lines") {
			t.Errorf("unexpected truncation message: %q", patch.Message)
		}
	})

	t.Run("ASCII space and tab ignored while full-width space preserved", func(t *testing.T) {
		repoDir, repo := initTempRepoForFileDiff(t)
		_ = repo
		h1 := commitTestFile(t, repoDir, "ws_unicode.txt", []byte("a \tb  c\nあ\u3000い\n"), "c1")
		h2 := commitTestFile(t, repoDir, "ws_unicode.txt", []byte("abc\nあ\u3000い\n"), "c2")
		h3 := commitTestFile(t, repoDir, "ws_unicode.txt", []byte("abc\nあい\n"), "c3")

		pSame, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider same: %v", err)
		}
		samePatch, err := pSame.LoadWithOptions("ws_unicode.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions same: %v", err)
		}
		if samePatch.Diff != "" || samePatch.Message != "No non-whitespace changes" {
			t.Errorf("expected ASCII space/tab-only diff to be ignored, got %+v", samePatch)
		}

		pDiff, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h3}, testRepoContext(repoDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider diff: %v", err)
		}
		diffPatch, err := pDiff.LoadWithOptions("ws_unicode.txt", true)
		if err != nil {
			t.Fatalf("LoadWithOptions diff: %v", err)
		}
		if strings.Contains(diffPatch.Diff, "-a \tb  c") || strings.Contains(diffPatch.Diff, "+abc") {
			t.Errorf("expected ASCII space/tab line to match equal under git diff -w:\n%s", diffPatch.Diff)
		}
		if !strings.Contains(diffPatch.Diff, "-あ\u3000い") || !strings.Contains(diffPatch.Diff, "+あい") {
			t.Errorf("expected full-width space removal to be reported:\n%s", diffPatch.Diff)
		}
	})

	t.Run("EOF no-newline matched as Equal followed by Insert and both sides missing EOF newline", func(t *testing.T) {
		tests := []struct {
			name        string
			from        string
			to          string
			wantSubstrs []string
			forbid      []string
			checkLines  bool
		}{
			{
				name:        "from missing EOF newline, Equal then Insert",
				from:        "keep",
				to:          "  keep\nnew-tail\n",
				wantSubstrs: []string{"+new-tail"},
				forbid:      []string{"-keep"},
			},
			{
				name:        "both sides missing EOF newline with trailing change",
				from:        "keep\nold-tail",
				to:          "  keep\nnew-tail",
				wantSubstrs: []string{"-old-tail", "+new-tail"},
				forbid:      []string{"-keep", "-old-tail+new-tail"},
				checkLines:  true,
			},
			{
				name:        "both sides missing EOF newline, only indentation changed",
				from:        "keep\n\tsecond",
				to:          "  keep\n    second",
				wantSubstrs: nil,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				repoDir, repo := initTempRepoForFileDiff(t)
				_ = repo
				h1 := commitTestFile(t, repoDir, "eof.txt", []byte(tc.from), "c1")
				h2 := commitTestFile(t, repoDir, "eof.txt", []byte(tc.to), "c2")
				p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: h1, ToHash: h2}, testRepoContext(repoDir), FileDiffOptions{})
				if err != nil {
					t.Fatalf("NewFileDiffProvider: %v", err)
				}
				patch, err := p.LoadWithOptions("eof.txt", true)
				if err != nil {
					t.Fatalf("LoadWithOptions: %v", err)
				}
				if len(tc.wantSubstrs) == 0 {
					if patch.Diff != "" || patch.Message != "No non-whitespace changes" {
						t.Errorf("expected no non-whitespace changes, got %+v", patch)
					}
					return
				}
				for _, w := range tc.wantSubstrs {
					if !strings.Contains(patch.Diff, w) {
						t.Errorf("diff missing %q:\n%s", w, patch.Diff)
					}
				}
				for _, f := range tc.forbid {
					if strings.Contains(patch.Diff, f) {
						t.Errorf("diff unexpectedly contains %q:\n%s", f, patch.Diff)
					}
				}
				if tc.checkLines {
					foundDel, foundAdd := false, false
					for _, ln := range strings.Split(patch.Diff, "\n") {
						if ln == "-old-tail" {
							foundDel = true
						}
						if ln == "+new-tail" {
							foundAdd = true
						}
					}
					if !foundDel || !foundAdd {
						t.Errorf("expected separate -old-tail and +new-tail lines, got:\n%s", patch.Diff)
					}
				}
			})
		}
	})
}

func TestFileDiffProvider_ConcurrentLoadAndIgnoreWhitespace(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	var fromHash string
	for i := 0; i < 4; i++ {
		fromHash = commitTestFile(t, dir, fmt.Sprintf("f%d.txt", i), []byte(fmt.Sprintf("\tbase-%d\n", i)), fmt.Sprintf("init-%d", i))
	}
	for i := 0; i < 4; i++ {
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), []byte(fmt.Sprintf("    base-%d\n", i)), 0o644)
	}
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "ws-reformat")
	toHash := runTestGit(t, dir, "rev-parse", "HEAD")

	commitProvider, err := NewFileDiffProvider(&ResolvedCommits{FromHash: fromHash, ToHash: toHash}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("commitProvider: %v", err)
	}

	// Working tree changes: f0 has whitespace-only change vs c2.
	mustWriteFile(t, filepath.Join(dir, "f0.txt"), []byte("\t\tbase-0\r\n"), 0o644)
	wtProvider, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: toHash}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("wtProvider: %v", err)
	}

	const workers = 4
	const iters = 4
	var wg sync.WaitGroup
	errCh := make(chan error, workers*2)
	for w := 0; w < workers; w++ {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				path := fmt.Sprintf("f%d.txt", (id+j)%4)
				normal, loadErr := commitProvider.Load(path)
				if loadErr != nil {
					errCh <- loadErr
					return
				}
				if normal.Diff == "" {
					errCh <- fmt.Errorf("expected normal diff for %s", path)
					return
				}
				ign, loadErr := commitProvider.LoadWithOptions(path, true)
				if loadErr != nil {
					errCh <- loadErr
					return
				}
				if ign.Diff != "" || ign.Message != "No non-whitespace changes" {
					errCh <- fmt.Errorf("expected no non-ws diff for %s, got %+v", path, ign)
					return
				}
			}
		}(w)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				normal, loadErr := wtProvider.Load("f0.txt")
				if loadErr != nil {
					errCh <- loadErr
					return
				}
				if normal.Diff == "" {
					errCh <- fmt.Errorf("expected normal wt diff for f0.txt")
					return
				}
				ign, loadErr := wtProvider.LoadWithOptions("f0.txt", true)
				if loadErr != nil {
					errCh <- loadErr
					return
				}
				if ign.Diff != "" || ign.Message != "No non-whitespace changes" {
					errCh <- fmt.Errorf("expected no non-ws wt diff for f0.txt, got %+v", ign)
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
}

func TestFileDiffProvider_CloseCancelWorktreeAndHostileConfig(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "a.txt", []byte("one\ntwo\n"), "c1")
	c2 := commitTestFile(t, mainDir, "a.txt", []byte("one\ntwo-mod\nthree\n"), "c2")

	t.Run("close idempotent and rejects canceled/closed contexts", func(t *testing.T) {
		p, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, testRepoContext(mainDir), FileDiffOptions{})
		if err != nil {
			t.Fatalf("NewFileDiffProvider: %v", err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.LoadContext(ctx, "a.txt", false); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}

		if err := p.Close(); err != nil {
			t.Fatalf("first Close: %v", err)
		}
		if err := p.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		if _, err := p.Load("a.txt"); err == nil || !strings.Contains(err.Error(), "closed") {
			t.Fatalf("expected closed error after Close, got %v", err)
		}
		var zero FileDiffProvider
		if err := zero.Close(); err != nil {
			t.Fatalf("zero-value Close: %v", err)
		}
	})

	t.Run("bare repo and .git dir reject working tree mode", func(t *testing.T) {
		bareDir := filepath.Join(t.TempDir(), "bare.git")
		runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
		bareCtx, err := OpenRepository(context.Background(), bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare): %v", err)
		}
		dotGitCtx, err := OpenRepository(context.Background(), filepath.Join(mainDir, ".git"))
		if err != nil {
			t.Fatalf("OpenRepository(.git): %v", err)
		}
		if _, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, bareCtx, FileDiffOptions{}); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
			t.Fatalf("bare WT FileDiffProvider err = %v, want worktree required error", err)
		}
		if _, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, dotGitCtx, FileDiffOptions{}); err == nil || !strings.Contains(err.Error(), "requires a git worktree") {
			t.Fatalf(".git WT FileDiffProvider err = %v, want worktree required error", err)
		}
		// Commit mode works on bare repo.
		bareP, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, bareCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("bare commit FileDiffProvider: %v", err)
		}
		defer func() { _ = bareP.Close() }()
		patch, err := bareP.Load("a.txt")
		if err != nil || !strings.Contains(patch.Diff, "+two-mod") {
			t.Fatalf("bare Load = (%+v, %v), want +two-mod", patch, err)
		}
	})

	t.Run("linked worktree and hostile diff config", func(t *testing.T) {
		wtDir := addTestWorktree(t, mainDir, "wt-filediff", c2)
		if err := os.WriteFile(filepath.Join(wtDir, "a.txt"), []byte("one\ntwo-mod\nthree\nwt-line\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		configKeys := []struct{ k, v string }{
			{"diff.noprefix", "true"},
			{"diff.mnemonicPrefix", "true"},
			{"diff.renames", "copies"},
			{"color.diff", "always"},
		}
		for _, kv := range configKeys {
			runTestGit(t, mainDir, "config", kv.k, kv.v)
		}
		t.Cleanup(func() {
			for _, kv := range configKeys {
				runTestGit(t, mainDir, "config", "--unset-all", kv.k)
			}
		})

		wtCtx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wt): %v", err)
		}
		wtP, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, wtCtx, FileDiffOptions{})
		if err != nil {
			t.Fatalf("wt FileDiffProvider: %v", err)
		}
		defer func() { _ = wtP.Close() }()
		patch, err := wtP.Load("a.txt")
		if err != nil {
			t.Fatalf("wt Load: %v", err)
		}
		for _, want := range []string{"--- a/a.txt", "+++ b/a.txt", "+wt-line"} {
			if !strings.Contains(patch.Diff, want) {
				t.Errorf("wt diff missing %q:\n%s", want, patch.Diff)
			}
		}
	})
}

func TestFileDiffProvider_SmallMaxDiffLinesTruncates(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "mod.txt", []byte("a\nb\nc\n"), "c1")
	c2 := commitTestFile(t, mainDir, "mod.txt", []byte("a\nb-mod\nc\n"), "c2")
	c3 := commitTestFile(t, mainDir, "added.txt", []byte("x\ny\n"), "c3")

	modP, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, testRepoContext(mainDir), FileDiffOptions{MaxDiffLines: 3})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(mod): %v", err)
	}
	defer func() { _ = modP.Close() }()
	modPatch, err := modP.Load("mod.txt")
	if err != nil {
		t.Fatalf("Load(mod): %v", err)
	}
	if !modPatch.Truncated || modPatch.Diff == "" || !strings.Contains(modPatch.Message, "truncated") {
		t.Fatalf("modPatch = %+v, want truncated diff", modPatch)
	}
	if gotLines := len(strings.Split(modPatch.Diff, "\n")); gotLines != 3 {
		t.Fatalf("modPatch line count = %d, want 3", gotLines)
	}

	addP, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c2, ToHash: c3}, testRepoContext(mainDir), FileDiffOptions{MaxDiffLines: 3})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(add): %v", err)
	}
	defer func() { _ = addP.Close() }()
	addPatch, err := addP.Load("added.txt")
	if err != nil {
		t.Fatalf("Load(added): %v", err)
	}
	if !addPatch.Truncated || addPatch.Diff == "" || !strings.Contains(addPatch.Message, "truncated") {
		t.Fatalf("addPatch = %+v, want truncated diff", addPatch)
	}
}

func TestFileDiffProvider_WorkingTreeUntrackedEdgeCases(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "tracked.txt", []byte("t\n"), "init")

	if err := os.WriteFile(filepath.Join(mainDir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainDir, "noeol.txt"), []byte("line1\nline2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainDir, "bin.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c1}, testRepoContext(mainDir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider: %v", err)
	}
	defer func() { _ = p.Close() }()

	emptyPatch, err := p.Load("empty.txt")
	if err != nil || emptyPatch.Message != "No textual changes" || emptyPatch.Diff != "" {
		t.Fatalf("emptyPatch = (%+v, %v)", emptyPatch, err)
	}

	noeolPatch, err := p.Load("noeol.txt")
	if err != nil || !strings.Contains(noeolPatch.Diff, `\ No newline at end of file`) {
		t.Fatalf("noeolPatch = (%+v, %v)", noeolPatch, err)
	}

	binPatch, err := p.Load("bin.dat")
	if err != nil || !binPatch.IsBinary {
		t.Fatalf("binPatch = (%+v, %v)", binPatch, err)
	}

	truncP, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c1}, testRepoContext(mainDir), FileDiffOptions{MaxDiffLines: 2})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(trunc): %v", err)
	}
	defer func() { _ = truncP.Close() }()
	truncPatch, err := truncP.Load("noeol.txt")
	if err != nil || !truncPatch.Truncated || len(strings.Split(truncPatch.Diff, "\n")) != 2 {
		t.Fatalf("truncPatch = (%+v, %v)", truncPatch, err)
	}
}

func TestFileDiffProvider_ModeOnlyChanges(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable mode bit tests skipped on Windows")
	}

	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "script.sh", []byte("#!/bin/sh\necho ok\n"), "init script")
	runTestGit(t, dir, "update-index", "--chmod=+x", "script.sh")
	runTestGit(t, dir, "commit", "-m", "chmod +x")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	cp, err := NewFileDiffProvider(&ResolvedCommits{FromHash: c1, ToHash: c2}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(commit): %v", err)
	}
	defer func() { _ = cp.Close() }()

	cPatch, err := cp.Load("script.sh")
	if err != nil {
		t.Fatalf("commit Load: %v", err)
	}
	if cPatch.Diff != "" || cPatch.IsBinary || cPatch.Truncated || cPatch.Message != "No textual changes" {
		t.Errorf("commit mode-only patch = %+v, want empty No textual changes", cPatch)
	}
	cPatchWS, err := cp.LoadWithOptions("script.sh", true)
	if err != nil {
		t.Fatalf("commit LoadWithOptions(ws): %v", err)
	}
	if cPatchWS.Diff != "" || cPatchWS.Message != "No non-whitespace changes" {
		t.Errorf("commit mode-only ws patch = %+v, want No non-whitespace changes", cPatchWS)
	}

	// Working tree mode-only change exercises streamUnifiedDiffPatch's sawOutput && !hasHunk branch.
	if err := os.Chmod(filepath.Join(dir, "script.sh"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "script.sh"), 0o755) })

	wtp, err := NewFileDiffProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c2}, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("NewFileDiffProvider(WT): %v", err)
	}
	defer func() { _ = wtp.Close() }()

	wtPatch, err := wtp.Load("script.sh")
	if err != nil {
		t.Fatalf("WT Load: %v", err)
	}
	if wtPatch.Diff != "" || wtPatch.IsBinary || wtPatch.Truncated || wtPatch.Message != "No textual changes" {
		t.Errorf("WT mode-only patch = %+v, want empty No textual changes", wtPatch)
	}
	wtPatchWS, err := wtp.LoadWithOptions("script.sh", true)
	if err != nil {
		t.Fatalf("WT LoadWithOptions(ws): %v", err)
	}
	if wtPatchWS.Diff != "" || wtPatchWS.Message != "No non-whitespace changes" {
		t.Errorf("WT mode-only ws patch = %+v, want No non-whitespace changes", wtPatchWS)
	}
}
