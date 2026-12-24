package gitutil

import (
	"errors"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultMaxLogEntries is the default maximum number of commits loaded per path.
	DefaultMaxLogEntries = 100
)

// FileLogOptions configures on-demand commit log loading for a path.
type FileLogOptions struct {
	MaxEntries int
}

// FileLogProvider loads commit history for repository paths (root, directories, or files)
// on demand using go-git.
// In working-tree mode it returns history reachable from HEAD.
// In commit-diff mode it restricts history to commits reachable from ToCommit and not reachable
// from FromCommit (matching `git log FromCommit..ToCommit`).
// It opens an independent git.Repository handle so log traversal can run concurrently with
// FileDiffProvider and FileBlameProvider without sharing mutable go-git ObjectStorage state.
// It is safe for concurrent use from Bubble Tea command goroutines.
type FileLogProvider struct {
	mu             sync.Mutex
	repo           *git.Repository
	isWorkingTree  bool
	fromHash       plumbing.Hash
	targetHash     plumbing.Hash
	excludedLoaded bool
	excludedHashes map[plumbing.Hash]struct{}
	opts           FileLogOptions
}

// NewFileLogProvider creates a FileLogProvider bound to the resolved comparison target:
// HEAD in working-tree mode, or FromCommit..ToCommit in commit-diff mode.
func NewFileLogProvider(resolved *ResolvedCommits, repoRoot string, opts FileLogOptions) (*FileLogProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if strings.TrimSpace(repoRoot) == "" {
		return nil, model.NewRuntimeError("repository root is required for log")
	}

	if opts.MaxEntries <= 0 {
		opts.MaxEntries = DefaultMaxLogEntries
	}

	var fromHash, targetHash plumbing.Hash
	if resolved.IsWorkingTree {
		if resolved.HeadCommit == nil {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree log")
		}
		targetHash = resolved.HeadCommit.Hash
	} else {
		if resolved.FromCommit == nil {
			return nil, model.NewRuntimeError("base commit is required for commit log")
		}
		if resolved.ToCommit == nil {
			return nil, model.NewRuntimeError("target commit is required for commit log")
		}
		fromHash = resolved.FromCommit.Hash
		targetHash = resolved.ToCommit.Hash
	}

	repoCtx, err := OpenRepository(repoRoot)
	if err != nil {
		return nil, err
	}

	p := &FileLogProvider{
		repo:          repoCtx.Repo,
		isWorkingTree: resolved.IsWorkingTree,
		fromHash:      fromHash,
		targetHash:    targetHash,
		opts:          opts,
	}
	return p, nil
}

// RangeLabel returns the shortened "<from>..<to>" range label in commit-diff mode,
// or an empty string in working-tree mode.
func (p *FileLogProvider) RangeLabel() string {
	if p.isWorkingTree || p.fromHash.IsZero() || p.targetHash.IsZero() {
		return ""
	}
	return shortCommitHash(p.fromHash.String()) + ".." + shortCommitHash(p.targetHash.String())
}

// Close releases underlying repository resources if the storer implements io.Closer.
func (p *FileLogProvider) Close() error {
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

// Load returns commit history for targetPath ordered by committer time (newest first).
// When isDir is true and targetPath resolves to the repository root, all matching commits are returned.
// When includeStats is true, commit-level change statistics (files changed, +/- lines) are computed.
// In commit-diff mode, results are limited to FromCommit..ToCommit (excluding FromCommit and its ancestors).
func (p *FileLogProvider) Load(targetPath string, isDir bool, includeStats bool) (model.PathLog, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	normPath, err := normalizeLogPath(targetPath)
	if err != nil {
		return model.PathLog{}, err
	}

	if !p.isWorkingTree && !p.fromHash.IsZero() {
		return p.loadRangeLocked(normPath, isDir, includeStats)
	}
	return p.loadFromHeadLocked(normPath, isDir, includeStats)
}

func (p *FileLogProvider) loadFromHeadLocked(normPath string, isDir bool, includeStats bool) (model.PathLog, error) {
	logOpts := &git.LogOptions{
		From:       p.targetHash,
		Order:      git.LogOrderCommitterTime,
		PathFilter: buildLogPathMatcher(normPath, isDir),
	}

	iter, err := p.repo.Log(logOpts)
	if err != nil {
		return model.PathLog{}, model.NewRuntimeError("failed to read git log for %q: %w", displayLogPath(normPath), err)
	}
	defer iter.Close()

	entries := make([]model.LogEntry, 0, min(p.opts.MaxEntries, 32))
	truncated := false

	for {
		c, err := iter.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return model.PathLog{}, model.NewRuntimeError("failed to iterate git log for %q: %w", displayLogPath(normPath), err)
		}

		if len(entries) >= p.opts.MaxEntries {
			truncated = true
			break
		}

		entries = append(entries, buildLogEntry(c, includeStats))
	}

	result := model.PathLog{
		Path:      normPath,
		IsDir:     isDir,
		Entries:   entries,
		Truncated: truncated,
		HasStats:  includeStats,
	}
	if len(entries) == 0 {
		result.Message = "No commits found for this path"
	}
	return result, nil
}

func (p *FileLogProvider) ensureExcludedLocked() (map[plumbing.Hash]struct{}, error) {
	if p.excludedLoaded {
		return p.excludedHashes, nil
	}

	iter, err := p.repo.Log(&git.LogOptions{From: p.fromHash})
	if err != nil {
		return nil, model.NewRuntimeError("failed to walk base commit %s for log range: %w", shortCommitHash(p.fromHash.String()), err)
	}
	defer iter.Close()

	excluded := make(map[plumbing.Hash]struct{})
	for {
		c, err := iter.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, model.NewRuntimeError("failed to iterate base commit %s for log range: %w", shortCommitHash(p.fromHash.String()), err)
		}
		excluded[c.Hash] = struct{}{}
	}

	p.excludedHashes = excluded
	p.excludedLoaded = true
	return excluded, nil
}

func (p *FileLogProvider) loadRangeLocked(normPath string, isDir bool, includeStats bool) (model.PathLog, error) {
	emptyResult := model.PathLog{
		Path:     normPath,
		IsDir:    isDir,
		Entries:  []model.LogEntry{},
		HasStats: includeStats,
		Message:  "No commits in this range for this path",
	}

	if p.fromHash == p.targetHash {
		return emptyResult, nil
	}

	excluded, err := p.ensureExcludedLocked()
	if err != nil {
		return model.PathLog{}, err
	}
	if _, isExcluded := excluded[p.targetHash]; isExcluded {
		return emptyResult, nil
	}

	// Collect all commits reachable from targetHash and not reachable from fromHash.
	// Stopping at excluded ancestors avoids scanning base history altogether.
	queue := []plumbing.Hash{p.targetHash}
	visited := map[plumbing.Hash]struct{}{p.targetHash: {}}
	var candidates []*object.Commit

	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]

		c, err := p.repo.CommitObject(h)
		if err != nil {
			return model.PathLog{}, model.NewRuntimeError("failed to load commit %s for log range: %w", shortCommitHash(h.String()), err)
		}
		candidates = append(candidates, c)

		for _, parentHash := range c.ParentHashes {
			if _, isExcluded := excluded[parentHash]; isExcluded {
				continue
			}
			if _, seen := visited[parentHash]; seen {
				continue
			}
			visited[parentHash] = struct{}{}
			queue = append(queue, parentHash)
		}
	}

	// Order by committer timestamp descending, tie-breaking deterministically by hash.
	sort.Slice(candidates, func(i, j int) bool {
		ti := candidates[i].Committer.When
		tj := candidates[j].Committer.When
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return candidates[i].Hash.String() > candidates[j].Hash.String()
	})

	matchFn := buildLogPathMatcher(normPath, isDir)
	entries := make([]model.LogEntry, 0, min(len(candidates), min(p.opts.MaxEntries, 32)))
	truncated := false

	for _, c := range candidates {
		if matchFn != nil {
			touches, err := commitTouchesPath(c, matchFn)
			if err != nil {
				return model.PathLog{}, model.NewRuntimeError("failed to inspect commit %s for %q: %w", shortCommitHash(c.Hash.String()), displayLogPath(normPath), err)
			}
			if !touches {
				continue
			}
		}

		if len(entries) >= p.opts.MaxEntries {
			truncated = true
			break
		}

		entries = append(entries, buildLogEntry(c, includeStats))
	}

	if len(entries) == 0 {
		return emptyResult, nil
	}
	return model.PathLog{
		Path:      normPath,
		IsDir:     isDir,
		Entries:   entries,
		Truncated: truncated,
		HasStats:  includeStats,
	}, nil
}

func buildLogPathMatcher(normPath string, isDir bool) func(string) bool {
	if normPath == "" {
		return nil
	}
	if isDir {
		dirPrefix := normPath + "/"
		return func(p string) bool {
			clean := filepath.ToSlash(p)
			return clean == normPath || strings.HasPrefix(clean, dirPrefix)
		}
	}
	return func(p string) bool {
		return filepath.ToSlash(p) == normPath
	}
}

func commitTouchesPath(c *object.Commit, matchFn func(string) bool) (bool, error) {
	curTree, err := c.Tree()
	if err != nil {
		return false, err
	}

	if c.NumParents() == 0 {
		fIter := curTree.Files()
		defer fIter.Close()
		for {
			f, err := fIter.Next()
			if err != nil {
				if errors.Is(err, io.EOF) {
					return false, nil
				}
				return false, err
			}
			if matchFn(filepath.ToSlash(f.Name)) {
				return true, nil
			}
		}
	}

	pIter := c.Parents()
	defer pIter.Close()
	parent, err := pIter.Next()
	if err != nil {
		return false, err
	}
	parentTree, err := parent.Tree()
	if err != nil {
		return false, err
	}

	changes, err := object.DiffTree(parentTree, curTree)
	if err != nil {
		return false, err
	}
	for _, ch := range changes {
		if (ch.From.Name != "" && matchFn(filepath.ToSlash(ch.From.Name))) ||
			(ch.To.Name != "" && matchFn(filepath.ToSlash(ch.To.Name))) {
			return true, nil
		}
	}
	return false, nil
}

func buildLogEntry(c *object.Commit, includeStats bool) model.LogEntry {
	fullHash := c.Hash.String()
	entry := model.LogEntry{
		Hash:        fullHash,
		ShortHash:   shortCommitHash(fullHash),
		AuthorName:  c.Author.Name,
		AuthorEmail: c.Author.Email,
		Date:        c.Author.When,
		Subject:     extractCommitSubject(c.Message),
		Message:     c.Message,
	}

	if includeStats {
		// Stats errors on an individual commit (e.g. shallow/corrupt object) are intentionally
		// non-fatal so the remaining log entries still render with StatsLoaded == false.
		if stats, err := c.Stats(); err == nil {
			entry.FilesChanged = len(stats)
			for _, fs := range stats {
				entry.Added += fs.Addition
				entry.Deleted += fs.Deletion
			}
			entry.StatsLoaded = true
		}
	}
	return entry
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
