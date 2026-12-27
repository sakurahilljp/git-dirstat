package gitutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func addCommitWithAuthor(
	t *testing.T,
	dir, relPath string,
	content []byte,
	msg, authorName, authorEmail string,
	when time.Time,
) string {
	t.Helper()
	return commitTestFileWithAuthor(t, dir, relPath, content, msg, authorName, authorEmail, when)
}

func assertBlameLine(t *testing.T, got model.BlameLine, wantHash string, wantAuthor string, wantDate time.Time, label string) {
	t.Helper()
	wantFull := wantHash
	wantShort := shortCommitHash(wantFull)
	if got.Hash != wantShort {
		t.Errorf("%s: Hash = %q, want %q", label, got.Hash, wantShort)
	}
	if len(got.Hash) != shortHashLen {
		t.Errorf("%s: Hash length = %d, want %d", label, len(got.Hash), shortHashLen)
	}
	if got.FullHash != wantFull {
		t.Errorf("%s: FullHash = %q, want %q", label, got.FullHash, wantFull)
	}
	if len(got.FullHash) != 40 {
		t.Errorf("%s: FullHash length = %d, want 40", label, len(got.FullHash))
	}
	if got.AuthorName != wantAuthor {
		t.Errorf("%s: AuthorName = %q, want %q", label, got.AuthorName, wantAuthor)
	}
	if !got.Date.Equal(wantDate) {
		t.Errorf("%s: Date = %v, want %v", label, got.Date, wantDate)
	}
}

func TestShortCommitHash(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"shorter than 7", "abc12", "abc12"},
		{"exact 7", "1234567", "1234567"},
		{"full sha1", "0123456789abcdef0123456789abcdef01234567", "0123456"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortCommitHash(tc.in); got != tc.want {
				t.Errorf("shortCommitHash(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestFileBlameProvider_NewErrors(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	missingHash := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	repoCtx := testRepoContext(dir)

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
			name: "nil repoCtx",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      h,
			},
			repoCtx: nil,
			wantSub: "repository context with git directory is required for blame",
		},
		{
			name: "empty gitDir",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      h,
			},
			repoCtx: &RepositoryContext{RepoRoot: dir, GitDir: "   ", HasWorkTree: true},
			wantSub: "repository context with git directory is required for blame",
		},
		{
			name: "working tree without worktree",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      h,
			},
			repoCtx: &RepositoryContext{RepoRoot: dir, GitDir: filepath.Join(dir, ".git"), HasWorkTree: false},
			wantSub: "working tree blame requires a git worktree",
		},
		{
			name: "working tree missing head commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      "",
			},
			repoCtx: repoCtx,
			wantSub: "HEAD commit is required for working tree blame",
		},
		{
			name: "commit mode missing from commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      "",
				ToHash:        h,
			},
			repoCtx: repoCtx,
			wantSub: "from and to commits are required for commit blame",
		},
		{
			name: "commit mode missing to commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      h,
				ToHash:        "",
			},
			repoCtx: repoCtx,
			wantSub: "from and to commits are required for commit blame",
		},
		{
			name: "commit mode missing both commits",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
			},
			repoCtx: repoCtx,
			wantSub: "from and to commits are required for commit blame",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileBlameProvider(tc.resolved, tc.repoCtx, FileBlameOptions{})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil (provider=%v)", tc.wantSub, p)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected runtime ExitCodeError(1), got %T: %v", err, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantSub)) {
				t.Errorf("expected error containing %q, got %q", tc.wantSub, err.Error())
			}
		})
	}

	t.Run("unresolvable commit fails on LoadCommit and non-repository fails on Load", func(t *testing.T) {
		nonRepo := t.TempDir()
		nonRepoCtx := &RepositoryContext{RepoRoot: nonRepo, GitDir: nonRepo, HasWorkTree: true}
		cases := []struct {
			name     string
			resolved *ResolvedCommits
			ctx      *RepositoryContext
			call     func(p *FileBlameProvider) error
		}{
			{
				name:     "missing commit on LoadCommit",
				resolved: &ResolvedCommits{FromHash: missingHash, ToHash: h},
				ctx:      repoCtx,
				call:     func(p *FileBlameProvider) error { _, err := p.LoadCommit(missingHash); return err },
			},
			{
				name:     "non-repo on Load",
				resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: h},
				ctx:      nonRepoCtx,
				call:     func(p *FileBlameProvider) error { _, err := p.Load("a.txt"); return err },
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				p, err := NewFileBlameProvider(tc.resolved, tc.ctx, FileBlameOptions{})
				if err != nil {
					t.Fatalf("constructor should perform only in-memory validation: %v", err)
				}
				defer func() { _ = p.Close() }()
				if err := tc.call(p); err == nil {
					t.Fatalf("expected error for %s", tc.name)
				} else {
					var exitErr *model.ExitCodeError
					if !errors.As(err, &exitErr) || exitErr.Code != 1 {
						t.Errorf("expected runtime ExitCodeError(1), got %T: %v", err, err)
					}
				}
			})
		}
	})
}

func TestFileBlameProvider_DefaultOptionsAndPathNormalization(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	t1 := time.Date(2025, 1, 10, 9, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "a.txt", []byte("alpha\nbeta\n"), "init", "Alice", "alice@example.com", t1)

	resolved := &ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      h,
	}

	p, err := NewFileBlameProvider(resolved, testRepoContext(dir), FileBlameOptions{
		MaxFileBytes: -10,
		MaxFileLines: 0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	if p.opts.MaxFileBytes != DefaultMaxBlameFileBytes {
		t.Errorf("MaxFileBytes = %d, want %d", p.opts.MaxFileBytes, DefaultMaxBlameFileBytes)
	}
	if p.opts.MaxFileLines != DefaultMaxBlameLines {
		t.Errorf("MaxFileLines = %d, want %d", p.opts.MaxFileLines, DefaultMaxBlameLines)
	}

	for _, rawPath := range []string{"a.txt", "./a.txt", "/a.txt", "  ./a.txt  "} {
		t.Run("norm_"+rawPath, func(t *testing.T) {
			blame, err := p.Load(rawPath)
			if err != nil {
				t.Fatalf("Load(%q) unexpected error: %v", rawPath, err)
			}
			if blame.Path != "a.txt" {
				t.Errorf("Path = %q, want %q", blame.Path, "a.txt")
			}
			if !blame.IsWorkingTree {
				t.Errorf("expected IsWorkingTree=true")
			}
			if len(blame.OldLines) != 2 || len(blame.SourceLines) != 2 {
				t.Fatalf("len(OldLines)=%d len(SourceLines)=%d, want 2/2", len(blame.OldLines), len(blame.SourceLines))
			}
			assertBlameLine(t, blame.OldLines[0], h, "Alice", t1, "old line 1")
			assertBlameLine(t, blame.OldLines[1], h, "Alice", t1, "old line 2")
			assertBlameLine(t, blame.SourceLines[0].Blame, h, "Alice", t1, "source line 1")
			assertBlameLine(t, blame.SourceLines[1].Blame, h, "Alice", t1, "source line 2")
		})
	}

	for _, emptyPath := range []string{"", "   ", ".", "./"} {
		t.Run("empty_"+emptyPath, func(t *testing.T) {
			blame, err := p.Load(emptyPath)
			if err != nil {
				t.Fatalf("Load(%q) unexpected error: %v", emptyPath, err)
			}
			if blame.Path != emptyPath {
				t.Errorf("Path = %q, want %q", blame.Path, emptyPath)
			}
			if !blame.IsWorkingTree {
				t.Errorf("expected IsWorkingTree=true")
			}
			if blame.Message == "" {
				t.Errorf("expected informational message for empty path %q", emptyPath)
			}
			if len(blame.OldLines) != 0 || len(blame.NewLines) != 0 || len(blame.SourceLines) != 0 {
				t.Errorf("expected empty blame slices for empty path %q, got %+v", emptyPath, blame)
			}
		})
	}
}

func TestFileBlameProvider_WorkingTreeSourceLines(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	t1 := time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 2, 2, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 2, 3, 12, 0, 0, 0, time.UTC)

	c1 := addCommitWithAuthor(t, dir, "multi.txt", []byte("line1\nline2\n"), "c1", "Alice", "alice@example.com", t1)
	c2 := addCommitWithAuthor(t, dir, "multi.txt", []byte("line1\nline2-bob\nline3-bob\n"), "c2", "Bob", "bob@example.com", t2)
	c3 := addCommitWithAuthor(t, dir, "multi.txt", []byte("line1\nline2-bob\nline3-carol\nline4-carol\n"), "c3", "Carol", "carol@example.com", t3)
	addCommitWithAuthor(t, dir, "deleted_wt.txt", []byte("del1\ndel2\n"), "c3-del", "Carol", "carol@example.com", t3)
	noNLHash := addCommitWithAuthor(t, dir, "nonl.txt", []byte("first\nsecond"), "c3-nonl", "Alice", "alice@example.com", t1)
	crlfHash := addCommitWithAuthor(t, dir, "crlf.txt", []byte("alpha\r\nbeta\r\n"), "c3-crlf", "Bob", "bob@example.com", t2)
	headHash := crlfHash

	// Modify multi.txt locally: edit line 1, keep lines 2..4 unchanged, add line 5.
	mustWriteFile(t, filepath.Join(dir, "multi.txt"), []byte("local-override\nline2-bob\nline3-carol\nline4-carol\nlocal-new\n"), 0o644)
	// Brand-new untracked file on disk (absent in HEAD).
	mustWriteFile(t, filepath.Join(dir, "new_wt.txt"), []byte("brand1\nbrand2\n"), 0o644)
	// Delete deleted_wt.txt from disk.
	if err := os.Remove(filepath.Join(dir, "deleted_wt.txt")); err != nil {
		t.Fatalf("failed to remove deleted_wt.txt: %v", err)
	}
	// Modify nonl.txt without trailing EOF newline.
	mustWriteFile(t, filepath.Join(dir, "nonl.txt"), []byte("first\nsecond\nthird-no-nl"), 0o644)
	// Modify crlf.txt keeping CRLF line endings.
	mustWriteFile(t, filepath.Join(dir, "crlf.txt"), []byte("alpha\r\nbeta-mod\r\ngamma\r\n"), 0o644)

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      headHash,
	}, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	t.Run("modified file keeps HEAD OldLines and marks local edits in SourceLines", func(t *testing.T) {
		got, err := p.Load("multi.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if !got.IsWorkingTree || got.IsDeleted || got.IsBinary || got.Skipped {
			t.Fatalf("unexpected flags: %+v", got)
		}
		if len(got.NewLines) != 0 {
			t.Errorf("expected empty NewLines in working-tree mode, got %d", len(got.NewLines))
		}
		if len(got.OldLines) != 4 {
			t.Fatalf("len(OldLines) = %d, want 4", len(got.OldLines))
		}
		assertBlameLine(t, got.OldLines[0], c1, "Alice", t1, "old line 1")
		assertBlameLine(t, got.OldLines[1], c2, "Bob", t2, "old line 2")
		assertBlameLine(t, got.OldLines[2], c3, "Carol", t3, "old line 3")
		assertBlameLine(t, got.OldLines[3], c3, "Carol", t3, "old line 4")

		if len(got.SourceLines) != 5 {
			t.Fatalf("len(SourceLines) = %d, want 5: %+v", len(got.SourceLines), got.SourceLines)
		}
		for i, sl := range got.SourceLines {
			if sl.LineNo != i+1 {
				t.Errorf("SourceLines[%d].LineNo = %d, want %d", i, sl.LineNo, i+1)
			}
		}
		if !got.SourceLines[0].IsLocal || got.SourceLines[0].Text != "local-override" {
			t.Errorf("line 1 expected local override, got %+v", got.SourceLines[0])
		}
		if got.SourceLines[1].IsLocal || got.SourceLines[1].Text != "line2-bob" {
			t.Errorf("line 2 expected committed line2-bob, got %+v", got.SourceLines[1])
		}
		assertBlameLine(t, got.SourceLines[1].Blame, c2, "Bob", t2, "source line 2")
		assertBlameLine(t, got.SourceLines[2].Blame, c3, "Carol", t3, "source line 3")
		assertBlameLine(t, got.SourceLines[3].Blame, c3, "Carol", t3, "source line 4")
		if !got.SourceLines[4].IsLocal || got.SourceLines[4].Text != "local-new" {
			t.Errorf("line 5 expected local new line, got %+v", got.SourceLines[4])
		}
	})

	t.Run("brand-new file marks all lines IsLocal", func(t *testing.T) {
		got, err := p.Load("new_wt.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if got.IsDeleted || len(got.OldLines) != 0 {
			t.Errorf("expected non-deleted new file with empty OldLines, got %+v", got)
		}
		if len(got.SourceLines) != 2 {
			t.Fatalf("len(SourceLines) = %d, want 2", len(got.SourceLines))
		}
		for i, sl := range got.SourceLines {
			if sl.LineNo != i+1 || !sl.IsLocal {
				t.Errorf("SourceLines[%d] expected LineNo=%d IsLocal=true, got %+v", i, i+1, sl)
			}
		}
		if got.SourceLines[0].Text != "brand1" || got.SourceLines[1].Text != "brand2" {
			t.Errorf("unexpected texts: %+v", got.SourceLines)
		}
	})

	t.Run("deleted file sets IsDeleted and falls back to HEAD SourceLines", func(t *testing.T) {
		got, err := p.Load("deleted_wt.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if !got.IsDeleted {
			t.Fatalf("expected IsDeleted=true")
		}
		if len(got.SourceLines) != 2 {
			t.Fatalf("len(SourceLines) = %d, want 2", len(got.SourceLines))
		}
		if got.SourceLines[0].Text != "del1" || got.SourceLines[1].Text != "del2" || got.SourceLines[0].IsLocal || got.SourceLines[1].IsLocal {
			t.Errorf("unexpected deleted SourceLines: %+v", got.SourceLines)
		}
		if got.SourceLines[0].Blame.AuthorName != "Carol" || got.SourceLines[1].Blame.AuthorName != "Carol" {
			t.Errorf("unexpected deleted blame authors: %+v", got.SourceLines)
		}
	})

	t.Run("file without trailing EOF newline aligns HEAD blame accurately", func(t *testing.T) {
		got, err := p.Load("nonl.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(got.SourceLines) != 3 {
			t.Fatalf("len(SourceLines) = %d, want 3: %+v", len(got.SourceLines), got.SourceLines)
		}
		if got.SourceLines[0].IsLocal || got.SourceLines[0].Text != "first" {
			t.Errorf("line 1 expected committed 'first', got %+v", got.SourceLines[0])
		}
		assertBlameLine(t, got.SourceLines[0].Blame, noNLHash, "Alice", t1, "nonl line 1")
		if got.SourceLines[1].IsLocal || got.SourceLines[1].Text != "second" {
			t.Errorf("line 2 expected committed 'second', got %+v", got.SourceLines[1])
		}
		assertBlameLine(t, got.SourceLines[1].Blame, noNLHash, "Alice", t1, "nonl line 2")
		if !got.SourceLines[2].IsLocal || got.SourceLines[2].Text != "third-no-nl" {
			t.Errorf("line 3 expected local 'third-no-nl', got %+v", got.SourceLines[2])
		}
	})

	t.Run("CRLF file normalizes line endings and aligns HEAD blame", func(t *testing.T) {
		got, err := p.Load("crlf.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(got.SourceLines) != 3 {
			t.Fatalf("len(SourceLines) = %d, want 3: %+v", len(got.SourceLines), got.SourceLines)
		}
		if got.SourceLines[0].IsLocal || got.SourceLines[0].Text != "alpha" {
			t.Errorf("line 1 expected committed 'alpha', got %+v", got.SourceLines[0])
		}
		assertBlameLine(t, got.SourceLines[0].Blame, crlfHash, "Bob", t2, "crlf line 1")
		if !got.SourceLines[1].IsLocal || got.SourceLines[1].Text != "beta-mod" {
			t.Errorf("line 2 expected local 'beta-mod', got %+v", got.SourceLines[1])
		}
		if !got.SourceLines[2].IsLocal || got.SourceLines[2].Text != "gamma" {
			t.Errorf("line 3 expected local 'gamma', got %+v", got.SourceLines[2])
		}
	})
}

func TestFileBlameProvider_CommitModeAndFileLifecycle(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	t1 := time.Date(2025, 3, 1, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 3, 2, 9, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 3, 3, 10, 0, 0, 0, time.UTC)

	c1 := addCommitWithAuthor(t, dir, "shared.txt", []byte("one\ntwo\n"), "c1-shared", "Alice", "alice@example.com", t1)
	deletedHash := addCommitWithAuthor(t, dir, "deleted.txt", []byte("gone1\ngone2\n"), "c1-deleted", "Alice", "alice@example.com", t1)
	addCommitWithAuthor(t, dir, "empty.txt", []byte{}, "c1-empty", "Alice", "alice@example.com", t1)
	unicodeC1 := addCommitWithAuthor(t, dir, "dir with spaces/日本語.txt", []byte("こんにちは\n"), "c1-unicode", "山田", "yamada@example.com", t1)
	fromHash := addCommitWithAuthor(t, dir, "shared.txt", []byte("one\ntwo-bob\n"), "c2-from", "Bob", "bob@example.com", t2)

	stageTestFile(t, dir, "shared.txt", []byte("one\ntwo-bob\nthree-carol\n"))
	stageTestFile(t, dir, "added.txt", []byte("new1\nnew2\n"))
	stageTestFile(t, dir, "dir with spaces/日本語.txt", []byte("こんにちは\n世界\n"))
	deleteAndStageTestFile(t, dir, "deleted.txt")
	treeHash := runTestGit(t, dir, "write-tree")
	toHash := writeTestCommit(t, dir, treeHash, "Carol", "carol@example.com", t3, "c3-to\n\nDetailed commit body line 1.\nDetailed commit body line 2.\n", fromHash)
	setTestRef(t, dir, "HEAD", toHash)

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      fromHash,
		ToHash:        toHash,
	}, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	t.Run("modified file SourceLines reflect ToCommit full file", func(t *testing.T) {
		got, err := p.Load("shared.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if got.IsWorkingTree || got.IsDeleted {
			t.Errorf("unexpected flags: IsWorkingTree=%v IsDeleted=%v", got.IsWorkingTree, got.IsDeleted)
		}
		if len(got.OldLines) != 2 || len(got.NewLines) != 3 || len(got.SourceLines) != 3 {
			t.Fatalf("unexpected counts: old=%d new=%d src=%d", len(got.OldLines), len(got.NewLines), len(got.SourceLines))
		}
		assertBlameLine(t, got.OldLines[0], c1, "Alice", t1, "old 1")
		assertBlameLine(t, got.OldLines[1], fromHash, "Bob", t2, "old 2")
		assertBlameLine(t, got.SourceLines[0].Blame, c1, "Alice", t1, "src 1")
		assertBlameLine(t, got.SourceLines[1].Blame, fromHash, "Bob", t2, "src 2")
		assertBlameLine(t, got.SourceLines[2].Blame, toHash, "Carol", t3, "src 3")
		if got.SourceLines[0].Text != "one" || got.SourceLines[1].Text != "two-bob" || got.SourceLines[2].Text != "three-carol" {
			t.Errorf("unexpected SourceLines texts: %+v", got.SourceLines)
		}
	})

	t.Run("added file returns nil OldLines and ToCommit SourceLines", func(t *testing.T) {
		got, err := p.Load("added.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if got.OldLines != nil || got.IsDeleted {
			t.Errorf("unexpected OldLines/IsDeleted: %+v", got)
		}
		if len(got.NewLines) != 2 || len(got.SourceLines) != 2 {
			t.Fatalf("unexpected counts: new=%d src=%d", len(got.NewLines), len(got.SourceLines))
		}
		assertBlameLine(t, got.SourceLines[0].Blame, toHash, "Carol", t3, "added src 1")
		assertBlameLine(t, got.SourceLines[1].Blame, toHash, "Carol", t3, "added src 2")
	})

	t.Run("deleted file sets IsDeleted and falls back to FromCommit SourceLines", func(t *testing.T) {
		got, err := p.Load("deleted.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if !got.IsDeleted || got.NewLines != nil {
			t.Errorf("expected IsDeleted=true and nil NewLines, got %+v", got)
		}
		if len(got.OldLines) != 2 || len(got.SourceLines) != 2 {
			t.Fatalf("unexpected counts: old=%d src=%d", len(got.OldLines), len(got.SourceLines))
		}
		assertBlameLine(t, got.SourceLines[0].Blame, deletedHash, "Alice", t1, "deleted src 1")
		assertBlameLine(t, got.SourceLines[1].Blame, deletedHash, "Alice", t1, "deleted src 2")
	})

	t.Run("empty file returns empty slices without error", func(t *testing.T) {
		got, err := p.Load("empty.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(got.OldLines) != 0 || len(got.NewLines) != 0 || len(got.SourceLines) != 0 {
			t.Errorf("expected empty slices for empty file, got %+v", got)
		}
		if got.IsBinary || got.Skipped {
			t.Errorf("expected non-binary non-skipped empty file, got %+v", got)
		}
	})

	t.Run("missing path on both sides returns nil slices without error", func(t *testing.T) {
		got, err := p.Load("does-not-exist.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if got.OldLines != nil || got.NewLines != nil || got.SourceLines != nil {
			t.Errorf("expected nil slices for missing file, got %+v", got)
		}
	})

	t.Run("path with spaces and unicode", func(t *testing.T) {
		got, err := p.Load("dir with spaces/日本語.txt")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(got.SourceLines) != 2 {
			t.Fatalf("len(SourceLines) = %d, want 2", len(got.SourceLines))
		}
		assertBlameLine(t, got.SourceLines[0].Blame, unicodeC1, "山田", t1, "unicode line 1")
		assertBlameLine(t, got.SourceLines[1].Blame, toHash, "Carol", t3, "unicode line 2")
	})

	t.Run("LoadCommit returns full metadata and multiline message", func(t *testing.T) {
		info, err := p.LoadCommit(toHash)
		if err != nil {
			t.Fatalf("LoadCommit failed: %v", err)
		}
		if info.Hash != toHash || info.ShortHash != shortCommitHash(toHash) {
			t.Errorf("hash mismatch: %+v", info)
		}
		if info.AuthorName != "Carol" || info.AuthorEmail != "carol@example.com" || !info.Date.Equal(t3) {
			t.Errorf("author/date mismatch: %+v", info)
		}
		wantMsg := "c3-to\n\nDetailed commit body line 1.\nDetailed commit body line 2.\n"
		if info.Message != wantMsg {
			t.Errorf("Message = %q, want %q", info.Message, wantMsg)
		}
	})

	t.Run("LoadCommit invalid empty and unknown hashes return ExitCodeError(1)", func(t *testing.T) {
		for _, badHash := range []string{"", "   ", "not-a-hash", "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"} {
			_, err := p.LoadCommit(badHash)
			if err == nil {
				t.Errorf("LoadCommit(%q) expected error, got nil", badHash)
				continue
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("LoadCommit(%q) expected ExitCodeError(1), got %T: %v", badHash, err, err)
			}
		}
	})
}

func TestFileBlameProvider_BinaryAndLimits(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	commitTestFile(t, dir, "bin_from.bin", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, "c1-bin-from")
	commitTestFile(t, dir, "bin_to.bin", []byte("text before\n"), "c1-bin-to")
	commitTestFile(t, dir, "big_from.txt", []byte(strings.Repeat("x", 50)+"\n"), "c1-big-from")
	commitTestFile(t, dir, "big_to.txt", []byte("ok\n"), "c1-big-to")
	commitTestFile(t, dir, "exact_bytes.txt", []byte(strings.Repeat("a", 49)+"\n"), "c1-exact-bytes")
	commitTestFile(t, dir, "many_from.txt", []byte("1\n2\n3\n4\n5\n6\n"), "c1-many-from")
	commitTestFile(t, dir, "many_to.txt", []byte("1\n2\n"), "c1-many-to")
	commitTestFile(t, dir, "disk_bin.txt", []byte("plain text\n"), "c1-disk-bin")
	commitTestFile(t, dir, "disk_big.txt", []byte("small\n"), "c1-disk-big")
	commitTestFile(t, dir, "disk_many.txt", []byte("one\n"), "c1-disk-many")
	fromHash := commitTestFile(t, dir, "exact_lines.txt", []byte("1\n2\n3\n4\n5\n"), "c1-exact-lines")

	stageTestFile(t, dir, "bin_from.bin", []byte("now text\n"))
	stageTestFile(t, dir, "bin_to.bin", []byte{0x00, 0x01, 0x02, 0x03})
	stageTestFile(t, dir, "big_from.txt", []byte("small\n"))
	stageTestFile(t, dir, "big_to.txt", []byte(strings.Repeat("y", 50)+"\n"))
	stageTestFile(t, dir, "many_from.txt", []byte("1\n"))
	stageTestFile(t, dir, "many_to.txt", []byte("1\n2\n3\n4\n5\n6\n"))
	runTestGit(t, dir, "commit", "-m", "c2")
	toHash := runTestGit(t, dir, "rev-parse", "HEAD")

	// Overwrite tracked text files on disk with binary / oversized / too-many-lines content
	// to verify working-tree disk checks.
	mustWriteFile(t, filepath.Join(dir, "disk_bin.txt"), []byte{0x00, 0xfe, 0xff, 0x01}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "disk_big.txt"), []byte(strings.Repeat("z", 51)), 0o644)
	mustWriteFile(t, filepath.Join(dir, "disk_many.txt"), []byte("1\n2\n3\n4\n5\n6\n"), 0o644)

	opts := FileBlameOptions{
		MaxFileBytes: 50,
		MaxFileLines: 5,
	}

	commitProvider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      fromHash,
		ToHash:        toHash,
	}, testRepoContext(dir), opts)
	if err != nil {
		t.Fatalf("commit provider init failed: %v", err)
	}
	t.Cleanup(func() { _ = commitProvider.Close() })

	wtFromProvider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      fromHash,
	}, testRepoContext(dir), opts)
	if err != nil {
		t.Fatalf("wt from provider init failed: %v", err)
	}
	t.Cleanup(func() { _ = wtFromProvider.Close() })

	tests := []struct {
		name         string
		provider     *FileBlameProvider
		path         string
		wantBinary   bool
		wantSkipped  bool
		wantMsgSub   string
		wantSrcCount int
	}{
		{"working tree binary in HEAD", wtFromProvider, "bin_from.bin", true, false, "Binary file", 0},
		{"working tree binary on disk", wtFromProvider, "disk_bin.txt", true, false, "Binary file", 0},
		{"commit mode binary on from side", commitProvider, "bin_from.bin", true, false, "Binary file", 0},
		{"commit mode binary on to side", commitProvider, "bin_to.bin", true, false, "Binary file", 0},
		{"working tree HEAD exceeds MaxFileBytes", wtFromProvider, "big_from.txt", false, true, "File too large for blame", 0},
		{"working tree disk exceeds MaxFileBytes", wtFromProvider, "disk_big.txt", false, true, "File too large for blame", 0},
		{"commit mode from exceeds MaxFileBytes", commitProvider, "big_from.txt", false, true, "File too large for blame", 0},
		{"commit mode to exceeds MaxFileBytes", commitProvider, "big_to.txt", false, true, "File too large for blame", 0},
		{"exact MaxFileBytes boundary succeeds", wtFromProvider, "exact_bytes.txt", false, false, "", 1},
		{"working tree HEAD exceeds MaxFileLines", wtFromProvider, "many_from.txt", false, true, "too many lines for blame", 0},
		{"working tree disk exceeds MaxFileLines", wtFromProvider, "disk_many.txt", false, true, "too many lines for blame", 0},
		{"commit mode from exceeds MaxFileLines", commitProvider, "many_from.txt", false, true, "too many lines for blame", 0},
		{"commit mode to exceeds MaxFileLines", commitProvider, "many_to.txt", false, true, "too many lines for blame", 0},
		{"exact MaxFileLines boundary succeeds", wtFromProvider, "exact_lines.txt", false, false, "", 5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.provider.Load(tc.path)
			if err != nil {
				t.Fatalf("Load(%q) unexpected error: %v", tc.path, err)
			}
			if got.IsBinary != tc.wantBinary {
				t.Errorf("IsBinary = %v, want %v (msg=%q)", got.IsBinary, tc.wantBinary, got.Message)
			}
			if got.Skipped != tc.wantSkipped {
				t.Errorf("Skipped = %v, want %v (msg=%q)", got.Skipped, tc.wantSkipped, got.Message)
			}
			if tc.wantMsgSub != "" && !strings.Contains(got.Message, tc.wantMsgSub) {
				t.Errorf("Message = %q, want substring %q", got.Message, tc.wantMsgSub)
			}
			if tc.wantSrcCount > 0 && len(got.SourceLines) != tc.wantSrcCount {
				t.Errorf("len(SourceLines) = %d, want %d", len(got.SourceLines), tc.wantSrcCount)
			}
		})
	}
}

func TestFileBlameProvider_WorkingTreeTraversalAndSymlinkEscape(t *testing.T) {
	t.Parallel()
	repoDir := initTestGitRepo(t)
	h := commitTestFile(t, repoDir, "a.txt", []byte("hello\n"), "init")
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	linkPath := filepath.Join(repoDir, "escape.txt")
	symlinkSupported := true
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		symlinkSupported = false
	}

	provider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      h,
	}, testRepoContext(repoDir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider: %v", err)
	}
	t.Cleanup(func() { _ = provider.Close() })

	t.Run("relative traversal rejected", func(t *testing.T) {
		_, err := provider.Load("../outside.txt")
		if err == nil {
			t.Fatalf("expected error for traversal path, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Errorf("expected input ExitCodeError(2), got %v", err)
		}
	})

	t.Run("symlink escape rejected", func(t *testing.T) {
		if !symlinkSupported {
			t.Skip("symlinks not supported in this environment")
		}
		_, err := provider.Load("escape.txt")
		if err == nil {
			t.Fatalf("expected error for symlink escaping repository root, got nil")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 2 {
			t.Errorf("expected input ExitCodeError(2), got %v", err)
		}
	})
}

func TestFileBlameProvider_ConcurrentWithFileDiffProvider(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	t1 := time.Date(2025, 4, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 4, 2, 10, 0, 0, 0, time.UTC)

	const fileCount = 6
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		stageTestFile(t, dir, name, []byte(fmt.Sprintf("base-%d\n", i)))
	}
	baseTree := runTestGit(t, dir, "write-tree")
	fromHash := writeTestCommit(t, dir, baseTree, "BaseAuthor", "base@example.com", t1, "base")
	setTestRef(t, dir, "HEAD", fromHash)

	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		stageTestFile(t, dir, name, []byte(fmt.Sprintf("base-%d\nchanged-%d\n", i, i)))
	}
	targetTree := runTestGit(t, dir, "write-tree")
	toHash := writeTestCommit(t, dir, targetTree, "TargetAuthor", "target@example.com", t2, "target", fromHash)
	setTestRef(t, dir, "HEAD", toHash)

	mustWriteFile(t, filepath.Join(dir, "f0.txt"), []byte("base-0\nchanged-0\nwt-0\n"), 0o644)

	commitResolved := &ResolvedCommits{IsWorkingTree: false, FromHash: fromHash, ToHash: toHash}
	wtResolved := &ResolvedCommits{IsWorkingTree: true, HeadHash: toHash}

	commitDiff, err := NewFileDiffProvider(commitResolved, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("commitDiff init: %v", err)
	}
	wtDiff, err := NewFileDiffProvider(wtResolved, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatalf("wtDiff init: %v", err)
	}
	commitBlame, err := NewFileBlameProvider(commitResolved, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("commitBlame init: %v", err)
	}
	t.Cleanup(func() { _ = commitBlame.Close() })
	wtBlame, err := NewFileBlameProvider(wtResolved, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("wtBlame init: %v", err)
	}
	t.Cleanup(func() { _ = wtBlame.Close() })

	wantFromFull := fromHash
	wantToFull := toHash

	const workers = 4
	const iters = 3

	var wg sync.WaitGroup
	errCh := make(chan error, workers*5)

	for w := 0; w < workers; w++ {
		wg.Add(5)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % fileCount
				path := fmt.Sprintf("f%d.txt", idx)
				patch, loadErr := commitDiff.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("commitDiff %s: %w", path, loadErr)
					return
				}
				if !strings.Contains(patch.Diff, fmt.Sprintf("+changed-%d", idx)) {
					errCh <- fmt.Errorf("commitDiff %s missing +changed-%d", path, idx)
					return
				}
			}
		}(w)

		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % fileCount
				path := fmt.Sprintf("f%d.txt", idx)
				patch, loadErr := wtDiff.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("wtDiff %s: %w", path, loadErr)
					return
				}
				if idx == 0 && !strings.Contains(patch.Diff, "+wt-0") {
					errCh <- fmt.Errorf("wtDiff f0.txt missing +wt-0")
					return
				}
			}
		}(w)

		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % fileCount
				path := fmt.Sprintf("f%d.txt", idx)
				blame, loadErr := commitBlame.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("commitBlame %s: %w", path, loadErr)
					return
				}
				if len(blame.SourceLines) != 2 || blame.SourceLines[0].Blame.FullHash != wantFromFull || blame.SourceLines[1].Blame.FullHash != wantToFull {
					errCh <- fmt.Errorf("commitBlame %s bad SourceLines: %+v", path, blame.SourceLines)
					return
				}
			}
		}(w)

		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				idx := (id + j) % fileCount
				path := fmt.Sprintf("f%d.txt", idx)
				blame, loadErr := wtBlame.Load(path)
				if loadErr != nil {
					errCh <- fmt.Errorf("wtBlame %s: %w", path, loadErr)
					return
				}
				if !blame.IsWorkingTree || len(blame.OldLines) != 2 || blame.OldLines[1].FullHash != wantToFull {
					errCh <- fmt.Errorf("wtBlame %s unexpected result: %+v", path, blame)
					return
				}
				if idx == 0 && (len(blame.SourceLines) != 3 || !blame.SourceLines[2].IsLocal) {
					errCh <- fmt.Errorf("wtBlame f0.txt expected 3rd local line: %+v", blame.SourceLines)
					return
				}
			}
		}(w)

		go func(id int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				hash := wantFromFull
				wantMsg := "base"
				if (id+j)%2 == 1 {
					hash = wantToFull
					wantMsg = "target"
				}
				info, loadErr := commitBlame.LoadCommit(hash)
				if loadErr != nil {
					errCh <- fmt.Errorf("LoadCommit %s: %w", hash, loadErr)
					return
				}
				if info.Hash != hash || !strings.HasPrefix(info.Message, wantMsg) {
					errCh <- fmt.Errorf("LoadCommit %s bad info: %+v", hash, info)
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

func TestAlignWorkingTreeBlame_EmptyHashOnEqualLine(t *testing.T) {
	t.Parallel()
	headTexts := []string{"line-one", "line-two"}
	diskLines := []string{"line-one", "line-two", "line-added"}
	headBlame := []model.BlameLine{
		{}, // Intentionally empty Hash on unchanged line
		{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "Alice"},
	}
	hunks := parseUnifiedDiffHunks([]byte("@@ -2,0 +3 @@\n+line-added\n"))

	got := alignWorkingTreeBlameFromHunks(headTexts, headBlame, diskLines, hunks)
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3: %+v", len(got), got)
	}
	if got[0].LineNo != 1 || got[0].Text != "line-one" || got[0].IsLocal || got[0].Blame.Hash != "" {
		t.Errorf("equal line with empty hash should keep IsLocal=false, got %+v", got[0])
	}
	if got[1].LineNo != 2 || got[1].Text != "line-two" || got[1].IsLocal || got[1].Blame.Hash != "1234567" {
		t.Errorf("equal line 2 unexpected: %+v", got[1])
	}
	if got[2].LineNo != 3 || got[2].Text != "line-added" || !got[2].IsLocal {
		t.Errorf("inserted line 3 expected IsLocal=true, got %+v", got[2])
	}
}

func TestParseGitBlamePorcelain(t *testing.T) {
	t.Parallel()
	t.Run("empty output", func(t *testing.T) {
		lines, texts, err := parseGitBlamePorcelain(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if lines != nil || texts != nil {
			t.Errorf("expected nil slices, got lines=%v texts=%v", lines, texts)
		}
	})

	t.Run("repeated commit reuses cached metadata, ignores unknown and flag headers, strips CR, handles tz", func(t *testing.T) {
		sha1 := "1111111111111111111111111111111111111111"
		sha2 := "2222222222222222222222222222222222222222"
		raw := strings.Join([]string{
			sha1 + " 1 1 2",
			"author Alice",
			"author-mail <alice@example.com>",
			"author-time 1700000000",
			"author-tz +0900",
			"boundary",
			"future-key future value",
			"filename file.txt",
			"\tfirst line\r",
			"",
			sha1 + " 2 2",
			"\tsecond line",
			sha2 + " 3 3 1",
			"author Bob",
			"author-time 1700003600",
			"author-tz -0500",
			"unknown-flag",
			"another-future-header 123",
			"\tthird line\r",
		}, "\n") + "\n"

		lines, texts, err := parseGitBlamePorcelain([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lines) != 3 || len(texts) != 3 {
			t.Fatalf("got %d lines and %d texts, want 3/3", len(lines), len(texts))
		}

		wantTexts := []string{"first line", "second line", "third line"}
		for i, want := range wantTexts {
			if texts[i] != want {
				t.Errorf("texts[%d] = %q, want %q", i, texts[i], want)
			}
		}

		if lines[0].FullHash != sha1 || lines[0].Hash != sha1[:shortHashLen] || lines[0].AuthorName != "Alice" {
			t.Errorf("line 0 metadata mismatch: %+v", lines[0])
		}
		if _, off := lines[0].Date.Zone(); off != 9*3600 {
			t.Errorf("line 0 tz offset = %d, want %d (+0900)", off, 9*3600)
		}
		if !lines[0].Date.Equal(time.Unix(1700000000, 0).UTC()) {
			t.Errorf("line 0 instant = %v, want %v", lines[0].Date, time.Unix(1700000000, 0).UTC())
		}

		// Repeated commit block reuses cached author/time/tz.
		if lines[1].FullHash != sha1 || lines[1].AuthorName != "Alice" || !lines[1].Date.Equal(lines[0].Date) {
			t.Errorf("line 1 did not reuse cached metadata: %+v", lines[1])
		}
		if _, off := lines[1].Date.Zone(); off != 9*3600 {
			t.Errorf("line 1 tz offset = %d, want %d (+0900)", off, 9*3600)
		}

		if lines[2].FullHash != sha2 || lines[2].AuthorName != "Bob" {
			t.Errorf("line 2 metadata mismatch: %+v", lines[2])
		}
		if _, off := lines[2].Date.Zone(); off != -5*3600 {
			t.Errorf("line 2 tz offset = %d, want %d (-0500)", off, -5*3600)
		}
		if !lines[2].Date.Equal(time.Unix(1700003600, 0).UTC()) {
			t.Errorf("line 2 instant = %v, want %v", lines[2].Date, time.Unix(1700003600, 0).UTC())
		}
	})

	t.Run("64-char SHA-256-like hash accepted", func(t *testing.T) {
		sha256 := strings.Repeat("a1b2c3d4", 8)
		if len(sha256) != 64 {
			t.Fatalf("sanity check failed: len=%d", len(sha256))
		}
		raw := strings.Join([]string{
			sha256 + " 1 1 1",
			"author Carol",
			"author-time 1700000100",
			"author-tz +0000",
			"\tsha256 line",
		}, "\n")
		lines, texts, err := parseGitBlamePorcelain([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lines) != 1 || len(texts) != 1 {
			t.Fatalf("got %d/%d, want 1/1", len(lines), len(texts))
		}
		if lines[0].FullHash != sha256 || lines[0].Hash != sha256[:shortHashLen] {
			t.Errorf("hash mismatch: %+v", lines[0])
		}
		if texts[0] != "sha256 line" {
			t.Errorf("text = %q, want %q", texts[0], "sha256 line")
		}
	})

	t.Run("malformed header errors", func(t *testing.T) {
		badHeaders := []struct {
			name string
			in   string
		}{
			{"too few fields", "11111111 1\n\ttext\n"},
			{"non-hex hash", "zzzzzzzz 1 1\n\ttext\n"},
			{"hash too short", "123456 1 1\n\ttext\n"},
		}
		for _, tc := range badHeaders {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := parseGitBlamePorcelain([]byte(tc.in))
				if err == nil || !strings.Contains(err.Error(), "unexpected blame header line") {
					t.Errorf("expected malformed header error, got %v", err)
				}
			})
		}
	})

	t.Run("missing tab content line error", func(t *testing.T) {
		raw := strings.Join([]string{
			"abcdef1234567890abcdef1234567890abcdef12 1 1 1",
			"author Alice",
			"summary no content line follows",
		}, "\n") + "\n"
		_, _, err := parseGitBlamePorcelain([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), "missing source line content") {
			t.Errorf("expected missing source line content error, got %v", err)
		}
	})
}

func TestParseGitBatchCheckLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want gitBlobMeta
	}{
		{"empty", "", gitBlobMeta{}},
		{"whitespace", "   \n", gitBlobMeta{}},
		{"missing", "deadbeef:foo.txt missing\n", gitBlobMeta{}},
		{"non-blob tree", "tree 128 0123456789abcdef0123456789abcdef01234567\n", gitBlobMeta{}},
		{"non-blob commit", "commit 200 0123456789abcdef0123456789abcdef01234567\n", gitBlobMeta{}},
		{"too few fields", "blob 42\n", gitBlobMeta{}},
		{"invalid size", "blob nope 0123456789abcdef0123456789abcdef01234567\n", gitBlobMeta{}},
		{
			name: "valid blob",
			in:   "blob 42 0123456789abcdef0123456789abcdef01234567\n",
			want: gitBlobMeta{
				exists: true,
				size:   42,
				oid:    "0123456789abcdef0123456789abcdef01234567",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseGitBatchCheckLine(tc.in); got != tc.want {
				t.Errorf("parseGitBatchCheckLine(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseGitShowCommit(t *testing.T) {
	t.Parallel()
	t.Run("valid multiline message preserving trailing newline", func(t *testing.T) {
		hash := "0123456789abcdef0123456789abcdef01234567"
		msg := "feat: migrate blame\n\nBody line 1\nBody line 2\n"
		raw := strings.Join([]string{hash, "Alice", "alice@example.com", "1700000000", msg}, "\x1f") + "\x00"

		info, err := parseGitShowCommit([]byte(raw))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if info.Hash != hash || info.ShortHash != hash[:shortHashLen] {
			t.Errorf("hash mismatch: %+v", info)
		}
		if info.AuthorName != "Alice" || info.AuthorEmail != "alice@example.com" {
			t.Errorf("author mismatch: %+v", info)
		}
		if !info.Date.Equal(time.Unix(1700000000, 0).UTC()) {
			t.Errorf("date mismatch: got %v", info.Date)
		}
		if info.Message != msg {
			t.Errorf("Message = %q, want %q", info.Message, msg)
		}
	})

	t.Run("invalid output with fewer than 5 fields", func(t *testing.T) {
		for _, bad := range []string{"", "onlyhash", "a\x1fb\x1fc\x1fd\x00"} {
			if _, err := parseGitShowCommit([]byte(bad)); err == nil {
				t.Errorf("parseGitShowCommit(%q) expected error, got nil", bad)
			}
		}
	})
}

func TestFileBlameProvider_ContextCancelAndClose(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      h,
	}, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider failed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := p.LoadContext(canceledCtx, "a.txt"); !errors.Is(err, context.Canceled) {
		t.Errorf("LoadContext(canceled) = %v, want context.Canceled", err)
	}
	if _, err := p.LoadCommitContext(canceledCtx, h); !errors.Is(err, context.Canceled) {
		t.Errorf("LoadCommitContext(canceled) = %v, want context.Canceled", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}

	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"LoadContext after Close", func() error {
			_, err := p.LoadContext(context.Background(), "a.txt")
			return err
		}},
		{"LoadCommitContext after Close", func() error {
			_, err := p.LoadCommitContext(context.Background(), h)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.fn()
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T: %v", err, err)
			}
			if !strings.Contains(err.Error(), "closed") {
				t.Errorf("expected closed error message, got %q", err.Error())
			}
		})
	}

	var zero FileBlameProvider
	if err := zero.Close(); err != nil {
		t.Errorf("zero-value Close failed: %v", err)
	}
	if err := zero.Close(); err != nil {
		t.Errorf("second zero-value Close failed: %v", err)
	}
}

func TestFileBlameProvider_CommitModeIdenticalCommits(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	t1 := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, dir, "same.txt", []byte("one\ntwo\n"), "same commit", "Alice", "alice@example.com", t1)

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      h,
		ToHash:        h,
	}, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider failed: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })

	got, err := p.Load("same.txt")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got.IsWorkingTree || got.IsDeleted || got.IsBinary || got.Skipped {
		t.Fatalf("unexpected flags: %+v", got)
	}
	if len(got.OldLines) != 2 || len(got.NewLines) != 2 || len(got.SourceLines) != 2 {
		t.Fatalf("unexpected line counts: old=%d new=%d src=%d", len(got.OldLines), len(got.NewLines), len(got.SourceLines))
	}
	for i := range got.OldLines {
		if got.OldLines[i] != got.NewLines[i] {
			t.Errorf("line %d mismatch: old=%+v new=%+v", i, got.OldLines[i], got.NewLines[i])
		}
		assertBlameLine(t, got.OldLines[i], h, "Alice", t1, fmt.Sprintf("line %d", i+1))
	}
	if got.SourceLines[0].Text != "one" || got.SourceLines[1].Text != "two" {
		t.Errorf("unexpected source lines: %+v", got.SourceLines)
	}
}

func TestParseAndAlignUnifiedDiffHunks(t *testing.T) {
	t.Parallel()
	b := func(hash string) model.BlameLine {
		return model.BlameLine{Hash: hash[:7], FullHash: hash, AuthorName: "Author-" + hash[:1]}
	}
	b1 := b(strings.Repeat("1", 40))
	b2 := b(strings.Repeat("2", 40))
	b3 := b(strings.Repeat("3", 40))
	b4 := b(strings.Repeat("4", 40))

	t.Run("no hunks preserves all head blame", func(t *testing.T) {
		got := alignWorkingTreeBlameFromHunks([]string{"a", "b"}, []model.BlameLine{b1, b2}, []string{"a", "b"}, nil)
		if len(got) != 2 || got[0].IsLocal || got[1].IsLocal || got[0].Blame != b1 || got[1].Blame != b2 {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("insert at top and bottom", func(t *testing.T) {
		hunks := parseUnifiedDiffHunks([]byte("@@ -0,0 +1 @@\n+top\n@@ -2,0 +4 @@\n+bot\n"))
		wantHunks := []unifiedDiffHunk{
			{oldStart: 0, oldCount: 0, newStart: 1, newCount: 1},
			{oldStart: 2, oldCount: 0, newStart: 4, newCount: 1},
		}
		if !reflect.DeepEqual(hunks, wantHunks) {
			t.Fatalf("hunks = %+v, want %+v", hunks, wantHunks)
		}
		got := alignWorkingTreeBlameFromHunks([]string{"h1", "h2"}, []model.BlameLine{b1, b2}, []string{"top", "h1", "h2", "bot"}, hunks)
		if len(got) != 4 || !got[0].IsLocal || got[1].IsLocal || got[1].Blame != b1 || got[2].IsLocal || got[2].Blame != b2 || !got[3].IsLocal {
			t.Fatalf("unexpected alignment: %+v", got)
		}
	})

	t.Run("delete top and middle", func(t *testing.T) {
		hunks := parseUnifiedDiffHunks([]byte("@@ -1 +0,0 @@\n-d1\n@@ -3 +1,0 @@\n-d3\n"))
		got := alignWorkingTreeBlameFromHunks([]string{"d1", "k2", "d3", "k4"}, []model.BlameLine{b1, b2, b3, b4}, []string{"k2", "k4"}, hunks)
		if len(got) != 2 || got[0].IsLocal || got[0].Blame != b2 || got[1].IsLocal || got[1].Blame != b4 {
			t.Fatalf("unexpected deletion alignment: %+v", got)
		}
	})

	t.Run("replacement hunk trims identical prefix and suffix", func(t *testing.T) {
		hunks := parseUnifiedDiffHunks([]byte("@@ -1,3 +1,3 @@\n"))
		got := alignWorkingTreeBlameFromHunks(
			[]string{"same1", "old2", "same3"},
			[]model.BlameLine{b1, b2, b3},
			[]string{"same1", "new2", "same3"},
			hunks,
		)
		if len(got) != 3 || got[0].IsLocal || got[0].Blame != b1 || !got[1].IsLocal || got[2].IsLocal || got[2].Blame != b3 {
			t.Fatalf("unexpected replacement alignment: %+v", got)
		}
	})

	t.Run("working tree blame in linked worktree", func(t *testing.T) {
		mainDir := initTestGitRepo(t)
		c1 := commitTestFile(t, mainDir, "f.txt", []byte("one\ntwo\n"), "init")
		wtDir := addTestWorktree(t, mainDir, "wt-blame", c1)
		if err := os.WriteFile(filepath.Join(wtDir, "f.txt"), []byte("one\ntwo-local\nthree-local\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wtCtx, err := OpenRepository(context.Background(), wtDir)
		if err != nil {
			t.Fatalf("OpenRepository(wt): %v", err)
		}
		p, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c1}, wtCtx, FileBlameOptions{})
		if err != nil {
			t.Fatalf("NewFileBlameProvider(wt): %v", err)
		}
		defer func() { _ = p.Close() }()
		got, err := p.Load("f.txt")
		if err != nil {
			t.Fatalf("Load(wt): %v", err)
		}
		if len(got.SourceLines) != 3 || got.SourceLines[0].IsLocal || !got.SourceLines[1].IsLocal || !got.SourceLines[2].IsLocal {
			t.Fatalf("unexpected wt blame SourceLines: %+v", got.SourceLines)
		}
	})
}

func TestFileBlameProvider_WorkingTreeIgnoresInterHunkContext(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "f.txt", []byte("l1\nl2\nl3\nl4\nl5\n"), "init")
	runTestGit(t, mainDir, "config", "diff.interHunkContext", "3")
	if err := os.WriteFile(filepath.Join(mainDir, "f.txt"), []byte("l1-mod\nl2\nl3-mod\nl4\nl5\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := NewFileBlameProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: c1}, testRepoContext(mainDir), FileBlameOptions{})
	if err != nil {
		t.Fatalf("NewFileBlameProvider: %v", err)
	}
	defer func() { _ = p.Close() }()

	got, err := p.Load("f.txt")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.SourceLines) != 5 {
		t.Fatalf("len(SourceLines) = %d, want 5", len(got.SourceLines))
	}
	if !got.SourceLines[0].IsLocal || got.SourceLines[1].IsLocal || !got.SourceLines[2].IsLocal || got.SourceLines[3].IsLocal || got.SourceLines[4].IsLocal {
		t.Fatalf("unexpected IsLocal flags: %+v", got.SourceLines)
	}
	if got.SourceLines[1].Blame.FullHash != c1 {
		t.Fatalf("line 2 blame hash = %q, want %q", got.SourceLines[1].Blame.FullHash, c1)
	}
}
