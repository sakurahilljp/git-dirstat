package model

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// RiskLevel represents a categorized change-risk tier.
type RiskLevel int

const (
	// RiskNone indicates risk has not been evaluated.
	RiskNone RiskLevel = iota
	// RiskLow indicates a low risk score (<= 2).
	RiskLow
	// RiskMedium indicates a medium risk score (3..5).
	RiskMedium
	// RiskHigh indicates a high risk score (>= 6).
	RiskHigh
)

// String returns the human-readable uppercase label for the risk level.
func (r RiskLevel) String() string {
	switch r {
	case RiskLow:
		return "LOW"
	case RiskMedium:
		return "MED"
	case RiskHigh:
		return "HIGH"
	default:
		return ""
	}
}

// Badge returns a compact tree indicator badge for medium/high risk levels.
func (r RiskLevel) Badge() string {
	switch r {
	case RiskHigh:
		return "[!]"
	case RiskMedium:
		return "[~]"
	default:
		return ""
	}
}

// NodeRisk holds aggregated churn/authorship and risk scoring metrics for a file or directory.
type NodeRisk struct {
	// Commits is the number of unique non-merge commits touching the file or any descendant file.
	Commits int
	// Authors is the number of unique normalized authors.
	Authors int
	// AuthorNames lists top display author names ordered by commit count desc, then lexicographically.
	AuthorNames []string
	// FixCommits is the number of unique fix commits (excluding revert commits).
	FixCommits int
	// RevertCommits is the number of unique revert commits.
	RevertCommits int
	// Score is the computed risk score for files, or max descendant file score for directories.
	Score int
	// Level is the risk tier for files, or max descendant file tier for directories.
	Level RiskLevel
	// HighFiles is the count of descendant files with RiskHigh (0 for files).
	HighFiles int
	// MedFiles is the count of descendant files with RiskMedium (0 for files).
	MedFiles int
}

// AuthorSummary holds aggregated commit and file ownership metrics for one author
// across the analyzed risk/summary history window.
type AuthorSummary struct {
	// Key is the normalized unique author identifier (lowercase email, or lowercase name fallback).
	Key string
	// Name is the preferred human-readable display name.
	Name string
	// Email is the author email address when available.
	Email string
	// Commits is the number of unique non-merge commits by this author touching target files.
	Commits int
	// Files is the number of unique target files touched by this author.
	Files int
	// FixCommits is the number of unique fix commits (excluding reverts) by this author.
	FixCommits int
	// RevertCommits is the number of unique revert commits by this author.
	RevertCommits int
	// TopDirs lists up to 2 most-touched directories (e.g. "pkg/tui/", "(root)").
	TopDirs []string
	// TouchedFiles is the set of normalized repository-relative file paths touched by this author.
	TouchedFiles map[string]struct{}
}

// RiskReport holds risk analysis results for all files and ancestor directories in a diff tree.
type RiskReport struct {
	// Files maps clean slash-separated repository-relative file paths to NodeRisk.
	Files map[string]NodeRisk
	// Dirs maps normalized directory paths ("" for root, "pkg/tui" without trailing slash) to NodeRisk.
	Dirs map[string]NodeRisk
	// Authors lists aggregated author summaries ordered by commits desc, files desc, name asc.
	Authors []AuthorSummary
	// WindowLabel optionally describes the analyzed history window (e.g. "last 90d").
	WindowLabel string
	// AnalyzedCommits is the number of non-merge commits inspected.
	AnalyzedCommits int
	// Truncated indicates whether Working Tree analysis stopped at the commit cap.
	Truncated bool
}

// normalizeRiskPath normalizes a repository-relative file or directory path.
// Returns "" for empty or root-only paths.
func normalizeRiskPath(p string) string {
	clean := filepath.ToSlash(strings.TrimSpace(p))
	clean = strings.TrimLeft(clean, "/")
	if clean == "" || clean == "." {
		return ""
	}
	clean = path.Clean(clean)
	if clean == "" || clean == "." || clean == "/" {
		return ""
	}
	return clean
}

// NormalizeRiskFilePath normalizes a repository-relative file path for RiskReport.Files lookups.
// Returns "" for empty or root-only paths.
func NormalizeRiskFilePath(p string) string {
	return normalizeRiskPath(p)
}

// NormalizeRiskDirPath normalizes a directory path for RiskReport.Dirs lookups.
// Repository root paths ("" or ".") normalize to "".
func NormalizeRiskDirPath(p string) string {
	return normalizeRiskPath(p)
}

var (
	revertSubjectPattern = regexp.MustCompile(`(?i)\b(revert|reverted|rollback)\b`)
	fixSubjectPattern    = regexp.MustCompile(`(?i)\b(fix|fixes|fixed|bugfix|bug|hotfix)\b`)
)

// ClassifyCommitSubject inspects the first line of a commit message and classifies it
// as a revert or fix commit using word-boundary matching.
// Revert commits take precedence so messages like `Revert "fix: ..."` are counted once as revert.
func ClassifyCommitSubject(subject string) (isFix, isRevert bool) {
	normalized := strings.ReplaceAll(subject, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	firstLine, _, _ := strings.Cut(normalized, "\n")
	firstLine = strings.TrimSpace(firstLine)
	if firstLine == "" {
		return false, false
	}

	lower := strings.ToLower(firstLine)
	if strings.HasPrefix(lower, "revert ") || strings.HasPrefix(lower, `revert"`) || revertSubjectPattern.MatchString(firstLine) {
		return false, true
	}
	if fixSubjectPattern.MatchString(firstLine) {
		return true, false
	}
	return false, false
}

// ComputeFileRiskScore calculates a transparent, deterministic risk score and tier
// for a single file based on churn, authorship, fix/revert history, and diff size.
func ComputeFileRiskScore(commits, authors, fixCommits, revertCommits, changedLines int) (int, RiskLevel) {
	score := 0

	switch {
	case commits >= 6:
		score += 3
	case commits >= 4:
		score += 2
	case commits >= 2:
		score += 1
	}

	switch {
	case authors >= 3:
		score += 3
	case authors == 2:
		score += 2
	}

	switch {
	case fixCommits >= 2:
		score += 3
	case fixCommits == 1:
		score += 2
	}

	if revertCommits >= 1 {
		score += 3
	}

	switch {
	case changedLines >= 300:
		score += 2
	case changedLines >= 100:
		score += 1
	}

	switch {
	case score >= 6:
		return score, RiskHigh
	case score >= 3:
		return score, RiskMedium
	default:
		return score, RiskLow
	}
}
