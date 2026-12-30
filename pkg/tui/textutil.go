package tui

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

var (
	// String-terminated escape sequences: OSC (]), DCS (P), SOS (X), PM (^), APC (_).
	ansiStringEscPattern = regexp.MustCompile(`\x1b[\]PX^_](?:[^\x07\x1b]|\x1b[^\\])*(?:\x07|\x1b\\)`)
	// CSI sequences (ESC [ ... final byte).
	ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	// Charset / 2-byte ESC sequences (e.g., ESC ( 0, ESC c).
	ansiSingleEscPattern = regexp.MustCompile(`\x1b[ -/]*[0-~]`)
)

func isUnsafeControlOrRawC1(s string, i int, r rune, size int) bool {
	if r == utf8.RuneError && size == 1 {
		b := s[i]
		return b >= 0x80 && b <= 0x9f
	}
	return r == '\x1b' || r == '\r' || r == 0x7f || (r < 0x20 && r != '\t' && r != '\n') || (r >= 0x80 && r <= 0x9f)
}

func hasControlOrEscape(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isUnsafeControlOrRawC1(s, i, r, size) {
			return true
		}
		i += size
	}
	return false
}

func sanitizeDiffLine(s string) string {
	s = strings.TrimSuffix(s, "\r")
	if !hasControlOrEscape(s) {
		return s
	}
	if strings.ContainsRune(s, '\x1b') {
		s = ansiStringEscPattern.ReplaceAllString(s, "")
		s = ansiEscapePattern.ReplaceAllString(s, "")
		s = ansiSingleEscPattern.ReplaceAllString(s, "")
		s = strings.ReplaceAll(s, "\x1b", "")
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\r' {
			b.WriteByte(' ')
		} else if !isUnsafeControlOrRawC1(s, i, r, size) {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func truncateToWidth(s string, maxWidth int) string {
	truncated, _ := truncateToWidthWithFlag(s, maxWidth)
	return truncated
}

func truncateToWidthWithFlag(s string, maxWidth int) (string, bool) {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s, false
	}
	if maxWidth <= 1 {
		return "…", true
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
	return b.String(), true
}

// renderTruncatedSegments renders styled text segments truncated by display width
// without ever splitting ANSI escape sequences. When maxWidth <= 0, no truncation
// is applied (matching truncateToWidth).
func renderTruncatedSegments(segs []styledSegment, maxWidth int, noColor bool) string {
	renderChunk := func(st lipgloss.Style, text string) string {
		if text == "" {
			return ""
		}
		if noColor {
			return text
		}
		return st.Render(text)
	}

	totalWidth := 0
	var firstStyle lipgloss.Style
	hasFirst := false
	for _, seg := range segs {
		if seg.text == "" {
			continue
		}
		if !hasFirst {
			firstStyle = seg.style
			hasFirst = true
		}
		totalWidth += lipgloss.Width(seg.text)
	}
	if !hasFirst {
		return ""
	}
	if maxWidth <= 0 || totalWidth <= maxWidth {
		var b strings.Builder
		for _, seg := range segs {
			b.WriteString(renderChunk(seg.style, seg.text))
		}
		return b.String()
	}
	if maxWidth == 1 {
		return renderChunk(firstStyle, "…")
	}

	target := maxWidth - 1
	used := 0
	var b strings.Builder
	ellipsisStyle := firstStyle
	for _, seg := range segs {
		if seg.text == "" {
			continue
		}
		segW := lipgloss.Width(seg.text)
		if used+segW <= target {
			b.WriteString(renderChunk(seg.style, seg.text))
			used += segW
			ellipsisStyle = seg.style
			continue
		}
		var part strings.Builder
		for _, r := range seg.text {
			rw := lipgloss.Width(string(r))
			if used+rw > target {
				break
			}
			part.WriteRune(r)
			used += rw
		}
		if part.Len() > 0 {
			b.WriteString(renderChunk(seg.style, part.String()))
			ellipsisStyle = seg.style
		}
		break
	}
	b.WriteString(renderChunk(ellipsisStyle, "…"))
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
