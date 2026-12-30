package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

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
		m.activeDiffSignals = model.SignalCounts{}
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
			m.activeDiffSignals = model.SignalCounts{}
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
			m.activeDiffSignals = model.SignalCounts{}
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
	m.invalidateDiffLoad()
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
	m.activeDiffSignals = model.SignalCounts{}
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
