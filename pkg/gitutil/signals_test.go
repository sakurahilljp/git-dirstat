package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestNewSignalProvider_ValidationAndNoEagerGit(t *testing.T) {
	validHash1 := "1111111111111111111111111111111111111111"
	validHash2 := "2222222222222222222222222222222222222222"
	zeroHash := strings.Repeat("0", 40)

	tests := []struct {
		name     string
		resolved *ResolvedCommits
		repoCtx  *RepositoryContext
		wantSub  string
	}{
		{
			name:     "nil resolved",
			resolved: nil,
			repoCtx:  &RepositoryContext{GitDir: "/repo/.git"},
			wantSub:  "resolved commits must not be nil",
		},
		{
			name:     "nil repoCtx",
			resolved: &ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			repoCtx:  nil,
			wantSub:  "repository context must not be nil",
		},
		{
			name:     "working tree without HasWorkTree",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: validHash1},
			repoCtx:  &RepositoryContext{RepoRoot: "/repo", GitDir: "/repo/.git", HasWorkTree: false},
			wantSub:  "requires a git worktree",
		},
		{
			name:     "working tree empty RepoRoot",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: validHash1},
			repoCtx:  &RepositoryContext{RepoRoot: "  ", GitDir: "/repo/.git", HasWorkTree: true},
			wantSub:  "requires a git worktree",
		},
		{
			name:     "working tree invalid HeadHash",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: "not-a-hash"},
			repoCtx:  &RepositoryContext{RepoRoot: "/repo", GitDir: "/repo/.git", HasWorkTree: true},
			wantSub:  "invalid HEAD commit hash",
		},
		{
			name:     "working tree zero HeadHash",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: zeroHash},
			repoCtx:  &RepositoryContext{RepoRoot: "/repo", GitDir: "/repo/.git", HasWorkTree: true},
			wantSub:  "invalid HEAD commit hash",
		},
		{
			name:     "commit diff empty GitDir",
			resolved: &ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			repoCtx:  &RepositoryContext{GitDir: "   "},
			wantSub:  "git directory is required",
		},
		{
			name:     "commit diff invalid FromHash",
			resolved: &ResolvedCommits{FromHash: "bad", ToHash: validHash2},
			repoCtx:  &RepositoryContext{GitDir: "/repo/.git"},
			wantSub:  "invalid base commit hash",
		},
		{
			name:     "commit diff zero FromHash",
			resolved: &ResolvedCommits{FromHash: zeroHash, ToHash: validHash2},
			repoCtx:  &RepositoryContext{GitDir: "/repo/.git"},
			wantSub:  "invalid base commit hash",
		},
		{
			name:     "commit diff invalid ToHash",
			resolved: &ResolvedCommits{FromHash: validHash1, ToHash: "bad"},
			repoCtx:  &RepositoryContext{GitDir: "/repo/.git"},
			wantSub:  "invalid target commit hash",
		},
		{
			name:     "commit diff zero ToHash",
			resolved: &ResolvedCommits{FromHash: validHash1, ToHash: zeroHash},
			repoCtx:  &RepositoryContext{GitDir: "/repo/.git"},
			wantSub:  "invalid target commit hash",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewSignalProvider(tc.resolved, tc.repoCtx, SignalOptions{})
			if err == nil {
				_ = p.Close()
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.wantSub)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitRuntimeError, got %T (%v)", err, err)
			}
		})
	}

	// Verify zero eager git subprocesses on construction and Close().
	t.Run("zero eager git calls on construction", func(t *testing.T) {
		fakeBin := writeFakeGitScript(t, "echo 'git should not be called' >&2\nexit 99")
		t.Setenv("PATH", fakeBin)

		pCommit, err := NewSignalProvider(
			&ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			&RepositoryContext{GitDir: "/nonexistent/.git", HasWorkTree: false},
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider(commit) failed: %v", err)
		}
		if err := pCommit.Close(); err != nil {
			t.Fatalf("pCommit.Close() failed: %v", err)
		}

		pWT, err := NewSignalProvider(
			&ResolvedCommits{IsWorkingTree: true, HeadHash: validHash1},
			&RepositoryContext{RepoRoot: "/nonexistent", GitDir: "/nonexistent/.git", HasWorkTree: true},
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider(wt) failed: %v", err)
		}
		if err := pWT.Close(); err != nil {
			t.Fatalf("pWT.Close() failed: %v", err)
		}
	})
}

func TestSignalProvider_CommitDiff_SameHashFastPath(t *testing.T) {
	fakeBin := writeFakeGitScript(t, "echo 'git should not be called' >&2\nexit 99")
	t.Setenv("PATH", fakeBin)

	h := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	p, err := NewSignalProvider(
		&ResolvedCommits{FromHash: h, ToHash: strings.ToUpper(h)},
		&RepositoryContext{GitDir: "/nonexistent/.git"},
		SignalOptions{},
	)
	if err != nil {
		t.Fatalf("NewSignalProvider failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(context.Background())
	if err != nil {
		t.Fatalf("LoadContext failed: %v", err)
	}
	if rep.Files == nil || rep.Dirs == nil {
		t.Fatalf("expected non-nil empty maps, got %+v", rep)
	}
	if len(rep.Files) != 0 || len(rep.Dirs) != 0 {
		t.Errorf("expected empty report for From==To, got %+v", rep)
	}
}

func TestSignalProvider_CommitDiff_MultiFileAndDirRollup(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	repo := initTestGitRepo(t)
	// Base commit with files that will be deleted or modified.
	stageTestFile(t, repo, "deleted.go", []byte("package main\n// FIXME: remove me\n"))
	stageTestFile(t, repo, "a/mid.go", []byte("package a\n// old line\n"))
	stageTestFile(t, repo, "clean.go", []byte("package main\nfunc ok() {}\n"))
	runTestGit(t, repo, "commit", "-m", "base")
	baseHash := runTestGit(t, repo, "rev-parse", "HEAD")

	// Target commit:
	// - root.go: TODO + DEBUG (false positive) + TEMPLATE (false positive)
	// - a/mid.go: deletes old line, adds FIXME, deletes a line? Wait: add a second modified line with deleted BUG in next commit
	// - a/b/deep.go: HACK + panic( + TODOS (false positive) + myPanic( (false positive)
	// - dir with space/日本語 ファイル.go: XXX + BUG + TEMP + TODO
	// - img.bin: binary with NUL + TODO FIXME
	// - deleted.go: deleted (had FIXME)
	// - clean.go: modified with no signals
	deleteAndStageTestFile(t, repo, "deleted.go")
	stageTestFile(t, repo, "root.go", []byte("package main\n// TODO: check later\n// DEBUG TEMPLATE TEMPORARY ATTEMPT\n"))
	stageTestFile(t, repo, "a/mid.go", []byte("package a\n// FIXME: handle nil\n// -BUG should not count as deleted\n"))
	stageTestFile(t, repo, "a/b/deep.go", []byte("package b\n// HACK: workaround\nfunc f() { panic(\"boom\") }\n// TODOS myPanic(x) todo\n"))
	stageTestFile(t, repo, "dir with space/日本語 ファイル.go", []byte("package jp\n// XXX BUG TEMP\n// 日本語 TODO コメント\n"))
	stageTestFile(t, repo, "img.bin", []byte("PNG\x00\x01\x02 TODO FIXME HACK\n"))
	stageTestFile(t, repo, "clean.go", []byte("package main\nfunc ok() { return }\n"))
	runTestGit(t, repo, "commit", "-m", "target")
	targetHash := runTestGit(t, repo, "rev-parse", "HEAD")

	// Also add a third commit that deletes a BUG line while adding a single TODO line.
	stageTestFile(t, repo, "a/mid.go", []byte("package a\n// TODO: follow up\n"))
	runTestGit(t, repo, "commit", "-m", "delete bug line")
	thirdHash := runTestGit(t, repo, "rev-parse", "HEAD")

	repoCtx := testRepoContext(repo)
	p, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, repoCtx, SignalOptions{})
	if err != nil {
		t.Fatalf("NewSignalProvider failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext failed: %v", err)
	}

	wantFiles := map[string]model.SignalCounts{
		"root.go":     {Warn: 1, Total: 1, TODO: 1},
		"a/mid.go":    {High: 2, Total: 2, FIXME: 1, BUG: 1},
		"a/b/deep.go": {High: 2, Total: 2, HACK: 1, Panic: 1},
		"dir with space/日本語 ファイル.go": {High: 3, Warn: 1, Total: 4, XXX: 1, BUG: 1, TEMP: 1, TODO: 1},
	}
	if !reflect.DeepEqual(rep.Files, wantFiles) {
		t.Fatalf("rep.Files mismatch:\ngot:  %+v\nwant: %+v", rep.Files, wantFiles)
	}

	wantDirs := map[string]model.SignalCounts{
		"":               {High: 7, Warn: 2, Total: 9, FIXME: 1, HACK: 1, XXX: 1, BUG: 2, TEMP: 1, Panic: 1, TODO: 2},
		"a":              {High: 4, Total: 4, FIXME: 1, HACK: 1, BUG: 1, Panic: 1},
		"a/b":            {High: 2, Total: 2, HACK: 1, Panic: 1},
		"dir with space": {High: 3, Warn: 1, Total: 4, XXX: 1, BUG: 1, TEMP: 1, TODO: 1},
	}
	if !reflect.DeepEqual(rep.Dirs, wantDirs) {
		t.Fatalf("rep.Dirs mismatch:\ngot:  %+v\nwant: %+v", rep.Dirs, wantDirs)
	}

	// Verify deleted FIXME and BUG lines between targetHash and thirdHash are NOT counted.
	pDel, err := NewSignalProvider(&ResolvedCommits{FromHash: targetHash, ToHash: thirdHash}, repoCtx, SignalOptions{})
	if err != nil {
		t.Fatalf("NewSignalProvider(del) failed: %v", err)
	}
	defer func() { _ = pDel.Close() }()
	repDel, err := pDel.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(del) failed: %v", err)
	}
	wantDelFiles := map[string]model.SignalCounts{
		"a/mid.go": {Warn: 1, Total: 1, TODO: 1},
	}
	if !reflect.DeepEqual(repDel.Files, wantDelFiles) {
		t.Errorf("repDel.Files = %+v, want %+v", repDel.Files, wantDelFiles)
	}

	// Close() must be idempotent and subsequent LoadContext must fail.
	if err := p.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	if _, err := p.LoadContext(context.Background()); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("LoadContext after Close = %v, want closed error", err)
	}
}

func TestSignalProvider_BareRepoCommitDiff(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	bare := initTestBareRepo(t)
	var buf bytes.Buffer
	formatFastImportCommit(&buf, "refs/heads/main", 1, "Alice", "alice@example.com", testBaseTime(), "base", nil, map[string][]byte{
		"pkg/a.go": []byte("package pkg\n"),
	})
	formatFastImportCommit(&buf, "refs/heads/main", 2, "Alice", "alice@example.com", testBaseTime(), "next", []int{1}, map[string][]byte{
		"pkg/a.go": []byte("package pkg\n// FIXME: bare repo\n"),
	})
	buf.WriteString("done\n")
	marks := fastImportTestRepo(t, bare, buf.String())

	p, err := NewSignalProvider(
		&ResolvedCommits{FromHash: marks[1], ToHash: marks[2]},
		&RepositoryContext{GitDir: bare, HasWorkTree: false},
		SignalOptions{},
	)
	if err != nil {
		t.Fatalf("NewSignalProvider(bare) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(bare) failed: %v", err)
	}
	want := model.SignalCounts{High: 1, Total: 1, FIXME: 1}
	if rep.Files["pkg/a.go"] != want || rep.Dirs["pkg"] != want || rep.Dirs[""] != want {
		t.Fatalf("unexpected bare repo report: %+v", rep)
	}
}

func TestSignalProvider_WorkingTree(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	repo := initTestGitRepo(t)
	stageTestFile(t, repo, "mod.go", []byte("package main\n// BUG: existing\n"))
	stageTestFile(t, repo, "del.go", []byte("package main\n// HACK: old\n"))
	runTestGit(t, repo, "commit", "-m", "initial")
	headHash := runTestGit(t, repo, "rev-parse", "HEAD")

	// Staged new file.
	stageTestFile(t, repo, "sub/staged.go", []byte("package sub\n// TODO: staged\npanic(1)\n"))
	// Unstaged modification (deletes BUG line, adds FIXME).
	mustWriteFile(t, filepath.Join(repo, "mod.go"), []byte("package main\n// FIXME: unstaged\n"), 0o644)
	// Deleted tracked file in working tree.
	if err := os.Remove(filepath.Join(repo, "del.go")); err != nil {
		t.Fatalf("remove del.go: %v", err)
	}
	// Untracked file should NOT be included in `git diff <HEAD> --`.
	mustWriteFile(t, filepath.Join(repo, "untracked.go"), []byte("// FIXME: untracked\n"), 0o644)

	p, err := NewSignalProvider(
		&ResolvedCommits{IsWorkingTree: true, HeadHash: headHash},
		testRepoContext(repo),
		SignalOptions{},
	)
	if err != nil {
		t.Fatalf("NewSignalProvider(wt) failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(wt) failed: %v", err)
	}

	wantFiles := map[string]model.SignalCounts{
		"mod.go":        {High: 1, Total: 1, FIXME: 1},
		"sub/staged.go": {High: 1, Warn: 1, Total: 2, Panic: 1, TODO: 1},
	}
	if !reflect.DeepEqual(rep.Files, wantFiles) {
		t.Fatalf("wt rep.Files = %+v, want %+v", rep.Files, wantFiles)
	}
	wantDirs := map[string]model.SignalCounts{
		"":    {High: 2, Warn: 1, Total: 3, FIXME: 1, Panic: 1, TODO: 1},
		"sub": {High: 1, Warn: 1, Total: 2, Panic: 1, TODO: 1},
	}
	if !reflect.DeepEqual(rep.Dirs, wantDirs) {
		t.Fatalf("wt rep.Dirs = %+v, want %+v", rep.Dirs, wantDirs)
	}
}

func TestSignalProvider_IgnoreWhitespace(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	repo := initTestGitRepo(t)
	baseHash := commitTestFile(t, repo, "ws.go", []byte("package main\nfunc f() {\n// TODO: existing\n}\n"), "base")
	targetHash := commitTestFile(t, repo, "ws.go", []byte("package main\nfunc f() {\n    // TODO: existing\n    // FIXME: added\n}\n"), "reindent and add")

	// Normal mode counts both the re-indented TODO and added FIXME.
	pNorm, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, testRepoContext(repo), SignalOptions{IgnoreWhitespace: false})
	if err != nil {
		t.Fatalf("NewSignalProvider(norm) failed: %v", err)
	}
	defer func() { _ = pNorm.Close() }()
	repNorm, err := pNorm.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(norm) failed: %v", err)
	}
	if got, want := repNorm.Files["ws.go"], (model.SignalCounts{High: 1, Warn: 1, Total: 2, FIXME: 1, TODO: 1}); got != want {
		t.Errorf("IgnoreWhitespace=false counts = %+v, want %+v", got, want)
	}

	// IgnoreWhitespace=true skips the re-indented TODO, counts only FIXME.
	pWS, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, testRepoContext(repo), SignalOptions{IgnoreWhitespace: true})
	if err != nil {
		t.Fatalf("NewSignalProvider(ws) failed: %v", err)
	}
	defer func() { _ = pWS.Close() }()
	repWS, err := pWS.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(ws) failed: %v", err)
	}
	if got, want := repWS.Files["ws.go"], (model.SignalCounts{High: 1, Total: 1, FIXME: 1}); got != want {
		t.Errorf("IgnoreWhitespace=true counts = %+v, want %+v", got, want)
	}

	// Also verify working tree IgnoreWhitespace=true.
	mustWriteFile(t, filepath.Join(repo, "ws.go"), []byte("package main\nfunc f() {\n\t// TODO: existing\n\t// FIXME: added\n}\n"), 0o644)
	pWTWS, err := NewSignalProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: targetHash}, testRepoContext(repo), SignalOptions{IgnoreWhitespace: true})
	if err != nil {
		t.Fatalf("NewSignalProvider(wt ws) failed: %v", err)
	}
	defer func() { _ = pWTWS.Close() }()
	repWTWS, err := pWTWS.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(wt ws) failed: %v", err)
	}
	if len(repWTWS.Files) != 0 {
		t.Errorf("expected no signals for whitespace-only WT change, got %+v", repWTWS.Files)
	}
}

func TestSignalProvider_PathFilterAndExclude(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	repo := initTestGitRepo(t)
	baseHash := commitTestFile(t, repo, "README.md", []byte("base\n"), "base")
	stageTestFile(t, repo, "outside.go", []byte("// FIXME: outside\n"))
	stageTestFile(t, repo, "src/keep.go", []byte("// TODO: keep\n"))
	stageTestFile(t, repo, "src/app.min.js", []byte("// FIXME: minified\n"))
	stageTestFile(t, repo, "src/gen/skip.go", []byte("// BUG: generated\n"))
	stageTestFile(t, repo, "src/gen/reinclude.go", []byte("// HACK: reincluded\n"))
	stageTestFile(t, repo, "dir[1]/special.go", []byte("// XXX: special\n"))
	runTestGit(t, repo, "commit", "-m", "files")
	targetHash := runTestGit(t, repo, "rev-parse", "HEAD")

	pf := filter.NewPathFilter("src/", []string{"*.min.js", "gen/", "!src/gen/reinclude.go"})
	p, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, testRepoContext(repo), SignalOptions{PathFilter: pf})
	if err != nil {
		t.Fatalf("NewSignalProvider failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext failed: %v", err)
	}
	wantFiles := map[string]model.SignalCounts{
		"src/keep.go":          {Warn: 1, Total: 1, TODO: 1},
		"src/gen/reinclude.go": {High: 1, Total: 1, HACK: 1},
	}
	if !reflect.DeepEqual(rep.Files, wantFiles) {
		t.Fatalf("filtered rep.Files = %+v, want %+v", rep.Files, wantFiles)
	}
	if _, leaked := rep.Dirs["dir[1]"]; leaked {
		t.Errorf("unexpected dir[1] in dirs: %+v", rep.Dirs)
	}

	// Pathspec fallback when target contains glob metacharacters (`dir[1]/`).
	pfSpecial := filter.NewPathFilter("dir[1]/", nil)
	pSpec, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, testRepoContext(repo), SignalOptions{PathFilter: pfSpecial})
	if err != nil {
		t.Fatalf("NewSignalProvider(special) failed: %v", err)
	}
	defer func() { _ = pSpec.Close() }()
	repSpec, err := pSpec.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(special) failed: %v", err)
	}
	wantSpec := map[string]model.SignalCounts{
		"dir[1]/special.go": {High: 1, Total: 1, XXX: 1},
	}
	if !reflect.DeepEqual(repSpec.Files, wantSpec) {
		t.Errorf("special target rep.Files = %+v, want %+v", repSpec.Files, wantSpec)
	}

	// Working tree with target pathspec.
	mustWriteFile(t, filepath.Join(repo, "src/keep.go"), []byte("// TODO: keep\n// BUG: wt\n"), 0o644)
	mustWriteFile(t, filepath.Join(repo, "outside.go"), []byte("// FIXME: outside\n// FIXME: wt2\n"), 0o644)
	pWT, err := NewSignalProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: targetHash}, testRepoContext(repo), SignalOptions{PathFilter: pf})
	if err != nil {
		t.Fatalf("NewSignalProvider(wt filtered) failed: %v", err)
	}
	defer func() { _ = pWT.Close() }()
	repWT, err := pWT.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext(wt filtered) failed: %v", err)
	}
	wantWT := map[string]model.SignalCounts{
		"src/keep.go": {High: 1, Total: 1, BUG: 1},
	}
	if !reflect.DeepEqual(repWT.Files, wantWT) {
		t.Errorf("wt filtered rep.Files = %+v, want %+v", repWT.Files, wantWT)
	}
}

func TestSignalProvider_RealGitLongAddedLine(t *testing.T) {
	t.Parallel()
	requireGitCLI(t)
	bogusCtx := withBogusParentGitEnv(t, context.Background())

	repo := initTestGitRepo(t)
	baseHash := commitTestFile(t, repo, "long.txt", []byte("start\n"), "base")

	// Construct a >64KB single line with keywords near and across the 64KB mark.
	prefix := strings.Repeat("x ", signalStreamBufferSize/2-4)
	longLine := prefix + "FIXME " + strings.Repeat("y ", 100) + "panic(err) " + strings.Repeat("z ", 10) + "TODO\n"
	targetHash := commitTestFile(t, repo, "long.txt", []byte("start\n"+longLine), "long line")

	p, err := NewSignalProvider(&ResolvedCommits{FromHash: baseHash, ToHash: targetHash}, testRepoContext(repo), SignalOptions{})
	if err != nil {
		t.Fatalf("NewSignalProvider failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	rep, err := p.LoadContext(bogusCtx)
	if err != nil {
		t.Fatalf("LoadContext failed: %v", err)
	}
	want := model.SignalCounts{High: 2, Warn: 1, Total: 3, FIXME: 1, Panic: 1, TODO: 1}
	if rep.Files["long.txt"] != want {
		t.Errorf("long.txt counts = %+v, want %+v", rep.Files["long.txt"], want)
	}
}

func TestParseSignalDiffStream_EdgeCases(t *testing.T) {
	t.Run("trailing tab CRLF binary patches deleted files and bare hunk header", func(t *testing.T) {
		diff := strings.Join([]string{
			"diff --git a/dir/my file.go b/dir/my file.go",
			"--- a/dir/my file.go\t",
			"+++ b/dir/my file.go\t",
			"@@ -1 +1,2 @@",
			"+// TODO: tab stripped",
			"++++ b/not-a-header.go FIXME",
			"@@",
			"+// HACK: bare hunk header",
			"diff --git a/bin1.dat b/bin1.dat",
			"Binary files a/bin1.dat and b/bin1.dat differ",
			"+// FIXME: must be skipped",
			"diff --git a/bin2.dat b/bin2.dat",
			"GIT binary patch",
			"+// BUG: must be skipped",
			"diff --git a/gone.go b/gone.go",
			"--- a/gone.go",
			"+++ /dev/null",
			"@@ -1 +0,0 @@",
			"-// XXX: deleted",
			"diff --git a/ok.go b/ok.go",
			"--- a/ok.go",
			"+++ b/ok.go",
			"@@ -1 +1 @@",
			"+// TEMP: after skipped files",
		}, "\r\n") // no trailing newline on final line (EOF)

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(diff), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		wantFiles := map[string]model.SignalCounts{
			"dir/my file.go": {High: 2, Warn: 1, Total: 3, FIXME: 1, HACK: 1, TODO: 1},
			"ok.go":          {High: 1, Total: 1, TEMP: 1},
		}
		if !reflect.DeepEqual(rep.Files, wantFiles) {
			t.Fatalf("Files = %+v, want %+v", rep.Files, wantFiles)
		}
	})

	t.Run("long added lines crossing 64KB chunk boundary", func(t *testing.T) {
		// Place "TODO", "panic(", and "FIXME" so each straddles the 65536-byte read buffer boundary
		// (accounting for the leading '+' byte).
		cases := []struct {
			name  string
			build func() string
			want  model.SignalCounts
		}{
			{
				name: "TODO split across 64KB boundary",
				build: func() string {
					// '+' is byte 0; fill up to byte 65533 with ' ' so "TO" ends at 65535 and "DO" starts next chunk.
					pad := strings.Repeat(" ", signalStreamBufferSize-3)
					return "+" + pad + "TODO end\n"
				},
				want: model.SignalCounts{Warn: 1, Total: 1, TODO: 1},
			},
			{
				name: "panic( split between panic and open paren across 64KB boundary",
				build: func() string {
					pad := strings.Repeat(" ", signalStreamBufferSize-6)
					return "+" + pad + "panic(err)\n"
				},
				want: model.SignalCounts{High: 1, Total: 1, Panic: 1},
			},
			{
				name: "FIXME right before and BUG right after 64KB boundary",
				build: func() string {
					// Keep "FIXME " ending exactly at chunk boundary, then "BUG" immediately after.
					pad := strings.Repeat(" ", signalStreamBufferSize-7)
					return "+" + pad + "FIXME BUG\n"
				},
				want: model.SignalCounts{High: 2, Total: 2, FIXME: 1, BUG: 1},
			},
			{
				name: "word touching token across 64KB boundary is NOT a false positive",
				build: func() string {
					// "x" at 65535 + "TODO" at 65536 -> "xTODO" must NOT match!
					pad := strings.Repeat(" ", signalStreamBufferSize-2)
					return "+" + pad + "xTODO\n"
				},
				want: model.SignalCounts{},
			},
			{
				name: "long line at EOF without trailing newline",
				build: func() string {
					pad := strings.Repeat("a ", signalStreamBufferSize/2+10)
					return "+" + pad + "HACK"
				},
				want: model.SignalCounts{High: 1, Total: 1, HACK: 1},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				stream := "diff --git a/big.go b/big.go\n--- a/big.go\n+++ b/big.go\n@@ -1 +1 @@\n" + tc.build()
				rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
				if err != nil {
					t.Fatalf("parseSignalDiffStream failed: %v", err)
				}
				got := rep.Files["big.go"]
				if got != tc.want {
					t.Errorf("got %+v, want %+v", got, tc.want)
				}
			})
		}
	})

	t.Run("over 256KB unbroken word sentinel prevents false positive and still catches following token", func(t *testing.T) {
		unbroken := strings.Repeat("a", signalStreamBufferSize*4+1024)
		// Immediately adjacent TODO must NOT match because sentinel 'a' preserves word context.
		// Following space-separated TODO and FIXME MUST match.
		stream := "diff --git a/huge.go b/huge.go\n--- a/huge.go\n+++ b/huge.go\n@@ -1 +1,2 @@\n" +
			"+" + unbroken + "TODO " + unbroken + "panic(x) TODO FIXME\n" +
			"-" + unbroken + "BUG\n"

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{High: 1, Warn: 1, Total: 2, FIXME: 1, TODO: 1}
		if got := rep.Files["huge.go"]; got != want {
			t.Errorf("huge.go = %+v, want %+v", got, want)
		}
	})

	t.Run("long deleted and context lines drained cleanly", func(t *testing.T) {
		longPad := strings.Repeat("z ", signalStreamBufferSize)
		stream := "diff --git a/mix.go b/mix.go\n--- a/mix.go\n+++ b/mix.go\n@@ -1 +1 @@\n" +
			"-" + longPad + "FIXME\n" +
			" " + longPad + "BUG\n" +
			"+// TODO: after long lines\n"

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{Warn: 1, Total: 1, TODO: 1}
		if got := rep.Files["mix.go"]; got != want {
			t.Errorf("mix.go = %+v, want %+v", got, want)
		}
	})

	t.Run("long header lines exceeding 64KB", func(t *testing.T) {
		longName := strings.Repeat("d", signalStreamBufferSize+16) + "/f.go"
		stream := "diff --git a/" + longName + " b/" + longName + "\n" +
			"--- a/" + longName + "\n" +
			"+++ b/" + longName + "\n" +
			"@@ -1 +1 @@\n" +
			"+// XXX: long path\n"

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{High: 1, Total: 1, XXX: 1}
		if got := rep.Files[longName]; got != want {
			t.Errorf("long path file counts = %+v, want %+v", got, want)
		}

		// With exclude filter matching the long path, it should be skipped cleanly.
		pf := filter.NewPathFilter("", []string{"*.go"})
		repEx, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), pf)
		if err != nil {
			t.Fatalf("parseSignalDiffStream(excluded) failed: %v", err)
		}
		if len(repEx.Files) != 0 {
			t.Errorf("expected excluded long path skipped, got %+v", repEx.Files)
		}
	})

	t.Run("context cancellation and reader errors", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		// Already canceled before returning (checked at end of stream).
		_, err := parseSignalDiffStream(canceledCtx, strings.NewReader("diff --git a/a.go b/a.go\n+++ b/a.go\n@@ -1 +1 @@\n+TODO\n"), nil)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}

		// Over 256 lines triggers periodic cancellation check inside loop.
		var many strings.Builder
		many.WriteString("diff --git a/a.go b/a.go\n+++ b/a.go\n@@ -1 +1 @@\n")
		for i := 0; i < 300; i++ {
			many.WriteString("+line\n")
		}
		_, err = parseSignalDiffStream(canceledCtx, strings.NewReader(many.String()), nil)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled in loop, got %v", err)
		}

		// Inside drainAndScanLongAddedLine.
		longStream := "+" + strings.Repeat("a ", signalStreamBufferSize) + "\n"
		var counts model.SignalCounts
		err = drainAndScanLongAddedLine(canceledCtx, bufio.NewReaderSize(strings.NewReader(longStream), signalStreamBufferSize), true, []byte("+abc "), &counts)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled in drainAndScanLongAddedLine, got %v", err)
		}

		// Reader error propagation.
		sentinel := errors.New("boom read error")
		_, err = parseSignalDiffStream(context.Background(), errReader{err: sentinel}, nil)
		if !errors.Is(err, sentinel) {
			t.Errorf("expected sentinel error %v, got %v", sentinel, err)
		}
	})
}

type errReader struct {
	err error
}

func (e errReader) Read([]byte) (int, error) {
	return 0, e.err
}

func TestSignalProvider_ContextCancellationAndGitErrors(t *testing.T) {
	t.Parallel()
	validHash1 := "1111111111111111111111111111111111111111"
	validHash2 := "2222222222222222222222222222222222222222"

	t.Run("pre-canceled context returns context.Canceled", func(t *testing.T) {
		fakeBin := filepath.Join(writeFakeGitScript(t, "exit 99"), "git")

		p, err := NewSignalProvider(
			&ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			&RepositoryContext{GitDir: "/nonexistent/.git"},
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		ctx, cancel := context.WithCancel(withFakeGitBin(context.Background(), fakeBin))
		cancel()
		_, err = p.LoadContext(ctx)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("deadline exceeded propagates directly", func(t *testing.T) {
		fakeBin := filepath.Join(writeFakeGitScript(t, "exit 99"), "git")

		p, err := NewSignalProvider(
			&ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			&RepositoryContext{GitDir: "/nonexistent/.git"},
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		ctx, cancel := context.WithDeadline(withFakeGitBin(context.Background(), fakeBin), testBaseTime())
		defer cancel()
		_, err = p.LoadContext(ctx)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected context.DeadlineExceeded, got %v", err)
		}
	})

	t.Run("invalid object hash surfaces runtime error", func(t *testing.T) {
		requireGitCLI(t)
		bogusCtx := withBogusParentGitEnv(t, context.Background())

		repo := initTestGitRepo(t)
		commitTestFile(t, repo, "a.go", []byte("a\n"), "init")

		p, err := NewSignalProvider(
			&ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			testRepoContext(repo),
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider failed: %v", err)
		}
		defer func() { _ = p.Close() }()

		_, err = p.LoadContext(bogusCtx)
		if err == nil {
			t.Fatalf("expected error for missing objects, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("expected ExitRuntimeError, got %T (%v)", err, err)
		}
	})

	t.Run("mid-stream Close cancels running git command", func(t *testing.T) {
		p, err := NewSignalProvider(
			&ResolvedCommits{FromHash: validHash1, ToHash: validHash2},
			&RepositoryContext{GitDir: t.TempDir()},
			SignalOptions{},
		)
		if err != nil {
			t.Fatalf("NewSignalProvider failed: %v", err)
		}
		ctx := withFakeGitScript(t, context.Background(), "sleep 5")

		done := make(chan error, 1)
		go func() {
			_, loadErr := p.LoadContext(ctx)
			done <- loadErr
		}()

		if err := p.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
		loadErr := <-done
		if loadErr == nil {
			t.Fatalf("expected error when Close cancels LoadContext, got nil")
		}
	})

	// Ensure unused io import check is satisfied via helper.
	var _ io.Reader = errReader{}
}

func TestParseSignalDiffStream_ReviewRegressions(t *testing.T) {
	t.Run("over 256KB fullwidth spaces preserve prior and trailing signals", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("diff --git a/wide.go b/wide.go\n")
		b.WriteString("+++ b/wide.go\n")
		b.WriteString("@@ -0,0 +1 @@\n")
		b.WriteString("+　FIXME")
		b.WriteString(strings.Repeat("　", signalStreamBufferSize*2)) // >256KB UTF-8 bytes
		b.WriteString("TODO\n")

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(b.String()), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{High: 1, Warn: 1, Total: 2, FIXME: 1, TODO: 1}
		if got := rep.Files["wide.go"]; got != want {
			t.Errorf("wide.go counts = %+v, want %+v", got, want)
		}
	})

	t.Run("over 256KB open parens preserve trailing TODO", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("diff --git a/parens.go b/parens.go\n")
		b.WriteString("+++ b/parens.go\n")
		b.WriteString("@@ -0,0 +1 @@\n")
		b.WriteString("+")
		b.WriteString(strings.Repeat("(", signalStreamBufferSize*5))
		b.WriteString("TODO\n")

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(b.String()), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{Warn: 1, Total: 1, TODO: 1}
		if got := rep.Files["parens.go"]; got != want {
			t.Errorf("parens.go counts = %+v, want %+v", got, want)
		}
	})

	t.Run("C-quoted header path with quotes tab and octal UTF-8", func(t *testing.T) {
		diff := strings.Join([]string{
			`diff --git "a/dir/a\"b\tc.go" "b/dir/a\"b\tc.go"`,
			`+++ "b/dir/a\"b\tc.go"`,
			"@@ -0,0 +1 @@",
			"+// BUG: quoted path",
		}, "\n") + "\n"

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(diff), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		wantPath := "dir/a\"b\tc.go"
		want := model.SignalCounts{High: 1, Total: 1, BUG: 1}
		if got := rep.Files[wantPath]; got != want {
			t.Errorf("%q counts = %+v, want %+v (files=%+v)", wantPath, got, want, rep.Files)
		}
	})
}

func TestFindLongLineSplit_MultibyteDelimiters(t *testing.T) {
	t.Run("trailing ideographic comma splits cleanly on rune boundary", func(t *testing.T) {
		carry := []byte("FIXME、")
		start, end := findLongLineSplit(carry)
		wantStart := len("FIXME")
		wantEnd := len(carry)
		if start != wantStart || end != wantEnd {
			t.Fatalf("findLongLineSplit(%q) = (%d, %d), want (%d, %d)", carry, start, end, wantStart, wantEnd)
		}
		if string(carry[start:end]) != "、" {
			t.Errorf("delimiter slice = %q, want %q", carry[start:end], "、")
		}
		if !utf8.Valid(carry[:end]) || !utf8.Valid(carry[start:]) {
			t.Errorf("split produced invalid UTF-8: left=%q right=%q", carry[:end], carry[start:])
		}
	})

	t.Run("em dash followed by word bytes preserves both valid UTF-8 halves", func(t *testing.T) {
		carry := []byte("FIXME—TODO")
		start, end := findLongLineSplit(carry)
		wantStart := len("FIXME")
		wantEnd := len("FIXME—")
		if start != wantStart || end != wantEnd {
			t.Fatalf("findLongLineSplit(%q) = (%d, %d), want (%d, %d)", carry, start, end, wantStart, wantEnd)
		}
		if string(carry[start:end]) != "—" {
			t.Errorf("carry[start:end] = %q, want %q", carry[start:end], "—")
		}
		if string(carry[start:]) != "—TODO" {
			t.Errorf("carry[start:] = %q, want %q", carry[start:], "—TODO")
		}
		if !utf8.Valid(carry[:end]) || !utf8.Valid(carry[start:]) {
			t.Errorf("split produced invalid UTF-8: left=%q right=%q", carry[:end], carry[start:])
		}
	})

	t.Run("incomplete trailing multibyte rune trimmed from end", func(t *testing.T) {
		delim := []byte("—") // 3-byte UTF-8
		// Append 2 incomplete bytes of "、" after "FIXME—ab".
		partial := []byte("、")[:2]
		carry := append([]byte("FIXME—ab"), partial...)
		start, end := findLongLineSplit(carry)
		wantStart := len("FIXME")
		wantEnd := len("FIXME—")
		if start != wantStart || end != wantEnd {
			t.Fatalf("findLongLineSplit() = (%d, %d), want (%d, %d)", start, end, wantStart, wantEnd)
		}
		if string(carry[start:end]) != "—" {
			t.Errorf("carry[start:end] = %q, want %q", carry[start:end], "—")
		}
		if !utf8.Valid(carry[:end]) {
			t.Errorf("carry[:end] is invalid UTF-8: %x", carry[:end])
		}
		if !bytes.HasPrefix(carry[start:], delim) || !bytes.HasSuffix(carry[start:], partial) {
			t.Errorf("carry[start:] = %x, want prefix %x and suffix %x", carry[start:], delim, partial)
		}
	})

	t.Run("multibyte delimiter before panic( keeps panic and paren together", func(t *testing.T) {
		carry := []byte("BUG、panic(")
		start, end := findLongLineSplit(carry)
		wantStart := len("BUG")
		wantEnd := len("BUG、")
		if start != wantStart || end != wantEnd {
			t.Fatalf("findLongLineSplit(%q) = (%d, %d), want (%d, %d)", carry, start, end, wantStart, wantEnd)
		}
		if string(carry[start:end]) != "、" {
			t.Errorf("carry[start:end] = %q, want %q", carry[start:end], "、")
		}
		if string(carry[start:]) != "、panic(" {
			t.Errorf("carry[start:] = %q, want %q", carry[start:], "、panic(")
		}
	})

	t.Run("unbroken word returns -1, -1", func(t *testing.T) {
		start, end := findLongLineSplit([]byte("continuousWordRun"))
		if start != -1 || end != -1 {
			t.Errorf("got (%d, %d), want (-1, -1)", start, end)
		}
	})
}

func TestDrainAndScanLongAddedLine_MultibyteDelimitersAcrossChunks(t *testing.T) {
	t.Run("direct small-buffer chunks split inside multibyte delimiters", func(t *testing.T) {
		// Use a tiny reader buffer so 3-byte delimiters straddle chunk reads repeatedly.
		rest := "FIXME、TODO—BUG、panic(err)—HACK\n"
		var counts model.SignalCounts
		err := drainAndScanLongAddedLine(context.Background(), bufio.NewReaderSize(strings.NewReader(rest), 17), true, []byte("prefix—"), &counts)
		if err != nil {
			t.Fatalf("drainAndScanLongAddedLine failed: %v", err)
		}
		want := model.SignalCounts{High: 4, Warn: 1, Total: 5, FIXME: 1, HACK: 1, BUG: 1, Panic: 1, TODO: 1}
		if counts != want {
			t.Errorf("counts = %+v, want %+v", counts, want)
		}
	})

	t.Run("parseSignalDiffStream splits multibyte delimiter with 1 byte in first 64 KiB chunk", func(t *testing.T) {
		// '+' (1) + pad (65528) + ' ' (1) + "FIXME" (5) + 1st byte of '、' (1) == 65536.
		pad := strings.Repeat("a", signalStreamBufferSize-8)
		line := "+" + pad + " FIXME、TODO—BUG、panic(err)\n"
		stream := "diff --git a/utf8.go b/utf8.go\n--- a/utf8.go\n+++ b/utf8.go\n@@ -1 +1 @@\n" + line

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{High: 3, Warn: 1, Total: 4, FIXME: 1, BUG: 1, Panic: 1, TODO: 1}
		if got := rep.Files["utf8.go"]; got != want {
			t.Errorf("utf8.go counts = %+v, want %+v", got, want)
		}
	})

	t.Run("parseSignalDiffStream splits multibyte delimiter with 2 bytes in first 64 KiB chunk", func(t *testing.T) {
		// '+' (1) + pad (65528) + "FIXME" (5) + 1st-2nd bytes of '、' (2) == 65536.
		pad := strings.Repeat(" ", signalStreamBufferSize-8)
		line := "+" + pad + "FIXME、TODO—BUG\n"
		stream := "diff --git a/utf8b.go b/utf8b.go\n--- a/utf8b.go\n+++ b/utf8b.go\n@@ -1 +1 @@\n" + line

		rep, err := parseSignalDiffStream(context.Background(), strings.NewReader(stream), nil)
		if err != nil {
			t.Fatalf("parseSignalDiffStream failed: %v", err)
		}
		want := model.SignalCounts{High: 2, Warn: 1, Total: 3, FIXME: 1, BUG: 1, TODO: 1}
		if got := rep.Files["utf8b.go"]; got != want {
			t.Errorf("utf8b.go counts = %+v, want %+v", got, want)
		}
	})
}
