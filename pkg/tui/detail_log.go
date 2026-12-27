package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func (m *AppModel) renderLogOnelineContent(curr *model.TreeNode, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, false)
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading log..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load log: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	commits := entry.log.Entries
	if len(commits) == 0 {
		msg := entry.log.Message
		if msg == "" {
			msg = "No commits found for this path"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  "+sanitizeBlameField(msg)))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	m.detailLines = make([]detailLogicalLine, len(commits))
	m.detailLineRowStart = make([]int, len(commits))
	m.detailLineRowEnd = make([]int, len(commits))
	searchQuery := m.detailSearchQuery
	sq := compileSearchQuery(searchQuery)
	for i, c := range commits {
		if c.Hash != "" {
			m.detailLines[i] = detailLogicalLine{commitKind: commitKindCommit, commitHash: c.Hash}
		}
		m.detailLineRowStart[i] = i
		m.detailLineRowEnd[i] = i + 1
		if !sq.empty() && sq.matches(logOnelineSearchText(c)) {
			m.detailSearchMatches = append(m.detailSearchMatches, i)
		}
	}
	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	totalRows := len(commits)
	truncRow := ""
	if entry.log.Truncated {
		note := fmt.Sprintf("... (showing latest %d commits)", len(commits))
		truncRow = m.cursorPrefixForLine(rowHighlightNone, false) + m.styled(diffMetaStyle, truncateToWidth(note, bodyWidth))
		totalRows++
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		commitEnd := min(bottom, len(commits))
		for i := top; i < commitEnd; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			prefix := m.cursorPrefixForLine(hl, true)
			rendered := m.renderLogOnelineRowWithQuery(commits[i], bodyWidth, hl, searchQuery)
			rows = append(rows, m.padHighlightedRow(prefix+rendered, width, hl))
		}
		if truncRow != "" && bottom > len(commits) {
			rows = append(rows, truncRow)
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func logOnelineSearchText(c model.LogEntry) string {
	shortHash := c.ShortHash
	if shortHash == "" {
		shortHash = shortDisplayHash(c.Hash)
	}
	hashStr := padRightToWidth(sanitizeBlameField(shortHash), blameHashWidth)
	dateStr := strings.Repeat(" ", blameDateWidth)
	if !c.Date.IsZero() {
		dateStr = c.Date.Format("2006-01-02")
	}
	authorStr := padRightToWidth(sanitizeBlameField(c.AuthorName), blameAuthorWidth)
	subjectStr := sanitizeBlameField(c.Subject)
	if subjectStr == "" {
		subjectStr = "(no subject)"
	}
	return fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
}

func (m *AppModel) formatLogOnelineRow(c model.LogEntry, width int, hl rowHighlight) (string, bool) {
	return m.formatLogOnelineRowWithQuery(c, width, hl, m.detailSearchQuery)
}

func (m *AppModel) renderLogOnelineRowWithQuery(c model.LogEntry, width int, hl rowHighlight, query string) string {
	rendered, _ := m.formatLogOnelineRowInternal(c, width, hl, query, false)
	return rendered
}

func (m *AppModel) formatLogOnelineRowWithQuery(c model.LogEntry, width int, hl rowHighlight, query string) (string, bool) {
	return m.formatLogOnelineRowInternal(c, width, hl, query, true)
}

func (m *AppModel) formatLogOnelineRowInternal(c model.LogEntry, width int, hl rowHighlight, query string, checkFullMatch bool) (string, bool) {
	shortHash := c.ShortHash
	if shortHash == "" {
		shortHash = shortDisplayHash(c.Hash)
	}
	hashStr := padRightToWidth(sanitizeBlameField(shortHash), blameHashWidth)
	dateStr := strings.Repeat(" ", blameDateWidth)
	if !c.Date.IsZero() {
		dateStr = c.Date.Format("2006-01-02")
	}
	authorStr := padRightToWidth(sanitizeBlameField(c.AuthorName), blameAuthorWidth)
	subjectStr := sanitizeBlameField(c.Subject)
	if subjectStr == "" {
		subjectStr = "(no subject)"
	}

	hashStyle := m.styleForHighlight(diffBlameHashStyle, hl)
	spStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	dateStyle := m.styleForHighlight(diffBlameDateStyle, hl)
	authorStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	metaPlainWidth := blameHashWidth + 1 + blameDateWidth + 1 + blameAuthorWidth + 1
	if width <= metaPlainWidth {
		plain := fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
		visible := truncateToWidth(plain, width)
		baseStyle := m.styleForHighlight(diffContextStyle, hl)
		if visible != plain && strings.HasSuffix(visible, "…") {
			prefixText := strings.TrimSuffix(visible, "…")
			segs := []styledSegment{
				{text: prefixText, style: baseStyle, searchable: true},
				{text: "…", style: baseStyle, searchable: false},
			}
			rendered, visMatched := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
			matched := visMatched
			if checkFullMatch && !matched {
				matched = len(findCaseInsensitiveRuneSpans(plain, query)) > 0
			}
			return rendered, matched
		}
		spans := findCaseInsensitiveRuneSpans(visible, query)
		matched := len(spans) > 0
		if checkFullMatch && !matched {
			matched = len(findCaseInsensitiveRuneSpans(plain, query)) > 0
		}
		return renderTextWithSpans(visible, baseStyle, matchStyle, spans, m.opts.NoColor), matched
	}

	availSubject := width - metaPlainWidth
	subjTrunc := truncateToWidth(subjectStr, availSubject)
	subjStyle := m.styleForHighlight(diffContextStyle, hl)
	segs := make([]styledSegment, 0, 8)
	segs = append(segs,
		styledSegment{text: hashStr, style: hashStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: dateStr, style: dateStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: authorStr, style: authorStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
	)
	if subjTrunc != subjectStr && strings.HasSuffix(subjTrunc, "…") {
		segs = append(segs,
			styledSegment{text: strings.TrimSuffix(subjTrunc, "…"), style: subjStyle, searchable: true},
			styledSegment{text: "…", style: subjStyle, searchable: false},
		)
	} else {
		segs = append(segs, styledSegment{text: subjTrunc, style: subjStyle, searchable: true})
	}
	rendered, segMatched := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
	matched := segMatched
	if checkFullMatch && !matched && subjTrunc != subjectStr {
		fullPlain := fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
		matched = len(findCaseInsensitiveRuneSpans(fullPlain, query)) > 0
	}
	return rendered, matched
}

type logDetailEntry struct {
	text         string
	style        lipgloss.Style
	isSeparator  bool
	isStats      bool
	filesChanged int
	fileWord     string
	added        int
	deleted      int
}

func buildLogDetailEntries(commits []model.LogEntry, bodyWidth int) []logDetailEntry {
	var logicalLines []logDetailEntry
	sepLine := strings.Repeat("─", bodyWidth)

	for ci, c := range commits {
		if ci > 0 {
			logicalLines = append(logicalLines, logDetailEntry{text: sepLine, style: commitDetailSepStyle, isSeparator: true})
		}

		headerText := sanitizeBlameField(c.Hash)
		if !c.Date.IsZero() {
			headerText += "  " + c.Date.Format("2006-01-02 15:04")
		}
		logicalLines = append(logicalLines, logDetailEntry{text: headerText, style: commitDetailHeaderStyle})

		authorText := "Author: " + sanitizeBlameField(c.AuthorName)
		if strings.TrimSpace(c.AuthorEmail) != "" {
			authorText += " <" + sanitizeBlameField(c.AuthorEmail) + ">"
		}
		logicalLines = append(logicalLines, logDetailEntry{text: authorText, style: commitDetailMetaStyle})

		if c.StatsLoaded {
			fileWord := "files"
			if c.FilesChanged == 1 {
				fileWord = "file"
			}
			plainStats := fmt.Sprintf("Stats: %d %s changed, +%d / -%d", c.FilesChanged, fileWord, c.Added, c.Deleted)
			if lipgloss.Width(plainStats) <= bodyWidth {
				logicalLines = append(logicalLines, logDetailEntry{
					text:         plainStats,
					style:        commitDetailMetaStyle,
					isStats:      true,
					filesChanged: c.FilesChanged,
					fileWord:     fileWord,
					added:        c.Added,
					deleted:      c.Deleted,
				})
			} else {
				logicalLines = append(logicalLines, logDetailEntry{text: plainStats, style: commitDetailMetaStyle})
			}
		}

		logicalLines = append(logicalLines, logDetailEntry{text: "", style: commitDetailBodyStyle})

		normalizedMsg := strings.ReplaceAll(strings.ReplaceAll(c.Message, "\r\n", "\n"), "\r", "\n")
		trimmed := strings.TrimRight(normalizedMsg, "\n")
		if strings.TrimSpace(trimmed) == "" {
			logicalLines = append(logicalLines, logDetailEntry{text: "(empty commit message)", style: commitDetailMetaStyle})
		} else {
			for _, rl := range strings.Split(trimmed, "\n") {
				clean := expandTabs(sanitizeDiffLine(rl))
				logicalLines = append(logicalLines, logDetailEntry{text: clean, style: commitDetailBodyStyle})
			}
		}
	}

	return logicalLines
}

func (m *AppModel) renderLogDetailLogicalLine(lr logDetailEntry, hl rowHighlight, bodyWidth, width, lineStart, top, bottom int, searchQuery string) []string {
	matchStyle := m.searchMatchStyleForHighlight(hl)
	switch {
	case lr.isSeparator:
		prefix := m.cursorPrefixForLine(hl, true)
		rendered := m.styled(m.styleForHighlight(lr.style, hl), lr.text)
		return []string{m.padHighlightedRow(prefix+rendered, width, hl)}
	case lr.isStats:
		metaStyle := m.styleForHighlight(commitDetailMetaStyle, hl)
		addStyle := m.styleForHighlight(diffAddedStyle, hl)
		delStyle := m.styleForHighlight(diffDeletedStyle, hl)
		segs := []styledSegment{
			{text: fmt.Sprintf("Stats: %d %s changed, ", lr.filesChanged, lr.fileWord), style: metaStyle, searchable: true},
			{text: fmt.Sprintf("+%d", lr.added), style: addStyle, searchable: true},
			{text: " / ", style: metaStyle, searchable: true},
			{text: fmt.Sprintf("-%d", lr.deleted), style: delStyle, searchable: true},
		}
		rendered, _ := renderSegmentsWithSearch(segs, matchStyle, searchQuery, m.opts.NoColor)
		prefix := m.cursorPrefixForLine(hl, true)
		return []string{m.padHighlightedRow(prefix+rendered, width, hl)}
	default:
		spans := findCaseInsensitiveRuneSpans(lr.text, searchQuery)
		wrappedLines, wrappedSpans := wrapLineWithSpans(lr.text, bodyWidth, spans)
		baseStyle := m.styleForHighlight(lr.style, hl)
		var out []string
		for wi, wrapped := range wrappedLines {
			rowIdx := lineStart + wi
			if rowIdx < top || rowIdx >= bottom {
				continue
			}
			prefix := m.cursorPrefixForLine(hl, wi == 0)
			rendered := renderTextWithSpans(wrapped, baseStyle, matchStyle, wrappedSpans[wi], m.opts.NoColor)
			out = append(out, m.padHighlightedRow(prefix+rendered, width, hl))
		}
		return out
	}
}

func (m *AppModel) renderLogDetailContent(curr *model.TreeNode, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, true)
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading detailed log..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load log: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	commits := entry.log.Entries
	if len(commits) == 0 {
		msg := entry.log.Message
		if msg == "" {
			msg = "No commits found for this path"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  "+sanitizeBlameField(msg)))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	logicalLines := buildLogDetailEntries(commits, bodyWidth)
	m.detailLines = make([]detailLogicalLine, len(logicalLines))
	rowStarts := make([]int, len(logicalLines))
	rowEnds := make([]int, len(logicalLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds
	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery

	// Attach commitHash to each non-separator logical line, compute row spans,
	// and collect search matches without rendering lipgloss styles.
	commitIdx := 0
	totalRows := 0
	for i, lr := range logicalLines {
		rowStarts[i] = totalRows
		switch {
		case lr.isSeparator:
			commitIdx++
			totalRows++
		case lr.isStats:
			if commitIdx < len(commits) && commits[commitIdx].Hash != "" {
				m.detailLines[i] = detailLogicalLine{
					commitKind: commitKindCommit,
					commitHash: commits[commitIdx].Hash,
				}
			}
			if !sq.empty() && sq.matches(lr.text) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
			totalRows++
		default:
			if commitIdx < len(commits) && commits[commitIdx].Hash != "" {
				m.detailLines[i] = detailLogicalLine{
					commitKind: commitKindCommit,
					commitHash: commits[commitIdx].Hash,
				}
			}
			if !sq.empty() && sq.matches(lr.text) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
			totalRows += wrappedRowCount(lr.text, bodyWidth)
		}
		rowEnds[i] = totalRows
	}
	m.clampDetailCursor()

	logicalEnd := totalRows
	truncRow := ""
	if entry.log.Truncated {
		note := fmt.Sprintf("... (showing latest %d commits)", len(commits))
		truncRow = m.cursorPrefixForLine(rowHighlightNone, false) + m.styled(diffMetaStyle, truncateToWidth(note, bodyWidth))
		totalRows++
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, min(bottom, logicalEnd))
		for i := first; i < last; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			rows = append(rows, m.renderLogDetailLogicalLine(logicalLines[i], hl, bodyWidth, width, rowStarts[i], top, bottom, searchQuery)...)
		}
		if truncRow != "" && bottom > logicalEnd {
			rows = append(rows, truncRow)
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}
