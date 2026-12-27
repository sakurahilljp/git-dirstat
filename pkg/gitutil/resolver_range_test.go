package gitutil

import (
	"context"
	"strings"
	"testing"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestFormatComparisonRange_NilInputs(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)
	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
	c2 := commitTestFile(t, dir, "a.txt", []byte("two\n"), "commit 2")
	repoCtx := testRepoContext(dir)
	s1 := c1[:7]
	s2 := c2[:7]

	if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, nil); got != "" {
		t.Errorf("nil resolved with repoCtx = %q, want empty string", got)
	}
	if got := FormatComparisonRange(context.Background(), nil, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, nil); got != "" {
		t.Errorf("nil resolved with nil repoCtx = %q, want empty string", got)
	}

	tests := []struct {
		name     string
		opts     model.CommitOptions
		resolved *ResolvedCommits
		want     string
	}{
		{
			name:     "WorkingTree with nil repoCtx and HeadHash",
			opts:     model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadHash: c2},
			want:     "Working Tree (" + s2 + ")",
		},
		{
			name:     "WorkingTree with nil repoCtx and empty HeadHash",
			opts:     model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			resolved: &ResolvedCommits{IsWorkingTree: true},
			want:     "Working Tree",
		},
		{
			name: "CommitToHead with nil repoCtx and empty ToCommit",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: c1,
			},
			resolved: &ResolvedCommits{HeadHash: c2, FromHash: c1, ToHash: c2},
			want:     s1 + "..HEAD (" + s2 + ")",
		},
		{
			name: "CommitToHead with nil repoCtx and empty ToHash",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: c1,
			},
			resolved: &ResolvedCommits{FromHash: c1},
			want:     s1 + "..HEAD",
		},
		{
			name: "TwoDot with nil repoCtx",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: "main",
				ToCommit:   "HEAD",
			},
			resolved: &ResolvedCommits{},
			want:     "main..HEAD",
		},
		{
			name: "TwoCommits with nil repoCtx",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoCommits,
				FromCommit: c1,
				ToCommit:   c2,
			},
			resolved: &ResolvedCommits{FromHash: c1, ToHash: c2},
			want:     s1 + ".." + s2,
		},
		{
			name: "ThreeDot with nil repoCtx",
			opts: model.CommitOptions{
				SpecType: model.CommitSpecThreeDot,
				Commit1:  "feature-a",
				Commit2:  c2,
			},
			resolved: &ResolvedCommits{FromHash: c1, ToHash: c2},
			want:     "feature-a..." + s2,
		},
		{
			name:     "Unknown spec type with nil repoCtx",
			opts:     model.CommitOptions{SpecType: model.CommitSpecType(999)},
			resolved: &ResolvedCommits{HeadHash: c2},
			want:     "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatComparisonRange(context.Background(), nil, tc.opts, tc.resolved)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatComparisonRange_WorkingTree(t *testing.T) {
	t.Parallel()
	t.Run("branch only", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutTestBranch(t, dir, "main", c1, true)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main)")
		}
	})

	t.Run("branch and lightweight tag", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutTestBranch(t, dir, "main", c1, true)
		createTestLightweightTag(t, dir, "v1.0.0", c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main, v1.0.0)")
		}
	})

	t.Run("branch and annotated tag", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutTestBranch(t, dir, "main", c1, true)
		createTestAnnotatedTag(t, dir, "v2.0.0", c1, "release v2.0.0")
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, v2.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main, v2.0.0)")
		}
	})

	t.Run("detached HEAD with lightweight tag", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		createTestLightweightTag(t, dir, "v1.0.0", c1)
		detachTestHead(t, dir, c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v1.0.0)")
		}
	})

	t.Run("detached HEAD with annotated tag", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		createTestAnnotatedTag(t, dir, "v2.1.0", c1, "annotated")
		detachTestHead(t, dir, c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v2.1.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v2.1.0)")
		}
	})

	t.Run("detached HEAD without tag", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		detachTestHead(t, dir, c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		want := "Working Tree (" + c1[:7] + ")"
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("branch name equal to tag name avoids duplicate", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutTestBranch(t, dir, "v1.0.0", c1, true)
		createTestLightweightTag(t, dir, "v1.0.0", c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v1.0.0)")
		}
	})

	t.Run("multiple tags pick alphabetically first deterministically", func(t *testing.T) {
		dir := initTestGitRepo(t)
		c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutTestBranch(t, dir, "main", c1, true)
		createTestLightweightTag(t, dir, "z-release", c1)
		createTestAnnotatedTag(t, dir, "m-release", c1, "middle")
		createTestLightweightTag(t, dir, "a-release", c1)
		repoCtx := testRepoContext(dir)

		resolved, err := ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, a-release)" {
			t.Errorf("branch+multi-tag got %q, want %q", got, "Working Tree (main, a-release)")
		}

		detachTestHead(t, dir, c1)
		resolved, err = ResolveCommits(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (a-release)" {
			t.Errorf("detached+multi-tag got %q, want %q", got, "Working Tree (a-release)")
		}
	})
}

func TestFormatComparisonRange_ModesAndEndpoints(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	c1 := commitTestFile(t, dir, "a.txt", []byte("one\n"), "commit 1")
	c2 := commitTestFile(t, dir, "a.txt", []byte("two\n"), "commit 2")
	c3 := commitTestFile(t, dir, "a.txt", []byte("three\n"), "commit 3")

	checkoutTestBranch(t, dir, "main", c3, true)
	checkoutTestBranch(t, dir, "feature-base", c1, true)
	checkoutTestBranch(t, dir, "main", c3, false)

	createTestLightweightTag(t, dir, "v1.0.0", c1)
	createTestLightweightTag(t, dir, "b-tag", c2)
	createTestAnnotatedTag(t, dir, "a-tag", c2, "annotated on c2")
	createTestAnnotatedTag(t, dir, "v3.0.0", c3, "release 3")

	repoCtx := testRepoContext(dir)
	s1 := c1[:7]
	s2 := c2[:7]
	s3 := c3[:7]

	tests := []struct {
		name           string
		opts           model.CommitOptions
		want           string
		manualResolved bool
		manualFrom     string
		manualTo       string
	}{
		{
			name: "CommitToHead with tag input avoids duplicate and defaults empty ToCommit to HEAD",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: "v1.0.0",
			},
			want: "v1.0.0..HEAD (main, v3.0.0)",
		},
		{
			name: "CommitToHead with refs/tags/ prefix avoids duplicate",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: "refs/tags/v1.0.0",
			},
			want: "refs/tags/v1.0.0..HEAD (main, v3.0.0)",
		},
		{
			name: "CommitToHead with full 40-char SHA shortens to 7 and annotates tag",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: c1,
			},
			want: s1 + " (v1.0.0)..HEAD (main, v3.0.0)",
		},
		{
			name: "CommitToHead with uppercase 40-char SHA shortens to 7 and annotates first alphabetical tag",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: strings.ToUpper(c2),
			},
			want: strings.ToUpper(s2) + " (a-tag)..HEAD (main, v3.0.0)",
		},
		{
			name: "CommitToHead with non-hex branch name kept intact and annotated with tag",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: "feature-base",
			},
			want: "feature-base (v1.0.0)..HEAD (main, v3.0.0)",
		},
		{
			name: "TwoDot with HEAD as right endpoint",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: "v1.0.0",
				ToCommit:   "HEAD",
			},
			want: "v1.0.0..HEAD (main, v3.0.0)",
		},
		{
			name: "TwoDot with HEAD as left endpoint",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: "HEAD",
				ToCommit:   "refs/tags/v1.0.0",
			},
			want: "HEAD (main, v3.0.0)..refs/tags/v1.0.0",
		},
		{
			name: "TwoDot with full SHAs annotates tags and picks alphabetically first",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: c1,
				ToCommit:   c2,
			},
			want: s1 + " (v1.0.0).." + s2 + " (a-tag)",
		},
		{
			name: "TwoDot with explicit empty ToCommit defaults to HEAD",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: "v1.0.0",
				ToCommit:   "   ",
			},
			want:           "v1.0.0..HEAD (main, v3.0.0)",
			manualResolved: true,
			manualFrom:     c1,
			manualTo:       c3,
		},
		{
			name: "TwoCommits with full SHAs and whitespace trimming",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoCommits,
				FromCommit: "  " + c1 + "  ",
				ToCommit:   "  " + c3 + "  ",
			},
			want:           s1 + " (v1.0.0).." + s3 + " (v3.0.0)",
			manualResolved: true,
			manualFrom:     c1,
			manualTo:       c3,
		},
		{
			name: "TwoCommits with 12-char hex prefix shortens to 7",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoCommits,
				FromCommit: c1[:12],
				ToCommit:   "a-tag",
			},
			want: s1 + " (v1.0.0)..a-tag",
		},
		{
			name: "TwoCommits with refs/tags/ on annotated tag does not duplicate",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoCommits,
				FromCommit: "refs/tags/a-tag",
				ToCommit:   "refs/tags/v3.0.0",
			},
			want: "refs/tags/a-tag..refs/tags/v3.0.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var (
				resolved *ResolvedCommits
				err      error
			)
			if tc.manualResolved {
				resolved = &ResolvedCommits{
					HeadHash: c3,
					FromHash: tc.manualFrom,
					ToHash:   tc.manualTo,
				}
			} else {
				resolved, err = ResolveCommits(context.Background(), repoCtx, tc.opts)
				if err != nil {
					t.Fatalf("ResolveCommits failed: %v", err)
				}
			}

			got := FormatComparisonRange(context.Background(), repoCtx, tc.opts, resolved)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("non-hex branch longer than 7 chars without tag is kept intact", func(t *testing.T) {
		c4 := commitTestFile(t, dir, "b.txt", []byte("four\n"), "commit 4")
		checkoutTestBranch(t, dir, "untagged-branch", c4, true)
		opts := model.CommitOptions{
			SpecType:   model.CommitSpecTwoDot,
			FromCommit: "v1.0.0",
			ToCommit:   "untagged-branch",
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); got != "v1.0.0..untagged-branch" {
			t.Errorf("got %q, want %q", got, "v1.0.0..untagged-branch")
		}
	})

	t.Run("unknown spec type returns empty string", func(t *testing.T) {
		got := FormatComparisonRange(context.Background(), repoCtx, model.CommitOptions{SpecType: model.CommitSpecType(999)}, &ResolvedCommits{
			HeadHash: c3,
		})
		if got != "" {
			t.Errorf("got %q, want empty string", got)
		}
	})
}

func TestFormatComparisonRange_ThreeDot(t *testing.T) {
	t.Parallel()
	dir := initTestGitRepo(t)

	base := commitTestFile(t, dir, "base.txt", []byte("base\n"), "base commit")
	createTestLightweightTag(t, dir, "v0.0.1-base", base)

	checkoutTestBranch(t, dir, "branch-a", base, true)
	c1Untagged := commitTestFile(t, dir, "a.txt", []byte("a1\n"), "branch-a commit 1")
	c1Tagged := commitTestFile(t, dir, "a.txt", []byte("a2\n"), "branch-a commit 2")
	createTestAnnotatedTag(t, dir, "v1.0.0-c1", c1Tagged, "c1 tag")

	checkoutTestBranch(t, dir, "branch-b", base, true)
	c2 := commitTestFile(t, dir, "b.txt", []byte("b1\n"), "branch-b commit 1")
	createTestLightweightTag(t, dir, "z-c2", c2)
	createTestLightweightTag(t, dir, "a-c2", c2)

	repoCtx := testRepoContext(dir)

	t.Run("untagged c1 does not inherit merge-base tag", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  c1Untagged,
			Commit2:  c2,
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if resolved.FromHash != base {
			t.Fatalf("expected merge-base %s, got %s", base, resolved.FromHash)
		}
		want := c1Untagged[:7] + "..." + c2[:7] + " (a-c2)"
		if got := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("tagged c1 uses c1 tag rather than merge-base tag", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  c1Tagged,
			Commit2:  c2,
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if resolved.FromHash != base {
			t.Fatalf("expected merge-base %s, got %s", base, resolved.FromHash)
		}
		want := c1Tagged[:7] + " (v1.0.0-c1)..." + c2[:7] + " (a-c2)"
		if got := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("refs/tags c1 and HEAD c2", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  "refs/tags/v1.0.0-c1",
			Commit2:  "HEAD",
		}
		resolved, err := ResolveCommits(context.Background(), repoCtx, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		want := "refs/tags/v1.0.0-c1...HEAD (branch-b, a-c2)"
		if got := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("empty Commit2 defaults to HEAD", func(t *testing.T) {
		headHash, err := resolveCommitHash(context.Background(), repoCtx.GitDir, "HEAD")
		if err != nil {
			t.Fatalf("resolveCommitHash(HEAD) failed: %v", err)
		}
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  "branch-a",
			Commit2:  "",
		}
		resolved := &ResolvedCommits{
			HeadHash: headHash,
			ToHash:   headHash,
		}
		want := "branch-a (v1.0.0-c1)...HEAD (branch-b, a-c2)"
		if got := FormatComparisonRange(context.Background(), repoCtx, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestDescribeHead_SkipsBranchMatchingTag(t *testing.T) {
	t.Parallel()
	hash := "1111111111111111111111111111111111111111"
	tagMap := map[string][]string{
		hash: {"v1.0.0", "v1.0.1"},
	}
	if got := describeHead("v1.0.0", hash, tagMap); got != "v1.0.0, v1.0.1" {
		t.Errorf("describeHead = %q, want %q", got, "v1.0.0, v1.0.1")
	}
}

func TestIsHexPrefixOf(t *testing.T) {
	t.Parallel()
	full := "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "empty", raw: "", want: false},
		{name: "longer than full", raw: full + "0", want: false},
		{name: "non-hex char", raw: "0123456g", want: false},
		{name: "hex but mismatched prefix", raw: "deadbeef", want: false},
		{name: "valid lowercase prefix", raw: "01234567", want: true},
		{name: "valid uppercase prefix", raw: "0123456789ABCDEF", want: true},
		{name: "valid full hash", raw: full, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isHexPrefixOf(tc.raw, full); got != tc.want {
				t.Errorf("isHexPrefixOf(%q, %q) = %v, want %v", tc.raw, full, got, tc.want)
			}
		})
	}
}
