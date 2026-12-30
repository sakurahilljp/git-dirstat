package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	helpPageKeys  = 0
	helpPageRisk  = 1
	helpPageCount = 2
)

type modalTab struct {
	page  int
	label string
}

func helpPageBodyLines(page int) []string {
	if page == helpPageRisk {
		return []string{
			"Activation & Display (c key in Tree pane):",
			"  Off (default)  Original UI; zero startup history-walk cost",
			"  Badge          [!] HIGH / [~] MED + right-pane Risk line & Top Risk Files",
			"  Badge+Churn    Adds Nc/Na counts in Tree pane (cached after first load)",
			"  While active, s sort cycle includes risk and commits (resets to added on Off).",
			"",
			"Analyzed History (non-merge commits only, uniform across all files):",
			"  Commit range   From..To / ... commits in range",
			"  Working Tree   HEAD history from last 90 days (capped at 200 non-merge commits)",
			"",
			"File Risk Score (additive, max 14 pts):",
			"  Commits        2-3 (+1), 4-5 (+2), 6+ (+3)",
			"  Authors        2 (+2), 3+ (+3)  [deduped by lowercase email]",
			"  Fix commits    1 (+2), 2+ (+3)  [subject: fix/fixes/fixed/bugfix/bug/hotfix]",
			"  Revert         1+ (+3)          [subject: Revert.../revert/reverted/rollback;",
			"                                   not double-counted as fix]",
			"  Diff lines     100-299 (+1), 300+ (+2)  [Added + Deleted]",
			"",
			"Risk Tiers:",
			"  HIGH           score >= 6   [!]",
			"  MED            score 3-5    [~]",
			"  LOW            score 0-2    (no badge)",
			"",
			"Directory Rollup:",
			"  Counts         Unique commits / authors / fix / revert across descendant files",
			"  Score & Tier   Max descendant file risk (bubbles up to parent dirs)",
			"  Right Pane     Shows HIGH / MED file counts and Top Risk Files",
			"",
			"Reference: docs/tui-risk-guide.md",
		}
	}
	return []string{
		"Navigation (Tree Pane):",
		"  ↑, k          Move cursor up",
		"  ↓, j          Move cursor down",
		"  Space, Enter  Expand / collapse directory",
		"  →             Expand directory",
		"  ←, h          Collapse directory or step to parent",
		"  o             Expand all directories",
		"  O             Collapse all directories (except root)",
		"",
		"Focus & Detail Navigation (Diff / Blame / Log Pane):",
		"  Tab           Switch focus between Tree and Diff/Blame/Log (fixed >=160 cols)",
		"  ↑, k / ↓, j   Move line cursor up / down (bold active line)",
		"  [, ]          Jump to prev / next hunk (Diff)",
		"  {, }          Jump to prev / next added signal keyword (Diff)",
		"  S-↑, K/S-↓, J Jump to prev / next block with same commit ID (Blame)",
		"  h             Toggle same-commit highlight (Blame)",
		"  w             Toggle ignore whitespace in Diff view",
		"  u, d          Move half page up / down",
		"  PgUp, PgDn    Move full page up / down",
		"  g, G          Jump to first / last line",
		"  Space         Toggle commit detail panel (Diff / Blame / Oneline Log)",
		"  Enter         Open commit drill-down (changed files & diff)",
		"  Backspace     Exit commit drill-down (also Esc from Commit Files pane)",
		"  /             Search in Diff / Blame / Log pane",
		"  n, N          Jump to next / previous search match",
		"  Esc           Clear search / return focus to Tree pane",
		"",
		"Display & Options:",
		"  b             Toggle full-file blame+date view (Diff / Blame ⇄ Blame+Date)",
		"  B             Toggle full-file blame view (Diff / Blame+Date ⇄ Blame)",
		"  l             Toggle one-line commit log (Normal / Blame / Detail ⇄ Log)",
		"  L             Toggle detailed commit log (Normal / Blame / Log ⇄ Detail)",
		"  C             Toggle Directory Tree ⇄ Commit List (left pane)",
		"  m             Toggle merge-only filter (Commit List mode)",
		"  +, a          Load next 100 / all remaining commits (Commit List mode)",
		"  s             Cycle sort (added, deleted, net, percent, files, path;",
		"                +risk, commits when Risk is ON)",
		"  p             Toggle percentage column",
		"  g             Toggle bar graph column (in Tree pane)",
		"  c             Cycle risk display (Off → Badge → Badge+Churn) in Tree pane",
		"  !             Cycle added signal scan (Off → Badge → Only) in Tree pane",
		"                High: FIXME, HACK, XXX, BUG, TEMP, panic( | Warn: TODO",
		"  t             Cycle threshold filter (Off → >=1% → >=5% → >=10L → >=50L)",
		"  S             Toggle release summary dashboard (Overview / Authors)",
		"  <, >          Narrow / widen left pane by 4 columns (2-pane mode)",
		"  =             Reset pane width adjustment to default (2-pane mode)",
		"  /             Filter tree by path (Tree) / Search content (Detail)",
		"  Esc           Clear filter / close modal",
		"  ?             Toggle this help modal",
		"  Q, Ctrl+C     Quit application",
	}
}

func (m *AppModel) renderHelpTabBar(activePage, innerWidth int) []string {
	tabs := []modalTab{
		{page: helpPageKeys, label: "  1 Keybindings   "},
		{page: helpPageRisk, label: "  2 Risk Scoring  "},
	}
	return m.renderModalTabBar(tabs, activePage, innerWidth, 18)
}

func (m *AppModel) renderModalTabBar(tabs []modalTab, activePage, innerWidth, tabInnerWidth int) []string {
	if len(tabs) > 0 {
		// Clamp tabInnerWidth when innerWidth is narrow so the tab bar never overflows the modal.
		fixedChrome := 2 + len(tabs)*2 + (len(tabs) - 1)
		if avail := innerWidth - fixedChrome; avail < len(tabs)*tabInnerWidth {
			tabInnerWidth = avail / len(tabs)
			if tabInnerWidth < 4 {
				tabInnerWidth = 4
			}
		}
	}
	topLine := strings.Repeat("─", tabInnerWidth)
	openBottom := "╯" + strings.Repeat(" ", tabInnerWidth) + "╰"
	closedBottom := "┴" + topLine + "┴"

	var row0, row1, row2 strings.Builder
	row0.WriteString(m.styled(helpTabInactiveStyle, "  "))
	row1.WriteString(m.styled(helpTabInactiveStyle, "  "))
	row2.WriteString(m.styled(helpTabInactiveStyle, "──"))

	usedWidth := 2
	for i, tab := range tabs {
		if i > 0 {
			row0.WriteString(m.styled(helpTabInactiveStyle, " "))
			row1.WriteString(m.styled(helpTabInactiveStyle, " "))
			row2.WriteString(m.styled(helpTabInactiveStyle, "─"))
			usedWidth++
		}
		isActive := activePage == tab.page
		borderStyle := helpTabInactiveStyle
		labelStyle := helpTabInactiveStyle
		if isActive {
			borderStyle = helpTabActiveBorderStyle
			labelStyle = helpTabActiveLabelStyle
		}
		rawLabel := tab.label
		if lipgloss.Width(rawLabel) > tabInnerWidth {
			rawLabel = truncateToWidth(strings.TrimSpace(rawLabel), tabInnerWidth)
		}
		label := padRightToWidth(rawLabel, tabInnerWidth)
		row0.WriteString(m.styled(borderStyle, "╭"+topLine+"╮"))
		row1.WriteString(m.styled(borderStyle, "│"))
		row1.WriteString(m.styled(labelStyle, label))
		row1.WriteString(m.styled(borderStyle, "│"))
		if isActive {
			row2.WriteString(m.styled(borderStyle, openBottom))
		} else {
			row2.WriteString(m.styled(helpTabInactiveStyle, closedBottom))
		}
		usedWidth += tabInnerWidth + 2
	}

	if rightFill := innerWidth - usedWidth; rightFill > 0 {
		row0.WriteString(m.styled(helpTabInactiveStyle, strings.Repeat(" ", rightFill)))
		row1.WriteString(m.styled(helpTabInactiveStyle, strings.Repeat(" ", rightFill)))
		row2.WriteString(m.styled(helpTabInactiveStyle, strings.Repeat("─", rightFill)))
	}

	return []string{row0.String(), row1.String(), row2.String()}
}

func (m *AppModel) renderModalFrame(modalText string) string {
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

const (
	helpModalTitle       = "git-dirstat Interactive TUI Help"
	helpModalFooter      = "[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close"
	helpModalScrollFoot  = "[Tab/←/→/1/2] Tab  [j/k/↑/↓/PgUp/PgDn] Scroll  [Esc/?] Close"
	helpModalMinBodyRows = 1
	// Minimum terminal dimensions required for the framed modal with 2-tab bar (15+6 cols, 1+12 rows).
	helpModalMinFrameW = 21
	helpModalMinFrameH = 13
)

func (m *AppModel) helpModalDims() (innerWidth, bodyHeight int) {
	innerWidth = 45
	if w := lipgloss.Width(helpModalTitle); w > innerWidth {
		innerWidth = w
	}
	if w := lipgloss.Width(helpModalFooter); w > innerWidth {
		innerWidth = w
	}
	if w := lipgloss.Width(helpModalScrollFoot); w > innerWidth {
		innerWidth = w
	}
	bodyHeight = 0
	for p := 0; p < helpPageCount; p++ {
		lines := helpPageBodyLines(p)
		if len(lines) > bodyHeight {
			bodyHeight = len(lines)
		}
		for _, line := range lines {
			if w := lipgloss.Width(line); w > innerWidth {
				innerWidth = w
			}
		}
	}
	if m.width > 0 {
		// renderModalFrame adds border (2) + horizontal padding (4) = 6 cols.
		maxWidth := m.width - 6
		if maxWidth < 1 {
			maxWidth = 1
		}
		if innerWidth > maxWidth {
			innerWidth = maxWidth
		}
	}
	if m.height > 0 {
		// Frame border (2) + vertical padding (2) + title/tabs/blanks/footer (8) = 12 rows.
		maxHeight := m.height - 12
		if maxHeight < helpModalMinBodyRows {
			maxHeight = helpModalMinBodyRows
		}
		if bodyHeight > maxHeight {
			bodyHeight = maxHeight
		}
	}
	if bodyHeight < helpModalMinBodyRows {
		bodyHeight = helpModalMinBodyRows
	}
	return innerWidth, bodyHeight
}

func (m *AppModel) clampHelpScroll(totalLines, bodyHeight int) {
	maxScroll := totalLines - bodyHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.helpScrollOffset > maxScroll {
		m.helpScrollOffset = maxScroll
	}
	if m.helpScrollOffset < 0 {
		m.helpScrollOffset = 0
	}
}

func (m *AppModel) useCompactHelpOverlay() bool {
	return (m.width > 0 && m.width < helpModalMinFrameW) || (m.height > 0 && m.height < helpModalMinFrameH)
}

func (m *AppModel) helpVisibleBodyHeight() int {
	if m.useCompactHelpOverlay() {
		return max(m.height-2, 1)
	}
	_, bodyHeight := m.helpModalDims()
	return bodyHeight
}

func (m *AppModel) renderHelpOverlay() string {
	if m.useCompactHelpOverlay() {
		return m.renderCompactHelpOverlay()
	}
	innerWidth, bodyHeight := m.helpModalDims()
	bodyLines := helpPageBodyLines(m.helpPage)
	scrollable := len(bodyLines) > bodyHeight
	m.clampHelpScroll(len(bodyLines), bodyHeight)

	footer := helpModalFooter
	if scrollable {
		footer = helpModalScrollFoot
	}

	blankLine := m.styled(helpBodyStyle, strings.Repeat(" ", innerWidth))
	rows := make([]string, 0, bodyHeight+8)
	rows = append(rows, m.styled(helpTitleStyle, padRightToWidth(truncateToWidth(helpModalTitle, innerWidth), innerWidth)))
	rows = append(rows, blankLine)
	rows = append(rows, m.renderHelpTabBar(m.helpPage, innerWidth)...)
	rows = append(rows, blankLine)

	for i := 0; i < bodyHeight; i++ {
		line := ""
		idx := m.helpScrollOffset + i
		if idx >= 0 && idx < len(bodyLines) {
			line = truncateToWidth(bodyLines[idx], innerWidth)
		}
		rows = append(rows, m.styled(helpBodyStyle, padRightToWidth(line, innerWidth)))
	}
	rows = append(rows, blankLine)
	rows = append(rows, m.styled(helpFooterStyle, padRightToWidth(truncateToWidth(footer, innerWidth), innerWidth)))

	helpText := strings.Join(rows, "\n")
	return m.renderModalFrame(helpText)
}

func (m *AppModel) renderCompactHelpOverlay() string {
	w := m.width
	if w < 1 {
		w = 1
	}
	h := m.height
	if h < 1 {
		h = 1
	}
	bodyLines := helpPageBodyLines(m.helpPage)
	rows := make([]string, 0, h)
	rows = append(rows, m.styled(helpTitleStyle, padRightToWidth(truncateToWidth(helpModalTitle, w), w)))
	bodyRows := h - 2
	if bodyRows < 0 {
		bodyRows = 0
	}
	m.clampHelpScroll(len(bodyLines), m.helpVisibleBodyHeight())
	for i := 0; i < bodyRows; i++ {
		line := ""
		idx := m.helpScrollOffset + i
		if idx >= 0 && idx < len(bodyLines) {
			line = truncateToWidth(bodyLines[idx], w)
		}
		rows = append(rows, m.styled(helpBodyStyle, padRightToWidth(line, w)))
	}
	if h >= 2 {
		rows = append(rows, m.styled(helpFooterStyle, padRightToWidth(truncateToWidth(helpModalScrollFoot, w), w)))
	}
	return strings.Join(rows, "\n")
}
