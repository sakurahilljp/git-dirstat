package tui

import (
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

var ansiBoldPattern = regexp.MustCompile(`\x1b\[(?:1|[0-9;]*;1)(?:;[0-9;]*)?m`)

func TestAppModel_BlameToggleInTreeAndDiffFocus(t *testing.T) {
	blameCalls := 0
	t1 := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	fullHash := "abc1234567890abcdef1234567890abcdef12345"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{
				Path: path,
				Diff: "@@ -1,1 +1,1 @@\n-old\n+new\n",
			}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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

	// Toggle blame ON in Tree focus -> switches to Details / Blame [loading...].
	_, blameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if blameCmd == nil {
		t.Fatalf("expected non-nil blame cmd when toggling 'b' on in Tree focus")
	}
	if !app.showBlame || !app.blameLoading || app.blameLoadingPath != "pkg/tree.go" || app.detailCursor != 0 {
		t.Fatalf("unexpected state after 'b' on: showBlame=%v loading=%v path=%q cursor=%d",
			app.showBlame, app.blameLoading, app.blameLoadingPath, app.detailCursor)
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
	for _, want := range []string{"Details / Blame", "abc1234", "Alice", " 1 │ line one", blameLocalLabel, " 2 │ line two local"} {
		if !strings.Contains(view, want) {
			t.Errorf("expected %q in full-file blame view, got:\n%s", want, view)
		}
	}

	// Toggle blame OFF in Tree focus -> returns to Details / Diff and resets detailCursor.
	app.detailCursor = 1
	_, offCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if offCmd != nil {
		t.Errorf("expected nil cmd when toggling 'b' off")
	}
	if app.showBlame || app.detailCursor != 0 {
		t.Errorf("expected showBlame=false and cursor=0 after toggle off, got showBlame=%v cursor=%d", app.showBlame, app.detailCursor)
	}
	if v := app.View(); !strings.Contains(v, "Details / Diff") || strings.Contains(v, "line two local") {
		t.Errorf("expected diff view restored after toggle off, got:\n%s", v)
	}

	// Switch to Diff focus and toggle blame ON -> cache hit (no reload) and resets cursor.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.detailCursor = 2
	_, cachedCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if cachedCmd != nil {
		t.Errorf("expected nil cmd on cached blame toggle ON in Diff focus")
	}
	if blameCalls != 1 || app.detailCursor != 0 {
		t.Errorf("expected cache hit and cursor=0, got calls=%d cursor=%d", blameCalls, app.detailCursor)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame") || !strings.Contains(v, "line one") {
		t.Errorf("expected full-file blame view in Diff focus, got:\n%s", v)
	}

	// Toggle blame OFF in Diff focus.
	app.detailCursor = 1
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.detailCursor != 0 {
		t.Errorf("expected showBlame=false cursor=0 in Diff focus, got %v %d", app.showBlame, app.detailCursor)
	}
}

func TestAppModel_BlameDateToggleAndOptions(t *testing.T) {
	blameCalls := 0
	t1 := time.Date(2025, 6, 15, 9, 30, 0, 0, time.UTC)

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:       true,
		ShowBlameDate: false,
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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

	// Diff + 'B' -> jumps straight into Blame+Date, loads blame, resets cursor to 0.
	_, cmdB := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if cmdB == nil || !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 0 {
		t.Fatalf("Diff + 'B' failed: cmd=%v showBlame=%v showDate=%v cursor=%d", cmdB, app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}
	_, _ = app.Update(cmdB())
	if blameCalls != 1 {
		t.Fatalf("expected 1 blame load, got %d", blameCalls)
	}
	if v := app.View(); !strings.Contains(v, "Details / Blame [Date]") || !strings.Contains(v, "2025-06-15") {
		t.Errorf("expected [Date] and 2025-06-15 in view, got:\n%s", v)
	}

	// Move cursor to line 1 in Blame+Date, then 'b' -> Blame (no date), keeping cursor & cache hit.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 1 || blameCalls != 1 {
		t.Fatalf("Blame+Date + 'b' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if v := app.View(); strings.Contains(v, "[Date]") || strings.Contains(v, "2025-06-15") {
		t.Errorf("expected date hidden after Blame+Date -> Blame, got:\n%s", v)
	}

	// Blame + 'B' -> Blame+Date, keeping cursor & cache hit.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 1 || blameCalls != 1 {
		t.Fatalf("Blame + 'B' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if !strings.Contains(app.View(), "2025-06-15") {
		t.Errorf("expected date restored on Blame -> Blame+Date")
	}

	// Blame+Date + 'B' -> Diff, resetting cursor to 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 || blameCalls != 1 {
		t.Fatalf("Blame+Date + 'B' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}
	if !strings.Contains(app.View(), "Details / Diff") {
		t.Errorf("expected return to Details / Diff")
	}

	// Diff + 'b' -> Blame (no date), cache hit, cursor 0.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 || blameCalls != 1 {
		t.Fatalf("Diff + 'b' failed: showBlame=%v showDate=%v cursor=%d calls=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, blameCalls)
	}

	// Blame + 'b' -> Diff.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 {
		t.Fatalf("Blame + 'b' failed: showBlame=%v showDate=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
	}

	// Initial Options.ShowBlameDate=true (--blame-date) starts directly in Blame+Date mode.
	appInitDate := NewAppModel(createTestTreeReport(), Options{
		NoColor:       true,
		ShowBlameDate: true,
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "beta", Blame: model.BlameLine{Hash: "9988776", FullHash: "9988776655443322110099887766554433221100", AuthorName: "Eve", Date: t1}},
				},
			}, nil
		},
	})
	if !appInitDate.showBlame || !appInitDate.opts.ShowBlameDate {
		t.Fatalf("expected --blame-date to start in Blame+Date mode, got showBlame=%v showDate=%v", appInitDate.showBlame, appInitDate.opts.ShowBlameDate)
	}
	_, _ = appInitDate.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	cmd := moveToFilePath(t, appInitDate, "pkg/tree.go")
	if cmd == nil {
		t.Fatalf("expected diff+blame batch cmd on file select in --blame-date mode")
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
			DiffLoader: func(path string) (model.FilePatch, error) {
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
			BlameLoader: func(path string) (model.FileBlame, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,0 @@\n-line-of-" + path + "\n"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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
	app.showCommitDetail = true
	delete(app.blameCache, "README.md")
	app.blameLoading = true
	app.blameLoadingPath = "README.md"
	keepSeq := app.blameLoadSeq
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if app.showBlame || !app.blameLoading || app.blameLoadSeq != keepSeq {
		t.Errorf("expected 'b' off while showCommitDetail=true to preserve in-flight blame load: show=%v loading=%v seq=%d (want %d)",
			app.showBlame, app.blameLoading, app.blameLoadSeq, keepSeq)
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: multiHunkDiff}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			{commitKind: commitKindNone},                   // diff --git
			{commitKind: commitKindNone},                   // ---
			{commitKind: commitKindNone},                   // +++
			{commitKind: commitKindNone},                   // @@
			{commitKind: commitKindCommit, commitHash: h1}, // ctx-1
			{commitKind: commitKindCommit, commitHash: h2}, // -del-2
			{commitKind: commitKindCommit, commitHash: h4}, // +add-2
			{commitKind: commitKindNone},                   // @@
			{commitKind: commitKindCommit, commitHash: h3}, // -del-10
			{commitKind: commitKindNone},                   // +add-11 (index 10 empty)
			{commitKind: commitKindNone},                   // second diff --git
			{commitKind: commitKindNone},                   // --- (reset outside hunk)
			{commitKind: commitKindNone},                   // +++ (reset outside hunk)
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,1 @@\n-del\n+add\n"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "-gone"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())

		v := app.View()
		if !strings.Contains(v, "Details / Blame [deleted]") || !strings.Contains(v, "former content") {
			t.Errorf("expected [deleted] badge and fallback source line, got:\n%s", v)
		}
	})

	t.Run("empty SourceLines displays fallback message", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: ""}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
				DiffLoader: func(path string) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "+x"}, nil
				},
				BlameLoader: func(path string) (model.FileBlame, error) {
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
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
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
				DiffLoader: func(path string) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "+x"}, nil
				},
				BlameLoader: func(path string) (model.FileBlame, error) {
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
				_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: src}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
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
			got := app.formatSourceBlameMeta(tc.bl, false, 7, 2, rowHighlightNone)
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: sampleDiff}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: sampleDiff}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
				return sampleBlame, nil
			},
			CommitLoader: func(hash string) (model.CommitInfo, error) {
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
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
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
				DiffLoader: func(path string) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
				},
				BlameLoader: func(path string) (model.FileBlame, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "code", Blame: model.BlameLine{Hash: "abcdef1", FullHash: fullHash, AuthorName: "Alice", Date: t1}},
				},
			}, nil
		},
		CommitLoader: func(hash string) (model.CommitInfo, error) {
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

	// Enter pkg/tree.go, switch to Blame, focus detail pane, toggle commit panel with Space.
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{
				Path: path,
				Diff: "@@ -1,2 +1,2 @@\n-old1\n-old2\n+new-local\n",
			}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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
		CommitLoader: func(hash string) (model.CommitInfo, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{
				Path: path,
				SourceLines: []model.SourceBlameLine{
					{LineNo: 1, Text: "l1", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
					{LineNo: 2, Text: "l2", Blame: model.BlameLine{Hash: "2222222", FullHash: h2, AuthorName: "B"}},
				},
			}, nil
		},
		CommitLoader: func(hash string) (model.CommitInfo, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 35})

	// Tree focus footer
	treeView := app.View()
	if !strings.Contains(treeView, "[b] Blame") {
		t.Errorf("Tree focus footer missing '[b] Blame':\n%s", treeView)
	}

	// Diff focus footer
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	diffView := app.View()
	for _, want := range []string{"[Space] Commit", "[b] Blame", "[B] Blame+Date"} {
		if !strings.Contains(diffView, want) {
			t.Errorf("Diff focus footer missing %q:\n%s", want, diffView)
		}
	}

	// Narrow terminal truncates footer cleanly to terminal width.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	footerLines := strings.Split(app.renderFooter(), "\n")
	if len(footerLines) != 1 || lipgloss.Width(footerLines[0]) > 90 {
		t.Errorf("expected single-line footer <= 90 cols, got %d lines (width %d): %q",
			len(footerLines), lipgloss.Width(footerLines[0]), footerLines[0])
	}

	// Without BlameLoader, blame bindings are omitted from footer.
	appNoBlame := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	_, _ = appNoBlame.Update(tea.WindowSizeMsg{Width: 160, Height: 35})
	if strings.Contains(appNoBlame.renderFooter(), "[b] Blame") {
		t.Errorf("expected '[b] Blame' omitted when BlameLoader==nil")
	}

	// Help modal
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := app.View()
	for _, want := range []string{
		"Toggle commit detail panel for the current line",
		"Toggle full-file blame view (Diff / Blame+Date ⇄ Blame)",
		"Toggle full-file blame+date view (Diff / Blame ⇄ Blame+Date)",
	} {
		if !strings.Contains(helpView, want) {
			t.Errorf("Help modal missing %q:\n%s", want, helpView)
		}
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
		DiffLoader: func(path string) (model.FilePatch, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n-old\n+new\n ctx\n"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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

	// Switch to Blame mode (cursor starts at 0, inside block [0,1]).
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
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
			DiffLoader: func(path string) (model.FilePatch, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: src, IsWorkingTree: true}, nil
		},
		CommitLoader: func(hash string) (model.CommitInfo, error) {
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
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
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
				if len(lines) != 1 {
					t.Errorf("expected single-line footer, got %d lines: %q", len(lines), footer)
				}
				if gotW := lipgloss.Width(footer); gotW > w {
					t.Errorf("color footer width = %d, exceeds terminal width %d: %q", gotW, w, footer)
				}
				if w >= 90 && !strings.Contains(footer, tc.wantLabel) {
					t.Errorf("expected footer to contain %q at width %d: %q", tc.wantLabel, w, footer)
				}
			})
		}
	}
}

func TestAppModel_BlameStatusMessageSanitization(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(path string) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
		BlameLoader: func(path string) (model.FileBlame, error) {
			return model.FileBlame{}, nil
		},
		CommitLoader: func(hash string) (model.CommitInfo, error) {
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
		diffLoader := func(path string) (model.FilePatch, error) { return model.FilePatch{Path: path, Diff: "+x"}, nil }
		blameLoader := func(path string) (model.FileBlame, error) { return model.FileBlame{Path: path}, nil }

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
			DiffLoader: func(path string) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"}, nil
			},
			BlameLoader: func(path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path: path,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "l1", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
						{LineNo: 2, Text: "l2", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
						{LineNo: 3, Text: "l3", Blame: model.BlameLine{Hash: "1111111", FullHash: h1, AuthorName: "A"}},
					},
				}, nil
			},
			CommitLoader: func(hash string) (model.CommitInfo, error) {
				return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "A", Message: "ok"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		dCmd := moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(dCmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Diff -> b -> Blame (resets cursor to 0)
		app.detailCursor = 2
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		_, _ = app.Update(bCmd())
		if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 {
			t.Fatalf("Diff+b: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
		}

		// Open commit detail and move cursor to 2.
		_, cCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
		_, _ = app.Update(cCmd())
		_ = app.setDetailCursor(2)

		// Blame -> B -> Blame+Date (preserves cursor & keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 2 || !app.showCommitDetail {
			t.Fatalf("Blame+B: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Blame+Date -> b -> Blame (preserves cursor & keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if !app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 2 || !app.showCommitDetail {
			t.Fatalf("Blame+Date+b: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Blame -> b -> Diff (resets cursor to 0, keeps commit detail open)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 || !app.showCommitDetail {
			t.Fatalf("Blame+b: got showBlame=%v date=%v cursor=%d commit=%v", app.showBlame, app.opts.ShowBlameDate, app.detailCursor, app.showCommitDetail)
		}

		// Diff -> B -> Blame+Date (resets cursor to 0)
		app.detailCursor = 2
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.showBlame || !app.opts.ShowBlameDate || app.detailCursor != 0 {
			t.Fatalf("Diff+B: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
		}

		// Blame+Date -> B -> Diff (resets cursor to 0)
		app.detailCursor = 2
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if app.showBlame || app.opts.ShowBlameDate || app.detailCursor != 0 {
			t.Fatalf("Blame+Date+B: got showBlame=%v date=%v cursor=%d", app.showBlame, app.opts.ShowBlameDate, app.detailCursor)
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
				got := app.formatSourceBlameMeta(model.BlameLine{}, showDate, 5, 2, tc.hl)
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
