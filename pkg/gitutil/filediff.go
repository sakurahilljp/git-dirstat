package gitutil

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultDiffContextLines is the default number of unchanged context lines around each hunk.
	DefaultDiffContextLines = 3
	// DefaultMaxDiffFileBytes is the default maximum size per side (in bytes) for generating a diff.
	DefaultMaxDiffFileBytes = 2 * 1024 * 1024 // 2 MiB
	// DefaultMaxDiffLines is the default maximum number of unified diff lines returned for display.
	DefaultMaxDiffLines = 2000
	diffStreamBufSize   = 64 * 1024
)

// FileDiffOptions configures on-demand single-file unified diff generation.
type FileDiffOptions struct {
	ContextLines     int
	MaxFileBytes     int64
	MaxDiffLines     int
	IgnoreWhitespace bool
}

// FileDiffProvider computes unified diffs for individual files on demand using the external git CLI.
// It holds no persistent repository handle and no load-path mutex, so concurrent calls
// execute independently and can be canceled immediately via Context or Close.
type FileDiffProvider struct {
	providerBase
	isWorkingTree bool
	gitDir        string
	repoRootClean string
	evalRepoRoot  string
	headHash      string
	fromHash      string
	toHash        string
	opts          FileDiffOptions
}

// NewFileDiffProvider creates a FileDiffProvider bound to the resolved comparison target.
// It performs only in-memory validation without spawning git subprocesses. Callers should pass
// commit hashes validated by OpenRepository / ResolveCommits, because `cat-file --batch-check`
// reports nonexistent commit specs as missing blobs rather than commit errors during Load.
// Repository and object errors from git commands are surfaced on Load / LoadContext calls.
func NewFileDiffProvider(resolved *ResolvedCommits, repoCtx *RepositoryContext, opts FileDiffOptions) (*FileDiffProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required for diff")
	}

	opts = normalizeFileDiffOptions(opts)

	var (
		headHash      string
		fromHash      string
		toHash        string
		repoRootClean string
		evalRepoRoot  string
	)
	if resolved.IsWorkingTree {
		if !repoCtx.HasWorkTree || strings.TrimSpace(repoCtx.RepoRoot) == "" {
			return nil, model.NewRuntimeError("working tree diff requires a git worktree (bare repository or .git directory is not supported)")
		}
		headHash = normalizeObjectHash(resolved.HeadHash)
		if headHash == "" {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree diff")
		}
		if !isValidObjectHash(headHash) || isZeroObjectHash(headHash) {
			return nil, model.NewRuntimeError("invalid HEAD commit hash %q for working tree diff", resolved.HeadHash)
		}
		repoRootClean = filepath.Clean(strings.TrimSpace(repoCtx.RepoRoot))
		evalRepoRoot = repoRootClean
		if resolvedRoot, rootErr := filepath.EvalSymlinks(repoRootClean); rootErr == nil {
			evalRepoRoot = resolvedRoot
		}
	} else {
		fromHash = normalizeObjectHash(resolved.FromHash)
		toHash = normalizeObjectHash(resolved.ToHash)
		if fromHash == "" || toHash == "" {
			return nil, model.NewRuntimeError("from and to commits are required for commit diff")
		}
		if !isValidObjectHash(fromHash) || isZeroObjectHash(fromHash) {
			return nil, model.NewRuntimeError("invalid base commit hash %q for commit diff", resolved.FromHash)
		}
		if !isValidObjectHash(toHash) || isZeroObjectHash(toHash) {
			return nil, model.NewRuntimeError("invalid target commit hash %q for commit diff", resolved.ToHash)
		}
	}

	gitDir := filepath.Clean(strings.TrimSpace(repoCtx.GitDir))
	return &FileDiffProvider{
		providerBase:  newProviderBase("file diff"),
		isWorkingTree: resolved.IsWorkingTree,
		gitDir:        gitDir,
		repoRootClean: repoRootClean,
		evalRepoRoot:  evalRepoRoot,
		headHash:      headHash,
		fromHash:      fromHash,
		toHash:        toHash,
		opts:          opts,
	}, nil
}

func normalizeFileDiffOptions(opts FileDiffOptions) FileDiffOptions {
	if opts.ContextLines <= 0 {
		opts.ContextLines = DefaultDiffContextLines
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultMaxDiffFileBytes
	}
	if opts.MaxDiffLines <= 0 {
		opts.MaxDiffLines = DefaultMaxDiffLines
	}
	return opts
}

// Load computes the plain unified diff for a single repository-relative file path.
func (p *FileDiffProvider) Load(filePath string) (model.FilePatch, error) {
	return p.LoadWithOptions(filePath, false)
}

// LoadWithOptions computes the plain unified diff for a single repository-relative file path
// with optional ASCII whitespace ignoring (comparable to `git diff -w`).
func (p *FileDiffProvider) LoadWithOptions(filePath string, ignoreWhitespace bool) (model.FilePatch, error) {
	return p.LoadContext(context.Background(), filePath, ignoreWhitespace)
}

// LoadContext computes the plain unified diff for a single repository-relative file path
// with cancellation support via ctx.
func (p *FileDiffProvider) LoadContext(ctx context.Context, filePath string, ignoreWhitespace bool) (model.FilePatch, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.FilePatch{}, err
	}
	defer cancel()

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FilePatch{
			Path:    filePath,
			Message: "No diff available for this path",
		}, nil
	}

	opts := p.opts
	opts.IgnoreWhitespace = ignoreWhitespace

	if p.isWorkingTree {
		return p.loadWorkingTreeWithOpts(reqCtx, normPath, opts)
	}
	return loadCommitFilePatchCLI(reqCtx, p.gitDir, p.fromHash, p.toHash, normPath, opts)
}

func noChangeMessage(ignoreWhitespace bool) string {
	if ignoreWhitespace {
		return "No non-whitespace changes"
	}
	return "No textual changes"
}

func lookupGitBlobMetaPair(ctx context.Context, gitDir, specA, specB string) (metaA, metaB gitBlobMeta, err error) {
	var specs []string
	idxA, idxB := -1, -1
	if specA != "" {
		idxA = len(specs)
		specs = append(specs, specA)
	}
	if specB != "" {
		idxB = len(specs)
		specs = append(specs, specB)
	}
	if len(specs) == 0 {
		return gitBlobMeta{}, gitBlobMeta{}, nil
	}

	input := strings.Join(specs, "\n") + "\n"
	out, err := runGitCommandWithGitDir(ctx, gitDir, strings.NewReader(input),
		"cat-file", "--batch-check=%(objecttype) %(objectsize) %(objectname)",
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return gitBlobMeta{}, gitBlobMeta{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return gitBlobMeta{}, gitBlobMeta{}, err
		}
		return gitBlobMeta{}, gitBlobMeta{}, model.NewRuntimeError("failed to inspect git objects: %w", err)
	}

	rawLines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if idxA >= 0 && idxA < len(rawLines) {
		metaA = parseGitBatchCheckLine(rawLines[idxA])
	}
	if idxB >= 0 && idxB < len(rawLines) {
		metaB = parseGitBatchCheckLine(rawLines[idxB])
	}
	return metaA, metaB, nil
}

func isGitBlobBinary(ctx context.Context, gitDir, spec string) (bool, error) {
	if spec == "" {
		return false, nil
	}
	isBin := false
	err := runGitCommandWithGitDirStream(ctx, gitDir, []string{"cat-file", "blob", spec}, func(r io.Reader) error {
		bin, readErr := isBinaryReader(r)
		if readErr != nil {
			return readErr
		}
		isBin = bin
		return errStreamStop
	})
	if err != nil {
		return false, err
	}
	return isBin, nil
}

func streamUnifiedDiffPatch(normPath string, opts FileDiffOptions, runStream func(func(io.Reader) error) error) (model.FilePatch, bool, error) {
	var (
		lines     []string
		isBinary  bool
		truncated bool
		hasHunk   bool
		sawOutput bool
	)

	err := runStream(func(r io.Reader) error {
		br := bufio.NewReaderSize(r, diffStreamBufSize)
		for {
			line, readErr := br.ReadString('\n')
			if len(line) > 0 {
				sawOutput = true
				trimmed := strings.TrimSuffix(line, "\n")
				if strings.HasPrefix(trimmed, "Binary files ") || trimmed == "GIT binary patch" {
					isBinary = true
					return errStreamStop
				}
				if strings.HasPrefix(trimmed, "@@ ") || trimmed == "@@" {
					hasHunk = true
				}
				if opts.MaxDiffLines > 0 && len(lines) >= opts.MaxDiffLines {
					truncated = true
					return errStreamStop
				}
				lines = append(lines, trimmed)
			}
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.FilePatch{}, false, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.FilePatch{}, false, err
		}
		return model.FilePatch{}, false, model.NewRuntimeError("failed to compute diff for %s: %w", normPath, err)
	}

	if isBinary {
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, true, nil
	}
	if !sawOutput {
		return model.FilePatch{
			Path:    normPath,
			Message: noChangeMessage(opts.IgnoreWhitespace),
		}, false, nil
	}
	if !hasHunk && !truncated {
		return model.FilePatch{
			Path:    normPath,
			Message: noChangeMessage(opts.IgnoreWhitespace),
		}, true, nil
	}

	msg := ""
	if truncated {
		msg = fmt.Sprintf("... (diff truncated at %d lines)", opts.MaxDiffLines)
	}
	return model.FilePatch{
		Path:      normPath,
		Diff:      strings.Join(lines, "\n"),
		Truncated: truncated,
		Message:   msg,
	}, true, nil
}

func loadCommitFilePatchCLI(ctx context.Context, gitDir, fromHash, toHash, normPath string, opts FileDiffOptions) (model.FilePatch, error) {
	opts = normalizeFileDiffOptions(opts)
	if strings.ContainsAny(normPath, "\r\n") {
		return model.FilePatch{}, model.NewRuntimeError("path %q contains unsupported newline character", normPath)
	}
	if hasDotDotSegment(normPath) || path.Clean(normPath) == "." {
		return model.FilePatch{
			Path:    normPath,
			Message: "No diff available for this path",
		}, nil
	}

	var specA, specB string
	if fromHash != "" {
		specA = fromHash + ":" + normPath
	}
	if toHash != "" {
		specB = toHash + ":" + normPath
	}

	fromMeta, toMeta, err := lookupGitBlobMetaPair(ctx, gitDir, specA, specB)
	if err != nil {
		return model.FilePatch{}, err
	}

	if !fromMeta.exists && !toMeta.exists {
		return model.FilePatch{
			Path:    normPath,
			Message: "No diff available for this path",
		}, nil
	}
	if fromMeta.exists && toMeta.exists && fromMeta.oid != "" && fromMeta.oid == toMeta.oid {
		return model.FilePatch{
			Path:    normPath,
			Message: noChangeMessage(opts.IgnoreWhitespace),
		}, nil
	}

	var fromBinary, toBinary bool
	if fromMeta.exists {
		fromBinary, err = isGitBlobBinary(ctx, gitDir, specA)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return model.FilePatch{}, err
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				return model.FilePatch{}, err
			}
			return model.FilePatch{}, model.NewRuntimeError("failed to inspect base blob for %s: %w", normPath, err)
		}
	}
	if toMeta.exists && !fromBinary {
		toBinary, err = isGitBlobBinary(ctx, gitDir, specB)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return model.FilePatch{}, err
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				return model.FilePatch{}, err
			}
			return model.FilePatch{}, model.NewRuntimeError("failed to inspect target blob for %s: %w", normPath, err)
		}
	}
	if fromBinary || toBinary {
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, nil
	}

	if (fromMeta.exists && fromMeta.size > opts.MaxFileBytes) || (toMeta.exists && toMeta.size > opts.MaxFileBytes) {
		return model.FilePatch{
			Path:      normPath,
			Truncated: true,
			Message:   fmt.Sprintf("File too large to display diff (limit: %s)", formatByteSize(opts.MaxFileBytes)),
		}, nil
	}

	var args []string
	if fromHash == "" {
		args = []string{
			"diff-tree",
			"--no-commit-id",
			"-p",
			"--root",
			"-U" + strconv.Itoa(opts.ContextLines),
		}
		if opts.IgnoreWhitespace {
			args = append(args, "-w")
		}
		args = append(args,
			"--no-color",
			"--no-ext-diff",
			"--no-textconv",
			"--ignore-submodules=none",
			toHash,
			"--",
			":(literal)"+normPath,
		)
	} else {
		args = []string{
			"diff",
			"-U" + strconv.Itoa(opts.ContextLines),
		}
		if opts.IgnoreWhitespace {
			args = append(args, "-w")
		}
		args = append(args,
			"--no-color",
			"--no-ext-diff",
			"--no-textconv",
			"--ignore-submodules=none",
			fromHash,
			toHash,
			"--",
			":(literal)"+normPath,
		)
	}

	diffArgs := withGitDiffConfigArgs(args...)
	patch, _, err := streamUnifiedDiffPatch(normPath, opts, func(fn func(io.Reader) error) error {
		return runGitCommandWithGitDirStream(ctx, gitDir, diffArgs, fn)
	})
	return patch, err
}

func (p *FileDiffProvider) loadWorkingTreeWithOpts(ctx context.Context, normPath string, opts FileDiffOptions) (model.FilePatch, error) {
	fullDiskPath, err := resolveSafeRepoPath(p.repoRootClean, p.evalRepoRoot, normPath)
	if err != nil {
		return model.FilePatch{}, err
	}
	if strings.ContainsAny(normPath, "\r\n") {
		return model.FilePatch{}, model.NewRuntimeError("path %q contains unsupported newline character", normPath)
	}

	headSpec := p.headHash + ":" + normPath
	headMeta, _, err := lookupGitBlobMetaPair(ctx, p.gitDir, headSpec, "")
	if err != nil {
		return model.FilePatch{}, err
	}

	diskExists := false
	var fileInfo os.FileInfo
	if fi, statErr := os.Stat(fullDiskPath); statErr == nil {
		if fi.Mode().IsRegular() {
			diskExists = true
			fileInfo = fi
		} else if !fi.IsDir() {
			return model.FilePatch{
				Path:    normPath,
				Message: "Non-regular file (diff unavailable)",
			}, nil
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return model.FilePatch{}, model.NewRuntimeError("failed to stat %s: %w", normPath, statErr)
	}

	if !headMeta.exists && !diskExists {
		return model.FilePatch{
			Path:    normPath,
			Message: "No diff available for this path",
		}, nil
	}

	var headBinary, diskBinary bool
	if headMeta.exists {
		headBinary, err = isGitBlobBinary(ctx, p.gitDir, headSpec)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return model.FilePatch{}, err
			}
			var exitErr *model.ExitCodeError
			if errors.As(err, &exitErr) {
				return model.FilePatch{}, err
			}
			return model.FilePatch{}, model.NewRuntimeError("failed to inspect HEAD blob for %s: %w", normPath, err)
		}
	}
	if diskExists {
		if bin, binErr := isFileBinary(fullDiskPath); binErr == nil {
			diskBinary = bin
		}
	}

	if headMeta.exists && diskExists && (headBinary || diskBinary) {
		qArgs := withGitDiffConfigArgs(
			"diff",
			"--quiet",
			"--no-ext-diff",
			"--no-textconv",
			"--ignore-submodules=none",
			p.headHash,
			"--",
			":(literal)"+normPath,
		)
		_, qErr := runGitCommand(ctx, p.repoRootClean, nil, qArgs...)
		if qErr == nil {
			return model.FilePatch{
				Path:    normPath,
				Message: "No textual changes",
			}, nil
		}
		if errors.Is(qErr, context.Canceled) || errors.Is(qErr, context.DeadlineExceeded) {
			return model.FilePatch{}, qErr
		}
		var cmdErr *gitCommandError
		if errors.As(qErr, &cmdErr) && cmdErr.exitCode == 1 {
			return model.FilePatch{
				Path:     normPath,
				IsBinary: true,
				Message:  "Binary file (diff unavailable)",
			}, nil
		}
		var exitErr *model.ExitCodeError
		if errors.As(qErr, &exitErr) {
			return model.FilePatch{}, qErr
		}
		return model.FilePatch{}, model.NewRuntimeError("failed to compare binary file %s: %w", normPath, qErr)
	}
	if headBinary || diskBinary {
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, nil
	}

	if (headMeta.exists && headMeta.size > opts.MaxFileBytes) || (diskExists && fileInfo.Size() > opts.MaxFileBytes) {
		return model.FilePatch{
			Path:      normPath,
			Truncated: true,
			Message:   fmt.Sprintf("File too large to display diff (limit: %s)", formatByteSize(opts.MaxFileBytes)),
		}, nil
	}

	args := []string{
		"diff",
		"-U" + strconv.Itoa(opts.ContextLines),
	}
	if opts.IgnoreWhitespace {
		args = append(args, "-w")
	}
	args = append(args,
		"--no-color",
		"--no-ext-diff",
		"--no-textconv",
		"--ignore-submodules=none",
		p.headHash,
		"--",
		":(literal)"+normPath,
	)

	diffArgs := withGitDiffConfigArgs(args...)
	patch, sawOutput, err := streamUnifiedDiffPatch(normPath, opts, func(fn func(io.Reader) error) error {
		return runGitCommandWithStream(ctx, p.repoRootClean, diffArgs, fn)
	})
	if err != nil {
		return model.FilePatch{}, err
	}

	// Untracked regular text file (absent in HEAD and index): generate an added-file unified diff directly.
	if !headMeta.exists && diskExists && !sawOutput {
		return buildUntrackedFilePatch(normPath, fullDiskPath, opts)
	}
	return patch, nil
}

func buildUntrackedFilePatch(normPath, fullDiskPath string, opts FileDiffOptions) (model.FilePatch, error) {
	f, err := os.Open(fullDiskPath)
	if err != nil {
		return model.FilePatch{}, model.NewRuntimeError("failed to read disk content for %s: %w", normPath, err)
	}
	defer f.Close()

	var fileLines []string
	noNewlineAtEOF := false
	var totalRead int64
	br := bufio.NewReaderSize(io.LimitReader(f, opts.MaxFileBytes+1), diffStreamBufSize)
	for {
		line, readErr := br.ReadString('\n')
		if len(line) > 0 {
			totalRead += int64(len(line))
			if totalRead > opts.MaxFileBytes {
				return model.FilePatch{
					Path:      normPath,
					Truncated: true,
					Message:   fmt.Sprintf("File too large to display diff (limit: %s)", formatByteSize(opts.MaxFileBytes)),
				}, nil
			}
			if strings.HasSuffix(line, "\n") {
				fileLines = append(fileLines, strings.TrimSuffix(line, "\n"))
			} else {
				fileLines = append(fileLines, line)
				noNewlineAtEOF = true
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to read disk content for %s: %w", normPath, readErr)
		}
	}

	if len(fileLines) == 0 {
		return model.FilePatch{
			Path:    normPath,
			Message: noChangeMessage(opts.IgnoreWhitespace),
		}, nil
	}

	header := []string{
		"diff --git a/" + normPath + " b/" + normPath,
		"--- /dev/null",
		"+++ b/" + normPath,
		fmt.Sprintf("@@ -0,0 +1,%d @@", len(fileLines)),
	}
	outLines := make([]string, 0, len(header)+len(fileLines)+1)
	truncated := false
	for _, h := range header {
		if opts.MaxDiffLines > 0 && len(outLines) >= opts.MaxDiffLines {
			truncated = true
			break
		}
		outLines = append(outLines, h)
	}
	if !truncated {
		for i, fl := range fileLines {
			if opts.MaxDiffLines > 0 && len(outLines) >= opts.MaxDiffLines {
				truncated = true
				break
			}
			outLines = append(outLines, "+"+fl)
			if i == len(fileLines)-1 && noNewlineAtEOF {
				if opts.MaxDiffLines > 0 && len(outLines) >= opts.MaxDiffLines {
					truncated = true
					break
				}
				outLines = append(outLines, `\ No newline at end of file`)
			}
		}
	}

	msg := ""
	if truncated {
		msg = fmt.Sprintf("... (diff truncated at %d lines)", opts.MaxDiffLines)
	}
	return model.FilePatch{
		Path:      normPath,
		Diff:      strings.Join(outLines, "\n"),
		Truncated: truncated,
		Message:   msg,
	}, nil
}

func resolveSafeRepoPath(repoRootClean, evalRepoRoot, normPath string) (string, error) {
	if repoRootClean == "" {
		return "", model.NewRuntimeError("repository root is required for working tree diff")
	}
	fullPath := filepath.Clean(filepath.Join(repoRootClean, filepath.FromSlash(normPath)))
	rel, err := filepath.Rel(repoRootClean, fullPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", model.NewInputError("path %q escapes repository root", normPath)
	}
	if hasDotDotSegment(normPath) {
		return "", model.NewInputError("path %q contains unsupported '..' segment", normPath)
	}
	// Resolve symlinks when the target exists to guard against symlink escapes.
	if evalPath, evalErr := filepath.EvalSymlinks(fullPath); evalErr == nil {
		evalRoot := evalRepoRoot
		if evalRoot == "" {
			evalRoot = repoRootClean
		}
		evalRel, relErr := filepath.Rel(evalRoot, evalPath)
		if relErr != nil || evalRel == ".." || strings.HasPrefix(evalRel, ".."+string(filepath.Separator)) || filepath.IsAbs(evalRel) {
			return "", model.NewInputError("path %q escapes repository root", normPath)
		}
	}
	return fullPath, nil
}

func normalizeDiffPath(p string) string {
	slash := filepath.ToSlash(strings.TrimSpace(p))
	slash = strings.TrimPrefix(slash, "./")
	slash = strings.TrimLeft(slash, "/")
	if slash == "" || slash == "." {
		return ""
	}
	return slash
}

func formatByteSize(n int64) string {
	const (
		kib = 1024
		mib = 1024 * 1024
	)
	switch {
	case n >= mib:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(mib))
	case n >= kib:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kib))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
