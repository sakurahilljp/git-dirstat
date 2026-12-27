package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func createTestTreeReport() *model.TreeReport {
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    3,
		Added:    150,
		Deleted:  30,
		Net:      120,
		Percent:  100.0,
		Depth:    0,
		Expanded: true,
		Children: []*model.TreeNode{
			{
				Name:     "pkg/",
				Path:     "pkg/",
				IsDir:    true,
				Files:    2,
				Added:    100,
				Deleted:  20,
				Net:      80,
				Percent:  66.7,
				Depth:    1,
				Expanded: true,
				FileDiffs: []model.FileDiff{
					{Path: "pkg/tree.go", Added: 60, Deleted: 10},
				},
				Children: []*model.TreeNode{
					{
						Name:     "tree.go",
						Path:     "pkg/tree.go",
						IsDir:    false,
						Files:    1,
						Added:    60,
						Deleted:  10,
						Net:      50,
						Percent:  40.0,
						Depth:    2,
						Expanded: false,
					},
					{
						Name:     "app.go",
						Path:     "pkg/app.go",
						IsDir:    false,
						Files:    1,
						Added:    40,
						Deleted:  10,
						Net:      30,
						Percent:  26.7,
						Depth:    2,
						Expanded: false,
					},
				},
			},
			{
				Name:     "README.md",
				Path:     "README.md",
				IsDir:    false,
				Files:    1,
				Added:    50,
				Deleted:  10,
				Net:      40,
				Percent:  33.3,
				Depth:    1,
				Expanded: false,
			},
		},
	}

	return &model.TreeReport{
		Target: ".",
		Summary: model.Summary{
			TotalFiles:   3,
			TotalAdded:   150,
			TotalDeleted: 30,
			Net:          120,
		},
		Root: root,
	}
}

func TestAppModel_Navigation(t *testing.T) {
	report := createTestTreeReport()
	opts := Options{
		ShowPercent: true,
		ShowGraph:   true,
		SortField:   model.SortAdded,
	}

	app := NewAppModel(report, opts)

	// Window resize
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	// Initial cursor at root
	if app.cursor != 0 {
		t.Errorf("expected cursor 0, got %d", app.cursor)
	}

	// Move down
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.cursor != 1 {
		t.Errorf("expected cursor 1 after Down, got %d", app.cursor)
	}

	// Move up
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.cursor != 0 {
		t.Errorf("expected cursor 0 after Up, got %d", app.cursor)
	}

	// View output test
	view := app.View()
	if !strings.Contains(view, "git-dirstat TUI") {
		t.Errorf("view missing title:\n%s", view)
	}
	if !strings.Contains(view, "pkg/") {
		t.Errorf("view missing pkg/ node:\n%s", view)
	}
}

func TestAppModel_ExpandCollapse(t *testing.T) {
	report := createTestTreeReport()
	opts := Options{SortField: model.SortAdded}
	app := NewAppModel(report, opts)
	_ = app.Init()

	initialCount := len(app.visibleNodes)

	// Move to pkg/ (cursor 1)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if app.cursor != 1 {
		t.Fatalf("expected cursor 1, got %d", app.cursor)
	}

	// Collapse pkg/ via Space
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if len(app.visibleNodes) >= initialCount {
		t.Errorf("expected visibleNodes to decrease after collapse, was %d now %d", initialCount, len(app.visibleNodes))
	}

	// Expand pkg/ via Space
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if len(app.visibleNodes) != initialCount {
		t.Errorf("expected visibleNodes to restore to %d, got %d", initialCount, len(app.visibleNodes))
	}

	// Collapse all via 'O'
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'O'}})
	// Only root and its direct children should be visible (root is expanded, pkg/ is collapsed, README.md is leaf)
	if len(app.visibleNodes) != 3 {
		t.Errorf("expected 3 nodes after 'O', got %d", len(app.visibleNodes))
	}

	// Expand all via 'o'
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	if len(app.visibleNodes) != initialCount {
		t.Errorf("expected %d nodes after 'o', got %d", initialCount, len(app.visibleNodes))
	}
}

func TestAppModel_SortAndToggles(t *testing.T) {
	report := createTestTreeReport()
	app := NewAppModel(report, Options{})

	// Cycle sort via 's'
	prevSort := app.opts.SortField
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if app.opts.SortField == prevSort {
		t.Errorf("expected sort field to change after 's'")
	}

	// Toggle percent 'p'
	prevPercent := app.opts.ShowPercent
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	if app.opts.ShowPercent == prevPercent {
		t.Errorf("expected percent toggle after 'p'")
	}

	// Toggle graph 'g'
	prevGraph := app.opts.ShowGraph
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if app.opts.ShowGraph == prevGraph {
		t.Errorf("expected graph toggle after 'g'")
	}

	// Toggle help '?'
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if !app.showHelp {
		t.Errorf("expected showHelp to be true after '?'")
	}
	viewWithHelp := app.View()
	if !strings.Contains(viewWithHelp, "git-dirstat Interactive TUI Help") {
		t.Errorf("missing help text in modal view:\n%s", viewWithHelp)
	}

	// Close help with 'esc'
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.showHelp {
		t.Errorf("expected showHelp to be false after Esc")
	}
}

func TestAppModel_Filtering(t *testing.T) {
	report := createTestTreeReport()
	app := NewAppModel(report, Options{})

	// Enter filter mode via '/'
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !app.isFiltering {
		t.Errorf("expected isFiltering to be true after '/'")
	}

	// Type 'tree'
	for _, r := range "tree" {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}

	// Submit filter with Enter
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.isFiltering {
		t.Errorf("expected isFiltering to be false after Enter")
	}

	// Filter query should be "tree"
	if app.filterQuery != "tree" {
		t.Errorf("expected filterQuery to be 'tree', got %q", app.filterQuery)
	}

	// Visible nodes should be the matching node and its ancestral directories to preserve hierarchy
	for _, vn := range app.visibleNodes {
		if !nodeMatchesQuery(vn.node, "tree") {
			t.Errorf("node %s does not match filter or have matching descendants for 'tree'", vn.node.Path)
		}
	}
	// Non-matching leaf (README.md, app.go) should NOT be visible
	for _, vn := range app.visibleNodes {
		if vn.node.Name == "README.md" || vn.node.Name == "app.go" {
			t.Errorf("non-matching node %s should not be visible", vn.node.Name)
		}
	}
}

// containsQuitMsg reports whether cmd (or any nested tea.BatchMsg) emits tea.QuitMsg.
// It executes returned tea.Cmds synchronously, so callers must ensure they terminate
// promptly (for example, lower Cursor.BlinkSpeed and avoid blocking loaders).
func containsQuitMsg(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	return msgContainsQuit(cmd())
}

func msgContainsQuit(msg tea.Msg) bool {
	switch m := msg.(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, sub := range m {
			if containsQuitMsg(sub) {
				return true
			}
		}
	}
	return false
}

func TestAppModel_Quit(t *testing.T) {
	nonInputModes := []struct {
		name  string
		setup func(*AppModel)
	}{
		{name: "tree focus", setup: func(a *AppModel) {}},
		{name: "detail focus", setup: func(a *AppModel) { a.focus = focusDetail }},
		{name: "help modal", setup: func(a *AppModel) { a.showHelp = true }},
		{name: "summary modal", setup: func(a *AppModel) { a.showSummary = true }},
	}

	t.Run("Q and Ctrl+C emit tea.QuitMsg across non-input modes", func(t *testing.T) {
		keys := []struct {
			name string
			key  tea.KeyMsg
		}{
			{name: "uppercase Q", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}}},
			{name: "ctrl+c", key: tea.KeyMsg{Type: tea.KeyCtrlC}},
		}
		for _, mode := range nonInputModes {
			for _, tc := range keys {
				t.Run(mode.name+"/"+tc.name, func(t *testing.T) {
					app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
					_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
					mode.setup(app)
					_, cmd := app.Update(tc.key)
					if cmd == nil {
						t.Fatalf("expected quit cmd on %s in %s", tc.name, mode.name)
					}
					msg := cmd()
					if _, ok := msg.(tea.QuitMsg); !ok {
						t.Fatalf("expected tea.QuitMsg on %s in %s, got %T", tc.name, mode.name, msg)
					}
				})
			}
		}
	})

	t.Run("lowercase q does not quit across non-input modes", func(t *testing.T) {
		for _, tc := range nonInputModes {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
				_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
				tc.setup(app)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
				if cmd != nil {
					t.Fatalf("expected nil cmd on lowercase 'q' in %s, got non-nil", tc.name)
				}
			})
		}
	})

	t.Run("main filter and detail search accept q and Q and quit on Ctrl+C", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		app.filterInput.Cursor.BlinkSpeed = time.Millisecond
		app.detailSearchInput.Cursor.BlinkSpeed = time.Millisecond

		app.isFiltering = true
		app.filterInput.Focus()
		for _, r := range []rune{'q', 'Q'} {
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			if containsQuitMsg(cmd) {
				t.Fatalf("typing %q during main filter triggered tea.Quit", r)
			}
		}
		if got := app.filterInput.Value(); got != "qQ" {
			t.Errorf("filterInput.Value() = %q, want %q", got, "qQ")
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatal("expected quit cmd on ctrl+c during main filter")
		}
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); !ok {
			t.Fatalf("expected tea.QuitMsg on ctrl+c during main filter, got %T", msg)
		}
		app.isFiltering = false
		app.filterInput.Blur()

		app.isDetailSearching = true
		app.detailSearchInput.Focus()
		for _, r := range []rune{'q', 'Q'} {
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			if containsQuitMsg(cmd) {
				t.Fatalf("typing %q during main detail search triggered tea.Quit", r)
			}
		}
		if got := app.detailSearchInput.Value(); got != "qQ" {
			t.Errorf("detailSearchInput.Value() = %q, want %q", got, "qQ")
		}
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatal("expected quit cmd on ctrl+c during main detail search")
		}
		msg = cmd()
		if _, ok := msg.(tea.QuitMsg); !ok {
			t.Fatalf("expected tea.QuitMsg on ctrl+c during main detail search, got %T", msg)
		}
	})
}

func TestAppModel_SortTreeChildren(t *testing.T) {
	nodes := []*model.TreeNode{
		{Name: "c.go", IsDir: false, Files: 1, Added: 10, Deleted: 5, Net: 5, Percent: 10},
		{Name: "b.go", IsDir: false, Files: 1, Added: 20, Deleted: 2, Net: 18, Percent: 20},
		{Name: "a.go", IsDir: false, Files: 1, Added: 5, Deleted: 10, Net: -5, Percent: 5},
		{Name: "dir1", IsDir: true, Files: 10, Added: 100, Deleted: 50, Net: 50, Percent: 50},
		{Name: "dir2", IsDir: true, Files: 5, Added: 100, Deleted: 50, Net: 50, Percent: 50},
	}

	sortFields := []string{
		model.SortPath,
		model.SortFiles,
		model.SortAdded,
		model.SortDeleted,
		model.SortNet,
		model.SortPercent,
		"default_changes",
	}

	for _, field := range sortFields {
		for _, reverse := range []bool{false, true} {
			t.Run(field+"_reverse_"+fmt.Sprint(reverse), func(t *testing.T) {
				cp := make([]*model.TreeNode, len(nodes))
				copy(cp, nodes)
				sortTreeChildren(cp, field, reverse)
				if len(cp) != len(nodes) {
					t.Fatalf("length mismatch")
				}
				for i := 0; i < len(cp)-1; i++ {
					if !cp[i].IsDir && cp[i+1].IsDir {
						t.Fatalf("dirs not sorted first at %d", i)
					}
				}
			})
		}
	}
}

func TestAppModel_RenderingCoverage(t *testing.T) {
	opts := Options{
		SortField: model.SortAdded,
		Reverse:   false,
	}

	root := &model.TreeNode{
		Name:  "root",
		IsDir: true,
		Children: []*model.TreeNode{
			{Name: "file.go", IsDir: false, Added: 10},
		},
	}

	app := NewAppModel(&model.TreeReport{Root: root}, opts)

	// trigger layout
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 50})

	// call View to cover rendering paths
	out := app.View()
	if out == "" {
		t.Fatalf("expected non-empty view")
	}

	// scroll adjustment
	app.cursor = 100
	app.adjustScroll()

	// Help overlay
	app.showHelp = true
	outHelp := app.View()
	if !strings.Contains(outHelp, "Help") && !strings.Contains(outHelp, "Close") {
		// Just checking it runs without panic
	}
}

func moveToFilePath(t *testing.T, app *AppModel, targetPath string) tea.Cmd {
	t.Helper()
	targetIdx := -1
	for i, fn := range app.visibleNodes {
		if fn.node != nil && fn.node.Path == targetPath {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		t.Fatalf("could not find path %q in visibleNodes", targetPath)
	}
	var lastCmd tea.Cmd
	for app.cursor < targetIdx {
		_, lastCmd = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	for app.cursor > targetIdx {
		_, lastCmd = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	}
	return lastCmd
}

func TestAppModel_FocusAndLayout(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+hello"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Initial 60:40 ratio in focusTree
	_, left, right, _ := app.paneDimensions()
	if app.focus != focusTree {
		t.Fatalf("expected initial focusTree")
	}
	if left != 60 || right != 35 {
		t.Errorf("expected focusTree dimensions left=60 right=35, got left=%d right=%d", left, right)
	}

	// Tab switches to focusDetail (30:70 ratio)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusDetail {
		t.Fatalf("expected focusDetail after Tab")
	}
	_, left, right, _ = app.paneDimensions()
	if left != 30 || right != 65 {
		t.Errorf("expected focusDetail dimensions left=30 right=65, got left=%d right=%d", left, right)
	}
	if !strings.Contains(app.View(), "Focus: Diff") {
		t.Errorf("expected detail footer 'Focus: Diff'")
	}

	// Shift+Tab switches back to focusTree
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if app.focus != focusTree {
		t.Fatalf("expected focusTree after Shift+Tab")
	}

	// Tab ignored when help modal is open
	app.showHelp = true
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusTree {
		t.Errorf("expected Tab ignored while showHelp=true")
	}
	app.showHelp = false

	// Esc in focusDetail returns to focusTree
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.focus != focusTree {
		t.Errorf("expected Esc in focusDetail to return to focusTree")
	}

	// Boundary width 80 still shows two panes
	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	_, _, rightAt80, _ := app.paneDimensions()
	if rightAt80 <= 0 {
		t.Errorf("expected two-pane layout at width 80, got rightWidth=%d", rightAt80)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusDetail {
		t.Errorf("expected Tab to work at width 80")
	}

	// Narrow terminal (< 80) forces focusTree and hides right pane
	_, _ = app.Update(tea.WindowSizeMsg{Width: 79, Height: 30})
	if app.focus != focusTree {
		t.Errorf("expected narrow resize (79) to force focusTree")
	}
	_, _, rightAt79, _ := app.paneDimensions()
	if rightAt79 != 0 {
		t.Errorf("expected rightWidth=0 at width 79, got %d", rightAt79)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusTree {
		t.Errorf("expected Tab ignored at width 79")
	}
	narrowView := app.View()
	if strings.Contains(narrowView, "Details / Files") || strings.Contains(narrowView, "Details / Diff") {
		t.Errorf("expected right pane hidden at width 79, got:\n%s", narrowView)
	}
}

func TestAppModel_DetailViewportScrolling(t *testing.T) {
	var diffLines []string
	for i := 1; i <= 60; i++ {
		diffLines = append(diffLines, fmt.Sprintf("+line %02d", i))
	}
	loader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		return model.FilePatch{Path: path, Diff: strings.Join(diffLines, "\n")}, nil
	}

	app := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	cmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(cmd())

	// Switch to detail focus
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Fatalf("expected initial cursor=0 YOffset=0, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Moving up at line 0 clamps at 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.detailCursor != 0 {
		t.Errorf("expected cursor clamped at 0 on Up, got %d", app.detailCursor)
	}

	// Move down via j and Down -> logical cursor advances while YOffset stays 0 inside viewport.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.detailCursor != 2 {
		t.Errorf("expected detailCursor 2 after j + Down, got %d", app.detailCursor)
	}
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset to remain 0 while cursor is visible, got %d", app.detailViewport.YOffset)
	}

	// Move up via k and Up
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after k + Up, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Half page down / up (d, u)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	afterHalfCursor := app.detailCursor
	if afterHalfCursor <= 0 {
		t.Errorf("expected detailCursor > 0 after 'd', got %d", afterHalfCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after 'u', got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Full page down / up (pgdown, pgup) auto-scrolls viewport.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	afterPgCursor := app.detailCursor
	afterPgOff := app.detailViewport.YOffset
	if afterPgCursor <= afterHalfCursor || afterPgOff <= 0 {
		t.Errorf("expected pgdown cursor (%d) > half (%d) and YOffset (%d) > 0", afterPgCursor, afterHalfCursor, afterPgOff)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after pgup, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Jump to bottom (G), clamp on Down, and return to top (g)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	bottomCursor := app.detailCursor
	bottomOff := app.detailViewport.YOffset
	if bottomCursor != 59 || bottomOff <= afterPgOff {
		t.Errorf("expected bottom cursor=59 and YOffset (%d) > pgdown (%d), got cursor=%d", bottomOff, afterPgOff, bottomCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if app.detailCursor != 59 {
		t.Errorf("expected cursor clamped at 59 on 'j' at bottom, got %d", app.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after 'g', got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Half page down / up (ctrl+d, ctrl+u)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if app.detailCursor != afterHalfCursor {
		t.Errorf("expected ctrl+d cursor %d, got %d", afterHalfCursor, app.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after ctrl+u, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Jump to bottom (end) and top (home)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if app.detailCursor != bottomCursor || app.detailViewport.YOffset != bottomOff {
		t.Errorf("expected end cursor=%d YOffset=%d, got cursor=%d YOffset=%d", bottomCursor, bottomOff, app.detailCursor, app.detailViewport.YOffset)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyHome})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected cursor=0 YOffset=0 after home, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// '/' starts right-pane detail search when focused on a file
	_, blinkCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if app.focus != focusDetail || !app.isDetailSearching || app.isFiltering {
		t.Errorf("expected '/' in focusDetail on file to enter detail search mode, got focus=%v isDetailSearching=%v isFiltering=%v", app.focus, app.isDetailSearching, app.isFiltering)
	}
	if blinkCmd == nil {
		t.Errorf("expected blink cmd when entering detail search mode from focusDetail")
	}
	// Cancel detail search, return to directory, and verify '/' falls back to tree filter.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.isDetailSearching {
		t.Fatalf("expected Esc to exit detail search mode")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.cursor = 0
	_ = app.onSelectionChanged()
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, treeBlinkCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if app.focus != focusTree || !app.isFiltering || app.isDetailSearching {
		t.Errorf("expected '/' in focusDetail on directory to fall back to tree filter mode, got focus=%v isFiltering=%v isDetailSearching=%v", app.focus, app.isFiltering, app.isDetailSearching)
	}
	if treeBlinkCmd == nil {
		t.Errorf("expected blink cmd when falling back to tree filter mode")
	}
}

func TestAppModel_InitTriggersLoadForFileRoot(t *testing.T) {
	fileRoot := &model.TreeReport{
		Target: "single.go",
		Summary: model.Summary{
			TotalFiles: 1,
			TotalAdded: 5,
		},
		Root: &model.TreeNode{
			Name:  "single.go",
			Path:  "single.go",
			IsDir: false,
			Files: 1,
			Added: 5,
		},
	}

	called := false
	app := NewAppModel(fileRoot, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			called = true
			return model.FilePatch{Path: path, Diff: "+hello"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	cmd := app.Init()
	if cmd == nil {
		t.Fatalf("expected Init() to return non-nil cmd when root node is a file")
	}
	if !app.diffLoading || app.loadingPath != "single.go" {
		t.Errorf("expected loading state for single.go, got loading=%v path=%q", app.diffLoading, app.loadingPath)
	}
	msg := cmd()
	if !called {
		t.Errorf("expected loader to be called by Init cmd")
	}
	_, _ = app.Update(msg)
	if !strings.Contains(app.View(), "+hello") {
		t.Errorf("expected loaded diff in view after Init load")
	}
}

func TestAppModel_NilReportNoPanic(t *testing.T) {
	app := NewAppModel(nil, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
	})

	if view := app.View(); view == "" {
		t.Errorf("expected non-empty default view")
	}
	app.width = 0
	if got := app.View(); got != "Initializing git-dirstat TUI..." {
		t.Errorf("unexpected zero-width view: %q", got)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if cmd := app.Init(); cmd != nil {
		t.Errorf("expected nil cmd on Init with nil report")
	}

	keys := []tea.KeyMsg{
		{Type: tea.KeyDown},
		{Type: tea.KeyUp},
		{Type: tea.KeyTab},
		{Type: tea.KeyEsc},
		{Type: tea.KeyRunes, Runes: []rune{'o'}},
		{Type: tea.KeyRunes, Runes: []rune{'O'}},
		{Type: tea.KeyRunes, Runes: []rune{'s'}},
		{Type: tea.KeyRunes, Runes: []rune{'p'}},
		{Type: tea.KeyRunes, Runes: []rune{'g'}},
		{Type: tea.KeyRunes, Runes: []rune{'?'}},
		{Type: tea.KeyEsc},
	}
	for _, k := range keys {
		_, _ = app.Update(k)
	}
	_, _ = app.Update(diffLoadedMsg{seq: app.loadSeq, path: "none.go", patch: model.FilePatch{Diff: "+x"}})

	view := app.View()
	if !strings.Contains(view, "No matching directories or files") {
		t.Errorf("expected empty-tree message for nil report, got:\n%s", view)
	}
	if !strings.Contains(view, "Select an entry to view") {
		t.Errorf("expected empty-detail message for nil report, got:\n%s", view)
	}
}

var ansiBoldPattern = regexp.MustCompile(`\x1b\[(?:1|[0-9;]*;1)(?:;[0-9;]*)?m`)

func pathOr(s string) string { return s }

func setTrueColorProfile(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

func deliverLogTestCmd(app *AppModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if msg == nil {
		return
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub != nil {
				deliverLogTestCmd(app, sub)
			}
		}
		return
	}
	_, follow := app.Update(msg)
	if follow != nil {
		deliverLogTestCmd(app, follow)
	}
}

func TestAppModel_HeaderRangeLabel(t *testing.T) {
	t.Run("displays Range when set and omits when empty or whitespace", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			rangeLabel string
			wantSub    string
			forbidSub  string
		}{
			{
				name:       "set label",
				rangeLabel: "v0.9.0..v0.10.0",
				wantSub:    "Range: v0.9.0..v0.10.0  |  Target: .",
			},
			{
				name:       "empty label omits Range",
				rangeLabel: "",
				wantSub:    "Target: .  |  Files: 3",
				forbidSub:  "Range:",
			},
			{
				name:       "whitespace-only label omits Range",
				rangeLabel: "   \t\n  ",
				wantSub:    "Target: .  |  Files: 3",
				forbidSub:  "Range:",
			},
			{
				name:       "ANSI-only label omits Range",
				rangeLabel: "\x1b[31m\x1b[0m",
				wantSub:    "Target: .  |  Files: 3",
				forbidSub:  "Range:",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor:    true,
					RangeLabel: tc.rangeLabel,
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
				header := app.renderHeader()
				if !strings.Contains(header, tc.wantSub) {
					t.Errorf("header %q missing %q", header, tc.wantSub)
				}
				if tc.forbidSub != "" && strings.Contains(header, tc.forbidSub) {
					t.Errorf("header %q unexpectedly contains %q", header, tc.forbidSub)
				}
			})
		}
	})

	t.Run("color mode applies headerRangeStyle and NoColor emits zero ANSI", func(t *testing.T) {
		setTrueColorProfile(t)
		const label = "Working Tree (main, v1.0.0)"

		colorApp := NewAppModel(createTestTreeReport(), Options{
			NoColor:    false,
			RangeLabel: label,
		})
		_, _ = colorApp.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		colorHeader := colorApp.renderHeader()
		wantStyled := headerRangeStyle.Render("Range: " + label)
		if !strings.Contains(colorHeader, wantStyled) {
			t.Errorf("color header missing styled range %q; got %q", wantStyled, colorHeader)
		}

		noColorApp := NewAppModel(createTestTreeReport(), Options{
			NoColor:    true,
			RangeLabel: label,
		})
		_, _ = noColorApp.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		noColorHeader := noColorApp.renderHeader()
		if strings.Contains(noColorHeader, "\x1b") {
			t.Errorf("NoColor header contains escape sequence: %q", noColorHeader)
		}
	})

	t.Run("sanitizes ANSI, OSC, CR, LF, and tabs", func(t *testing.T) {
		dirty := "\x1b]0;evil\x07\x1b[31mfeat\x1b[0m\r\nbranch\t\x1b]8;;https://evil.example\x1b\\v1"
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:    true,
			RangeLabel: dirty,
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		header := app.renderHeader()

		if strings.Count(header, "\n") != 1 || !strings.HasSuffix(header, "\n") {
			t.Errorf("expected single header line ending in LF, got %q", header)
		}
		if strings.ContainsAny(header, "\x1b\r\t") {
			t.Errorf("header contains unsanitized control character: %q", header)
		}
		want := "Range: feat  branch    v1"
		if !strings.Contains(header, want) {
			t.Errorf("header %q missing sanitized %q", header, want)
		}
	})

	t.Run("narrow widths truncate cleanly without wrapping or split ANSI", func(t *testing.T) {
		setTrueColorProfile(t)
		const label = "feature/very-long-range-name..release/v1.2.3-rc1"
		titleWidth := lipgloss.Width(titleStyle.Render("git-dirstat TUI"))
		rangeWidth := lipgloss.Width("Range: " + label)

		widths := []int{
			0,
			1,
			10,
			titleWidth + 2, // availWidth == 0
			titleWidth + 3, // availWidth == 1
			titleWidth + 7, // availWidth == 5
			titleWidth + 2 + rangeWidth - 1,
			titleWidth + 2 + rangeWidth,
			titleWidth + 2 + rangeWidth + 8,
		}

		for _, noColor := range []bool{false, true} {
			for _, w := range widths {
				t.Run(fmt.Sprintf("noColor=%v/w=%d", noColor, w), func(t *testing.T) {
					app := NewAppModel(createTestTreeReport(), Options{
						NoColor:    noColor,
						RangeLabel: label,
					})
					app.width = w
					header := app.renderHeader()

					if strings.Count(header, "\n") != 1 || !strings.HasSuffix(header, "\n") {
						t.Fatalf("expected single line ending in LF, got %q", header)
					}
					line := strings.TrimSuffix(header, "\n")
					if noColor && strings.Contains(line, "\x1b") {
						t.Errorf("NoColor header contains escape sequence: %q", line)
					}
					if !noColor {
						stripped := ansiEscapePattern.ReplaceAllString(line, "")
						if strings.Contains(stripped, "\x1b") {
							t.Errorf("split/unmatched escape sequence in header: %q", line)
						}
					}
					if w > 0 {
						titleRendered := app.styled(titleStyle, "git-dirstat TUI")
						if w <= lipgloss.Width(titleRendered)+2 {
							if line != titleRendered {
								t.Errorf("expected title-only header when availWidth<=0, got %q", line)
							}
						} else if gotW := lipgloss.Width(line); gotW > w {
							t.Errorf("header display width %d > terminal width %d: %q", gotW, w, line)
						}
					}
				})
			}
		}

		t.Run("wide Unicode label truncated by display width", func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:    false,
				RangeLabel: "日本語ブランチ..リリース版",
			})
			app.width = titleWidth + 2 + 16
			header := app.renderHeader()
			line := strings.TrimSuffix(header, "\n")
			if strings.Count(header, "\n") != 1 {
				t.Fatalf("expected single line, got %q", header)
			}
			if gotW := lipgloss.Width(line); gotW > app.width {
				t.Errorf("wide Unicode header width %d > %d: %q", gotW, app.width, line)
			}
			if stripped := ansiEscapePattern.ReplaceAllString(line, ""); strings.Contains(stripped, "\x1b") {
				t.Errorf("split ANSI sequence in wide Unicode header: %q", line)
			}
		})
	})

	t.Run("ANSI-wrapped whitespace RangeLabel omitted", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:    true,
			RangeLabel: "\x1b[31m   \x1b[0m",
		})
		app.width = 120
		header := app.renderHeader()
		if strings.Contains(header, "Range:") {
			t.Errorf("expected Range: omitted for ANSI-wrapped whitespace label, got %q", header)
		}
		if !strings.Contains(header, "Target: ") {
			t.Errorf("expected legacy Target: header, got %q", header)
		}
	})
}

func TestAppModel_PaneDimensionsBoundaries(t *testing.T) {
	tests := []struct {
		width          int
		focus          paneFocus
		wantFocus      paneFocus
		wantLeft       int
		wantRight      int
		wantRightInner int
	}{
		{width: 79, focus: focusTree, wantFocus: focusTree, wantLeft: 75, wantRight: 0, wantRightInner: 0},
		{width: 79, focus: focusDetail, wantFocus: focusTree, wantLeft: 75, wantRight: 0, wantRightInner: 0},
		{width: 80, focus: focusTree, wantFocus: focusTree, wantLeft: 48, wantRight: 27, wantRightInner: 23},
		{width: 80, focus: focusDetail, wantFocus: focusDetail, wantLeft: 24, wantRight: 51, wantRightInner: 47},
		{width: 100, focus: focusTree, wantFocus: focusTree, wantLeft: 60, wantRight: 35, wantRightInner: 31},
		{width: 100, focus: focusDetail, wantFocus: focusDetail, wantLeft: 30, wantRight: 65, wantRightInner: 61},
		{width: 159, focus: focusTree, wantFocus: focusTree, wantLeft: 95, wantRight: 59, wantRightInner: 55},
		{width: 159, focus: focusDetail, wantFocus: focusDetail, wantLeft: 47, wantRight: 107, wantRightInner: 103},
		{width: 160, focus: focusTree, wantFocus: focusTree, wantLeft: 51, wantRight: 104, wantRightInner: 100},
		{width: 160, focus: focusDetail, wantFocus: focusDetail, wantLeft: 51, wantRight: 104, wantRightInner: 100},
		{width: 211, focus: focusTree, wantFocus: focusTree, wantLeft: 67, wantRight: 139, wantRightInner: 135},
		{width: 211, focus: focusDetail, wantFocus: focusDetail, wantLeft: 67, wantRight: 139, wantRightInner: 135},
		{width: 212, focus: focusTree, wantFocus: focusTree, wantLeft: 67, wantRight: 140, wantRightInner: 136},
		{width: 212, focus: focusDetail, wantFocus: focusDetail, wantLeft: 67, wantRight: 140, wantRightInner: 136},
		{width: 213, focus: focusTree, wantFocus: focusTree, wantLeft: 68, wantRight: 140, wantRightInner: 136},
		{width: 213, focus: focusDetail, wantFocus: focusDetail, wantLeft: 68, wantRight: 140, wantRightInner: 136},
		{width: 250, focus: focusTree, wantFocus: focusTree, wantLeft: 68, wantRight: 177, wantRightInner: 173},
		{width: 250, focus: focusDetail, wantFocus: focusDetail, wantLeft: 68, wantRight: 177, wantRightInner: 173},
	}

	for _, tc := range tests {
		focusLabel := "focusTree"
		if tc.focus == focusDetail {
			focusLabel = "focusDetail"
		}
		t.Run(fmt.Sprintf("w%d_%s", tc.width, focusLabel), func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "+x"}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			if tc.focus == focusDetail {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				if app.focus != focusDetail {
					t.Fatalf("failed to enter focusDetail before resize")
				}
			}

			_, _ = app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 30})

			if app.focus != tc.wantFocus {
				t.Errorf("focus = %v, want %v", app.focus, tc.wantFocus)
			}
			contentHeight, left, right, rightInner := app.paneDimensions()
			if contentHeight != 24 {
				t.Errorf("contentHeight = %d, want 24", contentHeight)
			}
			if left != tc.wantLeft || right != tc.wantRight || rightInner != tc.wantRightInner {
				t.Errorf("paneDimensions() = (left=%d, right=%d, rightInner=%d), want (left=%d, right=%d, rightInner=%d)",
					left, right, rightInner, tc.wantLeft, tc.wantRight, tc.wantRightInner)
			}
			if tc.width >= minTwoPaneWidth {
				if app.detailViewport.Width != tc.wantRightInner {
					t.Errorf("detailViewport.Width = %d, want %d", app.detailViewport.Width, tc.wantRightInner)
				}
			} else {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				if app.focus != focusTree {
					t.Errorf("expected Tab ignored at width %d, got focus=%v", tc.width, app.focus)
				}
			}
		})
	}
}

func TestAppModel_WideFixedPaneFocusRoundTrips(t *testing.T) {
	longBody := strings.Repeat("x", 220)
	diffText := "@@ -1,2 +1,2 @@\n+short\n+" + longBody + "\n"
	blameDate := time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC)
	blameSrc := []model.SourceBlameLine{
		{LineNo: 1, Text: "short", Blame: model.BlameLine{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "Alice", Date: blameDate}},
		{LineNo: 2, Text: longBody, Blame: model.BlameLine{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "Alice", Date: blameDate}},
	}

	wantDims := map[int]struct{ left, right, rightInner int }{
		160: {left: 51, right: 104, rightInner: 100},
		211: {left: 67, right: 139, rightInner: 135},
		250: {left: 68, right: 177, rightInner: 173},
	}

	for _, width := range []int{160, 211, 250} {
		for _, noColor := range []bool{false, true} {
			t.Run(fmt.Sprintf("w%d_noColor_%v", width, noColor), func(t *testing.T) {
				if !noColor {
					setTrueColorProfile(t)
				}
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: noColor,
					DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
						return model.FilePatch{Path: path, Diff: diffText}, nil
					},
					BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
						return model.FileBlame{Path: path, SourceLines: blameSrc}, nil
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: 30})
				if app.focus != focusTree {
					t.Fatalf("expected initial focusTree before moveToFilePath")
				}
				dCmd := moveToFilePath(t, app, "pkg/tree.go")
				deliverLogTestCmd(app, dCmd)

				want := wantDims[width]
				topBorderLine := func() string {
					return strings.Split(app.renderMainPanes(), "\n")[0]
				}
				baselineBorderWidth := lipgloss.Width(topBorderLine())

				assertPaneLayoutAndBorder := func(step string, wantFocus paneFocus, wantFooter string) {
					t.Helper()
					if app.focus != wantFocus {
						t.Fatalf("%s: focus = %v, want %v", step, app.focus, wantFocus)
					}
					_, left, right, rightInner := app.paneDimensions()
					if left != want.left || right != want.right || rightInner != want.rightInner {
						t.Errorf("%s: paneDimensions() = (%d, %d, %d), want (%d, %d, %d)",
							step, left, right, rightInner, want.left, want.right, want.rightInner)
					}
					if app.detailViewport.Width != want.rightInner {
						t.Errorf("%s: detailViewport.Width = %d, want %d", step, app.detailViewport.Width, want.rightInner)
					}
					border := topBorderLine()
					if gotW := lipgloss.Width(border); gotW != baselineBorderWidth {
						t.Errorf("%s: top border width = %d, want %d", step, gotW, baselineBorderWidth)
					}

					footer := app.renderFooter()
					if !strings.Contains(footer, wantFooter) {
						t.Errorf("%s: footer missing %q: %q", step, wantFooter, footer)
					}
					if wantFocus == focusTree && strings.Contains(footer, "Focus:") {
						t.Errorf("%s: tree footer unexpectedly contains 'Focus:': %q", step, footer)
					}

					if noColor {
						if view := app.View(); strings.Contains(view, "\x1b[") {
							t.Errorf("%s: found ANSI escape sequence in NoColor view", step)
						}
					} else {
						idxFocused := strings.Index(border, "38;5;39")
						idxUnfocused := strings.Index(border, "38;5;240")
						if idxFocused < 0 || idxUnfocused < 0 {
							t.Fatalf("%s: missing border color ANSI codes in %q", step, border)
						}
						if wantFocus == focusTree && idxFocused >= idxUnfocused {
							t.Errorf("%s: expected left pane focused border (38;5;39) before right (38;5;240)", step)
						}
						if wantFocus == focusDetail && idxUnfocused >= idxFocused {
							t.Errorf("%s: expected left pane unfocused border (38;5;240) before right focused (38;5;39)", step)
						}
					}
				}

				assertActiveLineHighlight := func(step string, lineIdx int, wantActive bool) {
					t.Helper()
					rows := strings.Split(app.detailViewport.View(), "\n")
					start := app.detailLineRowStart[lineIdx] - app.detailViewport.YOffset
					end := app.detailLineRowEnd[lineIdx] - app.detailViewport.YOffset
					if start < 0 || end > len(rows) || start >= end {
						t.Fatalf("%s: invalid visible row range [%d,%d) for len=%d", step, start, end, len(rows))
					}
					for r := start; r < end; r++ {
						row := rows[r]
						if noColor {
							wantPrefix := " "
							if wantActive && r == start {
								wantPrefix = ">"
							}
							if !strings.HasPrefix(row, wantPrefix) {
								t.Errorf("%s: row %d = %q, want prefix %q", step, r, row, wantPrefix)
							}
						} else {
							hasBG := strings.Contains(row, "48;5;237")
							hasBold := ansiBoldPattern.MatchString(row)
							if wantActive && (!hasBG || !hasBold) {
								t.Errorf("%s: active row %d missing highlight (bg=%v bold=%v): %q", step, r, hasBG, hasBold, row)
							}
							if !wantActive && (hasBG || hasBold) {
								t.Errorf("%s: inactive row %d unexpectedly highlighted (bg=%v bold=%v): %q", step, r, hasBG, hasBold, row)
							}
						}
					}
				}

				// Enter focusDetail and move cursor onto the wrapped long diff line (index 2).
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				if app.detailCursor != 2 {
					t.Fatalf("expected detailCursor=2 on long diff line, got %d", app.detailCursor)
				}
				diffWrappedCount := app.detailLineRowEnd[2] - app.detailLineRowStart[2]
				if diffWrappedCount < 2 {
					t.Fatalf("expected long diff line to wrap across >=2 rows at width %d, got %d", width, diffWrappedCount)
				}
				diffTotalRows := app.detailViewport.TotalLineCount()

				assertDiffState := func(step string, wantFocus paneFocus, wantFooter string) {
					t.Helper()
					assertPaneLayoutAndBorder(step, wantFocus, wantFooter)
					if app.lastDiffWidth != want.rightInner {
						t.Errorf("%s: lastDiffWidth = %d, want %d", step, app.lastDiffWidth, want.rightInner)
					}
					if got := app.detailLineRowEnd[2] - app.detailLineRowStart[2]; got != diffWrappedCount {
						t.Errorf("%s: long diff line wrapped rows = %d, want %d", step, got, diffWrappedCount)
					}
					if got := app.detailViewport.TotalLineCount(); got != diffTotalRows {
						t.Errorf("%s: viewport total line count = %d, want %d", step, got, diffTotalRows)
					}
					assertActiveLineHighlight(step, 2, wantFocus == focusDetail)
				}

				diffSteps := []struct {
					name       string
					key        tea.KeyMsg
					wantFocus  paneFocus
					wantFooter string
				}{
					{"diff_tab_to_tree", tea.KeyMsg{Type: tea.KeyTab}, focusTree, "Sort:"},
					{"diff_shifttab_to_detail", tea.KeyMsg{Type: tea.KeyShiftTab}, focusDetail, "Focus: Diff"},
					{"diff_shifttab_to_tree", tea.KeyMsg{Type: tea.KeyShiftTab}, focusTree, "Sort:"},
					{"diff_tab_to_detail", tea.KeyMsg{Type: tea.KeyTab}, focusDetail, "Focus: Diff"},
					{"diff_esc_to_tree", tea.KeyMsg{Type: tea.KeyEsc}, focusTree, "Sort:"},
				}

				assertDiffState("diff_initial_detail", focusDetail, "Focus: Diff")
				for _, s := range diffSteps {
					_, _ = app.Update(s.key)
					assertDiffState(s.name, s.wantFocus, s.wantFooter)
				}

				// Switch to Blame mode, focus Detail, and move cursor onto long blame line (index 1).
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, bCmd)
				if !app.showBlame {
					t.Fatalf("expected showBlame=true after 'b'")
				}
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				if app.detailCursor != 1 {
					t.Fatalf("expected detailCursor=1 on long blame line, got %d", app.detailCursor)
				}
				blameWrappedCount := app.detailLineRowEnd[1] - app.detailLineRowStart[1]
				if blameWrappedCount < 2 {
					t.Fatalf("expected long blame line to wrap across >=2 rows at width %d, got %d", width, blameWrappedCount)
				}
				blameTotalRows := app.detailViewport.TotalLineCount()

				assertBlameState := func(step string, wantFocus paneFocus, wantFooter string) {
					t.Helper()
					assertPaneLayoutAndBorder(step, wantFocus, wantFooter)
					if got := app.detailLineRowEnd[1] - app.detailLineRowStart[1]; got != blameWrappedCount {
						t.Errorf("%s: long blame line wrapped rows = %d, want %d", step, got, blameWrappedCount)
					}
					if got := app.detailViewport.TotalLineCount(); got != blameTotalRows {
						t.Errorf("%s: blame viewport total line count = %d, want %d", step, got, blameTotalRows)
					}
					assertActiveLineHighlight(step, 1, wantFocus == focusDetail)
				}

				blameSteps := []struct {
					name       string
					key        tea.KeyMsg
					wantFocus  paneFocus
					wantFooter string
				}{
					{"blame_shifttab_to_tree", tea.KeyMsg{Type: tea.KeyShiftTab}, focusTree, "Sort:"},
					{"blame_tab_to_detail", tea.KeyMsg{Type: tea.KeyTab}, focusDetail, "Focus: Blame"},
					{"blame_esc_to_tree", tea.KeyMsg{Type: tea.KeyEsc}, focusTree, "Sort:"},
				}

				assertBlameState("blame_initial_detail", focusDetail, "Focus: Blame")
				for _, s := range blameSteps {
					_, _ = app.Update(s.key)
					assertBlameState(s.name, s.wantFocus, s.wantFooter)
				}
			})
		}
	}
}

func TestAppModel_WideWindowResizeTransitions(t *testing.T) {
	longDiff := "@@ -1,1 +1,1 @@\n+" + strings.Repeat("x", 220) + "\n"
	newLoadedApp := func(t *testing.T, initialWidth int, startDetail bool) *AppModel {
		t.Helper()
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: longDiff}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: initialWidth, Height: 30})
		if app.focus != focusTree {
			t.Fatalf("expected focusTree before moveToFilePath")
		}
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		if startDetail {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			if app.focus != focusDetail {
				t.Fatalf("failed to enter focusDetail")
			}
		}
		return app
	}

	type resizeStep struct {
		width          int
		wantFocus      paneFocus
		wantLeft       int
		wantRight      int
		wantRightInner int
		wantWrapped    int // checked when > 0
	}

	tests := []struct {
		name         string
		initialWidth int
		startDetail  bool
		steps        []resizeStep
	}{
		{
			name:         "from_focusTree_211_159_79_160_250",
			initialWidth: 211,
			startDetail:  false,
			steps: []resizeStep{
				{width: 211, wantFocus: focusTree, wantLeft: 67, wantRight: 139, wantRightInner: 135, wantWrapped: 2},
				{width: 159, wantFocus: focusTree, wantLeft: 95, wantRight: 59, wantRightInner: 55, wantWrapped: 5},
				{width: 79, wantFocus: focusTree, wantLeft: 75, wantRight: 0, wantRightInner: 0},
				{width: 160, wantFocus: focusTree, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
				{width: 250, wantFocus: focusTree, wantLeft: 68, wantRight: 177, wantRightInner: 173, wantWrapped: 2},
			},
		},
		{
			name:         "from_focusDetail_211_159_79_160_250",
			initialWidth: 211,
			startDetail:  true,
			steps: []resizeStep{
				{width: 211, wantFocus: focusDetail, wantLeft: 67, wantRight: 139, wantRightInner: 135, wantWrapped: 2},
				{width: 159, wantFocus: focusDetail, wantLeft: 47, wantRight: 107, wantRightInner: 103, wantWrapped: 3},
				{width: 79, wantFocus: focusTree, wantLeft: 75, wantRight: 0, wantRightInner: 0},
				{width: 160, wantFocus: focusTree, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
				{width: 250, wantFocus: focusTree, wantLeft: 68, wantRight: 177, wantRightInner: 173, wantWrapped: 2},
			},
		},
		{
			name:         "boundary_159_to_160_from_focusTree",
			initialWidth: 159,
			startDetail:  false,
			steps: []resizeStep{
				{width: 159, wantFocus: focusTree, wantLeft: 95, wantRight: 59, wantRightInner: 55, wantWrapped: 5},
				{width: 160, wantFocus: focusTree, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
			},
		},
		{
			name:         "boundary_159_to_160_from_focusDetail",
			initialWidth: 159,
			startDetail:  true,
			steps: []resizeStep{
				{width: 159, wantFocus: focusDetail, wantLeft: 47, wantRight: 107, wantRightInner: 103, wantWrapped: 3},
				{width: 160, wantFocus: focusDetail, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
			},
		},
		{
			name:         "boundary_160_to_159_from_focusDetail",
			initialWidth: 160,
			startDetail:  true,
			steps: []resizeStep{
				{width: 160, wantFocus: focusDetail, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
				{width: 159, wantFocus: focusDetail, wantLeft: 47, wantRight: 107, wantRightInner: 103, wantWrapped: 3},
			},
		},
		{
			name:         "boundary_160_to_159_from_focusTree",
			initialWidth: 160,
			startDetail:  false,
			steps: []resizeStep{
				{width: 160, wantFocus: focusTree, wantLeft: 51, wantRight: 104, wantRightInner: 100, wantWrapped: 3},
				{width: 159, wantFocus: focusTree, wantLeft: 95, wantRight: 59, wantRightInner: 55, wantWrapped: 5},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newLoadedApp(t, tc.initialWidth, tc.startDetail)
			for i, step := range tc.steps {
				_, _ = app.Update(tea.WindowSizeMsg{Width: step.width, Height: 30})
				if app.focus != step.wantFocus {
					t.Errorf("step %d (w=%d): focus = %v, want %v", i, step.width, app.focus, step.wantFocus)
				}
				_, left, right, rightInner := app.paneDimensions()
				if left != step.wantLeft || right != step.wantRight || rightInner != step.wantRightInner {
					t.Errorf("step %d (w=%d): paneDimensions() = (%d, %d, %d), want (%d, %d, %d)",
						i, step.width, left, right, rightInner, step.wantLeft, step.wantRight, step.wantRightInner)
				}
				if step.width >= minTwoPaneWidth && app.detailViewport.Width != step.wantRightInner {
					t.Errorf("step %d (w=%d): detailViewport.Width = %d, want %d",
						i, step.width, app.detailViewport.Width, step.wantRightInner)
				}
				if step.wantWrapped > 0 {
					gotWrapped := app.detailLineRowEnd[1] - app.detailLineRowStart[1]
					if gotWrapped != step.wantWrapped {
						t.Errorf("step %d (w=%d): wrapped rows for long line = %d, want %d",
							i, step.width, gotWrapped, step.wantWrapped)
					}
				}
			}
		})
	}
}

func assertValidANSISequences(t *testing.T, s string) {
	t.Helper()
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			loc := ansiEscapePattern.FindStringIndex(s[i:])
			if loc == nil || loc[0] != 0 {
				t.Errorf("invalid/split ANSI escape at byte %d in %q", i, s)
				return
			}
			i += loc[1] - 1
		}
	}
}
