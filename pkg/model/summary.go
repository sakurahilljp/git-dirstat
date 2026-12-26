package model

import (
	"math"
	"path"
	"sort"
	"strings"
)

// DomainCategory represents a coarse-grained functional area for release summary breakdowns.
type DomainCategory string

const (
	// DomainCode represents application/library source code.
	DomainCode DomainCategory = "code"
	// DomainTest represents unit, integration, or E2E test files and fixtures.
	DomainTest DomainCategory = "test"
	// DomainConfig represents build, CI, infra, dependency, or configuration files.
	DomainConfig DomainCategory = "config"
	// DomainDocs represents documentation and plain-text guides.
	DomainDocs DomainCategory = "docs"
	// DomainOther represents binary or unclassified files.
	DomainOther DomainCategory = "other"
)

// Label returns a concise human-readable label for display in the summary modal.
func (c DomainCategory) Label() string {
	switch c {
	case DomainCode:
		return "Code"
	case DomainTest:
		return "Tests"
	case DomainConfig:
		return "Config/Infra"
	case DomainDocs:
		return "Docs"
	default:
		return "Other/Bin"
	}
}

// DomainStat holds aggregated metrics for a single DomainCategory.
type DomainStat struct {
	Category      DomainCategory
	Files         int
	Added         int
	Deleted       int
	Changes       int
	FilePercent   float64
	ChangePercent float64
}

// TopDirStat holds aggregated metrics for a top-level directory bucket in the summary dashboard.
type TopDirStat struct {
	Path    string
	Files   int
	Added   int
	Deleted int
	Changes int
	Percent float64
}

// StatusBreakdown counts changed files by FileChangeStatus and binary flag.
type StatusBreakdown struct {
	Added    int
	Modified int
	Deleted  int
	Unknown  int
	Binary   int
}

// ReleaseSummary summarizes overall diff composition for the TUI release dashboard.
type ReleaseSummary struct {
	TotalFiles   int
	TotalAdded   int
	TotalDeleted int
	Net          int
	Status       StatusBreakdown
	Domains      []DomainStat
	TopDirs      []TopDirStat
}

var domainOrder = []DomainCategory{
	DomainCode,
	DomainTest,
	DomainConfig,
	DomainDocs,
	DomainOther,
}

var (
	docsExts = map[string]struct{}{
		".md": {}, ".mdx": {}, ".rst": {}, ".adoc": {}, ".txt": {},
	}
	docsBasePrefixes = []string{
		"readme", "changelog", "license", "contributing", "notice", "authors",
	}
	docsDirNames = map[string]struct{}{
		"docs": {}, "doc": {},
	}
	testDirNames = map[string]struct{}{
		"test": {}, "tests": {}, "__tests__": {}, "spec": {}, "specs": {}, "testdata": {},
	}
	configExactBases = map[string]struct{}{
		"go.mod": {}, "go.sum": {}, "go.work": {}, "go.work.sum": {},
		"package.json": {}, "package-lock.json": {}, "yarn.lock": {}, "pnpm-lock.yaml": {},
		"cargo.toml": {}, "cargo.lock": {},
		"gemfile": {}, "gemfile.lock": {},
		"poetry.lock": {}, "pyproject.toml": {},
		"makefile": {}, "gnumakefile": {},
		".gitignore": {}, ".git-dirstat-ignore": {}, ".editorconfig": {},
	}
	configBasePrefixes = []string{
		"dockerfile", "docker-compose", "compose", ".golangci", ".goreleaser", ".gitlab-ci", "requirements",
	}
	configDirNames = map[string]struct{}{
		".github": {}, ".circleci": {}, "migrations": {},
	}
	configExts = map[string]struct{}{
		".yaml": {}, ".yml": {}, ".toml": {}, ".json": {}, ".ini": {}, ".cfg": {},
		".conf": {}, ".env": {}, ".sql": {}, ".tf": {}, ".tfvars": {}, ".hcl": {},
		".proto": {}, ".lock": {},
	}
	codeExts = map[string]struct{}{
		".go": {}, ".ts": {}, ".tsx": {}, ".js": {}, ".jsx": {}, ".mjs": {}, ".cjs": {},
		".py": {}, ".rs": {}, ".java": {}, ".kt": {}, ".kts": {}, ".scala": {},
		".c": {}, ".cc": {}, ".cpp": {}, ".cxx": {}, ".h": {}, ".hh": {}, ".hpp": {},
		".cs": {}, ".rb": {}, ".php": {}, ".swift": {}, ".m": {}, ".mm": {},
		".sh": {}, ".bash": {}, ".zsh": {}, ".fish": {}, ".ps1": {},
		".css": {}, ".scss": {}, ".sass": {}, ".less": {},
		".html": {}, ".htm": {}, ".vue": {}, ".svelte": {},
		".dart": {}, ".ex": {}, ".exs": {}, ".erl": {}, ".hs": {},
		".lua": {}, ".r": {}, ".zig": {}, ".nim": {},
	}
)

// ClassifyFileDomain classifies a repository-relative file path into a DomainCategory
// using deterministic precedence rules.
func ClassifyFileDomain(filePath string, isBinary bool) DomainCategory {
	if isBinary {
		return DomainOther
	}
	clean := NormalizeRiskFilePath(strings.ReplaceAll(filePath, "\\", "/"))
	if clean == "" {
		return DomainOther
	}
	lower := strings.ToLower(clean)
	base := path.Base(lower)
	ext := path.Ext(base)
	dir := path.Dir(lower)

	// 1. Explicit test filename patterns (*_test.*, *.test.*, *.spec.*, test_*.*).
	if isTestFilename(base, ext) {
		return DomainTest
	}

	// 2. Documentation basenames, extensions, or directory segments.
	if isDocsPath(base, ext, dir) {
		return DomainDocs
	}

	// 3. Test directories (test/, tests/, __tests__/, spec/, specs/, testdata/).
	if hasDirSegment(dir, testDirNames) {
		return DomainTest
	}

	// 4. Config / Infra / Dependencies.
	if isConfigPath(base, ext, dir) {
		return DomainConfig
	}

	// 5. Source code extensions.
	if _, ok := codeExts[ext]; ok {
		return DomainCode
	}

	return DomainOther
}

func isTestFilename(base, ext string) bool {
	stem := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec") {
		return true
	}
	if strings.HasPrefix(stem, "test_") && ext != "" {
		return true
	}
	return false
}

func isDocsPath(base, ext, dir string) bool {
	if strings.HasPrefix(base, "requirements") && (ext == ".txt" || ext == ".in") {
		return false
	}
	for _, prefix := range docsBasePrefixes {
		if strings.HasPrefix(base, prefix) {
			return true
		}
	}
	if _, ok := docsExts[ext]; ok {
		return true
	}
	return hasDirSegment(dir, docsDirNames)
}

func isConfigPath(base, ext, dir string) bool {
	if _, ok := configExactBases[base]; ok {
		return true
	}
	for _, prefix := range configBasePrefixes {
		if strings.HasPrefix(base, prefix) {
			if prefix == "compose" && ext != ".yml" && ext != ".yaml" {
				continue
			}
			if prefix == "requirements" && ext != ".txt" && ext != ".in" {
				continue
			}
			return true
		}
	}
	if hasDirSegment(dir, configDirNames) {
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		return true
	}
	if _, ok := configExts[ext]; ok {
		return true
	}
	return false
}

func hasDirSegment(dir string, targets map[string]struct{}) bool {
	if dir == "" || dir == "." {
		return false
	}
	for _, seg := range strings.Split(dir, "/") {
		if _, ok := targets[seg]; ok {
			return true
		}
	}
	return false
}

func roundPercent(num, denom int) float64 {
	if denom <= 0 || num <= 0 {
		return 0
	}
	return math.Round((float64(num)/float64(denom))*1000) / 10
}

// BuildReleaseSummary computes change-status breakdown, domain balance, and top directories
// from a TreeReport without performing any Git I/O.
func BuildReleaseSummary(report *TreeReport) ReleaseSummary {
	summary := ReleaseSummary{
		Domains: make([]DomainStat, len(domainOrder)),
	}
	domainIdx := make(map[DomainCategory]int, len(domainOrder))
	for i, cat := range domainOrder {
		summary.Domains[i] = DomainStat{Category: cat}
		domainIdx[cat] = i
	}
	if report == nil || report.Root == nil {
		return summary
	}

	seen := make(map[string]struct{})
	var walk func(n *TreeNode)
	walk = func(n *TreeNode) {
		if n == nil {
			return
		}
		if !n.IsDir {
			key := NormalizeRiskFilePath(n.Path)
			if key == "" {
				key = n.Path
			}
			if _, dup := seen[key]; dup {
				return
			}
			seen[key] = struct{}{}

			summary.TotalFiles++
			summary.TotalAdded += n.Added
			summary.TotalDeleted += n.Deleted

			switch n.Status {
			case FileStatusAdded:
				summary.Status.Added++
			case FileStatusModified:
				summary.Status.Modified++
			case FileStatusDeleted:
				summary.Status.Deleted++
			default:
				summary.Status.Unknown++
			}
			if n.IsBinary {
				summary.Status.Binary++
			}

			cat := ClassifyFileDomain(n.Path, n.IsBinary)
			idx := domainIdx[cat]
			summary.Domains[idx].Files++
			summary.Domains[idx].Added += n.Added
			summary.Domains[idx].Deleted += n.Deleted
			summary.Domains[idx].Changes += n.Added + n.Deleted
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(report.Root)

	summary.Net = summary.TotalAdded - summary.TotalDeleted
	totalChanges := summary.TotalAdded + summary.TotalDeleted
	for i := range summary.Domains {
		summary.Domains[i].FilePercent = roundPercent(summary.Domains[i].Files, summary.TotalFiles)
		summary.Domains[i].ChangePercent = roundPercent(summary.Domains[i].Changes, totalChanges)
	}

	// Build TopDirs from immediate children of root, grouping direct files under "(root files)".
	var topDirs []TopDirStat
	var rootFiles TopDirStat
	rootFiles.Path = "(root files)"
	seenRoot := make(map[string]struct{})
	for _, ch := range report.Root.Children {
		if ch == nil {
			continue
		}
		if ch.IsDir {
			changes := ch.Added + ch.Deleted
			topDirs = append(topDirs, TopDirStat{
				Path:    ch.Name,
				Files:   ch.Files,
				Added:   ch.Added,
				Deleted: ch.Deleted,
				Changes: changes,
				Percent: roundPercent(changes, totalChanges),
			})
		} else {
			key := NormalizeRiskFilePath(ch.Path)
			if key == "" {
				key = ch.Path
			}
			if _, dup := seenRoot[key]; dup {
				continue
			}
			seenRoot[key] = struct{}{}
			rootFiles.Files++
			rootFiles.Added += ch.Added
			rootFiles.Deleted += ch.Deleted
			rootFiles.Changes += ch.Added + ch.Deleted
		}
	}
	if rootFiles.Files > 0 {
		rootFiles.Percent = roundPercent(rootFiles.Changes, totalChanges)
		topDirs = append(topDirs, rootFiles)
	}

	sort.Slice(topDirs, func(i, j int) bool {
		if topDirs[i].Changes != topDirs[j].Changes {
			return topDirs[i].Changes > topDirs[j].Changes
		}
		if topDirs[i].Files != topDirs[j].Files {
			return topDirs[i].Files > topDirs[j].Files
		}
		return topDirs[i].Path < topDirs[j].Path
	})
	const maxTopDirs = 5
	if len(topDirs) > maxTopDirs {
		topDirs = topDirs[:maxTopDirs]
	}
	summary.TopDirs = topDirs
	return summary
}
