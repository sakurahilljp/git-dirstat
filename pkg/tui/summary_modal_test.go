package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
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
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 70})
	_, _ = app.Update(keyRune('?'))
	if app.showSummary || !app.showHelp || app.helpPage != helpPageKeys {
		t.Fatalf("after ? while Summary open: showSummary=%v showHelp=%v helpPage=%d", app.showSummary, app.showHelp, app.helpPage)
	}
	// Help page 1 lists S shortcut.
	if !strings.Contains(app.View(), "Toggle release summary dashboard") {
		t.Errorf("expected Help Keybindings tab to document S shortcut")
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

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
			"Range:  main..feat",
			"Target: my-repo  |  Files: 6  +120 / -40 (Net: +80)",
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

	t.Run("overview_two_line_header_and_target_truncation", func(t *testing.T) {
		// Screenshot-equivalent case fits untruncated at innerWidth=76.
		children := make([]*model.TreeNode, 0, 73)
		for i := 0; i < 73; i++ {
			added, deleted := 279, 94
			if i == 0 {
				added = 20414 - 72*279
				deleted = 6901 - 72*94
			}
			children = append(children, &model.TreeNode{
				Name:    fmt.Sprintf("f%02d.go", i),
				Path:    fmt.Sprintf("f%02d.go", i),
				Files:   1,
				Added:   added,
				Deleted: deleted,
				Net:     added - deleted,
				Status:  model.FileStatusModified,
			})
		}
		ssReport := &model.TreeReport{
			Target: ".",
			Root: &model.TreeNode{
				Name: ".", Path: ".", IsDir: true,
				Children: children,
			},
		}
		ssApp := NewAppModel(ssReport, Options{
			NoColor:    true,
			RangeLabel: "v0.11.0..HEAD (main, v0.12.1)",
		})
		lines := ssApp.summaryOverviewLinesForHeight(76, 24)
		if lines[0] != "Range:  v0.11.0..HEAD (main, v0.12.1)" {
			t.Errorf("line 0 = %q, want untruncated Range line", lines[0])
		}
		if lines[1] != "Target: .  |  Files: 73  +20414 / -6901 (Net: +13513)" {
			t.Errorf("line 1 = %q, want untruncated Target/Files line", lines[1])
		}

		// Long ASCII target: Target is truncated, Files stats remain intact.
		const stats = "Files: 73  +20414 / -6901 (Net: +13513)"
		longASCII := "very/deeply/nested/directory/path/that/exceeds/modal/inner/width/easily"
		gotASCII := formatSummaryTargetFilesLine(longASCII, stats, 76)
		if lipgloss.Width(gotASCII) > 76 {
			t.Errorf("ASCII line width %d > 76: %q", lipgloss.Width(gotASCII), gotASCII)
		}
		if !strings.HasSuffix(gotASCII, "  |  "+stats) || !strings.Contains(gotASCII, "…") {
			t.Errorf("ASCII target should truncate while preserving stats: %q", gotASCII)
		}

		// Long CJK target: display-width truncation keeps Files stats intact within innerWidth.
		longCJK := "機能開発/とても長い日本語ディレクトリ名/さらに深い階層/サブモジュール"
		gotCJK := formatSummaryTargetFilesLine(longCJK, stats, 76)
		if lipgloss.Width(gotCJK) > 76 {
			t.Errorf("CJK line width %d > 76: %q", lipgloss.Width(gotCJK), gotCJK)
		}
		if !strings.HasSuffix(gotCJK, "  |  "+stats) || !strings.Contains(gotCJK, "…") {
			t.Errorf("CJK target should truncate while preserving stats: %q", gotCJK)
		}

		// Very narrow innerWidth where even "Target: …  |  " + stats cannot fit:
		// drop Target prefix and show stats directly.
		narrowStats := formatSummaryTargetFilesLine(".", stats, 42)
		if narrowStats != stats {
			t.Errorf("narrow line (w=42) = %q, want %q", narrowStats, stats)
		}
		ultraNarrow := formatSummaryTargetFilesLine(".", stats, 20)
		if lipgloss.Width(ultraNarrow) > 20 || !strings.HasPrefix(ultraNarrow, "Files: 73") {
			t.Errorf("ultra-narrow line (w=20) = %q, want truncated stats within 20 cols", ultraNarrow)
		}

		// Very long RangeLabel truncates only the Range line without affecting Target/Files.
		longRange := "feature/" + strings.Repeat("long-branch-", 10)
		lrApp := NewAppModel(ssReport, Options{
			NoColor:    true,
			RangeLabel: longRange,
		})
		lrLines := lrApp.summaryOverviewLinesForHeight(76, 24)
		if lipgloss.Width(lrLines[0]) != 76 || !strings.HasSuffix(lrLines[0], "…") {
			t.Errorf("long Range line should truncate to 76 cols with ellipsis, got w=%d %q", lipgloss.Width(lrLines[0]), lrLines[0])
		}
		if lrLines[1] != "Target: .  |  "+stats {
			t.Errorf("long Range must not affect Target/Files line: %q", lrLines[1])
		}
	})

	t.Run("overview_full_height_at_36_rows", func(t *testing.T) {
		report := &model.TreeReport{
			Target: ".",
			Root: &model.TreeNode{
				Name: ".", Path: ".", IsDir: true,
				Children: []*model.TreeNode{
					{Name: "a/", Path: "a/", IsDir: true, Children: []*model.TreeNode{{Name: "a.go", Path: "a/a.go", Files: 1, Added: 50, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "b/", Path: "b/", IsDir: true, Children: []*model.TreeNode{{Name: "b.go", Path: "b/b.go", Files: 1, Added: 40, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "c/", Path: "c/", IsDir: true, Children: []*model.TreeNode{{Name: "c.go", Path: "c/c.go", Files: 1, Added: 30, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "d/", Path: "d/", IsDir: true, Children: []*model.TreeNode{{Name: "d.go", Path: "d/d.go", Files: 1, Added: 20, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "e/", Path: "e/", IsDir: true, Children: []*model.TreeNode{{Name: "e.go", Path: "e/e.go", Files: 1, Added: 10, Deleted: 10, Status: model.FileStatusModified}}},
				},
			},
		}
		app := NewAppModel(report, Options{
			NoColor:    true,
			RangeLabel: "v0.11.0..HEAD (main, v0.12.1)",
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return makeSampleRiskReport("last 90d", 2), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
		execCmd(app, keyCmd(app, keyRune('S')))
		innerW, bodyH := app.summaryModalDims()
		if innerW != 76 || bodyH != 24 {
			t.Fatalf("summaryModalDims() at 100x36 = (%d, %d), want (76, 24)", innerW, bodyH)
		}
		lines := app.summaryOverviewLinesForHeight(innerW, bodyH)
		if len(lines) != 24 {
			t.Fatalf("expected 24 full overview lines (no compaction), got %d:\n%s", len(lines), strings.Join(lines, "\n"))
		}
		if lines[2] != "" {
			t.Errorf("expected blank separator line after header at full height, got %q", lines[2])
		}
		if !strings.HasPrefix(lines[23], "Risk: ") {
			t.Errorf("expected Risk line at index 23, got %q", lines[23])
		}
	})

	t.Run("format_target_files_line_boundaries", func(t *testing.T) {
		const stats = "Files: 1"
		prefixLen := lipgloss.Width("Target: ")
		sepLen := lipgloss.Width("  |  ")
		// exact full width for target="ab", stats="Files: 1" is 8 + 2 + 5 + 8 = 23.
		exactFull := "Target: ab  |  Files: 1"
		exactW := prefixLen + 2 + sepLen + lipgloss.Width(stats)

		tests := []struct {
			name       string
			target     string
			stats      string
			innerWidth int
			want       string
		}{
			{
				name:       "innerWidth_zero_no_truncation",
				target:     "very/long/target",
				stats:      stats,
				innerWidth: 0,
				want:       "Target: very/long/target  |  Files: 1",
			},
			{
				name:       "innerWidth_negative_no_truncation",
				target:     "very/long/target",
				stats:      stats,
				innerWidth: -5,
				want:       "Target: very/long/target  |  Files: 1",
			},
			{
				name:       "exact_full_width_fit",
				target:     "ab",
				stats:      stats,
				innerWidth: exactW,
				want:       exactFull,
			},
			{
				name:       "target_avail_1_ascii",
				target:     "ab",
				stats:      stats,
				innerWidth: exactW - 1,
				want:       "Target: …  |  Files: 1",
			},
			{
				name:       "target_avail_1_cjk",
				target:     "日",
				stats:      stats,
				innerWidth: exactW - 1,
				want:       "Target: …  |  Files: 1",
			},
			{
				name:       "target_avail_4_cjk_leaves_spare_col",
				target:     "日本語",
				stats:      stats,
				innerWidth: prefixLen + 4 + sepLen + lipgloss.Width(stats),
				want:       "Target: 日…  |  Files: 1",
			},
			{
				name:       "target_avail_0_falls_back_to_stats",
				target:     "ab",
				stats:      stats,
				innerWidth: prefixLen + sepLen + lipgloss.Width(stats),
				want:       stats,
			},
			{
				name:       "stats_exact_fit_innerWidth",
				target:     "ab",
				stats:      stats,
				innerWidth: lipgloss.Width(stats),
				want:       stats,
			},
			{
				name:       "stats_exceeds_innerWidth_by_1",
				target:     "ab",
				stats:      stats,
				innerWidth: lipgloss.Width(stats) - 1,
				want:       "Files:…",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got := formatSummaryTargetFilesLine(tc.target, tc.stats, tc.innerWidth)
				if got != tc.want {
					t.Errorf("formatSummaryTargetFilesLine(%q, %q, %d) = %q, want %q",
						tc.target, tc.stats, tc.innerWidth, got, tc.want)
				}
				if tc.innerWidth > 0 && lipgloss.Width(got) > tc.innerWidth {
					t.Errorf("width %d exceeds innerWidth %d: %q", lipgloss.Width(got), tc.innerWidth, got)
				}
			})
		}
	})

	t.Run("overview_header_nil_report_empty_target_and_blank_or_cjk_range", func(t *testing.T) {
		// Nil report falls back to Target: . and zero stats without panicking.
		nilApp := NewAppModel(nil, Options{NoColor: true})
		nilLines := nilApp.summaryOverviewLinesForHeight(76, 24)
		if nilLines[0] != "Target: .  |  Files: 0  +0 / -0 (Net: +0)" {
			t.Errorf("nil report header = %q, want fallback Target: .", nilLines[0])
		}

		// Empty Target falls back to ".".
		emptyTargetApp := NewAppModel(&model.TreeReport{
			Target: "",
			Root:   &model.TreeNode{Name: ".", Path: ".", IsDir: true},
		}, Options{NoColor: true})
		etLines := emptyTargetApp.summaryOverviewLinesForHeight(76, 24)
		if etLines[0] != "Target: .  |  Files: 0  +0 / -0 (Net: +0)" {
			t.Errorf("empty Target header = %q, want fallback Target: .", etLines[0])
		}

		// Whitespace-only and ANSI-only RangeLabel omit the Range line.
		for _, tc := range []struct {
			name  string
			label string
		}{
			{"whitespace_only", "   \t  "},
			{"ansi_only", "\x1b[31m\x1b[0m"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(&model.TreeReport{
					Target: "repo",
					Root:   &model.TreeNode{Name: ".", Path: ".", IsDir: true},
				}, Options{NoColor: true, RangeLabel: tc.label})
				lines := app.summaryOverviewLinesForHeight(76, 24)
				if !strings.HasPrefix(lines[0], "Target: repo  |  Files: 0") {
					t.Errorf("RangeLabel %q should omit Range line, got line 0 = %q", tc.label, lines[0])
				}
			})
		}

		// Full-width CJK RangeLabel truncates only the Range line within innerWidth.
		cjkRange := "機能開発ブランチ/" + strings.Repeat("とても長い名前", 8)
		cjkApp := NewAppModel(&model.TreeReport{
			Target: ".",
			Root:   &model.TreeNode{Name: ".", Path: ".", IsDir: true},
		}, Options{NoColor: true, RangeLabel: cjkRange})
		cjkLines := cjkApp.summaryOverviewLinesForHeight(76, 24)
		if lipgloss.Width(cjkLines[0]) > 76 || !strings.HasPrefix(cjkLines[0], "Range:  ") || !strings.HasSuffix(cjkLines[0], "…") {
			t.Errorf("CJK Range line should truncate within 76 cols with ellipsis, got w=%d %q",
				lipgloss.Width(cjkLines[0]), cjkLines[0])
		}
		if cjkLines[1] != "Target: .  |  Files: 0  +0 / -0 (Net: +0)" {
			t.Errorf("CJK Range must not affect Target/Files line: %q", cjkLines[1])
		}
	})

	t.Run("overview_compaction_at_35_30_26_and_24_rows", func(t *testing.T) {
		report := &model.TreeReport{
			Target: ".",
			Root: &model.TreeNode{
				Name: ".", Path: ".", IsDir: true,
				Children: []*model.TreeNode{
					{Name: "a/", Path: "a/", IsDir: true, Children: []*model.TreeNode{{Name: "a.go", Path: "a/a.go", Files: 1, Added: 50, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "b/", Path: "b/", IsDir: true, Children: []*model.TreeNode{{Name: "b.go", Path: "b/b.go", Files: 1, Added: 40, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "c/", Path: "c/", IsDir: true, Children: []*model.TreeNode{{Name: "c.go", Path: "c/c.go", Files: 1, Added: 30, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "d/", Path: "d/", IsDir: true, Children: []*model.TreeNode{{Name: "d.go", Path: "d/d.go", Files: 1, Added: 20, Deleted: 10, Status: model.FileStatusModified}}},
					{Name: "e/", Path: "e/", IsDir: true, Children: []*model.TreeNode{{Name: "e.go", Path: "e/e.go", Files: 1, Added: 10, Deleted: 10, Status: model.FileStatusModified}}},
				},
			},
		}
		newApp := func(h int, withRisk bool) *AppModel {
			var loader func(context.Context) (model.RiskReport, error)
			if withRisk {
				loader = func(_ context.Context) (model.RiskReport, error) {
					return makeSampleRiskReport("last 90d", 2), nil
				}
			}
			app := NewAppModel(report, Options{
				NoColor:    true,
				RangeLabel: "v0.11.0..HEAD (main, v0.12.1)",
				RiskLoader: loader,
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: h})
			execCmd(app, keyCmd(app, keyRune('S')))
			return app
		}

		// At Height=35 (bodyHeight=23, old cap), 24-line overview compacts by dropping blank separators (20 lines).
		app35 := newApp(35, true)
		_, bodyH35 := app35.summaryModalDims()
		if bodyH35 != 23 {
			t.Fatalf("bodyHeight at Height=35 = %d, want 23", bodyH35)
		}
		lines35 := app35.summaryOverviewLinesForHeight(76, bodyH35)
		if len(lines35) != 20 {
			t.Errorf("Height=35 compacted line count = %d, want 20", len(lines35))
		}
		for i, l := range lines35 {
			if l == "" {
				t.Errorf("Height=35 compacted output should drop blank line at index %d", i)
			}
		}

		// At Height=30 (bodyHeight=18), drops blanks and caps Top Directories to 3 rows, keeping Risk on line 17.
		app30 := newApp(30, true)
		_, bodyH30 := app30.summaryModalDims()
		if bodyH30 != 18 {
			t.Fatalf("bodyHeight at Height=30 = %d, want 18", bodyH30)
		}
		lines30 := app30.summaryOverviewLinesForHeight(76, bodyH30)
		if len(lines30) != 18 {
			t.Fatalf("Height=30 compacted line count = %d, want 18:\n%s", len(lines30), strings.Join(lines30, "\n"))
		}
		if lines30[13] != "Top Directories:" || !strings.HasPrefix(lines30[17], "Risk: ") {
			t.Errorf("Height=30 expected Top Directories at 13 and Risk at 17, got %q and %q", lines30[13], lines30[17])
		}

		// At Height=26 (bodyHeight=14) without risk, compact (13 lines) < bodyHeight so Top Directories header fits with 0 dir rows.
		app26 := newApp(26, false)
		_, bodyH26 := app26.summaryModalDims()
		if bodyH26 != 14 {
			t.Fatalf("bodyHeight at Height=26 = %d, want 14", bodyH26)
		}
		lines26 := app26.summaryOverviewLinesForHeight(76, bodyH26)
		if len(lines26) != 14 || lines26[13] != "Top Directories:" {
			t.Errorf("Height=26 without risk got len=%d lines=%q, want len=14 last=\"Top Directories:\"",
				len(lines26), lines26)
		}

		// At Height=24 (bodyHeight=12), rendered modal stays within 24 terminal rows with Range/Target intact
		// (Other/Bin and Risk rows are intentionally clipped as an Option A trade-off when RangeLabel is set).
		app24 := newApp(24, true)
		ovRows24, outerW24 := extractModalBounds(t, stripANSI(app24.View()))
		if len(ovRows24) != 24 || outerW24 > 100 {
			t.Errorf("Height=24 modal outer dims = %dx%d, want width<=100 height=24", outerW24, len(ovRows24))
		}
		view24 := app24.View()
		if !strings.Contains(view24, "Range:  v0.11.0..HEAD") || !strings.Contains(view24, "Target: .  |  Files: 5") {
			t.Errorf("Height=24 modal missing Range/Target header:\n%s", view24)
		}
	})

	t.Run("authors_tab_at_body_height_24", func(t *testing.T) {
		// Exactly 21 authors fit without scroll indicator when bodyHeight=24 (2 header + 1 sep + 21 rows).
		app21 := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return makeSampleRiskReport("last 90d", 21), nil
			},
		})
		_, _ = app21.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
		execCmd(app21, keyCmd(app21, keyRune('S')))
		_, _ = app21.Update(keyRune('2'))
		innerW, bodyH := app21.summaryModalDims()
		if innerW != 76 || bodyH != 24 {
			t.Fatalf("summaryModalDims() at 100x36 = (%d, %d), want (76, 24)", innerW, bodyH)
		}
		lines21 := app21.summaryAuthorsLines(innerW, bodyH)
		if len(lines21) != 24 {
			t.Fatalf("21 authors at bodyHeight=24 produced %d lines, want 24", len(lines21))
		}
		if strings.Contains(strings.Join(lines21, "\n"), "of 21 authors") {
			t.Errorf("21 authors should fit without scroll indicator at bodyHeight=24")
		}
		if !strings.Contains(lines21[23], "Author 21") {
			t.Errorf("expected Author 21 at last body row (index 23), got %q", lines21[23])
		}

		// 22 authors reserve 1 row for scroll indicator -> 20 visible author rows.
		app22 := NewAppModel(makeSummaryTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return makeSampleRiskReport("last 90d", 22), nil
			},
		})
		_, _ = app22.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
		execCmd(app22, keyCmd(app22, keyRune('S')))
		_, _ = app22.Update(keyRune('2'))
		lines22 := app22.summaryAuthorsLines(innerW, bodyH)
		if len(lines22) != 24 {
			t.Fatalf("22 authors at bodyHeight=24 produced %d lines, want 24", len(lines22))
		}
		if !strings.Contains(lines22[22], "Author 20") || !strings.Contains(lines22[23], "(1-20 of 22 authors)") {
			t.Errorf("22 authors at bodyHeight=24 rows 22-23 = %q / %q, want Author 20 and scroll indicator",
				lines22[22], lines22[23])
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

func TestSummaryModal_AuthorsPageScrollKeysAndEmpty(t *testing.T) {
	app := NewAppModel(makeSummaryTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return makeSampleRiskReport("last 90d", 25), nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	execCmd(app, keyCmd(app, keyRune('S')))

	_, bodyHeight := app.summaryModalDims()
	visible := app.summaryAuthorListVisibleRowsForTotal(bodyHeight, 25)
	halfStep := max(visible/2, 1)
	pageStep := max(visible, 1)
	maxScroll := 25 - visible

	keyFor := func(name string) tea.KeyMsg {
		switch name {
		case "ctrl+u":
			return tea.KeyMsg{Type: tea.KeyCtrlU}
		case "ctrl+d":
			return tea.KeyMsg{Type: tea.KeyCtrlD}
		case "pgup":
			return tea.KeyMsg{Type: tea.KeyPgUp}
		case "pgdown":
			return tea.KeyMsg{Type: tea.KeyPgDown}
		case "home":
			return tea.KeyMsg{Type: tea.KeyHome}
		case "end":
			return tea.KeyMsg{Type: tea.KeyEnd}
		default:
			return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
		}
	}

	assertBounds := func(label string) {
		t.Helper()
		if app.summaryAuthorCursor < 0 || app.summaryAuthorCursor >= 25 {
			t.Errorf("%s: cursor=%d out of [0,24]", label, app.summaryAuthorCursor)
		}
		if app.summaryAuthorScroll < 0 || app.summaryAuthorScroll > maxScroll {
			t.Errorf("%s: scroll=%d out of [0,%d]", label, app.summaryAuthorScroll, maxScroll)
		}
		if app.summaryAuthorCursor < app.summaryAuthorScroll || app.summaryAuthorCursor >= app.summaryAuthorScroll+visible {
			t.Errorf("%s: cursor=%d outside visible window [%d,%d]",
				label, app.summaryAuthorCursor, app.summaryAuthorScroll, app.summaryAuthorScroll+visible-1)
		}
	}

	// On Overview tab (1), author scroll keys must be no-ops.
	for _, k := range []string{"d", "ctrl+d", "pgdown", "G", "end"} {
		_, _ = app.Update(keyFor(k))
		if app.summaryAuthorCursor != 0 || app.summaryAuthorScroll != 0 {
			t.Fatalf("Overview tab key %q moved author cursor/scroll to %d/%d", k, app.summaryAuthorCursor, app.summaryAuthorScroll)
		}
	}

	// Switch to Authors tab (2).
	_, _ = app.Update(keyRune('2'))

	steps := []struct {
		key        string
		wantCursor int
	}{
		{key: "d", wantCursor: min(24, halfStep)},
		{key: "ctrl+d", wantCursor: min(24, halfStep*2)},
		{key: "d", wantCursor: min(24, halfStep*3)},
		{key: "u", wantCursor: max(0, min(24, halfStep*3)-halfStep)},
		{key: "ctrl+u", wantCursor: max(0, min(24, halfStep*3)-halfStep*2)},
		{key: "u", wantCursor: 0},
		{key: "pgdown", wantCursor: min(24, pageStep)},
		{key: "pgdown", wantCursor: 24},
		{key: "pgup", wantCursor: max(0, 24-pageStep)},
		{key: "pgup", wantCursor: 0},
		{key: "G", wantCursor: 24},
		{key: "g", wantCursor: 0},
		{key: "end", wantCursor: 24},
		{key: "home", wantCursor: 0},
	}

	for _, st := range steps {
		_, _ = app.Update(keyFor(st.key))
		if app.summaryAuthorCursor != st.wantCursor {
			t.Errorf("key %q: cursor = %d, want %d (halfStep=%d pageStep=%d)",
				st.key, app.summaryAuthorCursor, st.wantCursor, halfStep, pageStep)
		}
		assertBounds("key " + st.key)
	}

	// Empty authors list: all navigation keys are safe no-ops at (0, 0).
	_, _ = app.Update(riskLoadedMsg{report: model.RiskReport{AnalyzedCommits: 0}})
	for _, k := range []string{"u", "d", "ctrl+u", "ctrl+d", "pgup", "pgdown", "g", "home", "G", "end"} {
		_, _ = app.Update(keyFor(k))
		if app.summaryAuthorCursor != 0 || app.summaryAuthorScroll != 0 {
			t.Errorf("empty authors key %q: cursor=%d scroll=%d, want 0, 0",
				k, app.summaryAuthorCursor, app.summaryAuthorScroll)
		}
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
		{100, 36, true},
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

func TestSummaryModal_OverviewStatColors(t *testing.T) {
	setTrueColorProfile(t)

	// Verify modal stat styles emit helpModalBg (color 235) and are distinct from non-modal styles.
	for name, tok := range map[string]string{
		"helpAddedStyle":    helpAddedStyle.Render("+1"),
		"helpDeletedStyle":  helpDeletedStyle.Render("-1"),
		"helpModifiedStyle": helpModifiedStyle.Render("M"),
		"helpRiskHighStyle": helpRiskHighStyle.Render("1 HIGH"),
		"helpRiskMedStyle":  helpRiskMedStyle.Render("1 MED"),
	} {
		if !strings.Contains(tok, "48;5;235") {
			t.Fatalf("%s missing helpModalBg (48;5;235) in %q", name, tok)
		}
	}
	if helpAddedStyle.Render("+1") == addedStyle.Render("+1") || helpDeletedStyle.Render("-1") == deletedStyle.Render("-1") {
		t.Fatalf("expected modal stat styles to differ from non-modal styles")
	}

	makeOverviewApp := func(noColor bool, rep *model.TreeReport, risk *model.RiskReport, width, height int) *AppModel {
		opts := Options{NoColor: noColor}
		app := NewAppModel(rep, opts)
		app.width = width
		app.height = height
		app.showSummary = true
		app.summaryPage = summaryPageOverview
		if risk != nil {
			app.riskReport = risk
			app.riskLoaded = true
		}
		return app
	}

	t.Run("colors totals, change types, domains, top dirs, and risk preserving helpModalBg", func(t *testing.T) {
		rep := &model.TreeReport{
			Target: "my-repo",
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    4,
				Added:    50,
				Deleted:  20,
				Net:      30,
				Percent:  100,
				Expanded: true,
				Children: []*model.TreeNode{
					{
						Name:    "pkg/",
						Path:    "pkg/",
						IsDir:   true,
						Files:   2,
						Added:   40,
						Deleted: 0,
						Net:     40,
						Percent: 57.1,
						Children: []*model.TreeNode{
							{Name: "a.go", Path: "pkg/a.go", Files: 1, Added: 25, Deleted: 0, Net: 25, Status: model.FileStatusAdded},
							{Name: "b.go", Path: "pkg/b.go", Files: 1, Added: 15, Deleted: 0, Net: 15, Status: model.FileStatusModified},
						},
					},
					{
						Name:    "old/",
						Path:    "old/",
						IsDir:   true,
						Files:   1,
						Added:   0,
						Deleted: 20,
						Net:     -20,
						Percent: 28.6,
						Children: []*model.TreeNode{
							{Name: "gone.go", Path: "old/gone.go", Files: 1, Added: 0, Deleted: 20, Net: -20, Status: model.FileStatusDeleted},
						},
					},
					{
						Name:    "docs/",
						Path:    "docs/",
						IsDir:   true,
						Files:   1,
						Added:   10,
						Deleted: 0,
						Net:     10,
						Percent: 14.3,
						Children: []*model.TreeNode{
							{Name: "README.md", Path: "docs/README.md", Files: 1, Added: 10, Deleted: 0, Net: 10, Status: model.FileStatusAdded},
						},
					},
				},
			},
		}
		risk := &model.RiskReport{
			WindowLabel:     "last 90d",
			AnalyzedCommits: 10,
			Authors:         []model.AuthorSummary{{Key: "a@example.com", Name: "Alice", Commits: 10}},
			Files: map[string]model.NodeRisk{
				"pkg/a.go": {Level: model.RiskHigh},
				"pkg/b.go": {Level: model.RiskMedium},
			},
		}

		app := makeOverviewApp(false, rep, risk, 100, 32)
		innerW, bodyH := app.summaryModalDims()
		overlay := app.renderSummaryOverlay()
		assertValidANSISequences(t, overlay)

		// Totals line.
		wantTotals := helpAddedStyle.Render("+50") +
			helpBodyStyle.Render(" / ") +
			helpDeletedStyle.Render("-20") +
			helpBodyStyle.Render(" (Net: ") +
			helpAddedStyle.Render("+30") +
			helpBodyStyle.Render(")")
		if !strings.Contains(overlay, wantTotals) {
			t.Errorf("overview missing colored totals %q", wantTotals)
		}

		// Change Types labels & filled/empty bars.
		barW := summaryBarWidth
		if innerW < 60 {
			barW = 8
		}
		for _, ct := range []struct {
			label string
			count int
			style lipgloss.Style
		}{
			{"Added    (A)", 2, helpAddedStyle},
			{"Modified (M)", 1, helpModifiedStyle},
			{"Deleted  (D)", 1, helpDeletedStyle},
		} {
			pct := float64(ct.count) / 4.0 * 100.0
			bar := renderInlineBar(pct, barW)
			filled := strings.TrimRight(bar, "·")
			empty := bar[len(filled):]
			wantLabel := ct.style.Render(ct.label)
			if !strings.Contains(overlay, wantLabel) {
				t.Errorf("overview missing colored Change Type label %q", wantLabel)
			}
			wantBar := ct.style.Render(filled) + helpBodyStyle.Render(empty)
			if !strings.Contains(overlay, wantBar) {
				t.Errorf("overview missing colored Change Type bar %q for %s", wantBar, ct.label)
			}
		}

		// Domain Balance: Source (+40/-20), Docs (+10/-0).
		if !strings.Contains(overlay, helpAddedStyle.Render(fmt.Sprintf("+%-4d", 40))+helpBodyStyle.Render("/")+helpDeletedStyle.Render(fmt.Sprintf("-%-4d", 20))) {
			t.Errorf("overview missing colored Source domain stats")
		}
		if !strings.Contains(overlay, helpAddedStyle.Render(fmt.Sprintf("+%-4d", 10))+helpBodyStyle.Render("/")+helpBodyStyle.Render(fmt.Sprintf("-%-4d", 0))) {
			t.Errorf("overview missing Docs domain stats with uncolored -0")
		}
		if strings.Contains(overlay, helpDeletedStyle.Render(fmt.Sprintf("-%-4d", 0))) {
			t.Errorf("overview unexpectedly colored -0 with helpDeletedStyle")
		}

		// Top Directories: pkg/ (+40/-0), old/ (+0/-20).
		if !strings.Contains(overlay, helpAddedStyle.Render(fmt.Sprintf("+%-4d", 40))+helpBodyStyle.Render("/")+helpBodyStyle.Render(fmt.Sprintf("-%-4d", 0))) {
			t.Errorf("overview missing pkg/ top dir stats with uncolored -0")
		}
		if !strings.Contains(overlay, helpBodyStyle.Render(fmt.Sprintf("+%-4d", 0))+helpBodyStyle.Render("/")+helpDeletedStyle.Render(fmt.Sprintf("-%-4d", 20))) {
			t.Errorf("overview missing old/ top dir stats with uncolored +0")
		}
		if strings.Contains(overlay, helpAddedStyle.Render(fmt.Sprintf("+%-4d", 0))) {
			t.Errorf("overview unexpectedly colored +0 with helpAddedStyle")
		}

		// Risk line: 1 HIGH, 1 MED.
		wantRisk := helpBodyStyle.Render("Risk: ") +
			helpRiskHighStyle.Render("1 HIGH") +
			helpBodyStyle.Render(" · ") +
			helpRiskMedStyle.Render("1 MED")
		if !strings.Contains(overlay, wantRisk) {
			t.Errorf("overview missing colored risk summary %q", wantRisk)
		}

		// summaryOverviewLinesForHeight must remain plain text even when NoColor == false.
		plainLines := app.summaryOverviewLinesForHeight(innerW, bodyH)
		if len(plainLines) == 0 {
			t.Fatalf("expected non-empty summaryOverviewLinesForHeight")
		}
		for i, l := range plainLines {
			if strings.ContainsRune(l, '\x1b') {
				t.Errorf("summaryOverviewLinesForHeight[%d] leaked ESC with NoColor=false: %q", i, l)
			}
		}

		// NoColor emits zero ESC bytes.
		appNC := makeOverviewApp(true, rep, risk, 100, 32)
		if nc := appNC.renderSummaryOverlay(); strings.ContainsRune(nc, '\x1b') {
			t.Errorf("NoColor overview overlay leaked ESC byte")
		}
	})

	t.Run("zero counts and negative/zero net stay in helpBodyStyle", func(t *testing.T) {
		repNeg := &model.TreeReport{
			Target: "del-repo",
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    1,
				Added:    0,
				Deleted:  15,
				Net:      -15,
				Percent:  100,
				Expanded: true,
				Children: []*model.TreeNode{
					{Name: "old.go", Path: "old.go", Files: 1, Added: 0, Deleted: 15, Net: -15, Status: model.FileStatusDeleted},
				},
			},
		}
		riskZero := &model.RiskReport{
			AnalyzedCommits: 1,
			Authors:         []model.AuthorSummary{{Key: "a@example.com", Name: "Alice", Commits: 1}},
			Files:           map[string]model.NodeRisk{"old.go": {Level: model.RiskLow}},
		}
		appNeg := makeOverviewApp(false, repNeg, riskZero, 100, 32)
		ovNeg := appNeg.renderSummaryOverlay()
		assertValidANSISequences(t, ovNeg)

		wantTotalsNeg := helpBodyStyle.Render("+0") +
			helpBodyStyle.Render(" / ") +
			helpDeletedStyle.Render("-15") +
			helpBodyStyle.Render(" (Net: ") +
			helpDeletedStyle.Render("-15") +
			helpBodyStyle.Render(")")
		if !strings.Contains(ovNeg, wantTotalsNeg) {
			t.Errorf("negative-net overview missing %q", wantTotalsNeg)
		}
		for _, zeroLabel := range []string{"Added    (A)", "Modified (M)"} {
			if !strings.Contains(ovNeg, helpBodyStyle.Render(zeroLabel)) {
				t.Errorf("expected zero-count label %q in helpBodyStyle", zeroLabel)
			}
		}
		if strings.Contains(ovNeg, helpAddedStyle.Render("Added    (A)")) || strings.Contains(ovNeg, helpModifiedStyle.Render("Modified (M)")) {
			t.Errorf("unexpectedly colored zero-count Change Type label")
		}
		wantZeroRisk := helpBodyStyle.Render("Risk: ") +
			helpBodyStyle.Render("0 HIGH") +
			helpBodyStyle.Render(" · ") +
			helpBodyStyle.Render("0 MED")
		if !strings.Contains(ovNeg, wantZeroRisk) {
			t.Errorf("expected zero HIGH/MED in helpBodyStyle, missing %q", wantZeroRisk)
		}
		if strings.Contains(ovNeg, helpRiskHighStyle.Render("0 HIGH")) || strings.Contains(ovNeg, helpRiskMedStyle.Render("0 MED")) {
			t.Errorf("unexpectedly colored zero risk counts")
		}

		// Zero net with balanced non-zero added/deleted.
		repZeroNet := &model.TreeReport{
			Target: "bal-repo",
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    1,
				Added:    10,
				Deleted:  10,
				Net:      0,
				Percent:  100,
				Expanded: true,
				Children: []*model.TreeNode{
					{Name: "m.go", Path: "m.go", Files: 1, Added: 10, Deleted: 10, Net: 0, Status: model.FileStatusModified},
				},
			},
		}
		appZeroNet := makeOverviewApp(false, repZeroNet, nil, 100, 32)
		ovZeroNet := appZeroNet.renderSummaryOverlay()
		assertValidANSISequences(t, ovZeroNet)
		wantZeroNet := helpAddedStyle.Render("+10") +
			helpBodyStyle.Render(" / ") +
			helpDeletedStyle.Render("-10") +
			helpBodyStyle.Render(" (Net: ") +
			helpBodyStyle.Render("+0") +
			helpBodyStyle.Render(")")
		if !strings.Contains(ovZeroNet, wantZeroNet) {
			t.Errorf("zero-net overview missing %q", wantZeroNet)
		}
		if strings.Contains(ovZeroNet, helpAddedStyle.Render("+0")) || strings.Contains(ovZeroNet, helpDeletedStyle.Render("+0")) {
			t.Errorf("zero-net overview colored +0")
		}
	})

	t.Run("narrow target truncation preserves colored stats and avoids split ANSI", func(t *testing.T) {
		repLong := &model.TreeReport{
			Target: "very/long/nested/repository/target/directory/name/that/exceeds/modal/width",
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    2,
				Added:    120,
				Deleted:  45,
				Net:      75,
				Percent:  100,
				Expanded: true,
				Children: []*model.TreeNode{
					{Name: "a.go", Path: "a.go", Files: 1, Added: 120, Deleted: 0, Net: 120, Status: model.FileStatusAdded},
					{Name: "b.go", Path: "b.go", Files: 1, Added: 0, Deleted: 45, Net: -45, Status: model.FileStatusDeleted},
				},
			},
		}
		app := makeOverviewApp(false, repLong, nil, 64, 24)
		overlay := app.renderSummaryOverlay()
		assertValidANSISequences(t, overlay)
		wantStats := helpAddedStyle.Render("+120") +
			helpBodyStyle.Render(" / ") +
			helpDeletedStyle.Render("-45") +
			helpBodyStyle.Render(" (Net: ") +
			helpAddedStyle.Render("+75") +
			helpBodyStyle.Render(")")
		if !strings.Contains(overlay, wantStats) {
			t.Errorf("narrow target-truncated overview lost colored stats %q", wantStats)
		}

		// Extreme narrow width where even stats truncate: must never split ANSI.
		appTiny := makeOverviewApp(false, repLong, nil, 24, 16)
		tinyOv := appTiny.renderSummaryOverlay()
		assertValidANSISequences(t, tinyOv)

		appTinyNC := makeOverviewApp(true, repLong, nil, 24, 16)
		if strings.ContainsRune(appTinyNC.renderSummaryOverlay(), '\x1b') {
			t.Errorf("tiny NoColor overview leaked ESC byte")
		}
		appNC := makeOverviewApp(true, repLong, nil, 64, 24)
		if strings.ContainsRune(appNC.renderSummaryOverlay(), '\x1b') {
			t.Errorf("narrow NoColor overview leaked ESC byte")
		}
	})
}

var summaryStatRowPattern = regexp.MustCompile(`(\d+)(f)  (\+)(\d+ *)(/)(\-)(\d+ *)  ( *\d+\.\d+)(%)(?:  ([■·]+))?$`)

type summaryStatCols struct {
	fCol     int
	plusCol  int
	slashCol int
	minusCol int
	pctCol   int
	barCol   int
	barText  string
	pctText  string
	statsStr string
}

func parseSummaryStatCols(t *testing.T, line string) summaryStatCols {
	t.Helper()
	idx := summaryStatRowPattern.FindStringSubmatchIndex(line)
	if idx == nil {
		t.Fatalf("line does not match summary stat row format: %q", line)
	}
	cols := summaryStatCols{
		fCol:     lipgloss.Width(line[:idx[4]]),  // group 2: "f"
		plusCol:  lipgloss.Width(line[:idx[6]]),  // group 3: "+"
		slashCol: lipgloss.Width(line[:idx[10]]), // group 5: "/"
		minusCol: lipgloss.Width(line[:idx[12]]), // group 6: "-"
		pctCol:   lipgloss.Width(line[:idx[18]]), // group 9: "%"
		barCol:   -1,
		pctText:  strings.TrimSpace(line[idx[16]:idx[19]]), // groups 8-9: pct value + "%"
		statsStr: line[idx[2]:idx[19]],                     // groups 1-9
	}
	if idx[20] >= 0 {
		cols.barCol = lipgloss.Width(line[:idx[20]]) // group 10: bar
		cols.barText = line[idx[20]:idx[21]]
	}
	return cols
}

func extractModalInnerRows(t *testing.T, overlay string) []string {
	t.Helper()
	plain := stripANSI(overlay)
	var rows []string
	for _, line := range strings.Split(plain, "\n") {
		if !strings.ContainsRune(line, '║') {
			continue
		}
		start := strings.Index(line, "║")
		end := strings.LastIndex(line, "║")
		if end <= start {
			continue
		}
		inner := line[start+len("║") : end]
		if !strings.HasPrefix(inner, "  ") || !strings.HasSuffix(inner, "  ") {
			t.Fatalf("unexpected modal horizontal padding on row %q", inner)
		}
		rows = append(rows, inner[2:len(inner)-2])
	}
	if len(rows) == 0 {
		t.Fatalf("no double-bordered modal rows found in overlay:\n%s", plain)
	}
	return rows
}

func sectionRows(t *testing.T, lines []string, header string) []string {
	t.Helper()
	start := -1
	for i, line := range lines {
		if strings.TrimRight(line, " ") == header {
			start = i + 1
			break
		}
	}
	if start < 0 {
		t.Fatalf("section header %q not found in:\n%s", header, strings.Join(lines, "\n"))
	}
	var out []string
	for i := start; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			break
		}
		out = append(out, lines[i])
	}
	if len(out) == 0 {
		t.Fatalf("section %q has no rows in:\n%s", header, strings.Join(lines, "\n"))
	}
	return out
}

func makeUniformDir(name, filePrefix, ext string, count, totalAdded, totalDeleted int) *model.TreeNode {
	dir := &model.TreeNode{
		Name:     name,
		Path:     name,
		IsDir:    true,
		Files:    count,
		Added:    totalAdded,
		Deleted:  totalDeleted,
		Net:      totalAdded - totalDeleted,
		Expanded: false,
	}
	if count <= 0 {
		return dir
	}
	addBase, addRem := totalAdded/count, totalAdded%count
	delBase, delRem := totalDeleted/count, totalDeleted%count
	dir.Children = make([]*model.TreeNode, 0, count)
	for i := 0; i < count; i++ {
		a := addBase
		d := delBase
		if i == 0 {
			a += addRem
			d += delRem
		}
		fileName := fmt.Sprintf("%s%04d%s", filePrefix, i, ext)
		dir.Children = append(dir.Children, &model.TreeNode{
			Name:    fileName,
			Path:    name + fileName,
			Files:   1,
			Added:   a,
			Deleted: d,
			Net:     a - d,
			Status:  model.FileStatusModified,
		})
	}
	return dir
}

func makeScreenshotScaleReport() *model.TreeReport {
	// Total changes: 43425 + 1300 + 750 + 350 + 225 = 46050
	// pkg/: 43425 / 46050 = 94.2997% -> 94.3%
	return &model.TreeReport{
		Target: ".",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Expanded: true,
			Children: []*model.TreeNode{
				makeUniformDir("pkg/", "core", ".go", 56, 28959, 14466),
				makeUniformDir("docs/", "guide", ".md", 4, 1200, 100),
				makeUniformDir("test/", "case", "_test.go", 6, 600, 150),
				makeUniformDir("cmd/", "main", ".go", 2, 300, 50),
				{Name: "README.md", Path: "README.md", Files: 1, Added: 100, Deleted: 50, Net: 50, Status: model.FileStatusModified},
				{Name: "go.mod", Path: "go.mod", Files: 1, Added: 50, Deleted: 25, Net: 25, Status: model.FileStatusModified},
			},
		},
	}
}

func assertAlignedStatColumns(t *testing.T, label string, rows []string, innerWidth int, checkBar bool) []summaryStatCols {
	t.Helper()
	if len(rows) == 0 {
		t.Fatalf("%s: expected non-empty rows", label)
	}
	cols := make([]summaryStatCols, len(rows))
	for i, row := range rows {
		if w := lipgloss.Width(row); w > innerWidth {
			t.Errorf("%s row %d visual width %d > innerWidth %d: %q", label, i, w, innerWidth, row)
		}
		trimmed := strings.TrimRight(row, " ")
		c := parseSummaryStatCols(t, trimmed)
		cols[i] = c
		if i == 0 {
			continue
		}
		ref := cols[0]
		if c.fCol != ref.fCol || c.plusCol != ref.plusCol || c.slashCol != ref.slashCol || c.minusCol != ref.minusCol || c.pctCol != ref.pctCol {
			t.Errorf("%s row %d columns misaligned vs row 0: got (f=%d, +=%d, /=%d, -=%d, %%=%d) want (%d, %d, %d, %d, %d)\nrow0: %q\nrow%d: %q",
				label, i, c.fCol, c.plusCol, c.slashCol, c.minusCol, c.pctCol,
				ref.fCol, ref.plusCol, ref.slashCol, ref.minusCol, ref.pctCol,
				rows[0], i, row)
		}
		if checkBar && c.barCol != ref.barCol {
			t.Errorf("%s row %d barCol=%d, want %d\nrow0: %q\nrow%d: %q",
				label, i, c.barCol, ref.barCol, rows[0], i, row)
		}
	}
	return cols
}

func TestSummaryStatWidths(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		w := defaultSummaryStatWidths()
		want := summaryStatWidths{files: 3, add: 4, del: 4, pct: 6}
		if w != want {
			t.Fatalf("defaultSummaryStatWidths() = %+v, want %+v", w, want)
		}
		if got := w.statsWidth(); got != 25 {
			t.Fatalf("default statsWidth() = %d, want 25", got)
		}
	})

	t.Run("observe_does_not_shrink_and_expands_independently", func(t *testing.T) {
		tests := []struct {
			name    string
			files   int
			added   int
			deleted int
			pct     float64
			want    summaryStatWidths
		}{
			{
				name:    "zeros_stay_at_default",
				files:   0,
				added:   0,
				deleted: 0,
				pct:     0.0,
				want:    summaryStatWidths{files: 3, add: 4, del: 4, pct: 6},
			},
			{
				name:    "max_4_digit_boundaries_stay_at_default",
				files:   999,
				added:   9999,
				deleted: 9999,
				pct:     100.0,
				want:    summaryStatWidths{files: 3, add: 4, del: 4, pct: 6},
			},
			{
				name:    "files_expands_only",
				files:   1000,
				added:   12,
				deleted: 34,
				pct:     94.3,
				want:    summaryStatWidths{files: 4, add: 4, del: 4, pct: 6},
			},
			{
				name:    "added_expands_only",
				files:   56,
				added:   28959,
				deleted: 9410,
				pct:     70.0,
				want:    summaryStatWidths{files: 3, add: 5, del: 4, pct: 6},
			},
			{
				name:    "deleted_expands_only",
				files:   56,
				added:   9410,
				deleted: 123456,
				pct:     50.0,
				want:    summaryStatWidths{files: 3, add: 4, del: 6, pct: 6},
			},
			{
				name:    "pct_expands_beyond_100_percent",
				files:   1,
				added:   1,
				deleted: 1,
				pct:     1000.0,
				want:    summaryStatWidths{files: 3, add: 4, del: 4, pct: 7},
			},
			{
				name:    "negative_values_account_for_sign",
				files:   -100,
				added:   -1000,
				deleted: -10000,
				pct:     -100.0,
				want:    summaryStatWidths{files: 4, add: 5, del: 6, pct: 7},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				w := defaultSummaryStatWidths()
				w.observe(tc.files, tc.added, tc.deleted, tc.pct)
				if w != tc.want {
					t.Fatalf("after observe(%d, %d, %d, %v): got %+v, want %+v",
						tc.files, tc.added, tc.deleted, tc.pct, w, tc.want)
				}
				formatted := fmt.Sprintf("%*df  +%-*d/-%-*d  %*s",
					w.files, tc.files,
					w.add, tc.added,
					w.del, tc.deleted,
					w.pct, fmt.Sprintf("%5.1f%%", tc.pct))
				if got := w.statsWidth(); got != lipgloss.Width(formatted) {
					t.Errorf("statsWidth() = %d, want formatted width %d (%q)", got, lipgloss.Width(formatted), formatted)
				}
			})
		}
	})

	t.Run("observe_is_monotonic_across_rows", func(t *testing.T) {
		w := defaultSummaryStatWidths()
		w.observe(1234, 123456, 12, 5.0)
		w.observe(2, 3, 98765, 100.0)
		w.observe(1, 1, 1, 1000.0)
		w.observe(0, 0, 0, 0.0)
		want := summaryStatWidths{files: 4, add: 6, del: 5, pct: 7}
		if w != want {
			t.Fatalf("monotonic observe got %+v, want %+v", w, want)
		}
		if got := w.statsWidth(); got != 30 {
			t.Fatalf("statsWidth() = %d, want 30", got)
		}
	})
}

func TestSummaryModal_TopDirectoriesScreenshotWidthAndAlignment(t *testing.T) {
	setTrueColorProfile(t)
	rep := makeScreenshotScaleReport()

	for _, noColor := range []bool{true, false} {
		mode := "truecolor"
		if noColor {
			mode = "nocolor"
		}
		t.Run(mode, func(t *testing.T) {
			app := NewAppModel(rep, Options{NoColor: noColor, RangeLabel: "v0.11.0..HEAD"})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
			app.showSummary = true
			app.summaryPage = summaryPageOverview

			innerW, bodyH := app.summaryModalDims()
			if innerW != 76 {
				t.Fatalf("summaryModalDims() innerWidth = %d, want 76", innerW)
			}

			var topRows []string
			if noColor {
				lines := app.summaryOverviewLinesForHeight(innerW, bodyH)
				topRows = sectionRows(t, lines, "Top Directories:")
			} else {
				overlay := app.renderSummaryOverlay()
				assertValidANSISequences(t, overlay)
				wantPkg := helpAddedStyle.Render("+28959") + helpBodyStyle.Render("/") + helpDeletedStyle.Render("-14466")
				if !strings.Contains(overlay, wantPkg) {
					t.Errorf("colored overlay missing pkg/ styled stats %q", wantPkg)
				}
				topRows = sectionRows(t, extractModalInnerRows(t, overlay), "Top Directories:")
			}

			if len(topRows) != 5 {
				t.Fatalf("expected 5 Top Directories rows, got %d:\n%s", len(topRows), strings.Join(topRows, "\n"))
			}

			cols := assertAlignedStatColumns(t, "Top Directories ("+mode+")", topRows, innerW, false)
			for i, row := range topRows {
				if strings.ContainsRune(row, '…') {
					t.Errorf("row %d unexpectedly truncated: %q", i, row)
				}
				if lipgloss.Width(row) != innerW {
					t.Errorf("row %d width = %d, want exact %d: %q", i, lipgloss.Width(row), innerW, row)
				}
			}
			if cols[0].pctText != "94.3%" || cols[0].statsStr != "56f  +28959/-14466   94.3%" {
				t.Errorf("pkg/ row stats = %q (pct=%q), want %q (94.3%%)",
					cols[0].statsStr, cols[0].pctText, "56f  +28959/-14466   94.3%")
			}
			wantDirPrefixes := []string{"  pkg/ ", "  docs/ ", "  test/ ", "  cmd/ ", "  (root files) "}
			for i, prefix := range wantDirPrefixes {
				if !strings.HasPrefix(topRows[i], prefix) {
					t.Errorf("row %d = %q, want prefix %q", i, topRows[i], prefix)
				}
			}
		})
	}
}

func TestSummaryModal_DomainBalanceDynamicAlignment(t *testing.T) {
	setTrueColorProfile(t)

	cases := []struct {
		name         string
		report       *model.TreeReport
		wantCodeStat string
		wantTestStat string
		wantZeroStat string
		wantAddToken string
		wantDelToken string
		wantZeroAdd  string
		wantZeroDel  string
	}{
		{
			name: "mixed_5_and_4_digit_diff_stats",
			report: &model.TreeReport{
				Target: ".",
				Root: &model.TreeNode{
					Name:     ".",
					Path:     ".",
					IsDir:    true,
					Expanded: true,
					Children: []*model.TreeNode{
						makeUniformDir("pkg/", "app", ".go", 42, 21933, 9410),
						makeUniformDir("test/", "app", "_test.go", 14, 8412, 5107),
					},
				},
			},
			wantCodeStat: "42f  +21933/-9410",
			wantTestStat: "14f  +8412 /-5107",
			wantZeroStat: " 0f  +0    /-0   ",
			wantAddToken: "+21933",
			wantDelToken: "-9410",
			wantZeroAdd:  "+0    ",
			wantZeroDel:  "-0   ",
		},
		{
			name: "files_ge_1000_with_mixed_diff_stats",
			report: &model.TreeReport{
				Target: ".",
				Root: &model.TreeNode{
					Name:     ".",
					Path:     ".",
					IsDir:    true,
					Expanded: true,
					Children: []*model.TreeNode{
						makeUniformDir("pkg/", "app", ".go", 1050, 21933, 9410),
						makeUniformDir("test/", "app", "_test.go", 12, 8412, 5107),
					},
				},
			},
			wantCodeStat: "1050f  +21933/-9410",
			wantTestStat: "  12f  +8412 /-5107",
			wantZeroStat: "   0f  +0    /-0   ",
			wantAddToken: "+21933",
			wantDelToken: "-9410",
			wantZeroAdd:  "+0    ",
			wantZeroDel:  "-0   ",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, noColor := range []bool{true, false} {
				mode := "truecolor"
				if noColor {
					mode = "nocolor"
				}
				t.Run(mode, func(t *testing.T) {
					app := NewAppModel(tc.report, Options{NoColor: noColor})
					_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
					app.showSummary = true
					app.summaryPage = summaryPageOverview
					innerW, bodyH := app.summaryModalDims()

					var domRows []string
					if noColor {
						lines := app.summaryOverviewLinesForHeight(innerW, bodyH)
						domRows = sectionRows(t, lines, "Domain Balance (by changed lines):")
					} else {
						overlay := app.renderSummaryOverlay()
						assertValidANSISequences(t, overlay)
						wantCodeColored := helpAddedStyle.Render(tc.wantAddToken) + helpBodyStyle.Render("/") + helpDeletedStyle.Render(tc.wantDelToken)
						if !strings.Contains(overlay, wantCodeColored) {
							t.Errorf("overlay missing colored Code stats %q", wantCodeColored)
						}
						if strings.Contains(overlay, helpAddedStyle.Render(tc.wantZeroAdd)) {
							t.Errorf("overlay unexpectedly colored zero added token %q", tc.wantZeroAdd)
						}
						if strings.Contains(overlay, helpDeletedStyle.Render(tc.wantZeroDel)) {
							t.Errorf("overlay unexpectedly colored zero deleted token %q", tc.wantZeroDel)
						}
						domRows = sectionRows(t, extractModalInnerRows(t, overlay), "Domain Balance (by changed lines):")
					}

					if len(domRows) != 5 {
						t.Fatalf("expected 5 Domain Balance rows, got %d:\n%s", len(domRows), strings.Join(domRows, "\n"))
					}
					cols := assertAlignedStatColumns(t, "Domain Balance ("+mode+")", domRows, innerW, true)
					for i, c := range cols {
						if c.barCol < 0 || lipgloss.Width(c.barText) != summaryBarWidth {
							t.Errorf("row %d bar = %q (col=%d), want width %d", i, c.barText, c.barCol, summaryBarWidth)
						}
					}
					if !strings.Contains(domRows[0], tc.wantCodeStat) {
						t.Errorf("Code row = %q, want substring %q", domRows[0], tc.wantCodeStat)
					}
					if !strings.Contains(domRows[1], tc.wantTestStat) {
						t.Errorf("Tests row = %q, want substring %q", domRows[1], tc.wantTestStat)
					}
					if !strings.Contains(domRows[3], tc.wantZeroStat) {
						t.Errorf("Docs row = %q, want substring %q", domRows[3], tc.wantZeroStat)
					}
				})
			}
		})
	}
}

func TestSummaryModal_TopDirectoriesLongNamesAndLargeStats(t *testing.T) {
	setTrueColorProfile(t)

	const (
		longASCII = "very/long/nested/directory/name/that/definitely/exceeds/available/width/"
		longCJK   = "機能開発/とても長い日本語ディレクトリ名/さらに深い階層/サブモジュール/"
		mixedCJK  = "a日本語テストディレクトリ名がとても長くて幅を超えるケース/"
	)

	rep := &model.TreeReport{
		Target: ".",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Expanded: true,
			Children: []*model.TreeNode{
				makeUniformDir(longASCII, "big", ".go", 1234, 123456, 98765),
				makeUniformDir(longCJK, "jp", ".go", 56, 28959, 14466),
				makeUniformDir(mixedCJK, "mx", ".go", 10, 12345, 6789),
				makeUniformDir("tiny/", "ok", ".go", 1, 5, 2),
			},
		},
	}

	for _, noColor := range []bool{true, false} {
		mode := "truecolor"
		if noColor {
			mode = "nocolor"
		}
		t.Run(mode, func(t *testing.T) {
			app := NewAppModel(rep, Options{NoColor: noColor})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 36})
			app.showSummary = true
			app.summaryPage = summaryPageOverview
			innerW, bodyH := app.summaryModalDims()

			var topRows []string
			if noColor {
				topRows = sectionRows(t, app.summaryOverviewLinesForHeight(innerW, bodyH), "Top Directories:")
			} else {
				overlay := app.renderSummaryOverlay()
				assertValidANSISequences(t, overlay)
				wantBig := helpAddedStyle.Render("+123456") + helpBodyStyle.Render("/") + helpDeletedStyle.Render("-98765")
				if !strings.Contains(overlay, wantBig) {
					t.Errorf("overlay missing intact colored 6-digit stats %q", wantBig)
				}
				topRows = sectionRows(t, extractModalInnerRows(t, overlay), "Top Directories:")
			}

			if len(topRows) != 4 {
				t.Fatalf("expected 4 Top Directories rows, got %d:\n%s", len(topRows), strings.Join(topRows, "\n"))
			}

			cols := assertAlignedStatColumns(t, "Top Directories long names ("+mode+")", topRows, innerW, false)
			for i, row := range topRows {
				if lipgloss.Width(row) != innerW {
					t.Errorf("row %d width = %d, want exact %d: %q", i, lipgloss.Width(row), innerW, row)
				}
			}
			// Only the 3 long directory names should be truncated with ellipsis; stats and % stay intact.
			for i := 0; i < 3; i++ {
				if !strings.ContainsRune(topRows[i], '…') {
					t.Errorf("row %d directory name should be truncated with ellipsis: %q", i, topRows[i])
				}
				if strings.ContainsRune(cols[i].statsStr, '…') {
					t.Errorf("row %d stats were truncated: %q", i, cols[i].statsStr)
				}
			}
			if strings.ContainsRune(topRows[3], '…') {
				t.Errorf("short dir tiny/ should not be truncated: %q", topRows[3])
			}
			wantStats := []string{
				"1234f  +123456/-98765   78.0%",
				"  56f  +28959 /-14466   15.2%",
				"  10f  +12345 /-6789     6.7%",
				"   1f  +5     /-2        0.0%",
			}
			for i, want := range wantStats {
				if !strings.HasSuffix(topRows[i], "  "+want) {
					t.Errorf("row %d = %q, want suffix %q", i, topRows[i], "  "+want)
				}
			}
		})
	}
}

func TestSummaryModal_NarrowBoundariesForDynamicColumns(t *testing.T) {
	setTrueColorProfile(t)

	hugeRep := &model.TreeReport{
		Target: ".",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Expanded: true,
			Children: []*model.TreeNode{
				makeUniformDir("pkg/", "huge", ".go", 1234, 123456, 654321),
				makeUniformDir("docs/", "doc", ".md", 10, 50, 20),
			},
		},
	}

	t.Run("domain_balance_bar_clamping_huge_stats", func(t *testing.T) {
		// statsWidth = (4+1)+2+(1+6)+1+(1+6)+2+6 = 30
		// domainFixedWithBarSep = 2+12+2+30+2 = 48
		// Fixed width without bar separator = 46.
		tests := []struct {
			innerWidth    int
			wantBarW      int
			expectPctFull bool
		}{
			{innerWidth: 60, wantBarW: 12, expectPctFull: true}, // barW=14 clamped to 12
			{innerWidth: 53, wantBarW: 5, expectPctFull: true},  // barW=8 clamped to 5
			{innerWidth: 49, wantBarW: 1, expectPctFull: true},  // minimum positive bar width
			{innerWidth: 48, wantBarW: 0, expectPctFull: true},  // exact boundary where separator+bar omitted
			{innerWidth: 46, wantBarW: 0, expectPctFull: true},  // exact fit without bar separator
			{innerWidth: 45, wantBarW: 0, expectPctFull: false}, // narrower than fixed text: truncates without panic
		}
		for _, tc := range tests {
			t.Run(fmt.Sprintf("innerWidth_%d", tc.innerWidth), func(t *testing.T) {
				for _, noColor := range []bool{true, false} {
					app := NewAppModel(hugeRep, Options{NoColor: noColor})
					// summaryModalDims clamps innerWidth = m.width - 6 when m.width - 6 < 76 (floor 20).
					app.width = tc.innerWidth + 6
					app.height = 36
					app.showSummary = true
					app.summaryPage = summaryPageOverview

					innerW, bodyH := app.summaryModalDims()
					if innerW != tc.innerWidth {
						t.Fatalf("summaryModalDims() innerW = %d, want %d", innerW, tc.innerWidth)
					}

					plainLines := app.summaryOverviewLinesForHeight(innerW, bodyH)
					plainDom := sectionRows(t, plainLines, "Domain Balance (by changed lines):")
					for i, row := range plainDom {
						if w := lipgloss.Width(row); w > innerW {
							t.Errorf("plain row %d width %d > %d: %q", i, w, innerW, row)
						}
						if tc.wantBarW == 0 {
							if strings.ContainsAny(row, "■·") {
								t.Errorf("row %d unexpectedly rendered bar when domainBarW=0: %q", i, row)
							}
							if tc.expectPctFull && !strings.HasSuffix(row, "%") {
								t.Errorf("row %d should end cleanly with %% (no trailing bar separator): %q", i, row)
							}
						}
					}

					if tc.expectPctFull {
						cols := assertAlignedStatColumns(t, fmt.Sprintf("domain w=%d", innerW), plainDom, innerW, tc.wantBarW > 0)
						for i, c := range cols {
							if lipgloss.Width(c.barText) != tc.wantBarW {
								t.Errorf("row %d barText=%q width=%d, want %d", i, c.barText, lipgloss.Width(c.barText), tc.wantBarW)
							}
						}
					}

					if !noColor {
						overlay := app.renderSummaryOverlay()
						assertValidANSISequences(t, overlay)
						ovDom := sectionRows(t, extractModalInnerRows(t, overlay), "Domain Balance (by changed lines):")
						for i, row := range ovDom {
							if w := lipgloss.Width(row); w > innerW {
								t.Errorf("overlay row %d width %d > %d: %q", i, w, innerW, row)
							}
						}
						if tc.expectPctFull {
							ovCols := assertAlignedStatColumns(t, fmt.Sprintf("domain overlay w=%d", innerW), ovDom, innerW, tc.wantBarW > 0)
							for i, c := range ovCols {
								if lipgloss.Width(c.barText) != tc.wantBarW {
									t.Errorf("overlay row %d barText=%q width=%d, want %d", i, c.barText, lipgloss.Width(c.barText), tc.wantBarW)
								}
							}
						}
					}
				}
			})
		}
	})

	t.Run("domain_balance_bar_clamping_default_stats", func(t *testing.T) {
		smallRep := &model.TreeReport{
			Target: ".",
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Expanded: true,
				Children: []*model.TreeNode{
					makeUniformDir("pkg/", "a", ".go", 2, 10, 5),
				},
			},
		}
		// statsWidth = 25, domainFixedWithBarSep = 43, fixed without bar = 41.
		for _, tc := range []struct {
			innerWidth int
			wantBarW   int
		}{
			{innerWidth: 50, wantBarW: 7}, // barW=8 clamped to 7
			{innerWidth: 43, wantBarW: 0}, // separator+bar omitted
		} {
			app := NewAppModel(smallRep, Options{NoColor: true})
			lines := app.summaryOverviewLinesForHeight(tc.innerWidth, 24)
			domRows := sectionRows(t, lines, "Domain Balance (by changed lines):")
			cols := assertAlignedStatColumns(t, fmt.Sprintf("small domain w=%d", tc.innerWidth), domRows, tc.innerWidth, tc.wantBarW > 0)
			for i, c := range cols {
				if lipgloss.Width(c.barText) != tc.wantBarW {
					t.Errorf("w=%d row %d bar width = %d, want %d", tc.innerWidth, i, lipgloss.Width(c.barText), tc.wantBarW)
				}
			}
			if tc.wantBarW == 0 {
				for i, row := range domRows {
					if !strings.HasSuffix(row, "%") || strings.ContainsAny(row, "■·") {
						t.Errorf("w=%d row %d should omit bar separator cleanly: %q", tc.innerWidth, i, row)
					}
				}
			}
		}
	})

	t.Run("top_directories_pathW_floor_and_extreme_widths", func(t *testing.T) {
		// statsWidth = 30, fixedCols = 2+2+30 = 34.
		// At innerWidth=44, pathW == 10 (exact floor boundary; full stats fit).
		// At innerWidth < 44, pathW clamps to 10 and line truncates to innerWidth without panic.
		for _, tc := range []struct {
			innerWidth    int
			expectPctFull bool
			useOverlay    bool
		}{
			{innerWidth: 44, expectPctFull: true, useOverlay: true},
			{innerWidth: 43, expectPctFull: false, useOverlay: true},
			{innerWidth: 20, expectPctFull: false, useOverlay: true},
			{innerWidth: 10, expectPctFull: false, useOverlay: false},
			{innerWidth: 1, expectPctFull: false, useOverlay: false},
		} {
			t.Run(fmt.Sprintf("innerWidth_%d", tc.innerWidth), func(t *testing.T) {
				app := NewAppModel(hugeRep, Options{NoColor: false})
				lines := app.summaryOverviewLinesForHeight(tc.innerWidth, 24)
				topRows := sectionRows(t, lines, "Top Directories:")
				for i, row := range topRows {
					if w := lipgloss.Width(row); w > tc.innerWidth {
						t.Errorf("row %d width %d > innerWidth %d: %q", i, w, tc.innerWidth, row)
					}
				}
				if tc.expectPctFull {
					assertAlignedStatColumns(t, "top dirs floor w=44", topRows, tc.innerWidth, false)
					if !strings.HasSuffix(topRows[0], "  1234f  +123456/-654321  100.0%") {
						t.Errorf("w=44 pkg/ row = %q, want intact 100.0%% stats suffix", topRows[0])
					}
				}
				if tc.useOverlay {
					app.width = tc.innerWidth + 6
					app.height = 36
					app.showSummary = true
					app.summaryPage = summaryPageOverview
					overlay := app.renderSummaryOverlay()
					assertValidANSISequences(t, overlay)
					ovTop := sectionRows(t, extractModalInnerRows(t, overlay), "Top Directories:")
					for i, row := range ovTop {
						if w := lipgloss.Width(row); w > tc.innerWidth {
							t.Errorf("overlay row %d width %d > innerWidth %d: %q", i, w, tc.innerWidth, row)
						}
					}
				}
			})
		}
	})
}

func TestSummaryModal_FourDigitBackwardCompatibility(t *testing.T) {
	setTrueColorProfile(t)

	cases := []struct {
		name         string
		report       *model.TreeReport
		wantTopRows  []string
		wantDomCode  string
		wantDomTest  string
		wantColorAdd string
		wantColorDel string
	}{
		{
			name: "at_max_3_and_4_digit_boundaries",
			report: &model.TreeReport{
				Target: ".",
				Root: &model.TreeNode{
					Name:     ".",
					Path:     ".",
					IsDir:    true,
					Expanded: true,
					Children: []*model.TreeNode{
						makeUniformDir("pkg/", "f", ".go", 999, 9999, 9999),
						makeUniformDir("test/", "t", "_test.go", 1, 5, 0),
					},
				},
			},
			wantTopRows: []string{
				"999f  +9999/-9999  100.0%",
				"  1f  +5   /-0       0.0%",
			},
			wantDomCode:  "999f  +9999/-9999  100.0%",
			wantDomTest:  "  1f  +5   /-0       0.0%",
			wantColorAdd: "+9999",
			wantColorDel: "-9999",
		},
		{
			name: "small_values_keep_default_padding",
			report: &model.TreeReport{
				Target: ".",
				Root: &model.TreeNode{
					Name:     ".",
					Path:     ".",
					IsDir:    true,
					Expanded: true,
					Children: []*model.TreeNode{
						makeUniformDir("pkg/", "f", ".go", 1, 10, 5),
					},
				},
			},
			wantTopRows: []string{
				"  1f  +10  /-5     100.0%",
			},
			wantDomCode:  "  1f  +10  /-5     100.0%",
			wantDomTest:  "  0f  +0   /-0       0.0%",
			wantColorAdd: "+10  ",
			wantColorDel: "-5   ",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appPlain := NewAppModel(tc.report, Options{NoColor: true})
			lines := appPlain.summaryOverviewLinesForHeight(76, 24)
			domRows := sectionRows(t, lines, "Domain Balance (by changed lines):")
			topRows := sectionRows(t, lines, "Top Directories:")

			domCols := assertAlignedStatColumns(t, "Domain Balance 4-digit", domRows, 76, true)
			wantCodePrefix := "  " + padRightToWidth(model.DomainCode.Label(), summaryDomainLabelWidth) + "  " + tc.wantDomCode + "  "
			wantTestPrefix := "  " + padRightToWidth(model.DomainTest.Label(), summaryDomainLabelWidth) + "  " + tc.wantDomTest + "  "
			if !strings.HasPrefix(domRows[0], wantCodePrefix) {
				t.Errorf("Domain Code row = %q, want prefix %q", domRows[0], wantCodePrefix)
			}
			if !strings.HasPrefix(domRows[1], wantTestPrefix) {
				t.Errorf("Domain Tests row = %q, want prefix %q", domRows[1], wantTestPrefix)
			}
			for i, c := range domCols {
				if lipgloss.Width(c.barText) != summaryBarWidth {
					t.Errorf("Domain row %d bar width at innerWidth=76 = %d, want %d", i, lipgloss.Width(c.barText), summaryBarWidth)
				}
			}

			assertAlignedStatColumns(t, "Top Directories 4-digit", topRows, 76, false)
			for i, want := range tc.wantTopRows {
				if !strings.HasSuffix(topRows[i], "  "+want) {
					t.Errorf("Top Dir row %d = %q, want suffix %q", i, topRows[i], "  "+want)
				}
			}

			// At innerWidth=59 (< 60), bar width stays 8 for <= 4-digit stats.
			lines59 := appPlain.summaryOverviewLinesForHeight(59, 24)
			domRows59 := sectionRows(t, lines59, "Domain Balance (by changed lines):")
			domCols59 := assertAlignedStatColumns(t, "Domain Balance w=59", domRows59, 59, true)
			for i, c := range domCols59 {
				if lipgloss.Width(c.barText) != 8 {
					t.Errorf("Domain row %d bar width at innerWidth=59 = %d, want 8", i, lipgloss.Width(c.barText))
				}
			}

			// Colored overlay matches exact padded tokens.
			appColor := NewAppModel(tc.report, Options{NoColor: false})
			appColor.width = 100
			appColor.height = 36
			appColor.showSummary = true
			appColor.summaryPage = summaryPageOverview
			overlay := appColor.renderSummaryOverlay()
			assertValidANSISequences(t, overlay)
			wantPair := helpAddedStyle.Render(tc.wantColorAdd) + helpBodyStyle.Render("/") + helpDeletedStyle.Render(tc.wantColorDel)
			if !strings.Contains(overlay, wantPair) {
				t.Errorf("overlay missing exact 4-digit padded colored token %q", wantPair)
			}
		})
	}
}
