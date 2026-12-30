package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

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

func assertNoUnsafeControls(t *testing.T, label, s string) {
	t.Helper()
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1 && s[i] >= 0x80 && s[i] <= 0x9f) ||
			r == '\x1b' || r == '\r' || r == 0x7f || (r < 0x20 && r != '\n') || (r >= 0x80 && r <= 0x9f) {
			t.Errorf("%s contains unsafe control byte/rune 0x%02X/U+%04X at byte %d in %q", label, s[i], r, i, s)
			return
		}
		i += size
	}
}

func TestSanitizeDiffLine_AllEscapeAndControlClasses(t *testing.T) {
	allC1 := func() string {
		var b strings.Builder
		for r := rune(0x80); r <= 0x9f; r++ {
			b.WriteRune(r)
		}
		return b.String()
	}()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "clean ascii and utf8", in: "+hello 日本語 🚀", want: "+hello 日本語 🚀"},
		{name: "trailing CR trimmed", in: "+line\r", want: "+line"},
		{name: "embedded CR becomes space", in: "a\rb\rc", want: "a b c"},
		{name: "tab and newline preserved", in: "a\tb\nc", want: "a\tb\nc"},
		{name: "OSC BEL terminated", in: "A\x1b]0;window title\x07B", want: "AB"},
		{name: "OSC ST terminated", in: "A\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\B", want: "AlinkB"},
		{name: "DCS ST terminated", in: "A\x1bP1$r0m\x1b\\B", want: "AB"},
		{name: "SOS ST terminated", in: "A\x1bXsos-payload\x1b\\B", want: "AB"},
		{name: "PM ST terminated", in: "A\x1b^pm-payload\x1b\\B", want: "AB"},
		{name: "APC ST terminated", in: "A\x1b_apc-payload\x1b\\B", want: "AB"},
		{name: "CSI colors and private modes", in: "\x1b[31;1mred\x1b[?25l\x1b[2J\x1b[0m", want: "red"},
		{name: "charset and 2-byte ESC", in: "A\x1b(0B\x1b)BC\x1bcD\x1bME", want: "ABCDE"},
		{name: "raw invalid UTF-8 C1 byte", in: "A\x9b31mB\x85C", want: "A31mBC"},
		{name: "bare ESC middle and end", in: "A\x1b\x01B\x1b", want: "AB"},
		{name: "C0 controls except tab and newline", in: "A\x00\x01\x02\x03\x04\x05\x06\x07\x08\x0b\x0c\x0e\x0f\x10\x1a\x1c\x1d\x1e\x1fB", want: "AB"},
		{name: "DEL stripped", in: "A\x7fB", want: "AB"},
		{name: "all C1 controls stripped", in: "A" + allC1 + "B", want: "AB"},
		{name: "mixed dirty payload", in: "+x\x1b[32m\x1b]0;t\x07\x1bPdcs\x1b\\\x1b(0\r\x07\x7f\u0085y\x1b", want: "+x y"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeDiffLine(tc.in)
			if got != tc.want {
				t.Errorf("sanitizeDiffLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestDetailDiff_SanitizesErrEmptyAndTruncatedMessages(t *testing.T) {
	dirty := "bad\x1b]0;evil\x07\x1b[31m\x1bPignored\x1b\\\x1b(0\rline\nnext\tcol\x7f\u0085\x01\x1b"
	wantClean := "bad line next    col"

	app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	app.detailViewport.Width = 100
	app.detailViewport.Height = 10

	t.Run("error message sanitized and flattened", func(t *testing.T) {
		app.setDetailDiffContent("pkg/tree.go", diffCacheEntry{err: errors.New(dirty)}, true)
		got := app.detailViewport.View()
		assertNoUnsafeControls(t, "detail diff err", got)
		if !strings.Contains(got, "Failed to load diff: "+wantClean) {
			t.Errorf("unexpected sanitized err view: %q", got)
		}
		if total := app.detailViewport.TotalLineCount(); total != 1 {
			t.Errorf("expected flattened single row (TotalLineCount=1), got %d: %q", total, got)
		}
	})

	t.Run("empty diff message sanitized and flattened", func(t *testing.T) {
		app.setDetailDiffContent("pkg/tree.go", diffCacheEntry{
			patch: model.FilePatch{Path: "pkg/tree.go", Diff: "", Message: dirty},
		}, true)
		got := app.detailViewport.View()
		assertNoUnsafeControls(t, "detail diff empty message", got)
		if !strings.Contains(got, wantClean) {
			t.Errorf("unexpected sanitized empty diff message: %q", got)
		}
		if total := app.detailViewport.TotalLineCount(); total != 1 {
			t.Errorf("expected flattened single row (TotalLineCount=1), got %d: %q", total, got)
		}
	})

	t.Run("truncated diff message sanitized and keeps exact totalRows", func(t *testing.T) {
		app.setDetailDiffContent("pkg/tree.go", diffCacheEntry{
			patch: model.FilePatch{
				Path:      "pkg/tree.go",
				Diff:      "@@ -1 +1 @@\n+ok",
				Truncated: true,
				Message:   dirty,
			},
		}, true)
		got := app.detailViewport.View()
		assertNoUnsafeControls(t, "detail diff truncated message", got)
		if !strings.Contains(got, wantClean) {
			t.Errorf("unexpected sanitized truncated message: %q", got)
		}
		// 2 diff lines + 1 flattened truncation message row = 3 virtual rows.
		if total := app.detailViewport.TotalLineCount(); total != 3 {
			t.Errorf("detailViewport.TotalLineCount() = %d, want 3", total)
		}
	})
}
