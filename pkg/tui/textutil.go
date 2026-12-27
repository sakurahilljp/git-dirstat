package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

var oscEscapePattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func sanitizeDiffLine(s string) string {
	s = strings.TrimSuffix(s, "\r")
	if strings.ContainsRune(s, '\x1b') {
		s = oscEscapePattern.ReplaceAllString(s, "")
		s = ansiEscapePattern.ReplaceAllString(s, "")
	}
	return s
}

func truncateToWidth(s string, maxWidth int) string {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth <= 1 {
		return "…"
	}
	target := maxWidth - 1
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > target {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	return strings.ReplaceAll(s, "\t", "    ")
}

// wrapLine wraps plain text (without ANSI escapes) to at most maxWidth display columns.
func wrapLine(s string, maxWidth int) []string {
	if maxWidth <= 0 || s == "" {
		return []string{s}
	}
	if isPrintableASCII(s) {
		if len(s) <= maxWidth {
			return []string{s}
		}
		n := (len(s) + maxWidth - 1) / maxWidth
		result := make([]string, 0, n)
		for start := 0; start < len(s); start += maxWidth {
			end := start + maxWidth
			if end > len(s) {
				end = len(s)
			}
			result = append(result, s[start:end])
		}
		return result
	}
	if lipgloss.Width(s) <= maxWidth {
		return []string{s}
	}

	var result []string
	var cur strings.Builder
	curWidth := 0

	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			cur.WriteRune(r)
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			result = append(result, cur.String())
			cur.Reset()
			curWidth = 0
		}
		cur.WriteRune(r)
		curWidth += rw
	}

	if cur.Len() > 0 || len(result) == 0 {
		result = append(result, cur.String())
	}
	return result
}

func padRightToWidth(s string, targetWidth int) string {
	truncated := truncateToWidth(s, targetWidth)
	w := lipgloss.Width(truncated)
	if w < targetWidth {
		return truncated + strings.Repeat(" ", targetWidth-w)
	}
	return truncated
}

func padLeftToWidth(s string, targetWidth int) string {
	w := lipgloss.Width(s)
	if w < targetWidth {
		return strings.Repeat(" ", targetWidth-w) + s
	}
	return s
}

func shortDisplayHash(h string) string {
	h = sanitizeBlameField(h)
	if len(h) > blameHashWidth {
		return h[:blameHashWidth]
	}
	return h
}

func sanitizeBlameField(s string) string {
	s = sanitizeDiffLine(s)
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	return expandTabs(s)
}
