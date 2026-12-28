package gitutil

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// DiffOptions configures diff computation behavior.
type DiffOptions struct {
	PathFilter       *filter.PathFilter
	IgnoreWhitespace bool
}

// DiffConsumer is a callback that receives individual file diffs as they are computed.
type DiffConsumer func(diff model.FileDiff) error

func consumeRawNumstatStream(
	ctx context.Context,
	opts DiffOptions,
	consumer DiffConsumer,
	runStream func(fn func(io.Reader) error) error,
	errPrefix string,
) error {
	var consumerErr error
	err := runStream(func(r io.Reader) error {
		return parseGitRawNumstatZStream(r, func(d model.FileDiff) error {
			if ctx != nil {
				if err := ctx.Err(); err != nil {
					consumerErr = err
					return errStreamStop
				}
			}
			d.Path = filepath.ToSlash(d.Path)
			if opts.PathFilter != nil && !opts.PathFilter.ShouldProcess(d.Path) {
				return nil
			}
			if cErr := consumer(d); cErr != nil {
				consumerErr = cErr
				return cErr
			}
			if ctx != nil {
				if err := ctx.Err(); err != nil {
					consumerErr = err
					return errStreamStop
				}
			}
			return nil
		})
	})
	if consumerErr != nil {
		return consumerErr
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return err
		}
		return model.NewRuntimeError("%s: %w", errPrefix, err)
	}
	return nil
}

// DiffCommits computes file diffs between two commits and returns them as a slice.
// Internally delegates to DiffCommitsStream.
func DiffCommits(ctx context.Context, repoCtx *RepositoryContext, fromHash, toHash string) ([]model.FileDiff, error) {
	var results []model.FileDiff
	err := DiffCommitsStream(ctx, repoCtx, fromHash, toHash, DiffOptions{}, func(d model.FileDiff) error {
		results = append(results, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// DiffCommitsStream streams file diffs between two commits via `git diff-tree`
// through the consumer callback without buffering all entries in memory.
// Relies on `-c diff.renames=false` (via withGitDiffConfigArgs) rather than `--no-renames`
// to maintain compatibility with Git >= 2.0.0.
func DiffCommitsStream(
	ctx context.Context,
	repoCtx *RepositoryContext,
	fromHash, toHash string,
	opts DiffOptions,
	consumer DiffConsumer,
) error {
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return model.NewRuntimeError("repository context with git directory is required")
	}

	fromNorm := normalizeObjectHash(fromHash)
	if !isValidObjectHash(fromNorm) || isZeroObjectHash(fromNorm) {
		return model.NewRuntimeError("invalid base commit hash %q", fromHash)
	}
	toNorm := normalizeObjectHash(toHash)
	if !isValidObjectHash(toNorm) || isZeroObjectHash(toNorm) {
		return model.NewRuntimeError("invalid target commit hash %q", toHash)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if fromNorm == toNorm || consumer == nil {
		return nil
	}

	rawArgs := []string{
		"diff-tree",
		"--no-commit-id",
		"-r",
		"--raw",
		"--numstat",
		"-z",
	}
	if opts.IgnoreWhitespace {
		rawArgs = append(rawArgs, "-w")
	}
	rawArgs = append(rawArgs,
		"--no-ext-diff",
		"--no-textconv",
		"--no-color",
		"--ignore-submodules=none",
		fromNorm,
		toNorm,
		"--",
	)
	if ps, ok := gitTargetPathspec(opts.PathFilter); ok {
		rawArgs = append(rawArgs, ps)
	}
	args := withGitDiffConfigArgs(rawArgs...)

	return consumeRawNumstatStream(ctx, opts, consumer, func(fn func(io.Reader) error) error {
		return runGitCommandWithGitDirStream(ctx, repoCtx.GitDir, args, fn)
	}, "failed to diff commits")
}

// DiffWorkingTree computes file diffs between headHash and the working tree.
// Untracked files are excluded. Staged and unstaged changes are aggregated.
// Internally delegates to DiffWorkingTreeStream.
func DiffWorkingTree(ctx context.Context, repoCtx *RepositoryContext, headHash string) ([]model.FileDiff, error) {
	var results []model.FileDiff
	err := DiffWorkingTreeStream(ctx, repoCtx, headHash, DiffOptions{}, func(d model.FileDiff) error {
		results = append(results, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// DiffWorkingTreeStream computes working tree file diffs against headHash via `git diff`
// and streams them to consumer. Untracked files are excluded and staged/unstaged changes
// are combined against HEAD. Requires repoCtx.HasWorkTree == true.
// Relies on `-c diff.renames=false` (via withGitDiffConfigArgs) rather than `--no-renames`
// to maintain compatibility with Git >= 2.0.0.
func DiffWorkingTreeStream(
	ctx context.Context,
	repoCtx *RepositoryContext,
	headHash string,
	opts DiffOptions,
	consumer DiffConsumer,
) error {
	if repoCtx == nil || !repoCtx.HasWorkTree || strings.TrimSpace(repoCtx.RepoRoot) == "" {
		return model.NewRuntimeError("working tree diff requires a git worktree (bare repository or .git directory is not supported)")
	}

	headNorm := normalizeObjectHash(headHash)
	if !isValidObjectHash(headNorm) || isZeroObjectHash(headNorm) {
		return model.NewRuntimeError("invalid HEAD commit hash %q", headHash)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if consumer == nil {
		return nil
	}

	rawArgs := []string{
		"diff",
		"--raw",
		"--numstat",
		"-z",
	}
	if opts.IgnoreWhitespace {
		rawArgs = append(rawArgs, "-w")
	}
	rawArgs = append(rawArgs,
		"--no-ext-diff",
		"--no-textconv",
		"--no-color",
		"--ignore-submodules=none",
		headNorm,
		"--",
	)
	if ps, ok := gitTargetPathspec(opts.PathFilter); ok {
		rawArgs = append(rawArgs, ps)
	}
	args := withGitDiffConfigArgs(rawArgs...)

	return consumeRawNumstatStream(ctx, opts, consumer, func(fn func(io.Reader) error) error {
		return runGitCommandWithStream(ctx, repoCtx.RepoRoot, args, fn)
	}, "failed to diff working tree")
}
