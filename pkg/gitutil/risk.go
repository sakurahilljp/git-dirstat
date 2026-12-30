package gitutil

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	// DefaultRiskWorkingTreeDays is the default lookback window (days) for working-tree hotspot analysis.
	DefaultRiskWorkingTreeDays = 90
	// DefaultRiskWorkingTreeMaxCommits is the default non-merge commit cap for working-tree hotspot analysis.
	DefaultRiskWorkingTreeMaxCommits = 200
	maxRiskAuthorNames               = 5
	maxAuthorTopDirs                 = 2
	gitRiskLogFormat                 = "--format=%x1e%H%x1f%an%x1f%ae%x1f%s%x1f"
	riskStreamBufferSize             = 64 * 1024
)

// RiskOptions configures history traversal for churn/author risk scoring.
type RiskOptions struct {
	WorkingTreeDays       int
	WorkingTreeMaxCommits int
	Now                   func() time.Time
}

// RiskProvider analyzes commit history for a set of changed files using the external git CLI
// (`git -c diff.renames=false ... log --no-merges --root -z --name-only`) in a streaming pass without
// generating line-level patches or opening a persistent repository handle.
// It performs no git I/O during construction; repository and object errors are surfaced on Load / LoadContext.
// Calls execute without a load-path mutex and can be canceled immediately via Context or Close.
type RiskProvider struct {
	providerBase
	gitDir        string
	isWorkingTree bool
	fromHash      string
	targetHash    string
	opts          RiskOptions
}

// NewRiskProvider creates a RiskProvider bound to the resolved comparison target:
// recent HEAD history in working-tree mode, or FromHash..ToHash in commit-diff mode.
// It performs only in-memory validation without spawning git subprocesses.
func NewRiskProvider(resolved *ResolvedCommits, repoCtx *RepositoryContext, opts RiskOptions) (*RiskProvider, error) {
	if resolved == nil {
		return nil, model.NewRuntimeError("resolved commits must not be nil")
	}
	if repoCtx == nil || strings.TrimSpace(repoCtx.GitDir) == "" {
		return nil, model.NewRuntimeError("repository context with git directory is required for risk analysis")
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

	var fromHash, targetHash string
	if resolved.IsWorkingTree {
		headNorm := normalizeObjectHash(resolved.HeadHash)
		if headNorm == "" {
			return nil, model.NewRuntimeError("HEAD commit is required for working tree risk analysis")
		}
		if !isValidObjectHash(headNorm) || isZeroObjectHash(headNorm) {
			return nil, model.NewRuntimeError("invalid HEAD commit hash %q for working tree risk analysis", resolved.HeadHash)
		}
		targetHash = headNorm
	} else {
		fromNorm := normalizeObjectHash(resolved.FromHash)
		toNorm := normalizeObjectHash(resolved.ToHash)
		if fromNorm == "" {
			return nil, model.NewRuntimeError("base commit is required for commit range risk analysis")
		}
		if !isValidObjectHash(fromNorm) || isZeroObjectHash(fromNorm) {
			return nil, model.NewRuntimeError("invalid base commit hash %q for commit range risk analysis", resolved.FromHash)
		}
		if toNorm == "" {
			return nil, model.NewRuntimeError("target commit is required for commit range risk analysis")
		}
		if !isValidObjectHash(toNorm) || isZeroObjectHash(toNorm) {
			return nil, model.NewRuntimeError("invalid target commit hash %q for commit range risk analysis", resolved.ToHash)
		}
		fromHash = fromNorm
		targetHash = toNorm
	}

	return &RiskProvider{
		providerBase:  newProviderBase("risk"),
		gitDir:        filepath.Clean(strings.TrimSpace(repoCtx.GitDir)),
		isWorkingTree: resolved.IsWorkingTree,
		fromHash:      fromHash,
		targetHash:    targetHash,
		opts:          opts,
	}, nil
}

type riskAccumulator struct {
	commits       map[string]struct{}
	authors       map[string]string // normalized author key -> display name
	authorCounts  map[string]int    // normalized author key -> unique commit count
	fixCommits    map[string]struct{}
	revertCommits map[string]struct{}
	maxScore      int
	maxLevel      model.RiskLevel
	highFiles     int
	medFiles      int
}

func newRiskAccumulator() *riskAccumulator {
	return &riskAccumulator{
		commits:       make(map[string]struct{}),
		authors:       make(map[string]string),
		authorCounts:  make(map[string]int),
		fixCommits:    make(map[string]struct{}),
		revertCommits: make(map[string]struct{}),
	}
}

func (a *riskAccumulator) addCommit(hash, authorKey, authorDisplay string, isFix, isRevert bool) {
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
	commits       map[string]struct{}
	fixCommits    map[string]struct{}
	revertCommits map[string]struct{}
	files         map[string]struct{}
	dirFiles      map[string]map[string]struct{}
}

func newAuthorSummaryAccumulator(key, name, email string) *authorSummaryAccumulator {
	return &authorSummaryAccumulator{
		key:           key,
		name:          name,
		email:         email,
		commits:       make(map[string]struct{}),
		fixCommits:    make(map[string]struct{}),
		revertCommits: make(map[string]struct{}),
		files:         make(map[string]struct{}),
		dirFiles:      make(map[string]map[string]struct{}),
	}
}

func (a *authorSummaryAccumulator) add(hash, displayName, email string, isFix, isRevert bool, filePath string) {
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
	return p.LoadContext(context.Background(), fileChanges)
}

// LoadContext analyzes commit history for the given map of repository-relative file path -> changed lines
// with cancellation support via ctx.
// If ctx is canceled (or Close is called), the underlying git subprocess is terminated immediately
// and the context error is returned.
func (p *RiskProvider) LoadContext(ctx context.Context, fileChanges map[string]int) (model.RiskReport, error) {
	reqCtx, cancel, err := p.requestContext(ctx)
	if err != nil {
		return model.RiskReport{}, err
	}
	defer cancel()

	targetFiles := normalizeRiskFileChanges(fileChanges)
	report := model.RiskReport{
		Files: make(map[string]model.NodeRisk, len(targetFiles)),
		Dirs:  make(map[string]model.NodeRisk),
	}
	if len(targetFiles) == 0 {
		return report, nil
	}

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

	var (
		analyzedCommits int
		truncated       bool
	)

	if p.isWorkingTree || p.fromHash != p.targetHash {
		var (
			maxCommits int
			since      time.Time
		)
		if p.isWorkingTree {
			maxCommits = p.opts.WorkingTreeMaxCommits
			since = p.opts.Now().AddDate(0, 0, -p.opts.WorkingTreeDays)
		}
		args := buildGitRiskLogArgs(p.targetHash, p.fromHash, p.isWorkingTree, since, maxCommits)
		streamErr := runGitCommandWithGitDirStream(reqCtx, p.gitDir, args, func(r io.Reader) error {
			var err error
			analyzedCommits, truncated, err = consumeGitRiskStream(r, targetFiles, maxCommits, fileAcc, getDirAcc, authorAcc)
			if err != nil {
				return err
			}
			if truncated {
				return errStreamStop
			}
			return nil
		})
		if streamErr != nil {
			if errors.Is(streamErr, context.Canceled) || errors.Is(streamErr, context.DeadlineExceeded) {
				return model.RiskReport{}, streamErr
			}
			var exitErr *model.ExitCodeError
			if errors.As(streamErr, &exitErr) {
				return model.RiskReport{}, streamErr
			}
			return model.RiskReport{}, model.NewRuntimeError("failed to analyze risk history: %w", streamErr)
		}
	}

	if p.isWorkingTree {
		report.Truncated = truncated
		if truncated {
			report.WindowLabel = fmt.Sprintf("last %dd, %d commits cap", p.opts.WorkingTreeDays, p.opts.WorkingTreeMaxCommits)
		} else {
			report.WindowLabel = fmt.Sprintf("last %dd", p.opts.WorkingTreeDays)
		}
	}
	report.AnalyzedCommits = analyzedCommits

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

func buildGitRiskLogArgs(targetHash, fromHash string, isWorkingTree bool, since time.Time, maxCommits int) []string {
	args := []string{
		"log",
		"--no-color",
		"--no-decorate",
		"--no-use-mailmap",
		"--no-merges",
		"--no-ext-diff",
		"--no-textconv",
		"--ignore-submodules=none",
		"--root",
		"-z",
		"--name-only",
		gitRiskLogFormat,
	}
	if isWorkingTree {
		cutoffSec := since.Unix()
		if since.Nanosecond() > 0 {
			cutoffSec++
		}
		if cutoffSec >= 0 {
			args = append(args, "--since=@"+strconv.FormatInt(cutoffSec, 10))
		} else {
			args = append(args, "--since="+strconv.FormatInt(cutoffSec, 10))
		}
		if maxCommits > 0 {
			args = append(args, "-n", strconv.Itoa(maxCommits+1))
		}
		args = append(args, targetHash, "--")
	} else {
		args = append(args, fromHash+".."+targetHash, "--")
	}
	return withGitDiffConfigArgs(args...)
}

// consumeGitRiskStream streams `git log --name-only -z --format=...` records one commit at a time,
// discarding non-target filenames immediately so memory stays proportional to targetFiles and authors.
func consumeGitRiskStream(
	r io.Reader,
	targetFiles map[string]int,
	maxCommits int,
	fileAcc map[string]*riskAccumulator,
	getDirAcc func(string) *riskAccumulator,
	authorAcc map[string]*authorSummaryAccumulator,
) (analyzedCommits int, truncated bool, err error) {
	br := bufio.NewReaderSize(r, riskStreamBufferSize)
	skippedRecords := 0

	for {
		rec, readErr := br.ReadBytes(0x1e)
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return 0, false, readErr
		}
		if readErr == nil && len(rec) > 0 && rec[len(rec)-1] == 0x1e {
			rec = rec[:len(rec)-1]
		}
		if len(rec) > 0 {
			parts := bytes.SplitN(rec, []byte{0x1f}, 5)
			if len(parts) < 5 {
				skippedRecords++
			} else {
				if maxCommits > 0 && analyzedCommits >= maxCommits {
					truncated = true
					return analyzedCommits, truncated, nil
				}
				analyzedCommits++

				hash := normalizeObjectHash(string(parts[0]))
				authorName := string(parts[1])
				authorEmail := string(parts[2])
				subject := string(parts[3])
				filesPart := parts[4]

				touched := extractTouchedTargetFilesZ(filesPart, targetFiles)
				if len(touched) > 0 {
					authorKey, authorDisplay := normalizeRiskAuthor(authorName, authorEmail)
					isFix, isRevert := model.ClassifyCommitSubject(extractCommitSubject(subject))
					aa, ok := authorAcc[authorKey]
					if !ok {
						aa = newAuthorSummaryAccumulator(authorKey, authorDisplay, strings.TrimSpace(authorEmail))
						authorAcc[authorKey] = aa
					}

					seenDirs := make(map[string]struct{})
					for _, fp := range touched {
						fileAcc[fp].addCommit(hash, authorKey, authorDisplay, isFix, isRevert)
						aa.add(hash, authorDisplay, authorEmail, isFix, isRevert, fp)

						walkAncestorDirs(fp, func(dirKey string) {
							if _, already := seenDirs[dirKey]; !already {
								seenDirs[dirKey] = struct{}{}
								getDirAcc(dirKey).addCommit(hash, authorKey, authorDisplay, isFix, isRevert)
							}
						})
					}
				}
			}
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
	}

	if analyzedCommits == 0 && skippedRecords > 0 {
		return 0, false, fmt.Errorf("unexpected git log output format")
	}
	return analyzedCommits, truncated, nil
}

func extractTouchedTargetFilesZ(data []byte, targetFiles map[string]int) []string {
	if len(data) > 0 && data[0] == 0 {
		data = data[1:]
	}
	if len(data) > 0 && data[0] == '\n' {
		data = data[1:]
	}
	if len(data) == 0 {
		return nil
	}

	var matched []string
	var seen map[string]struct{}
	for _, tok := range bytes.Split(data, []byte{0}) {
		if len(tok) == 0 {
			continue
		}
		p := model.NormalizeRiskFilePath(string(tok))
		if p == "" {
			continue
		}
		if _, ok := targetFiles[p]; !ok {
			continue
		}
		if seen == nil {
			seen = make(map[string]struct{}, 4)
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		matched = append(matched, p)
	}
	return matched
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
		if lines < 0 {
			lines = 0
		}
		if cur, exists := out[clean]; !exists || lines > cur {
			out[clean] = lines
		}
	}
	return out
}

func normalizeRiskAuthor(name, email string) (key, display string) {
	email = strings.TrimSpace(email)
	name = strings.TrimSpace(name)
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
