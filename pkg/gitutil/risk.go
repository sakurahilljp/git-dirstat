package gitutil

import (
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultRiskWorkingTreeDays is the default lookback window (days) for working-tree hotspot analysis.
	DefaultRiskWorkingTreeDays = 90
	// DefaultRiskWorkingTreeMaxCommits is the default non-merge commit cap for working-tree hotspot analysis.
	DefaultRiskWorkingTreeMaxCommits = 200
	maxRiskAuthorNames               = 5
	maxAuthorTopDirs                 = 2
)

// RiskOptions configures history traversal for churn/author risk scoring.
type RiskOptions struct {
	WorkingTreeDays       int
	WorkingTreeMaxCommits int
	Now                   func() time.Time
}

// RiskProvider analyzes commit history for a set of changed files using go-git
// without generating line-level patches (object.DiffTree only).
// It opens an independent git.Repository handle so it can run concurrently with
// FileDiffProvider, FileBlameProvider, and FileLogProvider safely.
type RiskProvider struct {
	mu            sync.Mutex
	repo          *git.Repository
	repoRoot      string
	closed        bool
	isWorkingTree bool
	fromHash      plumbing.Hash
	targetHash    plumbing.Hash
	opts          RiskOptions
}

// NewRiskProvider creates a RiskProvider bound to the resolved comparison target:
// recent HEAD history in working-tree mode, or FromCommit..ToCommit in commit-diff mode.
// The underlying git.Repository handle is opened lazily on the first non-empty Load call.
func NewRiskProvider(resolved *ResolvedCommits, repoRoot string, opts RiskOptions) (*RiskProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	repoRoot = strings.TrimSpace(repoRoot)
	if repoRoot == "" {
		return nil, model.NewRuntimeError("repository root is required for risk analysis")
	}

	if opts.WorkingTreeDays <= 0 {
		opts.WorkingTreeDays = DefaultRiskWorkingTreeDays
	}
	if opts.WorkingTreeMaxCommits <= 0 {
		opts.WorkingTreeMaxCommits = DefaultRiskWorkingTreeMaxCommits
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	var fromHash, targetHash plumbing.Hash
	if resolved.IsWorkingTree {
		if resolved.HeadCommit == nil {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree risk analysis")
		}
		targetHash = resolved.HeadCommit.Hash
	} else {
		if resolved.FromCommit == nil {
			return nil, model.NewRuntimeError("base commit is required for commit range risk analysis")
		}
		if resolved.ToCommit == nil {
			return nil, model.NewRuntimeError("target commit is required for commit range risk analysis")
		}
		fromHash = resolved.FromCommit.Hash
		targetHash = resolved.ToCommit.Hash
	}

	return &RiskProvider{
		repoRoot:      repoRoot,
		isWorkingTree: resolved.IsWorkingTree,
		fromHash:      fromHash,
		targetHash:    targetHash,
		opts:          opts,
	}, nil
}

func (p *RiskProvider) ensureRepoLocked() error {
	if p.closed {
		return model.NewRuntimeError("risk provider is closed")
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
// and prevents subsequent Load calls.
func (p *RiskProvider) Close() error {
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

type riskAccumulator struct {
	commits       map[plumbing.Hash]struct{}
	authors       map[string]string // normalized author key -> display name
	authorCounts  map[string]int    // normalized author key -> unique commit count
	fixCommits    map[plumbing.Hash]struct{}
	revertCommits map[plumbing.Hash]struct{}
	maxScore      int
	maxLevel      model.RiskLevel
	highFiles     int
	medFiles      int
}

func newRiskAccumulator() *riskAccumulator {
	return &riskAccumulator{
		commits:       make(map[plumbing.Hash]struct{}),
		authors:       make(map[string]string),
		authorCounts:  make(map[string]int),
		fixCommits:    make(map[plumbing.Hash]struct{}),
		revertCommits: make(map[plumbing.Hash]struct{}),
	}
}

func (a *riskAccumulator) addCommit(hash plumbing.Hash, authorKey, authorDisplay string, isFix, isRevert bool) {
	if _, exists := a.commits[hash]; exists {
		return
	}
	a.commits[hash] = struct{}{}
	if existing, ok := a.authors[authorKey]; !ok || (strings.EqualFold(existing, authorKey) && !strings.EqualFold(authorDisplay, authorKey)) {
		a.authors[authorKey] = authorDisplay
	}
	a.authorCounts[authorKey]++
	if isRevert {
		a.revertCommits[hash] = struct{}{}
	} else if isFix {
		a.fixCommits[hash] = struct{}{}
	}
}

func (a *riskAccumulator) topAuthorNames(limit int) []string {
	if len(a.authors) == 0 || limit <= 0 {
		return nil
	}
	type authorStat struct {
		key   string
		name  string
		count int
	}
	stats := make([]authorStat, 0, len(a.authors))
	for k, name := range a.authors {
		stats = append(stats, authorStat{
			key:   k,
			name:  name,
			count: a.authorCounts[k],
		})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].count != stats[j].count {
			return stats[i].count > stats[j].count
		}
		if stats[i].name != stats[j].name {
			return stats[i].name < stats[j].name
		}
		return stats[i].key < stats[j].key
	})
	if len(stats) > limit {
		stats = stats[:limit]
	}
	out := make([]string, len(stats))
	for i, s := range stats {
		out[i] = s.name
	}
	return out
}

type authorSummaryAccumulator struct {
	key           string
	name          string
	email         string
	commits       map[plumbing.Hash]struct{}
	fixCommits    map[plumbing.Hash]struct{}
	revertCommits map[plumbing.Hash]struct{}
	files         map[string]struct{}
	dirFiles      map[string]map[string]struct{}
}

func newAuthorSummaryAccumulator(key, name, email string) *authorSummaryAccumulator {
	return &authorSummaryAccumulator{
		key:           key,
		name:          name,
		email:         email,
		commits:       make(map[plumbing.Hash]struct{}),
		fixCommits:    make(map[plumbing.Hash]struct{}),
		revertCommits: make(map[plumbing.Hash]struct{}),
		files:         make(map[string]struct{}),
		dirFiles:      make(map[string]map[string]struct{}),
	}
}

func (a *authorSummaryAccumulator) add(hash plumbing.Hash, displayName, email string, isFix, isRevert bool, filePath string) {
	if displayName != "" && strings.EqualFold(a.name, a.key) && !strings.EqualFold(displayName, a.key) {
		a.name = displayName
	}
	if a.email == "" && strings.TrimSpace(email) != "" {
		a.email = strings.TrimSpace(email)
	}
	if _, exists := a.commits[hash]; !exists {
		a.commits[hash] = struct{}{}
		if isRevert {
			a.revertCommits[hash] = struct{}{}
		} else if isFix {
			a.fixCommits[hash] = struct{}{}
		}
	}
	a.files[filePath] = struct{}{}
	dir := path.Dir(filePath)
	bucket := "(root)"
	if dir != "." && dir != "/" && dir != "" {
		bucket = dir + "/"
	}
	fs, ok := a.dirFiles[bucket]
	if !ok {
		fs = make(map[string]struct{})
		a.dirFiles[bucket] = fs
	}
	fs[filePath] = struct{}{}
}

func (a *authorSummaryAccumulator) topDirs(limit int) []string {
	if len(a.dirFiles) == 0 || limit <= 0 {
		return nil
	}
	type dirCount struct {
		dir   string
		count int
	}
	stats := make([]dirCount, 0, len(a.dirFiles))
	for d, fs := range a.dirFiles {
		stats = append(stats, dirCount{dir: d, count: len(fs)})
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].count != stats[j].count {
			return stats[i].count > stats[j].count
		}
		return stats[i].dir < stats[j].dir
	})
	if len(stats) > limit {
		stats = stats[:limit]
	}
	out := make([]string, len(stats))
	for i, s := range stats {
		out[i] = s.dir
	}
	return out
}

// Load analyzes commit history for the given map of repository-relative file path -> changed lines.
// Files with no matching commits still receive a NodeRisk entry evaluated from changedLines alone.
func (p *RiskProvider) Load(fileChanges map[string]int) (model.RiskReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return model.RiskReport{}, model.NewRuntimeError("risk provider is closed")
	}

	targetFiles := normalizeRiskFileChanges(fileChanges)
	report := model.RiskReport{
		Files: make(map[string]model.NodeRisk, len(targetFiles)),
		Dirs:  make(map[string]model.NodeRisk),
	}
	if len(targetFiles) == 0 {
		return report, nil
	}

	if err := p.ensureRepoLocked(); err != nil {
		return model.RiskReport{}, err
	}

	var (
		commits   []*object.Commit
		truncated bool
		err       error
	)
	if p.isWorkingTree {
		commits, truncated, err = p.collectWorkingTreeCommitsLocked()
		if err != nil {
			return model.RiskReport{}, err
		}
		report.Truncated = truncated
		if truncated {
			report.WindowLabel = fmt.Sprintf("last %dd, %d commits cap", p.opts.WorkingTreeDays, p.opts.WorkingTreeMaxCommits)
		} else {
			report.WindowLabel = fmt.Sprintf("last %dd", p.opts.WorkingTreeDays)
		}
	} else {
		commits, err = p.collectRangeCommitsLocked()
		if err != nil {
			return model.RiskReport{}, err
		}
	}

	report.AnalyzedCommits = len(commits)

	fileAcc := make(map[string]*riskAccumulator, len(targetFiles))
	for fp := range targetFiles {
		fileAcc[fp] = newRiskAccumulator()
	}

	dirAcc := make(map[string]*riskAccumulator)
	getDirAcc := func(dirKey string) *riskAccumulator {
		acc, ok := dirAcc[dirKey]
		if !ok {
			acc = newRiskAccumulator()
			dirAcc[dirKey] = acc
		}
		return acc
	}
	authorAcc := make(map[string]*authorSummaryAccumulator)

	// Single pass over commits: inspect each commit tree diff once and update
	// file-level, ancestor-directory, and author-summary accumulators with exact unique counts.
	for _, c := range commits {
		touched, err := touchedTargetFiles(c, targetFiles)
		if err != nil {
			return model.RiskReport{}, model.NewRuntimeError("failed to inspect commit %s for risk analysis: %w", shortCommitHash(c.Hash.String()), err)
		}
		if len(touched) == 0 {
			continue
		}

		authorKey, authorDisplay := normalizeRiskAuthor(c.Author)
		isFix, isRevert := model.ClassifyCommitSubject(extractCommitSubject(c.Message))
		aa, ok := authorAcc[authorKey]
		if !ok {
			aa = newAuthorSummaryAccumulator(authorKey, authorDisplay, strings.TrimSpace(c.Author.Email))
			authorAcc[authorKey] = aa
		}

		seenDirs := make(map[string]struct{})
		for _, fp := range touched {
			fileAcc[fp].addCommit(c.Hash, authorKey, authorDisplay, isFix, isRevert)
			aa.add(c.Hash, authorDisplay, c.Author.Email, isFix, isRevert, fp)

			walkAncestorDirs(fp, func(dirKey string) {
				if _, already := seenDirs[dirKey]; !already {
					seenDirs[dirKey] = struct{}{}
					getDirAcc(dirKey).addCommit(c.Hash, authorKey, authorDisplay, isFix, isRevert)
				}
			})
		}
	}

	// Finalize file risk entries and roll up max score/level and risk-file counts to directories.
	for fp, changedLines := range targetFiles {
		fa := fileAcc[fp]
		score, level := model.ComputeFileRiskScore(
			len(fa.commits),
			len(fa.authors),
			len(fa.fixCommits),
			len(fa.revertCommits),
			changedLines,
		)
		report.Files[fp] = model.NodeRisk{
			Commits:       len(fa.commits),
			Authors:       len(fa.authors),
			AuthorNames:   fa.topAuthorNames(maxRiskAuthorNames),
			FixCommits:    len(fa.fixCommits),
			RevertCommits: len(fa.revertCommits),
			Score:         score,
			Level:         level,
		}

		walkAncestorDirs(fp, func(dirKey string) {
			da := getDirAcc(dirKey)
			if score > da.maxScore {
				da.maxScore = score
			}
			if level > da.maxLevel {
				da.maxLevel = level
			}
			switch level {
			case model.RiskHigh:
				da.highFiles++
			case model.RiskMedium:
				da.medFiles++
			}
		})
	}

	for dirKey, da := range dirAcc {
		report.Dirs[dirKey] = model.NodeRisk{
			Commits:       len(da.commits),
			Authors:       len(da.authors),
			AuthorNames:   da.topAuthorNames(maxRiskAuthorNames),
			FixCommits:    len(da.fixCommits),
			RevertCommits: len(da.revertCommits),
			Score:         da.maxScore,
			Level:         da.maxLevel,
			HighFiles:     da.highFiles,
			MedFiles:      da.medFiles,
		}
	}

	if len(authorAcc) > 0 {
		authors := make([]model.AuthorSummary, 0, len(authorAcc))
		for _, aa := range authorAcc {
			authors = append(authors, model.AuthorSummary{
				Key:           aa.key,
				Name:          aa.name,
				Email:         aa.email,
				Commits:       len(aa.commits),
				Files:         len(aa.files),
				FixCommits:    len(aa.fixCommits),
				RevertCommits: len(aa.revertCommits),
				TopDirs:       aa.topDirs(maxAuthorTopDirs),
				TouchedFiles:  aa.files,
			})
		}
		sort.Slice(authors, func(i, j int) bool {
			if authors[i].Commits != authors[j].Commits {
				return authors[i].Commits > authors[j].Commits
			}
			if authors[i].Files != authors[j].Files {
				return authors[i].Files > authors[j].Files
			}
			if authors[i].Name != authors[j].Name {
				return authors[i].Name < authors[j].Name
			}
			return authors[i].Key < authors[j].Key
		})
		report.Authors = authors
	}

	return report, nil
}

func (p *RiskProvider) collectWorkingTreeCommitsLocked() ([]*object.Commit, bool, error) {
	since := p.opts.Now().AddDate(0, 0, -p.opts.WorkingTreeDays)
	iter, err := p.repo.Log(&git.LogOptions{
		From:  p.targetHash,
		Order: git.LogOrderCommitterTime,
	})
	if err != nil {
		return nil, false, model.NewRuntimeError("failed to walk HEAD history for risk analysis: %w", err)
	}
	defer iter.Close()

	commits := make([]*object.Commit, 0, min(p.opts.WorkingTreeMaxCommits, 64))
	truncated := false

	for {
		c, err := iter.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, false, model.NewRuntimeError("failed to iterate commit history for risk analysis: %w", err)
		}

		// LogOrderCommitterTime walks newest-first by committer timestamp.
		if c.Committer.When.Before(since) {
			break
		}

		// Skip merge commits to avoid double-counting merged branch changes.
		if c.NumParents() > 1 {
			continue
		}

		if len(commits) >= p.opts.WorkingTreeMaxCommits {
			truncated = true
			break
		}
		commits = append(commits, c)
	}

	return commits, truncated, nil
}

func (p *RiskProvider) collectRangeCommitsLocked() ([]*object.Commit, error) {
	if p.fromHash == p.targetHash {
		return nil, nil
	}

	iter, err := p.repo.Log(&git.LogOptions{From: p.fromHash})
	if err != nil {
		return nil, model.NewRuntimeError("failed to walk base commit %s for risk range: %w", shortCommitHash(p.fromHash.String()), err)
	}
	defer iter.Close()

	excluded := make(map[plumbing.Hash]struct{})
	for {
		c, err := iter.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, model.NewRuntimeError("failed to iterate base commit %s for risk range: %w", shortCommitHash(p.fromHash.String()), err)
		}
		excluded[c.Hash] = struct{}{}
	}

	if _, isExcluded := excluded[p.targetHash]; isExcluded {
		return nil, nil
	}

	queue := []plumbing.Hash{p.targetHash}
	visited := map[plumbing.Hash]struct{}{p.targetHash: {}}
	var commits []*object.Commit

	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]

		c, err := p.repo.CommitObject(h)
		if err != nil {
			return nil, model.NewRuntimeError("failed to load commit %s for risk range: %w", shortCommitHash(h.String()), err)
		}

		if c.NumParents() <= 1 {
			commits = append(commits, c)
		}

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

	return commits, nil
}

func walkAncestorDirs(filePath string, fn func(dirKey string)) {
	dir := path.Dir(filePath)
	for {
		dirKey := model.NormalizeRiskDirPath(dir)
		fn(dirKey)
		if dirKey == "" {
			break
		}
		next := path.Dir(dirKey)
		if next == dirKey {
			break
		}
		dir = next
	}
}

func normalizeRiskFileChanges(fileChanges map[string]int) map[string]int {
	if len(fileChanges) == 0 {
		return nil
	}
	out := make(map[string]int, len(fileChanges))
	for rawPath, lines := range fileChanges {
		clean := model.NormalizeRiskFilePath(rawPath)
		if clean == "" {
			continue
		}
		if lines > out[clean] {
			out[clean] = lines
		}
	}
	return out
}

func normalizeRiskAuthor(sig object.Signature) (key, display string) {
	email := strings.TrimSpace(sig.Email)
	name := strings.TrimSpace(sig.Name)
	key = strings.ToLower(email)
	if key == "" {
		key = strings.ToLower(name)
	}
	if key == "" {
		key = "unknown"
	}
	display = name
	if display == "" {
		display = email
	}
	if display == "" {
		display = "unknown"
	}
	return key, display
}

func touchedTargetFiles(c *object.Commit, targetFiles map[string]int) ([]string, error) {
	curTree, err := c.Tree()
	if err != nil {
		return nil, err
	}

	var matched []string
	seen := make(map[string]struct{})
	record := func(raw string) {
		p := model.NormalizeRiskFilePath(raw)
		if p == "" {
			return
		}
		if _, ok := targetFiles[p]; !ok {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		seen[p] = struct{}{}
		matched = append(matched, p)
	}

	if c.NumParents() == 0 {
		fIter := curTree.Files()
		defer fIter.Close()
		for {
			f, err := fIter.Next()
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return nil, err
			}
			record(f.Name)
		}
		return matched, nil
	}

	parent, err := c.Parent(0)
	if err != nil {
		return nil, err
	}
	parentTree, err := parent.Tree()
	if err != nil {
		return nil, err
	}

	changes, err := object.DiffTree(parentTree, curTree)
	if err != nil {
		return nil, err
	}
	for _, ch := range changes {
		record(ch.From.Name)
		record(ch.To.Name)
	}
	return matched, nil
}
