package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type commitPatchKey struct {
	hash             string
	path             string
	ignoreWhitespace bool
}

type commitDrillCacheEntry struct {
	report model.CommitFilesReport
	err    error
}

type commitFilesLoadedMsg struct {
	seq    int
	hash   string
	report model.CommitFilesReport
	err    error
}

type commitPatchLoadedMsg struct {
	seq   int
	key   commitPatchKey
	patch model.FilePatch
	err   error
}

// commitDrillState isolates all navigation, filter, diff, and search state for the
// single-commit drill-down view so exiting restores the main TUI view losslessly.
type commitDrillState struct {
	hash                 string
	loading              bool
	loadErr              error
	filesCancel          context.CancelFunc
	report               *model.CommitFilesReport
	focus                paneFocus
	cursor               int
	scrollOffset         int
	visibleNodes         []flatNode
	sortIndex            int
	sortField            string
	filterInput          textinput.Model
	isFiltering          bool
	filterQuery          string
	detailViewport       detailViewport
	detailCursor         int
	detailLines          []detailLogicalLine
	detailLineRowStart   []int
	detailLineRowEnd     []int
	activeDiffPath       string
	activeIsDir          bool
	lastDiffWidth        int
	activeDiffSignals    model.SignalCounts
	patchLoadSeq         int
	patchLoading         bool
	patchLoadingPath     string
	patchLoadingIgnoreWS bool
	patchCancel          context.CancelFunc
	ignoreWhitespace     bool
	searchInput          textinput.Model
	isSearching          bool
	searchQuery          string
	searchMatches        []int
	searchPrevQuery      string
	searchPrevCursor     int
	searchAnchorCursor   int
	searchPendingJump    bool
	mainSelectionDirty   bool
}

func cloneCommitFilesReport(src model.CommitFilesReport) model.CommitFilesReport {
	out := src
	if src.Tree != nil {
		treeCopy := *src.Tree
		treeCopy.Root = cloneTreeNode(src.Tree.Root)
		out.Tree = &treeCopy
	}
	return out
}

func cloneTreeNode(n *model.TreeNode) *model.TreeNode {
	if n == nil {
		return nil
	}
	cp := *n
	if len(n.FileDiffs) > 0 {
		cp.FileDiffs = make([]model.FileDiff, len(n.FileDiffs))
		copy(cp.FileDiffs, n.FileDiffs)
	}
	if len(n.Children) > 0 {
		cp.Children = make([]*model.TreeNode, len(n.Children))
		for i, ch := range n.Children {
			cp.Children[i] = cloneTreeNode(ch)
		}
	}
	return &cp
}

func (m *AppModel) newTextInput(placeholder string) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.Prompt = "/ "
	if m.opts.NoColor {
		ti.PromptStyle = lipgloss.NewStyle()
		ti.TextStyle = lipgloss.NewStyle()
		ti.PlaceholderStyle = lipgloss.NewStyle()
		ti.Cursor.Style = lipgloss.NewStyle()
		ti.Cursor.TextStyle = lipgloss.NewStyle()
	}
	return ti
}

func (m *AppModel) canDrillSelectedCommit() bool {
	if m.opts.CommitFilesLoader == nil {
		return false
	}
	if m.detailCursor < 0 || m.detailCursor >= len(m.detailLines) {
		return false
	}
	line := m.detailLines[m.detailCursor]
	return line.commitKind == commitKindCommit && strings.TrimSpace(line.commitHash) != ""
}

func (m *AppModel) enterSelectedCommitDrilldown() tea.Cmd {
	if !m.canDrillSelectedCommit() {
		return nil
	}
	hash := strings.TrimSpace(m.detailLines[m.detailCursor].commitHash)
	return m.enterCommitDrilldown(hash)
}

func (d *commitDrillState) cancelFilesLoad() {
	if d != nil && d.filesCancel != nil {
		d.filesCancel()
		d.filesCancel = nil
	}
}

func (d *commitDrillState) cancelPatchLoad() {
	if d != nil && d.patchCancel != nil {
		d.patchCancel()
		d.patchCancel = nil
	}
}

func (d *commitDrillState) invalidatePatchLoad() {
	if d == nil {
		return
	}
	d.cancelPatchLoad()
	d.patchLoadSeq++
	d.patchLoading = false
	d.patchLoadingPath = ""
	d.patchLoadingIgnoreWS = false
}

func (m *AppModel) cancelDrillLoads() {
	if m.drill == nil {
		return
	}
	m.drill.cancelFilesLoad()
	m.drill.loading = false
	m.drill.invalidatePatchLoad()
	m.drillLoadSeq++
}

func (m *AppModel) enterCommitDrilldown(hash string) tea.Cmd {
	hash = strings.TrimSpace(hash)
	if hash == "" || m.opts.CommitFilesLoader == nil {
		return nil
	}

	d := &commitDrillState{
		hash:             hash,
		focus:            focusTree,
		sortIndex:        0,
		sortField:        defaultSortFields[0],
		ignoreWhitespace: m.ignoreWhitespace && m.opts.CommitPatchLoader != nil,
		filterInput:      m.newTextInput("filter commit files..."),
		searchInput:      m.newTextInput("search..."),
		detailViewport:   newDetailViewport(30, 18),
	}
	m.cancelViewLoads()
	m.drill = d
	m.syncDrillLayout()

	if entry, ok := m.commitDrillCache[hash]; ok {
		m.drillLoadSeq++
		d.loading = false
		if entry.err != nil {
			d.loadErr = entry.err
			return nil
		}
		rep := cloneCommitFilesReport(entry.report)
		d.report = &rep
		d.rebuildVisibleNodes()
		return m.onDrillSelectionChanged()
	}

	m.drillLoadSeq++
	seq := m.drillLoadSeq
	d.loading = true
	loader := m.opts.CommitFilesLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	d.filesCancel = cancel
	return func() tea.Msg {
		defer cancel()
		rep, err := loader(ctx, hash)
		return commitFilesLoadedMsg{
			seq:    seq,
			hash:   hash,
			report: rep,
			err:    err,
		}
	}
}

func (m *AppModel) exitCommitDrilldown() {
	_ = m.exitCommitDrilldownCmd()
}

func (m *AppModel) exitCommitDrilldownCmd() tea.Cmd {
	if m.drill == nil {
		return nil
	}
	selectionDirty := m.drill.mainSelectionDirty
	m.cancelDrillLoads()
	m.drill = nil
	if m.leftMode == leftPaneCommits {
		m.syncDetailLayout()
		return m.ensureCommitListPreviewLoaded()
	}
	m.syncDetailLayout()
	if selectionDirty {
		return m.onSelectionChanged()
	}
	curr := m.currentNode()
	var diffCmd, logCmd, blameCmd, commitCmd tea.Cmd
	if m.logMode != logModeNone && m.hasLogLoader() {
		logCmd = m.ensureLogLoaded(curr, m.logMode == logModeDetail)
	} else {
		diffCmd = m.ensureDiffLoaded(curr)
		blameCmd = m.ensureBlameLoaded(curr)
	}
	m.refreshDetailViewport(false)
	m.ensureDetailCursorVisible()
	if m.showCommitDetail {
		commitCmd = m.ensureSelectedCommitLoaded()
	}
	return batchCmds(diffCmd, logCmd, blameCmd, commitCmd)
}

func (m *AppModel) handleCommitFilesLoaded(msg commitFilesLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.commitDrillCache[msg.hash] = commitDrillCacheEntry{
			report: msg.report,
			err:    msg.err,
		}
	}
	if msg.seq != m.drillLoadSeq || m.drill == nil || m.drill.hash != msg.hash {
		return nil
	}
	d := m.drill
	d.cancelFilesLoad()
	d.loading = false
	if isCanceled {
		return nil
	}
	if msg.err != nil {
		d.loadErr = msg.err
		return nil
	}
	rep := cloneCommitFilesReport(msg.report)
	d.report = &rep
	d.loadErr = nil
	d.rebuildVisibleNodes()
	m.syncDrillLayout()
	return m.onDrillSelectionChanged()
}

func (m *AppModel) canToggleDrillIgnoreWhitespace() bool {
	return m.opts.CommitPatchLoader != nil
}

func (m *AppModel) effectiveDrillIgnoreWhitespace() bool {
	return m.drill != nil && m.drill.ignoreWhitespace && m.canToggleDrillIgnoreWhitespace()
}

func (m *AppModel) toggleDrillIgnoreWhitespace() tea.Cmd {
	d := m.drill
	if d == nil || !m.canToggleDrillIgnoreWhitespace() {
		return nil
	}
	curr := d.currentNode()
	if curr == nil || curr.IsDir {
		return nil
	}
	d.ignoreWhitespace = !d.ignoreWhitespace
	d.detailCursor = 0
	d.detailViewport.SetYOffset(0)

	ignoreWS := m.effectiveDrillIgnoreWhitespace()
	key := commitPatchKey{hash: d.hash, path: curr.Path, ignoreWhitespace: ignoreWS}
	if entry, ok := m.commitPatchCache[key]; ok {
		d.invalidatePatchLoad()
		d.searchPendingJump = false
		m.renderDrillDiffContent(curr.Path, entry, true)
		if d.searchQuery != "" && len(d.searchMatches) > 0 {
			d.setDetailCursor(d.searchMatches[0])
		}
		d.ensureDetailCursorVisible()
		return nil
	}

	d.cancelPatchLoad()
	d.patchLoadSeq++
	seq := d.patchLoadSeq
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	d.patchCancel = cancel
	d.patchLoading = true
	d.patchLoadingPath = curr.Path
	d.patchLoadingIgnoreWS = ignoreWS
	d.detailLines = nil
	d.detailLineRowStart = nil
	d.detailLineRowEnd = nil
	d.searchMatches = nil
	d.activeDiffSignals = model.SignalCounts{}
	d.searchPendingJump = d.searchQuery != ""
	d.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
	loader := m.opts.CommitPatchLoader
	return func() tea.Msg {
		defer cancel()
		patch, err := loader(ctx, key.hash, key.path, key.ignoreWhitespace)
		return commitPatchLoadedMsg{
			seq:   seq,
			key:   key,
			patch: patch,
			err:   err,
		}
	}
}

func (m *AppModel) handleCommitPatchLoaded(msg commitPatchLoadedMsg) tea.Cmd {
	isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
	if !isCanceled {
		m.commitPatchCache[msg.key] = diffCacheEntry{
			patch: msg.patch,
			err:   msg.err,
		}
	}
	d := m.drill
	if d == nil || d.hash != msg.key.hash || msg.seq != d.patchLoadSeq {
		return nil
	}
	curr := d.currentNode()
	if curr == nil || curr.IsDir || curr.Path != msg.key.path || msg.key.ignoreWhitespace != m.effectiveDrillIgnoreWhitespace() {
		return nil
	}
	d.cancelPatchLoad()
	d.patchLoading = false
	d.patchLoadingPath = ""
	d.patchLoadingIgnoreWS = false
	if isCanceled {
		return nil
	}
	d.activeDiffPath = msg.key.path
	m.renderDrillDiffContent(msg.key.path, m.commitPatchCache[msg.key], true)
	if d.searchPendingJump && !d.isSearching {
		d.searchPendingJump = false
		if d.searchQuery != "" && len(d.searchMatches) > 0 {
			d.setDetailCursor(d.searchMatches[0])
		}
	}
	d.ensureDetailCursorVisible()
	return nil
}

func (d *commitDrillState) currentNode() *model.TreeNode {
	if d == nil || len(d.visibleNodes) == 0 || d.cursor < 0 || d.cursor >= len(d.visibleNodes) {
		return nil
	}
	return d.visibleNodes[d.cursor].node
}

func (d *commitDrillState) rebuildVisibleNodes() {
	d.visibleNodes = nil
	if d.report == nil || d.report.Tree == nil || d.report.Tree.Root == nil {
		return
	}

	filterActive := d.filterQuery != ""
	var matches map[*model.TreeNode]bool
	if filterActive {
		matches = evaluateQueryFilter(d.report.Tree.Root, d.filterQuery)
	}

	var collect func(node *model.TreeNode, prefix string, isLast bool, isRoot bool)
	collect = func(node *model.TreeNode, prefix string, isLast bool, isRoot bool) {
		if node == nil || (filterActive && !matches[node]) {
			return
		}

		displayPrefix := ""
		if !isRoot {
			branch := "├── "
			if isLast {
				branch = "└── "
			}
			displayPrefix = prefix + branch
		}

		d.visibleNodes = append(d.visibleNodes, flatNode{
			node:   node,
			prefix: displayPrefix,
			depth:  node.Depth,
		})

		expanded := node.Expanded
		if filterActive {
			expanded = true
		}
		if !node.IsDir || !expanded {
			return
		}

		childPrefix := prefix
		if !isRoot {
			if isLast {
				childPrefix += "    "
			} else {
				childPrefix += "│   "
			}
		}

		if !filterActive {
			for i, child := range node.Children {
				if child == nil {
					continue
				}
				collect(child, childPrefix, i == len(node.Children)-1, false)
			}
			return
		}

		var matchingChildren []*model.TreeNode
		for _, child := range node.Children {
			if matches[child] {
				matchingChildren = append(matchingChildren, child)
			}
		}
		for i, child := range matchingChildren {
			collect(child, childPrefix, i == len(matchingChildren)-1, false)
		}
	}

	collect(d.report.Tree.Root, "", true, true)
	if d.cursor >= len(d.visibleNodes) {
		d.cursor = len(d.visibleNodes) - 1
	}
	if d.cursor < 0 {
		d.cursor = 0
	}
}

func (d *commitDrillState) resortTree(node *model.TreeNode) {
	if node == nil {
		return
	}
	sortTreeChildren(node.Children, d.sortField, false)
	for _, ch := range node.Children {
		d.resortTree(ch)
	}
}

func (d *commitDrillState) setAllExpanded(node *model.TreeNode, expanded bool) {
	if node == nil {
		return
	}
	if node.IsDir {
		node.Expanded = expanded
	}
	for _, ch := range node.Children {
		d.setAllExpanded(ch, expanded)
	}
}

func (m *AppModel) drillAdjustScroll() {
	d := m.drill
	if d == nil {
		return
	}
	contentHeight, _, _, _ := m.paneDimensionsForFocus(d.focus)
	visibleRows := contentHeight - 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	if d.cursor < d.scrollOffset {
		d.scrollOffset = d.cursor
	} else if d.cursor >= d.scrollOffset+visibleRows {
		d.scrollOffset = d.cursor - visibleRows + 1
	}
	maxOffset := len(d.visibleNodes) - visibleRows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if d.scrollOffset > maxOffset {
		d.scrollOffset = maxOffset
	}
	if d.scrollOffset < 0 {
		d.scrollOffset = 0
	}
}

func (m *AppModel) drillDetailHeaderLines(contentHeight int) int {
	_ = contentHeight
	return 4 // Title, Path, Diff/Files summary, separator
}

func (m *AppModel) syncDrillFilterInputWidth() {
	d := m.drill
	if d == nil {
		return
	}
	// Reserve prompt width + trailing cursor cell (1 col) + 1 col margin.
	inputWidth := m.width - lipgloss.Width(d.filterInput.Prompt) - 2
	if inputWidth < 1 {
		inputWidth = 1
	}
	d.filterInput.Width = inputWidth
}

func (m *AppModel) syncDrillSearchInputWidth() {
	d := m.drill
	if d == nil {
		return
	}
	const maxBadgeReserve = 12
	inputWidth := m.width - lipgloss.Width(d.searchInput.Prompt) - maxBadgeReserve - 2
	if inputWidth < 1 {
		inputWidth = 1
	}
	d.searchInput.Width = inputWidth
}

func (m *AppModel) syncDrillLayout() {
	d := m.drill
	if d == nil {
		return
	}
	if m.width < minTwoPaneWidth && d.focus == focusDetail {
		d.focus = focusTree
		if d.isSearching {
			d.isSearching = false
			d.searchInput.Blur()
			d.searchQuery = d.searchPrevQuery
			d.searchInput.SetValue(d.searchPrevQuery)
			d.detailCursor = d.searchPrevCursor
			d.searchPrevQuery = ""
			d.searchPrevCursor = 0
			d.searchAnchorCursor = 0
			d.searchPendingJump = false
			d.clampDetailCursor()
			d.lastDiffWidth = 0
		}
	}
	m.syncDrillFilterInputWidth()
	m.syncDrillSearchInputWidth()

	contentHeight, _, _, rightInnerWidth := m.paneDimensionsForFocus(d.focus)
	if rightInnerWidth <= 0 {
		return
	}
	vpHeight := contentHeight - m.drillDetailHeaderLines(contentHeight)
	if vpHeight < 1 {
		vpHeight = 1
	}
	prevWidth := d.detailViewport.Width
	d.detailViewport.Width = rightInnerWidth
	d.detailViewport.Height = vpHeight
	if prevWidth != rightInnerWidth || d.lastDiffWidth == 0 {
		m.refreshDrillDetailViewport(false)
	}
	d.detailViewport.SetYOffset(d.detailViewport.YOffset)
	d.ensureDetailCursorVisible()
	m.drillAdjustScroll()
}

func (m *AppModel) paneDimensionsForFocus(focus paneFocus) (contentHeight, leftWidth, rightWidth, rightInnerWidth int) {
	contentHeight = m.height - 6
	if contentHeight < 5 {
		contentHeight = 5
	}
	if m.width < minTwoPaneWidth {
		return contentHeight, max(1, m.width-4), 0, 0
	}
	minLeft, maxLeft := m.paneLeftWidthBounds()
	leftWidth = clampInt(m.baseLeftPaneWidthForFocus(focus)+m.paneWidthOffset, minLeft, maxLeft)
	rightWidth = m.width - leftWidth - 5
	if rightWidth < minRightPaneWidth {
		rightWidth = minRightPaneWidth
	}
	rightInnerWidth = rightWidth - 4
	if rightInnerWidth < 6 {
		rightInnerWidth = 6
	}
	return contentHeight, leftWidth, rightWidth, rightInnerWidth
}

func (d *commitDrillState) clearSearch() {
	d.isSearching = false
	d.searchInput.Blur()
	d.searchInput.SetValue("")
	d.searchQuery = ""
	d.searchMatches = nil
	d.searchPrevQuery = ""
	d.searchPrevCursor = 0
	d.searchAnchorCursor = 0
	d.searchPendingJump = false
}

func (d *commitDrillState) clampDetailCursor() {
	if len(d.detailLines) == 0 {
		d.detailCursor = 0
		return
	}
	if d.detailCursor < 0 {
		d.detailCursor = 0
	}
	if d.detailCursor >= len(d.detailLines) {
		d.detailCursor = len(d.detailLines) - 1
	}
}

func (d *commitDrillState) ensureDetailCursorVisible() {
	if len(d.detailLineRowStart) == 0 || d.detailCursor < 0 || d.detailCursor >= len(d.detailLineRowStart) {
		return
	}
	vpHeight := d.detailViewport.Height
	if vpHeight <= 0 {
		return
	}
	startRow := d.detailLineRowStart[d.detailCursor]
	endRow := d.detailLineRowEnd[d.detailCursor]
	if d.detailCursor == len(d.detailLines)-1 {
		if total := d.detailViewport.TotalLineCount(); total > endRow {
			endRow = total
		}
	}
	yOff := d.detailViewport.YOffset
	if startRow < yOff {
		d.detailViewport.SetYOffset(startRow)
	} else if endRow > yOff+vpHeight {
		newOff := endRow - vpHeight
		if newOff > startRow {
			newOff = startRow
		}
		if newOff < 0 {
			newOff = 0
		}
		d.detailViewport.SetYOffset(newOff)
	}
}

func (d *commitDrillState) setDetailCursor(index int) {
	if len(d.detailLines) == 0 {
		d.detailCursor = 0
		return
	}
	if index < 0 {
		index = 0
	}
	if index >= len(d.detailLines) {
		index = len(d.detailLines) - 1
	}
	d.detailCursor = index
	d.ensureDetailCursorVisible()
}

func (d *commitDrillState) alignDetailCursorNearTop() {
	if len(d.detailLineRowStart) == 0 || d.detailCursor < 0 || d.detailCursor >= len(d.detailLineRowStart) {
		return
	}
	vpHeight := d.detailViewport.Height
	if vpHeight <= 0 {
		return
	}
	startRow := d.detailLineRowStart[d.detailCursor]
	maxOff := d.detailViewport.TotalLineCount() - vpHeight
	if maxOff < 0 {
		maxOff = 0
	}
	if startRow > maxOff {
		startRow = maxOff
	}
	if startRow < 0 {
		startRow = 0
	}
	d.detailViewport.SetYOffset(startRow)
}

func (d *commitDrillState) canSearchDetail() bool {
	curr := d.currentNode()
	return curr != nil && !curr.IsDir
}

func (m *AppModel) onDrillSelectionChanged() tea.Cmd {
	d := m.drill
	if d == nil {
		return nil
	}
	curr := d.currentNode()
	if curr == nil || curr.IsDir {
		d.invalidatePatchLoad()
		if curr != nil {
			d.activeDiffPath = curr.Path
			d.activeIsDir = true
		} else {
			d.activeDiffPath = ""
			d.activeIsDir = false
		}
		d.detailCursor = 0
		d.detailLines = nil
		d.detailLineRowStart = nil
		d.detailLineRowEnd = nil
		d.activeDiffSignals = model.SignalCounts{}
		d.clearSearch()
		d.lastDiffWidth = 0
		d.detailViewport.SetContent("")
		d.detailViewport.SetYOffset(0)
		return nil
	}

	pathChanged := d.activeDiffPath != curr.Path || d.activeIsDir != curr.IsDir
	if pathChanged {
		d.detailCursor = 0
		d.clearSearch()
		d.detailViewport.SetYOffset(0)
	}
	d.activeDiffPath = curr.Path
	d.activeIsDir = false

	ignoreWS := m.effectiveDrillIgnoreWhitespace()
	key := commitPatchKey{hash: d.hash, path: curr.Path, ignoreWhitespace: ignoreWS}
	if entry, ok := m.commitPatchCache[key]; ok {
		d.invalidatePatchLoad()
		m.renderDrillDiffContent(curr.Path, entry, pathChanged)
		return nil
	}

	if d.patchLoading && d.patchLoadingPath == curr.Path && d.patchLoadingIgnoreWS == ignoreWS {
		return nil
	}
	if m.opts.CommitPatchLoader == nil {
		d.invalidatePatchLoad()
		d.detailLines = nil
		d.detailLineRowStart = nil
		d.detailLineRowEnd = nil
		d.searchMatches = nil
		d.activeDiffSignals = model.SignalCounts{}
		d.detailViewport.SetContent(m.styled(diffMetaStyle, "  Patch diff unavailable"))
		return nil
	}

	d.cancelPatchLoad()
	d.patchLoadSeq++
	seq := d.patchLoadSeq
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	d.patchCancel = cancel
	d.patchLoading = true
	d.patchLoadingPath = curr.Path
	d.patchLoadingIgnoreWS = ignoreWS
	d.detailLines = nil
	d.detailLineRowStart = nil
	d.detailLineRowEnd = nil
	d.searchMatches = nil
	d.activeDiffSignals = model.SignalCounts{}
	d.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
	d.detailViewport.SetYOffset(0)
	loader := m.opts.CommitPatchLoader
	return func() tea.Msg {
		defer cancel()
		patch, err := loader(ctx, key.hash, key.path, key.ignoreWhitespace)
		return commitPatchLoadedMsg{
			seq:   seq,
			key:   key,
			patch: patch,
			err:   err,
		}
	}
}

func (m *AppModel) refreshDrillDetailViewport(resetScroll bool) {
	d := m.drill
	if d == nil {
		return
	}
	curr := d.currentNode()
	if curr == nil || curr.IsDir {
		return
	}
	ignoreWS := m.effectiveDrillIgnoreWhitespace()
	if d.patchLoading && d.patchLoadingPath == curr.Path && d.patchLoadingIgnoreWS == ignoreWS {
		d.detailLines = nil
		d.detailLineRowStart = nil
		d.detailLineRowEnd = nil
		d.searchMatches = nil
		d.activeDiffSignals = model.SignalCounts{}
		d.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
		if resetScroll {
			d.detailViewport.SetYOffset(0)
		}
		return
	}
	key := commitPatchKey{hash: d.hash, path: curr.Path, ignoreWhitespace: ignoreWS}
	if entry, ok := m.commitPatchCache[key]; ok {
		m.renderDrillDiffContent(curr.Path, entry, resetScroll)
	}
}

func (m *AppModel) renderDrillDiffContent(path string, entry diffCacheEntry, resetScroll bool) {
	d := m.drill
	if d == nil {
		return
	}
	_ = path
	width := d.detailViewport.Width
	if width < 1 {
		width = 40
	}
	d.lastDiffWidth = width
	d.detailLines = nil
	d.detailLineRowStart = nil
	d.detailLineRowEnd = nil
	d.searchMatches = nil
	d.activeDiffSignals = model.SignalCounts{}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load diff: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		d.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			d.detailViewport.SetYOffset(0)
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
		d.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			d.detailViewport.SetYOffset(0)
		}
		return
	}

	rawLines := strings.Split(entry.patch.Diff, "\n")
	d.detailLines = make([]detailLogicalLine, len(rawLines))
	rowStarts := make([]int, len(rawLines))
	rowEnds := make([]int, len(rawLines))
	d.detailLineRowStart = rowStarts
	d.detailLineRowEnd = rowEnds

	inHunk := false
	oldLine := 0
	newLine := 0
	cleanLines := make([]string, len(rawLines))
	kinds := make([]diffLineKind, len(rawLines))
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
			d.detailLines[i] = detailLogicalLine{diffKind: kind, oldLineNo: oldLine, newLineNo: newLine}
		case diffLineContext:
			if i == len(rawLines)-1 && clean == "" {
				kinds[i] = diffLineMeta
				d.detailLines[i] = detailLogicalLine{diffKind: diffLineMeta}
				continue
			}
			d.detailLines[i] = detailLogicalLine{diffKind: kind, oldLineNo: oldLine, newLineNo: newLine}
			oldLine++
			newLine++
		case diffLineDeleted:
			d.detailLines[i] = detailLogicalLine{diffKind: kind, oldLineNo: oldLine, newLineNo: newLine}
			oldLine++
		case diffLineAdded:
			d.detailLines[i] = detailLogicalLine{diffKind: kind, newLineNo: newLine}
			newLine++
		default:
			d.detailLines[i] = detailLogicalLine{diffKind: kind}
		}
	}

	d.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	sq := compileSearchQuery(d.searchQuery)
	searchQuery := d.searchQuery
	expandedLines := make([]string, len(cleanLines))
	totalRows := 0
	for i, clean := range cleanLines {
		expanded := expandTabs(clean)
		expandedLines[i] = expanded
		rowStarts[i] = totalRows
		totalRows += wrappedRowCount(expanded, bodyWidth)
		rowEnds[i] = totalRows
		if !sq.empty() && sq.matches(expanded) {
			d.searchMatches = append(d.searchMatches, i)
		}
	}
	lineSignalSpans, signalCounts := buildSignalLineData(expandedLines, kinds)
	d.activeDiffSignals = signalCounts
	for i := range lineSignalSpans {
		if len(lineSignalSpans[i]) > 0 {
			d.detailLines[i].hasSignal = true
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

	d.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, min(bottom, logicalEnd))
		for i := first; i < last; i++ {
			hl := rowHighlightNone
			if d.focus == focusDetail && i == d.detailCursor {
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
		d.detailViewport.SetYOffset(0)
	}
}

func (m *AppModel) updateDrillKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := m.drill
	if d == nil {
		return m, nil
	}

	if d.isFiltering {
		switch msg.String() {
		case "ctrl+c":
			m.cancelAllLoads()
			return m, tea.Quit
		case "enter", "esc":
			d.isFiltering = false
			d.filterInput.Blur()
			d.filterQuery = d.filterInput.Value()
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		default:
			var cmd tea.Cmd
			d.filterInput, cmd = d.filterInput.Update(msg)
			d.filterQuery = d.filterInput.Value()
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, tea.Batch(cmd, m.onDrillSelectionChanged())
		}
	}

	if d.isSearching {
		switch msg.String() {
		case "ctrl+c":
			m.cancelAllLoads()
			return m, tea.Quit
		case "enter":
			d.isSearching = false
			d.searchPendingJump = false
			d.searchInput.Blur()
			d.searchQuery = d.searchInput.Value()
			m.refreshDrillDetailViewport(false)
			d.ensureDetailCursorVisible()
			return m, nil
		case "esc":
			d.isSearching = false
			d.searchPendingJump = false
			d.searchInput.Blur()
			d.searchQuery = d.searchPrevQuery
			d.searchInput.SetValue(d.searchPrevQuery)
			d.detailCursor = d.searchPrevCursor
			d.clampDetailCursor()
			m.refreshDrillDetailViewport(false)
			d.ensureDetailCursorVisible()
			return m, nil
		default:
			var cmd tea.Cmd
			m.syncDrillSearchInputWidth()
			d.searchInput, cmd = d.searchInput.Update(msg)
			d.searchQuery = d.searchInput.Value()
			m.refreshDrillDetailViewport(false)
			target := d.searchAnchorCursor
			if d.searchQuery != "" && len(d.searchMatches) > 0 {
				target = firstMatchAtOrAfter(d.searchMatches, d.searchAnchorCursor)
			}
			if target < 0 {
				target = 0
			}
			if len(d.detailLines) > 0 && target >= len(d.detailLines) {
				target = len(d.detailLines) - 1
			} else if len(d.detailLines) == 0 {
				target = 0
			}
			d.detailCursor = target
			d.ensureDetailCursorVisible()
			return m, cmd
		}
	}

	switch msg.String() {
	case "backspace":
		return m, m.exitCommitDrilldownCmd()
	case "tab", "shift+tab":
		if m.width >= minTwoPaneWidth {
			if d.focus == focusTree {
				d.focus = focusDetail
			} else {
				d.focus = focusTree
			}
			m.syncDrillLayout()
			d.ensureDetailCursorVisible()
		}
		return m, nil
	}

	if d.focus == focusDetail {
		return m.updateDrillDetailFocus(msg)
	}
	return m.updateDrillTreeFocus(msg)
}

func (m *AppModel) updateDrillDetailFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := m.drill
	switch msg.String() {
	case "esc":
		if d.searchQuery != "" {
			d.clearSearch()
			m.refreshDrillDetailViewport(false)
			return m, nil
		}
		d.focus = focusTree
		m.syncDrillLayout()
		return m, nil
	case "n":
		m.jumpDrillSearchMatch(1)
	case "N":
		m.jumpDrillSearchMatch(-1)
	case "up", "k":
		m.moveDrillDetailCursor(-1)
	case "down", "j":
		m.moveDrillDetailCursor(1)
	case "[":
		m.jumpDrillDiffHunk(-1)
	case "]":
		m.jumpDrillDiffHunk(1)
	case "{":
		m.jumpDrillDiffSignal(-1)
	case "}":
		m.jumpDrillDiffSignal(1)
	case "w":
		return m, m.toggleDrillIgnoreWhitespace()
	case "u", "ctrl+u":
		step := d.detailViewport.Height / 2
		if step < 1 {
			step = 1
		}
		m.moveDrillDetailCursor(-step)
	case "d", "ctrl+d":
		step := d.detailViewport.Height / 2
		if step < 1 {
			step = 1
		}
		m.moveDrillDetailCursor(step)
	case "pgup":
		step := d.detailViewport.Height
		if step < 1 {
			step = 1
		}
		m.moveDrillDetailCursor(-step)
	case "pgdown":
		step := d.detailViewport.Height
		if step < 1 {
			step = 1
		}
		m.moveDrillDetailCursor(step)
	case "g", "home":
		d.setDetailCursor(0)
		d.ensureDetailCursorVisible()
	case "G", "end":
		d.setDetailCursor(len(d.detailLines) - 1)
		d.ensureDetailCursorVisible()
	case "/":
		if d.canSearchDetail() {
			d.searchPrevQuery = d.searchQuery
			d.searchPrevCursor = d.detailCursor
			d.searchAnchorCursor = d.detailCursor
			d.searchPendingJump = false
			d.isSearching = true
			d.searchQuery = ""
			m.syncDrillSearchInputWidth()
			d.searchInput.SetValue("")
			d.searchInput.Focus()
			m.refreshDrillDetailViewport(false)
			return m, textinput.Blink
		}
		d.focus = focusTree
		m.syncDrillLayout()
		d.isFiltering = true
		d.filterInput.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m *AppModel) moveDrillDetailCursor(delta int) {
	d := m.drill
	if len(d.detailLines) == 0 {
		d.detailCursor = 0
		return
	}
	next := d.detailCursor + delta
	if next < 0 {
		next = 0
	}
	if next >= len(d.detailLines) {
		next = len(d.detailLines) - 1
	}
	if next == d.detailCursor {
		d.ensureDetailCursorVisible()
		return
	}
	d.detailCursor = next
	d.searchPendingJump = false
	d.ensureDetailCursorVisible()
}

func (m *AppModel) jumpDrillSearchMatch(dir int) {
	d := m.drill
	if d.searchQuery == "" || len(d.searchMatches) == 0 {
		return
	}
	d.searchPendingJump = false
	var target int
	if dir >= 0 {
		target = d.searchMatches[0]
		for _, idx := range d.searchMatches {
			if idx > d.detailCursor {
				target = idx
				break
			}
		}
	} else {
		target = d.searchMatches[len(d.searchMatches)-1]
		for i := len(d.searchMatches) - 1; i >= 0; i-- {
			if d.searchMatches[i] < d.detailCursor {
				target = d.searchMatches[i]
				break
			}
		}
	}
	d.setDetailCursor(target)
	d.ensureDetailCursorVisible()
}

func (m *AppModel) jumpDrillDiffHunk(dir int) {
	d := m.drill
	curr := d.currentNode()
	if curr == nil || curr.IsDir || len(d.detailLines) == 0 {
		return
	}
	hunks := diffHunkStarts(d.detailLines)
	if len(hunks) == 0 {
		return
	}
	var target int
	if dir >= 0 {
		target = hunks[0]
		for _, idx := range hunks {
			if idx > d.detailCursor {
				target = idx
				break
			}
		}
	} else {
		target = hunks[len(hunks)-1]
		for i := len(hunks) - 1; i >= 0; i-- {
			if hunks[i] < d.detailCursor {
				target = hunks[i]
				break
			}
		}
	}
	d.searchPendingJump = false
	d.setDetailCursor(target)
	d.alignDetailCursorNearTop()
	d.ensureDetailCursorVisible()
}

func (m *AppModel) updateDrillTreeFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := m.drill
	switch msg.String() {
	case "esc":
		if d.filterQuery != "" {
			d.filterQuery = ""
			d.filterInput.SetValue("")
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
		return m, m.exitCommitDrilldownCmd()
	case "up", "k":
		if d.cursor > 0 {
			d.cursor--
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
	case "down", "j":
		if d.cursor < len(d.visibleNodes)-1 {
			d.cursor++
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
	case "enter":
		if curr := d.currentNode(); curr != nil {
			if curr.IsDir {
				curr.Expanded = !curr.Expanded
				d.rebuildVisibleNodes()
				m.drillAdjustScroll()
				return m, m.onDrillSelectionChanged()
			}
			if m.width >= minTwoPaneWidth {
				d.focus = focusDetail
				m.syncDrillLayout()
				d.ensureDetailCursorVisible()
			}
		}
	case " ", "right":
		if curr := d.currentNode(); curr != nil && curr.IsDir {
			curr.Expanded = !curr.Expanded
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
	case "left", "h":
		if curr := d.currentNode(); curr != nil {
			if curr.IsDir && curr.Expanded {
				curr.Expanded = false
				d.rebuildVisibleNodes()
				m.drillAdjustScroll()
				return m, m.onDrillSelectionChanged()
			} else if d.cursor > 0 {
				startDepth := d.visibleNodes[d.cursor].depth
				for i := d.cursor - 1; i >= 0; i-- {
					if d.visibleNodes[i].depth < startDepth {
						d.cursor = i
						m.drillAdjustScroll()
						return m, m.onDrillSelectionChanged()
					}
				}
			}
		}
	case "o":
		if d.report != nil && d.report.Tree != nil {
			d.setAllExpanded(d.report.Tree.Root, true)
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
	case "O":
		if d.report != nil && d.report.Tree != nil {
			d.setAllExpanded(d.report.Tree.Root, false)
			if d.report.Tree.Root != nil {
				d.report.Tree.Root.Expanded = true
			}
			d.rebuildVisibleNodes()
			m.drillAdjustScroll()
			return m, m.onDrillSelectionChanged()
		}
	case "s":
		prevPath := ""
		if curr := d.currentNode(); curr != nil {
			prevPath = curr.Path
		}
		d.sortIndex = (d.sortIndex + 1) % len(defaultSortFields)
		d.sortField = defaultSortFields[d.sortIndex]
		if d.report != nil && d.report.Tree != nil {
			d.resortTree(d.report.Tree.Root)
		}
		d.rebuildVisibleNodes()
		if prevPath != "" {
			for i, fn := range d.visibleNodes {
				if fn.node != nil && fn.node.Path == prevPath {
					d.cursor = i
					break
				}
			}
		}
		m.drillAdjustScroll()
		return m, m.onDrillSelectionChanged()
	case "w":
		return m, m.toggleDrillIgnoreWhitespace()
	case "/":
		d.isFiltering = true
		m.syncDrillFilterInputWidth()
		d.filterInput.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m *AppModel) renderDrillView() string {
	header := m.renderDrillHeader()
	mainContent := m.renderDrillMainPanes()
	footer := m.renderDrillFooter()
	return lipgloss.JoinVertical(lipgloss.Left, header, mainContent, footer)
}

func (m *AppModel) renderDrillHeader() string {
	d := m.drill
	title := m.styled(drillTitleStyle, "Commit Drill-down")
	availWidth := 0
	if m.width > 0 {
		availWidth = m.width - lipgloss.Width(title) - 2
		if availWidth <= 0 {
			return title + "\n"
		}
	}

	shortHash := shortDisplayHash(d.hash)
	if d.loading {
		info := m.styled(headerInfoStyle, truncateToWidth(fmt.Sprintf("Commit: %s  |  Loading changed files...", shortHash), availWidth))
		return lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", info) + "\n"
	}
	if d.loadErr != nil {
		info := m.styled(diffDeletedStyle, truncateToWidth(fmt.Sprintf("Commit: %s  |  Failed to load commit", shortHash), availWidth))
		return lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", info) + "\n"
	}
	if d.report == nil {
		return title + "\n"
	}

	c := d.report.Commit
	if c.ShortHash != "" {
		shortHash = shortDisplayHash(c.ShortHash)
	}
	subject := sanitizeBlameField(firstLine(c.Message))
	if subject == "" {
		subject = "(no subject)"
	}
	commitText := shortHash + " " + subject
	if d.report.IsMerge {
		commitText += " [Merge]"
	}

	var sum model.Summary
	if d.report.Tree != nil {
		sum = d.report.Tree.Summary
	}
	dateStr := ""
	if !c.Date.IsZero() {
		dateStr = " (" + c.Date.Format("2006-01-02") + ")"
	}
	statsSegs := []styledSegment{
		{text: fmt.Sprintf("  |  %s%s  |  Files: %d  ", sanitizeBlameField(c.AuthorName), dateStr, sum.TotalFiles), style: headerInfoStyle},
	}
	statsSegs = append(statsSegs, m.diffStatSegments(sum.TotalAdded, sum.TotalDeleted, " / ", headerInfoStyle)...)
	if d.report.Truncated {
		shown := sum.TotalFiles
		if d.report.TotalMatched > 0 && shown > d.report.TotalMatched {
			shown = d.report.TotalMatched
		}
		statsSegs = append(statsSegs, styledSegment{
			text:  fmt.Sprintf(" [first %d/%d]", shown, d.report.TotalMatched),
			style: headerInfoStyle,
		})
	}

	var info string
	if availWidth > 0 && lipgloss.Width(commitText) >= availWidth {
		info = m.styled(headerRangeStyle, truncateToWidth(commitText, availWidth))
	} else {
		statsAvail := 0
		if availWidth > 0 {
			statsAvail = availWidth - lipgloss.Width(commitText)
		}
		info = m.styled(headerRangeStyle, commitText) + renderTruncatedSegments(statsSegs, statsAvail, m.opts.NoColor)
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", info) + "\n"
}

func (m *AppModel) renderDrillMainPanes() string {
	d := m.drill
	contentHeight, leftWidth, rightWidth, rightInnerWidth := m.paneDimensionsForFocus(d.focus)
	if m.width < minTwoPaneWidth {
		treeContent := m.renderDrillTreePane(max(1, leftWidth-4), contentHeight)
		return m.paneBoxStyle(true).Width(leftWidth).Height(contentHeight).Render(treeContent)
	}

	treeContent := m.renderDrillTreePane(leftWidth-4, contentHeight)
	detailContent := m.renderDrillDetailPane(rightInnerWidth, contentHeight)

	leftPane := m.paneBoxStyle(d.focus == focusTree).Width(leftWidth).Height(contentHeight).Render(treeContent)
	rightPane := m.paneBoxStyle(d.focus == focusDetail).Width(rightWidth).Height(contentHeight).Render(detailContent)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}

func (m *AppModel) styleForFileStatus(st model.FileChangeStatus) lipgloss.Style {
	switch st {
	case model.FileStatusAdded:
		return statusAddedStyle
	case model.FileStatusModified:
		return statusModifiedStyle
	case model.FileStatusDeleted:
		return statusDeletedStyle
	default:
		return statusBinaryStyle
	}
}

func (m *AppModel) statusBadgeSegments(st model.FileChangeStatus, isBinary bool, hl rowHighlight) []styledSegment {
	var segs []styledSegment
	if st != model.FileStatusUnknown {
		segs = append(segs, styledSegment{text: "[" + string(st) + "]", style: m.styleForHighlight(m.styleForFileStatus(st), hl)})
	}
	if isBinary {
		segs = append(segs, styledSegment{text: "[B]", style: m.styleForHighlight(statusBinaryStyle, hl)})
	}
	return segs
}

func (m *AppModel) renderStatusBadge(st model.FileChangeStatus, isBinary bool) string {
	var parts []string
	if st != model.FileStatusUnknown {
		parts = append(parts, m.styled(m.styleForFileStatus(st), "["+string(st)+"]"))
	}
	if isBinary {
		parts = append(parts, m.styled(statusBinaryStyle, "[B]"))
	}
	return strings.Join(parts, "")
}

func (m *AppModel) renderDrillTreePane(width, height int) string {
	d := m.drill
	var lines []string
	title := "Commit Files"
	if d.report != nil && d.report.Commit.ShortHash != "" {
		title += " (" + shortDisplayHash(d.report.Commit.ShortHash) + ")"
	}
	lines = append(lines, m.styled(paneTitleStyle, truncateToWidth(title, width)))

	if d.loading {
		lines = append(lines, m.styled(diffMetaStyle, "  Loading commit files..."))
		return strings.Join(lines, "\n")
	}
	if d.loadErr != nil {
		errText := sanitizeBlameField(fmt.Sprintf("Error: %v", d.loadErr))
		for _, w := range wrapLine(errText, width) {
			if len(lines) >= height {
				break
			}
			lines = append(lines, m.styled(diffDeletedStyle, w))
		}
		return strings.Join(lines, "\n")
	}
	if len(d.visibleNodes) == 0 {
		msg := "  (No matching files)"
		if d.report != nil && d.report.Message != "" && d.filterQuery == "" {
			msg = "  " + sanitizeBlameField(d.report.Message)
		}
		lines = append(lines, truncateToWidth(msg, width))
		return strings.Join(lines, "\n")
	}

	visibleRows := height - 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	endIdx := d.scrollOffset + visibleRows
	if endIdx > len(d.visibleNodes) {
		endIdx = len(d.visibleNodes)
	}

	var totalChanges int
	if d.report != nil && d.report.Tree != nil {
		totalChanges = d.report.Tree.Summary.TotalAdded + d.report.Tree.Summary.TotalDeleted
	}

	for i := d.scrollOffset; i < endIdx; i++ {
		fn := d.visibleNodes[i]
		n := fn.node
		icon := "  "
		if n.IsDir {
			if n.Expanded {
				icon = "▼ "
			} else {
				icon = "▶ "
			}
		}

		isCursor := i == d.cursor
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

		segs := make([]styledSegment, 0, 14)
		segs = append(segs, styledSegment{text: fn.prefix + icon, style: neutral})
		if !n.IsDir {
			if badgeSegs := m.statusBadgeSegments(n.Status, n.IsBinary, hl); len(badgeSegs) > 0 {
				segs = append(segs, badgeSegs...)
				segs = append(segs, styledSegment{text: " ", style: neutral})
			}
		}
		segs = append(segs, styledSegment{text: sanitizeBlameField(n.Name), style: m.styleForHighlight(nameStyle, hl)})
		if n.IsDir {
			segs = append(segs, styledSegment{text: fmt.Sprintf(" (%d files, ", n.Files), style: neutral})
		} else {
			segs = append(segs, styledSegment{text: " (", style: neutral})
		}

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

		lines = append(lines, m.renderTreeRowSegments(segs, isCursor))
	}

	return strings.Join(lines, "\n")
}

func (m *AppModel) renderDrillDetailPane(width, height int) string {
	d := m.drill
	var lines []string
	curr := d.currentNode()

	headerTitle := "Commit / Info"
	if curr != nil && !curr.IsDir {
		headerTitle = "Commit / Diff"
		if m.effectiveDrillIgnoreWhitespace() {
			headerTitle += " [ignore-ws]"
		}
	}
	lines = append(lines, m.styled(detailHeaderStyle, truncateToWidth(headerTitle, width)))

	if d.loading {
		lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("  Loading commit metadata...", width)))
		return strings.Join(lines, "\n")
	}
	if d.loadErr != nil {
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load commit: %v", d.loadErr))
		for _, w := range wrapLine(errText, width) {
			if len(lines) >= height {
				break
			}
			lines = append(lines, m.styled(diffDeletedStyle, w))
		}
		return strings.Join(lines, "\n")
	}
	if curr == nil {
		lines = append(lines, truncateToWidth("  (No files match filter)", width))
		return strings.Join(lines, "\n")
	}

	lines = append(lines, truncateToWidth("Path: "+sanitizeBlameField(curr.Path), width))
	if curr.IsDir {
		segs := []styledSegment{
			{text: fmt.Sprintf("Files: %d  |  Net: ", curr.Files)},
			{text: fmt.Sprintf("%+d", curr.Net), style: m.netStatStyle(curr.Net, lipgloss.Style{})},
		}
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
	} else {
		segs := make([]styledSegment, 0, 10)
		if curr.Status != model.FileStatusUnknown {
			segs = append(segs, styledSegment{text: "[" + string(curr.Status) + "]", style: m.styleForFileStatus(curr.Status)})
		}
		if curr.IsBinary {
			segs = append(segs, styledSegment{text: "[B]", style: statusBinaryStyle})
		}
		if len(segs) > 0 {
			segs = append(segs, styledSegment{text: "  "})
		}
		segs = append(segs, styledSegment{text: "Diff: "})
		segs = append(segs, m.diffStatSegments(curr.Added, curr.Deleted, " / ", lipgloss.Style{})...)
		segs = append(segs,
			styledSegment{text: "  |  Net: "},
			styledSegment{text: fmt.Sprintf("%+d", curr.Net), style: m.netStatStyle(curr.Net, lipgloss.Style{})},
		)
		if d.activeDiffSignals.Total > 0 {
			segs = append(segs, m.signalSummarySegments(d.activeDiffSignals)...)
		}
		lines = append(lines, renderTruncatedSegments(segs, width, m.opts.NoColor))
	}
	lines = append(lines, strings.Repeat("─", width))

	if curr.IsDir {
		m.appendDrillDirInfo(&lines, d, curr, width, height)
		return strings.Join(lines, "\n")
	}

	vpHeight := height - m.drillDetailHeaderLines(height)
	if vpHeight < 1 {
		vpHeight = 1
	}
	if d.detailViewport.Width != width || d.detailViewport.Height != vpHeight || d.lastDiffWidth != width {
		d.detailViewport.Width = width
		d.detailViewport.Height = vpHeight
		m.refreshDrillDetailViewport(false)
	}
	lines = append(lines, d.detailViewport.View())
	return strings.Join(lines, "\n")
}

func (m *AppModel) appendDrillDirInfo(lines *[]string, d *commitDrillState, curr *model.TreeNode, width, height int) {
	if d.report != nil && len(*lines) < height {
		c := d.report.Commit
		hashLine := "Commit: " + sanitizeBlameField(c.Hash)
		if d.report.IsMerge {
			hashLine += fmt.Sprintf(" [Merge: %d parents, diff vs 1st parent]", d.report.ParentCount)
		}
		*lines = append(*lines, m.styled(commitDetailHeaderStyle, truncateToWidth(hashLine, width)))

		if len(*lines) < height {
			authorLine := "Author: " + sanitizeBlameField(c.AuthorName)
			if strings.TrimSpace(c.AuthorEmail) != "" {
				authorLine += " <" + sanitizeBlameField(c.AuthorEmail) + ">"
			}
			if !c.Date.IsZero() {
				authorLine += "  " + c.Date.Format("2006-01-02 15:04")
			}
			*lines = append(*lines, m.styled(commitDetailMetaStyle, truncateToWidth(authorLine, width)))
		}
		if d.report.Truncated && d.report.Message != "" && len(*lines) < height {
			*lines = append(*lines, m.styled(diffMetaStyle, truncateToWidth("Note: "+sanitizeBlameField(d.report.Message), width)))
		}
		if len(*lines) < height {
			*lines = append(*lines, "")
		}

		maxMsgLines := (height - len(*lines)) / 2
		if maxMsgLines < 3 {
			maxMsgLines = height - len(*lines)
		}
		if maxMsgLines > 0 {
			for _, ml := range wrapCommitMessage(c.Message, width, maxMsgLines) {
				if len(*lines) >= height {
					break
				}
				*lines = append(*lines, m.styled(commitDetailBodyStyle, ml))
			}
		}
		if len(*lines) < height {
			*lines = append(*lines, "")
		}
	}

	if len(curr.FileDiffs) == 0 {
		if len(*lines) < height {
			*lines = append(*lines, truncateToWidth("  (No direct files in this directory)", width))
		}
		return
	}

	diffs := make([]model.FileDiff, len(curr.FileDiffs))
	copy(diffs, curr.FileDiffs)
	sort.Slice(diffs, func(i, j int) bool {
		if a, b := diffs[i].Added+diffs[i].Deleted, diffs[j].Added+diffs[j].Deleted; a != b {
			return a > b
		}
		return diffs[i].Path < diffs[j].Path
	})

	if len(*lines) < height {
		*lines = append(*lines, m.styled(diffMetaStyle, truncateToWidth("Direct Files:", width)))
	}
	for i, f := range diffs {
		remaining := height - len(*lines)
		if remaining <= 0 {
			break
		}
		if remaining == 1 && i < len(diffs)-1 {
			*lines = append(*lines, truncateToWidth("  ... (more files truncated)", width))
			break
		}
		plainBadge := ""
		if f.Status != model.FileStatusUnknown {
			plainBadge += "[" + string(f.Status) + "]"
		}
		if f.IsBinary {
			plainBadge += "[B]"
		}
		badge := ""
		if b := m.renderStatusBadge(f.Status, f.IsBinary); b != "" {
			badge = b + " "
			plainBadge += " "
		}
		tailSegs := make([]styledSegment, 0, 5)
		tailSegs = append(tailSegs, styledSegment{text: sanitizeBlameField(f.Path) + " ("})
		tailSegs = append(tailSegs, m.diffStatSegments(f.Added, f.Deleted, " / ", lipgloss.Style{})...)
		tailSegs = append(tailSegs, styledSegment{text: ")"})
		badgeWidth := lipgloss.Width(plainBadge)
		if width <= badgeWidth {
			*lines = append(*lines, truncateToWidth(plainBadge, width))
			continue
		}
		*lines = append(*lines, badge+renderTruncatedSegments(tailSegs, width-badgeWidth, m.opts.NoColor))
	}
}

func (m *AppModel) detailSearchStatusBadgeFor(query string, matches []int, cursor int, isSearching bool) string {
	if query == "" {
		return ""
	}
	total := len(matches)
	if total == 0 {
		if isSearching {
			return "[No match]"
		}
		return "[0/0]"
	}
	for i, idx := range matches {
		if idx == cursor {
			return fmt.Sprintf("[%d/%d]", i+1, total)
		}
	}
	return fmt.Sprintf("[-/%d]", total)
}

func (m *AppModel) renderDrillFooter() string {
	d := m.drill
	if d.isFiltering {
		view := d.filterInput.View()
		if m.opts.NoColor {
			view = sanitizeDiffLine(view)
		}
		return m.renderInputTwoRowFooter(view, []footerHint{
			{text: "[Enter/Esc] Done", priority: 1},
		})
	}
	if d.isSearching {
		badge := m.detailSearchStatusBadgeFor(d.searchQuery, d.searchMatches, d.detailCursor, d.isSearching)
		view := d.searchInput.View()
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

	var statusLine string
	var hints []footerHint
	if d.focus == focusDetail {
		if d.searchQuery != "" {
			displayQuery := truncateToWidth(sanitizeBlameField(d.searchQuery), 20)
			badge := m.detailSearchStatusBadgeFor(d.searchQuery, d.searchMatches, d.detailCursor, false)
			statusLine = fmt.Sprintf("Commit Diff  |  /%s %s", displayQuery, badge)
			if m.effectiveDrillIgnoreWhitespace() {
				statusLine += "  |  IgnoreWS: on"
			}
			hints = []footerHint{
				{text: "[n/N] Match", priority: 1},
				{text: "[Esc] Clear", priority: 1},
				{text: "[/] Search", priority: 2},
				{text: "[Tab] Files", priority: 2},
				{text: "[Bksp] Back", priority: 1},
			}
		} else if d.canSearchDetail() {
			statusLine = "Commit Diff"
			if m.effectiveDrillIgnoreWhitespace() {
				statusLine += "  |  IgnoreWS: on"
			}
			if w := m.paneWidthStatusPart(); w != "" {
				statusLine += "  |  " + w
			}
			hints = append(hints,
				footerHint{text: "[↑/↓/j/k] Line", priority: 3},
				footerHint{text: "[[/]] Hunk", priority: 1},
				footerHint{text: "[{/}] Signal", priority: 2},
			)
			if m.canToggleDrillIgnoreWhitespace() {
				wsHint := "[w] IgnoreWS"
				if d.ignoreWhitespace {
					wsHint = "[w] IgnoreWS:on"
				}
				hints = append(hints, footerHint{text: wsHint, priority: 1})
			}
			hints = append(hints,
				footerHint{text: "[u/d/PgUp/PgDn] Page", priority: 3},
				footerHint{text: "[</>] Width", priority: 3},
				footerHint{text: "[/] Search", priority: 1},
				footerHint{text: "[Tab/Esc] Files", priority: 2},
				footerHint{text: "[Bksp] Back", priority: 1},
			)
		} else {
			statusLine = "Commit Info"
			if w := m.paneWidthStatusPart(); w != "" {
				statusLine += "  |  " + w
			}
			hints = []footerHint{
				{text: "[/] Filter", priority: 1},
				{text: "[Tab/Esc] Files", priority: 2},
				{text: "[Bksp] Back", priority: 1},
				{text: "[</>] Width", priority: 3},
			}
		}
	} else {
		statusLine = fmt.Sprintf("Commit Files  |  Sort: %s", d.sortField)
		if d.filterQuery != "" {
			statusLine += fmt.Sprintf("  |  Filter: %q ([Esc] Clear)", truncateToWidth(sanitizeBlameField(d.filterQuery), 20))
		}
		curr := d.currentNode()
		diffActive := curr != nil && !curr.IsDir
		if diffActive && m.effectiveDrillIgnoreWhitespace() {
			statusLine += "  |  IgnoreWS: on"
		}
		if w := m.paneWidthStatusPart(); w != "" {
			statusLine += "  |  " + w
		}
		hints = []footerHint{
			{text: "[↑/↓/j/k] Move", priority: 3},
			{text: "[Enter/Space] Toggle", priority: 3},
			{text: "[o/O] All", priority: 3},
			{text: "[s] Sort", priority: 2},
			{text: "[</>] Width", priority: 3},
			{text: "[/] Filter", priority: 1},
			{text: "[Tab] Diff", priority: 1},
			{text: "[Esc/Bksp] Back", priority: 1},
		}
		if diffActive && m.canToggleDrillIgnoreWhitespace() {
			wsHint := "[w] IgnoreWS"
			if d.ignoreWhitespace {
				wsHint = "[w] IgnoreWS:on"
			}
			hints = append(hints, footerHint{text: wsHint, priority: 3})
		}
	}

	return m.renderTwoRowFooter(statusLine, hints, footerRightPinnedDefault)
}

func firstLine(s string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	line, _, _ := strings.Cut(normalized, "\n")
	return strings.TrimSpace(line)
}
