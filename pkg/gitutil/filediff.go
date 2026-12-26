package gitutil

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	fdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	// DefaultDiffContextLines is the default number of unchanged context lines around each hunk.
	DefaultDiffContextLines = 3
	// DefaultMaxDiffFileBytes is the default maximum size per side (in bytes) for generating a diff.
	DefaultMaxDiffFileBytes = 2 * 1024 * 1024 // 2 MiB
	// DefaultMaxDiffLines is the default maximum number of unified diff lines returned for display.
	DefaultMaxDiffLines = 2000
)

// FileDiffOptions configures on-demand single-file unified diff generation.
type FileDiffOptions struct {
	ContextLines int
	MaxFileBytes int64
	MaxDiffLines int
}

// FileDiffProvider computes unified diffs for individual files on demand using go-git.
// It is safe for concurrent use from Bubble Tea command goroutines.
type FileDiffProvider struct {
	mu            sync.Mutex
	isWorkingTree bool
	repoRoot      string
	repoRootClean string
	evalRepoRoot  string
	headTree      *object.Tree
	fromTree      *object.Tree
	toTree        *object.Tree
	opts          FileDiffOptions
}

// NewFileDiffProvider creates a FileDiffProvider bound to the resolved comparison target.
func NewFileDiffProvider(resolved *ResolvedCommits, repoRoot string, opts FileDiffOptions) (*FileDiffProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}

	if opts.ContextLines <= 0 {
		opts.ContextLines = DefaultDiffContextLines
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultMaxDiffFileBytes
	}
	if opts.MaxDiffLines <= 0 {
		opts.MaxDiffLines = DefaultMaxDiffLines
	}

	repoRootClean := ""
	evalRepoRoot := ""
	if strings.TrimSpace(repoRoot) != "" {
		repoRootClean = filepath.Clean(repoRoot)
		evalRepoRoot = repoRootClean
		if resolvedRoot, rootErr := filepath.EvalSymlinks(repoRootClean); rootErr == nil {
			evalRepoRoot = resolvedRoot
		}
	}

	p := &FileDiffProvider{
		isWorkingTree: resolved.IsWorkingTree,
		repoRoot:      repoRoot,
		repoRootClean: repoRootClean,
		evalRepoRoot:  evalRepoRoot,
		opts:          opts,
	}

	if resolved.IsWorkingTree {
		if resolved.HeadCommit == nil {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree diff")
		}
		headTree, err := resolved.HeadCommit.Tree()
		if err != nil {
			return nil, model.NewRuntimeError("failed to get HEAD tree: %w", err)
		}
		p.headTree = headTree
	} else {
		if resolved.FromCommit == nil || resolved.ToCommit == nil {
			return nil, model.NewRuntimeError("from and to commits are required for commit diff")
		}
		fromTree, err := resolved.FromCommit.Tree()
		if err != nil {
			return nil, model.NewRuntimeError("failed to get tree for commit %s: %w", resolved.FromCommit.Hash, err)
		}
		toTree, err := resolved.ToCommit.Tree()
		if err != nil {
			return nil, model.NewRuntimeError("failed to get tree for commit %s: %w", resolved.ToCommit.Hash, err)
		}
		p.fromTree = fromTree
		p.toTree = toTree
	}

	return p, nil
}

// Load computes the plain unified diff for a single repository-relative file path.
func (p *FileDiffProvider) Load(filePath string) (model.FilePatch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FilePatch{
			Path:    filePath,
			Message: "No diff available for this path",
		}, nil
	}

	if p.isWorkingTree {
		return p.loadWorkingTree(normPath)
	}
	return p.loadCommits(normPath)
}

func (p *FileDiffProvider) loadCommits(normPath string) (model.FilePatch, error) {
	return diffTreesForFile(p.fromTree, p.toTree, normPath, p.opts)
}

func diffTreesForFile(fromTree, toTree *object.Tree, normPath string, opts FileDiffOptions) (model.FilePatch, error) {
	if opts.ContextLines <= 0 {
		opts.ContextLines = DefaultDiffContextLines
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = DefaultMaxDiffFileBytes
	}
	if opts.MaxDiffLines <= 0 {
		opts.MaxDiffLines = DefaultMaxDiffLines
	}

	fromFile, fromExists, err := lookupTreeFile(fromTree, normPath)
	if err != nil {
		return model.FilePatch{}, model.NewRuntimeError("failed to read %s from base commit: %w", normPath, err)
	}
	toFile, toExists, err := lookupTreeFile(toTree, normPath)
	if err != nil {
		return model.FilePatch{}, model.NewRuntimeError("failed to read %s from target commit: %w", normPath, err)
	}

	if !fromExists && !toExists {
		return model.FilePatch{
			Path:    normPath,
			Message: "No diff available for this path",
		}, nil
	}

	var fromBinary, toBinary bool
	if fromExists {
		fromBinary, _ = fromFile.IsBinary()
	}
	if toExists {
		toBinary, _ = toFile.IsBinary()
	}
	if fromBinary || toBinary {
		if fromExists && toExists && fromFile.Hash == toFile.Hash {
			return model.FilePatch{
				Path:    normPath,
				Message: "No textual changes",
			}, nil
		}
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, nil
	}

	if (fromExists && fromFile.Size > opts.MaxFileBytes) || (toExists && toFile.Size > opts.MaxFileBytes) {
		return model.FilePatch{
			Path:      normPath,
			Truncated: true,
			Message:   fmt.Sprintf("File too large to display diff (limit: %s)", formatByteSize(opts.MaxFileBytes)),
		}, nil
	}

	var fromMeta, toMeta fdiff.File
	var fromContent, toContent string

	if fromExists {
		fromContent, err = fromFile.Contents()
		if err != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to read base content for %s: %w", normPath, err)
		}
		fromMeta = patchFileMeta{hash: fromFile.Hash, mode: fromFile.Mode, path: normPath}
	}
	if toExists {
		toContent, err = toFile.Contents()
		if err != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to read target content for %s: %w", normPath, err)
		}
		toMeta = patchFileMeta{hash: toFile.Hash, mode: toFile.Mode, path: normPath}
	}

	if fromExists && toExists && fromContent == toContent {
		return model.FilePatch{
			Path:    normPath,
			Message: "No textual changes",
		}, nil
	}

	return buildUnifiedFilePatch(normPath, fromMeta, fromContent, toMeta, toContent, opts.ContextLines, opts.MaxDiffLines)
}

func (p *FileDiffProvider) loadWorkingTree(normPath string) (model.FilePatch, error) {
	fullDiskPath, err := p.resolveSafeDiskPath(normPath)
	if err != nil {
		return model.FilePatch{}, err
	}

	headFile, headExists, err := lookupTreeFile(p.headTree, normPath)
	if err != nil {
		return model.FilePatch{}, model.NewRuntimeError("failed to read %s from HEAD: %w", normPath, err)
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

	if !headExists && !diskExists {
		return model.FilePatch{
			Path:    normPath,
			Message: "No diff available for this path",
		}, nil
	}

	var headBinary, diskBinary bool
	if headExists {
		headBinary, _ = headFile.IsBinary()
	}
	if diskExists {
		if bin, binErr := isFileBinary(fullDiskPath); binErr == nil {
			diskBinary = bin
		}
	}

	if headExists && diskExists && (headBinary || diskBinary) {
		identical, cmpErr := compareBinaryFiles(headFile, fullDiskPath, fileInfo)
		if cmpErr != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to compare binary file %s: %w", normPath, cmpErr)
		}
		if identical {
			return model.FilePatch{
				Path:    normPath,
				Message: "No textual changes",
			}, nil
		}
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, nil
	}
	if headBinary || diskBinary {
		return model.FilePatch{
			Path:     normPath,
			IsBinary: true,
			Message:  "Binary file (diff unavailable)",
		}, nil
	}

	if (headExists && headFile.Size > p.opts.MaxFileBytes) || (diskExists && fileInfo.Size() > p.opts.MaxFileBytes) {
		return model.FilePatch{
			Path:      normPath,
			Truncated: true,
			Message:   fmt.Sprintf("File too large to display diff (limit: %s)", formatByteSize(p.opts.MaxFileBytes)),
		}, nil
	}

	var fromMeta, toMeta fdiff.File
	var fromContent, toContent string

	if headExists {
		fromContent, err = headFile.Contents()
		if err != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to read HEAD content for %s: %w", normPath, err)
		}
		fromMeta = patchFileMeta{hash: headFile.Hash, mode: headFile.Mode, path: normPath}
	}
	if diskExists {
		data, readErr := os.ReadFile(fullDiskPath)
		if readErr != nil {
			return model.FilePatch{}, model.NewRuntimeError("failed to read disk content for %s: %w", normPath, readErr)
		}
		toContent = string(data)
		mode := filemode.Regular
		if fileInfo.Mode()&0o111 != 0 {
			mode = filemode.Executable
		}
		toMeta = patchFileMeta{
			hash: plumbing.ComputeHash(plumbing.BlobObject, data),
			mode: mode,
			path: normPath,
		}
	}

	if headExists && diskExists && fromContent == toContent {
		return model.FilePatch{
			Path:    normPath,
			Message: "No textual changes",
		}, nil
	}

	return buildUnifiedFilePatch(normPath, fromMeta, fromContent, toMeta, toContent, p.opts.ContextLines, p.opts.MaxDiffLines)
}

func (p *FileDiffProvider) resolveSafeDiskPath(normPath string) (string, error) {
	return resolveSafeRepoPath(p.repoRootClean, p.evalRepoRoot, normPath)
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

func lookupTreeFile(tree *object.Tree, normPath string) (*object.File, bool, error) {
	if tree == nil {
		return nil, false, nil
	}
	f, err := tree.File(normPath)
	if err != nil {
		if errors.Is(err, object.ErrFileNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return f, true, nil
}

func buildUnifiedFilePatch(
	normPath string,
	fromMeta fdiff.File,
	fromContent string,
	toMeta fdiff.File,
	toContent string,
	contextLines int,
	maxDiffLines int,
) (model.FilePatch, error) {
	dmpDiffs := diff.Do(fromContent, toContent)
	chunks := make([]fdiff.Chunk, 0, len(dmpDiffs))
	for _, d := range dmpDiffs {
		var op fdiff.Operation
		switch d.Type {
		case diffmatchpatch.DiffInsert:
			op = fdiff.Add
		case diffmatchpatch.DiffDelete:
			op = fdiff.Delete
		default:
			op = fdiff.Equal
		}
		chunks = append(chunks, patchChunk{content: d.Text, op: op})
	}

	patch := singleFilePatch{
		filePatch: singleFileDiff{
			from:   fromMeta,
			to:     toMeta,
			chunks: chunks,
		},
	}

	var buf bytes.Buffer
	encoder := fdiff.NewUnifiedEncoder(&buf, contextLines)
	if err := encoder.Encode(patch); err != nil {
		return model.FilePatch{}, model.NewRuntimeError("failed to encode unified diff for %s: %w", normPath, err)
	}

	text := strings.TrimSuffix(buf.String(), "\n")
	if text == "" {
		return model.FilePatch{
			Path:    normPath,
			Message: "No textual changes",
		}, nil
	}

	lines := strings.Split(text, "\n")
	truncated := false
	msg := ""
	if maxDiffLines > 0 && len(lines) > maxDiffLines {
		lines = lines[:maxDiffLines]
		truncated = true
		msg = fmt.Sprintf("... (diff truncated at %d lines)", maxDiffLines)
	}

	return model.FilePatch{
		Path:      normPath,
		Diff:      strings.Join(lines, "\n"),
		Truncated: truncated,
		Message:   msg,
	}, nil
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

// Adapter types implementing plumbing/format/diff interfaces.
type patchFileMeta struct {
	hash plumbing.Hash
	mode filemode.FileMode
	path string
}

func (f patchFileMeta) Hash() plumbing.Hash     { return f.hash }
func (f patchFileMeta) Mode() filemode.FileMode { return f.mode }
func (f patchFileMeta) Path() string            { return f.path }

type patchChunk struct {
	content string
	op      fdiff.Operation
}

func (c patchChunk) Content() string       { return c.content }
func (c patchChunk) Type() fdiff.Operation { return c.op }

type singleFileDiff struct {
	from   fdiff.File
	to     fdiff.File
	chunks []fdiff.Chunk
}

func (d singleFileDiff) IsBinary() bool                  { return false }
func (d singleFileDiff) Files() (fdiff.File, fdiff.File) { return d.from, d.to }
func (d singleFileDiff) Chunks() []fdiff.Chunk           { return d.chunks }

type singleFilePatch struct {
	filePatch fdiff.FilePatch
}

func (p singleFilePatch) FilePatches() []fdiff.FilePatch { return []fdiff.FilePatch{p.filePatch} }
func (p singleFilePatch) Message() string                { return "" }
