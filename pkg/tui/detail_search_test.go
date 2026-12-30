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

	t.Run("formatLogOnelineRowInternal checkFullMatch wide and narrow", func(t *testing.T) {
		app.opts.NoColor = false
		for _, w := range []int{40, 28} {
			rowFull, matchedFull := app.formatLogOnelineRowWithQuery(entries[0], w, rowHighlightNone, "secret-tail-token")
			if !matchedFull {
				t.Errorf("width=%d checkFullMatch=true matched=false, want true", w)
			}
			if strings.Contains(rowFull, "48;5;") {
				t.Errorf("width=%d did not expect highlight for hidden tail in %q", w, rowFull)
			}
			rowVis, matchedVis := app.formatLogOnelineRowInternal(entries[0], w, rowHighlightNone, "secret-tail-token", false)
			if matchedVis {
				t.Errorf("width=%d checkFullMatch=false matched=true, want false", w)
			}
			if rowVis != rowFull {
				t.Errorf("width=%d rendered mismatch:\nfull=%q\nvis =%q", w, rowFull, rowVis)
			}
			if rendered := app.renderLogOnelineRowWithQuery(entries[0], w, rowHighlightNone, "secret-tail-token"); rendered != rowFull {
				t.Errorf("width=%d renderLogOnelineRowWithQuery mismatch:\ngot =%q\nwant=%q", w, rendered, rowFull)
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
		app := newDetailSearchTestApp(t, true, 120, 70, diffText, blameLines, logEntries, nil)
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
