package gitutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultMaxBlameFileBytes is the default maximum file size (in bytes) for running blame.
	DefaultMaxBlameFileBytes = 4 * 1024 * 1024 // 4 MiB
	// DefaultMaxBlameLines is the default maximum line count for running blame.
	DefaultMaxBlameLines = 20000
	shortHashLen         = 7
	gitShowCommitFormat  = "--format=%H%x1f%an%x1f%ae%x1f%at%x1f%B"
)

var (
	errBlobBinary       = errors.New("blob is binary")
	errBlobTooManyLines = errors.New("blob exceeds max line count")
)

// FileBlameOptions configures on-demand single-file blame generation.
type FileBlameOptions struct {
	MaxFileBytes int64
	MaxFileLines int
}

// FileBlameProvider computes line-level blame metadata, full-file annotated source views,
// and commit messages for individual files on demand using the external git CLI
// (`git blame --porcelain` and `git show`).
// It holds no persistent repository handle and no load-path mutex, so concurrent calls
// execute independently and can be canceled immediately via Context or Close.
type FileBlameProvider struct {
	providerBase
	isWorkingTree bool
	gitDir        string
	repoRootClean string
	evalRepoRoot  string
	headHash      string
	fromHash      string
	toHash        string
	opts          FileBlameOptions
}

// NewFileBlameProvider creates a FileBlameProvider bound to the resolved comparison target.
// It performs only in-memory validation without spawning git subprocesses. Callers should pass
// commit hashes validated by OpenRepository / ResolveCommits, because `cat-file --batch-check`
// reports nonexistent commit specs as missing blobs rather than commit errors during Load.
// Repository and object errors from `git show` / `git blame` are surfaced on Load / LoadCommit calls.
func NewFileBlameProvider(resolved *ResolvedCommits, repoCtx *RepositoryContext, opts FileBlameOptions) (*FileBlameProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required for blame")
	}

	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultMaxBlameFileBytes
	}
	if opts.MaxFileLines <= 0 {
		opts.MaxFileLines = DefaultMaxBlameLines
	}

	var (
		headHash      string
		fromHash      string
		toHash        string
		repoRootClean string
		evalRepoRoot  string
	)
	if resolved.IsWorkingTree {
		if !repoCtx.HasWorkTree || strings.TrimSpace(repoCtx.RepoRoot) == "" {
			return nil, model.NewRuntimeError("working tree blame requires a git worktree (bare repository or .git directory is not supported)")
		}
		headHash = normalizeObjectHash(resolved.HeadHash)
		if headHash == "" {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree blame")
		}
		if !isValidObjectHash(headHash) || isZeroObjectHash(headHash) {
			return nil, model.NewRuntimeError("invalid HEAD commit hash %q for blame", resolved.HeadHash)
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
			return nil, model.NewRuntimeError("from and to commits are required for commit blame")
		}
		if !isValidObjectHash(fromHash) || isZeroObjectHash(fromHash) {
			return nil, model.NewRuntimeError("invalid base commit hash %q for blame", resolved.FromHash)
		}
		if !isValidObjectHash(toHash) || isZeroObjectHash(toHash) {
			return nil, model.NewRuntimeError("invalid target commit hash %q for blame", resolved.ToHash)
		}
	}

	return &FileBlameProvider{
		providerBase:  newProviderBase("blame"),
		isWorkingTree: resolved.IsWorkingTree,
		gitDir:        filepath.Clean(strings.TrimSpace(repoCtx.GitDir)),
		repoRootClean: repoRootClean,
		evalRepoRoot:  evalRepoRoot,
		headHash:      headHash,
		fromHash:      fromHash,
		toHash:        toHash,
		opts:          opts,
	}, nil
}

// Load computes blame metadata and full-file source lines for a single repository-relative file path.
func (p *FileBlameProvider) Load(filePath string) (model.FileBlame, error) {
	return p.LoadContext(context.Background(), filePath)
}

// LoadContext computes blame metadata and full-file source lines with cancellation support via ctx.
// If ctx is canceled (or Close is called), the underlying git subprocess is terminated immediately.
func (p *FileBlameProvider) LoadContext(ctx context.Context, filePath string) (model.FileBlame, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.FileBlame{}, err
	}
	defer cancel()

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FileBlame{
			Path:          filePath,
			IsWorkingTree: p.isWorkingTree,
			Message:       "No blame available for this path",
		}, nil
	}

	if p.isWorkingTree {
		return p.loadWorkingTree(reqCtx, normPath)
	}
	return p.loadCommits(reqCtx, normPath)
}

// LoadCommit loads commit metadata and full commit message for a commit SHA-1 hash.
func (p *FileBlameProvider) LoadCommit(hash string) (model.CommitInfo, error) {
	return p.LoadCommitContext(context.Background(), hash)
}

// LoadCommitContext loads commit metadata and full commit message with cancellation support via ctx.
func (p *FileBlameProvider) LoadCommitContext(ctx context.Context, hash string) (model.CommitInfo, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.CommitInfo{}, err
	}
	defer cancel()

	trimmed := normalizeObjectHash(hash)
	if !isValidObjectHash(trimmed) || isZeroObjectHash(trimmed) {
		return model.CommitInfo{}, model.NewRuntimeError("invalid commit hash %q", hash)
	}

	out, err := runGitCommandWithGitDir(reqCtx, p.gitDir, nil,
		"show", "-s", "--no-color", "--no-use-mailmap", "-z", gitShowCommitFormat, trimmed, "--",
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return model.CommitInfo{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return model.CommitInfo{}, err
		}
		return model.CommitInfo{}, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}

	info, err := parseGitShowCommit(out)
	if err != nil {
		return model.CommitInfo{}, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}
	return info, nil
}

func parseGitShowCommit(out []byte) (model.CommitInfo, error) {
	out = bytes.TrimSuffix(out, []byte{0})
	parts := bytes.SplitN(out, []byte{0x1f}, 5)
	if len(parts) < 5 {
		return model.CommitInfo{}, errors.New("unexpected git show output format")
	}

	fullHash := string(parts[0])
	var date time.Time
	if sec, err := strconv.ParseInt(strings.TrimSpace(string(parts[3])), 10, 64); err == nil {
		date = time.Unix(sec, 0).UTC()
	}

	return model.CommitInfo{
		Hash:        fullHash,
		ShortHash:   shortCommitHash(fullHash),
		AuthorName:  string(parts[1]),
		AuthorEmail: string(parts[2]),
		Date:        date,
		Message:     string(parts[4]),
	}, nil
}

func (p *FileBlameProvider) loadWorkingTree(ctx context.Context, normPath string) (model.FileBlame, error) {
	fullDiskPath, err := resolveSafeRepoPath(p.repoRootClean, p.evalRepoRoot, normPath)
	if err != nil {
		return model.FileBlame{}, err
	}

	oldLines, headTexts, headExists, headBin, headSkip, headMsg, err := p.blameCommitFile(ctx, p.headHash, normPath, nil)
	if err != nil {
		return model.FileBlame{}, err
	}
	if headBin {
		return model.FileBlame{
			Path:          normPath,
			IsWorkingTree: true,
			IsBinary:      true,
			Message:       headMsg,
		}, nil
	}
	if headSkip {
		return model.FileBlame{
			Path:          normPath,
			IsWorkingTree: true,
			Skipped:       true,
			Message:       headMsg,
		}, nil
	}

	diskExists := false
	var fileInfo os.FileInfo
	if fi, statErr := os.Stat(fullDiskPath); statErr == nil {
		if fi.Mode().IsRegular() {
			diskExists = true
			fileInfo = fi
		} else if !fi.IsDir() {
			return model.FileBlame{
				Path:          normPath,
				OldLines:      oldLines,
				IsWorkingTree: true,
				Skipped:       true,
				Message:       "Non-regular file (blame unavailable)",
			}, nil
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return model.FileBlame{}, model.NewRuntimeError("failed to stat %s: %w", normPath, statErr)
	}

	if !diskExists {
		if !headExists {
			return model.FileBlame{
				Path:          normPath,
				IsWorkingTree: true,
				Message:       "No blame available for this path",
			}, nil
		}
		return model.FileBlame{
			Path:          normPath,
			OldLines:      oldLines,
			SourceLines:   buildCommittedSourceLines(headTexts, oldLines),
			IsWorkingTree: true,
			IsDeleted:     true,
		}, nil
	}

	if fileInfo.Size() == 0 {
		return model.FileBlame{
			Path:          normPath,
			OldLines:      oldLines,
			IsWorkingTree: true,
		}, nil
	}
	if fileInfo.Size() > p.opts.MaxFileBytes {
		return model.FileBlame{
			Path:          normPath,
			OldLines:      oldLines,
			IsWorkingTree: true,
			Skipped:       true,
			Message:       fmt.Sprintf("File too large for blame (limit: %s)", formatByteSize(p.opts.MaxFileBytes)),
		}, nil
	}
	if isBin, binErr := isFileBinary(fullDiskPath); binErr == nil && isBin {
		return model.FileBlame{
			Path:          normPath,
			OldLines:      oldLines,
			IsWorkingTree: true,
			IsBinary:      true,
			Message:       "Binary file (blame unavailable)",
		}, nil
	}

	data, readErr := os.ReadFile(fullDiskPath)
	if readErr != nil {
		return model.FileBlame{}, model.NewRuntimeError("failed to read disk content for %s: %w", normPath, readErr)
	}
	diskContent := string(data)
	diskLines := splitSourceLines(diskContent)
	if len(diskLines) > p.opts.MaxFileLines {
		return model.FileBlame{
			Path:          normPath,
			OldLines:      oldLines,
			IsWorkingTree: true,
			Skipped:       true,
			Message:       fmt.Sprintf("File has too many lines for blame (limit: %d)", p.opts.MaxFileLines),
		}, nil
	}

	var sourceLines []model.SourceBlameLine
	if !headExists {
		sourceLines = make([]model.SourceBlameLine, len(diskLines))
		for i, text := range diskLines {
			sourceLines[i] = model.SourceBlameLine{
				LineNo:  i + 1,
				Text:    text,
				IsLocal: true,
			}
		}
	} else {
		args := withGitDiffConfigArgs(
			"diff",
			"-U0",
			"--inter-hunk-context=0",
			"--no-color",
			"--no-ext-diff",
			"--no-textconv",
			"--ignore-submodules=none",
			p.headHash,
			"--",
			":(literal)"+normPath,
		)
		diffOut, diffErr := runGitCommand(ctx, p.repoRootClean, nil, args...)
		if diffErr != nil {
			if errors.Is(diffErr, context.Canceled) || errors.Is(diffErr, context.DeadlineExceeded) {
				return model.FileBlame{}, diffErr
			}
			var exitErr *model.ExitCodeError
			if errors.As(diffErr, &exitErr) {
				return model.FileBlame{}, diffErr
			}
			return model.FileBlame{}, model.NewRuntimeError("failed to diff working tree for blame on %s: %w", normPath, diffErr)
		}
		hunks := parseUnifiedDiffHunks(diffOut)
		sourceLines = alignWorkingTreeBlameFromHunks(headTexts, oldLines, diskLines, hunks)
	}

	return model.FileBlame{
		Path:          normPath,
		OldLines:      oldLines,
		SourceLines:   sourceLines,
		IsWorkingTree: true,
	}, nil
}

func (p *FileBlameProvider) loadCommits(ctx context.Context, normPath string) (model.FileBlame, error) {
	if hasDotDotSegment(normPath) || path.Clean(normPath) == "." {
		return model.FileBlame{
			Path:    normPath,
			Message: "No blame available for this path",
		}, nil
	}
	fromMeta, err := p.lookupGitBlobMeta(ctx, p.fromHash, normPath)
	if err != nil {
		return model.FileBlame{}, err
	}
	toMeta, err := p.lookupGitBlobMeta(ctx, p.toHash, normPath)
	if err != nil {
		return model.FileBlame{}, err
	}

	oldLines, fromTexts, fromExists, oldBin, oldSkip, oldMsg, err := p.blameCommitFile(ctx, p.fromHash, normPath, &fromMeta)
	if err != nil {
		return model.FileBlame{}, err
	}
	if oldBin {
		return model.FileBlame{
			Path:     normPath,
			IsBinary: true,
			Message:  oldMsg,
		}, nil
	}
	if oldSkip {
		return model.FileBlame{
			Path:    normPath,
			Skipped: true,
			Message: oldMsg,
		}, nil
	}

	var (
		newLines []model.BlameLine
		toTexts  []string
		toExists bool
		newBin   bool
		newSkip  bool
		newMsg   string
	)
	// Fast path: when both revisions reference the exact same blob object and the
	// commits themselves are identical, reuse the blame result directly.
	if fromMeta.exists && toMeta.exists && fromMeta.oid != "" && fromMeta.oid == toMeta.oid && p.fromHash == p.toHash {
		newLines = oldLines
		toTexts = fromTexts
		toExists = true
	} else {
		newLines, toTexts, toExists, newBin, newSkip, newMsg, err = p.blameCommitFile(ctx, p.toHash, normPath, &toMeta)
		if err != nil {
			return model.FileBlame{}, err
		}
	}
	if newBin {
		return model.FileBlame{
			Path:     normPath,
			IsBinary: true,
			Message:  newMsg,
		}, nil
	}
	if newSkip {
		return model.FileBlame{
			Path:    normPath,
			Skipped: true,
			Message: newMsg,
		}, nil
	}

	var sourceLines []model.SourceBlameLine
	isDeleted := false
	if toExists {
		sourceLines = buildCommittedSourceLines(toTexts, newLines)
	} else if fromExists {
		sourceLines = buildCommittedSourceLines(fromTexts, oldLines)
		isDeleted = true
	}

	return model.FileBlame{
		Path:        normPath,
		OldLines:    oldLines,
		NewLines:    newLines,
		SourceLines: sourceLines,
		IsDeleted:   isDeleted,
	}, nil
}

type gitBlobMeta struct {
	exists bool
	size   int64
	oid    string
}

func (p *FileBlameProvider) lookupGitBlobMeta(ctx context.Context, commitHash, normPath string) (gitBlobMeta, error) {
	if isZeroObjectHash(commitHash) {
		return gitBlobMeta{}, nil
	}
	if strings.ContainsAny(normPath, "\r\n") {
		return gitBlobMeta{}, model.NewRuntimeError("path %q contains unsupported newline character for blame", normPath)
	}
	spec := commitHash + ":" + normPath + "\n"
	out, err := runGitCommandWithGitDir(ctx, p.gitDir, strings.NewReader(spec),
		"cat-file", "--batch-check=%(objecttype) %(objectsize) %(objectname)",
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return gitBlobMeta{}, err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return gitBlobMeta{}, err
		}
		return gitBlobMeta{}, model.NewRuntimeError("failed to inspect %s at commit %s: %w", normPath, shortCommitHash(commitHash), err)
	}
	return parseGitBatchCheckLine(string(out)), nil
}

func parseGitBatchCheckLine(out string) gitBlobMeta {
	line := strings.TrimSpace(out)
	if line == "" || strings.HasSuffix(line, " missing") {
		return gitBlobMeta{}
	}
	fields := strings.Fields(line)
	if len(fields) < 3 || fields[0] != "blob" {
		return gitBlobMeta{}
	}
	size, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return gitBlobMeta{}
	}
	return gitBlobMeta{
		exists: true,
		size:   size,
		oid:    fields[2],
	}
}

func (p *FileBlameProvider) blameCommitFile(
	ctx context.Context,
	commitHash string,
	normPath string,
	preloaded *gitBlobMeta,
) ([]model.BlameLine, []string, bool, bool, bool, string, error) {
	if isZeroObjectHash(commitHash) {
		return nil, nil, false, false, false, "", nil
	}

	var meta gitBlobMeta
	if preloaded != nil {
		meta = *preloaded
	} else {
		var err error
		meta, err = p.lookupGitBlobMeta(ctx, commitHash, normPath)
		if err != nil {
			return nil, nil, false, false, false, "", err
		}
	}
	if !meta.exists {
		return nil, nil, false, false, false, "", nil
	}
	if meta.size == 0 {
		return nil, nil, true, false, false, "", nil
	}
	if meta.size > p.opts.MaxFileBytes {
		return nil, nil, true, false, true, fmt.Sprintf("File too large for blame (limit: %s)", formatByteSize(p.opts.MaxFileBytes)), nil
	}

	spec := commitHash + ":" + normPath
	lineCount, err := p.inspectBlobBinaryAndLines(ctx, spec)
	if err != nil {
		if errors.Is(err, errBlobBinary) {
			return nil, nil, true, true, false, "Binary file (blame unavailable)", nil
		}
		if errors.Is(err, errBlobTooManyLines) {
			return nil, nil, true, false, true, fmt.Sprintf("File has too many lines for blame (limit: %d)", p.opts.MaxFileLines), nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, true, false, false, "", err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return nil, nil, true, false, false, "", err
		}
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to read %s at commit %s: %w", normPath, shortCommitHash(commitHash), err)
	}
	if lineCount == 0 {
		return nil, nil, true, false, false, "", nil
	}

	out, err := runGitCommandWithGitDir(ctx, p.gitDir, nil,
		"blame", "--porcelain", "--no-textconv", commitHash, "--", normPath,
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, true, false, false, "", err
		}
		var exitErr *model.ExitCodeError
		if errors.As(err, &exitErr) {
			return nil, nil, true, false, false, "", err
		}
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to blame %s at commit %s: %w", normPath, shortCommitHash(commitHash), err)
	}

	lines, texts, err := parseGitBlamePorcelain(out)
	if err != nil {
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to parse blame for %s at commit %s: %w", normPath, shortCommitHash(commitHash), err)
	}
	return lines, texts, true, false, false, "", nil
}

func (p *FileBlameProvider) inspectBlobBinaryAndLines(ctx context.Context, spec string) (int, error) {
	lineCount := 0
	streamErr := runGitCommandWithGitDirStream(ctx, p.gitDir, []string{"cat-file", "blob", spec}, func(r io.Reader) error {
		buf := make([]byte, 32*1024)
		sample := make([]byte, 0, binarySniffLen)
		checkedBinary := false
		hasBytes := false
		lastByte := byte(0)

		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				hasBytes = true
				lastByte = chunk[n-1]

				if !checkedBinary {
					need := binarySniffLen - len(sample)
					if need > 0 {
						take := min(need, len(chunk))
						sample = append(sample, chunk[:take]...)
					}
					if len(sample) >= binarySniffLen || err == io.EOF {
						checkedBinary = true
						if isBinaryBytes(sample) {
							return errBlobBinary
						}
					}
				}

				lineCount += bytes.Count(chunk, []byte{'\n'})
				if checkedBinary && lineCount > p.opts.MaxFileLines {
					return errBlobTooManyLines
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
		}

		if hasBytes && !checkedBinary && len(sample) > 0 {
			if isBinaryBytes(sample) {
				return errBlobBinary
			}
		}
		if hasBytes && lastByte != '\n' {
			lineCount++
		}
		if lineCount > p.opts.MaxFileLines {
			return errBlobTooManyLines
		}
		return nil
	})
	if streamErr != nil {
		return 0, streamErr
	}
	return lineCount, nil
}

type blameCommitMeta struct {
	authorName string
	authorTime int64
	hasTime    bool
	authorTZ   string
}

func (m blameCommitMeta) toTime() time.Time {
	if !m.hasTime {
		return time.Time{}
	}
	t := time.Unix(m.authorTime, 0).UTC()
	if m.authorTZ != "" {
		if parsed, err := time.Parse("-0700", m.authorTZ); err == nil {
			t = t.In(parsed.Location())
		}
	}
	return t
}

// parseGitBlamePorcelain parses output of `git blame --porcelain`.
// Unknown header lines are ignored for forward compatibility with future Git versions.
func parseGitBlamePorcelain(out []byte) ([]model.BlameLine, []string, error) {
	if len(out) == 0 {
		return nil, nil, nil
	}

	rawLines := bytes.Split(out, []byte{'\n'})
	// Drop single trailing empty slice from final '\n'.
	if len(rawLines) > 0 && len(rawLines[len(rawLines)-1]) == 0 {
		rawLines = rawLines[:len(rawLines)-1]
	}

	metaCache := make(map[string]blameCommitMeta)
	blameLines := make([]model.BlameLine, 0)
	texts := make([]string, 0)

	for i := 0; i < len(rawLines); {
		header := string(rawLines[i])
		if header == "" {
			i++
			continue
		}
		fields := strings.Fields(header)
		if len(fields) < 3 || !isHexString(fields[0]) || len(fields[0]) < shortHashLen {
			return nil, nil, fmt.Errorf("unexpected blame header line: %q", header)
		}
		fullHash := fields[0]
		meta := metaCache[fullHash]
		i++

		foundText := false
		var text string
		for i < len(rawLines) {
			cur := rawLines[i]
			i++
			if len(cur) > 0 && cur[0] == '\t' {
				text = strings.TrimSuffix(string(cur[1:]), "\r")
				foundText = true
				break
			}
			lineStr := string(cur)
			key, val, hasSpace := strings.Cut(lineStr, " ")
			if !hasSpace {
				// Ignore flag-only headers (e.g., "boundary") and unknown keys.
				continue
			}
			switch key {
			case "author":
				meta.authorName = val
			case "author-time":
				if sec, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil {
					meta.authorTime = sec
					meta.hasTime = true
				}
			case "author-tz":
				meta.authorTZ = strings.TrimSpace(val)
			}
		}
		if !foundText {
			return nil, nil, fmt.Errorf("missing source line content for commit %s", shortCommitHash(fullHash))
		}

		metaCache[fullHash] = meta
		blameLines = append(blameLines, model.BlameLine{
			Hash:       shortCommitHash(fullHash),
			FullHash:   fullHash,
			AuthorName: meta.authorName,
			Date:       meta.toTime(),
		})
		texts = append(texts, text)
	}

	return blameLines, texts, nil
}

func isHexString(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func buildCommittedSourceLines(texts []string, blames []model.BlameLine) []model.SourceBlameLine {
	if len(texts) == 0 {
		return nil
	}
	out := make([]model.SourceBlameLine, len(texts))
	for i, text := range texts {
		var bl model.BlameLine
		if i < len(blames) {
			bl = blames[i]
		}
		out[i] = model.SourceBlameLine{
			LineNo: i + 1,
			Text:   text,
			Blame:  bl,
		}
	}
	return out
}

type unifiedDiffHunk struct {
	oldStart int
	oldCount int
	newStart int
	newCount int
}

func parseHunkRange(spec string) (start, count int, ok bool) {
	startStr, countStr, hasComma := strings.Cut(spec, ",")
	s, err := strconv.Atoi(startStr)
	if err != nil || s < 0 {
		return 0, 0, false
	}
	if !hasComma {
		return s, 1, true
	}
	c, err := strconv.Atoi(countStr)
	if err != nil || c < 0 {
		return 0, 0, false
	}
	return s, c, true
}

func parseUnifiedDiffHunks(diffOut []byte) []unifiedDiffHunk {
	if len(diffOut) == 0 {
		return nil
	}
	var hunks []unifiedDiffHunk
	for _, rawLine := range bytes.Split(diffOut, []byte{'\n'}) {
		if !bytes.HasPrefix(rawLine, []byte("@@ -")) {
			continue
		}
		line := string(rawLine[4:])
		endIdx := strings.Index(line, " @@")
		if endIdx < 0 {
			continue
		}
		oldSpec, newSpec, ok := strings.Cut(line[:endIdx], " +")
		if !ok {
			continue
		}
		oldStart, oldCount, okOld := parseHunkRange(oldSpec)
		newStart, newCount, okNew := parseHunkRange(newSpec)
		if !okOld || !okNew {
			continue
		}
		hunks = append(hunks, unifiedDiffHunk{
			oldStart: oldStart,
			oldCount: oldCount,
			newStart: newStart,
			newCount: newCount,
		})
	}
	return hunks
}

func alignWorkingTreeBlameFromHunks(
	headTexts []string,
	headBlame []model.BlameLine,
	diskLines []string,
	hunks []unifiedDiffHunk,
) []model.SourceBlameLine {
	if len(diskLines) == 0 {
		return nil
	}

	out := make([]model.SourceBlameLine, 0, len(diskLines))
	appendHeadLine := func(headIdx, diskIdx int) {
		var bl model.BlameLine
		if headIdx >= 0 && headIdx < len(headBlame) {
			bl = headBlame[headIdx]
		}
		out = append(out, model.SourceBlameLine{
			LineNo:  diskIdx + 1,
			Text:    diskLines[diskIdx],
			Blame:   bl,
			IsLocal: false,
		})
	}
	appendLocalLine := func(diskIdx int) {
		out = append(out, model.SourceBlameLine{
			LineNo:  diskIdx + 1,
			Text:    diskLines[diskIdx],
			IsLocal: true,
		})
	}

	headIdx := 0
	diskIdx := 0
	for _, h := range hunks {
		// Convert 1-based git hunk offsets to 0-based indices.
		// In `git diff -U0`, a pure insertion has oldCount==0 and oldStart is the line before
		// the insertion point (0 means before line 1). Similarly for newCount==0.
		oldTarget := h.oldStart - 1
		if h.oldCount == 0 {
			oldTarget = h.oldStart
		}
		newTarget := h.newStart - 1
		if h.newCount == 0 {
			newTarget = h.newStart
		}
		if oldTarget < headIdx {
			oldTarget = headIdx
		}
		if newTarget < diskIdx {
			newTarget = diskIdx
		}

		for diskIdx < newTarget && diskIdx < len(diskLines) {
			appendHeadLine(headIdx, diskIdx)
			headIdx++
			diskIdx++
		}
		headIdx = oldTarget

		// For replacement hunks, trim identical leading/trailing lines so lines whose only
		// difference is CRLF vs LF or missing EOF newline preserve their committed HEAD blame.
		oldRem := h.oldCount
		newRem := h.newCount
		if oldRem > 0 && newRem > 0 {
			for oldRem > 0 && newRem > 0 && headIdx < len(headTexts) && diskIdx < len(diskLines) && headTexts[headIdx] == diskLines[diskIdx] {
				appendHeadLine(headIdx, diskIdx)
				headIdx++
				diskIdx++
				oldRem--
				newRem--
			}
			suffixMatch := 0
			for suffixMatch < oldRem && suffixMatch < newRem {
				hi := headIdx + oldRem - 1 - suffixMatch
				di := diskIdx + newRem - 1 - suffixMatch
				if hi < 0 || hi >= len(headTexts) || di < 0 || di >= len(diskLines) || headTexts[hi] != diskLines[di] {
					break
				}
				suffixMatch++
			}
			localCount := newRem - suffixMatch
			for i := 0; i < localCount && diskIdx < len(diskLines); i++ {
				appendLocalLine(diskIdx)
				diskIdx++
			}
			headIdx += oldRem - suffixMatch
			for i := 0; i < suffixMatch && diskIdx < len(diskLines); i++ {
				appendHeadLine(headIdx, diskIdx)
				headIdx++
				diskIdx++
			}
			continue
		}

		for i := 0; i < newRem && diskIdx < len(diskLines); i++ {
			appendLocalLine(diskIdx)
			diskIdx++
		}
		headIdx += oldRem
	}

	for diskIdx < len(diskLines) {
		appendHeadLine(headIdx, diskIdx)
		headIdx++
		diskIdx++
	}
	return out
}

func splitSourceLines(content string) []string {
	if content == "" {
		return nil
	}
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	if normalized == "" {
		return []string{""}
	}
	return strings.Split(normalized, "\n")
}

func shortCommitHash(hex string) string {
	if len(hex) > shortHashLen {
		return hex[:shortHashLen]
	}
	return hex
}
