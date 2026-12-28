package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/filter"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	gitChurnLogFormat            = "--format=%x1e%H%x1f"
	gitChurnLogFormatWithParents = "--format=%x1e%H%x1f%P%x1f"
	churnStreamBufSize           = 64 * 1024
)

// ChurnCommitConsumer receives each commit hash and its matching file diffs.
type ChurnCommitConsumer func(commitHash string, diffs []model.FileDiff) error

// ChurnWalkOptions controls commit history walking and filtering.
type ChurnWalkOptions struct {
	CommitRange      string
	Since            *time.Time
	Until            *time.Time
	MaxCount         int
	NoMerges         bool
	FirstParent      bool
	Fast             bool
	IgnoreWhitespace bool
}

// WalkCommitHistoryStream walks commit history via the external git CLI and streams diffs per commit.
func WalkCommitHistoryStream(
	ctx context.Context,
	repoCtx *RepositoryContext,
	opts ChurnWalkOptions,
	pathFilter *filter.PathFilter,
	consumer ChurnCommitConsumer,
) error {
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return model.NewRuntimeError("repository context with git dir is required")
	}
	if consumer == nil {
		return model.NewRuntimeError("churn commit consumer must not be nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	revSpec, emptyRange, err := resolveChurnCommitRange(ctx, repoCtx.GitDir, opts.CommitRange)
	if err != nil {
		return err
	}
	if emptyRange {
		return nil
	}
	if opts.Since != nil && opts.Until != nil && opts.Since.After(*opts.Until) {
		return nil
	}

	needsDiffMergesFallback := !opts.NoMerges && !opts.FirstParent
	useDiffMerges := needsDiffMergesFallback

	for {
		includeParents := needsDiffMergesFallback && !useDiffMerges
		args := buildChurnWalkLogArgs(revSpec, opts, useDiffMerges, includeParents, pathFilter)

		var (
			consumerErr error
			emitted     bool
			fallbackErr error
		)
		streamErr := runGitCommandWithGitDirStream(ctx, repoCtx.GitDir, args, func(r io.Reader) error {
			return consumeChurnLogStream(
				r,
				opts.Fast,
				includeParents,
				pathFilter,
				func(parentHash, commitHash string) ([]model.FileDiff, error) {
					diffs, err := diffCommitFirstParent(ctx, repoCtx.GitDir, parentHash, commitHash, opts.Fast, opts.IgnoreWhitespace, pathFilter)
					if err != nil {
						fallbackErr = err
						return nil, err
					}
					return diffs, nil
				},
				func(commitHash string, diffs []model.FileDiff) error {
					if err := ctx.Err(); err != nil {
						consumerErr = err
						return errStreamStop
					}
					emitted = true
					if err := consumer(commitHash, diffs); err != nil {
						consumerErr = err
						return errStreamStop
					}
					if err := ctx.Err(); err != nil {
						consumerErr = err
						return errStreamStop
					}
					return nil
				},
			)
		})

		if consumerErr != nil {
			return consumerErr
		}
		if fallbackErr != nil {
			if errors.Is(fallbackErr, context.Canceled) || errors.Is(fallbackErr, context.DeadlineExceeded) {
				return fallbackErr
			}
			var exitErr *model.ExitCodeError
			if errors.As(fallbackErr, &exitErr) {
				return fallbackErr
			}
			return model.NewRuntimeError("failed to diff merge commit against first parent: %w", fallbackErr)
		}
		if streamErr != nil && useDiffMerges && !emitted && isUnsupportedDiffMergesError(streamErr) {
			// Fallback for Git < 2.31 which does not recognize --diff-merges=first-parent.
			// Re-run without -m and diff merge commits explicitly against parent 1 via diff-tree
			// so merges with identical tree to parent 1 (e.g., `git merge -s ours`) are never
			// misattributed from parent 2.
			useDiffMerges = false
			continue
		}
		if streamErr != nil {
			if errors.Is(streamErr, context.Canceled) || errors.Is(streamErr, context.DeadlineExceeded) {
				return streamErr
			}
			var exitErr *model.ExitCodeError
			if errors.As(streamErr, &exitErr) {
				return streamErr
			}
			return model.NewRuntimeError("failed to walk commit history: %w", streamErr)
		}
		return nil
	}
}

func resolveChurnCommitRange(ctx context.Context, gitDir, commitRange string) (revSpec string, emptyRange bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	commitRange = strings.TrimSpace(commitRange)
	if commitRange == "" {
		head, err := resolveCommitHash(ctx, gitDir, "HEAD")
		if err != nil {
			return "", false, err
		}
		return head, false, nil
	}

	if strings.Contains(commitRange, "...") {
		return "", false, model.NewRuntimeError("failed to resolve revision %q: symmetric range '...' is not supported", commitRange)
	}

	if strings.Contains(commitRange, "..") {
		parts := strings.Split(commitRange, "..")
		if len(parts) == 2 {
			fromRef := strings.TrimSpace(parts[0])
			toRef := strings.TrimSpace(parts[1])
			if toRef == "" {
				toRef = "HEAD"
			}
			toHash, err := resolveCommitHash(ctx, gitDir, toRef)
			if err != nil {
				return "", false, err
			}
			if fromRef == "" {
				return toHash, false, nil
			}
			fromHash, err := resolveCommitHash(ctx, gitDir, fromRef)
			if err != nil {
				return "", false, err
			}
			if fromHash == toHash {
				return "", true, nil
			}
			return fromHash + ".." + toHash, false, nil
		}
	}

	// Single ref (or malformed multi-'..' range, which resolveCommitHash rejects cleanly).
	hash, err := resolveCommitHash(ctx, gitDir, commitRange)
	if err != nil {
		return "", false, err
	}
	return hash, false, nil
}

func buildChurnWalkLogArgs(revSpec string, opts ChurnWalkOptions, useDiffMerges, includeParents bool, pathFilter *filter.PathFilter) []string {
	logFormat := gitChurnLogFormat
	if includeParents {
		logFormat = gitChurnLogFormatWithParents
	}
	var targetPathspec string
	if opts.MaxCount == 0 {
		if ps, ok := gitTargetPathspec(pathFilter); ok {
			targetPathspec = ps
		}
	}
	args := []string{
		"log",
		"--no-color",
		"--no-decorate",
		"--no-use-mailmap",
		"--no-ext-diff",
		"--no-textconv",
		"--ignore-submodules=none",
		"--root",
		"-z",
		logFormat,
	}
	if opts.Fast {
		args = append(args, "--name-only")
	} else {
		args = append(args, "--numstat")
	}
	if opts.IgnoreWhitespace {
		args = append(args, "-w")
	}
	if targetPathspec != "" {
		// Prevent History Simplification from dropping side-branch commits merged via
		// `-s ours` or merge commits touching the target directory (matches full scan + Go filter).
		args = append(args, "--full-history")
	}

	if opts.NoMerges {
		args = append(args, "--no-merges")
	}
	if opts.FirstParent {
		args = append(args, "--first-parent")
	}
	if !opts.NoMerges {
		if opts.FirstParent {
			args = append(args, "-m")
		} else if useDiffMerges {
			args = append(args, "--diff-merges=first-parent")
		}
		// When !useDiffMerges && !opts.NoMerges && !opts.FirstParent (Git < 2.31 fallback),
		// omit -m and compute merge commit diffs explicitly against parent 1 via diff-tree.
	}

	formatEpochFlag := func(flag string, sec int64) string {
		if sec >= 0 {
			return flag + "=@" + strconv.FormatInt(sec, 10)
		}
		return flag + "=" + strconv.FormatInt(sec, 10)
	}
	if opts.Since != nil {
		sec := opts.Since.Unix()
		if opts.Since.Nanosecond() > 0 {
			sec++
		}
		args = append(args, formatEpochFlag("--since", sec))
	}
	if opts.Until != nil {
		args = append(args, formatEpochFlag("--until", opts.Until.Unix()))
	}
	if opts.MaxCount > 0 {
		args = append(args, "-n", strconv.Itoa(opts.MaxCount))
	}

	args = append(args, revSpec, "--")
	if targetPathspec != "" {
		args = append(args, targetPathspec)
	}
	return withGitDiffConfigArgs(args...)
}

func diffCommitFirstParent(
	ctx context.Context,
	gitDir string,
	parentHash string,
	commitHash string,
	fast bool,
	ignoreWhitespace bool,
	pathFilter *filter.PathFilter,
) ([]model.FileDiff, error) {
	args := []string{
		"diff-tree",
		"--no-commit-id",
		"-r",
		"-z",
		"--no-color",
		"--no-ext-diff",
		"--no-textconv",
		"--ignore-submodules=none",
	}
	if fast {
		args = append(args, "--name-only")
	} else {
		args = append(args, "--numstat")
	}
	if ignoreWhitespace {
		args = append(args, "-w")
	}
	args = append(args, parentHash, commitHash, "--")
	if ps, ok := gitTargetPathspec(pathFilter); ok {
		args = append(args, ps)
	}
	args = withGitDiffConfigArgs(args...)

	var diffs []model.FileDiff
	err := runGitCommandWithGitDirStream(ctx, gitDir, args, func(r io.Reader) error {
		br := bufio.NewReaderSize(r, churnStreamBufSize)
		for {
			tok, ok, err := readZToken(br)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			if len(tok) == 0 {
				continue
			}
			d, keep, err := parseChurnDiffToken(br, tok, fast, false, pathFilter)
			if err != nil {
				return err
			}
			if keep {
				diffs = append(diffs, d)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return diffs, nil
}

func parseChurnCommitHeader(tok []byte, includeParents bool) (hash string, firstParent string, isMerge bool, ok bool) {
	if len(tok) < 42 || tok[0] != 0x1e || tok[len(tok)-1] != 0x1f {
		return "", "", false, false
	}
	inner := tok[1 : len(tok)-1]
	if !includeParents {
		h := normalizeObjectHash(string(inner))
		if !isValidObjectHash(h) {
			return "", "", false, false
		}
		return h, "", false, true
	}

	hashBytes, parentsBytes, hasSep := bytes.Cut(inner, []byte{0x1f})
	if !hasSep {
		return "", "", false, false
	}
	h := normalizeObjectHash(string(hashBytes))
	if !isValidObjectHash(h) {
		return "", "", false, false
	}
	parents := strings.Fields(string(parentsBytes))
	if len(parents) >= 2 {
		p0 := normalizeObjectHash(parents[0])
		if !isValidObjectHash(p0) {
			return "", "", false, false
		}
		return h, p0, true, true
	}
	if len(parents) == 1 {
		p0 := normalizeObjectHash(parents[0])
		if !isValidObjectHash(p0) {
			return "", "", false, false
		}
		return h, p0, false, true
	}
	return h, "", false, true
}

func parseChurnDiffToken(
	br *bufio.Reader,
	tok []byte,
	fast bool,
	skip bool,
	pathFilter *filter.PathFilter,
) (model.FileDiff, bool, error) {
	if fast {
		if skip {
			return model.FileDiff{}, false, nil
		}
		p := filepath.ToSlash(string(tok))
		if pathFilter != nil && !pathFilter.ShouldProcess(p) {
			return model.FileDiff{}, false, nil
		}
		return model.FileDiff{Path: p}, true, nil
	}

	tab1 := bytes.IndexByte(tok, '\t')
	if tab1 < 0 {
		return model.FileDiff{}, false, nil
	}
	tab2Rel := bytes.IndexByte(tok[tab1+1:], '\t')
	if tab2Rel < 0 {
		return model.FileDiff{}, false, nil
	}
	tab2 := tab1 + 1 + tab2Rel

	addedBytes := tok[:tab1]
	deletedBytes := tok[tab1+1 : tab2]
	pathBytes := tok[tab2+1:]

	if len(pathBytes) == 0 {
		// Defensive handling for rename/copy records under -z: <oldPath>\0<newPath>\0
		if _, ok, err := readZToken(br); err != nil {
			return model.FileDiff{}, false, err
		} else if !ok {
			return model.FileDiff{}, false, fmt.Errorf("unexpected EOF reading numstat rename source path")
		}
		dstTok, ok, err := readZToken(br)
		if err != nil {
			return model.FileDiff{}, false, err
		}
		if !ok {
			return model.FileDiff{}, false, fmt.Errorf("unexpected EOF reading numstat rename destination path")
		}
		pathBytes = dstTok
	}

	if skip {
		return model.FileDiff{}, false, nil
	}

	p := filepath.ToSlash(string(pathBytes))
	if pathFilter != nil && !pathFilter.ShouldProcess(p) {
		return model.FileDiff{}, false, nil
	}

	isBinary := bytes.Equal(addedBytes, []byte{'-'}) || bytes.Equal(deletedBytes, []byte{'-'})
	added, deleted := 0, 0
	if !isBinary {
		vAdd, convErr := strconv.Atoi(string(addedBytes))
		if convErr != nil {
			return model.FileDiff{}, false, fmt.Errorf("invalid numstat added count %q for %q: %w", addedBytes, p, convErr)
		}
		vDel, convErr := strconv.Atoi(string(deletedBytes))
		if convErr != nil {
			return model.FileDiff{}, false, fmt.Errorf("invalid numstat deleted count %q for %q: %w", deletedBytes, p, convErr)
		}
		added, deleted = vAdd, vDel
	}

	return model.FileDiff{
		Path:     p,
		Added:    added,
		Deleted:  deleted,
		IsBinary: isBinary,
	}, true, nil
}

func consumeChurnLogStream(
	r io.Reader,
	fast bool,
	includeParents bool,
	pathFilter *filter.PathFilter,
	loadMergeDiff func(parentHash, commitHash string) ([]model.FileDiff, error),
	onCommit func(commitHash string, diffs []model.FileDiff) error,
) error {
	br := bufio.NewReaderSize(r, churnStreamBufSize)

	var (
		currentHash          string
		currentFirstParent   string
		currentIsMerge       bool
		lastCommitHash       string
		skipCurrent          bool
		expectFirstDiffToken bool
		currentDiffs         []model.FileDiff
	)

	flush := func() error {
		if currentHash != "" && !skipCurrent {
			if currentIsMerge && includeParents && loadMergeDiff != nil {
				mergeDiffs, err := loadMergeDiff(currentFirstParent, currentHash)
				if err != nil {
					return err
				}
				if len(mergeDiffs) > 0 {
					if err := onCommit(currentHash, mergeDiffs); err != nil {
						return err
					}
				}
			} else if len(currentDiffs) > 0 {
				out := make([]model.FileDiff, len(currentDiffs))
				copy(out, currentDiffs)
				if err := onCommit(currentHash, out); err != nil {
					return err
				}
			}
		}
		currentDiffs = currentDiffs[:0]
		return nil
	}

	for {
		// Under `git log -z --format=...`, Git emits a single '\n' separator
		// before a commit's first diff token. When -w suppresses every diff in
		// a commit, that '\n' either precedes the next commit header or sits
		// unterminated at EOF (without a trailing '\x00').
		if expectFirstDiffToken {
			b, peekErr := br.Peek(1)
			expectFirstDiffToken = false
			if peekErr == nil && b[0] == '\n' {
				_, _ = br.ReadByte()
				continue
			}
			if errors.Is(peekErr, io.EOF) {
				return flush()
			}
			if peekErr != nil {
				return peekErr
			}
		}

		tok, ok, err := readZToken(br)
		if err != nil {
			return err
		}
		if !ok {
			return flush()
		}

		if hash, firstParent, isMerge, isHeader := parseChurnCommitHeader(tok, includeParents); isHeader {
			if err := flush(); err != nil {
				return err
			}
			if hash == lastCommitHash {
				skipCurrent = true
			} else {
				lastCommitHash = hash
				skipCurrent = false
			}
			currentHash = hash
			currentFirstParent = firstParent
			currentIsMerge = isMerge
			expectFirstDiffToken = true
			continue
		}

		if currentHash == "" {
			return fmt.Errorf("unexpected git log output format before commit header")
		}
		if len(tok) == 0 {
			continue
		}

		skipToken := skipCurrent || (currentIsMerge && includeParents)
		d, keep, err := parseChurnDiffToken(br, tok, fast, skipToken, pathFilter)
		if err != nil {
			return err
		}
		if keep {
			currentDiffs = append(currentDiffs, d)
		}
	}
}
