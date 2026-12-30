package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultMaxLogEntries is the default maximum number of commits loaded per path.
	DefaultMaxLogEntries = 100
	// gitLogFormat uses ASCII Record Separator (\x1e) and Unit Separator (\x1f)
	// combined with -z so multiline messages and special filenames parse unambiguously.
	gitLogFormat = "--format=%x1e%H%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%s%x1f%B%x1f"
)

// FileLogOptions configures on-demand commit log loading for a path.
type FileLogOptions struct {
	MaxEntries int
}

// FileLogProvider loads commit history for repository paths (root, directories, or files)
// on demand using the external git CLI with stable machine-readable output formats.
// In working-tree mode it returns history reachable from HEAD.
// In commit-diff mode it restricts history to FromCommit..ToCommit (matching `git log FromCommit..ToCommit`).
// It holds no persistent repository handle and no load-path mutex, so concurrent calls
// execute independently and can be canceled immediately via Context or Close.
type FileLogProvider struct {
	providerBase
	gitDir        string
	isWorkingTree bool
	fromHash      string
	targetHash    string
	opts          FileLogOptions
}

// NewFileLogProvider creates a FileLogProvider bound to the resolved comparison target:
// HEAD in working-tree mode, or FromHash..ToHash in commit-diff mode.
// It performs only in-memory validation without spawning git subprocesses; repository and
// object errors are surfaced on Load / LoadContext / LoadPageContext calls.
func NewFileLogProvider(resolved *ResolvedCommits, repoCtx *RepositoryContext, opts FileLogOptions) (*FileLogProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required for log")
	}

	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultMaxLogEntries
	}

	var fromHash, targetHash string
	if resolved.IsWorkingTree {
		headNorm := normalizeObjectHash(resolved.HeadHash)
		if headNorm == "" {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree log")
		}
		if !isValidObjectHash(headNorm) || isZeroObjectHash(headNorm) {
			return nil, model.NewRuntimeError("invalid HEAD commit hash %q for working tree log", resolved.HeadHash)
		}
		targetHash = headNorm
	} else {
		fromNorm := normalizeObjectHash(resolved.FromHash)
		toNorm := normalizeObjectHash(resolved.ToHash)
		if fromNorm == "" {
			return nil, model.NewRuntimeError("base commit is required for commit log")
		}
		if !isValidObjectHash(fromNorm) || isZeroObjectHash(fromNorm) {
			return nil, model.NewRuntimeError("invalid base commit hash %q for commit log", resolved.FromHash)
		}
		if toNorm == "" {
			return nil, model.NewRuntimeError("target commit is required for commit log")
		}
		if !isValidObjectHash(toNorm) || isZeroObjectHash(toNorm) {
			return nil, model.NewRuntimeError("invalid target commit hash %q for commit log", resolved.ToHash)
		}
		fromHash = fromNorm
		targetHash = toNorm
	}

	return &FileLogProvider{
		providerBase:  newProviderBase("log"),
		gitDir:        filepath.Clean(strings.TrimSpace(repoCtx.GitDir)),
		isWorkingTree: resolved.IsWorkingTree,
		fromHash:      fromHash,
		targetHash:    targetHash,
		opts:          opts,
	}, nil
}

// RangeLabel returns the shortened "<from>..<to>" range label in commit-diff mode,
// or an empty string in working-tree mode.
func (p *FileLogProvider) RangeLabel() string {
	if p.isWorkingTree || isZeroObjectHash(p.fromHash) || isZeroObjectHash(p.targetHash) {
		return ""
	}
	return shortCommitHash(p.fromHash) + ".." + shortCommitHash(p.targetHash)
}

// Load returns commit history for targetPath ordered by committer time (newest first).
// When isDir is true and targetPath resolves to the repository root, all matching commits are returned.
// When includeStats is true, commit-level change statistics (files changed, +/- lines) are computed.
// In commit-diff mode, results are limited to FromCommit..ToCommit (excluding FromCommit and its ancestors).
func (p *FileLogProvider) Load(targetPath string, isDir bool, includeStats bool) (model.PathLog, error) {
	return p.LoadContext(context.Background(), targetPath, isDir, includeStats)
}

// LoadContext loads commit history for targetPath with cancellation support via ctx.
// If ctx is canceled (or Close is called), the underlying git subprocess is terminated immediately
// and the context error is returned.
func (p *FileLogProvider) LoadContext(ctx context.Context, targetPath string, isDir bool, includeStats bool) (model.PathLog, error) {
	return p.LoadPageContext(ctx, targetPath, isDir, includeStats, 0, p.opts.MaxEntries)
}

// LoadPageContext loads a page of commit history for targetPath with cancellation support via ctx.
// skip specifies the number of leading commits to skip (>= 0).
// maxEntries controls the page size: >0 caps the page (setting Truncated when more commits exist),
// 0 disables the limit (loads all remaining commits), and <0 falls back to p.opts.MaxEntries.
// If ctx is canceled (or Close is called), the underlying git subprocess is terminated immediately
// and the context error is returned.
func (p *FileLogProvider) LoadPageContext(ctx context.Context, targetPath string, isDir bool, includeStats bool, skip int, maxEntries int) (model.PathLog, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.PathLog{}, err
	}
	defer cancel()

	if skip < 0 {
		return model.PathLog{}, model.NewInputError("skip must be non-negative")
	}
	if maxEntries < 0 {
		maxEntries = p.opts.MaxEntries
	}

	normPath, err := normalizeLogPath(targetPath)
	if err != nil {
		return model.PathLog{}, err
	}

	isRange := !p.isWorkingTree && !isZeroObjectHash(p.fromHash)
	if isRange && p.fromHash == p.targetHash {
		return emptyPathLog(normPath, isDir, includeStats, true), nil
	}

	withDiffMerges := true
	args := buildGitLogArgs(p.targetHash, p.fromHash, isRange, normPath, skip, maxEntries, includeStats, withDiffMerges)
	out, err := runGitCommandWithGitDir(reqCtx, p.gitDir, nil, args...)
	if err != nil && includeStats && isUnsupportedDiffMergesError(err) {
		// Fallback for Git < 2.31 which does not recognize --diff-merges=first-parent.
		withDiffMerges = false
		args = buildGitLogArgs(p.targetHash, p.fromHash, isRange, normPath, skip, maxEntries, includeStats, withDiffMerges)
		out, err = runGitCommandWithGitDir(reqCtx, p.gitDir, nil, args...)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.PathLog{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.PathLog{}, err
		}
		return model.PathLog{}, model.NewRuntimeError("failed to read git log for %q: %w", displayLogPath(normPath), err)
	}

	entries, truncated, err := parseGitLogOutput(out, maxEntries, includeStats, withDiffMerges)
	if err != nil {
		return model.PathLog{}, model.NewRuntimeError("failed to parse git log for %q: %w", displayLogPath(normPath), err)
	}

	if len(entries) == 0 {
		return emptyPathLog(normPath, isDir, includeStats, isRange), nil
	}
	return model.PathLog{
		Path:      normPath,
		IsDir:     isDir,
		Entries:   entries,
		Truncated: truncated,
		HasStats:  includeStats,
	}, nil
}

func emptyPathLog(normPath string, isDir bool, includeStats bool, isRange bool) model.PathLog {
	msg := "No commits found for this path"
	if isRange {
		msg = "No commits in this range for this path"
	}
	return model.PathLog{
		Path:     normPath,
		IsDir:    isDir,
		Entries:  []model.LogEntry{},
		HasStats: includeStats,
		Message:  msg,
	}
}

func buildGitLogArgs(
	targetHash, fromHash string,
	isRange bool,
	normPath string,
	skip int,
	maxEntries int,
	includeStats bool,
	withDiffMerges bool,
) []string {
	args := []string{
		"log",
		"--no-color",
		"--no-decorate",
		"--no-use-mailmap",
		"-z",
	}
	if skip > 0 {
		args = append(args, "--skip="+strconv.Itoa(skip))
	}
	if maxEntries > 0 {
		args = append(args, "-n", strconv.Itoa(maxEntries+1))
	} else if maxEntries < 0 {
		args = append(args, "-n", strconv.Itoa(DefaultMaxLogEntries+1))
	}
	args = append(args, gitLogFormat)
	if includeStats {
		if withDiffMerges {
			args = append(args, "--diff-merges=first-parent")
		}
		args = append(args, "--ignore-submodules=none", "--no-ext-diff", "--no-textconv", "--root", "--full-diff", "--numstat")
	}
	if isRange {
		args = append(args, fromHash+".."+targetHash)
	} else {
		args = append(args, targetHash)
	}
	args = append(args, "--")
	if normPath != "" {
		args = append(args, ":(literal)"+normPath)
	}
	if includeStats {
		return withGitDiffConfigArgs(args...)
	}
	return args
}

func isUnsupportedDiffMergesError(err error) bool {
	var cmdErr *gitCommandError
	if !errors.As(err, &cmdErr) {
		return false
	}
	lower := strings.ToLower(cmdErr.stderr)
	return strings.Contains(lower, "diff-merges") &&
		(strings.Contains(lower, "unrecognized argument") || strings.Contains(lower, "unknown option") || strings.Contains(lower, "usage:"))
}

// parseGitLogOutput parses output produced by buildGitLogArgs.
// Each record starts with '\x1e' followed by:
//
//	<hash>\x1f<parents>\x1f<authorName>\x1f<authorEmail>\x1f<authorUnixSec>\x1f<subject>\x1f<rawMessage>\x1f\x00[optional numstat entries]
func parseGitLogOutput(out []byte, maxEntries int, includeStats, withDiffMerges bool) ([]model.LogEntry, bool, error) {
	if len(out) == 0 {
		return nil, false, nil
	}

	rawRecords := bytes.Split(out, []byte{0x1e})
	initCap := len(rawRecords)
	if maxEntries > 0 && initCap > maxEntries {
		initCap = maxEntries
	}
	entries := make([]model.LogEntry, 0, max(initCap, 1))
	skippedRecords := 0

	for _, rec := range rawRecords {
		if len(rec) == 0 {
			continue
		}

		parts := bytes.SplitN(rec, []byte{0x1f}, 8)
		if len(parts) < 8 {
			skippedRecords++
			continue
		}

		fullHash := string(parts[0])
		parentsStr := string(parts[1])
		authorName := string(parts[2])
		authorEmail := string(parts[3])
		unixStr := string(parts[4])
		rawSubject := string(parts[5])
		rawMessage := string(parts[6])
		rest := parts[7]

		var date time.Time
		if sec, err := strconv.ParseInt(strings.TrimSpace(unixStr), 10, 64); err == nil {
			date = time.Unix(sec, 0).UTC()
		}

		subject := extractCommitSubject(rawMessage)
		if subject == "" {
			subject = strings.TrimSpace(rawSubject)
		}

		isMerge := len(strings.Fields(parentsStr)) > 1
		entry := model.LogEntry{
			Hash:        fullHash,
			ShortHash:   shortCommitHash(fullHash),
			AuthorName:  authorName,
			AuthorEmail: authorEmail,
			Date:        date,
			Subject:     subject,
			Message:     rawMessage,
			IsMerge:     isMerge,
		}

		if includeStats {
			// On Git < 2.31 fallback without --diff-merges=first-parent, git omits numstat
			// lines for merge commits; leave StatsLoaded=false instead of reporting 0/+0/-0.
			if withDiffMerges || !isMerge {
				filesChanged, added, deleted := parseGitNumstatZ(rest)
				entry.FilesChanged = filesChanged
				entry.Added = added
				entry.Deleted = deleted
				entry.StatsLoaded = true
			}
		}

		entries = append(entries, entry)
	}

	if len(entries) == 0 && skippedRecords > 0 {
		return nil, false, fmt.Errorf("unexpected git log output format")
	}

	truncated := false
	if maxEntries > 0 && len(entries) > maxEntries {
		truncated = true
		entries = entries[:maxEntries]
	}
	return entries, truncated, nil
}

// parseGitNumstatZ parses the NUL-terminated --numstat section following a commit's format block.
// With -z, git emits:
//   - normal: "<added>\t<deleted>\t<path>\x00"
//   - binary: "-\t-\t<path>\x00"
//   - rename/copy: "<added>\t<deleted>\t\x00<oldPath>\x00<newPath>\x00"
func parseGitNumstatZ(data []byte) (filesChanged, added, deleted int) {
	// The format block ends with '\x00' (due to -z) followed by a single '\n' before numstat rows.
	if len(data) > 0 && data[0] == 0 {
		data = data[1:]
	}
	if len(data) > 0 && data[0] == '\n' {
		data = data[1:]
	}
	if len(data) == 0 {
		return 0, 0, 0
	}

	tokens := bytes.Split(data, []byte{0})
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if len(tok) == 0 {
			continue
		}
		tab1 := bytes.IndexByte(tok, '\t')
		if tab1 < 0 {
			continue
		}
		tab2Rel := bytes.IndexByte(tok[tab1+1:], '\t')
		if tab2Rel < 0 {
			continue
		}
		tab2 := tab1 + 1 + tab2Rel

		addStr := string(tok[:tab1])
		delStr := string(tok[tab1+1 : tab2])
		pathPart := tok[tab2+1:]

		if addStr != "-" {
			if n, err := strconv.Atoi(addStr); err == nil {
				added += n
			}
		}
		if delStr != "-" {
			if n, err := strconv.Atoi(delStr); err == nil {
				deleted += n
			}
		}

		// Rename/copy entry under -z has an empty path after the second tab followed by
		// two separate NUL-terminated path strings (oldPath, newPath).
		if len(pathPart) == 0 {
			i += 2
		}
		filesChanged++
	}
	return filesChanged, added, deleted
}

func extractCommitSubject(msg string) string {
	normalized := strings.ReplaceAll(msg, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	line, _, _ := strings.Cut(normalized, "\n")
	return strings.TrimSpace(line)
}

func normalizeLogPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	slash := filepath.ToSlash(trimmed)
	slash = strings.TrimLeft(slash, "/")
	slash = strings.TrimSuffix(slash, "/")
	if slash == "" || slash == "." {
		return "", nil
	}
	cleaned := path.Clean(slash)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", model.NewInputError("path %q escapes repository root", p)
	}
	return cleaned, nil
}

func displayLogPath(normPath string) string {
	if normPath == "" {
		return "."
	}
	return normPath
}
