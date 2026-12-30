package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	blameHashWidth           = 7
	blameDateWidth           = 10
	blameAuthorWidth         = 8
	blameSep                 = " │ "
	blameSepWidth            = 3
	blameLocalLabel          = "(local)"
	minDiffBodyWidthForBlame = 16
)

func buildBlameLogicalLines(sourceLines []model.SourceBlameLine) []detailLogicalLine {
	logical := make([]detailLogicalLine, len(sourceLines))
	for i, sl := range sourceLines {
		line := detailLogicalLine{sourceLineNo: sl.LineNo}
		if sl.IsLocal {
			line.commitKind = commitKindLocal
		} else if sl.Blame.FullHash != "" {
			line.commitKind = commitKindCommit
			line.commitHash = sl.Blame.FullHash
		}
		logical[i] = line
	}
	return logical
}

func (m *AppModel) renderBlameLogicalLine(sl model.SourceBlameLine, hl rowHighlight, showDate, useGutter bool, lineNoWidth, bodyWidth, width, lineStart, top, bottom int, searchQuery string) []string {
	expanded := expandTabs(sanitizeDiffLine(sl.Text))
	bodySpans := findCaseInsensitiveRuneSpans(expanded, searchQuery)
	wrappedLines, wrappedSpans := wrapLineWithSpans(expanded, bodyWidth, bodySpans)

	bodyStyle := diffContextStyle
	if sl.IsLocal {
		bodyStyle = diffAddedStyle
	}
	bodyStyle = m.styleForHighlight(bodyStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	var out []string
	for wi, wrapped := range wrappedLines {
		rowIdx := lineStart + wi
		if rowIdx < top || rowIdx >= bottom {
			continue
		}
		prefix := m.cursorPrefixForLine(hl, wi == 0)
		styledBody := renderTextWithSpans(wrapped, bodyStyle, matchStyle, wrappedSpans[wi], m.opts.NoColor)
		var row string
		if useGutter {
			var gutter string
			if wi == 0 {
				if sl.IsLocal {
					gutter, _ = m.formatSourceBlameLocalWithQuery(showDate, sl.LineNo, lineNoWidth, hl, searchQuery)
				} else {
					gutter, _ = m.formatSourceBlameMetaWithQuery(sl.Blame, showDate, sl.LineNo, lineNoWidth, hl, searchQuery)
				}
			} else {
				gutter = m.formatSourceBlameBlank(showDate, lineNoWidth, hl)
			}
			row = prefix + gutter + styledBody
		} else {
			row = prefix + styledBody
		}
		out = append(out, m.padHighlightedRow(row, width, hl))
	}
	return out
}

func (m *AppModel) renderBlameSourceContent(path string, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	if m.blameLoading && m.blameLoadingPath == path {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading blame..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	bEntry, ok := m.blameCache[path]
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading blame..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if bEntry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load blame: %v", bEntry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if bEntry.blame.IsBinary || bEntry.blame.Skipped {
		msg := bEntry.blame.Message
		if msg == "" {
			msg = "Blame unavailable for this file"
		}
		var rows []string
		for _, wrapped := range wrapLine(sanitizeBlameField(msg), width) {
			rows = append(rows, m.styled(diffMetaStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	sourceLines := bEntry.blame.SourceLines
	if len(sourceLines) == 0 {
		msg := bEntry.blame.Message
		if msg == "" {
			msg = "No source content available"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, sanitizeBlameField(msg)))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	m.detailLines = buildBlameLogicalLines(sourceLines)
	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	showDate := m.opts.ShowBlameDate
	lineNoWidth := blameLineNoWidth(len(sourceLines))
	gutterTotal := blameSourceGutterTotalWidth(showDate, lineNoWidth)
	useGutter := width-cursorCol-gutterTotal >= minDiffBodyWidthForBlame
	bodyWidth := width - cursorCol
	if useGutter {
		bodyWidth = width - cursorCol - gutterTotal
	}
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	rowStarts := make([]int, len(sourceLines))
	rowEnds := make([]int, len(sourceLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds
	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery
	totalRows := 0
	for i, sl := range sourceLines {
		expanded := expandTabs(sanitizeDiffLine(sl.Text))
		rowStarts[i] = totalRows
		totalRows += wrappedRowCount(expanded, bodyWidth)
		rowEnds[i] = totalRows
		if !sq.empty() {
			if sq.matches(expanded) || (useGutter && sq.matches(blameGutterSearchText(sl, showDate))) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
		}
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		var activeLine detailLogicalLine
		if m.focus == focusDetail && m.detailCursor >= 0 && m.detailCursor < len(m.detailLines) {
			activeLine = m.detailLines[m.detailCursor]
		}
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, bottom)
		for i := first; i < last; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail {
				if i == m.detailCursor {
					hl = rowHighlightCurrent
				} else if m.highlightSameCommit && i < len(m.detailLines) && isSameCommitLine(activeLine, m.detailLines[i]) {
					hl = rowHighlightSameCommit
				}
			}
			rows = append(rows, m.renderBlameLogicalLine(sourceLines[i], hl, showDate, useGutter, lineNoWidth, bodyWidth, width, rowStarts[i], top, bottom, searchQuery)...)
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func blameGutterSearchText(sl model.SourceBlameLine, showDate bool) string {
	if sl.IsLocal {
		return padRightToWidth(blameLocalLabel, blamePrefixWidth(showDate))
	}
	if sl.Blame.Hash == "" {
		return ""
	}
	hashStr := padRightToWidth(sanitizeBlameField(sl.Blame.Hash), blameHashWidth)
	authorStr := padRightToWidth(sanitizeBlameField(sl.Blame.AuthorName), blameAuthorWidth)
	if showDate {
		dateText := strings.Repeat(" ", blameDateWidth)
		if !sl.Blame.Date.IsZero() {
			dateText = sl.Blame.Date.Format("2006-01-02")
		}
		return hashStr + " " + dateText + " " + authorStr
	}
	return hashStr + " " + authorStr
}

func (m *AppModel) renderCommitDetailPanel(width, panelHeight int) string {
	var rows []string
	rows = append(rows, m.styled(commitDetailSepStyle, strings.Repeat("─", width)))
	if panelHeight <= 1 {
		return strings.Join(rows, "\n")
	}

	curr := m.currentNode()
	var line detailLogicalLine
	hasLine := m.detailCursor >= 0 && m.detailCursor < len(m.detailLines)
	if hasLine {
		line = m.detailLines[m.detailCursor]
	}

	switch {
	case m.logMode == logModeNone && curr != nil && m.blameLoading && m.blameLoadingPath == curr.Path && !m.hasValidBlameCache(curr.Path):
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("Loading blame metadata...", width)))
	case m.logMode == logModeNone && curr != nil && m.blameCacheHasErrorOrSkip(curr.Path):
		msg := m.blameStatusMessage(curr.Path)
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth(msg, width)))
	case !hasLine || line.commitKind == commitKindNone:
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("(no commit for this line)", width)))
	case line.commitKind == commitKindLocal:
		rows = append(rows, m.styled(diffBlameLocalStyle, truncateToWidth("(uncommitted working-tree change)", width)))
	case !m.hasCommitLoader():
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("Commit details unavailable", width)))
	default:
		entry, ok := m.commitCache[line.commitHash]
		if !ok {
			rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth(fmt.Sprintf("Loading commit %s...", shortDisplayHash(line.commitHash)), width)))
		} else if entry.err != nil {
			errText := sanitizeBlameField(fmt.Sprintf("Failed to load commit: %v", entry.err))
			rows = append(rows, m.styled(diffDeletedStyle, truncateToWidth(errText, width)))
		} else {
			dateStr := ""
			if !entry.info.Date.IsZero() {
				dateStr = "  " + entry.info.Date.Format("2006-01-02 15:04")
			}
			authorClean := sanitizeBlameField(entry.info.AuthorName)
			header := fmt.Sprintf("%s  %s%s", shortDisplayHash(entry.info.ShortHash), authorClean, dateStr)
			if entry.info.ShortHash == "" {
				header = fmt.Sprintf("%s  %s%s", shortDisplayHash(entry.info.Hash), authorClean, dateStr)
			}
			rows = append(rows, m.styled(commitDetailHeaderStyle, truncateToWidth(header, width)))

			maxBodyLines := panelHeight - len(rows)
			if maxBodyLines > 0 {
				bodyLines := wrapCommitMessage(entry.info.Message, width, maxBodyLines)
				for _, bl := range bodyLines {
					rows = append(rows, m.styled(commitDetailBodyStyle, bl))
				}
			}
		}
	}

	for len(rows) < panelHeight {
		rows = append(rows, "")
	}
	if len(rows) > panelHeight {
		rows = rows[:panelHeight]
	}
	return strings.Join(rows, "\n")
}

func (m *AppModel) hasValidBlameCache(path string) bool {
	bEntry, ok := m.blameCache[path]
	return ok && bEntry.err == nil && !bEntry.blame.IsBinary && !bEntry.blame.Skipped
}

func (m *AppModel) blameCacheHasErrorOrSkip(path string) bool {
	bEntry, ok := m.blameCache[path]
	return ok && (bEntry.err != nil || bEntry.blame.IsBinary || bEntry.blame.Skipped)
}

func (m *AppModel) blameStatusMessage(path string) string {
	bEntry, ok := m.blameCache[path]
	if !ok {
		return ""
	}
	if bEntry.err != nil {
		return sanitizeBlameField(fmt.Sprintf("Blame unavailable: %v", bEntry.err))
	}
	if bEntry.blame.Message != "" {
		return sanitizeBlameField(bEntry.blame.Message)
	}
	if bEntry.blame.IsBinary {
		return "Binary file (blame unavailable)"
	}
	if bEntry.blame.Skipped {
		return "Blame skipped"
	}
	return ""
}

func wrapCommitMessage(msg string, width, maxLines int) []string {
	if maxLines <= 0 {
		return nil
	}
	trimmed := strings.TrimRight(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	if strings.TrimSpace(trimmed) == "" {
		return []string{"(empty commit message)"}
	}
	rawLines := strings.Split(trimmed, "\n")
	var wrapped []string
	for _, rl := range rawLines {
		clean := expandTabs(sanitizeDiffLine(rl))
		clean = strings.ReplaceAll(clean, "\r", " ")
		wrapped = append(wrapped, wrapLine(clean, width)...)
	}
	if len(wrapped) > maxLines {
		last := wrapped[maxLines-1]
		wrapped = append(wrapped[:maxLines-1], truncateToWidth(last+"…", width))
	}
	return wrapped
}

func blamePrefixWidth(showDate bool) int {
	// "<hash:7> <author:8>" or "<hash:7> <date:10> <author:8>"
	w := blameHashWidth + 1 + blameAuthorWidth
	if showDate {
		w += blameDateWidth + 1
	}
	return w
}

func blameLineNoWidth(totalLines int) int {
	if totalLines <= 0 {
		return 2
	}
	w := len(strconv.Itoa(totalLines))
	if w < 2 {
		return 2
	}
	return w
}

func blameSourceGutterTotalWidth(showDate bool, lineNoWidth int) int {
	// "<prefix> <lineno:N> │ "
	return blamePrefixWidth(showDate) + 1 + lineNoWidth + blameSepWidth
}

func (m *AppModel) formatSourceBlameMeta(bl model.BlameLine, showDate bool, lineNo, lineNoWidth int, hl rowHighlight) (string, bool) {
	return m.formatSourceBlameMetaWithQuery(bl, showDate, lineNo, lineNoWidth, hl, m.detailSearchQuery)
}

func (m *AppModel) formatSourceBlameMetaWithQuery(bl model.BlameLine, showDate bool, lineNo, lineNoWidth int, hl rowHighlight, query string) (string, bool) {
	lineNoStr := padLeftToWidth(strconv.Itoa(lineNo), lineNoWidth)
	lineNoStyle := m.styleForHighlight(blameLineNoStyle, hl)
	sepStyle := m.styleForHighlight(diffBlameSepStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	if bl.Hash == "" {
		pad := strings.Repeat(" ", blamePrefixWidth(showDate)+1)
		segs := []styledSegment{
			{text: pad, style: m.styleForHighlight(diffBlameAuthorStyle, hl), searchable: false},
			{text: lineNoStr, style: lineNoStyle, searchable: false},
			{text: blameSep, style: sepStyle, searchable: false},
		}
		return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
	}
	hashStr := padRightToWidth(sanitizeBlameField(bl.Hash), blameHashWidth)
	authorStr := padRightToWidth(sanitizeBlameField(bl.AuthorName), blameAuthorWidth)
	hashStyle := m.styleForHighlight(diffBlameHashStyle, hl)
	if hl == rowHighlightSameCommit && !m.opts.NoColor {
		hashStyle = sameCommitHashStyle
	}
	spStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	authorStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)

	segs := make([]styledSegment, 0, 8)
	segs = append(segs, styledSegment{text: hashStr, style: hashStyle, searchable: true})
	segs = append(segs, styledSegment{text: " ", style: spStyle, searchable: true})
	if showDate {
		dateText := strings.Repeat(" ", blameDateWidth)
		if !bl.Date.IsZero() {
			dateText = bl.Date.Format("2006-01-02")
		}
		segs = append(segs, styledSegment{text: dateText, style: m.styleForHighlight(diffBlameDateStyle, hl), searchable: true})
		segs = append(segs, styledSegment{text: " ", style: spStyle, searchable: true})
	}
	segs = append(segs,
		styledSegment{text: authorStr, style: authorStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: false},
		styledSegment{text: lineNoStr, style: lineNoStyle, searchable: false},
		styledSegment{text: blameSep, style: sepStyle, searchable: false},
	)
	return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
}

func (m *AppModel) formatSourceBlameLocalWithQuery(showDate bool, lineNo, lineNoWidth int, hl rowHighlight, query string) (string, bool) {
	label := padRightToWidth(blameLocalLabel, blamePrefixWidth(showDate))
	lineNoStr := padLeftToWidth(strconv.Itoa(lineNo), lineNoWidth)
	localStyle := m.styleForHighlight(diffBlameLocalStyle, hl)
	lineNoStyle := m.styleForHighlight(blameLineNoStyle, hl)
	sepStyle := m.styleForHighlight(diffBlameSepStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)
	segs := []styledSegment{
		{text: label, style: localStyle, searchable: true},
		{text: " ", style: localStyle, searchable: false},
		{text: lineNoStr, style: lineNoStyle, searchable: false},
		{text: blameSep, style: sepStyle, searchable: false},
	}
	return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
}

func (m *AppModel) formatSourceBlameBlank(showDate bool, lineNoWidth int, hl rowHighlight) string {
	pad := strings.Repeat(" ", blamePrefixWidth(showDate)+1+lineNoWidth)
	return m.styled(m.styleForHighlight(diffBlameAuthorStyle, hl), pad) + m.styled(m.styleForHighlight(diffBlameSepStyle, hl), blameSep)
}
