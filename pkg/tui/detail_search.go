package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type textSpan struct {
	start int // inclusive rune index
	end   int // exclusive rune index
}

type styledSegment struct {
	text       string
	style      lipgloss.Style
	searchable bool
}

func findCaseInsensitiveRuneSpans(text, query string) []textSpan {
	if query == "" || text == "" {
		return nil
	}
	if isASCII(text) && isASCII(query) {
		return findASCIIFoldSpans(text, query)
	}
	textRunes := []rune(text)
	queryRunes := []rune(query)
	if len(queryRunes) == 0 || len(textRunes) < len(queryRunes) {
		return nil
	}
	lowerText := make([]rune, len(textRunes))
	for i, r := range textRunes {
		lowerText[i] = unicode.ToLower(r)
	}
	lowerQuery := make([]rune, len(queryRunes))
	for i, r := range queryRunes {
		lowerQuery[i] = unicode.ToLower(r)
	}
	var spans []textSpan
	qLen := len(lowerQuery)
	for i := 0; i <= len(lowerText)-qLen; {
		matched := true
		for j := 0; j < qLen; j++ {
			if lowerText[i+j] != lowerQuery[j] {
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

func projectSpans(spans []textSpan, chunkStart, chunkEnd int) []textSpan {
	if len(spans) == 0 || chunkEnd <= chunkStart {
		return nil
	}
	var out []textSpan
	for _, sp := range spans {
		if sp.end <= chunkStart {
			continue
		}
		if sp.start >= chunkEnd {
			break
		}
		s := sp.start
		if s < chunkStart {
			s = chunkStart
		}
		e := sp.end
		if e > chunkEnd {
			e = chunkEnd
		}
		if e > s {
			out = append(out, textSpan{start: s - chunkStart, end: e - chunkStart})
		}
	}
	return out
}

func wrapLineWithSpans(s string, maxWidth int, spans []textSpan) ([]string, [][]textSpan) {
	if maxWidth <= 0 || s == "" {
		if len(spans) > 0 {
			return []string{s}, [][]textSpan{spans}
		}
		return []string{s}, [][]textSpan{nil}
	}
	if isPrintableASCII(s) {
		if len(s) <= maxWidth {
			if len(spans) > 0 {
				return []string{s}, [][]textSpan{spans}
			}
			return []string{s}, [][]textSpan{nil}
		}
		n := (len(s) + maxWidth - 1) / maxWidth
		lines := make([]string, 0, n)
		lineSpans := make([][]textSpan, 0, n)
		for start := 0; start < len(s); start += maxWidth {
			end := start + maxWidth
			if end > len(s) {
				end = len(s)
			}
			lines = append(lines, s[start:end])
			lineSpans = append(lineSpans, projectSpans(spans, start, end))
		}
		return lines, lineSpans
	}
	if lipgloss.Width(s) <= maxWidth {
		if len(spans) > 0 {
			return []string{s}, [][]textSpan{spans}
		}
		return []string{s}, [][]textSpan{nil}
	}

	runes := []rune(s)
	var lines []string
	var lineSpans [][]textSpan
	chunkStart := 0
	curWidth := 0

	for i, r := range runes {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			lines = append(lines, string(runes[chunkStart:i]))
			lineSpans = append(lineSpans, projectSpans(spans, chunkStart, i))
			chunkStart = i
			curWidth = 0
		}
		curWidth += rw
	}

	if chunkStart < len(runes) || len(lines) == 0 {
		lines = append(lines, string(runes[chunkStart:]))
		lineSpans = append(lineSpans, projectSpans(spans, chunkStart, len(runes)))
	}
	return lines, lineSpans
}

func renderTextWithSpans(text string, baseStyle, matchStyle lipgloss.Style, spans []textSpan, noColor bool) string {
	if noColor {
		return text
	}
	if len(spans) == 0 {
		return baseStyle.Render(text)
	}
	runes := []rune(text)
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		start := sp.start
		end := sp.end
		if start < pos {
			start = pos
		}
		if end > len(runes) {
			end = len(runes)
		}
		if start >= end {
			continue
		}
		if start > pos {
			b.WriteString(baseStyle.Render(string(runes[pos:start])))
		}
		b.WriteString(matchStyle.Render(string(runes[start:end])))
		pos = end
	}
	if pos < len(runes) {
		b.WriteString(baseStyle.Render(string(runes[pos:])))
	}
	return b.String()
}

func renderSegmentsWithSearch(segs []styledSegment, matchStyle lipgloss.Style, query string, noColor bool) (string, bool) {
	var b strings.Builder
	matched := false
	for i := 0; i < len(segs); {
		if !segs[i].searchable {
			if noColor {
				b.WriteString(segs[i].text)
			} else {
				b.WriteString(segs[i].style.Render(segs[i].text))
			}
			i++
			continue
		}
		j := i
		var joined strings.Builder
		type segRange struct {
			start int
			end   int
		}
		ranges := make([]segRange, 0, 4)
		runeOffset := 0
		for j < len(segs) && segs[j].searchable {
			joined.WriteString(segs[j].text)
			segLen := len([]rune(segs[j].text))
			ranges = append(ranges, segRange{start: runeOffset, end: runeOffset + segLen})
			runeOffset += segLen
			j++
		}
		spans := findCaseInsensitiveRuneSpans(joined.String(), query)
		if len(spans) > 0 {
			matched = true
		}
		for k := i; k < j; k++ {
			rg := ranges[k-i]
			segSpans := projectSpans(spans, rg.start, rg.end)
			b.WriteString(renderTextWithSpans(segs[k].text, segs[k].style, matchStyle, segSpans, noColor))
		}
		i = j
	}
	return b.String(), matched
}

func firstMatchAtOrAfter(matches []int, anchor int) int {
	if len(matches) == 0 {
		return 0
	}
	for _, idx := range matches {
		if idx >= anchor {
			return idx
		}
	}
	return matches[0]
}

func (m *AppModel) searchMatchStyleForHighlight(hl rowHighlight) lipgloss.Style {
	if hl == rowHighlightCurrent {
		return searchMatchActiveStyle
	}
	return searchMatchStyle
}

func (m *AppModel) canSearchDetail() bool {
	curr := m.currentNode()
	if curr == nil {
		return false
	}
	if m.logMode != logModeNone && m.hasLogLoader() {
		return true
	}
	return !curr.IsDir && m.opts.DiffLoader != nil
}

func (m *AppModel) clearDetailSearch() {
	m.isDetailSearching = false
	m.detailSearchInput.Blur()
	m.detailSearchInput.SetValue("")
	m.detailSearchQuery = ""
	m.detailSearchMatches = nil
	m.detailSearchPrevQuery = ""
	m.detailSearchPrevCursor = 0
	m.detailSearchAnchorCursor = 0
	m.detailSearchPendingJump = false
}

func (m *AppModel) startDetailSearch() tea.Cmd {
	m.detailSearchPrevQuery = m.detailSearchQuery
	m.detailSearchPrevCursor = m.detailCursor
	m.detailSearchAnchorCursor = m.detailCursor
	m.detailSearchPendingJump = false
	m.pendingLineSync = pendingLineSync{}
	m.isDetailSearching = true
	m.detailSearchQuery = ""
	m.syncDetailSearchInputWidth()
	m.detailSearchInput.SetValue("")
	m.detailSearchInput.Focus()
	m.refreshDetailViewport(false)
	return textinput.Blink
}

func (m *AppModel) jumpDetailSearchMatch(dir int) tea.Cmd {
	if m.detailSearchQuery == "" || len(m.detailSearchMatches) == 0 {
		return nil
	}
	m.detailSearchPendingJump = false
	var target int
	if dir >= 0 {
		target = m.detailSearchMatches[0]
		for _, idx := range m.detailSearchMatches {
			if idx > m.detailCursor {
				target = idx
				break
			}
		}
	} else {
		target = m.detailSearchMatches[len(m.detailSearchMatches)-1]
		for i := len(m.detailSearchMatches) - 1; i >= 0; i-- {
			if m.detailSearchMatches[i] < m.detailCursor {
				target = m.detailSearchMatches[i]
				break
			}
		}
	}
	return m.setDetailCursor(target)
}

func (m *AppModel) applyPendingDetailSearchJump() tea.Cmd {
	if !m.detailSearchPendingJump || m.isDetailSearching {
		return nil
	}
	m.detailSearchPendingJump = false
	if m.detailSearchQuery == "" || len(m.detailSearchMatches) == 0 {
		return nil
	}
	return m.setDetailCursor(m.detailSearchMatches[0])
}

func (m *AppModel) detailSearchStatusBadge() string {
	return m.detailSearchStatusBadgeFor(m.detailSearchQuery, m.detailSearchMatches, m.detailCursor, m.isDetailSearching)
}
