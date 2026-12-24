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

func addCommitWithAuthor(
	t *testing.T,
	repo *git.Repository,
	dir, relPath string,
	content []byte,
	msg, authorName, authorEmail string,
	when time.Time,
) plumbing.Hash {
	t.Helper()
	mustWriteFile(t, filepath.Join(dir, relPath), content, 0o644)

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	if _, err := wt.Add(relPath); err != nil {
		t.Fatalf("failed to add %s: %v", relPath, err)
	}

	hash, err := wt.Commit(msg, &git.CommitOptions{
		Author: &object.Signature{
			Name:  authorName,
			Email: authorEmail,
			When:  when,
		},
		Committer: &object.Signature{
			Name:  authorName,
			Email: authorEmail,
			When:  when,
		},
	})
	if err != nil {
		t.Fatalf("failed to commit %s: %v", msg, err)
	}
	return hash
}

func assertBlameLine(t *testing.T, got model.BlameLine, wantHash plumbing.Hash, wantAuthor string, wantDate time.Time, label string) {
	t.Helper()
	wantFull := wantHash.String()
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
	dir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	commit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("failed to get commit: %v", err)
	}

	missingCommit := &object.Commit{
		Hash: plumbing.NewHash("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"),
	}

	tests := []struct {
		name     string
		resolved *ResolvedCommits
		repoRoot string
		wantSub  string
	}{
		{
			name:     "nil resolved",
			resolved: nil,
			repoRoot: dir,
			wantSub:  "resolved commits must not be nil",
		},
		{
			name: "empty repo root",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: "",
			wantSub:  "repository root is required for blame",
		},
		{
			name: "whitespace repo root",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: "   ",
			wantSub:  "repository root is required for blame",
		},
		{
			name: "working tree missing head commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    nil,
			},
			repoRoot: dir,
			wantSub:  "HEAD commit is required for working tree blame",
		},
		{
			name: "commit mode missing from commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    nil,
				ToCommit:      commit,
			},
			repoRoot: dir,
			wantSub:  "from and to commits are required for commit blame",
		},
		{
			name: "commit mode missing to commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    commit,
				ToCommit:      nil,
			},
			repoRoot: dir,
			wantSub:  "from and to commits are required for commit blame",
		},
		{
			name: "commit mode missing both commits",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
			},
			repoRoot: dir,
			wantSub:  "from and to commits are required for commit blame",
		},
		{
			name: "working tree unresolvable head commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    missingCommit,
			},
			repoRoot: dir,
			wantSub:  "failed to resolve HEAD commit",
		},
		{
			name: "commit mode unresolvable from commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    missingCommit,
				ToCommit:      commit,
			},
			repoRoot: dir,
			wantSub:  "failed to resolve base commit",
		},
		{
			name: "commit mode unresolvable to commit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    commit,
				ToCommit:      missingCommit,
			},
			repoRoot: dir,
			wantSub:  "failed to resolve target commit",
		},
		{
			name: "non-repository root path",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: t.TempDir(),
			wantSub:  "failed to open git repository",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileBlameProvider(tc.resolved, tc.repoRoot, FileBlameOptions{})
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
}

func TestFileBlameProvider_DefaultOptionsAndPathNormalization(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	t1 := time.Date(2025, 1, 10, 9, 0, 0, 0, time.UTC)
	h := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("alpha\nbeta\n"), "init", "Alice", "alice@example.com", t1)
	commit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("failed to get commit: %v", err)
	}

	resolved := &ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    commit,
	}

	p, err := NewFileBlameProvider(resolved, dir, FileBlameOptions{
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
	dir, repo := initTempRepoForFileDiff(t)
	t1 := time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 2, 2, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 2, 3, 12, 0, 0, 0, time.UTC)

	c1 := addCommitWithAuthor(t, repo, dir, "multi.txt", []byte("line1\nline2\n"), "c1", "Alice", "alice@example.com", t1)
	c2 := addCommitWithAuthor(t, repo, dir, "multi.txt", []byte("line1\nline2-bob\nline3-bob\n"), "c2", "Bob", "bob@example.com", t2)
	c3 := addCommitWithAuthor(t, repo, dir, "multi.txt", []byte("line1\nline2-bob\nline3-carol\nline4-carol\n"), "c3", "Carol", "carol@example.com", t3)
	addCommitWithAuthor(t, repo, dir, "deleted_wt.txt", []byte("del1\ndel2\n"), "c3-del", "Carol", "carol@example.com", t3)
	noNLHash := addCommitWithAuthor(t, repo, dir, "nonl.txt", []byte("first\nsecond"), "c3-nonl", "Alice", "alice@example.com", t1)
	crlfHash := addCommitWithAuthor(t, repo, dir, "crlf.txt", []byte("alpha\r\nbeta\r\n"), "c3-crlf", "Bob", "bob@example.com", t2)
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

	headCommit, err := repo.CommitObject(headHash)
	if err != nil {
		t.Fatalf("failed to get HEAD commit: %v", err)
	}

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    headCommit,
	}, dir, FileBlameOptions{})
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
	dir, repo := initTempRepoForFileDiff(t)
	t1 := time.Date(2025, 3, 1, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 3, 2, 9, 0, 0, 0, time.UTC)
	t3 := time.Date(2025, 3, 3, 10, 0, 0, 0, time.UTC)

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	c1 := addCommitWithAuthor(t, repo, dir, "shared.txt", []byte("one\ntwo\n"), "c1-shared", "Alice", "alice@example.com", t1)
	deletedHash := addCommitWithAuthor(t, repo, dir, "deleted.txt", []byte("gone1\ngone2\n"), "c1-deleted", "Alice", "alice@example.com", t1)
	addCommitWithAuthor(t, repo, dir, "empty.txt", []byte{}, "c1-empty", "Alice", "alice@example.com", t1)
	unicodeC1 := addCommitWithAuthor(t, repo, dir, "dir with spaces/日本語.txt", []byte("こんにちは\n"), "c1-unicode", "山田", "yamada@example.com", t1)
	fromHash := addCommitWithAuthor(t, repo, dir, "shared.txt", []byte("one\ntwo-bob\n"), "c2-from", "Bob", "bob@example.com", t2)

	mustWriteFile(t, filepath.Join(dir, "shared.txt"), []byte("one\ntwo-bob\nthree-carol\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "added.txt"), []byte("new1\nnew2\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "dir with spaces/日本語.txt"), []byte("こんにちは\n世界\n"), 0o644)
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatalf("remove deleted.txt: %v", err)
	}
	if _, err := wt.Remove("deleted.txt"); err != nil {
		t.Fatalf("wt.Remove deleted.txt: %v", err)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("wt.Add: %v", err)
	}
	toHash, err := wt.Commit("c3-to\n\nDetailed commit body line 1.\nDetailed commit body line 2.\n", &git.CommitOptions{
		Author:    &object.Signature{Name: "Carol", Email: "carol@example.com", When: t3},
		Committer: &object.Signature{Name: "Carol", Email: "carol@example.com", When: t3},
	})
	if err != nil {
		t.Fatalf("commit c3-to: %v", err)
	}

	fromCommit, err := repo.CommitObject(fromHash)
	if err != nil {
		t.Fatalf("CommitObject(from): %v", err)
	}
	toCommit, err := repo.CommitObject(toHash)
	if err != nil {
		t.Fatalf("CommitObject(to): %v", err)
	}

	p, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    fromCommit,
		ToCommit:      toCommit,
	}, dir, FileBlameOptions{})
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
		info, err := p.LoadCommit(toHash.String())
		if err != nil {
			t.Fatalf("LoadCommit failed: %v", err)
		}
		if info.Hash != toHash.String() || info.ShortHash != shortCommitHash(toHash.String()) {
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
	dir, repo := initTempRepoForFileDiff(t)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	addCommit(t, repo, dir, "bin_from.bin", []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01}, "c1-bin-from")
	addCommit(t, repo, dir, "bin_to.bin", []byte("text before\n"), "c1-bin-to")
	addCommit(t, repo, dir, "big_from.txt", []byte(strings.Repeat("x", 50)+"\n"), "c1-big-from")
	addCommit(t, repo, dir, "big_to.txt", []byte("ok\n"), "c1-big-to")
	addCommit(t, repo, dir, "exact_bytes.txt", []byte(strings.Repeat("a", 49)+"\n"), "c1-exact-bytes")
	addCommit(t, repo, dir, "many_from.txt", []byte("1\n2\n3\n4\n5\n6\n"), "c1-many-from")
	addCommit(t, repo, dir, "many_to.txt", []byte("1\n2\n"), "c1-many-to")
	addCommit(t, repo, dir, "disk_bin.txt", []byte("plain text\n"), "c1-disk-bin")
	addCommit(t, repo, dir, "disk_big.txt", []byte("small\n"), "c1-disk-big")
	addCommit(t, repo, dir, "disk_many.txt", []byte("one\n"), "c1-disk-many")
	fromHash := addCommit(t, repo, dir, "exact_lines.txt", []byte("1\n2\n3\n4\n5\n"), "c1-exact-lines")

	mustWriteFile(t, filepath.Join(dir, "bin_from.bin"), []byte("now text\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "bin_to.bin"), []byte{0x00, 0x01, 0x02, 0x03}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "big_from.txt"), []byte("small\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "big_to.txt"), []byte(strings.Repeat("y", 50)+"\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "many_from.txt"), []byte("1\n"), 0o644)
	mustWriteFile(t, filepath.Join(dir, "many_to.txt"), []byte("1\n2\n3\n4\n5\n6\n"), 0o644)
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("wt.Add: %v", err)
	}
	toHash, err := wt.Commit("c2", defaultCommitOpts())
	if err != nil {
		t.Fatalf("wt.Commit: %v", err)
	}

	// Overwrite tracked text files on disk with binary / oversized / too-many-lines content
	// to verify working-tree disk checks.
	mustWriteFile(t, filepath.Join(dir, "disk_bin.txt"), []byte{0x00, 0xfe, 0xff, 0x01}, 0o644)
	mustWriteFile(t, filepath.Join(dir, "disk_big.txt"), []byte(strings.Repeat("z", 51)), 0o644)
	mustWriteFile(t, filepath.Join(dir, "disk_many.txt"), []byte("1\n2\n3\n4\n5\n6\n"), 0o644)

	fromCommit, err := repo.CommitObject(fromHash)
	if err != nil {
		t.Fatalf("CommitObject(from): %v", err)
	}
	toCommit, err := repo.CommitObject(toHash)
	if err != nil {
		t.Fatalf("CommitObject(to): %v", err)
	}

	opts := FileBlameOptions{
		MaxFileBytes: 50,
		MaxFileLines: 5,
	}

	commitProvider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    fromCommit,
		ToCommit:      toCommit,
	}, dir, opts)
	if err != nil {
		t.Fatalf("commit provider init failed: %v", err)
	}
	t.Cleanup(func() { _ = commitProvider.Close() })

	wtFromProvider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    fromCommit,
	}, dir, opts)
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
	repoDir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, repoDir, "a.txt", []byte("hello\n"), "init")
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

	headCommit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("get HEAD commit: %v", err)
	}

	provider, err := NewFileBlameProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    headCommit,
	}, repoDir, FileBlameOptions{})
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
	dir, repo := initTempRepoForFileDiff(t)
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	t1 := time.Date(2025, 4, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 4, 2, 10, 0, 0, 0, time.UTC)

	const fileCount = 6
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		mustWriteFile(t, filepath.Join(dir, name), []byte(fmt.Sprintf("base-%d\n", i)), 0o644)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("wt.Add base: %v", err)
	}
	fromHash, err := wt.Commit("base", &git.CommitOptions{
		Author:    &object.Signature{Name: "BaseAuthor", Email: "base@example.com", When: t1},
		Committer: &object.Signature{Name: "BaseAuthor", Email: "base@example.com", When: t1},
	})
	if err != nil {
		t.Fatalf("commit base: %v", err)
	}

	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		mustWriteFile(t, filepath.Join(dir, name), []byte(fmt.Sprintf("base-%d\nchanged-%d\n", i, i)), 0o644)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatalf("wt.Add target: %v", err)
	}
	toHash, err := wt.Commit("target", &git.CommitOptions{
		Author:    &object.Signature{Name: "TargetAuthor", Email: "target@example.com", When: t2},
		Committer: &object.Signature{Name: "TargetAuthor", Email: "target@example.com", When: t2},
	})
	if err != nil {
		t.Fatalf("commit target: %v", err)
	}

	mustWriteFile(t, filepath.Join(dir, "f0.txt"), []byte("base-0\nchanged-0\nwt-0\n"), 0o644)

	fromCommit, err := repo.CommitObject(fromHash)
	if err != nil {
		t.Fatalf("CommitObject(from): %v", err)
	}
	toCommit, err := repo.CommitObject(toHash)
	if err != nil {
		t.Fatalf("CommitObject(to): %v", err)
	}

	commitResolved := &ResolvedCommits{IsWorkingTree: false, FromCommit: fromCommit, ToCommit: toCommit}
	wtResolved := &ResolvedCommits{IsWorkingTree: true, HeadCommit: toCommit}

	commitDiff, err := NewFileDiffProvider(commitResolved, dir, FileDiffOptions{})
	if err != nil {
		t.Fatalf("commitDiff init: %v", err)
	}
	wtDiff, err := NewFileDiffProvider(wtResolved, dir, FileDiffOptions{})
	if err != nil {
		t.Fatalf("wtDiff init: %v", err)
	}
	commitBlame, err := NewFileBlameProvider(commitResolved, dir, FileBlameOptions{})
	if err != nil {
		t.Fatalf("commitBlame init: %v", err)
	}
	t.Cleanup(func() { _ = commitBlame.Close() })
	wtBlame, err := NewFileBlameProvider(wtResolved, dir, FileBlameOptions{})
	if err != nil {
		t.Fatalf("wtBlame init: %v", err)
	}
	t.Cleanup(func() { _ = wtBlame.Close() })

	wantFromFull := fromHash.String()
	wantToFull := toHash.String()

	const workers = 6
	const iters = 15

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
	headContent := "line-one\nline-two\n"
	diskContent := "line-one\nline-two\nline-added\n"
	headBlame := []model.BlameLine{
		{}, // Intentionally empty Hash on DiffEqual line
		{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "Alice"},
	}

	got := alignWorkingTreeBlame(headContent, headBlame, diskContent)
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
