package gitutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestWalkCommitHistoryStream_Basic(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	h1 := addCommit(t, repo, dir, "a/file1.go", []byte("line1\nline2\n"), "commit 1")
	h2 := addCommit(t, repo, dir, "b/file2.go", []byte("hello\n"), "commit 2")
	h3 := addCommit(t, repo, dir, "a/file1.go", []byte("line1\nline2\nline3\n"), "commit 3")

	var visitedCommits []string
	var allDiffs []model.FileDiff

	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
		NoMerges: true,
	}, nil, func(c *object.Commit, diffs []model.FileDiff) error {
		visitedCommits = append(visitedCommits, c.Hash.String())
		allDiffs = append(allDiffs, diffs...)
		return nil
	})

	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	if len(visitedCommits) != 3 {
		t.Fatalf("expected 3 commits, got %d", len(visitedCommits))
	}

	// Verify that commit 1, 2, 3 were processed
	if visitedCommits[0] != h3.String() || visitedCommits[1] != h2.String() || visitedCommits[2] != h1.String() {
		t.Errorf("unexpected commit visit order: %v", visitedCommits)
	}

	// Total diffs:
	// c3: a/file1.go (+1)
	// c2: b/file2.go (+1)
	// c1 (root): a/file1.go (+2)
	totalAdded := 0
	for _, d := range allDiffs {
		totalAdded += d.Added
	}
	if totalAdded != 4 {
		t.Errorf("expected 4 total added lines, got %d", totalAdded)
	}
}

func TestWalkCommitHistoryStream_FastMode(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	_ = addCommit(t, repo, dir, "pkg/util.go", []byte("package util\nline2\n"), "c1")
	_ = addCommit(t, repo, dir, "pkg/util.go", []byte("package util\nline2\nline3\n"), "c2")

	var diffs []model.FileDiff
	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
		Fast: true,
	}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		diffs = append(diffs, ds...)
		return nil
	})

	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	if len(diffs) != 2 {
		t.Fatalf("expected 2 diff entries, got %d", len(diffs))
	}
	for _, d := range diffs {
		if d.Added != 0 || d.Deleted != 0 {
			t.Errorf("fast mode should not calculate line counts, got added=%d deleted=%d", d.Added, d.Deleted)
		}
	}
}

func TestWalkCommitHistoryStream_MaxCount(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	_ = addCommit(t, repo, dir, "f1.txt", []byte("1"), "c1")
	_ = addCommit(t, repo, dir, "f2.txt", []byte("2"), "c2")
	_ = addCommit(t, repo, dir, "f3.txt", []byte("3"), "c3")

	count := 0
	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
		MaxCount: 2,
	}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		count++
		return nil
	})

	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	if count != 2 {
		t.Errorf("expected 2 commits processed with MaxCount=2, got %d", count)
	}
}

func TestWalkCommitHistoryStream_DateFilter(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	_ = addCommit(t, repo, dir, "f1.txt", []byte("1"), "c1")

	past := time.Now().Add(-1 * time.Hour)
	future := time.Now().Add(1 * time.Hour)

	// Since in future -> should process 0 commits
	count := 0
	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
		Since: &future,
	}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 commits for future Since, got %d", count)
	}

	// Since in past -> should process 1 commit
	count = 0
	err = WalkCommitHistoryStream(repo, ChurnWalkOptions{
		Since: &past,
	}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 commit for past Since, got %d", count)
	}
}

func TestWalkCommitHistoryStream_CommitRange(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	h1 := addCommit(t, repo, dir, "f1.txt", []byte("1"), "c1")
	h2 := addCommit(t, repo, dir, "f2.txt", []byte("2"), "c2")
	h3 := addCommit(t, repo, dir, "f3.txt", []byte("3"), "c3")

	rangeStr := h1.String() + ".." + h3.String()
	var visited []string

	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
		CommitRange: rangeStr,
	}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		visited = append(visited, c.Hash.String())
		return nil
	})

	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	// c1..c3 should contain c3 and c2, but NOT c1
	if len(visited) != 2 {
		t.Fatalf("expected 2 commits in range, got %d: %v", len(visited), visited)
	}
	if visited[0] != h3.String() || visited[1] != h2.String() {
		t.Errorf("unexpected commits: %v", visited)
	}
}

func commitFilesAt(
	t *testing.T,
	repo *git.Repository,
	dir string,
	files map[string][]byte,
	deletes []string,
	msg string,
	when time.Time,
	parents ...plumbing.Hash,
) plumbing.Hash {
	t.Helper()

	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}

	for relPath, content := range files {
		fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			t.Fatalf("failed to mkdir for %s: %v", relPath, err)
		}
		if err := os.WriteFile(fullPath, content, 0644); err != nil {
			t.Fatalf("failed to write %s: %v", relPath, err)
		}
		if _, err := wt.Add(relPath); err != nil {
			t.Fatalf("failed to add %s: %v", relPath, err)
		}
	}

	for _, relPath := range deletes {
		if _, err := wt.Remove(relPath); err != nil {
			t.Fatalf("failed to remove %s: %v", relPath, err)
		}
	}

	sig := &object.Signature{
		Name:  "Test",
		Email: "test@example.com",
		When:  when,
	}
	opts := &git.CommitOptions{
		Author:    sig,
		Committer: sig,
	}
	if len(parents) > 0 {
		opts.Parents = parents
	}

	hash, err := wt.Commit(msg, opts)
	if err != nil {
		t.Fatalf("failed to commit %q: %v", msg, err)
	}
	return hash
}

func setBranchRef(t *testing.T, repo *git.Repository, name string, hash plumbing.Hash) {
	t.Helper()
	ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)
	if err := repo.Storer.SetReference(ref); err != nil {
		t.Fatalf("failed to set branch %q: %v", name, err)
	}
}

func checkoutBranch(t *testing.T, repo *git.Repository, name string) {
	t.Helper()
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	if err := wt.Checkout(&git.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName(name),
	}); err != nil {
		t.Fatalf("failed to checkout branch %q: %v", name, err)
	}
}

func normalizeDiffs(diffs []model.FileDiff) []model.FileDiff {
	out := make([]model.FileDiff, len(diffs))
	copy(out, diffs)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Added != out[j].Added {
			return out[i].Added < out[j].Added
		}
		if out[i].Deleted != out[j].Deleted {
			return out[i].Deleted < out[j].Deleted
		}
		return !out[i].IsBinary && out[j].IsBinary
	})
	return out
}

func TestWalkCommitHistoryStream_MergeDiamondAndFlags(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	baseTime := time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC)

	// Build diamond:
	//   base -> main1
	//   base -> feat1
	//   (main1, feat1) -> merge
	base := commitFilesAt(t, repo, dir, map[string][]byte{
		"base.txt": []byte("base\n"),
	}, nil, "base", baseTime)

	headRef, err := repo.Head()
	if err != nil {
		t.Fatalf("failed to read HEAD: %v", err)
	}
	mainBranch := headRef.Name().Short()
	setBranchRef(t, repo, "feature", base)

	main1 := commitFilesAt(t, repo, dir, map[string][]byte{
		"main.txt": []byte("main1\n"),
	}, nil, "main1", baseTime.Add(1*time.Hour))

	checkoutBranch(t, repo, "feature")
	feat1 := commitFilesAt(t, repo, dir, map[string][]byte{
		"feat.txt": []byte("feat1\n"),
	}, nil, "feat1", baseTime.Add(2*time.Hour))

	checkoutBranch(t, repo, mainBranch)
	merge := commitFilesAt(t, repo, dir, map[string][]byte{
		"feat.txt":  []byte("feat1\n"),
		"merge.txt": []byte("merged\n"),
	}, nil, "merge", baseTime.Add(3*time.Hour), main1, feat1)

	tests := []struct {
		name           string
		opts           ChurnWalkOptions
		wantOrder      []string
		checkMergeDiff bool
	}{
		{
			name: "FirstParent follows only parent 0",
			opts: ChurnWalkOptions{
				FirstParent: true,
			},
			wantOrder:      []string{merge.String(), main1.String(), base.String()},
			checkMergeDiff: true,
		},
		{
			name:           "AllParentsWithMerges visits diamond without duplicates",
			opts:           ChurnWalkOptions{},
			wantOrder:      []string{merge.String(), main1.String(), feat1.String(), base.String()},
			checkMergeDiff: true,
		},
		{
			name: "NoMerges skips merge commit while visiting both parents",
			opts: ChurnWalkOptions{
				NoMerges: true,
			},
			wantOrder: []string{main1.String(), feat1.String(), base.String()},
		},
		{
			name: "FirstParent and NoMerges skips merge and follows parent 0",
			opts: ChurnWalkOptions{
				FirstParent: true,
				NoMerges:    true,
			},
			wantOrder: []string{main1.String(), base.String()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			diffsByCommit := make(map[string][]model.FileDiff)

			err := WalkCommitHistoryStream(repo, tt.opts, nil, func(c *object.Commit, ds []model.FileDiff) error {
				h := c.Hash.String()
				visited = append(visited, h)
				diffsByCommit[h] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream failed: %v", err)
			}

			if !reflect.DeepEqual(visited, tt.wantOrder) {
				t.Fatalf("visited = %v, want %v", visited, tt.wantOrder)
			}

			if tt.checkMergeDiff {
				// Merge commit is diffed against parent 0 (main1), so feat.txt and merge.txt appear as added.
				wantMergeDiffs := []model.FileDiff{
					{Path: "feat.txt", Added: 1, Deleted: 0, IsBinary: false},
					{Path: "merge.txt", Added: 1, Deleted: 0, IsBinary: false},
				}
				if !reflect.DeepEqual(diffsByCommit[merge.String()], wantMergeDiffs) {
					t.Errorf("merge diffs = %+v, want %+v", diffsByCommit[merge.String()], wantMergeDiffs)
				}
			}
		})
	}
}

func TestWalkCommitHistoryStream_CommitRangeVariantsAndAncestors(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	baseTime := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC)

	// Topology:
	//   base -> main1 -> main2
	//   base -> feat1 -> feat2
	//   (main1, feat1) -> merge
	//   (main2, feat2) -> tip (HEAD on main branch)
	// Using merge..tip ensures collectAncestors traverses both parents of merge (main1 and feat1)
	// even though tip reaches them via main2 and feat2 rather than through merge.
	base := commitFilesAt(t, repo, dir, map[string][]byte{"base.txt": []byte("base\n")}, nil, "base", baseTime)

	headRef, err := repo.Head()
	if err != nil {
		t.Fatalf("failed to read HEAD: %v", err)
	}
	mainBranch := headRef.Name().Short()
	setBranchRef(t, repo, "feature", base)

	main1 := commitFilesAt(t, repo, dir, map[string][]byte{"main1.txt": []byte("m1\n")}, nil, "main1", baseTime.Add(1*time.Hour))

	checkoutBranch(t, repo, "feature")
	feat1 := commitFilesAt(t, repo, dir, map[string][]byte{"feat1.txt": []byte("f1\n")}, nil, "feat1", baseTime.Add(2*time.Hour))

	// Create merge commit (parents: main1, feat1) on a temporary branch so feature stays at feat1
	setBranchRef(t, repo, "merge-tmp", feat1)
	checkoutBranch(t, repo, "merge-tmp")
	merge := commitFilesAt(t, repo, dir, map[string][]byte{
		"main1.txt": []byte("m1\n"),
		"merge.txt": []byte("mg\n"),
	}, nil, "merge", baseTime.Add(3*time.Hour), main1, feat1)

	// Advance feature branch cleanly from feat1 to feat2
	checkoutBranch(t, repo, "feature")
	feat2 := commitFilesAt(t, repo, dir, map[string][]byte{"feat2.txt": []byte("f2\n")}, nil, "feat2", baseTime.Add(4*time.Hour), feat1)

	// Advance main branch from main1 to main2
	checkoutBranch(t, repo, mainBranch)
	main2 := commitFilesAt(t, repo, dir, map[string][]byte{"main2.txt": []byte("m2\n")}, nil, "main2", baseTime.Add(5*time.Hour), main1)

	// Create tip commit on main branch with parents (main2, feat2)
	tip := commitFilesAt(t, repo, dir, map[string][]byte{
		"feat1.txt": []byte("f1\n"),
		"feat2.txt": []byte("f2\n"),
		"tip.txt":   []byte("tip\n"),
	}, nil, "tip", baseTime.Add(6*time.Hour), main2, feat2)

	if _, err := repo.CreateTag("v1.0", feat1, nil); err != nil {
		t.Fatalf("failed to create tag v1.0: %v", err)
	}
	setBranchRef(t, repo, "topic", feat2)

	// Verify range variants
	tests := []struct {
		name        string
		commitRange string
		wantSet     []string
	}{
		{
			name:        "from.. defaults toRef to HEAD",
			commitRange: main1.String() + "..",
			wantSet:     []string{tip.String(), main2.String(), feat2.String(), feat1.String()},
		},
		{
			name:        "..to walks all ancestors of to",
			commitRange: ".." + feat2.String(),
			wantSet:     []string{feat2.String(), feat1.String(), base.String()},
		},
		{
			name:        "single commit hash",
			commitRange: feat1.String(),
			wantSet:     []string{feat1.String(), base.String()},
		},
		{
			name:        "single branch ref",
			commitRange: "topic",
			wantSet:     []string{feat2.String(), feat1.String(), base.String()},
		},
		{
			name:        "single tag ref",
			commitRange: "v1.0",
			wantSet:     []string{feat1.String(), base.String()},
		},
		{
			name:        "multi-parent from excludes all reachable ancestors",
			commitRange: merge.String() + ".." + tip.String(),
			wantSet:     []string{tip.String(), main2.String(), feat2.String()},
		},
		{
			name:        "whitespace around range is trimmed",
			commitRange: "  " + main1.String() + " .. " + main2.String() + "  ",
			wantSet:     []string{main2.String()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
				CommitRange: tt.commitRange,
			}, nil, func(c *object.Commit, ds []model.FileDiff) error {
				visited = append(visited, c.Hash.String())
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(%q) failed: %v", tt.commitRange, err)
			}

			gotSorted := append([]string(nil), visited...)
			wantSorted := append([]string(nil), tt.wantSet...)
			sort.Strings(gotSorted)
			sort.Strings(wantSorted)
			if !reflect.DeepEqual(gotSorted, wantSorted) {
				t.Errorf("visited = %v, want %v", visited, tt.wantSet)
			}
		})
	}

	// Error cases
	emptyDir, emptyRepo := createTempGitRepo(t)
	defer os.RemoveAll(emptyDir)

	errTests := []struct {
		name        string
		repo        *git.Repository
		commitRange string
	}{
		{
			name:        "empty repo with empty range",
			repo:        emptyRepo,
			commitRange: "",
		},
		{
			name:        "empty repo with from.. defaulting to missing HEAD",
			repo:        emptyRepo,
			commitRange: "deadbeef..",
		},
		{
			name:        "nonexistent single ref",
			repo:        repo,
			commitRange: "nonexistent-ref-xyz",
		},
		{
			name:        "invalid..HEAD",
			repo:        repo,
			commitRange: "nonexistent-from..HEAD",
		},
		{
			name:        "HEAD..invalid",
			repo:        repo,
			commitRange: "HEAD..nonexistent-to",
		},
		{
			name:        "ambiguous triple-dot-like range with two separators",
			repo:        repo,
			commitRange: "HEAD..HEAD..HEAD",
		},
	}

	for _, tt := range errTests {
		t.Run("error/"+tt.name, func(t *testing.T) {
			err := WalkCommitHistoryStream(tt.repo, ChurnWalkOptions{
				CommitRange: tt.commitRange,
			}, nil, func(c *object.Commit, ds []model.FileDiff) error {
				t.Errorf("consumer should not be called on error")
				return nil
			})
			if err == nil {
				t.Fatalf("expected error for commitRange %q, got nil", tt.commitRange)
			}
			var exitErr *model.ExitCodeError
			if !errors.As(err, &exitErr) || exitErr.Code != 1 {
				t.Errorf("expected ExitCodeError with code 1, got %T: %v", err, err)
			}
		})
	}
}

func TestWalkCommitHistoryStream_DateFilterBoundaries(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	t1 := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 3, 10, 0, 0, 0, time.UTC)
	beforeT0 := t0.Add(-1 * time.Second)

	c0 := commitFilesAt(t, repo, dir, map[string][]byte{"f0.txt": []byte("0\n")}, nil, "c0", t0)
	c1 := commitFilesAt(t, repo, dir, map[string][]byte{"f1.txt": []byte("1\n")}, nil, "c1", t1)
	c2 := commitFilesAt(t, repo, dir, map[string][]byte{"f2.txt": []byte("2\n")}, nil, "c2", t2)

	tests := []struct {
		name      string
		since     *time.Time
		until     *time.Time
		wantOrder []string
	}{
		{
			name:      "Until only with exact match on t1 includes c1 and c0",
			until:     &t1,
			wantOrder: []string{c1.String(), c0.String()},
		},
		{
			name:      "Until strictly before t0 excludes all commits",
			until:     &beforeT0,
			wantOrder: nil,
		},
		{
			name:      "Since only with exact match on t1 includes c2 and c1",
			since:     &t1,
			wantOrder: []string{c2.String(), c1.String()},
		},
		{
			name:      "Since and Until equal to t1 includes only c1",
			since:     &t1,
			until:     &t1,
			wantOrder: []string{c1.String()},
		},
		{
			name:      "Since t0 and Until t1 includes c1 and c0",
			since:     &t0,
			until:     &t1,
			wantOrder: []string{c1.String(), c0.String()},
		},
		{
			name:      "Since after Until yields no commits",
			since:     &t2,
			until:     &t0,
			wantOrder: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
				Since: tt.since,
				Until: tt.until,
			}, nil, func(c *object.Commit, ds []model.FileDiff) error {
				visited = append(visited, c.Hash.String())
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream failed: %v", err)
			}
			if !reflect.DeepEqual(visited, tt.wantOrder) {
				t.Errorf("visited = %v, want %v", visited, tt.wantOrder)
			}
		})
	}
}

func TestWalkCommitHistoryStream_ConsumerError(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	_ = addCommit(t, repo, dir, "f1.txt", []byte("1\n"), "c1")
	_ = addCommit(t, repo, dir, "f2.txt", []byte("2\n"), "c2")
	h3 := addCommit(t, repo, dir, "f3.txt", []byte("3\n"), "c3")

	sentinelErr := errors.New("stop walking")
	var called []string

	err := WalkCommitHistoryStream(repo, ChurnWalkOptions{}, nil, func(c *object.Commit, ds []model.FileDiff) error {
		called = append(called, c.Hash.String())
		return sentinelErr
	})

	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected error wrapping %v, got %v", sentinelErr, err)
	}
	if !reflect.DeepEqual(called, []string{h3.String()}) {
		t.Errorf("expected consumer to be called only for %s, got %v", h3.String(), called)
	}
}

func TestWalkCommitHistoryStream_DiffPatterns(t *testing.T) {
	t.Run("FileDeletion", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)
		when := time.Date(2025, 4, 1, 10, 0, 0, 0, time.UTC)

		_ = commitFilesAt(t, repo, dir, map[string][]byte{
			"docs/old.txt":  []byte("line1\nline2\nline3\n"),
			"docs/keep.txt": []byte("keep\n"),
		}, nil, "add files", when)
		c2 := commitFilesAt(t, repo, dir, nil, []string{"docs/old.txt"}, "delete old", when.Add(time.Minute))

		// Normal mode
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(repo, ChurnWalkOptions{}, nil, func(c *object.Commit, ds []model.FileDiff) error {
			diffsByCommit[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC2 := []model.FileDiff{
			{Path: "docs/old.txt", Added: 0, Deleted: 3, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2.String()], wantC2) {
			t.Errorf("delete commit diffs = %+v, want %+v", diffsByCommit[c2.String()], wantC2)
		}

		// Fast mode should preserve the deleted file path (fromPath) with zero counts
		fastDiffs := make(map[string][]model.FileDiff)
		err = WalkCommitHistoryStream(repo, ChurnWalkOptions{Fast: true}, nil, func(c *object.Commit, ds []model.FileDiff) error {
			fastDiffs[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (Fast) failed: %v", err)
		}

		wantFastC2 := []model.FileDiff{
			{Path: "docs/old.txt", Added: 0, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(fastDiffs[c2.String()], wantFastC2) {
			t.Errorf("fast delete commit diffs = %+v, want %+v", fastDiffs[c2.String()], wantFastC2)
		}
	})

	t.Run("FileRenameOrMove", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)
		when := time.Date(2025, 4, 2, 10, 0, 0, 0, time.UTC)

		content := []byte("alpha\nbeta\ngamma\ndelta\n")
		_ = commitFilesAt(t, repo, dir, map[string][]byte{
			"old/path.txt": content,
		}, nil, "add original", when)
		c2 := commitFilesAt(t, repo, dir, map[string][]byte{
			"new/path.txt": content,
		}, []string{"old/path.txt"}, "move file", when.Add(time.Minute))

		// Note: go-git's object.DiffTree calls DiffTreeWithOptions with opts == nil, which disables
		// rename detection. Therefore, an identical-content move is emitted as a separate Delete
		// ("old/path.txt") and Insert ("new/path.txt"), not as a single rename FilePatch where
		// from != nil && to != nil && from.Path() != to.Path().
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(repo, ChurnWalkOptions{}, nil, func(c *object.Commit, ds []model.FileDiff) error {
			diffsByCommit[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC2 := []model.FileDiff{
			{Path: "new/path.txt", Added: 4, Deleted: 0, IsBinary: false},
			{Path: "old/path.txt", Added: 0, Deleted: 4, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2.String()], wantC2) {
			t.Errorf("move commit diffs = %+v, want %+v", diffsByCommit[c2.String()], wantC2)
		}

		// Verify PathFilter targeting only old/ or only new/ selects only the matching side.
		oldOnly := filter.NewPathFilter("old/", nil)
		var oldDiffs []model.FileDiff
		err = WalkCommitHistoryStream(repo, ChurnWalkOptions{CommitRange: c2.String(), MaxCount: 1}, oldOnly, func(c *object.Commit, ds []model.FileDiff) error {
			oldDiffs = append(oldDiffs, normalizeDiffs(ds)...)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (old/ filter) failed: %v", err)
		}
		wantOld := []model.FileDiff{{Path: "old/path.txt", Added: 0, Deleted: 4, IsBinary: false}}
		if !reflect.DeepEqual(oldDiffs, wantOld) {
			t.Errorf("old/ filtered diffs = %+v, want %+v", oldDiffs, wantOld)
		}

		newOnly := filter.NewPathFilter("new/", nil)
		var newDiffs []model.FileDiff
		err = WalkCommitHistoryStream(repo, ChurnWalkOptions{CommitRange: c2.String(), MaxCount: 1}, newOnly, func(c *object.Commit, ds []model.FileDiff) error {
			newDiffs = append(newDiffs, normalizeDiffs(ds)...)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (new/ filter) failed: %v", err)
		}
		wantNew := []model.FileDiff{{Path: "new/path.txt", Added: 4, Deleted: 0, IsBinary: false}}
		if !reflect.DeepEqual(newDiffs, wantNew) {
			t.Errorf("new/ filtered diffs = %+v, want %+v", newDiffs, wantNew)
		}
	})

	t.Run("PathFilterOnRootAndSubsequentCommits", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)
		when := time.Date(2025, 4, 3, 10, 0, 0, 0, time.UTC)

		c1 := commitFilesAt(t, repo, dir, map[string][]byte{
			"src/main.go":       []byte("package main\n"),
			"src/vendor/lib.go": []byte("package lib\n"),
			"docs/readme.md":    []byte("# title\n"),
		}, nil, "root", when)
		c2 := commitFilesAt(t, repo, dir, map[string][]byte{
			"src/main.go":       []byte("package main\n\nfunc main() {}\n"),
			"src/vendor/lib.go": []byte("package lib\n// updated\n"),
			"docs/readme.md":    []byte("# title\nmore\n"),
		}, nil, "update all", when.Add(time.Minute))
		// Commit 3 only touches docs/readme.md; ShouldProcessChange returns false for all changes.
		_ = commitFilesAt(t, repo, dir, map[string][]byte{
			"docs/readme.md": []byte("# title\nmore\nend\n"),
		}, nil, "docs only", when.Add(2*time.Minute))

		pf := filter.NewPathFilter("src/", []string{"src/vendor/**"})

		// Normal mode
		var visited []string
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(repo, ChurnWalkOptions{}, pf, func(c *object.Commit, ds []model.FileDiff) error {
			visited = append(visited, c.Hash.String())
			diffsByCommit[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantVisited := []string{c2.String(), c1.String()}
		if !reflect.DeepEqual(visited, wantVisited) {
			t.Fatalf("visited = %v, want %v", visited, wantVisited)
		}
		if want := []model.FileDiff{{Path: "src/main.go", Added: 2, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[c2.String()], want) {
			t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2.String()], want)
		}
		if want := []model.FileDiff{{Path: "src/main.go", Added: 1, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[c1.String()], want) {
			t.Errorf("c1 (root) diffs = %+v, want %+v", diffsByCommit[c1.String()], want)
		}

		// Fast mode with PathFilter on root and subsequent commits
		var fastVisited []string
		fastDiffs := make(map[string][]model.FileDiff)
		err = WalkCommitHistoryStream(repo, ChurnWalkOptions{Fast: true}, pf, func(c *object.Commit, ds []model.FileDiff) error {
			fastVisited = append(fastVisited, c.Hash.String())
			fastDiffs[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (Fast + PathFilter) failed: %v", err)
		}
		if !reflect.DeepEqual(fastVisited, wantVisited) {
			t.Fatalf("fast visited = %v, want %v", fastVisited, wantVisited)
		}
		for _, h := range wantVisited {
			want := []model.FileDiff{{Path: "src/main.go", Added: 0, Deleted: 0}}
			if !reflect.DeepEqual(fastDiffs[h], want) {
				t.Errorf("fast diffs for %s = %+v, want %+v", h, fastDiffs[h], want)
			}
		}
	})

	t.Run("BinaryFilesRootAndSubsequent", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)
		when := time.Date(2025, 4, 4, 10, 0, 0, 0, time.UTC)

		c1 := commitFilesAt(t, repo, dir, map[string][]byte{
			"assets/img.bin": {0x00, 0x01, 0x02, 0x03},
			"src/app.txt":    []byte("a\nb\n"),
		}, nil, "root binary and text", when)
		c2 := commitFilesAt(t, repo, dir, map[string][]byte{
			"assets/img.bin": {0x00, 0x01, 0xFF, 0xFE, 0x04},
			"src/app.txt":    []byte("a\nb\nc\n"),
		}, nil, "update binary and text", when.Add(time.Minute))

		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(repo, ChurnWalkOptions{}, nil, func(c *object.Commit, ds []model.FileDiff) error {
			diffsByCommit[c.Hash.String()] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC1 := []model.FileDiff{
			{Path: "assets/img.bin", Added: 0, Deleted: 0, IsBinary: true},
			{Path: "src/app.txt", Added: 2, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c1.String()], wantC1) {
			t.Errorf("root diffs = %+v, want %+v", diffsByCommit[c1.String()], wantC1)
		}

		wantC2 := []model.FileDiff{
			{Path: "assets/img.bin", Added: 0, Deleted: 0, IsBinary: true},
			{Path: "src/app.txt", Added: 1, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2.String()], wantC2) {
			t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2.String()], wantC2)
		}
	})

	t.Run("WorkersConsistency", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)
		when := time.Date(2025, 4, 5, 10, 0, 0, 0, time.UTC)

		initial := map[string][]byte{
			"dir/blob.bin": {0x00, 0x10, 0x20},
		}
		updated := map[string][]byte{
			"dir/blob.bin": {0x00, 0x10, 0xFF, 0xAA},
			"dir/f10.txt":  []byte("new1\nnew2\n"),
		}
		for i := 0; i < 10; i++ {
			name := filepath.ToSlash(filepath.Join("dir", fmt.Sprintf("f%d.txt", i)))
			initial[name] = []byte("line1\nline2\n")
			if i < 8 {
				updated[name] = []byte("line1\nline2-mod\nline3\n")
			}
		}

		c1 := commitFilesAt(t, repo, dir, initial, nil, "initial batch", when)
		c2 := commitFilesAt(t, repo, dir, updated, []string{"dir/f9.txt"}, "update batch", when.Add(time.Minute))

		wantC1 := []model.FileDiff{
			{Path: "dir/blob.bin", Added: 0, Deleted: 0, IsBinary: true},
		}
		for i := 0; i < 10; i++ {
			wantC1 = append(wantC1, model.FileDiff{
				Path:  filepath.ToSlash(filepath.Join("dir", fmt.Sprintf("f%d.txt", i))),
				Added: 2,
			})
		}
		wantC1 = normalizeDiffs(wantC1)

		wantC2 := []model.FileDiff{
			{Path: "dir/blob.bin", Added: 0, Deleted: 0, IsBinary: true},
			{Path: "dir/f10.txt", Added: 2},
			{Path: "dir/f9.txt", Deleted: 2},
		}
		for i := 0; i < 8; i++ {
			wantC2 = append(wantC2, model.FileDiff{
				Path:    filepath.ToSlash(filepath.Join("dir", fmt.Sprintf("f%d.txt", i))),
				Added:   2,
				Deleted: 1,
			})
		}
		wantC2 = normalizeDiffs(wantC2)

		collect := func(workers int) map[string][]model.FileDiff {
			t.Helper()
			out := make(map[string][]model.FileDiff)
			err := WalkCommitHistoryStream(repo, ChurnWalkOptions{
				Workers: workers,
			}, nil, func(c *object.Commit, ds []model.FileDiff) error {
				out[c.Hash.String()] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(Workers=%d) failed: %v", workers, err)
			}
			return out
		}

		res0 := collect(0)
		res1 := collect(1)
		res4 := collect(4)

		if len(res1) != 2 {
			t.Fatalf("expected 2 commits in Workers=1 result, got %d", len(res1))
		}
		if !reflect.DeepEqual(res1[c1.String()], wantC1) {
			t.Errorf("Workers=1 c1 diffs mismatch:\ngot:  %+v\nwant: %+v", res1[c1.String()], wantC1)
		}
		if !reflect.DeepEqual(res1[c2.String()], wantC2) {
			t.Errorf("Workers=1 c2 diffs mismatch:\ngot:  %+v\nwant: %+v", res1[c2.String()], wantC2)
		}
		if !reflect.DeepEqual(res0, res1) {
			t.Errorf("Workers=0 differs from Workers=1:\n0: %+v\n1: %+v", res0, res1)
		}
		if !reflect.DeepEqual(res1, res4) {
			t.Errorf("Workers=1 differs from Workers=4:\n1: %+v\n4: %+v", res1, res4)
		}
	})
}
