package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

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
	Stdin       io.Reader
	Stdout      io.Writer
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
	// LogRangeLabel optionally describes the commit-diff log range (e.g. "abc1234..def5678")
	// shown in the right-pane header when Log view is active.
	LogRangeLabel string
	// RangeLabel optionally describes the comparison range (e.g. "Working Tree (main)" or
	// "v0.9.0..v0.10.0") shown in the top TUI header.
	RangeLabel string
	// RiskLoader optionally loads churn/author risk metrics for the diff tree asynchronously.
	// When nil, risk badges, churn metrics, and risk/commits sorting are disabled.
	RiskLoader func(ctx context.Context) (model.RiskReport, error)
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
	detailHeaderLines        = 4
	minTwoPaneWidth          = 80
	wideTwoPaneWidth         = 160
	wideLeftRatio            = 32
	wideMaxLeftWidth         = 68
	blameHashWidth           = 7
	blameDateWidth           = 10
	blameAuthorWidth         = 8
	blameSep                 = " │ "
	blameSepWidth            = 3
	blameLocalLabel          = "(local)"
	minDiffBodyWidthForBlame = 16
	maxCommitDetailHeight    = 14
	minCodeViewportHeight    = 3
	helpPageKeys             = 0
	helpPageRisk             = 1
	helpPageCount            = 2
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
	seq              int
	path             string
	ignoreWhitespace bool
	patch            model.FilePatch
	err              error
}

type blameCacheEntry struct {
	blame model.FileBlame
	err   error
}

type blameLoadedMsg struct {
	seq   int
	path  string
	blame model.FileBlame
	err   error
}

type commitCacheEntry struct {
	info model.CommitInfo
	err  error
}

type commitLoadedMsg struct {
	seq  int
	hash string
	info model.CommitInfo
	err  error
}

type logCacheKey struct {
	path         string
	isDir        bool
	includeStats bool
}

type logCacheEntry struct {
	log model.PathLog
	err error
}

type logLoadedMsg struct {
	seq int
	key logCacheKey
	log model.PathLog
	err error
}

type riskDisplayMode int

const (
	riskModeOff riskDisplayMode = iota
	riskModeBadge
	riskModeFull
)

type thresholdMode int

const (
	thresholdOff thresholdMode = iota
	thresholdPct1
	thresholdPct5
	thresholdLines10
	thresholdLines50
)

func (t thresholdMode) Label() string {
	switch t {
	case thresholdPct1:
		return ">=1%"
	case thresholdPct5:
		return ">=5%"
	case thresholdLines10:
		return ">=10L"
	case thresholdLines50:
		return ">=50L"
	default:
		return ""
	}
}

func (t thresholdMode) Next() thresholdMode {
	switch t {
	case thresholdOff:
		return thresholdPct1
	case thresholdPct1:
		return thresholdPct5
	case thresholdPct5:
		return thresholdLines10
	case thresholdLines10:
		return thresholdLines50
	default:
		return thresholdOff
	}
}

func (t thresholdMode) Matches(node *model.TreeNode, totalChanges int) bool {
	if node == nil {
		return false
	}
	changes := node.Added + node.Deleted
	switch t {
	case thresholdOff:
		return true
	case thresholdPct1:
		return totalChanges > 0 && changes*100 >= totalChanges
	case thresholdPct5:
		return totalChanges > 0 && changes*100 >= 5*totalChanges
	case thresholdLines10:
		return changes >= 10
	case thresholdLines50:
		return changes >= 50
	default:
		return true
	}
}

func reportTotalChanges(r *model.TreeReport) int {
	if r == nil {
		return 0
	}
	total := r.Summary.TotalAdded + r.Summary.TotalDeleted
	if total == 0 && r.Root != nil {
		total = r.Root.Added + r.Root.Deleted
	}
	return total
}

type riskLoadedMsg struct {
	report model.RiskReport
	err    error
}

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

type textSpan struct {
	start int // inclusive rune index
	end   int // exclusive rune index
}

type styledSegment struct {
	text       string
	style      lipgloss.Style
	searchable bool
}

type rowHighlight int

const (
	rowHighlightNone rowHighlight = iota
	rowHighlightCurrent
	rowHighlightSameCommit
)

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
	report                   *model.TreeReport
	opts                     Options
	baseCtx                  context.Context
	width                    int
	height                   int
	cursor                   int
	visibleNodes             []flatNode
	sortIndex                int
	sortFields               []string
	filterInput              textinput.Model
	isFiltering              bool
	filterQuery              string
	showHelp                 bool
	helpPage                 int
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

	dti := textinput.New()
	dti.Placeholder = "search..."
	dti.Prompt = "/ "
	if opts.NoColor {
		dti.PromptStyle = lipgloss.NewStyle()
		dti.TextStyle = lipgloss.NewStyle()
		dti.PlaceholderStyle = lipgloss.NewStyle()
		dti.Cursor.Style = lipgloss.NewStyle()
		dti.Cursor.TextStyle = lipgloss.NewStyle()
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
		report:              report,
		opts:                opts,
		baseCtx:             context.Background(),
		width:               100,
		height:              30,
		cursor:              0,
		sortIndex:           sortIdx,
		sortFields:          defaultSortFields,
		filterInput:         ti,
		detailSearchInput:   dti,
		showHelp:            false,
		focus:               focusTree,
		detailViewport:      newDetailViewport(30, 18),
		diffCache:           make(map[string]diffCacheEntry),
		diffCacheIgnoreWS:   make(map[string]diffCacheEntry),
		showBlame:           opts.ShowBlameDate && opts.BlameLoader != nil && opts.DiffLoader != nil,
		highlightSameCommit: true,
		blameCache:          make(map[string]blameCacheEntry),
		logCache:            make(map[logCacheKey]logCacheEntry),
		commitCache:         make(map[string]commitCacheEntry),
		commitDrillCache:    make(map[string]commitDrillCacheEntry),
		commitPatchCache:    make(map[commitPatchKey]diffCacheEntry),
		riskMode:            riskModeOff,
	}

	m.rebuildVisibleNodes()
	m.syncDetailLayout()
	return m
}

func (m *AppModel) Init() tea.Cmd {
	return m.onSelectionChanged()
}

func (m *AppModel) isRiskActive() bool {
	return m.hasRiskLoader() && m.riskMode != riskModeOff
}

func (m *AppModel) cycleRiskMode() tea.Cmd {
	if !m.hasRiskLoader() {
		return nil
	}
	switch m.riskMode {
	case riskModeOff:
		m.riskMode = riskModeBadge
	case riskModeBadge:
		m.riskMode = riskModeFull
	default:
		m.riskMode = riskModeOff
	}
	m.syncSortFieldsForRiskMode()
	m.syncDetailLayout()
	m.refreshDetailViewport(false)
	if m.riskMode != riskModeOff && !m.riskLoaded && !m.riskLoading {
		m.riskLoading = true
		return m.startRiskLoad()
	}
	return nil
}

func (m *AppModel) syncSortFieldsForRiskMode() {
	if m.isRiskActive() {
		fields := make([]string, len(defaultSortFields)+2)
		copy(fields, defaultSortFields)
		fields[len(defaultSortFields)] = model.SortRisk
		fields[len(defaultSortFields)+1] = model.SortCommits
		m.sortFields = fields
	} else {
		m.sortFields = defaultSortFields
		if m.opts.SortField == model.SortRisk || m.opts.SortField == model.SortCommits {
			m.opts.SortField = model.SortAdded
			m.resortTreePreservingCursor()
		}
	}
	m.sortIndex = 0
	for i, f := range m.sortFields {
		if f == m.opts.SortField {
			m.sortIndex = i
			break
		}
	}
}

func (m *AppModel) resortTreePreservingCursor() {
	if m.report == nil {
		return
	}
	prevPath := ""
	if curr := m.currentNode(); curr != nil {
		prevPath = curr.Path
	}
	m.resortTree(m.report.Root)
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
}

func (m *AppModel) loaderBaseContext() context.Context {
	if m.baseCtx != nil {
		return m.baseCtx
	}
	return context.Background()
}

func (m *AppModel) startRiskLoad() tea.Cmd {
	if !m.hasRiskLoader() {
		return nil
	}
	m.cancelRiskLoad()
	loader := m.opts.RiskLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.riskCancel = cancel
	return func() tea.Msg {
		defer cancel()
		rep, err := loader(ctx)
		return riskLoadedMsg{report: rep, err: err}
	}
}

func (m *AppModel) hasRiskHeaderLine() bool {
	return m.isRiskActive()
}

func (m *AppModel) showRiskHeaderLineForHeight(contentHeight int) bool {
	return m.hasRiskHeaderLine() && contentHeight > detailHeaderLines+1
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

func (m *AppModel) nodeRisk(n *model.TreeNode) (model.NodeRisk, bool) {
	if m.riskReport == nil || n == nil {
		return model.NodeRisk{}, false
	}
	if n.IsDir {
		r, ok := m.riskReport.Dirs[model.NormalizeRiskDirPath(n.Path)]
		return r, ok
	}
	return m.fileRiskByPath(n.Path)
}

func (m *AppModel) fileRiskByPath(p string) (model.NodeRisk, bool) {
	if m.riskReport == nil {
		return model.NodeRisk{}, false
	}
	clean := model.NormalizeRiskFilePath(p)
	if clean == "" {
		return model.NodeRisk{}, false
	}
	r, ok := m.riskReport.Files[clean]
	return r, ok
}

func evaluateTreeFilters(root *model.TreeNode, query string, authorActive bool, touched map[string]struct{}, threshold thresholdMode, totalChanges int) (map[*model.TreeNode]bool, int) {
	if root == nil {
		return nil, 0
	}
	lowerQuery := strings.ToLower(query)
	matches := make(map[*model.TreeNode]bool)
	var seen map[string]struct{}
	if threshold != thresholdOff {
		seen = make(map[string]struct{})
	}
	hidden := 0

	var walk func(n *model.TreeNode) bool
	walk = func(n *model.TreeNode) bool {
		if n == nil {
			return false
		}
		if !n.IsDir {
			queryOK := lowerQuery == "" ||
				strings.Contains(strings.ToLower(n.Path), lowerQuery) ||
				strings.Contains(strings.ToLower(n.Name), lowerQuery)
			authorOK := true
			if authorActive {
				if len(touched) == 0 {
					authorOK = false
				} else {
					_, authorOK = touched[model.NormalizeRiskFilePath(n.Path)]
				}
			}
			baseOK := queryOK && authorOK
			threshOK := threshold == thresholdOff || threshold.Matches(n, totalChanges)
			if threshold != thresholdOff {
				key := model.NormalizeRiskFilePath(n.Path)
				if key == "" {
					key = n.Path
				}
				if _, dup := seen[key]; !dup {
					seen[key] = struct{}{}
					if baseOK && !threshOK {
						hidden++
					}
				}
			}
			matched := baseOK && threshOK
			matches[n] = matched
			return matched
		}

		// Visit every child without short-circuiting so matches and hidden count are complete.
		anyChild := false
		for _, ch := range n.Children {
			if walk(ch) {
				anyChild = true
			}
		}
		var matched bool
		if threshold != thresholdOff || authorActive {
			matched = anyChild
		} else {
			matched = anyChild ||
				lowerQuery == "" ||
				strings.Contains(strings.ToLower(n.Path), lowerQuery) ||
				strings.Contains(strings.ToLower(n.Name), lowerQuery)
		}
		matches[n] = matched
		return matched
	}

	walk(root)
	return matches, hidden
}

func evaluateQueryFilter(root *model.TreeNode, query string) map[*model.TreeNode]bool {
	if root == nil {
		return nil
	}
	lowerQuery := strings.ToLower(query)
	matches := make(map[*model.TreeNode]bool)

	var walk func(n *model.TreeNode) bool
	walk = func(n *model.TreeNode) bool {
		if n == nil {
			return false
		}
		selfMatch := lowerQuery == "" ||
			strings.Contains(strings.ToLower(n.Path), lowerQuery) ||
			strings.Contains(strings.ToLower(n.Name), lowerQuery)
		anyChild := false
		for _, ch := range n.Children {
			if walk(ch) {
				anyChild = true
			}
		}
		matched := selfMatch || anyChild
		matches[n] = matched
		return matched
	}

	walk(root)
	return matches
}

func (m *AppModel) rebuildVisibleNodes() {
	m.visibleNodes = nil
	if m.report == nil || m.report.Root == nil {
		m.thresholdHiddenFiles = 0
		return
	}

	authorActive := m.authorFilterKey != ""
	filterActive := m.filterQuery != "" || authorActive || m.threshold != thresholdOff

	var matches map[*model.TreeNode]bool
	if !filterActive {
		m.thresholdHiddenFiles = 0
	} else {
		var touched map[string]struct{}
		if authorActive {
			touched = m.activeAuthorTouchedFiles()
		}
		totalChanges := reportTotalChanges(m.report)
		matches, m.thresholdHiddenFiles = evaluateTreeFilters(m.report.Root, m.filterQuery, authorActive, touched, m.threshold, totalChanges)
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

		m.visibleNodes = append(m.visibleNodes, flatNode{
			node:   node,
			prefix: displayPrefix,
			depth:  node.Depth,
		})

		expanded := node.Expanded
		if m.filterQuery != "" || authorActive {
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

		if !filterActive {
			for i, child := range node.Children {
				if child == nil {
					continue
				}
				isLastChild := (i == len(node.Children)-1)
				collect(child, childPrefix, isLastChild, false)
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

func (m *AppModel) setThresholdMode(mode thresholdMode) tea.Cmd {
	prevPath := ""
	if curr := m.currentNode(); curr != nil {
		prevPath = curr.Path
	}
	m.threshold = mode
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
	return m.onSelectionChanged()
}

func (m *AppModel) cycleThresholdMode() tea.Cmd {
	return m.setThresholdMode(m.threshold.Next())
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

func (m *AppModel) hasBlameLoader() bool {
	return m.opts.BlameLoader != nil
}

func (m *AppModel) hasCommitLoader() bool {
	return m.opts.CommitLoader != nil
}

func (m *AppModel) hasLogLoader() bool {
	return m.opts.LogLoader != nil
}

func (m *AppModel) hasRiskLoader() bool {
	return m.opts.RiskLoader != nil
}

func (m *AppModel) cancelDiffLoad() {
	if m.diffCancel != nil {
		m.diffCancel()
		m.diffCancel = nil
	}
}

func (m *AppModel) invalidateDiffLoad() {
	m.cancelDiffLoad()
	m.loadSeq++
	m.diffLoading = false
	m.loadingPath = ""
	m.loadingIgnoreWS = false
}

func (m *AppModel) cancelBlameLoad() {
	if m.blameCancel != nil {
		m.blameCancel()
		m.blameCancel = nil
	}
}

func (m *AppModel) cancelLogLoad() {
	if m.logCancel != nil {
		m.logCancel()
		m.logCancel = nil
	}
}

func (m *AppModel) cancelCommitLoad() {
	if m.commitCancel != nil {
		m.commitCancel()
		m.commitCancel = nil
	}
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
	if m.riskCancel != nil {
		m.riskCancel()
		m.riskCancel = nil
	}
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
	m.ensureDetailCursorVisible()
	m.adjustScroll()
}

func (m *AppModel) resetCommitDetailState() {
	m.showCommitDetail = false
	m.invalidateCommitLoad()
}

func (m *AppModel) canToggleIgnoreWhitespace() bool {
	return m.opts.DiffLoader != nil
}

func (m *AppModel) effectiveIgnoreWhitespace() bool {
	return m.ignoreWhitespace && m.canToggleIgnoreWhitespace()
}

func (m *AppModel) diffCacheFor(ignoreWS bool) map[string]diffCacheEntry {
	if ignoreWS {
		return m.diffCacheIgnoreWS
	}
	return m.diffCache
}

func (m *AppModel) ensureDiffLoaded(curr *model.TreeNode) tea.Cmd {
	if curr == nil || curr.IsDir || m.opts.DiffLoader == nil {
		return nil
	}
	ignoreWS := m.effectiveIgnoreWhitespace()
	if _, ok := m.diffCacheFor(ignoreWS)[curr.Path]; ok {
		m.invalidateDiffLoad()
		return nil
	}
	if m.diffLoading && m.loadingPath == curr.Path && m.loadingIgnoreWS == ignoreWS {
		return nil
	}

	m.cancelDiffLoad()
	m.loadSeq++
	seq := m.loadSeq
	path := curr.Path
	loader := m.opts.DiffLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.diffCancel = cancel
	m.diffLoading = true
	m.loadingPath = path
	m.loadingIgnoreWS = ignoreWS
	m.activeDiffPath = path
	m.activeIsDir = false

	return func() tea.Msg {
		defer cancel()
		patch, err := loader(ctx, path, ignoreWS)
		return diffLoadedMsg{
			seq:              seq,
			path:             path,
			ignoreWhitespace: ignoreWS,
			patch:            patch,
			err:              err,
		}
	}
}

func (m *AppModel) onSelectionChanged() tea.Cmd {
	curr := m.currentNode()
	if curr == nil {
		m.invalidateDiffLoad()
		m.activeDiffPath = ""
		m.activeIsDir = false
		m.lastDiffWidth = 0
		m.invalidateBlameLoad()
		m.invalidateLogLoad()
		m.detailCursor = 0
		m.detailLines = nil
		m.detailLineRowStart = nil
		m.detailLineRowEnd = nil
		m.clearDetailSearch()
		m.pendingLineSync = pendingLineSync{}
		m.resetCommitDetailState()
		m.detailViewport.SetContent("")
		m.detailViewport.SetYOffset(0)
		m.syncDetailLayout()
		return nil
	}

	pathChanged := m.activeDiffPath != curr.Path || m.activeIsDir != curr.IsDir

	if curr.IsDir || m.opts.DiffLoader == nil {
		m.invalidateDiffLoad() // Cancel and invalidate any in-flight diff load for a previously selected file.
		m.activeDiffPath = curr.Path
		m.activeIsDir = curr.IsDir
		m.lastDiffWidth = 0
		m.invalidateBlameLoad() // Invalidate any in-flight blame load for a previously selected file.
		if pathChanged || m.logMode == logModeNone {
			m.detailCursor = 0
			m.detailLines = nil
			m.detailLineRowStart = nil
			m.detailLineRowEnd = nil
			m.clearDetailSearch()
			m.pendingLineSync = pendingLineSync{}
			m.resetCommitDetailState()
			m.detailViewport.SetYOffset(0)
		}
		if m.logMode == logModeNone || !m.hasLogLoader() {
			m.detailViewport.SetContent("")
		}
		m.syncDetailLayout()
		if m.logMode != logModeNone && m.hasLogLoader() {
			logCmd := m.ensureLogLoaded(curr, m.logMode == logModeDetail)
			m.refreshDetailViewport(pathChanged)
			m.ensureDetailCursorVisible()
			commitCmd := m.ensureSelectedCommitLoaded()
			return batchCmds(logCmd, commitCmd)
		}
		return nil
	}

	if pathChanged {
		m.detailCursor = 0
		m.clearDetailSearch()
		m.pendingLineSync = pendingLineSync{}
		m.resetCommitDetailState()
		m.syncDetailLayout()
	}

	if m.logMode != logModeNone && m.hasLogLoader() {
		m.invalidateDiffLoad()
		m.invalidateBlameLoad()
		m.activeDiffPath = curr.Path
		m.activeIsDir = curr.IsDir
		logCmd := m.ensureLogLoaded(curr, m.logMode == logModeDetail)
		m.refreshDetailViewport(pathChanged)
		m.ensureDetailCursorVisible()
		commitCmd := m.ensureSelectedCommitLoaded()
		return batchCmds(logCmd, commitCmd)
	}

	var diffCmd tea.Cmd
	ignoreWS := m.effectiveIgnoreWhitespace()
	cache := m.diffCacheFor(ignoreWS)
	if entry, ok := cache[curr.Path]; ok {
		m.invalidateDiffLoad()
		m.activeDiffPath = curr.Path
		m.activeIsDir = curr.IsDir
		m.renderActiveDetail(curr.Path, entry, pathChanged)
	} else {
		diffCmd = m.ensureDiffLoaded(curr)
		if diffCmd != nil {
			m.lastDiffWidth = m.detailViewport.Width
			m.detailLines = nil
			m.detailLineRowStart = nil
			m.detailLineRowEnd = nil
			m.detailSearchMatches = nil
			m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
			m.detailViewport.SetYOffset(0)
		}
	}

	blameCmd := m.ensureBlameLoaded(curr)
	return batchCmds(diffCmd, blameCmd)
}

func batchCmds(cmds ...tea.Cmd) tea.Cmd {
	var nonNil []tea.Cmd
	for _, c := range cmds {
		if c != nil {
			nonNil = append(nonNil, c)
		}
	}
	switch len(nonNil) {
	case 0:
		return nil
	case 1:
		return nonNil[0]
	default:
		return tea.Batch(nonNil...)
	}
}

func (m *AppModel) lookupCachedLog(path string, isDir bool, includeStats bool) (logCacheEntry, bool) {
	key := logCacheKey{path: path, isDir: isDir, includeStats: includeStats}
	if entry, ok := m.logCache[key]; ok {
		return entry, true
	}
	if !includeStats {
		detailKey := logCacheKey{path: path, isDir: isDir, includeStats: true}
		if entry, ok := m.logCache[detailKey]; ok {
			return entry, true
		}
	}
	return logCacheEntry{}, false
}

func (m *AppModel) ensureLogLoaded(curr *model.TreeNode, includeStats bool) tea.Cmd {
	if m.logMode == logModeNone || !m.hasLogLoader() || curr == nil {
		return nil
	}
	if _, ok := m.lookupCachedLog(curr.Path, curr.IsDir, includeStats); ok {
		m.invalidateLogLoad()
		return nil
	}
	key := logCacheKey{path: curr.Path, isDir: curr.IsDir, includeStats: includeStats}
	if m.logLoading && m.logLoadingKey == key {
		return nil
	}

	m.cancelLogLoad()
	m.logLoadSeq++
	seq := m.logLoadSeq
	loader := m.opts.LogLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.logCancel = cancel
	m.logLoading = true
	m.logLoadingKey = key

	return func() tea.Msg {
		defer cancel()
		logRes, err := loader(ctx, key.path, key.isDir, key.includeStats)
		return logLoadedMsg{
			seq: seq,
			key: key,
			log: logRes,
			err: err,
		}
	}
}

func (m *AppModel) setLogMode(next logMode) tea.Cmd {
	if !m.hasLogLoader() {
		return nil
	}
	curr := m.currentNode()
	prev := m.logMode
	modeChanged := prev != next
	m.logMode = next

	if next != logModeNone {
		m.showBlame = false
		m.invalidateDiffLoad()
		m.invalidateBlameLoad()
	}
	if modeChanged {
		m.detailCursor = 0
		m.pendingLineSync = pendingLineSync{}
		if next == logModeDetail || next == logModeNone || prev == logModeNone {
			m.resetCommitDetailState()
		}
	}
	if next == logModeNone {
		m.invalidateLogLoad()
		if !m.canSearchDetail() {
			m.clearDetailSearch()
		}
		m.syncDetailLayout()
		diffCmd := m.ensureDiffLoaded(curr)
		m.refreshDetailViewport(true)
		jumpCmd := m.applyDetailSearchAfterModeChange(modeChanged, m.diffLoading || (m.showBlame && m.blameLoading))
		m.ensureDetailCursorVisible()
		return batchCmds(diffCmd, jumpCmd)
	}

	m.syncDetailLayout()
	logCmd := m.ensureLogLoaded(curr, next == logModeDetail)
	m.refreshDetailViewport(modeChanged)
	jumpCmd := m.applyDetailSearchAfterModeChange(modeChanged, m.logLoading)
	m.ensureDetailCursorVisible()
	var commitCmd tea.Cmd
	if next == logModeOneline && m.showCommitDetail {
		commitCmd = m.ensureSelectedCommitLoaded()
	}
	return batchCmds(logCmd, jumpCmd, commitCmd)
}

func (m *AppModel) toggleLogOneline() tea.Cmd {
	if m.logMode == logModeOneline {
		return m.setLogMode(logModeNone)
	}
	return m.setLogMode(logModeOneline)
}

func (m *AppModel) toggleLogDetail() tea.Cmd {
	if m.logMode == logModeDetail {
		return m.setLogMode(logModeNone)
	}
	return m.setLogMode(logModeDetail)
}

func (m *AppModel) ensureBlameLoaded(curr *model.TreeNode) tea.Cmd {
	if (!m.showBlame && !m.showCommitDetail) || !m.hasBlameLoader() || curr == nil || curr.IsDir {
		return nil
	}
	if _, ok := m.blameCache[curr.Path]; ok {
		m.invalidateBlameLoad()
		return nil
	}
	if m.blameLoading && m.blameLoadingPath == curr.Path {
		return nil
	}

	m.cancelBlameLoad()
	m.blameLoadSeq++
	seq := m.blameLoadSeq
	path := curr.Path
	loader := m.opts.BlameLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.blameCancel = cancel
	m.blameLoading = true
	m.blameLoadingPath = path

	return func() tea.Msg {
		defer cancel()
		blame, err := loader(ctx, path)
		return blameLoadedMsg{
			seq:   seq,
			path:  path,
			blame: blame,
			err:   err,
		}
	}
}

func (m *AppModel) ensureSelectedCommitLoaded() tea.Cmd {
	if !m.showCommitDetail || !m.hasCommitLoader() {
		return nil
	}
	if m.detailCursor < 0 || m.detailCursor >= len(m.detailLines) {
		m.invalidateCommitLoad()
		return nil
	}
	line := m.detailLines[m.detailCursor]
	if line.commitKind != commitKindCommit || line.commitHash == "" {
		m.invalidateCommitLoad()
		return nil
	}
	if _, ok := m.commitCache[line.commitHash]; ok {
		m.invalidateCommitLoad()
		return nil
	}
	if m.commitLoading && m.commitLoadingHash == line.commitHash {
		return nil
	}

	m.cancelCommitLoad()
	m.commitLoadSeq++
	seq := m.commitLoadSeq
	hash := line.commitHash
	loader := m.opts.CommitLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.commitCancel = cancel
	m.commitLoading = true
	m.commitLoadingHash = hash

	return func() tea.Msg {
		defer cancel()
		info, err := loader(ctx, hash)
		return commitLoadedMsg{
			seq:  seq,
			hash: hash,
			info: info,
			err:  err,
		}
	}
}

func (m *AppModel) setBlameMode(showBlame, showDate bool) tea.Cmd {
	if !m.hasBlameLoader() || m.opts.DiffLoader == nil {
		return nil
	}
	curr := m.currentNode()
	fromLog := m.logMode != logModeNone
	if fromLog {
		if curr == nil || curr.IsDir {
			return nil
		}
		m.logMode = logModeNone
		m.invalidateLogLoad()
		m.resetCommitDetailState()
		m.detailCursor = 0
		m.syncDetailLayout()
	}
	wasBlame := m.showBlame
	modeKindChanged := wasBlame != showBlame

	var syncReq pendingLineSync
	if !fromLog && modeKindChanged && m.detailSearchQuery == "" && curr != nil && !curr.IsDir && m.detailCursor >= 0 && m.detailCursor < len(m.detailLines) {
		curLine := m.detailLines[m.detailCursor]
		if showBlame {
			if curLine.oldLineNo > 0 || curLine.newLineNo > 0 {
				syncReq = pendingLineSync{
					active:    true,
					toBlame:   true,
					oldLineNo: curLine.oldLineNo,
					newLineNo: curLine.newLineNo,
				}
			}
		} else if curLine.sourceLineNo > 0 {
			fromDeleted := false
			if bEntry, ok := m.blameCache[curr.Path]; ok && bEntry.err == nil {
				fromDeleted = bEntry.blame.IsDeleted
			}
			syncReq = pendingLineSync{
				active:        true,
				toBlame:       false,
				sourceLineNo:  curLine.sourceLineNo,
				fromDeleted:   fromDeleted,
				fromTopCursor: m.detailCursor == 0,
			}
		}
	}
	if fromLog || modeKindChanged {
		m.pendingLineSync = pendingLineSync{}
	}

	m.showBlame = showBlame
	m.opts.ShowBlameDate = showDate
	if modeKindChanged {
		m.detailCursor = 0
	}
	if !showBlame {
		if !m.showCommitDetail {
			m.invalidateBlameLoad()
		}
		diffCmd := m.ensureDiffLoaded(curr)
		m.refreshDetailViewport(true)
		var postCmd tea.Cmd
		if m.detailSearchQuery != "" {
			postCmd = m.applyDetailSearchAfterModeChange(modeKindChanged, m.diffLoading)
		} else if syncReq.active {
			m.pendingLineSync = syncReq
			if !m.diffLoading {
				postCmd = m.applyPendingLineSync()
			}
		}
		m.ensureDetailCursorVisible()
		var commitCmd tea.Cmd
		if m.showCommitDetail {
			commitCmd = m.ensureSelectedCommitLoaded()
		}
		return batchCmds(diffCmd, postCmd, commitCmd)
	}
	blameCmd := m.ensureBlameLoaded(curr)
	m.refreshDetailViewport(modeKindChanged)
	var postCmd tea.Cmd
	if m.detailSearchQuery != "" {
		postCmd = m.applyDetailSearchAfterModeChange(modeKindChanged, m.blameLoading)
	} else if syncReq.active {
		m.pendingLineSync = syncReq
		if !m.blameLoading {
			postCmd = m.applyPendingLineSync()
		}
	}
	m.ensureDetailCursorVisible()
	commitCmd := m.ensureSelectedCommitLoaded()
	return batchCmds(blameCmd, postCmd, commitCmd)
}

func (m *AppModel) toggleBlame() tea.Cmd {
	if m.showBlame && !m.opts.ShowBlameDate {
		// Blame -> Diff
		return m.setBlameMode(false, false)
	}
	// Diff or Blame+Date -> Blame
	return m.setBlameMode(true, false)
}

func (m *AppModel) toggleBlameDate() tea.Cmd {
	if m.showBlame && m.opts.ShowBlameDate {
		// Blame+Date -> Diff
		return m.setBlameMode(false, false)
	}
	// Diff or Blame -> Blame+Date
	return m.setBlameMode(true, true)
}

func (m *AppModel) toggleCommitDetail() tea.Cmd {
	curr := m.currentNode()
	if curr == nil {
		return nil
	}
	if m.logMode == logModeDetail {
		return nil
	}
	if m.logMode == logModeOneline {
		if !m.hasLogLoader() || !m.hasCommitLoader() {
			return nil
		}
		m.showCommitDetail = !m.showCommitDetail
		m.syncDetailLayout()
		if !m.showCommitDetail {
			m.invalidateCommitLoad()
			return nil
		}
		m.ensureDetailCursorVisible()
		return m.ensureSelectedCommitLoaded()
	}
	if curr.IsDir || m.opts.DiffLoader == nil || !m.hasBlameLoader() {
		return nil
	}
	m.showCommitDetail = !m.showCommitDetail
	m.syncDetailLayout()
	if !m.showCommitDetail {
		m.invalidateCommitLoad()
		return nil
	}
	blameCmd := m.ensureBlameLoaded(curr)
	m.refreshDetailViewport(false)
	m.ensureDetailCursorVisible()
	commitCmd := m.ensureSelectedCommitLoaded()
	return batchCmds(blameCmd, commitCmd)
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

func (m *AppModel) toggleIgnoreWhitespace() tea.Cmd {
	if !m.canToggleIgnoreWhitespace() || !m.isDiffViewActive() {
		return nil
	}
	curr := m.currentNode()
	m.ignoreWhitespace = !m.ignoreWhitespace
	m.detailCursor = 0
	m.pendingLineSync = pendingLineSync{}
	m.detailViewport.SetYOffset(0)

	ignoreWS := m.effectiveIgnoreWhitespace()
	if entry, ok := m.diffCacheFor(ignoreWS)[curr.Path]; ok {
		m.invalidateDiffLoad()
		m.renderActiveDetail(curr.Path, entry, true)
		jumpCmd := m.applyDetailSearchAfterModeChange(true, false)
		m.ensureDetailCursorVisible()
		return batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
	}

	m.cancelDiffLoad()
	m.loadSeq++
	seq := m.loadSeq
	path := curr.Path
	loader := m.opts.DiffLoader
	ctx, cancel := context.WithCancel(m.loaderBaseContext())
	m.diffCancel = cancel
	m.diffLoading = true
	m.loadingPath = path
	m.loadingIgnoreWS = ignoreWS
	m.activeDiffPath = path
	m.activeIsDir = false
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil
	m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading diff..."))
	m.detailSearchPendingJump = m.detailSearchQuery != ""
	return func() tea.Msg {
		defer cancel()
		patch, err := loader(ctx, path, ignoreWS)
		return diffLoadedMsg{
			seq:              seq,
			path:             path,
			ignoreWhitespace: ignoreWS,
			patch:            patch,
			err:              err,
		}
	}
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

func (m *AppModel) renderLogOnelineContent(curr *model.TreeNode, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, false)
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading log..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load log: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	commits := entry.log.Entries
	if len(commits) == 0 {
		msg := entry.log.Message
		if msg == "" {
			msg = "No commits found for this path"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  "+sanitizeBlameField(msg)))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	m.detailLines = make([]detailLogicalLine, len(commits))
	m.detailLineRowStart = make([]int, len(commits))
	m.detailLineRowEnd = make([]int, len(commits))
	searchQuery := m.detailSearchQuery
	sq := compileSearchQuery(searchQuery)
	for i, c := range commits {
		if c.Hash != "" {
			m.detailLines[i] = detailLogicalLine{commitKind: commitKindCommit, commitHash: c.Hash}
		}
		m.detailLineRowStart[i] = i
		m.detailLineRowEnd[i] = i + 1
		if !sq.empty() && sq.matches(logOnelineSearchText(c)) {
			m.detailSearchMatches = append(m.detailSearchMatches, i)
		}
	}
	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	totalRows := len(commits)
	truncRow := ""
	if entry.log.Truncated {
		note := fmt.Sprintf("... (showing latest %d commits)", len(commits))
		truncRow = m.cursorPrefixForLine(rowHighlightNone, false) + m.styled(diffMetaStyle, truncateToWidth(note, bodyWidth))
		totalRows++
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		commitEnd := min(bottom, len(commits))
		for i := top; i < commitEnd; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			prefix := m.cursorPrefixForLine(hl, true)
			rendered := m.renderLogOnelineRowWithQuery(commits[i], bodyWidth, hl, searchQuery)
			rows = append(rows, m.padHighlightedRow(prefix+rendered, width, hl))
		}
		if truncRow != "" && bottom > len(commits) {
			rows = append(rows, truncRow)
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func logOnelineSearchText(c model.LogEntry) string {
	shortHash := c.ShortHash
	if shortHash == "" {
		shortHash = shortDisplayHash(c.Hash)
	}
	hashStr := padRightToWidth(sanitizeBlameField(shortHash), blameHashWidth)
	dateStr := strings.Repeat(" ", blameDateWidth)
	if !c.Date.IsZero() {
		dateStr = c.Date.Format("2006-01-02")
	}
	authorStr := padRightToWidth(sanitizeBlameField(c.AuthorName), blameAuthorWidth)
	subjectStr := sanitizeBlameField(c.Subject)
	if subjectStr == "" {
		subjectStr = "(no subject)"
	}
	return fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
}

func (m *AppModel) formatLogOnelineRow(c model.LogEntry, width int, hl rowHighlight) (string, bool) {
	return m.formatLogOnelineRowWithQuery(c, width, hl, m.detailSearchQuery)
}

func (m *AppModel) renderLogOnelineRowWithQuery(c model.LogEntry, width int, hl rowHighlight, query string) string {
	shortHash := c.ShortHash
	if shortHash == "" {
		shortHash = shortDisplayHash(c.Hash)
	}
	hashStr := padRightToWidth(sanitizeBlameField(shortHash), blameHashWidth)
	dateStr := strings.Repeat(" ", blameDateWidth)
	if !c.Date.IsZero() {
		dateStr = c.Date.Format("2006-01-02")
	}
	authorStr := padRightToWidth(sanitizeBlameField(c.AuthorName), blameAuthorWidth)
	subjectStr := sanitizeBlameField(c.Subject)
	if subjectStr == "" {
		subjectStr = "(no subject)"
	}

	hashStyle := m.styleForHighlight(diffBlameHashStyle, hl)
	spStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	dateStyle := m.styleForHighlight(diffBlameDateStyle, hl)
	authorStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	metaPlainWidth := blameHashWidth + 1 + blameDateWidth + 1 + blameAuthorWidth + 1
	if width <= metaPlainWidth {
		plain := fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
		visible := truncateToWidth(plain, width)
		baseStyle := m.styleForHighlight(diffContextStyle, hl)
		if visible != plain && strings.HasSuffix(visible, "…") {
			prefixText := strings.TrimSuffix(visible, "…")
			segs := []styledSegment{
				{text: prefixText, style: baseStyle, searchable: true},
				{text: "…", style: baseStyle, searchable: false},
			}
			rendered, _ := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
			return rendered
		}
		spans := findCaseInsensitiveRuneSpans(visible, query)
		return renderTextWithSpans(visible, baseStyle, matchStyle, spans, m.opts.NoColor)
	}

	availSubject := width - metaPlainWidth
	subjTrunc := truncateToWidth(subjectStr, availSubject)
	subjStyle := m.styleForHighlight(diffContextStyle, hl)
	segs := make([]styledSegment, 0, 8)
	segs = append(segs,
		styledSegment{text: hashStr, style: hashStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: dateStr, style: dateStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: authorStr, style: authorStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
	)
	if subjTrunc != subjectStr && strings.HasSuffix(subjTrunc, "…") {
		segs = append(segs,
			styledSegment{text: strings.TrimSuffix(subjTrunc, "…"), style: subjStyle, searchable: true},
			styledSegment{text: "…", style: subjStyle, searchable: false},
		)
	} else {
		segs = append(segs, styledSegment{text: subjTrunc, style: subjStyle, searchable: true})
	}
	rendered, _ := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
	return rendered
}

func (m *AppModel) formatLogOnelineRowWithQuery(c model.LogEntry, width int, hl rowHighlight, query string) (string, bool) {
	shortHash := c.ShortHash
	if shortHash == "" {
		shortHash = shortDisplayHash(c.Hash)
	}
	hashStr := padRightToWidth(sanitizeBlameField(shortHash), blameHashWidth)
	dateStr := strings.Repeat(" ", blameDateWidth)
	if !c.Date.IsZero() {
		dateStr = c.Date.Format("2006-01-02")
	}
	authorStr := padRightToWidth(sanitizeBlameField(c.AuthorName), blameAuthorWidth)
	subjectStr := sanitizeBlameField(c.Subject)
	if subjectStr == "" {
		subjectStr = "(no subject)"
	}

	hashStyle := m.styleForHighlight(diffBlameHashStyle, hl)
	spStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	dateStyle := m.styleForHighlight(diffBlameDateStyle, hl)
	authorStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	metaPlainWidth := blameHashWidth + 1 + blameDateWidth + 1 + blameAuthorWidth + 1
	if width <= metaPlainWidth {
		plain := fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
		visible := truncateToWidth(plain, width)
		baseStyle := m.styleForHighlight(diffContextStyle, hl)
		if visible != plain && strings.HasSuffix(visible, "…") {
			prefixText := strings.TrimSuffix(visible, "…")
			segs := []styledSegment{
				{text: prefixText, style: baseStyle, searchable: true},
				{text: "…", style: baseStyle, searchable: false},
			}
			rendered, visMatched := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
			matched := visMatched || len(findCaseInsensitiveRuneSpans(plain, query)) > 0
			return rendered, matched
		}
		spans := findCaseInsensitiveRuneSpans(visible, query)
		matched := len(spans) > 0 || len(findCaseInsensitiveRuneSpans(plain, query)) > 0
		return renderTextWithSpans(visible, baseStyle, matchStyle, spans, m.opts.NoColor), matched
	}

	availSubject := width - metaPlainWidth
	subjTrunc := truncateToWidth(subjectStr, availSubject)
	subjStyle := m.styleForHighlight(diffContextStyle, hl)
	segs := make([]styledSegment, 0, 8)
	segs = append(segs,
		styledSegment{text: hashStr, style: hashStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: dateStr, style: dateStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
		styledSegment{text: authorStr, style: authorStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: true},
	)
	if subjTrunc != subjectStr && strings.HasSuffix(subjTrunc, "…") {
		segs = append(segs,
			styledSegment{text: strings.TrimSuffix(subjTrunc, "…"), style: subjStyle, searchable: true},
			styledSegment{text: "…", style: subjStyle, searchable: false},
		)
	} else {
		segs = append(segs, styledSegment{text: subjTrunc, style: subjStyle, searchable: true})
	}
	rendered, segMatched := renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
	matched := segMatched
	if !matched && subjTrunc != subjectStr {
		fullPlain := fmt.Sprintf("%s %s %s %s", hashStr, dateStr, authorStr, subjectStr)
		matched = len(findCaseInsensitiveRuneSpans(fullPlain, query)) > 0
	}
	return rendered, matched
}

func (m *AppModel) renderLogDetailContent(curr *model.TreeNode, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, true)
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading detailed log..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if entry.err != nil {
		var rows []string
		errText := sanitizeBlameField(fmt.Sprintf("Failed to load log: %v", entry.err))
		for _, wrapped := range wrapLine(errText, width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	commits := entry.log.Entries
	if len(commits) == 0 {
		msg := entry.log.Message
		if msg == "" {
			msg = "No commits found for this path"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  "+sanitizeBlameField(msg)))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	type detailEntry struct {
		text         string
		style        lipgloss.Style
		isSeparator  bool
		isStats      bool
		filesChanged int
		fileWord     string
		added        int
		deleted      int
	}
	var logicalLines []detailEntry
	sepLine := strings.Repeat("─", bodyWidth)

	for ci, c := range commits {
		if ci > 0 {
			logicalLines = append(logicalLines, detailEntry{text: sepLine, style: commitDetailSepStyle, isSeparator: true})
		}

		headerText := sanitizeBlameField(c.Hash)
		if !c.Date.IsZero() {
			headerText += "  " + c.Date.Format("2006-01-02 15:04")
		}
		logicalLines = append(logicalLines, detailEntry{text: headerText, style: commitDetailHeaderStyle})

		authorText := "Author: " + sanitizeBlameField(c.AuthorName)
		if strings.TrimSpace(c.AuthorEmail) != "" {
			authorText += " <" + sanitizeBlameField(c.AuthorEmail) + ">"
		}
		logicalLines = append(logicalLines, detailEntry{text: authorText, style: commitDetailMetaStyle})

		if c.StatsLoaded {
			fileWord := "files"
			if c.FilesChanged == 1 {
				fileWord = "file"
			}
			plainStats := fmt.Sprintf("Stats: %d %s changed, +%d / -%d", c.FilesChanged, fileWord, c.Added, c.Deleted)
			if lipgloss.Width(plainStats) <= bodyWidth {
				logicalLines = append(logicalLines, detailEntry{
					text:         plainStats,
					style:        commitDetailMetaStyle,
					isStats:      true,
					filesChanged: c.FilesChanged,
					fileWord:     fileWord,
					added:        c.Added,
					deleted:      c.Deleted,
				})
			} else {
				logicalLines = append(logicalLines, detailEntry{text: plainStats, style: commitDetailMetaStyle})
			}
		}

		logicalLines = append(logicalLines, detailEntry{text: "", style: commitDetailBodyStyle})

		normalizedMsg := strings.ReplaceAll(strings.ReplaceAll(c.Message, "\r\n", "\n"), "\r", "\n")
		trimmed := strings.TrimRight(normalizedMsg, "\n")
		if strings.TrimSpace(trimmed) == "" {
			logicalLines = append(logicalLines, detailEntry{text: "(empty commit message)", style: commitDetailMetaStyle})
		} else {
			for _, rl := range strings.Split(trimmed, "\n") {
				clean := expandTabs(sanitizeDiffLine(rl))
				logicalLines = append(logicalLines, detailEntry{text: clean, style: commitDetailBodyStyle})
			}
		}
	}

	m.detailLines = make([]detailLogicalLine, len(logicalLines))
	rowStarts := make([]int, len(logicalLines))
	rowEnds := make([]int, len(logicalLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds
	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery

	// Attach commitHash to each non-separator logical line, compute row spans,
	// and collect search matches without rendering lipgloss styles.
	commitIdx := 0
	totalRows := 0
	for i, lr := range logicalLines {
		rowStarts[i] = totalRows
		switch {
		case lr.isSeparator:
			commitIdx++
			totalRows++
		case lr.isStats:
			if commitIdx < len(commits) && commits[commitIdx].Hash != "" {
				m.detailLines[i] = detailLogicalLine{
					commitKind: commitKindCommit,
					commitHash: commits[commitIdx].Hash,
				}
			}
			if !sq.empty() && sq.matches(lr.text) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
			totalRows++
		default:
			if commitIdx < len(commits) && commits[commitIdx].Hash != "" {
				m.detailLines[i] = detailLogicalLine{
					commitKind: commitKindCommit,
					commitHash: commits[commitIdx].Hash,
				}
			}
			if !sq.empty() && sq.matches(lr.text) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
			totalRows += wrappedRowCount(lr.text, bodyWidth)
		}
		rowEnds[i] = totalRows
	}
	m.clampDetailCursor()

	logicalEnd := totalRows
	truncRow := ""
	if entry.log.Truncated {
		note := fmt.Sprintf("... (showing latest %d commits)", len(commits))
		truncRow = m.cursorPrefixForLine(rowHighlightNone, false) + m.styled(diffMetaStyle, truncateToWidth(note, bodyWidth))
		totalRows++
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, min(bottom, logicalEnd))
		for i := first; i < last; i++ {
			lr := logicalLines[i]
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			matchStyle := m.searchMatchStyleForHighlight(hl)
			switch {
			case lr.isSeparator:
				prefix := m.cursorPrefixForLine(hl, true)
				rendered := m.styled(m.styleForHighlight(lr.style, hl), lr.text)
				rows = append(rows, m.padHighlightedRow(prefix+rendered, width, hl))
			case lr.isStats:
				metaStyle := m.styleForHighlight(commitDetailMetaStyle, hl)
				addStyle := m.styleForHighlight(diffAddedStyle, hl)
				delStyle := m.styleForHighlight(diffDeletedStyle, hl)
				segs := []styledSegment{
					{text: fmt.Sprintf("Stats: %d %s changed, ", lr.filesChanged, lr.fileWord), style: metaStyle, searchable: true},
					{text: fmt.Sprintf("+%d", lr.added), style: addStyle, searchable: true},
					{text: " / ", style: metaStyle, searchable: true},
					{text: fmt.Sprintf("-%d", lr.deleted), style: delStyle, searchable: true},
				}
				rendered, _ := renderSegmentsWithSearch(segs, matchStyle, searchQuery, m.opts.NoColor)
				prefix := m.cursorPrefixForLine(hl, true)
				rows = append(rows, m.padHighlightedRow(prefix+rendered, width, hl))
			default:
				spans := findCaseInsensitiveRuneSpans(lr.text, searchQuery)
				wrappedLines, wrappedSpans := wrapLineWithSpans(lr.text, bodyWidth, spans)
				baseStyle := m.styleForHighlight(lr.style, hl)
				lineStart := rowStarts[i]
				for wi, wrapped := range wrappedLines {
					rowIdx := lineStart + wi
					if rowIdx < top || rowIdx >= bottom {
						continue
					}
					prefix := m.cursorPrefixForLine(hl, wi == 0)
					rendered := renderTextWithSpans(wrapped, baseStyle, matchStyle, wrappedSpans[wi], m.opts.NoColor)
					rows = append(rows, m.padHighlightedRow(prefix+rendered, width, hl))
				}
			}
		}
		if truncRow != "" && bottom > logicalEnd {
			rows = append(rows, truncRow)
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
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

func (m *AppModel) renderBlameSourceContent(path string, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	if m.blameLoading && m.blameLoadingPath == path {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading blame..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	bEntry, ok := m.blameCache[path]
	if !ok {
		m.detailViewport.SetContent(m.styled(diffMetaStyle, "  Loading blame..."))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if bEntry.err != nil {
		var rows []string
		errText := fmt.Sprintf("Failed to load blame: %v", bEntry.err)
		for _, wrapped := range wrapLine(expandTabs(errText), width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	if bEntry.blame.IsBinary || bEntry.blame.Skipped {
		msg := bEntry.blame.Message
		if msg == "" {
			msg = "Blame unavailable for this file"
		}
		var rows []string
		for _, wrapped := range wrapLine(expandTabs(msg), width) {
			rows = append(rows, m.styled(diffMetaStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	sourceLines := bEntry.blame.SourceLines
	if len(sourceLines) == 0 {
		msg := bEntry.blame.Message
		if msg == "" {
			msg = "No source content available"
		}
		m.detailViewport.SetContent(m.styled(diffMetaStyle, msg))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	m.detailLines = make([]detailLogicalLine, len(sourceLines))
	for i, sl := range sourceLines {
		line := detailLogicalLine{sourceLineNo: sl.LineNo}
		if sl.IsLocal {
			line.commitKind = commitKindLocal
		} else if sl.Blame.FullHash != "" {
			line.commitKind = commitKindCommit
			line.commitHash = sl.Blame.FullHash
		}
		m.detailLines[i] = line
	}
	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	showDate := m.opts.ShowBlameDate
	lineNoWidth := blameLineNoWidth(len(sourceLines))
	gutterTotal := blameSourceGutterTotalWidth(showDate, lineNoWidth)
	useGutter := width-cursorCol-gutterTotal >= minDiffBodyWidthForBlame
	bodyWidth := width - cursorCol
	if useGutter {
		bodyWidth = width - cursorCol - gutterTotal
	}
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	rowStarts := make([]int, len(sourceLines))
	rowEnds := make([]int, len(sourceLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds
	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery
	totalRows := 0
	for i, sl := range sourceLines {
		expanded := expandTabs(sanitizeDiffLine(sl.Text))
		rowStarts[i] = totalRows
		totalRows += wrappedRowCount(expanded, bodyWidth)
		rowEnds[i] = totalRows
		if !sq.empty() {
			if sq.matches(expanded) || (useGutter && sq.matches(blameGutterSearchText(sl, showDate))) {
				m.detailSearchMatches = append(m.detailSearchMatches, i)
			}
		}
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		var activeLine detailLogicalLine
		if m.focus == focusDetail && m.detailCursor >= 0 && m.detailCursor < len(m.detailLines) {
			activeLine = m.detailLines[m.detailCursor]
		}
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, bottom)
		for i := first; i < last; i++ {
			sl := sourceLines[i]
			hl := rowHighlightNone
			if m.focus == focusDetail {
				if i == m.detailCursor {
					hl = rowHighlightCurrent
				} else if m.highlightSameCommit && i < len(m.detailLines) && isSameCommitLine(activeLine, m.detailLines[i]) {
					hl = rowHighlightSameCommit
				}
			}
			expanded := expandTabs(sanitizeDiffLine(sl.Text))
			bodySpans := findCaseInsensitiveRuneSpans(expanded, searchQuery)
			wrappedLines, wrappedSpans := wrapLineWithSpans(expanded, bodyWidth, bodySpans)

			bodyStyle := diffContextStyle
			if sl.IsLocal {
				bodyStyle = diffAddedStyle
			}
			bodyStyle = m.styleForHighlight(bodyStyle, hl)
			matchStyle := m.searchMatchStyleForHighlight(hl)

			lineStart := rowStarts[i]
			for wi, wrapped := range wrappedLines {
				rowIdx := lineStart + wi
				if rowIdx < top || rowIdx >= bottom {
					continue
				}
				prefix := m.cursorPrefixForLine(hl, wi == 0)
				styledBody := renderTextWithSpans(wrapped, bodyStyle, matchStyle, wrappedSpans[wi], m.opts.NoColor)
				var row string
				if useGutter {
					var gutter string
					if wi == 0 {
						if sl.IsLocal {
							gutter, _ = m.formatSourceBlameLocalWithQuery(showDate, sl.LineNo, lineNoWidth, hl, searchQuery)
						} else {
							gutter, _ = m.formatSourceBlameMetaWithQuery(sl.Blame, showDate, sl.LineNo, lineNoWidth, hl, searchQuery)
						}
					} else {
						gutter = m.formatSourceBlameBlank(showDate, lineNoWidth, hl)
					}
					row = prefix + gutter + styledBody
				} else {
					row = prefix + styledBody
				}
				rows = append(rows, m.padHighlightedRow(row, width, hl))
			}
		}
		return rows
	})
	if resetScroll {
		m.detailViewport.SetYOffset(0)
	}
}

func blameGutterSearchText(sl model.SourceBlameLine, showDate bool) string {
	if sl.IsLocal {
		return padRightToWidth(blameLocalLabel, blamePrefixWidth(showDate))
	}
	if sl.Blame.Hash == "" {
		return ""
	}
	hashStr := padRightToWidth(sanitizeBlameField(sl.Blame.Hash), blameHashWidth)
	authorStr := padRightToWidth(sanitizeBlameField(sl.Blame.AuthorName), blameAuthorWidth)
	if showDate {
		dateText := strings.Repeat(" ", blameDateWidth)
		if !sl.Blame.Date.IsZero() {
			dateText = sl.Blame.Date.Format("2006-01-02")
		}
		return hashStr + " " + dateText + " " + authorStr
	}
	return hashStr + " " + authorStr
}

func (m *AppModel) setDetailDiffContent(path string, entry diffCacheEntry, resetScroll bool) {
	width := m.detailViewport.Width
	if width < 1 {
		width = 40
	}
	m.lastDiffWidth = width
	m.detailLines = nil
	m.detailLineRowStart = nil
	m.detailLineRowEnd = nil
	m.detailSearchMatches = nil

	if entry.err != nil {
		var rows []string
		errText := fmt.Sprintf("Failed to load diff: %v", entry.err)
		for _, wrapped := range wrapLine(expandTabs(errText), width) {
			rows = append(rows, m.styled(diffDeletedStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}
	if entry.patch.Diff == "" {
		var rows []string
		msg := entry.patch.Message
		if msg == "" {
			msg = "No diff available"
		}
		for _, wrapped := range wrapLine(expandTabs(msg), width) {
			rows = append(rows, m.styled(diffMetaStyle, wrapped))
		}
		m.detailViewport.SetContent(strings.Join(rows, "\n"))
		if resetScroll {
			m.detailViewport.SetYOffset(0)
		}
		return
	}

	var blameData model.FileBlame
	hasBlame := false
	if bEntry, ok := m.blameCache[path]; ok && bEntry.err == nil && !bEntry.blame.IsBinary && !bEntry.blame.Skipped {
		blameData = bEntry.blame
		hasBlame = true
	}

	rawLines := strings.Split(entry.patch.Diff, "\n")
	m.detailLines = make([]detailLogicalLine, len(rawLines))
	rowStarts := make([]int, len(rawLines))
	rowEnds := make([]int, len(rawLines))
	m.detailLineRowStart = rowStarts
	m.detailLineRowEnd = rowEnds

	// Pre-compute logical line metadata & clamp cursor before rendering bold/marker.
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
			m.detailLines[i] = detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
		case diffLineContext:
			if i == len(rawLines)-1 && clean == "" {
				// Trailing empty element produced by splitting a diff ending in '\n';
				// do not treat it as a real source line during line-number sync.
				kinds[i] = diffLineMeta
				m.detailLines[i] = detailLogicalLine{diffKind: diffLineMeta}
				continue
			}
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
			if hasBlame {
				if idx := oldLine - 1; idx >= 0 && idx < len(blameData.OldLines) && blameData.OldLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.OldLines[idx].FullHash
				}
			}
			m.detailLines[i] = line
			oldLine++
			newLine++
		case diffLineDeleted:
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: oldLine,
				newLineNo: newLine,
			}
			if hasBlame {
				if idx := oldLine - 1; idx >= 0 && idx < len(blameData.OldLines) && blameData.OldLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.OldLines[idx].FullHash
				}
			}
			m.detailLines[i] = line
			oldLine++
		case diffLineAdded:
			line := detailLogicalLine{
				diffKind:  kind,
				oldLineNo: 0,
				newLineNo: newLine,
			}
			if hasBlame {
				if blameData.IsWorkingTree {
					line.commitKind = commitKindLocal
				} else if idx := newLine - 1; idx >= 0 && idx < len(blameData.NewLines) && blameData.NewLines[idx].FullHash != "" {
					line.commitKind = commitKindCommit
					line.commitHash = blameData.NewLines[idx].FullHash
				}
			}
			m.detailLines[i] = line
			newLine++
		default:
			m.detailLines[i] = detailLogicalLine{diffKind: kind}
		}
	}

	m.clampDetailCursor()

	cursorCol := 0
	if m.opts.NoColor {
		cursorCol = 1
	}
	bodyWidth := width - cursorCol
	if bodyWidth < 1 {
		bodyWidth = 1
	}

	sq := compileSearchQuery(m.detailSearchQuery)
	searchQuery := m.detailSearchQuery
	totalRows := 0
	for i, clean := range cleanLines {
		expanded := expandTabs(clean)
		rowStarts[i] = totalRows
		totalRows += wrappedRowCount(expanded, bodyWidth)
		rowEnds[i] = totalRows
		if !sq.empty() && sq.matches(expanded) {
			m.detailSearchMatches = append(m.detailSearchMatches, i)
		}
	}

	logicalEnd := totalRows
	var truncRows []string
	if entry.patch.Truncated && entry.patch.Message != "" {
		for _, wrapped := range wrapLine(expandTabs(sanitizeDiffLine(entry.patch.Message)), bodyWidth) {
			prefix := m.cursorPrefixForLine(rowHighlightNone, false)
			truncRows = append(truncRows, prefix+m.styled(diffMetaStyle, wrapped))
		}
		totalRows += len(truncRows)
	}

	m.detailViewport.SetVirtualContent(totalRows, func(top, bottom int) []string {
		rows := make([]string, 0, bottom-top)
		first, last := findLogicalLineRange(rowStarts, rowEnds, top, min(bottom, logicalEnd))
		for i := first; i < last; i++ {
			hl := rowHighlightNone
			if m.focus == focusDetail && i == m.detailCursor {
				hl = rowHighlightCurrent
			}
			style := m.styleForHighlight(m.styleForDiffLine(kinds[i]), hl)
			matchStyle := m.searchMatchStyleForHighlight(hl)
			expanded := expandTabs(cleanLines[i])
			spans := findCaseInsensitiveRuneSpans(expanded, searchQuery)
			wrappedLines, wrappedSpans := wrapLineWithSpans(expanded, bodyWidth, spans)
			lineStart := rowStarts[i]
			for wi, wrapped := range wrappedLines {
				rowIdx := lineStart + wi
				if rowIdx < top || rowIdx >= bottom {
					continue
				}
				prefix := m.cursorPrefixForLine(hl, wi == 0)
				row := prefix + renderTextWithSpans(wrapped, style, matchStyle, wrappedSpans[wi], m.opts.NoColor)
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
		m.detailViewport.SetYOffset(0)
	}
}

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

	case diffLoadedMsg:
		isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
		cache := m.diffCacheFor(msg.ignoreWhitespace)
		if !isCanceled {
			cache[msg.path] = diffCacheEntry{
				patch: msg.patch,
				err:   msg.err,
			}
		}
		if msg.seq != m.loadSeq {
			return m, nil
		}
		curr := m.currentNode()
		if curr == nil || curr.Path != msg.path || msg.ignoreWhitespace != m.effectiveIgnoreWhitespace() {
			return m, nil
		}
		m.cancelDiffLoad()
		m.diffLoading = false
		m.loadingPath = ""
		m.loadingIgnoreWS = false
		if isCanceled {
			return m, nil
		}
		m.activeDiffPath = msg.path
		if m.logMode != logModeNone && m.hasLogLoader() {
			return m, nil
		}
		m.renderActiveDetail(msg.path, cache[msg.path], true)
		var jumpCmd tea.Cmd
		if m.detailSearchQuery != "" {
			jumpCmd = m.applyPendingDetailSearchJump()
		} else if !m.showBlame && m.pendingLineSync.active && !m.pendingLineSync.toBlame {
			jumpCmd = m.applyPendingLineSync()
		}
		m.ensureDetailCursorVisible()
		return m, batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())

	case blameLoadedMsg:
		isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
		if !isCanceled {
			m.blameCache[msg.path] = blameCacheEntry{
				blame: msg.blame,
				err:   msg.err,
			}
		}
		if msg.seq != m.blameLoadSeq {
			return m, nil
		}
		curr := m.currentNode()
		if curr == nil || curr.Path != msg.path {
			return m, nil
		}
		m.cancelBlameLoad()
		m.blameLoading = false
		m.blameLoadingPath = ""
		if isCanceled {
			return m, nil
		}
		if m.logMode != logModeNone {
			return m, nil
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
			return m, batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
		}
		return m, jumpCmd

	case commitLoadedMsg:
		isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
		if !isCanceled {
			m.commitCache[msg.hash] = commitCacheEntry{
				info: msg.info,
				err:  msg.err,
			}
		}
		if msg.seq != m.commitLoadSeq {
			return m, nil
		}
		m.cancelCommitLoad()
		m.commitLoading = false
		m.commitLoadingHash = ""
		return m, nil

	case logLoadedMsg:
		isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
		if !isCanceled {
			m.logCache[msg.key] = logCacheEntry{
				log: msg.log,
				err: msg.err,
			}
		}
		if msg.seq != m.logLoadSeq {
			return m, nil
		}
		curr := m.currentNode()
		if curr == nil || curr.Path != msg.key.path || curr.IsDir != msg.key.isDir {
			return m, nil
		}
		m.cancelLogLoad()
		m.logLoading = false
		m.logLoadingKey = logCacheKey{}
		if isCanceled {
			return m, nil
		}
		if m.logMode != logModeNone {
			m.refreshDetailViewport(true)
			jumpCmd := m.applyPendingDetailSearchJump()
			m.ensureDetailCursorVisible()
			if m.logMode == logModeOneline && m.showCommitDetail {
				return m, batchCmds(jumpCmd, m.ensureSelectedCommitLoaded())
			}
			return m, jumpCmd
		}
		return m, nil

	case riskLoadedMsg:
		isCanceled := errors.Is(msg.err, context.Canceled) || errors.Is(msg.err, context.DeadlineExceeded)
		m.cancelRiskLoad()
		m.riskLoading = false
		if isCanceled {
			return m, nil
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
		return m, nil

	case tea.KeyMsg:
		if m.isFiltering {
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

		if m.isDetailSearching {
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

		if m.drill != nil && (m.drill.isFiltering || m.drill.isSearching) {
			return m.updateDrillKey(msg)
		}

		// Global keys
		switch msg.String() {
		case "q", "ctrl+c":
			m.cancelAllLoads()
			return m, tea.Quit

		case "?":
			m.showSummary = false
			m.showHelp = !m.showHelp
			m.helpPage = helpPageKeys
			return m, nil

		case "S":
			if m.drill == nil {
				return m, m.toggleSummaryModal()
			}
		}

		if m.showHelp {
			switch msg.String() {
			case "tab":
				m.helpPage = (m.helpPage + 1) % helpPageCount
			case "shift+tab":
				m.helpPage = (m.helpPage - 1 + helpPageCount) % helpPageCount
			case "esc":
				m.showHelp = false
				m.helpPage = helpPageKeys
			case "right", "l":
				m.helpPage = (m.helpPage + 1) % helpPageCount
			case "left", "h":
				m.helpPage = (m.helpPage - 1 + helpPageCount) % helpPageCount
			case "1":
				m.helpPage = helpPageKeys
			case "2":
				m.helpPage = helpPageRisk
			}
			return m, nil
		}

		if m.showSummary {
			return m.updateSummaryModalKey(msg)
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
			m.resortTree(m.report.Root)
		}
		m.rebuildVisibleNodes()
		return m, m.onSelectionChanged()

	case "p":
		m.opts.ShowPercent = !m.opts.ShowPercent

	case "g":
		m.opts.ShowGraph = !m.opts.ShowGraph

	case "c":
		return m, m.cycleRiskMode()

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

func (m *AppModel) adjustScroll() {
	contentHeight, _, _, _ := m.paneDimensions()
	visibleRows := contentHeight - 2
	if visibleRows < 1 {
		visibleRows = 1
	}
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	} else if m.cursor >= m.scrollOffset+visibleRows {
		m.scrollOffset = m.cursor - visibleRows + 1
	}
	if m.scrollOffset < 0 {
		m.scrollOffset = 0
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
	m.sortTreeChildren(node.Children)
	for _, child := range node.Children {
		m.resortTree(child)
	}
}

func (m *AppModel) sortTreeChildren(nodes []*model.TreeNode) {
	sortTreeChildrenWithRisk(nodes, m.opts.SortField, m.opts.Reverse, m.nodeRisk)
}

func sortTreeChildren(nodes []*model.TreeNode, sortField string, reverse bool) {
	sortTreeChildrenWithRisk(nodes, sortField, reverse, nil)
}

func sortTreeChildrenWithRisk(nodes []*model.TreeNode, sortField string, reverse bool, riskLookup func(*model.TreeNode) (model.NodeRisk, bool)) {
	getRisk := func(n *model.TreeNode) model.NodeRisk {
		if riskLookup == nil {
			return model.NodeRisk{}
		}
		r, _ := riskLookup(n)
		return r
	}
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
		case model.SortRisk:
			ra, rb := getRisk(a), getRisk(b)
			if ra.Score != rb.Score {
				cmp = ra.Score > rb.Score
			} else if ra.Level != rb.Level {
				cmp = ra.Level > rb.Level
			} else if ra.HighFiles != rb.HighFiles {
				cmp = ra.HighFiles > rb.HighFiles
			} else if ra.Commits != rb.Commits {
				cmp = ra.Commits > rb.Commits
			} else if aChanges, bChanges := a.Added+a.Deleted, b.Added+b.Deleted; aChanges != bChanges {
				cmp = aChanges > bChanges
			} else {
				cmp = a.Name < b.Name
			}
		case model.SortCommits:
			ra, rb := getRisk(a), getRisk(b)
			if ra.Commits != rb.Commits {
				cmp = ra.Commits > rb.Commits
			} else if ra.Authors != rb.Authors {
				cmp = ra.Authors > rb.Authors
			} else if ra.Score != rb.Score {
				cmp = ra.Score > rb.Score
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

	var baseView string
	if m.drill != nil {
		baseView = m.renderDrillView()
	} else {
		// 1. Header
		header := m.renderHeader()

		// 2. Main Content (2 Panes)
		mainContent := m.renderMainPanes()

		// 3. Footer / Status bar
		footer := m.renderFooter()

		baseView = lipgloss.JoinVertical(lipgloss.Left, header, mainContent, footer)
	}

	// 4. Modal Overlays (Help / Release Summary Dashboard)
	if m.showHelp {
		return m.renderHelpOverlay(baseView)
	}
	if m.showSummary && m.drill == nil {
		return m.renderSummaryOverlay(baseView)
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

	rangeLabel := strings.TrimSpace(sanitizeBlameField(m.opts.RangeLabel))
	availWidth := 0
	if m.width > 0 {
		availWidth = m.width - lipgloss.Width(title) - 2
		if availWidth <= 0 {
			return title + "\n"
		}
	}

	var info string
	if rangeLabel == "" {
		stats := fmt.Sprintf("Target: %s  |  Files: %d  Added: +%d  Deleted: -%d  Net: %+d",
			target, sum.TotalFiles, sum.TotalAdded, sum.TotalDeleted, sum.Net)
		if availWidth > 0 {
			stats = truncateToWidth(stats, availWidth)
		}
		info = m.styled(headerInfoStyle, stats)
	} else {
		rangeText := "Range: " + rangeLabel
		stats := fmt.Sprintf("  |  Target: %s  |  Files: %d  Added: +%d  Deleted: -%d  Net: %+d",
			target, sum.TotalFiles, sum.TotalAdded, sum.TotalDeleted, sum.Net)
		if availWidth > 0 && lipgloss.Width(rangeText) >= availWidth {
			info = m.styled(headerRangeStyle, truncateToWidth(rangeText, availWidth))
		} else {
			statsText := stats
			if availWidth > 0 {
				statsText = truncateToWidth(stats, availWidth-lipgloss.Width(rangeText))
			}
			info = m.styled(headerRangeStyle, rangeText) + m.styled(headerInfoStyle, statsText)
		}
	}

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
	titleText := "Directory Tree"
	if m.authorFilterKey != "" {
		titleText += " [Author: " + sanitizeBlameField(m.authorFilterName) + "]"
	}
	if m.threshold != thresholdOff {
		titleText += fmt.Sprintf(" [%s: %d hidden]", m.threshold.Label(), m.thresholdHiddenFiles)
	}
	title := m.styled(paneTitleStyle, truncateToWidth(titleText, width))
	lines = append(lines, title)

	if len(m.visibleNodes) == 0 {
		if m.threshold != thresholdOff {
			header := fmt.Sprintf("  (No files meet threshold %s)", m.threshold.Label())
			hint := "  Press [t] to cycle or [Esc] to clear"
			if m.filterQuery != "" || m.authorFilterKey != "" {
				header = fmt.Sprintf("  (No matching files meet threshold %s)", m.threshold.Label())
			}
			lines = append(lines, wrapLine(header, width)...)
			lines = append(lines, wrapLine(hint, width)...)
			return strings.Join(lines, "\n")
		}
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

		riskPart := ""
		if m.isRiskActive() {
			if r, ok := m.nodeRisk(n); ok {
				if badge := r.Level.Badge(); badge != "" {
					riskPart += " " + m.styled(m.styleForRiskLevel(r.Level), badge)
				}
				if m.riskMode == riskModeFull {
					riskPart += " " + m.styled(riskMetricStyle, fmt.Sprintf("%dc/%da", r.Commits, r.Authors))
				}
			}
		}

		rowText := fmt.Sprintf("%s%s%s (%d files, %s%s%s)%s",
			fn.prefix, icon, namePart, n.Files, diffPart, pctPart, graphPart, riskPart)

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

	headerTitle := m.detailHeaderTitle(curr, width)
	lines = append(lines, m.styled(detailHeaderStyle, headerTitle))

	if curr == nil {
		lines = append(lines, "  (Select an entry to view details)")
		return strings.Join(lines, "\n")
	}

	lines = append(lines, truncateToWidth(fmt.Sprintf("Path: %s", curr.Path), width))
	if curr.IsDir {
		lines = append(lines, truncateToWidth(fmt.Sprintf("Files: %d  |  Net: %+d", curr.Files, curr.Net), width))
	} else {
		diffSummary := fmt.Sprintf("%s / %s",
			m.styled(addedStyle, fmt.Sprintf("+%d", curr.Added)),
			m.styled(deletedStyle, fmt.Sprintf("-%d", curr.Deleted)),
		)
		lines = append(lines, fmt.Sprintf("Diff: %s  |  Net: %+d", diffSummary, curr.Net))
	}
	if m.showRiskHeaderLineForHeight(height) {
		lines = append(lines, m.renderRiskHeaderLine(curr, width))
	}
	lines = append(lines, strings.Repeat("─", width))

	if m.logMode != logModeNone && m.hasLogLoader() {
		lines = append(lines, m.renderDetailViewportAndPanel(width, height)...)
		return strings.Join(lines, "\n")
	}

	if curr.IsDir {
		if len(curr.FileDiffs) == 0 {
			var topFiles []rankedRiskFile
			if m.isRiskActive() {
				topFiles = m.collectTopRiskFiles(curr)
			}
			if len(topFiles) == 0 {
				if len(lines) < height {
					lines = append(lines, truncateToWidth("  (No direct files in this directory)", width))
				}
			} else if len(lines) < height-1 {
				lines = append(lines, m.styled(diffMetaStyle, truncateToWidth("Top Risk Files:", width)))
				for i, f := range topFiles {
					remaining := height - len(lines)
					if remaining <= 0 {
						break
					}
					if remaining == 1 && i < len(topFiles)-1 {
						lines = append(lines, truncateToWidth("  ... (more files truncated)", width))
						break
					}
					lines = append(lines, m.renderDirectoryRiskFileRow(f.diff, f.risk, curr.Path, width))
				}
			}
		} else {
			diffs := make([]model.FileDiff, len(curr.FileDiffs))
			copy(diffs, curr.FileDiffs)
			m.sortFileDiffsForDetail(diffs)
			for i, f := range diffs {
				remaining := height - len(lines)
				if remaining <= 0 {
					break
				}
				if remaining == 1 && i < len(diffs)-1 {
					lines = append(lines, truncateToWidth("  ... (more files truncated)", width))
					break
				}
				if m.isRiskActive() && m.riskReport != nil {
					r, _ := m.fileRiskByPath(f.Path)
					lines = append(lines, m.renderDirectoryRiskFileRow(f, r, "", width))
				} else {
					diffInfo := fmt.Sprintf("+%d / -%d", f.Added, f.Deleted)
					lines = append(lines, truncateToWidth(fmt.Sprintf("• %s (%s)", f.Path, diffInfo), width))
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

	lines = append(lines, m.renderDetailViewportAndPanel(width, height)...)
	return strings.Join(lines, "\n")
}

func (m *AppModel) styleForRiskLevel(level model.RiskLevel) lipgloss.Style {
	switch level {
	case model.RiskHigh:
		return riskHighStyle
	case model.RiskMedium:
		return riskMedStyle
	default:
		return riskLowStyle
	}
}

func formatCommitAuthorCounts(commits, authors int) string {
	commitWord := "commits"
	if commits == 1 {
		commitWord = "commit"
	}
	authorWord := "authors"
	if authors == 1 {
		authorWord = "author"
	}
	return fmt.Sprintf("%d %s · %d %s", commits, commitWord, authors, authorWord)
}

func formatFixRevertSummary(fixCommits, revertCommits int) string {
	var parts []string
	if fixCommits > 0 {
		parts = append(parts, fmt.Sprintf("%d fix", fixCommits))
	}
	if revertCommits > 0 {
		parts = append(parts, fmt.Sprintf("%d revert", revertCommits))
	}
	return strings.Join(parts, ", ")
}

func formatAuthorNamesSummary(names []string, total int) string {
	if len(names) == 0 {
		return ""
	}
	const maxShow = 3
	shown := names
	more := false
	if len(shown) > maxShow {
		shown = shown[:maxShow]
		more = true
	} else if total > len(shown) {
		more = true
	}
	clean := make([]string, len(shown))
	for i, n := range shown {
		clean[i] = sanitizeBlameField(n)
	}
	joined := strings.Join(clean, ", ")
	if more {
		joined += ", …"
	}
	return " (" + joined + ")"
}

func (m *AppModel) renderRiskHeaderLine(curr *model.TreeNode, width int) string {
	if m.riskLoading {
		return m.styled(diffMetaStyle, truncateToWidth("Risk: analyzing...", width))
	}
	if m.riskErr != nil {
		return m.styled(diffMetaStyle, truncateToWidth("Risk: unavailable", width))
	}
	r, ok := m.nodeRisk(curr)
	if !ok {
		return m.styled(diffMetaStyle, truncateToWidth("Risk: -", width))
	}

	label := r.Level.String()
	if label == "" {
		label = "LOW"
	}
	prefixPlain := "Risk: "
	levelPlain := label
	if lipgloss.Width(prefixPlain+levelPlain) >= width {
		return m.styled(m.styleForRiskLevel(r.Level), truncateToWidth(prefixPlain+levelPlain, width))
	}

	var scorePart string
	if curr.IsDir {
		if r.HighFiles > 0 || r.MedFiles > 0 {
			var counts []string
			if r.HighFiles > 0 {
				counts = append(counts, fmt.Sprintf("%d high", r.HighFiles))
			}
			if r.MedFiles > 0 {
				counts = append(counts, fmt.Sprintf("%d med", r.MedFiles))
			}
			scorePart = " (" + strings.Join(counts, ", ") + ")"
		}
	} else {
		scorePart = fmt.Sprintf(" (%d)", r.Score)
	}

	tail := fmt.Sprintf("%s  |  %s%s",
		scorePart,
		formatCommitAuthorCounts(r.Commits, r.Authors),
		formatAuthorNamesSummary(r.AuthorNames, r.Authors),
	)
	if fr := formatFixRevertSummary(r.FixCommits, r.RevertCommits); fr != "" {
		tail += " · " + fr
	}
	if m.riskReport != nil && m.riskReport.WindowLabel != "" {
		tail += "  [" + sanitizeBlameField(m.riskReport.WindowLabel) + "]"
	}

	availTail := width - lipgloss.Width(prefixPlain+levelPlain)
	tail = truncateToWidth(tail, availTail)
	return m.styled(diffMetaStyle, prefixPlain) +
		m.styled(m.styleForRiskLevel(r.Level), levelPlain) +
		m.styled(riskMetricStyle, tail)
}

type rankedRiskFile struct {
	diff model.FileDiff
	risk model.NodeRisk
}

func (m *AppModel) collectTopRiskFiles(dir *model.TreeNode) []rankedRiskFile {
	if m.riskReport == nil || dir == nil {
		return nil
	}
	var out []rankedRiskFile
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if n == nil {
			return
		}
		if !n.IsDir {
			if r, ok := m.fileRiskByPath(n.Path); ok && r.Level >= model.RiskMedium {
				out = append(out, rankedRiskFile{
					diff: model.FileDiff{
						Path:    n.Path,
						Added:   n.Added,
						Deleted: n.Deleted,
					},
					risk: r,
				})
			}
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(dir)

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.risk.Score != b.risk.Score {
			return a.risk.Score > b.risk.Score
		}
		if a.risk.Commits != b.risk.Commits {
			return a.risk.Commits > b.risk.Commits
		}
		return a.diff.Path < b.diff.Path
	})
	return out
}

func (m *AppModel) sortFileDiffsForDetail(diffs []model.FileDiff) {
	if !m.isRiskActive() || m.riskReport == nil {
		return
	}
	switch m.opts.SortField {
	case model.SortRisk:
		sort.Slice(diffs, func(i, j int) bool {
			ra, _ := m.fileRiskByPath(diffs[i].Path)
			rb, _ := m.fileRiskByPath(diffs[j].Path)
			var cmp bool
			if ra.Score != rb.Score {
				cmp = ra.Score > rb.Score
			} else if ra.Level != rb.Level {
				cmp = ra.Level > rb.Level
			} else if ra.Commits != rb.Commits {
				cmp = ra.Commits > rb.Commits
			} else if aChanges, bChanges := diffs[i].Added+diffs[i].Deleted, diffs[j].Added+diffs[j].Deleted; aChanges != bChanges {
				cmp = aChanges > bChanges
			} else {
				cmp = diffs[i].Path < diffs[j].Path
			}
			if m.opts.Reverse {
				return !cmp
			}
			return cmp
		})
	case model.SortCommits:
		sort.Slice(diffs, func(i, j int) bool {
			ra, _ := m.fileRiskByPath(diffs[i].Path)
			rb, _ := m.fileRiskByPath(diffs[j].Path)
			var cmp bool
			if ra.Commits != rb.Commits {
				cmp = ra.Commits > rb.Commits
			} else if ra.Authors != rb.Authors {
				cmp = ra.Authors > rb.Authors
			} else if ra.Score != rb.Score {
				cmp = ra.Score > rb.Score
			} else {
				cmp = diffs[i].Path < diffs[j].Path
			}
			if m.opts.Reverse {
				return !cmp
			}
			return cmp
		})
	}
}

func (m *AppModel) renderDirectoryRiskFileRow(f model.FileDiff, r model.NodeRisk, baseDir string, width int) string {
	displayPath := model.NormalizeRiskFilePath(f.Path)
	if displayPath == "" {
		displayPath = filepath.ToSlash(f.Path)
	}
	if baseDir != "" {
		basePrefix := model.NormalizeRiskDirPath(baseDir)
		if basePrefix != "" {
			displayPath = strings.TrimPrefix(displayPath, basePrefix+"/")
		}
	}
	displayPath = sanitizeBlameField(displayPath)

	badge := r.Level.Badge()
	var prefixRendered string
	prefixWidth := 0
	if badge != "" {
		prefixPlain := badge + " "
		prefixWidth = lipgloss.Width(prefixPlain)
		prefixRendered = m.styled(m.styleForRiskLevel(r.Level), badge) + " "
	} else {
		prefixPlain := "• "
		prefixWidth = lipgloss.Width(prefixPlain)
		prefixRendered = prefixPlain
	}

	tail := fmt.Sprintf("%s (+%d / -%d)", displayPath, f.Added, f.Deleted)
	if r.Commits > 0 || r.Authors > 0 || r.FixCommits > 0 || r.RevertCommits > 0 {
		churn := "  " + formatCommitAuthorCounts(r.Commits, r.Authors)
		if fr := formatFixRevertSummary(r.FixCommits, r.RevertCommits); fr != "" {
			churn += " · " + fr
		}
		tail += churn
	}

	if width <= prefixWidth {
		if badge != "" {
			return m.styled(m.styleForRiskLevel(r.Level), truncateToWidth(badge, width))
		}
		return truncateToWidth(prefixRendered, width)
	}
	return prefixRendered + truncateToWidth(tail, width-prefixWidth)
}

func (m *AppModel) renderDetailViewportAndPanel(width, height int) []string {
	// Keep viewport synchronized in case View is called directly in tests without WindowSizeMsg.
	panelHeight := m.commitDetailPanelHeight(height)
	vpHeight := height - m.detailHeaderLineCountForHeight(m.currentNode(), height) - panelHeight
	if vpHeight < 1 {
		vpHeight = 1
	}
	if m.detailViewport.Width != width || m.detailViewport.Height != vpHeight || m.lastDiffWidth != width {
		m.detailViewport.Width = width
		m.detailViewport.Height = vpHeight
		m.refreshDetailViewport(false)
	}

	out := []string{m.detailViewport.View()}
	if panelHeight > 0 {
		out = append(out, m.renderCommitDetailPanel(width, panelHeight))
	}
	return out
}

func (m *AppModel) renderCommitDetailPanel(width, panelHeight int) string {
	var rows []string
	rows = append(rows, m.styled(commitDetailSepStyle, strings.Repeat("─", width)))
	if panelHeight <= 1 {
		return strings.Join(rows, "\n")
	}

	curr := m.currentNode()
	var line detailLogicalLine
	hasLine := m.detailCursor >= 0 && m.detailCursor < len(m.detailLines)
	if hasLine {
		line = m.detailLines[m.detailCursor]
	}

	switch {
	case m.logMode == logModeNone && curr != nil && m.blameLoading && m.blameLoadingPath == curr.Path && !m.hasValidBlameCache(curr.Path):
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("Loading blame metadata...", width)))
	case m.logMode == logModeNone && curr != nil && m.blameCacheHasErrorOrSkip(curr.Path):
		msg := m.blameStatusMessage(curr.Path)
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth(msg, width)))
	case !hasLine || line.commitKind == commitKindNone:
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("(no commit for this line)", width)))
	case line.commitKind == commitKindLocal:
		rows = append(rows, m.styled(diffBlameLocalStyle, truncateToWidth("(uncommitted working-tree change)", width)))
	case !m.hasCommitLoader():
		rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth("Commit details unavailable", width)))
	default:
		entry, ok := m.commitCache[line.commitHash]
		if !ok {
			rows = append(rows, m.styled(commitDetailMetaStyle, truncateToWidth(fmt.Sprintf("Loading commit %s...", shortDisplayHash(line.commitHash)), width)))
		} else if entry.err != nil {
			errText := sanitizeBlameField(fmt.Sprintf("Failed to load commit: %v", entry.err))
			rows = append(rows, m.styled(diffDeletedStyle, truncateToWidth(errText, width)))
		} else {
			dateStr := ""
			if !entry.info.Date.IsZero() {
				dateStr = "  " + entry.info.Date.Format("2006-01-02 15:04")
			}
			authorClean := sanitizeBlameField(entry.info.AuthorName)
			header := fmt.Sprintf("%s  %s%s", shortDisplayHash(entry.info.ShortHash), authorClean, dateStr)
			if entry.info.ShortHash == "" {
				header = fmt.Sprintf("%s  %s%s", shortDisplayHash(entry.info.Hash), authorClean, dateStr)
			}
			rows = append(rows, m.styled(commitDetailHeaderStyle, truncateToWidth(header, width)))

			maxBodyLines := panelHeight - len(rows)
			if maxBodyLines > 0 {
				bodyLines := wrapCommitMessage(entry.info.Message, width, maxBodyLines)
				for _, bl := range bodyLines {
					rows = append(rows, m.styled(commitDetailBodyStyle, bl))
				}
			}
		}
	}

	for len(rows) < panelHeight {
		rows = append(rows, "")
	}
	if len(rows) > panelHeight {
		rows = rows[:panelHeight]
	}
	return strings.Join(rows, "\n")
}

func (m *AppModel) hasValidBlameCache(path string) bool {
	bEntry, ok := m.blameCache[path]
	return ok && bEntry.err == nil && !bEntry.blame.IsBinary && !bEntry.blame.Skipped
}

func (m *AppModel) blameCacheHasErrorOrSkip(path string) bool {
	bEntry, ok := m.blameCache[path]
	return ok && (bEntry.err != nil || bEntry.blame.IsBinary || bEntry.blame.Skipped)
}

func (m *AppModel) blameStatusMessage(path string) string {
	bEntry, ok := m.blameCache[path]
	if !ok {
		return ""
	}
	if bEntry.err != nil {
		return sanitizeBlameField(fmt.Sprintf("Blame unavailable: %v", bEntry.err))
	}
	if bEntry.blame.Message != "" {
		return sanitizeBlameField(bEntry.blame.Message)
	}
	if bEntry.blame.IsBinary {
		return "Binary file (blame unavailable)"
	}
	if bEntry.blame.Skipped {
		return "Blame skipped"
	}
	return ""
}

func shortDisplayHash(h string) string {
	h = sanitizeBlameField(h)
	if len(h) > blameHashWidth {
		return h[:blameHashWidth]
	}
	return h
}

func wrapCommitMessage(msg string, width, maxLines int) []string {
	if maxLines <= 0 {
		return nil
	}
	trimmed := strings.TrimRight(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	if strings.TrimSpace(trimmed) == "" {
		return []string{"(empty commit message)"}
	}
	rawLines := strings.Split(trimmed, "\n")
	var wrapped []string
	for _, rl := range rawLines {
		clean := expandTabs(sanitizeDiffLine(rl))
		clean = strings.ReplaceAll(clean, "\r", " ")
		wrapped = append(wrapped, wrapLine(clean, width)...)
	}
	if len(wrapped) > maxLines {
		last := wrapped[maxLines-1]
		wrapped = append(wrapped[:maxLines-1], truncateToWidth(last+"…", width))
	}
	return wrapped
}

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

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
		"  s             Cycle sort (added, deleted, net, percent, files, path;",
		"                +risk, commits when Risk is ON)",
		"  p             Toggle percentage column",
		"  g             Toggle bar graph column (in Tree pane)",
		"  c             Cycle risk display (Off → Badge → Badge+Churn) in Tree pane",
		"  t             Cycle threshold filter (Off → >=1% → >=5% → >=10L → >=50L)",
		"  S             Toggle release summary dashboard (Overview / Authors)",
		"  /             Filter tree by path (Tree) / Search content (Detail)",
		"  Esc           Clear filter / close modal",
		"  ?             Toggle this help modal",
		"  q, Ctrl+C     Quit application",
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
			rawLabel = strings.TrimSpace(rawLabel)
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

func (m *AppModel) renderHelpOverlay(background string) string {
	const (
		title  = "git-dirstat Interactive TUI Help"
		footer = "[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close"
	)

	innerWidth := 45
	if w := lipgloss.Width(title); w > innerWidth {
		innerWidth = w
	}
	if w := lipgloss.Width(footer); w > innerWidth {
		innerWidth = w
	}
	bodyHeight := 0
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

	blankLine := m.styled(helpBodyStyle, strings.Repeat(" ", innerWidth))
	rows := make([]string, 0, bodyHeight+8)
	rows = append(rows, m.styled(helpTitleStyle, padRightToWidth(title, innerWidth)))
	rows = append(rows, blankLine)
	rows = append(rows, m.renderHelpTabBar(m.helpPage, innerWidth)...)
	rows = append(rows, blankLine)

	bodyLines := helpPageBodyLines(m.helpPage)
	for i := 0; i < bodyHeight; i++ {
		line := ""
		if i < len(bodyLines) {
			line = bodyLines[i]
		}
		rows = append(rows, m.styled(helpBodyStyle, padRightToWidth(line, innerWidth)))
	}
	rows = append(rows, blankLine)
	rows = append(rows, m.styled(helpFooterStyle, padRightToWidth(footer, innerWidth)))

	helpText := strings.Join(rows, "\n")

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
	if isPrintableASCII(s) {
		if len(s) <= maxWidth {
			return []string{s}
		}
		n := (len(s) + maxWidth - 1) / maxWidth
		result := make([]string, 0, n)
		for start := 0; start < len(s); start += maxWidth {
			end := start + maxWidth
			if end > len(s) {
				end = len(s)
			}
			result = append(result, s[start:end])
		}
		return result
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

var hunkHeaderPattern = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parseHunkHeader(line string) (oldStart, newStart int, ok bool) {
	m := hunkHeaderPattern.FindStringSubmatch(line)
	if len(m) != 3 {
		return 0, 0, false
	}
	o, err1 := strconv.Atoi(m[1])
	n, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return o, n, true
}

func blamePrefixWidth(showDate bool) int {
	// "<hash:7> <author:8>" or "<hash:7> <date:10> <author:8>"
	w := blameHashWidth + 1 + blameAuthorWidth
	if showDate {
		w += blameDateWidth + 1
	}
	return w
}

func blameLineNoWidth(totalLines int) int {
	if totalLines <= 0 {
		return 2
	}
	w := len(strconv.Itoa(totalLines))
	if w < 2 {
		return 2
	}
	return w
}

func blameSourceGutterTotalWidth(showDate bool, lineNoWidth int) int {
	// "<prefix> <lineno:N> │ "
	return blamePrefixWidth(showDate) + 1 + lineNoWidth + blameSepWidth
}

func padRightToWidth(s string, targetWidth int) string {
	truncated := truncateToWidth(s, targetWidth)
	w := lipgloss.Width(truncated)
	if w < targetWidth {
		return truncated + strings.Repeat(" ", targetWidth-w)
	}
	return truncated
}

func padLeftToWidth(s string, targetWidth int) string {
	w := lipgloss.Width(s)
	if w < targetWidth {
		return strings.Repeat(" ", targetWidth-w) + s
	}
	return s
}

func (m *AppModel) detailHeaderTitle(curr *model.TreeNode, width int) string {
	if curr != nil && m.logMode != logModeNone && m.hasLogLoader() {
		title := "Details / Log"
		includeStats := m.logMode == logModeDetail
		if includeStats {
			title += " [Detail]"
		}
		if rl := sanitizeBlameField(strings.TrimSpace(m.opts.LogRangeLabel)); rl != "" {
			title += " [" + rl + "]"
		}
		if entry, ok := m.lookupCachedLog(curr.Path, curr.IsDir, includeStats); ok {
			if entry.err != nil {
				title += " [error]"
			} else if entry.log.Truncated {
				title += fmt.Sprintf(" [top %d]", len(entry.log.Entries))
			}
		} else if m.logLoading && m.logLoadingKey.path == curr.Path && m.logLoadingKey.isDir == curr.IsDir && m.logLoadingKey.includeStats == includeStats {
			title += " [loading...]"
		}
		return truncateToWidth(title, width)
	}
	if curr == nil || curr.IsDir || m.opts.DiffLoader == nil {
		return truncateToWidth("Details / Files", width)
	}
	if !m.showBlame || !m.hasBlameLoader() {
		if m.effectiveIgnoreWhitespace() {
			return truncateToWidth("Details / Diff [ignore-ws]", width)
		}
		return truncateToWidth("Details / Diff", width)
	}

	title := "Details / Blame"
	switch {
	case m.blameLoading && m.blameLoadingPath == curr.Path:
		title += " [loading...]"
	default:
		if entry, ok := m.blameCache[curr.Path]; ok {
			lineNoWidth := blameLineNoWidth(len(entry.blame.SourceLines))
			cursorCol := 0
			if m.opts.NoColor {
				cursorCol = 1
			}
			gutterTotal := blameSourceGutterTotalWidth(m.opts.ShowBlameDate, lineNoWidth)
			switch {
			case entry.err != nil:
				title += " [error]"
			case entry.blame.IsBinary:
				title += " [binary]"
			case entry.blame.Skipped:
				title += " [skipped]"
			case width-cursorCol-gutterTotal < minDiffBodyWidthForBlame:
				title += " [narrow]"
			default:
				if m.opts.ShowBlameDate {
					title += " [Date]"
				}
				if entry.blame.IsDeleted {
					title += " [deleted]"
				}
			}
		} else if m.opts.ShowBlameDate {
			title += " [Date]"
		}
	}
	return truncateToWidth(title, width)
}

func (m *AppModel) styleForHighlight(s lipgloss.Style, hl rowHighlight) lipgloss.Style {
	if m.opts.NoColor {
		return s
	}
	switch hl {
	case rowHighlightCurrent:
		return s.Bold(true).Background(colorSelected)
	case rowHighlightSameCommit:
		return s.Background(colorSameCommit)
	default:
		return s
	}
}

func (m *AppModel) padHighlightedRow(row string, width int, hl rowHighlight) string {
	if m.opts.NoColor || hl == rowHighlightNone {
		return row
	}
	w := lipgloss.Width(row)
	if w < width {
		fill := activeRowFillStyle
		if hl == rowHighlightSameCommit {
			fill = sameCommitRowFillStyle
		}
		return row + m.styled(fill, strings.Repeat(" ", width-w))
	}
	return row
}

func (m *AppModel) formatSourceBlameMeta(bl model.BlameLine, showDate bool, lineNo, lineNoWidth int, hl rowHighlight) (string, bool) {
	return m.formatSourceBlameMetaWithQuery(bl, showDate, lineNo, lineNoWidth, hl, m.detailSearchQuery)
}

func (m *AppModel) formatSourceBlameMetaWithQuery(bl model.BlameLine, showDate bool, lineNo, lineNoWidth int, hl rowHighlight, query string) (string, bool) {
	lineNoStr := padLeftToWidth(strconv.Itoa(lineNo), lineNoWidth)
	lineNoStyle := m.styleForHighlight(blameLineNoStyle, hl)
	sepStyle := m.styleForHighlight(diffBlameSepStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)

	if bl.Hash == "" {
		pad := strings.Repeat(" ", blamePrefixWidth(showDate)+1)
		segs := []styledSegment{
			{text: pad, style: m.styleForHighlight(diffBlameAuthorStyle, hl), searchable: false},
			{text: lineNoStr, style: lineNoStyle, searchable: false},
			{text: blameSep, style: sepStyle, searchable: false},
		}
		return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
	}
	hashStr := padRightToWidth(sanitizeBlameField(bl.Hash), blameHashWidth)
	authorStr := padRightToWidth(sanitizeBlameField(bl.AuthorName), blameAuthorWidth)
	hashStyle := m.styleForHighlight(diffBlameHashStyle, hl)
	if hl == rowHighlightSameCommit && !m.opts.NoColor {
		hashStyle = sameCommitHashStyle
	}
	spStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)
	authorStyle := m.styleForHighlight(diffBlameAuthorStyle, hl)

	segs := make([]styledSegment, 0, 8)
	segs = append(segs, styledSegment{text: hashStr, style: hashStyle, searchable: true})
	segs = append(segs, styledSegment{text: " ", style: spStyle, searchable: true})
	if showDate {
		dateText := strings.Repeat(" ", blameDateWidth)
		if !bl.Date.IsZero() {
			dateText = bl.Date.Format("2006-01-02")
		}
		segs = append(segs, styledSegment{text: dateText, style: m.styleForHighlight(diffBlameDateStyle, hl), searchable: true})
		segs = append(segs, styledSegment{text: " ", style: spStyle, searchable: true})
	}
	segs = append(segs,
		styledSegment{text: authorStr, style: authorStyle, searchable: true},
		styledSegment{text: " ", style: spStyle, searchable: false},
		styledSegment{text: lineNoStr, style: lineNoStyle, searchable: false},
		styledSegment{text: blameSep, style: sepStyle, searchable: false},
	)
	return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
}

func (m *AppModel) formatSourceBlameLocal(showDate bool, lineNo, lineNoWidth int, hl rowHighlight) (string, bool) {
	return m.formatSourceBlameLocalWithQuery(showDate, lineNo, lineNoWidth, hl, m.detailSearchQuery)
}

func (m *AppModel) formatSourceBlameLocalWithQuery(showDate bool, lineNo, lineNoWidth int, hl rowHighlight, query string) (string, bool) {
	label := padRightToWidth(blameLocalLabel, blamePrefixWidth(showDate))
	lineNoStr := padLeftToWidth(strconv.Itoa(lineNo), lineNoWidth)
	localStyle := m.styleForHighlight(diffBlameLocalStyle, hl)
	lineNoStyle := m.styleForHighlight(blameLineNoStyle, hl)
	sepStyle := m.styleForHighlight(diffBlameSepStyle, hl)
	matchStyle := m.searchMatchStyleForHighlight(hl)
	segs := []styledSegment{
		{text: label, style: localStyle, searchable: true},
		{text: " ", style: localStyle, searchable: false},
		{text: lineNoStr, style: lineNoStyle, searchable: false},
		{text: blameSep, style: sepStyle, searchable: false},
	}
	return renderSegmentsWithSearch(segs, matchStyle, query, m.opts.NoColor)
}

func (m *AppModel) formatSourceBlameBlank(showDate bool, lineNoWidth int, hl rowHighlight) string {
	pad := strings.Repeat(" ", blamePrefixWidth(showDate)+1+lineNoWidth)
	return m.styled(m.styleForHighlight(diffBlameAuthorStyle, hl), pad) + m.styled(m.styleForHighlight(diffBlameSepStyle, hl), blameSep)
}

func sanitizeBlameField(s string) string {
	s = sanitizeDiffLine(s)
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	return expandTabs(s)
}

func findCaseInsensitiveRuneSpans(text, query string) []textSpan {
	if query == "" || text == "" {
		return nil
	}
	if isASCII(text) && isASCII(query) {
		return findASCIIFoldSpans(text, query)
	}
	textRunes := []rune(text)
	queryRunes := []rune(query)
	if len(queryRunes) == 0 || len(textRunes) < len(queryRunes) {
		return nil
	}
	lowerText := make([]rune, len(textRunes))
	for i, r := range textRunes {
		lowerText[i] = unicode.ToLower(r)
	}
	lowerQuery := make([]rune, len(queryRunes))
	for i, r := range queryRunes {
		lowerQuery[i] = unicode.ToLower(r)
	}
	var spans []textSpan
	qLen := len(lowerQuery)
	for i := 0; i <= len(lowerText)-qLen; {
		matched := true
		for j := 0; j < qLen; j++ {
			if lowerText[i+j] != lowerQuery[j] {
				matched = false
				break
			}
		}
		if matched {
			spans = append(spans, textSpan{start: i, end: i + qLen})
			i += qLen
		} else {
			i++
		}
	}
	return spans
}

func projectSpans(spans []textSpan, chunkStart, chunkEnd int) []textSpan {
	if len(spans) == 0 || chunkEnd <= chunkStart {
		return nil
	}
	var out []textSpan
	for _, sp := range spans {
		if sp.end <= chunkStart {
			continue
		}
		if sp.start >= chunkEnd {
			break
		}
		s := sp.start
		if s < chunkStart {
			s = chunkStart
		}
		e := sp.end
		if e > chunkEnd {
			e = chunkEnd
		}
		if e > s {
			out = append(out, textSpan{start: s - chunkStart, end: e - chunkStart})
		}
	}
	return out
}

func wrapLineWithSpans(s string, maxWidth int, spans []textSpan) ([]string, [][]textSpan) {
	if maxWidth <= 0 || s == "" {
		if len(spans) > 0 {
			return []string{s}, [][]textSpan{spans}
		}
		return []string{s}, [][]textSpan{nil}
	}
	if isPrintableASCII(s) {
		if len(s) <= maxWidth {
			if len(spans) > 0 {
				return []string{s}, [][]textSpan{spans}
			}
			return []string{s}, [][]textSpan{nil}
		}
		n := (len(s) + maxWidth - 1) / maxWidth
		lines := make([]string, 0, n)
		lineSpans := make([][]textSpan, 0, n)
		for start := 0; start < len(s); start += maxWidth {
			end := start + maxWidth
			if end > len(s) {
				end = len(s)
			}
			lines = append(lines, s[start:end])
			lineSpans = append(lineSpans, projectSpans(spans, start, end))
		}
		return lines, lineSpans
	}
	if lipgloss.Width(s) <= maxWidth {
		if len(spans) > 0 {
			return []string{s}, [][]textSpan{spans}
		}
		return []string{s}, [][]textSpan{nil}
	}

	runes := []rune(s)
	var lines []string
	var lineSpans [][]textSpan
	chunkStart := 0
	curWidth := 0

	for i, r := range runes {
		rw := lipgloss.Width(string(r))
		if rw <= 0 {
			continue
		}
		if curWidth > 0 && curWidth+rw > maxWidth {
			lines = append(lines, string(runes[chunkStart:i]))
			lineSpans = append(lineSpans, projectSpans(spans, chunkStart, i))
			chunkStart = i
			curWidth = 0
		}
		curWidth += rw
	}

	if chunkStart < len(runes) || len(lines) == 0 {
		lines = append(lines, string(runes[chunkStart:]))
		lineSpans = append(lineSpans, projectSpans(spans, chunkStart, len(runes)))
	}
	return lines, lineSpans
}

func renderTextWithSpans(text string, baseStyle, matchStyle lipgloss.Style, spans []textSpan, noColor bool) string {
	if noColor {
		return text
	}
	if len(spans) == 0 {
		return baseStyle.Render(text)
	}
	runes := []rune(text)
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		start := sp.start
		end := sp.end
		if start < pos {
			start = pos
		}
		if end > len(runes) {
			end = len(runes)
		}
		if start >= end {
			continue
		}
		if start > pos {
			b.WriteString(baseStyle.Render(string(runes[pos:start])))
		}
		b.WriteString(matchStyle.Render(string(runes[start:end])))
		pos = end
	}
	if pos < len(runes) {
		b.WriteString(baseStyle.Render(string(runes[pos:])))
	}
	return b.String()
}

func renderSegmentsWithSearch(segs []styledSegment, matchStyle lipgloss.Style, query string, noColor bool) (string, bool) {
	var b strings.Builder
	matched := false
	for i := 0; i < len(segs); {
		if !segs[i].searchable {
			if noColor {
				b.WriteString(segs[i].text)
			} else {
				b.WriteString(segs[i].style.Render(segs[i].text))
			}
			i++
			continue
		}
		j := i
		var joined strings.Builder
		type segRange struct {
			start int
			end   int
		}
		ranges := make([]segRange, 0, 4)
		runeOffset := 0
		for j < len(segs) && segs[j].searchable {
			joined.WriteString(segs[j].text)
			segLen := len([]rune(segs[j].text))
			ranges = append(ranges, segRange{start: runeOffset, end: runeOffset + segLen})
			runeOffset += segLen
			j++
		}
		spans := findCaseInsensitiveRuneSpans(joined.String(), query)
		if len(spans) > 0 {
			matched = true
		}
		for k := i; k < j; k++ {
			rg := ranges[k-i]
			segSpans := projectSpans(spans, rg.start, rg.end)
			b.WriteString(renderTextWithSpans(segs[k].text, segs[k].style, matchStyle, segSpans, noColor))
		}
		i = j
	}
	return b.String(), matched
}

func firstMatchAtOrAfter(matches []int, anchor int) int {
	if len(matches) == 0 {
		return 0
	}
	for _, idx := range matches {
		if idx >= anchor {
			return idx
		}
	}
	return matches[0]
}

func (m *AppModel) searchMatchStyleForHighlight(hl rowHighlight) lipgloss.Style {
	if hl == rowHighlightCurrent {
		return searchMatchActiveStyle
	}
	return searchMatchStyle
}

func (m *AppModel) canSearchDetail() bool {
	curr := m.currentNode()
	if curr == nil {
		return false
	}
	if m.logMode != logModeNone && m.hasLogLoader() {
		return true
	}
	return !curr.IsDir && m.opts.DiffLoader != nil
}

func (m *AppModel) clearDetailSearch() {
	m.isDetailSearching = false
	m.detailSearchInput.Blur()
	m.detailSearchInput.SetValue("")
	m.detailSearchQuery = ""
	m.detailSearchMatches = nil
	m.detailSearchPrevQuery = ""
	m.detailSearchPrevCursor = 0
	m.detailSearchAnchorCursor = 0
	m.detailSearchPendingJump = false
}

func (m *AppModel) startDetailSearch() tea.Cmd {
	m.detailSearchPrevQuery = m.detailSearchQuery
	m.detailSearchPrevCursor = m.detailCursor
	m.detailSearchAnchorCursor = m.detailCursor
	m.detailSearchPendingJump = false
	m.pendingLineSync = pendingLineSync{}
	m.isDetailSearching = true
	m.detailSearchQuery = ""
	m.syncDetailSearchInputWidth()
	m.detailSearchInput.SetValue("")
	m.detailSearchInput.Focus()
	m.refreshDetailViewport(false)
	return textinput.Blink
}

func (m *AppModel) jumpDetailSearchMatch(dir int) tea.Cmd {
	if m.detailSearchQuery == "" || len(m.detailSearchMatches) == 0 {
		return nil
	}
	m.detailSearchPendingJump = false
	var target int
	if dir >= 0 {
		target = m.detailSearchMatches[0]
		for _, idx := range m.detailSearchMatches {
			if idx > m.detailCursor {
				target = idx
				break
			}
		}
	} else {
		target = m.detailSearchMatches[len(m.detailSearchMatches)-1]
		for i := len(m.detailSearchMatches) - 1; i >= 0; i-- {
			if m.detailSearchMatches[i] < m.detailCursor {
				target = m.detailSearchMatches[i]
				break
			}
		}
	}
	return m.setDetailCursor(target)
}

func (m *AppModel) applyPendingDetailSearchJump() tea.Cmd {
	if !m.detailSearchPendingJump || m.isDetailSearching {
		return nil
	}
	m.detailSearchPendingJump = false
	if m.detailSearchQuery == "" || len(m.detailSearchMatches) == 0 {
		return nil
	}
	return m.setDetailCursor(m.detailSearchMatches[0])
}

func (m *AppModel) detailSearchStatusBadge() string {
	return m.detailSearchStatusBadgeFor(m.detailSearchQuery, m.detailSearchMatches, m.detailCursor, m.isDetailSearching)
}
