package tui

import (
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// detailViewport is a lightweight virtualized viewport for the right-hand detail
// pane. It keeps only the currently visible rows rendered on demand while
// preserving the Width, Height, YOffset, SetYOffset, TotalLineCount, SetContent,
// and View contract used by the TUI and its tests.
type detailViewport struct {
	Width       int
	Height      int
	YOffset     int
	staticLines []string
	totalRows   int
	renderRange func(top, bottom int) []string
}

func newDetailViewport(width, height int) detailViewport {
	return detailViewport{
		Width:  width,
		Height: height,
	}
}

// TotalLineCount returns the total number of visual rows in the viewport.
func (v detailViewport) TotalLineCount() int {
	return v.totalRows
}

func (v detailViewport) maxYOffset() int {
	return max(0, v.totalRows-v.Height)
}

// SetYOffset sets the vertical scroll offset, clamped to [0, maxYOffset].
func (v *detailViewport) SetYOffset(n int) {
	if n < 0 {
		n = 0
	}
	if m := v.maxYOffset(); n > m {
		n = m
	}
	v.YOffset = n
}

// SetContent sets static text content (used for loading, error, and empty states)
// without scanning display widths across every line.
func (v *detailViewport) SetContent(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	v.staticLines = strings.Split(s, "\n")
	v.renderRange = nil
	v.totalRows = len(v.staticLines)
	if v.YOffset > v.totalRows-1 {
		v.SetYOffset(v.maxYOffset())
	}
}

// SetVirtualContent configures on-demand rendering for totalRows visual rows.
// renderRange is invoked during View with the half-open visible row range [top, bottom).
func (v *detailViewport) SetVirtualContent(totalRows int, renderRange func(top, bottom int) []string) {
	if totalRows < 0 {
		totalRows = 0
	}
	v.staticLines = nil
	v.totalRows = totalRows
	v.renderRange = renderRange
	if v.totalRows == 0 {
		v.YOffset = 0
		return
	}
	if v.YOffset > v.totalRows-1 {
		v.SetYOffset(v.maxYOffset())
	}
}

// View renders only the visible slice [YOffset, YOffset+Height) using the same
// lipgloss box padding and truncation semantics as bubbles/viewport.
func (v detailViewport) View() string {
	var lines []string
	if v.totalRows > 0 && v.Height > 0 {
		top := max(0, v.YOffset)
		bottom := min(v.YOffset+v.Height, v.totalRows)
		if bottom < top {
			bottom = top
		}
		if bottom > top {
			if v.renderRange != nil {
				lines = v.renderRange(top, bottom)
			} else if top < len(v.staticLines) {
				end := min(bottom, len(v.staticLines))
				lines = v.staticLines[top:end]
			}
		}
	}
	return lipgloss.NewStyle().
		Width(v.Width).
		Height(v.Height).
		MaxHeight(v.Height).
		MaxWidth(v.Width).
		Render(strings.Join(lines, "\n"))
}

// findLogicalLineRange returns the half-open range [first, last) of logical lines
// whose visual row spans [rowStarts[i], rowEnds[i]) overlap [top, bottom).
func findLogicalLineRange(rowStarts, rowEnds []int, top, bottom int) (first, last int) {
	if len(rowStarts) == 0 || len(rowEnds) != len(rowStarts) || top >= bottom {
		return 0, 0
	}
	first = sort.Search(len(rowEnds), func(i int) bool {
		return rowEnds[i] > top
	})
	last = sort.Search(len(rowStarts), func(i int) bool {
		return rowStarts[i] >= bottom
	})
	if last < first {
		last = first
	}
	return first, last
}

// isASCII reports whether every byte in s is in [0x00, 0x7f].
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// isPrintableASCII reports whether every byte in s is a printable ASCII byte [0x20, 0x7e].
func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}

// wrappedRowCount computes the exact number of visual rows wrapLineWithSpans
// produces for plain text s wrapped to maxWidth display columns.
func wrappedRowCount(s string, maxWidth int) int {
	if maxWidth <= 0 || s == "" {
		return 1
	}
	if isPrintableASCII(s) {
		if len(s) <= maxWidth {
			return 1
		}
		return (len(s) + maxWidth - 1) / maxWidth
	}
	if lipgloss.Width(s) <= maxWidth {
		return 1
	}
	rows := 0
	hasChunk := false
	curWidth := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			rows++
			curWidth = 0
		}
		curWidth += rw
		hasChunk = true
	}
	if hasChunk || rows == 0 {
		rows++
	}
	return rows
}

func asciiLowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

// compiledSearchQuery caches lowercased representations of a search query so
// layout passes can test thousands of lines without reallocating the query.
type compiledSearchQuery struct {
	lowerRunes []rune
	asciiLower []byte
}

func compileSearchQuery(query string) compiledSearchQuery {
	if query == "" {
		return compiledSearchQuery{}
	}
	runes := []rune(query)
	lowerRunes := make([]rune, len(runes))
	for i, r := range runes {
		lowerRunes[i] = unicode.ToLower(r)
	}
	var asciiLower []byte
	if isASCII(query) {
		asciiLower = make([]byte, len(query))
		for i := 0; i < len(query); i++ {
			asciiLower[i] = asciiLowerByte(query[i])
		}
	}
	return compiledSearchQuery{
		lowerRunes: lowerRunes,
		asciiLower: asciiLower,
	}
}

func (q compiledSearchQuery) empty() bool {
	return len(q.lowerRunes) == 0
}

func (q compiledSearchQuery) matches(text string) bool {
	if len(q.lowerRunes) == 0 || text == "" {
		return false
	}
	// Only use the ASCII byte-scan fast path when both query and text are pure ASCII,
	// because non-ASCII runes such as U+212A (Kelvin sign) fold to ASCII under unicode.ToLower.
	if len(q.asciiLower) > 0 && isASCII(text) {
		return asciiContainsFold(text, q.asciiLower)
	}
	return runesContainFold(text, q.lowerRunes)
}

func asciiContainsFold(text string, lowerQuery []byte) bool {
	qLen := len(lowerQuery)
	if qLen == 0 || len(text) < qLen {
		return false
	}
	limit := len(text) - qLen
	first := lowerQuery[0]
	for i := 0; i <= limit; i++ {
		if asciiLowerByte(text[i]) != first {
			continue
		}
		matched := true
		for j := 1; j < qLen; j++ {
			if asciiLowerByte(text[i+j]) != lowerQuery[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func runesContainFold(text string, lowerQuery []rune) bool {
	qLen := len(lowerQuery)
	if qLen == 0 {
		return false
	}
	textRunes := []rune(text)
	if len(textRunes) < qLen {
		return false
	}
	limit := len(textRunes) - qLen
	first := lowerQuery[0]
	for i := 0; i <= limit; i++ {
		if unicode.ToLower(textRunes[i]) != first {
			continue
		}
		matched := true
		for j := 1; j < qLen; j++ {
			if unicode.ToLower(textRunes[i+j]) != lowerQuery[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func findASCIIFoldSpans(text, query string) []textSpan {
	qLen := len(query)
	if qLen == 0 || len(text) < qLen {
		return nil
	}
	var spans []textSpan
	limit := len(text) - qLen
	first := asciiLowerByte(query[0])
	for i := 0; i <= limit; {
		if asciiLowerByte(text[i]) != first {
			i++
			continue
		}
		matched := true
		for j := 1; j < qLen; j++ {
			if asciiLowerByte(text[i+j]) != asciiLowerByte(query[j]) {
				matched = false
				break
			}
		}
		if matched {
			spans = append(spans, textSpan{start: i, end: i + qLen})
			i += qLen
		} else {
			i++
		}
	}
	return spans
}
