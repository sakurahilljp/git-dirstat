package tui

import (
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	summaryPageOverview = 0
	summaryPageAuthors  = 1
	summaryPageCount    = 2
	summaryBarWidth     = 14
)

type modalTab struct {
	page  int
	label string
}

func (m *AppModel) toggleSummaryModal() tea.Cmd {
	if m.drill != nil {
		return nil
	}
	if m.showSummary {
		m.showSummary = false
		return nil
	}
	m.showHelp = false
	m.showSummary = true
	m.summaryPage = summaryPageOverview
	m.summaryAuthorCursor = 0
	m.summaryAuthorScroll = 0
	if m.hasRiskLoader() && !m.riskLoaded && !m.riskLoading {
		m.riskLoading = true
		return m.startRiskLoad()
	}
	return nil
}

func (m *AppModel) summaryAuthors() []model.AuthorSummary {
	if m.riskReport == nil {
		return nil
	}
	return m.riskReport.Authors
}

func (m *AppModel) activeAuthorTouchedFiles() map[string]struct{} {
	if m.authorFilterKey == "" || m.riskReport == nil {
		return nil
	}
	for _, a := range m.riskReport.Authors {
		if a.Key == m.authorFilterKey {
			return a.TouchedFiles
		}
	}
	return nil
}

func (m *AppModel) nodeMatchesAuthorFilter(node *model.TreeNode) bool {
	if node == nil {
		return false
	}
	if m.authorFilterKey == "" {
		return true
	}
	return nodeMatchesAuthorTouched(node, m.activeAuthorTouchedFiles())
}

func nodeMatchesAuthorTouched(node *model.TreeNode, touched map[string]struct{}) bool {
	if node == nil || len(touched) == 0 {
		return false
	}
	if !node.IsDir {
		_, ok := touched[model.NormalizeRiskFilePath(node.Path)]
		return ok
	}
	for _, ch := range node.Children {
		if nodeMatchesAuthorTouched(ch, touched) {
			return true
		}
	}
	return false
}

func (m *AppModel) nodeMatchesActiveFilters(node *model.TreeNode) bool {
	if node == nil {
		return false
	}
	if m.authorFilterKey == "" {
		return nodeMatchesQuery(node, m.filterQuery)
	}
	return nodeMatchesActiveFiltersWith(node, m.filterQuery, true, m.activeAuthorTouchedFiles())
}

func nodeMatchesActiveFiltersWith(node *model.TreeNode, query string, authorActive bool, touched map[string]struct{}) bool {
	if node == nil {
		return false
	}
	if !authorActive {
		return nodeMatchesQuery(node, query)
	}
	if query == "" {
		return nodeMatchesAuthorTouched(node, touched)
	}
	if !node.IsDir {
		return nodeMatchesQuery(node, query) && nodeMatchesAuthorTouched(node, touched)
	}
	for _, ch := range node.Children {
		if nodeMatchesActiveFiltersWith(ch, query, true, touched) {
			return true
		}
	}
	return false
}

func nodeMatchesActiveFiltersWithThreshold(node *model.TreeNode, query string, authorActive bool, touched map[string]struct{}, threshold thresholdMode, totalChanges int) bool {
	if node == nil {
		return false
	}
	if threshold == thresholdOff {
		return nodeMatchesActiveFiltersWith(node, query, authorActive, touched)
	}
	if !node.IsDir {
		return nodeMatchesActiveFiltersWith(node, query, authorActive, touched) && threshold.Matches(node, totalChanges)
	}
	for _, ch := range node.Children {
		if nodeMatchesActiveFiltersWithThreshold(ch, query, authorActive, touched, threshold, totalChanges) {
			return true
		}
	}
	return false
}

func countThresholdHiddenFiles(root *model.TreeNode, query string, authorActive bool, touched map[string]struct{}, threshold thresholdMode, totalChanges int) int {
	if root == nil || threshold == thresholdOff {
		return 0
	}
	seen := make(map[string]struct{})
	hidden := 0
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if !n.IsDir {
			key := model.NormalizeRiskFilePath(n.Path)
			if key == "" {
				key = n.Path
			}
			if _, ok := seen[key]; ok {
				return
			}
			seen[key] = struct{}{}
			if nodeMatchesActiveFiltersWith(n, query, authorActive, touched) && !threshold.Matches(n, totalChanges) {
				hidden++
			}
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return hidden
}

func (m *AppModel) summaryModalDims() (innerWidth, bodyHeight int) {
	innerWidth = 76
	if maxW := m.width - 6; maxW < innerWidth {
		innerWidth = maxW
	}
	if innerWidth < 20 {
		innerWidth = 20
	}

	// Reserve 12 vertical chrome lines: title + blank + 3-line tab bar + blank + blank + footer (8)
	// plus modal padding (2) and double border (2).
	bodyHeight = 24
	if maxH := m.height - 12; maxH < bodyHeight {
		bodyHeight = maxH
	}
	if bodyHeight < 6 {
		bodyHeight = 6
	}
	return innerWidth, bodyHeight
}

func (m *AppModel) summaryAuthorListVisibleRows(bodyHeight int) int {
	// 2 lines header (scope + table header), 1 separator
	rows := bodyHeight - 3
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *AppModel) summaryAuthorListVisibleRowsForTotal(bodyHeight, total int) int {
	rows := m.summaryAuthorListVisibleRows(bodyHeight)
	if total > rows && rows > 1 {
		rows-- // Reserve 1 row for the scroll range indicator so it never overwrites an author row.
	}
	return rows
}

func (m *AppModel) clampSummaryAuthorScroll(total, bodyHeight int) {
	if total <= 0 {
		m.summaryAuthorCursor = 0
		m.summaryAuthorScroll = 0
		return
	}
	if m.summaryAuthorCursor >= total {
		m.summaryAuthorCursor = total - 1
	}
	if m.summaryAuthorCursor < 0 {
		m.summaryAuthorCursor = 0
	}
	visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, total)
	if m.summaryAuthorCursor < m.summaryAuthorScroll {
		m.summaryAuthorScroll = m.summaryAuthorCursor
	} else if m.summaryAuthorCursor >= m.summaryAuthorScroll+visible {
		m.summaryAuthorScroll = m.summaryAuthorCursor - visible + 1
	}
	maxScroll := total - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.summaryAuthorScroll > maxScroll {
		m.summaryAuthorScroll = maxScroll
	}
	if m.summaryAuthorScroll < 0 {
		m.summaryAuthorScroll = 0
	}
}

func (m *AppModel) updateSummaryModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "S":
		m.showSummary = false
		return m, nil
	case "tab", "right", "l":
		m.summaryPage = (m.summaryPage + 1) % summaryPageCount
		return m, nil
	case "shift+tab", "left", "h":
		m.summaryPage = (m.summaryPage - 1 + summaryPageCount) % summaryPageCount
		return m, nil
	case "1":
		m.summaryPage = summaryPageOverview
		return m, nil
	case "2":
		m.summaryPage = summaryPageAuthors
		return m, nil
	}

	if m.summaryPage != summaryPageAuthors {
		return m, nil
	}

	authors := m.summaryAuthors()
	_, bodyHeight := m.summaryModalDims()

	switch msg.String() {
	case "up", "k":
		if m.summaryAuthorCursor > 0 {
			m.summaryAuthorCursor--
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "down", "j":
		if m.summaryAuthorCursor < len(authors)-1 {
			m.summaryAuthorCursor++
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "enter":
		if len(authors) == 0 || m.summaryAuthorCursor < 0 || m.summaryAuthorCursor >= len(authors) {
			return m, nil
		}
		sel := authors[m.summaryAuthorCursor]
		if m.authorFilterKey == sel.Key {
			m.authorFilterKey = ""
			m.authorFilterName = ""
		} else {
			m.authorFilterKey = sel.Key
			m.authorFilterName = sanitizeBlameField(sel.Name)
			m.showSummary = false
		}
		m.rebuildVisibleNodes()
		m.adjustScroll()
		return m, m.onSelectionChanged()
	case "c":
		if m.authorFilterKey != "" {
			m.authorFilterKey = ""
			m.authorFilterName = ""
			m.rebuildVisibleNodes()
			m.adjustScroll()
			return m, m.onSelectionChanged()
		}
	}
	return m, nil
}

func renderInlineBar(pct float64, width int) string {
	if width <= 0 {
		return ""
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int(math.Round((pct / 100.0) * float64(width)))
	if filled == 0 && pct > 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("■", filled) + strings.Repeat("·", width-filled)
}

func formatSummaryTargetFilesLine(target, stats string, innerWidth int) string {
	const (
		prefix = "Target: "
		sep    = "  |  "
	)
	full := prefix + target + sep + stats
	if innerWidth <= 0 || lipgloss.Width(full) <= innerWidth {
		return full
	}
	targetAvail := innerWidth - lipgloss.Width(prefix) - lipgloss.Width(sep) - lipgloss.Width(stats)
	if targetAvail >= 1 {
		return prefix + truncateToWidth(target, targetAvail) + sep + stats
	}
	return truncateToWidth(stats, innerWidth)
}

func (m *AppModel) summaryOverviewLines(innerWidth int) []string {
	return m.summaryOverviewLinesForHeight(innerWidth, 0)
}

func (m *AppModel) summaryOverviewLinesForHeight(innerWidth, bodyHeight int) []string {
	summary := model.BuildReleaseSummary(m.report)
	var lines []string

	target := "."
	if m.report != nil && m.report.Target != "" {
		target = sanitizeBlameField(m.report.Target)
	}
	rangeLabel := strings.TrimSpace(sanitizeBlameField(m.opts.RangeLabel))
	if rangeLabel != "" {
		// Two spaces align the value column with "Target: " on the next line (both 8 cols).
		lines = append(lines, truncateToWidth("Range:  "+rangeLabel, innerWidth))
	}
	stats := fmt.Sprintf("Files: %d  +%d / -%d (Net: %+d)",
		summary.TotalFiles, summary.TotalAdded, summary.TotalDeleted, summary.Net)
	lines = append(lines, formatSummaryTargetFilesLine(target, stats, innerWidth))
	lines = append(lines, "")

	// Change status breakdown (A/M/D/Binary).
	lines = append(lines, "Change Types:")
	barW := summaryBarWidth
	if innerWidth < 60 {
		barW = 8
	}
	statusRows := []struct {
		label string
		count int
	}{
		{"Added    (A)", summary.Status.Added},
		{"Modified (M)", summary.Status.Modified},
		{"Deleted  (D)", summary.Status.Deleted},
	}
	for _, sr := range statusRows {
		pct := 0.0
		if summary.TotalFiles > 0 {
			pct = math.Round((float64(sr.count)/float64(summary.TotalFiles))*1000) / 10
		}
		bar := renderInlineBar(pct, barW)
		row := fmt.Sprintf("  %s  %4d  %5.1f%%  %s", sr.label, sr.count, pct, bar)
		lines = append(lines, truncateToWidth(row, innerWidth))
	}
	extraStatus := fmt.Sprintf("  Binary: %d", summary.Status.Binary)
	if summary.Status.Unknown > 0 {
		extraStatus += fmt.Sprintf("  |  Unknown: %d", summary.Status.Unknown)
	}
	lines = append(lines, truncateToWidth(extraStatus, innerWidth))
	lines = append(lines, "")

	// Domain balance.
	lines = append(lines, "Domain Balance (by changed lines):")
	for _, ds := range summary.Domains {
		bar := renderInlineBar(ds.ChangePercent, barW)
		label := padRightToWidth(ds.Category.Label(), 12)
		row := fmt.Sprintf("  %s  %3df  +%-4d/-%-4d  %5.1f%%  %s",
			label, ds.Files, ds.Added, ds.Deleted, ds.ChangePercent, bar)
		lines = append(lines, truncateToWidth(row, innerWidth))
	}
	lines = append(lines, "")

	// Top directories.
	topDirHeader := "Top Directories:"
	topDirRows := make([]string, 0, max(len(summary.TopDirs), 1))
	if len(summary.TopDirs) == 0 {
		topDirRows = append(topDirRows, "  (No changes)")
	} else {
		for _, td := range summary.TopDirs {
			pathW := innerWidth - 30
			if pathW < 10 {
				pathW = 10
			}
			dirLabel := padRightToWidth(sanitizeBlameField(td.Path), pathW)
			row := fmt.Sprintf("  %s  %3df  +%-4d/-%-4d  %5.1f%%",
				dirLabel, td.Files, td.Added, td.Deleted, td.Percent)
			topDirRows = append(topDirRows, truncateToWidth(row, innerWidth))
		}
	}

	// Optional 1-line risk/author analysis summary when available.
	var riskLine string
	switch {
	case m.riskLoading:
		riskLine = truncateToWidth("Analysis: loading author & risk history...", innerWidth)
	case m.riskReport != nil && m.riskErr == nil:
		highCount, medCount := 0, 0
		for _, fr := range m.riskReport.Files {
			switch fr.Level {
			case model.RiskHigh:
				highCount++
			case model.RiskMedium:
				medCount++
			}
		}
		note := fmt.Sprintf("Risk: %d HIGH · %d MED  |  Authors: %d  |  Commits: %d",
			highCount, medCount, len(m.riskReport.Authors), m.riskReport.AnalyzedCommits)
		if m.riskReport.WindowLabel != "" {
			note += " [" + sanitizeBlameField(m.riskReport.WindowLabel) + "]"
		}
		riskLine = truncateToWidth(note, innerWidth)
	}

	baseCount := len(lines) + 1 + len(topDirRows)
	if riskLine != "" {
		baseCount += 2 // blank + riskLine
	}
	if bodyHeight > 0 && baseCount > bodyHeight {
		// Drop blank separator lines first when terminal height is tight.
		compact := make([]string, 0, len(lines)+1+len(topDirRows)+1)
		for _, l := range lines {
			if l != "" {
				compact = append(compact, l)
			}
		}
		reserveRisk := 0
		if riskLine != "" {
			reserveRisk = 1
		}
		maxTopDirs := bodyHeight - len(compact) - 1 - reserveRisk
		if maxTopDirs > 0 {
			compact = append(compact, topDirHeader)
			if len(topDirRows) > maxTopDirs {
				topDirRows = topDirRows[:maxTopDirs]
			}
			compact = append(compact, topDirRows...)
		} else if riskLine == "" && len(compact) < bodyHeight {
			compact = append(compact, topDirHeader)
			for _, r := range topDirRows {
				if len(compact) >= bodyHeight {
					break
				}
				compact = append(compact, r)
			}
		}
		if riskLine != "" {
			compact = append(compact, riskLine)
		}
		return compact
	}

	lines = append(lines, topDirHeader)
	lines = append(lines, topDirRows...)
	if riskLine != "" {
		lines = append(lines, "", riskLine)
	}
	return lines
}

func (m *AppModel) summaryAuthorsLines(innerWidth, bodyHeight int) []string {
	var lines []string

	scope := "Scope: "
	switch {
	case !m.hasRiskLoader():
		scope += "unavailable"
	case m.riskReport != nil && m.riskReport.WindowLabel != "":
		scope += fmt.Sprintf("Recent HEAD (%s, %d non-merge commits)", sanitizeBlameField(m.riskReport.WindowLabel), m.riskReport.AnalyzedCommits)
	case m.riskReport != nil:
		scope += fmt.Sprintf("Comparison range (%d non-merge commits)", m.riskReport.AnalyzedCommits)
	default:
		scope += "loading..."
	}
	if m.authorFilterKey != "" {
		scope += "  [Filter: " + sanitizeBlameField(m.authorFilterName) + "]"
	}
	lines = append(lines, truncateToWidth(scope, innerWidth))

	switch {
	case !m.hasRiskLoader():
		lines = append(lines, "", "  Author history is unavailable in this session.")
		return lines
	case m.riskLoading:
		lines = append(lines, "", "  Analyzing commit authors...")
		return lines
	case m.riskErr != nil:
		lines = append(lines, "", truncateToWidth("  Failed to load authors: "+sanitizeBlameField(m.riskErr.Error()), innerWidth))
		return lines
	}

	authors := m.summaryAuthors()
	if len(authors) == 0 {
		lines = append(lines, "", "  No matching commits found in analyzed history.")
		return lines
	}

	m.clampSummaryAuthorScroll(len(authors), bodyHeight)

	// Column widths tailored to innerWidth.
	nameW := 22
	if innerWidth < 64 {
		nameW = 14
	}
	dirsW := innerWidth - (4 + nameW + 1 + 4 + 1 + 5 + 1 + 7 + 1)
	if dirsW < 8 {
		dirsW = 8
	}

	header := fmt.Sprintf("    %s %4s %5s %7s %s",
		padRightToWidth("Author", nameW), "Cmts", "Files", "Fix/Rev", "Top Dirs")
	lines = append(lines, truncateToWidth(header, innerWidth))
	lines = append(lines, strings.Repeat("─", innerWidth))

	visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, len(authors))
	end := m.summaryAuthorScroll + visible
	if end > len(authors) {
		end = len(authors)
	}
	for i := m.summaryAuthorScroll; i < end; i++ {
		a := authors[i]
		cursor := " "
		if i == m.summaryAuthorCursor {
			cursor = ">"
		}
		mark := " "
		if m.authorFilterKey == a.Key {
			mark = "✓"
		}
		fixRev := "-"
		if a.FixCommits > 0 || a.RevertCommits > 0 {
			fixRev = fmt.Sprintf("%d/%d", a.FixCommits, a.RevertCommits)
		}
		topDirs := sanitizeBlameField(strings.Join(a.TopDirs, ", "))
		if topDirs == "" {
			topDirs = "-"
		}
		plain := fmt.Sprintf("%s %s %s %4d %5d %7s %s",
			cursor,
			mark,
			padRightToWidth(sanitizeBlameField(a.Name), nameW),
			a.Commits,
			a.Files,
			padLeftToWidth(fixRev, 7),
			truncateToWidth(topDirs, dirsW),
		)
		plain = padRightToWidth(plain, innerWidth)
		if i == m.summaryAuthorCursor && !m.opts.NoColor {
			lines = append(lines, m.styled(cursorStyle, plain))
		} else {
			lines = append(lines, plain)
		}
	}

	if end < len(authors) || m.summaryAuthorScroll > 0 {
		scrollInfo := fmt.Sprintf("  (%d-%d of %d authors)", m.summaryAuthorScroll+1, end, len(authors))
		lines = append(lines, truncateToWidth(scrollInfo, innerWidth))
	}
	return lines
}

func (m *AppModel) renderSummaryOverlay(background string) string {
	_ = background
	const title = "git-dirstat Release Summary Dashboard"
	footer := "[Tab / ← / → / 1 / 2] Switch tab   [Esc / S] Close"
	if m.summaryPage == summaryPageAuthors {
		footer = "[↑/↓] Select  [Enter] Filter tree  [c] Clear  [Esc/S] Close"
	}

	innerWidth, bodyHeight := m.summaryModalDims()
	tabs := []modalTab{
		{page: summaryPageOverview, label: "  1 Overview      "},
		{page: summaryPageAuthors, label: "  2 Authors       "},
	}

	blankLine := m.styled(helpBodyStyle, strings.Repeat(" ", innerWidth))
	rows := make([]string, 0, bodyHeight+8)
	rows = append(rows, m.styled(helpTitleStyle, padRightToWidth(title, innerWidth)))
	rows = append(rows, blankLine)
	rows = append(rows, m.renderModalTabBar(tabs, m.summaryPage, innerWidth, 18)...)
	rows = append(rows, blankLine)

	var bodyLines []string
	if m.summaryPage == summaryPageAuthors {
		bodyLines = m.summaryAuthorsLines(innerWidth, bodyHeight)
	} else {
		bodyLines = m.summaryOverviewLinesForHeight(innerWidth, bodyHeight)
	}
	for i := 0; i < bodyHeight; i++ {
		line := ""
		if i < len(bodyLines) {
			line = bodyLines[i]
		}
		if strings.ContainsRune(line, '\x1b') {
			rows = append(rows, line)
		} else {
			rows = append(rows, m.styled(helpBodyStyle, padRightToWidth(line, innerWidth)))
		}
	}
	rows = append(rows, blankLine)
	rows = append(rows, m.styled(helpFooterStyle, padRightToWidth(footer, innerWidth)))

	modalText := strings.Join(rows, "\n")
	if m.opts.NoColor {
		modal := lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			Padding(1, 2).
			Render(modalText)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
			lipgloss.WithWhitespaceChars(" "),
		)
	}
	modal := helpModalStyle.Render(modalText)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
		lipgloss.WithWhitespaceChars(" "),
		lipgloss.WithWhitespaceForeground(lipgloss.Color("240")),
	)
}
