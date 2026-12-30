package filter

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type ignoreRule struct {
	negated  bool
	patterns []string
}

// PathFilter determines whether a file path falls within the target scope and is not excluded.
type PathFilter struct {
	targetPrefix string
	rules        []ignoreRule
}

// NewPathFilter creates a new PathFilter with the given target prefix and exclude patterns.
// targetPrefix should be normalized with a trailing slash if non-empty (e.g., "src/"), or empty for root.
// excludePatterns are compiled and evaluated in order using .gitignore-compatible syntax (last match wins).
func NewPathFilter(targetPrefix string, excludePatterns []string) *PathFilter {
	prefix := ""
	if targetPrefix != "" && targetPrefix != "." {
		prefix = strings.TrimSuffix(targetPrefix, "/") + "/"
	}
	rules := make([]ignoreRule, 0, len(excludePatterns))
	for _, raw := range excludePatterns {
		if rule, ok := compileRule(raw); ok {
			rules = append(rules, rule)
		}
	}
	return &PathFilter{
		targetPrefix: prefix,
		rules:        rules,
	}
}

// TargetPrefix returns the normalized target prefix.
func (f *PathFilter) TargetPrefix() string {
	if f == nil {
		return ""
	}
	return f.targetPrefix
}

// ShouldProcess returns true if the file path is within the target prefix and not excluded.
func (f *PathFilter) ShouldProcess(filePath string) bool {
	if f == nil {
		return true
	}
	p := strings.TrimPrefix(filepath.ToSlash(filePath), "/")

	// Check exclusion
	if f.IsExcluded(p) {
		return false
	}

	// Check target boundary
	if f.targetPrefix != "" && !strings.HasPrefix(p, f.targetPrefix) {
		return false
	}

	return true
}

// ShouldProcessChange returns true if either the fromPath or toPath should be processed.
// This handles file moves/renames across target boundaries.
func (f *PathFilter) ShouldProcessChange(fromPath, toPath string) bool {
	if f == nil {
		return true
	}
	if fromPath != "" && f.ShouldProcess(fromPath) {
		return true
	}
	if toPath != "" && f.ShouldProcess(toPath) {
		return true
	}
	return false
}

// IsExcluded returns true if the path is excluded after evaluating all .gitignore-compatible
// rules in order (last match wins).
func (f *PathFilter) IsExcluded(filePath string) bool {
	if f == nil || len(f.rules) == 0 {
		return false
	}
	p := strings.TrimPrefix(filepath.ToSlash(filePath), "/")
	for i := len(f.rules) - 1; i >= 0; i-- {
		rule := f.rules[i]
		for _, pat := range rule.patterns {
			if matched, err := doublestar.Match(pat, p); err == nil && matched {
				return !rule.negated
			}
		}
	}
	return false
}

// LoadPatternsFromFile reads .gitignore-compatible patterns from a file.
// Lines starting with '#' (unescaped at column 0) are skipped as comments.
// Unescaped trailing spaces are stripped, and empty lines are skipped.
func LoadPatternsFromFile(filePath string) ([]string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var patterns []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = trimUnescapedTrailingSpaces(line)
		if len(line) == 0 {
			continue
		}
		patterns = append(patterns, line)
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return patterns, nil
}

// compileRule compiles a single .gitignore-compatible pattern into an ignoreRule.
// Brace expansion ({a,b}) is disabled by escaping unescaped '{' and '}' characters.
func compileRule(raw string) (ignoreRule, bool) {
	if raw == "" {
		return ignoreRule{}, false
	}

	p := raw
	negated := false
	if strings.HasPrefix(p, "!") {
		negated = true
		p = p[1:]
	}
	if p == "" {
		return ignoreRule{}, false
	}

	p = escapeBraces(p)

	dirOnly := false
	if strings.HasSuffix(p, "/") && !isEscapedAt(p, len(p)-1) {
		dirOnly = true
		p = p[:len(p)-1]
	}

	anchored := strings.Contains(p, "/")
	if strings.HasPrefix(p, "/") {
		p = p[1:]
	}
	if p == "" {
		return ignoreRule{}, false
	}

	prefix := ""
	if !anchored {
		prefix = "**/"
	}

	var patterns []string
	switch {
	case p == "**":
		if dirOnly {
			patterns = []string{"*/*/**"}
		} else {
			patterns = []string{"**"}
		}
	case strings.HasSuffix(p, "/**"):
		base := strings.TrimSuffix(p, "/**")
		if dirOnly {
			patterns = []string{prefix + base + "/*/*/**"}
		} else {
			patterns = []string{prefix + base + "/*/**"}
		}
	case dirOnly:
		patterns = []string{prefix + p + "/*/**"}
	default:
		patterns = []string{prefix + p, prefix + p + "/*/**"}
	}

	valid := patterns[:0]
	for _, pat := range patterns {
		if doublestar.ValidatePattern(pat) {
			valid = append(valid, pat)
		}
	}
	if len(valid) == 0 {
		return ignoreRule{}, false
	}

	return ignoreRule{
		negated:  negated,
		patterns: valid,
	}, true
}

// isEscapedAt reports whether s[idx] is escaped by an odd number of preceding backslashes.
func isEscapedAt(s string, idx int) bool {
	backslashes := 0
	for i := idx - 1; i >= 0 && s[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// trimUnescapedTrailingSpaces removes trailing ASCII spaces that are not backslash-escaped.
func trimUnescapedTrailingSpaces(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		if isEscapedAt(s, end-1) {
			break
		}
		end--
	}
	return s[:end]
}

// escapeBraces escapes unescaped '{' and '}' so doublestar does not perform brace expansion.
func escapeBraces(s string) string {
	if !strings.ContainsAny(s, "{}") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			b.WriteByte(c)
			escaped = true
			continue
		}
		if c == '{' || c == '}' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}
