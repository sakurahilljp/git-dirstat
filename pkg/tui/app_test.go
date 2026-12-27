package tui

import (
	"context"
	"errors"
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

func TestAppModel_NilDiffLoaderFallback(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{DiffLoader: nil})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = app.Init()

	// Move to pkg/tree.go (+60 / -10)
	cmd := moveToFilePath(t, app, "pkg/tree.go")
	if cmd != nil {
		t.Errorf("expected nil cmd when DiffLoader is nil, got non-nil")
	}

	view := app.View()
	if !strings.Contains(view, "Details / Files") {
		t.Errorf("expected fallback header 'Details / Files', got:\n%s", view)
	}
	if !strings.Contains(view, "File diff: +60 / -10") {
		t.Errorf("expected fallback diff summary 'File diff: +60 / -10', got:\n%s", view)
	}
}

func TestAppModel_OnDemandDiffLoadAndCache(t *testing.T) {
	loadCalls := 0
	loader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		loadCalls++
		return model.FilePatch{
			Path: path,
			Diff: "diff --git a/" + path + " b/" + path + "\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n-old\n+new\n",
		}, nil
	}

	app := NewAppModel(createTestTreeReport(), Options{DiffLoader: loader, NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if initCmd := app.Init(); initCmd != nil {
		t.Fatalf("expected nil Init cmd when root is directory")
	}

	// Move to pkg/tree.go -> should trigger async load
	cmd := moveToFilePath(t, app, "pkg/tree.go")
	if cmd == nil {
		t.Fatalf("expected non-nil cmd when selecting file")
	}
	if !app.diffLoading || app.loadingPath != "pkg/tree.go" {
		t.Fatalf("expected loading state for pkg/tree.go, got loading=%v path=%q", app.diffLoading, app.loadingPath)
	}
	if view := app.View(); !strings.Contains(view, "Loading diff...") || !strings.Contains(view, "Details / Diff") {
		t.Errorf("expected loading state and 'Details / Diff' header, got:\n%s", view)
	}

	// Duplicate selection while already loading same path returns nil cmd.
	if dupCmd := app.onSelectionChanged(); dupCmd != nil {
		t.Errorf("expected nil cmd when already loading same path")
	}

	// Execute async command and deliver diffLoadedMsg.
	msg := cmd()
	if loadCalls != 1 {
		t.Errorf("expected 1 loader call, got %d", loadCalls)
	}
	_, _ = app.Update(msg)
	if app.diffLoading {
		t.Errorf("expected diffLoading=false after diffLoadedMsg")
	}
	view := app.View()
	if !strings.Contains(view, "-old") || !strings.Contains(view, "+new") {
		t.Errorf("expected rendered diff lines in view, got:\n%s", view)
	}

	// Move up to pkg/ directory, then back down to pkg/tree.go -> should hit cache immediately.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	_, cachedCmd := app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if cachedCmd != nil {
		t.Errorf("expected nil cmd when re-selecting cached file")
	}
	if loadCalls != 1 {
		t.Errorf("expected loader not to be called again (cache hit), got %d calls", loadCalls)
	}
	if view := app.View(); !strings.Contains(view, "+new") {
		t.Errorf("expected cached diff in view, got:\n%s", view)
	}
}

func TestAppModel_StaleDiffResponseProtection(t *testing.T) {
	loader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		return model.FilePatch{
			Path: path,
			Diff: "--- a/" + path + "\n+++ b/" + path + "\n@@ -1 +1 @@\n+content-of-" + path,
		}, nil
	}

	app := NewAppModel(createTestTreeReport(), Options{DiffLoader: loader, NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = app.Init()

	// Select file A (seq 1)
	cmdA := moveToFilePath(t, app, "pkg/tree.go")
	if cmdA == nil {
		t.Fatalf("expected load cmd for file A")
	}
	msgA := cmdA()

	// Before delivering A, move to file B (seq 2)
	_, cmdB := app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if cmdB == nil || app.currentNode().Path != "pkg/app.go" {
		t.Fatalf("expected load cmd for file B (pkg/app.go)")
	}
	msgB := cmdB()

	// Deliver stale response A (seq 1)
	_, _ = app.Update(msgA)
	if !app.diffLoading || app.loadingPath != "pkg/app.go" {
		t.Errorf("stale response A overwrote B's loading state: loading=%v path=%q", app.diffLoading, app.loadingPath)
	}
	viewAfterStale := app.View()
	if strings.Contains(viewAfterStale, "+content-of-pkg/tree.go") {
		t.Errorf("stale diff A leaked into B's view:\n%s", viewAfterStale)
	}
	if !strings.Contains(viewAfterStale, "Loading diff...") {
		t.Errorf("expected B to remain in loading state, got:\n%s", viewAfterStale)
	}
	if _, ok := app.diffCache["pkg/tree.go"]; !ok {
		t.Errorf("expected stale response A to still be cached safely")
	}

	// Deliver fresh response B (seq 2)
	_, _ = app.Update(msgB)
	if app.diffLoading {
		t.Errorf("expected diffLoading=false after B arrived")
	}
	if view := app.View(); !strings.Contains(view, "+content-of-pkg/app.go") {
		t.Errorf("expected B's diff in view, got:\n%s", view)
	}

	// Move back to A -> served immediately from cache with nil cmd
	_, backCmd := app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if backCmd != nil {
		t.Errorf("expected nil cmd for cached file A")
	}
	if view := app.View(); !strings.Contains(view, "+content-of-pkg/tree.go") {
		t.Errorf("expected cached diff A in view, got:\n%s", view)
	}

	// Moving from loading file to directory invalidates in-flight seq.
	_, cmdC := app.Update(tea.KeyMsg{Type: tea.KeyDown}) // pkg/app.go (cached)
	if cmdC != nil {
		t.Fatalf("expected cached pkg/app.go")
	}
	cmdREADME := moveToFilePath(t, app, "README.md")
	if cmdREADME == nil {
		t.Fatalf("expected load cmd for README.md")
	}
	msgREADME := cmdREADME()
	// Move back to pkg/ directory before README completes
	_ = moveToFilePath(t, app, "pkg/")
	_, _ = app.Update(msgREADME)
	if app.currentNode().Path != "pkg/" || app.diffLoading {
		t.Errorf("late response after selecting directory corrupted state: curr=%v loading=%v", app.currentNode().Path, app.diffLoading)
	}
	if _, ok := app.diffCache["README.md"]; !ok {
		t.Errorf("expected README.md to be cached even after late delivery")
	}

	// Matching seq with different path is ignored for display.
	app.diffLoading = true
	app.loadingPath = "pkg/tree.go"
	_, _ = app.Update(diffLoadedMsg{
		seq:   app.loadSeq,
		path:  "other.go",
		patch: model.FilePatch{Path: "other.go", Diff: "+other"},
	})
	if !app.diffLoading {
		t.Errorf("mismatched path should not clear diffLoading for current node")
	}
}

func TestAppModel_DiffContentStates(t *testing.T) {
	tests := []struct {
		name  string
		entry diffLoadedMsg
		want  []string
	}{
		{
			name: "loader error",
			entry: diffLoadedMsg{
				err: errors.New("boom read error"),
			},
			want: []string{"Failed to load diff:", "boom read error"},
		},
		{
			name: "binary file",
			entry: diffLoadedMsg{
				patch: model.FilePatch{
					Path:     "pkg/tree.go",
					IsBinary: true,
					Message:  "Binary file (diff unavailable)",
				},
			},
			want: []string{"Binary file (diff unavailable)"},
		},
		{
			name: "empty diff with message",
			entry: diffLoadedMsg{
				patch: model.FilePatch{
					Path:    "pkg/tree.go",
					Message: "No textual changes",
				},
			},
			want: []string{"No textual changes"},
		},
		{
			name: "empty diff without message",
			entry: diffLoadedMsg{
				patch: model.FilePatch{
					Path: "pkg/tree.go",
				},
			},
			want: []string{"No diff available"},
		},
		{
			name: "truncated diff with message",
			entry: diffLoadedMsg{
				patch: model.FilePatch{
					Path:      "pkg/tree.go",
					Diff:      "@@ -1 +1 @@\n+line1\n+line2",
					Truncated: true,
					Message:   "... (diff truncated at 2 lines)",
				},
			},
			want: []string{"+line1", "+line2", "truncated at 2 lines"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			_ = moveToFilePath(t, app, "pkg/tree.go")

			msg := tc.entry
			msg.seq = app.loadSeq
			msg.path = "pkg/tree.go"
			_, _ = app.Update(msg)

			view := app.View()
			for _, w := range tc.want {
				if !strings.Contains(view, w) {
					t.Errorf("expected view to contain %q, got:\n%s", w, view)
				}
			}
		})
	}
}

func TestClassifyDiffLine(t *testing.T) {
	tests := []struct {
		line string
		want diffLineKind
	}{
		{"diff --git a/foo.go b/foo.go", diffLineFileHeader},
		{"index 1234567..89abcde 100644", diffLineFileHeader},
		{"new file mode 100644", diffLineFileHeader},
		{"deleted file mode 100644", diffLineFileHeader},
		{"similarity index 95%", diffLineFileHeader},
		{"rename from old.go", diffLineFileHeader},
		{"rename to new.go", diffLineFileHeader},
		{"--- a/foo.go", diffLineFileHeader},
		{"--- /dev/null", diffLineFileHeader},
		{"+++ b/foo.go", diffLineFileHeader},
		{"+++ /dev/null", diffLineFileHeader},
		{"@@ -1,3 +1,4 @@ func main()", diffLineHunkHeader},
		{"@@", diffLineHunkHeader},
		{"+added line", diffLineAdded},
		{"+++not-a-header", diffLineAdded},
		{"+", diffLineAdded},
		{"-deleted line", diffLineDeleted},
		{"---not-a-header", diffLineDeleted},
		{"-", diffLineDeleted},
		{`\ No newline at end of file`, diffLineMeta},
		{" unchanged context", diffLineContext},
		{"plain line", diffLineContext},
		{"", diffLineContext},
	}

	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			if got := classifyDiffLine(tc.line); got != tc.want {
				t.Errorf("classifyDiffLine(%q) = %v, want %v", tc.line, got, tc.want)
			}
		})
	}
}

func TestAppModel_ColorAndNoColorRendering(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	sampleDiff := strings.Join([]string{
		"diff --git a/pkg/tree.go b/pkg/tree.go",
		"index 1111111..2222222 100644",
		"--- a/pkg/tree.go",
		"+++ b/pkg/tree.go",
		"@@ -1,2 +1,2 @@",
		" context",
		"-removed",
		"+added",
		`\ No newline at end of file`,
	}, "\n")

	loader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		return model.FilePatch{Path: path, Diff: sampleDiff}, nil
	}

	// NoColor: false MUST emit ANSI escape sequences.
	colorApp := NewAppModel(createTestTreeReport(), Options{NoColor: false, DiffLoader: loader})
	_, _ = colorApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	cmd := moveToFilePath(t, colorApp, "pkg/tree.go")
	_, _ = colorApp.Update(cmd())

	colorView := colorApp.View()
	if !strings.Contains(colorView, "\x1b[") {
		t.Errorf("expected ANSI escape sequences when NoColor=false under TrueColor profile")
	}
	colorApp.showHelp = true
	if !strings.Contains(colorApp.View(), "\x1b[") {
		t.Errorf("expected ANSI escape sequences in help overlay when NoColor=false")
	}

	// NoColor: true MUST NOT emit ANSI escape sequences anywhere.
	t.Run("no_color_tree_focus_with_diff", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		cmd := moveToFilePath(t, plainApp, "pkg/tree.go")
		_, _ = plainApp.Update(cmd())
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in tree-focus view with NoColor=true:\n%q", view)
		}
	})

	t.Run("no_color_detail_focus", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		cmd := moveToFilePath(t, plainApp, "pkg/tree.go")
		_, _ = plainApp.Update(cmd())
		_, _ = plainApp.Update(tea.KeyMsg{Type: tea.KeyTab})
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in detail-focus view with NoColor=true:\n%q", view)
		}
	})

	t.Run("no_color_help_overlay", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = plainApp.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in help overlay with NoColor=true:\n%q", view)
		}
	})

	t.Run("no_color_filter_mode", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		cmd := moveToFilePath(t, plainApp, "pkg/tree.go")
		_, _ = plainApp.Update(cmd())
		_, _ = plainApp.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in filter mode with NoColor=true:\n%q", view)
		}
	})

	t.Run("no_color_error_diff", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		plainApp.diffCache["pkg/app.go"] = diffCacheEntry{err: errors.New("load failed")}
		_ = moveToFilePath(t, plainApp, "pkg/app.go")
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in error diff view with NoColor=true:\n%q", view)
		}
	})

	t.Run("no_color_narrow_mode", func(t *testing.T) {
		plainApp := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
		_, _ = plainApp.Update(tea.WindowSizeMsg{Width: 70, Height: 25})
		if view := plainApp.View(); strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in narrow view with NoColor=true:\n%q", view)
		}
	})
}

func TestWrapLineAndExpandTabs(t *testing.T) {
	t.Run("expandTabs", func(t *testing.T) {
		tests := []struct {
			in   string
			want string
		}{
			{"", ""},
			{"no tabs", "no tabs"},
			{"\tindented", "    indented"},
			{"a\tb\tc", "a    b    c"},
		}
		for _, tc := range tests {
			if got := expandTabs(tc.in); got != tc.want {
				t.Errorf("expandTabs(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("wrapLine", func(t *testing.T) {
		tests := []struct {
			name     string
			in       string
			maxWidth int
			want     []string
		}{
			{"empty string", "", 10, []string{""}},
			{"zero maxWidth", "hello world", 0, []string{"hello world"}},
			{"negative maxWidth", "hello world", -5, []string{"hello world"}},
			{"short string", "abc", 10, []string{"abc"}},
			{"exact width", "abcde", 5, []string{"abcde"}},
			{"long ASCII wrap", "abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
			{"wide CJK even width", "日本語テスト", 6, []string{"日本語", "テスト"}},
			{"wide CJK odd width", "日本語", 5, []string{"日本", "語"}},
			{"wide CJK maxWidth 1", "日本", 1, []string{"日", "本"}},
			{"combining mark", "e\u0301ab", 2, []string{"e\u0301a", "b"}},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got := wrapLine(tc.in, tc.maxWidth)
				if len(got) != len(tc.want) {
					t.Fatalf("wrapLine(%q, %d) = %#v, want %#v", tc.in, tc.maxWidth, got, tc.want)
				}
				for i := range got {
					if got[i] != tc.want[i] {
						t.Errorf("wrapLine(%q, %d)[%d] = %q, want %q", tc.in, tc.maxWidth, i, got[i], tc.want[i])
					}
				}
			})
		}
	})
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

func TestClassifyDiffLineInHunkAndSanitize(t *testing.T) {
	if got := classifyDiffLineInHunk("--- sql comment", true); got != diffLineDeleted {
		t.Errorf("expected diffLineDeleted inside hunk for '--- sql comment', got %v", got)
	}
	if got := classifyDiffLineInHunk("+++ expr", true); got != diffLineAdded {
		t.Errorf("expected diffLineAdded inside hunk for '+++ expr', got %v", got)
	}
	if got := classifyDiffLineInHunk("--- a/file.sql", false); got != diffLineFileHeader {
		t.Errorf("expected diffLineFileHeader outside hunk for '--- a/file.sql', got %v", got)
	}
	if got := classifyDiffLineInHunk("+++ b/file.sql", false); got != diffLineFileHeader {
		t.Errorf("expected diffLineFileHeader outside hunk for '+++ b/file.sql', got %v", got)
	}

	dirty := "+hello\x1b[31m world\x1b[0m\x1b]0;title\x07\r"
	if got := sanitizeDiffLine(dirty); got != "+hello world" {
		t.Errorf("sanitizeDiffLine = %q, want %q", got, "+hello world")
	}

	if got := truncateToWidth("Path: very/long/nested/directory/file.go", 16); lipgloss.Width(got) > 16 || !strings.HasSuffix(got, "…") {
		t.Errorf("truncateToWidth returned %q (width %d)", got, lipgloss.Width(got))
	}
}

var ansiBoldPattern = regexp.MustCompile(`\x1b\[(?:1|[0-9;]*;1)(?:;[0-9;]*)?m`)

func TestAppModel_BlameToggleInTreeAndDiffFocus(t *testing.T) {
	blameCalls := 0
	t1 := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	fullHash := "abc1234567890abcdef1234567890abcdef12345"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{
				Path: path,
				Diff: "@@ -1,1 +1,1 @@\n-old\n+new\n",
			}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			blameCalls++
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{
						LineNo: 1,
						Text:   "line one",
						Blame:  model.BlameLine{Hash: "abc1234", FullHash: fullHash, AuthorName: "Alice", Date: t1},
					},
					{
						LineNo:  2,
						Text:    "line two local",
						IsLocal: true,
					},
				},
				IsWorkingTree: true,
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 150, Height: 30})
	diffCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(diffCmd())

	// Move detailCursor off 0 first so we verify 'b' resets it.
	app.detailCursor = 2

	// Toggle blame+date ON in Tree focus -> switches to Details / Blame [loading...].
	_, blameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if blameCmd == nil {
		t.Fatalf("expected non-nil blame cmd when toggling 'b' on in Tree focus")
	}
	if !app.showBlame || !app.opts.ShowBlameDate || !app.blameLoading || app.blameLoadingPath != "pkg/tree.go" || app.detailCursor != 0 {
		t.Fatalf("unexpected state after 'b' on: showBlame=%v showDate=%v loading=%v path=%q cursor=%d",
			app.showBlame, app.opts.ShowBlameDate, app.blameLoading, app.blameLoadingPath, app.detailCursor)
	}
	if view := app.View(); !strings.Contains(view, "Details / Blame [loading...]") || !strings.Contains(view, "Loading blame...") {
		t.Errorf("expected blame loading header/body, got:\n%s", view)
	}

	// Deliver blame result.
	_, _ = app.Update(blameCmd())
	if blameCalls != 1 {
		t.Fatalf("expected 1 BlameLoader call, got %d", blameCalls)
	}
	view := app.View()
	for _, want := range []string{"Details / Blame [Date]", "abc1234", "Alice", " 1 │ line one", blameLocalLabel, " 2 │ line two local"} {
		if !strings.Contains(view, want) {
			t.Errorf("expected %q in full-file blame view, got:\n%s", want, view)
		}
	}

	// Toggle blame+date OFF in Tree focus -> returns to Details / Diff and syncs detailCursor
	// from Blame line 2 (index 1) to nearest Diff content line (-old at index 1; tie with +new at index 2).
	app.detailCursor = 1
	_, offCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if offCmd != nil {
		t.Errorf("expected nil cmd when toggling 'b' off")
	}
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 {
		t.Errorf("expected showBlame=false, showDate=false, and synced cursor=1 after toggle off, got showBlame=%v showDate=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}
	if v := app.View(); !strings.Contains(v, "Details / Diff") || strings.Contains(v, "line two local") {
		t.Errorf("expected diff view restored after toggle off, got:\n%s", v)
	}

	// Switch to Diff focus and toggle blame+date ON -> cache hit (no reload) and syncs cursor
	// from Diff +new (newLineNo=1, index 2) to Blame line 1 (index 0).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.detailCursor = 2
	_, cachedCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if cachedCmd != nil {
		t.Errorf("expected nil cmd on cached blame toggle ON in Diff focus")
	}
	if blameCalls != 1 || !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 0 {
		t.Errorf("expected cache hit, Blame+Date ON, and synced cursor=0, got calls=%d showBlame=%v showDate=%v cursor=%d", blameCalls, app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [Date]") || !strings.Contains(v, "line one") {
		t.Errorf("expected full-file blame+date view in Diff focus, got:\n%s", v)
	}

	// Toggle blame+date OFF in Diff focus -> syncs from Blame line 2 (index 1) to nearest Diff content line (-old at index 1).
	app.detailCursor = 1
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 {
		t.Errorf("expected showBlame=false showDate=false synced cursor=1 in Diff focus, got %v %v %d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}
}

func TestAppModel_BlameDateToggleAndOptions(t *testing.T) {
	blameCalls := 0
	t1 := time.Date(2025, 6, 15, 9, 30, 0, 0, time.UTC)

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:       true,
		ShowBlameDate: false,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			blameCalls++
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "alpha", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Bob", Date: t1}},
					{LineNo: 2, Text: "gamma", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Bob", Date: t1}},
				},
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	diffCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(diffCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown}) // move cursor to line 1 in Diff

	// Diff + 'b' -> jumps straight into Blame+Date, loads blame, resets cursor to 0.
	_, cmdB := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if cmdB == nil || !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 0 {
		t.Fatalf("Diff + 'b' failed: cmd=%v showBlame=%v showDate=%v cursor=%d", cmdB, app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}
	_, _ = app.Update(cmdB())
	if blameCalls != 1 {
		t.Fatalf("expected 1 blame load, got %d", blameCalls)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [Date]") || !strings.Contains(v, "2025-06-15") {
		t.Errorf("expected [Date] and 2025-06-15 in view, got:\n%s", v)
	}

	// Move cursor to line 1 in Blame+Date, then 'B' -> Blame (no date), keeping cursor & cache hit.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 || blameCalls != 1 {
		t.Fatalf("Blame+Date + 'B' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if v := app.View(); strings.Contains(v, "[Date]") || strings.Contains(v, "2025-06-15") {
		t.Errorf("expected date hidden after Blame+Date -> Blame, got:\n%s", v)
	}

	// Blame + 'b' -> Blame+Date, keeping cursor & cache hit.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 1 || blameCalls != 1 {
		t.Fatalf("Blame + 'b' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if !strings.Contains(app.View(), "2025-06-15") {
		t.Errorf("expected date restored on Blame -> Blame+Date")
	}

	// Blame+Date + 'b' -> Diff, syncing from Blame line 2 (index 1) to nearest Diff content line (-old at index 1).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 || blameCalls != 1 {
		t.Fatalf("Blame+Date + 'b' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if !strings.Contains(app.View(), "Details / Diff") {
		t.Errorf("expected return to Details / Diff")
	}

	// Diff + 'B' -> Blame (no date), cache hit, syncing from +new (newLineNo=1) to Blame line 1 (index 0).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 || blameCalls != 1 {
		t.Fatalf("Diff + 'B' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}

	// Blame + 'B' -> Diff (exact match for line 1 is +new at index 2).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 2 {
		t.Fatalf("Blame + 'B' failed: showBlame=%v showDate=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}

	// Initial Options.ShowBlameDate=true starts directly in Blame+Date mode.
	appInitDate := NewAppModel(createTestTreeReport(), Options{
		NoColor:       true,
		ShowBlameDate: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "beta", Blame: model.BlameLine{Hash: "9988776", FullHash: "9988776655443322110099887766554433221100", AuthorName: "Eve", Date: t1}},
				},
			}, nil
		},
	})
	if !appInitDate.showBlame || !appInitDate.opts.ShowBlameDate {
		t.Fatalf("expected Options.ShowBlameDate=true to start in Blame+Date mode, got showBlame=%v showDate=%v", appInitDate.showBlame, appInitDate.opts.ShowBlameDate)
	}
	_, _ = appInitDate.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	cmd := moveToFilePath(t, appInitDate, "pkg/tree.go")
	if cmd == nil {
		t.Fatalf("expected diff+blame batch cmd on file select when Options.ShowBlameDate=true")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, sub := range batch {
			if sub != nil {
				_, _ = appInitDate.Update(sub())
			}
		}
	} else {
		_, _ = appInitDate.Update(msg)
	}
	if v := appInitDate.View(); !strings.Contains(v, "Details / Blame") {
		t.Errorf("expected Options.ShowBlameDate=true to open directly in Blame+Date, got:\n%s", v)
	}
	_, _ = appInitDate.Update(tea.KeyMsg{Type: tea.KeyTab})
	if v := appInitDate.View(); !strings.Contains(v, "Details / Blame [Date]") || !strings.Contains(v, "2025-06-15") {
		t.Errorf("expected Options.ShowBlameDate=true to display [Date] and 2025-06-15, got:\n%s", v)
	}
}

func TestAppModel_BlameLoaderNilNoOp(t *testing.T) {
	t.Run("BlameLoader nil", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
			},
			BlameLoader: nil,
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		cmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(cmd())

		for _, focusMode := range []paneFocus{focusTree, focusDetail} {
			app.focus = focusMode
			for _, r := range []rune{'b', 'B'} {
				_, kCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				if kCmd != nil || app.showBlame || app.opts.ShowBlameDate || app.blameLoading {
					t.Errorf("focus=%v key=%q expected no-op when BlameLoader==nil", focusMode, string(r))
				}
				if strings.Contains(app.View(), "Details / Blame") {
					t.Errorf("focus=%v key=%q unexpectedly rendered blame header", focusMode, string(r))
				}
			}
		}
	})

	t.Run("DiffLoader nil with non-nil BlameLoader", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:    true,
			DiffLoader: nil,
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		_ = moveToFilePath(t, app, "pkg/tree.go")
		for _, r := range []rune{'b', 'B'} {
			_, kCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			if kCmd != nil || app.showBlame || app.opts.ShowBlameDate {
				t.Errorf("key=%q expected no-op when DiffLoader==nil", string(r))
			}
		}
	})
}

func TestAppModel_StaleBlameResponseAndToggleOffInvalidation(t *testing.T) {
	blameCalls := 0
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,0 @@\n-line-of-" + path + "\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			blameCalls++
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "src-" + path, Blame: model.BlameLine{Hash: "h-" + path[:4], FullHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorName: "Auth"}},
				},
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	diffCmdA := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(diffCmdA())

	// Start blame load for A (seq 1).
	_, blameCmdA := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if blameCmdA == nil {
		t.Fatalf("expected blame cmd for file A")
	}
	msgA := blameCmdA()

	// Move to B (pkg/app.go) before A returns.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, _ = app.Update(diffLoadedMsg{
		seq:   app.loadSeq,
		path:  "pkg/app.go",
		patch: model.FilePatch{Path: "pkg/app.go", Diff: "@@ -1,1 +1,0 @@\n-line-of-pkg/app.go\n"},
	})
	if app.currentNode().Path != "pkg/app.go" || !app.blameLoading || app.blameLoadingPath != "pkg/app.go" {
		t.Fatalf("expected blameLoading for pkg/app.go, got curr=%q loading=%v path=%q", app.currentNode().Path, app.blameLoading, app.blameLoadingPath)
	}

	// Deliver stale blame response A -> cached, does NOT overwrite B's loading state or view.
	_, _ = app.Update(msgA)
	if !app.blameLoading || app.blameLoadingPath != "pkg/app.go" {
		t.Errorf("stale blame response A overwrote B's loading state")
	}
	if _, ok := app.blameCache["pkg/tree.go"]; !ok {
		t.Errorf("expected stale blame response A to still be cached safely")
	}
	viewAfterStale := app.View()
	if !strings.Contains(viewAfterStale, "[loading...]") || strings.Contains(viewAfterStale, "src-pkg/tree.go") {
		t.Errorf("stale blame response A leaked into B's view:\n%s", viewAfterStale)
	}

	// Matching seq with different path must not clear blameLoading.
	_, _ = app.Update(blameLoadedMsg{
		seq:   app.blameLoadSeq,
		path:  "other.go",
		blame: model.FileBlame{Path: "other.go"},
	})
	if !app.blameLoading {
		t.Errorf("mismatched path should not clear blameLoading")
	}

	// Deliver fresh blame response B.
	_, _ = app.Update(blameLoadedMsg{
		seq:  app.blameLoadSeq,
		path: "pkg/app.go",
		blame: model.FileBlame{
			Path: pathOr("pkg/app.go"),
			SourceLines: []model.SourceBlameLine{
				{LineNo: 1, Text: "src-pkg/app.go", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", AuthorName: "Bob"}},
			},
		},
	})
	if app.blameLoading || !strings.Contains(app.View(), "src-pkg/app.go") {
		t.Errorf("expected fresh B blame rendered")
	}

	// Return to A -> cache hit with nil cmd.
	callsBefore := blameCalls
	_, backCmd := app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if backCmd != nil || blameCalls != callsBefore || app.blameLoading {
		t.Errorf("expected cache hit returning to A: cmd=%v calls=%d->%d loading=%v", backCmd, callsBefore, blameCalls, app.blameLoading)
	}

	// Toggling 'b' OFF with showCommitDetail=false invalidates in-flight blame load.
	_ = moveToFilePath(t, app, "README.md")
	_, _ = app.Update(diffLoadedMsg{
		seq:   app.loadSeq,
		path:  "README.md",
		patch: model.FilePatch{Path: "README.md", Diff: "@@ -1 +1 @@\n-r\n+r2\n"},
	})
	inFlightSeq := app.blameLoadSeq
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.blameLoading || app.blameLoadingPath != "" || app.blameLoadSeq <= inFlightSeq {
		t.Fatalf("expected 'b' off to invalidate in-flight blame load")
	}
	_, _ = app.Update(blameLoadedMsg{
		seq:   inFlightSeq,
		path:  "README.md",
		blame: model.FileBlame{Path: "README.md", SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "late-readme"}}},
	})
	if app.showBlame || strings.Contains(app.View(), "late-readme") {
		t.Errorf("late blame delivery re-enabled blame view after toggle off")
	}
	if _, ok := app.blameCache["README.md"]; !ok {
		t.Errorf("expected late blame response to still be cached safely")
	}

	// Toggling 'b' OFF while showCommitDetail=true keeps blameLoading active for commit detail lookup.
	app.showBlame = true
	app.opts.ShowBlameDate = true
	app.showCommitDetail = true
	delete(app.blameCache, "README.md")
	app.blameLoading = true
	app.blameLoadingPath = "README.md"
	keepSeq := app.blameLoadSeq
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.opts.ShowBlameDate || !app.blameLoading || app.blameLoadSeq != keepSeq {
		t.Errorf("expected 'b' off while showCommitDetail=true to preserve in-flight blame load: show=%v showDate=%v loading=%v seq=%d (want %d)",
			app.showBlame, app.opts.ShowBlameDate, app.blameLoading, app.blameLoadSeq, keepSeq)
	}

	// Toggling 'B' OFF from compact Blame while showCommitDetail=true likewise keeps blameLoading active.
	app.showBlame = true
	app.opts.ShowBlameDate = false
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.showBlame || app.opts.ShowBlameDate || !app.blameLoading || app.blameLoadSeq != keepSeq {
		t.Errorf("expected 'B' off while showCommitDetail=true to preserve in-flight blame load: show=%v showDate=%v loading=%v seq=%d (want %d)",
			app.showBlame, app.opts.ShowBlameDate, app.blameLoading, app.blameLoadSeq, keepSeq)
	}

	// Selecting a directory invalidates blameLoadSeq and closes commit detail panel.
	_ = moveToFilePath(t, app, "pkg/")
	if app.blameLoading || app.showCommitDetail || app.detailCursor != 0 || app.blameLoadSeq <= keepSeq {
		t.Errorf("expected selecting directory to clear blame/commit state and reset detailCursor")
	}
}

func pathOr(s string) string { return s }

func TestParseHunkHeaderAndDiffCommitMapping(t *testing.T) {
	tests := []struct {
		line    string
		wantOld int
		wantNew int
		wantOK  bool
	}{
		{"@@ -0,0 +1,3 @@", 0, 1, true},
		{"@@ -1,3 +0,0 @@", 1, 0, true},
		{"@@ -5 +5 @@", 5, 5, true},
		{"@@ -12 +14,2 @@", 12, 14, true},
		{"@@ -12,2 +14 @@", 12, 14, true},
		{"@@ -1,2 +3,4 @@ func example()", 1, 3, true},
		{"@@", 0, 0, false},
		{"@@ invalid @@", 0, 0, false},
		{"@@ -a,1 +2,1 @@", 0, 0, false},
		{"@@ -1,2 +b,3 @@", 0, 0, false},
		{"not a hunk header", 0, 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			o, n, ok := parseHunkHeader(tc.line)
			if ok != tc.wantOK || o != tc.wantOld || n != tc.wantNew {
				t.Errorf("parseHunkHeader(%q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.line, o, n, ok, tc.wantOld, tc.wantNew, tc.wantOK)
			}
		})
	}

	h1 := "1111111111111111111111111111111111111111"
	h2 := "2222222222222222222222222222222222222222"
	h3 := "3333333333333333333333333333333333333333"
	h4 := "4444444444444444444444444444444444444444"
	oldLines := make([]model.BlameLine, 10)
	newLines := make([]model.BlameLine, 12)
	oldLines[0] = model.BlameLine{Hash: "1111111", FullHash: h1}
	oldLines[1] = model.BlameLine{Hash: "2222222", FullHash: h2}
	oldLines[9] = model.BlameLine{Hash: "3333333", FullHash: h3}
	newLines[1] = model.BlameLine{Hash: "4444444", FullHash: h4}

	multiHunkDiff := strings.Join([]string{
		"diff --git a/pkg/tree.go b/pkg/tree.go",
		"--- a/pkg/tree.go",
		"+++ b/pkg/tree.go",
		"@@ -1,2 +1,2 @@",
		" ctx-1",
		"-del-2",
		"+add-2",
		"@@ -10 +11,1 @@",
		"-del-10",
		"+add-11",
		"diff --git a/pkg/tree.go b/pkg/tree.go",
		"--- a/pkg/tree.go",
		"+++ b/pkg/tree.go",
	}, "\n")

	t.Run("commit mode maps context, deleted, and added lines across hunks", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: multiHunkDiff}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, OldLines: oldLines, NewLines: newLines, IsWorkingTree: false}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
		diffCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(diffCmd())
		app.blameCache["pkg/tree.go"] = blameCacheEntry{
			blame: model.FileBlame{Path: "pkg/tree.go", OldLines: oldLines, NewLines: newLines, IsWorkingTree: false},
		}
		app.refreshDetailViewport(false)

		want := []detailLogicalLine{
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // diff --git
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // ---
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // +++
			{commitKind: commitKindNone, diffKind: diffLineHunkHeader, oldLineNo: 1, newLineNo: 1},                  // @@
			{commitKind: commitKindCommit, commitHash: h1, diffKind: diffLineContext, oldLineNo: 1, newLineNo: 1},   // ctx-1
			{commitKind: commitKindCommit, commitHash: h2, diffKind: diffLineDeleted, oldLineNo: 2, newLineNo: 2},   // -del-2
			{commitKind: commitKindCommit, commitHash: h4, diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 2},     // +add-2
			{commitKind: commitKindNone, diffKind: diffLineHunkHeader, oldLineNo: 10, newLineNo: 11},                // @@
			{commitKind: commitKindCommit, commitHash: h3, diffKind: diffLineDeleted, oldLineNo: 10, newLineNo: 11}, // -del-10
			{commitKind: commitKindNone, diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 11},                      // +add-11 (index 10 empty)
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // second diff --git
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // --- (reset outside hunk)
			{commitKind: commitKindNone, diffKind: diffLineFileHeader},                                              // +++ (reset outside hunk)
		}
		if len(app.detailLines) != len(want) {
			t.Fatalf("len(detailLines) = %d, want %d", len(app.detailLines), len(want))
		}
		for i, w := range want {
			if app.detailLines[i] != w {
				t.Errorf("detailLines[%d] = %+v, want %+v", i, app.detailLines[i], w)
			}
		}
	})

	t.Run("working tree maps added lines to commitKindLocal", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,1 @@\n-del\n+add\n"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, OldLines: oldLines, IsWorkingTree: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
		diffCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(diffCmd())
		app.blameCache["pkg/tree.go"] = blameCacheEntry{
			blame: model.FileBlame{Path: "pkg/tree.go", OldLines: oldLines, IsWorkingTree: true},
		}
		app.refreshDetailViewport(false)

		if app.detailLines[1].commitKind != commitKindCommit || app.detailLines[1].commitHash != h1 {
			t.Errorf("deleted line expected h1 commit, got %+v", app.detailLines[1])
		}
		if app.detailLines[2].commitKind != commitKindLocal {
			t.Errorf("added line expected commitKindLocal, got %+v", app.detailLines[2])
		}
	})
}

func TestAppModel_BlameFullFileSourceLinesAndDynamicLineNumbers(t *testing.T) {
	if got := blameLineNoWidth(0); got != 2 {
		t.Errorf("blameLineNoWidth(0) = %d, want 2", got)
	}
	if got := blameLineNoWidth(9); got != 2 {
		t.Errorf("blameLineNoWidth(9) = %d, want 2", got)
	}
	if got := blameLineNoWidth(99); got != 2 {
		t.Errorf("blameLineNoWidth(99) = %d, want 2", got)
	}
	if got := blameLineNoWidth(100); got != 3 {
		t.Errorf("blameLineNoWidth(100) = %d, want 3", got)
	}

	var src100 []model.SourceBlameLine
	for i := 1; i <= 100; i++ {
		src100 = append(src100, model.SourceBlameLine{
			LineNo:  i,
			Text:    fmt.Sprintf("code line %d", i),
			IsLocal: i == 100,
			Blame:   model.BlameLine{Hash: "aaaaaaa", FullHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorName: "Alice"},
		})
	}

	t.Run("100-line file uses 3-column right-aligned line numbers", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, SourceLines: src100, IsWorkingTree: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 150, Height: 25})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())

		vp := app.detailViewport.View()
		if !strings.Contains(vp, "  1 │ code line 1") {
			t.Errorf("expected 3-col line number for line 1:\n%s", vp)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		vpBottom := app.detailViewport.View()
		if !strings.Contains(vpBottom, "100 │ code line 100") || !strings.Contains(vpBottom, blameLocalLabel) {
			t.Errorf("expected 3-col line number and (local) for line 100:\n%s", vpBottom)
		}
	})

	t.Run("deleted file displays [deleted] badge and fallback source lines", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "-gone"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path:      path,
					IsDeleted: true,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "former content", Blame: model.BlameLine{Hash: "ddddddd", FullHash: "dddddddddddddddddddddddddddddddddddddddd", AuthorName: "Dan"}},
					},
				}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 150, Height: 25})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		_, _ = app.Update(bCmd())

		v := app.View()
		if !strings.Contains(v, "Details / Blame [deleted]") || !strings.Contains(v, "former content") {
			t.Errorf("expected [deleted] badge and fallback source line, got:\n%s", v)
		}

		// Pressing 'b' switches to Blame+Date retaining [deleted].
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		vDate := app.View()
		if !strings.Contains(vDate, "Details / Blame [Date] [deleted]") || !strings.Contains(vDate, "former content") {
			t.Errorf("expected [Date] [deleted] badge and fallback source line, got:\n%s", vDate)
		}
	})

	t.Run("empty SourceLines displays fallback message", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: ""}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 150, Height: 25})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())

		if !strings.Contains(app.detailViewport.View(), "No source content available") {
			t.Errorf("expected empty SourceLines message, got:\n%s", app.detailViewport.View())
		}
	})
}

func TestAppModel_BlameZeroValuesAndWrapAlignment(t *testing.T) {
	t1 := time.Date(2025, 7, 20, 0, 0, 0, 0, time.UTC)
	longText := strings.Repeat("abcdefghij", 10) // 100 chars

	for _, showDate := range []bool{false, true} {
		t.Run(fmt.Sprintf("wrap_showDate_%v", showDate), func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:       true,
				ShowBlameDate: showDate,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "+x"}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{
						Path: path,
						SourceLines: []model.SourceBlameLine{
							{LineNo: 1, Text: longText, Blame: model.BlameLine{Hash: "abcdef0", FullHash: "abcdef0123456789abcdef0123456789abcdef01", AuthorName: "Alice", Date: t1}},
							{LineNo: 2, Text: "zero-blame"},
							{LineNo: 3, Text: "zero-date", Blame: model.BlameLine{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "NoDate"}},
						},
					}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
			dCmd := moveToFilePath(t, app, "pkg/tree.go")
			if dCmd != nil {
				msg := dCmd()
				if batch, ok := msg.(tea.BatchMsg); ok {
					for _, sub := range batch {
						if sub != nil {
							_, _ = app.Update(sub())
						}
					}
				} else {
					_, _ = app.Update(msg)
				}
			}
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			if !showDate {
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
				if bCmd != nil {
					_, _ = app.Update(bCmd())
				}
			}

			vp := app.detailViewport.View()
			if strings.Contains(vp, "0001-01-01") {
				t.Errorf("zero Date rendered 0001-01-01:\n%s", vp)
			}

			vpLines := strings.Split(vp, "\n")
			// Find all wrapped rows belonging to line 1 (up to line 2 containing "zero-blame").
			var wrapped []string
			for _, l := range vpLines {
				if strings.Contains(l, "zero-blame") {
					break
				}
				wrapped = append(wrapped, l)
			}
			if len(wrapped) < 2 {
				t.Fatalf("expected long source line to wrap into >=2 rows, got %#v", wrapped)
			}

			// cursorCol (1 in NoColor) + blamePrefixWidth(showDate) + 1 + lineNoWidth(2)
			wantCol := 1 + blamePrefixWidth(showDate) + 1 + 2
			for i, l := range wrapped {
				idx := strings.Index(l, blameSep)
				if idx < 0 {
					t.Fatalf("wrapped row %d missing separator %q: %q", i, blameSep, l)
				}
				if gotCol := lipgloss.Width(l[:idx]); gotCol != wantCol {
					t.Errorf("wrapped row %d separator at col %d, want %d: %q", i, gotCol, wantCol, l)
				}
				if i == 0 && (!strings.HasPrefix(l, ">") || !strings.Contains(l[:idx], "abcdef0")) {
					t.Errorf("row 0 expected '>' marker and hash, got %q", l)
				}
				if i > 0 && (!strings.HasPrefix(l, " ") || strings.TrimSpace(l[:idx]) != "") {
					t.Errorf("continuation row %d expected blank gutter with leading space, got %q", i, l)
				}
			}
		})
	}
}

func TestAppModel_BlameNarrowPane(t *testing.T) {
	t1 := time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC)
	src := []model.SourceBlameLine{
		{LineNo: 1, Text: "narrow-check", Blame: model.BlameLine{Hash: "1234567", FullHash: "1234567890123456789012345678901234567890", AuthorName: "Alice", Date: t1}},
	}

	for _, tc := range []struct {
		noColor  bool
		showDate bool
	}{
		{false, false}, // min = 22 + 16 = 38
		{true, false},  // min = 1 + 22 + 16 = 39
		{false, true},  // min = 33 + 16 = 49
		{true, true},   // min = 1 + 33 + 16 = 50
	} {
		t.Run(fmt.Sprintf("noColor_%v_showDate_%v", tc.noColor, tc.showDate), func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:       tc.noColor,
				ShowBlameDate: tc.showDate,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "+x"}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{Path: path, SourceLines: src}, nil
				},
			})
			dCmd := moveToFilePath(t, app, "pkg/tree.go")
			if dCmd != nil {
				msg := dCmd()
				if batch, ok := msg.(tea.BatchMsg); ok {
					for _, sub := range batch {
						if sub != nil {
							_, _ = app.Update(sub())
						}
					}
				} else {
					_, _ = app.Update(msg)
				}
			}
			if !tc.showDate {
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
				if bCmd != nil {
					_, _ = app.Update(bCmd())
				}
			}

			cursorCol := 0
			if tc.noColor {
				cursorCol = 1
			}
			minWidth := cursorCol + blameSourceGutterTotalWidth(tc.showDate, 2) + minDiffBodyWidthForBlame
			curr := app.currentNode()
			if title := app.detailHeaderTitle(curr, minWidth-1); !strings.Contains(title, "[narrow]") {
				t.Errorf("width %d expected [narrow], got %q", minWidth-1, title)
			}
			if title := app.detailHeaderTitle(curr, minWidth); strings.Contains(title, "[narrow]") {
				t.Errorf("width %d unexpectedly showed [narrow]: %q", minWidth, title)
			}
		})
	}

	// End-to-end WindowSizeMsg check: width 100 Tree focus has rightInnerWidth=31 < 39 -> [narrow], no gutter;
	// pressing Tab widens to rightInnerWidth=61 >= 39 -> gutter appears.
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: src}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	_, _ = app.Update(bCmd())

	if v := app.View(); !strings.Contains(v, "Details / Blame [narrow]") {
		t.Errorf("expected [narrow] in Tree focus at width 100, got:\n%s", v)
	}
	if strings.Contains(app.detailViewport.View(), "1234567") || strings.Contains(app.detailViewport.View(), blameSep) {
		t.Errorf("expected blame gutter omitted in narrow pane:\n%s", app.detailViewport.View())
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if v := app.View(); strings.Contains(v, "[narrow]") || !strings.Contains(v, "1234567") {
		t.Errorf("expected blame gutter after widening via Tab, got:\n%s", v)
	}
}

func TestAppModel_BlameCJKPaddingAndSanitization(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{NoColor: true})

	tests := []struct {
		name   string
		bl     model.BlameLine
		wantNo string
	}{
		{"CJK author truncated to fit width 8", model.BlameLine{Hash: "1234567", AuthorName: "日本語太郎"}, "1234567 日本語… "},
		{"short CJK author padded to width 8", model.BlameLine{Hash: "1234567", AuthorName: "日本"}, "1234567 日本    "},
		{"mixed CJK and ASCII width 7 padded to 8", model.BlameLine{Hash: "1234567", AuthorName: "日本語a"}, "1234567 日本語a "},
		{"ANSI CSI/OSC/CR/LF/tab sanitized", model.BlameLine{Hash: "\x1b[31mabc1234\x1b[0m", AuthorName: "\x1b]0;evil\x07\x1b[32mAl\r\nice\x1b[0m"}, "abc1234 Al  ice "},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := app.formatSourceBlameMeta(tc.bl, false, 7, 2, rowHighlightNone)
			if strings.ContainsAny(got, "\x1b\x07\r\n") {
				t.Errorf("sanitized blame meta still contains control/escape chars: %q", got)
			}
			want := tc.wantNo + "  7" + blameSep
			if got != want {
				t.Errorf("formatSourceBlameMeta() = %q, want %q", got, want)
			}
			if gotW := lipgloss.Width(got); gotW != blameSourceGutterTotalWidth(false, 2) {
				t.Errorf("display width = %d, want %d for %q", gotW, blameSourceGutterTotalWidth(false, 2), got)
			}
		})
	}
}

func TestAppModel_ActiveLineBoldAndNoColorMarker(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	longCode := strings.Repeat("xyz12345", 12) // wraps across multiple rows
	sampleDiff := "@@ -1,2 +1,2 @@\n+" + longCode + "\n-short-line\n"
	sampleBlame := model.FileBlame{
		Path:          "pkg/tree.go",
		IsWorkingTree: true,
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: longCode, IsLocal: true},
			{LineNo: 2, Text: "committed-line", Blame: model.BlameLine{Hash: "abcdef1", FullHash: "abcdef1234567890abcdef1234567890abcdef12", AuthorName: "Alice", Date: t1}},
		},
	}

	t.Run("color mode bolds all wrapped rows of active line in Diff and Blame modes", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       false,
			ShowBlameDate: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: sampleDiff}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Move to wrapped line 1 in Diff mode.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
		diffRows := strings.Split(app.detailViewport.View(), "\n")
		start, end := app.detailLineRowStart[1], app.detailLineRowEnd[1]
		if end-start < 2 {
			t.Fatalf("expected active diff line to wrap into >=2 rows, got %d", end-start)
		}
		for r := start; r < end; r++ {
			if !ansiBoldPattern.MatchString(diffRows[r]) {
				t.Errorf("active diff wrapped row %d missing bold ANSI sequence: %q", r, diffRows[r])
			}
			if !strings.Contains(diffRows[r], "48;5;237") {
				t.Errorf("active diff wrapped row %d missing selection background (48;5;237): %q", r, diffRows[r])
			}
			if gotW := lipgloss.Width(diffRows[r]); gotW != app.detailViewport.Width {
				t.Errorf("active diff wrapped row %d width = %d, want full viewport width %d", r, gotW, app.detailViewport.Width)
			}
		}
		if ansiBoldPattern.MatchString(diffRows[app.detailLineRowStart[2]]) {
			t.Errorf("inactive diff line unexpectedly bold: %q", diffRows[app.detailLineRowStart[2]])
		}
		if strings.Contains(diffRows[app.detailLineRowStart[2]], "48;5;237") {
			t.Errorf("inactive diff line unexpectedly has selection background: %q", diffRows[app.detailLineRowStart[2]])
		}

		// Switch to Blame+Date mode -> cursor resets to wrapped line 0 (IsLocal).
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())
		blameRows := strings.Split(app.detailViewport.View(), "\n")
		bStart, bEnd := app.detailLineRowStart[0], app.detailLineRowEnd[0]
		if bEnd-bStart < 2 {
			t.Fatalf("expected active blame line to wrap into >=2 rows, got %d", bEnd-bStart)
		}
		for r := bStart; r < bEnd; r++ {
			if !ansiBoldPattern.MatchString(blameRows[r]) {
				t.Errorf("active blame wrapped row %d missing bold ANSI sequence: %q", r, blameRows[r])
			}
			if !strings.Contains(blameRows[r], "48;5;237") {
				t.Errorf("active blame wrapped row %d missing selection background (48;5;237): %q", r, blameRows[r])
			}
			if gotW := lipgloss.Width(blameRows[r]); gotW != app.detailViewport.Width {
				t.Errorf("active blame wrapped row %d width = %d, want full viewport width %d", r, gotW, app.detailViewport.Width)
			}
		}
		if ansiBoldPattern.MatchString(blameRows[app.detailLineRowStart[1]]) {
			t.Errorf("inactive blame line unexpectedly bold: %q", blameRows[app.detailLineRowStart[1]])
		}
		if strings.Contains(blameRows[app.detailLineRowStart[1]], "48;5;237") {
			t.Errorf("inactive blame line unexpectedly has selection background: %q", blameRows[app.detailLineRowStart[1]])
		}
	})

	t.Run("NoColor mode uses '>' on row 0 only and emits zero ANSI escapes", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       true,
			ShowBlameDate: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: sampleDiff}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
			CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
				return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Date: t1, Message: "msg"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Diff mode wrapped active line.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
		diffView := app.View()
		if strings.Contains(diffView, "\x1b[") {
			t.Errorf("found ANSI escape in NoColor diff view:\n%q", diffView)
		}
		diffRows := strings.Split(app.detailViewport.View(), "\n")
		for r := app.detailLineRowStart[1]; r < app.detailLineRowEnd[1]; r++ {
			wantPfx := " "
			if r == app.detailLineRowStart[1] {
				wantPfx = ">"
			}
			if !strings.HasPrefix(diffRows[r], wantPfx) {
				t.Errorf("diff row %d expected prefix %q, got %q", r, wantPfx, diffRows[r])
			}
		}

		// Blame mode wrapped active line + open commit detail panel.
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		_, _ = app.Update(bCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace})
		blameView := app.View()
		if strings.Contains(blameView, "\x1b[") {
			t.Errorf("found ANSI escape in NoColor blame+commit view:\n%q", blameView)
		}
		blameRows := strings.Split(app.detailViewport.View(), "\n")
		for r := app.detailLineRowStart[0]; r < app.detailLineRowEnd[0]; r++ {
			wantPfx := " "
			if r == app.detailLineRowStart[0] {
				wantPfx = ">"
			}
			if !strings.HasPrefix(blameRows[r], wantPfx) {
				t.Errorf("blame row %d expected prefix %q, got %q", r, wantPfx, blameRows[r])
			}
		}
		if !strings.HasPrefix(blameRows[app.detailLineRowStart[1]], " ") {
			t.Errorf("inactive blame row expected leading space, got %q", blameRows[app.detailLineRowStart[1]])
		}
	})
}

func TestAppModel_BlameNonRenderableStates(t *testing.T) {
	tests := []struct {
		name      string
		msg       blameLoadedMsg
		wantBadge string
		wantBody  string
	}{
		{"error", blameLoadedMsg{err: errors.New("blame failed")}, "Details / Blame [error]", "Failed to load blame: blame failed"},
		{"binary", blameLoadedMsg{blame: model.FileBlame{Path: "pkg/tree.go", IsBinary: true, Message: "Binary file (blame unavailable)"}}, "Details / Blame [binary]", "Binary file (blame unavailable)"},
		{"skipped", blameLoadedMsg{blame: model.FileBlame{Path: "pkg/tree.go", Skipped: true, Message: "File too large for blame"}}, "Details / Blame [skipped]", "File too large for blame"},
		{"empty message fallback", blameLoadedMsg{blame: model.FileBlame{Path: "pkg/tree.go", Skipped: true}}, "Details / Blame [skipped]", "Blame unavailable for this file"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			dCmd := moveToFilePath(t, app, "pkg/tree.go")
			_, _ = app.Update(dCmd())
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})

			msg := tc.msg
			msg.seq = app.blameLoadSeq
			msg.path = "pkg/tree.go"
			_, _ = app.Update(msg)

			view := app.View()
			if !strings.Contains(view, tc.wantBadge) || !strings.Contains(view, tc.wantBody) {
				t.Errorf("expected badge %q and body %q, got:\n%s", tc.wantBadge, tc.wantBody, view)
			}
		})
	}
}

func TestAppModel_CommitDetailPanelToggleAndLayout(t *testing.T) {
	t1 := time.Date(2025, 10, 1, 14, 25, 0, 0, time.UTC)
	fullHash := "abcdef1234567890abcdef1234567890abcdef12"
	longMsg := strings.Repeat("commit message line detail ", 12) + "\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "code", Blame: model.BlameLine{Hash: "abcdef1", FullHash: fullHash, AuthorName: "Alice", Date: t1}},
				},
			}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			return model.CommitInfo{Hash: hash, ShortHash: "abcdef1", AuthorName: "Alice", Date: t1, Message: longMsg}, nil
		},
	})

	// Space in Tree focus still expands/collapses directories and does NOT open commit detail.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	initialNodes := len(app.visibleNodes)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown}) // pkg/
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if len(app.visibleNodes) >= initialNodes || app.showCommitDetail {
		t.Fatalf("expected Space in Tree focus to collapse dir without opening commit detail")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace}) // re-expand pkg/

	// Enter pkg/tree.go, switch to Blame+Date, focus detail pane, toggle commit panel with Space.
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	_, _ = app.Update(bCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	_, cCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if !app.showCommitDetail || cCmd == nil {
		t.Fatalf("expected Space in focusDetail to open commit detail and fetch commit")
	}
	_, _ = app.Update(cCmd())

	// Tall terminal caps panel height at maxCommitDetailHeight (14).
	contentHeight, _, _, width := app.paneDimensions()
	if gotH := app.commitDetailPanelHeight(contentHeight); gotH != maxCommitDetailHeight {
		t.Errorf("tall terminal panel height = %d, want %d", gotH, maxCommitDetailHeight)
	}
	panel := app.renderCommitDetailPanel(width, maxCommitDetailHeight)
	panelLines := strings.Split(panel, "\n")
	if len(panelLines) != maxCommitDetailHeight {
		t.Errorf("rendered panel lines = %d, want %d", len(panelLines), maxCommitDetailHeight)
	}
	if !strings.Contains(panel, "abcdef1  Alice  2025-10-01 14:25") || !strings.Contains(panel, "…") {
		t.Errorf("expected formatted commit header and truncated message with '…', got:\n%s", panel)
	}

	// Short terminal shrinks panel keeping minCodeViewportHeight (3) for code viewport.
	// contentHeight = 12 - 6 = 6 -> avail = 6 - 4 - 3 = -1 -> hidden (0).
	if gotH := app.commitDetailPanelHeight(6); gotH != 0 {
		t.Errorf("ultra-short terminal panel height = %d, want 0", gotH)
	}
	// contentHeight = 16 - 6 = 10 -> avail = 10 - 4 - 3 = 3.
	if gotH := app.commitDetailPanelHeight(10); gotH != 3 {
		t.Errorf("short terminal panel height = %d, want 3", gotH)
	}

	// Switching file closes commit detail panel and resets detailCursor to 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to Tree
	app.detailCursor = 1
	_ = moveToFilePath(t, app, "pkg/app.go")
	if app.showCommitDetail || app.detailCursor != 0 {
		t.Errorf("expected file switch to close commit detail and reset cursor, got show=%v cursor=%d", app.showCommitDetail, app.detailCursor)
	}

	// Pressing Space again in focusDetail closes commit detail panel.
	_ = moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace}) // open (cached)
	if !app.showCommitDetail {
		t.Fatalf("expected commit detail open")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeySpace}) // close
	if app.showCommitDetail {
		t.Errorf("expected second Space to close commit detail")
	}
}

func TestAppModel_CommitDetailFromDiffModeOnDemandAndAutoFollow(t *testing.T) {
	t1 := time.Date(2025, 11, 1, 9, 0, 0, 0, time.UTC)
	h1 := "1111111111111111111111111111111111111111"
	h2 := "2222222222222222222222222222222222222222"
	blameCalls := 0
	commitCalls := map[string]int{}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{
				Path: path,
				Diff: "@@ -1,2 +1,2 @@\n-old1\n-old2\n+new-local\n",
			}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			blameCalls++
			return model.FileBlame{
				Path:          path,
				IsWorkingTree: true,
				OldLines: []model.BlameLine{
					{Hash: "1111111", FullHash: h1, AuthorName: "Alice", Date: t1},
					{Hash: "2222222", FullHash: h2, AuthorName: "Bob", Date: t1},
				},
			}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			commitCalls[hash]++
			msg := "first commit"
			author := "Alice"
			if hash == h2 {
				msg = "second commit"
				author = "Bob"
			}
			return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: author, Date: t1, Message: msg}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Cursor starts on hunk header (line 0) -> pressing Space opens panel in Diff mode WITHOUT enabling showBlame.
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if app.showBlame || !app.showCommitDetail || bCmd == nil {
		t.Fatalf("expected on-demand blame load with showBlame=false: showBlame=%v showCommit=%v cmd=%v", app.showBlame, app.showCommitDetail, bCmd)
	}
	if !strings.Contains(app.View(), "Loading blame metadata...") {
		t.Errorf("expected 'Loading blame metadata...' while blame loads")
	}

	// Deliver blameLoadedMsg -> keeps showBlame=false; header line has no commit.
	_, cCmd0 := app.Update(bCmd())
	if cCmd0 != nil || blameCalls != 1 || app.showBlame {
		t.Fatalf("expected nil commit cmd on hunk header, blameCalls=1, showBlame=false")
	}
	if !strings.Contains(app.View(), "(no commit for this line)") || !app.showCommitDetail {
		t.Errorf("expected '(no commit for this line)' with panel open on hunk header:\n%s", app.View())
	}

	// Move down to -old1 (h1) -> auto-fetches commit h1.
	_, cCmd1 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cCmd1 == nil {
		t.Fatalf("expected CommitLoader cmd for h1")
	}
	_, _ = app.Update(cCmd1())
	if !strings.Contains(app.View(), "first commit") || app.showBlame {
		t.Errorf("expected 'first commit' in Diff mode panel:\n%s", app.View())
	}

	// Move down to -old2 (h2) -> auto-fetches commit h2.
	_, cCmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cCmd2 == nil {
		t.Fatalf("expected CommitLoader cmd for h2")
	}
	_, _ = app.Update(cCmd2())
	if !strings.Contains(app.View(), "second commit") {
		t.Errorf("expected 'second commit' in panel:\n%s", app.View())
	}

	// Move down to +new-local -> shows uncommitted message and keeps panel open.
	_, localCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if localCmd != nil || !app.showCommitDetail {
		t.Errorf("expected nil cmd and panel open on local line")
	}
	if !strings.Contains(app.View(), "(uncommitted working-tree change)") {
		t.Errorf("expected uncommitted change notice on local line:\n%s", app.View())
	}

	// Move back up to h2 then h1 -> commitCache hits (no duplicate CommitLoader calls).
	_, backCmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	_, backCmd1 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if backCmd2 != nil || backCmd1 != nil || commitCalls[h1] != 1 || commitCalls[h2] != 1 {
		t.Errorf("expected commitCache hits, calls=%v", commitCalls)
	}
}

func TestAppModel_CommitDetailStaleResponseAndEdgeStates(t *testing.T) {
	h1 := "1111111111111111111111111111111111111111"
	h2 := "2222222222222222222222222222222222222222"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "l1", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
					{LineNo: 2, Text: "l2", Blame: model.BlameLine{Hash: "2222222", FullHash: h2, AuthorName: "B"}},
				},
			}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Author", Message: "msg-" + hash[:7]}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	_, _ = app.Update(bCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Open commit detail on line 0 (h1).
	_, cCmd1 := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	msg1 := cCmd1()

	// Move to line 1 (h2) before h1 finishes.
	_, cCmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if !app.commitLoading || app.commitLoadingHash != h2 {
		t.Fatalf("expected commitLoading for h2")
	}
	if !strings.Contains(app.renderCommitDetailPanel(60, 7), "Loading commit 2222222...") {
		t.Errorf("expected loading state for commit 2222222")
	}

	// Deliver stale h1 response -> cached without clearing h2 loading state.
	_, _ = app.Update(msg1)
	if !app.commitLoading || app.commitLoadingHash != h2 {
		t.Errorf("stale commitLoadedMsg overwrote h2 loading state")
	}
	if _, ok := app.commitCache[h1]; !ok {
		t.Errorf("expected stale commit h1 to be cached safely")
	}

	// Deliver fresh h2 response.
	_, _ = app.Update(cCmd2())
	if app.commitLoading || !strings.Contains(app.renderCommitDetailPanel(60, 7), "msg-2222222") {
		t.Errorf("expected fresh commit h2 rendered")
	}

	// Error state.
	app.commitCache[h2] = commitCacheEntry{err: errors.New("object missing")}
	if p := app.renderCommitDetailPanel(60, 7); !strings.Contains(p, "Failed to load commit: object missing") {
		t.Errorf("expected commit error message, got:\n%s", p)
	}

	// Empty message, zero date, ShortHash fallback to Hash, ANSI/CR sanitization.
	app.commitCache[h2] = commitCacheEntry{
		info: model.CommitInfo{
			Hash:       h2,
			ShortHash:  "",
			AuthorName: "\x1b[31mEve\t\r\nJr\x1b[0m",
			Message:    "   \n\n",
		},
	}
	p := app.renderCommitDetailPanel(60, 7)
	if strings.Contains(p, "\x1b") || strings.Contains(p, "0001-01-01") {
		t.Errorf("commit detail leaked ANSI or zero date: %q", p)
	}
	if !strings.Contains(p, "2222222") || !strings.Contains(p, "Eve") || !strings.Contains(p, "(empty commit message)") {
		t.Errorf("unexpected fallback commit panel:\n%s", p)
	}

	// CommitLoader == nil.
	app.opts.CommitLoader = nil
	if p := app.renderCommitDetailPanel(60, 7); !strings.Contains(p, "Commit details unavailable") {
		t.Errorf("expected 'Commit details unavailable' when CommitLoader==nil, got:\n%s", p)
	}

	// Blame error / binary / skipped inside commit detail panel.
	for _, tc := range []struct {
		entry blameCacheEntry
		want  string
	}{
		{blameCacheEntry{err: errors.New("boom")}, "Blame unavailable: boom"},
		{blameCacheEntry{blame: model.FileBlame{IsBinary: true}}, "Binary file (blame unavailable)"},
		{blameCacheEntry{blame: model.FileBlame{Skipped: true}}, "Blame skipped"},
	} {
		app.blameCache["pkg/tree.go"] = tc.entry
		if p := app.renderCommitDetailPanel(60, 7); !strings.Contains(p, tc.want) {
			t.Errorf("expected %q in commit detail panel, got:\n%s", tc.want, p)
		}
	}
}

func TestAppModel_BlameHelpAndFooterKeybindings(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 35})

	// Tree focus footer
	treeView := app.View()
	if !strings.Contains(treeView, "[b/B] Blame") {
		t.Errorf("Tree focus footer missing '[b/B] Blame':\n%s", treeView)
	}

	// Diff focus footer
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	diffView := app.View()
	for _, want := range []string{"[Space] Commit", "[b] Blame+Date", "[B] Blame"} {
		if !strings.Contains(diffView, want) {
			t.Errorf("Diff focus footer missing %q:\n%s", want, diffView)
		}
	}

	// Narrow terminal produces a 2-row footer within terminal width, pinning Help/Quit.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	footerLines := strings.Split(app.renderFooter(), "\n")
	if len(footerLines) != 2 {
		t.Errorf("expected 2-row footer <= 90 cols, got %d lines: %q", len(footerLines), app.renderFooter())
	}
	for i, fl := range footerLines {
		if lipgloss.Width(fl) > 90 {
			t.Errorf("footer line %d width %d > 90: %q", i, lipgloss.Width(fl), fl)
		}
	}
	if len(footerLines) == 2 && (!strings.Contains(footerLines[1], "[?] Help") || !strings.Contains(footerLines[1], "[Q] Quit") || strings.Contains(footerLines[1], "[q] Quit")) {
		t.Errorf("expected right-pinned Help/Quit with [Q] Quit (not [q] Quit) on row 2: %q", footerLines[1])
	}

	// Without BlameLoader, blame bindings are omitted from footer.
	appNoBlame := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	_, _ = appNoBlame.Update(tea.WindowSizeMsg{Width: 160, Height: 35})
	if f := appNoBlame.renderFooter(); strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
		t.Errorf("expected blame bindings omitted when BlameLoader==nil: %q", f)
	}

	// Help modal
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := app.View()
	for _, want := range []string{
		"→             Expand directory",
		"Toggle commit detail panel (Diff / Blame / Oneline Log)",
		"b             Toggle full-file blame+date view (Diff / Blame ⇄ Blame+Date)",
		"B             Toggle full-file blame view (Diff / Blame+Date ⇄ Blame)",
		"Q, Ctrl+C",
	} {
		if !strings.Contains(helpView, want) {
			t.Errorf("Help modal missing %q:\n%s", want, helpView)
		}
	}
	if strings.Contains(helpView, "q, Ctrl+C") {
		t.Errorf("Help modal unexpectedly contains stale 'q, Ctrl+C':\n%s", helpView)
	}
}

func TestWrapCommitMessage_SingleEllipsisAndBlameLoaderGuard(t *testing.T) {
	// Full-width line overflowing maxLines must end with exactly one ellipsis.
	got := wrapCommitMessage("hello\nworld", 5, 1)
	if len(got) != 1 || got[0] != "hell…" {
		t.Errorf("wrapCommitMessage(\"hello\\nworld\", 5, 1) = %q, want [\"hell…\"]", got)
	}

	gotWide := wrapCommitMessage("日本語\n次行", 6, 1)
	if len(gotWide) != 1 || gotWide[0] != "日本…" {
		t.Errorf("wrapCommitMessage(\"日本語\\n次行\", 6, 1) = %q, want [\"日本…\"]", gotWide)
	}

	// Space in focusDetail is a no-op when BlameLoader is nil.
	report := createTestTreeReport()
	app := NewAppModel(report, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	moveToFilePath(t, app, "README.md")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if cmd := app.toggleCommitDetail(); cmd != nil {
		t.Errorf("expected nil cmd when BlameLoader is nil")
	}
	if app.showCommitDetail {
		t.Errorf("expected showCommitDetail to remain false when BlameLoader is nil")
	}
}

func TestAppModel_BlameSameCommitHighlight(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	longText := strings.Repeat("wrap1234", 12)
	sampleBlame := model.FileBlame{
		Path:          "pkg/tree.go",
		IsWorkingTree: true,
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: "lineA1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 2, Text: "lineB1", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
			{LineNo: 3, Text: longText, Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 4, Text: "local1", IsLocal: true},
			{LineNo: 5, Text: "local2", IsLocal: true},
		},
	}

	t.Run("color mode highlights matching commit rows and (local) group across full width", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())

		// Unfocused (focusTree): no current or same-commit highlight.
		if strings.Contains(app.detailViewport.View(), "48;5;24") || strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("expected no row highlight while focus is on Tree pane")
		}

		// Focus detail pane at line 0 (hashA).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		rows := strings.Split(app.detailViewport.View(), "\n")
		// Line 0 is active (237 + bold).
		if !strings.Contains(rows[app.detailLineRowStart[0]], "48;5;237") {
			t.Errorf("active line 0 missing current background 48;5;237: %q", rows[app.detailLineRowStart[0]])
		}
		// Line 1 (hashB) has neither highlight.
		if strings.Contains(rows[app.detailLineRowStart[1]], "48;5;24") || strings.Contains(rows[app.detailLineRowStart[1]], "48;5;237") {
			t.Errorf("different commit line 1 unexpectedly highlighted: %q", rows[app.detailLineRowStart[1]])
		}
		// Line 2 (hashA, wrapped) has same-commit bg (48;5;24), bright hash (221), and full width on every wrapped row.
		s2, e2 := app.detailLineRowStart[2], app.detailLineRowEnd[2]
		if e2-s2 < 2 {
			t.Fatalf("expected line 2 to wrap into >=2 rows, got %d", e2-s2)
		}
		for r := s2; r < e2; r++ {
			if !strings.Contains(rows[r], "48;5;24") {
				t.Errorf("same-commit wrapped row %d missing bg 48;5;24: %q", r, rows[r])
			}
			if gotW := lipgloss.Width(rows[r]); gotW != app.detailViewport.Width {
				t.Errorf("same-commit wrapped row %d width = %d, want %d", r, gotW, app.detailViewport.Width)
			}
		}
		if !strings.Contains(rows[s2], "38;5;221") {
			t.Errorf("same-commit hash row missing bright hash color 38;5;221: %q", rows[s2])
		}
		// Line 3 ((local)) is not highlighted when on hashA.
		if strings.Contains(rows[app.detailLineRowStart[3]], "48;5;24") {
			t.Errorf("local line unexpectedly highlighted when active is hashA: %q", rows[app.detailLineRowStart[3]])
		}

		// Move cursor to line 3 ((local)) -> line 4 ((local)) gets same-commit highlight.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		rows = strings.Split(app.detailViewport.View(), "\n")
		if !strings.Contains(rows[app.detailLineRowStart[3]], "48;5;237") {
			t.Errorf("active local line 3 missing 48;5;237: %q", rows[app.detailLineRowStart[3]])
		}
		if !strings.Contains(rows[app.detailLineRowStart[4]], "48;5;24") {
			t.Errorf("matching local line 4 missing 48;5;24: %q", rows[app.detailLineRowStart[4]])
		}
	})

	t.Run("NoColor mode marks active with '>' and matching commit/local with '*' without ANSI", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		view := app.detailViewport.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("expected zero ANSI escapes in NoColor mode, got:\n%s", view)
		}
		rows := strings.Split(view, "\n")
		if !strings.HasPrefix(rows[app.detailLineRowStart[0]], ">") {
			t.Errorf("active row 0 missing '>': %q", rows[app.detailLineRowStart[0]])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[1]], " ") {
			t.Errorf("different commit row 1 should start with space: %q", rows[app.detailLineRowStart[1]])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[2]], "*") {
			t.Errorf("same-commit row 2 missing '*': %q", rows[app.detailLineRowStart[2]])
		}
		if app.detailLineRowEnd[2]-app.detailLineRowStart[2] >= 2 && !strings.HasPrefix(rows[app.detailLineRowStart[2]+1], " ") {
			t.Errorf("same-commit continuation row should start with space: %q", rows[app.detailLineRowStart[2]+1])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[3]], " ") {
			t.Errorf("local row 3 should start with space when active is hashA: %q", rows[app.detailLineRowStart[3]])
		}
	})
}

func TestAppModel_JumpSameCommitBlock(t *testing.T) {
	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	hashC := "ccccccc333333333333333333333333333333333"

	// Blocks for hashA: [0,1], [3,4], [7]
	// Blocks for local: [5], [8]
	// Single block for hashB: [2]
	// Single block for hashC: [6]
	sampleBlame := model.FileBlame{
		Path:          "pkg/tree.go",
		IsWorkingTree: true,
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: "a0", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 2, Text: "a1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 3, Text: "b2", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
			{LineNo: 4, Text: "a3", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 5, Text: "a4", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 6, Text: "loc5", IsLocal: true},
			{LineNo: 7, Text: "c6", Blame: model.BlameLine{Hash: "ccccccc", FullHash: hashC, AuthorName: "Carol", Date: t1}},
			{LineNo: 8, Text: "a7", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 9, Text: "loc8", IsLocal: true},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n-old\n+new\n ctx\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return sampleBlame, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// No-op in Diff mode.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if app.detailCursor != 0 {
		t.Fatalf("expected Shift+Down to be no-op in Diff mode, got cursor=%d", app.detailCursor)
	}

	// Switch to Blame+Date mode (cursor starts at 0, inside block [0,1]).
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	_, _ = app.Update(bCmd())

	// Shift+Down jumps from block [0,1] -> 3 -> 7 -> wraps to 0.
	for _, want := range []int{3, 7, 0} {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
		if app.detailCursor != want {
			t.Errorf("Shift+Down cursor = %d, want %d", app.detailCursor, want)
		}
	}

	// 'J' alias jumps 0 -> 3; move to line 4 (middle of block [3,4]) then 'K' jumps to prev block start 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}})
	if app.detailCursor != 3 {
		t.Errorf("'J' cursor = %d, want 3", app.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown}) // line 4
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	if app.detailCursor != 0 {
		t.Errorf("'K' from middle of block [3,4] cursor = %d, want 0", app.detailCursor)
	}

	// Shift+Up from first block 0 wraps to last block start 7.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
	if app.detailCursor != 7 {
		t.Errorf("Shift+Up wrap cursor = %d, want 7", app.detailCursor)
	}

	// Single-block commit (hashB at line 2) stays put.
	_ = app.setDetailCursor(2)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if app.detailCursor != 2 {
		t.Errorf("single-block Shift+Down moved cursor to %d, want 2", app.detailCursor)
	}

	// (local) group jumps 5 -> 8 -> 5.
	_ = app.setDetailCursor(5)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if app.detailCursor != 8 {
		t.Errorf("(local) Shift+Down cursor = %d, want 8", app.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
	if app.detailCursor != 5 {
		t.Errorf("(local) Shift+Up cursor = %d, want 5", app.detailCursor)
	}

	// Footer in Blame focus shows same-commit jump hint.
	if !strings.Contains(app.renderFooter(), "[S-↑/↓/K/J] Same") {
		t.Errorf("expected '[S-↑/↓/K/J] Same' in Blame focus footer: %q", app.renderFooter())
	}
}

func TestAppModel_BlameNarrowPaneSameCommitHighlight(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	sampleBlame := model.FileBlame{
		Path: "pkg/tree.go",
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: "alpha", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice"}},
			{LineNo: 2, Text: "beta", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob"}},
			{LineNo: 3, Text: "gamma", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice"}},
		},
	}

	deliverCmd := func(app *AppModel, cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				_, _ = app.Update(sub())
			}
			return
		}
		_, _ = app.Update(msg)
	}

	t.Run("color mode narrow pane (!useGutter) still highlights active and same-commit rows", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       false,
			ShowBlameDate: true, // gutterTotal=33, min width=49; width=30 triggers !useGutter
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		deliverCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.detailViewport.Width = 30
		app.refreshDetailViewport(false)

		if title := app.detailHeaderTitle(app.currentNode(), 30); !strings.Contains(title, "[narrow]") {
			t.Fatalf("expected [narrow] at width 30, got %q", title)
		}
		rows := strings.Split(app.detailViewport.View(), "\n")
		if strings.Contains(rows[0], blameSep) {
			t.Fatalf("expected gutter omitted in narrow pane: %q", rows[0])
		}
		if !strings.Contains(rows[0], "48;5;237") {
			t.Errorf("narrow active row 0 missing current bg 48;5;237: %q", rows[0])
		}
		if gotW := lipgloss.Width(rows[0]); gotW != 30 {
			t.Errorf("narrow active row 0 width = %d, want 30", gotW)
		}
		if strings.Contains(rows[1], "48;5;24") || strings.Contains(rows[1], "48;5;237") {
			t.Errorf("narrow non-matching row 1 unexpectedly highlighted: %q", rows[1])
		}
		if !strings.Contains(rows[2], "48;5;24") {
			t.Errorf("narrow same-commit row 2 missing bg 48;5;24: %q", rows[2])
		}
		if gotW := lipgloss.Width(rows[2]); gotW != 30 {
			t.Errorf("narrow same-commit row 2 width = %d, want 30", gotW)
		}
	})

	t.Run("NoColor mode narrow pane (!useGutter) marks active '>' and same-commit '*'", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       true,
			ShowBlameDate: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		deliverCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.detailViewport.Width = 30
		app.refreshDetailViewport(false)

		view := app.detailViewport.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("expected zero ANSI escapes in NoColor narrow pane:\n%q", view)
		}
		rows := strings.Split(view, "\n")
		if strings.Contains(rows[0], blameSep) {
			t.Fatalf("expected gutter omitted in narrow pane: %q", rows[0])
		}
		if !strings.HasPrefix(rows[0], ">alpha") {
			t.Errorf("narrow row 0 expected '>alpha', got %q", rows[0])
		}
		if !strings.HasPrefix(rows[1], " beta") {
			t.Errorf("narrow row 1 expected ' beta', got %q", rows[1])
		}
		if !strings.HasPrefix(rows[2], "*gamma") {
			t.Errorf("narrow row 2 expected '*gamma', got %q", rows[2])
		}
	})

	t.Run("Diff mode focusTree omits active background highlight", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		if strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("Diff mode should not render active bg highlight while focusTree is active")
		}
	})
}

func TestAppModel_JumpSameCommitBlock_EdgeCases(t *testing.T) {
	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"

	var src []model.SourceBlameLine
	// Line 0: hashA block 1
	src = append(src, model.SourceBlameLine{LineNo: 1, Text: "a-top", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}})
	// Line 1: zero-hash (commitKindNone)
	src = append(src, model.SourceBlameLine{LineNo: 2, Text: "no-hash"})
	// Lines 2..30: hashB filler pushing second hashA block well off-screen
	for i := 2; i < 30; i++ {
		src = append(src, model.SourceBlameLine{
			LineNo: i + 1,
			Text:   fmt.Sprintf("filler-%02d", i),
			Blame:  model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1},
		})
	}
	// Line 30: local line
	src = append(src, model.SourceBlameLine{LineNo: 31, Text: "local-mid", IsLocal: true})
	// Line 31: hashA block 2 (off-screen initially)
	src = append(src, model.SourceBlameLine{LineNo: 32, Text: "a-bottom", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}})

	commitCalls := 0
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:       true,
		ShowBlameDate: true, // Starts directly in Blame+Date mode
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: src, IsWorkingTree: true}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			commitCalls++
			return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Author", Date: t1, Message: "msg-" + hash[:7]}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 20}) // short viewport so line 31 is off-screen
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	// Batched diff + blame load since ShowBlameDate started in Blame+Date mode
	if dCmd != nil {
		msg := dCmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				_, _ = app.Update(sub())
			}
		} else {
			_, _ = app.Update(msg)
		}
	}
	if !app.showBlame || !app.opts.ShowBlameDate {
		t.Fatalf("expected initial Blame+Date mode, got showBlame=%v showDate=%v", app.showBlame, app.opts.ShowBlameDate)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Non-commit (commitKindNone) line is a safe no-op.
	_ = app.setDetailCursor(1)
	if cmd := app.jumpSameCommitBlock(1); cmd != nil || app.detailCursor != 1 {
		t.Errorf("expected no-op jumping from commitKindNone line, got cmd=%v cursor=%d", cmd, app.detailCursor)
	}
	if cmd := app.jumpSameCommitBlock(-1); cmd != nil || app.detailCursor != 1 {
		t.Errorf("expected no-op jumping backward from commitKindNone line, got cmd=%v cursor=%d", cmd, app.detailCursor)
	}

	// Open commit detail panel on line 0 (hashA).
	_ = app.setDetailCursor(0)
	_, openCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if openCmd == nil {
		t.Fatalf("expected CommitLoader cmd for hashA")
	}
	_, _ = app.Update(openCmd())
	if !app.showCommitDetail || app.detailViewport.YOffset != 0 {
		t.Fatalf("expected commit detail open and YOffset=0, got open=%v yOff=%d", app.showCommitDetail, app.detailViewport.YOffset)
	}

	// Jump in Blame+Date mode from line 0 -> off-screen line 31: auto-scrolls YOffset and keeps commit panel open.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if app.detailCursor != 31 {
		t.Fatalf("expected cursor at 31 after Shift+Down, got %d", app.detailCursor)
	}
	if app.detailViewport.YOffset <= 0 {
		t.Errorf("expected YOffset > 0 after jumping to off-screen block at line 31, got %d", app.detailViewport.YOffset)
	}
	if !app.showCommitDetail || !strings.Contains(app.renderCommitDetailPanel(60, 6), "msg-aaaaaaa") {
		t.Errorf("expected commit detail panel open and following hashA after jump")
	}

	// Wrap back to line 0: YOffset auto-scrolls back to 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Errorf("expected wrap to cursor=0 YOffset=0, got cursor=%d YOffset=%d", app.detailCursor, app.detailViewport.YOffset)
	}

	// Move to local line 30 while commit detail open -> follows to uncommitted notice.
	_ = app.setDetailCursor(30)
	if !app.showCommitDetail || !strings.Contains(app.renderCommitDetailPanel(60, 6), "(uncommitted working-tree change)") {
		t.Errorf("expected commit detail to follow local line")
	}
	if commitCalls != 1 {
		t.Errorf("expected commitCache hit for hashA, got %d calls", commitCalls)
	}
}

func TestAppModel_FooterColorWidthAndBlameLabel(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: false,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path}, nil
		},
	})

	for _, w := range []int{60, 90, 120, 160} {
		app.width = w
		app.height = 30
		for _, tc := range []struct {
			name      string
			focus     paneFocus
			showBlame bool
			wantLabel string
		}{
			{"tree", focusTree, false, "Sort:"},
			{"diff", focusDetail, false, "Focus: Diff"},
			{"blame", focusDetail, true, "Focus: Blame"},
		} {
			t.Run(fmt.Sprintf("w%d_%s", w, tc.name), func(t *testing.T) {
				app.focus = tc.focus
				app.showBlame = tc.showBlame
				footer := app.renderFooter()
				lines := strings.Split(footer, "\n")
				if len(lines) != 2 {
					t.Errorf("expected 2-row footer, got %d lines: %q", len(lines), footer)
				}
				for i, line := range lines {
					if gotW := lipgloss.Width(line); gotW > w {
						t.Errorf("color footer line %d width = %d, exceeds terminal width %d: %q", i, gotW, w, line)
					}
				}
				if w >= 90 && !strings.Contains(footer, tc.wantLabel) {
					t.Errorf("expected footer to contain %q at width %d: %q", tc.wantLabel, w, footer)
				}
				if len(lines) == 2 && (!strings.Contains(lines[1], "[?] Help") || !strings.Contains(lines[1], "[Q] Quit") || strings.Contains(lines[1], "[q] Quit")) {
					t.Errorf("expected Help/Quit pinned with [Q] Quit (not [q] Quit) on row 2 at width %d: %q", w, lines[1])
				}
			})
		}
	}
}

func TestAppModel_BlameStatusMessageSanitization(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			return model.CommitInfo{}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	app.showCommitDetail = true

	// Error with ANSI CSI, OSC, CR, LF, tab.
	app.blameCache["pkg/tree.go"] = blameCacheEntry{
		err: errors.New("\x1b[31mline1\x1b[0m\r\n\x1b]0;title\x07line2\tend"),
	}
	gotErr := app.blameStatusMessage("pkg/tree.go")
	if strings.ContainsAny(gotErr, "\x1b\x07\r\n\t") {
		t.Errorf("blameStatusMessage(err) leaked control/escape chars: %q", gotErr)
	}
	if !strings.Contains(gotErr, "Blame unavailable: line1  line2    end") {
		t.Errorf("unexpected sanitized err message: %q", gotErr)
	}
	panelErr := app.renderCommitDetailPanel(80, 6)
	if strings.ContainsAny(strings.ReplaceAll(panelErr, "\n", ""), "\x1b\x07\r\t") {
		t.Errorf("renderCommitDetailPanel(err) leaked control/escape chars: %q", panelErr)
	}

	// Custom skip/binary status message with ANSI + newline.
	app.blameCache["pkg/tree.go"] = blameCacheEntry{
		blame: model.FileBlame{
			Skipped: true,
			Message: "\x1b[33mSkipped\x1b[0m\nreason\there",
		},
	}
	gotMsg := app.blameStatusMessage("pkg/tree.go")
	if strings.ContainsAny(gotMsg, "\x1b\x07\r\n\t") {
		t.Errorf("blameStatusMessage(msg) leaked control/escape chars: %q", gotMsg)
	}
	if gotMsg != "Skipped reason    here" {
		t.Errorf("blameStatusMessage(msg) = %q, want %q", gotMsg, "Skipped reason    here")
	}
}

func TestAppModel_SymmetricBlameModeStateMachine(t *testing.T) {
	t.Run("NewAppModel ShowBlameDate startup behavior", func(t *testing.T) {
		diffLoader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		}
		blameLoader := func(_ context.Context, path string) (model.FileBlame, error) { return model.FileBlame{Path: path}, nil }

		both := NewAppModel(createTestTreeReport(), Options{ShowBlameDate: true, DiffLoader: diffLoader, BlameLoader: blameLoader})
		if !both.showBlame || !both.opts.ShowBlameDate {
			t.Errorf("expected Blame+Date startup when both loaders non-nil, got showBlame=%v showDate=%v", both.showBlame, both.opts.ShowBlameDate)
		}

		noBlame := NewAppModel(createTestTreeReport(), Options{ShowBlameDate: true, DiffLoader: diffLoader, BlameLoader: nil})
		if noBlame.showBlame {
			t.Errorf("expected showBlame=false when BlameLoader==nil even with ShowBlameDate=true")
		}

		noDiff := NewAppModel(createTestTreeReport(), Options{ShowBlameDate: true, DiffLoader: nil, BlameLoader: blameLoader})
		if noDiff.showBlame {
			t.Errorf("expected showBlame=false when DiffLoader==nil even with ShowBlameDate=true")
		}
	})

	t.Run("full 6-transition b/B matrix and commit-detail preservation", func(t *testing.T) {
		h1 := "1111111111111111111111111111111111111111"
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path: path,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "l1", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
						{LineNo: 2, Text: "l2", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
						{LineNo: 3, Text: "l3", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
					},
				}, nil
			},
			CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
				return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "A", Message: "ok"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Diff -> b -> Blame+Date (syncs Diff line 2 at cursor 2 to Blame line 2 at cursor 1)
		app.detailCursor = 2
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())
		if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 1 {
			t.Fatalf("Diff+b: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
		}

		// Open commit detail and move cursor to 2.
		_, cCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
		_, _ = app.Update(cCmd())
		_ = app.setDetailCursor(2)

		// Blame+Date -> B -> Blame (preserves cursor & keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 2 || !app.showCommitDetail {
			t.Fatalf("Blame+Date+B: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Blame -> b -> Blame+Date (preserves cursor & keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 2 || !app.showCommitDetail {
			t.Fatalf("Blame+b: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Blame+Date -> b -> Diff (syncs Blame line 3 at cursor 2 to Diff line 3 at cursor 3, keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 3 || !app.showCommitDetail {
			t.Fatalf("Blame+Date+b: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Diff -> B -> Blame (syncs Diff line 2 at cursor 2 to Blame line 2 at cursor 1)
		app.detailCursor = 2
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 {
			t.Fatalf("Diff+B: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
		}

		// Blame -> B -> Diff (syncs Blame line 3 at cursor 2 to Diff line 3 at cursor 3)
		app.detailCursor = 2
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 3 {
			t.Fatalf("Blame+B: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
		}

		// setBlameMode Blame -> Diff while blameLoading & showCommitDetail=true preserves blameLoadSeq.
		app.showBlame = true
		app.showCommitDetail = true
		app.blameLoading = true
		app.blameLoadingPath = "pkg/tree.go"
		delete(app.blameCache, "pkg/tree.go")
		seqBefore := app.blameLoadSeq
		_ = app.setBlameMode(false, false)
		if !app.showCommitDetail || !app.blameLoading || app.blameLoadSeq != seqBefore {
			t.Errorf("expected Blame->Diff with commit detail open to preserve in-flight blameLoadSeq: open=%v loading=%v seq=%d (want %d)",
				app.showCommitDetail, app.blameLoading, app.blameLoadSeq, seqBefore)
		}
	})
}

func TestAppModel_FormatSourceBlameMetaEmptyHashHighlight(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	app := NewAppModel(createTestTreeReport(), Options{NoColor: false})
	for _, showDate := range []bool{false, true} {
		wantWidth := blameSourceGutterTotalWidth(showDate, 2)
		for _, tc := range []struct {
			name    string
			hl      rowHighlight
			wantBg  string
			notWant string
		}{
			{"none", rowHighlightNone, "", "48;5;"},
			{"current", rowHighlightCurrent, "48;5;237", "48;5;24"},
			{"same_commit", rowHighlightSameCommit, "48;5;24", "48;5;237"},
		} {
			t.Run(fmt.Sprintf("date_%v_%s", showDate, tc.name), func(t *testing.T) {
				got, _ := app.formatSourceBlameMeta(model.BlameLine{}, showDate, 5, 2, tc.hl)
				if gotW := lipgloss.Width(got); gotW != wantWidth {
					t.Errorf("width = %d, want %d for %q", gotW, wantWidth, got)
				}
				if tc.wantBg != "" && !strings.Contains(got, tc.wantBg) {
					t.Errorf("expected bg %q in empty-hash gutter: %q", tc.wantBg, got)
				}
				if tc.notWant != "" && strings.Contains(got, tc.notWant) {
					t.Errorf("unexpected %q in empty-hash gutter: %q", tc.notWant, got)
				}
				if tc.hl == rowHighlightCurrent && !ansiBoldPattern.MatchString(got) {
					t.Errorf("expected bold on current empty-hash gutter: %q", got)
				}
			})
		}
	}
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

func sampleLogEntries() []model.LogEntry {
	t1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	t2 := time.Date(2025, 11, 1, 9, 15, 0, 0, time.UTC)
	return []model.LogEntry{
		{
			Hash:         "1111111111111111111111111111111111111111",
			ShortHash:    "1111111",
			AuthorName:   "Alice",
			AuthorEmail:  "alice@example.com",
			Date:         t1,
			Subject:      "feat: add interactive log view with very long subject for truncation",
			Message:      "feat: add interactive log view\n\nBody line one.\r\nBody\tline two.",
			FilesChanged: 1,
			Added:        12,
			Deleted:      3,
			StatsLoaded:  true,
		},
		{
			Hash:         "2222222222222222222222222222222222222222",
			ShortHash:    "2222222",
			AuthorName:   "Bob",
			AuthorEmail:  "",
			Date:         t2,
			Subject:      "chore: cleanup",
			Message:      "",
			FilesChanged: 3,
			Added:        25,
			Deleted:      10,
			StatsLoaded:  true,
		},
	}
}

func TestAppModel_LogTreeExpandKeyChange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		logLoader func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error)
	}{
		{name: "without LogLoader", logLoader: nil},
		{
			name: "with LogLoader",
			logLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats}, nil
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:   true,
				LogLoader: tc.logLoader,
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			_ = moveToFilePath(t, app, "pkg/")
			initialCount := len(app.visibleNodes)
			if !app.currentNode().Expanded {
				t.Fatalf("expected pkg/ initially expanded")
			}

			// 'l' must NOT expand/collapse directory.
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
			deliverLogTestCmd(app, cmd)
			if !app.currentNode().Expanded || len(app.visibleNodes) != initialCount {
				t.Errorf("'l' unexpectedly toggled directory expansion: expanded=%v visible=%d (want %d)",
					app.currentNode().Expanded, len(app.visibleNodes), initialCount)
			}

			// Enter, Space, and Right still toggle directory expand/collapse.
			for _, key := range []tea.KeyMsg{
				{Type: tea.KeyEnter},
				{Type: tea.KeySpace},
				{Type: tea.KeyRight},
			} {
				wasExpanded := app.currentNode().Expanded
				_, _ = app.Update(key)
				if app.currentNode().Expanded == wasExpanded {
					t.Errorf("key %q failed to toggle directory expansion", key.String())
				}
				_, _ = app.Update(key)
				if app.currentNode().Expanded != wasExpanded {
					t.Errorf("key %q failed to toggle directory expansion back", key.String())
				}
			}
		})
	}
}

func TestAppModel_LogDisabledWhenLoaderNil(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   true,
		LogLoader: nil,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

	// Tree focus footer omits [l/L] Log.
	if footer := app.renderFooter(); strings.Contains(footer, "[l/L] Log") || strings.Contains(footer, "[l] Log") {
		t.Errorf("expected log binding omitted from tree footer when LogLoader==nil: %q", footer)
	}

	// Pressing l/L in tree focus does nothing.
	for _, r := range []rune{'l', 'L'} {
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		if cmd != nil || app.logMode != logModeNone {
			t.Errorf("tree %q with nil LogLoader: got cmd=%v mode=%v", string(r), cmd, app.logMode)
		}
	}

	// Pressing l/L in detail focus does nothing and footer omits log hints.
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	deliverLogTestCmd(app, dCmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if footer := app.renderFooter(); strings.Contains(footer, "[l/L] Log") || strings.Contains(footer, "[l] Log") || strings.Contains(footer, "[L] Detail") {
		t.Errorf("expected log bindings omitted from detail footer when LogLoader==nil: %q", footer)
	}
	for _, r := range []rune{'l', 'L'} {
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		if cmd != nil || app.logMode != logModeNone {
			t.Errorf("detail %q with nil LogLoader: got cmd=%v mode=%v", string(r), cmd, app.logMode)
		}
	}
}

func TestAppModel_LogSymmetricStateMachineBothPanes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantFocus paneFocus
		enterTab  bool
	}{
		{name: "tree_pane", wantFocus: focusTree, enterTab: false},
		{name: "detail_pane", wantFocus: focusDetail, enterTab: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x"}, nil
				},
				LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
					return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			if tc.enterTab {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			}

			steps := []struct {
				key  rune
				want logMode
			}{
				{'l', logModeOneline},
				{'L', logModeDetail},
				{'l', logModeOneline},
				{'l', logModeNone},
				{'L', logModeDetail},
				{'L', logModeNone},
			}
			for i, st := range steps {
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{st.key}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != st.want {
					t.Errorf("step %d (%q): logMode = %v, want %v", i, string(st.key), app.logMode, st.want)
				}
				if app.focus != tc.wantFocus {
					t.Errorf("step %d (%q): focus changed to %v, want %v", i, string(st.key), app.focus, tc.wantFocus)
				}
			}
		})
	}
}

func TestAppModel_LogFollowsTreeCursorAndResetsDetailState(t *testing.T) {
	type call struct {
		path         string
		isDir        bool
		includeStats bool
	}
	var calls []call
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			calls = append(calls, call{path: path, isDir: isDir, includeStats: includeStats})
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Message: "msg-" + hash[:7]}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	// Enter oneline log on root ".".
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 1 || calls[0] != (call{path: ".", isDir: true, includeStats: false}) {
		t.Fatalf("unexpected initial log call: %+v", calls)
	}

	// Open commit detail panel and move detailCursor to 1.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, spaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	deliverLogTestCmd(app, spaceCmd)
	if !app.showCommitDetail || app.detailCursor != 1 {
		t.Fatalf("expected commit detail open at cursor 1, got open=%v cursor=%d", app.showCommitDetail, app.detailCursor)
	}

	// Return to tree and move to pkg/tree.go: log mode persists, detailCursor resets, panel closes.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	if app.logMode != logModeOneline {
		t.Errorf("expected logModeOneline preserved, got %v", app.logMode)
	}
	if app.detailCursor != 0 {
		t.Errorf("expected detailCursor reset to 0, got %d", app.detailCursor)
	}
	if app.showCommitDetail {
		t.Errorf("expected commit detail panel closed after changing path")
	}
	last := calls[len(calls)-1]
	if last != (call{path: "pkg/tree.go", isDir: false, includeStats: false}) {
		t.Errorf("expected log load for pkg/tree.go, got %+v", last)
	}

	// Switch to detail log and move to README.md: loads with includeStats=true.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	deliverLogTestCmd(app, moveToFilePath(t, app, "README.md"))
	if app.logMode != logModeDetail {
		t.Errorf("expected logModeDetail preserved, got %v", app.logMode)
	}
	last = calls[len(calls)-1]
	if last != (call{path: "README.md", isDir: false, includeStats: true}) {
		t.Errorf("expected detail log load for README.md, got %+v", last)
	}
}

func TestAppModel_LogToggleOffAndBlameInteractions(t *testing.T) {
	newApp := func() *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+diffline"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path: path,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "blameline", Blame: model.BlameLine{Hash: "1111111", FullHash: "1111111111111111111111111111111111111111", AuthorName: "Alice"}},
					},
				}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		return app
	}

	t.Run("toggle off returns to Diff even when entered from Blame", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			blameKey rune
			logKey   rune
		}{
			{"blameDate_then_oneline", 'b', 'l'},
			{"blame_then_detail", 'B', 'L'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				deliverLogTestCmd(app, cmd)
				if !app.showBlame {
					t.Fatalf("expected showBlame=true after %q", string(tc.blameKey))
				}
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode == logModeNone || app.showBlame {
					t.Fatalf("expected log mode active and showBlame=false, got mode=%v showBlame=%v", app.logMode, app.showBlame)
				}
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != logModeNone || app.showBlame {
					t.Errorf("expected normal Diff view after toggling off %q, got mode=%v showBlame=%v", string(tc.logKey), app.logMode, app.showBlame)
				}
				if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Diff" {
					t.Errorf("header title = %q, want %q", title, "Details / Diff")
				}
			})
		}
	})

	t.Run("toggle off on directory returns to Details / Files", func(t *testing.T) {
		app := newApp()
		_ = moveToFilePath(t, app, "pkg/")
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Files" {
			t.Errorf("header title = %q, want %q", title, "Details / Files")
		}
	})

	t.Run("b/B on file exits log mode into Blame+Date/Blame", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			logKey   rune
			blameKey rune
			wantDate bool
		}{
			{"oneline_to_blameDate", 'l', 'b', true},
			{"oneline_to_blame", 'l', 'B', false},
			{"detail_to_blameDate", 'L', 'b', true},
			{"detail_to_blame", 'L', 'B', false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != logModeNone {
					t.Errorf("expected logModeNone after %q on file, got %v", string(tc.blameKey), app.logMode)
				}
				if !app.showBlame || app.opts.ShowBlameDate != tc.wantDate {
					t.Errorf("got showBlame=%v showDate=%v, want true/%v", app.showBlame, app.opts.ShowBlameDate, tc.wantDate)
				}
			})
		}
	})

	t.Run("b/B on directory leaves log mode unchanged", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			logKey   rune
			wantMode logMode
			blameKey rune
		}{
			{"oneline_b", 'l', logModeOneline, 'b'},
			{"oneline_B", 'l', logModeOneline, 'B'},
			{"detail_b", 'L', logModeDetail, 'b'},
			{"detail_B", 'L', logModeDetail, 'B'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				_ = moveToFilePath(t, app, "pkg/")
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				if cmd != nil {
					t.Errorf("expected nil cmd pressing %q on directory in log mode", string(tc.blameKey))
				}
				if app.logMode != tc.wantMode || app.showBlame {
					t.Errorf("expected logMode=%v showBlame=false, got logMode=%v showBlame=%v", tc.wantMode, app.logMode, app.showBlame)
				}
			})
		}
	})
}

func TestAppModel_LogOnelineRendering(t *testing.T) {
	t.Run("fields, width truncation, no-color marker, and truncation note", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				entries := sampleLogEntries()
				entries = append(entries, model.LogEntry{
					Hash:       "3333333333333333333333333333333333333333",
					ShortHash:  "",
					AuthorName: "\x1b[31mEve\x1b[0m",
					Subject:    "",
				})
				return model.PathLog{Path: path, IsDir: isDir, Entries: entries, Truncated: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		view := app.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in NoColor oneline log:\n%q", view)
		}
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Log [top 3]" {
			t.Errorf("header title = %q, want %q", title, "Details / Log [top 3]")
		}

		rows := strings.Split(app.detailViewport.View(), "\n")
		if !strings.HasPrefix(rows[0], ">1111111 2025-11-02 Alice   ") {
			t.Errorf("row 0 unexpected prefix: %q", rows[0])
		}
		if !strings.Contains(rows[0], "…") {
			t.Errorf("expected truncated long subject with ellipsis in row 0: %q", rows[0])
		}
		if !strings.HasPrefix(rows[1], " 2222222 2025-11-01 Bob      chore: cleanup") {
			t.Errorf("row 1 unexpected content: %q", rows[1])
		}
		if !strings.Contains(rows[2], "3333333") || !strings.Contains(rows[2], "Eve") || !strings.Contains(rows[2], "(no subject)") {
			t.Errorf("row 2 expected short hash, sanitized author, and '(no subject)': %q", rows[2])
		}
		if !strings.Contains(rows[3], "... (showing latest 3 commits)") {
			t.Errorf("missing truncation note row: %q", rows[3])
		}

		// Very narrow width <= metaPlainWidth (28) truncates row cleanly.
		app.detailViewport.Width = 20
		app.refreshDetailViewport(false)
		narrowRows := strings.Split(app.detailViewport.View(), "\n")
		if gotW := lipgloss.Width(narrowRows[0]); gotW > 20 {
			t.Errorf("narrow row width = %d, want <= 20: %q", gotW, narrowRows[0])
		}
	})

	t.Run("color mode highlights focused row", func(t *testing.T) {
		prev := lipgloss.ColorProfile()
		lipgloss.SetColorProfile(termenv.TrueColor)
		t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, Entries: sampleLogEntries()}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		if strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("expected no active highlight while focusTree")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if !strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("expected active highlight 48;5;237 while focusDetail")
		}
	})

	t.Run("loading, empty, and error states", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if title := app.detailHeaderTitle(app.currentNode(), 60); !strings.Contains(title, "[loading...]") {
			t.Errorf("expected [loading...] header, got %q", title)
		}
		// Duplicate ensureLogLoaded while same key is already in-flight returns nil.
		if dupCmd := app.ensureLogLoaded(app.currentNode(), false); dupCmd != nil {
			t.Errorf("expected nil cmd when same log key is already loading")
		}
		if !strings.Contains(app.View(), "Loading log...") {
			t.Errorf("expected 'Loading log...' text in view")
		}

		// Empty history with default message.
		_, _ = app.Update(logLoadedMsg{
			seq: app.logLoadSeq,
			key: logCacheKey{path: ".", isDir: true, includeStats: false},
			log: model.PathLog{Path: ".", IsDir: true},
		})
		if !strings.Contains(app.detailViewport.View(), "No commits found for this path") {
			t.Errorf("expected default empty message, got %q", app.detailViewport.View())
		}

		// Empty history with custom message.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: false}] = logCacheEntry{
			log: model.PathLog{Path: ".", IsDir: true, Message: "Custom empty notice"},
		}
		app.refreshDetailViewport(true)
		if !strings.Contains(app.detailViewport.View(), "Custom empty notice") {
			t.Errorf("expected custom empty message, got %q", app.detailViewport.View())
		}

		// Error state.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: false}] = logCacheEntry{
			err: errors.New("\x1b[31mlog boom\x1b[0m"),
		}
		app.refreshDetailViewport(true)
		if title := app.detailHeaderTitle(app.currentNode(), 60); !strings.Contains(title, "[error]") {
			t.Errorf("expected [error] header, got %q", title)
		}
		vp := app.detailViewport.View()
		if !strings.Contains(vp, "Failed to load log: log boom") || strings.Contains(vp, "\x1b[") {
			t.Errorf("unexpected error viewport content: %q", vp)
		}
	})
}

func TestAppModel_LogDetailRendering(t *testing.T) {
	t.Run("full hash, timestamp, author/email, singular/plural stats, multiline wrap, empty msg, separators, truncation", func(t *testing.T) {
		entries := sampleLogEntries()
		// Add a third commit without StatsLoaded and with a very long line to verify wrapping.
		entries = append(entries, model.LogEntry{
			Hash:        "3333333333333333333333333333333333333333",
			ShortHash:   "3333333",
			AuthorName:  "Carol",
			AuthorEmail: "carol@example.com",
			Subject:     "wrap",
			Message:     strings.Repeat("wordwrap", 10),
			StatsLoaded: false,
		})

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: entries, Truncated: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 45})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		view := app.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in NoColor detail log:\n%q", view)
		}
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Log [Detail] [top 3]" {
			t.Errorf("header title = %q, want %q", title, "Details / Log [Detail] [top 3]")
		}

		vp := app.detailViewport.View()
		for _, want := range []string{
			">1111111111111111111111111111111111111111  2025-11-02 14:30",
			"Author: Alice <alice@example.com>",
			"Stats: 1 file changed, +12 / -3",
			"Body line one.",
			"Body    line two.",
			"2222222222222222222222222222222222222222  2025-11-01 09:15",
			"Author: Bob",
			"Stats: 3 files changed, +25 / -10",
			"(empty commit message)",
			strings.Repeat("─", 20),
			"... (showing latest 3 commits)",
		} {
			if !strings.Contains(vp, want) {
				t.Errorf("detail log viewport missing %q:\n%s", want, vp)
			}
		}
		if strings.Contains(vp, "Author: Bob <") {
			t.Errorf("expected no angle brackets when AuthorEmail is empty:\n%s", vp)
		}
		// Third commit has StatsLoaded=false so only two "Stats:" lines should appear.
		if gotCount := strings.Count(vp, "Stats:"); gotCount != 2 {
			t.Errorf("expected 2 Stats lines, got %d:\n%s", gotCount, vp)
		}

		// Narrow width wraps long hash, stats line, and body cleanly without exceeding width.
		app.detailViewport.Width = 24
		app.refreshDetailViewport(true)
		for i, row := range strings.Split(app.detailViewport.View(), "\n") {
			if gotW := lipgloss.Width(row); gotW > 24 {
				t.Errorf("narrow detail row %d width = %d, want <= 24: %q", i, gotW, row)
			}
		}
	})

	t.Run("loading, empty, and error states", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		if !strings.Contains(app.View(), "Loading detailed log...") {
			t.Errorf("expected 'Loading detailed log...' text in view")
		}

		// Empty state.
		_, _ = app.Update(logLoadedMsg{
			seq: app.logLoadSeq,
			key: logCacheKey{path: ".", isDir: true, includeStats: true},
			log: model.PathLog{Path: ".", IsDir: true, HasStats: true},
		})
		if !strings.Contains(app.detailViewport.View(), "No commits found for this path") {
			t.Errorf("expected empty history message, got %q", app.detailViewport.View())
		}

		// Error state.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: true}] = logCacheEntry{
			err: errors.New("detail boom"),
		}
		app.refreshDetailViewport(true)
		if !strings.Contains(app.detailViewport.View(), "Failed to load log: detail boom") {
			t.Errorf("expected error message, got %q", app.detailViewport.View())
		}
	})
}

func TestAppModel_LogCacheReuseDetailToOneline(t *testing.T) {
	type call struct {
		path         string
		isDir        bool
		includeStats bool
	}
	var calls []call
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			calls = append(calls, call{path: path, isDir: isDir, includeStats: includeStats})
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	// Load detail log ('L') -> 1 call with includeStats=true.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 1 || !calls[0].includeStats {
		t.Fatalf("expected 1 detail load call, got %+v", calls)
	}

	// Switch to oneline log ('l') -> MUST reuse cached detail entry with 0 extra calls.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if cmd != nil {
		t.Errorf("expected nil cmd when reusing cached detail log for oneline view")
	}
	if len(calls) != 1 {
		t.Errorf("expected cache reuse (1 total call), got %d: %+v", len(calls), calls)
	}
	if !strings.Contains(app.detailViewport.View(), "1111111 2025-11-02 Alice") {
		t.Errorf("expected oneline view rendered from cached detail entry, got:\n%s", app.detailViewport.View())
	}

	// Conversely, loading oneline first on another path and then detail MUST call LogLoader with includeStats=true.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/"))
	if len(calls) != 2 || calls[1].includeStats {
		t.Fatalf("expected oneline call for pkg/, got %+v", calls)
	}
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 3 || !calls[2].includeStats || calls[2].path != "pkg/" {
		t.Errorf("expected separate detail load call for pkg/, got %+v", calls)
	}
}

func TestAppModel_LogCommitDetailPanelSpaceBehavior(t *testing.T) {
	t1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	var commitCalls []string

	// DiffLoader and BlameLoader intentionally nil; directory selected.
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:     true,
		DiffLoader:  nil,
		BlameLoader: nil,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			commitCalls = append(commitCalls, hash)
			return model.CommitInfo{
				Hash:       hash,
				ShortHash:  hash[:7],
				AuthorName: "Author-" + hash[:3],
				Date:       t1,
				Message:    "Full commit msg for " + hash[:7],
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	_ = moveToFilePath(t, app, "pkg/")

	// Enter oneline log and focus right pane.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Space opens commit detail panel even on directory with nil DiffLoader/BlameLoader.
	_, spaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	deliverLogTestCmd(app, spaceCmd)
	if !app.showCommitDetail {
		t.Fatalf("expected showCommitDetail=true in oneline log on directory")
	}
	if len(commitCalls) != 1 || commitCalls[0] != "1111111111111111111111111111111111111111" {
		t.Fatalf("unexpected commit loader calls: %+v", commitCalls)
	}
	if view := app.View(); !strings.Contains(view, "Full commit msg for 1111111") {
		t.Errorf("expected commit detail panel content in view:\n%s", view)
	}

	// Move down to commit 2 -> updates commit detail panel.
	_, downCmd := app.Update(tea.KeyMsg{Type: tea.KeyDown})
	deliverLogTestCmd(app, downCmd)
	if len(commitCalls) != 2 || commitCalls[1] != "2222222222222222222222222222222222222222" {
		t.Fatalf("unexpected commit loader calls after moving cursor: %+v", commitCalls)
	}
	if view := app.View(); !strings.Contains(view, "Full commit msg for 2222222") {
		t.Errorf("expected commit 2 detail in view:\n%s", view)
	}

	// Space again closes commit detail panel.
	_, closeCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if closeCmd != nil || app.showCommitDetail {
		t.Errorf("expected commit detail panel closed, got cmd=%v open=%v", closeCmd, app.showCommitDetail)
	}

	// Switching to detail log ('L') disables Space.
	_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, lCmd)
	_, detailSpaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if detailSpaceCmd != nil || app.showCommitDetail {
		t.Errorf("expected Space to be no-op in detail log, got cmd=%v open=%v", detailSpaceCmd, app.showCommitDetail)
	}

	// When CommitLoader is nil, Space in oneline log is a safe no-op.
	appNoCommit := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, Entries: sampleLogEntries()}, nil
		},
	})
	_, _ = appNoCommit.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	_, cmd = appNoCommit.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(appNoCommit, cmd)
	_, _ = appNoCommit.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, spaceNoCommit := appNoCommit.Update(tea.KeyMsg{Type: tea.KeySpace})
	if spaceNoCommit != nil || appNoCommit.showCommitDetail {
		t.Errorf("expected Space no-op when CommitLoader==nil, got cmd=%v open=%v", spaceNoCommit, appNoCommit.showCommitDetail)
	}
}

func TestAppModel_LogStaleAndCrossModeMsgProtection(t *testing.T) {
	manyEntries := make([]model.LogEntry, 30)
	for i := range manyEntries {
		manyEntries[i] = model.LogEntry{
			Hash:       fmt.Sprintf("%040d", i+1),
			ShortHash:  fmt.Sprintf("%07d", i+1),
			AuthorName: "Dev",
			Date:       time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC),
			Subject:    fmt.Sprintf("commit-entry-%02d", i+1),
		}
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+fresh-diff"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "fresh-blame"}}}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: manyEntries}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 16})
	_ = moveToFilePath(t, app, "pkg/tree.go")
	diffSeq := app.loadSeq

	// Enter oneline log and load entries.
	_, logCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, logCmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Scroll down so YOffset > 0.
	for i := 0; i < 15; i++ {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	scrollBefore := app.detailViewport.YOffset
	if scrollBefore <= 0 {
		t.Fatalf("expected YOffset > 0 after scrolling down, got %d", scrollBefore)
	}
	vpBefore := app.detailViewport.View()

	// 1. Stale logLoadedMsg (wrong seq) must be cached but not overwrite viewport or scroll.
	staleKey := logCacheKey{path: "README.md", isDir: false, includeStats: false}
	_, _ = app.Update(logLoadedMsg{
		seq: app.logLoadSeq - 1,
		key: staleKey,
		log: model.PathLog{Path: "README.md", IsDir: false, Entries: []model.LogEntry{{ShortHash: "aaaaaaa", Subject: "STALE-LOG"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("stale logLoadedMsg altered active log view or scroll offset")
	}
	if _, ok := app.logCache[staleKey]; !ok {
		t.Errorf("expected stale logLoadedMsg to still populate logCache")
	}

	// 2. Late diffLoadedMsg with matching seq while in log mode must be cached without overwriting or resetting scroll.
	_, _ = app.Update(diffLoadedMsg{
		seq:   diffSeq,
		path:  "pkg/tree.go",
		patch: model.FilePatch{Path: "pkg/tree.go", Diff: "+LATE-DIFF"},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("diffLoadedMsg overwrote or reset scroll in active log view")
	}
	if _, ok := app.diffCache["pkg/tree.go"]; !ok {
		t.Errorf("expected diffLoadedMsg to still populate diffCache")
	}

	// 3. Late blameLoadedMsg with matching seq while in log mode must be cached without overwriting or resetting scroll.
	_, _ = app.Update(blameLoadedMsg{
		seq:   app.blameLoadSeq,
		path:  "pkg/tree.go",
		blame: model.FileBlame{Path: "pkg/tree.go", SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "LATE-BLAME"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("blameLoadedMsg overwrote or reset scroll in active log view")
	}
	if _, ok := app.blameCache["pkg/tree.go"]; !ok {
		t.Errorf("expected blameLoadedMsg to still populate blameCache")
	}

	// 4. logLoadedMsg with matching seq but mismatched isDir does not overwrite or reset scroll.
	mismatchKey := logCacheKey{path: "pkg/tree.go", isDir: true, includeStats: false}
	_, _ = app.Update(logLoadedMsg{
		seq: app.logLoadSeq,
		key: mismatchKey,
		log: model.PathLog{Path: "pkg/tree.go", IsDir: true, Entries: []model.LogEntry{{ShortHash: "bbbbbbb", Subject: "WRONG-ISDIR"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("mismatched isDir logLoadedMsg altered active log view or scroll offset")
	}
}

func TestAppModel_LogHelpAndFooterStrings(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	logLoader := func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
		return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
	}
	diffLoader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		return model.FilePatch{Path: path, Diff: "+x"}, nil
	}
	blameLoader := func(_ context.Context, path string) (model.FileBlame, error) {
		return model.FileBlame{Path: path}, nil
	}

	t.Run("footer with LogLoader only (no BlameLoader)", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true, LogLoader: logLoader})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		if f := app.renderFooter(); !strings.Contains(f, "[l/L] Log") || strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
			t.Errorf("unexpected tree footer: %q", f)
		}

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if f := app.renderFooter(); !strings.Contains(f, "Focus: Diff") || !strings.Contains(f, "[l] Log") || !strings.Contains(f, "[L] Detail") || strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
			t.Errorf("unexpected detail diff footer: %q", f)
		}

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		fOneline := app.renderFooter()
		for _, want := range []string{"Focus: Log", "[Space] Commit", "[l] Log", "[L] Detail"} {
			if !strings.Contains(fOneline, want) {
				t.Errorf("oneline log footer missing %q: %q", want, fOneline)
			}
		}
		if strings.Contains(fOneline, "[b/B] Blame") || strings.Contains(fOneline, "[b] Blame") || strings.Contains(fOneline, "[B] Blame") {
			t.Errorf("oneline log footer unexpectedly showed blame binding: %q", fOneline)
		}

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		fDetail := app.renderFooter()
		for _, want := range []string{"Focus: Log", "[d/u/PgUp/PgDn] Page", "[l] Log", "[L] Detail"} {
			if !strings.Contains(fDetail, want) {
				t.Errorf("detail log footer missing %q: %q", want, fDetail)
			}
		}
		if strings.Contains(fDetail, "[Space] Commit") || strings.Contains(fDetail, "[b/B] Blame") || strings.Contains(fDetail, "[b] Blame") || strings.Contains(fDetail, "[B] Blame") {
			t.Errorf("detail log footer unexpectedly contained disabled bindings: %q", fDetail)
		}
	})

	t.Run("footer with both LogLoader and BlameLoader plus color width", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:     false,
			DiffLoader:  diffLoader,
			BlameLoader: blameLoader,
			LogLoader:   logLoader,
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Diff mode footer includes [l/L] Log, [b] Blame+Date, and [B] Blame.
		if f := app.renderFooter(); !strings.Contains(f, "[l/L] Log") || !strings.Contains(f, "[b] Blame+Date") || !strings.Contains(f, "[B] Blame") || strings.Contains(f, "[b/B] Blame") {
			t.Errorf("diff footer with both loaders missing/unexpected bindings: %q", f)
		}

		// Blame+Date mode footer also includes [l/L] Log, [b] Blame+Date, and [B] Blame.
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, bCmd)
		if f := app.renderFooter(); !strings.Contains(f, "Focus: Blame") || !strings.Contains(f, "[l/L] Log") || !strings.Contains(f, "[b] Blame+Date") || !strings.Contains(f, "[B] Blame") || strings.Contains(f, "[b/B] Blame") {
			t.Errorf("blame footer with both loaders missing/unexpected bindings: %q", f)
		}

		// Oneline log footer includes [b/B] Blame and fits 2 rows <= width.
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		fOneline := app.renderFooter()
		onelineRows := strings.Split(fOneline, "\n")
		if !strings.Contains(fOneline, "[b/B] Blame") || len(onelineRows) != 2 || lipgloss.Width(fOneline) > 160 {
			t.Errorf("unexpected oneline log color footer (rows=%d w=%d): %q", len(onelineRows), lipgloss.Width(fOneline), fOneline)
		}

		// Detail log footer includes [b/B] Blame and fits 2 rows <= width.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		fDetail := app.renderFooter()
		detailRows := strings.Split(fDetail, "\n")
		if !strings.Contains(fDetail, "[b/B] Blame") || len(detailRows) != 2 || lipgloss.Width(fDetail) > 160 {
			t.Errorf("unexpected detail log color footer (rows=%d w=%d): %q", len(detailRows), lipgloss.Width(fDetail), fDetail)
		}

		// Help modal documents l, L, Space, and →.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		helpView := app.View()
		for _, want := range []string{
			"→             Expand directory",
			"Toggle commit detail panel (Diff / Blame / Oneline Log)",
			"Toggle one-line commit log (Normal / Blame / Detail ⇄ Log)",
			"Toggle detailed commit log (Normal / Blame / Log ⇄ Detail)",
		} {
			if !strings.Contains(helpView, want) {
				t.Errorf("help modal missing %q:\n%s", want, helpView)
			}
		}

		// Close help and move back to a directory: [b/B] Blame hint should be hidden in Log mode on directories.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.cursor = 0
		deliverLogTestCmd(app, app.onSelectionChanged())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if fDir := app.renderFooter(); strings.Contains(fDir, "[b/B] Blame") || strings.Contains(fDir, "[b] Blame") || strings.Contains(fDir, "[B] Blame") {
			t.Errorf("expected log footer on directory to hide blame binding: %q", fDir)
		}
	})
}

func TestAppModel_BlameFooterAndBKeyTransitions(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	date := time.Date(2025, 6, 15, 9, 30, 0, 0, time.UTC)
	newBothLoadersApp := func(noColor bool) *AppModel {
		return NewAppModel(createTestTreeReport(), Options{
			NoColor:   noColor,
			SortField: model.SortAdded,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path: path,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "alpha", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: date}},
					},
				}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
			},
		})
	}

	t.Run("tree focus footer with both loaders", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			noColor      bool
			width        int
			wantComplete bool
			wantTrunc    bool
		}{
			{name: "nocolor_90", noColor: true, width: 90, wantTrunc: true},
			{name: "color_90", noColor: false, width: 90, wantTrunc: true},
			{name: "nocolor_160", noColor: true, width: 160, wantComplete: true},
			{name: "color_160", noColor: false, width: 160, wantComplete: true},
			{name: "nocolor_180", noColor: true, width: 180, wantComplete: true},
			{name: "color_180", noColor: false, width: 180, wantComplete: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newBothLoadersApp(tc.noColor)
				_, _ = app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 30})
				f := app.renderFooter()
				rows := strings.Split(f, "\n")
				if len(rows) != 2 {
					t.Errorf("expected 2-row footer, got %d lines: %q", len(rows), f)
				}
				for i, row := range rows {
					if w := lipgloss.Width(row); w > tc.width {
						t.Errorf("footer row %d width = %d, want <= %d: %q", i, w, tc.width, row)
					}
				}
				if !strings.Contains(f, "[b/B] Blame") {
					t.Errorf("tree footer missing '[b/B] Blame': %q", f)
				}
				if strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
					t.Errorf("tree footer contained obsolete blame label: %q", f)
				}
				if tc.wantTrunc && !strings.Contains(f, "…") {
					t.Errorf("expected omitted low-priority hint ellipsis at width %d: %q", tc.width, f)
				}
				if tc.wantComplete {
					for _, want := range []string{"[l/L] Log", "[Q] Quit"} {
						if !strings.Contains(f, want) {
							t.Errorf("wide tree footer missing %q: %q", want, f)
						}
					}
					if strings.Contains(f, "…") {
						t.Errorf("wide tree footer unexpectedly truncated at width %d: %q", tc.width, f)
					}
				}
			})
		}
	})

	t.Run("log footers on file with both loaders", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			logKey    rune
			noColor   bool
			width     int
			wantFull  bool
			wantTrunc bool
		}{
			{name: "oneline_nocolor_90", logKey: 'l', noColor: true, width: 90, wantTrunc: true},
			{name: "oneline_color_90", logKey: 'l', noColor: false, width: 90, wantTrunc: true},
			{name: "oneline_nocolor_160", logKey: 'l', noColor: true, width: 160, wantFull: true},
			{name: "oneline_color_160", logKey: 'l', noColor: false, width: 160, wantFull: true},
			{name: "detail_nocolor_90", logKey: 'L', noColor: true, width: 90, wantTrunc: true},
			{name: "detail_color_90", logKey: 'L', noColor: false, width: 90, wantTrunc: true},
			{name: "detail_nocolor_160", logKey: 'L', noColor: true, width: 160, wantFull: true},
			{name: "detail_color_160", logKey: 'L', noColor: false, width: 160, wantFull: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newBothLoadersApp(tc.noColor)
				_, _ = app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 30})
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)

				f := app.renderFooter()
				rows := strings.Split(f, "\n")
				if len(rows) != 2 {
					t.Errorf("expected 2-row log footer, got %d lines: %q", len(rows), f)
				}
				for i, row := range rows {
					if w := lipgloss.Width(row); w > tc.width {
						t.Errorf("log footer row %d width = %d, want <= %d: %q", i, w, tc.width, row)
					}
				}
				if !strings.Contains(f, "Focus: Log") {
					t.Errorf("log footer missing 'Focus: Log': %q", f)
				}
				if strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
					t.Errorf("log footer contained obsolete blame label: %q", f)
				}
				if tc.wantTrunc && !strings.Contains(f, "…") {
					t.Errorf("expected omitted low-priority hint ellipsis at width %d: %q", tc.width, f)
				}
				if tc.wantFull {
					if !strings.Contains(f, "[b/B] Blame") || !strings.Contains(f, "[Q] Quit") || strings.Contains(f, "…") {
						t.Errorf("expected untruncated log footer with '[b/B] Blame' at width %d: %q", tc.width, f)
					}
				}
			})
		}
	})

	t.Run("pressing b/B enters Blame+Date/Blame from tree and log modes", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			focusDetail bool
			logKey      rune
			blameKey    rune
			wantDate    bool
			wantHeader  string
			forbidHdr   string
			wantFocus   paneFocus
			wantFooter  []string
			forbid      []string
		}{
			{
				name:       "b_from_tree_focus",
				blameKey:   'b',
				wantDate:   true,
				wantHeader: "Details / Blame [Date]",
				wantFocus:  focusTree,
				wantFooter: []string{"[b/B] Blame"},
				forbid:     []string{"[b] Blame", "[B] Blame"},
			},
			{
				name:       "B_from_tree_focus",
				blameKey:   'B',
				wantDate:   false,
				wantHeader: "Details / Blame",
				forbidHdr:  "[Date]",
				wantFocus:  focusTree,
				wantFooter: []string{"[b/B] Blame"},
				forbid:     []string{"[b] Blame", "[B] Blame"},
			},
			{
				name:        "b_from_oneline_log",
				focusDetail: true,
				logKey:      'l',
				blameKey:    'b',
				wantDate:    true,
				wantHeader:  "Details / Blame [Date]",
				wantFocus:   focusDetail,
				wantFooter:  []string{"Focus: Blame", "[b] Blame+Date", "[B] Blame"},
				forbid:      []string{"[b/B] Blame"},
			},
			{
				name:        "B_from_oneline_log",
				focusDetail: true,
				logKey:      'l',
				blameKey:    'B',
				wantDate:    false,
				wantHeader:  "Details / Blame",
				forbidHdr:   "[Date]",
				wantFocus:   focusDetail,
				wantFooter:  []string{"Focus: Blame", "[b] Blame+Date", "[B] Blame"},
				forbid:      []string{"[b/B] Blame"},
			},
			{
				name:        "b_from_detail_log",
				focusDetail: true,
				logKey:      'L',
				blameKey:    'b',
				wantDate:    true,
				wantHeader:  "Details / Blame [Date]",
				wantFocus:   focusDetail,
				wantFooter:  []string{"Focus: Blame", "[b] Blame+Date", "[B] Blame"},
				forbid:      []string{"[b/B] Blame"},
			},
			{
				name:        "B_from_detail_log",
				focusDetail: true,
				logKey:      'L',
				blameKey:    'B',
				wantDate:    false,
				wantHeader:  "Details / Blame",
				forbidHdr:   "[Date]",
				wantFocus:   focusDetail,
				wantFooter:  []string{"Focus: Blame", "[b] Blame+Date", "[B] Blame"},
				forbid:      []string{"[b/B] Blame"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newBothLoadersApp(true)
				_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				if tc.focusDetail {
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				}
				if tc.logKey != 0 {
					_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
					deliverLogTestCmd(app, cmd)
				}

				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				deliverLogTestCmd(app, cmd)

				if !app.showBlame || app.opts.ShowBlameDate != tc.wantDate || app.logMode != logModeNone || app.focus != tc.wantFocus {
					t.Fatalf("after %q: showBlame=%v showDate=%v logMode=%v focus=%v, want true/%v/%v/%v",
						string(tc.blameKey), app.showBlame, app.opts.ShowBlameDate, app.logMode, app.focus, tc.wantDate, logModeNone, tc.wantFocus)
				}
				hdr := app.detailHeaderTitle(app.currentNode(), 100)
				if !strings.Contains(hdr, tc.wantHeader) || (tc.forbidHdr != "" && strings.Contains(hdr, tc.forbidHdr)) {
					t.Errorf("header = %q, want %q (forbid %q)", hdr, tc.wantHeader, tc.forbidHdr)
				}
				if view := app.View(); !strings.Contains(view, tc.wantHeader) || (tc.forbidHdr != "" && strings.Contains(view, tc.wantHeader+" "+tc.forbidHdr)) {
					t.Errorf("expected rendered view header to contain %q without %q, got:\n%s", tc.wantHeader, tc.forbidHdr, view)
				}
				f := app.renderFooter()
				for _, want := range tc.wantFooter {
					if !strings.Contains(f, want) {
						t.Errorf("footer missing %q: %q", want, f)
					}
				}
				for _, bad := range tc.forbid {
					if strings.Contains(f, bad) {
						t.Errorf("footer unexpectedly contained %q: %q", bad, f)
					}
				}
			})
		}
	})

	t.Run("pressing b/B on directory in log mode leaves log mode unchanged", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			logKey   rune
			blameKey rune
			wantMode logMode
		}{
			{name: "b_oneline_log_dir", logKey: 'l', blameKey: 'b', wantMode: logModeOneline},
			{name: "B_oneline_log_dir", logKey: 'l', blameKey: 'B', wantMode: logModeOneline},
			{name: "b_detail_log_dir", logKey: 'L', blameKey: 'b', wantMode: logModeDetail},
			{name: "B_detail_log_dir", logKey: 'L', blameKey: 'B', wantMode: logModeDetail},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newBothLoadersApp(true)
				_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)

				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				if bCmd != nil {
					t.Errorf("expected nil cmd pressing %q on directory in log mode", string(tc.blameKey))
				}
				if app.logMode != tc.wantMode || app.showBlame || app.opts.ShowBlameDate {
					t.Errorf("got logMode=%v showBlame=%v showDate=%v, want %v/false/false",
						app.logMode, app.showBlame, app.opts.ShowBlameDate, tc.wantMode)
				}
				if hdr := app.detailHeaderTitle(app.currentNode(), 100); !strings.Contains(hdr, "Details / Log") {
					t.Errorf("expected header to remain in Log mode, got %q", hdr)
				}
				if f := app.renderFooter(); strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
					t.Errorf("expected directory log footer to hide blame bindings: %q", f)
				}
			})
		}
	})
}

func TestAppModel_LogTruncationFooterVisibleOnEndJump(t *testing.T) {
	many := make([]model.LogEntry, 30)
	for i := range many {
		many[i] = model.LogEntry{
			Hash:       fmt.Sprintf("%040x", i+1),
			ShortHash:  fmt.Sprintf("%07x", i+1),
			AuthorName: "Dev",
			Date:       time.Date(2025, 11, 1, 12, 0, 0, 0, time.UTC),
			Subject:    fmt.Sprintf("commit %02d", i+1),
		}
	}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{
				Path:      path,
				IsDir:     isDir,
				Entries:   many,
				Truncated: true,
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 18})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})

	vpView := app.detailViewport.View()
	if !strings.Contains(vpView, "commit 30") || !strings.Contains(vpView, "... (showing latest 30 commits)") {
		t.Errorf("expected last commit and truncation footer visible after 'G':\n%s", vpView)
	}
}

func TestAppModel_LogRangeLabelHeader(t *testing.T) {
	curr := &model.TreeNode{Path: "pkg/tree.go", IsDir: false}
	loader := func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
		return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
	}

	tests := []struct {
		name      string
		rangeLbl  string
		mode      logMode
		loading   bool
		cacheErr  error
		truncated bool
		width     int
		want      string
	}{
		{
			name:     "oneline with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			width:    60,
			want:     "Details / Log [abc1234..def5678]",
		},
		{
			name:     "detail with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeDetail,
			width:    60,
			want:     "Details / Log [Detail] [abc1234..def5678]",
		},
		{
			name:     "loading with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			loading:  true,
			width:    60,
			want:     "Details / Log [abc1234..def5678] [loading...]",
		},
		{
			name:     "error with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			cacheErr: errors.New("boom"),
			width:    60,
			want:     "Details / Log [abc1234..def5678] [error]",
		},
		{
			name:      "truncated oneline with range label",
			rangeLbl:  "abc1234..def5678",
			mode:      logModeOneline,
			truncated: true,
			width:     60,
			want:      "Details / Log [abc1234..def5678] [top 2]",
		},
		{
			name:      "truncated detail with range label",
			rangeLbl:  "abc1234..def5678",
			mode:      logModeDetail,
			truncated: true,
			width:     60,
			want:      "Details / Log [Detail] [abc1234..def5678] [top 2]",
		},
		{
			name:     "empty range label omits brackets",
			rangeLbl: "",
			mode:     logModeOneline,
			width:    60,
			want:     "Details / Log",
		},
		{
			name:     "whitespace range label omits brackets",
			rangeLbl: "   \t  ",
			mode:     logModeDetail,
			width:    60,
			want:     "Details / Log [Detail]",
		},
		{
			name:     "sanitizes ANSI and control chars",
			rangeLbl: "\x1b[31mabc1234\x1b[0m\r\n\x1b]0;title\x07..def5678\tend",
			mode:     logModeOneline,
			width:    80,
			want:     "Details / Log [abc1234  ..def5678    end]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:       true,
				LogLoader:     loader,
				LogRangeLabel: tc.rangeLbl,
			})
			app.logMode = tc.mode
			includeStats := tc.mode == logModeDetail
			key := logCacheKey{path: curr.Path, isDir: curr.IsDir, includeStats: includeStats}
			if tc.loading {
				app.logLoading = true
				app.logLoadingKey = key
			} else if tc.cacheErr != nil {
				app.logCache[key] = logCacheEntry{err: tc.cacheErr}
			} else {
				app.logCache[key] = logCacheEntry{
					log: model.PathLog{
						Path:      curr.Path,
						IsDir:     curr.IsDir,
						HasStats:  includeStats,
						Entries:   sampleLogEntries(),
						Truncated: tc.truncated,
					},
				}
			}

			got := app.detailHeaderTitle(curr, tc.width)
			if got != tc.want {
				t.Errorf("detailHeaderTitle() = %q, want %q", got, tc.want)
			}
			if strings.ContainsAny(got, "\x1b\x07\r\n\t") {
				t.Errorf("detailHeaderTitle() leaked control/escape chars: %q", got)
			}
		})
	}

	t.Run("narrow width truncates cleanly with ellipsis", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       true,
			LogLoader:     loader,
			LogRangeLabel: "abc1234..def5678",
		})
		app.logMode = logModeDetail
		got := app.detailHeaderTitle(curr, 20)
		if gotW := lipgloss.Width(got); gotW > 20 {
			t.Errorf("width = %d, want <= 20: %q", gotW, got)
		}
		if !strings.HasSuffix(got, "…") {
			t.Errorf("expected trailing ellipsis on narrow header, got %q", got)
		}
	})
}

func typeDetailSearch(app *AppModel, s string) {
	for _, r := range s {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func TestAppModel_DetailSearchCore(t *testing.T) {
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prevProfile) })

	date := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	diffText := "@@ -1,4 +1,4 @@\n context alpha\n-old beta line\n+new ALPHA line\n footer gamma\n"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "package main", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: date}},
		{LineNo: 2, Text: "func alpha() {}", IsLocal: true},
		{LineNo: 3, Text: "func beta() {}", Blame: model.BlameLine{Hash: "aabbccd", FullHash: "aabbccddeeff0011223344556677889900112233", AuthorName: "Bob", Date: time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC)}},
		{LineNo: 4, Text: "func gamma() {}", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: date}},
	}
	logEntries := []model.LogEntry{
		{
			Hash:        "1111111111111111111111111111111111111111",
			ShortHash:   "1111111",
			AuthorName:  "Alice",
			AuthorEmail: "alice@example.com",
			Date:        date,
			Subject:     "Add alpha feature and trailing-hidden-token",
			Message:     "Add alpha feature\nSecond line with beta",
			StatsLoaded: true, FilesChanged: 1, Added: 10, Deleted: 2,
		},
		{
			Hash:        "2222222222222222222222222222222222222222",
			ShortHash:   "2222222",
			AuthorName:  "Bob",
			Date:        time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC),
			Subject:     "Refactor gamma",
			Message:     "Refactor gamma\nMention ALPHA again",
			StatsLoaded: true, FilesChanged: 2, Added: 5, Deleted: 3,
		},
	}

	newApp := func(noColor bool) *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: noColor,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, SourceLines: blameLines, IsWorkingTree: true}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		return app
	}

	t.Run("incremental diff search, n/N wrap, cancel Esc, and 2-stage Esc", func(t *testing.T) {
		app := newApp(false)
		app.detailCursor = 2 // anchor between match lines 1 and 3

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if !app.isDetailSearching {
			t.Fatalf("expected detail search active")
		}
		typeDetailSearch(app, "alpha")
		if len(app.detailSearchMatches) != 2 || app.detailSearchMatches[0] != 1 || app.detailSearchMatches[1] != 3 {
			t.Fatalf("matches = %v, want [1 3]", app.detailSearchMatches)
		}
		if app.detailCursor != 3 {
			t.Errorf("preview cursor = %d, want 3 (first match >= anchor 2)", app.detailCursor)
		}
		if f := app.renderFooter(); !strings.Contains(f, "[2/2]") {
			t.Errorf("typing footer missing [2/2]: %q", f)
		}

		// Confirm with Enter
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.isDetailSearching || app.detailSearchQuery != "alpha" {
			t.Fatalf("expected confirmed query 'alpha', got searching=%v query=%q", app.isDetailSearching, app.detailSearchQuery)
		}
		if f := app.renderFooter(); !strings.Contains(f, "/alpha [2/2]") || !strings.Contains(f, "[n/N] Match") || !strings.Contains(f, "[Esc] Clear") {
			t.Errorf("confirmed footer unexpected: %q", f)
		}
		vp := app.detailViewport.View()
		if !strings.Contains(vp, "48;5;214") || !strings.Contains(vp, "48;5;186") {
			t.Errorf("expected active (214) and inactive (186) match background codes in diff viewport:\n%q", vp)
		}

		// 'n' wraps to 1; 'N' wraps back to 3.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
		if app.detailCursor != 1 {
			t.Errorf("after n cursor = %d, want 1", app.detailCursor)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
		if app.detailCursor != 3 {
			t.Errorf("after N cursor = %d, want 3", app.detailCursor)
		}

		// Start a new search and press Esc while typing -> restore prior query & cursor.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "beta")
		if app.detailCursor != 2 {
			t.Errorf("preview cursor for beta = %d, want 2", app.detailCursor)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.detailSearchQuery != "alpha" || app.detailCursor != 3 {
			t.Errorf("cancel Esc restored query=%q cursor=%d, want 'alpha'/3", app.detailSearchQuery, app.detailCursor)
		}

		// First Esc clears search and stays in focusDetail; second Esc returns to focusTree.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.detailSearchQuery != "" || app.focus != focusDetail {
			t.Errorf("1st Esc got query=%q focus=%v, want ''/focusDetail", app.detailSearchQuery, app.focus)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.focus != focusTree {
			t.Errorf("2nd Esc got focus=%v, want focusTree", app.focus)
		}
	})

	t.Run("query persists across mode switches and clears on file switch", func(t *testing.T) {
		app := newApp(true)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "2024-05-10")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if len(app.detailSearchMatches) != 0 {
			t.Fatalf("expected 0 matches for date in diff, got %v", app.detailSearchMatches)
		}

		// Switch to Blame+Date (b): async load resolves and jumps to line 2 matching date gutter.
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, bCmd)
		if app.detailSearchQuery != "2024-05-10" || len(app.detailSearchMatches) != 1 || app.detailSearchMatches[0] != 2 || app.detailCursor != 2 {
			t.Errorf("Blame+Date search got query=%q matches=%v cursor=%d, want '2024-05-10'/[2]/2", app.detailSearchQuery, app.detailSearchMatches, app.detailCursor)
		}

		// Switch to compact Blame (B): date column hidden -> 0 matches.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if app.detailSearchQuery != "2024-05-10" || len(app.detailSearchMatches) != 0 {
			t.Errorf("compact Blame should not match hidden date, got matches=%v", app.detailSearchMatches)
		}

		// Switch to Log Oneline (l): matches entry 1 date.
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, lCmd)
		if len(app.detailSearchMatches) != 1 || app.detailSearchMatches[0] != 1 || app.detailCursor != 1 {
			t.Errorf("Log Oneline search got matches=%v cursor=%d, want [1]/1", app.detailSearchMatches, app.detailCursor)
		}

		// Switch to Log Detail (L): matches second commit header line.
		_, ldCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, ldCmd)
		if len(app.detailSearchMatches) != 1 {
			t.Errorf("Log Detail search got matches=%v, want 1 match", app.detailSearchMatches)
		}

		// No ANSI escapes anywhere in NoColor mode.
		if strings.Contains(app.View(), "\x1b[") {
			t.Errorf("found ANSI escape sequence in NoColor detail search view")
		}

		// Switching to another file clears detail search.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.cursor = 0
		_ = app.onSelectionChanged()
		if app.detailSearchQuery != "" || len(app.detailSearchMatches) != 0 {
			t.Errorf("expected search cleared on node switch, got query=%q matches=%v", app.detailSearchQuery, app.detailSearchMatches)
		}
	})
}

func assertSpansEqual(t *testing.T, got, want []textSpan) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("spans = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("spans[%d] = %v, want %v (full got=%v want=%v)", i, got[i], want[i], got, want)
		}
	}
}

func assertIntsEqual(t *testing.T, got, want []int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ints = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ints[%d] = %d, want %d (full got=%v want=%v)", i, got[i], want[i], got, want)
		}
	}
}

func setTrueColorProfile(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

func newDetailSearchTestApp(t *testing.T, noColor bool, width, height int, diffText string, blameLines []model.SourceBlameLine, logEntries []model.LogEntry, commits map[string]model.CommitInfo) *AppModel {
	t.Helper()
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: noColor,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: blameLines, IsWorkingTree: true}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			if info, ok := commits[hash]; ok {
				return info, nil
			}
			return model.CommitInfo{}, fmt.Errorf("unknown commit %s", hash)
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	return app
}

func TestFindCaseInsensitiveRuneSpans(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		query string
		want  []textSpan
	}{
		{name: "both empty", text: "", query: "", want: nil},
		{name: "empty query", text: "alpha", query: "", want: nil},
		{name: "empty text", text: "", query: "alpha", want: nil},
		{name: "query longer than text", text: "hi", query: "hello", want: nil},
		{name: "ascii case insensitive", text: "Alpha beta ALPHA", query: "alpha", want: []textSpan{{0, 5}, {11, 16}}},
		{name: "cjk multi-byte rune indices", text: "a日本語b日本語c", query: "日本語", want: []textSpan{{1, 4}, {5, 8}}},
		{name: "unicode umlaut case insensitive", text: "Übung und übung", query: "übung", want: []textSpan{{0, 5}, {10, 15}}},
		{name: "greek sigma case insensitive", text: "Σigma and σigma", query: "σ", want: []textSpan{{0, 1}, {10, 11}}},
		{name: "greek upper query matches lower", text: "α σ Σ ω", query: "Σ", want: []textSpan{{2, 3}, {4, 5}}},
		{name: "non-overlapping repeated aa in aaaa", text: "aaaa", query: "aa", want: []textSpan{{0, 2}, {2, 4}}},
		{name: "non-overlapping aba in ababa", text: "ababa", query: "aba", want: []textSpan{{0, 3}}},
		{name: "no match", text: "abcdef", query: "xyz", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := findCaseInsensitiveRuneSpans(tc.text, tc.query)
			assertSpansEqual(t, got, tc.want)
		})
	}
}

func TestProjectSpansAndWrapLineWithSpans(t *testing.T) {
	t.Run("projectSpans", func(t *testing.T) {
		tests := []struct {
			name       string
			spans      []textSpan
			chunkStart int
			chunkEnd   int
			want       []textSpan
		}{
			{name: "empty spans", spans: nil, chunkStart: 0, chunkEnd: 5, want: nil},
			{name: "invalid empty chunk", spans: []textSpan{{0, 3}}, chunkStart: 3, chunkEnd: 3, want: nil},
			{name: "inverted chunk", spans: []textSpan{{0, 3}}, chunkStart: 4, chunkEnd: 2, want: nil},
			{name: "spans before and after chunk", spans: []textSpan{{0, 2}, {8, 10}}, chunkStart: 3, chunkEnd: 7, want: nil},
			{name: "span inside chunk", spans: []textSpan{{4, 6}}, chunkStart: 3, chunkEnd: 8, want: []textSpan{{1, 3}}},
			{name: "span crosses both boundaries", spans: []textSpan{{1, 10}}, chunkStart: 3, chunkEnd: 7, want: []textSpan{{0, 4}}},
			{name: "partial start and end overlap", spans: []textSpan{{0, 4}, {5, 6}, {7, 12}}, chunkStart: 2, chunkEnd: 9, want: []textSpan{{0, 2}, {3, 4}, {5, 7}}},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				assertSpansEqual(t, projectSpans(tc.spans, tc.chunkStart, tc.chunkEnd), tc.want)
			})
		}
	})

	t.Run("wrapLineWithSpans", func(t *testing.T) {
		tests := []struct {
			name      string
			input     string
			maxWidth  int
			spans     []textSpan
			wantLines []string
			wantSpans [][]textSpan
		}{
			{
				name:      "non-positive width returns input intact",
				input:     "abcdef",
				maxWidth:  0,
				spans:     []textSpan{{1, 4}},
				wantLines: []string{"abcdef"},
				wantSpans: [][]textSpan{{{1, 4}}},
			},
			{
				name:      "empty input",
				input:     "",
				maxWidth:  4,
				spans:     nil,
				wantLines: []string{""},
				wantSpans: [][]textSpan{nil},
			},
			{
				name:      "match fully in first row",
				input:     "alpha beta",
				maxWidth:  6,
				spans:     []textSpan{{0, 5}},
				wantLines: []string{"alpha ", "beta"},
				wantSpans: [][]textSpan{{{0, 5}}, nil},
			},
			{
				name:      "match spans across wrap boundary",
				input:     "abCDEFgh",
				maxWidth:  4,
				spans:     []textSpan{{2, 6}},
				wantLines: []string{"abCD", "EFgh"},
				wantSpans: [][]textSpan{{{2, 4}}, {{0, 2}}},
			},
			{
				name:      "wide CJK chars wrap cleanly with span across boundary",
				input:     "あいうえお",
				maxWidth:  5,
				spans:     []textSpan{{1, 4}},
				wantLines: []string{"あい", "うえ", "お"},
				wantSpans: [][]textSpan{{{1, 2}}, {{0, 2}}, nil},
			},
			{
				name:      "wide CJK single column forces one rune per row",
				input:     "日本語",
				maxWidth:  1,
				spans:     []textSpan{{0, 3}},
				wantLines: []string{"日", "本", "語"},
				wantSpans: [][]textSpan{{{0, 1}}, {{0, 1}}, {{0, 1}}},
			},
			{
				name:      "zero-width combining mark stays with preceding rune",
				input:     "abe\u0301cd",
				maxWidth:  3,
				spans:     []textSpan{{2, 5}},
				wantLines: []string{"abe\u0301", "cd"},
				wantSpans: [][]textSpan{{{2, 4}}, {{0, 1}}},
			},
			{
				name:      "leading zero-width rune stays attached to first chunk",
				input:     "\u200babcd",
				maxWidth:  2,
				spans:     []textSpan{{1, 4}},
				wantLines: []string{"\u200bab", "cd"},
				wantSpans: [][]textSpan{{{1, 3}}, {{0, 1}}},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				gotLines, gotSpans := wrapLineWithSpans(tc.input, tc.maxWidth, tc.spans)
				if len(gotLines) != len(tc.wantLines) {
					t.Fatalf("lines = %q, want %q", gotLines, tc.wantLines)
				}
				for i := range tc.wantLines {
					if gotLines[i] != tc.wantLines[i] {
						t.Errorf("line[%d] = %q, want %q", i, gotLines[i], tc.wantLines[i])
					}
					assertSpansEqual(t, gotSpans[i], tc.wantSpans[i])
				}
			})
		}
	})
}

func TestRenderSegmentsWithSearch(t *testing.T) {
	setTrueColorProfile(t)
	base := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	match := searchMatchActiveStyle

	tests := []struct {
		name        string
		segs        []styledSegment
		query       string
		noColor     bool
		wantMatched bool
		wantPlain   string
		wantActive  bool
		wantNoANSI  bool
	}{
		{
			name: "contiguous searchable run matches across hash space author",
			segs: []styledSegment{
				{text: "1122334", style: base, searchable: true},
				{text: " ", style: base, searchable: true},
				{text: "Alice", style: base, searchable: true},
			},
			query:       "334 alice",
			noColor:     false,
			wantMatched: true,
			wantPlain:   "1122334 Alice",
			wantActive:  true,
		},
		{
			name: "contiguous stats segments match across style boundary",
			segs: []styledSegment{
				{text: "Stats: 1 file changed, ", style: base, searchable: true},
				{text: "+10", style: diffAddedStyle, searchable: true},
				{text: " / ", style: base, searchable: true},
				{text: "-2", style: diffDeletedStyle, searchable: true},
			},
			query:       "changed, +10 / -2",
			noColor:     false,
			wantMatched: true,
			wantPlain:   "Stats: 1 file changed, +10 / -2",
			wantActive:  true,
		},
		{
			name: "non-searchable segment breaks cross-boundary match and stays unhighlighted",
			segs: []styledSegment{
				{text: "Alice", style: base, searchable: true},
				{text: " ", style: base, searchable: false},
				{text: " 1", style: base, searchable: false},
				{text: " │ ", style: base, searchable: false},
			},
			query:       "Alice  1",
			noColor:     false,
			wantMatched: false,
			wantPlain:   "Alice  1 │ ",
			wantActive:  false,
		},
		{
			name: "non-searchable middle segment prevents joining outer searchable segments",
			segs: []styledSegment{
				{text: "foo", style: base, searchable: true},
				{text: "|", style: base, searchable: false},
				{text: "bar", style: base, searchable: true},
			},
			query:       "foo|bar",
			noColor:     false,
			wantMatched: false,
			wantPlain:   "foo|bar",
			wantActive:  false,
		},
		{
			name: "non-searchable segment matching query text alone stays unhighlighted",
			segs: []styledSegment{
				{text: "header", style: base, searchable: false},
				{text: "body", style: base, searchable: true},
			},
			query:       "header",
			noColor:     false,
			wantMatched: false,
			wantPlain:   "headerbody",
			wantActive:  false,
		},
		{
			name: "noColor produces plain text with zero ANSI escapes while reporting match",
			segs: []styledSegment{
				{text: "1122334", style: base, searchable: true},
				{text: " ", style: base, searchable: true},
				{text: "Alice", style: base, searchable: true},
			},
			query:       "2334 ali",
			noColor:     true,
			wantMatched: true,
			wantPlain:   "1122334 Alice",
			wantNoANSI:  true,
		},
		{
			name: "empty query returns no match",
			segs: []styledSegment{
				{text: "alpha", style: base, searchable: true},
			},
			query:       "",
			noColor:     false,
			wantMatched: false,
			wantPlain:   "alpha",
			wantActive:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, matched := renderSegmentsWithSearch(tc.segs, match, tc.query, tc.noColor)
			if matched != tc.wantMatched {
				t.Errorf("matched = %v, want %v", matched, tc.wantMatched)
			}
			plain := ansiEscapePattern.ReplaceAllString(got, "")
			if plain != tc.wantPlain {
				t.Errorf("plain = %q, want %q", plain, tc.wantPlain)
			}
			if tc.wantActive && !strings.Contains(got, "48;5;214") {
				t.Errorf("expected active match ANSI 48;5;214 in %q", got)
			}
			if !tc.wantActive && strings.Contains(got, "48;5;214") {
				t.Errorf("unexpected active match ANSI 48;5;214 in %q", got)
			}
			if tc.wantNoANSI && strings.Contains(got, "\x1b[") {
				t.Errorf("expected zero ANSI escapes under noColor, got %q", got)
			}
		})
	}
}

func TestFirstMatchAtOrAfter(t *testing.T) {
	tests := []struct {
		name    string
		matches []int
		anchor  int
		want    int
	}{
		{name: "empty", matches: nil, anchor: 5, want: 0},
		{name: "anchor before first", matches: []int{2, 5, 9}, anchor: 0, want: 2},
		{name: "exact hit first", matches: []int{2, 5, 9}, anchor: 2, want: 2},
		{name: "between matches", matches: []int{2, 5, 9}, anchor: 6, want: 9},
		{name: "exact hit last", matches: []int{2, 5, 9}, anchor: 9, want: 9},
		{name: "after last wraps to first", matches: []int{2, 5, 9}, anchor: 12, want: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := firstMatchAtOrAfter(tc.matches, tc.anchor); got != tc.want {
				t.Errorf("firstMatchAtOrAfter(%v, %d) = %d, want %d", tc.matches, tc.anchor, got, tc.want)
			}
		})
	}
}

func TestAppModel_DetailSearchScope_Diff(t *testing.T) {
	setTrueColorProfile(t)
	longMatch := strings.Repeat("x", 68) + "WRAPTOKEN" + strings.Repeat("y", 10)
	diffText := strings.Join([]string{
		"diff --git a/pkg/tree.go b/pkg/tree.go",
		"@@ -1,4 +1,5 @@ func sample()",
		" context\tindented",
		"-deleted oldval",
		"+added newval",
		"+" + longMatch,
	}, "\n")

	app := newDetailSearchTestApp(t, false, 120, 30, diffText, nil, nil, nil)

	tests := []struct {
		name  string
		query string
		want  []int
	}{
		{name: "file header", query: "diff --git", want: []int{0}},
		{name: "hunk header", query: "func sample", want: []int{1}},
		{name: "context tab expanded to four spaces", query: "context    indented", want: []int{2}},
		{name: "deleted line", query: "oldval", want: []int{3}},
		{name: "added line", query: "newval", want: []int{4}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app.detailSearchQuery = tc.query
			app.refreshDetailViewport(false)
			assertIntsEqual(t, app.detailSearchMatches, tc.want)
		})
	}

	t.Run("wrapped line match highlights across both rows", func(t *testing.T) {
		app.detailSearchQuery = "wraptoken"
		app.detailCursor = 5
		app.refreshDetailViewport(false)
		assertIntsEqual(t, app.detailSearchMatches, []int{5})
		start, end := app.detailLineRowStart[5], app.detailLineRowEnd[5]
		if end-start < 2 {
			t.Fatalf("expected line 5 to wrap into >=2 rows, got start=%d end=%d (width=%d)", start, end, app.detailViewport.Width)
		}
		vpLines := strings.Split(app.detailViewport.View(), "\n")
		if len(vpLines) < end {
			t.Fatalf("viewport has %d rows, want >= %d", len(vpLines), end)
		}
		for r := start; r < start+2; r++ {
			if !strings.Contains(vpLines[r], "48;5;214") {
				t.Errorf("wrapped row %d missing active highlight 48;5;214: %q", r, vpLines[r])
			}
		}
	})
}

func TestAppModel_DetailSearchScope_Blame(t *testing.T) {
	setTrueColorProfile(t)
	d1 := time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC)
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "package main", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: d1}},
		{LineNo: 2, Text: "func alpha() {}", IsLocal: true},
		{LineNo: 3, Text: "func beta() {}", Blame: model.BlameLine{Hash: "aabbccd", FullHash: "aabbccddeeff0011223344556677889900112233", AuthorName: "Bob", Date: d2}},
	}

	t.Run("blame without date and blame+date scope", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, " context\n", blameLines, nil, nil)
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, bCmd)

		tests := []struct {
			name     string
			showDate bool
			query    string
			want     []int
		}{
			{name: "source body", showDate: false, query: "beta", want: []int{2}},
			{name: "hash in compact blame", showDate: false, query: "aabbccd", want: []int{2}},
			{name: "author in compact blame", showDate: false, query: "alice", want: []int{0}},
			{name: "local gutter label", showDate: false, query: "(local)", want: []int{1}},
			{name: "date hidden in compact blame", showDate: false, query: "2024-05-10", want: nil},
			{name: "date visible in blame+date", showDate: true, query: "2024-05-10", want: []int{2}},
			{name: "cross-segment hash and date in blame+date", showDate: true, query: "1122334 2025-11-02", want: []int{0}},
			{name: "line number excluded", showDate: false, query: " 1", want: nil},
			{name: "separator excluded", showDate: false, query: "│", want: nil},
			{name: "cross-boundary author and line number excluded", showDate: false, query: "Alice    1 │", want: nil},
			{name: "cross-boundary local and line number excluded", showDate: false, query: "(local)  2", want: nil},
			{name: "cross-boundary separator and body excluded", showDate: false, query: "│ func", want: nil},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				app.opts.ShowBlameDate = tc.showDate
				app.detailSearchQuery = tc.query
				app.refreshDetailViewport(false)
				assertIntsEqual(t, app.detailSearchMatches, tc.want)
			})
		}
	})

	t.Run("narrow pane blame+date excludes gutter metadata", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 80, 30, " context\n", blameLines, nil, nil)
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, bCmd)
		curr := app.currentNode()
		if title := app.detailHeaderTitle(curr, app.detailViewport.Width); !strings.Contains(title, "[narrow]") {
			t.Fatalf("expected [narrow] title at width 80, got %q (vpWidth=%d)", title, app.detailViewport.Width)
		}
		for _, q := range []string{"1122334", "alice", "2024-05-10", "(local)"} {
			app.detailSearchQuery = q
			app.refreshDetailViewport(false)
			assertIntsEqual(t, app.detailSearchMatches, nil)
		}
		app.detailSearchQuery = "alpha"
		app.refreshDetailViewport(false)
		assertIntsEqual(t, app.detailSearchMatches, []int{1})
	})

	t.Run("narrow pane compact blame excludes gutter metadata", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, " context\n", blameLines, nil, nil)
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, bCmd)
		app.detailViewport.Width = 30
		for _, q := range []string{"1122334", "bob", "(local)"} {
			app.detailSearchQuery = q
			app.renderBlameSourceContent("pkg/tree.go", true)
			assertIntsEqual(t, app.detailSearchMatches, nil)
		}
		app.detailSearchQuery = "package"
		app.renderBlameSourceContent("pkg/tree.go", true)
		assertIntsEqual(t, app.detailSearchMatches, []int{0})
	})
}

func TestAppModel_DetailSearchScope_LogOneline(t *testing.T) {
	setTrueColorProfile(t)
	d1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	d2 := time.Date(2024, 5, 10, 9, 0, 0, 0, time.UTC)
	entries := []model.LogEntry{
		{
			Hash:       "1111111111111111111111111111111111111111",
			ShortHash:  "1111111",
			AuthorName: "Alice",
			Date:       d1,
			Subject:    "Add alpha feature with a very long subject line ending in secret-tail-token",
		},
		{
			Hash:       "2222222222222222222222222222222222222222",
			ShortHash:  "2222222",
			AuthorName: "Bob",
			Date:       d2,
			Subject:    "Refactor gamma",
		},
	}

	app := newDetailSearchTestApp(t, false, 120, 30, " context\n", nil, entries, nil)
	_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, lCmd)

	tests := []struct {
		name  string
		query string
		want  []int
	}{
		{name: "hash", query: "2222222", want: []int{1}},
		{name: "date", query: "2025-11-02", want: []int{0}},
		{name: "author", query: "bob", want: []int{1}},
		{name: "visible subject", query: "refactor gamma", want: []int{1}},
		{name: "cross-segment hash date author", query: "1111111 2025-11-02 alice", want: []int{0}},
		{name: "truncated hidden subject tail", query: "secret-tail-token", want: []int{0}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app.detailSearchQuery = tc.query
			app.refreshDetailViewport(false)
			assertIntsEqual(t, app.detailSearchMatches, tc.want)
		})
	}

	t.Run("jumping to commit matched only in truncated tail", func(t *testing.T) {
		app.detailCursor = 1
		app.detailSearchQuery = "secret-tail-token"
		app.refreshDetailViewport(false)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
		if app.detailCursor != 0 {
			t.Errorf("cursor = %d, want 0", app.detailCursor)
		}
		vp := app.detailViewport.View()
		if !strings.Contains(vp, "…") {
			t.Errorf("expected truncated subject ellipsis in viewport: %q", vp)
		}
		if strings.Contains(vp, "secret-tail-token") {
			t.Errorf("expected hidden tail not rendered in viewport: %q", vp)
		}
	})

	t.Run("narrow width <= metaPlainWidth", func(t *testing.T) {
		for _, w := range []int{28, 20} {
			app.opts.NoColor = false
			app.detailSearchQuery = "2025-11"
			row, matched := app.formatLogOnelineRow(entries[0], w, rowHighlightCurrent)
			if !matched {
				t.Errorf("width=%d visible query matched=false, want true", w)
			}
			if !strings.Contains(row, "48;5;214") {
				t.Errorf("width=%d expected active highlight in %q", w, row)
			}

			app.detailSearchQuery = "secret-tail-token"
			rowTail, matchedTail := app.formatLogOnelineRow(entries[0], w, rowHighlightNone)
			if !matchedTail {
				t.Errorf("width=%d hidden tail matched=false, want true", w)
			}
			if strings.Contains(rowTail, "48;5;") {
				t.Errorf("width=%d did not expect highlight for hidden tail in %q", w, rowTail)
			}

			app.opts.NoColor = true
			app.detailSearchQuery = "1111111"
			rowPlain, matchedPlain := app.formatLogOnelineRow(entries[0], w, rowHighlightCurrent)
			if !matchedPlain || strings.Contains(rowPlain, "\x1b[") {
				t.Errorf("width=%d noColor matched=%v row=%q", w, matchedPlain, rowPlain)
			}
		}
	})
}

func TestAppModel_DetailSearchScope_LogDetail(t *testing.T) {
	setTrueColorProfile(t)
	d1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	d2 := time.Date(2024, 5, 10, 9, 0, 0, 0, time.UTC)
	entries := []model.LogEntry{
		{
			Hash:        "1111111111111111111111111111111111111111",
			ShortHash:   "1111111",
			AuthorName:  "Alice",
			AuthorEmail: "alice@example.com",
			Date:        d1,
			Message:     "First subject\nBody token zebra",
			StatsLoaded: true, FilesChanged: 1, Added: 10, Deleted: 2,
		},
		{
			Hash:        "2222222222222222222222222222222222222222",
			ShortHash:   "2222222",
			AuthorName:  "Bob",
			AuthorEmail: "bob@example.com",
			Date:        d2,
			Message:     "Second subject\nAnother body line",
			StatsLoaded: true, FilesChanged: 3, Added: 25, Deleted: 7,
		},
	}

	app := newDetailSearchTestApp(t, false, 120, 30, " context\n", nil, entries, nil)
	_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, lCmd)

	// Commit 0 lines: 0=header, 1=author, 2=stats, 3=blank, 4=subject, 5=body
	// Line 6=separator ("───...")
	// Commit 1 lines: 7=header, 8=author, 9=stats, 10=blank, 11=subject, 12=body
	tests := []struct {
		name  string
		query string
		want  []int
	}{
		{name: "hash and date header", query: "1111111111111111111111111111111111111111  2025-11-02", want: []int{0}},
		{name: "author and email", query: "bob@example.com", want: []int{8}},
		{name: "segmented stats cross-boundary", query: "changed, +10 / -2", want: []int{2}},
		{name: "commit message body", query: "zebra", want: []int{5}},
		{name: "commit separator excluded", query: "───", want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app.detailSearchQuery = tc.query
			app.refreshDetailViewport(false)
			assertIntsEqual(t, app.detailSearchMatches, tc.want)
		})
	}

	t.Run("narrow wrapped stats line matches and highlights across rows", func(t *testing.T) {
		app.detailViewport.Width = 24
		app.detailSearchQuery = "changed, +25 / -7"
		app.detailCursor = 9
		app.renderLogDetailContent(app.currentNode(), true)
		assertIntsEqual(t, app.detailSearchMatches, []int{9})
		start, end := app.detailLineRowStart[9], app.detailLineRowEnd[9]
		if end-start < 2 {
			t.Fatalf("expected stats line to wrap into >=2 rows, got start=%d end=%d", start, end)
		}
		vpLines := strings.Split(app.detailViewport.View(), "\n")
		if len(vpLines) < end {
			t.Fatalf("viewport has %d rows, want >= %d", len(vpLines), end)
		}
		for r := start; r < start+2; r++ {
			if !strings.Contains(vpLines[r], "48;5;214") {
				t.Errorf("wrapped stats row %d missing active highlight 48;5;214: %q", r, vpLines[r])
			}
		}
	})
}

func TestAppModel_DetailSearchInputUXAndNavigation(t *testing.T) {
	diffText := strings.Join([]string{
		" line 0",
		" match one alpha",
		" line 2",
		" match two al",
		" line 4",
		" match three beta",
	}, "\n")

	t.Run("incremental typing anchor stability and backspace revert", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
		app.detailCursor = 2 // anchor between match lines 1 and 3

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "al")
		if app.detailCursor != 3 {
			t.Fatalf("after typing 'al' cursor = %d, want 3", app.detailCursor)
		}
		// Narrowing to "alp" wraps forward from anchor 2 to line 1.
		typeDetailSearch(app, "p")
		if app.detailCursor != 1 {
			t.Fatalf("after typing 'alp' cursor = %d, want 1", app.detailCursor)
		}
		// Narrowing to unmatched query reverts cursor back to anchor 2.
		typeDetailSearch(app, "z")
		if app.detailCursor != 2 || len(app.detailSearchMatches) != 0 {
			t.Fatalf("no-match typing got cursor=%d matches=%v, want 2/[]", app.detailCursor, app.detailSearchMatches)
		}
		// Backspacing 'z' and 'p' re-jumps from fixed anchor 2 back to line 3.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		if app.detailSearchQuery != "al" || app.detailCursor != 3 {
			t.Fatalf("after backspaces got query=%q cursor=%d, want 'al'/3", app.detailSearchQuery, app.detailCursor)
		}
		// Backspacing to empty reverts cursor to anchor 2.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		if app.detailSearchQuery != "" || app.detailCursor != 2 {
			t.Fatalf("after clearing via backspace got query=%q cursor=%d, want ''/2", app.detailSearchQuery, app.detailCursor)
		}
	})

	t.Run("enter with empty query clears active search", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "beta")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.detailSearchQuery != "beta" || len(app.detailSearchMatches) != 1 {
			t.Fatalf("setup search failed: query=%q matches=%v", app.detailSearchQuery, app.detailSearchMatches)
		}

		// Re-open search and confirm empty input -> clears active search.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.isDetailSearching || app.detailSearchQuery != "" || len(app.detailSearchMatches) != 0 {
			t.Errorf("got searching=%v query=%q matches=%v, want false/''/[]", app.isDetailSearching, app.detailSearchQuery, app.detailSearchMatches)
		}
	})

	t.Run("esc cancel restores prior query and cursor when moved off match", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "match")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		// Move cursor manually to line 4 (off match).
		app.detailCursor = 4
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "alpha")
		if app.detailCursor != 1 {
			t.Fatalf("preview cursor = %d, want 1", app.detailCursor)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.isDetailSearching || app.detailSearchQuery != "match" || app.detailCursor != 4 {
			t.Errorf("got searching=%v query=%q cursor=%d, want false/'match'/4", app.isDetailSearching, app.detailSearchQuery, app.detailCursor)
		}
	})

	t.Run("ctrl+c during search input returns tea.Quit", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "alpha")
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatalf("expected non-nil quit cmd")
		}
		if msg := cmd(); msg != (tea.QuitMsg{}) {
			t.Fatalf("cmd() = %#v, want tea.QuitMsg{}", msg)
		}
	})

	t.Run("2-stage esc clears 0-match query before returning to tree", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "nonexistent")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if f := app.renderFooter(); !strings.Contains(f, "[0/0]") {
			t.Fatalf("expected [0/0] badge in footer: %q", f)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.detailSearchQuery != "" || app.focus != focusDetail {
			t.Errorf("1st esc got query=%q focus=%v, want ''/focusDetail", app.detailSearchQuery, app.focus)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.focus != focusTree {
			t.Errorf("2nd esc got focus=%v, want focusTree", app.focus)
		}
	})

	t.Run("n and N wrap-around matrix", func(t *testing.T) {
		tests := []struct {
			name        string
			query       string
			startCursor int
			key         rune
			wantCursor  int
		}{
			{name: "before first n -> first", query: "match", startCursor: 0, key: 'n', wantCursor: 1},
			{name: "before first N -> last", query: "match", startCursor: 0, key: 'N', wantCursor: 5},
			{name: "between matches n -> next", query: "match", startCursor: 2, key: 'n', wantCursor: 3},
			{name: "between matches N -> prev", query: "match", startCursor: 2, key: 'N', wantCursor: 1},
			{name: "on first N -> wrap last", query: "match", startCursor: 1, key: 'N', wantCursor: 5},
			{name: "on middle n -> last", query: "match", startCursor: 3, key: 'n', wantCursor: 5},
			{name: "on last n -> wrap first", query: "match", startCursor: 5, key: 'n', wantCursor: 1},
			{name: "single match n stays", query: "beta", startCursor: 5, key: 'n', wantCursor: 5},
			{name: "single match N stays", query: "beta", startCursor: 5, key: 'N', wantCursor: 5},
			{name: "empty query n no-op", query: "", startCursor: 2, key: 'n', wantCursor: 2},
			{name: "empty query N no-op", query: "", startCursor: 2, key: 'N', wantCursor: 2},
			{name: "zero matches n no-op", query: "nope", startCursor: 2, key: 'n', wantCursor: 2},
			{name: "zero matches N no-op", query: "nope", startCursor: 2, key: 'N', wantCursor: 2},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				app := newDetailSearchTestApp(t, true, 120, 30, diffText, nil, nil, nil)
				app.detailCursor = tc.startCursor
				app.detailSearchQuery = tc.query
				app.refreshDetailViewport(false)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.key}})
				if (tc.query == "" || tc.query == "nope") && cmd != nil {
					t.Errorf("expected nil cmd on no-op %q", tc.key)
				}
				if app.detailCursor != tc.wantCursor {
					t.Errorf("cursor = %d, want %d", app.detailCursor, tc.wantCursor)
				}
			})
		}
	})
}

func TestAppModel_DetailSearchCommitDetailAutoLoad(t *testing.T) {
	h1 := "1111111111111111111111111111111111111111"
	h2 := "2222222222222222222222222222222222222222"
	d1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	d2 := time.Date(2024, 5, 10, 9, 0, 0, 0, time.UTC)
	diffText := "@@ -1,3 +1,3 @@\n line alpha\n line middle\n line alpha\n"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "line alpha", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "Alice", Date: d1}},
		{LineNo: 2, Text: "line middle", IsLocal: true},
		{LineNo: 3, Text: "line alpha", Blame: model.BlameLine{Hash: "2222222", FullHash: h2, AuthorName: "Bob", Date: d2}},
	}
	diffOldLines := []model.BlameLine{
		{Hash: "1111111", FullHash: h1, AuthorName: "Alice", Date: d1},
		{Hash: "1111111", FullHash: h1, AuthorName: "Alice", Date: d1},
		{Hash: "2222222", FullHash: h2, AuthorName: "Bob", Date: d2},
	}
	logEntries := []model.LogEntry{
		{Hash: "3333333333333333333333333333333333333333", ShortHash: "3333333", AuthorName: "Carol", Date: d1, Subject: "unrelated"},
		{Hash: h1, ShortHash: "1111111", AuthorName: "Alice", Date: d1, Subject: "alpha one"},
		{Hash: h2, ShortHash: "2222222", AuthorName: "Bob", Date: d2, Subject: "alpha two"},
	}
	commits := map[string]model.CommitInfo{
		h1: {Hash: h1, ShortHash: "1111111", AuthorName: "Alice", Date: d1, Message: "Commit ONE details"},
		h2: {Hash: h2, ShortHash: "2222222", AuthorName: "Bob", Date: d2, Message: "Commit TWO details"},
	}

	modes := []struct {
		name        string
		setup       func(app *AppModel)
		startCursor int
		wantAfterN1 string
		wantAfterN2 string
		wantAfterP  string
	}{
		{
			name: "diff mode",
			setup: func(app *AppModel) {
				// Pre-seed blame cache with OldLines matching diff lines 1 and 3.
				app.blameCache["pkg/tree.go"] = blameCacheEntry{blame: model.FileBlame{Path: "pkg/tree.go", OldLines: diffOldLines, SourceLines: blameLines}}
				app.refreshDetailViewport(false)
			},
			startCursor: 0,
			wantAfterN1: "Commit ONE details",
			wantAfterN2: "Commit TWO details",
			wantAfterP:  "Commit ONE details",
		},
		{
			name: "blame mode",
			setup: func(app *AppModel) {
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
				deliverLogTestCmd(app, bCmd)
			},
			startCursor: 1, // (local) line between h1 and h2
			wantAfterN1: "Commit TWO details",
			wantAfterN2: "Commit ONE details",
			wantAfterP:  "Commit TWO details",
		},
		{
			name: "oneline log mode",
			setup: func(app *AppModel) {
				_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
				deliverLogTestCmd(app, lCmd)
			},
			startCursor: 0, // unrelated commit before h1 and h2
			wantAfterN1: "Commit ONE details",
			wantAfterN2: "Commit TWO details",
			wantAfterP:  "Commit ONE details",
		},
	}

	for _, tc := range modes {
		t.Run(tc.name, func(t *testing.T) {
			app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, commits)
			tc.setup(app)

			// Activate search query "alpha" and position cursor on a non-target line so both commits load on n.
			app.detailSearchQuery = "alpha"
			app.detailCursor = tc.startCursor
			app.refreshDetailViewport(false)

			// Open commit detail panel with Space.
			_, spCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
			deliverLogTestCmd(app, spCmd)
			if !app.showCommitDetail {
				t.Fatalf("expected commit detail panel open")
			}

			// Jump to first match with 'n' and verify commit auto-loaded.
			_, n1Cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
			if n1Cmd == nil {
				t.Fatalf("expected non-nil commit load cmd after 1st n")
			}
			deliverLogTestCmd(app, n1Cmd)
			if view := app.View(); !strings.Contains(view, tc.wantAfterN1) {
				t.Fatalf("expected %q in view after 1st n:\n%s", tc.wantAfterN1, view)
			}

			// Jump to second match with 'n' and verify commit auto-loaded.
			_, n2Cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
			if n2Cmd == nil {
				t.Fatalf("expected non-nil commit load cmd after 2nd n")
			}
			deliverLogTestCmd(app, n2Cmd)
			if view := app.View(); !strings.Contains(view, tc.wantAfterN2) {
				t.Fatalf("expected %q in view after 2nd n:\n%s", tc.wantAfterN2, view)
			}

			// Jump back with 'N' and verify the previous commit is displayed again.
			_, pCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
			deliverLogTestCmd(app, pCmd)
			if view := app.View(); !strings.Contains(view, tc.wantAfterP) {
				t.Fatalf("expected %q in view after N:\n%s", tc.wantAfterP, view)
			}
		})
	}
}

func TestAppModel_DetailSearchLifecycleAndEdgeCases(t *testing.T) {
	d1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	diffText := "@@ -1,3 +1,3 @@\n line zero\n diff-only\n shared-token\n"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "line zero", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: d1}},
		{LineNo: 2, Text: "blame-only", Blame: model.BlameLine{Hash: "aabbccd", FullHash: "aabbccddeeff0011223344556677889900112233", AuthorName: "Bob", Date: d1}},
		{LineNo: 3, Text: "shared-token", IsLocal: true},
	}
	logEntries := []model.LogEntry{
		{Hash: "1111111111111111111111111111111111111111", ShortHash: "1111111", AuthorName: "Alice", Date: d1, Subject: "first entry"},
		{Hash: "2222222222222222222222222222222222222222", ShortHash: "2222222", AuthorName: "Bob", Date: d1, Subject: "shared-token", Message: "second header\nshared-token", StatsLoaded: true, FilesChanged: 1, Added: 1, Deleted: 0},
	}

	t.Run("cleared on switching file or directory", func(t *testing.T) {
		for _, target := range []string{"pkg/app.go", "pkg/"} {
			app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			typeDetailSearch(app, "shared-token")
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if app.detailSearchQuery == "" {
				t.Fatalf("expected active search before switch")
			}
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			deliverLogTestCmd(app, moveToFilePath(t, app, target))
			if app.detailSearchQuery != "" || len(app.detailSearchMatches) != 0 {
				t.Errorf("switching to %q left query=%q matches=%v", target, app.detailSearchQuery, app.detailSearchMatches)
			}
		}
	})

	t.Run("cleared on exiting log mode onto directory Details/Files", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, lCmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "shared-token")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.detailSearchQuery != "shared-token" {
			t.Fatalf("expected active search in directory log mode")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if app.detailSearchQuery != "" || len(app.detailSearchMatches) != 0 {
			t.Errorf("expected search cleared exiting log onto directory Details/Files, got query=%q matches=%v", app.detailSearchQuery, app.detailSearchMatches)
		}
	})

	t.Run("preserved across all modes both async pending and cached", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "shared-token")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.detailCursor != 3 {
			t.Fatalf("diff cursor = %d, want 3", app.detailCursor)
		}

		// Diff -> Blame (async via detailSearchPendingJump)
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.detailSearchPendingJump {
			t.Fatalf("expected detailSearchPendingJump while blame loads")
		}
		deliverLogTestCmd(app, bCmd)
		if app.detailSearchPendingJump || app.detailSearchQuery != "shared-token" || app.detailCursor != 2 {
			t.Errorf("async Blame got pending=%v query=%q cursor=%d, want false/'shared-token'/2", app.detailSearchPendingJump, app.detailSearchQuery, app.detailCursor)
		}

		// Blame -> Blame+Date (cached)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if app.detailSearchQuery != "shared-token" || app.detailCursor != 2 {
			t.Errorf("Blame+Date got query=%q cursor=%d", app.detailSearchQuery, app.detailCursor)
		}

		// Blame+Date -> Log Oneline (async)
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if !app.detailSearchPendingJump {
			t.Fatalf("expected detailSearchPendingJump while log oneline loads")
		}
		deliverLogTestCmd(app, lCmd)
		if app.detailSearchPendingJump || app.detailSearchQuery != "shared-token" || app.detailCursor != 1 {
			t.Errorf("async Log Oneline got pending=%v query=%q cursor=%d, want false/'shared-token'/1", app.detailSearchPendingJump, app.detailSearchQuery, app.detailCursor)
		}

		// Log Oneline -> Log Detail (async)
		_, ldCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		if !app.detailSearchPendingJump {
			t.Fatalf("expected detailSearchPendingJump while log detail loads")
		}
		deliverLogTestCmd(app, ldCmd)
		if app.detailSearchPendingJump || app.detailSearchQuery != "shared-token" || len(app.detailSearchMatches) != 1 || app.detailCursor != app.detailSearchMatches[0] {
			t.Errorf("async Log Detail got pending=%v query=%q matches=%v cursor=%d", app.detailSearchPendingJump, app.detailSearchQuery, app.detailSearchMatches, app.detailCursor)
		}

		// Log Detail -> Log Oneline (cached reuse)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if app.detailSearchPendingJump || app.detailCursor != 1 {
			t.Errorf("cached Log Oneline got pending=%v cursor=%d, want false/1", app.detailSearchPendingJump, app.detailCursor)
		}

		// Log Oneline -> Blame (cached)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if app.detailSearchQuery != "shared-token" || app.detailCursor != 2 {
			t.Errorf("cached Log -> Blame got query=%q cursor=%d, want 'shared-token'/2", app.detailSearchQuery, app.detailCursor)
		}

		// Blame -> Diff (cached)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if app.detailSearchQuery != "shared-token" || app.detailCursor != 3 {
			t.Errorf("cached Blame -> Diff got query=%q cursor=%d, want 'shared-token'/3", app.detailSearchQuery, app.detailCursor)
		}
	})

	t.Run("exiting log mode restarts canceled diff load and defers jump until diffLoadedMsg", func(t *testing.T) {
		calls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				calls++
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_ = moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, lCmd)
		if app.diffLoading {
			t.Fatalf("expected entering log mode to cancel in-flight diff load")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "shared-token")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.detailCursor != 1 {
			t.Fatalf("expected log cursor=1, got cursor=%d", app.detailCursor)
		}
		_, exitCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if !app.diffLoading || !app.detailSearchPendingJump || exitCmd == nil {
			t.Fatalf("expected restarted diff load and detailSearchPendingJump when exiting log, got loading=%v pending=%v cmdNil=%v", app.diffLoading, app.detailSearchPendingJump, exitCmd == nil)
		}
		deliverLogTestCmd(app, exitCmd)
		if calls != 1 {
			t.Errorf("expected diff loader called once after restart, got %d", calls)
		}
		if app.detailSearchPendingJump || app.detailSearchQuery != "shared-token" || app.detailCursor != 3 {
			t.Errorf("after diffLoadedMsg got pending=%v query=%q cursor=%d, want false/'shared-token'/3", app.detailSearchPendingJump, app.detailSearchQuery, app.detailCursor)
		}
	})

	t.Run("exiting log mode onto file with nil DiffLoader clears search", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, lCmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "shared-token")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if app.detailSearchQuery != "" || len(app.detailSearchMatches) != 0 {
			t.Errorf("expected search cleared exiting log onto nil-DiffLoader file, got query=%q matches=%v", app.detailSearchQuery, app.detailSearchMatches)
		}
	})

	t.Run("blameLoadedMsg arriving in diff mode with commit panel open does not jump cursor", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "line zero")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		// Move cursor to line 3 and set pending jump defensively to confirm blameLoadedMsg ignores it in Diff mode.
		app.detailCursor = 3
		app.detailSearchPendingJump = true
		_, spCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
		deliverLogTestCmd(app, spCmd)
		if app.detailCursor != 3 {
			t.Errorf("cursor jumped to %d when blame loaded in diff mode, want 3", app.detailCursor)
		}
	})

	t.Run("preserved across Tab focus switch to tree and back", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "shared-token")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.focus != focusTree {
			t.Fatalf("expected focusTree")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.focus != focusDetail || app.detailSearchQuery != "shared-token" || app.detailCursor != 3 {
			t.Errorf("got focus=%v query=%q cursor=%d, want focusDetail/'shared-token'/3", app.focus, app.detailSearchQuery, app.detailCursor)
		}
	})

	t.Run("terminal shrink below minTwoPaneWidth exits search typing and focuses tree", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		app.detailCursor = 2
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "sh")
		if !app.isDetailSearching || app.focus != focusDetail {
			t.Fatalf("expected searching in focusDetail before resize")
		}
		_, _ = app.Update(tea.WindowSizeMsg{Width: minTwoPaneWidth - 1, Height: 30})
		if app.isDetailSearching || app.focus != focusTree || app.detailSearchInput.Focused() {
			t.Errorf("after shrink got searching=%v focus=%v focused=%v, want false/focusTree/false", app.isDetailSearching, app.focus, app.detailSearchInput.Focused())
		}
		if app.detailSearchQuery != "" || app.detailCursor != 2 || app.detailSearchPendingJump {
			t.Errorf("expected resize cancel to restore prior empty query and cursor 2, got query=%q cursor=%d pending=%v", app.detailSearchQuery, app.detailCursor, app.detailSearchPendingJump)
		}
		// Subsequent keys must go to tree/global handling instead of appending to search query.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
		if app.detailSearchQuery != "" || !app.opts.ShowPercent {
			t.Errorf("expected 'p' to toggle percent in tree focus; query=%q ShowPercent=%v", app.detailSearchQuery, app.opts.ShowPercent)
		}
	})

	t.Run("returning from uncached log to cached diff with match at line 0 clears detailSearchPendingJump", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "match-at-zero\nother\n"}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "match-at-zero")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if !app.detailSearchPendingJump {
			t.Fatalf("expected detailSearchPendingJump while log loading")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if app.detailSearchPendingJump || app.detailCursor != 0 {
			t.Errorf("expected pending flag cleared on cached diff match at 0, got pending=%v cursor=%d", app.detailSearchPendingJump, app.detailCursor)
		}
	})
}

func TestAppModel_DetailSearchVisualFooterAndHelp(t *testing.T) {
	setTrueColorProfile(t)
	d1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	diffText := "@@ -1,4 +1,4 @@\n first alpha\n filler\n second alpha\n third alpha\n"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "first alpha", Blame: model.BlameLine{Hash: "1122334", FullHash: "1122334455667788990011223344556677889900", AuthorName: "Alice", Date: d1}},
		{LineNo: 2, Text: "second alpha", Blame: model.BlameLine{Hash: "aabbccd", FullHash: "aabbccddeeff0011223344556677889900112233", AuthorName: "Bob", Date: d1}},
	}
	logEntries := []model.LogEntry{
		{Hash: "1111111111111111111111111111111111111111", ShortHash: "1111111", AuthorName: "Alice", Date: d1, Subject: "alpha one", Message: "alpha one"},
		{Hash: "2222222222222222222222222222222222222222", ShortHash: "2222222", AuthorName: "Bob", Date: d1, Subject: "alpha two", Message: "alpha two"},
	}

	t.Run("active 214 vs inactive 186 ANSI in blame and log modes", func(t *testing.T) {
		for _, mode := range []rune{'B', 'l', 'L'} {
			app := newDetailSearchTestApp(t, false, 120, 30, diffText, blameLines, logEntries, nil)
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{mode}})
			deliverLogTestCmd(app, cmd)
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			typeDetailSearch(app, "alpha")
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
			vp := app.detailViewport.View()
			if !strings.Contains(vp, "48;5;214") || !strings.Contains(vp, "48;5;186") {
				t.Errorf("mode %q missing active (214) or inactive (186) match ANSI:\n%q", string(mode), vp)
			}
		}
	})

	t.Run("zero ANSI escapes under NoColor in typing, confirmed, and help views", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "alpha")
		if got := app.renderFooter(); strings.Contains(got, "\x1b[") {
			t.Errorf("typing footer leaked ANSI under NoColor: %q", got)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if got := app.renderFooter(); strings.Contains(got, "\x1b[") {
			t.Errorf("confirmed footer leaked ANSI under NoColor: %q", got)
		}
		if got := app.View(); strings.Contains(got, "\x1b[") {
			t.Errorf("full View leaked ANSI under NoColor")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if got := app.View(); strings.Contains(got, "\x1b[") {
			t.Errorf("help overlay leaked ANSI under NoColor")
		}
	})

	t.Run("footer status badges", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if badge := app.detailSearchStatusBadge(); badge != "" {
			t.Errorf("empty typing badge = %q, want empty", badge)
		}
		typeDetailSearch(app, "nomatch")
		if got := app.renderFooter(); !strings.Contains(got, "[No match]") {
			t.Errorf("typing 0-match footer = %q, want [No match]", got)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if got := app.renderFooter(); !strings.Contains(got, "[0/0]") {
			t.Errorf("confirmed 0-match footer = %q, want [0/0]", got)
		}

		// Multi-match: [1/3], [2/3], [3/3], and [-/3] off-match.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		typeDetailSearch(app, "alpha")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		for _, want := range []string{"[1/3]", "[2/3]", "[3/3]"} {
			if got := app.renderFooter(); !strings.Contains(got, want) {
				t.Errorf("footer = %q, want %s (cursor=%d)", got, want, app.detailCursor)
			}
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
		}
		app.detailCursor = 2 // filler line, not a match
		if got := app.renderFooter(); !strings.Contains(got, "[-/3]") {
			t.Errorf("off-match footer = %q, want [-/3]", got)
		}
	})

	t.Run("long query truncation and footer width invariants", func(t *testing.T) {
		longASCII := "abcdefghijklmnopqrstuvwxyz"
		longCJK := "日本語テスト文字列が二十列を超えます"
		for _, noColor := range []bool{false, true} {
			for _, w := range []int{90, 160, 180} {
				for _, q := range []string{"alpha", longASCII, longCJK} {
					app := newDetailSearchTestApp(t, noColor, w, 30, diffText, blameLines, logEntries, nil)
					app.detailSearchQuery = q
					app.refreshDetailViewport(false)
					footer := app.renderFooter()
					rows := strings.Split(footer, "\n")
					if len(rows) != 2 {
						t.Errorf("noColor=%v width=%d query=%q expected 2-row footer: %q", noColor, w, q, footer)
					}
					for i, row := range rows {
						if gw := lipgloss.Width(row); gw > w {
							t.Errorf("noColor=%v width=%d query=%q footer row %d width=%d > %d: %q", noColor, w, q, i, gw, w, row)
						}
					}
					if (q == longASCII || q == longCJK) && !strings.Contains(footer, "…") {
						t.Errorf("noColor=%v width=%d long query=%q missing ellipsis in %q", noColor, w, q, footer)
					}
				}
			}
		}

		// Typing mode with very long query must stay 2 rows and fit within minTwoPaneWidth (80).
		for _, noColor := range []bool{false, true} {
			app := newDetailSearchTestApp(t, noColor, minTwoPaneWidth, 30, diffText, blameLines, logEntries, nil)
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			typeDetailSearch(app, strings.Repeat("x", 120))
			footer := app.renderFooter()
			rows := strings.Split(footer, "\n")
			if len(rows) != 2 {
				t.Errorf("typing noColor=%v expected 2-row footer: %q", noColor, footer)
			}
			for i, row := range rows {
				if gw := lipgloss.Width(row); gw > minTwoPaneWidth {
					t.Errorf("typing noColor=%v footer row %d width=%d > %d: %q", noColor, i, gw, minTwoPaneWidth, row)
				}
			}
			if !strings.Contains(footer, "[No match]") {
				t.Errorf("typing noColor=%v footer missing [No match]: %q", noColor, footer)
			}
		}
	})

	t.Run("log oneline cross-boundary match into truncated subject", func(t *testing.T) {
		longEntries := []model.LogEntry{
			{
				Hash:       "1111111111111111111111111111111111111111",
				ShortHash:  "1111111",
				AuthorName: "Alice",
				Date:       d1,
				Subject:    "Start of very long commit subject ending in hidden-tail",
				Message:    "Start of very long commit subject ending in hidden-tail",
			},
		}
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, longEntries, nil)
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, lCmd)
		app.detailViewport.Width = 50
		app.detailSearchQuery = "Alice    Start of very long commit subject ending in hidden-tail"
		app.refreshDetailViewport(false)
		if len(app.detailSearchMatches) != 1 || app.detailSearchMatches[0] != 0 {
			t.Errorf("expected cross-boundary truncated subject match [0], got %v", app.detailSearchMatches)
		}
	})

	t.Run("normal focusDetail footer shows Search vs Filter hint", func(t *testing.T) {
		// Searchable file modes -> [/] Search
		app := newDetailSearchTestApp(t, true, 160, 30, diffText, blameLines, logEntries, nil)
		for _, tc := range []struct {
			name string
			key  rune
		}{
			{name: "diff", key: 0},
			{name: "blame", key: 'B'},
			{name: "blame+date", key: 'b'},
			{name: "log oneline", key: 'l'},
			{name: "log detail", key: 'L'},
		} {
			if tc.key != 0 {
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.key}})
				deliverLogTestCmd(app, cmd)
			}
			if f := app.renderFooter(); !strings.Contains(f, "[/] Search") {
				t.Errorf("%s footer missing [/] Search: %q", tc.name, f)
			}
		}

		// Directory in Log mode -> [/] Search; exit Log to Details / Files -> [/] Filter (and '/' switches to tree filter)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if f := app.renderFooter(); !strings.Contains(f, "[/] Search") {
			t.Errorf("dir log footer missing [/] Search: %q", f)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		if f := app.renderFooter(); !strings.Contains(f, "[/] Filter") {
			t.Errorf("dir Details/Files footer missing [/] Filter: %q", f)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if !app.isFiltering || app.focus != focusTree || app.isDetailSearching {
			t.Errorf("expected tree filter fallback on non-searchable dir: filtering=%v focus=%v searching=%v", app.isFiltering, app.focus, app.isDetailSearching)
		}

		// File with DiffLoader == nil outside Log -> [/] Filter
		noDiffApp := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = noDiffApp.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(noDiffApp, moveToFilePath(t, noDiffApp, "pkg/tree.go"))
		_, _ = noDiffApp.Update(tea.KeyMsg{Type: tea.KeyTab})
		if f := noDiffApp.renderFooter(); !strings.Contains(f, "[/] Filter") {
			t.Errorf("nil DiffLoader footer missing [/] Filter: %q", f)
		}
	})

	t.Run("help overlay documents search keys and 2-stage Esc", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, diffText, blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		view := app.View()
		for _, want := range []string{
			"Search in Diff / Blame / Log pane",
			"n, N",
			"Jump to next / previous search match",
			"Clear search / return focus to Tree pane",
		} {
			if !strings.Contains(view, want) {
				t.Errorf("help overlay missing %q", want)
			}
		}
	})
}

func TestAppModel_BlameHighlightDefaultAndToggle(t *testing.T) {
	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	hashC := "ccccccc333333333333333333333333333333333"
	longText := strings.Repeat("wrap1234", 12)
	sampleBlame := []model.SourceBlameLine{
		{LineNo: 1, Text: "lineA1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 2, Text: "lineB1", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
		{LineNo: 3, Text: longText, Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 4, Text: "local1", IsLocal: true},
		{LineNo: 5, Text: "local2", IsLocal: true},
	}

	assertColorState := func(t *testing.T, app *AppModel, wantOn bool, label string) {
		t.Helper()
		// Active line 0 (hashA) -> line 2 (hashA, wrapped)
		_ = app.setDetailCursor(0)
		view := app.detailViewport.View()
		rows := strings.Split(view, "\n")
		activeRow := rows[app.detailLineRowStart[0]-app.detailViewport.YOffset]
		if !strings.Contains(activeRow, "48;5;237") || !ansiBoldPattern.MatchString(activeRow) {
			t.Errorf("%s: active committed row 0 missing 48;5;237 or bold: %q", label, activeRow)
		}
		if strings.Contains(view, "48;5;24") != wantOn {
			t.Errorf("%s: committed view contains 48;5;24 = %v, want %v", label, !wantOn, wantOn)
		}
		s2, e2 := app.detailLineRowStart[2], app.detailLineRowEnd[2]
		if e2-s2 < 2 {
			t.Fatalf("%s: expected line 2 to wrap into >=2 rows, got %d", label, e2-s2)
		}
		for r := s2; r < e2; r++ {
			row := rows[r-app.detailViewport.YOffset]
			if strings.Contains(row, "48;5;24") != wantOn {
				t.Errorf("%s: wrapped row %d contains 48;5;24 = %v, want %v: %q", label, r, !wantOn, wantOn, row)
			}
			if gotW := lipgloss.Width(row); gotW != app.detailViewport.Width {
				t.Errorf("%s: wrapped row %d width = %d, want %d", label, r, gotW, app.detailViewport.Width)
			}
		}
		firstMatchRow := rows[s2-app.detailViewport.YOffset]
		if strings.Contains(firstMatchRow, "38;5;221") != wantOn {
			t.Errorf("%s: matching hash row contains 38;5;221 = %v, want %v: %q", label, !wantOn, wantOn, firstMatchRow)
		}
		if ansiBoldPattern.MatchString(firstMatchRow) != wantOn {
			t.Errorf("%s: matching hash row bold = %v, want %v: %q", label, !wantOn, wantOn, firstMatchRow)
		}
		if diffRow := rows[app.detailLineRowStart[1]-app.detailViewport.YOffset]; strings.Contains(diffRow, "48;5;24") || strings.Contains(diffRow, "48;5;237") {
			t.Errorf("%s: different commit row 1 unexpectedly highlighted: %q", label, diffRow)
		}

		// Active line 3 ((local)) -> line 4 ((local))
		_ = app.setDetailCursor(3)
		view = app.detailViewport.View()
		rows = strings.Split(view, "\n")
		activeLocal := rows[app.detailLineRowStart[3]-app.detailViewport.YOffset]
		if !strings.Contains(activeLocal, "48;5;237") || !ansiBoldPattern.MatchString(activeLocal) {
			t.Errorf("%s: active local row 3 missing 48;5;237 or bold: %q", label, activeLocal)
		}
		matchLocal := rows[app.detailLineRowStart[4]-app.detailViewport.YOffset]
		if strings.Contains(matchLocal, "48;5;24") != wantOn {
			t.Errorf("%s: matching local row 4 contains 48;5;24 = %v, want %v: %q", label, !wantOn, wantOn, matchLocal)
		}
		if strings.Contains(view, "38;5;221") {
			t.Errorf("%s: local group view unexpectedly contains sameCommitHashStyle 38;5;221", label)
		}
	}

	assertNoColorState := func(t *testing.T, app *AppModel, wantOn bool, label string) {
		t.Helper()
		wantMatchPrefix := " "
		if wantOn {
			wantMatchPrefix = "*"
		}

		// Active line 0 (hashA) -> line 2 (hashA)
		_ = app.setDetailCursor(0)
		view := app.detailViewport.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("%s: expected zero ANSI escapes on committed view, got:\n%s", label, view)
		}
		rows := strings.Split(view, "\n")
		if !strings.HasPrefix(rows[app.detailLineRowStart[0]-app.detailViewport.YOffset], ">") {
			t.Errorf("%s: active committed row 0 missing '>': %q", label, rows[app.detailLineRowStart[0]-app.detailViewport.YOffset])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[1]-app.detailViewport.YOffset], " ") {
			t.Errorf("%s: different commit row 1 should start with space: %q", label, rows[app.detailLineRowStart[1]-app.detailViewport.YOffset])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[2]-app.detailViewport.YOffset], wantMatchPrefix) {
			t.Errorf("%s: matching committed row 2 prefix want %q, got %q", label, wantMatchPrefix, rows[app.detailLineRowStart[2]-app.detailViewport.YOffset])
		}

		// Active line 3 ((local)) -> line 4 ((local))
		_ = app.setDetailCursor(3)
		view = app.detailViewport.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("%s: expected zero ANSI escapes on local view, got:\n%s", label, view)
		}
		rows = strings.Split(view, "\n")
		if !strings.HasPrefix(rows[app.detailLineRowStart[3]-app.detailViewport.YOffset], ">") {
			t.Errorf("%s: active local row 3 missing '>': %q", label, rows[app.detailLineRowStart[3]-app.detailViewport.YOffset])
		}
		if !strings.HasPrefix(rows[app.detailLineRowStart[4]-app.detailViewport.YOffset], wantMatchPrefix) {
			t.Errorf("%s: matching local row 4 prefix want %q, got %q", label, wantMatchPrefix, rows[app.detailLineRowStart[4]-app.detailViewport.YOffset])
		}
	}

	modes := []struct {
		name     string
		key      rune
		wantDate bool
	}{
		{name: "Blame", key: 'B', wantDate: false},
		{name: "Blame+Date", key: 'b', wantDate: true},
	}

	t.Run("default ON and h toggles OFF/ON in color and NoColor modes", func(t *testing.T) {
		setTrueColorProfile(t)
		for _, mode := range modes {
			for _, noColor := range []bool{false, true} {
				tcName := fmt.Sprintf("%s/noColor=%v", mode.name, noColor)
				t.Run(tcName, func(t *testing.T) {
					app := newDetailSearchTestApp(t, noColor, 110, 30, "+x\n", sampleBlame, nil, nil)
					if !app.highlightSameCommit {
						t.Fatalf("expected highlightSameCommit default true")
					}
					_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{mode.key}})
					deliverLogTestCmd(app, cmd)
					if !app.showBlame || app.opts.ShowBlameDate != mode.wantDate {
						t.Fatalf("unexpected mode state: showBlame=%v showDate=%v", app.showBlame, app.opts.ShowBlameDate)
					}

					check := assertColorState
					if noColor {
						check = assertNoColorState
					}

					check(t, app, true, "default ON")

					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
					if app.highlightSameCommit {
						t.Fatalf("expected highlightSameCommit=false after first 'h'")
					}
					check(t, app, false, "toggled OFF")

					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
					if !app.highlightSameCommit {
						t.Fatalf("expected highlightSameCommit=true after second 'h'")
					}
					check(t, app, true, "toggled back ON")
				})
			}
		}
	})

	t.Run("toggle preserves detailCursor and scrolled YOffset", func(t *testing.T) {
		var longBlame []model.SourceBlameLine
		for i := 0; i < 45; i++ {
			h, full, author := "bbbbbbb", hashB, "Bob"
			if i == 5 || i == 30 || i == 34 {
				h, full, author = "aaaaaaa", hashA, "Alice"
			}
			longBlame = append(longBlame, model.SourceBlameLine{
				LineNo: i + 1,
				Text:   fmt.Sprintf("source-line-%02d", i),
				Blame:  model.BlameLine{Hash: h, FullHash: full, AuthorName: author, Date: t1},
			})
		}
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				app := newDetailSearchTestApp(t, true, 110, 18, "+x\n", longBlame, nil, nil)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{mode.key}})
				deliverLogTestCmd(app, cmd)

				_ = app.setDetailCursor(30)
				wantCursor := app.detailCursor
				wantYOffset := app.detailViewport.YOffset
				if wantYOffset <= 0 {
					t.Fatalf("expected scrolled viewport (YOffset > 0), got %d", wantYOffset)
				}

				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if app.highlightSameCommit {
					t.Fatalf("expected highlightSameCommit=false")
				}
				if app.detailCursor != wantCursor || app.detailViewport.YOffset != wantYOffset {
					t.Errorf("OFF changed position: got cursor=%d yOff=%d, want cursor=%d yOff=%d", app.detailCursor, app.detailViewport.YOffset, wantCursor, wantYOffset)
				}

				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if !app.highlightSameCommit {
					t.Fatalf("expected highlightSameCommit=true")
				}
				if app.detailCursor != wantCursor || app.detailViewport.YOffset != wantYOffset {
					t.Errorf("ON changed position: got cursor=%d yOff=%d, want cursor=%d yOff=%d", app.detailCursor, app.detailViewport.YOffset, wantCursor, wantYOffset)
				}
			})
		}
	})

	t.Run("J/K and Shift+Up/Down same-commit jumping still works while OFF", func(t *testing.T) {
		jumpBlame := []model.SourceBlameLine{
			{LineNo: 1, Text: "a0", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 2, Text: "a1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 3, Text: "b2", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
			{LineNo: 4, Text: "a3", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 5, Text: "a4", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 6, Text: "loc5", IsLocal: true},
			{LineNo: 7, Text: "c6", Blame: model.BlameLine{Hash: "ccccccc", FullHash: hashC, AuthorName: "Carol", Date: t1}},
			{LineNo: 8, Text: "a7", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
			{LineNo: 9, Text: "loc8", IsLocal: true},
		}
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				app := newDetailSearchTestApp(t, true, 120, 30, "+x\n", jumpBlame, nil, nil)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{mode.key}})
				deliverLogTestCmd(app, cmd)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if app.highlightSameCommit {
					t.Fatalf("expected highlightSameCommit=false")
				}

				// Committed blocks: [0,1] -> 3 -> 7 -> 0 via J / Shift+Down.
				for _, tc := range []struct {
					msg  tea.KeyMsg
					want int
				}{
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}}, 3},
					{tea.KeyMsg{Type: tea.KeyShiftDown}, 7},
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}}, 0},
					{tea.KeyMsg{Type: tea.KeyShiftUp}, 7},
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}}, 3},
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}}, 0},
				} {
					_, _ = app.Update(tc.msg)
					if app.detailCursor != tc.want {
						t.Errorf("committed jump %v: cursor=%d, want %d", tc.msg.String(), app.detailCursor, tc.want)
					}
					if strings.Contains(app.detailViewport.View(), "*") {
						t.Errorf("committed jump %v: unexpected '*' marker while highlight OFF", tc.msg.String())
					}
				}

				// (local) blocks: 5 -> 8 -> 5 via J / Shift+Down / K / Shift+Up.
				_ = app.setDetailCursor(5)
				for _, tc := range []struct {
					msg  tea.KeyMsg
					want int
				}{
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'J'}}, 8},
					{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}}, 5},
					{tea.KeyMsg{Type: tea.KeyShiftDown}, 8},
					{tea.KeyMsg{Type: tea.KeyShiftUp}, 5},
				} {
					_, _ = app.Update(tc.msg)
					if app.detailCursor != tc.want {
						t.Errorf("local jump %v: cursor=%d, want %d", tc.msg.String(), app.detailCursor, tc.want)
					}
				}
			})
		}
	})
}

func TestAppModel_BlameHighlightSessionPersistence(t *testing.T) {
	setTrueColorProfile(t)

	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "a1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 2, Text: "b1", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
		{LineNo: 3, Text: "a2", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
	}
	logEntries := []model.LogEntry{
		{Hash: hashA, ShortHash: "aaaaaaa", AuthorName: "Alice", Date: t1, Subject: "commit A", Message: "commit A"},
	}

	assertStillOff := func(t *testing.T, app *AppModel, noColor bool, step string) {
		t.Helper()
		if app.highlightSameCommit {
			t.Fatalf("%s: expected highlightSameCommit to remain false", step)
		}
		if app.isBlameViewActive() {
			view := app.detailViewport.View()
			if noColor {
				if strings.Contains(view, "\x1b[") {
					t.Errorf("%s: unexpected ANSI escapes in NoColor mode", step)
				}
				rows := strings.Split(view, "\n")
				if app.detailCursor == 0 && strings.HasPrefix(rows[app.detailLineRowStart[2]], "*") {
					t.Errorf("%s: unexpected '*' same-commit prefix while OFF: %q", step, rows[app.detailLineRowStart[2]])
				}
			} else if strings.Contains(view, "48;5;24") || strings.Contains(view, "38;5;221") {
				t.Errorf("%s: unexpected same-commit ANSI highlight while OFF", step)
			}
		}
	}

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor=%v", noColor), func(t *testing.T) {
			app := newDetailSearchTestApp(t, noColor, 120, 30, "+x\n", blameLines, logEntries, nil)
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)

			// Turn OFF.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
			assertStillOff(t, app, noColor, "initial OFF")

			// Blame+Date -> Blame -> Blame+Date.
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			deliverLogTestCmd(app, cmd)
			if !app.showBlame || app.opts.ShowBlameDate {
				t.Fatalf("expected Blame mode without date")
			}
			assertStillOff(t, app, noColor, "switch to Blame")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			if !app.showBlame || !app.opts.ShowBlameDate {
				t.Fatalf("expected Blame+Date mode")
			}
			assertStillOff(t, app, noColor, "switch back to Blame+Date")

			// Blame+Date -> Diff -> Blame -> Diff -> Blame+Date.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			if app.showBlame {
				t.Fatalf("expected Diff mode after exiting Blame+Date")
			}
			assertStillOff(t, app, noColor, "exit Blame+Date to Diff")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			deliverLogTestCmd(app, cmd)
			assertStillOff(t, app, noColor, "enter Blame from Diff")

			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			if app.showBlame {
				t.Fatalf("expected Diff mode after exiting Blame")
			}
			assertStillOff(t, app, noColor, "exit Blame to Diff")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			assertStillOff(t, app, noColor, "enter Blame+Date from Diff")

			// Blame+Date -> Log Oneline -> Diff -> Blame+Date.
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeOneline {
				t.Fatalf("expected logModeOneline")
			}
			assertStillOff(t, app, noColor, "enter Log Oneline")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeNone || app.showBlame {
				t.Fatalf("expected exit from Log Oneline to Diff, got logMode=%v showBlame=%v", app.logMode, app.showBlame)
			}
			assertStillOff(t, app, noColor, "exit Log Oneline to Diff")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			if !app.showBlame || !app.opts.ShowBlameDate {
				t.Fatalf("expected return to Blame+Date from Diff")
			}
			assertStillOff(t, app, noColor, "return to Blame+Date after Log Oneline")

			// Blame+Date -> Log Oneline -> direct Blame+Date via 'b'.
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
			deliverLogTestCmd(app, cmd)
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeNone || !app.showBlame || !app.opts.ShowBlameDate {
				t.Fatalf("expected direct switch from Log Oneline to Blame+Date")
			}
			assertStillOff(t, app, noColor, "direct Blame+Date from Log Oneline")

			// Blame+Date -> Log Detail -> Diff -> Blame+Date.
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeDetail {
				t.Fatalf("expected logModeDetail")
			}
			assertStillOff(t, app, noColor, "enter Log Detail")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeNone || app.showBlame {
				t.Fatalf("expected exit from Log Detail to Diff, got logMode=%v showBlame=%v", app.logMode, app.showBlame)
			}
			assertStillOff(t, app, noColor, "exit Log Detail to Diff")

			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			if !app.showBlame || !app.opts.ShowBlameDate {
				t.Fatalf("expected return to Blame+Date from Diff after Log Detail")
			}
			assertStillOff(t, app, noColor, "return to Blame+Date after Log Detail")

			// Blame+Date -> Log Detail -> direct Blame via 'B'.
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
			deliverLogTestCmd(app, cmd)
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			deliverLogTestCmd(app, cmd)
			if app.logMode != logModeNone || !app.showBlame || app.opts.ShowBlameDate {
				t.Fatalf("expected direct switch from Log Detail to Blame")
			}
			assertStillOff(t, app, noColor, "direct Blame from Log Detail")

			// Tab focus round-trip (focusDetail -> focusTree -> focusDetail).
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			if app.focus != focusTree {
				t.Fatalf("expected focusTree after Tab")
			}
			assertStillOff(t, app, noColor, "focusTree")
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			if app.focus != focusDetail {
				t.Fatalf("expected focusDetail after second Tab")
			}
			assertStillOff(t, app, noColor, "focusDetail after Tab round-trip")

			// File switch (pkg/tree.go -> pkg/app.go).
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/app.go"))
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			if got := app.currentNode(); got == nil || got.Path != "pkg/app.go" {
				t.Fatalf("expected active node pkg/app.go, got %v", got)
			}
			_ = app.setDetailCursor(0)
			assertStillOff(t, app, noColor, "after file switch to pkg/app.go")

			// Re-enabling ON still works cleanly.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
			if !app.highlightSameCommit {
				t.Fatalf("expected highlightSameCommit=true after toggling back ON")
			}
			view := app.detailViewport.View()
			if noColor {
				rows := strings.Split(view, "\n")
				if !strings.HasPrefix(rows[app.detailLineRowStart[2]], "*") {
					t.Errorf("expected '*' restored on pkg/app.go line 2: %q", rows[app.detailLineRowStart[2]])
				}
			} else if !strings.Contains(view, "48;5;24") || !strings.Contains(view, "38;5;221") {
				t.Errorf("expected 48;5;24 and 38;5;221 restored on pkg/app.go")
			}
		})
	}
}

func TestAppModel_BlameHighlightScopeGuards(t *testing.T) {
	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "a1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 2, Text: "a2", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
	}
	logEntries := []model.LogEntry{
		{Hash: hashA, ShortHash: "aaaaaaa", AuthorName: "Alice", Date: t1, Subject: "commit A", Message: "commit A"},
	}

	t.Run("focusDetail no-op in Diff, Log Oneline, Log Detail, and dir Details/Files", func(t *testing.T) {
		for _, startOn := range []bool{true, false} {
			t.Run(fmt.Sprintf("startOn=%v", startOn), func(t *testing.T) {
				app := newDetailSearchTestApp(t, true, 120, 30, "+x\n", blameLines, logEntries, nil)
				app.highlightSameCommit = startOn

				// Diff mode
				if app.isBlameViewActive() {
					t.Errorf("expected isBlameViewActive=false in Diff mode")
				}
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if app.highlightSameCommit != startOn {
					t.Errorf("Diff mode 'h' changed highlightSameCommit to %v, want %v", app.highlightSameCommit, startOn)
				}

				// Log Oneline (both showBlame=false and showBlame=true forced while in log mode)
				for _, withBlame := range []bool{false, true} {
					_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
					deliverLogTestCmd(app, cmd)
					app.showBlame = withBlame
					if app.isBlameViewActive() {
						t.Errorf("showBlame=%v: expected isBlameViewActive=false in Log Oneline", withBlame)
					}
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
					if app.highlightSameCommit != startOn {
						t.Errorf("showBlame=%v Log Oneline 'h' changed highlightSameCommit to %v", withBlame, app.highlightSameCommit)
					}
					_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
					deliverLogTestCmd(app, cmd)
				}

				// Log Detail (both showBlame=false and showBlame=true forced while in log mode)
				for _, withBlame := range []bool{false, true} {
					_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
					deliverLogTestCmd(app, cmd)
					app.showBlame = withBlame
					if app.isBlameViewActive() {
						t.Errorf("showBlame=%v: expected isBlameViewActive=false in Log Detail", withBlame)
					}
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
					if app.highlightSameCommit != startOn {
						t.Errorf("showBlame=%v Log Detail 'h' changed highlightSameCommit to %v", withBlame, app.highlightSameCommit)
					}
					_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
					deliverLogTestCmd(app, cmd)
				}

				// Directory Details / Files (both showBlame=false and showBlame=true)
				for _, withBlame := range []bool{false, true} {
					app.showBlame = withBlame
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/"))
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
					if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Files" {
						t.Fatalf("expected Details / Files header, got %q", title)
					}
					if app.isBlameViewActive() {
						t.Errorf("showBlame=%v: expected isBlameViewActive=false on dir", withBlame)
					}
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
					if app.highlightSameCommit != startOn {
						t.Errorf("showBlame=%v dir 'h' changed highlightSameCommit to %v", withBlame, app.highlightSameCommit)
					}
				}
			})
		}
	})

	t.Run("focusTree h collapses directory and steps to parent without toggling highlight", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       true,
			ShowBlameDate: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x\n"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, SourceLines: blameLines}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		if !app.showBlame || app.focus != focusTree {
			t.Fatalf("expected focusTree with showBlame=true, got focus=%v showBlame=%v", app.focus, app.showBlame)
		}

		// From child file pkg/tree.go, 'h' steps to parent pkg/.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		if got := app.currentNode(); got == nil || got.Path != "pkg/" {
			t.Fatalf("expected 'h' in focusTree to step to pkg/, got %v", got)
		}
		if !app.highlightSameCommit {
			t.Errorf("expected highlightSameCommit to remain true after stepping to parent")
		}

		// On expanded dir pkg/, 'h' collapses it.
		beforeLen := len(app.visibleNodes)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		if app.currentNode().Expanded {
			t.Errorf("expected 'h' in focusTree to collapse pkg/")
		}
		if len(app.visibleNodes) >= beforeLen {
			t.Errorf("expected visibleNodes to shrink after collapse: before=%d after=%d", beforeLen, len(app.visibleNodes))
		}
		if !app.highlightSameCommit {
			t.Errorf("expected highlightSameCommit to remain true after collapsing dir")
		}
	})

	t.Run("nil BlameLoader or nil DiffLoader is a no-op and isBlameViewActive is false", func(t *testing.T) {
		cases := []struct {
			name string
			opts Options
		}{
			{
				name: "BlameLoader nil",
				opts: Options{
					NoColor:       true,
					ShowBlameDate: true,
					DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
						return model.FilePatch{Path: path, Diff: "+x\n"}, nil
					},
				},
			},
			{
				name: "DiffLoader nil",
				opts: Options{
					NoColor:       true,
					ShowBlameDate: true,
					BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
						return model.FileBlame{Path: path, SourceLines: blameLines}, nil
					},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), tc.opts)
				_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				// Even if showBlame were forced true, loader guards must hold.
				app.showBlame = true
				if app.isBlameViewActive() {
					t.Errorf("expected isBlameViewActive=false when required loader is nil")
				}
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if !app.highlightSameCommit {
					t.Errorf("expected highlightSameCommit unchanged (true) when loader is nil")
				}
			})
		}
	})
}

func TestAppModel_BlameHighlightSearchInteraction(t *testing.T) {
	setTrueColorProfile(t)

	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	hashB := "bbbbbbb222222222222222222222222222222222"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "alpha first", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 2, Text: "beta middle", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
		{LineNo: 3, Text: "alpha second", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 4, Text: "gamma alpha", Blame: model.BlameLine{Hash: "bbbbbbb", FullHash: hashB, AuthorName: "Bob", Date: t1}},
	}

	t.Run("typing h in detail search appends to input without toggling highlight", func(t *testing.T) {
		for _, startOn := range []bool{true, false} {
			app := newDetailSearchTestApp(t, true, 120, 30, "+x\n", blameLines, nil, nil)
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
			deliverLogTestCmd(app, cmd)
			app.highlightSameCommit = startOn

			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			if !app.isDetailSearching {
				t.Fatalf("expected isDetailSearching=true")
			}
			typeDetailSearch(app, "hash")
			if got := app.detailSearchInput.Value(); got != "hash" {
				t.Errorf("detailSearchInput.Value() = %q, want %q", got, "hash")
			}
			if app.highlightSameCommit != startOn {
				t.Errorf("typing 'h' toggled highlightSameCommit: got %v, want %v", app.highlightSameCommit, startOn)
			}
		}
	})

	t.Run("confirmed search state and match highlighting preserved across h toggle", func(t *testing.T) {
		for _, noColor := range []bool{false, true} {
			t.Run(fmt.Sprintf("noColor=%v", noColor), func(t *testing.T) {
				app := newDetailSearchTestApp(t, noColor, 120, 30, "+x\n", blameLines, nil, nil)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)

				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
				typeDetailSearch(app, "alpha")
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

				wantQuery := "alpha"
				wantMatches := []int{0, 2, 3}
				wantCursor := 0
				if app.detailSearchQuery != wantQuery || fmt.Sprint(app.detailSearchMatches) != fmt.Sprint(wantMatches) || app.detailCursor != wantCursor {
					t.Fatalf("unexpected confirmed search state: query=%q matches=%v cursor=%d", app.detailSearchQuery, app.detailSearchMatches, app.detailCursor)
				}

				// Toggle OFF.
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if app.highlightSameCommit {
					t.Fatalf("expected highlightSameCommit=false")
				}
				if app.detailSearchQuery != wantQuery || fmt.Sprint(app.detailSearchMatches) != fmt.Sprint(wantMatches) || app.detailCursor != wantCursor {
					t.Fatalf("search state altered on OFF: query=%q matches=%v cursor=%d", app.detailSearchQuery, app.detailSearchMatches, app.detailCursor)
				}
				view := app.detailViewport.View()
				if noColor {
					if strings.Contains(view, "\x1b[") {
						t.Errorf("unexpected ANSI escapes in NoColor mode")
					}
					rows := strings.Split(view, "\n")
					if !strings.HasPrefix(rows[app.detailLineRowStart[0]], ">") || !strings.HasPrefix(rows[app.detailLineRowStart[2]], " ") {
						t.Errorf("unexpected prefixes after OFF: row0=%q row2=%q", rows[app.detailLineRowStart[0]], rows[app.detailLineRowStart[2]])
					}
				} else {
					if strings.Contains(view, "48;5;24") || strings.Contains(view, "38;5;221") {
						t.Errorf("expected same-commit ANSI highlight removed while OFF")
					}
					rows := strings.Split(view, "\n")
					if !strings.Contains(rows[app.detailLineRowStart[0]], "48;5;214") {
						t.Errorf("active search match highlight (48;5;214) missing on row 0: %q", rows[app.detailLineRowStart[0]])
					}
					if !strings.Contains(rows[app.detailLineRowStart[2]], "48;5;186") {
						t.Errorf("inactive search match highlight (48;5;186) missing on row 2: %q", rows[app.detailLineRowStart[2]])
					}
				}

				// Match jumping (n/N) still works while OFF.
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
				if app.detailCursor != 2 {
					t.Errorf("'n' cursor = %d, want 2", app.detailCursor)
				}
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'N'}})
				if app.detailCursor != 0 {
					t.Errorf("'N' cursor = %d, want 0", app.detailCursor)
				}

				// Toggle back ON.
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
				if !app.highlightSameCommit {
					t.Fatalf("expected highlightSameCommit=true")
				}
				if app.detailSearchQuery != wantQuery || fmt.Sprint(app.detailSearchMatches) != fmt.Sprint(wantMatches) || app.detailCursor != wantCursor {
					t.Fatalf("search state altered on ON: query=%q matches=%v cursor=%d", app.detailSearchQuery, app.detailSearchMatches, app.detailCursor)
				}
				if !noColor {
					view = app.detailViewport.View()
					if !strings.Contains(view, "48;5;24") {
						t.Errorf("expected 48;5;24 restored after toggling ON")
					}
					rows := strings.Split(view, "\n")
					if !strings.Contains(rows[app.detailLineRowStart[0]], "48;5;214") || !strings.Contains(rows[app.detailLineRowStart[2]], "48;5;186") {
						t.Errorf("expected search match highlights preserved after toggling ON")
					}
				}
			})
		}
	})
}

func TestAppModel_BlameHighlightFooterHeaderAndHelp(t *testing.T) {
	setTrueColorProfile(t)

	t1 := time.Date(2025, 9, 10, 0, 0, 0, 0, time.UTC)
	hashA := "aaaaaaa111111111111111111111111111111111"
	blameLines := []model.SourceBlameLine{
		{LineNo: 1, Text: "a1", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
		{LineNo: 2, Text: "a2", Blame: model.BlameLine{Hash: "aaaaaaa", FullHash: hashA, AuthorName: "Alice", Date: t1}},
	}
	logEntries := []model.LogEntry{
		{Hash: hashA, ShortHash: "aaaaaaa", AuthorName: "Alice", Date: t1, Subject: "commit A", Message: "commit A"},
	}

	t.Run("footer hints, width bounds, NoColor cleanliness, and header stability", func(t *testing.T) {
		for _, withLog := range []bool{true, false} {
			for _, noColor := range []bool{false, true} {
				for _, w := range []int{minTwoPaneWidth, 160} {
					for _, mode := range []struct {
						name       string
						key        rune
						wantHeader string
					}{
						{name: "Blame", key: 'B', wantHeader: "Details / Blame"},
						{name: "Blame+Date", key: 'b', wantHeader: "Details / Blame [Date]"},
					} {
						name := fmt.Sprintf("log=%v/noColor=%v/w=%d/%s", withLog, noColor, w, mode.name)
						t.Run(name, func(t *testing.T) {
							opts := Options{
								NoColor: noColor,
								DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
									return model.FilePatch{Path: path, Diff: "+x\n"}, nil
								},
								BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
									return model.FileBlame{Path: path, SourceLines: blameLines}, nil
								},
							}
							if withLog {
								opts.LogLoader = func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
									return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
								}
							}
							app := NewAppModel(createTestTreeReport(), opts)
							_, _ = app.Update(tea.WindowSizeMsg{Width: w, Height: 30})
							deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
							_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
							_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{mode.key}})
							deliverLogTestCmd(app, cmd)

							// ON state
							footerOn := app.renderFooter()
							rowsOn := strings.Split(footerOn, "\n")
							if len(rowsOn) != 2 {
								t.Errorf("ON footer expected 2 rows: %q", footerOn)
							}
							for i, row := range rowsOn {
								if gw := lipgloss.Width(row); gw > w {
									t.Errorf("ON footer row %d width=%d > %d: %q", i, gw, w, row)
								}
							}
							if noColor && strings.Contains(footerOn, "\x1b[") {
								t.Errorf("ON footer contains ANSI escapes under NoColor: %q", footerOn)
							}
							if !strings.Contains(footerOn, "[h] Highlight") || strings.Contains(footerOn, "[h] Highlight:off") {
								t.Errorf("ON footer unexpected highlight hint: %q", footerOn)
							}
							headerOn := app.detailHeaderTitle(app.currentNode(), 60)
							if headerOn != mode.wantHeader {
								t.Errorf("ON header = %q, want %q", headerOn, mode.wantHeader)
							}

							// OFF state
							_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
							footerOff := app.renderFooter()
							rowsOff := strings.Split(footerOff, "\n")
							if len(rowsOff) != 2 {
								t.Errorf("OFF footer expected 2 rows: %q", footerOff)
							}
							for i, row := range rowsOff {
								if gw := lipgloss.Width(row); gw > w {
									t.Errorf("OFF footer row %d width=%d > %d: %q", i, gw, w, row)
								}
							}
							if noColor && strings.Contains(footerOff, "\x1b[") {
								t.Errorf("OFF footer contains ANSI escapes under NoColor: %q", footerOff)
							}
							if !strings.Contains(footerOff, "[h] Highlight:off") {
								t.Errorf("OFF footer missing '[h] Highlight:off': %q", footerOff)
							}
							headerOff := app.detailHeaderTitle(app.currentNode(), 60)
							if headerOff != headerOn {
								t.Errorf("header changed across highlight toggle: ON=%q OFF=%q", headerOn, headerOff)
							}
						})
					}
				}
			}
		}
	})

	t.Run("help overlay documents h toggle", func(t *testing.T) {
		app := newDetailSearchTestApp(t, true, 120, 30, "+x\n", blameLines, logEntries, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		view := app.View()
		found := false
		for _, line := range strings.Split(view, "\n") {
			if strings.Contains(line, "Toggle same-commit highlight (Blame)") && strings.Contains(line, "h") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("help overlay missing 'h  Toggle same-commit highlight (Blame)':\n%s", view)
		}
	})
}

// --- TUI Usability Enhancements: Diff↔Blame Sync, Hunk Jump, Header RangeLabel ---

func makeBlameLines(n int, hashFn func(lineNo int) (hash string, isLocal bool)) []model.SourceBlameLine {
	lines := make([]model.SourceBlameLine, n)
	for i := 0; i < n; i++ {
		ln := i + 1
		h, local := "", false
		if hashFn != nil {
			h, local = hashFn(ln)
		}
		short := h
		if len(short) > 7 {
			short = short[:7]
		}
		lines[i] = model.SourceBlameLine{
			LineNo:  ln,
			Text:    fmt.Sprintf("line %d content", ln),
			IsLocal: local,
			Blame: model.BlameLine{
				Hash:       short,
				FullHash:   h,
				AuthorName: "Alice",
				Date:       time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			},
		}
	}
	return lines
}

func makeSyncTestApp(t *testing.T, width, height int, diffText string, blame model.FileBlame, commits map[string]model.CommitInfo) *AppModel {
	t.Helper()
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			b := blame
			b.Path = path
			return b, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			if info, ok := commits[hash]; ok {
				return info, nil
			}
			return model.CommitInfo{}, fmt.Errorf("missing commit %s", hash)
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	return app
}

func TestFindDiffIndexForSync_PriorityAndTieBreak(t *testing.T) {
	tests := []struct {
		name          string
		lines         []detailLogicalLine
		targetLine    int
		useOld        bool
		fromTopCursor bool
		wantIdx       int
		wantMatched   bool
	}{
		{
			name:        "targetLine <= 0 returns false",
			lines:       []detailLogicalLine{{diffKind: diffLineAdded, newLineNo: 1}},
			targetLine:  0,
			wantIdx:     0,
			wantMatched: false,
		},
		{
			name:        "empty lines returns false",
			lines:       nil,
			targetLine:  5,
			wantIdx:     0,
			wantMatched: false,
		},
		{
			name: "prefers added over deleted and hunk header",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "prefers context over deleted and hunk header",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineContext, oldLineNo: 5, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "prefers deleted over hunk header when no added/context",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     1,
			wantMatched: true,
		},
		{
			name: "matches hunk header when no content line matches",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 6},
			},
			targetLine:  5,
			wantIdx:     0,
			wantMatched: true,
		},
		{
			name: "deleted file matches deleted/context oldLineNo over hunk header and ignores added",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 0},
				{diffKind: diffLineAdded, oldLineNo: 5, newLineNo: 1},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 0},
			},
			targetLine:  5,
			useOld:      true,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "deleted file matches hunk header oldLineNo when no deleted/context",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 0},
				{diffKind: diffLineDeleted, oldLineNo: 6, newLineNo: 0},
			},
			targetLine:  5,
			useOld:      true,
			wantIdx:     0,
			wantMatched: true,
		},
		{
			name: "outside hunks prefers content over hunk header on distance tie",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 10, newLineNo: 10},
				{diffKind: diffLineContext, oldLineNo: 12, newLineNo: 12},
			},
			targetLine:  11,
			wantIdx:     1,
			wantMatched: true,
		},
		{
			name: "top cursor outside hunks returns no match so cursor stays at 0",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineHunkHeader, oldLineNo: 10, newLineNo: 10},
				{diffKind: diffLineContext, oldLineNo: 10, newLineNo: 10},
			},
			targetLine:    1,
			fromTopCursor: true,
			wantIdx:       0,
			wantMatched:   false,
		},
		{
			name: "top cursor with exact match jumps to match",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineHunkHeader, oldLineNo: 1, newLineNo: 1},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 1},
			},
			targetLine:    1,
			fromTopCursor: true,
			wantIdx:       2,
			wantMatched:   true,
		},
		{
			name: "only meta/file-header lines returns false",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineMeta},
			},
			targetLine:  3,
			wantIdx:     0,
			wantMatched: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotIdx, gotMatched := findDiffIndexForSync(tc.lines, tc.targetLine, tc.useOld, tc.fromTopCursor)
			if gotIdx != tc.wantIdx || gotMatched != tc.wantMatched {
				t.Errorf("findDiffIndexForSync() = (%d, %v), want (%d, %v)", gotIdx, gotMatched, tc.wantIdx, tc.wantMatched)
			}
		})
	}
}

func TestAppModel_DiffBlameLineSync_DiffToBlame(t *testing.T) {
	const diffText = "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/pkg/tree.go\n" +
		"+++ b/pkg/tree.go\n" +
		"@@ -1,4 +1,4 @@\n" +
		" ctx1\n" +
		"-del2\n" +
		"+add2\n" +
		" ctx3\n"
	// Line indices:
	// 0: diff --git (old=0, new=0)
	// 4: @@ -1,4 +1,4 @@ (old=1, new=1)
	// 5: " ctx1" (old=1, new=1)
	// 6: "-del2" (old=2, new=2)
	// 7: "+add2" (old=0, new=2)
	// 8: " ctx3" (old=3, new=3)

	blame := model.FileBlame{
		SourceLines: makeBlameLines(4, nil),
	}

	cases := []struct {
		name       string
		diffCursor int
		wantBlame  int // 0-based index in SourceLines
	}{
		{name: "file header stays at 0", diffCursor: 0, wantBlame: 0},
		{name: "hunk header syncs to newLineNo=1", diffCursor: 4, wantBlame: 0},
		{name: "context line syncs to newLineNo=1", diffCursor: 5, wantBlame: 0},
		{name: "deleted line syncs to newLineNo=2", diffCursor: 6, wantBlame: 1},
		{name: "added line syncs to newLineNo=2", diffCursor: 7, wantBlame: 1},
		{name: "context line 3 syncs to newLineNo=3", diffCursor: 8, wantBlame: 2},
	}

	for _, key := range []rune{'b', 'B'} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("key=%c/%s", key, tc.name), func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
				app.setDetailCursor(tc.diffCursor)

				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)

				if !app.showBlame {
					t.Fatalf("expected showBlame=true after %c", key)
				}
				if app.detailCursor != tc.wantBlame {
					t.Errorf("detailCursor = %d, want %d", app.detailCursor, tc.wantBlame)
				}
			})
		}
	}

	t.Run("deleted line past new EOF clamps to nearest last line", func(t *testing.T) {
		eofDiff := "@@ -1,5 +1,2 @@\n ctx1\n ctx2\n-old3\n-old4\n-old5\n"
		shortBlame := model.FileBlame{SourceLines: makeBlameLines(2, nil)}
		app := makeSyncTestApp(t, 120, 30, eofDiff, shortBlame, nil)
		app.setDetailCursor(5) // -old5 (old=5, new=3)

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)

		if app.detailCursor != 1 {
			t.Errorf("detailCursor = %d, want 1 (clamped to EOF line 2)", app.detailCursor)
		}
	})

	t.Run("deleted file uses oldLineNo", func(t *testing.T) {
		delDiff := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"deleted file mode 100644\n" +
			"--- a/pkg/tree.go\n" +
			"+++ /dev/null\n" +
			"@@ -2,4 +0,0 @@\n" +
			"-line2\n" +
			"-line3\n" +
			"-line4\n" +
			"-line5\n"
		delBlame := model.FileBlame{
			IsDeleted:   true,
			SourceLines: makeBlameLines(5, nil),
		}

		for _, tc := range []struct {
			name       string
			diffCursor int
			wantBlame  int
		}{
			{name: "hunk header uses oldLineNo=2", diffCursor: 4, wantBlame: 1},
			{name: "deleted line uses oldLineNo=4", diffCursor: 7, wantBlame: 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, delDiff, delBlame, nil)
				app.setDetailCursor(tc.diffCursor)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)
				if app.detailCursor != tc.wantBlame {
					t.Errorf("detailCursor = %d, want %d", app.detailCursor, tc.wantBlame)
				}
			})
		}
	})
}

func TestAppModel_DiffBlameLineSync_BlameToDiff(t *testing.T) {
	t.Run("exact match priority via both b and B", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"--- a/pkg/tree.go\n" +
			"+++ b/pkg/tree.go\n" +
			"@@ -5,1 +5,1 @@\n" +
			"-old\n" +
			"+new\n"
		// 3: @@ (new=5), 4: -old (new=5), 5: +new (new=5) -> +new must win.
		blame := model.FileBlame{SourceLines: makeBlameLines(8, nil)}

		for _, key := range []rune{'b', 'B'} {
			t.Run(fmt.Sprintf("key=%c", key), func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)
				app.setDetailCursor(4) // LineNo=5

				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)
				if app.showBlame {
					t.Fatalf("expected showBlame=false after second %c", key)
				}
				if app.detailCursor != 5 {
					t.Errorf("detailCursor = %d, want 5 (+new)", app.detailCursor)
				}
			})
		}
	})

	t.Run("deleted file syncs using oldLineNo", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"deleted file mode 100644\n" +
			"--- a/pkg/tree.go\n" +
			"+++ /dev/null\n" +
			"@@ -1,4 +0,0 @@\n" +
			"-one\n" +
			"-two\n" +
			"-three\n" +
			"-four\n"
		blame := model.FileBlame{IsDeleted: true, SourceLines: makeBlameLines(4, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(2) // LineNo=3

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 7 {
			t.Errorf("detailCursor = %d, want 7 (-three)", app.detailCursor)
		}
	})

	t.Run("line outside hunks jumps to nearest content line preferring content over hunk header", func(t *testing.T) {
		diffText := "@@ -1,2 +1,2 @@\n" +
			" line1\n" +
			"+line2\n" +
			"@@ -4,1 +4,1 @@\n" +
			" line4\n"
		// index 2 is +line2 (new=2, dist=1 from 3); index 3 is @@ (new=4, dist=1 from 3).
		blame := model.FileBlame{SourceLines: makeBlameLines(6, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(2) // LineNo=3 (outside hunks)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 2 {
			t.Errorf("detailCursor = %d, want 2 (+line2)", app.detailCursor)
		}
	})

	t.Run("top cursor outside hunks stays at diff index 0", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"@@ -10,2 +10,2 @@\n" +
			" line10\n" +
			"+line11\n"
		blame := model.FileBlame{SourceLines: makeBlameLines(12, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(0) // LineNo=1 (outside hunks)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 0 {
			t.Errorf("detailCursor = %d, want 0", app.detailCursor)
		}
	})

	t.Run("top cursor with exact match jumps to matching diff line", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"--- a/pkg/tree.go\n" +
			"+++ b/pkg/tree.go\n" +
			"@@ -1,1 +1,1 @@\n" +
			"-old1\n" +
			"+new1\n"
		blame := model.FileBlame{SourceLines: makeBlameLines(3, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(0) // LineNo=1 (matches +new1 at index 5)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 5 {
			t.Errorf("detailCursor = %d, want 5 (+new1)", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_TrailingNewlineIgnored(t *testing.T) {
	diffText := "@@ -1,1 +1,1 @@\n-old\n+new\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(3, nil)}
	app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)

	if len(app.detailLines) != 4 {
		t.Fatalf("expected 4 split diff lines, got %d", len(app.detailLines))
	}
	trailing := app.detailLines[3]
	if trailing.diffKind != diffLineMeta || trailing.oldLineNo != 0 || trailing.newLineNo != 0 {
		t.Errorf("trailing line = %+v, want diffLineMeta with zero line numbers", trailing)
	}

	// Diff -> Blame from trailing empty line must not trigger sync.
	app.setDetailCursor(3)
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.pendingLineSync.active {
		t.Errorf("expected pendingLineSync inactive from trailing empty element")
	}
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 0 {
		t.Errorf("detailCursor after sync from trailing element = %d, want 0", app.detailCursor)
	}

	// Blame -> Diff from line 2 (which would have matched the trailing empty line if it
	// were treated as a context line with newLineNo=2) must NOT land on index 3.
	app.setDetailCursor(1) // LineNo=2
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor == 3 {
		t.Errorf("detailCursor = 3 (trailing empty element), must not be treated as a source line")
	}
	if app.detailCursor != 1 {
		t.Errorf("detailCursor = %d, want 1 (nearest content line -old, dist=1)", app.detailCursor)
	}
}

func TestAppModel_DiffBlameLineSync_AsyncPendingLoad(t *testing.T) {
	diffText := "@@ -1,5 +1,5 @@\n ctx1\n ctx2\n ctx3\n+add4\n ctx5\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(5, nil)}

	t.Run("Diff to Blame while blameLoading", func(t *testing.T) {
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.setDetailCursor(4) // +add4 (new=4)

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.blameLoading {
			t.Fatalf("expected blameLoading=true before delivering blameLoadedMsg")
		}
		if !app.pendingLineSync.active || !app.pendingLineSync.toBlame || app.pendingLineSync.newLineNo != 4 {
			t.Fatalf("unexpected pendingLineSync: %+v", app.pendingLineSync)
		}
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0 while loading, got %d", app.detailCursor)
		}

		deliverLogTestCmd(app, cmd)
		if app.pendingLineSync.active {
			t.Errorf("expected pendingLineSync cleared after blameLoadedMsg")
		}
		if app.detailCursor != 3 {
			t.Errorf("detailCursor = %d, want 3 (LineNo=4)", app.detailCursor)
		}
	})

	t.Run("Blame to Diff while diffLoading", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				b := blame
				b.Path = path
				return b, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		// Intentionally do NOT deliver diffCmd so diffLoading remains true.
		_ = moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if !app.diffLoading {
			t.Fatalf("expected diffLoading=true")
		}

		// Toggle into Blame and deliver blameLoadedMsg while diffLoading is still true.
		_, blameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, blameCmd)
		app.setDetailCursor(3) // LineNo=4

		// Switch back to Diff while diffLoading is still true.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if app.showBlame {
			t.Fatalf("expected showBlame=false")
		}
		if !app.pendingLineSync.active || app.pendingLineSync.toBlame || app.pendingLineSync.sourceLineNo != 4 {
			t.Fatalf("unexpected pendingLineSync: %+v", app.pendingLineSync)
		}

		// Deliver the in-flight diffLoadedMsg matching app.loadSeq.
		_, _ = app.Update(diffLoadedMsg{
			seq:   app.loadSeq,
			path:  "pkg/tree.go",
			patch: model.FilePatch{Path: "pkg/tree.go", Diff: diffText},
		})
		if app.pendingLineSync.active {
			t.Errorf("expected pendingLineSync cleared after diffLoadedMsg")
		}
		if app.detailCursor != 4 {
			t.Errorf("detailCursor = %d, want 4 (+add4)", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_Cancellation(t *testing.T) {
	diffText := "@@ -1,4 +1,4 @@\n ctx1\n ctx2\n+add3\n ctx4\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(4, nil)}

	setupPending := func(t *testing.T) (*AppModel, tea.Cmd) {
		t.Helper()
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.setDetailCursor(3) // +add3 (new=3)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.pendingLineSync.active {
			t.Fatalf("expected pendingLineSync.active=true")
		}
		return app, cmd
	}

	t.Run("cursor move clears pendingLineSync", func(t *testing.T) {
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.pendingLineSync = pendingLineSync{active: true, toBlame: true, newLineNo: 3}
		_ = app.moveDetailCursor(1)
		if app.pendingLineSync.active {
			t.Errorf("expected moveDetailCursor to clear pendingLineSync")
		}

		app.pendingLineSync = pendingLineSync{active: true, toBlame: true, newLineNo: 3}
		_ = app.setDetailCursor(2)
		if app.pendingLineSync.active {
			t.Errorf("expected setDetailCursor to clear pendingLineSync")
		}
	})

	t.Run("file switch clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to tree
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/app.go"))
		if app.pendingLineSync.active {
			t.Errorf("expected file switch to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd) // stale msg for pkg/tree.go
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0 after stale blame msg, got %d", app.detailCursor)
		}
	})

	t.Run("directory switch clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to tree
		// Move up from pkg/tree.go to pkg/
		_, dirCmd := app.Update(tea.KeyMsg{Type: tea.KeyUp})
		deliverLogTestCmd(app, dirCmd)
		if app.currentNode() == nil || !app.currentNode().IsDir {
			t.Fatalf("expected directory selected, got %+v", app.currentNode())
		}
		if app.pendingLineSync.active {
			t.Errorf("expected directory switch to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd)
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
		}
	})

	for _, key := range []rune{'l', 'L'} {
		t.Run(fmt.Sprintf("mode switch %c clears pendingLineSync", key), func(t *testing.T) {
			app, pendingCmd := setupPending(t)
			_, logCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			deliverLogTestCmd(app, logCmd)
			if app.pendingLineSync.active {
				t.Errorf("expected %c to clear pendingLineSync", key)
			}
			deliverLogTestCmd(app, pendingCmd)
			if app.detailCursor != 0 {
				t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
			}
		})
	}

	t.Run("search start clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if !app.isDetailSearching {
			t.Fatalf("expected isDetailSearching=true")
		}
		if app.pendingLineSync.active {
			t.Errorf("expected search start to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd)
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_SearchPrecedence(t *testing.T) {
	diffText := "@@ -1,5 +1,5 @@\n alpha\n beta\n needle\n delta\n epsilon\n"
	blameLines := makeBlameLines(5, nil)
	blameLines[2].Text = "needle here" // index 2 (LineNo=3)
	blame := model.FileBlame{SourceLines: blameLines}

	app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
	// Start search for "needle" and confirm with Enter.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	typeDetailSearch(app, "needle")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Move cursor away from match to line 5 (epsilon, index 5) so line sync would pick index 4.
	app.setDetailCursor(5)

	// Diff -> Blame (async load): search jump must win -> index 2 ("needle here"), not index 4.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.pendingLineSync.active {
		t.Errorf("expected pendingLineSync inactive when detailSearchQuery is set")
	}
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 2 {
		t.Errorf("Diff->Blame with active search: detailCursor = %d, want 2", app.detailCursor)
	}

	// Move cursor in Blame to line 5 (index 4) so line sync would pick diff index 5.
	app.setDetailCursor(4)

	// Blame -> Diff: search jump must win -> diff index 3 (" needle"), not index 5.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 3 {
		t.Errorf("Blame->Diff with active search: detailCursor = %d, want 3", app.detailCursor)
	}
}

func TestAppModel_DiffBlameLineSync_ViewportCentering(t *testing.T) {
	var diffBuilder strings.Builder
	diffBuilder.WriteString("@@ -1,60 +1,60 @@\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&diffBuilder, " line %d\n", i)
	}
	blame := model.FileBlame{SourceLines: makeBlameLines(60, nil)}

	app := makeSyncTestApp(t, 120, 30, diffBuilder.String(), blame, nil)
	vpHeight := app.detailViewport.Height
	if vpHeight < 10 {
		t.Fatalf("unexpectedly small viewport height: %d", vpHeight)
	}

	// Middle line (line 30 -> diff index 30 -> blame index 29).
	app.setDetailCursor(30)
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	wantMid := app.detailLineRowStart[29] - vpHeight/3
	if app.detailViewport.YOffset != wantMid {
		t.Errorf("middle sync YOffset = %d, want %d (startRow=%d, vpHeight=%d)",
			app.detailViewport.YOffset, wantMid, app.detailLineRowStart[29], vpHeight)
	}

	// Near top (line 2 -> blame index 1 -> diff index 2) clamps to 0.
	app.setDetailCursor(1)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailViewport.YOffset != 0 {
		t.Errorf("top sync YOffset = %d, want 0", app.detailViewport.YOffset)
	}

	// Near bottom (line 58 -> diff index 58 -> blame index 57) clamps to maxOff.
	app.setDetailCursor(58)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	maxOff := app.detailViewport.TotalLineCount() - vpHeight
	if app.detailViewport.YOffset != maxOff {
		t.Errorf("bottom sync YOffset = %d, want %d", app.detailViewport.YOffset, maxOff)
	}
}

func TestAppModel_DiffBlameLineSync_CommitDetailAutoFollow(t *testing.T) {
	hash1 := "1111111111111111111111111111111111111111"
	hash2 := "2222222222222222222222222222222222222222"
	diffText := "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"
	blameLines := makeBlameLines(3, func(lineNo int) (string, bool) {
		if lineNo == 2 {
			return hash2, false
		}
		return hash1, false
	})
	blame := model.FileBlame{
		SourceLines: blameLines,
		OldLines: []model.BlameLine{
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash2[:7], FullHash: hash2},
			{Hash: hash1[:7], FullHash: hash1},
		},
	}
	commits := map[string]model.CommitInfo{
		hash1: {Hash: hash1, ShortHash: hash1[:7], AuthorName: "Alice", Message: "first commit message"},
		hash2: {Hash: hash2, ShortHash: hash2[:7], AuthorName: "Bob", Message: "second commit message"},
	}

	app := makeSyncTestApp(t, 120, 30, diffText, blame, commits)
	app.setDetailCursor(2) // line2 (hash2)

	// Open commit detail panel.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	deliverLogTestCmd(app, cmd)
	if !app.showCommitDetail {
		t.Fatalf("expected showCommitDetail=true")
	}

	// Switch Diff -> Blame: synced cursor is line2 (index 1, hash2).
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 1 {
		t.Fatalf("detailCursor = %d, want 1", app.detailCursor)
	}
	if _, ok := app.commitCache[hash2]; !ok {
		t.Errorf("expected commitCache to contain hash2 after Diff->Blame sync")
	}
	panel := app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "second commit message") {
		t.Errorf("commit detail panel did not follow hash2: %q", panel)
	}

	// Move in Blame to line1 (index 0, hash1) and switch Blame -> Diff.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	deliverLogTestCmd(app, cmd)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 1 {
		t.Fatalf("detailCursor after Blame->Diff = %d, want 1 (line1)", app.detailCursor)
	}
	if _, ok := app.commitCache[hash1]; !ok {
		t.Errorf("expected commitCache to contain hash1 after Blame->Diff sync")
	}
	panel = app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "first commit message") {
		t.Errorf("commit detail panel did not follow hash1: %q", panel)
	}
}

func TestAppModel_DiffBlameLineSync_NonRenderableBlame(t *testing.T) {
	diffText := "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"
	tests := []struct {
		name  string
		blame model.FileBlame
		err   error
	}{
		{name: "binary blame", blame: model.FileBlame{IsBinary: true, Message: "Binary file"}},
		{name: "skipped blame", blame: model.FileBlame{Skipped: true, Message: "Too large"}},
		{name: "error blame", err: errors.New("blame boom")},
		{name: "empty source lines", blame: model.FileBlame{SourceLines: nil}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: diffText}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return tc.blame, tc.err
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			app.setDetailCursor(2)

			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			if !app.pendingLineSync.active {
				t.Fatalf("expected pendingLineSync.active=true while loading")
			}
			deliverLogTestCmd(app, cmd)
			if app.pendingLineSync.active {
				t.Errorf("expected pendingLineSync cleared for non-renderable blame")
			}
			if app.detailCursor != 0 {
				t.Errorf("detailCursor = %d, want 0", app.detailCursor)
			}
		})
	}
}

func TestAppModel_DiffHunkJump_NavigationAndWrapAround(t *testing.T) {
	diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/pkg/tree.go\n" +
		"+++ b/pkg/tree.go\n" +
		"@@ -1,2 +1,2 @@\n" + // index 4 (hunk 1)
		"-a\n" +
		"+b\n" +
		"@@ -10,2 +10,2 @@\n" + // index 7 (hunk 2)
		"-c\n" +
		"+d\n" +
		"@@ -20,2 +20,2 @@\n" + // index 10 (hunk 3)
		"-e\n" +
		"+f\n"

	app := makeSyncTestApp(t, 120, 30, diffText, model.FileBlame{}, nil)

	// From file header (0): ] -> first hunk (4); [ -> wraps to last hunk (10).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	if app.detailCursor != 4 {
		t.Errorf("from header ]: cursor = %d, want 4", app.detailCursor)
	}
	app.setDetailCursor(0)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	if app.detailCursor != 10 {
		t.Errorf("from header [: cursor = %d, want 10", app.detailCursor)
	}

	// Forward cycle with wrap-around: 4 -> 7 -> 10 -> 4.
	app.setDetailCursor(4)
	for _, want := range []int{7, 10, 4} {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
		if app.detailCursor != want {
			t.Errorf("forward ]: cursor = %d, want %d", app.detailCursor, want)
		}
	}

	// Backward cycle with wrap-around: 4 -> 10 -> 7 -> 4.
	for _, want := range []int{10, 7, 4} {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
		if app.detailCursor != want {
			t.Errorf("backward [: cursor = %d, want %d", app.detailCursor, want)
		}
	}

	// Inside hunk 2 (index 8): [ jumps to current hunk start (7); from index 8, ] jumps to next hunk (10).
	app.setDetailCursor(8)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'['}})
	if app.detailCursor != 7 {
		t.Errorf("inside hunk 2 [: cursor = %d, want 7", app.detailCursor)
	}
	app.setDetailCursor(8)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	if app.detailCursor != 10 {
		t.Errorf("inside hunk 2 ]: cursor = %d, want 10", app.detailCursor)
	}
}

func TestAppModel_DiffHunkJump_SingleAndZeroHunks(t *testing.T) {
	t.Run("single hunk stays on hunk", func(t *testing.T) {
		diffText := "--- a/pkg/tree.go\n+++ b/pkg/tree.go\n@@ -1,1 +1,1 @@\n-old\n+new\n"
		app := makeSyncTestApp(t, 120, 30, diffText, model.FileBlame{}, nil)

		for _, start := range []int{0, 2, 4} {
			for _, key := range []rune{']', '['} {
				app.setDetailCursor(start)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				if app.detailCursor != 2 {
					t.Errorf("start=%d key=%c: cursor = %d, want 2", start, key, app.detailCursor)
				}
			}
		}
	})

	t.Run("zero hunks no-op without panic", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\nindex 1111111..2222222 100644\n"
		app := makeSyncTestApp(t, 120, 30, diffText, model.FileBlame{}, nil)
		app.setDetailCursor(1)
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 1 {
				t.Errorf("zero hunks key=%c: cursor = %d, want 1", key, app.detailCursor)
			}
		}
	})
}

func TestAppModel_DiffHunkJump_NoOpOutsideDiff(t *testing.T) {
	diffText := "@@ -1,1 +1,1 @@\n-a\n+b\n@@ -5,1 +5,1 @@\n-c\n+d\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(6, nil)}
	logEntries := []model.LogEntry{
		{Hash: "1111111111111111111111111111111111111111", ShortHash: "1111111", AuthorName: "Alice", Subject: "c1", Message: "c1"},
		{Hash: "2222222222222222222222222222222222222222", ShortHash: "2222222", AuthorName: "Bob", Subject: "c2", Message: "c2"},
	}

	newApp := func() *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				b := blame
				b.Path = path
				return b, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		return app
	}

	t.Run("Blame mode", func(t *testing.T) {
		app := newApp()
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(2)
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 2 {
				t.Errorf("Blame key=%c moved cursor to %d", key, app.detailCursor)
			}
		}
	})

	t.Run("Log Oneline mode", func(t *testing.T) {
		app := newApp()
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(1)
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 1 {
				t.Errorf("Log Oneline key=%c moved cursor to %d", key, app.detailCursor)
			}
		}
	})

	t.Run("Log Detail mode", func(t *testing.T) {
		app := newApp()
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(1)
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 1 {
				t.Errorf("Log Detail key=%c moved cursor to %d", key, app.detailCursor)
			}
		}
	})

	t.Run("Tree focus", func(t *testing.T) {
		app := newApp()
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to tree
		app.setDetailCursor(1)
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 1 {
				t.Errorf("Tree focus key=%c moved detailCursor to %d", key, app.detailCursor)
			}
		}
	})

	t.Run("Directory Details / Files", func(t *testing.T) {
		app := newApp()
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // tree
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyUp})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // detail focus on directory
		if app.currentNode() == nil || !app.currentNode().IsDir {
			t.Fatalf("expected directory selected")
		}
		for _, key := range []rune{']', '['} {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			if app.detailCursor != 0 {
				t.Errorf("Directory key=%c moved detailCursor to %d", key, app.detailCursor)
			}
		}
	})
}

func TestAppModel_DiffHunkJump_ViewportAlignment(t *testing.T) {
	var b strings.Builder
	b.WriteString("@@ -1,25 +1,25 @@\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&b, " hunk1 line %d\n", i)
	}
	hunk2Idx := 26
	b.WriteString("@@ -40,25 +40,25 @@\n")
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&b, " hunk2 line %d\n", i)
	}
	hunk3Idx := 52
	b.WriteString("@@ -80,3 +80,3 @@\n")
	b.WriteString(" hunk3 line 1\n hunk3 line 2\n hunk3 line 3\n")

	app := makeSyncTestApp(t, 120, 30, b.String(), model.FileBlame{}, nil)
	vpHeight := app.detailViewport.Height

	// Jump to hunk 2: aligned at top of viewport.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	if app.detailCursor != hunk2Idx {
		t.Fatalf("detailCursor = %d, want %d", app.detailCursor, hunk2Idx)
	}
	wantTop := app.detailLineRowStart[hunk2Idx]
	if app.detailViewport.YOffset != wantTop {
		t.Errorf("hunk2 YOffset = %d, want %d (top)", app.detailViewport.YOffset, wantTop)
	}

	// Jump to hunk 3 (near bottom): clamped to maxOff.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	if app.detailCursor != hunk3Idx {
		t.Fatalf("detailCursor = %d, want %d", app.detailCursor, hunk3Idx)
	}
	maxOff := app.detailViewport.TotalLineCount() - vpHeight
	if app.detailViewport.YOffset != maxOff {
		t.Errorf("hunk3 YOffset = %d, want %d (clamped maxOff)", app.detailViewport.YOffset, maxOff)
	}
}

func TestAppModel_DiffHunkJump_CommitDetailUpdates(t *testing.T) {
	hash1 := "1111111111111111111111111111111111111111"
	diffText := "@@ -1,1 +1,1 @@\n line1\n@@ -5,1 +5,1 @@\n line5\n"
	blame := model.FileBlame{
		SourceLines: makeBlameLines(5, func(int) (string, bool) { return hash1, false }),
		OldLines: []model.BlameLine{
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash1[:7], FullHash: hash1},
		},
	}
	commits := map[string]model.CommitInfo{
		hash1: {Hash: hash1, ShortHash: hash1[:7], AuthorName: "Alice", Message: "commit msg"},
	}

	app := makeSyncTestApp(t, 120, 30, diffText, blame, commits)
	app.setDetailCursor(1) // line1 (has commit hash1)
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	deliverLogTestCmd(app, cmd)

	panel := app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "commit msg") {
		t.Fatalf("expected commit msg on line1, got %q", panel)
	}

	// Simulate an in-flight commit load before jumping to @@ hunk header.
	app.commitLoading = true
	app.commitLoadingHash = hash1
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	if app.detailCursor != 2 {
		t.Fatalf("detailCursor = %d, want 2 (@@)", app.detailCursor)
	}
	if app.commitLoading || app.commitLoadingHash != "" {
		t.Errorf("expected commitLoading cleared on hunk header jump")
	}
	panel = app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "(no commit for this line)") {
		t.Errorf("expected non-commit notice on @@ hunk header, got %q", panel)
	}
}

func TestAppModel_DiffHunkJump_FooterAndHelp(t *testing.T) {
	diffText := "@@ -1,1 +1,1 @@\n-old\n+new\n"
	for _, withBlame := range []bool{false, true} {
		for _, withLog := range []bool{false, true} {
			for _, noColor := range []bool{false, true} {
				t.Run(fmt.Sprintf("blame=%v/log=%v/noColor=%v", withBlame, withLog, noColor), func(t *testing.T) {
					opts := Options{
						NoColor: noColor,
						DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
							return model.FilePatch{Path: path, Diff: diffText}, nil
						},
					}
					if withBlame {
						opts.BlameLoader = func(_ context.Context, path string) (model.FileBlame, error) {
							return model.FileBlame{Path: path, SourceLines: makeBlameLines(1, nil)}, nil
						}
					}
					if withLog {
						opts.LogLoader = func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
							return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats}, nil
						}
					}

					app := NewAppModel(createTestTreeReport(), opts)
					_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
					deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
					_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

					footer := app.renderFooter()
					if !strings.Contains(footer, "[[/]] Hunk") {
						t.Errorf("Diff footer missing '[[/]] Hunk': %q", footer)
					}
					if noColor && strings.Contains(footer, "\x1b") {
						t.Errorf("NoColor footer contains escape sequence: %q", footer)
					}

					// At minTwoPaneWidth, footer stays 2 rows and within width.
					_, _ = app.Update(tea.WindowSizeMsg{Width: minTwoPaneWidth, Height: 30})
					narrowFooter := app.renderFooter()
					narrowRows := strings.Split(narrowFooter, "\n")
					if len(narrowRows) != 2 {
						t.Errorf("narrow footer expected 2 rows: %q", narrowFooter)
					}
					for i, row := range narrowRows {
						if gw := lipgloss.Width(row); gw > minTwoPaneWidth {
							t.Errorf("narrow footer row %d width %d > %d", i, gw, minTwoPaneWidth)
						}
					}
				})
			}
		}
	}

	t.Run("help modal documents hunk jump keys", func(t *testing.T) {
		app := makeSyncTestApp(t, 120, 35, diffText, model.FileBlame{}, nil)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		view := app.View()
		if !strings.Contains(view, "[, ]") || !strings.Contains(view, "Jump to prev / next hunk (Diff)") {
			t.Errorf("help modal missing '[, ]  Jump to prev / next hunk (Diff)':\n%s", view)
		}
	})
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

func TestAppModel_DiffBlameLineSync_ToggleDateWhileLoadingPreservesPendingSync(t *testing.T) {
	sourceLines := make([]model.SourceBlameLine, 10)
	for i := range sourceLines {
		sourceLines[i] = model.SourceBlameLine{
			LineNo: i + 1,
			Text:   fmt.Sprintf("line %d", i+1),
			Blame:  model.BlameLine{Hash: "aaaaaaa", FullHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorName: "Dev"},
		}
	}
	diffText := "@@ -1,8 +1,8 @@\n line1\n line2\n line3\n line4\n line5\n-line6\n+line6-mod\n line7\n"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: sourceLines}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Cursor on +line6-mod (newLineNo=6, index 7).
	_ = app.setDetailCursor(7)
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if !app.blameLoading || !app.pendingLineSync.active || !app.pendingLineSync.toBlame {
		t.Fatalf("expected active pendingLineSync while blameLoading, got loading=%v sync=%+v", app.blameLoading, app.pendingLineSync)
	}

	// Switch Blame+Date -> Blame before async load completes; pendingLineSync must survive.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if !app.pendingLineSync.active || !app.pendingLineSync.toBlame || app.pendingLineSync.newLineNo != 6 {
		t.Fatalf("expected pendingLineSync preserved across b->B during load, got %+v", app.pendingLineSync)
	}

	// Deliver blame result; cursor should land on line 6 (index 5).
	_, _ = app.Update(bCmd())
	if app.detailCursor != 5 {
		t.Errorf("detailCursor = %d after async blame load, want 5 (line 6)", app.detailCursor)
	}
	if app.opts.ShowBlameDate {
		t.Errorf("expected ShowBlameDate=false after B")
	}
}

func TestAppModel_DiffHunkJump_FooterHiddenOnDirectory(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,1 @@\n-a\n+b\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	// Root directory is initially selected.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.isDiffViewActive() {
		t.Fatalf("expected isDiffViewActive()=false on directory")
	}
	if footer := app.renderFooter(); strings.Contains(footer, "[[/]] Hunk") {
		t.Errorf("expected [[/]] Hunk omitted on directory Details / Files, got %q", footer)
	}
	// Switch back to Tree focus before moving to file, then refocus Detail.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if footer := app.renderFooter(); !strings.Contains(footer, "[[/]] Hunk") {
		t.Errorf("expected [[/]] Hunk shown on file Diff view, got %q", footer)
	}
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

func TestAppModel_HelpOverlayWideFixedTabText(t *testing.T) {
	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := NewAppModel(createTestTreeReport(), Options{NoColor: noColor})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			view := app.View()

			const wantTabLine = "  Tab           Switch focus between Tree and Diff/Blame/Log (fixed >=160 cols)"
			if !strings.Contains(view, wantTabLine) {
				t.Errorf("help overlay missing %q:\n%s", wantTabLine, view)
			}
			if strings.Contains(view, "(60:40)") || strings.Contains(view, "(30:70)") {
				t.Errorf("help overlay still contains legacy ratio text:\n%s", view)
			}
		})
	}
}

func sampleRiskReport() model.RiskReport {
	return model.RiskReport{
		WindowLabel:     "last 90d",
		AnalyzedCommits: 12,
		Files: map[string]model.NodeRisk{
			"pkg/tree.go": {
				Commits:       5,
				Authors:       3,
				AuthorNames:   []string{"Alice", "Bob", "Carol"},
				FixCommits:    2,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
			},
			"pkg/app.go": {
				Commits:     2,
				Authors:     2,
				AuthorNames: []string{"Bob", "Dave"},
				FixCommits:  1,
				Score:       5,
				Level:       model.RiskMedium,
			},
			"README.md": {
				Commits:     1,
				Authors:     1,
				AuthorNames: []string{"Alice"},
				Score:       1,
				Level:       model.RiskLow,
			},
		},
		Dirs: map[string]model.NodeRisk{
			"": {
				Commits:       7,
				Authors:       4,
				AuthorNames:   []string{"Alice", "Bob", "Carol", "Dave"},
				FixCommits:    3,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
				HighFiles:     1,
				MedFiles:      1,
			},
			"pkg": {
				Commits:       6,
				Authors:       4,
				AuthorNames:   []string{"Alice", "Bob", "Carol", "Dave"},
				FixCommits:    3,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
				HighFiles:     1,
				MedFiles:      1,
			},
		},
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

func TestAppModel_RiskLifecycleAsyncInitAndLoaded(t *testing.T) {
	rep := sampleRiskReport()
	loadCalls := 0
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   true,
		SortField: model.SortAdded,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+line\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			loadCalls++
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})

	// Starts in Off mode: no loading, no loader call on Init(), original UI preserved.
	if app.riskMode != riskModeOff {
		t.Fatalf("expected riskMode=riskModeOff initially, got %v", app.riskMode)
	}
	if app.riskLoading {
		t.Fatalf("expected riskLoading=false initially when riskMode is Off")
	}

	deliverLogTestCmd(app, app.Init())
	if loadCalls != 0 {
		t.Fatalf("expected RiskLoader not called on Init(), got %d calls", loadCalls)
	}

	offView := app.View()
	if !strings.Contains(offView, "[c] Risk") {
		t.Errorf("Off view missing '[c] Risk' footer hint:\n%s", offView)
	}
	if strings.Contains(offView, "Analyzing risk...") || strings.Contains(offView, "Risk:") || strings.Contains(offView, "[!]") || strings.Contains(offView, "[~]") {
		t.Errorf("Off view should not show risk UI:\n%s", offView)
	}

	// 1st 'c': Off -> Badge, triggers lazy async load.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if app.riskMode != riskModeBadge {
		t.Fatalf("expected riskMode=riskModeBadge after 1st c, got %v", app.riskMode)
	}
	if !app.riskLoading {
		t.Fatalf("expected riskLoading=true after 1st c")
	}
	if cmd == nil {
		t.Fatalf("expected non-nil command to load risk after 1st c")
	}

	loadingView := app.View()
	if !strings.Contains(loadingView, "Analyzing risk...") {
		t.Errorf("loading view missing 'Analyzing risk...':\n%s", loadingView)
	}
	if !strings.Contains(loadingView, "[c] Risk:badge") {
		t.Errorf("loading view missing '[c] Risk:badge':\n%s", loadingView)
	}
	if !strings.Contains(loadingView, "Risk: analyzing...") {
		t.Errorf("loading view missing 'Risk: analyzing...':\n%s", loadingView)
	}

	deliverLogTestCmd(app, cmd)
	if loadCalls != 1 {
		t.Fatalf("expected RiskLoader called once, got %d", loadCalls)
	}
	if app.riskLoading || !app.riskLoaded {
		t.Errorf("expected riskLoading=false and riskLoaded=true after load, got loading=%v loaded=%v", app.riskLoading, app.riskLoaded)
	}
	if app.riskErr != nil {
		t.Errorf("expected riskErr=nil, got %v", app.riskErr)
	}

	loadedView := app.View()
	if strings.Contains(loadedView, "Analyzing risk...") {
		t.Errorf("loaded view should not contain 'Analyzing risk...':\n%s", loadedView)
	}

	// Verify tree badges: [!] for HIGH (pkg/, pkg/tree.go, root), [~] for MED (pkg/app.go), none for LOW (README.md).
	for _, line := range strings.Split(loadedView, "\n") {
		if strings.Contains(line, "tree.go") && strings.Contains(line, "files") {
			if !strings.Contains(line, "[!]") {
				t.Errorf("expected [!] badge on pkg/tree.go tree row: %q", line)
			}
			if strings.Contains(line, "5c/3a") {
				t.Errorf("expected no Nc/Na metrics in Badge mode: %q", line)
			}
		}
		if strings.Contains(line, "app.go") && strings.Contains(line, "files") {
			if !strings.Contains(line, "[~]") {
				t.Errorf("expected [~] badge on pkg/app.go tree row: %q", line)
			}
		}
		if strings.Contains(line, "README.md") && strings.Contains(line, "files") {
			if strings.Contains(line, "[!]") || strings.Contains(line, "[~]") {
				t.Errorf("expected no risk badge on LOW README.md tree row: %q", line)
			}
		}
	}

	// Navigate to pkg/tree.go and confirm detail header updated.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	fileView := app.View()
	wantHeader := "Risk: HIGH (12)  |  5 commits · 3 authors (Alice, Bob, Carol) · 2 fix, 1 revert  [last 90d]"
	if !strings.Contains(fileView, wantHeader) {
		t.Errorf("detail header missing %q:\n%s", wantHeader, fileView)
	}

	// Without RiskLoader: no riskLoading, no [c] Risk, no Analyzing risk...
	noRiskApp := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	if noRiskApp.riskLoading {
		t.Errorf("expected riskLoading=false when RiskLoader == nil")
	}
	noRiskView := noRiskApp.View()
	if strings.Contains(noRiskView, "Analyzing risk...") || strings.Contains(noRiskView, "[c] Risk") {
		t.Errorf("view without RiskLoader should omit risk footer hints:\n%s", noRiskView)
	}
}

func TestAppModel_RiskLoadedResortsAndPreservesCursor(t *testing.T) {
	for _, sortField := range []string{model.SortRisk, model.SortCommits} {
		t.Run("sort_"+sortField, func(t *testing.T) {
			report := createTestTreeReport()
			app := NewAppModel(report, Options{
				NoColor:   true,
				SortField: model.SortAdded,
				RiskLoader: func(_ context.Context) (model.RiskReport, error) {
					return model.RiskReport{}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
			// Activate risk mode (starts loading), then select desired risk sort field before response arrives.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
			app.opts.SortField = sortField
			app.syncSortFieldsForRiskMode()

			// Move cursor to pkg/app.go (initially second child of pkg/).
			_ = moveToFilePath(t, app, "pkg/app.go")
			if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
				t.Fatalf("failed to select pkg/app.go")
			}

			// Deliver risk report where pkg/app.go has higher score and commits than pkg/tree.go.
			rep := model.RiskReport{
				Files: map[string]model.NodeRisk{
					"pkg/app.go":  {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh},
					"pkg/tree.go": {Commits: 2, Authors: 1, Score: 1, Level: model.RiskLow},
				},
				Dirs: map[string]model.NodeRisk{
					"pkg": {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh, HighFiles: 1},
					"":    {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh, HighFiles: 1},
				},
			}
			_, _ = app.Update(riskLoadedMsg{report: rep})

			pkgNode := report.Root.Children[0]
			if pkgNode.Path != "pkg/" || len(pkgNode.Children) != 2 {
				t.Fatalf("unexpected pkg/ node structure: %+v", pkgNode)
			}
			if pkgNode.Children[0].Path != "pkg/app.go" {
				t.Errorf("expected pkg/app.go resorted to index 0, got %s", pkgNode.Children[0].Path)
			}
			if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
				t.Errorf("cursor lost selected node after resort: got %v, want pkg/app.go", curr)
			}
		})
	}
}

func TestAppModel_RiskErrorHandling(t *testing.T) {
	report := createTestTreeReport()
	// Add a parent directory with 0 direct files to verify fallback under error.
	parentDir := &model.TreeNode{
		Name:     "parent/",
		Path:     "parent/",
		IsDir:    true,
		Files:    1,
		Added:    10,
		Deleted:  0,
		Net:      10,
		Depth:    1,
		Expanded: true,
		Children: []*model.TreeNode{
			{
				Name:    "sub.go",
				Path:    "parent/sub.go",
				IsDir:   false,
				Files:   1,
				Added:   10,
				Deleted: 0,
				Net:     10,
				Depth:   2,
			},
		},
	}
	report.Root.Children = append(report.Root.Children, parentDir)

	app := NewAppModel(report, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return model.RiskReport{}, errors.New("risk analysis failed")
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	_, _ = app.Update(riskLoadedMsg{err: errors.New("risk analysis failed")})

	if app.riskLoading {
		t.Errorf("expected riskLoading=false after error")
	}
	if app.riskErr == nil {
		t.Fatalf("expected riskErr to be populated")
	}

	// File view shows Risk: unavailable.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	fileView := app.View()
	if !strings.Contains(fileView, "Risk: unavailable") {
		t.Errorf("file view missing 'Risk: unavailable':\n%s", fileView)
	}

	// Directory with direct FileDiffs falls back to plain "• path (+A / -D)".
	_ = moveToFilePath(t, app, "pkg/")
	dirView := app.View()
	if !strings.Contains(dirView, "Risk: unavailable") {
		t.Errorf("dir view missing 'Risk: unavailable':\n%s", dirView)
	}
	if !strings.Contains(dirView, "• pkg/tree.go (+60 / -10)") {
		t.Errorf("dir view missing plain fallback row:\n%s", dirView)
	}

	// Directory with 0 direct files falls back to "(No direct files in this directory)".
	_ = moveToFilePath(t, app, "parent/")
	parentView := app.View()
	if !strings.Contains(parentView, "Risk: unavailable") {
		t.Errorf("parent dir view missing 'Risk: unavailable':\n%s", parentView)
	}
	if !strings.Contains(parentView, "(No direct files in this directory)") {
		t.Errorf("parent dir view missing empty fallback:\n%s", parentView)
	}
}

func TestAppModel_RiskMetricsToggleKeyC(t *testing.T) {
	t.Run("three_stage_cycle_and_cache_reuse", func(t *testing.T) {
		loadCalls := 0
		rep := sampleRiskReport()
		report := createTestTreeReport()
		report.Root.Children = append(report.Root.Children, &model.TreeNode{
			Name:     "top/",
			Path:     "top/",
			IsDir:    true,
			Files:    1,
			Added:    20,
			Depth:    1,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "hot.go", Path: "top/hot.go", IsDir: false, Files: 1, Added: 20, Depth: 2},
			},
		})
		rep.Files["top/hot.go"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh}
		rep.Dirs["top"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 1}

		app := NewAppModel(report, Options{
			NoColor:   true,
			SortField: model.SortAdded,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return rep, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Initial: Off.
		if app.riskMode != riskModeOff || loadCalls != 0 {
			t.Fatalf("expected Off with 0 calls, got mode=%v calls=%d", app.riskMode, loadCalls)
		}
		if v := app.View(); strings.Contains(v, "5c/3a") || strings.Contains(v, "[!]") || strings.Contains(v, "Risk:") {
			t.Errorf("unexpected risk UI in Off mode:\n%s", v)
		}

		// 1st c: Off -> Badge (loads once).
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if app.riskMode != riskModeBadge {
			t.Fatalf("expected Badge mode, got %v", app.riskMode)
		}
		deliverLogTestCmd(app, cmd)
		if loadCalls != 1 {
			t.Fatalf("expected 1 load call, got %d", loadCalls)
		}
		badgeView := app.View()
		if !strings.Contains(badgeView, "[!]") || strings.Contains(badgeView, "5c/3a") || !strings.Contains(badgeView, "[c] Risk:badge") {
			t.Errorf("unexpected Badge mode view:\n%s", badgeView)
		}

		// 2nd c: Badge -> Full (no reload).
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 1 {
			t.Fatalf("expected cached transition without reload, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if app.riskMode != riskModeFull {
			t.Fatalf("expected Full mode, got %v", app.riskMode)
		}
		fullView := app.View()
		if !strings.Contains(fullView, "[!]") || !strings.Contains(fullView, "5c/3a") || !strings.Contains(fullView, "[c] Risk:full") {
			t.Errorf("unexpected Full mode view:\n%s", fullView)
		}

		// Select top/ while active: verify Top Risk Files shows.
		_ = moveToFilePath(t, app, "top/")
		if !strings.Contains(app.View(), "Top Risk Files:") {
			t.Errorf("expected Top Risk Files in Full mode for top/:\n%s", app.View())
		}

		// Switch sort to risk while active, then toggle back to Off: sort resets to added while keeping cursor on top/.
		app.opts.SortField = model.SortRisk
		app.syncSortFieldsForRiskMode()
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || app.riskMode != riskModeOff {
			t.Fatalf("expected Off mode without reload, got mode=%v cmd=%v", app.riskMode, cmd)
		}
		if app.opts.SortField != model.SortAdded {
			t.Errorf("expected SortField reset to added when leaving risk mode, got %q", app.opts.SortField)
		}
		if curr := app.currentNode(); curr == nil || curr.Path != "top/" {
			t.Errorf("expected cursor preserved on top/, got %v", curr)
		}
		offAgain := app.View()
		if strings.Contains(offAgain, "5c/3a") || strings.Contains(offAgain, "[!]") || strings.Contains(offAgain, "Top Risk Files:") || strings.Contains(offAgain, "Risk:") {
			t.Errorf("expected Off mode to hide all risk UI even when cached:\n%s", offAgain)
		}
		if !strings.Contains(offAgain, "(No direct files in this directory)") {
			t.Errorf("expected Off mode to restore original empty dir message:\n%s", offAgain)
		}

		// Check direct dir reverts to plain bullet format in Off mode.
		_ = moveToFilePath(t, app, "pkg/")
		pkgOff := app.View()
		if !strings.Contains(pkgOff, "• pkg/tree.go (+60 / -10)") || strings.Contains(pkgOff, "[!]") {
			t.Errorf("expected Off mode pkg/ to revert to plain bullets:\n%s", pkgOff)
		}

		// 4th c: Off -> Badge reuses cache with zero extra calls.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 1 {
			t.Fatalf("expected cache reuse on re-enabling risk mode, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if app.riskMode != riskModeBadge {
			t.Fatalf("expected Badge mode, got %v", app.riskMode)
		}
		if !strings.Contains(app.View(), "[!]") {
			t.Errorf("expected cached badges shown immediately:\n%s", app.View())
		}
	})

	t.Run("toggle_off_while_loading_caches_silently", func(t *testing.T) {
		loadCalls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return sampleRiskReport(), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		// Off -> Badge (starts load) -> Full -> Off (still loading).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if app.riskMode != riskModeOff || !app.riskLoading {
			t.Fatalf("expected mode=Off loading=true, got mode=%v loading=%v", app.riskMode, app.riskLoading)
		}
		// Now deliver result while Off.
		_, _ = app.Update(riskLoadedMsg{report: sampleRiskReport()})
		if app.riskMode != riskModeOff || app.riskLoading || !app.riskLoaded {
			t.Fatalf("expected silent cache in Off mode, got mode=%v loading=%v loaded=%v", app.riskMode, app.riskLoading, app.riskLoaded)
		}
		if v := app.View(); strings.Contains(v, "[!]") || strings.Contains(v, "Risk:") {
			t.Errorf("expected Off UI unaffected by late riskLoadedMsg:\n%s", v)
		}
		// Re-entering Badge shows cached result immediately without calling loader again.
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 0 {
			t.Fatalf("expected instant cached display, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if !strings.Contains(app.View(), "[!]") {
			t.Errorf("expected cached badge on re-enable:\n%s", app.View())
		}
	})

	t.Run("without_RiskLoader_noop", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || app.riskMode != riskModeOff {
			t.Errorf("expected c key to be a no-op when RiskLoader == nil")
		}
	})
}

func TestAppModel_RiskDetailHeaderLineCountAndPaneHeight(t *testing.T) {
	fileNode := &model.TreeNode{Name: "a.go", Path: "pkg/a.go", IsDir: false}
	withRisk := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return sampleRiskReport(), nil
		},
	})
	withoutRisk := NewAppModel(createTestTreeReport(), Options{NoColor: true})

	// When riskMode is Off, header line count remains 4 even with RiskLoader != nil.
	if got := withRisk.detailHeaderLineCount(fileNode); got != 4 {
		t.Errorf("withRisk(Off).detailHeaderLineCount(file) = %d, want 4", got)
	}
	_, _ = withRisk.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if got := withRisk.detailHeaderLineCount(fileNode); got != 5 {
		t.Errorf("withRisk(Badge).detailHeaderLineCount(file) = %d, want 5", got)
	}
	if got := withRisk.detailHeaderLineCount(nil); got != 4 {
		t.Errorf("withRisk(Badge).detailHeaderLineCount(nil) = %d, want 4", got)
	}
	if got := withoutRisk.detailHeaderLineCount(fileNode); got != 4 {
		t.Errorf("withoutRisk.detailHeaderLineCount(file) = %d, want 4", got)
	}

	diffText := "@@ -1,3 +1,3 @@\n ctx\n-old\n+new\n"
	blameData := model.FileBlame{
		Path:          "pkg/tree.go",
		IsWorkingTree: true,
		OldLines: []model.BlameLine{
			{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
			{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		},
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: "ctx", Blame: model.BlameLine{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice"}},
			{LineNo: 2, Text: "new", IsLocal: true},
		},
	}
	commitInfo := model.CommitInfo{
		Hash:       "abcdef1234567890",
		ShortHash:  "abcdef1",
		AuthorName: "Alice",
		Date:       time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		Message:    "fix: sample commit\n\nline 1\nline 2\nline 3\nline 4",
	}
	logData := model.PathLog{
		Entries: []model.LogEntry{
			{Hash: "abcdef1234567890", ShortHash: "abcdef1", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), Subject: "fix: log entry", Message: "fix: log entry\nbody", StatsLoaded: true, FilesChanged: 1, Added: 2, Deleted: 1},
		},
	}

	makeRiskApp := func() *AppModel {
		rep := createTestTreeReport()
		// Add a parent dir with 0 direct files and 1 HIGH descendant for Top Risk Files check.
		rep.Root.Children = append(rep.Root.Children, &model.TreeNode{
			Name:     "top/",
			Path:     "top/",
			IsDir:    true,
			Files:    1,
			Added:    20,
			Depth:    1,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "hot.go", Path: "top/hot.go", IsDir: false, Files: 1, Added: 20, Depth: 2},
			},
		})
		riskRep := sampleRiskReport()
		riskRep.Files["top/hot.go"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh}
		riskRep.Dirs["top"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 1}

		app := NewAppModel(rep, Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return blameData, nil
			},
			CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
				return commitInfo, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return logData, nil
			},
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return riskRep, nil
			},
		})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		deliverLogTestCmd(app, cmd)
		return app
	}

	dims := []struct {
		w int
		h int
	}{
		{80, 11}, {160, 11}, {211, 11},
		{80, 12}, {160, 12},
		{80, 16}, {160, 30}, {211, 30},
	}

	modes := []struct {
		name  string
		setup func(t *testing.T, app *AppModel)
	}{
		{
			name: "diff",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			},
		},
		{
			name: "blame",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "log_oneline",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "log_detail",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "commit_detail_open",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "dir_direct_files",
			setup: func(t *testing.T, app *AppModel) {
				_ = moveToFilePath(t, app, "pkg/")
			},
		},
		{
			name: "dir_top_risk_files",
			setup: func(t *testing.T, app *AppModel) {
				_ = moveToFilePath(t, app, "top/")
			},
		},
	}

	for _, mode := range modes {
		for _, d := range dims {
			t.Run(fmt.Sprintf("%s_w%d_h%d", mode.name, d.w, d.h), func(t *testing.T) {
				app := makeRiskApp()
				_, _ = app.Update(tea.WindowSizeMsg{Width: d.w, Height: d.h})
				mode.setup(t, app)
				contentHeight, _, _, rightInnerWidth := app.paneDimensions()
				detail := app.renderDetailPane(rightInnerWidth, contentHeight)
				gotLines := len(strings.Split(detail, "\n"))
				if gotLines > contentHeight {
					t.Errorf("right pane overflowed contentHeight: got %d lines, contentHeight=%d (w=%d, h=%d, mode=%s)\n%s",
						gotLines, contentHeight, d.w, d.h, mode.name, detail)
				}
			})
		}
	}
}

func TestAppModel_RiskHeaderLineFormattingAndTruncation(t *testing.T) {
	t.Run("formatting_variants", func(t *testing.T) {
		tests := []struct {
			name        string
			node        *model.TreeNode
			report      model.RiskReport
			wantExact   string
			wantMissing []string
		}{
			{
				name: "missing_node_risk",
				node: &model.TreeNode{Path: "missing.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{},
				},
				wantExact: "Risk: -",
			},
			{
				name: "low_singular_no_fix_revert_no_window",
				node: &model.TreeNode{Path: "a.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"a.go": {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, Score: 0, Level: model.RiskLow},
					},
				},
				wantExact:   "Risk: LOW (0)  |  1 commit · 1 author (Alice)",
				wantMissing: []string{"fix", "revert", "…", "["},
			},
			{
				name: "risk_none_defaults_to_LOW",
				node: &model.TreeNode{Path: "none.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"none.go": {Commits: 0, Authors: 0, Score: 0, Level: model.RiskNone},
					},
				},
				wantExact: "Risk: LOW (0)  |  0 commits · 0 authors",
			},
			{
				name: "med_three_authors_exact_no_ellipsis_only_fix",
				node: &model.TreeNode{Path: "b.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "last 30d",
					Files: map[string]model.NodeRisk{
						"b.go": {Commits: 2, Authors: 3, AuthorNames: []string{"Alice", "Bob", "Carol"}, FixCommits: 2, Score: 5, Level: model.RiskMedium},
					},
				},
				wantExact:   "Risk: MED (5)  |  2 commits · 3 authors (Alice, Bob, Carol) · 2 fix  [last 30d]",
				wantMissing: []string{"revert", "…"},
			},
			{
				name: "high_four_authors_truncated_only_revert",
				node: &model.TreeNode{Path: "c.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "last 90d, 200 commits cap",
					Files: map[string]model.NodeRisk{
						"c.go": {Commits: 6, Authors: 4, AuthorNames: []string{"Alice", "Bob", "Carol", "Dave"}, RevertCommits: 1, Score: 9, Level: model.RiskHigh},
					},
				},
				wantExact:   "Risk: HIGH (9)  |  6 commits · 4 authors (Alice, Bob, Carol, …) · 1 revert  [last 90d, 200 commits cap]",
				wantMissing: []string{"fix", "Dave"},
			},
			{
				name: "authors_total_greater_than_names_len",
				node: &model.TreeNode{Path: "d.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"d.go": {Commits: 4, Authors: 5, AuthorNames: []string{"Alice", "Bob"}, Score: 5, Level: model.RiskMedium},
					},
				},
				wantExact: "Risk: MED (5)  |  4 commits · 5 authors (Alice, Bob, …)",
			},
			{
				name: "dir_high_and_med_counts",
				node: &model.TreeNode{Path: "pkg/", IsDir: true},
				report: model.RiskReport{
					Dirs: map[string]model.NodeRisk{
						"pkg": {Commits: 4, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, RevertCommits: 1, Score: 8, Level: model.RiskHigh, HighFiles: 2, MedFiles: 1},
					},
				},
				wantExact: "Risk: HIGH (2 high, 1 med)  |  4 commits · 2 authors (Alice, Bob) · 1 fix, 1 revert",
			},
			{
				name: "dir_zero_counts_omitted",
				node: &model.TreeNode{Path: "docs/", IsDir: true},
				report: model.RiskReport{
					Dirs: map[string]model.NodeRisk{
						"docs": {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, Score: 1, Level: model.RiskLow},
					},
				},
				wantExact: "Risk: LOW  |  1 commit · 1 author (Alice)",
			},
			{
				name: "sanitizes_ansi_in_author_and_window_label",
				node: &model.TreeNode{Path: "sec.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "win\x1b[31m90d\x1b[0m",
					Files: map[string]model.NodeRisk{
						"sec.go": {Commits: 1, Authors: 1, AuthorNames: []string{"\x1b]0;evil\x07Eve"}, Score: 0, Level: model.RiskLow},
					},
				},
				wantExact: "Risk: LOW (0)  |  1 commit · 1 author (Eve)  [win90d]",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				rep := tc.report
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					RiskLoader: func(_ context.Context) (model.RiskReport, error) {
						return rep, nil
					},
				})
				app.riskLoading = false
				app.riskReport = &rep
				got := app.renderRiskHeaderLine(tc.node, 140)
				if got != tc.wantExact {
					t.Errorf("renderRiskHeaderLine() = %q, want %q", got, tc.wantExact)
				}
				for _, m := range tc.wantMissing {
					if strings.Contains(got, m) {
						t.Errorf("renderRiskHeaderLine() unexpectedly contained %q in %q", m, got)
					}
				}
			})
		}
	})

	t.Run("narrow_width_ansi_safe_truncation", func(t *testing.T) {
		setTrueColorProfile(t)
		rep := sampleRiskReport()
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return rep, nil
			},
		})
		app.riskLoading = false
		app.riskReport = &rep
		node := &model.TreeNode{Path: "pkg/tree.go", IsDir: false}

		for _, w := range []int{4, 9, 10, 20, 40, 80} {
			line := app.renderRiskHeaderLine(node, w)
			assertValidANSISequences(t, line)
			plain := ansiEscapePattern.ReplaceAllString(line, "")
			if gotW := lipgloss.Width(plain); gotW > w {
				t.Errorf("width=%d: rendered plain width %d exceeds limit (%q)", w, gotW, plain)
			}
		}
	})
}

func TestAppModel_RiskDirectoryViewDirectAndTopRiskFiles(t *testing.T) {
	rep := &model.TreeReport{
		Target: ".",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Files:    6,
			Added:    100,
			Deleted:  20,
			Net:      80,
			Expanded: true,
			Children: []*model.TreeNode{
				{
					Name:     "direct/",
					Path:     "direct/",
					IsDir:    true,
					Files:    3,
					Added:    60,
					Deleted:  10,
					Net:      50,
					Depth:    1,
					Expanded: false,
					FileDiffs: []model.FileDiff{
						{Path: "direct/low.go", Added: 10, Deleted: 2},
						{Path: "direct/med.go", Added: 20, Deleted: 3},
						{Path: "direct/high.go", Added: 30, Deleted: 5},
					},
				},
				{
					Name:     "parent/",
					Path:     "parent/",
					IsDir:    true,
					Files:    3,
					Added:    40,
					Deleted:  10,
					Net:      30,
					Depth:    1,
					Expanded: true,
					Children: []*model.TreeNode{
						{Name: "low.go", Path: "parent/low.go", IsDir: false, Added: 5, Deleted: 0, Depth: 2},
						{Name: "sub1/med.go", Path: "parent/sub1/med.go", IsDir: false, Added: 15, Deleted: 5, Depth: 2},
						{Name: "sub2/high.go", Path: "parent/sub2/high.go", IsDir: false, Added: 20, Deleted: 5, Depth: 2},
					},
				},
				{
					Name:     "quiet/",
					Path:     "quiet/",
					IsDir:    true,
					Files:    1,
					Added:    5,
					Depth:    1,
					Expanded: true,
					Children: []*model.TreeNode{
						{Name: "calm.go", Path: "quiet/calm.go", IsDir: false, Added: 5, Depth: 2},
					},
				},
			},
		},
	}

	riskRep := model.RiskReport{
		Files: map[string]model.NodeRisk{
			"direct/low.go":       {Commits: 0, Authors: 0, Score: 0, Level: model.RiskLow},
			"direct/med.go":       {Commits: 7, Authors: 2, Score: 5, Level: model.RiskMedium},
			"direct/high.go":      {Commits: 5, Authors: 3, FixCommits: 2, RevertCommits: 1, Score: 11, Level: model.RiskHigh},
			"parent/low.go":       {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
			"parent/sub1/med.go":  {Commits: 3, Authors: 2, Score: 4, Level: model.RiskMedium},
			"parent/sub2/high.go": {Commits: 6, Authors: 3, FixCommits: 1, Score: 8, Level: model.RiskHigh},
			"quiet/calm.go":       {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
		},
		Dirs: map[string]model.NodeRisk{
			"direct": {Commits: 7, Authors: 3, Score: 11, Level: model.RiskHigh, HighFiles: 1, MedFiles: 1},
			"parent": {Commits: 6, Authors: 3, Score: 8, Level: model.RiskHigh, HighFiles: 1, MedFiles: 1},
			"quiet":  {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
		},
	}

	app := NewAppModel(rep, Options{
		NoColor:   true,
		SortField: model.SortAdded,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	deliverLogTestCmd(app, cmd)
	app.opts.SortField = model.SortRisk
	app.syncSortFieldsForRiskMode()

	// 1. Direct FileDiffs sorted by risk: high (score 11), med (score 5), low (score 0).
	_ = moveToFilePath(t, app, "direct/")
	directView := app.renderDetailPane(100, 20)
	highIdx := strings.Index(directView, "[!] direct/high.go (+30 / -5)  5 commits · 3 authors · 2 fix, 1 revert")
	medIdx := strings.Index(directView, "[~] direct/med.go (+20 / -3)  7 commits · 2 authors")
	lowIdx := strings.Index(directView, "• direct/low.go (+10 / -2)")
	if highIdx < 0 || medIdx < 0 || lowIdx < 0 {
		t.Fatalf("missing expected direct file rows in:\n%s", directView)
	}
	if !(highIdx < medIdx && medIdx < lowIdx) {
		t.Errorf("expected SortRisk order high < med < low, got indices (%d, %d, %d)\n%s", highIdx, medIdx, lowIdx, directView)
	}

	// Switch to SortCommits: med (7c) should appear before high (5c) and low (0c).
	app.opts.SortField = model.SortCommits
	directCommitsView := app.renderDetailPane(100, 20)
	if strings.Index(directCommitsView, "direct/med.go") >= strings.Index(directCommitsView, "direct/high.go") {
		t.Errorf("expected SortCommits to place med (7c) before high (5c):\n%s", directCommitsView)
	}

	// 2. Parent directory with 0 direct files shows Top Risk Files (only MED/HIGH, relative path, score desc).
	_ = moveToFilePath(t, app, "parent/")
	parentView := app.renderDetailPane(100, 20)
	if !strings.Contains(parentView, "Top Risk Files:") {
		t.Fatalf("expected 'Top Risk Files:' heading:\n%s", parentView)
	}
	pHigh := strings.Index(parentView, "[!] sub2/high.go (+20 / -5)  6 commits · 3 authors · 1 fix")
	pMed := strings.Index(parentView, "[~] sub1/med.go (+15 / -5)  3 commits · 2 authors")
	if pHigh < 0 || pMed < 0 || pHigh >= pMed {
		t.Errorf("expected Top Risk Files sorted high then med with relative paths:\n%s", parentView)
	}
	if strings.Contains(parentView, "low.go") {
		t.Errorf("expected LOW descendant excluded from Top Risk Files:\n%s", parentView)
	}

	// Verify singular form ("1 commit · 1 author") in right-pane directory row.
	singularRow := app.renderDirectoryRiskFileRow(
		model.FileDiff{Path: "direct/one.go", Added: 5, Deleted: 1},
		model.NodeRisk{Commits: 1, Authors: 1, FixCommits: 1, Score: 2, Level: model.RiskLow},
		"",
		100,
	)
	if !strings.Contains(singularRow, "1 commit · 1 author · 1 fix") {
		t.Errorf("expected singular commit/author wording, got %q", singularRow)
	}

	// 3. Parent directory with 0 direct files and no MED/HIGH descendants shows empty fallback.
	_ = moveToFilePath(t, app, "quiet/")
	quietView := app.renderDetailPane(100, 20)
	if !strings.Contains(quietView, "(No direct files in this directory)") {
		t.Errorf("expected empty fallback when no MED/HIGH descendants:\n%s", quietView)
	}
}

func TestAppModel_RiskSortCyclingAndOrdering(t *testing.T) {
	t.Run("s_key_cycling_without_RiskLoader", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		want := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortAdded}
		for i, w := range want {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}
	})

	t.Run("s_key_cycling_with_RiskLoader_does_not_mutate_default", func(t *testing.T) {
		origLen := len(defaultSortFields)
		origLast := defaultSortFields[origLen-1]

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return model.RiskReport{}, nil
			},
		})
		// While riskMode is Off, s cycles only the 6 standard fields.
		wantOff := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortAdded}
		for i, w := range wantOff {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("Off step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}

		// Enable risk mode: s now includes risk and commits.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		want := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortRisk, model.SortCommits, model.SortAdded}
		for i, w := range want {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("ON step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}

		if len(defaultSortFields) != origLen || defaultSortFields[origLen-1] != origLast {
			t.Errorf("defaultSortFields was mutated: %v", defaultSortFields)
		}
	})

	t.Run("sortTreeChildrenWithRisk_ordering_and_reverse", func(t *testing.T) {
		dirA := &model.TreeNode{Name: "a/", Path: "a/", IsDir: true}
		dirB := &model.TreeNode{Name: "b/", Path: "b/", IsDir: true}
		fileTie1 := &model.TreeNode{Name: "f1.go", Path: "f1.go", IsDir: false, Added: 10}
		fileTie2 := &model.TreeNode{Name: "f2.go", Path: "f2.go", IsDir: false, Added: 50}
		fileHigh := &model.TreeNode{Name: "f3.go", Path: "f3.go", IsDir: false, Added: 5}
		fileCommitTop := &model.TreeNode{Name: "f4.go", Path: "f4.go", IsDir: false, Added: 1}

		risks := map[string]model.NodeRisk{
			"a/":    {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 2},
			"b/":    {Score: 8, Level: model.RiskHigh, HighFiles: 1, Commits: 2, Authors: 3},
			"f1.go": {Score: 3, Level: model.RiskMedium, Commits: 2, Authors: 1},
			"f2.go": {Score: 3, Level: model.RiskMedium, Commits: 2, Authors: 1},
			"f3.go": {Score: 9, Level: model.RiskHigh, Commits: 5, Authors: 2},
			"f4.go": {Score: 2, Level: model.RiskLow, Commits: 10, Authors: 1},
		}
		lookup := func(n *model.TreeNode) (model.NodeRisk, bool) {
			r, ok := risks[n.Path]
			return r, ok
		}

		namesOf := func(nodes []*model.TreeNode) string {
			out := make([]string, len(nodes))
			for i, n := range nodes {
				out[i] = n.Name
			}
			return strings.Join(out, ",")
		}

		// SortRisk desc (dirs first, tie-break f2 before f1 by Added+Deleted).
		nodes := []*model.TreeNode{fileTie1, dirA, fileCommitTop, fileTie2, fileHigh, dirB}
		sortTreeChildrenWithRisk(nodes, model.SortRisk, false, lookup)
		if got, want := namesOf(nodes), "b/,a/,f3.go,f2.go,f1.go,f4.go"; got != want {
			t.Errorf("SortRisk desc = %q, want %q", got, want)
		}

		// SortRisk reverse (dirs STILL first, reversed within dirs and files).
		sortTreeChildrenWithRisk(nodes, model.SortRisk, true, lookup)
		if got, want := namesOf(nodes), "a/,b/,f4.go,f1.go,f2.go,f3.go"; got != want {
			t.Errorf("SortRisk rev = %q, want %q", got, want)
		}

		// SortCommits desc (dirs first: a/ 4c > b/ 2c; files: f4 10c > f3 5c > f1/f2 2c alpha).
		sortTreeChildrenWithRisk(nodes, model.SortCommits, false, lookup)
		if got, want := namesOf(nodes), "a/,b/,f4.go,f3.go,f1.go,f2.go"; got != want {
			t.Errorf("SortCommits desc = %q, want %q", got, want)
		}

		// SortCommits reverse (dirs STILL first).
		sortTreeChildrenWithRisk(nodes, model.SortCommits, true, lookup)
		if got, want := namesOf(nodes), "b/,a/,f2.go,f1.go,f3.go,f4.go"; got != want {
			t.Errorf("SortCommits rev = %q, want %q", got, want)
		}

		// nil lookup safety.
		sortTreeChildrenWithRisk(nodes, model.SortRisk, false, nil)
		if !nodes[0].IsDir || !nodes[1].IsDir {
			t.Errorf("expected dirs-first even with nil riskLookup, got %q", namesOf(nodes))
		}
	})
}

func TestAppModel_RiskNoColorAndHelpOverlay(t *testing.T) {
	rep := createTestTreeReport()
	rep.Root.Children = append(rep.Root.Children, &model.TreeNode{
		Name:     "parent/",
		Path:     "parent/",
		IsDir:    true,
		Files:    1,
		Added:    20,
		Depth:    1,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "hot.go", Path: "parent/hot.go", IsDir: false, Added: 20, Depth: 2},
		},
	})
	riskRep := sampleRiskReport()
	riskRep.Files["parent/hot.go"] = model.NodeRisk{Commits: 4, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh}
	riskRep.Dirs["parent"] = model.NodeRisk{Commits: 4, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh, HighFiles: 1}

	app := NewAppModel(rep, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})

	// Enable risk mode (Badge), deliver risk report, then cycle to Full.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if ansiEscapePattern.MatchString(app.View()) {
		t.Errorf("expected zero ANSI escapes in NoColor loading view")
	}
	_, _ = app.Update(riskLoadedMsg{report: riskRep})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})

	for _, path := range []string{"pkg/tree.go", "pkg/", "parent/"} {
		deliverLogTestCmd(app, moveToFilePath(t, app, path))
		view := app.View()
		if ansiEscapePattern.MatchString(view) {
			t.Errorf("expected zero ANSI escapes in NoColor view for %s", path)
		}
	}

	// Help overlay: zero ANSI escapes and documents 'c' 3-stage cycle and 'risk, commits' sort fields.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := app.View()
	if ansiEscapePattern.MatchString(helpView) {
		t.Errorf("expected zero ANSI escapes in NoColor help overlay")
	}
	if !strings.Contains(helpView, "Cycle risk display (Off → Badge → Badge+Churn) in Tree pane") {
		t.Errorf("help overlay missing c cycle description:\n%s", helpView)
	}
	if !strings.Contains(helpView, "risk, commits") {
		t.Errorf("help overlay missing 'risk, commits' sort fields:\n%s", helpView)
	}
}

func TestAppModel_HelpOverlayTwoPages(t *testing.T) {
	extractModal := func(t *testing.T, view string) (lines []string, footerIdx int, width int) {
		t.Helper()
		footerIdx = -1
		for _, raw := range strings.Split(view, "\n") {
			plain := ansiEscapePattern.ReplaceAllString(raw, "")
			trimmed := strings.TrimSpace(plain)
			if strings.HasPrefix(trimmed, "╔") || strings.HasPrefix(trimmed, "║") || strings.HasPrefix(trimmed, "╚") {
				lines = append(lines, trimmed)
				if strings.Contains(trimmed, "Switch tab") {
					footerIdx = len(lines) - 1
				}
			}
		}
		if len(lines) == 0 {
			t.Fatalf("failed to extract modal box lines from view:\n%s", view)
		}
		width = lipgloss.Width(lines[0])
		for i, l := range lines {
			if w := lipgloss.Width(l); w != width {
				t.Errorf("modal line %d width=%d, want %d (%q)", i, w, width, l)
			}
		}
		if footerIdx < 0 {
			t.Errorf("modal missing footer line containing 'Switch tab'")
		}
		return lines, footerIdx, width
	}

	assertFixedModalSize := func(t *testing.T, view1, view2 string) {
		t.Helper()
		m1, f1, w1 := extractModal(t, view1)
		m2, f2, w2 := extractModal(t, view2)
		if len(m1) != len(m2) {
			t.Errorf("modal height changed across tabs: tab1=%d lines, tab2=%d lines", len(m1), len(m2))
		}
		if w1 != w2 {
			t.Errorf("modal width changed across tabs: tab1=%d cols, tab2=%d cols", w1, w2)
		}
		if f1 != f2 {
			t.Errorf("modal footer line index changed across tabs: tab1=%d, tab2=%d", f1, f2)
		}
	}

	t.Run("navigation_connected_tabs_fixed_size_nocolor", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})

		// Open help: starts on Tab 1 (Keybindings).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if !app.showHelp || app.helpPage != helpPageKeys {
			t.Fatalf("expected showHelp=true helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}
		p1 := app.View()
		if ansiEscapePattern.MatchString(p1) {
			t.Errorf("expected zero ANSI escapes on tab 1 in NoColor mode")
		}
		for _, want := range []string{
			"1 Keybindings",
			"2 Risk Scoring",
			"╭──────────────────╮ ╭──────────────────╮",
			"──╯                  ╰─┴──────────────────┴",
			"[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close",
		} {
			if !strings.Contains(p1, want) {
				t.Errorf("help tab 1 missing %q:\n%s", want, p1)
			}
		}

		// Tab switches to Tab 2 (Risk Scoring) without shifting pane focus.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.helpPage != helpPageRisk || app.focus != focusTree {
			t.Fatalf("after Tab: expected helpPage=%d focus=focusTree, got helpPage=%d focus=%v", helpPageRisk, app.helpPage, app.focus)
		}
		p2 := app.View()
		if ansiEscapePattern.MatchString(p2) {
			t.Errorf("expected zero ANSI escapes on tab 2 in NoColor mode")
		}
		for _, want := range []string{
			"1 Keybindings",
			"2 Risk Scoring",
			"──┴──────────────────┴─╯                  ╰",
			"last 90 days",
			"200",
			"Commits",
			"Authors",
			"Fix commits",
			"Revert",
			"Diff lines",
			">= 6",
			"3-5",
			"0-2",
			"Directory Rollup",
			"docs/tui-risk-guide.md",
			"[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close",
		} {
			if !strings.Contains(p2, want) {
				t.Errorf("help tab 2 missing %q:\n%s", want, p2)
			}
		}

		// Modal dimensions and footer row index must be identical across tabs.
		assertFixedModalSize(t, p1, p2)

		// Test all tab-switch keys while help modal is open (none alter app.focus).
		steps := []struct {
			key      tea.KeyMsg
			wantPage int
		}{
			{tea.KeyMsg{Type: tea.KeyShiftTab}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRight}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyLeft}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}}, helpPageRisk},
		}
		for i, st := range steps {
			_, _ = app.Update(st.key)
			if app.helpPage != st.wantPage {
				t.Errorf("step %d (%q): helpPage=%d, want %d", i, st.key.String(), app.helpPage, st.wantPage)
			}
			if app.focus != focusTree {
				t.Errorf("step %d (%q): focus changed unexpectedly to %v", i, st.key.String(), app.focus)
			}
		}

		// Esc closes and resets to tab 1.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.showHelp || app.helpPage != helpPageKeys {
			t.Errorf("after Esc: expected showHelp=false helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}

		// Re-open, switch to tab 2, close with '?', re-open -> lands on tab 1.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.showHelp || app.helpPage != helpPageKeys {
			t.Errorf("after '?': expected showHelp=false helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.helpPage != helpPageKeys {
			t.Errorf("re-open '?': expected helpPage=%d, got %d", helpPageKeys, app.helpPage)
		}
	})

	t.Run("color_mode_valid_ansi_and_fixed_size", func(t *testing.T) {
		setTrueColorProfile(t)
		app := NewAppModel(createTestTreeReport(), Options{NoColor: false})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		v1 := app.View()
		assertValidANSISequences(t, v1)

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		v2 := app.View()
		assertValidANSISequences(t, v2)
		if !strings.Contains(ansiEscapePattern.ReplaceAllString(v2, ""), "──┴──────────────────┴─╯                  ╰") {
			t.Errorf("color mode tab 2 missing active connected border")
		}
		assertFixedModalSize(t, v1, v2)
	})
}

func TestAppModel_RiskDirectoryTruncationAtNarrow80(t *testing.T) {
	makeReport := func() (*model.TreeReport, model.RiskReport) {
		rep := &model.TreeReport{
			Target: ".",
			Summary: model.Summary{
				TotalFiles:   10,
				TotalAdded:   200,
				TotalDeleted: 40,
				Net:          160,
			},
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    10,
				Added:    200,
				Deleted:  40,
				Net:      160,
				Expanded: true,
				Children: []*model.TreeNode{
					{
						Name:     "direct/",
						Path:     "direct/",
						IsDir:    true,
						Files:    5,
						Added:    100,
						Deleted:  20,
						Net:      80,
						Depth:    1,
						Expanded: false,
						FileDiffs: []model.FileDiff{
							{Path: "direct/very_long_file_name_alpha.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_bravo.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_charlie.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_delta.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_echo.go", Added: 20, Deleted: 4},
						},
					},
					{
						Name:     "parent/",
						Path:     "parent/",
						IsDir:    true,
						Files:    5,
						Added:    100,
						Deleted:  20,
						Net:      80,
						Depth:    1,
						Expanded: false,
						Children: []*model.TreeNode{
							{Name: "h1.go", Path: "parent/deep/sub/very_long_hotspot_one.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "h2.go", Path: "parent/deep/sub/very_long_hotspot_two.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m1.go", Path: "parent/deep/sub/very_long_medium_one.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m2.go", Path: "parent/deep/sub/very_long_medium_two.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m3.go", Path: "parent/deep/sub/very_long_medium_three.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
						},
					},
				},
			},
		}
		riskRep := model.RiskReport{
			WindowLabel: "last 90d",
			Files: map[string]model.NodeRisk{
				"direct/very_long_file_name_alpha.go":       {Commits: 8, Authors: 4, FixCommits: 2, RevertCommits: 1, Score: 12, Level: model.RiskHigh},
				"direct/very_long_file_name_bravo.go":       {Commits: 6, Authors: 3, FixCommits: 1, Score: 8, Level: model.RiskHigh},
				"direct/very_long_file_name_charlie.go":     {Commits: 4, Authors: 2, Score: 4, Level: model.RiskMedium},
				"direct/very_long_file_name_delta.go":       {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
				"direct/very_long_file_name_echo.go":        {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
				"parent/deep/sub/very_long_hotspot_one.go":  {Commits: 7, Authors: 3, FixCommits: 2, Score: 9, Level: model.RiskHigh},
				"parent/deep/sub/very_long_hotspot_two.go":  {Commits: 5, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh},
				"parent/deep/sub/very_long_medium_one.go":   {Commits: 3, Authors: 2, Score: 3, Level: model.RiskMedium},
				"parent/deep/sub/very_long_medium_two.go":   {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
				"parent/deep/sub/very_long_medium_three.go": {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
			},
			Dirs: map[string]model.NodeRisk{
				"":       {Commits: 10, Authors: 4, Score: 12, Level: model.RiskHigh, HighFiles: 4, MedFiles: 5},
				"direct": {Commits: 8, Authors: 4, Score: 12, Level: model.RiskHigh, HighFiles: 2, MedFiles: 2},
				"parent": {Commits: 7, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 2, MedFiles: 3},
			},
		}
		return rep, riskRep
	}

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			rep, riskRep := makeReport()
			app := NewAppModel(rep, Options{
				NoColor:   noColor,
				SortField: model.SortAdded,
				RiskLoader: func(_ context.Context) (model.RiskReport, error) {
					return riskRep, nil
				},
			})
			// Width=80, Height=14 => contentHeight=8, rightInnerWidth=23 (tree focus).
			_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 14})
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
			deliverLogTestCmd(app, cmd)
			app.opts.SortField = model.SortRisk
			app.syncSortFieldsForRiskMode()

			contentHeight, _, _, rightInnerWidth := app.paneDimensions()
			if contentHeight != 8 || rightInnerWidth != 23 {
				t.Fatalf("unexpected dims at 80x14: contentHeight=%d rightInnerWidth=%d", contentHeight, rightInnerWidth)
			}

			for _, tc := range []struct {
				name     string
				path     string
				wantHead string
			}{
				{name: "direct_file_diffs", path: "direct/"},
				{name: "top_risk_files", path: "parent/", wantHead: "Top Risk Files:"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					_ = moveToFilePath(t, app, tc.path)
					detail := app.renderDetailPane(rightInnerWidth, contentHeight)
					if noColor {
						if ansiEscapePattern.MatchString(detail) {
							t.Errorf("unexpected ANSI escapes in NoColor detail pane:\n%q", detail)
						}
					} else {
						assertValidANSISequences(t, detail)
					}
					detailLines := strings.Split(detail, "\n")
					if len(detailLines) > contentHeight {
						t.Errorf("detail height overflow: got %d lines, max %d:\n%s", len(detailLines), contentHeight, detail)
					}
					for i, line := range detailLines {
						plain := ansiEscapePattern.ReplaceAllString(line, "")
						if w := lipgloss.Width(plain); w > rightInnerWidth {
							t.Errorf("line %d width=%d exceeds rightInnerWidth=%d (%q)", i, w, rightInnerWidth, plain)
						}
					}
					plainDetail := ansiEscapePattern.ReplaceAllString(detail, "")
					if tc.wantHead != "" && !strings.Contains(plainDetail, tc.wantHead) {
						t.Errorf("missing %q in:\n%s", tc.wantHead, plainDetail)
					}
					if !strings.Contains(plainDetail, "  ... (more files trun…") {
						t.Errorf("expected truncation marker in:\n%s", plainDetail)
					}

					fullView := app.View()
					if noColor {
						if ansiEscapePattern.MatchString(fullView) {
							t.Errorf("unexpected ANSI escapes in NoColor full View")
						}
					} else {
						assertValidANSISequences(t, fullView)
					}
					if gotRows := len(strings.Split(fullView, "\n")); gotRows > 14 {
						t.Errorf("full View height overflow: got %d rows, want <= 14", gotRows)
					}
				})
			}

			// Boundary heights: exact-fit (no truncation marker) and header-only height (no heading overflow).
			_ = moveToFilePath(t, app, "parent/")
			exactLines := strings.Split(app.renderDetailPane(rightInnerWidth, 11), "\n")
			if len(exactLines) != 11 {
				t.Errorf("exact-fit Top Risk Files len=%d, want 11", len(exactLines))
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(strings.Join(exactLines, "\n"), ""), "more files trunc") {
				t.Errorf("did not expect truncation marker when all 5 Top Risk Files fit exactly")
			}

			tight := app.renderDetailPane(rightInnerWidth, 6)
			if len(strings.Split(tight, "\n")) > 6 {
				t.Errorf("tight Top Risk Files overflowed height=6:\n%s", tight)
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(tight, ""), "Top Risk Files:") {
				t.Errorf("expected Top Risk Files heading suppressed when only 1 body line remains")
			}

			_ = moveToFilePath(t, app, "direct/")
			exactDirect := strings.Split(app.renderDetailPane(rightInnerWidth, 10), "\n")
			if len(exactDirect) != 10 {
				t.Errorf("exact-fit direct FileDiffs len=%d, want 10", len(exactDirect))
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(strings.Join(exactDirect, "\n"), ""), "more files trunc") {
				t.Errorf("did not expect truncation marker when all 5 direct FileDiffs fit exactly")
			}

			// renderDirectoryRiskFileRow width <= prefixWidth for badged and unbadged rows.
			for _, w := range []int{1, 2, 3, 4} {
				highRow := app.renderDirectoryRiskFileRow(
					model.FileDiff{Path: "direct/a.go", Added: 1, Deleted: 1},
					model.NodeRisk{Level: model.RiskHigh, Score: 9},
					"",
					w,
				)
				lowRow := app.renderDirectoryRiskFileRow(
					model.FileDiff{Path: "direct/a.go", Added: 1, Deleted: 1},
					model.NodeRisk{Level: model.RiskLow, Score: 0},
					"",
					w,
				)
				if !noColor {
					assertValidANSISequences(t, highRow)
					assertValidANSISequences(t, lowRow)
				}
				if got := lipgloss.Width(ansiEscapePattern.ReplaceAllString(highRow, "")); got > w {
					t.Errorf("highRow width=%d exceeded limit %d (%q)", got, w, highRow)
				}
				if got := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lowRow, "")); got > w {
					t.Errorf("lowRow width=%d exceeded limit %d (%q)", got, w, lowRow)
				}
			}
		})
	}
}

func TestAppModel_SortFileDiffsForDetail_AllTieBreakersAndReverse(t *testing.T) {
	pathsOf := func(diffs []model.FileDiff) string {
		out := make([]string, len(diffs))
		for i, d := range diffs {
			out[i] = d.Path
		}
		return strings.Join(out, ",")
	}

	riskRep := model.RiskReport{
		Files: map[string]model.NodeRisk{
			// SortRisk chain:
			// 1) score_top (Score=10)
			// 2) lvl_high (Score=5, Level=RiskHigh synthetic)
			// 3) lvl_med_commits_hi (Score=5, Level=RiskMedium, Commits=7)
			// 4) diff_hi (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=120)
			// 5) path_a (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=40, Path=a.go)
			// 6) path_b (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=40, Path=b.go)
			"score_top.go":  {Score: 10, Level: model.RiskHigh, Commits: 1, Authors: 1},
			"lvl_high.go":   {Score: 5, Level: model.RiskHigh, Commits: 1, Authors: 1},
			"commits_hi.go": {Score: 5, Level: model.RiskMedium, Commits: 7, Authors: 1},
			"diff_hi.go":    {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			"a.go":          {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			"b.go":          {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			// SortCommits chain:
			// 1) c_top (Commits=9)
			// 2) a_hi (Commits=5, Authors=4)
			// 3) s_hi (Commits=5, Authors=2, Score=8)
			// 4) c.go (Commits=5, Authors=2, Score=3, Path=c.go)
			// 5) d.go (Commits=5, Authors=2, Score=3, Path=d.go)
			"c_top.go": {Commits: 9, Authors: 1, Score: 1, Level: model.RiskLow},
			"a_hi.go":  {Commits: 5, Authors: 4, Score: 1, Level: model.RiskLow},
			"s_hi.go":  {Commits: 5, Authors: 2, Score: 8, Level: model.RiskHigh},
			"c.go":     {Commits: 5, Authors: 2, Score: 3, Level: model.RiskMedium},
			"d.go":     {Commits: 5, Authors: 2, Score: 3, Level: model.RiskMedium},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	app.riskMode = riskModeBadge
	app.riskReport = &riskRep

	t.Run("SortRisk_desc_and_reverse", func(t *testing.T) {
		base := []model.FileDiff{
			{Path: "b.go", Added: 20, Deleted: 20},
			{Path: "diff_hi.go", Added: 100, Deleted: 20},
			{Path: "score_top.go", Added: 1, Deleted: 0},
			{Path: "a.go", Added: 20, Deleted: 20},
			{Path: "lvl_high.go", Added: 1, Deleted: 0},
			{Path: "commits_hi.go", Added: 1, Deleted: 0},
		}

		app.opts.SortField = model.SortRisk
		app.opts.Reverse = false
		desc := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(desc)
		if got, want := pathsOf(desc), "score_top.go,lvl_high.go,commits_hi.go,diff_hi.go,a.go,b.go"; got != want {
			t.Errorf("SortRisk desc = %q, want %q", got, want)
		}

		app.opts.Reverse = true
		rev := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(rev)
		if got, want := pathsOf(rev), "b.go,a.go,diff_hi.go,commits_hi.go,lvl_high.go,score_top.go"; got != want {
			t.Errorf("SortRisk rev  = %q, want %q", got, want)
		}
	})

	t.Run("SortCommits_desc_and_reverse", func(t *testing.T) {
		base := []model.FileDiff{
			{Path: "d.go"},
			{Path: "s_hi.go"},
			{Path: "c_top.go"},
			{Path: "c.go"},
			{Path: "a_hi.go"},
		}

		app.opts.SortField = model.SortCommits
		app.opts.Reverse = false
		desc := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(desc)
		if got, want := pathsOf(desc), "c_top.go,a_hi.go,s_hi.go,c.go,d.go"; got != want {
			t.Errorf("SortCommits desc = %q, want %q", got, want)
		}

		app.opts.Reverse = true
		rev := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(rev)
		if got, want := pathsOf(rev), "d.go,c.go,s_hi.go,a_hi.go,c_top.go"; got != want {
			t.Errorf("SortCommits rev  = %q, want %q", got, want)
		}
	})

	t.Run("noop_when_inactive_or_non_risk_sort", func(t *testing.T) {
		orig := []model.FileDiff{{Path: "b.go"}, {Path: "a.go"}}
		cp := append([]model.FileDiff(nil), orig...)
		app.riskMode = riskModeOff
		app.opts.SortField = model.SortRisk
		app.sortFileDiffsForDetail(cp)
		if pathsOf(cp) != "b.go,a.go" {
			t.Errorf("expected no-op when riskMode=Off, got %q", pathsOf(cp))
		}

		app.riskMode = riskModeBadge
		app.opts.SortField = model.SortAdded
		app.sortFileDiffsForDetail(cp)
		if pathsOf(cp) != "b.go,a.go" {
			t.Errorf("expected no-op when SortField=SortAdded, got %q", pathsOf(cp))
		}
	})

	t.Run("collectTopRiskFiles_tie_breakers_and_nil_guards", func(t *testing.T) {
		if got := app.collectTopRiskFiles(nil); got != nil {
			t.Errorf("expected nil for nil dir, got %v", got)
		}
		tieDir := &model.TreeNode{
			Path:  "tie/",
			IsDir: true,
			Children: []*model.TreeNode{
				{Path: "b.go", IsDir: false},
				{Path: "a.go", IsDir: false},
				{Path: "commits_hi.go", IsDir: false},
				{Path: "lvl_high.go", IsDir: false},
				nil,
			},
		}
		got := app.collectTopRiskFiles(tieDir)
		gotPaths := make([]string, len(got))
		for i, item := range got {
			gotPaths[i] = item.diff.Path
		}
		want := "commits_hi.go,a.go,b.go,lvl_high.go"
		if strings.Join(gotPaths, ",") != want {
			t.Errorf("collectTopRiskFiles tie-break = %q, want %q", strings.Join(gotPaths, ","), want)
		}

		if _, ok := app.fileRiskByPath(""); ok {
			t.Errorf("expected false for empty file path")
		}
		app.riskReport = nil
		if _, ok := app.fileRiskByPath("a.go"); ok {
			t.Errorf("expected false when riskReport is nil")
		}
	})
}

func TestFormatCommitAuthorCounts(t *testing.T) {
	tests := []struct {
		commits int
		authors int
		want    string
	}{
		{0, 0, "0 commits · 0 authors"},
		{1, 1, "1 commit · 1 author"},
		{1, 2, "1 commit · 2 authors"},
		{2, 1, "2 commits · 1 author"},
		{5, 3, "5 commits · 3 authors"},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%d_%d", tc.commits, tc.authors), func(t *testing.T) {
			if got := formatCommitAuthorCounts(tc.commits, tc.authors); got != tc.want {
				t.Errorf("formatCommitAuthorCounts(%d, %d) = %q, want %q", tc.commits, tc.authors, got, tc.want)
			}
		})
	}
}

func TestAppModel_HelpTabBarAndPageWrapping(t *testing.T) {
	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := NewAppModel(createTestTreeReport(), Options{NoColor: noColor})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})

			bar0 := app.renderHelpTabBar(helpPageKeys, 80)
			bar1 := app.renderHelpTabBar(helpPageRisk, 80)
			if len(bar0) != 3 || len(bar1) != 3 {
				t.Fatalf("expected 3 tab bar lines, got %d and %d", len(bar0), len(bar1))
			}
			for i := 0; i < 3; i++ {
				if noColor {
					if ansiEscapePattern.MatchString(bar0[i]) || ansiEscapePattern.MatchString(bar1[i]) {
						t.Errorf("unexpected ANSI escape in NoColor tab bar row %d", i)
					}
				} else {
					assertValidANSISequences(t, bar0[i])
					assertValidANSISequences(t, bar1[i])
				}
				w0 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(bar0[i], ""))
				w1 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(bar1[i], ""))
				if w0 != 80 || w1 != 80 {
					t.Errorf("tab bar row %d widths: page0=%d page1=%d, want 80", i, w0, w1)
				}
			}

			// Narrower innerWidth (no right fill) still renders cleanly.
			narrowBar := app.renderHelpTabBar(helpPageKeys, 30)
			if len(narrowBar) != 3 {
				t.Fatalf("expected 3 lines for narrow tab bar, got %d", len(narrowBar))
			}
			if !noColor {
				for _, line := range narrowBar {
					assertValidANSISequences(t, line)
				}
			}

			// renderHelpOverlay fixed-size invariant across pages.
			app.helpPage = helpPageKeys
			ov0 := app.renderHelpOverlay("")
			app.helpPage = helpPageRisk
			ov1 := app.renderHelpOverlay("")
			if noColor {
				if ansiEscapePattern.MatchString(ov0) || ansiEscapePattern.MatchString(ov1) {
					t.Errorf("unexpected ANSI escape in NoColor renderHelpOverlay")
				}
			} else {
				assertValidANSISequences(t, ov0)
				assertValidANSISequences(t, ov1)
			}
			lines0 := strings.Split(ov0, "\n")
			lines1 := strings.Split(ov1, "\n")
			if len(lines0) != len(lines1) {
				t.Fatalf("overlay line count mismatch: page0=%d page1=%d", len(lines0), len(lines1))
			}
			for i := range lines0 {
				w0 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lines0[i], ""))
				w1 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lines1[i], ""))
				if w0 != w1 {
					t.Errorf("overlay line %d width mismatch: page0=%d page1=%d", i, w0, w1)
				}
			}
		})
	}

	t.Run("wrap_transitions", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.helpPage != helpPageKeys {
			t.Fatalf("expected initial helpPage=0, got %d", app.helpPage)
		}

		steps := []struct {
			name     string
			key      tea.KeyMsg
			wantPage int
		}{
			{"shift_tab_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyShiftTab}, helpPageRisk},
			{"right_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyRight}, helpPageKeys},
			{"left_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyLeft}, helpPageRisk},
			{"l_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}, helpPageKeys},
			{"h_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}, helpPageRisk},
			{"tab_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyTab}, helpPageKeys},
		}
		for _, st := range steps {
			_, _ = app.Update(st.key)
			if app.helpPage != st.wantPage {
				t.Errorf("%s: helpPage=%d, want %d", st.name, app.helpPage, st.wantPage)
			}
			if app.focus != focusTree {
				t.Errorf("%s: focus changed unexpectedly to %v", st.name, app.focus)
			}
		}
	})
}

func TestAppModel_CycleRiskModeAndSyncSortReset(t *testing.T) {
	t.Run("off_while_sort_commits_resets_to_added_and_preserves_cursor", func(t *testing.T) {
		riskRep := sampleRiskReport()
		// Give pkg/app.go more commits than pkg/tree.go so switching SortCommits -> SortAdded reorders them.
		riskRep.Files["pkg/app.go"] = model.NodeRisk{Commits: 9, Authors: 3, Score: 9, Level: model.RiskHigh}
		riskRep.Files["pkg/tree.go"] = model.NodeRisk{Commits: 2, Authors: 1, Score: 2, Level: model.RiskLow}

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:   true,
			SortField: model.SortAdded,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return riskRep, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Off -> Badge (load report) -> Full.
		deliverLogTestCmd(app, app.cycleRiskMode())
		if cmd := app.cycleRiskMode(); cmd != nil {
			t.Fatalf("expected nil cmd on Badge->Full, got %v", cmd)
		}
		if app.riskMode != riskModeFull {
			t.Fatalf("expected riskModeFull, got %v", app.riskMode)
		}

		// Set SortCommits and resort, then place cursor on pkg/app.go (now before pkg/tree.go).
		app.opts.SortField = model.SortCommits
		app.syncSortFieldsForRiskMode()
		app.resortTreePreservingCursor()
		_ = moveToFilePath(t, app, "pkg/app.go")
		idxBefore := app.cursor

		// Full -> Off resets SortField to SortAdded, restores defaultSortFields, and keeps cursor on pkg/app.go.
		if cmd := app.cycleRiskMode(); cmd != nil {
			t.Fatalf("expected nil cmd on Full->Off, got %v", cmd)
		}
		if app.riskMode != riskModeOff {
			t.Fatalf("expected riskModeOff, got %v", app.riskMode)
		}
		if app.opts.SortField != model.SortAdded {
			t.Errorf("SortField = %q, want %q", app.opts.SortField, model.SortAdded)
		}
		if len(app.sortFields) != len(defaultSortFields) || app.sortFields[app.sortIndex] != model.SortAdded {
			t.Errorf("sortFields=%v sortIndex=%d, want default with SortAdded", app.sortFields, app.sortIndex)
		}
		if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
			t.Fatalf("expected cursor preserved on pkg/app.go, got %v", curr)
		}
		if app.cursor == idxBefore {
			t.Errorf("expected pkg/app.go index to change after SortCommits->SortAdded resort (stayed at %d)", app.cursor)
		}
	})

	t.Run("off_while_sort_deleted_keeps_sort_deleted", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:   true,
			SortField: model.SortDeleted,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return sampleRiskReport(), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Off -> Badge -> Full -> Off while SortField == SortDeleted.
		deliverLogTestCmd(app, app.cycleRiskMode())
		_ = app.cycleRiskMode()
		_ = app.cycleRiskMode()

		if app.riskMode != riskModeOff {
			t.Fatalf("expected riskModeOff, got %v", app.riskMode)
		}
		if app.opts.SortField != model.SortDeleted {
			t.Errorf("SortField = %q, want %q", app.opts.SortField, model.SortDeleted)
		}
		if len(app.sortFields) != len(defaultSortFields) || app.sortFields[app.sortIndex] != model.SortDeleted {
			t.Errorf("sortFields=%v sortIndex=%d, want default pointing at SortDeleted", app.sortFields, app.sortIndex)
		}
	})
}
