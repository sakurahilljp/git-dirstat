package tui

import (
	"context"
	"io"

	"github.com/charmbracelet/bubbles/textinput"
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
	// IgnoreWhitespace initializes the right-pane Diff view in ignore-whitespace mode
	// when DiffLoader is configured (does not affect tree re-aggregation on toggle).
	IgnoreWhitespace bool
	Stdin            io.Reader
	Stdout           io.Writer
	// DiffLoader loads a unified diff for a single repository-relative file path on demand,
	// with optional whitespace-ignore support. When nil, the detail pane falls back to
	// displaying line-count summaries only and ignore-whitespace toggling (w) is disabled.
	DiffLoader func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error)
	// ShowBlameDate includes commit date (YYYY-MM-DD) in the blame gutter when blame is enabled.
	ShowBlameDate bool
	// BlameLoader loads line-level blame metadata and full-file source lines for a single repository-relative file path on demand.
	// When nil, blame toggling and commit detail lookup are disabled.
	BlameLoader func(ctx context.Context, path string) (model.FileBlame, error)
	// CommitLoader loads full commit metadata and message for a commit SHA-1 hash on demand.
	// When nil, commit detail lookup is unavailable.
	CommitLoader func(ctx context.Context, hash string) (model.CommitInfo, error)
	// LogLoader loads commit history for a repository path (root, directory, or file) on demand.
	// When nil, log view toggling (l/L) is disabled.
	LogLoader func(ctx context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error)
	// CommitListLoader optionally loads paginated repository-wide commit history for Commit List mode (C key).
	// skip specifies the number of leading commits to skip; maxEntries == 0 loads all remaining commits.
	// When nil, Commit List mode falls back to single-shot LogLoader(".", true, true).
	CommitListLoader func(ctx context.Context, skip, maxEntries int) (model.PathLog, error)
	// LogRangeLabel optionally describes the commit-diff log range (e.g. "abc1234..def5678")
	// shown in the right-pane header when Log view is active.
	LogRangeLabel string
	// RangeLabel optionally describes the comparison range (e.g. "Working Tree (main)" or
	// "v0.9.0..v0.10.0") shown in the top TUI header.
	RangeLabel string
	// RiskLoader optionally loads churn/author risk metrics for the diff tree asynchronously.
	// When nil, risk badges, churn metrics, and risk/commits sorting are disabled.
	RiskLoader func(ctx context.Context) (model.RiskReport, error)
	// SignalLoader optionally scans added diff lines across the tree for attention keywords
	// (FIXME, HACK, XXX, BUG, TEMP, panic(, TODO) asynchronously on first toggle (! key).
	// When nil, tree-wide signal badges and Only filtering are disabled (inline Diff highlights remain active).
	SignalLoader func(ctx context.Context) (model.SignalReport, error)
	// CommitFilesLoader optionally loads repository-wide changed files and metadata for a single commit.
	// When nil, commit drill-down (Enter in Log/Blame/Diff) is disabled.
	CommitFilesLoader func(ctx context.Context, hash string) (model.CommitFilesReport, error)
	// CommitPatchLoader optionally loads the single-commit unified diff for a repository-relative file path,
	// with optional whitespace-ignore support. When nil, patch diff viewing and ignore-whitespace toggling (w)
	// in commit drill-down are disabled.
	CommitPatchLoader func(ctx context.Context, hash, path string, ignoreWhitespace bool) (model.FilePatch, error)
}

type paneFocus int

const (
	focusTree paneFocus = iota
	focusDetail
)

type logMode int

const (
	logModeNone logMode = iota
	logModeOneline
	logModeDetail
)

const (
	detailHeaderLines     = 4
	minTwoPaneWidth       = 80
	wideTwoPaneWidth      = 160
	wideLeftRatio         = 32
	wideMaxLeftWidth      = 68
	paneWidthStep         = 4
	minLeftPaneWidth      = 20
	minRightPaneWidth     = 10
	maxCommitDetailHeight = 14
	minCodeViewportHeight = 3
)

type flatNode struct {
	node   *model.TreeNode
	prefix string
	depth  int
}

type rowHighlight int

const (
	rowHighlightNone rowHighlight = iota
	rowHighlightCurrent
	rowHighlightSameCommit
)

// AppModel is the Bubbletea model for git-dirstat TUI.
type AppModel struct {
	report                   *model.TreeReport
	opts                     Options
	baseCtx                  context.Context
	width                    int
	height                   int
	paneWidthOffset          int
	cursor                   int
	visibleNodes             []flatNode
	sortIndex                int
	sortFields               []string
	filterInput              textinput.Model
	isFiltering              bool
	filterQuery              string
	showHelp                 bool
	helpPage                 int
	helpScrollOffset         int
	scrollOffset             int
	focus                    paneFocus
	detailViewport           detailViewport
	diffCache                map[string]diffCacheEntry
	diffCacheIgnoreWS        map[string]diffCacheEntry
	loadSeq                  int
	diffLoading              bool
	loadingPath              string
	loadingIgnoreWS          bool
	diffCancel               context.CancelFunc
	ignoreWhitespace         bool
	activeDiffPath           string
	activeIsDir              bool
	lastDiffWidth            int
	showBlame                bool
	highlightSameCommit      bool
	blameCache               map[string]blameCacheEntry
	blameLoadSeq             int
	blameLoading             bool
	blameLoadingPath         string
	blameCancel              context.CancelFunc
	logMode                  logMode
	logCache                 map[logCacheKey]logCacheEntry
	logLoadSeq               int
	logLoading               bool
	logLoadingKey            logCacheKey
	logCancel                context.CancelFunc
	detailCursor             int
	detailLines              []detailLogicalLine
	detailLineRowStart       []int
	detailLineRowEnd         []int
	showCommitDetail         bool
	commitCache              map[string]commitCacheEntry
	commitLoadSeq            int
	commitLoading            bool
	commitLoadingHash        string
	commitCancel             context.CancelFunc
	detailSearchInput        textinput.Model
	isDetailSearching        bool
	detailSearchQuery        string
	detailSearchMatches      []int
	detailSearchPrevQuery    string
	detailSearchPrevCursor   int
	detailSearchAnchorCursor int
	detailSearchPendingJump  bool
	pendingLineSync          pendingLineSync
	riskReport               *model.RiskReport
	riskLoading              bool
	riskLoaded               bool
	riskErr                  error
	riskCancel               context.CancelFunc
	riskMode                 riskDisplayMode
	signalReport             *model.SignalReport
	signalLoading            bool
	signalLoaded             bool
	signalErr                error
	signalCancel             context.CancelFunc
	signalMode               signalDisplayMode
	signalHiddenFiles        int
	activeDiffSignals        model.SignalCounts
	showSummary              bool
	summaryPage              int
	summaryAuthorCursor      int
	summaryAuthorScroll      int
	authorFilterKey          string
	authorFilterName         string
	threshold                thresholdMode
	thresholdHiddenFiles     int
	drill                    *commitDrillState
	commitDrillCache         map[string]commitDrillCacheEntry
	commitPatchCache         map[commitPatchKey]diffCacheEntry
	drillLoadSeq             int
	leftMode                 leftPaneMode
	commitListLoading        bool
	commitListLoadingMore    bool
	commitListLoadingAll     bool
	commitListLoaded         bool
	commitListLoadSeq        int
	commitListCancel         context.CancelFunc
	commitListLog            model.PathLog
	commitListErr            error
	commitListMoreErr        error
	commitListCursor         int
	commitListScroll         int
	commitListMergeOnly      bool
	commitListFilterInput    textinput.Model
	commitListIsFiltering    bool
	commitListFilterQuery    string
	commitListFiltered       []model.LogEntry
	commitListDetailScroll   int
	commitListPreviewLoading bool
	commitListPreviewHash    string
	commitListPreviewSeq     int
	commitListPreviewCancel  context.CancelFunc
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
		report:              report,
		opts:                opts,
		baseCtx:             context.Background(),
		width:               100,
		height:              30,
		cursor:              0,
		sortIndex:           sortIdx,
		sortFields:          defaultSortFields,
		showHelp:            false,
		focus:               focusTree,
		detailViewport:      newDetailViewport(30, 18),
		diffCache:           make(map[string]diffCacheEntry),
		diffCacheIgnoreWS:   make(map[string]diffCacheEntry),
		ignoreWhitespace:    opts.IgnoreWhitespace && opts.DiffLoader != nil,
		showBlame:           opts.ShowBlameDate && opts.BlameLoader != nil && opts.DiffLoader != nil,
		highlightSameCommit: true,
		blameCache:          make(map[string]blameCacheEntry),
		logCache:            make(map[logCacheKey]logCacheEntry),
		commitCache:         make(map[string]commitCacheEntry),
		commitDrillCache:    make(map[string]commitDrillCacheEntry),
		commitPatchCache:    make(map[commitPatchKey]diffCacheEntry),
		riskMode:            riskModeOff,
	}
	m.filterInput = m.newTextInput("filter by path...")
	m.detailSearchInput = m.newTextInput("search...")
	m.commitListFilterInput = m.newTextInput("filter commits...")

	m.rebuildVisibleNodes()
	m.syncDetailLayout()
	return m
}

func (m *AppModel) Init() tea.Cmd {
	return m.onSelectionChanged()
}

func (m *AppModel) loaderBaseContext() context.Context {
	if m.baseCtx != nil {
		return m.baseCtx
	}
	return context.Background()
}

func (m *AppModel) detailHeaderLineCount(curr *model.TreeNode) int {
	contentHeight, _, _, _ := m.paneDimensions()
	return m.detailHeaderLineCountForHeight(curr, contentHeight)
}

func (m *AppModel) detailHeaderLineCountForHeight(curr *model.TreeNode, contentHeight int) int {
	if curr != nil && m.showRiskHeaderLineForHeight(contentHeight) {
		return detailHeaderLines + 1
	}
	return detailHeaderLines
}

func (m *AppModel) currentNode() *model.TreeNode {
	if len(m.visibleNodes) == 0 || m.cursor < 0 || m.cursor >= len(m.visibleNodes) {
		return nil
	}
	return m.visibleNodes[m.cursor].node
}

func (m *AppModel) paneDimensions() (contentHeight, leftWidth, rightWidth, rightInnerWidth int) {
	return m.paneDimensionsForFocus(m.focus)
}

func (m *AppModel) activePaneFocus() paneFocus {
	if m.drill != nil {
		return m.drill.focus
	}
	return m.focus
}

func (m *AppModel) baseLeftPaneWidthForFocus(focus paneFocus) int {
	if m.width >= wideTwoPaneWidth {
		leftWidth := (m.width * wideLeftRatio) / 100
		if leftWidth > wideMaxLeftWidth {
			leftWidth = wideMaxLeftWidth
		}
		return leftWidth
	}
	leftRatio := 60
	if focus == focusDetail {
		leftRatio = 30
	}
	return (m.width * leftRatio) / 100
}

func (m *AppModel) paneLeftWidthBounds() (minLeft, maxLeft int) {
	maxLeft = m.width - minRightPaneWidth - 5
	minLeft = minLeftPaneWidth
	if maxLeft < minLeft {
		minLeft = maxLeft
	}
	return minLeft, maxLeft
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (m *AppModel) adjustPaneWidth(delta int) bool {
	if m.width < minTwoPaneWidth {
		return false
	}
	baseLeft := m.baseLeftPaneWidthForFocus(m.activePaneFocus())
	minLeft, maxLeft := m.paneLeftWidthBounds()
	currentLeft := clampInt(baseLeft+m.paneWidthOffset, minLeft, maxLeft)
	newLeft := clampInt(currentLeft+delta, minLeft, maxLeft)
	if newLeft == currentLeft {
		return false
	}
	m.paneWidthOffset = newLeft - baseLeft
	if m.drill != nil {
		m.syncDrillLayout()
	} else {
		m.syncDetailLayout()
	}
	return true
}

func (m *AppModel) resetPaneWidth() bool {
	if m.width < minTwoPaneWidth || m.paneWidthOffset == 0 {
		return false
	}
	m.paneWidthOffset = 0
	if m.drill != nil {
		m.syncDrillLayout()
	} else {
		m.syncDetailLayout()
	}
	return true
}

func (m *AppModel) hasBlameLoader() bool {
	return m.opts.BlameLoader != nil
}

func (m *AppModel) hasCommitLoader() bool {
	return m.opts.CommitLoader != nil
}

func (m *AppModel) hasLogLoader() bool {
	return m.opts.LogLoader != nil
}

func (m *AppModel) hasCommitListLoader() bool {
	return m.opts.CommitListLoader != nil || m.hasLogLoader()
}

func (m *AppModel) hasRiskLoader() bool {
	return m.opts.RiskLoader != nil
}

func cancelLoadFunc(cancel *context.CancelFunc) {
	if *cancel != nil {
		(*cancel)()
		*cancel = nil
	}
}

func (m *AppModel) cancelDiffLoad() {
	cancelLoadFunc(&m.diffCancel)
}

func (m *AppModel) invalidateDiffLoad() {
	m.cancelDiffLoad()
	m.loadSeq++
	m.diffLoading = false
	m.loadingPath = ""
	m.loadingIgnoreWS = false
}

func (m *AppModel) cancelBlameLoad() {
	cancelLoadFunc(&m.blameCancel)
}

func (m *AppModel) cancelLogLoad() {
	cancelLoadFunc(&m.logCancel)
}

func (m *AppModel) cancelCommitLoad() {
	cancelLoadFunc(&m.commitCancel)
}

func (m *AppModel) invalidateBlameLoad() {
	m.cancelBlameLoad()
	m.blameLoadSeq++
	m.blameLoading = false
	m.blameLoadingPath = ""
}

func (m *AppModel) invalidateLogLoad() {
	m.cancelLogLoad()
	m.logLoadSeq++
	m.logLoading = false
	m.logLoadingKey = logCacheKey{}
}

func (m *AppModel) invalidateCommitLoad() {
	m.cancelCommitLoad()
	m.commitLoadSeq++
	m.commitLoading = false
	m.commitLoadingHash = ""
}

func (m *AppModel) cancelRiskLoad() {
	cancelLoadFunc(&m.riskCancel)
}

func (m *AppModel) invalidateRiskLoad() {
	m.cancelRiskLoad()
	m.riskLoading = false
}

func (m *AppModel) cancelViewLoads() {
	m.invalidateDiffLoad()
	m.invalidateBlameLoad()
	m.invalidateLogLoad()
	m.invalidateCommitLoad()
	m.cancelDrillLoads()
}

func (m *AppModel) cancelAllLoads() {
	m.cancelViewLoads()
	m.invalidateRiskLoad()
	m.invalidateSignalLoad()
	m.cancelCommitListLoads()
}

func (m *AppModel) commitDetailPanelHeight(contentHeight int) int {
	if !m.showCommitDetail {
		return 0
	}
	curr := m.currentNode()
	if curr == nil {
		return 0
	}
	switch m.logMode {
	case logModeOneline:
		if !m.hasLogLoader() {
			return 0
		}
	case logModeDetail:
		return 0
	default:
		if curr.IsDir || m.opts.DiffLoader == nil {
			return 0
		}
	}
	avail := contentHeight - m.detailHeaderLineCountForHeight(curr, contentHeight) - minCodeViewportHeight
	if avail <= 0 {
		return 0
	}
	if avail > maxCommitDetailHeight {
		return maxCommitDetailHeight
	}
	return avail
}

func (m *AppModel) syncFilterInputWidth() {
	// Reserve prompt width + trailing cursor cell (1 col) + 1 col margin.
	inputWidth := m.width - lipgloss.Width(m.filterInput.Prompt) - 2
	if inputWidth < 1 {
		inputWidth = 1
	}
	m.filterInput.Width = inputWidth
}

func (m *AppModel) syncDetailSearchInputWidth() {
	const maxBadgeReserve = 12 // len("  [No match]")
	inputWidth := m.width - lipgloss.Width(m.detailSearchInput.Prompt) - maxBadgeReserve - 2
	if inputWidth < 1 {
		inputWidth = 1
	}
	m.detailSearchInput.Width = inputWidth
}

func (m *AppModel) syncDetailLayout() {
	if m.width < minTwoPaneWidth && m.focus == focusDetail {
		m.focus = focusTree
		if m.isDetailSearching {
			m.isDetailSearching = false
			m.detailSearchInput.Blur()
			m.detailSearchQuery = m.detailSearchPrevQuery
			m.detailSearchInput.SetValue(m.detailSearchPrevQuery)
			m.detailCursor = m.detailSearchPrevCursor
			m.detailSearchPrevQuery = ""
			m.detailSearchPrevCursor = 0
			m.detailSearchAnchorCursor = 0
			m.detailSearchPendingJump = false
			m.clampDetailCursor()
			m.lastDiffWidth = 0
		}
	}
	m.syncFilterInputWidth()
	m.syncDetailSearchInputWidth()
	m.syncCommitListFilterInputWidth()
	if m.leftMode == leftPaneCommits {
		m.adjustCommitListScroll()
	}

	contentHeight, _, _, rightInnerWidth := m.paneDimensions()
	if rightInnerWidth <= 0 {
		return
	}

	panelHeight := m.commitDetailPanelHeight(contentHeight)
	vpHeight := contentHeight - m.detailHeaderLineCountForHeight(m.currentNode(), contentHeight) - panelHeight
	if vpHeight < 1 {
		vpHeight = 1
	}

	prevWidth := m.detailViewport.Width
	m.detailViewport.Width = rightInnerWidth
	m.detailViewport.Height = vpHeight

	if prevWidth != rightInnerWidth || m.lastDiffWidth == 0 {
		m.refreshDetailViewport(false)
	}
	m.detailViewport.SetYOffset(m.detailViewport.YOffset)
	m.ensureDetailCursorVisible()
	m.adjustScroll()
}

func (m *AppModel) resetCommitDetailState() {
	m.showCommitDetail = false
	m.invalidateCommitLoad()
}

// Run launches the interactive bubbletea TUI.
func Run(ctx context.Context, report *model.TreeReport, opts Options) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	model := NewAppModel(report, opts)
	model.baseCtx = ctx
	defer model.cancelAllLoads()
	programOpts := []tea.ProgramOption{
		tea.WithAltScreen(),
		tea.WithContext(ctx),
	}
	if opts.Stdin != nil {
		programOpts = append(programOpts, tea.WithInput(opts.Stdin))
	}
	if opts.Stdout != nil {
		programOpts = append(programOpts, tea.WithOutput(opts.Stdout))
	}
	p := tea.NewProgram(model, programOpts...)
	_, err := p.Run()
	return err
}
