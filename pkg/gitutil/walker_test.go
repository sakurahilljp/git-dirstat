package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func commitFilesAtCLI(
	t *testing.T,
	dir string,
	files map[string][]byte,
	deletes []string,
	msg string,
	when time.Time,
	parents ...string,
) string {
	t.Helper()

	for relPath, content := range files {
		fullPath := filepath.Join(dir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatalf("failed to mkdir for %s: %v", relPath, err)
		}
		if err := os.WriteFile(fullPath, content, 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", relPath, err)
		}
		runTestGit(t, dir, "add", "--", relPath)
	}
	for _, relPath := range deletes {
		runTestGit(t, dir, "rm", "-f", "--", relPath)
	}

	tree := runTestGit(t, dir, "write-tree")
	ctArgs := []string{"commit-tree", tree}
	if len(parents) > 0 {
		for _, p := range parents {
			ctArgs = append(ctArgs, "-p", p)
		}
	} else if head := tryRevParseHEAD(dir); head != "" {
		ctArgs = append(ctArgs, "-p", head)
	}
	ctArgs = append(ctArgs, "-m", msg)

	ts := strconv.FormatInt(when.Unix(), 10) + " +0000"
	hash := runTestGitWithEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=" + ts,
		"GIT_COMMITTER_DATE=" + ts,
	}, ctArgs...)
	runTestGit(t, dir, "update-ref", "HEAD", hash)
	return hash
}

func setBranchRefCLI(t *testing.T, dir, name, hash string) {
	t.Helper()
	runTestGit(t, dir, "update-ref", "refs/heads/"+name, hash)
}

func checkoutBranchCLI(t *testing.T, dir, name string) {
	t.Helper()
	runTestGit(t, dir, "checkout", "-f", name)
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

func TestWalkCommitHistoryStream_Basic(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	h1 := commitTestFile(t, dir, "a/file1.go", []byte("line1\nline2\n"), "commit 1")
	h2 := commitTestFile(t, dir, "b/file2.go", []byte("hello\n"), "commit 2")
	h3 := commitTestFile(t, dir, "a/file1.go", []byte("line1\nline2\nline3\n"), "commit 3")

	var visitedCommits []string
	var allDiffs []model.FileDiff

	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		NoMerges: true,
	}, nil, func(commitHash string, diffs []model.FileDiff) error {
		visitedCommits = append(visitedCommits, commitHash)
		allDiffs = append(allDiffs, diffs...)
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	if len(visitedCommits) != 3 {
		t.Fatalf("expected 3 commits, got %d", len(visitedCommits))
	}
	if visitedCommits[0] != h3 || visitedCommits[1] != h2 || visitedCommits[2] != h1 {
		t.Errorf("unexpected commit visit order: %v", visitedCommits)
	}

	totalAdded := 0
	for _, d := range allDiffs {
		totalAdded += d.Added
	}
	if totalAdded != 4 {
		t.Errorf("expected 4 total added lines, got %d", totalAdded)
	}
}

func TestWalkCommitHistoryStream_FastMode(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "pkg/util.go", []byte("package util\nline2\n"), "c1")
	_ = commitTestFile(t, dir, "pkg/util.go", []byte("package util\nline2\nline3\n"), "c2")

	var diffs []model.FileDiff
	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		Fast: true,
	}, nil, func(commitHash string, ds []model.FileDiff) error {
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
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "f1.txt", []byte("1"), "c1")
	_ = commitTestFile(t, dir, "f2.txt", []byte("2"), "c2")
	_ = commitTestFile(t, dir, "f3.txt", []byte("3"), "c3")

	count := 0
	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		MaxCount: 2,
	}, nil, func(commitHash string, ds []model.FileDiff) error {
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
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "f1.txt", []byte("1"), "c1")

	past := time.Now().Add(-1 * time.Hour)
	future := time.Now().Add(1 * time.Hour)

	count := 0
	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		Since: &future,
	}, nil, func(commitHash string, ds []model.FileDiff) error {
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 commits for future Since, got %d", count)
	}

	count = 0
	err = WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		Since: &past,
	}, nil, func(commitHash string, ds []model.FileDiff) error {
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
	t.Parallel()
	dir := initTestGitRepo(t)
	h1 := commitTestFile(t, dir, "f1.txt", []byte("1"), "c1")
	h2 := commitTestFile(t, dir, "f2.txt", []byte("2"), "c2")
	h3 := commitTestFile(t, dir, "f3.txt", []byte("3"), "c3")

	rangeStr := h1 + ".." + h3
	var visited []string
	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{
		CommitRange: rangeStr,
	}, nil, func(commitHash string, ds []model.FileDiff) error {
		visited = append(visited, commitHash)
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream failed: %v", err)
	}

	if len(visited) != 2 {
		t.Fatalf("expected 2 commits in range, got %d: %v", len(visited), visited)
	}
	if visited[0] != h3 || visited[1] != h2 {
		t.Errorf("unexpected commits: %v", visited)
	}
}

func TestWalkCommitHistoryStream_MergeDiamondAndFlags(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	baseTime := time.Date(2025, 2, 1, 10, 0, 0, 0, time.UTC)

	// Build diamond:
	//   base (10:00) -> main1 (11:00)
	//   base (10:00) -> feat1 (12:00)
	//   (main1, feat1) -> merge (13:00)
	base := commitFilesAtCLI(t, dir, map[string][]byte{
		"base.txt": []byte("base\n"),
	}, nil, "base", baseTime)

	mainBranch := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
	setBranchRefCLI(t, dir, "feature", base)

	main1 := commitFilesAtCLI(t, dir, map[string][]byte{
		"main.txt": []byte("main1\n"),
	}, nil, "main1", baseTime.Add(1*time.Hour))

	checkoutBranchCLI(t, dir, "feature")
	feat1 := commitFilesAtCLI(t, dir, map[string][]byte{
		"feat.txt": []byte("feat1\n"),
	}, nil, "feat1", baseTime.Add(2*time.Hour))

	checkoutBranchCLI(t, dir, mainBranch)
	merge := commitFilesAtCLI(t, dir, map[string][]byte{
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
			wantOrder:      []string{merge, main1, base},
			checkMergeDiff: true,
		},
		{
			name:           "AllParentsWithMerges visits diamond without duplicates",
			opts:           ChurnWalkOptions{},
			wantOrder:      []string{merge, feat1, main1, base},
			checkMergeDiff: true,
		},
		{
			name: "NoMerges skips merge commit while visiting both parents",
			opts: ChurnWalkOptions{
				NoMerges: true,
			},
			wantOrder: []string{feat1, main1, base},
		},
		{
			name: "FirstParent and NoMerges skips merge and follows parent 0",
			opts: ChurnWalkOptions{
				FirstParent: true,
				NoMerges:    true,
			},
			wantOrder: []string{main1, base},
		},
	}

	repoCtx := testRepoContext(dir)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			diffsByCommit := make(map[string][]model.FileDiff)

			err := WalkCommitHistoryStream(context.Background(), repoCtx, tt.opts, nil, func(commitHash string, ds []model.FileDiff) error {
				visited = append(visited, commitHash)
				diffsByCommit[commitHash] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream failed: %v", err)
			}

			if !reflect.DeepEqual(visited, tt.wantOrder) {
				t.Fatalf("visited = %v, want %v", visited, tt.wantOrder)
			}

			if tt.checkMergeDiff {
				wantMergeDiffs := []model.FileDiff{
					{Path: "feat.txt", Added: 1, Deleted: 0, IsBinary: false},
					{Path: "merge.txt", Added: 1, Deleted: 0, IsBinary: false},
				}
				if !reflect.DeepEqual(diffsByCommit[merge], wantMergeDiffs) {
					t.Errorf("merge diffs = %+v, want %+v", diffsByCommit[merge], wantMergeDiffs)
				}
			}
		})
	}
}

func TestWalkCommitHistoryStream_CommitRangeVariantsAndAncestors(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	baseTime := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC)

	base := commitFilesAtCLI(t, dir, map[string][]byte{"base.txt": []byte("base\n")}, nil, "base", baseTime)
	mainBranch := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
	setBranchRefCLI(t, dir, "feature", base)

	main1 := commitFilesAtCLI(t, dir, map[string][]byte{"main1.txt": []byte("m1\n")}, nil, "main1", baseTime.Add(1*time.Hour))

	checkoutBranchCLI(t, dir, "feature")
	feat1 := commitFilesAtCLI(t, dir, map[string][]byte{"feat1.txt": []byte("f1\n")}, nil, "feat1", baseTime.Add(2*time.Hour))

	setBranchRefCLI(t, dir, "merge-tmp", feat1)
	checkoutBranchCLI(t, dir, "merge-tmp")
	merge := commitFilesAtCLI(t, dir, map[string][]byte{
		"main1.txt": []byte("m1\n"),
		"merge.txt": []byte("mg\n"),
	}, nil, "merge", baseTime.Add(3*time.Hour), main1, feat1)

	checkoutBranchCLI(t, dir, "feature")
	feat2 := commitFilesAtCLI(t, dir, map[string][]byte{"feat2.txt": []byte("f2\n")}, nil, "feat2", baseTime.Add(4*time.Hour), feat1)

	checkoutBranchCLI(t, dir, mainBranch)
	main2 := commitFilesAtCLI(t, dir, map[string][]byte{"main2.txt": []byte("m2\n")}, nil, "main2", baseTime.Add(5*time.Hour), main1)

	tip := commitFilesAtCLI(t, dir, map[string][]byte{
		"feat1.txt": []byte("f1\n"),
		"feat2.txt": []byte("f2\n"),
		"tip.txt":   []byte("tip\n"),
	}, nil, "tip", baseTime.Add(6*time.Hour), main2, feat2)

	runTestGit(t, dir, "tag", "v1.0", feat1)
	setBranchRefCLI(t, dir, "topic", feat2)

	tests := []struct {
		name        string
		commitRange string
		wantSet     []string
	}{
		{
			name:        "from.. defaults toRef to HEAD",
			commitRange: main1 + "..",
			wantSet:     []string{tip, main2, feat2, feat1},
		},
		{
			name:        "..to walks all ancestors of to",
			commitRange: ".." + feat2,
			wantSet:     []string{feat2, feat1, base},
		},
		{
			name:        "single commit hash",
			commitRange: feat1,
			wantSet:     []string{feat1, base},
		},
		{
			name:        "single branch ref",
			commitRange: "topic",
			wantSet:     []string{feat2, feat1, base},
		},
		{
			name:        "single tag ref",
			commitRange: "v1.0",
			wantSet:     []string{feat1, base},
		},
		{
			name:        "multi-parent from excludes all reachable ancestors",
			commitRange: merge + ".." + tip,
			wantSet:     []string{tip, main2, feat2},
		},
		{
			name:        "whitespace around range is trimmed",
			commitRange: "  " + main1 + " .. " + main2 + "  ",
			wantSet:     []string{main2},
		},
	}

	repoCtx := testRepoContext(dir)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{
				CommitRange: tt.commitRange,
			}, nil, func(commitHash string, ds []model.FileDiff) error {
				visited = append(visited, commitHash)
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

	emptyDir := initTestGitRepo(t)
	emptyCtx := testRepoContext(emptyDir)

	errTests := []struct {
		name        string
		repoCtx     *RepositoryContext
		commitRange string
	}{
		{
			name:        "empty repo with empty range",
			repoCtx:     emptyCtx,
			commitRange: "",
		},
		{
			name:        "empty repo with from.. defaulting to missing HEAD",
			repoCtx:     emptyCtx,
			commitRange: "deadbeef..",
		},
		{
			name:        "nonexistent single ref",
			repoCtx:     repoCtx,
			commitRange: "nonexistent-ref-xyz",
		},
		{
			name:        "invalid..HEAD",
			repoCtx:     repoCtx,
			commitRange: "nonexistent-from..HEAD",
		},
		{
			name:        "HEAD..invalid",
			repoCtx:     repoCtx,
			commitRange: "HEAD..nonexistent-to",
		},
		{
			name:        "ambiguous triple-dot-like range with two separators",
			repoCtx:     repoCtx,
			commitRange: "HEAD..HEAD..HEAD",
		},
	}

	for _, tt := range errTests {
		t.Run("error/"+tt.name, func(t *testing.T) {
			err := WalkCommitHistoryStream(context.Background(), tt.repoCtx, ChurnWalkOptions{
				CommitRange: tt.commitRange,
			}, nil, func(commitHash string, ds []model.FileDiff) error {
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
	t.Parallel()
	dir := initTestGitRepo(t)
	t0 := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	t1 := time.Date(2025, 1, 2, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2025, 1, 3, 10, 0, 0, 0, time.UTC)
	beforeT0 := t0.Add(-1 * time.Second)

	c0 := commitFilesAtCLI(t, dir, map[string][]byte{"f0.txt": []byte("0\n")}, nil, "c0", t0)
	c1 := commitFilesAtCLI(t, dir, map[string][]byte{"f1.txt": []byte("1\n")}, nil, "c1", t1)
	_ = commitFilesAtCLI(t, dir, map[string][]byte{"f2.txt": []byte("2\n")}, nil, "c2", t2)

	tests := []struct {
		name      string
		since     *time.Time
		until     *time.Time
		wantOrder []string
	}{
		{
			name:      "Until only with exact match on t1 includes c1 and c0",
			until:     &t1,
			wantOrder: []string{c1, c0},
		},
		{
			name:      "Until strictly before t0 excludes all commits",
			until:     &beforeT0,
			wantOrder: nil,
		},
		{
			name:      "Since only with exact match on t1 includes c2 and c1",
			since:     &t1,
			wantOrder: nil, // filled below with HEAD
		},
		{
			name:      "Since and Until equal to t1 includes only c1",
			since:     &t1,
			until:     &t1,
			wantOrder: []string{c1},
		},
		{
			name:      "Since t0 and Until t1 includes c1 and c0",
			since:     &t0,
			until:     &t1,
			wantOrder: []string{c1, c0},
		},
		{
			name:      "Since after Until yields no commits",
			since:     &t2,
			until:     &t0,
			wantOrder: nil,
		},
	}
	c2 := runTestGit(t, dir, "rev-parse", "HEAD")
	tests[2].wantOrder = []string{c2, c1}

	repoCtx := testRepoContext(dir)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var visited []string
			err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{
				Since: tt.since,
				Until: tt.until,
			}, nil, func(commitHash string, ds []model.FileDiff) error {
				visited = append(visited, commitHash)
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
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "f1.txt", []byte("1\n"), "c1")
	_ = commitTestFile(t, dir, "f2.txt", []byte("2\n"), "c2")
	h3 := commitTestFile(t, dir, "f3.txt", []byte("3\n"), "c3")

	sentinelErr := errors.New("stop walking")
	var called []string

	err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
		called = append(called, commitHash)
		return sentinelErr
	})

	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected error wrapping %v, got %v", sentinelErr, err)
	}
	if !reflect.DeepEqual(called, []string{h3}) {
		t.Errorf("expected consumer to be called only for %s, got %v", h3, called)
	}
}

func TestWalkCommitHistoryStream_DiffPatterns(t *testing.T) {
	t.Parallel()
	t.Run("FileDeletion", func(t *testing.T) {
		dir := initTestGitRepo(t)
		when := time.Date(2025, 4, 1, 10, 0, 0, 0, time.UTC)

		_ = commitFilesAtCLI(t, dir, map[string][]byte{
			"docs/old.txt":  []byte("line1\nline2\nline3\n"),
			"docs/keep.txt": []byte("keep\n"),
		}, nil, "add files", when)
		c2 := commitFilesAtCLI(t, dir, nil, []string{"docs/old.txt"}, "delete old", when.Add(time.Minute))

		repoCtx := testRepoContext(dir)
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC2 := []model.FileDiff{
			{Path: "docs/old.txt", Added: 0, Deleted: 3, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2], wantC2) {
			t.Errorf("delete commit diffs = %+v, want %+v", diffsByCommit[c2], wantC2)
		}

		fastDiffs := make(map[string][]model.FileDiff)
		err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{Fast: true}, nil, func(commitHash string, ds []model.FileDiff) error {
			fastDiffs[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (Fast) failed: %v", err)
		}

		wantFastC2 := []model.FileDiff{
			{Path: "docs/old.txt", Added: 0, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(fastDiffs[c2], wantFastC2) {
			t.Errorf("fast delete commit diffs = %+v, want %+v", fastDiffs[c2], wantFastC2)
		}
	})

	t.Run("FileRenameOrMove", func(t *testing.T) {
		dir := initTestGitRepo(t)
		when := time.Date(2025, 4, 2, 10, 0, 0, 0, time.UTC)

		content := []byte("alpha\nbeta\ngamma\ndelta\n")
		_ = commitFilesAtCLI(t, dir, map[string][]byte{
			"old/path.txt": content,
		}, nil, "add original", when)
		c2 := commitFilesAtCLI(t, dir, map[string][]byte{
			"new/path.txt": content,
		}, []string{"old/path.txt"}, "move file", when.Add(time.Minute))

		repoCtx := testRepoContext(dir)
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC2 := []model.FileDiff{
			{Path: "new/path.txt", Added: 4, Deleted: 0, IsBinary: false},
			{Path: "old/path.txt", Added: 0, Deleted: 4, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2], wantC2) {
			t.Errorf("move commit diffs = %+v, want %+v", diffsByCommit[c2], wantC2)
		}

		oldOnly := filter.NewPathFilter("old/", nil)
		var oldDiffs []model.FileDiff
		err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{CommitRange: c2, MaxCount: 1}, oldOnly, func(commitHash string, ds []model.FileDiff) error {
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
		err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{CommitRange: c2, MaxCount: 1}, newOnly, func(commitHash string, ds []model.FileDiff) error {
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
		dir := initTestGitRepo(t)
		when := time.Date(2025, 4, 3, 10, 0, 0, 0, time.UTC)

		c1 := commitFilesAtCLI(t, dir, map[string][]byte{
			"src/main.go":       []byte("package main\n"),
			"src/vendor/lib.go": []byte("package lib\n"),
			"docs/readme.md":    []byte("# title\n"),
		}, nil, "root", when)
		c2 := commitFilesAtCLI(t, dir, map[string][]byte{
			"src/main.go":       []byte("package main\n\nfunc main() {}\n"),
			"src/vendor/lib.go": []byte("package lib\n// updated\n"),
			"docs/readme.md":    []byte("# title\nmore\n"),
		}, nil, "update all", when.Add(time.Minute))
		_ = commitFilesAtCLI(t, dir, map[string][]byte{
			"docs/readme.md": []byte("# title\nmore\nend\n"),
		}, nil, "docs only", when.Add(2*time.Minute))

		pf := filter.NewPathFilter("src/", []string{"src/vendor/**"})
		repoCtx := testRepoContext(dir)

		var visited []string
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, pf, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantVisited := []string{c2, c1}
		if !reflect.DeepEqual(visited, wantVisited) {
			t.Fatalf("visited = %v, want %v", visited, wantVisited)
		}
		if want := []model.FileDiff{{Path: "src/main.go", Added: 2, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[c2], want) {
			t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2], want)
		}
		if want := []model.FileDiff{{Path: "src/main.go", Added: 1, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[c1], want) {
			t.Errorf("c1 (root) diffs = %+v, want %+v", diffsByCommit[c1], want)
		}

		var fastVisited []string
		fastDiffs := make(map[string][]model.FileDiff)
		err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{Fast: true}, pf, func(commitHash string, ds []model.FileDiff) error {
			fastVisited = append(fastVisited, commitHash)
			fastDiffs[commitHash] = normalizeDiffs(ds)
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
		dir := initTestGitRepo(t)
		when := time.Date(2025, 4, 4, 10, 0, 0, 0, time.UTC)

		c1 := commitFilesAtCLI(t, dir, map[string][]byte{
			"assets/img.bin": {0x00, 0x01, 0x02, 0x03},
			"src/app.txt":    []byte("a\nb\n"),
		}, nil, "root binary and text", when)
		c2 := commitFilesAtCLI(t, dir, map[string][]byte{
			"assets/img.bin": {0x00, 0x01, 0xFF, 0xFE, 0x04},
			"src/app.txt":    []byte("a\nb\nc\n"),
		}, nil, "update binary and text", when.Add(time.Minute))

		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}

		wantC1 := []model.FileDiff{
			{Path: "assets/img.bin", Added: 0, Deleted: 0, IsBinary: true},
			{Path: "src/app.txt", Added: 2, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c1], wantC1) {
			t.Errorf("root diffs = %+v, want %+v", diffsByCommit[c1], wantC1)
		}

		wantC2 := []model.FileDiff{
			{Path: "assets/img.bin", Added: 0, Deleted: 0, IsBinary: true},
			{Path: "src/app.txt", Added: 1, Deleted: 0, IsBinary: false},
		}
		if !reflect.DeepEqual(diffsByCommit[c2], wantC2) {
			t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2], wantC2)
		}
	})

	t.Run("LargeBatchDeterminism", func(t *testing.T) {
		dir := initTestGitRepo(t)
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

		c1 := commitFilesAtCLI(t, dir, initial, nil, "initial batch", when)
		c2 := commitFilesAtCLI(t, dir, updated, []string{"dir/f9.txt"}, "update batch", when.Add(time.Minute))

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

		repoCtx := testRepoContext(dir)
		collect := func() map[string][]model.FileDiff {
			t.Helper()
			out := make(map[string][]model.FileDiff)
			err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
				out[commitHash] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream failed: %v", err)
			}
			return out
		}

		res1 := collect()
		res2 := collect()

		if len(res1) != 2 {
			t.Fatalf("expected 2 commits, got %d", len(res1))
		}
		if !reflect.DeepEqual(res1[c1], wantC1) {
			t.Errorf("c1 diffs mismatch:\ngot:  %+v\nwant: %+v", res1[c1], wantC1)
		}
		if !reflect.DeepEqual(res1[c2], wantC2) {
			t.Errorf("c2 diffs mismatch:\ngot:  %+v\nwant: %+v", res1[c2], wantC2)
		}
		if !reflect.DeepEqual(res1, res2) {
			t.Errorf("results not deterministic:\n1: %+v\n2: %+v", res1, res2)
		}
	})
}

func TestWalkCommitHistoryStream_WorktreeBareAndGitDir(t *testing.T) {
	t.Parallel()
	mainDir := initTestGitRepo(t)
	c1 := commitTestFile(t, mainDir, "a.txt", []byte("one\ntwo\n"), "c1")
	c2 := commitTestFile(t, mainDir, "b.txt", []byte("three\n"), "c2")

	bareDir := filepath.Join(t.TempDir(), "bare.git")
	runTestGit(t, "", "clone", "--bare", mainDir, bareDir)
	wtDir := addTestWorktree(t, mainDir, "wt-churn", c2)
	dotGitDir := filepath.Join(mainDir, ".git")

	for _, tc := range []struct {
		name string
		path string
	}{
		{"worktree", wtDir},
		{"bare", bareDir},
		{"dotgit", dotGitDir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoCtx, err := OpenRepository(context.Background(), tc.path)
			if err != nil {
				t.Fatalf("OpenRepository(%s): %v", tc.path, err)
			}

			var visited []string
			diffsByCommit := make(map[string][]model.FileDiff)
			err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
				visited = append(visited, commitHash)
				diffsByCommit[commitHash] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(%s): %v", tc.name, err)
			}
			wantOrder := []string{c2, c1}
			if !reflect.DeepEqual(visited, wantOrder) {
				t.Fatalf("visited = %v, want %v", visited, wantOrder)
			}
			if want := []model.FileDiff{{Path: "b.txt", Added: 1}}; !reflect.DeepEqual(diffsByCommit[c2], want) {
				t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2], want)
			}
		})
	}
}

func TestWalkCommitHistoryStream_GitPre231Fallback(t *testing.T) {
	dir := initTestGitRepo(t)
	baseTime := time.Date(2025, 5, 1, 10, 0, 0, 0, time.UTC)

	base := commitFilesAtCLI(t, dir, map[string][]byte{"base.txt": []byte("base\n")}, nil, "base", baseTime)
	mainBranch := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
	setBranchRefCLI(t, dir, "feat", base)

	main1 := commitFilesAtCLI(t, dir, map[string][]byte{"main.txt": []byte("m1\n")}, nil, "main1", baseTime.Add(1*time.Hour))
	checkoutBranchCLI(t, dir, "feat")
	feat1 := commitFilesAtCLI(t, dir, map[string][]byte{"feat.txt": []byte("f1\n")}, nil, "feat1", baseTime.Add(2*time.Hour))
	checkoutBranchCLI(t, dir, mainBranch)
	mergeDiamond := commitFilesAtCLI(t, dir, map[string][]byte{
		"feat.txt":  []byte("f1\n"),
		"merge.txt": []byte("mg\n"),
	}, nil, "merge diamond", baseTime.Add(3*time.Hour), main1, feat1)

	installFakeGitRejectingDiffMerges(t)
	repoCtx := testRepoContext(dir)

	t.Run("diamond merge emitted once with parent-1 diff", func(t *testing.T) {
		var visited []string
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream fallback failed: %v", err)
		}
		wantOrder := []string{mergeDiamond, feat1, main1, base}
		if !reflect.DeepEqual(visited, wantOrder) {
			t.Fatalf("visited = %v, want %v", visited, wantOrder)
		}
		wantMerge := []model.FileDiff{
			{Path: "feat.txt", Added: 1},
			{Path: "merge.txt", Added: 1},
		}
		if !reflect.DeepEqual(diffsByCommit[mergeDiamond], wantMerge) {
			t.Errorf("merge diffs = %+v, want %+v", diffsByCommit[mergeDiamond], wantMerge)
		}
	})

	t.Run("max count and fast mode work under fallback", func(t *testing.T) {
		var visited []string
		var gotDiffs []model.FileDiff
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{
			MaxCount: 2,
			Fast:     true,
		}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			gotDiffs = append(gotDiffs, ds...)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream fallback (MaxCount+Fast) failed: %v", err)
		}
		wantOrder := []string{mergeDiamond, feat1}
		if !reflect.DeepEqual(visited, wantOrder) {
			t.Fatalf("visited = %v, want %v", visited, wantOrder)
		}
		for _, d := range gotDiffs {
			if d.Added != 0 || d.Deleted != 0 {
				t.Errorf("expected zero counts in fast mode, got %+v", d)
			}
		}
	})

	t.Run("merge -s ours is not emitted from parent 2 under diff-tree fallback", func(t *testing.T) {
		oursDir := initTestGitRepo(t)
		t0 := time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)
		oursBase := commitFilesAtCLI(t, oursDir, map[string][]byte{"b.txt": []byte("b\n")}, nil, "base", t0)
		mainBr := runTestGit(t, oursDir, "symbolic-ref", "--short", "HEAD")
		setBranchRefCLI(t, oursDir, "side", oursBase)

		p1 := commitFilesAtCLI(t, oursDir, map[string][]byte{"main.txt": []byte("m\n")}, nil, "p1", t0.Add(time.Hour))
		checkoutBranchCLI(t, oursDir, "side")
		p2 := commitFilesAtCLI(t, oursDir, map[string][]byte{"side.txt": []byte("s\n")}, nil, "p2", t0.Add(2*time.Hour))
		checkoutBranchCLI(t, oursDir, mainBr)
		// -s ours merge: identical tree to p1 (0 diffs vs parent 1, non-empty diff vs parent 2).
		runTestGitWithEnv(t, oursDir, []string{
			"GIT_AUTHOR_DATE=1748782800 +0000",
			"GIT_COMMITTER_DATE=1748782800 +0000",
		}, "merge", "--no-ff", "-s", "ours", "side", "-m", "merge ours")
		mergeOurs := runTestGit(t, oursDir, "rev-parse", "HEAD")

		var visited []string
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(oursDir), ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream (-s ours) failed: %v", err)
		}
		for _, h := range visited {
			if h == mergeOurs {
				t.Fatalf("merge -s ours (%s) should have 0 diffs vs parent 1 and must not be emitted; visited=%v", mergeOurs, visited)
			}
		}
		want := []string{p2, p1, oursBase}
		if !reflect.DeepEqual(visited, want) {
			t.Errorf("visited = %v, want %v", visited, want)
		}
	})
}

func TestWalkCommitHistoryStream_HostileConfigAndEdgeCases(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	t0 := time.Date(2025, 7, 1, 12, 0, 0, 0, time.UTC)

	c1 := commitFilesAtCLI(t, dir, map[string][]byte{"old.txt": []byte("a\nb\nc\n")}, nil, "c1", t0)
	runTestGitWithEnv(t, dir, []string{
		"GIT_AUTHOR_DATE=" + fmt.Sprintf("%d +0000", t0.Add(time.Minute).Unix()),
		"GIT_COMMITTER_DATE=" + fmt.Sprintf("%d +0000", t0.Add(time.Minute).Unix()),
	}, "commit", "--allow-empty", "-m", "empty")
	c2 := commitFilesAtCLI(t, dir, map[string][]byte{"new.txt": []byte("a\nb\nc\n")}, []string{"old.txt"}, "rename", t0.Add(2*time.Minute))

	for _, kv := range []struct{ k, v string }{
		{"diff.renames", "copies"},
		{"diff.noprefix", "true"},
		{"color.diff", "always"},
		{"log.showSignature", "true"},
	} {
		runTestGit(t, dir, "config", kv.k, kv.v)
	}

	repoCtx := testRepoContext(dir)

	t.Run("validation errors", func(t *testing.T) {
		noop := func(string, []model.FileDiff) error { return nil }
		if err := WalkCommitHistoryStream(context.Background(), nil, ChurnWalkOptions{}, nil, noop); err == nil {
			t.Error("expected error for nil repoCtx")
		}
		if err := WalkCommitHistoryStream(context.Background(), &RepositoryContext{}, ChurnWalkOptions{}, nil, noop); err == nil {
			t.Error("expected error for empty GitDir")
		}
		if err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, nil); err == nil {
			t.Error("expected error for nil consumer")
		}
		if err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{CommitRange: "HEAD...HEAD"}, nil, noop); err == nil {
			t.Error("expected error for symmetric '...' range")
		}
	})

	t.Run("HEAD..HEAD empty range emits nothing", func(t *testing.T) {
		called := false
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{CommitRange: "HEAD..HEAD"}, nil, func(string, []model.FileDiff) error {
			called = true
			return nil
		})
		if err != nil || called {
			t.Fatalf("HEAD..HEAD = (called=%v, err=%v), want (false, nil)", called, err)
		}
	})

	t.Run("hostile config does not affect rename-disabled output or skip empty commits cleanly", func(t *testing.T) {
		var visited []string
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}
		if want := []string{c2, c1}; !reflect.DeepEqual(visited, want) {
			t.Fatalf("visited = %v, want %v", visited, want)
		}
		wantC2 := []model.FileDiff{
			{Path: "new.txt", Added: 3, Deleted: 0},
			{Path: "old.txt", Added: 0, Deleted: 3},
		}
		if !reflect.DeepEqual(diffsByCommit[c2], wantC2) {
			t.Errorf("c2 diffs = %+v, want %+v", diffsByCommit[c2], wantC2)
		}

		// Fast mode also skips empty commit cleanly.
		var fastVisited []string
		err = WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{Fast: true}, nil, func(commitHash string, ds []model.FileDiff) error {
			fastVisited = append(fastVisited, commitHash)
			return nil
		})
		if err != nil || !reflect.DeepEqual(fastVisited, []string{c2, c1}) {
			t.Fatalf("fastVisited = (%v, %v), want [%s %s]", fastVisited, err, c2, c1)
		}
	})

	t.Run("sub-second Since rounds up to exclude earlier whole-second commit", func(t *testing.T) {
		subSec := t0.Add(500 * time.Millisecond)
		var visited []string
		err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{Since: &subSec}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}
		if !reflect.DeepEqual(visited, []string{c2}) {
			t.Errorf("visited = %v, want [%s]", visited, c2)
		}
	})
}

func TestParseChurnDiffToken_EdgesAndMalformed(t *testing.T) {
	t.Parallel()
	t.Run("single-side dash marks binary", func(t *testing.T) {
		for _, raw := range []string{"-\t1\tfoo.bin", "1\t-\tbar.bin", "-\t-\tbaz.bin"} {
			d, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte(raw), false, false, nil)
			if err != nil {
				t.Fatalf("parseChurnDiffToken(%q) unexpected err: %v", raw, err)
			}
			if !keep {
				t.Fatalf("parseChurnDiffToken(%q) expected keep=true", raw)
			}
			if !d.IsBinary || d.Added != 0 || d.Deleted != 0 {
				t.Errorf("parseChurnDiffToken(%q) = %+v, want IsBinary=true with 0/0", raw, d)
			}
		}
	})

	t.Run("non-numeric numstat counts return error", func(t *testing.T) {
		tests := []struct {
			name    string
			raw     string
			wantSub string
		}{
			{name: "bad added", raw: "abc\t1\tfoo.txt", wantSub: "invalid numstat added count"},
			{name: "bad deleted", raw: "1\txyz\tfoo.txt", wantSub: "invalid numstat deleted count"},
			{name: "empty added", raw: "\t1\tfoo.txt", wantSub: "invalid numstat added count"},
			{name: "empty deleted", raw: "1\t\tfoo.txt", wantSub: "invalid numstat deleted count"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte(tc.raw), false, false, nil)
				if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
					t.Fatalf("parseChurnDiffToken(%q) = (keep=%v, err=%v), want err containing %q", tc.raw, keep, err, tc.wantSub)
				}
			})
		}
	})

	t.Run("defensive rename record and EOF errors", func(t *testing.T) {
		br := bufio.NewReader(bytes.NewBufferString("old.txt\x00new.txt\x00"))
		d, keep, err := parseChurnDiffToken(br, []byte("3\t1\t"), false, false, nil)
		if err != nil || !keep {
			t.Fatalf("rename token got (keep=%v, err=%v), want (true, nil)", keep, err)
		}
		want := model.FileDiff{Path: "new.txt", Added: 3, Deleted: 1}
		if d != want {
			t.Fatalf("rename token diff = %+v, want %+v", d, want)
		}

		// EOF reading rename source path
		if _, _, err := parseChurnDiffToken(bufio.NewReader(bytes.NewReader(nil)), []byte("1\t0\t"), false, false, nil); err == nil || !strings.Contains(err.Error(), "rename source") {
			t.Fatalf("expected rename source EOF error, got %v", err)
		}
		// EOF reading rename destination path
		if _, _, err := parseChurnDiffToken(bufio.NewReader(bytes.NewBufferString("old.txt\x00")), []byte("1\t0\t"), false, false, nil); err == nil || !strings.Contains(err.Error(), "rename destination") {
			t.Fatalf("expected rename destination EOF error, got %v", err)
		}
	})

	t.Run("skip and fast mode behavior", func(t *testing.T) {
		// When skip=true, malformed counts are ignored safely.
		if _, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte("bad\tbad\tfoo.txt"), false, true, nil); err != nil || keep {
			t.Fatalf("skip=true got (keep=%v, err=%v), want (false, nil)", keep, err)
		}
		if _, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte("foo.txt"), true, true, nil); err != nil || keep {
			t.Fatalf("fast+skip got (keep=%v, err=%v), want (false, nil)", keep, err)
		}
		pf := filter.NewPathFilter("src/", nil)
		if _, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte("docs/a.md"), true, false, pf); err != nil || keep {
			t.Fatalf("fast filtered got (keep=%v, err=%v), want (false, nil)", keep, err)
		}
		if d, keep, err := parseChurnDiffToken(bufio.NewReader(nil), []byte("src/a.go"), true, false, pf); err != nil || !keep || d.Path != "src/a.go" {
			t.Fatalf("fast kept got (%+v, %v, %v), want src/a.go", d, keep, err)
		}
	})

	t.Run("consumeChurnLogStream propagates malformed numstat error", func(t *testing.T) {
		h := strings.Repeat("a", 40)
		stream := "\x1e" + h + "\x1f\x00\nbad\t1\tfoo.txt\x00"
		err := consumeChurnLogStream(strings.NewReader(stream), false, false, nil, nil, func(string, []model.FileDiff) error {
			t.Fatal("consumer must not be called on malformed numstat")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "invalid numstat added count") {
			t.Fatalf("got err=%v, want invalid numstat added count", err)
		}
	})
}

func TestBuildChurnWalkLogArgs_EpochFormatting(t *testing.T) {
	t.Parallel()
	rev := strings.Repeat("1", 40)
	hasArg := func(args []string, want string) bool {
		for _, a := range args {
			if a == want {
				return true
			}
		}
		return false
	}

	tests := []struct {
		name      string
		since     *time.Time
		until     *time.Time
		wantSince string
		wantUntil string
	}{
		{
			name:      "epoch zero uses @ prefix",
			since:     timePtr(time.Unix(0, 0).UTC()),
			until:     timePtr(time.Unix(0, 0).UTC()),
			wantSince: "--since=@0",
			wantUntil: "--until=@0",
		},
		{
			name:      "positive sub-second rounds up Since and truncates Until",
			since:     timePtr(time.Unix(1700000000, 1).UTC()),
			until:     timePtr(time.Unix(1700000010, 999_000_000).UTC()),
			wantSince: "--since=@1700000001",
			wantUntil: "--until=@1700000010",
		},
		{
			name:      "pre-1970 negative whole epoch omits @ prefix",
			since:     timePtr(time.Unix(-86400, 0).UTC()),
			until:     timePtr(time.Unix(-1, 0).UTC()),
			wantSince: "--since=-86400",
			wantUntil: "--until=-1",
		},
		{
			name:      "pre-1970 negative sub-second rounds up Since and truncates Until without @ prefix",
			since:     timePtr(time.Unix(-86400, 500_000_000).UTC()),
			until:     timePtr(time.Unix(-10, 900_000_000).UTC()),
			wantSince: "--since=-86399",
			wantUntil: "--until=-10",
		},
		{
			name:      "negative fractional just before epoch rounds up to @0",
			since:     timePtr(time.Unix(-1, 1).UTC()),
			wantSince: "--since=@0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := buildChurnWalkLogArgs(rev, ChurnWalkOptions{
				Since: tc.since,
				Until: tc.until,
			}, true, false, nil)
			if tc.wantSince != "" && !hasArg(args, tc.wantSince) {
				t.Errorf("expected %q in args %v", tc.wantSince, args)
			}
			if tc.wantUntil != "" && !hasArg(args, tc.wantUntil) {
				t.Errorf("expected %q in args %v", tc.wantUntil, args)
			}
		})
	}
}

func timePtr(t time.Time) *time.Time { return &t }

func TestParseChurnCommitHeader_Validation(t *testing.T) {
	t.Parallel()
	h := strings.Repeat("a", 40)
	p1 := strings.Repeat("b", 40)
	p2 := strings.Repeat("c", 40)
	sha256 := strings.Repeat("d1e2f3a4", 8)
	sha256P1 := strings.Repeat("01234567", 8)

	tests := []struct {
		name           string
		tok            []byte
		includeParents bool
		wantOK         bool
		wantHash       string
		wantFirst      string
		wantMerge      bool
	}{
		{name: "too short", tok: []byte("\x1e" + h[:39] + "\x1f"), includeParents: false, wantOK: false},
		{name: "missing leading RS", tok: []byte(h + "\x1f\x1f"), includeParents: false, wantOK: false},
		{name: "missing trailing US", tok: []byte("\x1e" + h + "x"), includeParents: false, wantOK: false},
		{name: "invalid hash no parents", tok: []byte("\x1e" + strings.Repeat("z", 40) + "\x1f"), includeParents: false, wantOK: false},
		{name: "valid hash no parents", tok: []byte("\x1e" + strings.ToUpper(h) + "\x1f"), includeParents: false, wantOK: true, wantHash: h},
		{name: "missing separator with parents", tok: []byte("\x1e" + h + "\x1f"), includeParents: true, wantOK: false},
		{name: "invalid commit hash with parents", tok: []byte("\x1e" + strings.Repeat("g", 40) + "\x1f" + p1 + "\x1f"), includeParents: true, wantOK: false},
		{name: "root commit with parents", tok: []byte("\x1e" + h + "\x1f\x1f"), includeParents: true, wantOK: true, wantHash: h, wantFirst: "", wantMerge: false},
		{name: "single valid parent", tok: []byte("\x1e" + h + "\x1f" + p1 + "\x1f"), includeParents: true, wantOK: true, wantHash: h, wantFirst: p1, wantMerge: false},
		{name: "single malformed parent rejected", tok: []byte("\x1e" + h + "\x1fnot-a-hash\x1f"), includeParents: true, wantOK: false},
		{name: "merge valid parents", tok: []byte("\x1e" + h + "\x1f" + p1 + " " + p2 + "\x1f"), includeParents: true, wantOK: true, wantHash: h, wantFirst: p1, wantMerge: true},
		{name: "merge malformed first parent rejected", tok: []byte("\x1e" + h + "\x1f" + strings.Repeat("x", 40) + " " + p2 + "\x1f"), includeParents: true, wantOK: false},
		{name: "sha256 single parent accepted", tok: []byte("\x1e" + sha256 + "\x1f" + sha256P1 + "\x1f"), includeParents: true, wantOK: true, wantHash: sha256, wantFirst: sha256P1, wantMerge: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotHash, gotFirst, gotMerge, gotOK := parseChurnCommitHeader(tc.tok, tc.includeParents)
			if gotOK != tc.wantOK {
				t.Fatalf("ok = %v, want %v (hash=%q first=%q merge=%v)", gotOK, tc.wantOK, gotHash, gotFirst, gotMerge)
			}
			if !tc.wantOK {
				return
			}
			if gotHash != tc.wantHash || gotFirst != tc.wantFirst || gotMerge != tc.wantMerge {
				t.Errorf("got (%q, %q, %v), want (%q, %q, %v)", gotHash, gotFirst, gotMerge, tc.wantHash, tc.wantFirst, tc.wantMerge)
			}
		})
	}
}

func TestWalkCommitHistoryStream_GitPre231FallbackExtended(t *testing.T) {
	setupMergeRepo := func(t *testing.T) (dir, base, p1, p2, mergeOurs, mergeRegular string) {
		t.Helper()
		dir = initTestGitRepo(t)
		t0 := time.Date(2025, 8, 1, 10, 0, 0, 0, time.UTC)

		base = commitFilesAtCLI(t, dir, map[string][]byte{"base.txt": []byte("base\n")}, nil, "base", t0)
		mainBr := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
		setBranchRefCLI(t, dir, "side", base)

		p1 = commitFilesAtCLI(t, dir, map[string][]byte{"src/main.go": []byte("package src\n")}, nil, "p1", t0.Add(time.Hour))
		checkoutBranchCLI(t, dir, "side")
		p2 = commitFilesAtCLI(t, dir, map[string][]byte{
			"src/side.go":  []byte("package src\n"),
			"docs/side.md": []byte("side doc\n"),
		}, nil, "p2", t0.Add(2*time.Hour))
		checkoutBranchCLI(t, dir, mainBr)

		runTestGitWithEnv(t, dir, []string{
			fmt.Sprintf("GIT_AUTHOR_DATE=%d +0000", t0.Add(3*time.Hour).Unix()),
			fmt.Sprintf("GIT_COMMITTER_DATE=%d +0000", t0.Add(3*time.Hour).Unix()),
		}, "merge", "--no-ff", "-s", "ours", "side", "-m", "merge ours")
		mergeOurs = runTestGit(t, dir, "rev-parse", "HEAD")

		mergeRegular = commitFilesAtCLI(t, dir, map[string][]byte{
			"src/merged.go":  []byte("package src\n// merged\n"),
			"docs/merged.md": []byte("merged doc\n"),
		}, nil, "merge regular", t0.Add(4*time.Hour), mergeOurs, p2)
		return dir, base, p1, p2, mergeOurs, mergeRegular
	}

	t.Run("Fast mode with PathFilter skips -s ours and filters regular merge", func(t *testing.T) {
		dir, _, p1, p2, mergeOurs, mergeRegular := setupMergeRepo(t)
		installFakeGitRejectingDiffMerges(t)

		pf := filter.NewPathFilter("src/", nil)
		var visited []string
		diffsByCommit := make(map[string][]model.FileDiff)
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{Fast: true}, pf, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			diffsByCommit[commitHash] = normalizeDiffs(ds)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}
		for _, h := range visited {
			if h == mergeOurs {
				t.Fatalf("-s ours merge (%s) must not be emitted in Fast+PathFilter fallback; visited=%v", mergeOurs, visited)
			}
		}
		wantOrder := []string{mergeRegular, p2, p1}
		if !reflect.DeepEqual(visited, wantOrder) {
			t.Fatalf("visited = %v, want %v", visited, wantOrder)
		}
		if want := []model.FileDiff{{Path: "src/merged.go", Added: 0, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[mergeRegular], want) {
			t.Errorf("mergeRegular diffs = %+v, want %+v", diffsByCommit[mergeRegular], want)
		}
		if want := []model.FileDiff{{Path: "src/side.go", Added: 0, Deleted: 0}}; !reflect.DeepEqual(diffsByCommit[p2], want) {
			t.Errorf("p2 diffs = %+v, want %+v", diffsByCommit[p2], want)
		}
	})

	t.Run("consumer sentinel error stops fallback walk immediately", func(t *testing.T) {
		dir, _, _, _, _, mergeRegular := setupMergeRepo(t)
		installFakeGitRejectingDiffMerges(t)

		sentinel := errors.New("stop fallback")
		var visited []string
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited = append(visited, commitHash)
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("got err=%v, want sentinel", err)
		}
		if !reflect.DeepEqual(visited, []string{mergeRegular}) {
			t.Fatalf("visited = %v, want [%s]", visited, mergeRegular)
		}

		// Also verify sentinel returned on a non-merge commit during fallback.
		var visited2 []string
		err = WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(commitHash string, ds []model.FileDiff) error {
			visited2 = append(visited2, commitHash)
			if commitHash != mergeRegular {
				return sentinel
			}
			return nil
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("non-merge stop got err=%v, want sentinel", err)
		}
		if len(visited2) != 2 || visited2[0] != mergeRegular {
			t.Fatalf("visited2 = %v, want 2 entries starting with %s", visited2, mergeRegular)
		}
	})

	t.Run("diffCommitFirstParent failure propagates as runtime ExitCodeError(1)", func(t *testing.T) {
		dir, _, _, _, _, _ := setupMergeRepo(t)
		installFakeGitScript(t, `
for arg in "$@"; do
  if [ "$arg" = "--diff-merges=first-parent" ]; then
    echo "fatal: unrecognized argument: --diff-merges=first-parent" >&2
    exit 128
  fi
  if [ "$arg" = "diff-tree" ]; then
    echo "fatal: injected diff-tree failure" >&2
    exit 128
  fi
done
exec "$REAL_GIT" "$@"
`)
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
			return nil
		})
		if err == nil {
			t.Fatal("expected error when diff-tree fails during fallback")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "injected diff-tree failure") {
			t.Errorf("error %q missing injected diff-tree failure", err.Error())
		}
	})

	t.Run("diffCommitFirstParent malformed numstat propagates as runtime ExitCodeError(1)", func(t *testing.T) {
		dir, _, _, _, _, _ := setupMergeRepo(t)
		installFakeGitScript(t, `
for arg in "$@"; do
  if [ "$arg" = "--diff-merges=first-parent" ]; then
    echo "fatal: unrecognized argument: --diff-merges=first-parent" >&2
    exit 128
  fi
  if [ "$arg" = "diff-tree" ]; then
    printf 'notnum\t1\tbad.txt\0'
    exit 0
  fi
done
exec "$REAL_GIT" "$@"
`)
		err := WalkCommitHistoryStream(context.Background(), testRepoContext(dir), ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
			return nil
		})
		if err == nil {
			t.Fatal("expected error when diff-tree returns malformed numstat")
		}
		var exitErr *model.ExitCodeError
		if !errors.As(err, &exitErr) || exitErr.Code != 1 {
			t.Fatalf("expected ExitCodeError(1), got %T: %v", err, err)
		}
		if !strings.Contains(err.Error(), "invalid numstat added count") {
			t.Errorf("error %q missing numstat error detail", err.Error())
		}
	})
}

func TestWalkCommitHistoryStream_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	_ = commitTestFile(t, dir, "a.txt", []byte("1\n"), "c1")
	_ = commitTestFile(t, dir, "b.txt", []byte("2\n"), "c2")
	_ = commitTestFile(t, dir, "c.txt", []byte("3\n"), "c3")
	repoCtx, err := OpenRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("OpenRepository: %v", err)
	}

	t.Run("pre-canceled returns context.Canceled without ExitCodeError", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		called := false
		err := WalkCommitHistoryStream(ctx, repoCtx, ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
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

	t.Run("expired deadline returns context.DeadlineExceeded", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), testBaseTime())
		defer cancel()

		err := WalkCommitHistoryStream(ctx, repoCtx, ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
			return nil
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got err=%v, want context.DeadlineExceeded", err)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			t.Fatalf("expected raw context.DeadlineExceeded, not ExitCodeError: %v", err)
		}
	})

	t.Run("nil context succeeds", func(t *testing.T) {
		var count int
		//nolint:staticcheck // intentionally verifying nil ctx normalization
		err := WalkCommitHistoryStream(nil, repoCtx, ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
			count++
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream(nil): %v", err)
		}
		if count != 3 {
			t.Errorf("got %d commits, want 3", count)
		}
	})

	t.Run("mid-stream cancellation inside consumer returns context.Canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		var count int
		err := WalkCommitHistoryStream(ctx, repoCtx, ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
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
			t.Errorf("expected consumer to be called once before cancel took effect, got %d", count)
		}
	})
}

// TestWalkCommitHistoryStream_DiffMergesFallbackCancellation is intentionally serial
// (no t.Parallel) because it mutates PATH via installFakeGitRejectingDiffMerges / installFakeGitScript.
func TestWalkCommitHistoryStream_DiffMergesFallbackCancellation(t *testing.T) {
	setupMergeRepo := func(t *testing.T) (dir string, mergeHash string) {
		t.Helper()
		dir = initTestGitRepo(t)
		t0 := time.Date(2025, 9, 1, 10, 0, 0, 0, time.UTC)

		base := commitFilesAtCLI(t, dir, map[string][]byte{"base.txt": []byte("base\n")}, nil, "base", t0)
		mainBr := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
		setBranchRefCLI(t, dir, "side", base)

		p1 := commitFilesAtCLI(t, dir, map[string][]byte{"main.txt": []byte("main\n")}, nil, "p1", t0.Add(time.Hour))
		checkoutBranchCLI(t, dir, "side")
		p2 := commitFilesAtCLI(t, dir, map[string][]byte{"side.txt": []byte("side\n")}, nil, "p2", t0.Add(2*time.Hour))
		checkoutBranchCLI(t, dir, mainBr)

		mergeHash = commitFilesAtCLI(t, dir, map[string][]byte{"merged.txt": []byte("merged\n")}, nil, "merge", t0.Add(3*time.Hour), p1, p2)
		return dir, mergeHash
	}

	t.Run("pre-canceled context with diff-merges fallback returns context.Canceled", func(t *testing.T) {
		dir, _ := setupMergeRepo(t)
		installFakeGitRejectingDiffMerges(t)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := WalkCommitHistoryStream(ctx, testRepoContext(dir), ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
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

	t.Run("mid-fallback cancellation during diffCommitFirstParent", func(t *testing.T) {
		dir, _ := setupMergeRepo(t)
		readyFile := filepath.Join(t.TempDir(), "diff-tree-ready")
		installFakeGitScript(t, fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = "--diff-merges=first-parent" ]; then
    echo "fatal: unrecognized argument: --diff-merges=first-parent" >&2
    exit 128
  fi
  if [ "$arg" = "diff-tree" ]; then
    : > %q
    exec sleep 30
  fi
done
exec "$REAL_GIT" "$@"
`, readyFile))

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- WalkCommitHistoryStream(ctx, testRepoContext(dir), ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
				return nil
			})
		}()

		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, statErr := os.Stat(readyFile); statErr == nil {
				break
			}
			if time.Now().After(deadline) {
				cancel()
				select {
				case <-errCh:
				case <-time.After(2 * time.Second):
				}
				t.Fatalf("timed out waiting for diff-tree fake git script to start")
			}
			time.Sleep(10 * time.Millisecond)
		}

		cancel()

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got err=%v, want context.Canceled", err)
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for WalkCommitHistoryStream to stop after cancel")
		}
	})

	t.Run("mid-fallback cancellation inside consumer", func(t *testing.T) {
		dir, mergeHash := setupMergeRepo(t)
		installFakeGitRejectingDiffMerges(t)

		ctx, cancel := context.WithCancel(context.Background())
		var visited []string
		err := WalkCommitHistoryStream(ctx, testRepoContext(dir), ChurnWalkOptions{}, nil, func(hash string, _ []model.FileDiff) error {
			visited = append(visited, hash)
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
		if !reflect.DeepEqual(visited, []string{mergeHash}) {
			t.Errorf("visited = %v, want [%s]", visited, mergeHash)
		}
	})

	t.Run("mid-command cancellation during normal git log", func(t *testing.T) {
		dir, _ := setupMergeRepo(t)
		readyFile := filepath.Join(t.TempDir(), "log-ready")
		installFakeGitScript(t, fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = "log" ]; then
    : > %q
    exec sleep 30
  fi
done
exec "$REAL_GIT" "$@"
`, readyFile))

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- WalkCommitHistoryStream(ctx, testRepoContext(dir), ChurnWalkOptions{}, nil, func(string, []model.FileDiff) error {
				return nil
			})
		}()

		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, statErr := os.Stat(readyFile); statErr == nil {
				break
			}
			if time.Now().After(deadline) {
				cancel()
				select {
				case <-errCh:
				case <-time.After(2 * time.Second):
				}
				t.Fatalf("timed out waiting for log fake git script to start")
			}
			time.Sleep(10 * time.Millisecond)
		}

		cancel()

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("got err=%v, want context.Canceled", err)
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				t.Fatalf("expected raw context.Canceled, not ExitCodeError: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for WalkCommitHistoryStream log cancel")
		}
	})
}

func TestBuildChurnWalkLogArgs_PathspecPushdown(t *testing.T) {
	t.Parallel()
	rev := strings.Repeat("a", 40)
	safePF := filter.NewPathFilter("src/api/", nil)
	metaPF := filter.NewPathFilter("dir[1]/", nil)

	tests := []struct {
		name           string
		opts           ChurnWalkOptions
		useDiffMerges  bool
		includeParents bool
		pf             *filter.PathFilter
		wantFullHist   bool
		wantPathspec   string
	}{
		{
			name:         "maxCount 0 noMerges safe target pushes down with full-history",
			opts:         ChurnWalkOptions{NoMerges: true},
			pf:           safePF,
			wantFullHist: true,
			wantPathspec: "src/api/",
		},
		{
			name:          "maxCount 0 with merges diff-merges pushes down with full-history",
			opts:          ChurnWalkOptions{NoMerges: false},
			useDiffMerges: true,
			pf:            safePF,
			wantFullHist:  true,
			wantPathspec:  "src/api/",
		},
		{
			name:         "maxCount 0 first-parent pushes down with full-history",
			opts:         ChurnWalkOptions{FirstParent: true},
			pf:           safePF,
			wantFullHist: true,
			wantPathspec: "src/api/",
		},
		{
			name:           "maxCount 0 fallback pushes down with full-history",
			opts:           ChurnWalkOptions{NoMerges: false},
			useDiffMerges:  false,
			includeParents: true,
			pf:             safePF,
			wantFullHist:   true,
			wantPathspec:   "src/api/",
		},
		{
			name:         "maxCount > 0 disables pushdown and omits full-history",
			opts:         ChurnWalkOptions{MaxCount: 10, NoMerges: true},
			pf:           safePF,
			wantFullHist: false,
			wantPathspec: "",
		},
		{
			name:         "metacharacter target disables pushdown and omits full-history",
			opts:         ChurnWalkOptions{NoMerges: false},
			pf:           metaPF,
			wantFullHist: false,
			wantPathspec: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := buildChurnWalkLogArgs(rev, tc.opts, tc.useDiffMerges, tc.includeParents, tc.pf)
			if got := slices.Contains(args, "--full-history"); got != tc.wantFullHist {
				t.Errorf("has --full-history = %v, want %v (args=%v)", got, tc.wantFullHist, args)
			}
			last := args[len(args)-1]
			if tc.wantPathspec == "" {
				if last != "--" {
					t.Errorf("last arg = %q, want '--' (args=%v)", last, args)
				}
			} else if len(args) < 2 || args[len(args)-2] != "--" || last != tc.wantPathspec {
				t.Errorf("trailing args = %v, want [-- %q]", args[len(args)-2:], tc.wantPathspec)
			}
		})
	}
}

func TestWalkCommitHistoryStream_TargetPathspecPushdown(t *testing.T) {
	t.Parallel()

	collectCommits := func(t *testing.T, repoCtx *RepositoryContext, opts ChurnWalkOptions, pf *filter.PathFilter) []string {
		t.Helper()
		var got []string
		err := WalkCommitHistoryStream(context.Background(), repoCtx, opts, pf, func(hash string, diffs []model.FileDiff) error {
			got = append(got, hash)
			return nil
		})
		if err != nil {
			t.Fatalf("WalkCommitHistoryStream failed: %v", err)
		}
		return got
	}

	t.Run("subdir excludes negation glob fallback and maxCount contract", func(t *testing.T) {
		dir := initTestGitRepo(t)
		repoCtx := testRepoContext(dir)

		c1 := commitTestFile(t, dir, "src/api/keep.go", []byte("package api\n"), "c1 api keep")
		commitTestFile(t, dir, "src/api/drop.go", []byte("package api\n"), "c2 api drop")
		c3 := commitTestFile(t, dir, "src/api/gen/reinclude.go", []byte("package gen\n"), "c3 api reinclude")
		commitTestFile(t, dir, "src/api2/sibling.go", []byte("package api2\n"), "c4 sibling")
		c5 := commitTestFile(t, dir, "dir[1]/item.go", []byte("package bracket\n"), "c5 bracket")
		commitTestFile(t, dir, "other/x.go", []byte("x\n"), "c6 other1")
		commitTestFile(t, dir, "other/y.go", []byte("y\n"), "c7 other2")

		// Normal subdir with exclude + negation.
		pf := filter.NewPathFilter("src/api/", []string{"drop.go", "gen/", "!src/api/gen/reinclude.go"})
		got := collectCommits(t, repoCtx, ChurnWalkOptions{NoMerges: true}, pf)
		want := []string{c3, c1}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("subdir got %v, want %v", got, want)
		}

		// Glob-meta directory fallback.
		gotMeta := collectCommits(t, repoCtx, ChurnWalkOptions{NoMerges: true}, filter.NewPathFilter("dir[1]/", nil))
		if !reflect.DeepEqual(gotMeta, []string{c5}) {
			t.Errorf("meta dir got %v, want [%s]", gotMeta, c5)
		}

		// MaxCount=2 inspects only latest 2 commits (c7, c6) and must NOT reach c1/c3.
		gotMax := collectCommits(t, repoCtx, ChurnWalkOptions{NoMerges: true, MaxCount: 2}, filter.NewPathFilter("src/api/", nil))
		if len(gotMax) != 0 {
			t.Errorf("MaxCount=2 expected 0 commits in latest 2, got %v", gotMax)
		}
	})

	t.Run("full-history preserves side-branch commits under ours merge and real merges", func(t *testing.T) {
		dir := initTestGitRepo(t)
		repoCtx := testRepoContext(dir)

		base := commitTestFile(t, dir, "src/api/a.go", []byte("v1\n"), "init")

		// Branch 1: normal --no-ff merge modifying src/api/a.go
		runTestGit(t, dir, "checkout", "-b", "feat-real")
		featReal := commitTestFile(t, dir, "src/api/a.go", []byte("v2\n"), "feat-real")
		runTestGit(t, dir, "checkout", "-")
		commitTestFile(t, dir, "other/m1.go", []byte("m1\n"), "main-other-1")
		runTestGit(t, dir, "merge", "--no-ff", "feat-real", "-m", "real-merge")
		realMerge := runTestGit(t, dir, "rev-parse", "HEAD")

		// Branch 2: `-s ours` merge whose side branch modified src/api/a.go
		runTestGit(t, dir, "checkout", "-b", "feat-ours")
		featOurs := commitTestFile(t, dir, "src/api/a.go", []byte("ours-side\n"), "feat-ours")
		runTestGit(t, dir, "checkout", "-")
		commitTestFile(t, dir, "other/m2.go", []byte("m2\n"), "main-other-2")
		runTestGit(t, dir, "merge", "-s", "ours", "feat-ours", "-m", "ours-merge")
		oursMerge := runTestGit(t, dir, "rev-parse", "HEAD")

		pf := filter.NewPathFilter("src/api/", nil)

		// NoMerges=true must keep featOurs, featReal, and base (not drop featOurs due to `-s ours` simplification).
		gotNoMerges := collectCommits(t, repoCtx, ChurnWalkOptions{NoMerges: true}, pf)
		gotNoMergesSet := make(map[string]bool, len(gotNoMerges))
		for _, h := range gotNoMerges {
			gotNoMergesSet[h] = true
		}
		for _, wantH := range []string{base, featReal, featOurs} {
			if !gotNoMergesSet[wantH] {
				t.Errorf("NoMerges=true missing %s (got %v)", wantH, gotNoMerges)
			}
		}
		if gotNoMergesSet[realMerge] || gotNoMergesSet[oursMerge] {
			t.Errorf("NoMerges=true unexpectedly emitted merge commit: %v", gotNoMerges)
		}

		// NoMerges=false must include realMerge, featReal, featOurs, and base; exclude oursMerge (empty diff vs p1).
		gotWithMerges := collectCommits(t, repoCtx, ChurnWalkOptions{NoMerges: false}, pf)
		gotWithMergesSet := make(map[string]bool, len(gotWithMerges))
		for _, h := range gotWithMerges {
			gotWithMergesSet[h] = true
		}
		for _, wantH := range []string{base, featReal, featOurs, realMerge} {
			if !gotWithMergesSet[wantH] {
				t.Errorf("NoMerges=false missing %s (got %v)", wantH, gotWithMerges)
			}
		}
		if gotWithMergesSet[oursMerge] {
			t.Errorf("NoMerges=false unexpectedly emitted ours merge %s: %v", oursMerge, gotWithMerges)
		}
	})
}

// Serial test: mutates PATH via installFakeGitRejectingDiffMerges.
func TestWalkCommitHistoryStream_DiffMergesFallbackPathspec(t *testing.T) {
	dir := initTestGitRepo(t)
	repoCtx := testRepoContext(dir)

	base := commitTestFile(t, dir, "src/api/a.go", []byte("v1\n"), "init")
	runTestGit(t, dir, "checkout", "-b", "feat-real")
	featReal := commitTestFile(t, dir, "src/api/a.go", []byte("v2\n"), "feat-real")
	runTestGit(t, dir, "checkout", "-")
	commitTestFile(t, dir, "other/m1.go", []byte("m1\n"), "main-other-1")
	runTestGit(t, dir, "merge", "--no-ff", "feat-real", "-m", "real-merge")
	realMerge := runTestGit(t, dir, "rev-parse", "HEAD")

	runTestGit(t, dir, "checkout", "-b", "feat-ours")
	featOurs := commitTestFile(t, dir, "src/api/a.go", []byte("ours-side\n"), "feat-ours")
	runTestGit(t, dir, "checkout", "-")
	commitTestFile(t, dir, "other/m2.go", []byte("m2\n"), "main-other-2")
	runTestGit(t, dir, "merge", "-s", "ours", "feat-ours", "-m", "ours-merge")
	oursMerge := runTestGit(t, dir, "rev-parse", "HEAD")

	installFakeGitRejectingDiffMerges(t)

	pf := filter.NewPathFilter("src/api/", nil)
	got := make(map[string]bool)
	err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{NoMerges: false}, pf, func(hash string, diffs []model.FileDiff) error {
		got[hash] = true
		return nil
	})
	if err != nil {
		t.Fatalf("WalkCommitHistoryStream fallback failed: %v", err)
	}
	for _, wantH := range []string{base, featReal, featOurs, realMerge} {
		if !got[wantH] {
			t.Errorf("fallback missing %s (got %v)", wantH, got)
		}
	}
	if got[oursMerge] {
		t.Errorf("fallback unexpectedly emitted ours merge %s", oursMerge)
	}
}

func TestBuildChurnWalkLogArgs_IgnoreWhitespace(t *testing.T) {
	t.Parallel()
	rev := strings.Repeat("a", 40)

	tests := []struct {
		name           string
		opts           ChurnWalkOptions
		useDiffMerges  bool
		includeParents bool
		wantW          bool
	}{
		{
			name:  "default numstat without IgnoreWhitespace",
			opts:  ChurnWalkOptions{IgnoreWhitespace: false},
			wantW: false,
		},
		{
			name:  "default numstat with IgnoreWhitespace",
			opts:  ChurnWalkOptions{IgnoreWhitespace: true},
			wantW: true,
		},
		{
			name:  "fast name-only without IgnoreWhitespace",
			opts:  ChurnWalkOptions{Fast: true, IgnoreWhitespace: false},
			wantW: false,
		},
		{
			name:  "fast name-only with IgnoreWhitespace",
			opts:  ChurnWalkOptions{Fast: true, IgnoreWhitespace: true},
			wantW: true,
		},
		{
			name:          "diff-merges with IgnoreWhitespace",
			opts:          ChurnWalkOptions{NoMerges: false, IgnoreWhitespace: true},
			useDiffMerges: true,
			wantW:         true,
		},
		{
			name:           "first-parent with IgnoreWhitespace",
			opts:           ChurnWalkOptions{FirstParent: true, IgnoreWhitespace: true},
			includeParents: false,
			wantW:          true,
		},
		{
			name:           "fallback includeParents with IgnoreWhitespace",
			opts:           ChurnWalkOptions{NoMerges: false, IgnoreWhitespace: true},
			useDiffMerges:  false,
			includeParents: true,
			wantW:          true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := buildChurnWalkLogArgs(rev, tc.opts, tc.useDiffMerges, tc.includeParents, nil)
			wIdx := slices.Index(args, "-w")
			sepIdx := slices.Index(args, "--")
			if (wIdx >= 0) != tc.wantW {
				t.Fatalf("has -w = %v, want %v (args=%v)", wIdx >= 0, tc.wantW, args)
			}
			if tc.wantW && wIdx >= sepIdx {
				t.Errorf("-w (idx %d) must appear before '--' (idx %d): %v", wIdx, sepIdx, args)
			}
		})
	}
}

func TestWalkCommitHistoryStream_IgnoreWhitespace(t *testing.T) {
	t.Parallel()

	t.Run("linear history normal and fast modes", func(t *testing.T) {
		dir := initTestGitRepo(t)
		runTestGit(t, dir, "config", "core.autocrlf", "false")
		t0 := time.Date(2025, 10, 1, 10, 0, 0, 0, time.UTC)

		cBase := commitFilesAtCLI(t, dir, map[string][]byte{
			"ws.txt":    []byte("alpha\nbeta\n"),
			"crlf.txt":  []byte("l1\nl2\n"),
			"mixed.txt": []byte("keep\n\tval := 1\nold := 2\n"),
		}, nil, "base", t0)
		cWSOnly := commitFilesAtCLI(t, dir, map[string][]byte{
			"ws.txt": []byte("alpha   \n\tbeta\n"),
		}, nil, "ws only", t0.Add(time.Minute))
		cCRLFOnly := commitFilesAtCLI(t, dir, map[string][]byte{
			"crlf.txt": []byte("l1\r\nl2\r\n"),
		}, nil, "crlf only", t0.Add(2*time.Minute))
		cMixed := commitFilesAtCLI(t, dir, map[string][]byte{
			"mixed.txt": []byte("keep\n    val := 1\nnew := 3\n"),
		}, nil, "mixed", t0.Add(3*time.Minute))
		cBlank := commitFilesAtCLI(t, dir, map[string][]byte{
			"ws.txt": []byte("alpha   \n\n\tbeta\n"),
		}, nil, "blank line", t0.Add(4*time.Minute))

		repoCtx := testRepoContext(dir)
		collect := func(t *testing.T, opts ChurnWalkOptions) ([]string, map[string][]model.FileDiff) {
			t.Helper()
			var visited []string
			byCommit := make(map[string][]model.FileDiff)
			if err := WalkCommitHistoryStream(context.Background(), repoCtx, opts, nil, func(h string, ds []model.FileDiff) error {
				visited = append(visited, h)
				byCommit[h] = normalizeDiffs(ds)
				return nil
			}); err != nil {
				t.Fatalf("WalkCommitHistoryStream(%+v): %v", opts, err)
			}
			return visited, byCommit
		}

		// Normal numstat without -w
		visited, byCommit := collect(t, ChurnWalkOptions{NoMerges: true, IgnoreWhitespace: false})
		if want := []string{cBlank, cMixed, cCRLFOnly, cWSOnly, cBase}; !reflect.DeepEqual(visited, want) {
			t.Fatalf("normal visited = %v, want %v", visited, want)
		}
		if want := []model.FileDiff{{Path: "mixed.txt", Added: 2, Deleted: 2}}; !reflect.DeepEqual(byCommit[cMixed], want) {
			t.Errorf("normal cMixed = %+v, want %+v", byCommit[cMixed], want)
		}

		// Normal numstat with -w
		visitedW, byCommitW := collect(t, ChurnWalkOptions{NoMerges: true, IgnoreWhitespace: true})
		if want := []string{cBlank, cMixed, cBase}; !reflect.DeepEqual(visitedW, want) {
			t.Fatalf("-w visited = %v, want %v", visitedW, want)
		}
		if want := []model.FileDiff{{Path: "mixed.txt", Added: 1, Deleted: 1}}; !reflect.DeepEqual(byCommitW[cMixed], want) {
			t.Errorf("-w cMixed = %+v, want %+v", byCommitW[cMixed], want)
		}
		if want := []model.FileDiff{{Path: "ws.txt", Added: 1, Deleted: 0}}; !reflect.DeepEqual(byCommitW[cBlank], want) {
			t.Errorf("-w cBlank = %+v, want %+v", byCommitW[cBlank], want)
		}

		// Fast mode without -w
		visitedFast, _ := collect(t, ChurnWalkOptions{NoMerges: true, Fast: true, IgnoreWhitespace: false})
		if want := []string{cBlank, cMixed, cCRLFOnly, cWSOnly, cBase}; !reflect.DeepEqual(visitedFast, want) {
			t.Fatalf("fast visited = %v, want %v", visitedFast, want)
		}

		// Fast mode with -w omits ws-only and crlf-only commits and keeps zero counts
		visitedFastW, byCommitFastW := collect(t, ChurnWalkOptions{NoMerges: true, Fast: true, IgnoreWhitespace: true})
		if want := []string{cBlank, cMixed, cBase}; !reflect.DeepEqual(visitedFastW, want) {
			t.Fatalf("fast -w visited = %v, want %v", visitedFastW, want)
		}
		for _, h := range visitedFastW {
			for _, d := range byCommitFastW[h] {
				if d.Added != 0 || d.Deleted != 0 {
					t.Errorf("fast -w commit %s had non-zero counts: %+v", h, d)
				}
			}
		}
	})

	t.Run("merge commits whitespace-only vs real diff against parent 1", func(t *testing.T) {
		dir := initTestGitRepo(t)
		runTestGit(t, dir, "config", "core.autocrlf", "false")
		t0 := time.Date(2025, 10, 2, 10, 0, 0, 0, time.UTC)

		base := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1\nline2\n")}, nil, "base", t0)
		mainBr := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")

		setBranchRefCLI(t, dir, "ws-branch", base)
		checkoutBranchCLI(t, dir, "ws-branch")
		p2WS := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1   \n\tline2\n")}, nil, "p2 ws", t0.Add(time.Hour))

		checkoutBranchCLI(t, dir, mainBr)
		mWS := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1   \n\tline2\n")}, nil, "merge ws only", t0.Add(2*time.Hour), base, p2WS)

		setBranchRefCLI(t, dir, "real-branch", mWS)
		checkoutBranchCLI(t, dir, "real-branch")
		p2Real := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("  line1\nline2-mod\n")}, nil, "p2 real", t0.Add(3*time.Hour))

		checkoutBranchCLI(t, dir, mainBr)
		mReal := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("  line1\nline2-mod\n")}, nil, "merge real", t0.Add(4*time.Hour), mWS, p2Real)

		repoCtx := testRepoContext(dir)
		collect := func(ignWS bool) map[string][]model.FileDiff {
			t.Helper()
			out := make(map[string][]model.FileDiff)
			err := WalkCommitHistoryStream(context.Background(), repoCtx, ChurnWalkOptions{
				NoMerges:         false,
				IgnoreWhitespace: ignWS,
			}, nil, func(h string, ds []model.FileDiff) error {
				out[h] = normalizeDiffs(ds)
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(ignWS=%v): %v", ignWS, err)
			}
			return out
		}

		normal := collect(false)
		if want := []model.FileDiff{{Path: "a.txt", Added: 2, Deleted: 2}}; !reflect.DeepEqual(normal[mWS], want) {
			t.Errorf("normal mWS = %+v, want %+v", normal[mWS], want)
		}
		if want := []model.FileDiff{{Path: "a.txt", Added: 2, Deleted: 2}}; !reflect.DeepEqual(normal[mReal], want) {
			t.Errorf("normal mReal = %+v, want %+v", normal[mReal], want)
		}

		ign := collect(true)
		if _, exists := ign[mWS]; exists {
			t.Errorf("expected whitespace-only merge %s to be omitted under -w, got %+v", mWS, ign[mWS])
		}
		if _, exists := ign[p2WS]; exists {
			t.Errorf("expected whitespace-only branch commit %s to be omitted under -w, got %+v", p2WS, ign[p2WS])
		}
		if want := []model.FileDiff{{Path: "a.txt", Added: 1, Deleted: 1}}; !reflect.DeepEqual(ign[mReal], want) {
			t.Errorf("-w mReal = %+v, want %+v", ign[mReal], want)
		}
	})
}

// Serial test: mutates PATH via installFakeGitScript.
func TestWalkCommitHistoryStream_GitPre231FallbackIgnoreWhitespace(t *testing.T) {
	dir := initTestGitRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")
	t0 := time.Date(2025, 10, 3, 10, 0, 0, 0, time.UTC)

	base := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1\nline2\n")}, nil, "base", t0)
	mainBr := runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")

	setBranchRefCLI(t, dir, "ws-side", base)
	checkoutBranchCLI(t, dir, "ws-side")
	p2WS := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1   \n\tline2\n")}, nil, "p2 ws", t0.Add(time.Hour))

	checkoutBranchCLI(t, dir, mainBr)
	mWS := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("line1   \n\tline2\n")}, nil, "merge ws", t0.Add(2*time.Hour), base, p2WS)

	setBranchRefCLI(t, dir, "real-side", mWS)
	checkoutBranchCLI(t, dir, "real-side")
	p2Real := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("  line1\nline2-mod\n")}, nil, "p2 real", t0.Add(3*time.Hour))

	checkoutBranchCLI(t, dir, mainBr)
	mReal := commitFilesAtCLI(t, dir, map[string][]byte{"a.txt": []byte("  line1\nline2-mod\n")}, nil, "merge real", t0.Add(4*time.Hour), mWS, p2Real)

	logFile := filepath.Join(t.TempDir(), "diff-tree.log")
	quotedLog := "'" + strings.ReplaceAll(logFile, "'", "'\\''") + "'"
	installFakeGitScript(t, fmt.Sprintf(`
for arg in "$@"; do
  if [ "$arg" = "--diff-merges=first-parent" ]; then
    echo "fatal: unrecognized argument: --diff-merges=first-parent" >&2
    exit 128
  fi
done
for arg in "$@"; do
  if [ "$arg" = "diff-tree" ]; then
    printf '%%s\n' "$*" >> %s
    break
  fi
done
exec "$REAL_GIT" "$@"
`, quotedLog))

	repoCtx := testRepoContext(dir)
	runCase := func(opts ChurnWalkOptions) (map[string][]model.FileDiff, []string) {
		t.Helper()
		if err := os.WriteFile(logFile, nil, 0o600); err != nil {
			t.Fatalf("truncate log: %v", err)
		}
		got := make(map[string][]model.FileDiff)
		if err := WalkCommitHistoryStream(context.Background(), repoCtx, opts, nil, func(h string, ds []model.FileDiff) error {
			got[h] = normalizeDiffs(ds)
			return nil
		}); err != nil {
			t.Fatalf("WalkCommitHistoryStream fallback(%+v): %v", opts, err)
		}
		data, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatalf("read log: %v", err)
		}
		raw := strings.TrimSpace(string(data))
		var lines []string
		if raw != "" {
			lines = strings.Split(raw, "\n")
		}
		return got, lines
	}

	gotW, linesW := runCase(ChurnWalkOptions{IgnoreWhitespace: true})
	if len(linesW) == 0 {
		t.Fatal("expected fallback diff-tree invocations to be logged")
	}
	for _, line := range linesW {
		fields := strings.Fields(line)
		wIdx := slices.Index(fields, "-w")
		sepIdx := slices.Index(fields, "--")
		if wIdx < 0 || wIdx >= sepIdx {
			t.Errorf("expected diff-tree args to emit -w before '--', got: %q", line)
		}
	}
	if _, exists := gotW[mWS]; exists {
		t.Errorf("fallback -w should omit whitespace-only merge %s, got %+v", mWS, gotW[mWS])
	}
	if want := []model.FileDiff{{Path: "a.txt", Added: 1, Deleted: 1}}; !reflect.DeepEqual(gotW[mReal], want) {
		t.Errorf("fallback -w mReal = %+v, want %+v", gotW[mReal], want)
	}

	gotFastW, linesFastW := runCase(ChurnWalkOptions{Fast: true, IgnoreWhitespace: true})
	if len(linesFastW) == 0 {
		t.Fatal("expected fallback fast diff-tree invocations to be logged")
	}
	for _, line := range linesFastW {
		if !slices.Contains(strings.Fields(line), "-w") {
			t.Errorf("expected fast fallback diff-tree args to include -w, got: %q", line)
		}
	}
	if _, exists := gotFastW[mWS]; exists {
		t.Errorf("fallback fast -w should omit whitespace-only merge %s, got %+v", mWS, gotFastW[mWS])
	}
	if want := []model.FileDiff{{Path: "a.txt", Added: 0, Deleted: 0}}; !reflect.DeepEqual(gotFastW[mReal], want) {
		t.Errorf("fallback fast -w mReal = %+v, want %+v", gotFastW[mReal], want)
	}

	gotNormal, linesNormal := runCase(ChurnWalkOptions{IgnoreWhitespace: false})
	if len(linesNormal) == 0 {
		t.Fatal("expected fallback normal diff-tree invocations to be logged")
	}
	for _, line := range linesNormal {
		if slices.Contains(strings.Fields(line), "-w") {
			t.Errorf("expected normal fallback diff-tree args NOT to include -w, got: %q", line)
		}
	}
	if want := []model.FileDiff{{Path: "a.txt", Added: 2, Deleted: 2}}; !reflect.DeepEqual(gotNormal[mWS], want) {
		t.Errorf("fallback normal mWS = %+v, want %+v", gotNormal[mWS], want)
	}
}

func TestWalkCommitHistoryStream_IgnoreWhitespace_SingleWSCommitEOF(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	runTestGit(t, dir, "config", "core.autocrlf", "false")
	baseTime := time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC)

	c1 := commitFilesAtCLI(t, dir, map[string][]byte{
		"a.txt": []byte("hello world\n"),
	}, nil, "base", baseTime)
	wsHead := commitFilesAtCLI(t, dir, map[string][]byte{
		"a.txt": []byte("hello   world\n"),
	}, nil, "ws-only head", baseTime.Add(time.Minute))

	repoCtx := testRepoContext(dir)
	for _, tc := range []struct {
		name string
		opts ChurnWalkOptions
	}{
		{name: "max-count 1 normal", opts: ChurnWalkOptions{MaxCount: 1, IgnoreWhitespace: true}},
		{name: "max-count 1 fast", opts: ChurnWalkOptions{MaxCount: 1, Fast: true, IgnoreWhitespace: true}},
		{name: "range normal", opts: ChurnWalkOptions{CommitRange: c1 + ".." + wsHead, IgnoreWhitespace: true}},
		{name: "range fast", opts: ChurnWalkOptions{CommitRange: c1 + ".." + wsHead, Fast: true, IgnoreWhitespace: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var count int
			err := WalkCommitHistoryStream(context.Background(), repoCtx, tc.opts, nil, func(commitHash string, ds []model.FileDiff) error {
				count++
				return nil
			})
			if err != nil {
				t.Fatalf("WalkCommitHistoryStream(%+v) failed: %v", tc.opts, err)
			}
			if count != 0 {
				t.Fatalf("expected 0 emitted commits for ws-only head, got %d", count)
			}
		})
	}
}

func TestConsumeChurnLogStream_EdgeCases(t *testing.T) {
	t.Parallel()
	h1 := strings.Repeat("1", 40)
	h2 := strings.Repeat("2", 40)
	h3 := strings.Repeat("3", 40)

	t.Run("unterminated trailing newline at EOF after ws-only commit", func(t *testing.T) {
		stream := "\x1e" + h1 + "\x1f\x00\n"
		var calls int
		err := consumeChurnLogStream(strings.NewReader(stream), false, false, nil, nil, func(string, []model.FileDiff) error {
			calls++
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calls != 0 {
			t.Fatalf("expected 0 commits, got %d", calls)
		}
	})

	t.Run("literal leading newline filename preserved in fast mode", func(t *testing.T) {
		stream := "\x1e" + h1 + "\x1f\x00\n\nfirst.txt\x00\nsecond.txt\x00"
		got := make(map[string][]model.FileDiff)
		err := consumeChurnLogStream(strings.NewReader(stream), true, false, nil, nil, func(h string, ds []model.FileDiff) error {
			got[h] = ds
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []model.FileDiff{
			{Path: "\nfirst.txt"},
			{Path: "\nsecond.txt"},
		}
		if !reflect.DeepEqual(got[h1], want) {
			t.Fatalf("got %+v, want %+v", got[h1], want)
		}
	})

	t.Run("consecutive ws-only commits followed by real commit and empty token", func(t *testing.T) {
		stream := "\x1e" + h1 + "\x1f\x00\n\x1e" + h2 + "\x1f\x00\n\x1e" + h3 + "\x1f\x00\n2\t1\tapp.go\x00\x00"
		got := make(map[string][]model.FileDiff)
		var order []string
		err := consumeChurnLogStream(strings.NewReader(stream), false, false, nil, nil, func(h string, ds []model.FileDiff) error {
			order = append(order, h)
			got[h] = ds
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(order, []string{h3}) {
			t.Fatalf("order = %v, want [%s]", order, h3)
		}
		if want := []model.FileDiff{{Path: "app.go", Added: 2, Deleted: 1}}; !reflect.DeepEqual(got[h3], want) {
			t.Fatalf("got %+v, want %+v", got[h3], want)
		}
	})

	t.Run("standalone empty token after separator newline before EOF", func(t *testing.T) {
		stream := "\x1e" + h1 + "\x1f\x00\n\x00"
		var calls int
		err := consumeChurnLogStream(strings.NewReader(stream), false, false, nil, nil, func(string, []model.FileDiff) error {
			calls++
			return nil
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calls != 0 {
			t.Fatalf("expected 0 commits, got %d", calls)
		}
	})

	t.Run("truncated diff token after separator newline returns ErrUnexpectedEOF", func(t *testing.T) {
		stream := "\x1e" + h1 + "\x1f\x00\n1\t0\ttrunc"
		err := consumeChurnLogStream(strings.NewReader(stream), false, false, nil, nil, func(string, []model.FileDiff) error {
			return nil
		})
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("expected io.ErrUnexpectedEOF, got %v", err)
		}
	})
}

func TestResolveChurnCommitRange(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	h1 := commitTestFile(t, dir, "f1.txt", []byte("1\n"), "c1")
	h2 := commitTestFile(t, dir, "f2.txt", []byte("2\n"), "c2")
	gitDir := testRepoContext(dir).GitDir

	t.Run("valid ranges and single refs", func(t *testing.T) {
		cases := []struct {
			name        string
			commitRange string
			wantRev     string
			wantEmpty   bool
		}{
			{name: "empty defaults to HEAD", commitRange: "", wantRev: h2, wantEmpty: false},
			{name: "two-dot a..b", commitRange: h1 + ".." + h2, wantRev: h1 + ".." + h2, wantEmpty: false},
			{name: "two-dot ..b", commitRange: ".." + h1, wantRev: h1, wantEmpty: false},
			{name: "two-dot a..", commitRange: h1 + "..", wantRev: h1 + ".." + h2, wantEmpty: false},
			{name: "same-ref hash a..a", commitRange: h1 + ".." + h1, wantRev: "", wantEmpty: true},
			{name: "same-ref HEAD..HEAD", commitRange: "HEAD..HEAD", wantRev: "", wantEmpty: true},
			{name: "single ref", commitRange: h1, wantRev: h1, wantEmpty: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotRev, gotEmpty, err := resolveChurnCommitRange(context.Background(), gitDir, tc.commitRange)
				if err != nil {
					t.Fatalf("resolveChurnCommitRange(%q) unexpected error: %v", tc.commitRange, err)
				}
				if gotRev != tc.wantRev || gotEmpty != tc.wantEmpty {
					t.Errorf("resolveChurnCommitRange(%q) = (%q, %v), want (%q, %v)",
						tc.commitRange, gotRev, gotEmpty, tc.wantRev, tc.wantEmpty)
				}
			})
		}
	})

	t.Run("symmetric and malformed ranges return ExitCodeError(1)", func(t *testing.T) {
		cases := []struct {
			name           string
			commitRange    string
			wantContain    string
			wantNotContain string
		}{
			{
				name:        "symmetric range a...b",
				commitRange: h1 + "..." + h2,
				wantContain: "symmetric range '...' is not supported",
			},
			{
				name:           "malformed multi-dot a..b..c falls through to resolveCommitHash",
				commitRange:    h1 + ".." + h2 + ".." + h1,
				wantNotContain: "symmetric range",
			},
			{
				// Current behavior: strings.Contains(commitRange, "...") matches "...."
				// before strings.Cut(commitRange, ".."), so a....b returns ExitCodeError(1)
				// via the symmetric-range guard rather than falling through to resolveCommitHash.
				name:        "malformed four-dot a....b",
				commitRange: h1 + "...." + h2,
				wantContain: "symmetric range",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotRev, gotEmpty, err := resolveChurnCommitRange(context.Background(), gitDir, tc.commitRange)
				if err == nil {
					t.Fatalf("resolveChurnCommitRange(%q) expected error, got (%q, %v)", tc.commitRange, gotRev, gotEmpty)
				}
				var exitErr *model.ExitCodeError
				if !errors.As(err, &exitErr) || exitErr.Code != 1 {
					t.Fatalf("resolveChurnCommitRange(%q) expected ExitCodeError(1), got %T: %v", tc.commitRange, err, err)
				}
				if tc.wantContain != "" && !strings.Contains(err.Error(), tc.wantContain) {
					t.Errorf("error = %q, want substring %q", err.Error(), tc.wantContain)
				}
				if tc.wantNotContain != "" && strings.Contains(err.Error(), tc.wantNotContain) {
					t.Errorf("error = %q, did not expect substring %q", err.Error(), tc.wantNotContain)
				}
			})
		}
	})

	t.Run("canceled context returns context.Canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, err := resolveChurnCommitRange(ctx, gitDir, h1+".."+h2)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err = %v, want context.Canceled", err)
		}
	})
}
