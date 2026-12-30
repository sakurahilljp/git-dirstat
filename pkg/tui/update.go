package tui

import (
	"context"
	"errors"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func (m *AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.syncDetailLayout()
		if m.drill != nil {
			m.syncDrillLayout()
		}
		return m, nil

	case commitFilesLoadedMsg:
		return m, m.handleCommitFilesLoaded(msg)

	case commitPatchLoadedMsg:
		return m, m.handleCommitPatchLoaded(msg)

	case commitListLoadedMsg:
		return m, m.handleCommitListLoaded(msg)

	case commitListPreviewLoadedMsg:
		return m, m.handleCommitListPreviewLoaded(msg)

	case diffLoadedMsg:
		return m, m.handleDiffLoaded(msg)

	case blameLoadedMsg:
		return m, m.handleBlameLoaded(msg)

	case commitLoadedMsg:
		return m, m.handleCommitLoaded(msg)

	case logLoadedMsg:
		return m, m.handleLogLoaded(msg)

	case riskLoadedMsg:
		return m, m.handleRiskLoaded(msg)

	case signalLoadedMsg:
		return m, m.handleSignalLoaded(msg)

	case tea.KeyMsg:
		if m.isFiltering {
			return m.updateFilterKey(msg)
		}
		if m.isDetailSearching {
			return m.updateDetailSearchKey(msg)
		}
		if m.commitListIsFiltering {
			return m.updateCommitListFilterKey(msg)
		}
		if m.drill != nil && (m.drill.isFiltering || m.drill.isSearching) {
			return m.updateDrillKey(msg)
		}

		// Global keys
		switch msg.String() {
		case "Q", "ctrl+c":
			m.cancelAllLoads()
			return m, tea.Quit

		case "?":
			m.showSummary = false
			m.showHelp = !m.showHelp
			m.helpPage = helpPageKeys
			m.helpScrollOffset = 0
			return m, nil

		case "S":
			if m.drill == nil {
				return m, m.toggleSummaryModal()
			}
		}

		if m.showHelp {
			return m.updateHelpModalKey(msg)
		}
		if m.showSummary {
			return m.updateSummaryModalKey(msg)
		}

		switch msg.String() {
		case "<":
			m.adjustPaneWidth(-paneWidthStep)
			return m, nil
		case ">":
			m.adjustPaneWidth(paneWidthStep)
			return m, nil
		case "=":
			m.resetPaneWidth()
			return m, nil
		}

		if m.drill != nil {
			return m.updateDrillKey(msg)
		}

		switch msg.String() {
		case "tab", "shift+tab":
			if m.width >= minTwoPaneWidth {
				if m.focus == focusTree {
					m.focus = focusDetail
				} else {
					m.focus = focusTree
				}
				m.syncDetailLayout()
				m.ensureDetailCursorVisible()
			}
			return m, nil
		}

		if m.leftMode == leftPaneCommits {
			return m.updateCommitListKey(msg)
		}
		if m.focus == focusDetail {
			return m.updateDetailFocus(msg)
		}
		return m.updateTreeFocus(msg)
	}

	return m, nil
}

func (m *AppModel) handleDiffLoaded(msg diffLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	cache := m.diffCacheFor(msg.ignoreWhitespace)
	if !isCanceled {
		cache[msg.path] = diffCacheEntry{
			patch: msg.patch,
			err:   msg.err,
		}
	}
	if msg.seq != m.loadSeq {
		return nil
	}
	curr := m.currentNode()
	if curr == nil || curr.Path != msg.path || msg.ignoreWhitespace != m.effectiveIgnoreWhitespace() {
		return nil
	}
	m.cancelDiffLoad()
	m.diffLoading = false
	m.loadingPath = ""
	m.loadingIgnoreWS = false
	if isCanceled {
		return nil
	}
	m.activeDiffPath = msg.path
	if (m.logMode != logModeNone && m.hasLogLoader()) || (m.showBlame && m.hasBlameLoader()) {
		return nil
	}
	m.renderActiveDetail(msg.path, cache[msg.path], true)
	var jumpCmd tea.Cmd
	if m.detailSearchQuery != "" {
		jumpCmd = m.applyPendingDetailSearchJump()
	} else if !m.showBlame && m.pendingLineSync.active && !m.pendingLineSync.toBlame {
		jumpCmd = m.applyPendingLineSync()
	}
	m.ensureDetailCursorVisible()
	return batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
}

func (m *AppModel) handleBlameLoaded(msg blameLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.blameCache[msg.path] = blameCacheEntry{
			blame: msg.blame,
			err:   msg.err,
		}
	}
	if msg.seq != m.blameLoadSeq {
		return nil
	}
	curr := m.currentNode()
	if curr == nil || curr.Path != msg.path {
		return nil
	}
	m.cancelBlameLoad()
	m.blameLoading = false
	m.blameLoadingPath = ""
	if isCanceled {
		return nil
	}
	if m.logMode != logModeNone {
		return nil
	}
	var jumpCmd tea.Cmd
	if m.showBlame || m.showCommitDetail {
		m.refreshDetailViewport(false)
		if m.showBlame {
			if m.detailSearchQuery != "" {
				jumpCmd = m.applyPendingDetailSearchJump()
			} else if m.pendingLineSync.active && m.pendingLineSync.toBlame {
				jumpCmd = m.applyPendingLineSync()
			}
		}
		m.ensureDetailCursorVisible()
	}
	if m.showCommitDetail {
		return batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
	}
	return jumpCmd
}

func (m *AppModel) handleCommitLoaded(msg commitLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.commitCache[msg.hash] = commitCacheEntry{
			info: msg.info,
			err:  msg.err,
		}
	}
	if msg.seq != m.commitLoadSeq {
		return nil
	}
	m.cancelCommitLoad()
	m.commitLoading = false
	m.commitLoadingHash = ""
	return nil
}

func (m *AppModel) handleLogLoaded(msg logLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.logCache[msg.key] = logCacheEntry{
			log: msg.log,
			err: msg.err,
		}
	}
	if msg.seq != m.logLoadSeq {
		return nil
	}
	curr := m.currentNode()
	if curr == nil || curr.Path != msg.key.path || curr.IsDir != msg.key.isDir {
		return nil
	}
	m.cancelLogLoad()
	m.logLoading = false
	m.logLoadingKey = logCacheKey{}
	if isCanceled {
		return nil
	}
	if m.logMode != logModeNone {
		m.refreshDetailViewport(true)
		jumpCmd := m.applyPendingDetailSearchJump()
		m.ensureDetailCursorVisible()
		if m.logMode == logModeOneline && m.showCommitDetail {
			return batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
		}
		return jumpCmd
	}
	return nil
}

func (m *AppModel) handleRiskLoaded(msg riskLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	m.cancelRiskLoad()
	m.riskLoading = false
	if isCanceled {
		return nil
	}
	m.riskLoaded = true
	if msg.err != nil {
		m.riskErr = msg.err
	} else {
		rep := msg.report
		m.riskReport = &rep
		m.riskErr = nil
	}
	if m.isRiskActive() && msg.err == nil && (m.opts.SortField == model.SortRisk || m.opts.SortField == model.SortCommits) {
		m.resortTreePreservingCursor()
	}
	if m.showSummary {
		_, bodyHeight := m.summaryModalDims()
		m.clampSummaryAuthorScroll(len(m.summaryAuthors()), bodyHeight)
	}
	if m.authorFilterKey != "" && msg.err == nil {
		m.rebuildVisibleNodes()
		m.adjustScroll()
	}
	m.syncDetailLayout()
	m.refreshDetailViewport(false)
	return nil
}

func (m *AppModel) updateFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelAllLoads()
		return m, tea.Quit
	case "enter", "esc":
		m.isFiltering = false
		m.filterInput.Blur()
		m.filterQuery = m.filterInput.Value()
		m.rebuildVisibleNodes()
		return m, m.onSelectionChanged()
	default:
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.filterQuery = m.filterInput.Value()
		m.rebuildVisibleNodes()
		return m, tea.Batch(cmd, m.onSelectionChanged())
	}
}

func (m *AppModel) updateDetailSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelAllLoads()
		return m, tea.Quit
	case "enter":
		m.isDetailSearching = false
		m.detailSearchInput.Blur()
		m.detailSearchQuery = m.detailSearchInput.Value()
		m.detailSearchPendingJump = false
		m.refreshDetailViewport(false)
		m.ensureDetailCursorVisible()
		return m, m.ensureSelectedCommitLoaded()
	case "esc":
		m.isDetailSearching = false
		m.detailSearchInput.Blur()
		m.detailSearchQuery = m.detailSearchPrevQuery
		m.detailSearchInput.SetValue(m.detailSearchPrevQuery)
		m.detailCursor = m.detailSearchPrevCursor
		m.detailSearchPendingJump = false
		m.clampDetailCursor()
		m.refreshDetailViewport(false)
		m.ensureDetailCursorVisible()
		return m, m.ensureSelectedCommitLoaded()
	default:
		var cmd tea.Cmd
		m.syncDetailSearchInputWidth()
		m.detailSearchInput, cmd = m.detailSearchInput.Update(msg)
		m.detailSearchQuery = m.detailSearchInput.Value()
		m.detailSearchPendingJump = false
		m.refreshDetailViewport(false)
		target := m.detailSearchAnchorCursor
		if m.detailSearchQuery != "" && len(m.detailSearchMatches) > 0 {
			target = firstMatchAtOrAfter(m.detailSearchMatches, m.detailSearchAnchorCursor)
		}
		if target < 0 {
			target = 0
		}
		if len(m.detailLines) > 0 && target >= len(m.detailLines) {
			target = len(m.detailLines) - 1
		} else if len(m.detailLines) == 0 {
			target = 0
		}
		m.detailCursor = target
		m.ensureDetailCursorVisible()
		return m, batchCmds(cmd, m.ensureSelectedCommitLoaded())
	}
}

func (m *AppModel) updateHelpModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	bodyHeight := m.helpVisibleBodyHeight()
	bodyLines := helpPageBodyLines(m.helpPage)
	switch msg.String() {
	case "tab":
		m.helpPage = (m.helpPage + 1) % helpPageCount
		m.helpScrollOffset = 0
	case "shift+tab":
		m.helpPage = (m.helpPage - 1 + helpPageCount) % helpPageCount
		m.helpScrollOffset = 0
	case "esc":
		m.showHelp = false
		m.helpPage = helpPageKeys
		m.helpScrollOffset = 0
	case "right", "l":
		m.helpPage = (m.helpPage + 1) % helpPageCount
		m.helpScrollOffset = 0
	case "left", "h":
		m.helpPage = (m.helpPage - 1 + helpPageCount) % helpPageCount
		m.helpScrollOffset = 0
	case "1":
		m.helpPage = helpPageKeys
		m.helpScrollOffset = 0
	case "2":
		m.helpPage = helpPageRisk
		m.helpScrollOffset = 0
	case "up", "k":
		m.helpScrollOffset--
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "down", "j":
		m.helpScrollOffset++
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "u", "ctrl+u":
		step := bodyHeight / 2
		if step < 1 {
			step = 1
		}
		m.helpScrollOffset -= step
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "d", "ctrl+d":
		step := bodyHeight / 2
		if step < 1 {
			step = 1
		}
		m.helpScrollOffset += step
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "pgup":
		m.helpScrollOffset -= bodyHeight
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "pgdown":
		m.helpScrollOffset += bodyHeight
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	case "g", "home":
		m.helpScrollOffset = 0
	case "G", "end":
		m.helpScrollOffset = len(bodyLines) - bodyHeight
		m.clampHelpScroll(len(bodyLines), bodyHeight)
	}
	return m, nil
}

func (m *AppModel) updateDetailFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.detailSearchQuery != "" {
			m.clearDetailSearch()
			m.refreshDetailViewport(false)
			return m, nil
		}
		m.focus = focusTree
		m.syncDetailLayout()
		return m, nil

	case "n":
		return m, m.jumpDetailSearchMatch(1)
	case "N":
		return m, m.jumpDetailSearchMatch(-1)

	case "up", "k":
		return m, m.moveDetailCursor(-1)
	case "down", "j":
		return m, m.moveDetailCursor(1)
	case "shift+up", "K":
		return m, m.jumpSameCommitBlock(-1)
	case "shift+down", "J":
		return m, m.jumpSameCommitBlock(1)
	case "[":
		return m, m.jumpDiffHunk(-1)
	case "]":
		return m, m.jumpDiffHunk(1)
	case "{":
		return m, m.jumpDiffSignal(-1)
	case "}":
		return m, m.jumpDiffSignal(1)
	case "u", "ctrl+u":
		step := m.detailViewport.Height / 2
		if step < 1 {
			step = 1
		}
		return m, m.moveDetailCursor(-step)
	case "d", "ctrl+d":
		step := m.detailViewport.Height / 2
		if step < 1 {
			step = 1
		}
		return m, m.moveDetailCursor(step)
	case "pgup":
		step := m.detailViewport.Height
		if step < 1 {
			step = 1
		}
		return m, m.moveDetailCursor(-step)
	case "pgdown":
		step := m.detailViewport.Height
		if step < 1 {
			step = 1
		}
		return m, m.moveDetailCursor(step)
	case "g", "home":
		return m, m.setDetailCursor(0)
	case "G", "end":
		return m, m.setDetailCursor(len(m.detailLines) - 1)
	case " ":
		return m, m.toggleCommitDetail()
	case "enter":
		return m, m.enterSelectedCommitDrilldown()
	case "h":
		m.toggleSameCommitHighlight()
		return m, nil
	case "w":
		return m, m.toggleIgnoreWhitespace()
	case "b":
		return m, m.toggleBlameDate()
	case "B":
		return m, m.toggleBlame()
	case "l":
		return m, m.toggleLogOneline()
	case "L":
		return m, m.toggleLogDetail()
	case "C":
		return m, m.enterCommitListMode()
	case "/":
		if m.canSearchDetail() {
			return m, m.startDetailSearch()
		}
		m.focus = focusTree
		m.syncDetailLayout()
		m.isFiltering = true
		m.filterInput.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m *AppModel) updateTreeFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		if m.filterQuery != "" {
			m.filterQuery = ""
			m.filterInput.SetValue("")
			m.rebuildVisibleNodes()
			return m, m.onSelectionChanged()
		}
		if m.authorFilterKey != "" {
			m.authorFilterKey = ""
			m.authorFilterName = ""
			m.rebuildVisibleNodes()
			m.adjustScroll()
			return m, m.onSelectionChanged()
		}
		if m.threshold != thresholdOff {
			return m, m.setThresholdMode(thresholdOff)
		}
		if m.isSignalOnly() {
			return m, m.setSignalMode(signalModeBadge)
		}

	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			m.adjustScroll()
			return m, m.onSelectionChanged()
		}

	case "down", "j":
		if m.cursor < len(m.visibleNodes)-1 {
			m.cursor++
			m.adjustScroll()
			return m, m.onSelectionChanged()
		}

	case "enter", " ", "right":
		if curr := m.currentNode(); curr != nil && curr.IsDir {
			curr.Expanded = !curr.Expanded
			m.rebuildVisibleNodes()
			return m, m.onSelectionChanged()
		}

	case "left", "h":
		if curr := m.currentNode(); curr != nil {
			if curr.IsDir && curr.Expanded {
				curr.Expanded = false
				m.rebuildVisibleNodes()
				return m, m.onSelectionChanged()
			} else if m.cursor > 0 {
				startDepth := m.visibleNodes[m.cursor].depth
				for i := m.cursor - 1; i >= 0; i-- {
					if m.visibleNodes[i].depth < startDepth {
						m.cursor = i
						m.adjustScroll()
						return m, m.onSelectionChanged()
					}
				}
			}
		}

	case "o":
		if m.report != nil {
			m.setAllExpanded(m.report.Root, true)
			m.rebuildVisibleNodes()
			return m, m.onSelectionChanged()
		}

	case "O":
		if m.report != nil {
			m.setAllExpanded(m.report.Root, false)
			if m.report.Root != nil {
				m.report.Root.Expanded = true // Keep root open
			}
			m.rebuildVisibleNodes()
			return m, m.onSelectionChanged()
		}

	case "s":
		m.sortIndex = (m.sortIndex + 1) % len(m.sortFields)
		m.opts.SortField = m.sortFields[m.sortIndex]
		if m.report != nil {
			m.resortTreePreservingCursor()
		} else {
			m.rebuildVisibleNodes()
			m.adjustScroll()
		}
		return m, m.onSelectionChanged()

	case "p":
		m.opts.ShowPercent = !m.opts.ShowPercent

	case "g":
		m.opts.ShowGraph = !m.opts.ShowGraph

	case "c":
		return m, m.cycleRiskMode()

	case "!":
		return m, m.cycleSignalMode()

	case "C":
		return m, m.enterCommitListMode()

	case "t":
		return m, m.cycleThresholdMode()

	case "w":
		return m, m.toggleIgnoreWhitespace()

	case "b":
		return m, m.toggleBlameDate()

	case "B":
		return m, m.toggleBlame()

	case "l":
		return m, m.toggleLogOneline()

	case "L":
		return m, m.toggleLogDetail()

	case "/":
		m.isFiltering = true
		m.syncFilterInputWidth()
		m.filterInput.Focus()
		return m, textinput.Blink
	}

	return m, nil
}
