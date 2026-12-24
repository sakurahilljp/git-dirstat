package gitutil

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func createCommitObject(
	t *testing.T,
	repo *git.Repository,
	treeHash plumbing.Hash,
	parents []plumbing.Hash,
	msg, authorName, authorEmail string,
	when time.Time,
) plumbing.Hash {
	t.Helper()
	sig := object.Signature{
		Name:  authorName,
		Email: authorEmail,
		When:  when,
	}
	c := &object.Commit{
		Author:       sig,
		Committer:    sig,
		Message:      msg,
		TreeHash:     treeHash,
		ParentHashes: parents,
	}
	obj := repo.Storer.NewEncodedObject()
	if err := c.Encode(obj); err != nil {
		t.Fatalf("failed to encode commit %q: %v", msg, err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("failed to store commit %q: %v", msg, err)
	}
	return hash
}

func storeTree(t *testing.T, repo *git.Repository, entries []object.TreeEntry) plumbing.Hash {
	t.Helper()
	tree := &object.Tree{Entries: entries}
	obj := repo.Storer.NewEncodedObject()
	if err := tree.Encode(obj); err != nil {
		t.Fatalf("failed to encode tree: %v", err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("failed to store tree: %v", err)
	}
	return hash
}

func storeBlob(t *testing.T, repo *git.Repository, content []byte) plumbing.Hash {
	t.Helper()
	obj := repo.Storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	w, err := obj.Writer()
	if err != nil {
		t.Fatalf("failed to get blob writer: %v", err)
	}
	if _, err := w.Write(content); err != nil {
		_ = w.Close()
		t.Fatalf("failed to write blob: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("failed to close blob writer: %v", err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("failed to store blob: %v", err)
	}
	return hash
}

func commitMultipleFiles(
	t *testing.T,
	repo *git.Repository,
	dir string,
	files map[string][]byte,
	msg, authorName, authorEmail string,
	when time.Time,
) plumbing.Hash {
	t.Helper()
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	for relPath, content := range files {
		mustWriteFile(t, filepath.Join(dir, relPath), content, 0o644)
		if _, err := wt.Add(relPath); err != nil {
			t.Fatalf("failed to add %s: %v", relPath, err)
		}
	}
	sig := &object.Signature{Name: authorName, Email: authorEmail, When: when}
	hash, err := wt.Commit(msg, &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		t.Fatalf("failed to commit %q: %v", msg, err)
	}
	return hash
}

func assertHashes(t *testing.T, entries []model.LogEntry, want []plumbing.Hash, label string) {
	t.Helper()
	if len(entries) != len(want) {
		got := make([]string, len(entries))
		for i, e := range entries {
			got[i] = e.ShortHash
		}
		wantShort := make([]string, len(want))
		for i, h := range want {
			wantShort[i] = shortCommitHash(h.String())
		}
		t.Fatalf("%s: got %d commits %v, want %d %v", label, len(entries), got, len(want), wantShort)
	}
	for i, h := range want {
		if entries[i].Hash != h.String() {
			t.Errorf("%s[%d]: Hash = %q, want %q", label, i, entries[i].Hash, h.String())
		}
		if entries[i].ShortHash != shortCommitHash(h.String()) {
			t.Errorf("%s[%d]: ShortHash = %q, want %q", label, i, entries[i].ShortHash, shortCommitHash(h.String()))
		}
	}
}

func TestNewFileLogProvider_ValidationErrors(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	h := addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	commit, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("failed to load commit: %v", err)
	}
	nonRepoDir := t.TempDir()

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
			name: "empty repoRoot",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: "",
			wantSub:  "repository root is required for log",
		},
		{
			name: "whitespace repoRoot",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: "   \t ",
			wantSub:  "repository root is required for log",
		},
		{
			name: "working tree nil HeadCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    nil,
			},
			repoRoot: dir,
			wantSub:  "HEAD commit is required for working tree log",
		},
		{
			name: "commit diff nil FromCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    nil,
				ToCommit:      commit,
			},
			repoRoot: dir,
			wantSub:  "base commit is required for commit log",
		},
		{
			name: "commit diff nil ToCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    commit,
				ToCommit:      nil,
			},
			repoRoot: dir,
			wantSub:  "target commit is required for commit log",
		},
		{
			name: "invalid repoRoot",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadCommit:    commit,
			},
			repoRoot: nonRepoDir,
			wantSub:  "failed to open git repository",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(tc.resolved, tc.repoRoot, FileLogOptions{})
			if err == nil {
				_ = p.Close()
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError with code 1, got %T (%v)", err, err)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.wantSub)) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
		})
	}

	t.Run("non-positive MaxEntries defaults to DefaultMaxLogEntries", func(t *testing.T) {
		p, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadCommit: commit}, dir, FileLogOptions{MaxEntries: 0})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer func() { _ = p.Close() }()
		if p.opts.MaxEntries != DefaultMaxLogEntries {
			t.Errorf("MaxEntries = %d, want %d", p.opts.MaxEntries, DefaultMaxLogEntries)
		}
		if got := p.RangeLabel(); got != "" {
			t.Errorf("working-tree RangeLabel() = %q, want empty", got)
		}

		pNeg, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadCommit: commit}, dir, FileLogOptions{MaxEntries: -5})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer func() { _ = pNeg.Close() }()
		if pNeg.opts.MaxEntries != DefaultMaxLogEntries {
			t.Errorf("MaxEntries = %d, want %d", pNeg.opts.MaxEntries, DefaultMaxLogEntries)
		}
	})

	t.Run("RangeLabel returns empty for working-tree and zero provider, <from7>..<to7> for commit-diff", func(t *testing.T) {
		var zero FileLogProvider
		if got := zero.RangeLabel(); got != "" {
			t.Errorf("zero RangeLabel() = %q, want empty", got)
		}
		h2 := addCommit(t, repo, dir, "b.txt", []byte("world\n"), "second")
		commit2, err := repo.CommitObject(h2)
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewFileLogProvider(&ResolvedCommits{
			IsWorkingTree: false,
			FromCommit:    commit,
			ToCommit:      commit2,
		}, dir, FileLogOptions{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer func() { _ = p.Close() }()
		want := shortCommitHash(h.String()) + ".." + shortCommitHash(h2.String())
		if got := p.RangeLabel(); got != want {
			t.Errorf("RangeLabel() = %q, want %q", got, want)
		}
	})
}

func TestFileLogProvider_WorkingTreeVsCommitDiffMode(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)

	c1Hash := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("v1\n"), "first", "Alice", "alice@example.com", base)
	c2Hash := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("v1\nv2\n"), "second", "Bob", "bob@example.com", base.Add(time.Minute))
	c3Hash := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("v1\nv2\nv3\n"), "third", "Carol", "carol@example.com", base.Add(2*time.Minute))

	c1, err := repo.CommitObject(c1Hash)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := repo.CommitObject(c2Hash)
	if err != nil {
		t.Fatal(err)
	}
	c3, err := repo.CommitObject(c3Hash)
	if err != nil {
		t.Fatal(err)
	}

	// Add uncommitted modification in working tree; should not appear as a commit.
	mustWriteFile(t, filepath.Join(dir, "a.txt"), []byte("v1\nv2\nv3\ndirty\n"), 0o644)

	wtProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    c3,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(wt) failed: %v", err)
	}
	defer func() { _ = wtProvider.Close() }()

	wtLog, err := wtProvider.Load("a.txt", false, false)
	if err != nil {
		t.Fatalf("wtProvider.Load failed: %v", err)
	}
	assertHashes(t, wtLog.Entries, []plumbing.Hash{c3Hash, c2Hash, c1Hash}, "working-tree")
	if wtLog.HasStats {
		t.Errorf("expected HasStats=false")
	}
	for i, e := range wtLog.Entries {
		if e.StatsLoaded {
			t.Errorf("entry[%d].StatsLoaded = true, want false when includeStats=false", i)
		}
		if e.FilesChanged != 0 || e.Added != 0 || e.Deleted != 0 {
			t.Errorf("entry[%d] unexpected stats: %+v", i, e)
		}
	}

	// Commit-diff mode bound to c1..c2 restricts strictly to commits after c1 (excludes c1, includes c2).
	diffProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    c1,
		ToCommit:      c2,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(diff) failed: %v", err)
	}
	defer func() { _ = diffProvider.Close() }()

	wantLabel := shortCommitHash(c1Hash.String()) + ".." + shortCommitHash(c2Hash.String())
	if got := diffProvider.RangeLabel(); got != wantLabel {
		t.Errorf("RangeLabel() = %q, want %q", got, wantLabel)
	}
	if got := wtProvider.RangeLabel(); got != "" {
		t.Errorf("wt RangeLabel() = %q, want empty", got)
	}

	diffLog, err := diffProvider.Load("a.txt", false, false)
	if err != nil {
		t.Fatalf("diffProvider.Load failed: %v", err)
	}
	assertHashes(t, diffLog.Entries, []plumbing.Hash{c2Hash}, "commit-diff")
	if diffLog.Entries[0].AuthorName != "Bob" || diffLog.Entries[0].AuthorEmail != "bob@example.com" {
		t.Errorf("unexpected author metadata: %+v", diffLog.Entries[0])
	}
	if !diffLog.Entries[0].Date.Equal(base.Add(time.Minute)) {
		t.Errorf("unexpected date: got %v, want %v", diffLog.Entries[0].Date, base.Add(time.Minute))
	}
}

func TestFileLogProvider_PathScopingAndPrefixBoundary(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 7, 1, 9, 0, 0, 0, time.UTC)

	cRoot := addCommitWithAuthor(t, repo, dir, "root.txt", []byte("r1\n"), "add root.txt", "Alice", "a@example.com", base)
	cDirA := addCommitWithAuthor(t, repo, dir, "dir/a.go", []byte("package dir\n"), "add dir/a.go", "Alice", "a@example.com", base.Add(time.Minute))
	cDirSub := addCommitWithAuthor(t, repo, dir, "dir/sub/b.go", []byte("package sub\n"), "add dir/sub/b.go", "Bob", "b@example.com", base.Add(2*time.Minute))
	cDir2 := addCommitWithAuthor(t, repo, dir, "dir2/c.go", []byte("package dir2\n"), "add dir2/c.go", "Carol", "c@example.com", base.Add(3*time.Minute))
	cDirA2 := addCommitWithAuthor(t, repo, dir, "dir/a.go", []byte("package dir\n// updated\n"), "update dir/a.go", "Alice", "a@example.com", base.Add(4*time.Minute))

	head, err := repo.CommitObject(cDirA2)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    head,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Close() }()

	allCommits := []plumbing.Hash{cDirA2, cDir2, cDirSub, cDirA, cRoot}

	// Root variants should return all reachable commits and normalized Path "".
	for _, rootPath := range []string{"", ".", "   ", "/", "./", "/./", "./."} {
		t.Run(fmt.Sprintf("root_%q", rootPath), func(t *testing.T) {
			res, err := provider.Load(rootPath, true, false)
			if err != nil {
				t.Fatalf("Load(%q) failed: %v", rootPath, err)
			}
			if res.Path != "" || !res.IsDir {
				t.Errorf("got Path=%q IsDir=%v, want Path=\"\" IsDir=true", res.Path, res.IsDir)
			}
			assertHashes(t, res.Entries, allCommits, "root")
		})
	}

	// Directory scoping with and without trailing slash; must NOT match dir2/.
	for _, dirPath := range []string{"dir", "dir/", "/dir/", "./dir/"} {
		t.Run(fmt.Sprintf("dir_%q", dirPath), func(t *testing.T) {
			res, err := provider.Load(dirPath, true, false)
			if err != nil {
				t.Fatalf("Load(%q) failed: %v", dirPath, err)
			}
			if res.Path != "dir" || !res.IsDir {
				t.Errorf("got Path=%q IsDir=%v, want Path=\"dir\" IsDir=true", res.Path, res.IsDir)
			}
			assertHashes(t, res.Entries, []plumbing.Hash{cDirA2, cDirSub, cDirA}, "dir")
		})
	}

	// Single file scoping.
	t.Run("single_file", func(t *testing.T) {
		res, err := provider.Load("dir/a.go", false, false)
		if err != nil {
			t.Fatalf("Load(dir/a.go) failed: %v", err)
		}
		if res.Path != "dir/a.go" || res.IsDir {
			t.Errorf("got Path=%q IsDir=%v, want Path=\"dir/a.go\" IsDir=false", res.Path, res.IsDir)
		}
		assertHashes(t, res.Entries, []plumbing.Hash{cDirA2, cDirA}, "dir/a.go")
	})

	// Untracked / nonexistent path returns empty slice + informational message.
	mustWriteFile(t, filepath.Join(dir, "untracked.txt"), []byte("local only\n"), 0o644)
	for _, missingPath := range []string{"untracked.txt", "does/not/exist.go"} {
		t.Run(fmt.Sprintf("missing_%s", missingPath), func(t *testing.T) {
			res, err := provider.Load(missingPath, false, false)
			if err != nil {
				t.Fatalf("Load(%q) unexpected error: %v", missingPath, err)
			}
			if len(res.Entries) != 0 {
				t.Errorf("expected 0 entries, got %d", len(res.Entries))
			}
			if res.Message != "No commits found for this path" {
				t.Errorf("Message = %q, want %q", res.Message, "No commits found for this path")
			}
			if res.Truncated {
				t.Errorf("expected Truncated=false for empty result")
			}
		})
	}

	// Path traversal rejection.
	for _, badPath := range []string{"../outside", "a/../../b", "/../outside", ".."} {
		t.Run(fmt.Sprintf("traversal_%q", badPath), func(t *testing.T) {
			_, err := provider.Load(badPath, false, false)
			if err == nil {
				t.Fatalf("expected input error for path %q, got nil", badPath)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Errorf("expected ExitCodeError with code 2 for %q, got %T (%v)", badPath, err, err)
			}
		})
	}
}

func TestFileLogProvider_MaxEntriesTruncationBoundary(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 8, 1, 12, 0, 0, 0, time.UTC)

	var hashes []plumbing.Hash
	for i := 1; i <= 3; i++ {
		h := addCommitWithAuthor(
			t, repo, dir, "seq.txt",
			[]byte(fmt.Sprintf("line %d\n", i)),
			fmt.Sprintf("commit %d", i),
			"Dev", "dev@example.com",
			base.Add(time.Duration(i)*time.Minute),
		)
		hashes = append(hashes, h)
	}
	head, err := repo.CommitObject(hashes[len(hashes)-1])
	if err != nil {
		t.Fatal(err)
	}

	// Exact boundary: count == MaxEntries -> Truncated == false.
	exactProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    head,
	}, dir, FileLogOptions{MaxEntries: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exactProvider.Close() }()

	exactRes, err := exactProvider.Load("seq.txt", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if exactRes.Truncated {
		t.Errorf("expected Truncated=false when count == MaxEntries (3)")
	}
	assertHashes(t, exactRes.Entries, []plumbing.Hash{hashes[2], hashes[1], hashes[0]}, "exact")

	// Truncated: more commits exist than MaxEntries -> Truncated == true.
	truncProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    head,
	}, dir, FileLogOptions{MaxEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = truncProvider.Close() }()

	truncRes, err := truncProvider.Load("seq.txt", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !truncRes.Truncated {
		t.Errorf("expected Truncated=true when more commits exist than MaxEntries (2)")
	}
	assertHashes(t, truncRes.Entries, []plumbing.Hash{hashes[2], hashes[1]}, "truncated")
}

func TestFileLogProvider_RootAndMergeCommitStats(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 9, 1, 8, 0, 0, 0, time.UTC)

	// Root commit with 2 files.
	cRootHash := commitMultipleFiles(t, repo, dir, map[string][]byte{
		"pkg/base.go": []byte("package pkg\nconst Base = 1\n"),
		"README.md":   []byte("# Repo\nline 2\nline 3\n"),
	}, "initial root commit\n\nDetailed root body.", "Alice", "alice@example.com", base)

	// Branch commit (second parent of merge).
	sideBlob := storeBlob(t, repo, []byte("package pkg\nfunc Side() {}\n"))
	otherBlob := storeBlob(t, repo, []byte("extra line 1\nextra line 2\n"))
	basePkgBlob := storeBlob(t, repo, []byte("package pkg\nconst Base = 1\n"))
	readmeBlob := storeBlob(t, repo, []byte("# Repo\nline 2\nline 3\n"))

	sidePkgTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "base.go", Mode: filemode.Regular, Hash: basePkgBlob},
		{Name: "side.go", Mode: filemode.Regular, Hash: sideBlob},
	})
	sideRootTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "README.md", Mode: filemode.Regular, Hash: readmeBlob},
		{Name: "other.txt", Mode: filemode.Regular, Hash: otherBlob},
		{Name: "pkg", Mode: filemode.Dir, Hash: sidePkgTree},
	})
	cSideHash := createCommitObject(t, repo, sideRootTree, []plumbing.Hash{cRootHash}, "side branch feature", "Bob", "bob@example.com", base.Add(time.Minute))

	// Main commit (first parent of merge) modifies README.md and adds pkg/main.go.
	mainBlob := storeBlob(t, repo, []byte("package pkg\nfunc Main() {}\n"))
	readmeUpdated := storeBlob(t, repo, []byte("# Repo\nupdated line 2\nline 3\n"))
	mainPkgTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "base.go", Mode: filemode.Regular, Hash: basePkgBlob},
		{Name: "main.go", Mode: filemode.Regular, Hash: mainBlob},
	})
	mainRootTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "README.md", Mode: filemode.Regular, Hash: readmeUpdated},
		{Name: "pkg", Mode: filemode.Dir, Hash: mainPkgTree},
	})
	cMainHash := createCommitObject(t, repo, mainRootTree, []plumbing.Hash{cRootHash}, "main branch update", "Alice", "alice@example.com", base.Add(2*time.Minute))

	// Merge commit combining main and side trees with 2 parents [cMainHash, cSideHash].
	mergePkgTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "base.go", Mode: filemode.Regular, Hash: basePkgBlob},
		{Name: "main.go", Mode: filemode.Regular, Hash: mainBlob},
		{Name: "side.go", Mode: filemode.Regular, Hash: sideBlob},
	})
	mergeRootTree := storeTree(t, repo, []object.TreeEntry{
		{Name: "README.md", Mode: filemode.Regular, Hash: readmeUpdated},
		{Name: "other.txt", Mode: filemode.Regular, Hash: otherBlob},
		{Name: "pkg", Mode: filemode.Dir, Hash: mergePkgTree},
	})
	cMergeHash := createCommitObject(t, repo, mergeRootTree, []plumbing.Hash{cMainHash, cSideHash}, "merge side into main", "Carol", "carol@example.com", base.Add(3*time.Minute))

	cMerge, err := repo.CommitObject(cMergeHash)
	if err != nil {
		t.Fatal(err)
	}
	cRoot, err := repo.CommitObject(cRootHash)
	if err != nil {
		t.Fatal(err)
	}

	provider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    cMerge,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Close() }()

	// Query root with includeStats: true -> should include merge, main, side, and root commits.
	res, err := provider.Load("", true, true)
	if err != nil {
		t.Fatalf("Load root with stats failed: %v", err)
	}
	if !res.HasStats {
		t.Errorf("expected HasStats=true")
	}

	byHash := make(map[plumbing.Hash]model.LogEntry, len(res.Entries))
	for _, e := range res.Entries {
		byHash[plumbing.NewHash(e.Hash)] = e
	}
	for _, wantHash := range []plumbing.Hash{cMergeHash, cMainHash, cSideHash, cRootHash} {
		entry, ok := byHash[wantHash]
		if !ok {
			t.Fatalf("missing commit %s in log entries", wantHash)
		}
		commitObj, err := repo.CommitObject(wantHash)
		if err != nil {
			t.Fatal(err)
		}
		wantStats, err := commitObj.Stats()
		if err != nil {
			t.Fatalf("commit %s Stats() failed: %v", wantHash, err)
		}
		var wantAdded, wantDeleted int
		for _, fs := range wantStats {
			wantAdded += fs.Addition
			wantDeleted += fs.Deletion
		}
		if !entry.StatsLoaded {
			t.Errorf("commit %s: expected StatsLoaded=true", wantHash)
		}
		if entry.FilesChanged != len(wantStats) || entry.Added != wantAdded || entry.Deleted != wantDeleted {
			t.Errorf("commit %s: got stats (%d files, +%d/-%d), want (%d files, +%d/-%d)",
				wantHash, entry.FilesChanged, entry.Added, entry.Deleted, len(wantStats), wantAdded, wantDeleted)
		}
	}

	// Verify exact root commit values: 2 files, 5 lines added, 0 deleted.
	rootEntry := byHash[cRootHash]
	if rootEntry.FilesChanged != 2 || rootEntry.Added != 5 || rootEntry.Deleted != 0 {
		t.Errorf("root commit stats = (%d files, +%d/-%d), want (2 files, +5/-0)",
			rootEntry.FilesChanged, rootEntry.Added, rootEntry.Deleted)
	}
	if rootEntry.Subject != "initial root commit" {
		t.Errorf("root commit Subject = %q, want %q", rootEntry.Subject, "initial root commit")
	}
	if rootEntry.Message != cRoot.Message {
		t.Errorf("root commit Message = %q, want %q", rootEntry.Message, cRoot.Message)
	}

	// Verify merge commit is first (newest committer time) and includes both parent changes when querying pkg/.
	if res.Entries[0].Hash != cMergeHash.String() {
		t.Errorf("expected merge commit %s first, got %s", cMergeHash, res.Entries[0].Hash)
	}
	pkgRes, err := provider.Load("pkg/", true, true)
	if err != nil {
		t.Fatalf("Load(pkg/) with stats failed: %v", err)
	}
	pkgByHash := make(map[plumbing.Hash]bool, len(pkgRes.Entries))
	for _, e := range pkgRes.Entries {
		pkgByHash[plumbing.NewHash(e.Hash)] = true
	}
	if !pkgByHash[cMergeHash] {
		t.Errorf("expected merge commit %s to appear in pkg/ history", cMergeHash)
	}
	if !pkgByHash[cRootHash] || !pkgByHash[cMainHash] || !pkgByHash[cSideHash] {
		t.Errorf("expected all pkg/-touching commits in pkg/ history, got %v", pkgByHash)
	}
}

func TestFileLogProvider_MissingTargetHashError(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	_ = addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	missing := &object.Commit{Hash: plumbing.NewHash("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    missing,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider unexpectedly failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	_, err = p.Load("a.txt", false, false)
	if err == nil {
		t.Fatalf("expected runtime error for missing targetHash, got nil")
	}
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Errorf("expected ExitCodeError with code 1, got %T (%v)", err, err)
	}

	_, err = p.Load("", true, false)
	if err == nil || !strings.Contains(err.Error(), `"."`) {
		t.Errorf("expected runtime error referencing \".\" for root missing targetHash, got %v", err)
	}
}

func TestExtractCommitSubject(t *testing.T) {
	tests := []struct {
		name string
		msg  string
		want string
	}{
		{"empty", "", ""},
		{"whitespace only", "   \n\t\n", ""},
		{"single line", "feat: add log view", "feat: add log view"},
		{"LF multiline", "first line\n\nsecond line\n", "first line"},
		{"CRLF multiline", "first line\r\n\r\nsecond line\r\n", "first line"},
		{"CR multiline", "first line\rsecond line\r", "first line"},
		{"leading and trailing spaces", "  trimmed subject  \nbody line", "trimmed subject"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractCommitSubject(tc.msg); got != tc.want {
				t.Errorf("extractCommitSubject(%q) = %q, want %q", tc.msg, got, tc.want)
			}
		})
	}
}

func TestFileLogProvider_ConcurrentWithDiffAndBlameAndCloseIdempotency(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 10, 1, 10, 0, 0, 0, time.UTC)

	addCommitWithAuthor(t, repo, dir, "pkg/a.go", []byte("package pkg\nvar A = 1\n"), "add a", "Alice", "a@example.com", base)
	h2 := addCommitWithAuthor(t, repo, dir, "pkg/b.go", []byte("package pkg\nvar B = 2\n"), "add b", "Bob", "b@example.com", base.Add(time.Minute))
	// Modify pkg/a.go in working tree so diff/blame have real work to do.
	mustWriteFile(t, filepath.Join(dir, "pkg/a.go"), []byte("package pkg\nvar A = 42\nvar Extra = true\n"), 0o644)

	head, err := repo.CommitObject(h2)
	if err != nil {
		t.Fatal(err)
	}
	resolved := &ResolvedCommits{
		IsWorkingTree: true,
		HeadCommit:    head,
	}

	logProvider, err := NewFileLogProvider(resolved, dir, FileLogOptions{MaxEntries: 10})
	if err != nil {
		t.Fatal(err)
	}
	diffProvider, err := NewFileDiffProvider(resolved, dir, FileDiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	blameProvider, err := NewFileBlameProvider(resolved, dir, FileBlameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blameProvider.Close() }()

	const workers = 6
	const iterations = 5
	errCh := make(chan error, workers*iterations*3)
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				includeStats := i%2 == 0
				if _, err := logProvider.Load("pkg/", true, includeStats); err != nil {
					errCh <- fmt.Errorf("log Load(pkg/): %w", err)
				}
				if _, err := logProvider.Load("pkg/a.go", false, includeStats); err != nil {
					errCh <- fmt.Errorf("log Load(pkg/a.go): %w", err)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				if _, err := diffProvider.Load("pkg/a.go"); err != nil {
					errCh <- fmt.Errorf("diff Load(pkg/a.go): %w", err)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				if _, err := blameProvider.Load("pkg/a.go"); err != nil {
					errCh <- fmt.Errorf("blame Load(pkg/a.go): %w", err)
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent error: %v", err)
	}

	// Close() idempotency (including zero-value provider).
	if err := logProvider.Close(); err != nil {
		t.Errorf("first Close() failed: %v", err)
	}
	if err := logProvider.Close(); err != nil {
		t.Errorf("second Close() failed: %v", err)
	}
	var zero FileLogProvider
	if err := zero.Close(); err != nil {
		t.Errorf("zero-value Close() failed: %v", err)
	}
}

func setMasterHead(t *testing.T, repo *git.Repository, hash plumbing.Hash) {
	t.Helper()
	ref := plumbing.NewHashReference(plumbing.Master, hash)
	if err := repo.Storer.SetReference(ref); err != nil {
		t.Fatalf("failed to set master ref: %v", err)
	}
}

func createCommitWithTimes(
	t *testing.T,
	repo *git.Repository,
	treeHash plumbing.Hash,
	parents []plumbing.Hash,
	msg, authorName, authorEmail string,
	authorWhen, committerWhen time.Time,
) plumbing.Hash {
	t.Helper()
	c := &object.Commit{
		Author:       object.Signature{Name: authorName, Email: authorEmail, When: authorWhen},
		Committer:    object.Signature{Name: authorName, Email: authorEmail, When: committerWhen},
		Message:      msg,
		TreeHash:     treeHash,
		ParentHashes: parents,
	}
	obj := repo.Storer.NewEncodedObject()
	if err := c.Encode(obj); err != nil {
		t.Fatalf("failed to encode commit %q: %v", msg, err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("failed to store commit %q: %v", msg, err)
	}
	return hash
}

func TestFileLogProvider_RangeEmptyAndReversed(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 1, 10, 0, 0, 0, time.UTC)

	hA := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("v1\n"), "A", "Alice", "a@example.com", base)
	hB := addCommitWithAuthor(t, repo, dir, "a.txt", []byte("v2\n"), "B", "Bob", "b@example.com", base.Add(time.Minute))

	cA, err := repo.CommitObject(hA)
	if err != nil {
		t.Fatal(err)
	}
	cB, err := repo.CommitObject(hB)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		from *object.Commit
		to   *object.Commit
	}{
		{name: "same_commit_A..A", from: cA, to: cA},
		{name: "reversed_range_B..A", from: cB, to: cA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(&ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    tc.from,
				ToCommit:      tc.to,
			}, dir, FileLogOptions{})
			if err != nil {
				t.Fatalf("NewFileLogProvider failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			res, err := p.Load("", true, true)
			if err != nil {
				t.Fatalf("Load failed: %v", err)
			}
			if res.Entries == nil || len(res.Entries) != 0 {
				t.Errorf("expected non-nil empty slice, got %#v", res.Entries)
			}
			if res.Message != "No commits in this range for this path" {
				t.Errorf("Message = %q, want %q", res.Message, "No commits in this range for this path")
			}
			if res.Truncated {
				t.Errorf("expected Truncated=false")
			}
		})
	}
}

func TestFileLogProvider_RangeDivergentBranchesAndMergeBase(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 2, 10, 0, 0, 0, time.UTC)

	bRoot := storeBlob(t, repo, []byte("root\n"))
	bBase := storeBlob(t, repo, []byte("base\n"))
	bM1 := storeBlob(t, repo, []byte("m1\n"))
	bM2 := storeBlob(t, repo, []byte("m2\n"))
	bF1 := storeBlob(t, repo, []byte("f1\n"))
	bF2 := storeBlob(t, repo, []byte("f2\n"))

	tRoot := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bRoot}})
	tBase := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bBase}})
	tM1 := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bM1}})
	tM2 := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bM2}})
	tF1 := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bF1}})
	tF2 := storeTree(t, repo, []object.TreeEntry{{Name: "a.txt", Mode: filemode.Regular, Hash: bF2}})

	hRoot := createCommitObject(t, repo, tRoot, nil, "root", "Dev", "d@example.com", base)
	hBase := createCommitObject(t, repo, tBase, []plumbing.Hash{hRoot}, "base", "Dev", "d@example.com", base.Add(time.Minute))
	hM1 := createCommitObject(t, repo, tM1, []plumbing.Hash{hBase}, "m1", "Dev", "d@example.com", base.Add(2*time.Minute))
	hM2 := createCommitObject(t, repo, tM2, []plumbing.Hash{hM1}, "m2", "Dev", "d@example.com", base.Add(3*time.Minute))
	hF1 := createCommitObject(t, repo, tF1, []plumbing.Hash{hBase}, "f1", "Dev", "d@example.com", base.Add(4*time.Minute))
	hF2 := createCommitObject(t, repo, tF2, []plumbing.Hash{hF1}, "f2", "Dev", "d@example.com", base.Add(5*time.Minute))
	setMasterHead(t, repo, hF2)

	cM2, err := repo.CommitObject(hM2)
	if err != nil {
		t.Fatal(err)
	}
	cF2, err := repo.CommitObject(hF2)
	if err != nil {
		t.Fatal(err)
	}
	mergeBases, err := cM2.MergeBase(cF2)
	if err != nil || len(mergeBases) == 0 {
		t.Fatalf("MergeBase failed: %v (%v)", err, mergeBases)
	}
	if mergeBases[0].Hash != hBase {
		t.Fatalf("unexpected merge base %s, want %s", mergeBases[0].Hash, hBase)
	}

	for _, tc := range []struct {
		name string
		from *object.Commit
	}{
		{name: "two_dot_main..feature", from: cM2},
		{name: "three_dot_mergebase..feature", from: mergeBases[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(&ResolvedCommits{
				IsWorkingTree: false,
				FromCommit:    tc.from,
				ToCommit:      cF2,
			}, dir, FileLogOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()

			res, err := p.Load("a.txt", false, false)
			if err != nil {
				t.Fatal(err)
			}
			assertHashes(t, res.Entries, []plumbing.Hash{hF2, hF1}, tc.name)
		})
	}
}

func TestFileLogProvider_RangeCrisscrossMergeDAG(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 3, 10, 0, 0, 0, time.UTC)

	b0 := storeBlob(t, repo, []byte("0\n"))
	bA := storeBlob(t, repo, []byte("A\n"))
	bB := storeBlob(t, repo, []byte("B\n"))
	bC := storeBlob(t, repo, []byte("C\n"))
	t0 := storeTree(t, repo, []object.TreeEntry{{Name: "f.txt", Mode: filemode.Regular, Hash: b0}})
	tA := storeTree(t, repo, []object.TreeEntry{{Name: "f.txt", Mode: filemode.Regular, Hash: bA}})
	tB := storeTree(t, repo, []object.TreeEntry{{Name: "f.txt", Mode: filemode.Regular, Hash: bB}})
	tC := storeTree(t, repo, []object.TreeEntry{{Name: "f.txt", Mode: filemode.Regular, Hash: bC}})

	// Crisscross DAG:
	//   root -> A, root -> B
	//   M1(parents: A, B) -> F (FromCommit; reaches M1, A, B, root)
	//   B -> C -> M2(parents: C, A) (ToCommit; reaches A and B via alternate paths)
	hRoot := createCommitObject(t, repo, t0, nil, "root", "Dev", "d@example.com", base)
	hA := createCommitObject(t, repo, tA, []plumbing.Hash{hRoot}, "A", "Dev", "d@example.com", base.Add(time.Minute))
	hB := createCommitObject(t, repo, tB, []plumbing.Hash{hRoot}, "B", "Dev", "d@example.com", base.Add(2*time.Minute))
	hM1 := createCommitObject(t, repo, tA, []plumbing.Hash{hA, hB}, "M1", "Dev", "d@example.com", base.Add(3*time.Minute))
	hF := createCommitObject(t, repo, tA, []plumbing.Hash{hM1}, "F", "Dev", "d@example.com", base.Add(4*time.Minute))
	hC := createCommitObject(t, repo, tC, []plumbing.Hash{hB}, "C", "Dev", "d@example.com", base.Add(5*time.Minute))
	hM2 := createCommitObject(t, repo, tC, []plumbing.Hash{hC, hA}, "M2", "Dev", "d@example.com", base.Add(6*time.Minute))
	setMasterHead(t, repo, hM2)

	cF, err := repo.CommitObject(hF)
	if err != nil {
		t.Fatal(err)
	}
	cM2, err := repo.CommitObject(hM2)
	if err != nil {
		t.Fatal(err)
	}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    cF,
		ToCommit:      cM2,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Load("", true, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, res.Entries, []plumbing.Hash{hM2, hC}, "crisscross")
}

func TestFileLogProvider_RangeOrderingByCommitterTimeAndHashTieBreak(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 4, 10, 0, 0, 0, time.UTC)

	blob := storeBlob(t, repo, []byte("x\n"))
	tree := storeTree(t, repo, []object.TreeEntry{{Name: "x.txt", Mode: filemode.Regular, Hash: blob}})

	hFrom := createCommitWithTimes(t, repo, tree, nil, "from", "Dev", "d@example.com", base, base)

	// Inverted Author.When vs Committer.When.
	hOldCommitterNewAuthor := createCommitWithTimes(t, repo, tree, []plumbing.Hash{hFrom}, "old committer", "Dev", "d@example.com",
		base.Add(10*time.Hour), base.Add(1*time.Minute))
	hNewCommitterOldAuthor := createCommitWithTimes(t, repo, tree, []plumbing.Hash{hOldCommitterNewAuthor}, "new committer", "Dev", "d@example.com",
		base.Add(-10*time.Hour), base.Add(2*time.Minute))

	// Two commits with identical Committer.When to verify deterministic descending hash tie-break.
	tieTime := base.Add(5 * time.Minute)
	hTie1 := createCommitWithTimes(t, repo, tree, []plumbing.Hash{hNewCommitterOldAuthor}, "tie-1", "Dev", "d@example.com", base, tieTime)
	hTie2 := createCommitWithTimes(t, repo, tree, []plumbing.Hash{hNewCommitterOldAuthor}, "tie-2", "Dev", "d@example.com", base, tieTime)
	hTop := createCommitWithTimes(t, repo, tree, []plumbing.Hash{hTie1, hTie2}, "top", "Dev", "d@example.com", base, base.Add(6*time.Minute))
	setMasterHead(t, repo, hTop)

	wantTieFirst, wantTieSecond := hTie1, hTie2
	if hTie2.String() > hTie1.String() {
		wantTieFirst, wantTieSecond = hTie2, hTie1
	}

	cFrom, err := repo.CommitObject(hFrom)
	if err != nil {
		t.Fatal(err)
	}
	cTop, err := repo.CommitObject(hTop)
	if err != nil {
		t.Fatal(err)
	}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    cFrom,
		ToCommit:      cTop,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Load("", true, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, res.Entries, []plumbing.Hash{
		hTop,
		wantTieFirst,
		wantTieSecond,
		hNewCommitterOldAuthor,
		hOldCommitterNewAuthor,
	}, "committer-time-order")
}

func TestFileLogProvider_RangePathFilteringRenameDeleteAndMerge(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 5, 10, 0, 0, 0, time.UTC)

	bPre := storeBlob(t, repo, []byte("pre\n"))
	bUntouched := storeBlob(t, repo, []byte("untouched\n"))
	bRename := storeBlob(t, repo, []byte("renamed content\n"))
	bDel := storeBlob(t, repo, []byte("delete me\n"))
	bMainOther := storeBlob(t, repo, []byte("main other\n"))
	bSideTarget := storeBlob(t, repo, []byte("side target\n"))
	bSideOther := storeBlob(t, repo, []byte("side other\n"))

	// Base commit contains pre.go, untouched/u.go, oldname.go, to_delete.go.
	tUntouchedDir := storeTree(t, repo, []object.TreeEntry{{Name: "u.go", Mode: filemode.Regular, Hash: bUntouched}})
	tBase := storeTree(t, repo, []object.TreeEntry{
		{Name: "oldname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "to_delete.go", Mode: filemode.Regular, Hash: bDel},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hBase := createCommitObject(t, repo, tBase, nil, "base", "Dev", "d@example.com", base)

	// Rename oldname.go -> newname.go.
	tRename := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "to_delete.go", Mode: filemode.Regular, Hash: bDel},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hRename := createCommitObject(t, repo, tRename, []plumbing.Hash{hBase}, "rename", "Dev", "d@example.com", base.Add(time.Minute))

	// Delete to_delete.go.
	tDelete := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hDelete := createCommitObject(t, repo, tDelete, []plumbing.Hash{hRename}, "delete", "Dev", "d@example.com", base.Add(2*time.Minute))

	// Side branch adding target/side.go.
	tTargetDir := storeTree(t, repo, []object.TreeEntry{{Name: "side.go", Mode: filemode.Regular, Hash: bSideTarget}})
	tSideTarget := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "target", Mode: filemode.Dir, Hash: tTargetDir},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hSideTarget := createCommitObject(t, repo, tSideTarget, []plumbing.Hash{hDelete}, "side target", "Dev", "d@example.com", base.Add(3*time.Minute))

	// Main branch adding other/main.go.
	tOtherMain := storeTree(t, repo, []object.TreeEntry{{Name: "main.go", Mode: filemode.Regular, Hash: bMainOther}})
	tMainOther := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "other", Mode: filemode.Dir, Hash: tOtherMain},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hMainOther := createCommitObject(t, repo, tMainOther, []plumbing.Hash{hDelete}, "main other", "Dev", "d@example.com", base.Add(4*time.Minute))

	// Merge bringing target/side.go into main (first-parent diff touches target/).
	tMergeTarget := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "other", Mode: filemode.Dir, Hash: tOtherMain},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "target", Mode: filemode.Dir, Hash: tTargetDir},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hMergeTarget := createCommitObject(t, repo, tMergeTarget, []plumbing.Hash{hMainOther, hSideTarget}, "merge target", "Dev", "d@example.com", base.Add(5*time.Minute))

	// Side branch adding only other/side2.go and merging it (first-parent diff does NOT touch target/).
	tOtherSide2 := storeTree(t, repo, []object.TreeEntry{
		{Name: "main.go", Mode: filemode.Regular, Hash: bMainOther},
		{Name: "side2.go", Mode: filemode.Regular, Hash: bSideOther},
	})
	tSideOther := storeTree(t, repo, []object.TreeEntry{
		{Name: "newname.go", Mode: filemode.Regular, Hash: bRename},
		{Name: "other", Mode: filemode.Dir, Hash: tOtherSide2},
		{Name: "pre.go", Mode: filemode.Regular, Hash: bPre},
		{Name: "target", Mode: filemode.Dir, Hash: tTargetDir},
		{Name: "untouched", Mode: filemode.Dir, Hash: tUntouchedDir},
	})
	hSideOther := createCommitObject(t, repo, tSideOther, []plumbing.Hash{hMergeTarget}, "side other", "Dev", "d@example.com", base.Add(6*time.Minute))
	hMergeUntouched := createCommitObject(t, repo, tSideOther, []plumbing.Hash{hMergeTarget, hSideOther}, "merge untouched", "Dev", "d@example.com", base.Add(7*time.Minute))
	setMasterHead(t, repo, hMergeUntouched)

	cBase, err := repo.CommitObject(hBase)
	if err != nil {
		t.Fatal(err)
	}
	cTop, err := repo.CommitObject(hMergeUntouched)
	if err != nil {
		t.Fatal(err)
	}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    cBase,
		ToCommit:      cTop,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	// Files/dirs untouched in range return range empty message even though they exist at base.
	for _, tc := range []struct {
		path  string
		isDir bool
	}{
		{"pre.go", false},
		{"untouched/", true},
	} {
		res, err := p.Load(tc.path, tc.isDir, false)
		if err != nil {
			t.Fatalf("Load(%q) failed: %v", tc.path, err)
		}
		if len(res.Entries) != 0 || res.Message != "No commits in this range for this path" {
			t.Errorf("Load(%q): got %d entries msg=%q, want 0 and range-empty message", tc.path, len(res.Entries), res.Message)
		}
	}

	// Rename matches both old path (From.Name) and new path (To.Name).
	oldRes, err := p.Load("oldname.go", false, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, oldRes.Entries, []plumbing.Hash{hRename}, "oldname.go")

	newRes, err := p.Load("newname.go", false, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, newRes.Entries, []plumbing.Hash{hRename}, "newname.go")

	// Deleted file matches delete commit (From.Name).
	delRes, err := p.Load("to_delete.go", false, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, delRes.Entries, []plumbing.Hash{hDelete}, "to_delete.go")

	// Directory scoping includes merge touching target/ and side commit, excludes merge not touching target/.
	targetRes, err := p.Load("target/", true, true)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, targetRes.Entries, []plumbing.Hash{hMergeTarget, hSideTarget}, "target/")
}

func TestFileLogProvider_RangeMaxEntriesTruncationAndCachedReuse(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	base := time.Date(2025, 11, 6, 10, 0, 0, 0, time.UTC)

	hBase := addCommitWithAuthor(t, repo, dir, "seq.txt", []byte("0\n"), "base", "Dev", "d@example.com", base)
	var inRange []plumbing.Hash
	for i := 1; i <= 4; i++ {
		h := addCommitWithAuthor(t, repo, dir, "seq.txt", []byte(fmt.Sprintf("%d\n", i)), fmt.Sprintf("c%d", i), "Dev", "d@example.com", base.Add(time.Duration(i)*time.Minute))
		inRange = append(inRange, h)
	}
	cBase, err := repo.CommitObject(hBase)
	if err != nil {
		t.Fatal(err)
	}
	cTop, err := repo.CommitObject(inRange[len(inRange)-1])
	if err != nil {
		t.Fatal(err)
	}
	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    cBase,
		ToCommit:      cTop,
	}

	// Exact boundary: 4 commits in range with MaxEntries=4 -> Truncated == false.
	exactP, err := NewFileLogProvider(resolved, dir, FileLogOptions{MaxEntries: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exactP.Close() }()

	exactRes, err := exactP.Load("seq.txt", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if exactRes.Truncated {
		t.Errorf("expected Truncated=false at exact boundary (4)")
	}
	assertHashes(t, exactRes.Entries, []plumbing.Hash{inRange[3], inRange[2], inRange[1], inRange[0]}, "range-exact")
	if !exactP.excludedLoaded {
		t.Errorf("expected excludedLoaded=true after first range Load")
	}

	// Truncated: MaxEntries=2 -> Truncated == true, plus concurrent reuse of cached excludedHashes.
	truncP, err := NewFileLogProvider(resolved, dir, FileLogOptions{MaxEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = truncP.Close() }()

	truncRes, err := truncP.Load("seq.txt", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !truncRes.Truncated {
		t.Errorf("expected Truncated=true when 4 commits exist in range and MaxEntries=2")
	}
	assertHashes(t, truncRes.Entries, []plumbing.Hash{inRange[3], inRange[2]}, "range-truncated")

	errCh := make(chan error, 16)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 4; i++ {
				if _, err := truncP.Load("", true, (id+i)%2 == 0); err != nil {
					errCh <- err
				}
				if _, err := truncP.Load("seq.txt", false, false); err != nil {
					errCh <- err
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent range Load error: %v", err)
	}
}

func TestFileLogProvider_RangeMissingFromCommitError(t *testing.T) {
	dir, repo := initTempRepoForFileDiff(t)
	hTop := addCommit(t, repo, dir, "a.txt", []byte("hello\n"), "init")
	cTop, err := repo.CommitObject(hTop)
	if err != nil {
		t.Fatal(err)
	}
	missingFrom := &object.Commit{Hash: plumbing.NewHash("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef")}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromCommit:    missingFrom,
		ToCommit:      cTop,
	}, dir, FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider unexpectedly failed: %v", err)
	}
	defer func() { _ = p.Close() }()

	for attempt := 1; attempt <= 2; attempt++ {
		_, err = p.Load("a.txt", false, false)
		if err == nil {
			t.Fatalf("attempt %d: expected runtime error for missing FromCommit, got nil", attempt)
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Errorf("attempt %d: expected ExitCodeError code 1, got %T (%v)", attempt, err, err)
		}
		if p.excludedLoaded {
			t.Errorf("attempt %d: expected excludedLoaded to remain false after error", attempt)
		}
	}
}
