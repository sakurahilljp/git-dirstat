package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type diffLineKind int

const (
	diffLineContext diffLineKind = iota
	diffLineAdded
	diffLineDeleted
	diffLineHunkHeader
	diffLineFileHeader
	diffLineMeta
)

func parseDiffLogicalLines(rawLines []string, blameData model.FileBlame, hasBlame bool) (cleanLines []string, kinds []diffLineKind, logical []detailLogicalLine) {
	cleanLines = make([]string, len(rawLines))
	kinds = make([]diffLineKind, len(rawLines))
	logical = make([]detailLogicalLine, len(rawLines))

	inHunk := false
	oldLine := 0
	newLine := 0
	for i, raw := range rawLines {
		clean := sanitizeDiffLine(raw)
		cleanLines[i] = clean
		if strings.HasPrefix(clean, "diff --git ") {
			inHunk = false
			oldLine = 0
			newLine = 0
		}
		kind := classifyDiffLineInHunk(clean, inHunk)
		kinds[i] = kind
		if kind == diffLineHunkHeader {
			inHunk = true
			if o, n, ok := parseHunkHeader(clean); ok {
				oldLine = o
				newLine = n
			} else {
				oldLine = 0
				newLine = 0
			}
		}

		switch kind {
		case diffLineHunkHeader:
			logical[i] = detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
		case diffLineContext:
			if i == len(rawLines)-1 && clean == "" {
				// Trailing empty element produced by splitting a diff ending in '\n';
				// do not treat it as a real source line during line-number sync.
				kinds[i] = diffLineMeta
				logical[i] = detailLogicalLine{diffKind: diffLineMeta}
				continue
			}
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
			if hasBlame {
				if idx := oldLine - 1; idx >= 0 && idx < len(blameData.OldLines) && blameData.OldLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.OldLines[idx].FullHash
				}
			}
			logical[i] = line
			oldLine++
			newLine++
		case diffLineDeleted:
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
			if hasBlame {
				if idx := oldLine - 1; idx >= 0 && idx < len(blameData.OldLines) && blameData.OldLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.OldLines[idx].FullHash
				}
			}
			logical[i] = line
			oldLine++
		case diffLineAdded:
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: 0,
				newLineNo: newLine,
			}
			if hasBlame {
				if blameData.IsWorkingTree {
					line.commitKind = commitKindLocal
				} else if idx := newLine - 1; idx >= 0 && idx < len(blameData.NewLines) && blameData.NewLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.NewLines[idx].FullHash
				}
			}
			logical[i] = line
			newLine++
		default:
			logical[i] = detailLogicalLine{diffKind: kind}
		}
	}

	return cleanLines, kinds, logical
}

func (m *AppModel) setDetailDiffContent(path string, entry diffCacheEntry, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil
	m.activeDiffSignals = model.SignalCounts{}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load diff: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}
	if entry.patch.Diff == "" {
		var rows []string
		msg := entry.patch.Message
		if msg == "" {
			msg = "No diff available"
		}
		for _, wrapped := range wrapLine(sanitizeBlameField(msg), width) {
			rows = append(rows, m.styled(diffMetaStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	var blameData model.FileBlame
	hasBlame := false
	if bEntry, ok := m.blameCache[path]; ok && bEntry.err == nil && !bEntry.blame.IsBinary && !bEntry.blame.Skipped {
		blameData = bEntry.blame
		hasBlame = true
	}

	rawLines := strings.Split(entry.patch.Diff, "\n")
	// Pre-compute logical line metadata & clamp cursor before rendering bold/marker.
	cleanLines, kinds, logicalLines := parseDiffLogicalLines(rawLines, blameData, hasBlame)
	m.detailLines = logicalLines
	rowStarts := make([]int, len(rawLines))
	rowEnds := make([]int, len(rawLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds

	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery
	expandedLines := make([]string, len(cleanLines))
	totalRows := 0
	for i, clean := range cleanLines {
		expanded := expandTabs(clean)
		expandedLines[i] = expanded
		rowStarts[i] = totalRows
		totalRows += wrappedRowCount(expanded, bodyWidth)
		rowEnds[i] = totalRows
		if !sq.empty() && sq.matches(expanded) {
			m.detailSearchMatches = append(m.detailSearchMatches, i)
		}
	}
	lineSignalSpans, signalCounts := buildSignalLineData(expandedLines, kinds)
	m.activeDiffSignals = signalCounts
	for i := range lineSignalSpans {
		if len(lineSignalSpans[i]) > 0 {
			m.detailLines[i].hasSignal = true
		}
	}

	logicalEnd := totalRows
	var truncRows []string
	if entry.patch.Truncated && entry.patch.Message != "" {
		for _, wrapped := range wrapLine(sanitizeBlameField(entry.patch.Message), bodyWidth) {
			prefix := m.cursorPrefixForLine(rowHighlightNone, false)
			truncRows = append(truncRows, prefix+m.styled(diffMetaStyle, wrapped))
		}
		totalRows += len(truncRows)
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, min(bottom, logicalEnd))
		for i := first; i < last; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			style := m.styleForHighlight(m.styleForDiffLine(kinds[i]), hl)
			matchStyle := m.searchMatchStyleForHighlight(hl)
			expanded := expandedLines[i]
			spans := findCaseInsensitiveRuneSpans(expanded, searchQuery)
			sigSpans := lineSignalSpans[i]
			wrappedLines, wrappedSpans, wrappedSignals := wrapLineWithSpansAndSignals(expanded, bodyWidth, spans, sigSpans)
			lineStart := rowStarts[i]
			for wi, wrapped := range wrappedLines {
				rowIdx := lineStart + wi
				if rowIdx < top || rowIdx >= bottom {
					continue
				}
				prefix := m.cursorPrefixForLine(hl, wi == 0)
				var wSig []model.SignalSpan
				if wi < len(wrappedSignals) {
					wSig = wrappedSignals[wi]
				}
				row := prefix + m.renderTextWithSearchAndSignals(wrapped, style, matchStyle, hl, wrappedSpans[wi], wSig)
				rows = append(rows, m.padHighlightedRow(row, width, hl))
			}
		}
		if len(truncRows) > 0 && bottom > logicalEnd {
			tStart := max(0, top-logicalEnd)
			tEnd := min(len(truncRows), bottom-logicalEnd)
			if tStart < tEnd {
				rows = append(rows, truncRows[tStart:tEnd]...)
			}
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func classifyDiffLine(line string) diffLineKind {
	return classifyDiffLineInHunk(line, false)
}

func classifyDiffLineInHunk(line string, inHunk bool) diffLineKind {
	if !inHunk {
		switch {
		case strings.HasPrefix(line, "diff --git "),
			strings.HasPrefix(line, "index "),
			strings.HasPrefix(line, "new file mode "),
			strings.HasPrefix(line, "deleted file mode "),
			strings.HasPrefix(line, "similarity index "),
			strings.HasPrefix(line, "rename from "),
			strings.HasPrefix(line, "rename to "),
			strings.HasPrefix(line, "--- "),
			strings.HasPrefix(line, "+++ "):
			return diffLineFileHeader
		}
	}
	switch {
	case strings.HasPrefix(line, "@@ ") || line == "@@":
		return diffLineHunkHeader
	case strings.HasPrefix(line, "+"):
		return diffLineAdded
	case strings.HasPrefix(line, "-"):
		return diffLineDeleted
	case strings.HasPrefix(line, `\ `):
		return diffLineMeta
	default:
		return diffLineContext
	}
}

func (m *AppModel) styleForDiffLine(kind diffLineKind) lipgloss.Style {
	switch kind {
	case diffLineFileHeader:
		return diffFileHeaderStyle
	case diffLineHunkHeader:
		return diffHunkHeaderStyle
	case diffLineAdded:
		return diffAddedStyle
	case diffLineDeleted:
		return diffDeletedStyle
	case diffLineMeta:
		return diffMetaStyle
	default:
		return diffContextStyle
	}
}

var hunkHeaderPattern = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parseHunkHeader(line string) (oldStart, newStart int, ok bool) {
	m := hunkHeaderPattern.FindStringSubmatch(line)
	if len(m) != 3 {
		return 0, 0, false
	}
	o, err1 := strconv.Atoi(m[1])
	n, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return o, n, true
}
