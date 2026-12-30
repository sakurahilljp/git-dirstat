package tui

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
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

func evaluateSignalOnlyFilter(root *model.TreeNode, baseMatches map[*model.TreeNode]bool, report *model.SignalReport) (map[*model.TreeNode]bool, int) {
	if root == nil {
		return baseMatches, 0
	}
	matches := make(map[*model.TreeNode]bool)
	seen := make(map[string]struct{})
	hidden := 0

	var walk func(n *model.TreeNode) bool
	walk = func(n *model.TreeNode) bool {
		if n == nil {
			return false
		}
		if !n.IsDir {
			baseOK := baseMatches == nil || baseMatches[n]
			key := model.NormalizeRiskFilePath(n.Path)
			sigOK := false
			if report != nil && key != "" {
				if c, ok := report.Files[key]; ok && c.Total > 0 {
					sigOK = true
				}
			}
			dedupKey := key
			if dedupKey == "" {
				dedupKey = n.Path
			}
			if _, dup := seen[dedupKey]; !dup {
				seen[dedupKey] = struct{}{}
				if baseOK && !sigOK {
					hidden++
				}
			}
			matched := baseOK && sigOK
			matches[n] = matched
			return matched
		}
		anyChild := false
		for _, ch := range n.Children {
			if walk(ch) {
				anyChild = true
			}
		}
		matches[n] = anyChild
		return anyChild
	}

	walk(root)
	return matches, hidden
}

func (m *AppModel) rebuildVisibleNodes() {
	m.visibleNodes = nil
	if m.report == nil || m.report.Root == nil {
		m.thresholdHiddenFiles = 0
		m.signalHiddenFiles = 0
		return
	}

	authorActive := m.authorFilterKey != ""
	signalOnlyActive := m.isSignalOnly() && m.signalLoaded && m.signalErr == nil
	baseFilterActive := m.filterQuery != "" || authorActive || m.threshold != thresholdOff
	filterActive := baseFilterActive || signalOnlyActive

	var matches map[*model.TreeNode]bool
	if !baseFilterActive {
		m.thresholdHiddenFiles = 0
	} else {
		var touched map[string]struct{}
		if authorActive {
			touched = m.activeAuthorTouchedFiles()
		}
		totalChanges := reportTotalChanges(m.report)
		matches, m.thresholdHiddenFiles = evaluateTreeFilters(m.report.Root, m.filterQuery, authorActive, touched, m.threshold, totalChanges)
	}
	if signalOnlyActive {
		matches, m.signalHiddenFiles = evaluateSignalOnlyFilter(m.report.Root, matches, m.signalReport)
	} else {
		m.signalHiddenFiles = 0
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
		if m.filterQuery != "" || authorActive || signalOnlyActive {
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
	m.adjustScroll()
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
	maxOffset := len(m.visibleNodes) - visibleRows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.scrollOffset > maxOffset {
		m.scrollOffset = maxOffset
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
			if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortFiles:
			if a.Files != b.Files {
				cmp = a.Files > b.Files
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortDeleted:
			if a.Deleted != b.Deleted {
				cmp = a.Deleted > b.Deleted
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortNet:
			if a.Net != b.Net {
				cmp = a.Net > b.Net
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortPercent:
			aChanges := a.Added + a.Deleted
			bChanges := b.Added + b.Deleted
			if aChanges != bChanges {
				cmp = aChanges > bChanges
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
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
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortCommits:
			ra, rb := getRisk(a), getRisk(b)
			if ra.Commits != rb.Commits {
				cmp = ra.Commits > rb.Commits
			} else if ra.Authors != rb.Authors {
				cmp = ra.Authors > rb.Authors
			} else if ra.Score != rb.Score {
				cmp = ra.Score > rb.Score
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		case model.SortAdded:
			fallthrough
		default:
			if a.Added != b.Added {
				cmp = a.Added > b.Added
			} else if a.Name != b.Name {
				cmp = a.Name < b.Name
			} else {
				return false
			}
		}
		if reverse {
			return !cmp
		}
		return cmp
	})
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
