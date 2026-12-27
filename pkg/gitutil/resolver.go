package gitutil

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// ResolvedCommits contains the resolved commit hashes to compare.
type ResolvedCommits struct {
	IsWorkingTree bool
	HeadHash      string
	FromHash      string
	ToHash        string
	// Commit1Hash holds the resolved lowercase hash of CommitOptions.Commit1 for
	// CommitSpecThreeDot, allowing FormatComparisonRange to skip a redundant rev-parse.
	Commit1Hash string
}

// ResolveCommits resolves the commit specifications into full lowercase commit object hashes.
func ResolveCommits(ctx context.Context, repoCtx *RepositoryContext, opts model.CommitOptions) (*ResolvedCommits, error) {
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Reuse validated HeadHash captured by OpenRepository when available.
	headHash := normalizeObjectHash(repoCtx.HeadHash)
	if !isValidObjectHash(headHash) || isZeroObjectHash(headHash) {
		var err error
		headHash, err = resolveCommitHash(ctx, repoCtx.GitDir, "HEAD")
		if err != nil {
			return nil, err
		}
	}

	resolveRef := func(ref string) (string, error) {
		if strings.TrimSpace(ref) == "HEAD" {
			return headHash, nil
		}
		return resolveCommitHash(ctx, repoCtx.GitDir, ref)
	}

	switch opts.SpecType {
	case model.CommitSpecWorkingTree:
		return &ResolvedCommits{
			IsWorkingTree: true,
			HeadHash:      headHash,
			FromHash:      headHash,
		}, nil

	case model.CommitSpecCommitToHead:
		from, err := resolveRef(opts.FromCommit)
		if err != nil {
			return nil, err
		}
		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadHash:      headHash,
			FromHash:      from,
			ToHash:        headHash,
		}, nil

	case model.CommitSpecTwoDot, model.CommitSpecTwoCommits:
		from, err := resolveRef(opts.FromCommit)
		if err != nil {
			return nil, err
		}
		to, err := resolveRef(opts.ToCommit)
		if err != nil {
			return nil, err
		}
		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadHash:      headHash,
			FromHash:      from,
			ToHash:        to,
		}, nil

	case model.CommitSpecThreeDot:
		c1, err := resolveRef(opts.Commit1)
		if err != nil {
			return nil, err
		}
		c2, err := resolveRef(opts.Commit2)
		if err != nil {
			return nil, err
		}

		base, err := resolveMergeBase(ctx, repoCtx.GitDir, c1, c2)
		if err != nil {
			return nil, err
		}
		if base == "" {
			return nil, model.NewRuntimeError("no common ancestor found between %q and %q", opts.Commit1, opts.Commit2)
		}

		return &ResolvedCommits{
			IsWorkingTree: false,
			HeadHash:      headHash,
			FromHash:      base,
			ToHash:        c2,
			Commit1Hash:   c1,
		}, nil

	default:
		return nil, model.NewRuntimeError("unknown commit spec type: %v", opts.SpecType)
	}
}

func resolveCommitHash(ctx context.Context, gitDir, refStr string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(refStr)
	if trimmed == "" || strings.HasPrefix(trimmed, "-") {
		return "", model.NewRuntimeError("failed to resolve revision %q: invalid revision", refStr)
	}
	out, err := runGitCommandWithGitDir(ctx, gitDir, nil, "rev-parse", "--verify", "--quiet", trimmed+"^{commit}")
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		var cmdErr *gitCommandError
		if errors.As(err, &cmdErr) && cmdErr.exitCode == 1 && cmdErr.stderr == "" {
			return "", model.NewRuntimeError("failed to resolve revision %q: revision not found", refStr)
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return "", err
		}
		return "", model.NewRuntimeError("failed to resolve revision %q: %w", refStr, err)
	}
	hash := strings.TrimSpace(string(out))
	if !isValidObjectHash(hash) {
		return "", model.NewRuntimeError("failed to resolve revision %q: unexpected hash %q", refStr, hash)
	}
	return normalizeObjectHash(hash), nil
}

// FormatComparisonRange returns a human-readable comparison range label (including branch/tag
// annotations when resolved) for display in the TUI header.
func FormatComparisonRange(ctx context.Context, repoCtx *RepositoryContext, opts model.CommitOptions, resolved *ResolvedCommits) string {
	if resolved == nil {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}

	targetHashes := make(map[string]struct{}, 4)
	addTarget := func(hash string) {
		norm := normalizeObjectHash(hash)
		if !isZeroObjectHash(norm) {
			targetHashes[norm] = struct{}{}
		}
	}
	addTarget(resolved.HeadHash)
	if opts.SpecType != model.CommitSpecThreeDot {
		addTarget(resolved.FromHash)
	}
	addTarget(resolved.ToHash)

	var c1Hash string
	gitDir := ""
	if repoCtx != nil {
		gitDir = strings.TrimSpace(repoCtx.GitDir)
	}

	if opts.SpecType == model.CommitSpecThreeDot {
		normC1 := normalizeObjectHash(resolved.Commit1Hash)
		if isValidObjectHash(normC1) && !isZeroObjectHash(normC1) {
			c1Hash = normC1
			addTarget(normC1)
		} else if gitDir != "" {
			if c1Ref := strings.TrimSpace(opts.Commit1); c1Ref != "" {
				if h, err := resolveCommitHash(ctx, gitDir, c1Ref); err == nil {
					c1Hash = h
					addTarget(h)
				}
			}
		}
	}

	var headBranch string
	tagMap := make(map[string][]string)
	if gitDir != "" {
		if out, err := runGitCommandWithGitDir(ctx, gitDir, nil, "symbolic-ref", "--quiet", "HEAD"); err == nil {
			headRef := strings.TrimSpace(string(out))
			if strings.HasPrefix(headRef, "refs/heads/") {
				headBranch = strings.TrimPrefix(headRef, "refs/heads/")
			}
		}
		if len(targetHashes) > 0 {
			if cliResult, ok := collectTagsViaGitCLI(ctx, gitDir, targetHashes); ok {
				tagMap = cliResult
			}
		}
	}

	switch opts.SpecType {
	case model.CommitSpecWorkingTree:
		if desc := describeHead(headBranch, resolved.HeadHash, tagMap); desc != "" {
			return "Working Tree (" + desc + ")"
		}
		return "Working Tree"

	case model.CommitSpecCommitToHead, model.CommitSpecTwoDot, model.CommitSpecTwoCommits:
		toRef := strings.TrimSpace(opts.ToCommit)
		if toRef == "" {
			toRef = "HEAD"
		}
		return formatRangeEndpoint(opts.FromCommit, resolved.FromHash, headBranch, tagMap) +
			".." +
			formatRangeEndpoint(toRef, resolved.ToHash, headBranch, tagMap)

	case model.CommitSpecThreeDot:
		c2Ref := strings.TrimSpace(opts.Commit2)
		if c2Ref == "" {
			c2Ref = "HEAD"
		}
		return formatRangeEndpoint(opts.Commit1, c1Hash, headBranch, tagMap) +
			"..." +
			formatRangeEndpoint(c2Ref, resolved.ToHash, headBranch, tagMap)

	default:
		return ""
	}
}

func resolveMergeBase(ctx context.Context, gitDir, c1, c2 string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c1Norm := normalizeObjectHash(c1)
	c2Norm := normalizeObjectHash(c2)
	if c1Norm == "" || c2Norm == "" {
		return "", nil
	}
	if c1Norm == c2Norm {
		return c1Norm, nil
	}

	gitDir = strings.TrimSpace(gitDir)
	if gitDir == "" {
		return "", model.NewRuntimeError("failed to locate git directory for merge-base")
	}

	out, err := runGitCommandWithGitDir(ctx, gitDir, nil, "merge-base", c1Norm, c2Norm)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		var cmdErr *gitCommandError
		if errors.As(err, &cmdErr) && cmdErr.exitCode == 1 && cmdErr.stderr == "" {
			return "", nil
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return "", err
		}
		return "", model.NewRuntimeError("failed to compute merge-base: %w", err)
	}

	line := strings.TrimSpace(string(out))
	if first, _, hasNL := strings.Cut(line, "\n"); hasNL {
		line = strings.TrimSpace(first)
	}
	if !isValidObjectHash(line) {
		return "", model.NewRuntimeError("unexpected git merge-base output: %q", line)
	}

	return normalizeObjectHash(line), nil
}

func collectTagsForCommits(ctx context.Context, repoCtx *RepositoryContext, targetHashes map[string]struct{}) map[string][]string {
	result := make(map[string][]string)
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" || len(targetHashes) == 0 {
		return result
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cliResult, ok := collectTagsViaGitCLI(ctx, repoCtx.GitDir, targetHashes)
	if !ok {
		return result
	}
	return cliResult
}

func collectTagsViaGitCLI(ctx context.Context, gitDir string, targetHashes map[string]struct{}) (map[string][]string, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := make(map[string][]string)
	seenPerHash := make(map[string]map[string]struct{})

	err := runGitCommandWithGitDirStream(ctx, gitDir, []string{"show-ref", "--tags", "-d"}, func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSuffix(scanner.Text(), "\r")
			hashStr, refName, ok := strings.Cut(line, " ")
			if !ok || !isValidObjectHash(hashStr) {
				continue
			}
			h := normalizeObjectHash(hashStr)
			if _, wanted := targetHashes[h]; !wanted {
				continue
			}
			if !strings.HasPrefix(refName, "refs/tags/") {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(refName, "refs/tags/"), "^{}")
			if name == "" {
				continue
			}
			seen := seenPerHash[h]
			if seen == nil {
				seen = make(map[string]struct{})
				seenPerHash[h] = seen
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			result[h] = append(result[h], name)
		}
		return scanner.Err()
	})
	if err != nil {
		var cmdErr *gitCommandError
		if errors.As(err, &cmdErr) && cmdErr.exitCode == 1 && cmdErr.stderr == "" {
			return result, true
		}
		return nil, false
	}

	for h := range result {
		sort.Strings(result[h])
	}
	return result, true
}

func describeHead(headBranch, headHash string, tagMap map[string][]string) string {
	norm := normalizeObjectHash(headHash)
	var parts []string
	if headBranch != "" {
		parts = append(parts, headBranch)
	}
	if !isZeroObjectHash(norm) {
		for _, t := range tagMap[norm] {
			if t != headBranch {
				parts = append(parts, t)
				break
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, ", ")
	}
	if !isZeroObjectHash(norm) {
		return shortCommitHash(norm)
	}
	return ""
}

func formatRangeEndpoint(rawRef, hash, headBranch string, tagMap map[string][]string) string {
	rawRef = strings.TrimSpace(rawRef)
	if rawRef == "HEAD" {
		if desc := describeHead(headBranch, hash, tagMap); desc != "" {
			return "HEAD (" + desc + ")"
		}
		return "HEAD"
	}

	norm := normalizeObjectHash(hash)
	displayRef := rawRef
	if !isZeroObjectHash(norm) && len(rawRef) > shortHashLen && isHexPrefixOf(rawRef, norm) {
		displayRef = shortCommitHash(rawRef)
	}

	normInput := strings.TrimPrefix(rawRef, "refs/tags/")
	if !isZeroObjectHash(norm) {
		tags := tagMap[norm]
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
		if !isHexChar(raw[i]) {
			return false
		}
	}
	return strings.HasPrefix(strings.ToLower(fullHash), strings.ToLower(raw))
}
