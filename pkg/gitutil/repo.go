package gitutil

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// RepositoryContext holds resolved directory metadata for an opened git repository.
type RepositoryContext struct {
	RepoRoot string
	GitDir   string
	// HeadHash is the normalized lowercase HEAD commit hash captured by OpenRepository.
	// Optional for manually constructed RepositoryContext values (ResolveCommits falls back to git rev-parse).
	HeadHash    string
	IsBare      bool
	HasWorkTree bool
}

// OpenRepository locates and validates the git repository containing startPath using the git CLI.
func OpenRepository(ctx context.Context, startPath string) (*RepositoryContext, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(startPath) == "" {
		startPath = "."
	}
	absStart, err := filepath.Abs(startPath)
	if err != nil {
		return nil, model.NewRuntimeError("failed to resolve repository path %q: %w", startPath, err)
	}

	out, err := runGitCommand(ctx, absStart, nil, "rev-parse", "--git-dir", "--is-bare-repository", "--is-inside-work-tree")
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return nil, err
		}
		return nil, model.NewRuntimeError("failed to open git repository: %w", err)
	}

	trimmedOut := strings.TrimRight(string(out), "\r\n")
	rawLines := strings.Split(trimmedOut, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		lines = append(lines, strings.TrimSuffix(line, "\r"))
	}
	if len(lines) != 3 {
		return nil, model.NewRuntimeError("unexpected git rev-parse output: got %d lines, want 3", len(lines))
	}

	rawGitDir := lines[0]
	if rawGitDir == "" {
		return nil, model.NewRuntimeError("git rev-parse returned empty git-dir")
	}
	var gitDir string
	if filepath.IsAbs(rawGitDir) {
		gitDir = filepath.Clean(rawGitDir)
	} else {
		gitDir = filepath.Clean(filepath.Join(absStart, rawGitDir))
	}

	if lines[1] != "true" && lines[1] != "false" {
		return nil, model.NewRuntimeError("unexpected git rev-parse --is-bare-repository output: %q", lines[1])
	}
	if lines[2] != "true" && lines[2] != "false" {
		return nil, model.NewRuntimeError("unexpected git rev-parse --is-inside-work-tree output: %q", lines[2])
	}
	isBare := lines[1] == "true"
	isInsideWT := lines[2] == "true"

	var (
		repoRoot    string
		hasWorkTree bool
	)
	if isInsideWT {
		topOut, topErr := runGitCommand(ctx, absStart, nil, "rev-parse", "--show-toplevel")
		if topErr != nil {
			if errors.Is(topErr, context.Canceled) || errors.Is(topErr, context.DeadlineExceeded) {
				return nil, topErr
			}
			var exitErr *model.ExitCodeError
			if errors.As(topErr, &exitErr) {
				return nil, topErr
			}
			return nil, model.NewRuntimeError("failed to resolve repository root: %w", topErr)
		}
		topLine := strings.TrimRight(string(topOut), "\r\n")
		if topLine == "" {
			return nil, model.NewRuntimeError("git rev-parse --show-toplevel returned empty path")
		}
		repoRoot = filepath.Clean(topLine)
		hasWorkTree = true
	} else {
		repoRoot = gitDir
		hasWorkTree = false
	}

	// Verify that the repository has at least one commit and capture HEAD commit hash.
	headOut, err := runGitCommandWithGitDir(ctx, gitDir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return nil, err
		}
		var cmdErr *gitCommandError
		if errors.As(err, &cmdErr) && cmdErr.exitCode == 1 && cmdErr.stderr == "" {
			return nil, model.NewRuntimeError("repository has no commits yet (empty repository): %w", err)
		}
		return nil, model.NewRuntimeError("failed to resolve HEAD commit: %w", err)
	}
	headHash := normalizeObjectHash(string(headOut))
	if !isValidObjectHash(headHash) || isZeroObjectHash(headHash) {
		return nil, model.NewRuntimeError("unexpected git rev-parse HEAD^{commit} output: %q", strings.TrimSpace(string(headOut)))
	}

	return &RepositoryContext{
		RepoRoot:    repoRoot,
		GitDir:      gitDir,
		HeadHash:    headHash,
		IsBare:      isBare,
		HasWorkTree: hasWorkTree,
	}, nil
}
