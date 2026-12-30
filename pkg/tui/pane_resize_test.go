package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func newPaneResizeTestApp(noColor bool, width, height int) *AppModel {
	date := time.Date(2025, 6, 15, 9, 30, 0, 0, time.UTC)
	hash := "1234567890abcdef1234567890abcdef12345678"
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   noColor,
		SortField: model.SortAdded,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,2 +1,2 @@\n-old alpha\n+new alpha beta gamma delta\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{
						LineNo: 1,
						Text:   "alpha line content",
						Blame: model.BlameLine{
							Hash:       "1234567",
							FullHash:   hash,
							AuthorName: "Alice",
							Date:       date,
						},
					},
				},
			}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,2 +1,2 @@\n-old drill\n+new drill beta gamma delta\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return app
}

func enterLoadedDrill(t *testing.T, app *AppModel, hash string) {
	t.Helper()
	cmd := app.enterCommitDrilldown(hash)
	if cmd != nil {
		_, next := app.Update(cmd())
		if next != nil {
			_, _ = app.Update(next())
		}
	}
	if app.drill == nil {
		t.Fatalf("expected commit drill-down to be active")
	}
	if app.drill.loading || app.drill.report == nil {
		t.Fatalf("expected commit drill-down report to be loaded")
	}
}

func moveDrillToPath(t *testing.T, app *AppModel, target string) {
	t.Helper()
	for i, fn := range app.drill.visibleNodes {
		if fn.node != nil && fn.node.Path == target {
			app.drill.cursor = i
			cmd := app.onDrillSelectionChanged()
			if cmd != nil {
				_, _ = app.Update(cmd())
			}
			return
		}
	}
	t.Fatalf("drill path %q not found in visibleNodes", target)
}

func pressPaneKey(app *AppModel, r rune) {
	_, _ = app.Update(keyRune(r))
}

func TestAppModel_PaneWidthBasicStepsAndReset(t *testing.T) {
	cases := []struct {
		name     string
		width    int
		focus    paneFocus
		baseLeft int
	}{
		{name: "standard_100_tree", width: 100, focus: focusTree, baseLeft: 60},
		{name: "standard_100_detail", width: 100, focus: focusDetail, baseLeft: 30},
		{name: "standard_159_tree", width: 159, focus: focusTree, baseLeft: (159 * 60) / 100},
		{name: "standard_159_detail", width: 159, focus: focusDetail, baseLeft: (159 * 30) / 100},
		{name: "wide_160_tree", width: 160, focus: focusTree, baseLeft: (160 * wideLeftRatio) / 100},
		{name: "wide_160_detail", width: 160, focus: focusDetail, baseLeft: (160 * wideLeftRatio) / 100},
		{name: "wide_250_tree", width: 250, focus: focusTree, baseLeft: wideMaxLeftWidth},
		{name: "wide_250_detail", width: 250, focus: focusDetail, baseLeft: wideMaxLeftWidth},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newPaneResizeTestApp(true, tc.width, 30)
			if tc.focus == focusDetail {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			}
			if app.focus != tc.focus {
				t.Fatalf("focus = %v, want %v", app.focus, tc.focus)
			}

			_, left, right, rightInner := app.paneDimensions()
			if left != tc.baseLeft {
				t.Fatalf("initial left = %d, want %d", left, tc.baseLeft)
			}
			if right != tc.width-tc.baseLeft-5 || rightInner != right-4 {
				t.Fatalf("initial right/inner = %d/%d, want %d/%d", right, rightInner, tc.width-tc.baseLeft-5, tc.width-tc.baseLeft-9)
			}

			// Step wider (+4).
			pressPaneKey(app, '>')
			if app.paneWidthOffset != paneWidthStep {
				t.Fatalf("after '>': offset = %d, want %d", app.paneWidthOffset, paneWidthStep)
			}
			_, left, right, rightInner = app.paneDimensions()
			if left != tc.baseLeft+paneWidthStep {
				t.Fatalf("after '>': left = %d, want %d", left, tc.baseLeft+paneWidthStep)
			}
			if app.detailViewport.Width != rightInner || right != tc.width-left-5 {
				t.Fatalf("after '>': vpWidth=%d rightInner=%d right=%d", app.detailViewport.Width, rightInner, right)
			}

			// Step wider again (+8).
			pressPaneKey(app, '>')
			if app.paneWidthOffset != 2*paneWidthStep {
				t.Fatalf("after second '>': offset = %d, want %d", app.paneWidthOffset, 2*paneWidthStep)
			}
			_, left, _, rightInner = app.paneDimensions()
			if left != tc.baseLeft+2*paneWidthStep || app.detailViewport.Width != rightInner {
				t.Fatalf("after second '>': left=%d vpWidth=%d want %d/%d", left, app.detailViewport.Width, tc.baseLeft+2*paneWidthStep, rightInner)
			}

			// Step narrower back to +4, 0, -4.
			pressPaneKey(app, '<')
			if app.paneWidthOffset != paneWidthStep {
				t.Fatalf("after first '<': offset = %d, want %d", app.paneWidthOffset, paneWidthStep)
			}
			pressPaneKey(app, '<')
			if app.paneWidthOffset != 0 {
				t.Fatalf("after second '<': offset = %d, want 0", app.paneWidthOffset)
			}
			pressPaneKey(app, '<')
			if app.paneWidthOffset != -paneWidthStep {
				t.Fatalf("after third '<': offset = %d, want %d", app.paneWidthOffset, -paneWidthStep)
			}
			_, left, right, rightInner = app.paneDimensions()
			if left != tc.baseLeft-paneWidthStep || right != tc.width-left-5 || app.detailViewport.Width != rightInner {
				t.Fatalf("after third '<': left=%d right=%d vpWidth=%d", left, right, app.detailViewport.Width)
			}

			// Reset (=) restores default width and syncs viewport.
			pressPaneKey(app, '=')
			if app.paneWidthOffset != 0 {
				t.Fatalf("after '=': offset = %d, want 0", app.paneWidthOffset)
			}
			_, left, _, rightInner = app.paneDimensions()
			if left != tc.baseLeft || app.detailViewport.Width != rightInner {
				t.Fatalf("after '=': left=%d vpWidth=%d want %d/%d", left, app.detailViewport.Width, tc.baseLeft, rightInner)
			}
		})
	}
}

func TestAppModel_PaneWidthSharedAcrossCommitDrilldown(t *testing.T) {
	app := newPaneResizeTestApp(true, 120, 30)
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))

	// Adjust in main view (+8), then enter drill-down.
	pressPaneKey(app, '>')
	pressPaneKey(app, '>')
	if app.paneWidthOffset != 8 {
		t.Fatalf("main offset = %d, want 8", app.paneWidthOffset)
	}

	enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
	if app.paneWidthOffset != 8 {
		t.Fatalf("drill entry lost offset: got %d, want 8", app.paneWidthOffset)
	}
	_, drillLeft, _, drillRightInner := app.paneDimensionsForFocus(app.drill.focus)
	wantTreeLeft := (120*60)/100 + 8
	if drillLeft != wantTreeLeft || app.drill.detailViewport.Width != drillRightInner {
		t.Fatalf("drill Files initial dims: left=%d vpWidth=%d want %d/%d", drillLeft, app.drill.detailViewport.Width, wantTreeLeft, drillRightInner)
	}

	// Adjust in Commit Files focus (+12).
	pressPaneKey(app, '>')
	if app.paneWidthOffset != 12 {
		t.Fatalf("drill Files offset = %d, want 12", app.paneWidthOffset)
	}
	_, drillLeft, _, drillRightInner = app.paneDimensionsForFocus(focusTree)
	if drillLeft != (120*60)/100+12 || app.drill.detailViewport.Width != drillRightInner {
		t.Fatalf("after '>' in Commit Files: left=%d vpWidth=%d want %d/%d", drillLeft, app.drill.detailViewport.Width, (120*60)/100+12, drillRightInner)
	}

	// Switch to Commit Info (root dir is selected by default) and resize (-4 => +8).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.drill.focus != focusDetail || !app.drill.currentNode().IsDir {
		t.Fatalf("expected Commit Info directory focus, got focus=%v curr=%v", app.drill.focus, app.drill.currentNode())
	}
	pressPaneKey(app, '<')
	if app.paneWidthOffset != 8 {
		t.Fatalf("drill Info offset = %d, want 8", app.paneWidthOffset)
	}
	_, drillLeft, _, drillRightInner = app.paneDimensionsForFocus(focusDetail)
	if drillLeft != (120*30)/100+8 || app.drill.detailViewport.Width != drillRightInner {
		t.Fatalf("after '<' in Commit Info: left=%d vpWidth=%d want %d/%d", drillLeft, app.drill.detailViewport.Width, (120*30)/100+8, drillRightInner)
	}

	// Select a file and adjust in Commit Diff focus (-4 => +4).
	moveDrillToPath(t, app, "pkg/add.go")
	pressPaneKey(app, '<')
	if app.paneWidthOffset != 4 {
		t.Fatalf("drill Diff offset = %d, want 4", app.paneWidthOffset)
	}
	_, drillLeft, _, drillRightInner = app.paneDimensionsForFocus(focusDetail)
	if drillLeft != (120*30)/100+4 || app.drill.detailViewport.Width != drillRightInner {
		t.Fatalf("after '<' in Commit Diff: left=%d vpWidth=%d want %d/%d", drillLeft, app.drill.detailViewport.Width, (120*30)/100+4, drillRightInner)
	}

	// Exit drill-down and confirm main view inherits offset +4 and updates layout.
	exitCmd := app.exitCommitDrilldownCmd()
	if exitCmd != nil {
		_, _ = app.Update(exitCmd())
	}
	if app.drill != nil {
		t.Fatalf("expected drill to be nil after exit")
	}
	if app.paneWidthOffset != 4 {
		t.Fatalf("main offset after drill exit = %d, want 4", app.paneWidthOffset)
	}
	_, mainLeft, _, mainRightInner := app.paneDimensions()
	if mainLeft != (120*60)/100+4 || app.detailViewport.Width != mainRightInner {
		t.Fatalf("main dims after drill exit: left=%d vpWidth=%d want %d/%d", mainLeft, app.detailViewport.Width, (120*60)/100+4, mainRightInner)
	}

	// Reset inside drill-down persists when exiting back to main view.
	enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
	pressPaneKey(app, '=')
	if app.paneWidthOffset != 0 {
		t.Fatalf("expected '=' in drill to reset offset to 0, got %d", app.paneWidthOffset)
	}
	_ = app.exitCommitDrilldownCmd()
	if app.paneWidthOffset != 0 {
		t.Fatalf("expected main offset 0 after drill reset, got %d", app.paneWidthOffset)
	}
}

func TestAppModel_PaneWidthClampBounds(t *testing.T) {
	cases := []struct {
		name        string
		width       int
		focus       paneFocus
		wantMinLeft int
		wantMaxLeft int
	}{
		{name: "exact_min_two_pane_80_tree", width: minTwoPaneWidth, focus: focusTree, wantMinLeft: 20, wantMaxLeft: 65},
		{name: "exact_min_two_pane_80_detail", width: minTwoPaneWidth, focus: focusDetail, wantMinLeft: 20, wantMaxLeft: 65},
		{name: "wide_160_tree", width: wideTwoPaneWidth, focus: focusTree, wantMinLeft: 20, wantMaxLeft: 145},
		{name: "wide_160_detail", width: wideTwoPaneWidth, focus: focusDetail, wantMinLeft: 20, wantMaxLeft: 145},
		{name: "very_wide_250_allows_past_wideMaxLeftWidth", width: 250, focus: focusTree, wantMinLeft: 20, wantMaxLeft: 235},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newPaneResizeTestApp(true, tc.width, 30)
			if tc.focus == focusDetail {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			}

			minLeft, maxLeft := app.paneLeftWidthBounds()
			if minLeft != tc.wantMinLeft || maxLeft != tc.wantMaxLeft {
				t.Fatalf("bounds = (%d, %d), want (%d, %d)", minLeft, maxLeft, tc.wantMinLeft, tc.wantMaxLeft)
			}

			// Hammer left to lower clamp wall.
			for i := 0; i < 100; i++ {
				pressPaneKey(app, '<')
			}
			_, left, right, rightInner := app.paneDimensions()
			if left != tc.wantMinLeft {
				t.Fatalf("lower clamp left = %d, want %d", left, tc.wantMinLeft)
			}
			if right != tc.width-tc.wantMinLeft-5 || rightInner != right-4 {
				t.Fatalf("lower clamp right/inner = %d/%d", right, rightInner)
			}
			if app.adjustPaneWidth(-paneWidthStep) {
				t.Fatalf("adjustPaneWidth(-4) at lower wall should return false")
			}
			// View must stay within terminal width at lower clamp.
			for i, line := range strings.Split(app.View(), "\n") {
				if w := lipgloss.Width(line); w > tc.width {
					t.Errorf("lower clamp view line %d width = %d > %d", i, w, tc.width)
				}
			}

			// Hammer right to upper clamp wall.
			for i := 0; i < 100; i++ {
				pressPaneKey(app, '>')
			}
			_, left, right, rightInner = app.paneDimensions()
			if left != tc.wantMaxLeft {
				t.Fatalf("upper clamp left = %d, want %d", left, tc.wantMaxLeft)
			}
			if right != minRightPaneWidth {
				t.Fatalf("upper clamp right = %d, want minRightPaneWidth (%d)", right, minRightPaneWidth)
			}
			if rightInner != 6 || app.detailViewport.Width != 6 {
				t.Fatalf("upper clamp rightInner/vpWidth = %d/%d, want 6/6", rightInner, app.detailViewport.Width)
			}
			if app.adjustPaneWidth(paneWidthStep) {
				t.Fatalf("adjustPaneWidth(+4) at upper wall should return false")
			}
			for i, line := range strings.Split(app.View(), "\n") {
				if w := lipgloss.Width(line); w > tc.width {
					t.Errorf("upper clamp view line %d width = %d > %d", i, w, tc.width)
				}
			}
		})
	}

	t.Run("paneLeftWidthBounds_tiny_width_no_inversion", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 30, 20)
		minLeft, maxLeft := app.paneLeftWidthBounds()
		if minLeft != 15 || maxLeft != 15 {
			t.Fatalf("width=30 bounds = (%d, %d), want (15, 15)", minLeft, maxLeft)
		}
	})

	t.Run("clampInt_helper", func(t *testing.T) {
		if got := clampInt(5, 10, 20); got != 10 {
			t.Fatalf("clampInt(5,10,20) = %d, want 10", got)
		}
		if got := clampInt(25, 10, 20); got != 20 {
			t.Fatalf("clampInt(25,10,20) = %d, want 20", got)
		}
		if got := clampInt(15, 10, 20); got != 15 {
			t.Fatalf("clampInt(15,10,20) = %d, want 15", got)
		}
	})
}

func TestAppModel_PaneWidthClampWallNoOpProtection(t *testing.T) {
	t.Run("tab_focus_switch_preserves_offset_at_lower_wall", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		// focusTree base=60, min=20 -> hammer left to offset=-40.
		for i := 0; i < 20; i++ {
			pressPaneKey(app, '<')
		}
		if app.paneWidthOffset != -40 {
			t.Fatalf("offset = %d, want -40", app.paneWidthOffset)
		}

		// Switch to focusDetail (base=30); clamped left is already 20.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, left, _, _ := app.paneDimensions()
		if left != minLeftPaneWidth {
			t.Fatalf("focusDetail clamped left = %d, want %d", left, minLeftPaneWidth)
		}

		// Pressing '<' further must be a no-op and NOT overwrite offset to -10.
		if app.adjustPaneWidth(-paneWidthStep) {
			t.Fatalf("expected adjustPaneWidth(-4) to return false at lower wall after Tab")
		}
		pressPaneKey(app, '<')
		if app.paneWidthOffset != -40 {
			t.Fatalf("offset corrupted at lower wall after Tab: got %d, want -40", app.paneWidthOffset)
		}

		// Switching back to focusTree must still apply offset -40 (left=20, not 50).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, left, _, _ = app.paneDimensions()
		if left != 20 {
			t.Fatalf("focusTree left after returning = %d, want 20", left)
		}

		// Stepping away from the lower wall after Tab switch must move immediately (no dead press).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // focusDetail (base=30, clamped left=20)
		pressPaneKey(app, '>')
		_, left, _, _ = app.paneDimensions()
		if left != 24 || app.paneWidthOffset != -6 {
			t.Fatalf("step away from lower wall after Tab: left=%d offset=%d, want 24/-6", left, app.paneWidthOffset)
		}
	})

	t.Run("tab_focus_switch_preserves_offset_at_upper_wall", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		// Switch to focusDetail (base=30, max=85) -> hammer right to offset=+55.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		for i := 0; i < 20; i++ {
			pressPaneKey(app, '>')
		}
		if app.paneWidthOffset != 55 {
			t.Fatalf("offset = %d, want 55", app.paneWidthOffset)
		}

		// Switch to focusTree (base=60); clamped left is already 85.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, left, _, _ := app.paneDimensions()
		if left != 85 {
			t.Fatalf("focusTree clamped left = %d, want 85", left)
		}

		// Pressing '>' further must be a no-op and NOT overwrite offset to +25.
		if app.adjustPaneWidth(paneWidthStep) {
			t.Fatalf("expected adjustPaneWidth(+4) to return false at upper wall after Tab")
		}
		pressPaneKey(app, '>')
		if app.paneWidthOffset != 55 {
			t.Fatalf("offset corrupted at upper wall after Tab: got %d, want 55", app.paneWidthOffset)
		}

		// Switch back to focusDetail -> still clamped at 85 (not 30+25=55).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, left, _, _ = app.paneDimensions()
		if left != 85 {
			t.Fatalf("focusDetail left after returning = %d, want 85", left)
		}
	})

	t.Run("terminal_shrink_preserves_offset_and_recovers_on_widen", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 160, 30)
		// Wide 160: base=51, widen by +40 -> left=91.
		for i := 0; i < 10; i++ {
			pressPaneKey(app, '>')
		}
		if app.paneWidthOffset != 40 {
			t.Fatalf("offset = %d, want 40", app.paneWidthOffset)
		}
		if _, left, _, _ := app.paneDimensions(); left != 91 {
			t.Fatalf("wide left = %d, want 91", left)
		}

		// Shrink to 100 (focusTree base=60, max=85). Clamped at 85, offset still 40.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		if _, left, _, _ := app.paneDimensions(); left != 85 {
			t.Fatalf("shrunk left = %d, want 85", left)
		}
		if app.adjustPaneWidth(paneWidthStep) {
			t.Fatalf("expected adjustPaneWidth(+4) to return false at shrunk upper wall")
		}
		pressPaneKey(app, '>')
		if app.paneWidthOffset != 40 {
			t.Fatalf("offset overwritten after shrink: got %d, want 40", app.paneWidthOffset)
		}

		// Widen back to 160 -> left recovers to 91 (51+40).
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		_, left, _, rightInner := app.paneDimensions()
		if left != 91 || app.detailViewport.Width != rightInner {
			t.Fatalf("recovered left/vpWidth = %d/%d, want 91/%d", left, app.detailViewport.Width, rightInner)
		}
	})

	t.Run("terminal_shrink_lower_wall_preserves_drill_offset", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 120, 30)
		enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
		// Drill Files base=72, min=20 -> hammer left to offset=-52.
		for i := 0; i < 20; i++ {
			pressPaneKey(app, '<')
		}
		if app.paneWidthOffset != -52 {
			t.Fatalf("drill offset = %d, want -52", app.paneWidthOffset)
		}

		// Shrink to 80 (base=48, min=20) -> clamped at 20.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
		if app.adjustPaneWidth(-paneWidthStep) {
			t.Fatalf("expected false at lower wall in drill after shrink")
		}
		if app.paneWidthOffset != -52 {
			t.Fatalf("drill offset overwritten: got %d, want -52", app.paneWidthOffset)
		}
		for i, line := range strings.Split(app.View(), "\n") {
			if w := lipgloss.Width(line); w > 80 {
				t.Errorf("drill lower clamp view line %d width = %d > 80", i, w)
			}
		}

		// Widen back to 120 -> recovers left=20 (72-52).
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, left, _, rightInner := app.paneDimensionsForFocus(app.drill.focus)
		if left != 20 || app.drill.detailViewport.Width != rightInner {
			t.Fatalf("recovered drill left/vpWidth = %d/%d, want 20/%d", left, app.drill.detailViewport.Width, rightInner)
		}
	})

	t.Run("adjust_zero_and_reset_noop_conditions", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		if app.adjustPaneWidth(0) {
			t.Fatalf("adjustPaneWidth(0) should return false")
		}
		if app.resetPaneWidth() {
			t.Fatalf("resetPaneWidth() should return false when offset is 0")
		}
		pressPaneKey(app, '>')
		if app.paneWidthOffset != paneWidthStep {
			t.Fatalf("expected offset %d, got %d", paneWidthStep, app.paneWidthOffset)
		}
		_, _ = app.Update(tea.WindowSizeMsg{Width: minTwoPaneWidth - 1, Height: 30})
		if app.resetPaneWidth() {
			t.Fatalf("resetPaneWidth() should return false when width < minTwoPaneWidth")
		}
		if app.paneWidthOffset != paneWidthStep {
			t.Fatalf("resetPaneWidth() modified offset in 1-pane mode: %d", app.paneWidthOffset)
		}
	})
}

func TestAppModel_PaneWidthSinglePaneModePreservesOffset(t *testing.T) {
	t.Run("main_view", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		pressPaneKey(app, '>')
		pressPaneKey(app, '>')
		if app.paneWidthOffset != 8 {
			t.Fatalf("offset = %d, want 8", app.paneWidthOffset)
		}

		// Shrink to 1-pane mode (79 cols).
		_, _ = app.Update(tea.WindowSizeMsg{Width: 79, Height: 30})
		if app.paneWidthStatusPart() != "" || strings.Contains(app.renderFooter(), "Width:") {
			t.Fatalf("1-pane footer must hide Width badge: %q", app.renderFooter())
		}
		if app.adjustPaneWidth(-paneWidthStep) || app.adjustPaneWidth(paneWidthStep) || app.resetPaneWidth() {
			t.Fatalf("expected resize/reset helpers to return false in 1-pane mode")
		}
		pressPaneKey(app, '<')
		pressPaneKey(app, '>')
		pressPaneKey(app, '=')
		if app.paneWidthOffset != 8 {
			t.Fatalf("1-pane mode altered offset: got %d, want 8", app.paneWidthOffset)
		}

		// Widen back to 100 cols -> offset +8 re-applied and Width badge restored.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_, left, _, rightInner := app.paneDimensions()
		if left != 68 || app.detailViewport.Width != rightInner {
			t.Fatalf("after widening back: left=%d vpWidth=%d want 68/%d", left, app.detailViewport.Width, rightInner)
		}
		if app.paneWidthStatusPart() != "Width: +8" || !strings.Contains(app.renderFooter(), "Width: +8") {
			t.Fatalf("expected Width: +8 restored after widening: %q", app.renderFooter())
		}
	})

	t.Run("drill_view", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
		pressPaneKey(app, '<')
		if app.paneWidthOffset != -4 {
			t.Fatalf("drill offset = %d, want -4", app.paneWidthOffset)
		}

		_, _ = app.Update(tea.WindowSizeMsg{Width: 79, Height: 30})
		pressPaneKey(app, '<')
		pressPaneKey(app, '>')
		pressPaneKey(app, '=')
		if app.paneWidthOffset != -4 {
			t.Fatalf("1-pane drill mode altered offset: got %d, want -4", app.paneWidthOffset)
		}

		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		_, left, _, rightInner := app.paneDimensionsForFocus(app.drill.focus)
		if left != 56 || app.drill.detailViewport.Width != rightInner {
			t.Fatalf("after widening drill back: left=%d vpWidth=%d want 56/%d", left, app.drill.detailViewport.Width, rightInner)
		}
	})
}

func TestAppModel_PaneWidthBlockedByInputsAndModals(t *testing.T) {
	t.Run("main_filter_input_captures_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		pressPaneKey(app, '>')
		pressPaneKey(app, '/')
		if !app.isFiltering {
			t.Fatalf("expected filtering mode")
		}
		typeRunes(app, "<>=")
		if app.filterInput.Value() != "<>=" {
			t.Fatalf("filterInput = %q, want %q", app.filterInput.Value(), "<>=")
		}
		if app.paneWidthOffset != 4 {
			t.Fatalf("offset changed during main filter input: got %d, want 4", app.paneWidthOffset)
		}
	})

	t.Run("main_detail_search_input_captures_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		pressPaneKey(app, '>')
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		pressPaneKey(app, '/')
		if !app.isDetailSearching {
			t.Fatalf("expected detail search mode")
		}
		typeRunes(app, "<>=")
		if app.detailSearchInput.Value() != "<>=" {
			t.Fatalf("detailSearchInput = %q, want %q", app.detailSearchInput.Value(), "<>=")
		}
		if app.paneWidthOffset != 4 {
			t.Fatalf("offset changed during main detail search input: got %d, want 4", app.paneWidthOffset)
		}
	})

	t.Run("drill_filter_input_captures_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
		pressPaneKey(app, '<')
		pressPaneKey(app, '/')
		if !app.drill.isFiltering {
			t.Fatalf("expected drill filtering mode")
		}
		typeRunes(app, "<>=")
		if app.drill.filterInput.Value() != "<>=" {
			t.Fatalf("drill filterInput = %q, want %q", app.drill.filterInput.Value(), "<>=")
		}
		if app.paneWidthOffset != -4 {
			t.Fatalf("offset changed during drill filter input: got %d, want -4", app.paneWidthOffset)
		}
	})

	t.Run("drill_search_input_captures_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
		moveDrillToPath(t, app, "pkg/add.go")
		pressPaneKey(app, '<')
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		pressPaneKey(app, '/')
		if !app.drill.isSearching {
			t.Fatalf("expected drill search mode")
		}
		typeRunes(app, "<>=")
		if app.drill.searchInput.Value() != "<>=" {
			t.Fatalf("drill searchInput = %q, want %q", app.drill.searchInput.Value(), "<>=")
		}
		if app.paneWidthOffset != -4 {
			t.Fatalf("offset changed during drill search input: got %d, want -4", app.paneWidthOffset)
		}
	})

	t.Run("help_modal_ignores_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		pressPaneKey(app, '>')
		pressPaneKey(app, '?')
		if !app.showHelp {
			t.Fatalf("expected help modal open")
		}
		pressPaneKey(app, '<')
		pressPaneKey(app, '>')
		pressPaneKey(app, '=')
		if app.paneWidthOffset != 4 {
			t.Fatalf("offset changed during help modal: got %d, want 4", app.paneWidthOffset)
		}
	})

	t.Run("summary_modal_ignores_keys", func(t *testing.T) {
		app := newPaneResizeTestApp(true, 100, 30)
		pressPaneKey(app, '>')
		pressPaneKey(app, 'S')
		if !app.showSummary {
			t.Fatalf("expected summary modal open")
		}
		pressPaneKey(app, '<')
		pressPaneKey(app, '>')
		pressPaneKey(app, '=')
		if app.paneWidthOffset != 4 {
			t.Fatalf("offset changed during summary modal: got %d, want 4", app.paneWidthOffset)
		}
	})
}

func TestAppModel_PaneWidthFooterAndStatusBar(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	for _, noColor := range []bool{true, false} {
		modeName := "color"
		if noColor {
			modeName = "nocolor"
		}
		t.Run(modeName, func(t *testing.T) {
			app := newPaneResizeTestApp(noColor, 180, 30)
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))

			checkFooter := func(label string, width int, wantStatus, notWantStatus, wantHint string, wantTrunc, wantOmitWidth bool) {
				t.Helper()
				var raw string
				if app.drill != nil {
					raw = app.renderDrillFooter()
				} else {
					raw = app.renderFooter()
				}
				rows := strings.Split(raw, "\n")
				if len(rows) != 2 {
					t.Fatalf("%s: expected 2 footer rows, got %d: %q", label, len(rows), raw)
				}
				for i, row := range rows {
					if w := lipgloss.Width(row); w > width {
						t.Errorf("%s: row %d width = %d > %d: %q", label, i, w, width, row)
					}
				}
				plain := stripANSI(raw)
				if wantStatus != "" && !strings.Contains(plain, wantStatus) {
					t.Errorf("%s: missing status %q in %q", label, wantStatus, plain)
				}
				if notWantStatus != "" && strings.Contains(plain, notWantStatus) {
					t.Errorf("%s: unexpected status %q in %q", label, notWantStatus, plain)
				}
				if wantHint != "" && !strings.Contains(plain, wantHint) {
					t.Errorf("%s: missing hint %q in %q", label, wantHint, plain)
				}
				if wantTrunc && !strings.Contains(plain, "…") {
					t.Errorf("%s: expected ellipsis '…' at width %d in %q", label, width, plain)
				}
				if wantOmitWidth && strings.Contains(plain, "[</>] Width") {
					t.Errorf("%s: expected '[</>] Width' omitted at narrow width %d in %q", label, width, plain)
				}
			}

			// Main Tree: with [C] Commits added, verify untruncated [</>] Width at width 200.
			// Offset 0 -> absent; +4 -> Width: +4; -4 -> Width: -4.
			_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
			checkFooter("main_tree_default", 200, "Sort: added", "Width:", "[</>] Width", false, false)
			pressPaneKey(app, '>')
			checkFooter("main_tree_plus4", 200, "Width: +4", "", "[</>] Width", false, false)
			pressPaneKey(app, '<')
			pressPaneKey(app, '<')
			checkFooter("main_tree_minus4", 200, "Width: -4", "", "[</>] Width", false, false)

			// Color mode at width 180 truncates [</>] Width with ellipsis due to inner padding + [C] Commits.
			_, _ = app.Update(tea.WindowSizeMsg{Width: 180, Height: 30})
			if !noColor {
				checkFooter("main_tree_color_180_trunc", 180, "Width: -4", "", "[C] Commits", true, true)
			}

			// Main Detail (non-search): shows Width: -4, then absent after '='.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			checkFooter("main_detail_minus4", 180, "Width: -4", "", "[</>] Width", false, false)

			// Main Detail (active search): hides Width status.
			app.detailSearchQuery = "alpha"
			checkFooter("main_detail_search_hides_width", 180, "/alpha", "Width:", "", false, true)
			app.detailSearchQuery = ""

			pressPaneKey(app, '=')
			checkFooter("main_detail_reset", 180, "Focus: Diff", "Width:", "[</>] Width", false, false)

			// Drill-down views: Files, Info (dir), Diff (file), active search.
			enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
			checkFooter("drill_files_default", 180, "Commit Files", "Width:", "[</>] Width", false, false)
			pressPaneKey(app, '>')
			checkFooter("drill_files_plus4", 180, "Width: +4", "", "[</>] Width", false, false)

			// Drill Info (directory node selected).
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			checkFooter("drill_info_plus4", 180, "Commit Info", "", "[</>] Width", false, false)
			checkFooter("drill_info_status", 180, "Width: +4", "", "[</>] Width", false, false)
			pressPaneKey(app, '=')
			checkFooter("drill_info_reset", 180, "Commit Info", "Width:", "[</>] Width", false, false)

			// Drill Diff (file node selected).
			moveDrillToPath(t, app, "pkg/add.go")
			pressPaneKey(app, '<')
			checkFooter("drill_diff_minus4", 180, "Commit Diff", "", "[</>] Width", false, false)
			checkFooter("drill_diff_status", 180, "Width: -4", "", "[</>] Width", false, false)

			// Drill Diff active search hides Width status.
			app.drill.searchQuery = "drill"
			checkFooter("drill_diff_search_hides_width", 180, "/drill", "Width:", "", false, true)
			app.drill.searchQuery = ""

			// Narrow terminal (80 cols) truncates with ellipsis without exceeding terminal width.
			_, _ = app.Update(tea.WindowSizeMsg{Width: minTwoPaneWidth, Height: 30})
			checkFooter("drill_diff_narrow_80", minTwoPaneWidth, "Width: -4", "", "", true, false)
			app.drill.focus = focusTree
			app.syncDrillLayout()
			checkFooter("drill_files_narrow_80", minTwoPaneWidth, "Width: -4", "", "", true, true)
			_ = app.exitCommitDrilldownCmd()
			app.focus = focusDetail
			app.syncDetailLayout()
			checkFooter("main_detail_narrow_80", minTwoPaneWidth, "Width: -4", "", "", true, true)
			app.focus = focusTree
			app.syncDetailLayout()
			checkFooter("main_tree_narrow_80", minTwoPaneWidth, "Width: -4", "", "", true, true)
		})
	}
}

func TestAppModel_PaneWidthBlameNarrowToggleAndViewportSync(t *testing.T) {
	app := newPaneResizeTestApp(true, 100, 30)
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	// Enter Blame mode (without date): NoColor cursorCol=1, gutter=22, min body=16 => threshold 39.
	_, bCmd := app.Update(keyRune('B'))
	if bCmd != nil {
		_, _ = app.Update(bCmd())
	}

	// Initial width 100, focusTree: left=60, right=35, rightInner=31 (< 39 => [narrow]).
	if app.detailViewport.Width != 31 {
		t.Fatalf("initial vpWidth = %d, want 31", app.detailViewport.Width)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [narrow]") {
		t.Fatalf("expected [narrow] at rightInner=31, got:\n%s", v)
	}
	if strings.Contains(app.detailViewport.View(), "1234567") {
		t.Fatalf("expected blame gutter hidden at rightInner=31")
	}

	// First '<': offset=-4, left=56, rightInner=35 (still < 39 => [narrow]).
	pressPaneKey(app, '<')
	if app.detailViewport.Width != 35 || app.lastDiffWidth != 35 {
		t.Fatalf("after first '<': vpWidth=%d lastDiffWidth=%d, want 35/35", app.detailViewport.Width, app.lastDiffWidth)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [narrow]") {
		t.Fatalf("expected [narrow] at rightInner=35")
	}

	// Second '<': offset=-8, left=52, rightInner=39 (>= 39 => gutter shown, no [narrow]).
	pressPaneKey(app, '<')
	if app.detailViewport.Width != 39 || app.lastDiffWidth != 39 {
		t.Fatalf("after second '<': vpWidth=%d lastDiffWidth=%d, want 39/39", app.detailViewport.Width, app.lastDiffWidth)
	}
	if v := app.View(); strings.Contains(v, "[narrow]") || !strings.Contains(v, "1234567") {
		t.Fatalf("expected blame gutter visible without [narrow] at rightInner=39, got:\n%s", v)
	}

	// '>' narrows right pane back to 35 (< 39 => [narrow] returns).
	pressPaneKey(app, '>')
	if app.detailViewport.Width != 35 || app.lastDiffWidth != 35 {
		t.Fatalf("after '>': vpWidth=%d lastDiffWidth=%d, want 35/35", app.detailViewport.Width, app.lastDiffWidth)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [narrow]") || strings.Contains(app.detailViewport.View(), "1234567") {
		t.Fatalf("expected [narrow] and hidden gutter after shrinking back to rightInner=35")
	}

	// '=' resets to offset=0, rightInner=31.
	pressPaneKey(app, '=')
	if app.detailViewport.Width != 31 || app.lastDiffWidth != 31 {
		t.Fatalf("after '=': vpWidth=%d lastDiffWidth=%d, want 31/31", app.detailViewport.Width, app.lastDiffWidth)
	}
}

func TestAppModel_PaneWidthDrillViewportResync(t *testing.T) {
	app := newPaneResizeTestApp(true, 100, 30)
	enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")
	moveDrillToPath(t, app, "pkg/add.go")

	// Initial width 100, focusTree: left=60, rightInner=31.
	if app.drill.detailViewport.Width != 31 || app.drill.lastDiffWidth != 31 {
		t.Fatalf("initial drill vpWidth/lastDiffWidth = %d/%d, want 31/31", app.drill.detailViewport.Width, app.drill.lastDiffWidth)
	}

	pressPaneKey(app, '<')
	if app.drill.detailViewport.Width != 35 || app.drill.lastDiffWidth != 35 {
		t.Fatalf("after '<': drill vpWidth/lastDiffWidth = %d/%d, want 35/35", app.drill.detailViewport.Width, app.drill.lastDiffWidth)
	}

	pressPaneKey(app, '>')
	pressPaneKey(app, '>')
	if app.drill.detailViewport.Width != 27 || app.drill.lastDiffWidth != 27 {
		t.Fatalf("after '>''>': drill vpWidth/lastDiffWidth = %d/%d, want 27/27", app.drill.detailViewport.Width, app.drill.lastDiffWidth)
	}

	pressPaneKey(app, '=')
	if app.drill.detailViewport.Width != 31 || app.drill.lastDiffWidth != 31 {
		t.Fatalf("after '=': drill vpWidth/lastDiffWidth = %d/%d, want 31/31", app.drill.detailViewport.Width, app.drill.lastDiffWidth)
	}
}

func TestAppModel_HelpModalListsPaneWidthKeys(t *testing.T) {
	app := newPaneResizeTestApp(true, 120, 70)
	lines := helpPageBodyLines(helpPageKeys)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "<, >") {
		t.Errorf("helpPageBodyLines missing '<, >' description:\n%s", joined)
	}
	if !strings.Contains(joined, "  =  ") {
		t.Errorf("helpPageBodyLines missing '=' description:\n%s", joined)
	}

	pressPaneKey(app, '?')
	overlay := app.renderHelpOverlay()
	if !strings.Contains(overlay, "<, >") || !strings.Contains(overlay, "Reset pane width adjustment") {
		t.Errorf("help overlay missing pane width key descriptions:\n%s", overlay)
	}
}

func TestAppModel_PaneDimensionsTinyWidthClamp(t *testing.T) {
	cases := []struct {
		width    int
		wantLeft int
	}{
		{width: 0, wantLeft: 1},
		{width: 1, wantLeft: 1},
		{width: 4, wantLeft: 1},
		{width: 5, wantLeft: 1},
		{width: 6, wantLeft: 2},
	}

	app := newPaneResizeTestApp(true, 100, 30)
	enterLoadedDrill(t, app, "1234567890abcdef1234567890abcdef12345678")

	for _, tc := range cases {
		t.Run(fmt.Sprintf("width_%d", tc.width), func(t *testing.T) {
			app.width = tc.width
			app.height = 10
			for _, focus := range []paneFocus{focusTree, focusDetail} {
				contentHeight, leftWidth, rightWidth, rightInnerWidth := app.paneDimensionsForFocus(focus)
				if contentHeight < 5 {
					t.Errorf("focus=%v width=%d contentHeight=%d, want >= 5", focus, tc.width, contentHeight)
				}
				if leftWidth != tc.wantLeft {
					t.Errorf("focus=%v width=%d leftWidth=%d, want %d", focus, tc.width, leftWidth, tc.wantLeft)
				}
				if rightWidth != 0 || rightInnerWidth != 0 {
					t.Errorf("focus=%v width=%d right=(%d,%d), want (0,0)", focus, tc.width, rightWidth, rightInnerWidth)
				}
			}
			// Rendering in tiny widths must not panic.
			_ = app.renderMainPanes()
			_ = app.renderDrillMainPanes()
		})
	}
}

func TestAppModel_SinglePaneLongLineNoOverflowOrWrap(t *testing.T) {
	assertSinglePaneBox := func(t *testing.T, label, rendered string, leftWidth, contentHeight int) {
		t.Helper()
		lines := strings.Split(rendered, "\n")
		wantLines := contentHeight + 2
		if len(lines) != wantLines {
			t.Errorf("%s line count = %d, want %d (line wrapped inside paneBoxStyle padding?):\n%s",
				label, len(lines), wantLines, rendered)
		}
		wantOuterWidth := leftWidth + 2
		for i, line := range lines {
			if w := lipgloss.Width(line); w != wantOuterWidth {
				t.Errorf("%s line %d width = %d, want %d: %q", label, i, w, wantOuterWidth, line)
			}
		}
		// Inside paneBoxStyle (border + 1-space padding on each side), width passed to
		// renderTreePane / renderDrillTreePane is max(1, leftWidth-4).
		maxContentWidth := max(1, leftWidth-4)
		for i := 1; i < len(lines)-1; i++ {
			inner := strings.TrimPrefix(lines[i], "│ ")
			inner = strings.TrimSuffix(inner, " │")
			inner = strings.TrimRight(inner, " ")
			if w := lipgloss.Width(inner); w > maxContentWidth {
				t.Errorf("%s row %d content width = %d > %d: %q", label, i, w, maxContentWidth, inner)
			}
		}
	}

	t.Run("main_view_long_title_truncated_to_inner_width", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true, SortField: model.SortAdded})
		app.authorFilterKey = "alice"
		app.authorFilterName = strings.Repeat("A", 80)
		_, _ = app.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		contentHeight, leftWidth, _, _ := app.paneDimensions()
		rendered := app.renderMainPanes()
		assertSinglePaneBox(t, "main", rendered, leftWidth, contentHeight)
		// Title row must be truncated to leftWidth-4 (52) rather than leftWidth (56).
		if !strings.Contains(rendered, "Directory Tree [Author: "+strings.Repeat("A", 27)+"…") {
			t.Errorf("expected truncated author title fitting 52 cols, got:\n%s", rendered)
		}
	})

	t.Run("drill_view_long_error_wrapped_and_empty_msg_truncated", func(t *testing.T) {
		hash := "1234567890abcdef1234567890abcdef12345678"
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit:  model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "empty"},
					Message: strings.Repeat("M", 80),
					Tree:    &model.TreeReport{Target: h},
				}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		enterLoadedDrill(t, app, hash)
		contentHeight, leftWidth, _, _ := app.paneDimensionsForFocus(app.drill.focus)

		// Empty message branch uses truncateToWidth(msg, width).
		app.drill.visibleNodes = nil
		assertSinglePaneBox(t, "drill_empty", app.renderDrillMainPanes(), leftWidth, contentHeight)

		// Error branch uses wrapLine(errText, width).
		app.drill.loadErr = fmt.Errorf("%s", strings.Repeat("E", 80))
		assertSinglePaneBox(t, "drill_err", app.renderDrillMainPanes(), leftWidth, contentHeight)
	})
}

func TestAppModel_SyncDetailLayoutClampsViewportYOffsetOnHeightGrowth(t *testing.T) {
	var diff strings.Builder
	diff.WriteString("@@ -1,1 +1,60 @@\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&diff, "+line %02d\n", i)
	}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   true,
		SortField: model.SortAdded,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diff.String()}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 14})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))

	totalLines := app.detailViewport.TotalLineCount()
	if totalLines <= 40 {
		t.Fatalf("expected >40 rendered diff lines, got %d", totalLines)
	}

	// Move cursor to the final line and scroll to the very bottom at height 14.
	app.detailCursor = len(app.detailLines) - 1
	app.detailViewport.SetYOffset(totalLines)
	initialYOffset := app.detailViewport.YOffset
	wantInitial := totalLines - app.detailViewport.Height
	if initialYOffset != wantInitial || initialYOffset <= 0 {
		t.Fatalf("initial YOffset = %d, want %d (>0)", initialYOffset, wantInitial)
	}

	// Grow height to 40: cursor remains visible inside [oldYOffset, oldYOffset+newHeight),
	// so only SetYOffset clamping in syncDetailLayout pulls YOffset down to maxYOffset.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	wantMid := max(0, totalLines-app.detailViewport.Height)
	if app.detailViewport.YOffset != wantMid {
		t.Errorf("after height growth to 40: YOffset = %d, want %d (total=%d height=%d)",
			app.detailViewport.YOffset, wantMid, totalLines, app.detailViewport.Height)
	}
	if app.detailViewport.YOffset >= initialYOffset || app.detailViewport.YOffset <= 0 {
		t.Errorf("expected YOffset to strictly decrease yet stay > 0: initial=%d got=%d",
			initialYOffset, app.detailViewport.YOffset)
	}

	// Grow height past total lines: YOffset must clamp to 0.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 100})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("after height growth to 100: YOffset = %d, want 0", app.detailViewport.YOffset)
	}
}
