package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type riskDisplayMode int

const (
	riskModeOff riskDisplayMode = iota
	riskModeBadge
	riskModeFull
)

type riskLoadedMsg struct {
	report model.RiskReport
	err    error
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
						Path:     n.Path,
						Added:    n.Added,
						Deleted:  n.Deleted,
						IsBinary: n.IsBinary,
						Status:   n.Status,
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
			} else if diffs[i].Path != diffs[j].Path {
				cmp = diffs[i].Path < diffs[j].Path
			} else {
				return false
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
			} else if diffs[i].Path != diffs[j].Path {
				cmp = diffs[i].Path < diffs[j].Path
			} else {
				return false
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

	tailSegs := make([]styledSegment, 0, 9)
	if badgeSegs := m.statusBadgeSegments(f.Status, f.IsBinary, rowHighlightNone); len(badgeSegs) > 0 {
		tailSegs = append(tailSegs, badgeSegs...)
		tailSegs = append(tailSegs, styledSegment{text: " "})
	}
	tailSegs = append(tailSegs, styledSegment{text: displayPath + " ("})
	tailSegs = append(tailSegs, m.diffStatSegments(f.Added, f.Deleted, " / ", lipgloss.Style{})...)
	closeText := ")"
	if r.Commits > 0 || r.Authors > 0 || r.FixCommits > 0 || r.RevertCommits > 0 {
		churn := "  " + formatCommitAuthorCounts(r.Commits, r.Authors)
		if fr := formatFixRevertSummary(r.FixCommits, r.RevertCommits); fr != "" {
			churn += " · " + fr
		}
		closeText += churn
	}
	tailSegs = append(tailSegs, styledSegment{text: closeText})

	if width <= prefixWidth {
		if badge != "" {
			return m.styled(m.styleForRiskLevel(r.Level), truncateToWidth(badge, width))
		}
		return truncateToWidth(prefixRendered, width)
	}
	return prefixRendered + renderTruncatedSegments(tailSegs, width-prefixWidth, m.opts.NoColor)
}
