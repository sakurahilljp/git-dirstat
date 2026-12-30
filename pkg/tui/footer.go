package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const footerRightPinnedDefault = "[?] Help  [Q] Quit"
const footerRightPinnedInput = "[Ctrl+C] Quit"

type footerHint struct {
	text     string
	priority int // 1 = highest, 2 = medium, 3 = lowest
}

// formatKeyHintRow lays out keybinding hints on a single row with rightPinned
// anchored to the right edge. When all items do not fit, lower-priority items
// are omitted whole (preserving original display order) with a single trailing
// ellipsis rather than truncating mid-token.
func formatKeyHintRow(items []footerHint, rightPinned string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	rightW := lipgloss.Width(rightPinned)
	if rightPinned != "" && rightW >= maxWidth {
		return truncateToWidth(rightPinned, maxWidth)
	}

	var nonEmpty []footerHint
	for _, it := range items {
		if it.text != "" {
			nonEmpty = append(nonEmpty, it)
		}
	}

	joinAll := func(sep string) (string, int) {
		if len(nonEmpty) == 0 {
			return "", 0
		}
		parts := make([]string, len(nonEmpty))
		for i, it := range nonEmpty {
			parts[i] = it.text
		}
		s := strings.Join(parts, sep)
		return s, lipgloss.Width(s)
	}

	combineLeftRight := func(left, right string, width int) string {
		if right == "" {
			return truncateToWidth(left, width)
		}
		if left == "" {
			if width > rightW {
				return strings.Repeat(" ", width-rightW) + right
			}
			return right
		}
		gap := width - lipgloss.Width(left) - rightW
		if gap < 1 {
			gap = 1
		}
		return left + strings.Repeat(" ", gap) + right
	}

	minGap := 0
	if rightPinned != "" {
		minGap = 2
	}

	// 1. Try full fit with double-space separator.
	if joined, w := joinAll("  "); w+minGap+rightW <= maxWidth {
		return combineLeftRight(joined, rightPinned, maxWidth)
	}

	// 2. Try full fit with single-space separator.
	if joined, w := joinAll(" "); w+minGap+rightW <= maxWidth {
		return combineLeftRight(joined, rightPinned, maxWidth)
	}

	// 3. Priority-based whole-item selection with single trailing ellipsis.
	availLeft := maxWidth - rightW - minGap
	if availLeft <= 0 {
		return combineLeftRight("", rightPinned, maxWidth)
	}

	var left string
	if availLeft >= 2 {
		budget := availLeft - 2 // Reserve " …"
		order := make([]int, len(nonEmpty))
		for i := range order {
			order[i] = i
		}
		sort.SliceStable(order, func(i, j int) bool {
			pi := nonEmpty[order[i]].priority
			pj := nonEmpty[order[j]].priority
			if pi != pj {
				return pi < pj
			}
			return order[i] < order[j]
		})

		picked := make([]int, 0, len(nonEmpty))
		used := 0
		for _, idx := range order {
			w := lipgloss.Width(nonEmpty[idx].text)
			sepW := 0
			if len(picked) > 0 {
				sepW = 1
			}
			if used+sepW+w <= budget {
				picked = append(picked, idx)
				used += sepW + w
			}
		}

		if len(picked) > 0 {
			sort.Ints(picked)
			parts := make([]string, len(picked))
			for i, idx := range picked {
				parts[i] = nonEmpty[idx].text
			}
			left = strings.Join(parts, " ") + " …"
		} else {
			left = "…"
		}
	} else {
		left = "…"
	}

	return combineLeftRight(left, rightPinned, maxWidth)
}

func (m *AppModel) renderTwoRowFooter(statusLine string, hints []footerHint, rightPinned string) string {
	width := m.width
	if width < 1 {
		width = 1
	}

	if m.opts.NoColor {
		row1 := truncateToWidth(statusLine, width)
		row2 := formatKeyHintRow(hints, rightPinned, width)
		return row1 + "\n" + row2
	}

	if width <= 2 {
		row1 := statusBarStyle.Padding(0, 0).Width(width).Render(truncateToWidth(statusLine, width))
		row2 := keyHintBarStyle.Padding(0, 0).Width(width).Render(formatKeyHintRow(hints, rightPinned, width))
		return row1 + "\n" + row2
	}

	innerW := width - 2
	row1 := statusBarStyle.Width(width).Render(truncateToWidth(statusLine, innerW))
	row2 := keyHintBarStyle.Width(width).Render(formatKeyHintRow(hints, rightPinned, innerW))
	return row1 + "\n" + row2
}

func (m *AppModel) renderInputTwoRowFooter(inputLine string, hints []footerHint) string {
	width := m.width
	if width < 1 {
		width = 1
	}

	var row2 string
	if m.opts.NoColor {
		inputLine = truncateToWidth(inputLine, width)
		row2 = formatKeyHintRow(hints, footerRightPinnedInput, width)
	} else if width <= 2 {
		row2 = keyHintBarStyle.Padding(0, 0).Width(width).Render(formatKeyHintRow(hints, footerRightPinnedInput, width))
	} else {
		innerW := width - 2
		row2 = keyHintBarStyle.Width(width).Render(formatKeyHintRow(hints, footerRightPinnedInput, innerW))
	}
	return inputLine + "\n" + row2
}

func (m *AppModel) renderFooter() string {
	if m.isFiltering {
		view := m.filterInput.View()
		if m.opts.NoColor {
			view = sanitizeDiffLine(view)
		}
		return m.renderInputTwoRowFooter(view, []footerHint{
			{text: "[Enter/Esc] Done", priority: 1},
		})
	}

	if m.isDetailSearching {
		badge := m.detailSearchStatusBadge()
		view := m.detailSearchInput.View()
		if m.opts.NoColor {
			view = sanitizeDiffLine(view)
		}
		if badge != "" && lipgloss.Width(view)+2+lipgloss.Width(badge) <= m.width {
			badgeText := badge
			if !m.opts.NoColor {
				badgeText = diffMetaStyle.Render(badge)
			}
			view = view + "  " + badgeText
		}
		return m.renderInputTwoRowFooter(view, []footerHint{
			{text: "[Enter] Confirm", priority: 1},
			{text: "[Esc] Cancel", priority: 1},
		})
	}

	blameEnabled := m.hasBlameLoader() && m.opts.DiffLoader != nil
	logEnabled := m.hasLogLoader()

	if m.focus == focusDetail {
		statusLine, hints := m.detailFooterParts(blameEnabled, logEnabled)
		return m.renderTwoRowFooter(statusLine, hints, footerRightPinnedDefault)
	}

	statusLine, hints := m.treeFooterParts(blameEnabled, logEnabled)
	return m.renderTwoRowFooter(statusLine, hints, footerRightPinnedDefault)
}

func (m *AppModel) paneWidthStatusPart() string {
	if m.width < minTwoPaneWidth || m.paneWidthOffset == 0 {
		return ""
	}
	return fmt.Sprintf("Width: %+d", m.paneWidthOffset)
}

func (m *AppModel) detailFooterParts(blameEnabled, logEnabled bool) (string, []footerHint) {
	focusLabel := "Diff"
	if logEnabled && m.logMode == logModeOneline {
		focusLabel = "Log (Oneline)"
	} else if logEnabled && m.logMode == logModeDetail {
		focusLabel = "Log (Detail)"
	} else if m.showBlame && blameEnabled {
		if m.opts.ShowBlameDate {
			focusLabel = "Blame+Date"
		} else {
			focusLabel = "Blame"
		}
	}

	if m.detailSearchQuery != "" {
		displayQuery := truncateToWidth(sanitizeBlameField(m.detailSearchQuery), 20)
		badge := m.detailSearchStatusBadge()
		statusParts := []string{"Focus: " + focusLabel, fmt.Sprintf("/%s %s", displayQuery, badge)}
		if m.isDiffViewActive() && m.effectiveIgnoreWhitespace() {
			statusParts = append(statusParts, "IgnoreWS: on")
		}
		if m.isBlameViewActive() && !m.highlightSameCommit {
			statusParts = append(statusParts, "Highlight: off")
		}
		statusLine := strings.Join(statusParts, "  |  ")
		hints := []footerHint{
			{text: "[n/N] Match", priority: 1},
			{text: "[Esc] Clear", priority: 1},
			{text: "[/] Search", priority: 2},
			{text: "[Tab] Tree", priority: 2},
		}
		return statusLine, hints
	}

	statusParts := []string{"Focus: " + focusLabel}
	if m.isDiffViewActive() && m.effectiveIgnoreWhitespace() {
		statusParts = append(statusParts, "IgnoreWS: on")
	}
	if m.isBlameViewActive() && !m.highlightSameCommit {
		statusParts = append(statusParts, "Highlight: off")
	}
	if w := m.paneWidthStatusPart(); w != "" {
		statusParts = append(statusParts, w)
	}
	statusLine := strings.Join(statusParts, "  |  ")

	curr := m.currentNode()
	blameSwitchable := blameEnabled && curr != nil && !curr.IsDir
	searchHint := "[/] Filter"
	if m.canSearchDetail() {
		searchHint = "[/] Search"
	}
	drillAvailable := m.opts.CommitFilesLoader != nil && ((logEnabled && m.logMode != logModeNone) || (blameEnabled && curr != nil && !curr.IsDir))

	var hints []footerHint
	switch {
	case logEnabled && m.logMode == logModeOneline:
		hints = append(hints, footerHint{text: "[↑/↓/j/k] Line", priority: 3})
		hints = append(hints, footerHint{text: "[Space] Commit", priority: 2})
		if drillAvailable {
			hints = append(hints, footerHint{text: "[Enter] Files", priority: 1})
		}
		hints = append(hints,
			footerHint{text: "[l] Log", priority: 1},
			footerHint{text: "[L] Detail", priority: 1},
		)
		if blameSwitchable {
			hints = append(hints, footerHint{text: "[b/B] Blame", priority: 1})
		}
		hints = append(hints,
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	case logEnabled && m.logMode == logModeDetail:
		hints = append(hints, footerHint{text: "[↑/↓/j/k] Line", priority: 3})
		hints = append(hints, footerHint{text: "[d/u/PgUp/PgDn] Page", priority: 3})
		if drillAvailable {
			hints = append(hints, footerHint{text: "[Enter] Files", priority: 1})
		}
		hints = append(hints,
			footerHint{text: "[l] Log", priority: 1},
			footerHint{text: "[L] Detail", priority: 1},
		)
		if blameSwitchable {
			hints = append(hints, footerHint{text: "[b/B] Blame", priority: 1})
		}
		hints = append(hints,
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	case blameEnabled && m.showBlame:
		hlHint := "[h] Highlight"
		if !m.highlightSameCommit {
			hlHint = "[h] Highlight:off"
		}
		hints = append(hints,
			footerHint{text: "[↑/↓/j/k] Line", priority: 3},
			footerHint{text: "[S-↑/↓/K/J] Same", priority: 2},
			footerHint{text: hlHint, priority: 1},
			footerHint{text: "[Space] Commit", priority: 2},
		)
		if drillAvailable {
			hints = append(hints, footerHint{text: "[Enter] Files", priority: 1})
		}
		hints = append(hints,
			footerHint{text: "[b] Blame+Date", priority: 1},
			footerHint{text: "[B] Blame", priority: 1},
		)
		if logEnabled {
			hints = append(hints, footerHint{text: "[l/L] Log", priority: 1})
		}
		hints = append(hints,
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	case blameEnabled:
		hints = append(hints, footerHint{text: "[↑/↓/j/k] Line", priority: 3})
		if m.isDiffViewActive() {
			hints = append(hints,
				footerHint{text: "[[/]] Hunk", priority: 1},
				footerHint{text: "[{/}] Signal", priority: 2},
			)
			if m.canToggleIgnoreWhitespace() {
				wsHint := "[w] IgnoreWS"
				if m.ignoreWhitespace {
					wsHint = "[w] IgnoreWS:on"
				}
				hints = append(hints, footerHint{text: wsHint, priority: 1})
			}
		}
		hints = append(hints, footerHint{text: "[Space] Commit", priority: 2})
		if drillAvailable {
			hints = append(hints, footerHint{text: "[Enter] Files", priority: 1})
		}
		hints = append(hints,
			footerHint{text: "[b] Blame+Date", priority: 1},
			footerHint{text: "[B] Blame", priority: 1},
		)
		if logEnabled {
			hints = append(hints, footerHint{text: "[l/L] Log", priority: 1})
		} else {
			hints = append(hints, footerHint{text: "[g/G] Top/End", priority: 3})
		}
		hints = append(hints,
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	case logEnabled:
		hints = append(hints, footerHint{text: "[↑/↓/j/k] Line", priority: 3})
		if m.isDiffViewActive() {
			hints = append(hints,
				footerHint{text: "[[/]] Hunk", priority: 1},
				footerHint{text: "[{/}] Signal", priority: 2},
			)
			if m.canToggleIgnoreWhitespace() {
				wsHint := "[w] IgnoreWS"
				if m.ignoreWhitespace {
					wsHint = "[w] IgnoreWS:on"
				}
				hints = append(hints, footerHint{text: wsHint, priority: 1})
			}
		}
		hints = append(hints,
			footerHint{text: "[l] Log", priority: 1},
			footerHint{text: "[L] Detail", priority: 1},
			footerHint{text: "[g/G] Top/End", priority: 3},
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	default:
		hints = append(hints, footerHint{text: "[↑/↓/j/k] Line", priority: 3})
		if m.isDiffViewActive() {
			hints = append(hints,
				footerHint{text: "[[/]] Hunk", priority: 1},
				footerHint{text: "[{/}] Signal", priority: 2},
			)
			if m.canToggleIgnoreWhitespace() {
				wsHint := "[w] IgnoreWS"
				if m.ignoreWhitespace {
					wsHint = "[w] IgnoreWS:on"
				}
				hints = append(hints, footerHint{text: wsHint, priority: 1})
			}
		}
		hints = append(hints,
			footerHint{text: "[d/u/PgUp/PgDn] Page", priority: 3},
			footerHint{text: "[g/G] Top/End", priority: 3},
			footerHint{text: searchHint, priority: 1},
			footerHint{text: "[Tab/Esc] Tree", priority: 2},
		)
	}

	hints = append(hints, footerHint{text: "[</>] Width", priority: 3})
	return statusLine, hints
}

func (m *AppModel) treeFooterParts(blameEnabled, logEnabled bool) (string, []footerHint) {
	statusParts := []string{fmt.Sprintf("Sort: %s", m.opts.SortField)}
	if m.filterQuery != "" {
		statusParts = append(statusParts, fmt.Sprintf("Filter: %q ([Esc] Clear)", truncateToWidth(sanitizeBlameField(m.filterQuery), 20)))
	}
	if m.authorFilterKey != "" {
		statusParts = append(statusParts, "Author: "+truncateToWidth(sanitizeBlameField(m.authorFilterName), 20)+" ([Esc] Clear)")
	}
	if m.threshold != thresholdOff {
		statusParts = append(statusParts, fmt.Sprintf("Min: %s (%d hidden)", m.threshold.Label(), m.thresholdHiddenFiles))
	}
	if m.hasRiskLoader() {
		if m.riskLoading && m.isRiskActive() {
			statusParts = append(statusParts, "Analyzing risk...")
		} else if m.riskMode == riskModeBadge {
			statusParts = append(statusParts, "Risk: badge")
		} else if m.riskMode == riskModeFull {
			statusParts = append(statusParts, "Risk: full")
		}
	}
	if m.hasSignalLoader() {
		if m.signalLoading && m.isSignalActive() {
			statusParts = append(statusParts, "Scanning signals...")
		} else if m.signalErr != nil && m.isSignalActive() {
			statusParts = append(statusParts, "Signals: error")
		} else if m.signalMode == signalModeBadge {
			statusParts = append(statusParts, "Signals: badge")
		} else if m.signalMode == signalModeOnly {
			statusParts = append(statusParts, fmt.Sprintf("Signals: only (%d hidden)", m.signalHiddenFiles))
		}
	}
	if m.isDiffViewActive() && m.effectiveIgnoreWhitespace() {
		statusParts = append(statusParts, "IgnoreWS: on")
	}
	if w := m.paneWidthStatusPart(); w != "" {
		statusParts = append(statusParts, w)
	}
	statusLine := strings.Join(statusParts, "  |  ")

	hints := []footerHint{
		{text: "[↑/↓/j/k] Move", priority: 3},
		{text: "[Space/Enter] Toggle", priority: 3},
		{text: "[Tab] Focus", priority: 1},
	}
	if blameEnabled {
		hints = append(hints, footerHint{text: "[b/B] Blame", priority: 1})
	}
	if logEnabled {
		hints = append(hints,
			footerHint{text: "[l/L] Log", priority: 1},
		)
	}
	if m.hasCommitListLoader() {
		hints = append(hints,
			footerHint{text: "[C] Commits", priority: 2},
		)
	}
	hints = append(hints,
		footerHint{text: "[o/O] All", priority: 3},
		footerHint{text: "[s] Sort", priority: 2},
		footerHint{text: "[p] %", priority: 3},
		footerHint{text: "[g] Graph", priority: 3},
	)
	if m.hasRiskLoader() {
		switch m.riskMode {
		case riskModeBadge:
			hints = append(hints, footerHint{text: "[c] Risk:badge", priority: 1})
		case riskModeFull:
			hints = append(hints, footerHint{text: "[c] Risk:full", priority: 1})
		default:
			hints = append(hints, footerHint{text: "[c] Risk", priority: 2})
		}
	}
	if m.hasSignalLoader() {
		switch m.signalMode {
		case signalModeBadge:
			hints = append(hints, footerHint{text: "[!] Signals:badge", priority: 1})
		case signalModeOnly:
			hints = append(hints, footerHint{text: "[!] Signals:only", priority: 1})
		default:
			hints = append(hints, footerHint{text: "[!] Signals", priority: 2})
		}
	}
	minPriority := 2
	if m.threshold != thresholdOff {
		minPriority = 1
	}
	hints = append(hints,
		footerHint{text: "[S] Summary", priority: 2},
		footerHint{text: "[t] Min", priority: minPriority},
		footerHint{text: "[</>] Width", priority: 3},
		footerHint{text: "[/] Filter", priority: 1},
	)
	if m.isDiffViewActive() && m.opts.DiffLoader != nil {
		wsHint := "[w] IgnoreWS"
		if m.effectiveIgnoreWhitespace() {
			wsHint = "[w] IgnoreWS:on"
		}
		hints = append(hints, footerHint{text: wsHint, priority: 3})
	}

	return statusLine, hints
}
