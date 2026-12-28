package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type signalDisplayMode int

const (
	signalModeOff signalDisplayMode = iota
	signalModeBadge
	signalModeOnly
)

type signalLoadedMsg struct {
	report model.SignalReport
	err    error
}

func (m *AppModel) hasSignalLoader() bool {
	return m.opts.SignalLoader != nil
}

func (m *AppModel) isSignalActive() bool {
	return m.hasSignalLoader() && m.signalMode != signalModeOff
}

func (m *AppModel) isSignalOnly() bool {
	return m.hasSignalLoader() && m.signalMode == signalModeOnly
}

func (m *AppModel) setSignalMode(mode signalDisplayMode) tea.Cmd {
	if !m.hasSignalLoader() {
		return nil
	}
	prevPath := ""
	if curr := m.currentNode(); curr != nil {
		prevPath = curr.Path
	}
	m.signalMode = mode
	m.rebuildVisibleNodes()
	if prevPath != "" {
		for i, fn := range m.visibleNodes {
			if fn.node != nil && fn.node.Path == prevPath {
				m.cursor = i
				break
			}
		}
	}
	m.adjustScroll()
	selCmd := m.onSelectionChanged()
	if mode != signalModeOff && !m.signalLoaded && !m.signalLoading {
		m.signalLoading = true
		return batchCmds(selCmd, m.startSignalLoad())
	}
	return selCmd
}

func (m *AppModel) cycleSignalMode() tea.Cmd {
	if !m.hasSignalLoader() {
		return nil
	}
	switch m.signalMode {
	case signalModeOff:
		return m.setSignalMode(signalModeBadge)
	case signalModeBadge:
		return m.setSignalMode(signalModeOnly)
	default:
		return m.setSignalMode(signalModeOff)
	}
}

func (m *AppModel) startSignalLoad() tea.Cmd {
	if !m.hasSignalLoader() {
		return nil
	}
	m.cancelSignalLoad()
	loader := m.opts.SignalLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.signalCancel = cancel
	return func() tea.Msg {
		defer cancel()
		rep, err := loader(ctx)
		return signalLoadedMsg{report: rep, err: err}
	}
}

func (m *AppModel) cancelSignalLoad() {
	cancelLoadFunc(&m.signalCancel)
}

func (m *AppModel) invalidateSignalLoad() {
	m.cancelSignalLoad()
	m.signalLoading = false
}

func (m *AppModel) nodeSignals(n *model.TreeNode) (model.SignalCounts, bool) {
	if m.signalReport == nil || n == nil {
		return model.SignalCounts{}, false
	}
	var c model.SignalCounts
	var ok bool
	if n.IsDir {
		c, ok = m.signalReport.Dirs[model.NormalizeRiskDirPath(n.Path)]
	} else {
		key := model.NormalizeRiskFilePath(n.Path)
		if key != "" {
			c, ok = m.signalReport.Files[key]
		}
	}
	if !ok || c.Total <= 0 {
		return model.SignalCounts{}, false
	}
	return c, true
}

func (m *AppModel) styleForSignalSeverity(sev model.SignalSeverity) lipgloss.Style {
	if sev == model.SignalHigh {
		return signalHighStyle
	}
	return signalWarnStyle
}

func (m *AppModel) signalBadgeSegments(counts model.SignalCounts, hl rowHighlight) []styledSegment {
	if counts.Total <= 0 {
		return nil
	}
	prefix := "?"
	if counts.High > 0 {
		prefix = "!"
	}
	st := m.signalStyleForHighlight(counts.MaxSeverity(), hl)
	return []styledSegment{
		{text: fmt.Sprintf("[%s%d]", prefix, counts.Total), style: st},
	}
}

func (m *AppModel) signalSummarySegments(counts model.SignalCounts) []styledSegment {
	if counts.Total <= 0 {
		return nil
	}
	summary := counts.FormatSummary()
	if summary == "" {
		return nil
	}
	return []styledSegment{
		{text: "  |  Signals: "},
		{text: summary, style: m.styleForSignalSeverity(counts.MaxSeverity())},
	}
}

func (m *AppModel) signalStyleForHighlight(sev model.SignalSeverity, _ rowHighlight) lipgloss.Style {
	// Preserve high-contrast pill backgrounds even on the active cursor row.
	return m.styleForSignalSeverity(sev)
}

func projectSignalSpans(spans []model.SignalSpan, chunkStart, chunkEnd int) []model.SignalSpan {
	if len(spans) == 0 || chunkStart >= chunkEnd {
		return nil
	}
	var out []model.SignalSpan
	for _, sp := range spans {
		if sp.End <= chunkStart {
			continue
		}
		if sp.Start >= chunkEnd {
			break
		}
		s := sp.Start
		if s < chunkStart {
			s = chunkStart
		}
		e := sp.End
		if e > chunkEnd {
			e = chunkEnd
		}
		out = append(out, model.SignalSpan{
			Start:    s - chunkStart,
			End:      e - chunkStart,
			Kind:     sp.Kind,
			Severity: sp.Severity,
		})
	}
	return out
}

// wrapLineWithSpansAndSignals wraps plain text and keeps both search spans and
// added-line signal spans aligned across wrapped lines.
func wrapLineWithSpansAndSignals(text string, maxWidth int, searchSpans []textSpan, signalSpans []model.SignalSpan) ([]string, [][]textSpan, [][]model.SignalSpan) {
	if len(signalSpans) == 0 {
		lines, ws := wrapLineWithSpans(text, maxWidth, searchSpans)
		return lines, ws, nil
	}
	if maxWidth <= 0 || text == "" {
		return []string{text}, [][]textSpan{searchSpans}, [][]model.SignalSpan{signalSpans}
	}
	runes := []rune(text)
	if lipgloss.Width(text) <= maxWidth {
		return []string{text}, [][]textSpan{searchSpans}, [][]model.SignalSpan{signalSpans}
	}
	var lines []string
	var lineSearch [][]textSpan
	var lineSignals [][]model.SignalSpan
	chunkStart := 0
	curWidth := 0
	for i, r := range runes {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			lines = append(lines, string(runes[chunkStart:i]))
			lineSearch = append(lineSearch, projectSpans(searchSpans, chunkStart, i))
			lineSignals = append(lineSignals, projectSignalSpans(signalSpans, chunkStart, i))
			chunkStart = i
			curWidth = 0
		}
		curWidth += rw
	}
	if chunkStart < len(runes) || len(lines) == 0 {
		lines = append(lines, string(runes[chunkStart:]))
		lineSearch = append(lineSearch, projectSpans(searchSpans, chunkStart, len(runes)))
		lineSignals = append(lineSignals, projectSignalSpans(signalSpans, chunkStart, len(runes)))
	}
	return lines, lineSearch, lineSignals
}

// renderTextWithSearchAndSignals renders a single wrapped diff line, applying
// priority: search match > signal keyword > base style.
func (m *AppModel) renderTextWithSearchAndSignals(text string, baseStyle, matchStyle lipgloss.Style, hl rowHighlight, searchSpans []textSpan, signalSpans []model.SignalSpan) string {
	if m.opts.NoColor {
		return text
	}
	if len(signalSpans) == 0 {
		return renderTextWithSpans(text, baseStyle, matchStyle, searchSpans, false)
	}
	if len(searchSpans) == 0 {
		runes := []rune(text)
		var b strings.Builder
		pos := 0
		for _, sp := range signalSpans {
			s := max(sp.Start, pos)
			e := min(sp.End, len(runes))
			if s >= e {
				continue
			}
			if s > pos {
				b.WriteString(baseStyle.Render(string(runes[pos:s])))
			}
			b.WriteString(m.signalStyleForHighlight(sp.Severity, hl).Render(string(runes[s:e])))
			pos = e
		}
		if pos < len(runes) {
			b.WriteString(baseStyle.Render(string(runes[pos:])))
		}
		return b.String()
	}

	// Merge search spans (higher priority) over signal spans without overlap.
	runes := []rune(text)
	n := len(runes)
	const (
		kindBase byte = iota
		kindSignalWarn
		kindSignalHigh
		kindSearch
	)
	kindAt := make([]byte, n)
	for _, sp := range signalSpans {
		s := max(sp.Start, 0)
		e := min(sp.End, n)
		k := kindSignalWarn
		if sp.Severity == model.SignalHigh {
			k = kindSignalHigh
		}
		for idx := s; idx < e; idx++ {
			kindAt[idx] = k
		}
	}
	for _, sp := range searchSpans {
		s := max(sp.start, 0)
		e := min(sp.end, n)
		for idx := s; idx < e; idx++ {
			kindAt[idx] = kindSearch
		}
	}
	styleForKind := func(k byte) lipgloss.Style {
		switch k {
		case kindSignalHigh:
			return m.signalStyleForHighlight(model.SignalHigh, hl)
		case kindSignalWarn:
			return m.signalStyleForHighlight(model.SignalWarn, hl)
		case kindSearch:
			return matchStyle
		default:
			return baseStyle
		}
	}
	var b strings.Builder
	for i := 0; i < n; {
		k := kindAt[i]
		j := i + 1
		for j < n && kindAt[j] == k {
			j++
		}
		b.WriteString(styleForKind(k).Render(string(runes[i:j])))
		i = j
	}
	return b.String()
}

// buildSignalLineData computes per-line signal spans (aligned with expanded line text)
// and aggregate file counts across added diff lines.
func buildSignalLineData(expandedLines []string, kinds []diffLineKind) ([][]model.SignalSpan, model.SignalCounts) {
	var total model.SignalCounts
	perLine := make([][]model.SignalSpan, len(expandedLines))
	for i, expanded := range expandedLines {
		if kinds[i] != diffLineAdded {
			continue
		}
		spans := model.FindLineSignalSpans(expanded, true)
		if len(spans) == 0 {
			continue
		}
		perLine[i] = spans
		for _, sp := range spans {
			total.AddMatch(sp.Kind, sp.Severity)
		}
	}
	return perLine, total
}

func signalLineIndices(lines []detailLogicalLine) []int {
	var out []int
	for i, l := range lines {
		if l.hasSignal {
			out = append(out, i)
		}
	}
	return out
}

func (m *AppModel) handleSignalLoaded(msg signalLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	m.cancelSignalLoad()
	m.signalLoading = false
	if isCanceled {
		return nil
	}
	m.signalLoaded = true
	if msg.err != nil {
		m.signalErr = msg.err
	} else {
		rep := msg.report
		m.signalReport = &rep
		m.signalErr = nil
	}
	if m.isSignalOnly() {
		prevPath := ""
		prevIsDir := false
		if curr := m.currentNode(); curr != nil {
			prevPath = curr.Path
			prevIsDir = curr.IsDir
		}
		m.rebuildVisibleNodes()
		if prevPath != "" {
			for i, fn := range m.visibleNodes {
				if fn.node != nil && fn.node.Path == prevPath {
					m.cursor = i
					break
				}
			}
		}
		m.adjustScroll()
		afterPath := ""
		afterIsDir := false
		if curr := m.currentNode(); curr != nil {
			afterPath = curr.Path
			afterIsDir = curr.IsDir
		}
		changed := afterPath != prevPath || afterIsDir != prevIsDir
		if m.drill != nil {
			if changed {
				m.drill.mainSelectionDirty = true
			}
			return nil
		}
		if m.leftMode != leftPaneTree {
			return nil
		}
		return m.onSelectionChanged()
	}
	return nil
}

func (m *AppModel) jumpDiffSignal(dir int) tea.Cmd {
	if !m.isDiffViewActive() || len(m.detailLines) == 0 {
		return nil
	}
	indices := signalLineIndices(m.detailLines)
	target, ok := nextWrappedIndex(indices, m.detailCursor, dir)
	if !ok {
		return nil
	}
	m.pendingLineSync = pendingLineSync{}
	m.detailSearchPendingJump = false
	cmd := m.setDetailCursor(target)
	m.alignDetailCursorNearTop()
	m.ensureDetailCursorVisible()
	return cmd
}

func (m *AppModel) jumpDrillDiffSignal(dir int) {
	d := m.drill
	if d == nil {
		return
	}
	curr := d.currentNode()
	if curr == nil || curr.IsDir || len(d.detailLines) == 0 {
		return
	}
	indices := signalLineIndices(d.detailLines)
	target, ok := nextWrappedIndex(indices, d.detailCursor, dir)
	if !ok {
		return
	}
	d.searchPendingJump = false
	d.setDetailCursor(target)
	d.alignDetailCursorNearTop()
	d.ensureDetailCursorVisible()
}

func nextWrappedIndex(indices []int, cursor, dir int) (int, bool) {
	if len(indices) == 0 {
		return 0, false
	}
	if dir >= 0 {
		for _, idx := range indices {
			if idx > cursor {
				return idx, true
			}
		}
		return indices[0], true
	}
	for i := len(indices) - 1; i >= 0; i-- {
		if indices[i] < cursor {
			return indices[i], true
		}
	}
	return indices[len(indices)-1], true
}
