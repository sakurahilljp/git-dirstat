package gitutil

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func createCommitObject(
	t *testing.T,
	dir string,
	treeHash string,
	parents []string,
	msg, authorName, authorEmail string,
	when time.Time,
) string {
	t.Helper()
	return writeTestCommit(t, dir, treeHash, authorName, authorEmail, when, msg, parents...)
}

func storeTree(t *testing.T, dir string, entries []testTreeEntry) string {
	t.Helper()
	return writeTestTree(t, dir, entries...)
}

func storeBlob(t *testing.T, dir string, content []byte) string {
	t.Helper()
	return writeTestBlob(t, dir, content)
}

func commitMultipleFiles(
	t *testing.T,
	_ string,
	dir string,
	files map[string][]byte,
	msg, authorName, authorEmail string,
	when time.Time,
) string {
	t.Helper()
	for relPath, content := range files {
		stageTestFile(t, dir, relPath, content)
	}
	treeHash := runTestGit(t, dir, "write-tree")
	var parents []string
	if head := tryRevParseHEAD(dir); head != "" {
		parents = append(parents, head)
	}
	h := writeTestCommit(t, dir, treeHash, authorName, authorEmail, when, msg, parents...)
	setTestRef(t, dir, "HEAD", h)
	return h
}

func assertHashes(t *testing.T, entries []model.LogEntry, want []string, label string) {
	t.Helper()
	if len(entries) != len(want) {
		got := make([]string, len(entries))
		for i, e := range entries {
			got[i] = e.ShortHash
		}
		wantShort := make([]string, len(want))
		for i, h := range want {
			wantShort[i] = shortCommitHash(h)
		}
		t.Fatalf("%s: got %d commits %v, want %d %v", label, len(entries), got, len(want), wantShort)
	}
	for i, h := range want {
		if entries[i].Hash != h {
			t.Errorf("%s[%d]: Hash = %q, want %q", label, i, entries[i].Hash, h)
		}
		if entries[i].ShortHash != shortCommitHash(h) {
			t.Errorf("%s[%d]: ShortHash = %q, want %q", label, i, entries[i].ShortHash, shortCommitHash(h))
		}
	}
}

func TestNewFileLogProvider_ValidationErrors(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	nonRepoDir := t.TempDir()

	repoCtx := testRepoContext(dir)
	nonRepoCtx := &RepositoryContext{RepoRoot: nonRepoDir, GitDir: nonRepoDir, HasWorkTree: true}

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
			wantSub: "repository context with git directory is required for log",
		},
		{
			name: "whitespace gitDir",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      h,
			},
			repoCtx: &RepositoryContext{RepoRoot: dir, GitDir: "   \t ", HasWorkTree: true},
			wantSub: "repository context with git directory is required for log",
		},
		{
			name: "working tree nil HeadCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: true,
				HeadHash:      "",
			},
			repoCtx: repoCtx,
			wantSub: "HEAD commit is required for working tree log",
		},
		{
			name: "commit diff nil FromCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      "",
				ToHash:        h,
			},
			repoCtx: repoCtx,
			wantSub: "base commit is required for commit log",
		},
		{
			name: "commit diff nil ToCommit",
			resolved: &ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      h,
				ToHash:        "",
			},
			repoCtx: repoCtx,
			wantSub: "target commit is required for commit log",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(tc.resolved, tc.repoCtx, FileLogOptions{})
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

	t.Run("non-repository fails on Load", func(t *testing.T) {
		p, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: h}, nonRepoCtx, FileLogOptions{})
		if err != nil {
			t.Fatalf("constructor should perform only in-memory validation: %v", err)
		}
		defer func() { _ = p.Close() }()
		if _, err := p.Load("a.txt", false, false); err == nil {
			t.Fatalf("expected Load on non-repository to fail")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError(1), got %T (%v)", err, err)
			}
		}
	})

	t.Run("non-positive MaxEntries defaults to DefaultMaxLogEntries", func(t *testing.T) {
		p, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: h}, testRepoContext(dir), FileLogOptions{MaxEntries: 0})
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

		pNeg, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: h}, testRepoContext(dir), FileLogOptions{MaxEntries: -5})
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
		h2 := commitTestFile(t, dir, "b.txt", []byte("world\n"), "second")
		commit2 := h2
		_ = commit2
		p, err := NewFileLogProvider(&ResolvedCommits{
			IsWorkingTree: false,
			FromHash:      h,
			ToHash:        h2,
		}, testRepoContext(dir), FileLogOptions{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		defer func() { _ = p.Close() }()
		want := shortCommitHash(h) + ".." + shortCommitHash(h2)
		if got := p.RangeLabel(); got != want {
			t.Errorf("RangeLabel() = %q, want %q", got, want)
		}
	})
}

func TestFileLogProvider_WorkingTreeVsCommitDiffMode(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)

	c1Hash := addCommitWithAuthor(t, dir, "a.txt", []byte("v1\n"), "first", "Alice", "alice@example.com", base)
	c2Hash := addCommitWithAuthor(t, dir, "a.txt", []byte("v1\nv2\n"), "second", "Bob", "bob@example.com", base.Add(time.Minute))
	c3Hash := addCommitWithAuthor(t, dir, "a.txt", []byte("v1\nv2\nv3\n"), "third", "Carol", "carol@example.com", base.Add(2*time.Minute))

	c1 := c1Hash
	_ = c1
	c2 := c2Hash
	_ = c2
	c3 := c3Hash
	_ = c3

	// Add uncommitted modification in working tree; should not appear as a commit.
	mustWriteFile(t, filepath.Join(dir, "a.txt"), []byte("v1\nv2\nv3\ndirty\n"), 0o644)

	wtProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      c3Hash,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(wt) failed: %v", err)
	}
	defer func() { _ = wtProvider.Close() }()

	wtLog, err := wtProvider.Load("a.txt", false, false)
	if err != nil {
		t.Fatalf("wtProvider.Load failed: %v", err)
	}
	assertHashes(t, wtLog.Entries, []string{c3Hash, c2Hash, c1Hash}, "working-tree")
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
		FromHash:      c1,
		ToHash:        c2,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatalf("NewFileLogProvider(diff) failed: %v", err)
	}
	defer func() { _ = diffProvider.Close() }()

	wantLabel := shortCommitHash(c1Hash) + ".." + shortCommitHash(c2Hash)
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
	assertHashes(t, diffLog.Entries, []string{c2Hash}, "commit-diff")
	if diffLog.Entries[0].AuthorName != "Bob" || diffLog.Entries[0].AuthorEmail != "bob@example.com" {
		t.Errorf("unexpected author metadata: %+v", diffLog.Entries[0])
	}
	if !diffLog.Entries[0].Date.Equal(base.Add(time.Minute)) {
		t.Errorf("unexpected date: got %v, want %v", diffLog.Entries[0].Date, base.Add(time.Minute))
	}
}

func TestFileLogProvider_PathScopingAndPrefixBoundary(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 7, 1, 9, 0, 0, 0, time.UTC)

	cRoot := addCommitWithAuthor(t, dir, "root.txt", []byte("r1\n"), "add root.txt", "Alice", "a@example.com", base)
	cDirA := addCommitWithAuthor(t, dir, "dir/a.go", []byte("package dir\n"), "add dir/a.go", "Alice", "a@example.com", base.Add(time.Minute))
	cDirSub := addCommitWithAuthor(t, dir, "dir/sub/b.go", []byte("package sub\n"), "add dir/sub/b.go", "Bob", "b@example.com", base.Add(2*time.Minute))
	cDir2 := addCommitWithAuthor(t, dir, "dir2/c.go", []byte("package dir2\n"), "add dir2/c.go", "Carol", "c@example.com", base.Add(3*time.Minute))
	cDirA2 := addCommitWithAuthor(t, dir, "dir/a.go", []byte("package dir\n// updated\n"), "update dir/a.go", "Alice", "a@example.com", base.Add(4*time.Minute))

	head := cDirA2
	_ = head
	provider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      head,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Close() }()

	allCommits := []string{cDirA2, cDir2, cDirSub, cDirA, cRoot}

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
			assertHashes(t, res.Entries, []string{cDirA2, cDirSub, cDirA}, "dir")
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
		assertHashes(t, res.Entries, []string{cDirA2, cDirA}, "dir/a.go")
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 8, 1, 12, 0, 0, 0, time.UTC)

	var hashes []string
	for i := 1; i <= 3; i++ {
		h := addCommitWithAuthor(
			t, dir, "seq.txt",
			[]byte(fmt.Sprintf("line %d\n", i)),
			fmt.Sprintf("commit %d", i),
			"Dev", "dev@example.com",
			base.Add(time.Duration(i)*time.Minute),
		)
		hashes = append(hashes, h)
	}
	head := hashes[len(hashes)-1]
	_ = head

	// Exact boundary: count == MaxEntries -> Truncated == false.
	exactProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      head,
	}, testRepoContext(dir), FileLogOptions{MaxEntries: 3})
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
	assertHashes(t, exactRes.Entries, []string{hashes[2], hashes[1], hashes[0]}, "exact")

	// Truncated: more commits exist than MaxEntries -> Truncated == true.
	truncProvider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      head,
	}, testRepoContext(dir), FileLogOptions{MaxEntries: 2})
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
	assertHashes(t, truncRes.Entries, []string{hashes[2], hashes[1]}, "truncated")
}

func TestFileLogProvider_RootAndMergeCommitStats(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 9, 1, 8, 0, 0, 0, time.UTC)

	// Root commit with 2 files.
	cRootHash := commitMultipleFiles(t, "", dir, map[string][]byte{
		"pkg/base.go": []byte("package pkg\nconst Base = 1\n"),
		"README.md":   []byte("# Repo\nline 2\nline 3\n"),
	}, "initial root commit\n\nDetailed root body.", "Alice", "alice@example.com", base)

	// Branch commit (second parent of merge).
	sideBlob := storeBlob(t, dir, []byte("package pkg\nfunc Side() {}\n"))
	otherBlob := storeBlob(t, dir, []byte("extra line 1\nextra line 2\n"))
	basePkgBlob := storeBlob(t, dir, []byte("package pkg\nconst Base = 1\n"))
	readmeBlob := storeBlob(t, dir, []byte("# Repo\nline 2\nline 3\n"))

	sidePkgTree := storeTree(t, dir, []testTreeEntry{
		{Name: "base.go", Mode: "100644", Type: "blob", Hash: basePkgBlob},
		{Name: "side.go", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	sideRootTree := storeTree(t, dir, []testTreeEntry{
		{Name: "README.md", Mode: "100644", Type: "blob", Hash: readmeBlob},
		{Name: "other.txt", Mode: "100644", Type: "blob", Hash: otherBlob},
		{Name: "pkg", Mode: "040000", Type: "tree", Hash: sidePkgTree},
	})
	cSideHash := createCommitObject(t, dir, sideRootTree, []string{cRootHash}, "side branch feature", "Bob", "bob@example.com", base.Add(time.Minute))

	// Main commit (first parent of merge) modifies README.md and adds pkg/main.go.
	mainBlob := storeBlob(t, dir, []byte("package pkg\nfunc Main() {}\n"))
	readmeUpdated := storeBlob(t, dir, []byte("# Repo\nupdated line 2\nline 3\n"))
	mainPkgTree := storeTree(t, dir, []testTreeEntry{
		{Name: "base.go", Mode: "100644", Type: "blob", Hash: basePkgBlob},
		{Name: "main.go", Mode: "100644", Type: "blob", Hash: mainBlob},
	})
	mainRootTree := storeTree(t, dir, []testTreeEntry{
		{Name: "README.md", Mode: "100644", Type: "blob", Hash: readmeUpdated},
		{Name: "pkg", Mode: "040000", Type: "tree", Hash: mainPkgTree},
	})
	cMainHash := createCommitObject(t, dir, mainRootTree, []string{cRootHash}, "main branch update", "Alice", "alice@example.com", base.Add(2*time.Minute))

	// Merge commit combining main and side trees with 2 parents [cMainHash, cSideHash].
	mergePkgTree := storeTree(t, dir, []testTreeEntry{
		{Name: "base.go", Mode: "100644", Type: "blob", Hash: basePkgBlob},
		{Name: "main.go", Mode: "100644", Type: "blob", Hash: mainBlob},
		{Name: "side.go", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	mergeRootTree := storeTree(t, dir, []testTreeEntry{
		{Name: "README.md", Mode: "100644", Type: "blob", Hash: readmeUpdated},
		{Name: "other.txt", Mode: "100644", Type: "blob", Hash: otherBlob},
		{Name: "pkg", Mode: "040000", Type: "tree", Hash: mergePkgTree},
	})
	cMergeHash := createCommitObject(t, dir, mergeRootTree, []string{cMainHash, cSideHash}, "merge side into main", "Carol", "carol@example.com", base.Add(3*time.Minute))

	cMerge := cMergeHash
	_ = cMerge
	cRoot := cRootHash
	_ = cRoot

	provider, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      cMergeHash,
	}, testRepoContext(dir), FileLogOptions{})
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

	byHash := make(map[string]model.LogEntry, len(res.Entries))
	for _, e := range res.Entries {
		byHash[(e.Hash)] = e
	}
	wantByHash := map[string]struct {
		files, added, deleted int
		isMerge               bool
	}{
		cRootHash:  {files: 2, added: 5, deleted: 0, isMerge: false},
		cSideHash:  {files: 2, added: 4, deleted: 0, isMerge: false},
		cMainHash:  {files: 2, added: 3, deleted: 1, isMerge: false},
		cMergeHash: {files: 2, added: 4, deleted: 0, isMerge: true},
	}
	for _, wantHash := range []string{cMergeHash, cMainHash, cSideHash, cRootHash} {
		entry, ok := byHash[wantHash]
		if !ok {
			t.Fatalf("missing commit %s in log entries", wantHash)
		}
		want := wantByHash[wantHash]
		if entry.IsMerge != want.isMerge {
			t.Errorf("commit %s: IsMerge = %v, want %v", wantHash, entry.IsMerge, want.isMerge)
		}
		if !entry.StatsLoaded {
			t.Errorf("commit %s: expected StatsLoaded=true", wantHash)
		}
		if entry.FilesChanged != want.files || entry.Added != want.added || entry.Deleted != want.deleted {
			t.Errorf("commit %s: got stats (%d files, +%d/-%d), want (%d files, +%d/-%d)",
				wantHash, entry.FilesChanged, entry.Added, entry.Deleted, want.files, want.added, want.deleted)
		}
	}

	// Verify IsMerge is still populated when includeStats is false while StatsLoaded stays false.
	noStatsRes, err := provider.Load("", true, false)
	if err != nil {
		t.Fatalf("Load root without stats failed: %v", err)
	}
	if noStatsRes.HasStats {
		t.Errorf("expected HasStats=false when includeStats=false")
	}
	noStatsByHash := make(map[string]model.LogEntry, len(noStatsRes.Entries))
	for _, e := range noStatsRes.Entries {
		noStatsByHash[e.Hash] = e
	}
	for _, wantHash := range []string{cMergeHash, cMainHash, cSideHash, cRootHash} {
		entry, ok := noStatsByHash[wantHash]
		if !ok {
			t.Fatalf("missing commit %s in no-stats log entries", wantHash)
		}
		want := wantByHash[wantHash]
		if entry.IsMerge != want.isMerge {
			t.Errorf("no-stats commit %s: IsMerge = %v, want %v", wantHash, entry.IsMerge, want.isMerge)
		}
		if entry.StatsLoaded {
			t.Errorf("no-stats commit %s: expected StatsLoaded=false", wantHash)
		}
		if entry.FilesChanged != 0 || entry.Added != 0 || entry.Deleted != 0 {
			t.Errorf("no-stats commit %s: expected zero stats, got (%d files, +%d/-%d)",
				wantHash, entry.FilesChanged, entry.Added, entry.Deleted)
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
	wantRootMsg := "initial root commit\n\nDetailed root body.\n"
	if rootEntry.Message != wantRootMsg {
		t.Errorf("root commit Message = %q, want %q", rootEntry.Message, wantRootMsg)
	}

	// Verify merge commit is first (newest committer time) and includes both parent changes when querying pkg/.
	if res.Entries[0].Hash != cMergeHash {
		t.Errorf("expected merge commit %s first, got %s", cMergeHash, res.Entries[0].Hash)
	}
	pkgRes, err := provider.Load("pkg/", true, true)
	if err != nil {
		t.Fatalf("Load(pkg/) with stats failed: %v", err)
	}
	pkgByHash := make(map[string]bool, len(pkgRes.Entries))
	for _, e := range pkgRes.Entries {
		pkgByHash[(e.Hash)] = true
	}
	if !pkgByHash[cMergeHash] {
		t.Errorf("expected merge commit %s to appear in pkg/ history", cMergeHash)
	}
	if !pkgByHash[cRootHash] || !pkgByHash[cMainHash] || !pkgByHash[cSideHash] {
		t.Errorf("expected all pkg/-touching commits in pkg/ history, got %v", pkgByHash)
	}
}

func TestFileLogProvider_MissingTargetHashError(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	_ = commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	missing := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      missing,
	}, testRepoContext(dir), FileLogOptions{})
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
	t.Parallel()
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 10, 1, 10, 0, 0, 0, time.UTC)

	addCommitWithAuthor(t, dir, "pkg/a.go", []byte("package pkg\nvar A = 1\n"), "add a", "Alice", "a@example.com", base)
	h2 := addCommitWithAuthor(t, dir, "pkg/b.go", []byte("package pkg\nvar B = 2\n"), "add b", "Bob", "b@example.com", base.Add(time.Minute))
	// Modify pkg/a.go in working tree so diff/blame have real work to do.
	mustWriteFile(t, filepath.Join(dir, "pkg/a.go"), []byte("package pkg\nvar A = 42\nvar Extra = true\n"), 0o644)

	head := h2
	_ = head
	resolved := &ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      head,
	}

	logProvider, err := NewFileLogProvider(resolved, testRepoContext(dir), FileLogOptions{MaxEntries: 10})
	if err != nil {
		t.Fatal(err)
	}
	diffProvider, err := NewFileDiffProvider(resolved, testRepoContext(dir), FileDiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	blameProvider, err := NewFileBlameProvider(resolved, testRepoContext(dir), FileBlameOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blameProvider.Close() }()

	const workers = 4
	const iterations = 2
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

func setMasterHead(t *testing.T, dir string, hash string) {
	t.Helper()
	setTestRef(t, dir, "refs/heads/main", hash)
	setTestSymbolicRef(t, dir, "HEAD", "refs/heads/main")
}

func createCommitWithTimes(
	t *testing.T,
	dir string,
	treeHash string,
	parents []string,
	msg, authorName, authorEmail string,
	authorWhen, committerWhen time.Time,
) string {
	t.Helper()
	return writeTestCommitWithTimes(t, dir, treeHash, authorName, authorEmail, authorWhen, committerWhen, msg, parents...)
}

func TestFileLogProvider_RangeEmptyAndReversed(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 1, 10, 0, 0, 0, time.UTC)

	hA := addCommitWithAuthor(t, dir, "a.txt", []byte("v1\n"), "A", "Alice", "a@example.com", base)
	hB := addCommitWithAuthor(t, dir, "a.txt", []byte("v2\n"), "B", "Bob", "b@example.com", base.Add(time.Minute))

	cA := hA
	_ = cA
	cB := hB
	_ = cB

	for _, tc := range []struct {
		name string
		from string
		to   string
	}{
		{name: "same_commit_A..A", from: cA, to: cA},
		{name: "reversed_range_B..A", from: cB, to: cA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(&ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      tc.from,
				ToHash:        tc.to,
			}, testRepoContext(dir), FileLogOptions{})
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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 2, 10, 0, 0, 0, time.UTC)

	bRoot := storeBlob(t, dir, []byte("root\n"))
	bBase := storeBlob(t, dir, []byte("base\n"))
	bM1 := storeBlob(t, dir, []byte("m1\n"))
	bM2 := storeBlob(t, dir, []byte("m2\n"))
	bF1 := storeBlob(t, dir, []byte("f1\n"))
	bF2 := storeBlob(t, dir, []byte("f2\n"))

	tRoot := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bRoot}})
	tBase := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bBase}})
	tM1 := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bM1}})
	tM2 := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bM2}})
	tF1 := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bF1}})
	tF2 := storeTree(t, dir, []testTreeEntry{{Name: "a.txt", Mode: "100644", Type: "blob", Hash: bF2}})

	hRoot := createCommitObject(t, dir, tRoot, nil, "root", "Dev", "d@example.com", base)
	hBase := createCommitObject(t, dir, tBase, []string{hRoot}, "base", "Dev", "d@example.com", base.Add(time.Minute))
	hM1 := createCommitObject(t, dir, tM1, []string{hBase}, "m1", "Dev", "d@example.com", base.Add(2*time.Minute))
	hM2 := createCommitObject(t, dir, tM2, []string{hM1}, "m2", "Dev", "d@example.com", base.Add(3*time.Minute))
	hF1 := createCommitObject(t, dir, tF1, []string{hBase}, "f1", "Dev", "d@example.com", base.Add(4*time.Minute))
	hF2 := createCommitObject(t, dir, tF2, []string{hF1}, "f2", "Dev", "d@example.com", base.Add(5*time.Minute))
	setMasterHead(t, dir, hF2)

	cM2 := hM2
	cF2 := hF2
	mbHash, err := resolveMergeBase(context.Background(), filepath.Join(dir, ".git"), cM2, cF2)
	if err != nil || mbHash == "" {
		t.Fatalf("resolveMergeBase failed: %v (%q)", err, mbHash)
	}
	if mbHash != hBase {
		t.Fatalf("unexpected merge base %s, want %s", mbHash, hBase)
	}

	for _, tc := range []struct {
		name string
		from string
	}{
		{name: "two_dot_main..feature", from: cM2},
		{name: "three_dot_mergebase..feature", from: mbHash},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewFileLogProvider(&ResolvedCommits{
				IsWorkingTree: false,
				FromHash:      tc.from,
				ToHash:        hF2,
			}, testRepoContext(dir), FileLogOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()

			res, err := p.Load("a.txt", false, false)
			if err != nil {
				t.Fatal(err)
			}
			assertHashes(t, res.Entries, []string{hF2, hF1}, tc.name)
		})
	}
}

func TestFileLogProvider_RangeCrisscrossMergeDAG(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 3, 10, 0, 0, 0, time.UTC)

	b0 := storeBlob(t, dir, []byte("0\n"))
	bA := storeBlob(t, dir, []byte("A\n"))
	bB := storeBlob(t, dir, []byte("B\n"))
	bC := storeBlob(t, dir, []byte("C\n"))
	t0 := storeTree(t, dir, []testTreeEntry{{Name: "f.txt", Mode: "100644", Type: "blob", Hash: b0}})
	tA := storeTree(t, dir, []testTreeEntry{{Name: "f.txt", Mode: "100644", Type: "blob", Hash: bA}})
	tB := storeTree(t, dir, []testTreeEntry{{Name: "f.txt", Mode: "100644", Type: "blob", Hash: bB}})
	tC := storeTree(t, dir, []testTreeEntry{{Name: "f.txt", Mode: "100644", Type: "blob", Hash: bC}})

	// Crisscross DAG:
	//   root -> A, root -> B
	//   M1(parents: A, B) -> F (FromCommit; reaches M1, A, B, root)
	//   B -> C -> M2(parents: C, A) (ToCommit; reaches A and B via alternate paths)
	hRoot := createCommitObject(t, dir, t0, nil, "root", "Dev", "d@example.com", base)
	hA := createCommitObject(t, dir, tA, []string{hRoot}, "A", "Dev", "d@example.com", base.Add(time.Minute))
	hB := createCommitObject(t, dir, tB, []string{hRoot}, "B", "Dev", "d@example.com", base.Add(2*time.Minute))
	hM1 := createCommitObject(t, dir, tA, []string{hA, hB}, "M1", "Dev", "d@example.com", base.Add(3*time.Minute))
	hF := createCommitObject(t, dir, tA, []string{hM1}, "F", "Dev", "d@example.com", base.Add(4*time.Minute))
	hC := createCommitObject(t, dir, tC, []string{hB}, "C", "Dev", "d@example.com", base.Add(5*time.Minute))
	hM2 := createCommitObject(t, dir, tC, []string{hC, hA}, "M2", "Dev", "d@example.com", base.Add(6*time.Minute))
	setMasterHead(t, dir, hM2)

	cF := hF
	_ = cF
	cM2 := hM2
	_ = cM2

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      hF,
		ToHash:        hM2,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Load("", true, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, res.Entries, []string{hM2, hC}, "crisscross")
}

func TestFileLogProvider_RangeOrderingByCommitterTimeAndHashTieBreak(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 4, 10, 0, 0, 0, time.UTC)

	blob := storeBlob(t, dir, []byte("x\n"))
	tree := storeTree(t, dir, []testTreeEntry{{Name: "x.txt", Mode: "100644", Type: "blob", Hash: blob}})

	hFrom := createCommitWithTimes(t, dir, tree, nil, "from", "Dev", "d@example.com", base, base)

	// Inverted Author.When vs Committer.When.
	hOldCommitterNewAuthor := createCommitWithTimes(t, dir, tree, []string{hFrom}, "old committer", "Dev", "d@example.com",
		base.Add(10*time.Hour), base.Add(1*time.Minute))
	hNewCommitterOldAuthor := createCommitWithTimes(t, dir, tree, []string{hOldCommitterNewAuthor}, "new committer", "Dev", "d@example.com",
		base.Add(-10*time.Hour), base.Add(2*time.Minute))

	// Two commits with identical Committer.When to verify deterministic descending hash tie-break.
	tieTime := base.Add(5 * time.Minute)
	hTie1 := createCommitWithTimes(t, dir, tree, []string{hNewCommitterOldAuthor}, "tie-1", "Dev", "d@example.com", base, tieTime)
	hTie2 := createCommitWithTimes(t, dir, tree, []string{hNewCommitterOldAuthor}, "tie-2", "Dev", "d@example.com", base, tieTime)
	hTop := createCommitWithTimes(t, dir, tree, []string{hTie1, hTie2}, "top", "Dev", "d@example.com", base, base.Add(6*time.Minute))
	setMasterHead(t, dir, hTop)

	// git log breaks identical Committer.When ties deterministically by parent traversal order.
	wantOrder := []string{
		hTop,
		hTie1,
		hTie2,
		hNewCommitterOldAuthor,
		hOldCommitterNewAuthor,
	}

	cFrom := hFrom
	_ = cFrom
	cTop := hTop
	_ = cTop

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      hFrom,
		ToHash:        cTop,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Load("", true, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, res.Entries, wantOrder, "committer-time-order")

	// Verify repeated load returns the exact same deterministic order.
	res2, err := p.Load("", true, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, res2.Entries, wantOrder, "committer-time-order-repeat")
}

func TestFileLogProvider_RangePathFilteringRenameDeleteAndMerge(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 5, 10, 0, 0, 0, time.UTC)

	bPre := storeBlob(t, dir, []byte("pre\n"))
	bUntouched := storeBlob(t, dir, []byte("untouched\n"))
	bRename := storeBlob(t, dir, []byte("renamed content\n"))
	bDel := storeBlob(t, dir, []byte("delete me\n"))
	bMainOther := storeBlob(t, dir, []byte("main other\n"))
	bSideTarget := storeBlob(t, dir, []byte("side target\n"))
	bSideOther := storeBlob(t, dir, []byte("side other\n"))

	// Base commit contains pre.go, untouched/u.go, oldname.go, to_delete.go.
	tUntouchedDir := storeTree(t, dir, []testTreeEntry{{Name: "u.go", Mode: "100644", Type: "blob", Hash: bUntouched}})
	tBase := storeTree(t, dir, []testTreeEntry{
		{Name: "oldname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "to_delete.go", Mode: "100644", Type: "blob", Hash: bDel},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hBase := createCommitObject(t, dir, tBase, nil, "base", "Dev", "d@example.com", base)

	// Rename oldname.go -> newname.go.
	tRename := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "to_delete.go", Mode: "100644", Type: "blob", Hash: bDel},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hRename := createCommitObject(t, dir, tRename, []string{hBase}, "rename", "Dev", "d@example.com", base.Add(time.Minute))

	// Delete to_delete.go.
	tDelete := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hDelete := createCommitObject(t, dir, tDelete, []string{hRename}, "delete", "Dev", "d@example.com", base.Add(2*time.Minute))

	// Side branch adding target/side.go.
	tTargetDir := storeTree(t, dir, []testTreeEntry{{Name: "side.go", Mode: "100644", Type: "blob", Hash: bSideTarget}})
	tSideTarget := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "target", Mode: "040000", Type: "tree", Hash: tTargetDir},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hSideTarget := createCommitObject(t, dir, tSideTarget, []string{hDelete}, "side target", "Dev", "d@example.com", base.Add(3*time.Minute))

	// Main branch adding other/main.go.
	tOtherMain := storeTree(t, dir, []testTreeEntry{{Name: "main.go", Mode: "100644", Type: "blob", Hash: bMainOther}})
	tMainOther := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "other", Mode: "040000", Type: "tree", Hash: tOtherMain},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hMainOther := createCommitObject(t, dir, tMainOther, []string{hDelete}, "main other", "Dev", "d@example.com", base.Add(4*time.Minute))

	// Merge bringing target/side.go into main (first-parent diff touches target/).
	tMergeTarget := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "other", Mode: "040000", Type: "tree", Hash: tOtherMain},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "target", Mode: "040000", Type: "tree", Hash: tTargetDir},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hMergeTarget := createCommitObject(t, dir, tMergeTarget, []string{hMainOther, hSideTarget}, "merge target", "Dev", "d@example.com", base.Add(5*time.Minute))

	// Side branch adding only other/side2.go and merging it (first-parent diff does NOT touch target/).
	tOtherSide2 := storeTree(t, dir, []testTreeEntry{
		{Name: "main.go", Mode: "100644", Type: "blob", Hash: bMainOther},
		{Name: "side2.go", Mode: "100644", Type: "blob", Hash: bSideOther},
	})
	tSideOther := storeTree(t, dir, []testTreeEntry{
		{Name: "newname.go", Mode: "100644", Type: "blob", Hash: bRename},
		{Name: "other", Mode: "040000", Type: "tree", Hash: tOtherSide2},
		{Name: "pre.go", Mode: "100644", Type: "blob", Hash: bPre},
		{Name: "target", Mode: "040000", Type: "tree", Hash: tTargetDir},
		{Name: "untouched", Mode: "040000", Type: "tree", Hash: tUntouchedDir},
	})
	hSideOther := createCommitObject(t, dir, tSideOther, []string{hMergeTarget}, "side other", "Dev", "d@example.com", base.Add(6*time.Minute))
	hMergeUntouched := createCommitObject(t, dir, tSideOther, []string{hMergeTarget, hSideOther}, "merge untouched", "Dev", "d@example.com", base.Add(7*time.Minute))
	setMasterHead(t, dir, hMergeUntouched)

	cBase := hBase
	_ = cBase
	cTop := hMergeUntouched
	_ = cTop

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      hBase,
		ToHash:        cTop,
	}, testRepoContext(dir), FileLogOptions{})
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
	assertHashes(t, oldRes.Entries, []string{hRename}, "oldname.go")

	newRes, err := p.Load("newname.go", false, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, newRes.Entries, []string{hRename}, "newname.go")

	// Deleted file matches delete commit (From.Name).
	delRes, err := p.Load("to_delete.go", false, false)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, delRes.Entries, []string{hDelete}, "to_delete.go")

	// Directory scoping includes merge touching target/ and side commit, excludes merge not touching target/.
	targetRes, err := p.Load("target/", true, true)
	if err != nil {
		t.Fatal(err)
	}
	assertHashes(t, targetRes.Entries, []string{hMergeTarget, hSideTarget}, "target/")
}

func TestFileLogProvider_RangeMaxEntriesTruncationAndCachedReuse(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 11, 6, 10, 0, 0, 0, time.UTC)

	hBase := addCommitWithAuthor(t, dir, "seq.txt", []byte("0\n"), "base", "Dev", "d@example.com", base)
	var inRange []string
	for i := 1; i <= 4; i++ {
		h := addCommitWithAuthor(t, dir, "seq.txt", []byte(fmt.Sprintf("%d\n", i)), fmt.Sprintf("c%d", i), "Dev", "d@example.com", base.Add(time.Duration(i)*time.Minute))
		inRange = append(inRange, h)
	}
	cBase := hBase
	_ = cBase
	cTop := inRange[len(inRange)-1]
	_ = cTop
	resolved := &ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      hBase,
		ToHash:        cTop,
	}

	// Exact boundary: 4 commits in range with MaxEntries=4 -> Truncated == false.
	exactP, err := NewFileLogProvider(resolved, testRepoContext(dir), FileLogOptions{MaxEntries: 4})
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
	assertHashes(t, exactRes.Entries, []string{inRange[3], inRange[2], inRange[1], inRange[0]}, "range-exact")

	// Truncated: MaxEntries=2 -> Truncated == true, plus concurrent reuse of cached excludedHashes.
	truncP, err := NewFileLogProvider(resolved, testRepoContext(dir), FileLogOptions{MaxEntries: 2})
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
	assertHashes(t, truncRes.Entries, []string{inRange[3], inRange[2]}, "range-truncated")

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
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	hTop := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	cTop := hTop
	_ = cTop
	missingFrom := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      missingFrom,
		ToHash:        cTop,
	}, testRepoContext(dir), FileLogOptions{})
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
	}
}

func TestParseGitLogOutput(t *testing.T) {
	t.Parallel()
	makeRec := func(hash, parents, author, email, unixSec, subj, msg, numstat string) string {
		return "\x1e" + strings.Join([]string{hash, parents, author, email, unixSec, subj, msg, ""}, "\x1f") + "\x00" + numstat
	}

	t.Run("empty output", func(t *testing.T) {
		entries, truncated, err := parseGitLogOutput(nil, 10, true, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if entries != nil || truncated {
			t.Errorf("got entries=%v truncated=%v, want nil/false", entries, truncated)
		}
	})

	t.Run("all malformed records return error", func(t *testing.T) {
		_, _, err := parseGitLogOutput([]byte("\x1eonly\x1fthree\x1ffields"), 10, false, true)
		if err == nil {
			t.Fatalf("expected error when all non-empty records are malformed, got nil")
		}
	})

	t.Run("Git < 2.31 fallback leaves StatsLoaded false for merge commits", func(t *testing.T) {
		h1 := "1111111111111111111111111111111111111111"
		h2 := "2222222222222222222222222222222222222222"
		p1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		p2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		raw := makeRec(h1, p1+" "+p2, "MergeBot", "m@e", "1700000000", "merge", "merge\n", "") +
			makeRec(h2, p1, "Alice", "a@e", "1700000001", "normal", "normal\n", "\n2\t1\ta.go\x00")

		entries, _, err := parseGitLogOutput([]byte(raw), 10, true, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}
		if !entries[0].IsMerge {
			t.Errorf("merge commit should have IsMerge=true")
		}
		if entries[0].StatsLoaded {
			t.Errorf("merge commit under withDiffMerges=false should have StatsLoaded=false")
		}
		if entries[1].IsMerge {
			t.Errorf("non-merge commit should have IsMerge=false")
		}
		if !entries[1].StatsLoaded || entries[1].FilesChanged != 1 || entries[1].Added != 2 || entries[1].Deleted != 1 {
			t.Errorf("non-merge commit stats unexpected: %+v", entries[1])
		}
	})

	t.Run("IsMerge populated across root, normal, merge, and octopus commits regardless of includeStats", func(t *testing.T) {
		p1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		p2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		p3 := "cccccccccccccccccccccccccccccccccccccccc"
		raw := makeRec("1111111111111111111111111111111111111111", "", "Root", "r@e", "1700000001", "root", "root\n", "\n1\t0\tr.go\x00") +
			makeRec("2222222222222222222222222222222222222222", p1, "Alice", "a@e", "1700000002", "normal", "normal\n", "\n2\t1\ta.go\x00") +
			makeRec("3333333333333333333333333333333333333333", "  "+p1+"  ", "Bob", "b@e", "1700000003", "padded single", "padded single\n", "\n1\t1\tb.go\x00") +
			makeRec("4444444444444444444444444444444444444444", p1+" "+p2, "Merge2", "m2@e", "1700000004", "merge2", "merge2\n", "\n3\t2\tm2.go\x00") +
			makeRec("5555555555555555555555555555555555555555", p1+" "+p2+" "+p3, "Octopus", "o@e", "1700000005", "octopus", "octopus\n", "\n4\t0\to.go\x00")

		wantIsMerge := []bool{false, false, false, true, true}
		for _, mode := range []struct {
			name           string
			includeStats   bool
			withDiffMerges bool
			wantLoaded     []bool
		}{
			{
				name:           "includeStats_false",
				includeStats:   false,
				withDiffMerges: true,
				wantLoaded:     []bool{false, false, false, false, false},
			},
			{
				name:           "includeStats_true_withDiffMerges_true",
				includeStats:   true,
				withDiffMerges: true,
				wantLoaded:     []bool{true, true, true, true, true},
			},
			{
				name:           "includeStats_true_withDiffMerges_false_fallback",
				includeStats:   true,
				withDiffMerges: false,
				wantLoaded:     []bool{true, true, true, false, false},
			},
		} {
			t.Run(mode.name, func(t *testing.T) {
				entries, truncated, err := parseGitLogOutput([]byte(raw), 10, mode.includeStats, mode.withDiffMerges)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if truncated {
					t.Errorf("unexpected truncated=true")
				}
				if len(entries) != len(wantIsMerge) {
					t.Fatalf("got %d entries, want %d", len(entries), len(wantIsMerge))
				}
				for i, e := range entries {
					if e.IsMerge != wantIsMerge[i] {
						t.Errorf("entry[%d] (%s): IsMerge = %v, want %v", i, e.Subject, e.IsMerge, wantIsMerge[i])
					}
					if e.StatsLoaded != mode.wantLoaded[i] {
						t.Errorf("entry[%d] (%s): StatsLoaded = %v, want %v", i, e.Subject, e.StatsLoaded, mode.wantLoaded[i])
					}
				}
			})
		}
	})

	t.Run("multiline message, empty commit, binary file, rename/copy entry, incomplete record skipped", func(t *testing.T) {
		h1 := "1111111111111111111111111111111111111111"
		h2 := "2222222222222222222222222222222222222222"
		msg1 := "feat: stats\n\nline 1\nline 2\n"
		numstat1 := "\n" +
			"10\t3\tplain.go\x00" +
			"-\t-\tassets/logo.png\x00" +
			"2\t1\t\x00old dir/tab\tname.go\x00new dir/日本語.go\x00"
		numstat2 := "\n"
		raw := "\x1eincomplete\x1fonly\x1fthree" +
			makeRec(h1, "", "Alice", "a@example.com", "1700000000", "feat: stats", msg1, numstat1) +
			makeRec(h2, h1, "Bob", "b@example.com", "1700000100", "chore: empty", "chore: empty\n", numstat2)

		entries, truncated, err := parseGitLogOutput([]byte(raw), 2, true, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if truncated {
			t.Errorf("expected truncated=false at exact MaxEntries=2")
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}

		e0 := entries[0]
		if e0.Hash != h1 || e0.ShortHash != h1[:shortHashLen] || e0.Message != msg1 || e0.Subject != "feat: stats" {
			t.Errorf("entry[0] metadata mismatch: %+v", e0)
		}
		if !e0.StatsLoaded || e0.FilesChanged != 3 || e0.Added != 12 || e0.Deleted != 4 {
			t.Errorf("entry[0] stats = (loaded=%v files=%d +%d/-%d), want (true 3 +12/-4)",
				e0.StatsLoaded, e0.FilesChanged, e0.Added, e0.Deleted)
		}

		e1 := entries[1]
		if e1.Hash != h2 || e1.Message != "chore: empty\n" {
			t.Errorf("entry[1] metadata mismatch: %+v", e1)
		}
		if !e1.StatsLoaded || e1.FilesChanged != 0 || e1.Added != 0 || e1.Deleted != 0 {
			t.Errorf("entry[1] empty commit stats = (loaded=%v files=%d +%d/-%d), want (true 0 +0/-0)",
				e1.StatsLoaded, e1.FilesChanged, e1.Added, e1.Deleted)
		}
	})

	t.Run("truncation boundary exact vs plus one", func(t *testing.T) {
		raw := makeRec("1111111111111111111111111111111111111111", "", "A", "a@e", "1", "s1", "s1\n", "") +
			makeRec("2222222222222222222222222222222222222222", "", "B", "b@e", "2", "s2", "s2\n", "") +
			makeRec("3333333333333333333333333333333333333333", "", "C", "c@e", "3", "s3", "s3\n", "")

		exactEntries, exactTrunc, err := parseGitLogOutput([]byte(raw), 3, false, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if exactTrunc || len(exactEntries) != 3 {
			t.Errorf("exact boundary: len=%d truncated=%v, want 3/false", len(exactEntries), exactTrunc)
		}
		for i, e := range exactEntries {
			if e.StatsLoaded {
				t.Errorf("entry[%d].StatsLoaded = true when includeStats=false", i)
			}
		}

		truncEntries, truncFlag, err := parseGitLogOutput([]byte(raw), 2, false, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !truncFlag || len(truncEntries) != 2 {
			t.Errorf("plus-one boundary: len=%d truncated=%v, want 2/true", len(truncEntries), truncFlag)
		}
		if truncEntries[0].Subject != "s1" || truncEntries[1].Subject != "s2" {
			t.Errorf("unexpected retained entries: %+v", truncEntries)
		}
	})
}

func TestFileLogProvider_LiteralPathspecWithGlobCharacters(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 12, 1, 10, 0, 0, 0, time.UTC)

	hBracket := addCommitWithAuthor(t, dir, "pages/[id].tsx", []byte("export default 1\n"), "add dynamic route", "Alice", "a@e", base)
	hOther := addCommitWithAuthor(t, dir, "pages/i.tsx", []byte("export default 2\n"), "add i route", "Bob", "b@e", base.Add(time.Minute))

	head := hOther
	_ = head
	p, err := NewFileLogProvider(&ResolvedCommits{IsWorkingTree: true, HeadHash: head}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	res, err := p.Load("pages/[id].tsx", false, false)
	if err != nil {
		t.Fatalf("Load(pages/[id].tsx) failed: %v", err)
	}
	assertHashes(t, res.Entries, []string{hBracket}, "literal-pathspec")
}

func TestParseGitNumstatZ(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      string
		wantF   int
		wantAdd int
		wantDel int
	}{
		{"empty", "", 0, 0, 0},
		{"nul only", "\x00", 0, 0, 0},
		{"nul newline only", "\x00\n", 0, 0, 0},
		{"binary only", "\x00\n-\t-\tbin.dat\x00", 1, 0, 0},
		{"rename counted as single file", "\x00\n4\t2\t\x00old.txt\x00new.txt\x00", 1, 4, 2},
		{"copy and normal and binary and malformed", "\x00\n1\t0\ta.txt\x00-\t-\tb.png\x005\t3\t\x00src/orig.go\x00dst/copy.go\x00badline\x00", 3, 6, 3},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, a, d := parseGitNumstatZ([]byte(tc.in))
			if f != tc.wantF || a != tc.wantAdd || d != tc.wantDel {
				t.Errorf("parseGitNumstatZ() = (%d, %d, %d), want (%d, %d, %d)", f, a, d, tc.wantF, tc.wantAdd, tc.wantDel)
			}
		})
	}
}

func TestIsUnsupportedDiffMergesError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"generic error", errors.New("diff-merges unrecognized argument"), false},
		{"unrelated git stderr", &gitCommandError{args: []string{"log"}, exitCode: 128, stderr: "fatal: bad revision"}, false},
		{"mentions diff-merges without flag error", &gitCommandError{args: []string{"log"}, exitCode: 128, stderr: "diff-merges failed internally"}, false},
		{"unrecognized argument", &gitCommandError{args: []string{"log"}, exitCode: 128, stderr: "fatal: unrecognized argument: --diff-merges=first-parent"}, true},
		{"unknown option", &gitCommandError{args: []string{"log"}, exitCode: 129, stderr: "error: unknown option `diff-merges'"}, true},
		{"usage error", &gitCommandError{args: []string{"log"}, exitCode: 129, stderr: "Usage: git log ... --diff-merges"}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUnsupportedDiffMergesError(tc.err); got != tc.want {
				t.Errorf("isUnsupportedDiffMergesError() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFileLogProvider_ContextCancelAndClose(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	h := commitTestFile(t, dir, "a.txt", []byte("hello\n"), "init")
	commit := h
	_ = commit

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      h,
	}, testRepoContext(dir), FileLogOptions{})
	if err != nil {
		t.Fatal(err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.LoadContext(canceledCtx, "a.txt", false, true); !errors.Is(err, context.Canceled) {
		t.Errorf("LoadContext(canceled) = %v, want context.Canceled", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	_, err = p.LoadContext(context.Background(), "a.txt", false, false)
	var exitErr *model.ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Errorf("expected ExitCodeError(1) after Close, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "closed") {
		t.Errorf("expected closed error message, got %q", err.Error())
	}
}

func TestFileLogProvider_RangeSameCommitAndUnicodePaths(t *testing.T) {
	t.Parallel()
	dir, repo := initTempRepoForFileDiff(t)
	_ = repo
	base := time.Date(2025, 12, 1, 9, 0, 0, 0, time.UTC)
	relPath := "dir with spaces/日本語 ファイル.txt"

	h1 := addCommitWithAuthor(t, dir, relPath, []byte("one\n"), "first unicode", "山田", "y@example.com", base)
	h2 := addCommitWithAuthor(t, dir, relPath, []byte("one\ntwo\n"), "second unicode", "佐藤", "s@example.com", base.Add(time.Minute))

	c1 := h1
	_ = c1
	c2 := h2
	_ = c2

	t.Run("same fromHash and targetHash with unicode/space path", func(t *testing.T) {
		p, err := NewFileLogProvider(&ResolvedCommits{
			IsWorkingTree: false,
			FromHash:      c1,
			ToHash:        c1,
		}, testRepoContext(dir), FileLogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		res, err := p.Load(relPath, false, true)
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if res.Path != relPath {
			t.Errorf("Path = %q, want %q", res.Path, relPath)
		}
		if res.Entries == nil || len(res.Entries) != 0 {
			t.Errorf("expected non-nil empty Entries, got %#v", res.Entries)
		}
		if !res.HasStats {
			t.Errorf("expected HasStats=true")
		}
		if res.Message != "No commits in this range for this path" {
			t.Errorf("Message = %q, want range-empty message", res.Message)
		}
	})

	t.Run("non-empty range with unicode/space path", func(t *testing.T) {
		p, err := NewFileLogProvider(&ResolvedCommits{
			IsWorkingTree: false,
			FromHash:      c1,
			ToHash:        c2,
		}, testRepoContext(dir), FileLogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = p.Close() }()

		res, err := p.Load(relPath, false, true)
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		assertHashes(t, res.Entries, []string{h2}, "unicode-range")
		if res.Entries[0].AuthorName != "佐藤" || res.Entries[0].Added != 1 || res.Entries[0].Deleted != 0 || res.Entries[0].FilesChanged != 1 {
			t.Errorf("unexpected entry: %+v", res.Entries[0])
		}
	})
}

func TestBuildGitLogArgs_PaginationAndLimit(t *testing.T) {
	t.Parallel()
	const (
		fromHash = "1111111111111111111111111111111111111111"
		toHash   = "2222222222222222222222222222222222222222"
	)

	containsArg := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	hasPrefixArg := func(args []string, prefix string) bool {
		for _, a := range args {
			if strings.HasPrefix(a, prefix) {
				return true
			}
		}
		return false
	}
	argAfter := func(args []string, flag string) (string, bool) {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == flag {
				return args[i+1], true
			}
		}
		return "", false
	}

	tests := []struct {
		name       string
		isRange    bool
		normPath   string
		skip       int
		maxEntries int
		wantSkip   string // empty means --skip= must be absent
		wantLimit  string // empty means -n must be absent
		wantRev    string
	}{
		{
			name:       "skip zero positive limit",
			isRange:    false,
			skip:       0,
			maxEntries: 10,
			wantSkip:   "",
			wantLimit:  "11",
			wantRev:    toHash,
		},
		{
			name:       "positive skip positive limit",
			isRange:    false,
			skip:       20,
			maxEntries: 10,
			wantSkip:   "--skip=20",
			wantLimit:  "11",
			wantRev:    toHash,
		},
		{
			name:       "zero maxEntries omits limit with skip zero",
			isRange:    false,
			skip:       0,
			maxEntries: 0,
			wantSkip:   "",
			wantLimit:  "",
			wantRev:    toHash,
		},
		{
			name:       "zero maxEntries omits limit with positive skip and range",
			isRange:    true,
			normPath:   "pkg/a.go",
			skip:       15,
			maxEntries: 0,
			wantSkip:   "--skip=15",
			wantLimit:  "",
			wantRev:    fromHash + ".." + toHash,
		},
		{
			name:       "negative maxEntries uses DefaultMaxLogEntries+1",
			isRange:    false,
			skip:       0,
			maxEntries: -1,
			wantSkip:   "",
			wantLimit:  fmt.Sprintf("%d", DefaultMaxLogEntries+1),
			wantRev:    toHash,
		},
		{
			name:       "negative skip omitted and negative maxEntries falls back to default",
			isRange:    true,
			skip:       -3,
			maxEntries: -5,
			wantSkip:   "",
			wantLimit:  fmt.Sprintf("%d", DefaultMaxLogEntries+1),
			wantRev:    fromHash + ".." + toHash,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := buildGitLogArgs(toHash, fromHash, tc.isRange, tc.normPath, tc.skip, tc.maxEntries, true, true)
			if tc.wantSkip == "" {
				if hasPrefixArg(args, "--skip=") {
					t.Errorf("expected no --skip= arg in %v", args)
				}
			} else if !containsArg(args, tc.wantSkip) {
				t.Errorf("expected %q in args %v", tc.wantSkip, args)
			}

			gotLimit, hasLimit := argAfter(args, "-n")
			if tc.wantLimit == "" {
				if hasLimit {
					t.Errorf("expected no -n arg when maxEntries=0, got -n %s in %v", gotLimit, args)
				}
			} else if !hasLimit || gotLimit != tc.wantLimit {
				t.Errorf("got -n (%v, %q), want (true, %q) in %v", hasLimit, gotLimit, tc.wantLimit, args)
			}

			if !containsArg(args, tc.wantRev) {
				t.Errorf("expected revision %q in args %v", tc.wantRev, args)
			}
			if tc.normPath != "" && !containsArg(args, ":(literal)"+tc.normPath) {
				t.Errorf("expected literal pathspec for %q in args %v", tc.normPath, args)
			}
		})
	}

	t.Run("parseGitLogOutput with maxEntries zero never truncates", func(t *testing.T) {
		makeRec := func(h, subj string) string {
			return "\x1e" + strings.Join([]string{h, "", "A", "a@e", "1", subj, subj + "\n", ""}, "\x1f") + "\x00"
		}
		raw := makeRec("1111111111111111111111111111111111111111", "s1") +
			makeRec("2222222222222222222222222222222222222222", "s2") +
			makeRec("3333333333333333333333333333333333333333", "s3")
		entries, truncated, err := parseGitLogOutput([]byte(raw), 0, false, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if truncated {
			t.Errorf("expected truncated=false when maxEntries=0")
		}
		if len(entries) != 3 {
			t.Errorf("got %d entries, want 3", len(entries))
		}
	})
}

func TestFileLogProvider_LoadPageContext_WorkingTree(t *testing.T) {
	t.Parallel()
	dir, _ := initTempRepoForFileDiff(t)
	base := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)

	var hashes []string
	for i := 1; i <= 5; i++ {
		h := addCommitWithAuthor(
			t, dir, "seq.txt",
			[]byte(fmt.Sprintf("line %d\n", i)),
			fmt.Sprintf("commit %d", i),
			"Dev", "dev@example.com",
			base.Add(time.Duration(i)*time.Minute),
		)
		hashes = append(hashes, h)
	}
	// Newest first: h5, h4, h3, h2, h1.
	allDesc := []string{hashes[4], hashes[3], hashes[2], hashes[1], hashes[0]}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: true,
		HeadHash:      hashes[4],
	}, testRepoContext(dir), FileLogOptions{MaxEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	ctx := context.Background()

	t.Run("paginates across multiple pages and past end", func(t *testing.T) {
		p0, err := p.LoadPageContext(ctx, ".", true, true, 0, 2)
		if err != nil {
			t.Fatalf("page 0 failed: %v", err)
		}
		assertHashes(t, p0.Entries, allDesc[0:2], "page0")
		if !p0.Truncated || !p0.HasStats {
			t.Errorf("page0: Truncated=%v HasStats=%v, want true/true", p0.Truncated, p0.HasStats)
		}

		p1, err := p.LoadPageContext(ctx, ".", true, true, 2, 2)
		if err != nil {
			t.Fatalf("page 1 failed: %v", err)
		}
		assertHashes(t, p1.Entries, allDesc[2:4], "page1")
		if !p1.Truncated || !p1.HasStats {
			t.Errorf("page1: Truncated=%v HasStats=%v, want true/true", p1.Truncated, p1.HasStats)
		}

		p2, err := p.LoadPageContext(ctx, ".", true, true, 4, 2)
		if err != nil {
			t.Fatalf("page 2 failed: %v", err)
		}
		assertHashes(t, p2.Entries, allDesc[4:5], "page2")
		if p2.Truncated || !p2.HasStats {
			t.Errorf("page2: Truncated=%v HasStats=%v, want false/true", p2.Truncated, p2.HasStats)
		}
		if !p2.Entries[0].StatsLoaded || p2.Entries[0].FilesChanged != 1 || p2.Entries[0].Added != 1 || p2.Entries[0].Deleted != 0 {
			t.Errorf("page2 root commit stats unexpected: %+v", p2.Entries[0])
		}

		for _, tc := range []struct {
			name string
			skip int
		}{
			{name: "exact_boundary_skip_eq_total", skip: 5},
			{name: "skip_gt_total", skip: 8},
		} {
			t.Run(tc.name, func(t *testing.T) {
				emptyRes, err := p.LoadPageContext(ctx, ".", true, true, tc.skip, 2)
				if err != nil {
					t.Fatalf("skip=%d failed: %v", tc.skip, err)
				}
				if emptyRes.Entries == nil || len(emptyRes.Entries) != 0 {
					t.Errorf("expected non-nil empty Entries, got %#v", emptyRes.Entries)
				}
				if emptyRes.Truncated {
					t.Errorf("expected Truncated=false for skip=%d", tc.skip)
				}
				if emptyRes.Message != "No commits found for this path" {
					t.Errorf("Message = %q, want %q", emptyRes.Message, "No commits found for this path")
				}
			})
		}
	})

	t.Run("maxEntries zero loads all remaining commits overriding provider default", func(t *testing.T) {
		allRes, err := p.LoadPageContext(ctx, ".", true, true, 0, 0)
		if err != nil {
			t.Fatalf("skip=0 maxEntries=0 failed: %v", err)
		}
		assertHashes(t, allRes.Entries, allDesc, "all-from-0")
		if allRes.Truncated {
			t.Errorf("expected Truncated=false when maxEntries=0")
		}

		remRes, err := p.LoadPageContext(ctx, ".", true, false, 2, 0)
		if err != nil {
			t.Fatalf("skip=2 maxEntries=0 failed: %v", err)
		}
		assertHashes(t, remRes.Entries, allDesc[2:], "all-from-2")
		if remRes.Truncated || remRes.HasStats {
			t.Errorf("remRes: Truncated=%v HasStats=%v, want false/false", remRes.Truncated, remRes.HasStats)
		}

		emptyAll, err := p.LoadPageContext(ctx, ".", true, true, 5, 0)
		if err != nil {
			t.Fatalf("skip=5 maxEntries=0 failed: %v", err)
		}
		if emptyAll.Entries == nil || len(emptyAll.Entries) != 0 || emptyAll.Truncated {
			t.Errorf("unexpected emptyAll: %#v", emptyAll)
		}
	})

	t.Run("negative maxEntries falls back to provider opts.MaxEntries", func(t *testing.T) {
		res0, err := p.LoadPageContext(ctx, ".", true, false, 0, -1)
		if err != nil {
			t.Fatalf("skip=0 maxEntries=-1 failed: %v", err)
		}
		assertHashes(t, res0.Entries, allDesc[0:2], "fallback-from-0")
		if !res0.Truncated {
			t.Errorf("expected Truncated=true when 5 commits exist and opts.MaxEntries=2")
		}

		res3, err := p.LoadPageContext(ctx, ".", true, false, 3, -99)
		if err != nil {
			t.Fatalf("skip=3 maxEntries=-99 failed: %v", err)
		}
		assertHashes(t, res3.Entries, allDesc[3:5], "fallback-from-3")
		if res3.Truncated {
			t.Errorf("expected Truncated=false when exactly 2 commits remain and opts.MaxEntries=2")
		}
	})

	t.Run("negative skip returns InputError", func(t *testing.T) {
		for _, badSkip := range []int{-1, -10} {
			_, err := p.LoadPageContext(ctx, ".", true, true, badSkip, 2)
			if err == nil {
				t.Fatalf("expected InputError for skip=%d, got nil", badSkip)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Errorf("skip=%d: expected ExitCodeError(2), got %T (%v)", badSkip, err, err)
			}
			if !strings.Contains(err.Error(), "skip must be non-negative") {
				t.Errorf("skip=%d: error %q missing expected message", badSkip, err.Error())
			}
		}
	})

	t.Run("canceled context returns context.Canceled", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.LoadPageContext(canceledCtx, ".", true, true, 1, 2); !errors.Is(err, context.Canceled) {
			t.Errorf("LoadPageContext(canceled) = %v, want context.Canceled", err)
		}
	})
}

func TestFileLogProvider_LoadPageContext_RangeAndMergeStats(t *testing.T) {
	t.Parallel()
	dir, _ := initTempRepoForFileDiff(t)
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)

	baseBlob := storeBlob(t, dir, []byte("base\n"))
	mainBlob := storeBlob(t, dir, []byte("main line\n"))
	mainModBlob := storeBlob(t, dir, []byte("main updated\nline 2\n"))
	sideBlob := storeBlob(t, dir, []byte("side 1\nside 2\n"))

	tBase := storeTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
	})
	hBase := createCommitObject(t, dir, tBase, nil, "base", "Dev", "d@example.com", base)

	tSide := storeTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
		{Name: "side.txt", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	hSide := createCommitObject(t, dir, tSide, []string{hBase}, "side add", "Bob", "b@example.com", base.Add(time.Minute))

	tMain := storeTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
		{Name: "main.txt", Mode: "100644", Type: "blob", Hash: mainBlob},
	})
	hMain := createCommitObject(t, dir, tMain, []string{hBase}, "main add", "Alice", "a@example.com", base.Add(2*time.Minute))

	tMerge := storeTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
		{Name: "main.txt", Mode: "100644", Type: "blob", Hash: mainBlob},
		{Name: "side.txt", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	hMerge := createCommitObject(t, dir, tMerge, []string{hMain, hSide}, "merge side", "Carol", "c@example.com", base.Add(3*time.Minute))

	tTop := storeTree(t, dir, []testTreeEntry{
		{Name: "base.txt", Mode: "100644", Type: "blob", Hash: baseBlob},
		{Name: "main.txt", Mode: "100644", Type: "blob", Hash: mainModBlob},
		{Name: "side.txt", Mode: "100644", Type: "blob", Hash: sideBlob},
	})
	hTop := createCommitObject(t, dir, tTop, []string{hMerge}, "update main", "Alice", "a@example.com", base.Add(4*time.Minute))
	setMasterHead(t, dir, hTop)

	wantAll := []string{hTop, hMerge, hMain, hSide}

	p, err := NewFileLogProvider(&ResolvedCommits{
		IsWorkingTree: false,
		FromHash:      hBase,
		ToHash:        hTop,
	}, testRepoContext(dir), FileLogOptions{MaxEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()

	ctx := context.Background()

	t.Run("includeStats_true pagination and load-all", func(t *testing.T) {
		p0, err := p.LoadPageContext(ctx, ".", true, true, 0, 2)
		if err != nil {
			t.Fatalf("range page 0 failed: %v", err)
		}
		assertHashes(t, p0.Entries, wantAll[0:2], "range-page0")
		if !p0.Truncated || !p0.HasStats {
			t.Errorf("range-page0: Truncated=%v HasStats=%v, want true/true", p0.Truncated, p0.HasStats)
		}
		if !p0.Entries[0].StatsLoaded || p0.Entries[0].FilesChanged != 1 || p0.Entries[0].Added != 2 || p0.Entries[0].Deleted != 1 {
			t.Errorf("hTop stats unexpected: %+v", p0.Entries[0])
		}
		if !p0.Entries[1].IsMerge || !p0.Entries[1].StatsLoaded || p0.Entries[1].FilesChanged != 1 || p0.Entries[1].Added != 2 || p0.Entries[1].Deleted != 0 {
			t.Errorf("hMerge stats unexpected: %+v", p0.Entries[1])
		}

		p1, err := p.LoadPageContext(ctx, ".", true, true, 2, 2)
		if err != nil {
			t.Fatalf("range page 1 failed: %v", err)
		}
		assertHashes(t, p1.Entries, wantAll[2:4], "range-page1")
		if p1.Truncated || !p1.HasStats {
			t.Errorf("range-page1: Truncated=%v HasStats=%v, want false/true", p1.Truncated, p1.HasStats)
		}
		if !p1.Entries[0].StatsLoaded || p1.Entries[0].FilesChanged != 1 || p1.Entries[0].Added != 1 || p1.Entries[0].Deleted != 0 {
			t.Errorf("hMain stats unexpected: %+v", p1.Entries[0])
		}
		if !p1.Entries[1].StatsLoaded || p1.Entries[1].FilesChanged != 1 || p1.Entries[1].Added != 2 || p1.Entries[1].Deleted != 0 {
			t.Errorf("hSide stats unexpected: %+v", p1.Entries[1])
		}

		emptyRes, err := p.LoadPageContext(ctx, ".", true, true, 4, 2)
		if err != nil {
			t.Fatalf("range skip=4 failed: %v", err)
		}
		if emptyRes.Entries == nil || len(emptyRes.Entries) != 0 || emptyRes.Truncated {
			t.Errorf("unexpected empty range page: %#v", emptyRes)
		}
		if emptyRes.Message != "No commits in this range for this path" {
			t.Errorf("Message = %q, want range-empty message", emptyRes.Message)
		}

		allRes, err := p.LoadPageContext(ctx, ".", true, true, 0, 0)
		if err != nil {
			t.Fatalf("range maxEntries=0 failed: %v", err)
		}
		assertHashes(t, allRes.Entries, wantAll, "range-all")
		if allRes.Truncated || !allRes.HasStats {
			t.Errorf("range-all: Truncated=%v HasStats=%v, want false/true", allRes.Truncated, allRes.HasStats)
		}
		if !allRes.Entries[1].IsMerge || !allRes.Entries[1].StatsLoaded || allRes.Entries[1].Added != 2 {
			t.Errorf("range-all merge stats unexpected: %+v", allRes.Entries[1])
		}

		remRes, err := p.LoadPageContext(ctx, ".", true, true, 1, 0)
		if err != nil {
			t.Fatalf("range skip=1 maxEntries=0 failed: %v", err)
		}
		assertHashes(t, remRes.Entries, wantAll[1:], "range-rem")
		if remRes.Truncated || !remRes.HasStats {
			t.Errorf("range-rem: Truncated=%v HasStats=%v, want false/true", remRes.Truncated, remRes.HasStats)
		}
		if !remRes.Entries[0].IsMerge || !remRes.Entries[0].StatsLoaded || remRes.Entries[0].Added != 2 {
			t.Errorf("range-rem merge stats unexpected: %+v", remRes.Entries[0])
		}
	})

	t.Run("includeStats_false pagination and load-all", func(t *testing.T) {
		p0, err := p.LoadPageContext(ctx, ".", true, false, 0, 2)
		if err != nil {
			t.Fatalf("range no-stats page 0 failed: %v", err)
		}
		assertHashes(t, p0.Entries, wantAll[0:2], "range-nostats-page0")
		if !p0.Truncated || p0.HasStats {
			t.Errorf("range-nostats-page0: Truncated=%v HasStats=%v, want true/false", p0.Truncated, p0.HasStats)
		}
		if !p0.Entries[1].IsMerge || p0.Entries[1].StatsLoaded || p0.Entries[1].Added != 0 || p0.Entries[1].FilesChanged != 0 {
			t.Errorf("range-nostats-page0 merge entry unexpected: %+v", p0.Entries[1])
		}

		allRes, err := p.LoadPageContext(ctx, ".", true, false, 0, 0)
		if err != nil {
			t.Fatalf("range no-stats load-all failed: %v", err)
		}
		assertHashes(t, allRes.Entries, wantAll, "range-nostats-all")
		if allRes.Truncated || allRes.HasStats {
			t.Errorf("range-nostats-all: Truncated=%v HasStats=%v, want false/false", allRes.Truncated, allRes.HasStats)
		}
		for i, e := range allRes.Entries {
			if e.StatsLoaded {
				t.Errorf("entry[%d].StatsLoaded = true when includeStats=false", i)
			}
		}
	})

	t.Run("same-commit range and canceled context", func(t *testing.T) {
		sameP, err := NewFileLogProvider(&ResolvedCommits{
			IsWorkingTree: false,
			FromHash:      hBase,
			ToHash:        hBase,
		}, testRepoContext(dir), FileLogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sameP.Close() }()

		res, err := sameP.LoadPageContext(ctx, ".", true, true, 0, 0)
		if err != nil {
			t.Fatalf("same-commit range failed: %v", err)
		}
		if res.Entries == nil || len(res.Entries) != 0 || res.Truncated || res.Message != "No commits in this range for this path" {
			t.Errorf("unexpected same-commit range result: %#v", res)
		}
		if _, err := sameP.LoadPageContext(ctx, ".", true, true, -1, 0); err == nil {
			t.Fatalf("expected InputError for negative skip even on same-commit range")
		} else {
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 2 {
				t.Errorf("expected ExitCodeError(2), got %T (%v)", err, err)
			}
		}

		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.LoadPageContext(canceledCtx, ".", true, true, 0, 0); !errors.Is(err, context.Canceled) {
			t.Errorf("range LoadPageContext(canceled) = %v, want context.Canceled", err)
		}
	})
}

func TestBuildGitLogArgs_DiffConfigIsolation(t *testing.T) {
	t.Parallel()
	const (
		fromHash = "1111111111111111111111111111111111111111"
		toHash   = "2222222222222222222222222222222222222222"
	)

	wantDiffPrefix := []string{
		"-c", "diff.algorithm=myers",
		"-c", "diff.noprefix=false",
		"-c", "diff.mnemonicPrefix=false",
		"-c", "diff.relative=false",
		"-c", "diff.renames=false",
		"-c", "diff.interHunkContext=0",
	}
	containsArg := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}
	hasPrefix := func(args, prefix []string) bool {
		if len(args) < len(prefix) {
			return false
		}
		for i := range prefix {
			if args[i] != prefix[i] {
				return false
			}
		}
		return true
	}

	for _, isRange := range []bool{false, true} {
		for _, withDiffMerges := range []bool{true, false} {
			name := fmt.Sprintf("includeStats_true_range_%v_diffMerges_%v", isRange, withDiffMerges)
			t.Run(name, func(t *testing.T) {
				args := buildGitLogArgs(toHash, fromHash, isRange, "pkg/a.go", 0, 10, true, withDiffMerges)
				if !hasPrefix(args, wantDiffPrefix) {
					t.Errorf("expected prefix %v, got %v", wantDiffPrefix, args)
				}
				if len(args) <= len(wantDiffPrefix) || args[len(wantDiffPrefix)] != "log" {
					t.Errorf("expected 'log' immediately after diff config prefix, got %v", args)
				}
				for _, wantFlag := range []string{"--ignore-submodules=none", "--no-ext-diff", "--no-textconv", "--root", "--full-diff", "--numstat"} {
					if !containsArg(args, wantFlag) {
						t.Errorf("expected %q in args %v", wantFlag, args)
					}
				}
				if containsArg(args, "--no-renames") {
					t.Errorf("must NOT contain --no-renames (Git >= 2.0.0 compat), got %v", args)
				}
				if containsArg(args, "--diff-merges=first-parent") != withDiffMerges {
					t.Errorf("--diff-merges=first-parent presence = %v, want %v in %v", containsArg(args, "--diff-merges=first-parent"), withDiffMerges, args)
				}
			})

			leanName := fmt.Sprintf("includeStats_false_range_%v_diffMerges_%v", isRange, withDiffMerges)
			t.Run(leanName, func(t *testing.T) {
				args := buildGitLogArgs(toHash, fromHash, isRange, "pkg/a.go", 0, 10, false, withDiffMerges)
				if len(args) == 0 || args[0] != "log" {
					t.Errorf("expected lean args starting with 'log', got %v", args)
				}
				for _, forbidden := range []string{
					"-c",
					"diff.algorithm=myers",
					"diff.noprefix=false",
					"diff.mnemonicPrefix=false",
					"diff.relative=false",
					"diff.renames=false",
					"diff.interHunkContext=0",
					"--ignore-submodules=none",
					"--no-ext-diff",
					"--no-textconv",
					"--root",
					"--full-diff",
					"--numstat",
					"--diff-merges=first-parent",
					"--no-renames",
				} {
					if containsArg(args, forbidden) {
						t.Errorf("lean args must NOT contain %q, got %v", forbidden, args)
					}
				}
			})
		}
	}
}

func TestFileLogProvider_ResistsHostileDiffConfigAndRenames(t *testing.T) {
	t.Parallel()
	dir, _ := initTempRepoForFileDiff(t)
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

	content := []byte("line 1\nline 2\nline 3\nline 4\nline 5\n")
	hInit := addCommitWithAuthor(t, dir, "pkg/old.txt", content, "init old file", "Alice", "alice@example.com", base)

	// Pure 100% rename: under diff.renames=true git emits 1 file (+0/-0);
	// under diff.renames=false git emits 2 files (+5/-5).
	runTestGit(t, dir, "mv", "pkg/old.txt", "pkg/new.txt")
	treeRename := runTestGit(t, dir, "write-tree")
	hRename := writeTestCommit(t, dir, treeRename, "Bob", "bob@example.com", base.Add(time.Minute), "rename old to new", hInit)
	setTestRef(t, dir, "HEAD", hRename)

	// Pure copy: under diff.renames=copies git emits 1 file (+0/-0);
	// under diff.renames=false git emits 1 file (+5/-0).
	stageTestFile(t, dir, "pkg/copy.txt", content)
	treeCopy := runTestGit(t, dir, "write-tree")
	hCopy := writeTestCommit(t, dir, treeCopy, "Carol", "carol@example.com", base.Add(2*time.Minute), "copy new to copy", hRename)
	setTestRef(t, dir, "HEAD", hCopy)

	hostileConfig := []struct{ k, v string }{
		{"diff.renames", "copies"},
		{"diff.noprefix", "true"},
		{"diff.mnemonicPrefix", "true"},
		{"diff.relative", "true"},
		{"diff.algorithm", "patience"},
		{"diff.interHunkContext", "5"},
		{"diff.ignoreSubmodules", "all"},
		{"color.diff", "always"},
		{"color.ui", "always"},
	}
	for _, kv := range hostileConfig {
		runTestGit(t, dir, "config", kv.k, kv.v)
	}

	// Sanity check: unguarded git log with repo-local diff.renames=copies collapses the rename to 0/0.
	rawRenameStat := runTestGit(t, dir, "log", "-n", "1", "--format=", "--numstat", hRename)
	if !strings.Contains(rawRenameStat, "0\t0\t") {
		t.Fatalf("expected unguarded git log to detect rename (0\\t0), got %q", rawRenameStat)
	}

	for _, tc := range []struct {
		name      string
		renames   string
		resolved  *ResolvedCommits
		target    string
		isDir     bool
		wantEntry map[string]struct{ files, added, deleted int }
	}{
		{
			name:     "working_tree_root_with_diff_renames_true",
			renames:  "true",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: hCopy},
			target:   "",
			isDir:    true,
			wantEntry: map[string]struct{ files, added, deleted int }{
				hInit:   {files: 1, added: 5, deleted: 0},
				hRename: {files: 2, added: 5, deleted: 5},
				hCopy:   {files: 1, added: 5, deleted: 0},
			},
		},
		{
			name:     "working_tree_root_with_diff_renames_copies",
			renames:  "copies",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: hCopy},
			target:   "",
			isDir:    true,
			wantEntry: map[string]struct{ files, added, deleted int }{
				hInit:   {files: 1, added: 5, deleted: 0},
				hRename: {files: 2, added: 5, deleted: 5},
				hCopy:   {files: 1, added: 5, deleted: 0},
			},
		},
		{
			name:     "range_with_diff_renames_true",
			renames:  "true",
			resolved: &ResolvedCommits{IsWorkingTree: false, FromHash: hInit, ToHash: hRename},
			target:   "pkg/old.txt",
			isDir:    false,
			wantEntry: map[string]struct{ files, added, deleted int }{
				hRename: {files: 2, added: 5, deleted: 5},
			},
		},
		{
			name:     "file_new_with_diff_renames_copies",
			renames:  "copies",
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: hCopy},
			target:   "pkg/new.txt",
			isDir:    false,
			wantEntry: map[string]struct{ files, added, deleted int }{
				hRename: {files: 2, added: 5, deleted: 5},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runTestGit(t, dir, "config", "diff.renames", tc.renames)
			p, err := NewFileLogProvider(tc.resolved, testRepoContext(dir), FileLogOptions{})
			if err != nil {
				t.Fatalf("NewFileLogProvider failed: %v", err)
			}
			defer func() { _ = p.Close() }()

			res, err := p.Load(tc.target, tc.isDir, true)
			if err != nil {
				t.Fatalf("Load(%q) failed: %v", tc.target, err)
			}
			if !res.HasStats {
				t.Errorf("expected HasStats=true")
			}
			if len(res.Entries) != len(tc.wantEntry) {
				t.Fatalf("got %d entries, want %d: %+v", len(res.Entries), len(tc.wantEntry), res.Entries)
			}
			for _, e := range res.Entries {
				want, ok := tc.wantEntry[e.Hash]
				if !ok {
					t.Errorf("unexpected commit %s in result", e.Hash)
					continue
				}
				if !e.StatsLoaded {
					t.Errorf("commit %s: expected StatsLoaded=true", e.ShortHash)
				}
				if e.FilesChanged != want.files || e.Added != want.added || e.Deleted != want.deleted {
					t.Errorf("commit %s: got (%d files, +%d/-%d), want (%d files, +%d/-%d)",
						e.ShortHash, e.FilesChanged, e.Added, e.Deleted, want.files, want.added, want.deleted)
				}
			}
		})
	}
}
