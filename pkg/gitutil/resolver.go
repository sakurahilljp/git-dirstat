package gitutil

import (
	"fmt"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// ResolvedCommits contains the resolved commits to compare.
type ResolvedCommits struct {
	IsWorkingTree bool
	HeadCommit    *object.Commit
	FromCommit    *object.Commit
	ToCommit      *object.Commit
}

// ResolveCommits resolves the commit specifications into git commit objects.
func ResolveCommits(repo *git.Repository, opts model.CommitOptions) (*ResolvedCommits, error) {
	// Always resolve HEAD first to ensure valid reference
	headCommit, err := resolveCommit(repo, "HEAD")
	if err != nil {
		return nil, err
	}

	switch opts.SpecType {
	case model.CommitSpecWorkingTree:
		return &ResolvedCommits{
			IsWorkingTree: true,
			HeadCommit:    headCommit,
			FromCommit:    headCommit,
		}, nil

	case model.CommitSpecCommitToHead:
		from, err := resolveCommit(repo, opts.FromCommit)
		if err != nil {
			return nil, err
		}
		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadCommit:    headCommit,
			FromCommit:    from,
			ToCommit:      headCommit,
		}, nil

	case model.CommitSpecTwoDot, model.CommitSpecTwoCommits:
		from, err := resolveCommit(repo, opts.FromCommit)
		if err != nil {
			return nil, err
		}
		to, err := resolveCommit(repo, opts.ToCommit)
		if err != nil {
			return nil, err
		}
		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadCommit:    headCommit,
			FromCommit:    from,
			ToCommit:      to,
		}, nil

	case model.CommitSpecThreeDot:
		c1, err := resolveCommit(repo, opts.Commit1)
		if err != nil {
			return nil, err
		}
		c2, err := resolveCommit(repo, opts.Commit2)
		if err != nil {
			return nil, err
		}

		bases, err := c1.MergeBase(c2)
		if err != nil || len(bases) == 0 {
			return nil, model.NewRuntimeError("no common ancestor found between %q and %q", opts.Commit1, opts.Commit2)
		}

		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadCommit:    headCommit,
			FromCommit:    bases[0],
			ToCommit:      c2,
		}, nil

	default:
		return nil, model.NewRuntimeError("unknown commit spec type: %v", opts.SpecType)
	}
}

func resolveCommit(repo *git.Repository, refStr string) (*object.Commit, error) {
	hash, err := repo.ResolveRevision(plumbing.Revision(refStr))
	if err != nil {
		return nil, model.NewRuntimeError("failed to resolve revision %q: %w", refStr, err)
	}
	commit, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, model.NewRuntimeError("failed to find commit %q (%s): %w", refStr, hash.String(), err)
	}
	return commit, nil
}

// FormatComparisonRange returns a human-readable comparison range label (including branch/tag
// annotations when resolved) for display in the TUI header.
func FormatComparisonRange(repo *git.Repository, opts model.CommitOptions, resolved *ResolvedCommits) string {
	if resolved == nil {
		return ""
	}

	targetHashes := make(map[plumbing.Hash]struct{}, 4)
	addTarget := func(c *object.Commit) {
		if c != nil && !c.Hash.IsZero() {
			targetHashes[c.Hash] = struct{}{}
		}
	}
	addTarget(resolved.HeadCommit)
	if opts.SpecType != model.CommitSpecThreeDot {
		addTarget(resolved.FromCommit)
	}
	addTarget(resolved.ToCommit)

	var c1Commit *object.Commit
	if opts.SpecType == model.CommitSpecThreeDot && repo != nil {
		if c1Ref := strings.TrimSpace(opts.Commit1); c1Ref != "" {
			if c, err := resolveCommit(repo, c1Ref); err == nil {
				c1Commit = c
				addTarget(c)
			}
		}
	}

	var headBranch string
	tagMap := make(map[plumbing.Hash][]string)
	if repo != nil {
		if headRef, err := repo.Head(); err == nil && headRef != nil && headRef.Name().IsBranch() {
			headBranch = headRef.Name().Short()
		}
		if len(targetHashes) > 0 {
			tagMap = collectTagsForCommits(repo, targetHashes)
		}
	}

	switch opts.SpecType {
	case model.CommitSpecWorkingTree:
		if desc := describeHead(headBranch, resolved.HeadCommit, tagMap); desc != "" {
			return "Working Tree (" + desc + ")"
		}
		return "Working Tree"

	case model.CommitSpecCommitToHead, model.CommitSpecTwoDot, model.CommitSpecTwoCommits:
		toRef := strings.TrimSpace(opts.ToCommit)
		if toRef == "" {
			toRef = "HEAD"
		}
		return formatRangeEndpoint(opts.FromCommit, resolved.FromCommit, headBranch, tagMap) +
			".." +
			formatRangeEndpoint(toRef, resolved.ToCommit, headBranch, tagMap)

	case model.CommitSpecThreeDot:
		c2Ref := strings.TrimSpace(opts.Commit2)
		if c2Ref == "" {
			c2Ref = "HEAD"
		}
		return formatRangeEndpoint(opts.Commit1, c1Commit, headBranch, tagMap) +
			"..." +
			formatRangeEndpoint(c2Ref, resolved.ToCommit, headBranch, tagMap)

	default:
		return ""
	}
}

func collectTagsForCommits(repo *git.Repository, targetHashes map[plumbing.Hash]struct{}) map[plumbing.Hash][]string {
	result := make(map[plumbing.Hash][]string)
	iter, err := repo.Tags()
	if err != nil {
		return result
	}
	defer iter.Close()

	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		if ref == nil {
			return nil
		}
		name := ref.Name().Short()
		if _, ok := targetHashes[ref.Hash()]; ok {
			result[ref.Hash()] = append(result[ref.Hash()], name)
			return nil
		}
		tagObj, err := repo.TagObject(ref.Hash())
		if err != nil || tagObj == nil {
			return nil
		}
		if tagObj.TargetType == plumbing.CommitObject {
			if _, ok := targetHashes[tagObj.Target]; ok {
				result[tagObj.Target] = append(result[tagObj.Target], name)
			}
			return nil
		}
		if c, err := tagObj.Commit(); err == nil && c != nil {
			if _, ok := targetHashes[c.Hash]; ok {
				result[c.Hash] = append(result[c.Hash], name)
			}
		}
		return nil
	})

	for h := range result {
		sort.Strings(result[h])
	}
	return result
}

func describeHead(headBranch string, commit *object.Commit, tagMap map[plumbing.Hash][]string) string {
	var parts []string
	if headBranch != "" {
		parts = append(parts, headBranch)
	}
	if commit != nil {
		for _, t := range tagMap[commit.Hash] {
			if t != headBranch {
				parts = append(parts, t)
				break
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", ")
	}
	if commit != nil {
		return shortCommitHash(commit.Hash.String())
	}
	return ""
}

func formatRangeEndpoint(rawRef string, commit *object.Commit, headBranch string, tagMap map[plumbing.Hash][]string) string {
	rawRef = strings.TrimSpace(rawRef)
	if rawRef == "HEAD" {
		if desc := describeHead(headBranch, commit, tagMap); desc != "" {
			return "HEAD (" + desc + ")"
		}
		return "HEAD"
	}

	displayRef := rawRef
	if commit != nil && len(rawRef) > shortHashLen && isHexPrefixOf(rawRef, commit.Hash.String()) {
		displayRef = shortCommitHash(rawRef)
	}

	normInput := strings.TrimPrefix(rawRef, "refs/tags/")
	if commit != nil {
		tags := tagMap[commit.Hash]
		for _, t := range tags {
			if t == normInput {
				return displayRef
			}
		}
		if len(tags) > 0 {
			return fmt.Sprintf("%s (%s)", displayRef, tags[0])
		}
	}
	return displayRef
}

func isHexPrefixOf(raw, fullHash string) bool {
	if len(raw) == 0 || len(raw) > len(fullHash) {
		return false
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return strings.HasPrefix(strings.ToLower(fullHash), strings.ToLower(raw))
}
