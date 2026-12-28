package gitutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestDiffCommits_BinaryAndText(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	// Commit 1: Text file + binary file
	binaryData1 := []byte{0x00, 0x01, 0x02, 0x03}
	commitTestFile(t, dir, "data.bin", binaryData1, "initial binary")
	c1 := commitTestFile(t, dir, "text.txt", []byte("line 1\nline 2\n"), "initial text")

	// Commit 2: Modify text file, modify binary file
	binaryData2 := []byte{0x00, 0x01, 0xFF, 0xFE}
	commitTestFile(t, dir, "data.bin", binaryData2, "update binary")
	c2 := commitTestFile(t, dir, "text.txt", []byte("line 1\nline 2 modified\nline 3\n"), "update text")

	diffs, err := DiffCommits(context.Background(), testRepoContext(dir), c1, c2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	foundBin := false
	foundText := false

	for _, d := range diffs {
		if d.Path == "data.bin" {
			foundBin = true
			if !d.IsBinary || d.Added != 0 || d.Deleted != 0 {
				t.Errorf("binary file diff must have IsBinary:true and Added:0, Deleted:0: %+v", d)
			}
		}
		if d.Path == "text.txt" {
			foundText = true
			if d.IsBinary || d.Added != 2 || d.Deleted != 1 {
				t.Errorf("text file diff unexpected: %+v", d)
			}
		}
	}

	if !foundBin || !foundText {
		t.Errorf("missing expected diff entries: bin=%v, text=%v", foundBin, foundText)
	}
}

func TestDiffCommitsStream_WithPreFilter(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	h1 := commitTestFile(t, dir, "src/main.go", []byte("package main\n\nfunc main() {}\n"), "c1")
	_ = commitTestFile(t, dir, "pkg/util.go", []byte("package util\n"), "c2")
	_ = commitTestFile(t, dir, "src/vendor/lib.go", []byte("// vendor code\n"), "c3")
	h4 := commitTestFile(t, dir, "src/main.go", []byte("package main\n\nfunc main() {\n\tprintln(\"hello\")\n}\n"), "c4")

	// Filter: only src/ target, exclude vendor/**
	pf := filter.NewPathFilter("src/", []string{"vendor/**", "src/vendor/**"})

	var streamedDiffs []model.FileDiff
	err := DiffCommitsStream(context.Background(), testRepoContext(dir), h1, h4, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
		streamedDiffs = append(streamedDiffs, d)
		return nil
	})
	if err != nil {
		t.Fatalf("DiffCommitsStream failed: %v", err)
	}

	// Only src/main.go should be present.
	// pkg/util.go (outside target) and src/vendor/lib.go (excluded) must be skipped.
	if len(streamedDiffs) != 1 {
		t.Fatalf("expected 1 diff, got %d: %+v", len(streamedDiffs), streamedDiffs)
	}
	if streamedDiffs[0].Path != "src/main.go" {
		t.Errorf("expected src/main.go, got %s", streamedDiffs[0].Path)
	}
}

func collectDiffsByPath(diffs []model.FileDiff) map[string]model.FileDiff {
	out := make(map[string]model.FileDiff, len(diffs))
	for _, d := range diffs {
		out[d.Path] = d
	}
	return out
}

func TestDiffCommitsStream(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "keep.txt", []byte("a\nb\n"), "c1")
	_ = commitTestFile(t, dir, "old.txt", []byte("line1\nline2\n"), "add old")
	_ = commitTestFile(t, dir, "del.txt", []byte("gone1\ngone2\n"), "add del")
	_ = commitTestFile(t, dir, "bin.dat", []byte{0x00, 0x01, 0x02}, "add bin")
	cBase := runTestGit(t, dir, "rev-parse", "HEAD")

	// Modify keep.txt, rename old.txt -> new.txt, delete del.txt, update bin.dat, add added.txt.
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("a\nb-mod\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, dir, "mv", "old.txt", "new.txt")
	runTestGit(t, dir, "rm", "del.txt")
	if err := os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0x00, 0xFF, 0xFE, 0xFD}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "added.txt"), []byte("x\ny\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, dir, "add", "-A")
	runTestGit(t, dir, "commit", "-m", "changes")
	cTip := runTestGit(t, dir, "rev-parse", "HEAD")

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	wantAll := map[string]model.FileDiff{
		"keep.txt":  {Path: "keep.txt", Added: 2, Deleted: 1, Status: model.FileStatusModified},
		"old.txt":   {Path: "old.txt", Added: 0, Deleted: 2, Status: model.FileStatusDeleted},
		"new.txt":   {Path: "new.txt", Added: 2, Deleted: 0, Status: model.FileStatusAdded},
		"del.txt":   {Path: "del.txt", Added: 0, Deleted: 2, Status: model.FileStatusDeleted},
		"bin.dat":   {Path: "bin.dat", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
		"added.txt": {Path: "added.txt", Added: 2, Deleted: 0, Status: model.FileStatusAdded},
	}

	t.Run("add modify delete binary and rename split", func(t *testing.T) {
		diffs, err := DiffCommits(context.Background(), repoCtx, cBase, cTip)
		if err != nil {
			t.Fatalf("DiffCommits: %v", err)
		}
		got := collectDiffsByPath(diffs)
		if !reflect.DeepEqual(got, wantAll) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, wantAll)
		}
	})

	t.Run("same commit fast path returns empty", func(t *testing.T) {
		called := false
		if err := DiffCommitsStream(context.Background(), repoCtx, cTip, cTip, DiffOptions{}, func(d model.FileDiff) error {
			called = true
			return nil
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if called {
			t.Errorf("expected consumer not to be called for identical commits")
		}
	})

	t.Run("resists user diff config overrides", func(t *testing.T) {
		configKeys := []struct{ k, v string }{
			{"diff.renames", "copies"},
			{"diff.noprefix", "true"},
			{"diff.mnemonicPrefix", "true"},
			{"diff.algorithm", "patience"},
			{"diff.ignoreSubmodules", "all"},
			{"color.diff", "always"},
			{"color.ui", "always"},
		}
		for _, kv := range configKeys {
			runTestGit(t, dir, "config", kv.k, kv.v)
		}
		t.Cleanup(func() {
			for _, kv := range configKeys {
				runTestGit(t, dir, "config", "--unset-all", kv.k)
			}
		})
		diffs, err := DiffCommits(context.Background(), repoCtx, cBase, cTip)
		if err != nil {
			t.Fatalf("DiffCommits with hostile config: %v", err)
		}
		got := collectDiffsByPath(diffs)
		if !reflect.DeepEqual(got, wantAll) {
			t.Fatalf("hostile config changed diffs:\ngot:\n%+v\nwant:\n%+v", got, wantAll)
		}
	})

	t.Run("path filter and early consumer error", func(t *testing.T) {
		pf := filter.NewPathFilter("", []string{"*.dat", "old.txt"})
		var filtered []model.FileDiff
		if err := DiffCommitsStream(context.Background(), repoCtx, cBase, cTip, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
			filtered = append(filtered, d)
			return nil
		}); err != nil {
			t.Fatalf("DiffCommitsStream: %v", err)
		}
		m := collectDiffsByPath(filtered)
		if _, hasBin := m["bin.dat"]; hasBin {
			t.Errorf("expected bin.dat to be filtered out")
		}
		if _, hasOld := m["old.txt"]; hasOld {
			t.Errorf("expected old.txt to be filtered out")
		}

		sentinel := errors.New("stop now")
		calls := 0
		err := DiffCommitsStream(context.Background(), repoCtx, cBase, cTip, DiffOptions{}, func(d model.FileDiff) error {
			calls++
			return sentinel
		})
		if !errors.Is(err, sentinel) || calls != 1 {
			t.Fatalf("got (err=%v, calls=%d), want (sentinel, 1)", err, calls)
		}

		// Consumer returning errStreamStop must still propagate errStreamStop verbatim.
		err = DiffCommitsStream(context.Background(), repoCtx, cBase, cTip, DiffOptions{}, func(d model.FileDiff) error {
			return errStreamStop
		})
		if !errors.Is(err, errStreamStop) {
			t.Fatalf("expected errStreamStop to propagate from consumer, got %v", err)
		}
	})

	t.Run("bare repo, .git dir, and linked worktree commit diffs", func(t *testing.T) {
		bareDir := filepath.Join(t.TempDir(), "bare.git")
		runTestGit(t, "", "clone", "--bare", dir, bareDir)
		bareCtx, err := OpenRepository(context.Background(), bareDir)
		if err != nil {
			t.Fatalf("OpenRepository(bare): %v", err)
		}
		if !bareCtx.IsBare || bareCtx.HasWorkTree {
			t.Fatalf("expected bare context, got %+v", bareCtx)
		}
		diffs, err := DiffCommits(context.Background(), bareCtx, cBase, cTip)
		if err != nil {
			t.Fatalf("DiffCommits(bare): %v", err)
		}
		if got := collectDiffsByPath(diffs); !reflect.DeepEqual(got, wantAll) {
			t.Fatalf("bare DiffCommits mismatch:\ngot:\n%+v\nwant:\n%+v", got, wantAll)
		}

		dotGitCtx, err := OpenRepository(context.Background(), filepath.Join(dir, ".git"))
		if err != nil {
			t.Fatalf("OpenRepository(.git): %v", err)
		}
		dotGitDiffs, err := DiffCommits(context.Background(), dotGitCtx, cBase, cTip)
		if err != nil {
			t.Fatalf("DiffCommits(.git): %v", err)
		}
		if got := collectDiffsByPath(dotGitDiffs); !reflect.DeepEqual(got, wantAll) {
			t.Fatalf(".git DiffCommits mismatch:\ngot:\n%+v\nwant:\n%+v", got, wantAll)
		}

		wtDir := addTestWorktree(t, dir, "wt-diff", c1)
		wtCtx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wt): %v", err)
		}
		wtDiffs, err := DiffCommits(context.Background(), wtCtx, cBase, cTip)
		if err != nil {
			t.Fatalf("DiffCommits(wt): %v", err)
		}
		if got := collectDiffsByPath(wtDiffs); !reflect.DeepEqual(got, wantAll) {
			t.Fatalf("wt DiffCommits mismatch:\ngot:\n%+v\nwant:\n%+v", got, wantAll)
		}
	})

	t.Run("invalid arguments return ExitCodeError(1)", func(t *testing.T) {
		assertRuntimeErr := func(name string, err error) {
			t.Helper()
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("%s: expected ExitCodeError(1), got %v", name, err)
			}
		}
		assertRuntimeErr("nil repoCtx", DiffCommitsStream(context.Background(), nil, cBase, cTip, DiffOptions{}, func(model.FileDiff) error { return nil }))
		assertRuntimeErr("invalid fromHash", DiffCommitsStream(context.Background(), repoCtx, "bad", cTip, DiffOptions{}, func(model.FileDiff) error { return nil }))
		assertRuntimeErr("zero toHash", DiffCommitsStream(context.Background(), repoCtx, cBase, strings.Repeat("0", 40), DiffOptions{}, func(model.FileDiff) error { return nil }))
		assertRuntimeErr("nonexistent commit", DiffCommitsStream(context.Background(), repoCtx, cBase, strings.Repeat("f", 40), DiffOptions{}, func(model.FileDiff) error { return nil }))
	})
}

func TestDiffCommitsStream_ModeOnlyChange(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable mode bit tests skipped on Windows")
	}

	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "script.sh", []byte("#!/bin/sh\necho ok\n"), "init script")
	runTestGit(t, dir, "update-index", "--chmod=+x", "script.sh")
	runTestGit(t, dir, "commit", "-m", "chmod +x")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	var got []model.FileDiff
	err = DiffCommitsStream(context.Background(), repoCtx, c1, c2, DiffOptions{}, func(d model.FileDiff) error {
		got = append(got, d)
		return nil
	})
	if err != nil {
		t.Fatalf("DiffCommitsStream: %v", err)
	}
	want := []model.FileDiff{{Path: "script.sh", Added: 0, Deleted: 0, IsBinary: false, Status: model.FileStatusModified}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestDiffCommits_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	c2 := commitTestFile(t, dir, "a.txt", []byte("1\n2\n"), "c2")
	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), testBaseTime())
	defer deadlineCancel()

	t.Run("DiffCommitsStream canceled with distinct hashes", func(t *testing.T) {
		called := false
		err := DiffCommitsStream(canceledCtx, repoCtx, c1, c2, DiffOptions{}, func(model.FileDiff) error {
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

	t.Run("DiffCommitsStream canceled with identical hashes", func(t *testing.T) {
		err := DiffCommitsStream(canceledCtx, repoCtx, c1, c1, DiffOptions{}, func(model.FileDiff) error {
			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
		}
	})

	t.Run("DiffCommits deadline exceeded", func(t *testing.T) {
		_, err := DiffCommits(deadlineCtx, repoCtx, c1, c2)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
	})

	t.Run("mid-stream cancellation inside consumer stops immediately", func(t *testing.T) {
		c3 := commitTestFile(t, dir, "b.txt", []byte("b\n"), "c3")
		commitTestFile(t, dir, "c.txt", []byte("c\n"), "c4")
		c4 := runTestGit(t, dir, "rev-parse", "HEAD")
		_ = c3

		ctx, cancel := context.WithCancel(context.Background())
		var count int
		err := DiffCommitsStream(ctx, repoCtx, c1, c4, DiffOptions{}, func(model.FileDiff) error {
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

	t.Run("nil context succeeds", func(t *testing.T) {
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		diffs, err := DiffCommits(nil, repoCtx, c1, c2)
		if err != nil {
			t.Fatalf("DiffCommits(nil): %v", err)
		}
		if len(diffs) != 1 || diffs[0].Path != "a.txt" {
			t.Errorf("unexpected diffs: %+v", diffs)
		}
	})
}

func TestDiffCommitsStream_TargetPathspecPushdown(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	repoCtx := testRepoContext(dir)

	c1 := commitTestFile(t, dir, "base.txt", []byte("base\n"), "base")
	commitTestFile(t, dir, "src/api/keep.go", []byte("package api\n"), "keep")
	commitTestFile(t, dir, "src/api/drop.go", []byte("package api\n"), "drop")
	commitTestFile(t, dir, "src/api/gen/skip.go", []byte("package gen\n"), "skip")
	commitTestFile(t, dir, "src/api/gen/reinclude.go", []byte("package gen\n"), "reinclude")
	commitTestFile(t, dir, "src/api2/sibling.go", []byte("package api2\n"), "sibling")
	commitTestFile(t, dir, "dir[1]/item.go", []byte("package bracket\n"), "bracket")
	if runtime.GOOS != "windows" {
		commitTestFile(t, dir, "a*b/star.go", []byte("package star\n"), "star")
	}
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	collect := func(pf *filter.PathFilter) []string {
		t.Helper()
		var paths []string
		err := DiffCommitsStream(context.Background(), repoCtx, c1, c2, DiffOptions{PathFilter: pf}, func(d model.FileDiff) error {
			paths = append(paths, d.Path)
			return nil
		})
		if err != nil {
			t.Fatalf("DiffCommitsStream failed: %v", err)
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

	t.Run("regular file name with trailing slash returns empty", func(t *testing.T) {
		if got := collect(filter.NewPathFilter("base.txt/", nil)); len(got) != 0 {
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

	t.Run("glob star directory falls back safely", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows forbids '*' in filenames")
		}
		got := collect(filter.NewPathFilter("a*b/", nil))
		want := []string{"a*b/star.go"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

// Serial test: mutates PATH via installFakeGitScript.
func TestDiffCommitsStream_PathspecArgsVerification(t *testing.T) {
	dir := initTestGitRepo(t)
	repoCtx := testRepoContext(dir)
	c1 := commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	c2 := commitTestFile(t, dir, "src/api/a.go", []byte("package api\n"), "c2")

	logFile := filepath.Join(t.TempDir(), "args.log")
	quotedLogFile := "'" + strings.ReplaceAll(logFile, "'", "'\\''") + "'"
	installFakeGitScript(t, fmt.Sprintf("printf '%%s\\n' \"$*\" >> %s\nexec \"$REAL_GIT\" \"$@\"\n", quotedLogFile))

	runAndLastLine := func(pf *filter.PathFilter) string {
		t.Helper()
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatalf("truncate log: %v", err)
		}
		if err := DiffCommitsStream(context.Background(), repoCtx, c1, c2, DiffOptions{PathFilter: pf}, func(model.FileDiff) error {
			return nil
		}); err != nil {
			t.Fatalf("DiffCommitsStream failed: %v", err)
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

func TestDiffCommitsStream_IgnoreWhitespace(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")

	writeAndAdd := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
		runTestGit(t, dir, "add", "--", rel)
	}

	writeAndAdd("ws_only.txt", []byte("alpha\nbeta\n"))
	writeAndAdd("crlf_only.txt", []byte("line1\nline2\n"))
	writeAndAdd("mixed.txt", []byte("keep\n\tval := 1\nold := 2\n"))
	writeAndAdd("blank_only.txt", []byte("a\nb\n"))
	writeAndAdd("bin.dat", []byte{0x00, 0x01, 0x02, 0x03})
	writeAndAdd("src/ws_filtered.txt", []byte("foo\nbar\n"))
	writeAndAdd("src/mixed_filtered.txt", []byte("\tone\ntwo\n"))
	runTestGit(t, dir, "commit", "-m", "base")
	c1 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeAndAdd("ws_only.txt", []byte("alpha   \n\tbeta\n"))
	writeAndAdd("crlf_only.txt", []byte("line1\r\nline2\r\n"))
	writeAndAdd("mixed.txt", []byte("keep\n    val := 1\nnew := 3\n"))
	writeAndAdd("blank_only.txt", []byte("a\n\nb\n"))
	writeAndAdd("bin.dat", []byte{0x00, 0x01, 0xFF, 0xFE})
	writeAndAdd("empty.txt", []byte{})
	writeAndAdd("src/ws_filtered.txt", []byte("foo\t\n  bar  \n"))
	writeAndAdd("src/mixed_filtered.txt", []byte("    one\ntwo modified\n"))
	runTestGit(t, dir, "commit", "-m", "mixed changes")
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")

	writeAndAdd("ws_only.txt", []byte("  alpha\nbeta  \n"))
	runTestGit(t, dir, "commit", "-m", "ws only commit")
	c3 := runTestGit(t, dir, "rev-parse", "HEAD")

	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	collect := func(t *testing.T, from, to string, opts DiffOptions) map[string]model.FileDiff {
		t.Helper()
		out := make(map[string]model.FileDiff)
		if err := DiffCommitsStream(context.Background(), repoCtx, from, to, opts, func(d model.FileDiff) error {
			out[d.Path] = d
			return nil
		}); err != nil {
			t.Fatalf("DiffCommitsStream(%+v): %v", opts, err)
		}
		return out
	}

	t.Run("IgnoreWhitespace false keeps whitespace and CRLF changes", func(t *testing.T) {
		got := collect(t, c1, c2, DiffOptions{IgnoreWhitespace: false})
		want := map[string]model.FileDiff{
			"ws_only.txt":            {Path: "ws_only.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"crlf_only.txt":          {Path: "crlf_only.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"mixed.txt":              {Path: "mixed.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"blank_only.txt":         {Path: "blank_only.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified},
			"bin.dat":                {Path: "bin.dat", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
			"empty.txt":              {Path: "empty.txt", Added: 0, Deleted: 0, Status: model.FileStatusAdded},
			"src/ws_filtered.txt":    {Path: "src/ws_filtered.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
			"src/mixed_filtered.txt": {Path: "src/mixed_filtered.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("IgnoreWhitespace true omits ws and CRLF only and retains blank binary empty and real counts", func(t *testing.T) {
		got := collect(t, c1, c2, DiffOptions{IgnoreWhitespace: true})
		want := map[string]model.FileDiff{
			"mixed.txt":              {Path: "mixed.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
			"blank_only.txt":         {Path: "blank_only.txt", Added: 1, Deleted: 0, Status: model.FileStatusModified},
			"bin.dat":                {Path: "bin.dat", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
			"empty.txt":              {Path: "empty.txt", Added: 0, Deleted: 0, Status: model.FileStatusAdded},
			"src/mixed_filtered.txt": {Path: "src/mixed_filtered.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("IgnoreWhitespace true combined with PathFilter", func(t *testing.T) {
		pf := filter.NewPathFilter("src/", nil)
		got := collect(t, c1, c2, DiffOptions{PathFilter: pf, IgnoreWhitespace: true})
		want := map[string]model.FileDiff{
			"src/mixed_filtered.txt": {Path: "src/mixed_filtered.txt", Added: 1, Deleted: 1, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", got, want)
		}
	})

	t.Run("whitespace-only commit diff yields empty stream when IgnoreWhitespace true", func(t *testing.T) {
		if got := collect(t, c2, c3, DiffOptions{IgnoreWhitespace: true}); len(got) != 0 {
			t.Fatalf("expected empty diff map, got %+v", got)
		}
		gotNormal := collect(t, c2, c3, DiffOptions{IgnoreWhitespace: false})
		wantNormal := map[string]model.FileDiff{
			"ws_only.txt": {Path: "ws_only.txt", Added: 2, Deleted: 2, Status: model.FileStatusModified},
		}
		if !reflect.DeepEqual(gotNormal, wantNormal) {
			t.Fatalf("got:\n%+v\nwant:\n%+v", gotNormal, wantNormal)
		}
	})
}
