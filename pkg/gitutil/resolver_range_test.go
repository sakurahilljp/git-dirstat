package gitutil

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func checkoutBranchAt(t *testing.T, repo *git.Repository, name string, hash plumbing.Hash, create bool) {
	t.Helper()
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	opts := git.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName(name),
		Create: create,
		Force:  true,
	}
	if create {
		opts.Hash = hash
	}
	if err := wt.Checkout(&opts); err != nil {
		t.Fatalf("failed to checkout branch %q: %v", name, err)
	}
}

func detachHeadAt(t *testing.T, repo *git.Repository, hash plumbing.Hash) {
	t.Helper()
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("failed to get worktree: %v", err)
	}
	if err := wt.Checkout(&git.CheckoutOptions{
		Hash:  hash,
		Force: true,
	}); err != nil {
		t.Fatalf("failed to detach HEAD at %s: %v", hash, err)
	}
}

func createLightweightTag(t *testing.T, repo *git.Repository, name string, hash plumbing.Hash) {
	t.Helper()
	if _, err := repo.CreateTag(name, hash, nil); err != nil {
		t.Fatalf("failed to create lightweight tag %q: %v", name, err)
	}
}

func createAnnotatedTag(t *testing.T, repo *git.Repository, name string, hash plumbing.Hash, msg string) {
	t.Helper()
	if _, err := repo.CreateTag(name, hash, &git.CreateTagOptions{
		Tagger: &object.Signature{
			Name:  "Tagger",
			Email: "tagger@example.com",
			When:  time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		Message: msg,
	}); err != nil {
		t.Fatalf("failed to create annotated tag %q: %v", name, err)
	}
}

func TestFormatComparisonRange_NilInputs(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
	c2 := addCommit(t, repo, dir, "a.txt", []byte("two\n"), "commit 2")
	commit1, err := repo.CommitObject(c1)
	if err != nil {
		t.Fatalf("failed to load c1: %v", err)
	}
	commit2, err := repo.CommitObject(c2)
	if err != nil {
		t.Fatalf("failed to load c2: %v", err)
	}
	s1 := c1.String()[:7]
	s2 := c2.String()[:7]

	if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, nil); got != "" {
		t.Errorf("nil resolved with repo = %q, want empty string", got)
	}
	if got := FormatComparisonRange(nil, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, nil); got != "" {
		t.Errorf("nil resolved with nil repo = %q, want empty string", got)
	}

	tests := []struct {
		name     string
		opts     model.CommitOptions
		resolved *ResolvedCommits
		want     string
	}{
		{
			name:     "WorkingTree with nil repo and HeadCommit",
			opts:     model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			resolved: &ResolvedCommits{IsWorkingTree: true, HeadCommit: commit2},
			want:     "Working Tree (" + s2 + ")",
		},
		{
			name:     "WorkingTree with nil repo and nil HeadCommit",
			opts:     model.CommitOptions{SpecType: model.CommitSpecWorkingTree},
			resolved: &ResolvedCommits{IsWorkingTree: true},
			want:     "Working Tree",
		},
		{
			name: "CommitToHead with nil repo and empty ToCommit",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: c1.String(),
			},
			resolved: &ResolvedCommits{HeadCommit: commit2, FromCommit: commit1, ToCommit: commit2},
			want:     s1 + "..HEAD (" + s2 + ")",
		},
		{
			name: "CommitToHead with nil repo and nil ToCommit",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: c1.String(),
			},
			resolved: &ResolvedCommits{FromCommit: commit1},
			want:     s1 + "..HEAD",
		},
		{
			name: "TwoDot with nil repo",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoDot,
				FromCommit: "main",
				ToCommit:   "HEAD",
			},
			resolved: &ResolvedCommits{},
			want:     "main..HEAD",
		},
		{
			name: "TwoCommits with nil repo",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecTwoCommits,
				FromCommit: c1.String(),
				ToCommit:   c2.String(),
			},
			resolved: &ResolvedCommits{FromCommit: commit1, ToCommit: commit2},
			want:     s1 + ".." + s2,
		},
		{
			name: "ThreeDot with nil repo",
			opts: model.CommitOptions{
				SpecType: model.CommitSpecThreeDot,
				Commit1:  "feature-a",
				Commit2:  c2.String(),
			},
			resolved: &ResolvedCommits{FromCommit: commit1, ToCommit: commit2},
			want:     "feature-a..." + s2,
		},
		{
			name:     "Unknown spec type with nil repo",
			opts:     model.CommitOptions{SpecType: model.CommitSpecType(999)},
			resolved: &ResolvedCommits{HeadCommit: commit2},
			want:     "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatComparisonRange(nil, tc.opts, tc.resolved)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatComparisonRange_WorkingTree(t *testing.T) {
	t.Run("branch only", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutBranchAt(t, repo, "main", c1, true)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main)")
		}
	})

	t.Run("branch and lightweight tag", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutBranchAt(t, repo, "main", c1, true)
		createLightweightTag(t, repo, "v1.0.0", c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main, v1.0.0)")
		}
	})

	t.Run("branch and annotated tag", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutBranchAt(t, repo, "main", c1, true)
		createAnnotatedTag(t, repo, "v2.0.0", c1, "release v2.0.0")

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, v2.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (main, v2.0.0)")
		}
	})

	t.Run("detached HEAD with lightweight tag", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		createLightweightTag(t, repo, "v1.0.0", c1)
		detachHeadAt(t, repo, c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v1.0.0)")
		}
	})

	t.Run("detached HEAD with annotated tag", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		createAnnotatedTag(t, repo, "v2.1.0", c1, "annotated")
		detachHeadAt(t, repo, c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v2.1.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v2.1.0)")
		}
	})

	t.Run("detached HEAD without tag", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		detachHeadAt(t, repo, c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		want := "Working Tree (" + c1.String()[:7] + ")"
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("branch name equal to tag name avoids duplicate", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutBranchAt(t, repo, "v1.0.0", c1, true)
		createLightweightTag(t, repo, "v1.0.0", c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (v1.0.0)" {
			t.Errorf("got %q, want %q", got, "Working Tree (v1.0.0)")
		}
	})

	t.Run("multiple tags pick alphabetically first deterministically", func(t *testing.T) {
		dir, repo := createTempGitRepo(t)
		defer os.RemoveAll(dir)

		c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
		checkoutBranchAt(t, repo, "main", c1, true)
		createLightweightTag(t, repo, "z-release", c1)
		createAnnotatedTag(t, repo, "m-release", c1, "middle")
		createLightweightTag(t, repo, "a-release", c1)

		resolved, err := ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (main, a-release)" {
			t.Errorf("branch+multi-tag got %q, want %q", got, "Working Tree (main, a-release)")
		}

		detachHeadAt(t, repo, c1)
		resolved, err = ResolveCommits(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree})
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecWorkingTree}, resolved); got != "Working Tree (a-release)" {
			t.Errorf("detached+multi-tag got %q, want %q", got, "Working Tree (a-release)")
		}
	})
}

func TestFormatComparisonRange_ModesAndEndpoints(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	c1 := addCommit(t, repo, dir, "a.txt", []byte("one\n"), "commit 1")
	c2 := addCommit(t, repo, dir, "a.txt", []byte("two\n"), "commit 2")
	c3 := addCommit(t, repo, dir, "a.txt", []byte("three\n"), "commit 3")

	checkoutBranchAt(t, repo, "main", c3, true)
	checkoutBranchAt(t, repo, "feature-base", c1, true)
	checkoutBranchAt(t, repo, "main", c3, false)

	createLightweightTag(t, repo, "v1.0.0", c1)
	createLightweightTag(t, repo, "b-tag", c2)
	createAnnotatedTag(t, repo, "a-tag", c2, "annotated on c2")
	createAnnotatedTag(t, repo, "v3.0.0", c3, "release 3")

	s1 := c1.String()[:7]
	s2 := c2.String()[:7]
	s3 := c3.String()[:7]

	tests := []struct {
		name           string
		opts           model.CommitOptions
		want           string
		manualResolved bool
		manualFrom     plumbing.Hash
		manualTo       plumbing.Hash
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
				FromCommit: c1.String(),
			},
			want: s1 + " (v1.0.0)..HEAD (main, v3.0.0)",
		},
		{
			name: "CommitToHead with uppercase 40-char SHA shortens to 7 and annotates first alphabetical tag",
			opts: model.CommitOptions{
				SpecType:   model.CommitSpecCommitToHead,
				FromCommit: strings.ToUpper(c2.String()),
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
				FromCommit: c1.String(),
				ToCommit:   c2.String(),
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
				FromCommit: "  " + c1.String() + "  ",
				ToCommit:   "  " + c3.String() + "  ",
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
				FromCommit: c1.String()[:12],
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
				// ResolveCommits rejects empty/space-padded refs; construct resolved directly to test FormatComparisonRange.
				headCommit, hErr := repo.CommitObject(c3)
				fromCommit, fErr := repo.CommitObject(tc.manualFrom)
				toCommit, tErr := repo.CommitObject(tc.manualTo)
				if hErr != nil || fErr != nil || tErr != nil {
					t.Fatalf("failed to load commits: %v %v %v", hErr, fErr, tErr)
				}
				resolved = &ResolvedCommits{
					HeadCommit: headCommit,
					FromCommit: fromCommit,
					ToCommit:   toCommit,
				}
			} else {
				resolved, err = ResolveCommits(repo, tc.opts)
				if err != nil {
					t.Fatalf("ResolveCommits failed: %v", err)
				}
			}

			got := FormatComparisonRange(repo, tc.opts, resolved)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("non-hex branch longer than 7 chars without tag is kept intact", func(t *testing.T) {
		c4 := addCommit(t, repo, dir, "b.txt", []byte("four\n"), "commit 4")
		checkoutBranchAt(t, repo, "untagged-branch", c4, true)
		opts := model.CommitOptions{
			SpecType:   model.CommitSpecTwoDot,
			FromCommit: "v1.0.0",
			ToCommit:   "untagged-branch",
		}
		resolved, err := ResolveCommits(repo, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if got := FormatComparisonRange(repo, opts, resolved); got != "v1.0.0..untagged-branch" {
			t.Errorf("got %q, want %q", got, "v1.0.0..untagged-branch")
		}
	})

	t.Run("unknown spec type returns empty string", func(t *testing.T) {
		headCommit, err := repo.CommitObject(c3)
		if err != nil {
			t.Fatalf("failed to load c3: %v", err)
		}
		got := FormatComparisonRange(repo, model.CommitOptions{SpecType: model.CommitSpecType(999)}, &ResolvedCommits{
			HeadCommit: headCommit,
		})
		if got != "" {
			t.Errorf("got %q, want empty string", got)
		}
	})
}

func TestFormatComparisonRange_ThreeDot(t *testing.T) {
	dir, repo := createTempGitRepo(t)
	defer os.RemoveAll(dir)

	base := addCommit(t, repo, dir, "base.txt", []byte("base\n"), "base commit")
	createLightweightTag(t, repo, "v0.0.1-base", base)

	checkoutBranchAt(t, repo, "branch-a", base, true)
	c1Untagged := addCommit(t, repo, dir, "a.txt", []byte("a1\n"), "branch-a commit 1")
	c1Tagged := addCommit(t, repo, dir, "a.txt", []byte("a2\n"), "branch-a commit 2")
	createAnnotatedTag(t, repo, "v1.0.0-c1", c1Tagged, "c1 tag")

	checkoutBranchAt(t, repo, "branch-b", base, true)
	c2 := addCommit(t, repo, dir, "b.txt", []byte("b1\n"), "branch-b commit 1")
	createLightweightTag(t, repo, "z-c2", c2)
	createLightweightTag(t, repo, "a-c2", c2)

	t.Run("untagged c1 does not inherit merge-base tag", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  c1Untagged.String(),
			Commit2:  c2.String(),
		}
		resolved, err := ResolveCommits(repo, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if resolved.FromCommit.Hash != base {
			t.Fatalf("expected merge-base %s, got %s", base, resolved.FromCommit.Hash)
		}
		want := c1Untagged.String()[:7] + "..." + c2.String()[:7] + " (a-c2)"
		if got := FormatComparisonRange(repo, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("tagged c1 uses c1 tag rather than merge-base tag", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  c1Tagged.String(),
			Commit2:  c2.String(),
		}
		resolved, err := ResolveCommits(repo, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		if resolved.FromCommit.Hash != base {
			t.Fatalf("expected merge-base %s, got %s", base, resolved.FromCommit.Hash)
		}
		want := c1Tagged.String()[:7] + " (v1.0.0-c1)..." + c2.String()[:7] + " (a-c2)"
		if got := FormatComparisonRange(repo, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("refs/tags c1 and HEAD c2", func(t *testing.T) {
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  "refs/tags/v1.0.0-c1",
			Commit2:  "HEAD",
		}
		resolved, err := ResolveCommits(repo, opts)
		if err != nil {
			t.Fatalf("ResolveCommits failed: %v", err)
		}
		want := "refs/tags/v1.0.0-c1...HEAD (branch-b, a-c2)"
		if got := FormatComparisonRange(repo, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("empty Commit2 defaults to HEAD", func(t *testing.T) {
		headCommit, err := resolveCommit(repo, "HEAD")
		if err != nil {
			t.Fatalf("resolveCommit(HEAD) failed: %v", err)
		}
		opts := model.CommitOptions{
			SpecType: model.CommitSpecThreeDot,
			Commit1:  "branch-a",
			Commit2:  "",
		}
		resolved := &ResolvedCommits{
			HeadCommit: headCommit,
			ToCommit:   headCommit,
		}
		want := "branch-a (v1.0.0-c1)...HEAD (branch-b, a-c2)"
		if got := FormatComparisonRange(repo, opts, resolved); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestDescribeHead_SkipsBranchMatchingTag(t *testing.T) {
	c := &object.Commit{Hash: plumbing.NewHash("1111111111111111111111111111111111111111")}
	tagMap := map[plumbing.Hash][]string{
		c.Hash: {"v1.0.0", "v1.0.1"},
	}
	if got := describeHead("v1.0.0", c, tagMap); got != "v1.0.0, v1.0.1" {
		t.Errorf("describeHead = %q, want %q", got, "v1.0.0, v1.0.1")
	}
}

func TestIsHexPrefixOf(t *testing.T) {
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
