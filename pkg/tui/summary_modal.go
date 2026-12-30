package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

const (
	summaryPageOverview     = 0
	summaryPageAuthors      = 1
	summaryPageCount        = 2
	summaryBarWidth         = 14
	summaryDomainLabelWidth = 12
	summaryMinDirPathWidth  = 10
)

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
	case "u", "ctrl+u":
		if len(authors) > 0 {
			visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, len(authors))
			step := max(visible/2, 1)
			m.summaryAuthorCursor = max(0, m.summaryAuthorCursor-step)
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "d", "ctrl+d":
		if len(authors) > 0 {
			visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, len(authors))
			step := max(visible/2, 1)
			m.summaryAuthorCursor = min(len(authors)-1, m.summaryAuthorCursor+step)
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "pgup":
		if len(authors) > 0 {
			visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, len(authors))
			step := max(visible, 1)
			m.summaryAuthorCursor = max(0, m.summaryAuthorCursor-step)
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "pgdown":
		if len(authors) > 0 {
			visible := m.summaryAuthorListVisibleRowsForTotal(bodyHeight, len(authors))
			step := max(visible, 1)
			m.summaryAuthorCursor = min(len(authors)-1, m.summaryAuthorCursor+step)
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "g", "home":
		if len(authors) > 0 {
			m.summaryAuthorCursor = 0
			m.clampSummaryAuthorScroll(len(authors), bodyHeight)
		}
	case "G", "end":
		if len(authors) > 0 {
			m.summaryAuthorCursor = len(authors) - 1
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
			if m.leftMode == leftPaneCommits {
				m.exitCommitListToTreeState()
			}
		}
		m.rebuildVisibleNodes()
		m.adjustScroll()
		selCmd := m.onSelectionChanged()
		var commitCmd tea.Cmd
		if m.showCommitDetail {
			commitCmd = m.ensureSelectedCommitLoaded()
		}
		return m, batchCmds(selCmd, commitCmd)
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

type summaryOverviewLine struct {
	plain string
	segs  []styledSegment
}

func helpDiffStatStyle(added bool, count int) lipgloss.Style {
	if count <= 0 {
		return helpBodyStyle
	}
	if added {
		return helpAddedStyle
	}
	return helpDeletedStyle
}

func helpNetStatStyle(net int) lipgloss.Style {
	if net > 0 {
		return helpAddedStyle
	}
	if net < 0 {
		return helpDeletedStyle
	}
	return helpBodyStyle
}

func plainSummaryLine(text string) summaryOverviewLine {
	return summaryOverviewLine{plain: text}
}

type summaryStatWidths struct {
	files int
	add   int
	del   int
	pct   int
}

func defaultSummaryStatWidths() summaryStatWidths {
	return summaryStatWidths{files: 3, add: 4, del: 4, pct: 6}
}

func (w *summaryStatWidths) observe(files, added, deleted int, pct float64) {
	w.files = max(w.files, len(strconv.Itoa(files)))
	w.add = max(w.add, len(strconv.Itoa(added)))
	w.del = max(w.del, len(strconv.Itoa(deleted)))
	w.pct = max(w.pct, len(fmt.Sprintf("%5.1f%%", pct)))
}

func (w summaryStatWidths) statsWidth() int {
	// "%*df  +%-*d/-%-*d  %*s"
	return (w.files + 1) + 2 + (1 + w.add) + 1 + (1 + w.del) + 2 + w.pct
}

func (w summaryStatWidths) formatRowStats(added, deleted int, pct float64) (addText, delText, pctText string) {
	return fmt.Sprintf("+%-*d", w.add, added),
		fmt.Sprintf("-%-*d", w.del, deleted),
		fmt.Sprintf("%*s", w.pct, fmt.Sprintf("%5.1f%%", pct))
}

func makeSummaryOverviewLine(segs []styledSegment, innerWidth int) summaryOverviewLine {
	var b strings.Builder
	for _, seg := range segs {
		b.WriteString(seg.text)
	}
	return summaryOverviewLine{
		plain: truncateToWidth(b.String(), innerWidth),
		segs:  segs,
	}
}

func (m *AppModel) summaryOverviewLinesForHeight(innerWidth, bodyHeight int) []string {
	entries := m.summaryOverviewEntriesForHeight(innerWidth, bodyHeight)
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = e.plain
	}
	return lines
}

func (m *AppModel) summaryOverviewEntriesForHeight(innerWidth, bodyHeight int) []summaryOverviewLine {
	summary := model.BuildReleaseSummary(m.report)
	var lines []summaryOverviewLine

	target := "."
	if m.report != nil && m.report.Target != "" {
		target = sanitizeBlameField(m.report.Target)
	}
	rangeLabel := strings.TrimSpace(sanitizeBlameField(m.opts.RangeLabel))
	if rangeLabel != "" {
		// Two spaces align the value column with "Target: " on the next line (both 8 cols).
		lines = append(lines, plainSummaryLine(truncateToWidth("Range:  "+rangeLabel, innerWidth)))
	}
	stats := fmt.Sprintf("Files: %d  +%d / -%d (Net: %+d)",
		summary.TotalFiles, summary.TotalAdded, summary.TotalDeleted, summary.Net)
	statsSegs := []styledSegment{
		{text: fmt.Sprintf("Files: %d  ", summary.TotalFiles), style: helpBodyStyle},
		{text: fmt.Sprintf("+%d", summary.TotalAdded), style: helpDiffStatStyle(true, summary.TotalAdded)},
		{text: " / ", style: helpBodyStyle},
		{text: fmt.Sprintf("-%d", summary.TotalDeleted), style: helpDiffStatStyle(false, summary.TotalDeleted)},
		{text: " (Net: ", style: helpBodyStyle},
		{text: fmt.Sprintf("%+d", summary.Net), style: helpNetStatStyle(summary.Net)},
		{text: ")", style: helpBodyStyle},
	}
	targetLine := formatSummaryTargetFilesLine(target, stats, innerWidth)
	var targetSegs []styledSegment
	if prefix, ok := strings.CutSuffix(targetLine, stats); ok {
		targetSegs = make([]styledSegment, 0, len(statsSegs)+1)
		if prefix != "" {
			targetSegs = append(targetSegs, styledSegment{text: prefix, style: helpBodyStyle})
		}
		targetSegs = append(targetSegs, statsSegs...)
	} else {
		targetSegs = statsSegs
	}
	lines = append(lines, summaryOverviewLine{plain: targetLine, segs: targetSegs})
	lines = append(lines, plainSummaryLine(""))

	// Change status breakdown (A/M/D/Binary).
	lines = append(lines, plainSummaryLine("Change Types:"))
	barW := summaryBarWidth
	if innerWidth < 60 {
		barW = 8
	}
	statusRows := []struct {
		label string
		count int
		style lipgloss.Style
	}{
		{"Added    (A)", summary.Status.Added, helpAddedStyle},
		{"Modified (M)", summary.Status.Modified, helpModifiedStyle},
		{"Deleted  (D)", summary.Status.Deleted, helpDeletedStyle},
	}
	for _, sr := range statusRows {
		pct := 0.0
		if summary.TotalFiles > 0 {
			pct = math.Round((float64(sr.count)/float64(summary.TotalFiles))*1000) / 10
		}
		bar := renderInlineBar(pct, barW)
		filled := strings.TrimRight(bar, "·")
		empty := bar[len(filled):]
		labelStyle := helpBodyStyle
		barStyle := helpBodyStyle
		if sr.count > 0 {
			labelStyle = sr.style
			barStyle = sr.style
		}
		segs := []styledSegment{
			{text: "  ", style: helpBodyStyle},
			{text: sr.label, style: labelStyle},
			{text: fmt.Sprintf("  %4d  %5.1f%%  ", sr.count, pct), style: helpBodyStyle},
			{text: filled, style: barStyle},
			{text: empty, style: helpBodyStyle},
		}
		lines = append(lines, makeSummaryOverviewLine(segs, innerWidth))
	}
	extraStatus := fmt.Sprintf("  Binary: %d", summary.Status.Binary)
	if summary.Status.Unknown > 0 {
		extraStatus += fmt.Sprintf("  |  Unknown: %d", summary.Status.Unknown)
	}
	lines = append(lines, plainSummaryLine(truncateToWidth(extraStatus, innerWidth)))
	lines = append(lines, plainSummaryLine(""))

	// Domain balance.
	lines = append(lines, plainSummaryLine("Domain Balance (by changed lines):"))
	domainW := defaultSummaryStatWidths()
	for _, ds := range summary.Domains {
		domainW.observe(ds.Files, ds.Added, ds.Deleted, ds.ChangePercent)
	}
	domainBarW := barW
	domainFixedWithBarSep := 2 + summaryDomainLabelWidth + 2 + domainW.statsWidth() + 2
	if innerWidth > 0 && domainFixedWithBarSep+domainBarW > innerWidth {
		domainBarW = max(0, innerWidth-domainFixedWithBarSep)
	}
	for _, ds := range summary.Domains {
		label := padRightToWidth(ds.Category.Label(), summaryDomainLabelWidth)
		addText, delText, pctText := domainW.formatRowStats(ds.Added, ds.Deleted, ds.ChangePercent)
		tail := "  " + pctText
		if domainBarW > 0 {
			tail += "  " + renderInlineBar(ds.ChangePercent, domainBarW)
		}
		segs := []styledSegment{
			{text: fmt.Sprintf("  %s  %*df  ", label, domainW.files, ds.Files), style: helpBodyStyle},
			{text: addText, style: helpDiffStatStyle(true, ds.Added)},
			{text: "/", style: helpBodyStyle},
			{text: delText, style: helpDiffStatStyle(false, ds.Deleted)},
			{text: tail, style: helpBodyStyle},
		}
		lines = append(lines, makeSummaryOverviewLine(segs, innerWidth))
	}
	lines = append(lines, plainSummaryLine(""))

	// Top directories.
	topDirHeader := plainSummaryLine("Top Directories:")
	topDirRows := make([]summaryOverviewLine, 0, max(len(summary.TopDirs), 1))
	if len(summary.TopDirs) == 0 {
		topDirRows = append(topDirRows, plainSummaryLine("  (No changes)"))
	} else {
		dirW := defaultSummaryStatWidths()
		for _, td := range summary.TopDirs {
			dirW.observe(td.Files, td.Added, td.Deleted, td.Percent)
		}
		fixedCols := 2 + 2 + dirW.statsWidth()
		pathW := innerWidth - fixedCols
		if pathW < summaryMinDirPathWidth {
			pathW = summaryMinDirPathWidth
		}
		for _, td := range summary.TopDirs {
			dirLabel := padRightToWidth(sanitizeBlameField(td.Path), pathW)
			addText, delText, pctText := dirW.formatRowStats(td.Added, td.Deleted, td.Percent)
			segs := []styledSegment{
				{text: fmt.Sprintf("  %s  %*df  ", dirLabel, dirW.files, td.Files), style: helpBodyStyle},
				{text: addText, style: helpDiffStatStyle(true, td.Added)},
				{text: "/", style: helpBodyStyle},
				{text: delText, style: helpDiffStatStyle(false, td.Deleted)},
				{text: "  " + pctText, style: helpBodyStyle},
			}
			topDirRows = append(topDirRows, makeSummaryOverviewLine(segs, innerWidth))
		}
	}

	// Optional 1-line risk/author analysis summary when available.
	var riskLine summaryOverviewLine
	hasRiskLine := false
	switch {
	case m.riskLoading:
		hasRiskLine = true
		riskLine = plainSummaryLine(truncateToWidth("Analysis: loading author & risk history...", innerWidth))
	case m.riskReport != nil && m.riskErr == nil:
		hasRiskLine = true
		highCount, medCount := 0, 0
		for _, fr := range m.riskReport.Files {
			switch fr.Level {
			case model.RiskHigh:
				highCount++
			case model.RiskMedium:
				medCount++
			}
		}
		highStyle := helpBodyStyle
		if highCount > 0 {
			highStyle = helpRiskHighStyle
		}
		medStyle := helpBodyStyle
		if medCount > 0 {
			medStyle = helpRiskMedStyle
		}
		tail := fmt.Sprintf("  |  Authors: %d  |  Commits: %d", len(m.riskReport.Authors), m.riskReport.AnalyzedCommits)
		if m.riskReport.WindowLabel != "" {
			tail += " [" + sanitizeBlameField(m.riskReport.WindowLabel) + "]"
		}
		segs := []styledSegment{
			{text: "Risk: ", style: helpBodyStyle},
			{text: fmt.Sprintf("%d HIGH", highCount), style: highStyle},
			{text: " · ", style: helpBodyStyle},
			{text: fmt.Sprintf("%d MED", medCount), style: medStyle},
			{text: tail, style: helpBodyStyle},
		}
		riskLine = makeSummaryOverviewLine(segs, innerWidth)
	}

	baseCount := len(lines) + 1 + len(topDirRows)
	if hasRiskLine {
		baseCount += 2 // blank + riskLine
	}
	if bodyHeight > 0 && baseCount > bodyHeight {
		// Drop blank separator lines first when terminal height is tight.
		compact := make([]summaryOverviewLine, 0, len(lines)+1+len(topDirRows)+1)
		for _, l := range lines {
			if l.plain != "" {
				compact = append(compact, l)
			}
		}
		reserveRisk := 0
		if hasRiskLine {
			reserveRisk = 1
		}
		maxTopDirs := bodyHeight - len(compact) - 1 - reserveRisk
		if maxTopDirs > 0 {
			compact = append(compact, topDirHeader)
			if len(topDirRows) > maxTopDirs {
				topDirRows = topDirRows[:maxTopDirs]
			}
			compact = append(compact, topDirRows...)
		} else if !hasRiskLine && len(compact) < bodyHeight {
			// Exactly one row remains (maxTopDirs == 0), so only the header fits.
			compact = append(compact, topDirHeader)
		}
		if hasRiskLine {
			compact = append(compact, riskLine)
		}
		return compact
	}

	lines = append(lines, topDirHeader)
	lines = append(lines, topDirRows...)
	if hasRiskLine {
		lines = append(lines, plainSummaryLine(""), riskLine)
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

func (m *AppModel) renderSummaryOverlay() string {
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

	if m.summaryPage == summaryPageAuthors {
		bodyLines := m.summaryAuthorsLines(innerWidth, bodyHeight)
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
	} else {
		entries := m.summaryOverviewEntriesForHeight(innerWidth, bodyHeight)
		for i := 0; i < bodyHeight; i++ {
			if i >= len(entries) {
				rows = append(rows, blankLine)
				continue
			}
			e := entries[i]
			if !m.opts.NoColor && len(e.segs) > 0 {
				rendered := renderTruncatedSegments(e.segs, innerWidth, false)
				if pad := innerWidth - lipgloss.Width(rendered); pad > 0 {
					rendered += m.styled(helpBodyStyle, strings.Repeat(" ", pad))
				}
				rows = append(rows, rendered)
			} else {
				rows = append(rows, m.styled(helpBodyStyle, padRightToWidth(e.plain, innerWidth)))
			}
		}
	}
	rows = append(rows, blankLine)
	rows = append(rows, m.styled(helpFooterStyle, padRightToWidth(footer, innerWidth)))

	modalText := strings.Join(rows, "\n")
	return m.renderModalFrame(modalText)
}
