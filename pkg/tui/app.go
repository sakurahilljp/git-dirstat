package tui

import (
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// Options holds runtime options for the interactive TUI.
type Options struct {
	ShowPercent bool
	ShowGraph   bool
	NoColor     bool
	SortField   string
	Reverse     bool
	Stdin       io.Reader
	Stdout      io.Writer
	// DiffLoader loads the plain unified diff for a single repository-relative file path on demand.
	// When nil, the detail pane falls back to displaying line-count summaries only.
	DiffLoader func(path string) (model.FilePatch, error)
}

type paneFocus int

const (
	focusTree paneFocus = iota
	focusDetail
)

const (
	detailHeaderLines = 4
	minTwoPaneWidth   = 80
)

type flatNode struct {
	node   *model.TreeNode
	prefix string
	depth  int
}

type diffCacheEntry struct {
	patch model.FilePatch
	err   error
}

type diffLoadedMsg struct {
	seq   int
	path  string
	patch model.FilePatch
	err   error
}

type diffLineKind int

const (
	diffLineContext diffLineKind = iota
	diffLineAdded
	diffLineDeleted
	diffLineHunkHeader
	diffLineFileHeader
	diffLineMeta
)

// AppModel is the Bubbletea model for git-dirstat TUI.
type AppModel struct {
	report         *model.TreeReport
	opts           Options
	width          int
	height         int
	cursor         int
	visibleNodes   []flatNode
	sortIndex      int
	sortFields     []string
	filterInput    textinput.Model
	isFiltering    bool
	filterQuery    string
	showHelp       bool
	scrollOffset   int
	focus          paneFocus
	detailViewport viewport.Model
	diffCache      map[string]diffCacheEntry
	loadSeq        int
	diffLoading    bool
	loadingPath    string
	activeDiffPath string
	lastDiffWidth  int
}

var defaultSortFields = []string{
	model.SortAdded,
	model.SortDeleted,
	model.SortNet,
	model.SortPercent,
	model.SortFiles,
	model.SortPath,
}

// NewAppModel creates an initialized AppModel.
func NewAppModel(report *model.TreeReport, opts Options) *AppModel {
	ti := textinput.New()
	ti.Placeholder = "filter by path..."
	ti.Prompt = "/ "
	if opts.NoColor {
		ti.PromptStyle = lipgloss.NewStyle()
		ti.TextStyle = lipgloss.NewStyle()
		ti.PlaceholderStyle = lipgloss.NewStyle()
		ti.Cursor.Style = lipgloss.NewStyle()
		ti.Cursor.TextStyle = lipgloss.NewStyle()
	}

	initialSortField := opts.SortField
	if initialSortField == "" {
		initialSortField = model.SortAdded
	}

	sortIdx := 0
	for i, f := range defaultSortFields {
		if f == initialSortField {
			sortIdx = i
			break
		}
	}

	m := &AppModel{
		report:         report,
		opts:           opts,
		width:          100,
		height:         30,
		cursor:         0,
		sortIndex:      sortIdx,
		sortFields:     defaultSortFields,
		filterInput:    ti,
		showHelp:       false,
		focus:          focusTree,
		detailViewport: viewport.New(30, 18),
		diffCache:      make(map[string]diffCacheEntry),
	}

	m.rebuildVisibleNodes()
	m.syncDetailLayout()
	return m
}

func (m *AppModel) Init() tea.Cmd {
	return m.onSelectionChanged()
}

func (m *AppModel) rebuildVisibleNodes() {
	m.visibleNodes = nil
	if m.report == nil || m.report.Root == nil {
		return
	}

	var collect func(node *model.TreeNode, prefix string, isLast bool, isRoot bool)
	collect = func(node *model.TreeNode, prefix string, isLast bool, isRoot bool) {
		if !nodeMatchesQuery(node, m.filterQuery) {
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

		m.visibleNodes = append(m.visibleNodes, flatNode{
			node:   node,
			prefix: displayPrefix,
			depth:  node.Depth,
		})

		expanded := node.Expanded
		if m.filterQuery != "" {
			expanded = true // Auto-expand matching descendants in filter mode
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

		var matchingChildren []*model.TreeNode
		for _, child := range node.Children {
			if nodeMatchesQuery(child, m.filterQuery) {
				matchingChildren = append(matchingChildren, child)
			}
		}

		for i, child := range matchingChildren {
			isLastChild := (i == len(matchingChildren)-1)
			collect(child, childPrefix, isLastChild, false)
		}
	}

	collect(m.report.Root, "", true, true)

	if m.cursor >= len(m.visibleNodes) {
		m.cursor = len(m.visibleNodes) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *AppModel) currentNode() *model.TreeNode {
	if len(m.visibleNodes) == 0 || m.cursor < 0 || m.cursor >= len(m.visibleNodes) {
		return nil
	}
	return m.visibleNodes[m.cursor].node
}

func (m *AppModel) paneDimensions() (contentHeight, leftWidth, rightWidth, rightInnerWidth int) {
	contentHeight = m.height - 6
	if contentHeight < 5 {
		contentHeight = 5
	}
	if m.width < minTwoPaneWidth {
		return contentHeight, m.width - 4, 0, 0
	}
	leftRatio := 60
	if m.focus == focusDetail {
		leftRatio = 30
	}
	leftWidth = (m.width * leftRatio) / 100
	rightWidth = m.width - leftWidth - 5
	if rightWidth < 10 {
		rightWidth = 10
	}
	rightInnerWidth = rightWidth - 4
	if rightInnerWidth < 6 {
		rightInnerWidth = 6
	}
	return contentHeight, leftWidth, rightWidth, rightInnerWidth
}

func (m *AppModel) syncDetailLayout() {
	if m.width < minTwoPaneWidth && m.focus == focusDetail {
		m.focus = focusTree
	}

	contentHeight, _, _, rightInnerWidth := m.paneDimensions()
	if rightInnerWidth <= 0 {
		return
	}

	vpHeight := contentHeight - detailHeaderLines
	if vpHeight < 1 {
		vpHeight = 1
	}

	prevWidth := m.detailViewport.Width
	m.detailViewport.Width = rightInnerWidth
	m.detailViewport.Height = vpHeight

	if prevWidth != rightInnerWidth {
		m.refreshDetailViewport(false)
	}
}

func (m *AppModel) onSelectionChanged() tea.Cmd {
	curr := m.currentNode()
	if curr == nil {
		m.loadSeq++
		m.diffLoading = false
		m.loadingPath = ""
		m.activeDiffPath = ""
		m.lastDiffWidth = 0
		m.detailViewport.SetContent("")
		m.detailViewport.SetYOffset(0)
		return nil
	}

	if curr.IsDir || m.opts.DiffLoader == nil {
		m.loadSeq++ // Invalidate any in-flight diff load for a previously selected file.
		m.diffLoading = false
		m.loadingPath = ""
		m.activeDiffPath = curr.Path
		m.lastDiffWidth = 0
		m.detailViewport.SetYOffset(0)
		return nil
	}

	if entry, ok := m.diffCache[curr.Path]; ok {
		pathChanged := m.activeDiffPath != curr.Path
		m.loadSeq++
		m.diffLoading = false
		m.loadingPath = ""
		m.activeDiffPath = curr.Path
		m.setDetailDiffContent(entry, pathChanged)
		return nil
	}

	// Start async load if not already loading this exact path.
	if m.diffLoading && m.loadingPath == curr.Path {
		return nil
	}

	m.loadSeq++
	seq := m.loadSeq
	path := curr.Path
	loader := m.opts.DiffLoader
	m.diffLoading = true
	m.loadingPath = path
	m.activeDiffPath = path
	m.lastDiffWidth = m.detailViewport.Width
	m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
	m.detailViewport.SetYOffset(0)

	return func() tea.Msg {
		patch, err := loader(path)
		return diffLoadedMsg{
			seq:   seq,
			path:  path,
			patch: patch,
			err:   err,
		}
	}
}

func (m *AppModel) refreshDetailViewport(resetScroll bool) {
	curr := m.currentNode()
	if curr == nil || curr.IsDir || m.opts.DiffLoader == nil {
		return
	}
	if m.diffLoading && m.loadingPath == curr.Path {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}
	if entry, ok := m.diffCache[curr.Path]; ok {
		m.setDetailDiffContent(entry, resetScroll)
	}
}

func (m *AppModel) setDetailDiffContent(entry diffCacheEntry, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width

	var lines []string
	if entry.err != nil {
		errText := fmt.Sprintf("Failed to load diff: %v", entry.err)
		for _, wrapped := range wrapLine(expandTabs(errText), width) {
			lines = append(lines, m.styled(diffDeletedStyle, wrapped))
		}
	} else if entry.patch.Diff == "" {
		msg := entry.patch.Message
		if msg == "" {
			msg = "No diff available"
		}
		for _, wrapped := range wrapLine(expandTabs(msg), width) {
			lines = append(lines, m.styled(diffMetaStyle, wrapped))
		}
	} else {
		rawLines := strings.Split(entry.patch.Diff, "\n")
		inHunk := false
		for _, raw := range rawLines {
			clean := sanitizeDiffLine(raw)
			if strings.HasPrefix(clean, "diff --git ") {
				inHunk = false
			}
			kind := classifyDiffLineInHunk(clean, inHunk)
			if kind == diffLineHunkHeader {
				inHunk = true
			}
			style := m.styleForDiffLine(kind)
			for _, wrapped := range wrapLine(expandTabs(clean), width) {
				lines = append(lines, m.styled(style, wrapped))
			}
		}
		if entry.patch.Truncated && entry.patch.Message != "" {
			for _, wrapped := range wrapLine(expandTabs(sanitizeDiffLine(entry.patch.Message)), width) {
				lines = append(lines, m.styled(diffMetaStyle, wrapped))
			}
		}
	}

	m.detailViewport.SetContent(strings.Join(lines, "\n"))
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func (m *AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.syncDetailLayout()
		return m, nil

	case diffLoadedMsg:
		m.diffCache[msg.path] = diffCacheEntry{
			patch: msg.patch,
			err:   msg.err,
		}
		if msg.seq != m.loadSeq {
			return m, nil
		}
		curr := m.currentNode()
		if curr == nil || curr.Path != msg.path {
			return m, nil
		}
		m.diffLoading = false
		m.loadingPath = ""
		m.activeDiffPath = msg.path
		m.setDetailDiffContent(m.diffCache[msg.path], true)
		return m, nil

	case tea.KeyMsg:
		if m.isFiltering {
			switch msg.String() {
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

		// Global keys
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "?":
			m.showHelp = !m.showHelp
			return m, nil

		case "tab", "shift+tab":
			if !m.showHelp && m.width >= minTwoPaneWidth {
				if m.focus == focusTree {
					m.focus = focusDetail
				} else {
					m.focus = focusTree
				}
				m.syncDetailLayout()
			}
			return m, nil
		}

		if m.showHelp {
			if msg.String() == "esc" {
				m.showHelp = false
			}
			return m, nil
		}

		if m.focus == focusDetail {
			return m.updateDetailFocus(msg)
		}

		return m.updateTreeFocus(msg)
	}

	return m, nil
}

func (m *AppModel) updateDetailFocus(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.focus = focusTree
		m.syncDetailLayout()
		return m, nil

	case "up", "k":
		m.detailViewport.ScrollUp(1)
	case "down", "j":
		m.detailViewport.ScrollDown(1)
	case "u", "ctrl+u":
		m.detailViewport.HalfPageUp()
	case "d", "ctrl+d":
		m.detailViewport.HalfPageDown()
	case "pgup":
		m.detailViewport.PageUp()
	case "pgdown":
		m.detailViewport.PageDown()
	case "g", "home":
		m.detailViewport.GotoTop()
	case "G", "end":
		m.detailViewport.GotoBottom()
	case "/":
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

	case "enter", " ", "right", "l":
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
			m.resortTree(m.report.Root)
		}
		m.rebuildVisibleNodes()
		return m, m.onSelectionChanged()

	case "p":
		m.opts.ShowPercent = !m.opts.ShowPercent

	case "g":
		m.opts.ShowGraph = !m.opts.ShowGraph

	case "/":
		m.isFiltering = true
		m.filterInput.Focus()
		return m, textinput.Blink
	}

	return m, nil
}

func (m *AppModel) adjustScroll() {
	contentHeight := m.height - 7 // Header, footer, margins
	if contentHeight <= 0 {
		contentHeight = 10
	}
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	} else if m.cursor >= m.scrollOffset+contentHeight {
		m.scrollOffset = m.cursor - contentHeight + 1
	}
}

func (m *AppModel) setAllExpanded(node *model.TreeNode, expanded bool) {
	if node == nil {
		return
	}
	if node.IsDir {
		node.Expanded = expanded
	}
	for _, child := range node.Children {
		m.setAllExpanded(child, expanded)
	}
}

func (m *AppModel) resortTree(node *model.TreeNode) {
	if node == nil {
		return
	}
	sortTreeChildren(node.Children, m.opts.SortField, m.opts.Reverse)
	for _, child := range node.Children {
		m.resortTree(child)
	}
}

func sortTreeChildren(nodes []*model.TreeNode, sortField string, reverse bool) {
	sort.Slice(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		var cmp bool
		switch sortField {
		case model.SortPath:
			cmp = a.Name < b.Name
		case model.SortFiles:
			if a.Files != b.Files {
				cmp = a.Files > b.Files
			} else {
				cmp = a.Name < b.Name
			}
		case model.SortDeleted:
			if a.Deleted != b.Deleted {
				cmp = a.Deleted > b.Deleted
			} else {
				cmp = a.Name < b.Name
			}
		case model.SortNet:
			if a.Net != b.Net {
				cmp = a.Net > b.Net
			} else {
				cmp = a.Name < b.Name
			}
		case model.SortPercent:
			aChanges := a.Added + a.Deleted
			bChanges := b.Added + b.Deleted
			if aChanges != bChanges {
				cmp = aChanges > bChanges
			} else {
				cmp = a.Name < b.Name
			}
		case model.SortAdded:
			fallthrough
		default:
			if a.Added != b.Added {
				cmp = a.Added > b.Added
			} else {
				cmp = a.Name < b.Name
			}
		}
		if reverse {
			return !cmp
		}
		return cmp
	})
}

func (m *AppModel) styled(s lipgloss.Style, text string) string {
	if m.opts.NoColor {
		return text
	}
	return s.Render(text)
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

	// 1. Header
	header := m.renderHeader()

	// 2. Main Content (2 Panes)
	mainContent := m.renderMainPanes()

	// 3. Footer / Status bar
	footer := m.renderFooter()

	baseView := lipgloss.JoinVertical(lipgloss.Left, header, mainContent, footer)

	// 4. Help Modal Overlay
	if m.showHelp {
		return m.renderHelpOverlay(baseView)
	}

	return baseView
}

func (m *AppModel) renderHeader() string {
	title := m.styled(titleStyle, "git-dirstat TUI")
	target := "."
	var sum model.Summary
	if m.report != nil {
		if m.report.Target != "" {
			target = m.report.Target
		}
		sum = m.report.Summary
	}

	stats := fmt.Sprintf("Target: %s  |  Files: %d  Added: +%d  Deleted: -%d  Net: %+d",
		target, sum.TotalFiles, sum.TotalAdded, sum.TotalDeleted, sum.Net)
	info := m.styled(headerInfoStyle, stats)

	return lipgloss.JoinHorizontal(lipgloss.Center, title, "  ", info) + "\n"
}

func (m *AppModel) renderMainPanes() string {
	contentHeight, leftWidth, rightWidth, rightInnerWidth := m.paneDimensions()

	// Two pane layout: Left = Tree, Right = File Details / Diff
	// If width is tight, tree gets full width
	if m.width < minTwoPaneWidth {
		treeContent := m.renderTreePane(leftWidth, contentHeight)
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
	title := m.styled(paneTitleStyle, "Directory Tree")
	lines = append(lines, title)

	if len(m.visibleNodes) == 0 {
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

		namePart := m.styled(fileStyle, n.Name)
		if n.IsDir {
			namePart = m.styled(dirStyle, n.Name)
		}

		diffPart := fmt.Sprintf("+%d/-%d", n.Added, n.Deleted)
		if n.Added > 0 {
			diffPart = m.styled(addedStyle, fmt.Sprintf("+%d", n.Added)) + "/" + m.styled(deletedStyle, fmt.Sprintf("-%d", n.Deleted))
		}

		pctPart := ""
		if m.opts.ShowPercent {
			pctPart = fmt.Sprintf(" %.1f%%", n.Percent)
		}

		graphPart := ""
		if m.opts.ShowGraph && totalChanges > 0 {
			barLen := int(math.Round(float64(n.Added+n.Deleted) / float64(totalChanges) * 10))
			if barLen == 0 && (n.Added+n.Deleted) > 0 {
				barLen = 1
			}
			graphPart = " " + strings.Repeat("■", barLen)
		}

		rowText := fmt.Sprintf("%s%s%s (%d files, %s%s%s)",
			fn.prefix, icon, namePart, n.Files, diffPart, pctPart, graphPart)

		if i == m.cursor {
			rowText = m.styled(cursorStyle, "> "+rowText)
		} else {
			rowText = "  " + rowText
		}

		lines = append(lines, rowText)
	}

	return strings.Join(lines, "\n")
}

func (m *AppModel) renderDetailPane(width, height int) string {
	var lines []string
	curr := m.currentNode()

	headerTitle := "Details / Files"
	if curr != nil && !curr.IsDir && m.opts.DiffLoader != nil {
		headerTitle = "Details / Diff"
	}
	lines = append(lines, m.styled(detailHeaderStyle, headerTitle))

	if curr == nil {
		lines = append(lines, "  (Select an entry to view details)")
		return strings.Join(lines, "\n")
	}

	lines = append(lines, truncateToWidth(fmt.Sprintf("Path: %s", curr.Path), width))
	if curr.IsDir {
		lines = append(lines, fmt.Sprintf("Files: %d  |  Net: %+d", curr.Files, curr.Net))
	} else {
		diffSummary := fmt.Sprintf("%s / %s",
			m.styled(addedStyle, fmt.Sprintf("+%d", curr.Added)),
			m.styled(deletedStyle, fmt.Sprintf("-%d", curr.Deleted)),
		)
		lines = append(lines, fmt.Sprintf("Diff: %s  |  Net: %+d", diffSummary, curr.Net))
	}
	lines = append(lines, strings.Repeat("─", width))

	if curr.IsDir {
		if len(curr.FileDiffs) == 0 {
			lines = append(lines, "  (No direct files in this directory)")
		} else {
			for _, f := range curr.FileDiffs {
				diffInfo := fmt.Sprintf("+%d / -%d", f.Added, f.Deleted)
				lines = append(lines, fmt.Sprintf("• %s (%s)", f.Path, diffInfo))
				if len(lines) >= height-1 {
					lines = append(lines, "  ... (more files truncated)")
					break
				}
			}
		}
		return strings.Join(lines, "\n")
	}

	// File selected
	if m.opts.DiffLoader == nil {
		lines = append(lines, fmt.Sprintf("  File diff: +%d / -%d", curr.Added, curr.Deleted))
		return strings.Join(lines, "\n")
	}

	// Keep viewport synchronized in case View is called directly in tests without WindowSizeMsg.
	if m.detailViewport.Width != width || m.lastDiffWidth != width {
		m.detailViewport.Width = width
		vpHeight := height - detailHeaderLines
		if vpHeight < 1 {
			vpHeight = 1
		}
		m.detailViewport.Height = vpHeight
		m.refreshDetailViewport(false)
	}

	lines = append(lines, m.detailViewport.View())
	return strings.Join(lines, "\n")
}

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func (m *AppModel) renderFooter() string {
	if m.isFiltering {
		view := m.filterInput.View()
		if m.opts.NoColor {
			return ansiEscapePattern.ReplaceAllString(view, "")
		}
		return view
	}

	var bar string
	if m.focus == focusDetail {
		bar = " Focus: Diff  |  [↑/↓/j/k] Scroll  [d/u/PgUp/PgDn] Page  [g/G] Top/Bottom  [Tab/Esc] Tree  [/] Filter  [?] Help  [q] Quit"
	} else {
		sortText := fmt.Sprintf("Sort: %s", m.opts.SortField)
		keys := "[↑/↓/j/k] Move  [Space/Enter] Toggle  [Tab] Focus  [o/O] All  [s] Sort  [p] %  [g] Graph  [/] Filter  [?] Help  [q] Quit"
		bar = fmt.Sprintf(" %s  |  %s", sortText, keys)
	}

	if m.opts.NoColor {
		return bar
	}
	return statusBarStyle.Width(m.width).Render(bar)
}

func (m *AppModel) renderHelpOverlay(background string) string {
	helpText := `git-dirstat Interactive TUI Help

Navigation (Tree Pane):
  ↑, k          Move cursor up
  ↓, j          Move cursor down
  Space, Enter  Expand / collapse directory
  →, l          Expand directory
  ←, h          Collapse directory or step to parent
  o             Expand all directories
  O             Collapse all directories (except root)

Focus & Diff Scrolling (Diff Pane):
  Tab           Switch focus between Tree (60:40) and Diff (30:70)
  ↑, k / ↓, j   Scroll diff up / down
  u, d          Half page up / down
  PgUp, PgDn    Full page up / down
  g, G          Jump to top / bottom of diff
  Esc           Return focus to Tree pane

Display & Options:
  s             Cycle sort field (added, deleted, net, percent, files, path)
  p             Toggle percentage column
  g             Toggle bar graph column (in Tree pane)
  /             Filter tree by path
  Esc           Clear filter / close modal
  ?             Toggle this help modal
  q, Ctrl+C     Quit application
`

	if m.opts.NoColor {
		modal := lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			Padding(1, 2).
			Render(helpText)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
			lipgloss.WithWhitespaceChars(" "),
		)
	}

	modal := helpModalStyle.Render(helpText)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
		lipgloss.WithWhitespaceChars(" "),
		lipgloss.WithWhitespaceForeground(lipgloss.Color("240")),
	)
}

// Run launches the interactive bubbletea TUI.
func Run(report *model.TreeReport, opts Options) error {
	model := NewAppModel(report, opts)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func nodeMatchesQuery(node *model.TreeNode, query string) bool {
	if node == nil {
		return false
	}
	if query == "" {
		return true
	}
	q := strings.ToLower(query)
	if strings.Contains(strings.ToLower(node.Path), q) || strings.Contains(strings.ToLower(node.Name), q) {
		return true
	}
	for _, child := range node.Children {
		if nodeMatchesQuery(child, query) {
			return true
		}
	}
	return false
}

func classifyDiffLine(line string) diffLineKind {
	return classifyDiffLineInHunk(line, false)
}

func classifyDiffLineInHunk(line string, inHunk bool) diffLineKind {
	if !inHunk {
		switch {
		case strings.HasPrefix(line, "diff --git "),
			strings.HasPrefix(line, "index "),
			strings.HasPrefix(line, "new file mode "),
			strings.HasPrefix(line, "deleted file mode "),
			strings.HasPrefix(line, "similarity index "),
			strings.HasPrefix(line, "rename from "),
			strings.HasPrefix(line, "rename to "),
			strings.HasPrefix(line, "--- "),
			strings.HasPrefix(line, "+++ "):
			return diffLineFileHeader
		}
	}
	switch {
	case strings.HasPrefix(line, "@@ ") || line == "@@":
		return diffLineHunkHeader
	case strings.HasPrefix(line, "+"):
		return diffLineAdded
	case strings.HasPrefix(line, "-"):
		return diffLineDeleted
	case strings.HasPrefix(line, `\ `):
		return diffLineMeta
	default:
		return diffLineContext
	}
}

var oscEscapePattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

func sanitizeDiffLine(s string) string {
	s = strings.TrimSuffix(s, "\r")
	if strings.ContainsRune(s, '\x1b') {
		s = oscEscapePattern.ReplaceAllString(s, "")
		s = ansiEscapePattern.ReplaceAllString(s, "")
	}
	return s
}

func truncateToWidth(s string, maxWidth int) string {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth <= 1 {
		return "…"
	}
	target := maxWidth - 1
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > target {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteRune('…')
	return b.String()
}

func (m *AppModel) styleForDiffLine(kind diffLineKind) lipgloss.Style {
	switch kind {
	case diffLineFileHeader:
		return diffFileHeaderStyle
	case diffLineHunkHeader:
		return diffHunkHeaderStyle
	case diffLineAdded:
		return diffAddedStyle
	case diffLineDeleted:
		return diffDeletedStyle
	case diffLineMeta:
		return diffMetaStyle
	default:
		return diffContextStyle
	}
}

func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	return strings.ReplaceAll(s, "\t", "    ")
}

// wrapLine wraps plain text (without ANSI escapes) to at most maxWidth display columns.
func wrapLine(s string, maxWidth int) []string {
	if maxWidth <= 0 || s == "" {
		return []string{s}
	}
	if lipgloss.Width(s) <= maxWidth {
		return []string{s}
	}

	var result []string
	var cur strings.Builder
	curWidth := 0

	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			cur.WriteRune(r)
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			result = append(result, cur.String())
			cur.Reset()
			curWidth = 0
		}
		cur.WriteRune(r)
		curWidth += rw
	}

	if cur.Len() > 0 || len(result) == 0 {
		result = append(result, cur.String())
	}
	return result
}
