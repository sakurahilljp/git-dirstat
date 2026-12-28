package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func makeCommitListSampleEntries() []model.LogEntry {
	base := time.Date(2026, 2, 10, 15, 30, 0, 0, time.UTC)
	return []model.LogEntry{
		{
			Hash:         "aaaa111111111111111111111111111111111111",
			ShortHash:    "aaaa111",
			AuthorName:   "Alice Dev",
			AuthorEmail:  "alice@example.org",
			Date:         base,
			Subject:      "feat: add commit list mode",
			Message:      "feat: add commit list mode\n\nBody keyword: zeppelin.\nSecond line of message.",
			FilesChanged: 3,
			Added:        42,
			Deleted:      7,
			StatsLoaded:  true,
			IsMerge:      false,
		},
		{
			Hash:         "bbbb222222222222222222222222222222222222",
			ShortHash:    "bbbb222",
			AuthorName:   "Bob Merge",
			AuthorEmail:  "bob@example.org",
			Date:         base.Add(-24 * time.Hour),
			Subject:      "Merge branch 'feature/ui'",
			Message:      "Merge branch 'feature/ui'\n\nMerged cleanly.",
			FilesChanged: 0,
			Added:        0,
			Deleted:      0,
			StatsLoaded:  false,
			IsMerge:      true,
		},
		{
			Hash:         "cccc333333333333333333333333333333333333",
			ShortHash:    "cccc333",
			AuthorName:   "Carol Writer",
			AuthorEmail:  "carol-special@domain.io",
			Date:         base.Add(-48 * time.Hour),
			Subject:      "docs: update readme",
			Message:      "docs: update readme\n\nClarify usage.",
			FilesChanged: 1,
			Added:        10,
			Deleted:      2,
			StatsLoaded:  true,
			IsMerge:      false,
		},
	}
}

func makeManyCommitListEntries(count int) []model.LogEntry {
	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	entries := make([]model.LogEntry, 0, count)
	for i := 0; i < count; i++ {
		hash := fmt.Sprintf("%040x", i+1)
		var body strings.Builder
		fmt.Fprintf(&body, "commit %02d subject line\n", i)
		for line := 1; line <= 25; line++ {
			fmt.Fprintf(&body, "\nDetail paragraph line %02d for commit %02d", line, i)
		}
		entries = append(entries, model.LogEntry{
			Hash:         hash,
			ShortHash:    hash[:7],
			AuthorName:   fmt.Sprintf("Dev %02d", i),
			AuthorEmail:  fmt.Sprintf("dev%02d@example.com", i),
			Date:         base.Add(-time.Duration(i) * time.Hour),
			Subject:      fmt.Sprintf("commit %02d subject line", i),
			Message:      body.String(),
			FilesChanged: 2,
			Added:        i + 1,
			Deleted:      i % 5,
			StatsLoaded:  true,
			IsMerge:      i%5 == 0,
		})
	}
	return entries
}

func newCommitListTestApp(
	noColor bool,
	width, height int,
	logLoader func(context.Context, string, bool, bool) (model.PathLog, error),
	filesLoader func(context.Context, string) (model.CommitFilesReport, error),
) *AppModel {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:           noColor,
		LogLoader:         logLoader,
		CommitFilesLoader: filesLoader,
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return app
}

func drainCmd(app *AppModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			drainCmd(app, sub)
		}
		return
	}
	_, next := app.Update(msg)
	if next != nil {
		drainCmd(app, next)
	}
}

func assertLinesWithinWidth(t *testing.T, label, view string, width int) {
	t.Helper()
	for i, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > width {
			t.Errorf("%s: line %d width=%d exceeds %d: %q", label, i, w, width, stripANSI(line))
		}
	}
}

func TestCommitList_DisabledWithoutLogLoader(t *testing.T) {
	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := newCommitListTestApp(noColor, 180, 30, nil, nil)

			footer := stripANSI(app.renderFooter())
			if strings.Contains(footer, "[C] Commits") {
				t.Errorf("footer must hide [C] Commits when LogLoader is nil: %q", footer)
			}

			_, cmd := app.Update(keyRune('C'))
			if cmd != nil {
				t.Errorf("expected nil cmd when pressing C without LogLoader")
			}
			if app.leftMode != leftPaneTree {
				t.Errorf("expected leftMode=leftPaneTree, got %v", app.leftMode)
			}
		})
	}
}

func TestCommitList_LoadAndCacheReuse(t *testing.T) {
	entries := makeCommitListSampleEntries()
	var (
		logCalls     int
		gotPath      string
		gotIsDir     bool
		gotWithStats bool
	)

	app := newCommitListTestApp(
		true, 140, 30,
		func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			logCalls++
			gotPath = path
			gotIsDir = isDir
			gotWithStats = includeStats
			return model.PathLog{
				Path:     "",
				IsDir:    true,
				HasStats: true,
				Entries:  entries,
			}, nil
		},
		nil,
	)

	// Footer shows [C] Commits when LogLoader is configured.
	if f := app.renderFooter(); !strings.Contains(f, "[C] Commits") {
		t.Errorf("tree footer missing [C] Commits: %q", f)
	}

	// Open Commit List: starts loading.
	_, cmd := app.Update(keyRune('C'))
	if cmd == nil {
		t.Fatalf("expected load cmd on entering Commit List mode")
	}
	if app.leftMode != leftPaneCommits || app.focus != focusTree || !app.commitListLoading {
		t.Fatalf("unexpected state after C: mode=%v focus=%v loading=%v", app.leftMode, app.focus, app.commitListLoading)
	}
	loadingView := app.View()
	if !strings.Contains(loadingView, "Loading commits...") {
		t.Errorf("expected loading state text in view:\n%s", loadingView)
	}

	// Deliver log result.
	_, _ = app.Update(cmd())
	if logCalls != 1 {
		t.Fatalf("expected 1 LogLoader call, got %d", logCalls)
	}
	if gotPath != "." || !gotIsDir || !gotWithStats {
		t.Errorf("LogLoader args = (%q, %v, %v), want (\".\", true, true)", gotPath, gotIsDir, gotWithStats)
	}
	if !app.commitListLoaded || app.commitListLoading {
		t.Fatalf("expected loaded=true loading=false, got loaded=%v loading=%v", app.commitListLoaded, app.commitListLoading)
	}
	if cached, ok := app.logCache[commitListRootLogKey]; !ok || len(cached.log.Entries) != len(entries) {
		t.Fatalf("expected logCache populated for root key, got ok=%v len=%d", ok, len(cached.log.Entries))
	}

	// Exit with C and reopen: must reuse commitListLoaded without re-calling LogLoader.
	_, _ = app.Update(keyRune('C'))
	if app.leftMode != leftPaneTree {
		t.Fatalf("expected leftMode=leftPaneTree after exit C, got %v", app.leftMode)
	}
	_, reopenCmd := app.Update(keyRune('C'))
	if reopenCmd != nil {
		t.Errorf("expected nil cmd when reopening with CommitFilesLoader=nil, got non-nil")
	}
	if logCalls != 1 {
		t.Errorf("expected LogLoader still called once on reopen, got %d", logCalls)
	}

	// Fresh AppModel with pre-populated logCache reuses cache without calling LogLoader.
	var freshLogCalls, freshPreviewCalls int
	fresh := newCommitListTestApp(
		true, 140, 30,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			freshLogCalls++
			return model.PathLog{}, errors.New("should not be called")
		},
		func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			freshPreviewCalls++
			return makeDrillReport(hash, false, 1, false), nil
		},
	)
	fresh.logCache[commitListRootLogKey] = logCacheEntry{
		log: model.PathLog{Path: "", IsDir: true, HasStats: true, Entries: entries},
	}
	_, previewCmd := fresh.Update(keyRune('C'))
	if freshLogCalls != 0 {
		t.Errorf("expected 0 LogLoader calls with pre-populated logCache, got %d", freshLogCalls)
	}
	if !fresh.commitListLoaded || fresh.commitListLoading {
		t.Errorf("expected immediate loaded state from logCache")
	}
	if previewCmd == nil {
		t.Fatalf("expected preview load cmd for selected commit")
	}
	_, _ = fresh.Update(previewCmd())
	if freshPreviewCalls != 1 {
		t.Errorf("expected 1 CommitFilesLoader call, got %d", freshPreviewCalls)
	}
}

func TestCommitList_PreviewLoadCacheAndNilLoader(t *testing.T) {
	entries := makeCommitListSampleEntries()

	t.Run("nil CommitFilesLoader omits Changed Files and disables Enter", func(t *testing.T) {
		app := newCommitListTestApp(true, 140, 30, nil, nil)
		app.opts.LogLoader = func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true}, nil
		}
		drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

		view := app.View()
		if strings.Contains(view, "Changed Files") {
			t.Errorf("expected Changed Files omitted when CommitFilesLoader is nil:\n%s", view)
		}
		if strings.Contains(app.renderCommitListFooter(), "[Enter] Files") {
			t.Errorf("expected footer to omit [Enter] Files when CommitFilesLoader is nil")
		}

		// Enter from left pane is a safe no-op.
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || app.drill != nil {
			t.Errorf("expected no-op Enter in left pane without CommitFilesLoader")
		}

		// Enter from right pane is also a safe no-op.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || app.drill != nil {
			t.Errorf("expected no-op Enter in right pane without CommitFilesLoader")
		}
	})

	t.Run("preview populates and reuses commitDrillCache", func(t *testing.T) {
		var calls []string
		app := newCommitListTestApp(
			true, 180, 30,
			func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
				return model.PathLog{Entries: entries, HasStats: true}, nil
			},
			func(_ context.Context, hash string) (model.CommitFilesReport, error) {
				calls = append(calls, hash)
				return makeDrillReport(hash, hash == entries[1].Hash, 2, false), nil
			},
		)

		// Pre-populate commitDrillCache for the first commit to verify instant cache hit.
		app.commitDrillCache[entries[0].Hash] = commitDrillCacheEntry{
			report: makeDrillReport(entries[0].Hash, false, 1, false),
		}
		drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))
		if len(calls) != 0 {
			t.Fatalf("expected 0 preview calls for pre-cached commit, got %v", calls)
		}
		view := app.View()
		if !strings.Contains(view, "Changed Files (5)  [Enter] Browse diffs:") || !strings.Contains(view, "pkg/add.go") {
			t.Errorf("expected cached changed files in preview:\n%s", view)
		}

		// Move down to second commit -> triggers load and caches.
		_, cmd := app.Update(keyRune('j'))
		drainCmd(app, cmd)
		if len(calls) != 1 || calls[0] != entries[1].Hash {
			t.Fatalf("expected single preview call for %s, got %v", entries[1].Hash, calls)
		}
		if _, ok := app.commitDrillCache[entries[1].Hash]; !ok {
			t.Fatalf("expected commitDrillCache populated for %s", entries[1].Hash)
		}
		mergeView := app.View()
		if !strings.Contains(mergeView, "[Merge: 2 parents, diff vs 1st parent]") {
			t.Errorf("expected merge parent info from cached report:\n%s", mergeView)
		}

		// Move back to first and down to second -> zero additional calls.
		_, upCmd := app.Update(keyRune('k'))
		if upCmd != nil {
			t.Errorf("expected cache hit moving back to commit 0")
		}
		_, downCmd := app.Update(keyRune('j'))
		if downCmd != nil {
			t.Errorf("expected cache hit moving back to commit 1")
		}
		if len(calls) != 1 {
			t.Errorf("expected total 1 preview call after cache hits, got %v", calls)
		}
	})
}

func TestCommitList_EnterDrilldownAndRestore(t *testing.T) {
	entries := makeManyCommitListEntries(20)
	var filesCalls int
	app := newCommitListTestApp(
		true, 140, 20,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true}, nil
		},
		func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			filesCalls++
			return makeDrillReport(hash, false, 1, false), nil
		},
	)

	drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

	// Apply merge-only filter and a query matching several entries, then scroll down.
	_, _ = app.Update(keyRune('m')) // keeps entries 0, 5, 10, 15 (4 merge commits)
	_, _ = app.Update(keyRune('/'))
	drainCmd(app, typeRunes(app, "commit"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(app, mustCmd(t)(app.Update(keyRune('j'))))
	drainCmd(app, mustCmd(t)(app.Update(keyRune('j'))))

	wantCursor := app.commitListCursor
	wantScroll := app.commitListScroll
	wantFilter := app.commitListFilterQuery
	wantMerge := app.commitListMergeOnly
	wantHash := app.commitListFiltered[wantCursor].Hash
	if wantCursor != 2 || !wantMerge || wantFilter != "commit" {
		t.Fatalf("unexpected setup state: cursor=%d merge=%v filter=%q", wantCursor, wantMerge, wantFilter)
	}
	// Ensure preview is cached for the selected commit.
	callsBeforeEnter := filesCalls
	if _, ok := app.commitDrillCache[wantHash]; !ok {
		t.Fatalf("expected commit %s preview cached before Enter", wantHash)
	}

	// Enter drill-down from left pane: reuses commitDrillCache (no duplicate call).
	_, enterCmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(app, enterCmd)
	if app.drill == nil || app.drill.hash != wantHash {
		t.Fatalf("expected drill-down opened for %s, got %+v", wantHash, app.drill)
	}
	if filesCalls != callsBeforeEnter {
		t.Errorf("expected no duplicate CommitFilesLoader call on Enter from left pane: before=%d after=%d", callsBeforeEnter, filesCalls)
	}

	// Exit drill-down via Backspace -> restores Commit List state.
	_, exitCmd := app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	drainCmd(app, exitCmd)
	if app.drill != nil || app.leftMode != leftPaneCommits {
		t.Fatalf("expected drill=nil and leftMode=leftPaneCommits, got drill=%v mode=%v", app.drill, app.leftMode)
	}
	if app.commitListCursor != wantCursor || app.commitListScroll != wantScroll ||
		app.commitListFilterQuery != wantFilter || app.commitListMergeOnly != wantMerge {
		t.Errorf("state not preserved after Backspace: got (cur=%d scroll=%d filter=%q merge=%v), want (%d %d %q %v)",
			app.commitListCursor, app.commitListScroll, app.commitListFilterQuery, app.commitListMergeOnly,
			wantCursor, wantScroll, wantFilter, wantMerge)
	}

	// Enter drill-down from right pane and exit via Esc.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusDetail {
		t.Fatalf("expected focusDetail after Tab")
	}
	_, enterRightCmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drainCmd(app, enterRightCmd)
	if app.drill == nil || app.drill.hash != wantHash {
		t.Fatalf("expected drill-down opened from right pane for %s", wantHash)
	}
	if filesCalls != callsBeforeEnter {
		t.Errorf("expected no duplicate CommitFilesLoader call on Enter from right pane: before=%d after=%d", callsBeforeEnter, filesCalls)
	}
	_, escCmd := app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	drainCmd(app, escCmd)
	if app.drill != nil || app.leftMode != leftPaneCommits {
		t.Fatalf("expected restored Commit List mode after Esc from drill-down")
	}
	if app.commitListCursor != wantCursor || app.commitListScroll != wantScroll ||
		app.commitListFilterQuery != wantFilter || app.commitListMergeOnly != wantMerge {
		t.Errorf("state not preserved after Esc exit")
	}

	// Entering drill-down while preview load is in flight cancels the preview context.
	var previewCtx context.Context
	app2 := newCommitListTestApp(
		true, 140, 20,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries[:2], HasStats: true}, nil
		},
		func(ctx context.Context, hash string) (model.CommitFilesReport, error) {
			if previewCtx == nil {
				previewCtx = ctx
			}
			return makeDrillReport(hash, false, 1, false), nil
		},
	)
	_, openCmd := app2.Update(keyRune('C'))
	_, previewCmd := app2.Update(openCmd())
	if previewCmd == nil || !app2.commitListPreviewLoading {
		t.Fatalf("expected in-flight preview load")
	}
	// Trigger Enter before previewMsg is delivered, then execute previewCmd to capture canceled ctx.
	_, _ = app2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app2.commitListPreviewLoading {
		t.Errorf("expected commitListPreviewLoading cleared when entering drill-down")
	}
	msg := previewCmd()
	if previewCtx == nil || !errors.Is(previewCtx.Err(), context.Canceled) {
		t.Errorf("expected in-flight preview context canceled, got %v (msg=%T)", previewCtx, msg)
	}
}

func TestCommitList_NavigationLeftAndRightPanes(t *testing.T) {
	entries := makeManyCommitListEntries(25)
	app := newCommitListTestApp(
		true, 140, 18,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true}, nil
		},
		func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			return makeDrillReport(hash, false, 1, false), nil
		},
	)
	drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

	contentHeight, _, _, rightInnerWidth := app.paneDimensions()
	pageStep := contentHeight - 2
	halfStep := pageStep / 2
	if halfStep < 1 {
		halfStep = 1
	}

	// Left pane navigation and boundary clamping.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	_, _ = app.Update(keyRune('k'))
	if app.commitListCursor != 0 {
		t.Fatalf("expected cursor clamped at 0, got %d", app.commitListCursor)
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.commitListCursor != 1 {
		t.Fatalf("after Down: cursor=%d, want 1", app.commitListCursor)
	}
	_, _ = app.Update(keyRune('j'))
	if app.commitListCursor != 2 {
		t.Fatalf("after j: cursor=%d, want 2", app.commitListCursor)
	}
	_, _ = app.Update(keyRune('d'))
	if app.commitListCursor != 2+halfStep {
		t.Fatalf("after d: cursor=%d, want %d", app.commitListCursor, 2+halfStep)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if app.commitListCursor != min(2+2*halfStep, len(entries)-1) {
		t.Fatalf("after ctrl+d: cursor=%d", app.commitListCursor)
	}
	_, _ = app.Update(keyRune('u'))
	if app.commitListCursor != 2+halfStep {
		t.Fatalf("after u: cursor=%d, want %d", app.commitListCursor, 2+halfStep)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if app.commitListCursor != 2 {
		t.Fatalf("after ctrl+u: cursor=%d, want 2", app.commitListCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if app.commitListCursor != min(2+pageStep, len(entries)-1) {
		t.Fatalf("after pgdown: cursor=%d, want %d", app.commitListCursor, min(2+pageStep, len(entries)-1))
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if app.commitListCursor != 2 {
		t.Fatalf("after pgup: cursor=%d, want 2", app.commitListCursor)
	}
	_, _ = app.Update(keyRune('G'))
	if app.commitListCursor != len(entries)-1 {
		t.Fatalf("after G: cursor=%d, want %d", app.commitListCursor, len(entries)-1)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.commitListCursor != len(entries)-1 {
		t.Fatalf("expected cursor clamped at last entry, got %d", app.commitListCursor)
	}
	_, _ = app.Update(keyRune('g'))
	if app.commitListCursor != 0 || app.commitListScroll != 0 {
		t.Fatalf("after g: cursor=%d scroll=%d, want 0/0", app.commitListCursor, app.commitListScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if app.commitListCursor != len(entries)-1 {
		t.Fatalf("after end: cursor=%d, want %d", app.commitListCursor, len(entries)-1)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyHome})
	if app.commitListCursor != 0 {
		t.Fatalf("after home: cursor=%d, want 0", app.commitListCursor)
	}

	// Ensure current commit preview is loaded, then scroll right preview pane.
	drainCmd(app, app.ensureCommitListPreviewLoaded())
	previewLines := app.buildCommitListPreviewLines(rightInnerWidth)
	maxScroll := len(previewLines) - pageStep
	if maxScroll <= halfStep {
		t.Fatalf("test fixture needs scrollable preview (maxScroll=%d, halfStep=%d)", maxScroll, halfStep)
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusDetail {
		t.Fatalf("expected focusDetail after Tab")
	}
	_, _ = app.Update(keyRune('k'))
	if app.commitListDetailScroll != 0 {
		t.Fatalf("expected detail scroll clamped at 0, got %d", app.commitListDetailScroll)
	}
	_, _ = app.Update(keyRune('j'))
	if app.commitListDetailScroll != 1 {
		t.Fatalf("after detail j: scroll=%d, want 1", app.commitListDetailScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.commitListDetailScroll != 2 {
		t.Fatalf("after detail Down: scroll=%d, want 2", app.commitListDetailScroll)
	}
	_, _ = app.Update(keyRune('k'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.commitListDetailScroll != 0 {
		t.Fatalf("after detail k/Up: scroll=%d, want 0", app.commitListDetailScroll)
	}
	_, _ = app.Update(keyRune('d'))
	if app.commitListDetailScroll != halfStep {
		t.Fatalf("after detail d: scroll=%d, want %d", app.commitListDetailScroll, halfStep)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if app.commitListDetailScroll != min(2*halfStep, maxScroll) {
		t.Fatalf("after detail ctrl+d: scroll=%d", app.commitListDetailScroll)
	}
	_, _ = app.Update(keyRune('u'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	_, _ = app.Update(keyRune('g'))
	if app.commitListDetailScroll != 0 {
		t.Fatalf("after detail g: scroll=%d, want 0", app.commitListDetailScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if app.commitListDetailScroll != min(pageStep, maxScroll) {
		t.Fatalf("after detail pgdown: scroll=%d", app.commitListDetailScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if app.commitListDetailScroll != 0 {
		t.Fatalf("after detail pgup: scroll=%d, want 0", app.commitListDetailScroll)
	}
	_, _ = app.Update(keyRune('G'))
	if app.commitListDetailScroll != maxScroll {
		t.Fatalf("after detail G: scroll=%d, want %d", app.commitListDetailScroll, maxScroll)
	}
	_, _ = app.Update(keyRune('j'))
	if app.commitListDetailScroll != maxScroll {
		t.Fatalf("expected detail scroll clamped at maxScroll=%d, got %d", maxScroll, app.commitListDetailScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyHome})
	if app.commitListDetailScroll != 0 {
		t.Fatalf("after detail home: scroll=%d, want 0", app.commitListDetailScroll)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if app.commitListDetailScroll != maxScroll {
		t.Fatalf("after detail end: scroll=%d, want %d", app.commitListDetailScroll, maxScroll)
	}

	// Esc from right pane returns focus to left pane without exiting Commit List mode.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.focus != focusTree || app.leftMode != leftPaneCommits {
		t.Fatalf("expected focusTree in Commit List mode after detail Esc, got focus=%v mode=%v", app.focus, app.leftMode)
	}

	// Moving cursor in left pane resets commitListDetailScroll to 0.
	app.commitListDetailScroll = 5
	_, _ = app.Update(keyRune('j'))
	if app.commitListDetailScroll != 0 {
		t.Errorf("expected commitListDetailScroll reset to 0 on cursor move, got %d", app.commitListDetailScroll)
	}

	// Pressing C from right pane exits Commit List mode.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(keyRune('C'))
	if app.leftMode != leftPaneTree {
		t.Errorf("expected exit to leftPaneTree when pressing C in right pane")
	}
}

func TestCommitList_FilterAndThreeStepEsc(t *testing.T) {
	entries := makeCommitListSampleEntries()
	app := newCommitListTestApp(
		true, 140, 30,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true}, nil
		},
		nil,
	)
	drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

	// Case-insensitive filtering across hash, shortHash, authorName, authorEmail, subject, message.
	filterCases := []struct {
		name     string
		query    string
		wantHash string
	}{
		{name: "full hash", query: "CCCC333333333333", wantHash: entries[2].Hash},
		{name: "short hash", query: "BBBB222", wantHash: entries[1].Hash},
		{name: "author name", query: "ALICE DEV", wantHash: entries[0].Hash},
		{name: "author email", query: "CAROL-SPECIAL@DOMAIN.IO", wantHash: entries[2].Hash},
		{name: "subject", query: "FEATURE/UI", wantHash: entries[1].Hash},
		{name: "message body", query: "ZEPPELIN", wantHash: entries[0].Hash},
	}

	for _, tc := range filterCases {
		t.Run(tc.name, func(t *testing.T) {
			app.commitListFilterQuery = ""
			app.commitListFilterInput.SetValue("")
			app.rebuildCommitList()

			_, _ = app.Update(keyRune('/'))
			if !app.commitListIsFiltering {
				t.Fatalf("expected commitListIsFiltering=true")
			}
			inputFooter := app.renderCommitListFooter()
			if !strings.Contains(inputFooter, "[Enter/Esc] Done") {
				t.Errorf("expected input footer hint, got %q", inputFooter)
			}
			_ = typeRunes(app, tc.query)
			if len(app.commitListFiltered) != 1 || app.commitListFiltered[0].Hash != tc.wantHash {
				t.Fatalf("query %q matched %+v, want [%s]", tc.query, app.commitListFiltered, tc.wantHash)
			}
			// Enter exits input mode while preserving query.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if app.commitListIsFiltering || app.commitListFilterQuery != tc.query {
				t.Fatalf("expected filtering exited with query preserved: filtering=%v query=%q", app.commitListIsFiltering, app.commitListFilterQuery)
			}
		})
	}

	// Esc during input mode exits input mode while keeping typed query.
	app.commitListFilterQuery = ""
	app.commitListFilterInput.SetValue("")
	app.rebuildCommitList()
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(keyRune('/')) // '/' from detail pane moves focus to left pane
	if app.focus != focusTree || !app.commitListIsFiltering {
		t.Fatalf("expected '/' from detail pane to focus tree and start filtering")
	}
	_ = typeRunes(app, "merge")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.commitListIsFiltering || app.commitListFilterQuery != "merge" {
		t.Fatalf("expected Esc in input mode to blur and keep query, got filtering=%v query=%q", app.commitListIsFiltering, app.commitListFilterQuery)
	}

	// 3-step Esc: (1) clear filter -> (2) clear merge-only -> (3) exit to Tree.
	_, _ = app.Update(keyRune('m'))
	if !app.commitListMergeOnly || app.commitListFilterQuery != "merge" {
		t.Fatalf("expected both filter and merge-only active")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.commitListFilterQuery != "" || !app.commitListMergeOnly || app.leftMode != leftPaneCommits {
		t.Fatalf("Esc step 1 failed: filter=%q mergeOnly=%v mode=%v", app.commitListFilterQuery, app.commitListMergeOnly, app.leftMode)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.commitListMergeOnly || app.leftMode != leftPaneCommits {
		t.Fatalf("Esc step 2 failed: mergeOnly=%v mode=%v", app.commitListMergeOnly, app.leftMode)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.leftMode != leftPaneTree {
		t.Fatalf("Esc step 3 failed: mode=%v, want leftPaneTree", app.leftMode)
	}

	// Ctrl+C while in commit filter input cancels loads and quits.
	_, _ = app.Update(keyRune('C'))
	_, _ = app.Update(keyRune('/'))
	_, quitCmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if quitCmd == nil {
		t.Fatalf("expected tea.Quit cmd on Ctrl+C during filter input")
	}
	if _, ok := quitCmd().(tea.QuitMsg); !ok {
		t.Errorf("expected tea.QuitMsg, got %T", quitCmd())
	}
}

func TestCommitList_MergeOnlyBadgeEmptyAndUnloadedStats(t *testing.T) {
	entries := makeCommitListSampleEntries()
	app := newCommitListTestApp(
		true, 160, 30,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true, Truncated: true}, nil
		},
		nil,
	)
	drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

	view := app.View()
	if !strings.Contains(view, "[merge]") {
		t.Errorf("expected [merge] badge in commit list:\n%s", view)
	}
	if !strings.Contains(view, "... (showing latest 3 commits)") {
		t.Errorf("expected truncated commit list note:\n%s", view)
	}
	if f := app.renderCommitListFooter(); !strings.Contains(f, "Latest 3") {
		t.Errorf("expected Latest 3 in footer: %q", f)
	}

	// Entry 0 has StatsLoaded=true; verify stats appear in left and right panes.
	if !strings.Contains(view, "(+42 / -7)") || !strings.Contains(view, "Files: 3") {
		t.Errorf("expected loaded stats for commit 0:\n%s", view)
	}

	// Toggle merge-only from right pane: keeps only merge commit (entries[1]) which has StatsLoaded=false.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(keyRune('m'))
	if !app.commitListMergeOnly || len(app.commitListFiltered) != 1 || app.commitListFiltered[0].Hash != entries[1].Hash {
		t.Fatalf("expected only merge commit after 'm' from right pane, got %+v", app.commitListFiltered)
	}
	mergeView := app.View()
	if !strings.Contains(mergeView, "Commits (1/3) [Merges]") {
		t.Errorf("expected filtered merge title:\n%s", mergeView)
	}
	if !strings.Contains(mergeView, "Merges: only") || !strings.Contains(mergeView, "[m] Merges:on") {
		t.Errorf("expected merge-only footer status/hint:\n%s", mergeView)
	}
	if strings.Contains(mergeView, "+0 / -0") || strings.Contains(mergeView, "(+0 / -0)") || strings.Contains(mergeView, "Files: 0") {
		t.Errorf("StatsLoaded=false commit must omit (+0 / -0) and Files: 0:\n%s", mergeView)
	}
	if !strings.Contains(mergeView, "[Merge]") {
		t.Errorf("expected [Merge] tag in uncached merge commit preview:\n%s", mergeView)
	}

	// Empty filtered state.
	app.commitListFilterQuery = "definitely-no-match"
	app.rebuildCommitList()
	emptyFilterView := app.View()
	if !strings.Contains(emptyFilterView, "(No matching commits)") || !strings.Contains(emptyFilterView, "No commit selected") {
		t.Errorf("expected empty filtered state messages:\n%s", emptyFilterView)
	}

	// Empty log with custom message vs default fallback.
	emptyApp := newCommitListTestApp(
		true, 140, 30,
		func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: nil, Message: "No commits in this range for this path"}, nil
		},
		nil,
	)
	drainCmd(emptyApp, mustCmd(t)(emptyApp.Update(keyRune('C'))))
	if v := emptyApp.View(); !strings.Contains(v, "No commits in this range for this path") {
		t.Errorf("expected custom empty log message:\n%s", v)
	}
	emptyApp.commitListLog.Message = ""
	if v := emptyApp.View(); !strings.Contains(v, "(No commits found)") {
		t.Errorf("expected default empty log message:\n%s", v)
	}
}

func TestCommitList_LoadingAndErrorStates(t *testing.T) {
	t.Run("LogLoader error is rendered and cached", func(t *testing.T) {
		app := newCommitListTestApp(
			true, 140, 30,
			func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
				return model.PathLog{}, errors.New("git log boom")
			},
			nil,
		)
		drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))
		view := app.View()
		if !strings.Contains(view, "Failed to load commits: git log boom") || !strings.Contains(view, "Unable to load commits") {
			t.Errorf("expected log error rendered in both panes:\n%s", view)
		}
		if entry, ok := app.logCache[commitListRootLogKey]; !ok || entry.err == nil {
			t.Errorf("expected log error cached in logCache")
		}
	})

	t.Run("CommitFilesLoader loading, error, truncated note, and empty tree", func(t *testing.T) {
		entries := makeCommitListSampleEntries()
		app := newCommitListTestApp(
			true, 140, 30,
			func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
				return model.PathLog{Entries: entries, HasStats: true}, nil
			},
			func(_ context.Context, hash string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{}, errors.New("preview boom")
			},
		)

		// Stop before delivering preview cmd to assert loading state.
		_, openCmd := app.Update(keyRune('C'))
		_, previewCmd := app.Update(openCmd())
		if previewCmd == nil {
			t.Fatalf("expected preview cmd")
		}
		if v := app.View(); !strings.Contains(v, "Loading changed files...") {
			t.Errorf("expected preview loading state:\n%s", v)
		}

		// Deliver preview error.
		_, _ = app.Update(previewCmd())
		if v := app.View(); !strings.Contains(v, "Failed to load changed files: preview boom") {
			t.Errorf("expected preview error rendered:\n%s", v)
		}
		if entry, ok := app.commitDrillCache[entries[0].Hash]; !ok || entry.err == nil {
			t.Errorf("expected preview error cached in commitDrillCache")
		}

		// Truncated report with message and empty tree.
		app.commitDrillCache[entries[0].Hash] = commitDrillCacheEntry{
			report: model.CommitFilesReport{
				Commit:    model.CommitInfo{Hash: entries[0].Hash},
				Truncated: true,
				Message:   "Showing first 500 files",
				Tree:      &model.TreeReport{Root: &model.TreeNode{Name: ".", IsDir: true}},
			},
		}
		v := app.View()
		if !strings.Contains(v, "Note: Showing first 500 files") || !strings.Contains(v, "Changed Files: (none)") {
			t.Errorf("expected truncation note and empty changed files message:\n%s", v)
		}
	})
}

func TestCommitList_CanceledAndStaleSequenceGuards(t *testing.T) {
	entries := makeCommitListSampleEntries()

	t.Run("commitListLoadedMsg canceled does not cache or mark loaded", func(t *testing.T) {
		for _, cancelErr := range []error{context.Canceled, context.DeadlineExceeded} {
			app := newCommitListTestApp(true, 140, 30, nil, nil)
			app.leftMode = leftPaneCommits
			app.commitListLoading = true
			app.commitListLoadSeq = 3

			cmd := app.handleCommitListLoaded(commitListLoadedMsg{
				seq: 3,
				log: model.PathLog{Entries: entries},
				err: cancelErr,
			})
			if cmd != nil {
				t.Errorf("expected nil cmd on %v", cancelErr)
			}
			if app.commitListLoading || app.commitListLoaded {
				t.Errorf("expected loading=false loaded=false on %v, got loading=%v loaded=%v",
					cancelErr, app.commitListLoading, app.commitListLoaded)
			}
			if _, ok := app.logCache[commitListRootLogKey]; ok {
				t.Errorf("canceled result must not populate logCache for %v", cancelErr)
			}
		}
	})

	t.Run("commitListLoadedMsg stale seq caches without clobbering active load", func(t *testing.T) {
		app := newCommitListTestApp(true, 140, 30, nil, nil)
		app.leftMode = leftPaneCommits
		app.commitListLoading = true
		app.commitListLoadSeq = 5

		cmd := app.handleCommitListLoaded(commitListLoadedMsg{
			seq: 4,
			log: model.PathLog{Entries: entries, HasStats: true},
		})
		if cmd != nil {
			t.Errorf("expected nil cmd for stale seq")
		}
		if !app.commitListLoading || app.commitListLoaded {
			t.Errorf("stale msg must not mutate active loading/loaded state")
		}
		if cached, ok := app.logCache[commitListRootLogKey]; !ok || len(cached.log.Entries) != len(entries) {
			t.Errorf("expected non-canceled stale msg cached in logCache")
		}
	})

	t.Run("commitListLoadedMsg after exit marks loaded without starting preview", func(t *testing.T) {
		app := newCommitListTestApp(
			true, 140, 30,
			nil,
			func(_ context.Context, hash string) (model.CommitFilesReport, error) {
				t.Fatalf("unexpected preview call while in tree mode for %s", hash)
				return model.CommitFilesReport{}, nil
			},
		)
		app.leftMode = leftPaneTree
		app.commitListLoading = true
		app.commitListLoadSeq = 2

		cmd := app.handleCommitListLoaded(commitListLoadedMsg{
			seq: 2,
			log: model.PathLog{Entries: entries, HasStats: true},
		})
		if cmd != nil || !app.commitListLoaded || app.commitListLoading {
			t.Errorf("expected cmd=nil loaded=true loading=false, got cmd=%v loaded=%v loading=%v", cmd, app.commitListLoaded, app.commitListLoading)
		}
	})

	t.Run("commitListPreviewLoadedMsg canceled does not cache", func(t *testing.T) {
		for _, cancelErr := range []error{context.Canceled, context.DeadlineExceeded} {
			app := newCommitListTestApp(true, 140, 30, nil, nil)
			app.commitListPreviewLoading = true
			app.commitListPreviewSeq = 7
			app.commitListPreviewHash = entries[0].Hash

			_ = app.handleCommitListPreviewLoaded(commitListPreviewLoadedMsg{
				seq:  7,
				hash: entries[0].Hash,
				err:  cancelErr,
			})
			if app.commitListPreviewLoading || app.commitListPreviewHash != "" {
				t.Errorf("expected preview loading cleared on %v", cancelErr)
			}
			if _, ok := app.commitDrillCache[entries[0].Hash]; ok {
				t.Errorf("canceled preview must not populate commitDrillCache for %v", cancelErr)
			}
		}
	})

	t.Run("commitListPreviewLoadedMsg stale seq or hash mismatch preserves active load", func(t *testing.T) {
		app := newCommitListTestApp(true, 140, 30, nil, nil)
		app.commitListPreviewLoading = true
		app.commitListPreviewSeq = 10
		app.commitListPreviewHash = entries[1].Hash

		// Stale seq.
		_ = app.handleCommitListPreviewLoaded(commitListPreviewLoadedMsg{
			seq:    9,
			hash:   entries[0].Hash,
			report: makeDrillReport(entries[0].Hash, false, 1, false),
		})
		if !app.commitListPreviewLoading || app.commitListPreviewHash != entries[1].Hash {
			t.Errorf("stale seq cleared active preview load")
		}
		if _, ok := app.commitDrillCache[entries[0].Hash]; !ok {
			t.Errorf("expected non-canceled stale preview cached")
		}

		// Matching seq, mismatched hash.
		_ = app.handleCommitListPreviewLoaded(commitListPreviewLoadedMsg{
			seq:    10,
			hash:   entries[2].Hash,
			report: makeDrillReport(entries[2].Hash, false, 1, false),
		})
		if !app.commitListPreviewLoading || app.commitListPreviewHash != entries[1].Hash {
			t.Errorf("hash mismatch cleared active preview load")
		}
		if _, ok := app.commitDrillCache[entries[2].Hash]; !ok {
			t.Errorf("expected non-canceled mismatched preview cached")
		}
	})
}

func TestCommitList_LayoutModesColorsSanitizationAndWidthBounds(t *testing.T) {
	dirtyEntries := []model.LogEntry{
		{
			Hash:         "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef",
			ShortHash:    "", // verify shortDisplayHash fallback
			AuthorName:   "Ev\x1b[31mil\x1b[0m\x1b]0;title\x07",
			AuthorEmail:  "evil\x1b[32m@example.com\x1b[0m",
			Date:         time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC),
			Subject:      "\x1b[33mInjected subject\x1b[0m with wide 日本語 text",
			Message:      "\x1b[33mInjected subject\x1b[0m\n\nBody \x1b[35mANSI\x1b[0m\x1b]8;;https://bad\x07",
			FilesChanged: 1,
			Added:        9,
			Deleted:      3,
			StatsLoaded:  true,
		},
		{
			Hash:        "0123456789abcdef0123456789abcdef01234567",
			ShortHash:   "0123456",
			AuthorName:  "Plain",
			Date:        time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC),
			Subject:     "   ", // verify (no message) fallback
			StatsLoaded: false,
		},
	}

	dirtyReport := model.CommitFilesReport{
		Commit: model.CommitInfo{Hash: dirtyEntries[0].Hash},
		Tree: &model.TreeReport{
			Root: &model.TreeNode{
				Name:  ".",
				Path:  ".",
				IsDir: true,
				Children: []*model.TreeNode{
					{
						Name:    "evil.go",
						Path:    "pkg/\x1b[31mevil.go\x1b[0m",
						Added:   9,
						Deleted: 3,
						Status:  model.FileStatusModified,
					},
				},
			},
		},
	}

	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := newCommitListTestApp(
				noColor, 160, 30,
				func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
					return model.PathLog{Entries: dirtyEntries, HasStats: true}, nil
				},
				func(_ context.Context, hash string) (model.CommitFilesReport, error) {
					return dirtyReport, nil
				},
			)
			drainCmd(app, mustCmd(t)(app.Update(keyRune('C'))))

			// Verify fallbacks and ANSI sanitization.
			fullView := app.View()
			if noColor && ansiEscapePattern.MatchString(fullView) {
				t.Errorf("NoColor view contained ANSI escape sequences:\n%q", fullView)
			}
			plain := stripANSI(fullView)
			for _, want := range []string{"deadbee", "(no message)", "Injected subject", "evil.go"} {
				if !strings.Contains(plain, want) {
					t.Errorf("expected %q in rendered commit list view:\n%s", want, plain)
				}
			}

			// Pane width adjustment (<, >, =) in Commit List mode.
			_, _ = app.Update(keyRune('>'))
			if app.paneWidthOffset != paneWidthStep {
				t.Errorf("expected paneWidthOffset=%d, got %d", paneWidthStep, app.paneWidthOffset)
			}
			if !strings.Contains(stripANSI(app.renderCommitListFooter()), fmt.Sprintf("Width: %+d", paneWidthStep)) {
				t.Errorf("expected Width: +%d in footer", paneWidthStep)
			}
			_, _ = app.Update(keyRune('<'))
			_, _ = app.Update(keyRune('<'))
			if app.paneWidthOffset != -paneWidthStep {
				t.Errorf("expected paneWidthOffset=%d, got %d", -paneWidthStep, app.paneWidthOffset)
			}
			_, _ = app.Update(keyRune('='))
			if app.paneWidthOffset != 0 {
				t.Errorf("expected paneWidthOffset reset to 0, got %d", app.paneWidthOffset)
			}

			// Width overflow checks across single-pane (<80), standard 2-pane, and wide 2-pane (>=160).
			for _, width := range []int{60, 79, 80, 120, 160, 200} {
				_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: 28})
				view := app.View()
				assertLinesWithinWidth(t, fmt.Sprintf("noColor=%v_w=%d_left", noColor, width), view, width)

				if width < minTwoPaneWidth {
					if app.focus != focusTree {
						t.Errorf("width %d < %d must force focusTree", width, minTwoPaneWidth)
					}
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					if app.focus != focusTree {
						t.Errorf("Tab must be ignored at single-pane width %d", width)
					}
					if strings.Contains(stripANSI(view), "Commit Details") {
						t.Errorf("single-pane width %d should omit Commit Details pane", width)
					}
				} else {
					if !strings.Contains(stripANSI(view), "Commit Details") {
						t.Errorf("two-pane width %d should render Commit Details pane", width)
					}
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					if app.focus != focusDetail {
						t.Errorf("Tab should switch to focusDetail at width %d", width)
					}
					assertLinesWithinWidth(t, fmt.Sprintf("noColor=%v_w=%d_right", noColor, width), app.View(), width)
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					if app.focus != focusTree {
						t.Errorf("Tab should switch back to focusTree at width %d", width)
					}
				}

				// Also verify filter input mode stays within width.
				_, _ = app.Update(keyRune('/'))
				_ = typeRunes(app, "very-long-commit-filter-query-value")
				assertLinesWithinWidth(t, fmt.Sprintf("noColor=%v_w=%d_filter", noColor, width), app.View(), width)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
			}
		})
	}
}

func TestCommitList_SummaryModalOpensAndAuthorFilterExits(t *testing.T) {
	entries := makeCommitListSampleEntries()
	var previewCtx context.Context
	app := NewAppModel(makeSummaryTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, _ string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Entries: entries, HasStats: true}, nil
		},
		CommitFilesLoader: func(ctx context.Context, hash string) (model.CommitFilesReport, error) {
			previewCtx = ctx
			return makeDrillReport(hash, false, 1, false), nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return makeSampleRiskReport("last 90 days", 2), nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 35})

	// Enter Commit List mode, deliver commit list, leave preview load in flight.
	_, openCmd := app.Update(keyRune('C'))
	_, previewCmd := app.Update(openCmd())
	if previewCmd == nil || !app.commitListPreviewLoading {
		t.Fatalf("expected preview load in flight")
	}

	// Simulate active commit filter input closed before opening Summary modal,
	// and verify pressing S opens the Summary modal over Commit List mode.
	_, summaryCmd := app.Update(keyRune('S'))
	drainCmd(app, summaryCmd)
	if !app.showSummary {
		t.Fatalf("expected Summary modal opened from Commit List mode")
	}
	if app.leftMode != leftPaneCommits {
		t.Fatalf("opening Summary modal should keep leftMode=leftPaneCommits until author filter is chosen")
	}
	if v := app.View(); !strings.Contains(v, "Overview") || !strings.Contains(v, "Authors") {
		t.Errorf("expected Summary modal overlay rendered:\n%s", v)
	}

	// Switch to Authors tab and select the first author.
	_, _ = app.Update(keyRune('2'))
	_, selectCmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.showSummary {
		t.Errorf("expected Summary modal closed after selecting author filter")
	}
	if app.leftMode != leftPaneTree || app.focus != focusTree {
		t.Errorf("expected leftMode=leftPaneTree focus=focusTree after author filter, got mode=%v focus=%v", app.leftMode, app.focus)
	}
	if app.commitListPreviewLoading || app.commitListPreviewHash != "" || app.commitListIsFiltering {
		t.Errorf("expected preview load and filter flag cleared: loading=%v hash=%q filtering=%v",
			app.commitListPreviewLoading, app.commitListPreviewHash, app.commitListIsFiltering)
	}
	if app.authorFilterKey == "" {
		t.Errorf("expected authorFilterKey set after selecting author")
	}
	drainCmd(app, selectCmd)

	// Run the original previewCmd to confirm its context was canceled.
	_ = previewCmd()
	if previewCtx == nil || !errors.Is(previewCtx.Err(), context.Canceled) {
		t.Errorf("expected in-flight preview context canceled when switching via author filter, got %v", previewCtx)
	}
}

func TestCommitList_HelpModalDocumentsCAndM(t *testing.T) {
	app := newCommitListTestApp(true, 160, 45, nil, nil)
	_, _ = app.Update(keyRune('?'))
	view := app.View()
	for _, want := range []string{
		"C             Toggle Directory Tree ⇄ Commit List (left pane)",
		"m             Toggle merge-only filter (Commit List mode)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("help modal missing %q:\n%s", want, view)
		}
	}
}

func TestCommitList_CacheHitCancelsInFlightLoad(t *testing.T) {
	var loadCtx context.Context
	logData := model.PathLog{Path: "", IsDir: true, HasStats: true, Entries: makeCommitListSampleEntries()}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(ctx context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			loadCtx = ctx
			return logData, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})

	// 1. Start Commit List load (in-flight, not yet delivered).
	_, loadCmd := app.Update(keyRune('C'))
	if loadCmd == nil || !app.commitListLoading {
		t.Fatalf("expected commitListLoading=true and non-nil cmd")
	}

	// 2. Exit back to Tree while commitListLoad is still running.
	_, _ = app.Update(keyRune('C'))
	if app.leftMode != leftPaneTree || !app.commitListLoading {
		t.Fatalf("expected leftMode=leftPaneTree while background load still warming cache")
	}

	// 3. Simulate root Detailed Log populating logCache[commitListRootLogKey].
	app.logCache[commitListRootLogKey] = logCacheEntry{log: logData}

	// 4. Re-enter Commit List: should hit cache AND cancel the stale in-flight load.
	_, _ = app.Update(keyRune('C'))
	if app.commitListLoading {
		t.Errorf("expected commitListLoading=false on logCache hit")
	}
	if !app.commitListLoaded || len(app.commitListFiltered) != len(logData.Entries) {
		t.Errorf("expected cached entries rendered immediately, loaded=%v len=%d", app.commitListLoaded, len(app.commitListFiltered))
	}
	if view := app.View(); strings.Contains(view, "Loading commits...") {
		t.Errorf("expected UI not stuck on Loading commits...:\n%s", view)
	}
	_ = loadCmd()
	if loadCtx == nil || !errors.Is(loadCtx.Err(), context.Canceled) {
		t.Errorf("expected stale in-flight commit list load context canceled on cache hit, got %v", loadCtx)
	}
}

func TestCommitList_ExitRestartsUncachedCommitDetailLoad(t *testing.T) {
	commitHash := "1111111222222233333333444444445555555566"
	var commitLoads int
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "new", Blame: model.BlameLine{Hash: "1111111", FullHash: commitHash, AuthorName: "Alice"}},
				},
			}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			commitLoads++
			return model.CommitInfo{Hash: hash, ShortHash: "1111111", AuthorName: "Alice", Message: "feat: commit detail"}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: "", IsDir: true, HasStats: true, Entries: makeCommitListSampleEntries()}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})

	// Select a file node and warm diff + blame caches.
	diffCmd := moveToFilePath(t, app, "pkg/tree.go")
	drainCmd(app, diffCmd)
	_, blameCmd := app.Update(keyRune('b'))
	drainCmd(app, blameCmd)

	// Open Commit Detail panel (leaves commitLoad uncached for this test setup).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.showCommitDetail = true

	// Enter Commit List (cancels any view loads) then exit via C.
	_, enterCmd := app.Update(keyRune('C'))
	drainCmd(app, enterCmd)
	_, exitCmd := app.Update(keyRune('C'))
	if exitCmd == nil {
		t.Fatalf("expected exitCommitListMode to restart uncached CommitLoader when showCommitDetail=true")
	}
	drainCmd(app, exitCmd)
	if commitLoads == 0 {
		t.Errorf("expected CommitLoader invoked on returning from Commit List mode")
	}
	if _, ok := app.commitCache[commitHash]; !ok {
		t.Errorf("expected commitCache populated for %s after exit", commitHash)
	}
}

func mustCmd(t *testing.T) func(tea.Model, tea.Cmd) tea.Cmd {
	t.Helper()
	return func(_ tea.Model, cmd tea.Cmd) tea.Cmd {
		t.Helper()
		if cmd == nil {
			t.Fatalf("expected non-nil tea.Cmd")
		}
		return cmd
	}
}
