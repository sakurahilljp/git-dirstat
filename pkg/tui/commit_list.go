package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type leftPaneMode int

const (
	leftPaneTree leftPaneMode = iota
	leftPaneCommits
)

const commitListPageSize = 100

type commitListLoadedMsg struct {
	seq        int
	appendMode bool
	log        model.PathLog
	err        error
}

type commitListPreviewLoadedMsg struct {
	seq    int
	hash   string
	report model.CommitFilesReport
	err    error
}

var commitListRootLogKey = logCacheKey{path: ".", isDir: true, includeStats: true}

func (m *AppModel) cancelCommitListLoad() {
	cancelLoadFunc(&m.commitListCancel)
}

func (m *AppModel) cancelCommitListPreviewLoad() {
	cancelLoadFunc(&m.commitListPreviewCancel)
}

func (m *AppModel) invalidateCommitListLoad() {
	m.cancelCommitListLoad()
	m.commitListLoadSeq++
	m.commitListLoading = false
	m.commitListLoadingMore = false
	m.commitListLoadingAll = false
}

func (m *AppModel) invalidateCommitListPreviewLoad() {
	m.cancelCommitListPreviewLoad()
	m.commitListPreviewSeq++
	m.commitListPreviewLoading = false
	m.commitListPreviewHash = ""
}

func (m *AppModel) cancelCommitListLoads() {
	m.invalidateCommitListLoad()
	m.invalidateCommitListPreviewLoad()
}

func (m *AppModel) enterCommitListMode() tea.Cmd {
	if !m.hasCommitListLoader() {
		return nil
	}
	m.cancelViewLoads()
	m.leftMode = leftPaneCommits
	m.focus = focusTree
	m.commitListDetailScroll = 0

	if m.commitListLoaded {
		m.invalidateCommitListLoad()
		m.rebuildCommitList()
		return m.ensureCommitListPreviewLoaded()
	}

	if entry, ok := m.logCache[commitListRootLogKey]; ok {
		m.invalidateCommitListLoad()
		m.commitListLoaded = true
		m.commitListLog = entry.log
		m.commitListErr = entry.err
		m.commitListMoreErr = nil
		m.rebuildCommitList()
		return m.ensureCommitListPreviewLoaded()
	}

	m.cancelCommitListLoad()
	m.commitListLoadSeq++
	seq := m.commitListLoadSeq
	m.commitListLoading = true
	m.commitListLoadingMore = false
	m.commitListLoadingAll = false
	m.commitListErr = nil
	m.commitListMoreErr = nil
	pageLoader := m.opts.CommitListLoader
	logLoader := m.opts.LogLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.commitListCancel = cancel
	return func() tea.Msg {
		defer cancel()
		var logRes model.PathLog
		var err error
		if pageLoader != nil {
			logRes, err = pageLoader(ctx, 0, commitListPageSize)
		} else {
			logRes, err = logLoader(ctx, commitListRootLogKey.path, commitListRootLogKey.isDir, commitListRootLogKey.includeStats)
		}
		return commitListLoadedMsg{
			seq:        seq,
			appendMode: false,
			log:        logRes,
			err:        err,
		}
	}
}

func (m *AppModel) canLoadMoreCommits() bool {
	return m.opts.CommitListLoader != nil &&
		m.commitListLoaded &&
		m.commitListErr == nil &&
		m.commitListLog.Truncated &&
		!m.commitListLoading &&
		!m.commitListLoadingMore
}

func (m *AppModel) startCommitListLoadMore(loadAll bool) tea.Cmd {
	if !m.canLoadMoreCommits() {
		return nil
	}
	skip := len(m.commitListLog.Entries)
	maxEntries := commitListPageSize
	if loadAll {
		maxEntries = 0
	}
	m.cancelCommitListLoad()
	m.commitListLoadSeq++
	seq := m.commitListLoadSeq
	m.commitListLoadingMore = true
	m.commitListLoadingAll = loadAll
	m.commitListMoreErr = nil
	loader := m.opts.CommitListLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.commitListCancel = cancel
	return func() tea.Msg {
		defer cancel()
		logRes, err := loader(ctx, skip, maxEntries)
		return commitListLoadedMsg{
			seq:        seq,
			appendMode: true,
			log:        logRes,
			err:        err,
		}
	}
}

func (m *AppModel) exitCommitListToTreeState() {
	if m.commitListLoadingMore {
		m.invalidateCommitListLoad()
	}
	m.invalidateCommitListPreviewLoad()
	m.commitListIsFiltering = false
	m.commitListFilterInput.Blur()
	m.leftMode = leftPaneTree
	m.focus = focusTree
	m.syncDetailLayout()
}

func (m *AppModel) exitCommitListMode() tea.Cmd {
	if m.leftMode != leftPaneCommits {
		return nil
	}
	m.exitCommitListToTreeState()
	selCmd := m.onSelectionChanged()
	var commitCmd tea.Cmd
	if m.showCommitDetail {
		commitCmd = m.ensureSelectedCommitLoaded()
	}
	return batchCmds(selCmd, commitCmd)
}

func (m *AppModel) handleCommitListLoaded(msg commitListLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !msg.appendMode && !isCanceled {
		m.logCache[commitListRootLogKey] = logCacheEntry{
			log: msg.log,
			err: msg.err,
		}
	}
	if msg.seq != m.commitListLoadSeq {
		return nil
	}
	m.cancelCommitListLoad()
	m.commitListLoading = false
	m.commitListLoadingMore = false
	m.commitListLoadingAll = false
	if isCanceled {
		return nil
	}
	if msg.appendMode {
		if msg.err != nil {
			m.commitListMoreErr = msg.err
			return nil
		}
		m.commitListMoreErr = nil
		// Allocate a fresh slice so appending never mutates logCache[commitListRootLogKey].
		merged := make([]model.LogEntry, len(m.commitListLog.Entries), len(m.commitListLog.Entries)+len(msg.log.Entries))
		copy(merged, m.commitListLog.Entries)
		seen := make(map[string]struct{}, len(merged))
		for _, e := range merged {
			if h := strings.TrimSpace(e.Hash); h != "" {
				seen[h] = struct{}{}
			}
		}
		for _, e := range msg.log.Entries {
			h := strings.TrimSpace(e.Hash)
			if h != "" {
				if _, dup := seen[h]; dup {
					continue
				}
				seen[h] = struct{}{}
			}
			merged = append(merged, e)
		}
		m.commitListLog.Entries = merged
		m.commitListLog.Truncated = msg.log.Truncated
		m.rebuildCommitList()
		if m.leftMode == leftPaneCommits {
			return m.ensureCommitListPreviewLoaded()
		}
		return nil
	}
	m.commitListLoaded = true
	m.commitListLog = msg.log
	m.commitListErr = msg.err
	m.commitListMoreErr = nil
	m.rebuildCommitList()
	if m.leftMode == leftPaneCommits {
		return m.ensureCommitListPreviewLoaded()
	}
	return nil
}

func (m *AppModel) handleCommitListPreviewLoaded(msg commitListPreviewLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.commitDrillCache[msg.hash] = commitDrillCacheEntry{
			report: msg.report,
			err:    msg.err,
		}
	}
	if msg.seq != m.commitListPreviewSeq || msg.hash != m.commitListPreviewHash {
		return nil
	}
	m.cancelCommitListPreviewLoad()
	m.commitListPreviewLoading = false
	m.commitListPreviewHash = ""
	return nil
}

func (m *AppModel) selectedCommitListEntry() (model.LogEntry, bool) {
	if len(m.commitListFiltered) == 0 || m.commitListCursor < 0 || m.commitListCursor >= len(m.commitListFiltered) {
		return model.LogEntry{}, false
	}
	return m.commitListFiltered[m.commitListCursor], true
}

func (m *AppModel) rebuildCommitList() {
	prevHash := ""
	if curr, ok := m.selectedCommitListEntry(); ok {
		prevHash = curr.Hash
	}

	sq := compileSearchQuery(m.commitListFilterQuery)
	entries := m.commitListLog.Entries
	filtered := make([]model.LogEntry, 0, len(entries))
	for _, c := range entries {
		if m.commitListMergeOnly && !c.IsMerge {
			continue
		}
		if !sq.empty() && !sq.matches(commitListSearchText(c)) {
			continue
		}
		filtered = append(filtered, c)
	}
	m.commitListFiltered = filtered

	if len(filtered) == 0 {
		m.commitListCursor = 0
		m.commitListScroll = 0
		m.commitListDetailScroll = 0
		return
	}

	nextCursor := -1
	if prevHash != "" {
		for i, c := range filtered {
			if c.Hash == prevHash {
				nextCursor = i
				break
			}
		}
	}
	if nextCursor < 0 {
		if m.commitListCursor >= len(filtered) {
			nextCursor = len(filtered) - 1
		} else if m.commitListCursor < 0 {
			nextCursor = 0
		} else {
			nextCursor = m.commitListCursor
		}
		m.commitListDetailScroll = 0
	}
	m.commitListCursor = nextCursor
	m.adjustCommitListScroll()
}

func commitListSearchText(c model.LogEntry) string {
	var b strings.Builder
	b.WriteString(c.Hash)
	b.WriteByte(' ')
	b.WriteString(c.ShortHash)
	b.WriteByte(' ')
	b.WriteString(c.AuthorName)
	b.WriteByte(' ')
	b.WriteString(c.AuthorEmail)
	b.WriteByte(' ')
	b.WriteString(c.Subject)
	b.WriteByte(' ')
	b.WriteString(c.Message)
	return b.String()
}

func (m *AppModel) adjustCommitListScroll() {
	contentHeight, _, _, _ := m.paneDimensions()
	visibleRows := contentHeight - 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	if m.commitListCursor < m.commitListScroll {
		m.commitListScroll = m.commitListCursor
	}
	if m.commitListCursor >= m.commitListScroll+visibleRows {
		m.commitListScroll = m.commitListCursor - visibleRows + 1
	}
	maxScroll := len(m.commitListFiltered) - visibleRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.commitListScroll > maxScroll {
		m.commitListScroll = maxScroll
	}
	if m.commitListScroll < 0 {
		m.commitListScroll = 0
	}
}

func (m *AppModel) ensureCommitListPreviewLoaded() tea.Cmd {
	if m.leftMode != leftPaneCommits || m.drill != nil || m.opts.CommitFilesLoader == nil {
		m.invalidateCommitListPreviewLoad()
		return nil
	}
	entry, ok := m.selectedCommitListEntry()
	if !ok || strings.TrimSpace(entry.Hash) == "" {
		m.invalidateCommitListPreviewLoad()
		return nil
	}
	hash := strings.TrimSpace(entry.Hash)
	if _, cached := m.commitDrillCache[hash]; cached {
		m.invalidateCommitListPreviewLoad()
		return nil
	}
	if m.commitListPreviewLoading && m.commitListPreviewHash == hash {
		return nil
	}

	m.cancelCommitListPreviewLoad()
	m.commitListPreviewSeq++
	seq := m.commitListPreviewSeq
	m.commitListPreviewLoading = true
	m.commitListPreviewHash = hash
	loader := m.opts.CommitFilesLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.commitListPreviewCancel = cancel
	return func() tea.Msg {
		defer cancel()
		rep, err := loader(ctx, hash)
		return commitListPreviewLoadedMsg{
			seq:    seq,
			hash:   hash,
			report: rep,
			err:    err,
		}
	}
}

func (m *AppModel) syncCommitListFilterInputWidth() {
	inputWidth := m.width - lipgloss.Width(m.commitListFilterInput.Prompt) - 2
	if inputWidth < 1 {
		inputWidth = 1
	}
	m.commitListFilterInput.Width = inputWidth
}

func (m *AppModel) updateCommitListFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.cancelAllLoads()
		return m, tea.Quit
	case "enter", "esc":
		m.commitListIsFiltering = false
		m.commitListFilterInput.Blur()
		m.commitListFilterQuery = m.commitListFilterInput.Value()
		m.rebuildCommitList()
		return m, m.ensureCommitListPreviewLoaded()
	default:
		var cmd tea.Cmd
		m.syncCommitListFilterInputWidth()
		m.commitListFilterInput, cmd = m.commitListFilterInput.Update(msg)
		m.commitListFilterQuery = m.commitListFilterInput.Value()
		m.rebuildCommitList()
		return m, batchCmds(cmd, m.ensureCommitListPreviewLoaded())
	}
}

func (m *AppModel) updateCommitListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "C" {
		return m, m.exitCommitListMode()
	}
	if m.focus == focusDetail {
		return m.updateCommitListDetailFocus(msg)
	}
	return m.updateCommitListLeftFocus(msg)
}

func (m *AppModel) updateCommitListLeftFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	contentHeight, _, _, _ := m.paneDimensions()
	pageStep := contentHeight - 2
	if pageStep < 1 {
		pageStep = 1
	}
	halfStep := pageStep / 2
	if halfStep < 1 {
		halfStep = 1
	}

	switch msg.String() {
	case "esc":
		if m.commitListFilterQuery != "" {
			m.commitListFilterQuery = ""
			m.commitListFilterInput.SetValue("")
			m.rebuildCommitList()
			return m, m.ensureCommitListPreviewLoaded()
		}
		if m.commitListMergeOnly {
			m.commitListMergeOnly = false
			m.rebuildCommitList()
			return m, m.ensureCommitListPreviewLoaded()
		}
		return m, m.exitCommitListMode()

	case "up", "k":
		return m, m.moveCommitListCursor(-1)
	case "down", "j":
		return m, m.moveCommitListCursor(1)
	case "u", "ctrl+u":
		return m, m.moveCommitListCursor(-halfStep)
	case "d", "ctrl+d":
		return m, m.moveCommitListCursor(halfStep)
	case "pgup":
		return m, m.moveCommitListCursor(-pageStep)
	case "pgdown":
		return m, m.moveCommitListCursor(pageStep)
	case "g", "home":
		return m, m.setCommitListCursor(0)
	case "G", "end":
		return m, m.setCommitListCursor(len(m.commitListFiltered) - 1)

	case "enter":
		if entry, ok := m.selectedCommitListEntry(); ok && m.opts.CommitFilesLoader != nil {
			if hash := strings.TrimSpace(entry.Hash); hash != "" {
				m.invalidateCommitListPreviewLoad()
				return m, m.enterCommitDrilldown(hash)
			}
		}

	case "m":
		m.commitListMergeOnly = !m.commitListMergeOnly
		m.rebuildCommitList()
		return m, m.ensureCommitListPreviewLoaded()

	case "+":
		return m, m.startCommitListLoadMore(false)

	case "a":
		return m, m.startCommitListLoadMore(true)

	case "/":
		m.commitListIsFiltering = true
		m.syncCommitListFilterInputWidth()
		m.commitListFilterInput.Focus()
		return m, textinput.Blink
	}

	return m, nil
}

func (m *AppModel) updateCommitListDetailFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	contentHeight, _, _, rightInnerWidth := m.paneDimensions()
	previewLines := m.buildCommitListPreviewLines(rightInnerWidth)
	bodyHeight := contentHeight - 2
	if bodyHeight < 1 {
		bodyHeight = 1
	}
	maxScroll := len(previewLines) - bodyHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	halfStep := bodyHeight / 2
	if halfStep < 1 {
		halfStep = 1
	}

	switch msg.String() {
	case "esc":
		m.focus = focusTree
		return m, nil
	case "up", "k":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll-1, 0, maxScroll)
	case "down", "j":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll+1, 0, maxScroll)
	case "u", "ctrl+u":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll-halfStep, 0, maxScroll)
	case "d", "ctrl+d":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll+halfStep, 0, maxScroll)
	case "pgup":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll-bodyHeight, 0, maxScroll)
	case "pgdown":
		m.commitListDetailScroll = clampInt(m.commitListDetailScroll+bodyHeight, 0, maxScroll)
	case "g", "home":
		m.commitListDetailScroll = 0
	case "G", "end":
		m.commitListDetailScroll = maxScroll
	case "enter":
		if entry, ok := m.selectedCommitListEntry(); ok && m.opts.CommitFilesLoader != nil {
			if hash := strings.TrimSpace(entry.Hash); hash != "" {
				m.invalidateCommitListPreviewLoad()
				return m, m.enterCommitDrilldown(hash)
			}
		}
	case "m":
		m.commitListMergeOnly = !m.commitListMergeOnly
		m.rebuildCommitList()
		return m, m.ensureCommitListPreviewLoaded()
	case "+":
		return m, m.startCommitListLoadMore(false)
	case "a":
		return m, m.startCommitListLoadMore(true)
	case "/":
		m.focus = focusTree
		m.commitListIsFiltering = true
		m.syncCommitListFilterInputWidth()
		m.commitListFilterInput.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m *AppModel) moveCommitListCursor(delta int) tea.Cmd {
	return m.setCommitListCursor(m.commitListCursor + delta)
}

func (m *AppModel) setCommitListCursor(idx int) tea.Cmd {
	if len(m.commitListFiltered) == 0 {
		m.commitListCursor = 0
		m.commitListScroll = 0
		return nil
	}
	idx = clampInt(idx, 0, len(m.commitListFiltered)-1)
	if idx == m.commitListCursor {
		return nil
	}
	m.commitListCursor = idx
	m.commitListDetailScroll = 0
	m.adjustCommitListScroll()
	return m.ensureCommitListPreviewLoaded()
}

func (m *AppModel) renderCommitListView() string {
	header := m.renderHeader()
	contentHeight, leftWidth, rightWidth, rightInnerWidth := m.paneDimensions()

	var mainContent string
	if m.width < minTwoPaneWidth {
		innerW := leftWidth - 4
		if innerW < 1 {
			innerW = 1
		}
		leftContent := m.renderCommitListPane(innerW, contentHeight)
		mainContent = m.paneBoxStyle(true).Width(leftWidth).Height(contentHeight).Render(leftContent)
	} else {
		innerLeftW := leftWidth - 4
		if innerLeftW < 1 {
			innerLeftW = 1
		}
		leftContent := m.renderCommitListPane(innerLeftW, contentHeight)
		rightContent := m.renderCommitListDetailPane(rightInnerWidth, contentHeight)
		leftPane := m.paneBoxStyle(m.focus == focusTree).Width(leftWidth).Height(contentHeight).Render(leftContent)
		rightPane := m.paneBoxStyle(m.focus == focusDetail).Width(rightWidth).Height(contentHeight).Render(rightContent)
		mainContent = lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
	}

	footer := m.renderCommitListFooter()
	return lipgloss.JoinVertical(lipgloss.Left, header, mainContent, footer)
}

func (m *AppModel) renderCommitListPane(width, height int) string {
	m.adjustCommitListScroll()

	var lines []string
	titleText := "Commits"
	if m.commitListLoaded && m.commitListErr == nil {
		if m.commitListFilterQuery != "" || m.commitListMergeOnly {
			titleText += fmt.Sprintf(" (%d/%d)", len(m.commitListFiltered), len(m.commitListLog.Entries))
		} else {
			titleText += fmt.Sprintf(" (%d)", len(m.commitListFiltered))
		}
	}
	if m.commitListMergeOnly {
		titleText += " [Merges]"
	}
	lines = append(lines, m.styled(paneTitleStyle, truncateToWidth(titleText, width)))

	if m.commitListLoading {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("  Loading commits...", width)))
		return strings.Join(lines, "\n")
	}
	if m.commitListErr != nil {
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load commits: %v", m.commitListErr))
		for _, wrapped := range wrapLine(errText, width) {
			if len(lines) >= height {
				break
			}
			lines = append(lines, m.styled(diffDeletedStyle, wrapped))
		}
		return strings.Join(lines, "\n")
	}
	if len(m.commitListFiltered) == 0 {
		msg := "  (No commits found)"
		if len(m.commitListLog.Entries) > 0 {
			msg = "  (No matching commits)"
		} else if strings.TrimSpace(m.commitListLog.Message) != "" {
			msg = "  " + sanitizeBlameField(m.commitListLog.Message)
		}
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth(msg, width)))
		if note, st, ok := m.commitListMoreStatusLine(); ok && len(lines) < height {
			lines = append(lines, m.styled(st, truncateToWidth(note, width)))
		}
		return strings.Join(lines, "\n")
	}

	visibleRows := height - 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	endIdx := m.commitListScroll + visibleRows
	if endIdx > len(m.commitListFiltered) {
		endIdx = len(m.commitListFiltered)
	}
	for i := m.commitListScroll; i < endIdx; i++ {
		lines = append(lines, m.renderCommitListRow(m.commitListFiltered[i], width, i == m.commitListCursor))
	}
	if note, st, ok := m.commitListMoreStatusLine(); ok && endIdx == len(m.commitListFiltered) && len(lines) < height {
		lines = append(lines, m.styled(st, truncateToWidth(note, width)))
	}
	return strings.Join(lines, "\n")
}

func (m *AppModel) commitListMoreStatusLine() (string, lipgloss.Style, bool) {
	if m.commitListLoadingMore {
		if m.commitListLoadingAll {
			return "  ... (Loading all commits...)", diffMetaStyle, true
		}
		return "  ... (Loading more commits...)", diffMetaStyle, true
	}
	if m.commitListMoreErr != nil {
		msg := sanitizeBlameField(m.commitListMoreErr.Error())
		return fmt.Sprintf("  ... ([+] Retry, [a] Load all — Load failed: %s)", msg), diffDeletedStyle, true
	}
	if !m.commitListLog.Truncated {
		return "", lipgloss.Style{}, false
	}
	if m.opts.CommitListLoader != nil {
		return fmt.Sprintf("  ... (showing %d; [+] Load %d more, [a] Load all)", len(m.commitListLog.Entries), commitListPageSize), diffMetaStyle, true
	}
	return fmt.Sprintf("  ... (showing latest %d commits)", len(m.commitListLog.Entries)), diffMetaStyle, true
}

func (m *AppModel) renderCommitListRow(c model.LogEntry, width int, isCursor bool) string {
	hl := rowHighlightNone
	neutral := lipgloss.Style{}
	if isCursor {
		hl = rowHighlightCurrent
		neutral = cursorStyle
	}

	prefix := "  "
	if isCursor {
		prefix = m.styled(cursorStyle, "> ")
	}
	bodyWidth := width - 2
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	shortHash := sanitizeBlameField(c.ShortHash)
	if shortHash == "" {
		shortHash = shortDisplayHash(sanitizeBlameField(c.Hash))
	}
	segs := []styledSegment{
		{text: padRightToWidth(shortHash, blameHashWidth), style: m.styleForHighlight(diffBlameHashStyle, hl)},
	}
	if !c.Date.IsZero() {
		segs = append(segs,
			styledSegment{text: " ", style: neutral},
			styledSegment{text: c.Date.Format("2006-01-02"), style: m.styleForHighlight(diffBlameDateStyle, hl)},
		)
	}
	if c.IsMerge {
		segs = append(segs,
			styledSegment{text: " ", style: neutral},
			styledSegment{text: "[merge]", style: m.styleForHighlight(diffMetaStyle, hl)},
		)
	}

	subject := sanitizeBlameField(strings.TrimSpace(c.Subject))
	if subject == "" {
		subject = "(no message)"
	}

	if c.StatsLoaded {
		statSegs := []styledSegment{
			{text: "  (", style: neutral},
		}
		statSegs = m.appendTreeDiffStatSegments(statSegs, c.Added, c.Deleted, neutral, hl)
		statSegs = append(statSegs, styledSegment{text: ")", style: neutral})

		fixedW := 0
		for _, s := range segs {
			fixedW += lipgloss.Width(s.text)
		}
		statW := 0
		for _, s := range statSegs {
			statW += lipgloss.Width(s.text)
		}
		availSubj := bodyWidth - fixedW - 1 - statW
		if availSubj >= 12 {
			segs = append(segs,
				styledSegment{text: " ", style: neutral},
				styledSegment{text: truncateToWidth(subject, availSubj), style: neutral},
			)
			segs = append(segs, statSegs...)
			return prefix + renderTruncatedSegments(segs, bodyWidth, m.opts.NoColor)
		}
	}

	segs = append(segs,
		styledSegment{text: " ", style: neutral},
		styledSegment{text: subject, style: neutral},
	)
	return prefix + renderTruncatedSegments(segs, bodyWidth, m.opts.NoColor)
}

func (m *AppModel) renderCommitListDetailPane(width, height int) string {
	titleText := "Commit Details"
	if entry, ok := m.selectedCommitListEntry(); ok {
		shortHash := sanitizeBlameField(entry.ShortHash)
		if shortHash == "" {
			shortHash = shortDisplayHash(sanitizeBlameField(entry.Hash))
		}
		titleText += " (" + shortHash + ")"
	}
	lines := []string{
		m.styled(paneTitleStyle, truncateToWidth(titleText, width)),
		strings.Repeat("─", width),
	}

	bodyHeight := height - 2
	if bodyHeight < 1 {
		return strings.Join(lines, "\n")
	}

	preview := m.buildCommitListPreviewLines(width)
	maxScroll := len(preview) - bodyHeight
	if maxScroll < 0 {
		maxScroll = 0
	}
	m.commitListDetailScroll = clampInt(m.commitListDetailScroll, 0, maxScroll)

	endIdx := m.commitListDetailScroll + bodyHeight
	if endIdx > len(preview) {
		endIdx = len(preview)
	}
	lines = append(lines, preview[m.commitListDetailScroll:endIdx]...)
	return strings.Join(lines, "\n")
}

func (m *AppModel) buildCommitListPreviewLines(width int) []string {
	if width < 1 {
		width = 1
	}
	if m.commitListLoading {
		return []string{m.styled(diffMetaStyle, truncateToWidth("  Loading commits...", width))}
	}
	if m.commitListErr != nil {
		return []string{m.styled(diffDeletedStyle, truncateToWidth("  Unable to load commits", width))}
	}
	entry, ok := m.selectedCommitListEntry()
	if !ok {
		return []string{m.styled(diffMetaStyle, truncateToWidth("  No commit selected", width))}
	}

	var lines []string
	hash := strings.TrimSpace(entry.Hash)
	cached, hasCached := m.commitDrillCache[hash]

	lines = append(lines, m.styled(commitDetailHeaderStyle, truncateToWidth("Commit: "+sanitizeBlameField(hash), width)))
	if hasCached && cached.err == nil && cached.report.IsMerge {
		mergeLine := fmt.Sprintf("[Merge: %d parents, diff vs 1st parent]", cached.report.ParentCount)
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth(mergeLine, width)))
	} else if entry.IsMerge {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("[Merge]", width)))
	}

	authorLine := "Author: " + sanitizeBlameField(entry.AuthorName)
	if strings.TrimSpace(entry.AuthorEmail) != "" {
		authorLine += " <" + sanitizeBlameField(entry.AuthorEmail) + ">"
	}
	if !entry.Date.IsZero() {
		authorLine += "  " + entry.Date.Format("2006-01-02 15:04")
	}
	lines = append(lines, m.styled(commitDetailMetaStyle, truncateToWidth(authorLine, width)))

	if entry.StatsLoaded {
		statsSegs := []styledSegment{
			{text: fmt.Sprintf("Files: %d  (", entry.FilesChanged), style: detailHeaderStyle},
		}
		statsSegs = append(statsSegs, m.diffStatSegments(entry.Added, entry.Deleted, " / ", detailHeaderStyle)...)
		statsSegs = append(statsSegs, styledSegment{text: ")", style: detailHeaderStyle})
		lines = append(lines, renderTruncatedSegments(statsSegs, width, m.opts.NoColor))
	}

	lines = append(lines, "")
	msg := entry.Message
	if strings.TrimSpace(msg) == "" {
		msg = entry.Subject
	}
	for _, ml := range wrapCommitMessage(msg, width, 40) {
		lines = append(lines, m.styled(commitDetailBodyStyle, ml))
	}

	if m.opts.CommitFilesLoader == nil {
		return lines
	}

	lines = append(lines, "")
	if m.commitListPreviewLoading && m.commitListPreviewHash == hash && !hasCached {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("Loading changed files...", width)))
		return lines
	}
	if !hasCached {
		return lines
	}
	if cached.err != nil {
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load changed files: %v", cached.err))
		for _, wrapped := range wrapLine(errText, width) {
			lines = append(lines, m.styled(diffDeletedStyle, wrapped))
		}
		return lines
	}

	rep := cached.report
	if rep.Truncated && rep.Message != "" {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("Note: "+sanitizeBlameField(rep.Message), width)))
	}

	files := collectCommitListFiles(rep.Tree)
	if len(files) == 0 {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("Changed Files: (none)", width)))
		return lines
	}
	lines = append(lines, m.styled(diffMetaStyle, truncateToWidth(fmt.Sprintf("Changed Files (%d)  [Enter] Browse diffs:", len(files)), width)))
	for _, f := range files {
		segs := []styledSegment{{text: "• "}}
		if badgeSegs := m.statusBadgeSegments(f.Status, f.IsBinary, rowHighlightNone); len(badgeSegs) > 0 {
			segs = append(segs, badgeSegs...)
			segs = append(segs, styledSegment{text: " "})
		}
		segs = append(segs, styledSegment{text: sanitizeBlameField(f.Path) + " ("})
		segs = append(segs, m.diffStatSegments(f.Added, f.Deleted, " / ", lipgloss.Style{})...)
		segs = append(segs, styledSegment{text: ")"})
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
	}
	return lines
}

func collectCommitListFiles(tree *model.TreeReport) []model.FileDiff {
	if tree == nil || tree.Root == nil {
		return nil
	}
	var out []model.FileDiff
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if n.IsDir {
			for _, ch := range n.Children {
				walk(ch)
			}
			return
		}
		out = append(out, model.FileDiff{
			Path:     n.Path,
			Added:    n.Added,
			Deleted:  n.Deleted,
			Status:   n.Status,
			IsBinary: n.IsBinary,
		})
	}
	walk(tree.Root)
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].Added+out[i].Deleted, out[j].Added+out[j].Deleted; a != b {
			return a > b
		}
		return out[i].Path < out[j].Path
	})
	return out
}

func (m *AppModel) renderCommitListFooter() string {
	if m.commitListIsFiltering {
		view := m.commitListFilterInput.View()
		if m.opts.NoColor {
			view = sanitizeDiffLine(view)
		}
		return m.renderInputTwoRowFooter(view, []footerHint{
			{text: "[Enter/Esc] Done", priority: 1},
		})
	}

	var statusParts []string
	if m.focus == focusDetail {
		statusParts = append(statusParts, "Focus: Commit Details")
	} else {
		countText := fmt.Sprintf("Commits: %d", len(m.commitListFiltered))
		if m.commitListLoading {
			countText = "Loading commits..."
		} else if m.commitListErr != nil {
			countText = "Commits: error"
		} else if m.commitListFilterQuery != "" || m.commitListMergeOnly {
			countText = fmt.Sprintf("Commits: %d/%d", len(m.commitListFiltered), len(m.commitListLog.Entries))
		}
		statusParts = append(statusParts, countText)
	}
	if m.commitListLoadingMore {
		if m.commitListLoadingAll {
			statusParts = append(statusParts, "Loading all...")
		} else {
			statusParts = append(statusParts, "Loading more...")
		}
	} else if m.commitListMoreErr != nil {
		statusParts = append(statusParts, "Load more: error")
	} else if m.commitListLog.Truncated {
		statusParts = append(statusParts, fmt.Sprintf("Latest %d", len(m.commitListLog.Entries)))
	}
	if m.commitListMergeOnly {
		if m.focus == focusTree && m.commitListFilterQuery == "" {
			statusParts = append(statusParts, "Merges: only ([Esc] Clear)")
		} else {
			statusParts = append(statusParts, "Merges: only")
		}
	}
	if m.commitListFilterQuery != "" {
		statusParts = append(statusParts, fmt.Sprintf("Filter: %q ([Esc] Clear)", truncateToWidth(sanitizeBlameField(m.commitListFilterQuery), 20)))
	}
	if w := m.paneWidthStatusPart(); w != "" {
		statusParts = append(statusParts, w)
	}
	statusLine := strings.Join(statusParts, "  |  ")

	var hints []footerHint
	if m.focus == focusDetail {
		hints = append(hints,
			footerHint{text: "[↑/↓/j/k] Line", priority: 3},
			footerHint{text: "[d/u/PgUp/PgDn] Page", priority: 3},
		)
	} else {
		hints = append(hints,
			footerHint{text: "[↑/↓/j/k] Move", priority: 3},
		)
	}
	if m.opts.CommitFilesLoader != nil {
		hints = append(hints, footerHint{text: "[Enter] Files", priority: 1})
	}
	mergeHint := "[m] Merges"
	if m.commitListMergeOnly {
		mergeHint = "[m] Merges:on"
	}
	hints = append(hints,
		footerHint{text: mergeHint, priority: 2},
		footerHint{text: "[/] Filter", priority: 1},
	)
	if m.canLoadMoreCommits() {
		moreLabel := fmt.Sprintf("[+] +%d", commitListPageSize)
		morePriority := 2
		if m.commitListMoreErr != nil {
			moreLabel = "[+] Retry"
			morePriority = 1
		}
		hints = append(hints,
			footerHint{text: moreLabel, priority: morePriority},
			footerHint{text: "[a] All", priority: 2},
		)
	}
	hints = append(hints,
		footerHint{text: "[Tab] Focus", priority: 1},
		footerHint{text: "[C] Tree", priority: 1},
		footerHint{text: "[S] Summary", priority: 2},
		footerHint{text: "[</>] Width", priority: 3},
	)
	if m.focus == focusDetail {
		hints = append(hints, footerHint{text: "[Esc] Commits", priority: 2})
	} else if m.commitListFilterQuery != "" || m.commitListMergeOnly {
		hints = append(hints, footerHint{text: "[Esc] Clear", priority: 2})
	} else {
		hints = append(hints, footerHint{text: "[Esc] Tree", priority: 2})
	}
	return m.renderTwoRowFooter(statusLine, hints, footerRightPinnedDefault)
}
