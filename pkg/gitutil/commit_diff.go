package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/aggregator"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultMaxCommitDrillFiles is the default maximum number of changed files processed
	// when drilling into a single commit.
	DefaultMaxCommitDrillFiles = 500
	fullExpandTreeDepth        = 1 << 30
	gitCommitDrillFormat       = "--format=%x1e%H%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%B%x00"
)

// CommitDiffOptions configures single-commit drill-down loading.
type CommitDiffOptions struct {
	MaxFiles int
	DiffOpts FileDiffOptions
}

// CommitDiffProvider loads repository-wide changed file trees and single-file unified diffs
// for individual commits on demand using the external git CLI.
// It holds no persistent repository handle and no load-path mutex, so concurrent calls
// execute independently and can be canceled immediately via Context or Close.
type CommitDiffProvider struct {
	providerBase
	gitDir  string
	aggRoot string
	opts    CommitDiffOptions
}

// NewCommitDiffProvider creates a CommitDiffProvider bound to repoCtx.
// It performs only in-memory validation without spawning git subprocesses; repository and
// object errors are surfaced on Load calls.
func NewCommitDiffProvider(repoCtx *RepositoryContext, opts CommitDiffOptions) (*CommitDiffProvider, error) {
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required for commit diff")
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultMaxCommitDrillFiles
	}
	opts.DiffOpts = normalizeFileDiffOptions(opts.DiffOpts)

	gitDir := filepath.Clean(strings.TrimSpace(repoCtx.GitDir))
	aggRoot := gitDir
	if trimmedRoot := strings.TrimSpace(repoCtx.RepoRoot); trimmedRoot != "" {
		aggRoot = filepath.Clean(trimmedRoot)
	}

	return &CommitDiffProvider{
		providerBase: newProviderBase("commit diff"),
		gitDir:       gitDir,
		aggRoot:      aggRoot,
		opts:         opts,
	}, nil
}

func validateCommitDrillHash(hash string) (string, error) {
	norm := normalizeObjectHash(hash)
	if !isValidObjectHash(norm) || isZeroObjectHash(norm) {
		return "", model.NewRuntimeError("invalid commit hash %q", hash)
	}
	return norm, nil
}

// LoadCommitFiles loads repository-wide changed files and builds a fully-expanded TreeReport
// for the given commit (diffed against its 1st parent, or an empty tree for root commits).
func (p *CommitDiffProvider) LoadCommitFiles(hash string) (model.CommitFilesReport, error) {
	return p.LoadCommitFilesContext(context.Background(), hash)
}

// LoadCommitFilesContext loads repository-wide changed files with cancellation support via ctx.
func (p *CommitDiffProvider) LoadCommitFilesContext(ctx context.Context, hash string) (model.CommitFilesReport, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.CommitFilesReport{}, err
	}
	defer cancel()

	trimmed, err := validateCommitDrillHash(hash)
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	args := withGitDiffConfigArgs(
		"log",
		"-n", "1",
		"--no-color",
		"--no-decorate",
		"--no-use-mailmap",
		"-m",
		"--first-parent",
		"--root",
		"--raw",
		"--numstat",
		"-z",
		"--no-ext-diff",
		"--no-textconv",
		"--ignore-submodules=none",
		gitCommitDrillFormat,
		trimmed,
		"--",
	)

	out, err := runGitCommandWithGitDir(reqCtx, p.gitDir, nil, args...)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.CommitFilesReport{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.CommitFilesReport{}, err
		}
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}

	rec := out
	idx := bytes.IndexByte(rec, 0x1e)
	if idx < 0 {
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to load commit %s: unexpected git log output format", shortCommitHash(trimmed))
	}
	rec = rec[idx+1:]
	metaBytes, diffBytes, ok := bytes.Cut(rec, []byte{0})
	if !ok {
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to load commit %s: unexpected git log output format", shortCommitHash(trimmed))
	}
	parts := bytes.SplitN(metaBytes, []byte{0x1f}, 6)
	if len(parts) < 6 {
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to load commit %s: unexpected git log output format", shortCommitHash(trimmed))
	}

	fullHash := strings.TrimSpace(string(parts[0]))
	parentFields := strings.Fields(string(parts[1]))
	parentCount := len(parentFields)
	isMerge := parentCount >= 2
	authorName := string(parts[2])
	authorEmail := string(parts[3])
	var date time.Time
	if sec, parseErr := strconv.ParseInt(strings.TrimSpace(string(parts[4])), 10, 64); parseErr == nil {
		date = time.Unix(sec, 0).UTC()
	}
	message := string(parts[5])

	treeAgg, err := aggregator.NewTreeAggregator(aggregator.AggregatorOptions{
		RepoRoot:   p.aggRoot,
		Cwd:        p.aggRoot,
		TargetPath: ".",
		Depth:      fullExpandTreeDepth,
		Sort:       model.SortAdded,
	})
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	totalMatched := 0
	consumed := 0
	truncated := false
	parseErr := parseGitRawNumstatZStream(bytes.NewReader(diffBytes), func(d model.FileDiff) error {
		totalMatched++
		if p.opts.MaxFiles > 0 && consumed >= p.opts.MaxFiles {
			truncated = true
			return nil
		}
		d.Path = filepath.ToSlash(d.Path)
		consumed++
		return treeAgg.Consume(d)
	})
	if parseErr != nil {
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to parse commit %s changes: %w", shortCommitHash(trimmed), parseErr)
	}

	treeReport, err := treeAgg.Result()
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	info := model.CommitInfo{
		Hash:        fullHash,
		ShortHash:   shortCommitHash(fullHash),
		AuthorName:  authorName,
		AuthorEmail: authorEmail,
		Date:        date,
		Message:     message,
	}

	msg := ""
	if truncated {
		msg = fmt.Sprintf("Showing first %d of %d changed entries", consumed, totalMatched)
	} else if totalMatched == 0 {
		msg = "No file changes in this commit"
	}

	return model.CommitFilesReport{
		Commit:       info,
		IsMerge:      isMerge,
		ParentCount:  parentCount,
		Tree:         treeReport,
		TotalMatched: totalMatched,
		Truncated:    truncated,
		Message:      msg,
	}, nil
}

// LoadCommitFilePatch computes the unified diff for a single repository-relative file
// within the given commit (diffed against its 1st parent, or an empty tree for root commits).
func (p *CommitDiffProvider) LoadCommitFilePatch(hash, filePath string) (model.FilePatch, error) {
	return p.LoadCommitFilePatchWithOptions(hash, filePath, false)
}

// LoadCommitFilePatchWithOptions computes the unified diff for a single repository-relative file
// within the given commit with optional ASCII whitespace ignoring (comparable to `git diff -w`).
func (p *CommitDiffProvider) LoadCommitFilePatchWithOptions(hash, filePath string, ignoreWhitespace bool) (model.FilePatch, error) {
	return p.LoadCommitFilePatchWithOptionsContext(context.Background(), hash, filePath, ignoreWhitespace)
}

// LoadCommitFilePatchWithOptionsContext computes the unified diff for a single repository-relative file
// within the given commit with cancellation support via ctx.
func (p *CommitDiffProvider) LoadCommitFilePatchWithOptionsContext(ctx context.Context, hash, filePath string, ignoreWhitespace bool) (model.FilePatch, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.FilePatch{}, err
	}
	defer cancel()

	trimmed, err := validateCommitDrillHash(hash)
	if err != nil {
		return model.FilePatch{}, err
	}

	out, err := runGitCommandWithGitDir(reqCtx, p.gitDir, nil, "show", "-s", "--no-color", "--format=%P", trimmed+"^{commit}", "--")
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.FilePatch{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.FilePatch{}, err
		}
		return model.FilePatch{}, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FilePatch{
			Path:    filePath,
			Message: "No diff available for this path",
		}, nil
	}

	parentHash := ""
	if parents := strings.Fields(string(out)); len(parents) > 0 {
		parentHash = normalizeObjectHash(parents[0])
	}

	opts := p.opts.DiffOpts
	opts.IgnoreWhitespace = ignoreWhitespace
	return loadCommitFilePatchCLI(reqCtx, p.gitDir, parentHash, trimmed, normPath, opts)
}
