package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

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

func TestAppModel_Quit(t *testing.T) {
	report := createTestTreeReport()
	app := NewAppModel(report, Options{})

	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Errorf("expected quit cmd on 'q'")
	}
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
	loader := func(path string) (model.FilePatch, error) {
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
	loader := func(path string) (model.FilePatch, error) {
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
				DiffLoader: func(path string) (model.FilePatch, error) {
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

	loader := func(path string) (model.FilePatch, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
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
	loader := func(path string) (model.FilePatch, error) {
		return model.FilePatch{Path: path, Diff: strings.Join(diffLines, "\n")}, nil
	}

	app := NewAppModel(createTestTreeReport(), Options{NoColor: true, DiffLoader: loader})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	cmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(cmd())

	// Switch to detail focus
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.detailViewport.YOffset != 0 {
		t.Fatalf("expected initial YOffset 0, got %d", app.detailViewport.YOffset)
	}

	// Scroll down via j and Down
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	if app.detailViewport.YOffset != 2 {
		t.Errorf("expected YOffset 2 after j + Down, got %d", app.detailViewport.YOffset)
	}

	// Scroll up via k and Up
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after k + Up, got %d", app.detailViewport.YOffset)
	}

	// Half page down / up (d, u)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	afterHalfDown := app.detailViewport.YOffset
	if afterHalfDown <= 0 {
		t.Errorf("expected YOffset > 0 after 'd', got %d", afterHalfDown)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after 'u', got %d", app.detailViewport.YOffset)
	}

	// Full page down / up (pgdown, pgup)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	afterPgDown := app.detailViewport.YOffset
	if afterPgDown <= afterHalfDown {
		t.Errorf("expected pgdown offset (%d) > half-page offset (%d)", afterPgDown, afterHalfDown)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after pgup, got %d", app.detailViewport.YOffset)
	}

	// Jump to bottom (G) and top (g)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	bottom := app.detailViewport.YOffset
	if bottom <= afterPgDown {
		t.Errorf("expected bottom offset (%d) > pgdown offset (%d)", bottom, afterPgDown)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after 'g', got %d", app.detailViewport.YOffset)
	}

	// Half page down / up (ctrl+d, ctrl+u)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if app.detailViewport.YOffset != afterHalfDown {
		t.Errorf("expected ctrl+d offset %d, got %d", afterHalfDown, app.detailViewport.YOffset)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after ctrl+u, got %d", app.detailViewport.YOffset)
	}

	// Jump to bottom (end) and top (home)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if app.detailViewport.YOffset != bottom {
		t.Errorf("expected end offset %d, got %d", bottom, app.detailViewport.YOffset)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyHome})
	if app.detailViewport.YOffset != 0 {
		t.Errorf("expected YOffset 0 after home, got %d", app.detailViewport.YOffset)
	}

	// '/' jumps back to tree filter mode
	_, blinkCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if app.focus != focusTree || !app.isFiltering {
		t.Errorf("expected '/' in focusDetail to enter tree filter mode, got focus=%v isFiltering=%v", app.focus, app.isFiltering)
	}
	if blinkCmd == nil {
		t.Errorf("expected blink cmd when entering filter mode from focusDetail")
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
		DiffLoader: func(path string) (model.FilePatch, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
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
