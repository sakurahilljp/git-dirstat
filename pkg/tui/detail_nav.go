package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type detailLineCommitKind int

const (
	commitKindNone detailLineCommitKind = iota
	commitKindLocal
	commitKindCommit
)

type detailLogicalLine struct {
	commitKind   detailLineCommitKind
	commitHash   string
	diffKind     diffLineKind
	hasSignal    bool
	oldLineNo    int
	newLineNo    int
	sourceLineNo int
}

type pendingLineSync struct {
	active        bool
	toBlame       bool // true: Diff->Blame, false: Blame->Diff
	oldLineNo     int
	newLineNo     int
	sourceLineNo  int
	fromDeleted   bool
	fromTopCursor bool
}

func (m *AppModel) moveDetailCursor(delta int) tea.Cmd {
	m.pendingLineSync = pendingLineSync{}
	if len(m.detailLines) == 0 {
		m.detailCursor = 0
		return nil
	}
	next := m.detailCursor + delta
	if next < 0 {
		next = 0
	}
	if next >= len(m.detailLines) {
		next = len(m.detailLines) - 1
	}
	if next == m.detailCursor {
		m.ensureDetailCursorVisible()
		return nil
	}
	m.detailSearchPendingJump = false
	m.detailCursor = next
	m.ensureDetailCursorVisible()
	return m.ensureSelectedCommitLoaded()
}

func (m *AppModel) setDetailCursor(index int) tea.Cmd {
	m.pendingLineSync = pendingLineSync{}
	if len(m.detailLines) == 0 {
		m.detailCursor = 0
		return nil
	}
	if index < 0 {
		index = 0
	}
	if index >= len(m.detailLines) {
		index = len(m.detailLines) - 1
	}
	if index == m.detailCursor {
		m.detailSearchPendingJump = false
		m.ensureDetailCursorVisible()
		return nil
	}
	m.detailSearchPendingJump = false
	m.detailCursor = index
	m.ensureDetailCursorVisible()
	return m.ensureSelectedCommitLoaded()
}

func (m *AppModel) applyDetailSearchAfterModeChange(modeChanged, loading bool) tea.Cmd {
	if !modeChanged || m.detailSearchQuery == "" {
		return nil
	}
	if loading {
		m.detailSearchPendingJump = true
		return nil
	}
	m.detailSearchPendingJump = false
	if len(m.detailSearchMatches) > 0 {
		return m.setDetailCursor(m.detailSearchMatches[0])
	}
	return nil
}

func sameCommitBlockStarts(lines []detailLogicalLine, active detailLogicalLine) []int {
	var starts []int
	prevMatch := false
	for i, l := range lines {
		match := isSameCommitLine(active, l)
		if match && !prevMatch {
			starts = append(starts, i)
		}
		prevMatch = match
	}
	return starts
}

func (m *AppModel) jumpSameCommitBlock(dir int) tea.Cmd {
	if !m.showBlame || !m.hasBlameLoader() || len(m.detailLines) == 0 {
		return nil
	}
	if m.detailCursor < 0 || m.detailCursor >= len(m.detailLines) {
		return nil
	}
	active := m.detailLines[m.detailCursor]
	starts := sameCommitBlockStarts(m.detailLines, active)
	if len(starts) <= 1 {
		return nil
	}

	curBlockIdx := 0
	for i, s := range starts {
		if s <= m.detailCursor {
			curBlockIdx = i
		} else {
			break
		}
	}

	var targetIdx int
	if dir >= 0 {
		targetIdx = (curBlockIdx + 1) % len(starts)
	} else {
		targetIdx = (curBlockIdx - 1 + len(starts)) % len(starts)
	}
	return m.setDetailCursor(starts[targetIdx])
}

func (m *AppModel) isDiffViewActive() bool {
	if (m.showBlame && m.hasBlameLoader()) || (m.logMode != logModeNone && m.hasLogLoader()) || m.opts.DiffLoader == nil {
		return false
	}
	curr := m.currentNode()
	return curr != nil && !curr.IsDir
}

func diffHunkStarts(lines []detailLogicalLine) []int {
	var starts []int
	for i, l := range lines {
		if l.diffKind == diffLineHunkHeader {
			starts = append(starts, i)
		}
	}
	return starts
}

func (m *AppModel) jumpDiffHunk(dir int) tea.Cmd {
	if !m.isDiffViewActive() || len(m.detailLines) == 0 {
		return nil
	}
	hunks := diffHunkStarts(m.detailLines)
	if len(hunks) == 0 {
		return nil
	}

	var target int
	if dir >= 0 {
		target = hunks[0]
		for _, idx := range hunks {
			if idx > m.detailCursor {
				target = idx
				break
			}
		}
	} else {
		target = hunks[len(hunks)-1]
		for i := len(hunks) - 1; i >= 0; i-- {
			if hunks[i] < m.detailCursor {
				target = hunks[i]
				break
			}
		}
	}

	cmd := m.setDetailCursor(target)
	m.alignDetailCursorNearTop()
	m.ensureDetailCursorVisible()
	return cmd
}

func (m *AppModel) alignDetailCursorNearTop() {
	if len(m.detailLineRowStart) == 0 || m.detailCursor < 0 || m.detailCursor >= len(m.detailLineRowStart) {
		return
	}
	vpHeight := m.detailViewport.Height
	if vpHeight <= 0 {
		return
	}
	startRow := m.detailLineRowStart[m.detailCursor]
	maxOff := m.detailViewport.TotalLineCount() - vpHeight
	if maxOff < 0 {
		maxOff = 0
	}
	if startRow > maxOff {
		startRow = maxOff
	}
	if startRow < 0 {
		startRow = 0
	}
	m.detailViewport.SetYOffset(startRow)
}

func (m *AppModel) centerDetailCursor() {
	if len(m.detailLineRowStart) == 0 || m.detailCursor < 0 || m.detailCursor >= len(m.detailLineRowStart) {
		return
	}
	vpHeight := m.detailViewport.Height
	if vpHeight <= 0 {
		return
	}
	startRow := m.detailLineRowStart[m.detailCursor]
	targetOff := startRow - vpHeight/3
	if targetOff < 0 {
		targetOff = 0
	}
	maxOff := m.detailViewport.TotalLineCount() - vpHeight
	if maxOff < 0 {
		maxOff = 0
	}
	if targetOff > maxOff {
		targetOff = maxOff
	}
	m.detailViewport.SetYOffset(targetOff)
}

func findBlameIndexForSync(sourceLines []model.SourceBlameLine, isDeleted bool, oldLineNo, newLineNo int) (int, bool) {
	target := newLineNo
	if isDeleted {
		target = oldLineNo
	}
	if target <= 0 || len(sourceLines) == 0 {
		return 0, false
	}

	bestIdx := 0
	bestDist := -1
	for i, sl := range sourceLines {
		if sl.LineNo == target {
			return i, true
		}
		dist := sl.LineNo - target
		if dist < 0 {
			dist = -dist
		}
		if bestDist < 0 || dist < bestDist {
			bestDist = dist
			bestIdx = i
		}
	}
	return bestIdx, true
}

func findDiffIndexForSync(lines []detailLogicalLine, targetLine int, useOld bool, fromTopCursor bool) (int, bool) {
	if targetLine <= 0 || len(lines) == 0 {
		return 0, false
	}

	if !useOld {
		for i, l := range lines {
			if (l.diffKind == diffLineAdded || l.diffKind == diffLineContext) && l.newLineNo == targetLine {
				return i, true
			}
		}
		for i, l := range lines {
			if l.diffKind == diffLineDeleted && l.newLineNo == targetLine {
				return i, true
			}
		}
		for i, l := range lines {
			if l.diffKind == diffLineHunkHeader && l.newLineNo == targetLine {
				return i, true
			}
		}
	} else {
		for i, l := range lines {
			if (l.diffKind == diffLineDeleted || l.diffKind == diffLineContext) && l.oldLineNo == targetLine {
				return i, true
			}
		}
		for i, l := range lines {
			if l.diffKind == diffLineHunkHeader && l.oldLineNo == targetLine {
				return i, true
			}
		}
	}

	if fromTopCursor {
		return 0, false
	}

	bestIdx := 0
	bestDist := -1
	bestIsContent := false
	for i, l := range lines {
		var isContent bool
		switch l.diffKind {
		case diffLineAdded, diffLineContext, diffLineDeleted:
			isContent = true
		case diffLineHunkHeader:
			isContent = false
		default:
			continue
		}
		ln := l.newLineNo
		if useOld {
			ln = l.oldLineNo
		}
		if ln <= 0 {
			continue
		}
		dist := ln - targetLine
		if dist < 0 {
			dist = -dist
		}
		if bestDist < 0 || dist < bestDist || (dist == bestDist && isContent && !bestIsContent) {
			bestDist = dist
			bestIdx = i
			bestIsContent = isContent
		}
	}
	if bestDist < 0 {
		return 0, false
	}
	return bestIdx, true
}

func (m *AppModel) applyPendingLineSync() tea.Cmd {
	if !m.pendingLineSync.active {
		return nil
	}
	req := m.pendingLineSync
	m.pendingLineSync = pendingLineSync{}
	if m.detailSearchQuery != "" {
		return nil
	}

	curr := m.currentNode()
	if curr == nil || curr.IsDir {
		return nil
	}

	target := 0
	matched := false
	if req.toBlame {
		if !m.showBlame {
			return nil
		}
		bEntry, ok := m.blameCache[curr.Path]
		if !ok || bEntry.err != nil || bEntry.blame.IsBinary || bEntry.blame.Skipped || len(bEntry.blame.SourceLines) == 0 {
			return nil
		}
		target, matched = findBlameIndexForSync(bEntry.blame.SourceLines, bEntry.blame.IsDeleted, req.oldLineNo, req.newLineNo)
	} else {
		if m.showBlame || m.logMode != logModeNone || len(m.detailLines) == 0 {
			return nil
		}
		target, matched = findDiffIndexForSync(m.detailLines, req.sourceLineNo, req.fromDeleted, req.fromTopCursor)
	}

	if !matched {
		return nil
	}
	if target < 0 {
		target = 0
	}
	if len(m.detailLines) > 0 && target >= len(m.detailLines) {
		target = len(m.detailLines) - 1
	}
	if target != m.detailCursor {
		m.detailCursor = target
	}
	m.centerDetailCursor()
	m.ensureDetailCursorVisible()
	return m.ensureSelectedCommitLoaded()
}

func (m *AppModel) isBlameViewActive() bool {
	if !m.showBlame || !m.hasBlameLoader() || m.opts.DiffLoader == nil {
		return false
	}
	if m.logMode != logModeNone && m.hasLogLoader() {
		return false
	}
	curr := m.currentNode()
	return curr != nil && !curr.IsDir
}

func (m *AppModel) toggleSameCommitHighlight() {
	if !m.isBlameViewActive() {
		return
	}
	m.highlightSameCommit = !m.highlightSameCommit
}

func (m *AppModel) ensureDetailCursorVisible() {
	if len(m.detailLineRowStart) == 0 || m.detailCursor < 0 || m.detailCursor >= len(m.detailLineRowStart) {
		return
	}
	vpHeight := m.detailViewport.Height
	if vpHeight <= 0 {
		return
	}
	startRow := m.detailLineRowStart[m.detailCursor]
	endRow := m.detailLineRowEnd[m.detailCursor]
	// On the last selectable line, allow scrolling down to reveal any trailing
	// non-selectable footer notice (e.g. truncated log/diff message).
	if m.detailCursor == len(m.detailLines)-1 {
		if total := m.detailViewport.TotalLineCount(); total > endRow {
			endRow = total
		}
	}
	yOff := m.detailViewport.YOffset
	if startRow < yOff {
		m.detailViewport.SetYOffset(startRow)
	} else if endRow > yOff+vpHeight {
		newOff := endRow - vpHeight
		if newOff > startRow {
			newOff = startRow
		}
		if newOff < 0 {
			newOff = 0
		}
		m.detailViewport.SetYOffset(newOff)
	}
}

func (m *AppModel) refreshDetailViewport(resetScroll bool) {
	curr := m.currentNode()
	if curr == nil {
		return
	}
	if m.logMode != logModeNone && m.hasLogLoader() {
		if m.logMode == logModeOneline {
			m.renderLogOnelineContent(curr, resetScroll)
		} else {
			m.renderLogDetailContent(curr, resetScroll)
		}
		return
	}
	if curr.IsDir || m.opts.DiffLoader == nil {
		return
	}
	if m.showBlame && m.hasBlameLoader() {
		m.renderBlameSourceContent(curr.Path, resetScroll)
		return
	}
	ignoreWS := m.effectiveIgnoreWhitespace()
	if m.diffLoading && m.loadingPath == curr.Path && m.loadingIgnoreWS == ignoreWS {
		m.detailLines = nil
		m.detailLineRowStart = nil
		m.detailLineRowEnd = nil
		m.detailSearchMatches = nil
		m.activeDiffSignals = model.SignalCounts{}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}
	if entry, ok := m.diffCacheFor(ignoreWS)[curr.Path]; ok {
		m.setDetailDiffContent(curr.Path, entry, resetScroll)
	}
}

func (m *AppModel) renderActiveDetail(path string, entry diffCacheEntry, resetScroll bool) {
	if m.logMode != logModeNone && m.hasLogLoader() {
		if curr := m.currentNode(); curr != nil {
			if m.logMode == logModeOneline {
				m.renderLogOnelineContent(curr, resetScroll)
			} else {
				m.renderLogDetailContent(curr, resetScroll)
			}
			return
		}
	}
	if m.showBlame && m.hasBlameLoader() {
		m.renderBlameSourceContent(path, resetScroll)
		return
	}
	m.setDetailDiffContent(path, entry, resetScroll)
}

func (m *AppModel) clampDetailCursor() {
	if len(m.detailLines) == 0 {
		m.detailCursor = 0
		return
	}
	if m.detailCursor < 0 {
		m.detailCursor = 0
	}
	if m.detailCursor >= len(m.detailLines) {
		m.detailCursor = len(m.detailLines) - 1
	}
}

func (m *AppModel) cursorPrefixForLine(hl rowHighlight, isFirstRow bool) string {
	if !m.opts.NoColor {
		return ""
	}
	if isFirstRow {
		switch hl {
		case rowHighlightCurrent:
			return ">"
		case rowHighlightSameCommit:
			return "*"
		}
	}
	return " "
}

func isSameCommitLine(active, target detailLogicalLine) bool {
	switch active.commitKind {
	case commitKindLocal:
		return target.commitKind == commitKindLocal
	case commitKindCommit:
		return active.commitHash != "" && target.commitKind == commitKindCommit && target.commitHash == active.commitHash
	default:
		return false
	}
}
