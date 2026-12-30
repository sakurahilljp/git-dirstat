package tui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func (m *AppModel) styled(s lipgloss.Style, text string) string {
	if m.opts.NoColor {
		return text
	}
	return s.Render(text)
}

func (m *AppModel) diffStatStyle(added bool, count int, base lipgloss.Style) lipgloss.Style {
	if count <= 0 {
		return base
	}
	if added {
		return addedStyle
	}
	return deletedStyle
}

func (m *AppModel) diffStatSegments(added, deleted int, sep string, base lipgloss.Style) []styledSegment {
	return []styledSegment{
		{text: fmt.Sprintf("+%d", added), style: m.diffStatStyle(true, added, base)},
		{text: sep, style: base},
		{text: fmt.Sprintf("-%d", deleted), style: m.diffStatStyle(false, deleted, base)},
	}
}

func (m *AppModel) netStatStyle(net int, base lipgloss.Style) lipgloss.Style {
	if net > 0 {
		return addedStyle
	}
	if net < 0 {
		return deletedStyle
	}
	return base
}

func (m *AppModel) appendTreeDiffStatSegments(segs []styledSegment, added, deleted int, neutral lipgloss.Style, hl rowHighlight) []styledSegment {
	addStyle := neutral
	if added > 0 {
		addStyle = m.styleForHighlight(addedStyle, hl)
	}
	delStyle := neutral
	if deleted > 0 {
		delStyle = m.styleForHighlight(deletedStyle, hl)
	}
	return append(segs,
		styledSegment{text: fmt.Sprintf("+%d", added), style: addStyle},
		styledSegment{text: "/", style: neutral},
		styledSegment{text: fmt.Sprintf("-%d", deleted), style: delStyle},
	)
}

func (m *AppModel) renderTreeRowSegments(segs []styledSegment, isCursor bool) string {
	var b strings.Builder
	if isCursor {
		b.WriteString(m.styled(cursorStyle, "> "))
	} else {
		b.WriteString("  ")
	}
	for _, seg := range segs {
		if seg.text == "" {
			continue
		}
		b.WriteString(m.styled(seg.style, seg.text))
	}
	return b.String()
}

func (m *AppModel) headerStatsSegments(prefix string, sum model.Summary) []styledSegment {
	segs := []styledSegment{
		{text: fmt.Sprintf("%s  |  Files: %d  Added: ", prefix, sum.TotalFiles), style: headerInfoStyle},
		{text: fmt.Sprintf("+%d", sum.TotalAdded), style: m.diffStatStyle(true, sum.TotalAdded, headerInfoStyle)},
		{text: "  Deleted: ", style: headerInfoStyle},
		{text: fmt.Sprintf("-%d", sum.TotalDeleted), style: m.diffStatStyle(false, sum.TotalDeleted, headerInfoStyle)},
		{text: "  Net: ", style: headerInfoStyle},
		{text: fmt.Sprintf("%+d", sum.Net), style: m.netStatStyle(sum.Net, headerInfoStyle)},
	}
	return segs
}

func (m *AppModel) paneBoxStyle(focused bool) lipgloss.Style {
	if m.opts.NoColor {
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			Padding(0, 1)
	}
	if focused {
		return focusedPaneStyle
	}
	return paneStyle
}

func (m *AppModel) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "Initializing git-dirstat TUI..."
	}

	// Modal Overlays (Help / Release Summary Dashboard)
	if m.showHelp {
		return m.renderHelpOverlay()
	}
	if m.showSummary && m.drill == nil {
		return m.renderSummaryOverlay()
	}

	if m.drill != nil {
		return m.renderDrillView()
	}
	if m.leftMode == leftPaneCommits {
		return m.renderCommitListView()
	}

	// 1. Header
	header := m.renderHeader()

	// 2. Main Content (2 Panes)
	mainContent := m.renderMainPanes()

	// 3. Footer / Status bar
	footer := m.renderFooter()

	return lipgloss.JoinVertical(lipgloss.Left, header, mainContent, footer)
}

func (m *AppModel) renderHeader() string {
	title := m.styled(titleStyle, "git-dirstat TUI")
	target := "."
	var sum model.Summary
	if m.report != nil {
		if m.report.Target != "" {
			target = sanitizeBlameField(m.report.Target)
		}
		sum = m.report.Summary
	}

	rangeLabel := strings.TrimSpace(sanitizeBlameField(m.opts.RangeLabel))
	availWidth := 0
	if m.width > 0 {
		availWidth = m.width - lipgloss.Width(title) - 2
		if availWidth <= 0 {
			return title + "\n"
		}
	}

	var info string
	if rangeLabel == "" {
		statsSegs := m.headerStatsSegments("Target: "+target, sum)
		info = renderTruncatedSegments(statsSegs, availWidth, m.opts.NoColor)
	} else {
		rangeText := "Range: " + rangeLabel
		if availWidth > 0 && lipgloss.Width(rangeText) >= availWidth {
			info = m.styled(headerRangeStyle, truncateToWidth(rangeText, availWidth))
		} else {
			statsAvail := 0
			if availWidth > 0 {
				statsAvail = availWidth - lipgloss.Width(rangeText)
			}
			statsSegs := m.headerStatsSegments("  |  Target: "+target, sum)
			info = m.styled(headerRangeStyle, rangeText) + renderTruncatedSegments(statsSegs, statsAvail, m.opts.NoColor)
		}
	}

	return lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", info) + "\n"
}

func (m *AppModel) renderMainPanes() string {
	contentHeight, leftWidth, rightWidth, rightInnerWidth := m.paneDimensions()

	// Two pane layout: Left = Tree, Right = File Details / Diff
	// If width is tight, tree gets full width
	if m.width < minTwoPaneWidth {
		treeContent := m.renderTreePane(max(1, leftWidth-4), contentHeight)
		return m.paneBoxStyle(true).Width(leftWidth).Height(contentHeight).Render(treeContent)
	}

	treeContent := m.renderTreePane(leftWidth-4, contentHeight)
	detailContent := m.renderDetailPane(rightInnerWidth, contentHeight)

	leftPane := m.paneBoxStyle(m.focus == focusTree).Width(leftWidth).Height(contentHeight).Render(treeContent)
	rightPane := m.paneBoxStyle(m.focus == focusDetail).Width(rightWidth).Height(contentHeight).Render(detailContent)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}

func (m *AppModel) renderTreePane(width, height int) string {
	var lines []string
	titleText := "Directory Tree"
	if m.authorFilterKey != "" {
		titleText += " [Author: " + sanitizeBlameField(m.authorFilterName) + "]"
	}
	if m.threshold != thresholdOff {
		titleText += fmt.Sprintf(" [%s: %d hidden]", m.threshold.Label(), m.thresholdHiddenFiles)
	}
	if m.isSignalOnly() {
		if m.signalLoading {
			titleText += " [Signals: scanning...]"
		} else if m.signalErr != nil {
			titleText += " [Signals: error]"
		} else {
			titleText += fmt.Sprintf(" [Signals: only, %d hidden]", m.signalHiddenFiles)
		}
	}
	title := m.styled(paneTitleStyle, truncateToWidth(titleText, width))
	lines = append(lines, title)

	if len(m.visibleNodes) == 0 {
		if m.isSignalOnly() && m.signalLoaded && m.signalErr == nil {
			header := "  (No added signal keywords found)"
			if m.filterQuery != "" || m.authorFilterKey != "" || m.threshold != thresholdOff {
				header = "  (No matching files have added signal keywords)"
			}
			lines = append(lines, wrapLine(header, width)...)
			lines = append(lines, wrapLine("  Press [!] to cycle or [Esc] to show all", width)...)
			return strings.Join(lines, "\n")
		}
		if m.threshold != thresholdOff {
			header := fmt.Sprintf("  (No files meet threshold %s)", m.threshold.Label())
			hint := "  Press [t] to cycle or [Esc] to clear"
			if m.filterQuery != "" || m.authorFilterKey != "" {
				header = fmt.Sprintf("  (No matching files meet threshold %s)", m.threshold.Label())
			}
			lines = append(lines, wrapLine(header, width)...)
			lines = append(lines, wrapLine(hint, width)...)
			return strings.Join(lines, "\n")
		}
		lines = append(lines, "  (No matching directories or files)")
		return strings.Join(lines, "\n")
	}

	endIdx := m.scrollOffset + height - 2
	if endIdx > len(m.visibleNodes) {
		endIdx = len(m.visibleNodes)
	}

	var totalChanges int
	if m.report != nil {
		totalChanges = m.report.Summary.TotalAdded + m.report.Summary.TotalDeleted
	}

	for i := m.scrollOffset; i < endIdx; i++ {
		fn := m.visibleNodes[i]
		n := fn.node

		icon := "  "
		if n.IsDir {
			if n.Expanded {
				icon = "▼ "
			} else {
				icon = "▶ "
			}
		}

		isCursor := i == m.cursor
		neutral := lipgloss.Style{}
		hl := rowHighlightNone
		if isCursor {
			neutral = cursorStyle
			hl = rowHighlightCurrent
		}

		nameStyle := fileStyle
		if n.IsDir {
			nameStyle = dirStyle
		}

		segs := make([]styledSegment, 0, 17)
		segs = append(segs, styledSegment{text: fn.prefix + icon, style: neutral})
		if !n.IsDir {
			if badgeSegs := m.statusBadgeSegments(n.Status, n.IsBinary, hl); len(badgeSegs) > 0 {
				segs = append(segs, badgeSegs...)
				segs = append(segs, styledSegment{text: " ", style: neutral})
			}
		}
		segs = append(segs,
			styledSegment{text: sanitizeBlameField(n.Name), style: m.styleForHighlight(nameStyle, hl)},
			styledSegment{text: fmt.Sprintf(" (%d files, ", n.Files), style: neutral},
		)
		segs = m.appendTreeDiffStatSegments(segs, n.Added, n.Deleted, neutral, hl)

		if m.opts.ShowPercent {
			segs = append(segs, styledSegment{text: fmt.Sprintf(" %.1f%%", n.Percent), style: neutral})
		}
		if m.opts.ShowGraph && totalChanges > 0 {
			barLen := int(math.Round(float64(n.Added+n.Deleted) / float64(totalChanges) * 10))
			if barLen == 0 && (n.Added+n.Deleted) > 0 {
				barLen = 1
			}
			segs = append(segs, styledSegment{text: " " + strings.Repeat("■", barLen), style: neutral})
		}
		segs = append(segs, styledSegment{text: ")", style: neutral})

		if m.isRiskActive() {
			if r, ok := m.nodeRisk(n); ok {
				if badge := r.Level.Badge(); badge != "" {
					segs = append(segs,
						styledSegment{text: " ", style: neutral},
						styledSegment{text: badge, style: m.styleForHighlight(m.styleForRiskLevel(r.Level), hl)},
					)
				}
				if m.riskMode == riskModeFull {
					segs = append(segs,
						styledSegment{text: " ", style: neutral},
						styledSegment{text: fmt.Sprintf("%dc/%da", r.Commits, r.Authors), style: m.styleForHighlight(riskMetricStyle, hl)},
					)
				}
			}
		}

		if m.isSignalActive() {
			if sc, ok := m.nodeSignals(n); ok {
				if sigSegs := m.signalBadgeSegments(sc, hl); len(sigSegs) > 0 {
					segs = append(segs, styledSegment{text: " ", style: neutral})
					segs = append(segs, sigSegs...)
				}
			}
		}

		lines = append(lines, m.renderTreeRowSegments(segs, isCursor))
	}

	return strings.Join(lines, "\n")
}

func (m *AppModel) renderDetailPane(width, height int) string {
	var lines []string
	curr := m.currentNode()

	headerTitle := m.detailHeaderTitle(curr, width)
	lines = append(lines, m.styled(detailHeaderStyle, headerTitle))

	if curr == nil {
		lines = append(lines, "  (Select an entry to view details)")
		return strings.Join(lines, "\n")
	}

	lines = append(lines, truncateToWidth(fmt.Sprintf("Path: %s", sanitizeBlameField(curr.Path)), width))
	if curr.IsDir {
		segs := []styledSegment{
			{text: fmt.Sprintf("Files: %d  |  Net: ", curr.Files)},
			{text: fmt.Sprintf("%+d", curr.Net), style: m.netStatStyle(curr.Net, lipgloss.Style{})},
		}
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
	} else {
		segs := make([]styledSegment, 0, 10)
		if badgeSegs := m.statusBadgeSegments(curr.Status, curr.IsBinary, rowHighlightNone); len(badgeSegs) > 0 {
			segs = append(segs, badgeSegs...)
			segs = append(segs, styledSegment{text: "  "})
		}
		segs = append(segs, styledSegment{text: "Diff: "})
		segs = append(segs, m.diffStatSegments(curr.Added, curr.Deleted, " / ", lipgloss.Style{})...)
		segs = append(segs,
			styledSegment{text: "  |  Net: "},
			styledSegment{text: fmt.Sprintf("%+d", curr.Net), style: m.netStatStyle(curr.Net, lipgloss.Style{})},
		)
		if m.isDiffViewActive() && m.activeDiffSignals.Total > 0 {
			segs = append(segs, m.signalSummarySegments(m.activeDiffSignals)...)
		}
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
	}
	if m.showRiskHeaderLineForHeight(height) {
		lines = append(lines, m.renderRiskHeaderLine(curr, width))
	}
	lines = append(lines, strings.Repeat("─", width))

	if m.logMode != logModeNone && m.hasLogLoader() {
		lines = append(lines, m.renderDetailViewportAndPanel(width, height)...)
		return strings.Join(lines, "\n")
	}

	if curr.IsDir {
		if len(curr.FileDiffs) == 0 {
			var topFiles []rankedRiskFile
			if m.isRiskActive() {
				topFiles = m.collectTopRiskFiles(curr)
			}
			if len(topFiles) == 0 {
				if len(lines) < height {
					lines = append(lines, truncateToWidth("  (No direct files in this directory)", width))
				}
			} else if len(lines) < height-1 {
				lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("Top Risk Files:", width)))
				for i, f := range topFiles {
					remaining := height - len(lines)
					if remaining <= 0 {
						break
					}
					if remaining == 1 && i < len(topFiles)-1 {
						lines = append(lines, truncateToWidth("  ... (more files truncated)", width))
						break
					}
					lines = append(lines, m.renderDirectoryRiskFileRow(f.diff, f.risk, curr.Path, width))
				}
			}
		} else {
			diffs := make([]model.FileDiff, len(curr.FileDiffs))
			copy(diffs, curr.FileDiffs)
			m.sortFileDiffsForDetail(diffs)
			for i, f := range diffs {
				remaining := height - len(lines)
				if remaining <= 0 {
					break
				}
				if remaining == 1 && i < len(diffs)-1 {
					lines = append(lines, truncateToWidth("  ... (more files truncated)", width))
					break
				}
				if m.isRiskActive() && m.riskReport != nil {
					r, _ := m.fileRiskByPath(f.Path)
					lines = append(lines, m.renderDirectoryRiskFileRow(f, r, "", width))
				} else {
					segs := make([]styledSegment, 0, 9)
					segs = append(segs, styledSegment{text: "• "})
					if badgeSegs := m.statusBadgeSegments(f.Status, f.IsBinary, rowHighlightNone); len(badgeSegs) > 0 {
						segs = append(segs, badgeSegs...)
						segs = append(segs, styledSegment{text: " "})
					}
					segs = append(segs, styledSegment{text: fmt.Sprintf("%s (", sanitizeBlameField(f.Path))})
					segs = append(segs, m.diffStatSegments(f.Added, f.Deleted, " / ", lipgloss.Style{})...)
					segs = append(segs, styledSegment{text: ")"})
					lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
				}
			}
		}
		return strings.Join(lines, "\n")
	}

	// File selected
	if m.opts.DiffLoader == nil {
		segs := make([]styledSegment, 0, 4)
		segs = append(segs, styledSegment{text: "  File diff: "})
		segs = append(segs, m.diffStatSegments(curr.Added, curr.Deleted, " / ", lipgloss.Style{})...)
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
		return strings.Join(lines, "\n")
	}

	lines = append(lines, m.renderDetailViewportAndPanel(width, height)...)
	return strings.Join(lines, "\n")
}

func (m *AppModel) renderDetailViewportAndPanel(width, height int) []string {
	// Keep viewport synchronized in case View is called directly in tests without WindowSizeMsg.
	panelHeight := m.commitDetailPanelHeight(height)
	vpHeight := height - m.detailHeaderLineCountForHeight(m.currentNode(), height) - panelHeight
	if vpHeight < 1 {
		vpHeight = 1
	}
	if m.detailViewport.Width != width || m.detailViewport.Height != vpHeight || m.lastDiffWidth != width {
		m.detailViewport.Width = width
		m.detailViewport.Height = vpHeight
		m.refreshDetailViewport(false)
	}

	out := []string{m.detailViewport.View()}
	if panelHeight > 0 {
		out = append(out, m.renderCommitDetailPanel(width, panelHeight))
	}
	return out
}

func (m *AppModel) detailHeaderTitle(curr *model.TreeNode, width int) string {
	if curr != nil && m.logMode != logModeNone && m.hasLogLoader() {
		title := "Details / Log"
		includeStats := m.logMode == logModeDetail
		if includeStats {
			title += " [Detail]"
		}
		if rl := sanitizeBlameField(strings.TrimSpace(m.opts.LogRangeLabel)); rl != "" {
			title += " [" + rl + "]"
		}
		if entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, includeStats); ok {
			if entry.err != nil {
				title += " [error]"
			} else if entry.log.Truncated {
				title += fmt.Sprintf(" [top %d]", len(entry.log.Entries))
			}
		} else if m.logLoading && m.logLoadingKey.path == curr.Path && m.logLoadingKey.isDir == curr.IsDir && m.logLoadingKey.includeStats == includeStats {
			title += " [loading...]"
		}
		return truncateToWidth(title, width)
	}
	if curr == nil || curr.IsDir || m.opts.DiffLoader == nil {
		return truncateToWidth("Details / Files", width)
	}
	if !m.showBlame || !m.hasBlameLoader() {
		if m.effectiveIgnoreWhitespace() {
			return truncateToWidth("Details / Diff [ignore-ws]", width)
		}
		return truncateToWidth("Details / Diff", width)
	}

	title := "Details / Blame"
	switch {
	case m.blameLoading && m.blameLoadingPath == curr.Path:
		title += " [loading...]"
	default:
		if entry, ok := m.blameCache[curr.Path]; ok {
			lineNoWidth := blameLineNoWidth(len(entry.blame.SourceLines))
			cursorCol := 0
			if m.opts.NoColor {
				cursorCol = 1
			}
			gutterTotal := blameSourceGutterTotalWidth(m.opts.ShowBlameDate, lineNoWidth)
			switch {
			case entry.err != nil:
				title += " [error]"
			case entry.blame.IsBinary:
				title += " [binary]"
			case entry.blame.Skipped:
				title += " [skipped]"
			case width-cursorCol-gutterTotal < minDiffBodyWidthForBlame:
				title += " [narrow]"
			default:
				if m.opts.ShowBlameDate {
					title += " [Date]"
				}
				if entry.blame.IsDeleted {
					title += " [deleted]"
				}
			}
		} else if m.opts.ShowBlameDate {
			title += " [Date]"
		}
	}
	return truncateToWidth(title, width)
}

func (m *AppModel) styleForHighlight(s lipgloss.Style, hl rowHighlight) lipgloss.Style {
	if m.opts.NoColor {
		return s
	}
	switch hl {
	case rowHighlightCurrent:
		return s.Bold(true).Background(colorSelected)
	case rowHighlightSameCommit:
		return s.Background(colorSameCommit)
	default:
		return s
	}
}

func (m *AppModel) padHighlightedRow(row string, width int, hl rowHighlight) string {
	if m.opts.NoColor || hl == rowHighlightNone {
		return row
	}
	w := lipgloss.Width(row)
	if w < width {
		fill := activeRowFillStyle
		if hl == rowHighlightSameCommit {
			fill = sameCommitRowFillStyle
		}
		return row + m.styled(fill, strings.Repeat(" ", width-w))
	}
	return row
}
