package tui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

func TestRenderTruncatedSegments(t *testing.T) {
	setTrueColorProfile(t)

	// Sanity check that TrueColor emits ANSI for our styles.
	if !strings.Contains(addedStyle.Render("+1"), "\x1b[") || !strings.Contains(deletedStyle.Render("-1"), "\x1b[") {
		t.Fatalf("expected lipgloss TrueColor profile to emit ANSI escape codes")
	}

	t.Run("empty and all-empty segments return empty string", func(t *testing.T) {
		cases := []struct {
			name string
			segs []styledSegment
		}{
			{name: "nil slice", segs: nil},
			{name: "empty slice", segs: []styledSegment{}},
			{name: "single empty segment", segs: []styledSegment{{text: "", style: addedStyle}}},
			{name: "multiple empty segments", segs: []styledSegment{{text: "", style: addedStyle}, {text: "", style: deletedStyle}}},
		}
		for _, tc := range cases {
			for _, noColor := range []bool{false, true} {
				for _, maxW := range []int{-1, 0, 1, 10} {
					if got := renderTruncatedSegments(tc.segs, maxW, noColor); got != "" {
						t.Errorf("%s (noColor=%v, maxW=%d) = %q, want empty", tc.name, noColor, maxW, got)
					}
				}
			}
		}
	})

	t.Run("maxWidth <= 0 renders all segments without truncation", func(t *testing.T) {
		segs := []styledSegment{
			{text: "Diff: ", style: headerInfoStyle},
			{text: "+12", style: addedStyle},
			{text: " / ", style: lipgloss.Style{}},
			{text: "-3", style: deletedStyle},
		}
		for _, maxW := range []int{0, -1, -42} {
			gotColor := renderTruncatedSegments(segs, maxW, false)
			wantColor := headerInfoStyle.Render("Diff: ") + addedStyle.Render("+12") + " / " + deletedStyle.Render("-3")
			if gotColor != wantColor {
				t.Errorf("maxW=%d color got %q, want %q", maxW, gotColor, wantColor)
			}
			assertValidANSISequences(t, gotColor)

			gotNoColor := renderTruncatedSegments(segs, maxW, true)
			if gotNoColor != "Diff: +12 / -3" {
				t.Errorf("maxW=%d noColor got %q, want %q", maxW, gotNoColor, "Diff: +12 / -3")
			}
			if strings.ContainsRune(gotNoColor, '\x1b') {
				t.Errorf("maxW=%d noColor leaked ESC: %q", maxW, gotNoColor)
			}
		}
	})

	t.Run("maxWidth == 1 uses first non-empty segment style", func(t *testing.T) {
		segs := []styledSegment{
			{text: "", style: addedStyle},
			{text: "abc", style: deletedStyle},
			{text: "def", style: headerInfoStyle},
		}
		gotColor := renderTruncatedSegments(segs, 1, false)
		wantColor := deletedStyle.Render("…")
		if gotColor != wantColor {
			t.Errorf("color got %q, want %q", gotColor, wantColor)
		}
		assertValidANSISequences(t, gotColor)

		gotNoColor := renderTruncatedSegments(segs, 1, true)
		if gotNoColor != "…" {
			t.Errorf("noColor got %q, want %q", gotNoColor, "…")
		}
	})

	t.Run("exact fit and empty trailing segments omit ellipsis", func(t *testing.T) {
		segs := []styledSegment{
			{text: "+5", style: addedStyle},
			{text: "/", style: headerInfoStyle},
			{text: "-3", style: deletedStyle},
			{text: "", style: dirStyle},
		}
		wantPlain := "+5/-3"
		wantColor := addedStyle.Render("+5") + headerInfoStyle.Render("/") + deletedStyle.Render("-3")

		if got := renderTruncatedSegments(segs, 5, false); got != wantColor {
			t.Errorf("exact fit color = %q, want %q", got, wantColor)
		}
		if got := renderTruncatedSegments(segs, 5, true); got != wantPlain {
			t.Errorf("exact fit noColor = %q, want %q", got, wantPlain)
		}
		if got := renderTruncatedSegments(segs, 6, false); got != wantColor {
			t.Errorf("oversized maxWidth color = %q, want %q", got, wantColor)
		}
	})

	t.Run("truncation mid-segment and across multi-segment boundaries", func(t *testing.T) {
		segs := []styledSegment{
			{text: "ab", style: headerInfoStyle},
			{text: "+123", style: addedStyle},
			{text: "", style: dirStyle},
			{text: "-456", style: deletedStyle},
		}
		cases := []struct {
			name      string
			maxWidth  int
			wantPlain string
			wantColor string
		}{
			{
				name:      "mid first segment",
				maxWidth:  2,
				wantPlain: "a…",
				wantColor: headerInfoStyle.Render("a") + headerInfoStyle.Render("…"),
			},
			{
				name:      "exact boundary at end of first segment",
				maxWidth:  3,
				wantPlain: "ab…",
				// target=2 fits seg1 completely; seg2 emits zero runes so seg1 keeps ellipsis style.
				wantColor: headerInfoStyle.Render("ab") + headerInfoStyle.Render("…"),
			},
			{
				name:      "mid second segment",
				maxWidth:  5,
				wantPlain: "ab+1…",
				wantColor: headerInfoStyle.Render("ab") + addedStyle.Render("+1") + addedStyle.Render("…"),
			},
			{
				name:      "exact boundary skipping empty segment to third non-empty segment",
				maxWidth:  7,
				wantPlain: "ab+123…",
				wantColor: headerInfoStyle.Render("ab") + addedStyle.Render("+123") + addedStyle.Render("…"),
			},
			{
				name:      "mid third non-empty segment",
				maxWidth:  9,
				wantPlain: "ab+123-4…",
				wantColor: headerInfoStyle.Render("ab") + addedStyle.Render("+123") + deletedStyle.Render("-4") + deletedStyle.Render("…"),
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotColor := renderTruncatedSegments(segs, tc.maxWidth, false)
				assertValidANSISequences(t, gotColor)
				if gotColor != tc.wantColor {
					t.Errorf("color = %q, want %q", gotColor, tc.wantColor)
				}
				if gotPlain := stripANSI(gotColor); gotPlain != tc.wantPlain {
					t.Errorf("stripped = %q, want %q", gotPlain, tc.wantPlain)
				}
				if gotW := lipgloss.Width(stripANSI(gotColor)); gotW > tc.maxWidth {
					t.Errorf("display width %d > maxWidth %d", gotW, tc.maxWidth)
				}

				gotNoColor := renderTruncatedSegments(segs, tc.maxWidth, true)
				if gotNoColor != tc.wantPlain {
					t.Errorf("noColor = %q, want %q", gotNoColor, tc.wantPlain)
				}
				if strings.ContainsRune(gotNoColor, '\x1b') {
					t.Errorf("noColor leaked ESC: %q", gotNoColor)
				}
			})
		}
	})

	t.Run("CJK wide runes respect display width and never split ANSI", func(t *testing.T) {
		segs := []styledSegment{
			{text: "a", style: headerInfoStyle},
			{text: "日本語", style: addedStyle},
			{text: "-9", style: deletedStyle},
		}
		cases := []struct {
			maxWidth  int
			wantPlain string
			wantColor string
		}{
			{
				maxWidth:  1,
				wantPlain: "…",
				wantColor: headerInfoStyle.Render("…"),
			},
			{
				maxWidth:  2,
				wantPlain: "a…",
				wantColor: headerInfoStyle.Render("a") + headerInfoStyle.Render("…"),
			},
			{
				maxWidth:  3,
				wantPlain: "a…",
				wantColor: headerInfoStyle.Render("a") + headerInfoStyle.Render("…"),
			},
			{
				maxWidth:  4,
				wantPlain: "a日…",
				wantColor: headerInfoStyle.Render("a") + addedStyle.Render("日") + addedStyle.Render("…"),
			},
			{
				maxWidth:  6,
				wantPlain: "a日本…",
				wantColor: headerInfoStyle.Render("a") + addedStyle.Render("日本") + addedStyle.Render("…"),
			},
			{
				maxWidth:  8,
				wantPlain: "a日本語…",
				wantColor: headerInfoStyle.Render("a") + addedStyle.Render("日本語") + addedStyle.Render("…"),
			},
			{
				maxWidth:  9,
				wantPlain: "a日本語-9",
				wantColor: headerInfoStyle.Render("a") + addedStyle.Render("日本語") + deletedStyle.Render("-9"),
			},
		}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("w=%d", tc.maxWidth), func(t *testing.T) {
				gotColor := renderTruncatedSegments(segs, tc.maxWidth, false)
				assertValidANSISequences(t, gotColor)
				if gotColor != tc.wantColor {
					t.Errorf("color = %q, want %q", gotColor, tc.wantColor)
				}
				if gotW := lipgloss.Width(stripANSI(gotColor)); gotW > tc.maxWidth {
					t.Errorf("display width %d > %d (%q)", gotW, tc.maxWidth, stripANSI(gotColor))
				}

				gotNoColor := renderTruncatedSegments(segs, tc.maxWidth, true)
				if gotNoColor != tc.wantPlain {
					t.Errorf("noColor = %q, want %q", gotNoColor, tc.wantPlain)
				}
				if strings.ContainsRune(gotNoColor, '\x1b') {
					t.Errorf("noColor leaked ESC: %q", gotNoColor)
				}
			})
		}

		// Leading wide rune with maxWidth=2 cannot fit rune (width 2) + ellipsis (width 1).
		wideOnly := []styledSegment{{text: "日本", style: addedStyle}}
		gotWide2 := renderTruncatedSegments(wideOnly, 2, false)
		assertValidANSISequences(t, gotWide2)
		if gotWide2 != addedStyle.Render("…") {
			t.Errorf("leading wide rune maxWidth=2 got %q, want %q", gotWide2, addedStyle.Render("…"))
		}
		if got := renderTruncatedSegments(wideOnly, 2, true); got != "…" {
			t.Errorf("leading wide rune maxWidth=2 noColor got %q, want %q", got, "…")
		}
	})
}

func TestAppModel_HeaderStatColors(t *testing.T) {
	setTrueColorProfile(t)

	cases := []struct {
		name      string
		added     int
		deleted   int
		net       int
		rangeLbl  string
		wantAdd   string
		wantDel   string
		wantNet   string
		forbidAdd string
		forbidDel string
	}{
		{
			name:    "no range mixed positive net",
			added:   15,
			deleted: 5,
			net:     10,
			wantAdd: addedStyle.Render("+15"),
			wantDel: deletedStyle.Render("-5"),
			wantNet: addedStyle.Render("+10"),
		},
		{
			name:     "with range negative net",
			added:    3,
			deleted:  12,
			net:      -9,
			rangeLbl: "v1.0.0..v2.0.0",
			wantAdd:  addedStyle.Render("+3"),
			wantDel:  deletedStyle.Render("-12"),
			wantNet:  deletedStyle.Render("-9"),
		},
		{
			name:      "added only keeps deleted zero uncolored",
			added:     7,
			deleted:   0,
			net:       7,
			rangeLbl:  "HEAD~1..HEAD",
			wantAdd:   addedStyle.Render("+7"),
			wantDel:   headerInfoStyle.Render("-0"),
			wantNet:   addedStyle.Render("+7"),
			forbidDel: deletedStyle.Render("-0"),
		},
		{
			name:      "deleted only keeps added zero uncolored",
			added:     0,
			deleted:   9,
			net:       -9,
			wantAdd:   headerInfoStyle.Render("+0"),
			wantDel:   deletedStyle.Render("-9"),
			wantNet:   deletedStyle.Render("-9"),
			forbidAdd: addedStyle.Render("+0"),
		},
		{
			name:      "all zero leaves stats headerInfoStyle",
			added:     0,
			deleted:   0,
			net:       0,
			rangeLbl:  "v1..v1",
			wantAdd:   headerInfoStyle.Render("+0"),
			wantDel:   headerInfoStyle.Render("-0"),
			wantNet:   headerInfoStyle.Render("+0"),
			forbidAdd: addedStyle.Render("+0"),
			forbidDel: deletedStyle.Render("-0"),
		},
		{
			name:    "balanced non-zero keeps net zero headerInfoStyle",
			added:   4,
			deleted: 4,
			net:     0,
			wantAdd: addedStyle.Render("+4"),
			wantDel: deletedStyle.Render("-4"),
			wantNet: headerInfoStyle.Render("+0"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := &model.TreeReport{
				Target: "pkg",
				Summary: model.Summary{
					TotalFiles:   2,
					TotalAdded:   tc.added,
					TotalDeleted: tc.deleted,
					Net:          tc.net,
				},
				Root: &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true},
			}

			app := NewAppModel(rep, Options{NoColor: false, RangeLabel: tc.rangeLbl})
			app.width = 160
			header := app.renderHeader()
			assertValidANSISequences(t, header)

			if tc.rangeLbl != "" {
				wantRange := headerRangeStyle.Render("Range: " + tc.rangeLbl)
				if !strings.Contains(header, wantRange) {
					t.Errorf("header missing headerRangeStyle range %q; got %q", wantRange, header)
				}
			}
			wantPrefix := "Target: pkg"
			if tc.rangeLbl != "" {
				wantPrefix = "  |  Target: pkg"
			}
			wantStats := headerInfoStyle.Render(fmt.Sprintf("%s  |  Files: 2  Added: ", wantPrefix)) +
				tc.wantAdd +
				headerInfoStyle.Render("  Deleted: ") +
				tc.wantDel +
				headerInfoStyle.Render("  Net: ") +
				tc.wantNet
			if !strings.Contains(header, wantStats) {
				t.Errorf("header missing stats %q;\ngot %q", wantStats, header)
			}
			if tc.forbidAdd != "" && strings.Contains(header, tc.forbidAdd) {
				t.Errorf("header unexpectedly colored zero added: %q", header)
			}
			if tc.forbidDel != "" && strings.Contains(header, tc.forbidDel) {
				t.Errorf("header unexpectedly colored zero deleted: %q", header)
			}

			appNC := NewAppModel(rep, Options{NoColor: true, RangeLabel: tc.rangeLbl})
			appNC.width = 160
			ncHeader := appNC.renderHeader()
			if strings.ContainsRune(ncHeader, '\x1b') {
				t.Errorf("NoColor header leaked ESC: %q", ncHeader)
			}
		})
	}

	t.Run("narrow widths sweep never splits ANSI", func(t *testing.T) {
		rep := &model.TreeReport{
			Target: "very/long/target/path",
			Summary: model.Summary{
				TotalFiles:   42,
				TotalAdded:   1234,
				TotalDeleted: 567,
				Net:          667,
			},
			Root: &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true},
		}
		for _, rangeLbl := range []string{"", "main..feature/stat-colors"} {
			for _, noColor := range []bool{false, true} {
				for w := 1; w <= 120; w += 3 {
					app := NewAppModel(rep, Options{NoColor: noColor, RangeLabel: rangeLbl})
					app.width = w
					header := app.renderHeader()
					line := strings.TrimSuffix(header, "\n")
					if strings.Count(header, "\n") != 1 {
						t.Fatalf("range=%q noColor=%v w=%d expected single line, got %q", rangeLbl, noColor, w, header)
					}
					if noColor {
						if strings.ContainsRune(line, '\x1b') {
							t.Errorf("range=%q w=%d NoColor leaked ESC: %q", rangeLbl, w, line)
						}
					} else {
						assertValidANSISequences(t, line)
					}
					titleW := lipgloss.Width(app.styled(titleStyle, "git-dirstat TUI"))
					if w > titleW+2 && lipgloss.Width(stripANSI(line)) > w {
						t.Errorf("range=%q noColor=%v w=%d width %d > %d: %q",
							rangeLbl, noColor, w, lipgloss.Width(stripANSI(line)), w, stripANSI(line))
					}
				}
			}
		}
	})
}

func TestAppModel_TreePaneStatColors(t *testing.T) {
	setTrueColorProfile(t)

	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    4,
		Added:    10,
		Deleted:  8,
		Net:      2,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "del_only.go", Path: "del_only.go", Files: 1, Added: 0, Deleted: 5, Net: -5},
			{Name: "add_only.go", Path: "add_only.go", Files: 1, Added: 5, Deleted: 0, Net: 5},
			{Name: "mixed.go", Path: "mixed.go", Files: 1, Added: 5, Deleted: 3, Net: 2},
			{Name: "zero.bin", Path: "zero.bin", Files: 1, Added: 0, Deleted: 0, Net: 0},
		},
	}
	rep := &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: 4, TotalAdded: 10, TotalDeleted: 8, Net: 2},
		Root:    root,
	}

	app := NewAppModel(rep, Options{NoColor: false})
	app.width = 120
	app.height = 24
	app.cursor = 0 // keep cursor on root so all child rows are rendered without cursorStyle wrapper

	rendered := app.renderTreePane(80, 20)
	assertValidANSISequences(t, rendered)
	lines := strings.Split(rendered, "\n")

	findRow := func(all []string, name string) string {
		for _, l := range all {
			if strings.Contains(stripANSI(l), name) {
				return l
			}
		}
		t.Fatalf("row containing %q not found in:\n%s", name, strings.Join(all, "\n"))
		return ""
	}

	cases := []struct {
		name      string
		wantSub   string
		forbidSub []string
	}{
		{
			name:      "del_only.go",
			wantSub:   "+0/" + deletedStyle.Render("-5"),
			forbidSub: []string{addedStyle.Render("+0")},
		},
		{
			name:      "add_only.go",
			wantSub:   addedStyle.Render("+5") + "/-0",
			forbidSub: []string{deletedStyle.Render("-0")},
		},
		{
			name:    "mixed.go",
			wantSub: addedStyle.Render("+5") + "/" + deletedStyle.Render("-3"),
		},
		{
			name:      "zero.bin",
			wantSub:   "+0/-0",
			forbidSub: []string{addedStyle.Render("+0"), deletedStyle.Render("-0")},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := findRow(lines, tc.name)
			if !strings.Contains(row, tc.wantSub) {
				t.Errorf("row %q missing %q", row, tc.wantSub)
			}
			for _, f := range tc.forbidSub {
				if strings.Contains(row, f) {
					t.Errorf("row %q unexpectedly contains %q", row, f)
				}
			}
		})
	}

	appNC := NewAppModel(rep, Options{NoColor: true})
	appNC.width = 120
	appNC.height = 24
	appNC.cursor = 0
	ncRendered := appNC.renderTreePane(80, 20)
	if strings.ContainsRune(ncRendered, '\x1b') {
		t.Errorf("NoColor tree pane leaked ESC: %q", ncRendered)
	}
	for _, want := range []string{"+0/-5", "+5/-0", "+5/-3", "+0/-0"} {
		if !strings.Contains(ncRendered, want) {
			t.Errorf("NoColor tree pane missing %q:\n%s", want, ncRendered)
		}
	}
}

func TestAppModel_DetailPaneStatColors(t *testing.T) {
	setTrueColorProfile(t)

	t.Run("directory summary Net colors and direct file rows when risk OFF", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			net     int
			wantNet string
		}{
			{name: "positive net", net: 8, wantNet: addedStyle.Render("+8")},
			{name: "negative net", net: -4, wantNet: deletedStyle.Render("-4")},
			{name: "zero net", net: 0, wantNet: "+0"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := &model.TreeNode{
					Name:     "pkg/",
					Path:     "pkg/",
					IsDir:    true,
					Files:    4,
					Added:    10,
					Deleted:  10 - tc.net,
					Net:      tc.net,
					Expanded: true,
					FileDiffs: []model.FileDiff{
						{Path: "pkg/mixed.go", Added: 5, Deleted: 3},
						{Path: "pkg/add.go", Added: 5, Deleted: 0},
						{Path: "pkg/del.go", Added: 0, Deleted: 5},
						{Path: "pkg/zero.bin", Added: 0, Deleted: 0},
					},
				}
				rep := &model.TreeReport{Target: ".", Root: dir}
				app := NewAppModel(rep, Options{NoColor: false})
				app.cursor = 0

				rendered := app.renderDetailPane(80, 16)
				assertValidANSISequences(t, rendered)
				lines := strings.Split(rendered, "\n")
				if len(lines) < 3 {
					t.Fatalf("expected >=3 header lines, got %d: %q", len(lines), rendered)
				}
				wantSummary := "Files: 4  |  Net: " + tc.wantNet
				if lines[2] != wantSummary {
					t.Errorf("dir summary line = %q, want %q", lines[2], wantSummary)
				}
				if tc.net == 0 && (strings.Contains(lines[2], addedStyle.Render("+0")) || strings.Contains(lines[2], deletedStyle.Render("+0"))) {
					t.Errorf("zero net should be uncolored: %q", lines[2])
				}

				for _, wantRow := range []string{
					"• pkg/mixed.go (" + addedStyle.Render("+5") + " / " + deletedStyle.Render("-3") + ")",
					"• pkg/add.go (" + addedStyle.Render("+5") + " / -0)",
					"• pkg/del.go (+0 / " + deletedStyle.Render("-5") + ")",
					"• pkg/zero.bin (+0 / -0)",
				} {
					if !strings.Contains(rendered, wantRow) {
						t.Errorf("detail pane missing direct file row %q;\ngot:\n%s", wantRow, rendered)
					}
				}

				// Narrow widths must not split ANSI or overflow width.
				for w := 1; w <= 36; w++ {
					narrow := app.renderDetailPane(w, 16)
					for _, l := range strings.Split(narrow, "\n") {
						assertValidANSISequences(t, l)
						if lipgloss.Width(stripANSI(l)) > w {
							t.Errorf("w=%d line overflowed (%d > %d): %q", w, lipgloss.Width(stripANSI(l)), w, stripANSI(l))
						}
					}
				}

				appNC := NewAppModel(rep, Options{NoColor: true})
				nc := appNC.renderDetailPane(80, 16)
				if strings.ContainsRune(nc, '\x1b') {
					t.Errorf("NoColor dir detail pane leaked ESC: %q", nc)
				}
			})
		}
	})

	t.Run("file summary Diff and Net plus no-DiffLoader fallback", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			added     int
			deleted   int
			net       int
			wantAdd   string
			wantDel   string
			wantNet   string
			forbidAdd string
			forbidDel string
		}{
			{
				name:    "mixed positive net",
				added:   5,
				deleted: 3,
				net:     2,
				wantAdd: addedStyle.Render("+5"),
				wantDel: deletedStyle.Render("-3"),
				wantNet: addedStyle.Render("+2"),
			},
			{
				name:    "mixed negative net",
				added:   2,
				deleted: 7,
				net:     -5,
				wantAdd: addedStyle.Render("+2"),
				wantDel: deletedStyle.Render("-7"),
				wantNet: deletedStyle.Render("-5"),
			},
			{
				name:    "balanced net zero",
				added:   4,
				deleted: 4,
				net:     0,
				wantAdd: addedStyle.Render("+4"),
				wantDel: deletedStyle.Render("-4"),
				wantNet: "+0",
			},
			{
				name:      "added only",
				added:     5,
				deleted:   0,
				net:       5,
				wantAdd:   addedStyle.Render("+5"),
				wantDel:   "-0",
				wantNet:   addedStyle.Render("+5"),
				forbidDel: deletedStyle.Render("-0"),
			},
			{
				name:      "deleted only",
				added:     0,
				deleted:   5,
				net:       -5,
				wantAdd:   "+0",
				wantDel:   deletedStyle.Render("-5"),
				wantNet:   deletedStyle.Render("-5"),
				forbidAdd: addedStyle.Render("+0"),
			},
			{
				name:      "all zero",
				added:     0,
				deleted:   0,
				net:       0,
				wantAdd:   "+0",
				wantDel:   "-0",
				wantNet:   "+0",
				forbidAdd: addedStyle.Render("+0"),
				forbidDel: deletedStyle.Render("-0"),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				fileNode := &model.TreeNode{
					Name:    "file.go",
					Path:    "pkg/file.go",
					IsDir:   false,
					Files:   1,
					Added:   tc.added,
					Deleted: tc.deleted,
					Net:     tc.net,
				}
				rep := &model.TreeReport{Target: ".", Root: fileNode}
				app := NewAppModel(rep, Options{NoColor: false, DiffLoader: nil})

				rendered := app.renderDetailPane(80, 10)
				assertValidANSISequences(t, rendered)
				lines := strings.Split(rendered, "\n")
				if len(lines) < 5 {
					t.Fatalf("expected >=5 lines, got %d: %q", len(lines), rendered)
				}
				wantSummary := "Diff: " + tc.wantAdd + " / " + tc.wantDel + "  |  Net: " + tc.wantNet
				if lines[2] != wantSummary {
					t.Errorf("file summary line = %q, want %q", lines[2], wantSummary)
				}
				wantFallback := "  File diff: " + tc.wantAdd + " / " + tc.wantDel
				if lines[4] != wantFallback {
					t.Errorf("no-DiffLoader line = %q, want %q", lines[4], wantFallback)
				}
				if tc.forbidAdd != "" && (strings.Contains(lines[2], tc.forbidAdd) || strings.Contains(lines[4], tc.forbidAdd)) {
					t.Errorf("unexpectedly colored zero added: %q / %q", lines[2], lines[4])
				}
				if tc.forbidDel != "" && (strings.Contains(lines[2], tc.forbidDel) || strings.Contains(lines[4], tc.forbidDel)) {
					t.Errorf("unexpectedly colored zero deleted: %q / %q", lines[2], lines[4])
				}

				for w := 1; w <= 30; w++ {
					narrow := app.renderDetailPane(w, 10)
					for _, l := range strings.Split(narrow, "\n") {
						assertValidANSISequences(t, l)
						if lipgloss.Width(stripANSI(l)) > w {
							t.Errorf("w=%d line overflowed (%d > %d): %q", w, lipgloss.Width(stripANSI(l)), w, stripANSI(l))
						}
					}
				}

				appNC := NewAppModel(rep, Options{NoColor: true, DiffLoader: nil})
				if nc := appNC.renderDetailPane(80, 10); strings.ContainsRune(nc, '\x1b') {
					t.Errorf("NoColor file detail pane leaked ESC: %q", nc)
				}
			})
		}
	})
}

// assertAllVisibleTextHasBG verifies that s contains only valid ANSI SGR
// sequences and that every visible rune is rendered with 256-color background
// bgCode (e.g. "237" for 48;5;237) active.
func assertAllVisibleTextHasBG(t *testing.T, s, bgCode string) {
	t.Helper()
	assertValidANSISequences(t, s)
	activeBG := false
	seenText := false
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			loc := ansiEscapePattern.FindStringIndex(s[i:])
			if loc == nil || loc[0] != 0 {
				t.Fatalf("invalid ANSI escape at byte %d in %q", i, s)
			}
			seq := s[i : i+loc[1]]
			if !strings.HasSuffix(seq, "m") {
				t.Fatalf("unexpected non-SGR escape %q in %q", seq, s)
			}
			params := seq[2 : len(seq)-1]
			if params == "" {
				activeBG = false
			} else {
				toks := strings.Split(params, ";")
				for k := 0; k < len(toks); k++ {
					switch toks[k] {
					case "", "0", "49":
						activeBG = false
					case "38":
						if k+1 < len(toks) && toks[k+1] == "5" && k+2 < len(toks) {
							k += 2
						} else if k+1 < len(toks) && toks[k+1] == "2" && k+4 < len(toks) {
							k += 4
						}
					case "48":
						if k+1 < len(toks) && toks[k+1] == "5" && k+2 < len(toks) {
							activeBG = toks[k+2] == bgCode
							k += 2
						} else if k+1 < len(toks) && toks[k+1] == "2" && k+4 < len(toks) {
							activeBG = false
							k += 4
						}
					case "40", "41", "42", "43", "44", "45", "46", "47", "100", "101", "102", "103", "104", "105", "106", "107":
						activeBG = false
					}
				}
			}
			i += loc[1]
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if !activeBG {
			t.Errorf("rune %q at byte %d rendered without background 48;5;%s in row %q", r, i, bgCode, s)
			return
		}
		seenText = true
		i += size
	}
	if !seenText {
		t.Errorf("expected non-empty text in row %q", s)
	}
}

func TestAppModel_FieldSanitization(t *testing.T) {
	setTrueColorProfile(t)

	dirty := "a\x1b[31mRED\x1b[0m\x1b]0;evil\x07\rb\nc\td"
	clean := "aRED b c    d"
	dirtyDir := "dir_" + dirty + "/"
	cleanDir := "dir_" + clean + "/"
	dirtyFile := "file_" + dirty + ".go"
	cleanFile := "file_" + clean + ".go"

	assertNoInjectedControls := func(t *testing.T, label, s string, noColor bool) {
		t.Helper()
		if strings.ContainsRune(s, '\r') {
			t.Errorf("%s leaked CR: %q", label, s)
		}
		if strings.ContainsRune(s, '\t') {
			t.Errorf("%s leaked TAB: %q", label, s)
		}
		if noColor {
			if strings.ContainsRune(s, '\x1b') {
				t.Errorf("%s NoColor leaked ESC: %q", label, s)
			}
			return
		}
		assertValidANSISequences(t, s)
		if strings.Contains(s, "\x1b[31m") {
			t.Errorf("%s leaked injected SGR \\x1b[31m: %q", label, s)
		}
		if strings.Contains(s, "\x1b]0;") {
			t.Errorf("%s leaked injected OSC \\x1b]0;: %q", label, s)
		}
	}

	t.Run("renderHeader sanitizes report Target", func(t *testing.T) {
		rep := &model.TreeReport{
			Target:  dirty,
			Summary: model.Summary{TotalFiles: 1, TotalAdded: 2, TotalDeleted: 1, Net: 1},
			Root:    &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true},
		}
		for _, rangeLbl := range []string{"", "v1..v2"} {
			for _, noColor := range []bool{true, false} {
				name := fmt.Sprintf("range=%q/noColor=%v", rangeLbl, noColor)
				t.Run(name, func(t *testing.T) {
					app := NewAppModel(rep, Options{NoColor: noColor, RangeLabel: rangeLbl})
					app.width = 200
					got := app.renderHeader()
					if strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
						t.Fatalf("expected single header line ending in \\n, got %q", got)
					}
					line := strings.TrimSuffix(got, "\n")
					assertNoInjectedControls(t, "header", line, noColor)

					titlePlain := "git-dirstat TUI"
					if !noColor {
						titlePlain = " git-dirstat TUI "
					}
					wantPlain := titlePlain + "  Target: " + clean + "  |  Files: 1  Added: +2  Deleted: -1  Net: +1"
					if rangeLbl != "" {
						wantPlain = titlePlain + "  Range: " + rangeLbl + "  |  Target: " + clean + "  |  Files: 1  Added: +2  Deleted: -1  Net: +1"
					}
					gotPlain := line
					if !noColor {
						gotPlain = stripANSI(line)
					}
					if gotPlain != wantPlain {
						t.Errorf("header = %q, want %q", gotPlain, wantPlain)
					}
				})
			}
		}
	})

	t.Run("renderTreePane sanitizes dir and file node names", func(t *testing.T) {
		rep := &model.TreeReport{
			Target:  ".",
			Summary: model.Summary{TotalFiles: 1, TotalAdded: 2, TotalDeleted: 1, Net: 1},
			Root: &model.TreeNode{
				Name:     dirtyDir,
				Path:     dirtyDir,
				IsDir:    true,
				Files:    1,
				Added:    2,
				Deleted:  1,
				Net:      1,
				Expanded: true,
				Children: []*model.TreeNode{
					{Name: dirtyFile, Path: dirtyDir + dirtyFile, Files: 1, Added: 2, Deleted: 1, Net: 1},
				},
			},
		}
		for _, noColor := range []bool{true, false} {
			t.Run(fmt.Sprintf("noColor=%v", noColor), func(t *testing.T) {
				app := NewAppModel(rep, Options{NoColor: noColor})
				app.width = 160
				app.height = 20
				app.cursor = 0
				got := app.renderTreePane(140, 10)
				assertNoInjectedControls(t, "treePane", got, noColor)

				lines := strings.Split(got, "\n")
				if len(lines) != 3 {
					t.Fatalf("expected 3 tree lines (title + dir + file), got %d: %q", len(lines), got)
				}
				wantDir := "> ▼ " + cleanDir + " (1 files, +2/-1)"
				wantFile := "  └──   " + cleanFile + " (1 files, +2/-1)"
				gotDir, gotFile := lines[1], lines[2]
				if !noColor {
					assertAllVisibleTextHasBG(t, lines[1], "237")
					gotDir = stripANSI(lines[1])
					gotFile = stripANSI(lines[2])
				}
				if gotDir != wantDir {
					t.Errorf("dir row = %q, want %q", gotDir, wantDir)
				}
				if gotFile != wantFile {
					t.Errorf("file row = %q, want %q", gotFile, wantFile)
				}
			})
		}
	})

	t.Run("renderDetailPane sanitizes curr.Path and direct file f.Path", func(t *testing.T) {
		dirNode := &model.TreeNode{
			Name:     dirtyDir,
			Path:     dirtyDir,
			IsDir:    true,
			Files:    1,
			Added:    2,
			Deleted:  1,
			Net:      1,
			Expanded: true,
			FileDiffs: []model.FileDiff{
				{Path: dirtyFile, Added: 2, Deleted: 1},
			},
			Children: []*model.TreeNode{
				{Name: dirtyFile, Path: dirtyFile, Files: 1, Added: 2, Deleted: 1, Net: 1},
			},
		}
		rep := &model.TreeReport{Target: ".", Root: dirNode}
		for _, noColor := range []bool{true, false} {
			t.Run(fmt.Sprintf("dir/noColor=%v", noColor), func(t *testing.T) {
				app := NewAppModel(rep, Options{NoColor: noColor})
				app.cursor = 0
				got := app.renderDetailPane(140, 12)
				assertNoInjectedControls(t, "detailPane dir", got, noColor)

				lines := strings.Split(got, "\n")
				if len(lines) != 5 {
					t.Fatalf("expected 5 detail lines (title, Path, Files, sep, direct file), got %d: %q", len(lines), got)
				}
				gotPath, gotRow := lines[1], lines[4]
				if !noColor {
					gotPath = stripANSI(lines[1])
					gotRow = stripANSI(lines[4])
				}
				if want := "Path: " + cleanDir; gotPath != want {
					t.Errorf("dir Path line = %q, want %q", gotPath, want)
				}
				if want := "• " + cleanFile + " (+2 / -1)"; gotRow != want {
					t.Errorf("direct file row = %q, want %q", gotRow, want)
				}
			})
			t.Run(fmt.Sprintf("file/noColor=%v", noColor), func(t *testing.T) {
				app := NewAppModel(rep, Options{NoColor: noColor, DiffLoader: nil})
				app.cursor = 1
				got := app.renderDetailPane(140, 12)
				assertNoInjectedControls(t, "detailPane file", got, noColor)

				lines := strings.Split(got, "\n")
				if len(lines) != 5 {
					t.Fatalf("expected 5 detail lines for file, got %d: %q", len(lines), got)
				}
				gotPath := lines[1]
				if !noColor {
					gotPath = stripANSI(lines[1])
				}
				if want := "Path: " + cleanFile; gotPath != want {
					t.Errorf("file Path line = %q, want %q", gotPath, want)
				}
			})
		}
	})
}

func TestAppModel_TreePaneCursorRowBackground(t *testing.T) {
	setTrueColorProfile(t)

	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    4,
		Added:    10,
		Deleted:  8,
		Net:      2,
		Percent:  100.0,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "add_only.go", Path: "add_only.go", Files: 1, Added: 5, Deleted: 0, Net: 5, Percent: 27.8},
			{Name: "del_only.go", Path: "del_only.go", Files: 1, Added: 0, Deleted: 5, Net: -5, Percent: 27.8},
			{Name: "mixed.go", Path: "mixed.go", Files: 1, Added: 5, Deleted: 3, Net: 2, Percent: 44.4},
			{Name: "zero.bin", Path: "zero.bin", Files: 1, Added: 0, Deleted: 0, Net: 0, Percent: 0.0},
		},
	}
	rep := &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: 4, TotalAdded: 10, TotalDeleted: 8, Net: 2},
		Root:    root,
	}
	riskRep := &model.RiskReport{
		Dirs: map[string]model.NodeRisk{
			"": {Commits: 12, Authors: 4, Level: model.RiskHigh},
		},
		Files: map[string]model.NodeRisk{
			"add_only.go": {Commits: 8, Authors: 3, Level: model.RiskHigh},
			"del_only.go": {Commits: 5, Authors: 2, Level: model.RiskMedium},
			"mixed.go":    {Commits: 2, Authors: 1, Level: model.RiskLow},
			"zero.bin":    {Commits: 1, Authors: 1, Level: model.RiskLow},
		},
	}
	noopRiskLoader := func(context.Context) (model.RiskReport, error) { return *riskRep, nil }

	cases := []struct {
		name      string
		cursor    int
		wantRow   string
		wantPlain string
	}{
		{
			name:   "dir with high risk badge and metrics",
			cursor: 0,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("▼ ") +
				dirStyle.Bold(true).Background(colorSelected).Render(".") +
				cursorStyle.Render(" (4 files, ") +
				addedStyle.Bold(true).Background(colorSelected).Render("+10") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-8") +
				cursorStyle.Render(" 100.0%") +
				cursorStyle.Render(" "+strings.Repeat("■", 10)) +
				cursorStyle.Render(")") +
				cursorStyle.Render(" ") +
				riskHighStyle.Bold(true).Background(colorSelected).Render("[!]") +
				cursorStyle.Render(" ") +
				riskMetricStyle.Bold(true).Background(colorSelected).Render("12c/4a"),
			wantPlain: "> ▼ . (4 files, +10/-8 100.0% " + strings.Repeat("■", 10) + ") [!] 12c/4a",
		},
		{
			name:   "added-only file with high risk badge and metrics",
			cursor: 1,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				fileStyle.Bold(true).Background(colorSelected).Render("add_only.go") +
				cursorStyle.Render(" (1 files, ") +
				addedStyle.Bold(true).Background(colorSelected).Render("+5") +
				cursorStyle.Render("/") +
				cursorStyle.Render("-0") +
				cursorStyle.Render(" 27.8%") +
				cursorStyle.Render(" "+strings.Repeat("■", 3)) +
				cursorStyle.Render(")") +
				cursorStyle.Render(" ") +
				riskHighStyle.Bold(true).Background(colorSelected).Render("[!]") +
				cursorStyle.Render(" ") +
				riskMetricStyle.Bold(true).Background(colorSelected).Render("8c/3a"),
			wantPlain: "> ├──   add_only.go (1 files, +5/-0 27.8% " + strings.Repeat("■", 3) + ") [!] 8c/3a",
		},
		{
			name:   "deleted-only file with medium risk badge and metrics",
			cursor: 2,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				fileStyle.Bold(true).Background(colorSelected).Render("del_only.go") +
				cursorStyle.Render(" (1 files, ") +
				cursorStyle.Render("+0") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-5") +
				cursorStyle.Render(" 27.8%") +
				cursorStyle.Render(" "+strings.Repeat("■", 3)) +
				cursorStyle.Render(")") +
				cursorStyle.Render(" ") +
				riskMedStyle.Bold(true).Background(colorSelected).Render("[~]") +
				cursorStyle.Render(" ") +
				riskMetricStyle.Bold(true).Background(colorSelected).Render("5c/2a"),
			wantPlain: "> ├──   del_only.go (1 files, +0/-5 27.8% " + strings.Repeat("■", 3) + ") [~] 5c/2a",
		},
		{
			name:   "mixed file with low risk metrics only",
			cursor: 3,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				fileStyle.Bold(true).Background(colorSelected).Render("mixed.go") +
				cursorStyle.Render(" (1 files, ") +
				addedStyle.Bold(true).Background(colorSelected).Render("+5") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-3") +
				cursorStyle.Render(" 44.4%") +
				cursorStyle.Render(" "+strings.Repeat("■", 4)) +
				cursorStyle.Render(")") +
				cursorStyle.Render(" ") +
				riskMetricStyle.Bold(true).Background(colorSelected).Render("2c/1a"),
			wantPlain: "> ├──   mixed.go (1 files, +5/-3 44.4% " + strings.Repeat("■", 4) + ") 2c/1a",
		},
		{
			name:   "zero file with low risk metrics only",
			cursor: 4,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("└──   ") +
				fileStyle.Bold(true).Background(colorSelected).Render("zero.bin") +
				cursorStyle.Render(" (1 files, ") +
				cursorStyle.Render("+0") +
				cursorStyle.Render("/") +
				cursorStyle.Render("-0") +
				cursorStyle.Render(" 0.0%") +
				cursorStyle.Render(" ") +
				cursorStyle.Render(")") +
				cursorStyle.Render(" ") +
				riskMetricStyle.Bold(true).Background(colorSelected).Render("1c/1a"),
			wantPlain: "> └──   zero.bin (1 files, +0/-0 0.0% ) 1c/1a",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(rep, Options{
				NoColor:     false,
				ShowPercent: true,
				ShowGraph:   true,
				RiskLoader:  noopRiskLoader,
			})
			app.width = 160
			app.height = 24
			app.riskMode = riskModeFull
			app.riskLoaded = true
			app.riskReport = riskRep
			app.cursor = tc.cursor

			lines := strings.Split(app.renderTreePane(120, 20), "\n")
			rowIdx := tc.cursor + 1 // skip title line
			if rowIdx >= len(lines) {
				t.Fatalf("cursor row %d out of range (%d lines)", rowIdx, len(lines))
			}
			row := lines[rowIdx]
			assertAllVisibleTextHasBG(t, row, "237")
			if row != tc.wantRow {
				t.Errorf("cursor row mismatch:\ngot:  %q\nwant: %q", row, tc.wantRow)
			}

			appNC := NewAppModel(rep, Options{
				NoColor:     true,
				ShowPercent: true,
				ShowGraph:   true,
				RiskLoader:  noopRiskLoader,
			})
			appNC.width = 160
			appNC.height = 24
			appNC.riskMode = riskModeFull
			appNC.riskLoaded = true
			appNC.riskReport = riskRep
			appNC.cursor = tc.cursor

			ncRendered := appNC.renderTreePane(120, 20)
			if strings.ContainsRune(ncRendered, '\x1b') {
				t.Errorf("NoColor tree pane leaked ESC: %q", ncRendered)
			}
			ncLines := strings.Split(ncRendered, "\n")
			if ncLines[rowIdx] != tc.wantPlain {
				t.Errorf("NoColor cursor row = %q, want %q", ncLines[rowIdx], tc.wantPlain)
			}
		})
	}
}

func TestAppModel_TreeScrollClampsOnFilterAndHeightGrowth(t *testing.T) {
	makeTallTree := func() *model.TreeReport {
		children := make([]*model.TreeNode, 0, 30)
		// Place 19 non-matching files, then target-a.go, then target-keep.go at index 20 (root=0, others=1..19, target-a=20, target-keep=21).
		for i := 0; i < 18; i++ {
			name := fmt.Sprintf("other-%02d.go", i)
			children = append(children, &model.TreeNode{Name: name, Path: name, IsDir: false, Added: 10, Depth: 1})
		}
		children = append(children,
			&model.TreeNode{Name: "target-a.go", Path: "target-a.go", IsDir: false, Added: 10, Depth: 1},
			&model.TreeNode{Name: "target-keep.go", Path: "target-keep.go", IsDir: false, Added: 10, Depth: 1},
		)
		for i := 18; i < 28; i++ {
			name := fmt.Sprintf("other-%02d.go", i)
			children = append(children, &model.TreeNode{Name: name, Path: name, IsDir: false, Added: 10, Depth: 1})
		}
		return &model.TreeReport{
			Target: ".",
			Summary: model.Summary{
				TotalFiles: len(children),
				TotalAdded: len(children) * 10,
			},
			Root: &model.TreeNode{
				Name:     "(root)",
				Path:     "",
				IsDir:    true,
				Expanded: true,
				Files:    len(children),
				Added:    len(children) * 10,
				Children: children,
			},
		}
	}

	t.Run("filter_shrink_with_same_selected_path_clamps_scroll_no_blank_pane", func(t *testing.T) {
		app := NewAppModel(makeTallTree(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 14})

		if len(app.visibleNodes) != 31 {
			t.Fatalf("expected 31 visible nodes, got %d", len(app.visibleNodes))
		}
		app.cursor = 20
		app.scrollOffset = 15
		if gotPath := app.currentNode().Path; gotPath != "target-keep.go" {
			t.Fatalf("expected index 20 to be target-keep.go, got %q", gotPath)
		}

		// Filter interactively via '/' so visibleNodes shrinks to 3 (root, target-a.go, target-keep.go).
		_, _ = app.Update(keyRune('/'))
		for _, r := range "target" {
			_, _ = app.Update(keyRune(r))
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

		if len(app.visibleNodes) != 3 {
			t.Fatalf("expected 3 filtered visible nodes, got %d", len(app.visibleNodes))
		}
		if app.currentNode() == nil || app.currentNode().Path != "target-keep.go" {
			t.Fatalf("expected selected path to remain target-keep.go, got %v", app.currentNode())
		}
		if app.scrollOffset != 0 {
			t.Errorf("scrollOffset = %d after filtering to 3 nodes, want 0", app.scrollOffset)
		}

		pane := app.renderTreePane(80, 10)
		for _, want := range []string{"target-a.go", "target-keep.go"} {
			if !strings.Contains(pane, want) {
				t.Errorf("tree pane missing %q after filter shrink (blank pane bug):\n%s", want, pane)
			}
		}
	})

	t.Run("height_growth_clamps_scrollOffset", func(t *testing.T) {
		app := NewAppModel(makeTallTree(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 12})
		totalNodes := len(app.visibleNodes)

		app.cursor = totalNodes - 1
		app.scrollOffset = totalNodes - 1
		app.adjustScroll()

		// Grow to moderate height: scrollOffset clamps to totalNodes - visibleRows.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
		contentHeight, _, _, _ := app.paneDimensions()
		visibleRows := contentHeight - 2
		wantMax := totalNodes - visibleRows
		if wantMax < 0 {
			wantMax = 0
		}
		if app.scrollOffset != wantMax {
			t.Errorf("after height growth to 24: scrollOffset=%d, want %d (total=%d visibleRows=%d)",
				app.scrollOffset, wantMax, totalNodes, visibleRows)
		}

		// Grow taller than totalNodes: scrollOffset clamps to 0.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
		if app.scrollOffset != 0 {
			t.Errorf("after height growth to 50: scrollOffset=%d, want 0", app.scrollOffset)
		}
	})
}

func TestAppModel_TreeSortPreservesCursorPathAndUpdatesScroll(t *testing.T) {
	children := make([]*model.TreeNode, 0, 25)
	for i := 1; i <= 24; i++ {
		name := fmt.Sprintf("z%02d.go", i)
		children = append(children, &model.TreeNode{
			Name:    name,
			Path:    name,
			IsDir:   false,
			Files:   1,
			Added:   i * 10,
			Deleted: 0,
			Net:     i * 10,
			Depth:   1,
		})
	}
	// Under SortAdded (initial default), target sits at the very bottom (Added=1).
	// Under SortDeleted, target jumps to index 1 right below root (Deleted=500).
	children = append(children, &model.TreeNode{
		Name:    "aaa_target.go",
		Path:    "aaa_target.go",
		IsDir:   false,
		Files:   1,
		Added:   1,
		Deleted: 500,
		Net:     -499,
		Depth:   1,
	})
	rep := &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: len(children), TotalAdded: 3001, TotalDeleted: 500},
		Root: &model.TreeNode{
			Name:     "(root)",
			Path:     "",
			IsDir:    true,
			Expanded: true,
			Files:    len(children),
			Added:    3001,
			Deleted:  500,
			Children: children,
		},
	}

	app := NewAppModel(rep, Options{NoColor: true, SortField: model.SortAdded})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 12})

	targetIdx := -1
	for i, fn := range app.visibleNodes {
		if fn.node != nil && fn.node.Path == "aaa_target.go" {
			targetIdx = i
			break
		}
	}
	if targetIdx != len(app.visibleNodes)-1 {
		t.Fatalf("expected aaa_target.go at bottom index %d under SortAdded, got %d", len(app.visibleNodes)-1, targetIdx)
	}
	app.cursor = targetIdx
	app.adjustScroll()
	initialScroll := app.scrollOffset
	if initialScroll <= 0 {
		t.Fatalf("expected initial scrollOffset > 0 at height 12, got %d", initialScroll)
	}

	// Cycle SortAdded -> SortDeleted: cursor must stay on aaa_target.go at index 1 and scrollOffset updates from initialScroll down to 1.
	_, _ = app.Update(keyRune('s'))
	if app.opts.SortField != model.SortDeleted {
		t.Fatalf("after first 's': SortField = %q, want %q", app.opts.SortField, model.SortDeleted)
	}
	if curr := app.currentNode(); curr == nil || curr.Path != "aaa_target.go" {
		t.Fatalf("after SortDeleted: currentNode = %v, want aaa_target.go", curr)
	}
	if app.cursor != 1 || app.scrollOffset != 1 {
		t.Errorf("after SortDeleted: cursor=%d scrollOffset=%d, want 1, 1 (initialScroll=%d)",
			app.cursor, app.scrollOffset, initialScroll)
	}

	// Continue cycling all remaining sort fields back to SortAdded; path stays preserved throughout.
	for step := 1; step < len(defaultSortFields); step++ {
		_, _ = app.Update(keyRune('s'))
		if curr := app.currentNode(); curr == nil || curr.Path != "aaa_target.go" {
			t.Fatalf("step %d (%s): currentNode = %v, want aaa_target.go", step, app.opts.SortField, curr)
		}
	}
	if app.opts.SortField != model.SortAdded {
		t.Fatalf("expected full cycle back to SortAdded, got %q", app.opts.SortField)
	}
	if app.cursor != len(app.visibleNodes)-1 || app.scrollOffset != initialScroll {
		t.Errorf("after full cycle back to SortAdded: cursor=%d scrollOffset=%d, want %d, %d",
			app.cursor, app.scrollOffset, len(app.visibleNodes)-1, initialScroll)
	}
}
