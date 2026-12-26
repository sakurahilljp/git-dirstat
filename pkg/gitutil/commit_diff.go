package gitutil

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/aggregator"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultMaxCommitDrillFiles is the default maximum number of changed files processed
	// when drilling into a single commit.
	DefaultMaxCommitDrillFiles = 500
	fullExpandTreeDepth        = 1 << 30
)

// CommitDiffOptions configures single-commit drill-down loading.
type CommitDiffOptions struct {
	MaxFiles int
	DiffOpts FileDiffOptions
}

// CommitDiffProvider loads repository-wide changed file trees and single-file unified diffs
// for individual commits on demand using go-git.
// The underlying git.Repository handle is opened lazily on the first Load call.
// It is safe for concurrent use from Bubble Tea command goroutines.
type CommitDiffProvider struct {
	mu       sync.Mutex
	repo     *git.Repository
	repoRoot string
	closed   bool
	opts     CommitDiffOptions
}

// NewCommitDiffProvider creates a CommitDiffProvider bound to repoRoot.
func NewCommitDiffProvider(repoRoot string, opts CommitDiffOptions) (*CommitDiffProvider, error) {
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return nil, model.NewRuntimeError("repository root is required for commit diff")
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultMaxCommitDrillFiles
	}
	if opts.DiffOpts.ContextLines <= 0 {
		opts.DiffOpts.ContextLines = DefaultDiffContextLines
	}
	if opts.DiffOpts.MaxFileBytes <= 0 {
		opts.DiffOpts.MaxFileBytes = DefaultMaxDiffFileBytes
	}
	if opts.DiffOpts.MaxDiffLines <= 0 {
		opts.DiffOpts.MaxDiffLines = DefaultMaxDiffLines
	}

	return &CommitDiffProvider{
		repoRoot: repoRoot,
		opts:     opts,
	}, nil
}

func (p *CommitDiffProvider) ensureRepoLocked() error {
	if p.closed {
		return model.NewRuntimeError("commit diff provider is closed")
	}
	if p.repo != nil {
		return nil
	}
	repoCtx, err := OpenRepository(p.repoRoot)
	if err != nil {
		return err
	}
	p.repo = repoCtx.Repo
	return nil
}

// Close releases underlying repository resources if the storer implements io.Closer
// and rejects subsequent Load calls.
func (p *CommitDiffProvider) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.repo == nil {
		return nil
	}
	var err error
	if p.repo.Storer != nil {
		if closer, ok := p.repo.Storer.(io.Closer); ok {
			err = closer.Close()
		}
	}
	p.repo = nil
	return err
}

func (p *CommitDiffProvider) resolveCommitAndTreesLocked(hash string) (commit *object.Commit, parentTree, commitTree *object.Tree, isMerge bool, parentCount int, err error) {
	trimmed := strings.TrimSpace(hash)
	if trimmed == "" || !plumbing.IsHash(trimmed) {
		return nil, nil, nil, false, 0, model.NewRuntimeError("invalid commit hash %q", hash)
	}
	if err := p.ensureRepoLocked(); err != nil {
		return nil, nil, nil, false, 0, err
	}

	commit, err = p.repo.CommitObject(plumbing.NewHash(trimmed))
	if err != nil {
		return nil, nil, nil, false, 0, model.NewRuntimeError("failed to load commit %s: %w", shortCommitHash(trimmed), err)
	}

	commitTree, err = commit.Tree()
	if err != nil {
		return nil, nil, nil, false, 0, model.NewRuntimeError("failed to load tree for commit %s: %w", shortCommitHash(trimmed), err)
	}

	parentCount = commit.NumParents()
	isMerge = parentCount >= 2
	if parentCount == 0 {
		parentTree = &object.Tree{}
	} else {
		parent, pErr := commit.Parent(0)
		if pErr != nil {
			return nil, nil, nil, false, 0, model.NewRuntimeError("failed to load parent for commit %s: %w", shortCommitHash(trimmed), pErr)
		}
		parentTree, err = parent.Tree()
		if err != nil {
			return nil, nil, nil, false, 0, model.NewRuntimeError("failed to load parent tree for commit %s: %w", shortCommitHash(trimmed), err)
		}
	}

	return commit, parentTree, commitTree, isMerge, parentCount, nil
}

// LoadCommitFiles loads repository-wide changed files and builds a fully-expanded TreeReport
// for the given commit (diffed against its 1st parent, or an empty tree for root commits).
func (p *CommitDiffProvider) LoadCommitFiles(hash string) (model.CommitFilesReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	commit, parentTree, commitTree, isMerge, parentCount, err := p.resolveCommitAndTreesLocked(hash)
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	changes, err := object.DiffTree(parentTree, commitTree)
	if err != nil {
		return model.CommitFilesReport{}, model.NewRuntimeError("failed to diff tree for commit %s: %w", shortCommitHash(commit.Hash.String()), err)
	}

	treeAgg, err := aggregator.NewTreeAggregator(aggregator.AggregatorOptions{
		RepoRoot:   p.repoRoot,
		Cwd:        p.repoRoot,
		TargetPath: ".",
		Depth:      fullExpandTreeDepth,
		Sort:       model.SortAdded,
	})
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	totalMatched := len(changes)
	truncated := false
	processChanges := changes
	if p.opts.MaxFiles > 0 && len(changes) > p.opts.MaxFiles {
		processChanges = changes[:p.opts.MaxFiles]
		truncated = true
	}

	for _, change := range processChanges {
		diffs, dErr := commitChangeToFileDiffs(change, parentTree, commitTree)
		if dErr != nil {
			return model.CommitFilesReport{}, dErr
		}
		for _, d := range diffs {
			if err := treeAgg.Consume(d); err != nil {
				return model.CommitFilesReport{}, err
			}
		}
	}

	treeReport, err := treeAgg.Result()
	if err != nil {
		return model.CommitFilesReport{}, err
	}

	fullHash := commit.Hash.String()
	info := model.CommitInfo{
		Hash:        fullHash,
		ShortHash:   shortCommitHash(fullHash),
		AuthorName:  commit.Author.Name,
		AuthorEmail: commit.Author.Email,
		Date:        commit.Author.When,
		Message:     commit.Message,
	}

	msg := ""
	if truncated {
		msg = fmt.Sprintf("Showing first %d of %d changed entries", len(processChanges), totalMatched)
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
	p.mu.Lock()
	defer p.mu.Unlock()

	_, parentTree, commitTree, _, _, err := p.resolveCommitAndTreesLocked(hash)
	if err != nil {
		return model.FilePatch{}, err
	}

	normPath := normalizeDiffPath(filePath)
	if normPath == "" {
		return model.FilePatch{
			Path:    filePath,
			Message: "No diff available for this path",
		}, nil
	}

	opts := p.opts.DiffOpts
	opts.IgnoreWhitespace = ignoreWhitespace
	return diffTreesForFile(parentTree, commitTree, normPath, opts)
}

func commitChangeToFileDiffs(change *object.Change, parentTree, commitTree *object.Tree) ([]model.FileDiff, error) {
	fromPath := filepath.ToSlash(change.From.Name)
	toPath := filepath.ToSlash(change.To.Name)
	patchName := toPath
	if patchName == "" {
		patchName = fromPath
	}

	patch, err := change.Patch()
	if err != nil {
		// Defensive fallback for synthetic empty trees (root commits) where go-git Patch() may fail.
		if fromPath == "" && toPath != "" {
			if toFile, exists, lErr := lookupTreeFile(commitTree, toPath); lErr == nil && exists {
				isBin, _ := toFile.IsBinary()
				added := 0
				if !isBin {
					if n, cErr := countFileLinesFromObject(toFile); cErr == nil {
						added = n
					}
				}
				return []model.FileDiff{{
					Path:     toPath,
					Added:    added,
					IsBinary: isBin,
					Status:   model.FileStatusAdded,
				}}, nil
			}
		}
		if fromPath != "" && toPath == "" {
			if fromFile, exists, lErr := lookupTreeFile(parentTree, fromPath); lErr == nil && exists {
				isBin, _ := fromFile.IsBinary()
				deleted := 0
				if !isBin {
					if n, cErr := countFileLinesFromObject(fromFile); cErr == nil {
						deleted = n
					}
				}
				return []model.FileDiff{{
					Path:     fromPath,
					Deleted:  deleted,
					IsBinary: isBin,
					Status:   model.FileStatusDeleted,
				}}, nil
			}
		}
		return nil, model.NewRuntimeError("failed to create patch for %s: %w", patchName, err)
	}

	return filePatchesToDiffs(patch), nil
}
