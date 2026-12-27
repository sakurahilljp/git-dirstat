package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func makeSummaryTreeReport() *model.TreeReport {
	return &model.TreeReport{
		Target: "my-repo",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Files:    6,
			Added:    120,
			Deleted:  40,
			Net:      80,
			Percent:  100,
			Depth:    0,
			Expanded: true,
			Children: []*model.TreeNode{
				{
					Name:     "pkg/",
					Path:     "pkg/",
					IsDir:    true,
					Files:    3,
					Added:    90,
					Deleted:  25,
					Net:      65,
					Percent:  71.9,
					Depth:    1,
					Expanded: false, // intentionally collapsed to verify auto-expand on author filter
					Children: []*model.TreeNode{
						{
							Name:     "tui/",
							Path:     "pkg/tui/",
							IsDir:    true,
							Files:    2,
							Added:    60,
							Deleted:  15,
							Net:      45,
							Percent:  46.9,
							Depth:    2,
							Expanded: false,
							Children: []*model.TreeNode{
								{Name: "app.go", Path: "pkg/tui/app.go", Files: 1, Added: 40, Deleted: 10, Net: 30, Depth: 3, Status: model.FileStatusModified},
								{Name: "app_test.go", Path: "pkg/tui/app_test.go", Files: 1, Added: 20, Deleted: 5, Net: 15, Depth: 3, Status: model.FileStatusAdded},
							},
						},
						{Name: "core.go", Path: "pkg/core.go", Files: 1, Added: 30, Deleted: 10, Net: 20, Depth: 2, Status: model.FileStatusDeleted},
					},
				},
				{
					Name:     "assets/",
					Path:     "assets/",
					IsDir:    true,
					Files:    1,
					Added:    0,
					Deleted:  0,
					Net:      0,
					Depth:    1,
					Expanded: false,
					Children: []*model.TreeNode{
						{Name: "logo.png", Path: "assets/logo.png", Files: 1, Added: 0, Deleted: 0, Depth: 2, Status: model.FileStatusModified, IsBinary: true},
					},
				},
				{Name: "README.md", Path: "README.md", Files: 1, Added: 15, Deleted: 5, Net: 10, Depth: 1, Status: model.FileStatusModified},
				{Name: "go.mod", Path: "go.mod", Files: 1, Added: 15, Deleted: 10, Net: 5, Depth: 1, Status: model.FileStatusUnknown},
			},
		},
	}
}

func makeSampleRiskReport(windowLabel string, authorCount int) model.RiskReport {
	authors := make([]model.AuthorSummary, 0, authorCount)
	for i := 0; i < authorCount; i++ {
		name := fmt.Sprintf("Author %02d", i+1)
		key := fmt.Sprintf("author%02d@example.com", i+1)
		touched := map[string]struct{}{
			"pkg/tui/app.go": {},
		}
		topDirs := []string{"pkg/tui/", "(root)"}
		fixC, revC := 0, 0
		if i == 0 {
			name = "Alice"
			key = "alice@example.com"
			touched = map[string]struct{}{
				"pkg/tui/app.go":      {},
				"pkg/tui/app_test.go": {},
				"README.md":           {},
			}
			fixC = 2
			revC = 1
		} else if i == 1 {
			name = "Bob"
			key = "bob@example.com"
			touched = map[string]struct{}{
				"pkg/core.go": {},
				"go.mod":      {},
			}
			topDirs = []string{"pkg/", "(root)"}
			fixC = 1
		}
		authors = append(authors, model.AuthorSummary{
			Key:           key,
			Name:          name,
			Email:         key,
			Commits:       authorCount + 10 - i,
			Files:         len(touched),
			FixCommits:    fixC,
			RevertCommits: revC,
			TopDirs:       topDirs,
			TouchedFiles:  touched,
		})
	}
	return model.RiskReport{
		Files: map[string]model.NodeRisk{
			"pkg/tui/app.go":      {Level: model.RiskHigh, Score: 8},
			"pkg/tui/app_test.go": {Level: model.RiskMedium, Score: 4},
			"pkg/core.go":         {Level: model.RiskHigh, Score: 6},
			"README.md":           {Level: model.RiskLow, Score: 1},
		},
		Authors:         authors,
		WindowLabel:     windowLabel,
		AnalyzedCommits: 42,
	}
}

func extractModalBounds(t *testing.T, plainView string) (rows []string, maxWidth int) {
	t.Helper()
	for _, line := range strings.Split(plainView, "\n") {
		if strings.ContainsRune(line, '╔') || strings.ContainsRune(line, '║') || strings.ContainsRune(line, '╚') {
			trimmed := strings.TrimSpace(line)
			rows = append(rows, trimmed)
			if w := lipgloss.Width(trimmed); w > maxWidth {
				maxWidth = w
			}
		}
	}
	if len(rows) == 0 {
		t.Fatalf("no double-bordered modal rows found in view:\n%s", plainView)
	}
	return rows, maxWidth
}

func assertSameModalOuterDimensions(t *testing.T, overviewView, authorsView string) {
	t.Helper()
	ovPlain := stripANSI(overviewView)
	auPlain := stripANSI(authorsView)

	ovRows, ovW := extractModalBounds(t, ovPlain)
	auRows, auW := extractModalBounds(t, auPlain)

	if len(ovRows) != len(auRows) {
		t.Errorf("modal line count differs: Overview=%d, Authors=%d", len(ovRows), len(auRows))
	}
	if ovW != auW {
		t.Errorf("modal outer width differs: Overview=%d, Authors=%d", ovW, auW)
	}
	for i, r := range ovRows {
		if w := lipgloss.Width(r); w != ovW {
			t.Errorf("Overview modal row %d width=%d, want uniform %d: %q", i, w, ovW, r)
		}
	}
	for i, r := range auRows {
		if w := lipgloss.Width(r); w != auW {
			t.Errorf("Authors modal row %d width=%d, want uniform %d: %q", i, w, auW, r)
		}
	}

	ovTotalLines := len(strings.Split(ovPlain, "\n"))
	auTotalLines := len(strings.Split(auPlain, "\n"))
	if ovTotalLines != auTotalLines {
		t.Errorf("full view line count differs: Overview=%d, Authors=%d", ovTotalLines, auTotalLines)
	}
}

func TestSummaryModal_OpenCloseTabSwitchAndMutualExclusion(t *testing.T) {
	report := makeSummaryTreeReport()
	app := NewAppModel(report, Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return makeSampleRiskReport("last 90d", 3), nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Press S to open summary on Overview tab.
	cmd := keyCmd(app, keyRune('S'))
	if !app.showSummary || app.summaryPage != summaryPageOverview {
		t.Fatalf("after S: showSummary=%v summaryPage=%d, want true, 0", app.showSummary, app.summaryPage)
	}
	execCmd(app, cmd)

	// Tab switching cycle: tab, shift+tab, right, left, l, h, 1, 2.
	switches := []struct {
		key  tea.KeyMsg
		want int
	}{
		{tea.KeyMsg{Type: tea.KeyTab}, summaryPageAuthors},
		{tea.KeyMsg{Type: tea.KeyTab}, summaryPageOverview},
		{tea.KeyMsg{Type: tea.KeyShiftTab}, summaryPageAuthors},
		{tea.KeyMsg{Type: tea.KeyRight}, summaryPageOverview},
		{tea.KeyMsg{Type: tea.KeyLeft}, summaryPageAuthors},
		{keyRune('l'), summaryPageOverview},
		{keyRune('h'), summaryPageAuthors},
		{keyRune('1'), summaryPageOverview},
		{keyRune('2'), summaryPageAuthors},
	}
	for _, sw := range switches {
		_, _ = app.Update(sw.key)
		if app.summaryPage != sw.want {
			t.Errorf("after %q: summaryPage=%d, want %d", sw.key.String(), app.summaryPage, sw.want)
		}
	}

	// Keys unrelated to Summary modal on Overview tab must not move tree cursor or cycle risk mode.
	_, _ = app.Update(keyRune('1'))
	prevCursor := app.cursor
	_, _ = app.Update(keyRune('j'))
	_, _ = app.Update(keyRune('c'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.cursor != prevCursor || app.riskMode != riskModeOff || !app.showSummary {
		t.Errorf("Overview ignored-keys violated: cursor=%d (want %d), riskMode=%v, showSummary=%v",
			app.cursor, prevCursor, app.riskMode, app.showSummary)
	}

	// Mutual exclusion: ? closes Summary & opens Help on page 0.
	_, _ = app.Update(keyRune('?'))
	if app.showSummary || !app.showHelp || app.helpPage != helpPageKeys {
		t.Fatalf("after ? while Summary open: showSummary=%v showHelp=%v helpPage=%d", app.showSummary, app.showHelp, app.helpPage)
	}
	// Help page 1 lists S shortcut.
	if !strings.Contains(app.View(), "Toggle release summary dashboard") {
		t.Errorf("expected Help Keybindings tab to document S shortcut")
	}

	// S closes Help & opens Summary on Overview tab.
	_, _ = app.Update(keyRune('S'))
	if !app.showSummary || app.showHelp || app.summaryPage != summaryPageOverview {
		t.Fatalf("after S while Help open: showSummary=%v showHelp=%v summaryPage=%d", app.showSummary, app.showHelp, app.summaryPage)
	}

	// S closes Summary.
	_, _ = app.Update(keyRune('S'))
	if app.showSummary {
		t.Fatalf("expected second S to close Summary")
	}

	// Esc closes Summary without clearing active author filter or path filter.
	app.authorFilterKey = "alice@example.com"
	app.authorFilterName = "Alice"
	app.filterQuery = "app"
	_, _ = app.Update(keyRune('S'))
	if !app.showSummary {
		t.Fatalf("expected S to reopen Summary")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.showSummary {
		t.Errorf("expected Esc to close Summary")
	}
	if app.authorFilterKey != "alice@example.com" || app.filterQuery != "app" {
		t.Errorf("Esc closing Summary should preserve filters, got author=%q query=%q", app.authorFilterKey, app.filterQuery)
	}
}

func TestSummaryModal_BlockedInFilterSearchAndDrill(t *testing.T) {
	t.Run("blocked_in_tree_filter", func(t *testing.T) {
		app := NewAppModel(makeSummaryTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_, _ = app.Update(keyRune('/'))
		if !app.isFiltering {
			t.Fatalf("expected isFiltering=true")
		}
		_, _ = app.Update(keyRune('S'))
		if app.showSummary {
			t.Errorf("S must not open Summary while tree filtering")
		}
		if app.filterQuery != "S" || app.filterInput.Value() != "S" {
			t.Errorf("filterQuery=%q input=%q, want S", app.filterQuery, app.filterInput.Value())
		}
	})

	t.Run("blocked_in_detail_search", func(t *testing.T) {
		app := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+Some line\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		// Expand pkg/ and pkg/tui/ and select pkg/tui/app.go (or focus detail directly).
		app.report.Root.Children[0].Expanded = true
		app.report.Root.Children[0].Children[0].Expanded = true
		app.rebuildVisibleNodes()
		for i, fn := range app.visibleNodes {
			if fn.node != nil && fn.node.Path == "pkg/tui/app.go" {
				app.cursor = i
				break
			}
		}
		execCmd(app, app.onSelectionChanged())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.focus != focusDetail {
			t.Fatalf("expected focusDetail")
		}
		_, _ = app.Update(keyRune('/'))
		if !app.isDetailSearching {
			t.Fatalf("expected isDetailSearching=true")
		}
		_, _ = app.Update(keyRune('S'))
		if app.showSummary {
			t.Errorf("S must not open Summary while detail searching")
		}
		if app.detailSearchQuery != "S" || app.detailSearchInput.Value() != "S" {
			t.Errorf("detailSearchQuery=%q input=%q, want S", app.detailSearchQuery, app.detailSearchInput.Value())
		}
	})

	t.Run("blocked_in_commit_drill", func(t *testing.T) {
		app := NewAppModel(makeSummaryTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		rep := makeDrillReport(strings.Repeat("a", 40), false, 1, false)
		app.drill = &commitDrillState{
			hash:   rep.Commit.Hash,
			report: &rep,
		}
		app.drill.rebuildVisibleNodes()

		_, _ = app.Update(keyRune('S'))
		if app.showSummary {
			t.Errorf("S must not open Summary while drill-down is active")
		}
		if cmd := app.toggleSummaryModal(); cmd != nil || app.showSummary {
			t.Errorf("toggleSummaryModal() during drill must return nil and stay closed")
		}
		// Even if showSummary were set directly, View() must not render the summary overlay while drill != nil.
		app.showSummary = true
		if strings.Contains(stripANSI(app.View()), "Release Summary Dashboard") {
			t.Errorf("View() must suppress Summary overlay while drill-down is active")
		}
	})
}

func TestSummaryModal_FixedOuterDimensionsAcrossTabsAndColorModes(t *testing.T) {
	setTrueColorProfile(t)

	for _, noColor := range []bool{false, true} {
		mode := "truecolor"
		if noColor {
			mode = "nocolor"
		}
		t.Run(mode, func(t *testing.T) {
			scenarios := []struct {
				name       string
				riskLoader func(context.Context) (model.RiskReport, error)
				loadErr    error
				loading    bool
			}{
				{
					name: "loaded_25_authors",
					riskLoader: func(_ context.Context) (model.RiskReport, error) {
						return makeSampleRiskReport("last 90d, 200 commits cap", 25), nil
					},
				},
				{
					name:    "loading",
					loading: true,
					riskLoader: func(_ context.Context) (model.RiskReport, error) {
						return model.RiskReport{}, nil
					},
				},
				{
					name:    "error",
					loadErr: errors.New("boom: failed to walk history with a very long error message that exceeds modal inner width"),
					riskLoader: func(_ context.Context) (model.RiskReport, error) {
						return model.RiskReport{}, nil
					},
				},
				{
					name:       "nil_loader",
					riskLoader: nil,
				},
			}

			for _, sc := range scenarios {
				t.Run(sc.name, func(t *testing.T) {
					app := NewAppModel(makeSummaryTreeReport(), Options{
						NoColor:    noColor,
						RangeLabel: "v1.0.0..v1.1.0",
						RiskLoader: sc.riskLoader,
					})
					_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
					cmd := keyCmd(app, keyRune('S'))
					if sc.loading {
						// Keep riskLoading == true without executing loader.
					} else if sc.loadErr != nil {
						_, _ = app.Update(riskLoadedMsg{err: sc.loadErr})
					} else {
						execCmd(app, cmd)
					}

					overviewView := app.View()
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					authorsView := app.View()

					assertSameModalOuterDimensions(t, overviewView, authorsView)
					if noColor {
						if strings.ContainsRune(overviewView, '\x1b') {
							t.Errorf("NoColor Overview view contains ESC byte")
						}
						if strings.ContainsRune(authorsView, '\x1b') {
							t.Errorf("NoColor Authors view contains ESC byte")
						}
					}
				})
			}
		})
	}
}

func TestSummaryModal_AsyncRiskLoaderSharingAndErrorStates(t *testing.T) {
	t.Run("shared_load_does_not_enable_risk_mode_and_reused_by_c", func(t *testing.T) {
		loadCalls := 0
		app := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return makeSampleRiskReport("last 90d", 2), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

		// First S triggers RiskLoader asynchronously without changing riskMode.
		cmd := keyCmd(app, keyRune('S'))
		if cmd == nil {
			t.Fatalf("expected S to start async RiskLoader")
		}
		if !app.riskLoading || app.riskMode != riskModeOff || app.isRiskActive() {
			t.Fatalf("during summary load: riskLoading=%v riskMode=%v isRiskActive=%v", app.riskLoading, app.riskMode, app.isRiskActive())
		}
		// Overview shows loading line while in-flight.
		if !strings.Contains(app.View(), "Analysis: loading author & risk history...") {
			t.Errorf("expected loading indicator on Overview tab")
		}
		// Closing & reopening while loading must not launch a second loader.
		_, _ = app.Update(keyRune('S'))
		if cmd2 := keyCmd(app, keyRune('S')); cmd2 != nil {
			t.Errorf("expected reopening S while riskLoading to return nil cmd")
		}

		// Deliver result.
		execCmd(app, cmd)
		if loadCalls != 1 {
			t.Fatalf("loadCalls=%d, want 1", loadCalls)
		}
		if app.riskLoading || !app.riskLoaded || app.riskReport == nil {
			t.Fatalf("after load: riskLoading=%v riskLoaded=%v riskReport=%v", app.riskLoading, app.riskLoaded, app.riskReport)
		}
		if app.riskMode != riskModeOff || app.isRiskActive() {
			t.Fatalf("loading via S must keep riskModeOff, got %v", app.riskMode)
		}

		// Overview now shows Risk summary line (2 HIGH, 1 MED, 2 Authors, 42 Commits).
		ov := app.View()
		wantRiskLine := "Risk: 2 HIGH · 1 MED  |  Authors: 2  |  Commits: 42 [last 90d]"
		if !strings.Contains(ov, wantRiskLine) {
			t.Errorf("Overview missing risk line %q:\n%s", wantRiskLine, ov)
		}

		// Close modal and press 'c': should flip riskModeBadge and reuse cached riskReport without reloading.
		_, _ = app.Update(keyRune('S'))
		cCmd := keyCmd(app, keyRune('c'))
		if cCmd != nil {
			t.Errorf("expected pressing c after Summary load to reuse cache (nil cmd)")
		}
		if app.riskMode != riskModeBadge || loadCalls != 1 {
			t.Errorf("after c: riskMode=%v loadCalls=%d, want riskModeBadge and 1", app.riskMode, loadCalls)
		}
	})

	t.Run("error_state_renders_cleanly_and_does_not_retry", func(t *testing.T) {
		loadCalls := 0
		app := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return model.RiskReport{}, errors.New("history corrupt")
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		cmd := keyCmd(app, keyRune('S'))
		execCmd(app, cmd)

		if loadCalls != 1 || !app.riskLoaded || app.riskErr == nil {
			t.Fatalf("unexpected state: loadCalls=%d riskLoaded=%v riskErr=%v", loadCalls, app.riskLoaded, app.riskErr)
		}
		ov := app.View()
		if strings.Contains(ov, "Risk:") || strings.Contains(ov, "Analysis: loading") {
			t.Errorf("Overview should omit risk/loading summary on error:\n%s", ov)
		}
		_, _ = app.Update(keyRune('2'))
		au := app.View()
		if !strings.Contains(au, "Failed to load authors: history corrupt") {
			t.Errorf("Authors tab missing error message:\n%s", au)
		}
		// Close and reopen: should not retry failed load.
		_, _ = app.Update(keyRune('S'))
		if cmd2 := keyCmd(app, keyRune('S')); cmd2 != nil {
			t.Errorf("expected failed load not to retry on reopen")
		}
	})

	t.Run("nil_risk_loader_state", func(t *testing.T) {
		app := NewAppModel(makeSummaryTreeReport(), Options{NoColor: true, RiskLoader: nil})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		cmd := keyCmd(app, keyRune('S'))
		if cmd != nil {
			t.Errorf("expected nil cmd when RiskLoader == nil")
		}
		ov := app.View()
		if strings.Contains(ov, "Risk:") || strings.Contains(ov, "Analysis:") {
			t.Errorf("Overview should omit risk summary when RiskLoader == nil:\n%s", ov)
		}
		_, _ = app.Update(keyRune('2'))
		au := app.View()
		if !strings.Contains(au, "Scope: unavailable") || !strings.Contains(au, "Author history is unavailable in this session.") {
			t.Errorf("Authors tab missing unavailable copy:\n%s", au)
		}
		// Enter on empty/unavailable author list is a safe no-op.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.authorFilterKey != "" || !app.showSummary {
			t.Errorf("Enter on unavailable Authors list should be a no-op")
		}
	})
}

func TestSummaryModal_OverviewContentAndInlineBar(t *testing.T) {
	t.Run("renderInlineBar_boundaries", func(t *testing.T) {
		tests := []struct {
			pct   float64
			width int
			want  string
		}{
			{50, 0, ""},
			{50, -3, ""},
			{-10, 10, "··········"},
			{0, 10, "··········"},
			{0.1, 10, "■·········"}, // min 1 filled when pct > 0
			{50, 10, "■■■■■·····"},
			{100, 10, "■■■■■■■■■■"},
			{150, 10, "■■■■■■■■■■"},
		}
		for _, tc := range tests {
			if got := renderInlineBar(tc.pct, tc.width); got != tc.want {
				t.Errorf("renderInlineBar(%v, %d) = %q, want %q", tc.pct, tc.width, got, tc.want)
			}
		}
	})

	t.Run("overview_fields_with_and_without_range", func(t *testing.T) {
		app := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor:    true,
			RangeLabel: "main..feat",
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_, _ = app.Update(keyRune('S'))
		view := app.View()

		for _, want := range []string{
			"Range: main..feat  |  Target: my-repo  |  Files: 6  +120 / -40 (Net: +80)",
			"Change Types:",
			"Added    (A)     1   16.7%",
			"Modified (M)     3   50.0%",
			"Deleted  (D)     1   16.7%",
			"Binary: 1  |  Unknown: 1",
			"Domain Balance (by changed lines):",
			"Code",
			"Tests",
			"Config/Infra",
			"Docs",
			"Other/Bin",
			"Top Directories:",
			"pkg/",
			"(root files)",
			"assets/",
		} {
			if !strings.Contains(view, want) {
				t.Errorf("Overview missing %q:\n%s", want, view)
			}
		}

		// Without RangeLabel or Unknown status, and empty report -> "(No changes)".
		emptyApp := NewAppModel(&model.TreeReport{
			Target: "empty-repo",
			Root:   &model.TreeNode{Name: ".", Path: ".", IsDir: true},
		}, Options{NoColor: true})
		_, _ = emptyApp.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_, _ = emptyApp.Update(keyRune('S'))
		ev := emptyApp.View()
		if strings.Contains(ev, "Range:") {
			t.Errorf("Overview should omit Range: when RangeLabel is empty:\n%s", ev)
		}
		if strings.Contains(ev, "Unknown:") {
			t.Errorf("Overview should omit Unknown: when count is 0:\n%s", ev)
		}
		if !strings.Contains(ev, "Target: empty-repo  |  Files: 0  +0 / -0 (Net: +0)") {
			t.Errorf("Overview empty totals mismatch:\n%s", ev)
		}
		if !strings.Contains(ev, "(No changes)") {
			t.Errorf("Overview missing (No changes) placeholder:\n%s", ev)
		}
	})
}

func TestSummaryModal_AuthorsScrollingAndClamp(t *testing.T) {
	app := NewAppModel(makeSummaryTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return makeSampleRiskReport("", 25), nil // comparison range (empty WindowLabel)
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	cmd := keyCmd(app, keyRune('S'))
	execCmd(app, cmd)
	_, _ = app.Update(keyRune('2'))

	// Comparison range scope text.
	_, bodyHeight := app.summaryModalDims()
	visible := app.summaryAuthorListVisibleRowsForTotal(bodyHeight, 25)
	initial := app.View()
	if !strings.Contains(initial, "Scope: Comparison range (42 non-merge commits)") {
		t.Errorf("Authors tab missing comparison range scope:\n%s", initial)
	}
	wantInitialIndicator := fmt.Sprintf("(1-%d of 25 authors)", visible)
	if !strings.Contains(initial, wantInitialIndicator) {
		t.Errorf("Authors tab missing initial scroll indicator %s:\n%s", wantInitialIndicator, initial)
	}

	// Up/k at top clamps to 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	_, _ = app.Update(keyRune('k'))
	if app.summaryAuthorCursor != 0 || app.summaryAuthorScroll != 0 {
		t.Errorf("expected clamp at top, got cursor=%d scroll=%d", app.summaryAuthorCursor, app.summaryAuthorScroll)
	}

	// Scroll down to last visible row on page 1:
	// Verify the active cursor row stays visible alongside the scroll indicator.
	for i := 0; i < visible-1; i++ {
		_, _ = app.Update(keyRune('j'))
	}
	if app.summaryAuthorCursor != visible-1 || app.summaryAuthorScroll != 0 {
		t.Fatalf("at bottom of page 1: cursor=%d scroll=%d, want %d, 0", app.summaryAuthorCursor, app.summaryAuthorScroll, visible-1)
	}
	page1Bottom := app.View()
	wantCursorLabel := fmt.Sprintf(">   Author %02d", visible)
	if !strings.Contains(page1Bottom, wantCursorLabel) {
		t.Errorf("selected author row at cursor==end-1 (%s) was hidden/overwritten by scroll indicator:\n%s", wantCursorLabel, page1Bottom)
	}

	// Scroll to bottom (25 authors -> maxScroll = 25-visible, last cursor=24).
	wantBottomScroll := 25 - visible
	for i := 0; i < 30; i++ {
		if i%2 == 0 {
			_, _ = app.Update(keyRune('j'))
		} else {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
		}
	}
	if app.summaryAuthorCursor != 24 || app.summaryAuthorScroll != wantBottomScroll {
		t.Errorf("expected bottom clamp cursor=24 scroll=%d, got cursor=%d scroll=%d", wantBottomScroll, app.summaryAuthorCursor, app.summaryAuthorScroll)
	}
	bottom := app.View()
	wantBottomIndicator := fmt.Sprintf("(%d-25 of 25 authors)", wantBottomScroll+1)
	if !strings.Contains(bottom, wantBottomIndicator) {
		t.Errorf("Authors tab missing bottom scroll indicator %s:\n%s", wantBottomIndicator, bottom)
	}

	// Scroll back up past scroll top to verify scroll window shifts upward.
	for i := 0; i < 16; i++ {
		_, _ = app.Update(keyRune('k'))
	}
	if app.summaryAuthorCursor != 8 || app.summaryAuthorScroll != 8 {
		t.Errorf("expected scroll-up window cursor=8 scroll=8, got cursor=%d scroll=%d", app.summaryAuthorCursor, app.summaryAuthorScroll)
	}
	mid := app.View()
	wantMidIndicator := fmt.Sprintf("(9-%d of 25 authors)", 8+visible)
	if !strings.Contains(mid, wantMidIndicator) {
		t.Errorf("Authors tab missing mid scroll indicator %s:\n%s", wantMidIndicator, mid)
	}

	// Receiving riskLoadedMsg with fewer authors while modal is open clamps cursor/scroll.
	_, _ = app.Update(riskLoadedMsg{report: makeSampleRiskReport("last 90d", 2)})
	if app.summaryAuthorCursor != 1 || app.summaryAuthorScroll != 0 {
		t.Errorf("after smaller report: cursor=%d scroll=%d, want 1, 0", app.summaryAuthorCursor, app.summaryAuthorScroll)
	}

	// Receiving empty authors list shows placeholder and clamps cursor to 0.
	_, _ = app.Update(riskLoadedMsg{report: model.RiskReport{AnalyzedCommits: 0}})
	if app.summaryAuthorCursor != 0 || app.summaryAuthorScroll != 0 {
		t.Errorf("after empty report: cursor=%d scroll=%d, want 0, 0", app.summaryAuthorCursor, app.summaryAuthorScroll)
	}
	if !strings.Contains(app.View(), "No matching commits found in analyzed history.") {
		t.Errorf("Authors tab missing empty-authors placeholder:\n%s", app.View())
	}
}

func TestSummaryModal_AuthorFilteringAndTwoStageEscUnwind(t *testing.T) {
	setTrueColorProfile(t)
	app := NewAppModel(makeSummaryTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			rep := makeSampleRiskReport("last 90d", 3)
			// Third author has empty TouchedFiles to test 0-match filter safety.
			rep.Authors[2] = model.AuthorSummary{
				Key:          "ghost@example.com",
				Name:         "Ghost",
				Commits:      1,
				Files:        0,
				TouchedFiles: nil,
			}
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Open S, wait for load, go to Authors, select Alice (row 0), press Enter.
	execCmd(app, keyCmd(app, keyRune('S')))
	_, _ = app.Update(keyRune('2'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if app.showSummary {
		t.Errorf("expected Enter on unselected author to close modal")
	}
	if app.authorFilterKey != "alice@example.com" || app.authorFilterName != "Alice" {
		t.Fatalf("author filter = (%q, %q), want (alice@example.com, Alice)", app.authorFilterKey, app.authorFilterName)
	}

	// Collapsed dirs (pkg/, pkg/tui/) must be auto-expanded and only Alice's files + ancestors shown.
	visiblePaths := make([]string, 0, len(app.visibleNodes))
	for _, fn := range app.visibleNodes {
		visiblePaths = append(visiblePaths, fn.node.Path)
	}
	for _, want := range []string{".", "pkg/", "pkg/tui/", "pkg/tui/app.go", "pkg/tui/app_test.go", "README.md"} {
		found := false
		for _, p := range visiblePaths {
			if p == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected path %q in filtered visibleNodes %v", want, visiblePaths)
		}
	}
	for _, excluded := range []string{"pkg/core.go", "assets/", "assets/logo.png", "go.mod"} {
		for _, p := range visiblePaths {
			if p == excluded {
				t.Errorf("unexpected excluded path %q in filtered visibleNodes %v", excluded, visiblePaths)
			}
		}
	}

	// Tree title & footer reflect active author filter (even at 120 cols).
	view := app.View()
	for _, want := range []string{
		"Directory Tree [Author: Alice]",
		"Author: Alice ([Esc] Clear)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("main view at 120 cols missing %q:\n%s", want, view)
		}
	}
	if strings.ContainsRune(view, '\x1b') {
		t.Errorf("NoColor filtered main view contains ESC byte")
	}
	// Verify footer content itself fits at wide width (190 cols).
	_, _ = app.Update(tea.WindowSizeMsg{Width: 190, Height: 30})
	wideView := app.View()
	for _, want := range []string{
		"Directory Tree [Author: Alice]",
		"[S] Summary",
		"Author: Alice ([Esc] Clear)",
	} {
		if !strings.Contains(wideView, want) {
			t.Errorf("main view at 190 cols missing %q:\n%s", want, wideView)
		}
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// AND composition with '/' path filter: "test" matches only pkg/tui/app_test.go + ancestors.
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "test")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.filterQuery != "test" {
		t.Fatalf("filterQuery = %q, want test", app.filterQuery)
	}
	andPaths := make([]string, 0, len(app.visibleNodes))
	for _, fn := range app.visibleNodes {
		andPaths = append(andPaths, fn.node.Path)
	}
	wantAnd := []string{".", "pkg/", "pkg/tui/", "pkg/tui/app_test.go"}
	if strings.Join(andPaths, ",") != strings.Join(wantAnd, ",") {
		t.Errorf("AND filter paths = %v, want %v", andPaths, wantAnd)
	}

	// First Esc clears '/' path filter, keeping author filter active.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.filterQuery != "" || app.authorFilterKey != "alice@example.com" {
		t.Fatalf("after 1st Esc: filterQuery=%q authorFilterKey=%q, want \"\" and alice@example.com", app.filterQuery, app.authorFilterKey)
	}
	if len(app.visibleNodes) != 6 {
		t.Errorf("after 1st Esc: len(visibleNodes)=%d, want 6 (Alice's tree)", len(app.visibleNodes))
	}

	// Second Esc clears author filter.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.authorFilterKey != "" || app.authorFilterName != "" {
		t.Fatalf("after 2nd Esc: authorFilter=(%q, %q), want empty", app.authorFilterKey, app.authorFilterName)
	}
	if strings.Contains(app.View(), "[Author:") {
		t.Errorf("expected [Author:] badge removed from title after clearing filter")
	}

	// Re-open, select Alice, re-open, verify ✓ mark, press Enter on SAME author -> clears filter (modal stays open).
	_, _ = app.Update(keyRune('S'))
	_, _ = app.Update(keyRune('2'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.authorFilterKey != "alice@example.com" || app.showSummary {
		t.Fatalf("expected Alice selected and modal closed")
	}
	_, _ = app.Update(keyRune('S'))
	_, _ = app.Update(keyRune('2'))
	if !strings.Contains(app.View(), "✓") || !strings.Contains(app.View(), "[Filter: Alice]") {
		t.Errorf("expected active checkmark and [Filter: Alice] in Authors tab:\n%s", app.View())
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.authorFilterKey != "" || app.authorFilterName != "" {
		t.Errorf("expected Enter on active author to clear filter, got %q", app.authorFilterKey)
	}
	if !app.showSummary {
		t.Errorf("expected modal to remain open when toggling active author off")
	}

	// Select Bob, reopen, press 'c' inside Authors tab to clear filter.
	_, _ = app.Update(keyRune('j'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.authorFilterKey != "bob@example.com" {
		t.Fatalf("expected Bob selected, got %q", app.authorFilterKey)
	}
	_, _ = app.Update(keyRune('S'))
	_, _ = app.Update(keyRune('2'))
	_, _ = app.Update(keyRune('c'))
	if app.authorFilterKey != "" || app.authorFilterName != "" {
		t.Errorf("expected c in Authors tab to clear filter, got %q", app.authorFilterKey)
	}
	// Pressing c again when inactive is a safe no-op.
	_, _ = app.Update(keyRune('c'))

	// 0-match filter safety: select Ghost (empty TouchedFiles).
	_, _ = app.Update(keyRune('j'))
	_, _ = app.Update(keyRune('j'))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.authorFilterKey != "ghost@example.com" {
		t.Fatalf("expected Ghost selected, got %q", app.authorFilterKey)
	}
	if len(app.visibleNodes) != 0 || app.currentNode() != nil {
		t.Errorf("expected 0 visibleNodes and nil currentNode for empty TouchedFiles, got %d", len(app.visibleNodes))
	}
	_ = app.View() // must not panic

	// Author key absent from report also matches nothing safely.
	app.authorFilterKey = "missing@example.com"
	app.rebuildVisibleNodes()
	if len(app.visibleNodes) != 0 {
		t.Errorf("expected 0 visibleNodes for missing author key, got %d", len(app.visibleNodes))
	}

	// Direct nil guards on filter helpers (nil never matches).
	if app.nodeMatchesAuthorFilter(nil) {
		t.Errorf("nodeMatchesAuthorFilter(nil) = true, want false")
	}
	if app.nodeMatchesActiveFilters(nil) {
		t.Errorf("nodeMatchesActiveFilters(nil) = true, want false")
	}
}

func TestSummaryModal_ResponsiveSizes(t *testing.T) {
	setTrueColorProfile(t)
	sizes := []struct {
		w, h        int
		checkBounds bool
	}{
		{100, 30, true},
		{80, 24, true},
		{70, 16, false},
		{60, 12, false},
		{40, 10, false},
	}

	for _, noColor := range []bool{false, true} {
		mode := "truecolor"
		if noColor {
			mode = "nocolor"
		}
		for _, sz := range sizes {
			name := fmt.Sprintf("%s_%dx%d", mode, sz.w, sz.h)
			t.Run(name, func(t *testing.T) {
				app := NewAppModel(makeSummaryTreeReport(), Options{
					NoColor:    noColor,
					RangeLabel: "main..feature/very-long-branch-name",
					RiskLoader: func(_ context.Context) (model.RiskReport, error) {
						return makeSampleRiskReport("last 90d", 25), nil
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
				execCmd(app, keyCmd(app, keyRune('S')))
				ov := app.View()
				_, _ = app.Update(keyRune('2'))
				au := app.View()

				assertSameModalOuterDimensions(t, ov, au)
				if sz.checkBounds {
					ovRows, outerW := extractModalBounds(t, stripANSI(ov))
					outerH := len(ovRows)
					if outerW > sz.w || outerH > sz.h {
						t.Errorf("modal at %dx%d overflowed terminal bounds: got outer %dx%d", sz.w, sz.h, outerW, outerH)
					}
				}
				if noColor {
					if strings.ContainsRune(ov, '\x1b') || strings.ContainsRune(au, '\x1b') {
						t.Errorf("NoColor view at %dx%d contains ESC byte", sz.w, sz.h)
					}
				}
			})
		}
	}
}

func TestSummaryModal_ANSISanitizationAndNoColorGuarantee(t *testing.T) {
	setTrueColorProfile(t)

	const (
		malRange  = "\x1b[31mRANGE\x1b[0m\x1b]0;pwn\x07\r\n"
		malTarget = "\x1b[32mTARGET\x1b[0m\tDIR"
		malDir    = "\x1b[33mDIR\x1b[0m\r\n/"
		malAuthor = "\x1b[35mAlice\x1b[0m\x1b]0;evil\x07\nName"
		malWindow = "\x1b[36m90d\x1b[0m\r"
		malErr    = "\x1b[31mBOOM\x1b[0m\nLINE2"
	)

	makeMalReport := func() *model.TreeReport {
		return &model.TreeReport{
			Target: malTarget,
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Expanded: true,
				Children: []*model.TreeNode{
					{
						Name:     malDir,
						Path:     "mal/",
						IsDir:    true,
						Files:    1,
						Added:    10,
						Deleted:  5,
						Expanded: true,
						Children: []*model.TreeNode{
							{Name: "a.go", Path: "mal/a.go", Added: 10, Deleted: 5, Status: model.FileStatusModified},
						},
					},
				},
			},
		}
	}

	makeMalRisk := func() model.RiskReport {
		return model.RiskReport{
			Authors: []model.AuthorSummary{
				{
					Key:          "alice@example.com",
					Name:         malAuthor,
					Commits:      3,
					Files:        1,
					TopDirs:      []string{malDir},
					TouchedFiles: map[string]struct{}{"mal/a.go": {}},
				},
			},
			WindowLabel:     malWindow,
			AnalyzedCommits: 3,
		}
	}

	// 1. TrueColor: malicious sequences from input must be stripped.
	appColor := NewAppModel(makeMalReport(), Options{
		NoColor:    false,
		RangeLabel: malRange,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) { return makeMalRisk(), nil },
	})
	_, _ = appColor.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	execCmd(appColor, keyCmd(appColor, keyRune('S')))
	ovColor := appColor.View()
	_, _ = appColor.Update(keyRune('2'))
	auColor := appColor.View()

	for _, bad := range []string{"\x1b[31m", "\x1b[32m", "\x1b[33m", "\x1b[35m", "\x1b[36m", "\x1b]0;pwn", "\x1b]0;evil", "\x07", "\r"} {
		if strings.Contains(ovColor, bad) {
			t.Errorf("Overview TrueColor view leaked %q", bad)
		}
		if strings.Contains(auColor, bad) {
			t.Errorf("Authors TrueColor view leaked %q", bad)
		}
	}

	// Also test malicious error string in TrueColor.
	_, _ = appColor.Update(riskLoadedMsg{err: errors.New(malErr)})
	auErrColor := appColor.View()
	if strings.Contains(auErrColor, "\x1b[31m") {
		t.Errorf("Authors error TrueColor view leaked malicious SGR sequence")
	}
	if !strings.Contains(stripANSI(auErrColor), "BOOM") {
		t.Errorf("Authors error view missing sanitized error text")
	}

	// 2. --no-color: literally zero ESC bytes anywhere (Overview, Authors, Error, Filtered Tree + Footer).
	appNC := NewAppModel(makeMalReport(), Options{
		NoColor:    true,
		RangeLabel: malRange,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) { return makeMalRisk(), nil },
	})
	_, _ = appNC.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	execCmd(appNC, keyCmd(appNC, keyRune('S')))
	if strings.ContainsRune(appNC.View(), '\x1b') {
		t.Errorf("NoColor Overview leaked ESC byte")
	}
	_, _ = appNC.Update(keyRune('2'))
	if strings.ContainsRune(appNC.View(), '\x1b') {
		t.Errorf("NoColor Authors leaked ESC byte")
	}
	// Apply author filter -> check tree title and footer sanitize Author.Name and emit zero ESC bytes
	// when Target and TreeNode.Name are clean (pre-existing renderHeader/renderTreePane do not sanitize them).
	appNC.report.Target = "clean-target"
	appNC.report.Root.Children[0].Name = "mal/"
	_, _ = appNC.Update(tea.KeyMsg{Type: tea.KeyEnter})
	filteredView := appNC.View()
	if strings.ContainsRune(filteredView, '\x1b') {
		t.Errorf("NoColor filtered main view leaked ESC byte")
	}
	if !strings.Contains(filteredView, "[Author: Alice") {
		t.Errorf("expected sanitized author name in tree title:\n%s", filteredView)
	}
	// Verify modal Target and TopDirs sanitize malicious inputs even in NoColor mode.
	appNC.report.Target = malTarget
	appNC.report.Root.Children[0].Name = malDir
	_, _ = appNC.Update(keyRune('S'))
	if strings.ContainsRune(appNC.View(), '\x1b') {
		t.Errorf("NoColor Overview with malicious TopDir leaked ESC byte")
	}
	// Error state in NoColor.
	_, _ = appNC.Update(keyRune('2'))
	_, _ = appNC.Update(riskLoadedMsg{err: errors.New(malErr)})
	if strings.ContainsRune(appNC.View(), '\x1b') {
		t.Errorf("NoColor Authors error view leaked ESC byte")
	}
}
