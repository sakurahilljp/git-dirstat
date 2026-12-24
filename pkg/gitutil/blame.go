package gitutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	// DefaultMaxBlameFileBytes is the default maximum file size (in bytes) for running blame.
	DefaultMaxBlameFileBytes = 1 * 1024 * 1024 // 1 MiB
	// DefaultMaxBlameLines is the default maximum line count for running blame.
	DefaultMaxBlameLines = 5000
	shortHashLen         = 7
)

// FileBlameOptions configures on-demand single-file blame generation.
type FileBlameOptions struct {
	MaxFileBytes int64
	MaxFileLines int
}

// FileBlameProvider computes line-level blame metadata, full-file annotated source views,
// and commit messages for individual files on demand using go-git.
// It opens an independent git.Repository handle so blame execution can run concurrently with
// FileDiffProvider without sharing mutable go-git ObjectStorage state.
// It is safe for concurrent use from Bubble Tea command goroutines.
type FileBlameProvider struct {
	mu            sync.Mutex
	isWorkingTree bool
	repoRootClean string
	evalRepoRoot  string
	repo          *git.Repository
	headCommit    *object.Commit
	fromCommit    *object.Commit
	toCommit      *object.Commit
	opts          FileBlameOptions
}

// NewFileBlameProvider creates a FileBlameProvider bound to the resolved comparison target.
// It opens a dedicated repository handle at repoRoot to remain race-free alongside FileDiffProvider.
func NewFileBlameProvider(resolved *ResolvedCommits, repoRoot string, opts FileBlameOptions) (*FileBlameProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if strings.TrimSpace(repoRoot) == "" {
		return nil, model.NewRuntimeError("repository root is required for blame")
	}

	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultMaxBlameFileBytes
	}
	if opts.MaxFileLines <= 0 {
		opts.MaxFileLines = DefaultMaxBlameLines
	}

	if resolved.IsWorkingTree {
		if resolved.HeadCommit == nil {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree blame")
		}
	} else {
		if resolved.FromCommit == nil || resolved.ToCommit == nil {
			return nil, model.NewRuntimeError("from and to commits are required for commit blame")
		}
	}

	repoCtx, err := OpenRepository(repoRoot)
	if err != nil {
		return nil, err
	}

	repoRootClean := filepath.Clean(repoRoot)
	evalRepoRoot := repoRootClean
	if resolvedRoot, rootErr := filepath.EvalSymlinks(repoRootClean); rootErr == nil {
		evalRepoRoot = resolvedRoot
	}

	p := &FileBlameProvider{
		isWorkingTree: resolved.IsWorkingTree,
		repoRootClean: repoRootClean,
		evalRepoRoot:  evalRepoRoot,
		repo:          repoCtx.Repo,
		opts:          opts,
	}
	closeOnErr := true
	defer func() {
		if closeOnErr {
			_ = p.Close()
		}
	}()

	if resolved.IsWorkingTree {
		headCommit, err := p.repo.CommitObject(resolved.HeadCommit.Hash)
		if err != nil {
			return nil, model.NewRuntimeError("failed to resolve HEAD commit %s for blame: %w", resolved.HeadCommit.Hash, err)
		}
		p.headCommit = headCommit
	} else {
		fromCommit, err := p.repo.CommitObject(resolved.FromCommit.Hash)
		if err != nil {
			return nil, model.NewRuntimeError("failed to resolve base commit %s for blame: %w", resolved.FromCommit.Hash, err)
		}
		toCommit, err := p.repo.CommitObject(resolved.ToCommit.Hash)
		if err != nil {
			return nil, model.NewRuntimeError("failed to resolve target commit %s for blame: %w", resolved.ToCommit.Hash, err)
		}
		p.fromCommit = fromCommit
		p.toCommit = toCommit
	}

	closeOnErr = false
	return p, nil
}

// Close releases underlying repository resources if the storer implements io.Closer.
func (p *FileBlameProvider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.repo == nil || p.repo.Storer == nil {
		return nil
	}
	if closer, ok := p.repo.Storer.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// Load computes blame metadata and full-file source lines for a single repository-relative file path.
func (p *FileBlameProvider) Load(filePath string) (model.FileBlame, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FileBlame{
			Path:          filePath,
			IsWorkingTree: p.isWorkingTree,
			Message:       "No blame available for this path",
		}, nil
	}

	if p.isWorkingTree {
		return p.loadWorkingTree(normPath)
	}
	return p.loadCommits(normPath)
}

// LoadCommit loads commit metadata and full commit message for a commit SHA-1 hash.
func (p *FileBlameProvider) LoadCommit(hash string) (model.CommitInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	trimmed := strings.TrimSpace(hash)
	if trimmed == "" || !plumbing.IsHash(trimmed) {
		return model.CommitInfo{}, model.NewRuntimeError("invalid commit hash %q", hash)
	}

	commit, err := p.repo.CommitObject(plumbing.NewHash(trimmed))
	if err != nil {
		return model.CommitInfo{}, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}

	fullHash := commit.Hash.String()
	return model.CommitInfo{
		Hash:        fullHash,
		ShortHash:   shortCommitHash(fullHash),
		AuthorName:  commit.Author.Name,
		AuthorEmail: commit.Author.Email,
		Date:        commit.Author.When,
		Message:     commit.Message,
	}, nil
}

func (p *FileBlameProvider) loadWorkingTree(normPath string) (model.FileBlame, error) {
	fullDiskPath, err := resolveSafeRepoPath(p.repoRootClean, p.evalRepoRoot, normPath)
	if err != nil {
		return model.FileBlame{}, err
	}

	oldLines, headTexts, headExists, headBin, headSkip, headMsg, err := p.blameCommitFile(p.headCommit, normPath)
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
		sourceLines = alignWorkingTreeBlame(strings.Join(headTexts, "\n"), oldLines, diskContent)
	}

	return model.FileBlame{
		Path:          normPath,
		OldLines:      oldLines,
		SourceLines:   sourceLines,
		IsWorkingTree: true,
	}, nil
}

func (p *FileBlameProvider) loadCommits(normPath string) (model.FileBlame, error) {
	oldLines, fromTexts, fromExists, oldBin, oldSkip, oldMsg, err := p.blameCommitFile(p.fromCommit, normPath)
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

	newLines, toTexts, toExists, newBin, newSkip, newMsg, err := p.blameCommitFile(p.toCommit, normPath)
	if err != nil {
		return model.FileBlame{}, err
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

func (p *FileBlameProvider) blameCommitFile(commit *object.Commit, normPath string) ([]model.BlameLine, []string, bool, bool, bool, string, error) {
	if commit == nil {
		return nil, nil, false, false, false, "", nil
	}

	file, err := commit.File(normPath)
	if err != nil {
		if errors.Is(err, object.ErrFileNotFound) {
			return nil, nil, false, false, false, "", nil
		}
		return nil, nil, false, false, false, "", model.NewRuntimeError("failed to read %s at commit %s: %w", normPath, shortCommitHash(commit.Hash.String()), err)
	}

	if file.Size == 0 {
		return nil, nil, true, false, false, "", nil
	}

	if file.Size > p.opts.MaxFileBytes {
		return nil, nil, true, false, true, fmt.Sprintf("File too large for blame (limit: %s)", formatByteSize(p.opts.MaxFileBytes)), nil
	}

	isBin, binErr := file.IsBinary()
	if binErr == nil && isBin {
		return nil, nil, true, true, false, "Binary file (blame unavailable)", nil
	}

	reader, err := file.Reader()
	if err != nil {
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to open %s at commit %s: %w", normPath, shortCommitHash(commit.Hash.String()), err)
	}
	lineCount, countErr := countLinesFromReader(reader)
	_ = reader.Close()
	if countErr != nil {
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to count lines for %s at commit %s: %w", normPath, shortCommitHash(commit.Hash.String()), countErr)
	}
	if lineCount == 0 {
		return nil, nil, true, false, false, "", nil
	}
	if lineCount > p.opts.MaxFileLines {
		return nil, nil, true, false, true, fmt.Sprintf("File has too many lines for blame (limit: %d)", p.opts.MaxFileLines), nil
	}

	res, err := git.Blame(commit, normPath)
	if err != nil {
		return nil, nil, true, false, false, "", model.NewRuntimeError("failed to blame %s at commit %s: %w", normPath, shortCommitHash(commit.Hash.String()), err)
	}

	out := make([]model.BlameLine, len(res.Lines))
	texts := make([]string, len(res.Lines))
	for i, l := range res.Lines {
		if l == nil {
			continue
		}
		fullHash := l.Hash.String()
		out[i] = model.BlameLine{
			Hash:       shortCommitHash(fullHash),
			FullHash:   fullHash,
			AuthorName: l.AuthorName,
			Date:       l.Date,
		}
		texts[i] = strings.TrimSuffix(l.Text, "\r")
	}
	return out, texts, true, false, false, "", nil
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

func alignWorkingTreeBlame(headContent string, headBlame []model.BlameLine, diskContent string) []model.SourceBlameLine {
	diskLines := splitSourceLines(diskContent)
	if len(diskLines) == 0 {
		return nil
	}

	// Normalize CRLF -> LF and ensure trailing newline on non-empty sides so line-mode
	// diff chunks always count complete lines accurately (including files without EOF '\n').
	normHead := strings.ReplaceAll(headContent, "\r\n", "\n")
	normDisk := strings.ReplaceAll(diskContent, "\r\n", "\n")
	if normHead != "" && !strings.HasSuffix(normHead, "\n") {
		normHead += "\n"
	}
	if normDisk != "" && !strings.HasSuffix(normDisk, "\n") {
		normDisk += "\n"
	}
	dmpDiffs := diff.Do(normHead, normDisk)

	out := make([]model.SourceBlameLine, 0, len(diskLines))
	headIdx := 0
	diskIdx := 0
	for _, d := range dmpDiffs {
		chunkLines := countDiffChunkLines(d.Text)
		if chunkLines == 0 {
			continue
		}
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			for i := 0; i < chunkLines && diskIdx < len(diskLines); i++ {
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
				headIdx++
				diskIdx++
			}
		case diffmatchpatch.DiffInsert:
			for i := 0; i < chunkLines && diskIdx < len(diskLines); i++ {
				out = append(out, model.SourceBlameLine{
					LineNo:  diskIdx + 1,
					Text:    diskLines[diskIdx],
					IsLocal: true,
				})
				diskIdx++
			}
		case diffmatchpatch.DiffDelete:
			headIdx += chunkLines
		}
	}

	// Defensive tail fill if diff chunking stopped short of diskLines.
	for diskIdx < len(diskLines) {
		out = append(out, model.SourceBlameLine{
			LineNo:  diskIdx + 1,
			Text:    diskLines[diskIdx],
			IsLocal: true,
		})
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

func countDiffChunkLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n")
}

func shortCommitHash(hex string) string {
	if len(hex) > shortHashLen {
		return hex[:shortHashLen]
	}
	return hex
}
