package tui

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func enableTrueColor(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

func makeBlameLines20k() []model.SourceBlameLine {
	const total = 20000
	baseTime := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	authors := []string{"Alice", "Bob", "Carol", "Dave"}
	lines := make([]model.SourceBlameLine, total)
	for i := 0; i < total; i++ {
		if i%97 == 0 {
			lines[i] = model.SourceBlameLine{
				LineNo:  i + 1,
				Text:    fmt.Sprintf("func localLine%05d() { return %d } // local edit", i+1, i),
				IsLocal: true,
			}
			continue
		}
		commitIdx := i / 10
		hash := fmt.Sprintf("%07x", commitIdx+1)
		fullHash := fmt.Sprintf("%040x", commitIdx+1)
		text := fmt.Sprintf("const line_%05d = \"payload-%04d\" // sample source line", i+1, commitIdx)
		if i%250 == 0 {
			text = fmt.Sprintf("const long_%05d = %s // 日本語コメント", i+1, strings.Repeat("abcdefghij", 8))
		}
		lines[i] = model.SourceBlameLine{
			LineNo: i + 1,
			Text:   text,
			Blame: model.BlameLine{
				Hash:       hash,
				FullHash:   fullHash,
				AuthorName: authors[commitIdx%len(authors)],
				Date:       baseTime.Add(time.Duration(commitIdx) * time.Minute),
			},
		}
	}
	return lines
}

func newBlameAppForTest(t *testing.T, path string, lines []model.SourceBlameLine, width, height int, noColor, showDate bool) *AppModel {
	t.Helper()
	report := &model.TreeReport{
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Files:    1,
			Added:    len(lines),
			Net:      len(lines),
			Percent:  100,
			Depth:    0,
			Expanded: true,
			Children: []*model.TreeNode{
				{
					Name:    path,
					Path:    path,
					IsDir:   false,
					Files:   1,
					Added:   len(lines),
					Net:     len(lines),
					Percent: 100,
					Depth:   1,
				},
			},
		},
	}
	app := NewAppModel(report, Options{
		NoColor:       noColor,
		ShowBlameDate: showDate,
		DiffLoader: func(context.Context, string, bool) (model.FilePatch, error) {
			return model.FilePatch{}, nil
		},
		BlameLoader: func(context.Context, string) (model.FileBlame, error) {
			return model.FileBlame{SourceLines: lines}, nil
		},
	})
	app.width = width
	app.height = height
	app.cursor = 1 // select file
	app.showBlame = true
	app.highlightSameCommit = true
	app.focus = focusDetail
	app.blameCache[path] = blameCacheEntry{
		blame: model.FileBlame{SourceLines: lines},
	}
	app.syncDetailLayout()
	app.renderBlameSourceContent(path, true)
	return app
}

func TestDetailViewportStaticSetContent(t *testing.T) {
	t.Run("CRLF normalization and TotalLineCount", func(t *testing.T) {
		vp := newDetailViewport(20, 5)
		vp.SetContent("alpha\r\nbeta\r\ngamma")
		if got := vp.TotalLineCount(); got != 3 {
			t.Fatalf("TotalLineCount() = %d, want 3", got)
		}
		view := vp.View()
		if strings.Contains(view, "\r") {
			t.Fatalf("View() contains CR: %q", view)
		}
		rows := strings.Split(view, "\n")
		if len(rows) != 5 {
			t.Fatalf("len(rows) = %d, want 5", len(rows))
		}
		for i, want := range []string{"alpha", "beta", "gamma", "", ""} {
			if strings.TrimRight(rows[i], " ") != want {
				t.Errorf("row[%d] = %q, want prefix %q", i, rows[i], want)
			}
		}
	})

	t.Run("empty string has TotalLineCount 1", func(t *testing.T) {
		vp := newDetailViewport(10, 3)
		vp.SetContent("")
		if got := vp.TotalLineCount(); got != 1 {
			t.Fatalf("TotalLineCount() = %d, want 1", got)
		}
		if got := vp.YOffset; got != 0 {
			t.Fatalf("YOffset = %d, want 0", got)
		}
	})

	t.Run("SetYOffset clamping", func(t *testing.T) {
		vp := newDetailViewport(10, 4)
		vp.SetContent("0\n1\n2\n3\n4\n5")
		vp.SetYOffset(-3)
		if vp.YOffset != 0 {
			t.Fatalf("SetYOffset(-3) => %d, want 0", vp.YOffset)
		}
		vp.SetYOffset(99)
		if vp.YOffset != 2 {
			t.Fatalf("SetYOffset(99) => %d, want 2", vp.YOffset)
		}

		// When totalRows <= Height, maxYOffset is 0.
		vp.SetContent("a\nb")
		vp.SetYOffset(5)
		if vp.YOffset != 0 {
			t.Fatalf("SetYOffset(5) with 2 lines and height 4 => %d, want 0", vp.YOffset)
		}
	})

	t.Run("YOffset clamping on shorter content", func(t *testing.T) {
		vp := newDetailViewport(10, 3)
		vp.SetContent("0\n1\n2\n3\n4\n5\n6\n7")
		vp.SetYOffset(5)
		if vp.YOffset != 5 {
			t.Fatalf("setup YOffset = %d, want 5", vp.YOffset)
		}

		// Shrink so YOffset > totalRows-1 (5 > 3): clamps to maxYOffset (4-3 = 1).
		vp.SetContent("a\nb\nc\nd")
		if vp.YOffset != 1 {
			t.Fatalf("YOffset after shrink to 4 lines = %d, want 1", vp.YOffset)
		}

		// Shrink below Height: clamps to 0.
		vp.SetYOffset(1)
		vp.SetContent("only")
		if vp.YOffset != 0 {
			t.Fatalf("YOffset after shrink to 1 line = %d, want 0", vp.YOffset)
		}

		// Mirrors bubbles/viewport: when maxYOffset < YOffset <= totalRows-1, YOffset stays unchanged.
		vp = newDetailViewport(10, 10)
		vp.SetContent(strings.Repeat("line\n", 19) + "last") // 20 lines
		vp.SetYOffset(10)
		vp.SetContent(strings.Repeat("short\n", 14) + "end") // 15 lines, maxYOffset=5, totalRows-1=14
		if vp.YOffset != 10 {
			t.Fatalf("bubbles-compat YOffset = %d, want 10", vp.YOffset)
		}
	})

	t.Run("View width and height padding and truncation", func(t *testing.T) {
		vp := newDetailViewport(6, 3)
		// Mirrors bubbles/viewport: lipgloss Width(6) wraps lines > 6 cols,
		// pads short lines to width 6, and MaxHeight(3) truncates overflow rows.
		vp.SetContent("hi\nabcdefghij\n3\n4")
		rows := strings.Split(vp.View(), "\n")
		if len(rows) != 3 {
			t.Fatalf("len(rows) = %d, want 3", len(rows))
		}
		wantRows := []string{"hi    ", "abcdef", "ghij  "}
		for i, want := range wantRows {
			if rows[i] != want {
				t.Errorf("row[%d] = %q, want %q", i, rows[i], want)
			}
		}

		// Shorter content is padded to both width and height.
		vp.SetContent("ok")
		padded := strings.Split(vp.View(), "\n")
		wantPadded := []string{"ok    ", "      ", "      "}
		if !slices.Equal(padded, wantPadded) {
			t.Errorf("padded rows = %q, want %q", padded, wantPadded)
		}
	})

	t.Run("SetContent after SetVirtualContent clears renderRange", func(t *testing.T) {
		vp := newDetailViewport(10, 2)
		called := false
		vp.SetVirtualContent(5, func(top, bottom int) []string {
			called = true
			return []string{"virt"}
		})
		vp.SetContent("static0\nstatic1")
		if vp.renderRange != nil {
			t.Fatalf("expected renderRange to be cleared after SetContent")
		}
		view := vp.View()
		if called {
			t.Fatalf("virtual renderRange should not be called after SetContent")
		}
		if !strings.Contains(view, "static0") || !strings.Contains(view, "static1") {
			t.Fatalf("unexpected view: %q", view)
		}
	})
}

func TestDetailViewportVirtualContent(t *testing.T) {
	t.Run("zero and negative totalRows", func(t *testing.T) {
		for _, n := range []int{0, -1, -100} {
			vp := newDetailViewport(12, 4)
			vp.YOffset = 7
			called := false
			vp.SetVirtualContent(n, func(top, bottom int) []string {
				called = true
				return nil
			})
			if vp.TotalLineCount() != 0 {
				t.Fatalf("n=%d: TotalLineCount() = %d, want 0", n, vp.TotalLineCount())
			}
			if vp.YOffset != 0 {
				t.Fatalf("n=%d: YOffset = %d, want 0", n, vp.YOffset)
			}
			if vp.staticLines != nil {
				t.Fatalf("n=%d: expected staticLines to be nil", n)
			}
			_ = vp.View()
			if called {
				t.Fatalf("n=%d: renderRange must not be called for empty virtual viewport", n)
			}
		}
	})

	t.Run("YOffset clamping when totalRows shrinks", func(t *testing.T) {
		vp := newDetailViewport(10, 3)
		vp.SetVirtualContent(20, func(top, bottom int) []string { return nil })
		vp.SetYOffset(15)
		if vp.YOffset != 15 {
			t.Fatalf("setup YOffset = %d, want 15", vp.YOffset)
		}
		// Shrink to 5 rows: YOffset(15) > 4 -> clamped to maxYOffset (5-3=2).
		vp.SetVirtualContent(5, func(top, bottom int) []string { return nil })
		if vp.YOffset != 2 {
			t.Fatalf("YOffset after shrink to 5 = %d, want 2", vp.YOffset)
		}
		// Shrink to 2 rows (<= Height): YOffset(2) > 1 -> clamped to 0.
		vp.SetVirtualContent(2, func(top, bottom int) []string { return nil })
		if vp.YOffset != 0 {
			t.Fatalf("YOffset after shrink to 2 = %d, want 0", vp.YOffset)
		}
	})

	t.Run("View invokes renderRange with exact visible window", func(t *testing.T) {
		const total = 12
		cases := []struct {
			name       string
			height     int
			yOffset    int
			wantTop    int
			wantBottom int
		}{
			{name: "top window", height: 4, yOffset: 0, wantTop: 0, wantBottom: 4},
			{name: "middle window", height: 4, yOffset: 5, wantTop: 5, wantBottom: 9},
			{name: "bottom window", height: 4, yOffset: 8, wantTop: 8, wantBottom: 12},
			{name: "height larger than total", height: 20, yOffset: 0, wantTop: 0, wantBottom: 12},
			{name: "negative YOffset field clamped in View", height: 3, yOffset: -2, wantTop: 0, wantBottom: 1},
			{name: "YOffset past end skips renderRange", height: 3, yOffset: 15, wantTop: -1, wantBottom: -1},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				vp := newDetailViewport(16, tc.height)
				vp.SetContent("old static")
				calls := 0
				gotTop, gotBottom := -1, -1
				vp.SetVirtualContent(total, func(top, bottom int) []string {
					calls++
					gotTop, gotBottom = top, bottom
					out := make([]string, 0, bottom-top)
					for i := top; i < bottom; i++ {
						out = append(out, fmt.Sprintf("row-%02d", i))
					}
					return out
				})
				if vp.staticLines != nil {
					t.Fatalf("expected staticLines to be cleared by SetVirtualContent")
				}
				vp.YOffset = tc.yOffset
				view := vp.View()
				if tc.wantTop < 0 {
					if calls != 0 {
						t.Fatalf("expected 0 renderRange calls, got %d (%d..%d)", calls, gotTop, gotBottom)
					}
					return
				}
				if calls != 1 {
					t.Fatalf("renderRange calls = %d, want 1", calls)
				}
				if gotTop != tc.wantTop || gotBottom != tc.wantBottom {
					t.Fatalf("renderRange(%d, %d), want (%d, %d)", gotTop, gotBottom, tc.wantTop, tc.wantBottom)
				}
				for i := 0; i < total; i++ {
					token := fmt.Sprintf("row-%02d", i)
					inWindow := i >= tc.wantTop && i < tc.wantBottom
					if strings.Contains(view, token) != inWindow {
						t.Errorf("row %q presence = %v, want %v (view=%q)", token, !inWindow, inWindow, view)
					}
				}
			})
		}
	})

	t.Run("Height <= 0 never invokes renderRange", func(t *testing.T) {
		for _, h := range []int{0, -1, -5} {
			vp := newDetailViewport(10, h)
			called := false
			vp.SetVirtualContent(10, func(top, bottom int) []string {
				called = true
				return []string{"should-not-run"}
			})
			_ = vp.View()
			if called {
				t.Fatalf("Height=%d: renderRange must not be invoked", h)
			}
		}
	})

	t.Run("nil renderRange with positive totalRows does not panic", func(t *testing.T) {
		vp := newDetailViewport(8, 3)
		vp.SetVirtualContent(5, nil)
		rows := strings.Split(vp.View(), "\n")
		if len(rows) != 3 {
			t.Fatalf("len(rows) = %d, want 3", len(rows))
		}
	})
}

func TestFindLogicalLineRange(t *testing.T) {
	starts := []int{0, 3, 4, 8, 9}
	ends := []int{3, 4, 8, 9, 12}

	cases := []struct {
		name      string
		rowStarts []int
		rowEnds   []int
		top       int
		bottom    int
		wantFirst int
		wantLast  int
	}{
		{name: "empty slices", rowStarts: nil, rowEnds: nil, top: 0, bottom: 5, wantFirst: 0, wantLast: 0},
		{name: "mismatched lengths", rowStarts: []int{0, 2}, rowEnds: []int{2}, top: 0, bottom: 2, wantFirst: 0, wantLast: 0},
		{name: "top equals bottom", rowStarts: starts, rowEnds: ends, top: 3, bottom: 3, wantFirst: 0, wantLast: 0},
		{name: "top greater than bottom", rowStarts: starts, rowEnds: ends, top: 5, bottom: 2, wantFirst: 0, wantLast: 0},
		{name: "exact single boundary", rowStarts: starts, rowEnds: ends, top: 3, bottom: 4, wantFirst: 1, wantLast: 2},
		{name: "exact multi boundary", rowStarts: starts, rowEnds: ends, top: 0, bottom: 4, wantFirst: 0, wantLast: 2},
		{name: "full span", rowStarts: starts, rowEnds: ends, top: 0, bottom: 12, wantFirst: 0, wantLast: 5},
		{name: "partial overlap at top and bottom", rowStarts: starts, rowEnds: ends, top: 2, bottom: 6, wantFirst: 0, wantLast: 3},
		{name: "inside single wrapped line", rowStarts: starts, rowEnds: ends, top: 5, bottom: 7, wantFirst: 2, wantLast: 3},
		{name: "entirely before content", rowStarts: starts, rowEnds: ends, top: -5, bottom: 0, wantFirst: 0, wantLast: 0},
		{name: "entirely after content", rowStarts: starts, rowEnds: ends, top: 12, bottom: 20, wantFirst: 5, wantLast: 5},
		{name: "far after content", rowStarts: starts, rowEnds: ends, top: 100, bottom: 120, wantFirst: 5, wantLast: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotFirst, gotLast := findLogicalLineRange(tc.rowStarts, tc.rowEnds, tc.top, tc.bottom)
			if gotFirst != tc.wantFirst || gotLast != tc.wantLast {
				t.Fatalf("findLogicalLineRange(%d, %d) = (%d, %d), want (%d, %d)",
					tc.top, tc.bottom, gotFirst, gotLast, tc.wantFirst, tc.wantLast)
			}
		})
	}
}

func TestASCIIAndUnicodeHelpers(t *testing.T) {
	t.Run("isASCII and isPrintableASCII", func(t *testing.T) {
		cases := []struct {
			s             string
			wantASCII     bool
			wantPrintable bool
		}{
			{s: "", wantASCII: true, wantPrintable: true},
			{s: "abcXYZ012!~", wantASCII: true, wantPrintable: true},
			{s: " ", wantASCII: true, wantPrintable: true},
			{s: "~", wantASCII: true, wantPrintable: true},
			{s: "\x1f", wantASCII: true, wantPrintable: false},
			{s: "\x00", wantASCII: true, wantPrintable: false},
			{s: "\t", wantASCII: true, wantPrintable: false},
			{s: "\n", wantASCII: true, wantPrintable: false},
			{s: "\r", wantASCII: true, wantPrintable: false},
			{s: "\x7f", wantASCII: true, wantPrintable: false},
			{s: "\u0080", wantASCII: false, wantPrintable: false},
			{s: "日本語", wantASCII: false, wantPrintable: false},
			{s: "é", wantASCII: false, wantPrintable: false},
			{s: "\u212a", wantASCII: false, wantPrintable: false},
			{s: "😀", wantASCII: false, wantPrintable: false},
		}
		for _, tc := range cases {
			if got := isASCII(tc.s); got != tc.wantASCII {
				t.Errorf("isASCII(%q) = %v, want %v", tc.s, got, tc.wantASCII)
			}
			if got := isPrintableASCII(tc.s); got != tc.wantPrintable {
				t.Errorf("isPrintableASCII(%q) = %v, want %v", tc.s, got, tc.wantPrintable)
			}
		}
	})

	t.Run("wrappedRowCount matches wrapLineWithSpans", func(t *testing.T) {
		samples := []string{
			"",
			"a",
			"abcdefghij",
			"abcdefghijk",
			strings.Repeat("x", 65),
			"\t",
			"a\tb\tc",
			expandTabs("\ta\tb\tc"),
			"日本語テスト文字列",
			"あいうえお",
			"a\u0301b\u0301c",
			"\u0301\u0301",
			"あ\u0301い\u0301う",
			"e\u0301\u0301x",
			"\u200b",
			"a\u200bb\u200bc",
			"mix日本語\t結合a\u0301終了!",
		}
		widths := []int{-10, -1, 0, 1, 2, 3, 4, 5, 7, 10, 16, 40}
		for _, s := range samples {
			for _, w := range widths {
				lines, _ := wrapLineWithSpans(s, w, nil)
				got := wrappedRowCount(s, w)
				if got != len(lines) {
					t.Errorf("wrappedRowCount(%q, %d) = %d, want %d (lines=%q)", s, w, got, len(lines), lines)
				}
			}
		}
	})

	t.Run("compileSearchQuery matches and spans including Kelvin sign", func(t *testing.T) {
		cases := []struct {
			query     string
			text      string
			wantMatch bool
			wantSpans []textSpan
		}{
			{query: "", text: "anything", wantMatch: false, wantSpans: nil},
			{query: "abc", text: "", wantMatch: false, wantSpans: nil},
			{query: "", text: "", wantMatch: false, wantSpans: nil},
			{query: "foo", text: "bar Foo BAZ foo", wantMatch: true, wantSpans: []textSpan{{4, 7}, {12, 15}}},
			{query: "FOO", text: "foobar", wantMatch: true, wantSpans: []textSpan{{0, 3}}},
			{query: "aa", text: "aaaa", wantMatch: true, wantSpans: []textSpan{{0, 2}, {2, 4}}},
			{query: "longer", text: "short", wantMatch: false, wantSpans: nil},
			{query: "café", text: "CAFÉ latte", wantMatch: true, wantSpans: []textSpan{{0, 4}}},
			{query: "ПРИВЕТ", text: "привет мир", wantMatch: true, wantSpans: []textSpan{{0, 6}}},
			{query: "変更", text: "diff 変更箇所", wantMatch: true, wantSpans: []textSpan{{5, 7}}},
			// Kelvin sign (U+212A) folds to 'k' under unicode.ToLower.
			{query: "k", text: "\u212a", wantMatch: true, wantSpans: []textSpan{{0, 1}}},
			{query: "K", text: "\u212a", wantMatch: true, wantSpans: []textSpan{{0, 1}}},
			{query: "\u212a", text: "k", wantMatch: true, wantSpans: []textSpan{{0, 1}}},
			{query: "\u212a", text: "K", wantMatch: true, wantSpans: []textSpan{{0, 1}}},
			{query: "key", text: "my \u212aEY value", wantMatch: true, wantSpans: []textSpan{{3, 6}}},
			{query: "\u212aey", text: "my KEY value", wantMatch: true, wantSpans: []textSpan{{3, 6}}},
			{query: "a\u212ab", text: "AKB", wantMatch: true, wantSpans: []textSpan{{0, 3}}},
		}

		for _, tc := range cases {
			sq := compileSearchQuery(tc.query)
			if sq.empty() != (tc.query == "") {
				t.Errorf("compileSearchQuery(%q).empty() = %v, want %v", tc.query, sq.empty(), tc.query == "")
			}
			if got := sq.matches(tc.text); got != tc.wantMatch {
				t.Errorf("query=%q text=%q: matches() = %v, want %v", tc.query, tc.text, got, tc.wantMatch)
			}
			gotSpans := findCaseInsensitiveRuneSpans(tc.text, tc.query)
			if !reflect.DeepEqual(gotSpans, tc.wantSpans) {
				t.Errorf("query=%q text=%q: spans = %v, want %v", tc.query, tc.text, gotSpans, tc.wantSpans)
			}
			if (len(gotSpans) > 0) != tc.wantMatch {
				t.Errorf("query=%q text=%q: span match mismatch", tc.query, tc.text)
			}
			if isASCII(tc.query) && isASCII(tc.text) {
				asciiSpans := findASCIIFoldSpans(tc.text, tc.query)
				if !reflect.DeepEqual(asciiSpans, gotSpans) {
					t.Errorf("query=%q text=%q: findASCIIFoldSpans = %v, want %v", tc.query, tc.text, asciiSpans, gotSpans)
				}
			}
		}
	})
}

func TestBlameVirtualRendering(t *testing.T) {
	enableTrueColor(t)
	baseDate := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)

	makeLines := func() []model.SourceBlameLine {
		return []model.SourceBlameLine{
			{
				LineNo: 1,
				Text:   "func main() {\t// \x1b[31mred\x1b[0m \x1b]0;win\x07title",
				Blame: model.BlameLine{
					Hash:       "abc1234",
					FullHash:   strings.Repeat("a", 40),
					AuthorName: "Alice",
					Date:       baseDate,
				},
			},
			{
				LineNo:  2,
				Text:    "fmt.Println(\"日本語\") // local change",
				IsLocal: true,
			},
			{
				LineNo: 3,
				Text:   "unblamed line content",
				Blame:  model.BlameLine{},
			},
			{
				LineNo: 4,
				Text:   "same commit second line wrapped tokenXYZ1234567890 tokenEND",
				Blame: model.BlameLine{
					Hash:       "abc1234",
					FullHash:   strings.Repeat("a", 40),
					AuthorName: "Alice",
					Date:       baseDate,
				},
			},
			{
				LineNo: 5,
				Text:   "other commit line",
				Blame: model.BlameLine{
					Hash:       "def5678",
					FullHash:   strings.Repeat("d", 40),
					AuthorName: "Bob",
					Date:       baseDate.Add(24 * time.Hour),
				},
			},
		}
	}

	t.Run("color mode date toggle same-commit h toggle and Tab focus toggle", func(t *testing.T) {
		lines := makeLines()
		app := newBlameAppForTest(t, "main.go", lines, 120, 20, false, true)
		if app.detailViewport.renderRange == nil {
			t.Fatalf("expected virtual renderRange in blame mode")
		}

		// Ensure ANSI escape codes are sanitized, tabs expanded, and date rendered.
		view := app.detailViewport.View()
		plainRows := strings.Split(stripANSI(view), "\n")
		if strings.Contains(plainRows[0], "\x1b") || strings.Contains(plainRows[0], "win\x07") || strings.Contains(plainRows[0], "\t") {
			t.Fatalf("line 0 was not sanitized/tab-expanded: %q", plainRows[0])
		}
		if !strings.Contains(plainRows[0], "2026-04-01") || !strings.Contains(plainRows[0], "Alice") || !strings.Contains(plainRows[0], "abc1234") {
			t.Fatalf("expected blame gutter metadata in row 0: %q", plainRows[0])
		}
		if !strings.Contains(plainRows[1], "(local)") || !strings.Contains(plainRows[1], "日本語") {
			t.Fatalf("expected local label and CJK in row 1: %q", plainRows[1])
		}

		rawRows := strings.Split(view, "\n")
		// Line 0 is active (colorSelected=237), line 3 is same-commit (colorSameCommit=24).
		if !strings.Contains(rawRows[0], "48;5;237") {
			t.Errorf("expected active row background 237 on line 0: %q", rawRows[0])
		}
		sameRowIdx := app.detailLineRowStart[3]
		if !strings.Contains(rawRows[sameRowIdx], "48;5;24") {
			t.Errorf("expected same-commit background 24 on line 3 (row %d): %q", sameRowIdx, rawRows[sameRowIdx])
		}

		// Toggle same-commit highlight off with 'h'.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		if app.highlightSameCommit {
			t.Fatalf("expected highlightSameCommit to be false after 'h'")
		}
		rawAfterH := strings.Split(app.detailViewport.View(), "\n")
		if strings.Contains(rawAfterH[sameRowIdx], "48;5;24") {
			t.Errorf("did not expect same-commit background after 'h': %q", rawAfterH[sameRowIdx])
		}

		// Toggle focus to tree with Tab: active highlight disappears.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.focus != focusTree {
			t.Fatalf("expected focusTree after Tab, got %v", app.focus)
		}
		rawUnfocused := strings.Split(app.detailViewport.View(), "\n")
		if strings.Contains(rawUnfocused[0], "48;5;237") {
			t.Errorf("did not expect active row background when unfocused: %q", rawUnfocused[0])
		}

		// ShowBlameDate = false omits dates and makes dates non-searchable.
		app.opts.ShowBlameDate = false
		app.detailSearchQuery = "2026-04-01"
		app.renderBlameSourceContent("main.go", true)
		if len(app.detailSearchMatches) != 0 {
			t.Fatalf("expected no date match when ShowBlameDate=false, got %v", app.detailSearchMatches)
		}
		if strings.Contains(stripANSI(app.detailViewport.View()), "2026-04-01") {
			t.Fatalf("did not expect date text when ShowBlameDate=false")
		}
	})

	t.Run("NoColor prefixes on wrapped active and same-commit lines", func(t *testing.T) {
		lines := makeLines()
		// Width chosen so line 4 wraps onto 2+ visual rows while keeping the gutter enabled.
		app := newBlameAppForTest(t, "main.go", lines, 100, 24, true, false)
		app.detailViewport.Width = 55
		app.renderBlameSourceContent("main.go", true)
		if app.detailLineRowEnd[3]-app.detailLineRowStart[3] < 2 {
			t.Fatalf("expected line 4 to wrap, rows=[%d,%d)", app.detailLineRowStart[3], app.detailLineRowEnd[3])
		}

		rows := strings.Split(app.detailViewport.View(), "\n")
		if !strings.HasPrefix(rows[0], ">") {
			t.Errorf("expected '>' on active line 0, got %q", rows[0])
		}
		sameStart := app.detailLineRowStart[3]
		if !strings.HasPrefix(rows[sameStart], "*") {
			t.Errorf("expected '*' on same-commit line 3 row %d, got %q", sameStart, rows[sameStart])
		}
		if !strings.HasPrefix(rows[sameStart+1], " ") {
			t.Errorf("expected space prefix on continuation row %d, got %q", sameStart+1, rows[sameStart+1])
		}
		// Continuation row has blank gutter (no hash/separator text before body except "│").
		if strings.Contains(rows[sameStart+1], "abc1234") {
			t.Errorf("continuation row should have blank gutter, got %q", rows[sameStart+1])
		}

		// 'h' clears '*' marker.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
		rowsAfterH := strings.Split(app.detailViewport.View(), "\n")
		if !strings.HasPrefix(rowsAfterH[sameStart], " ") {
			t.Errorf("expected space prefix after 'h', got %q", rowsAfterH[sameStart])
		}

		// Tab clears '>' marker.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		rowsUnfocused := strings.Split(app.detailViewport.View(), "\n")
		if !strings.HasPrefix(rowsUnfocused[0], " ") {
			t.Errorf("expected space prefix when unfocused, got %q", rowsUnfocused[0])
		}
	})

	t.Run("narrow pane disables gutter and gutter search", func(t *testing.T) {
		lines := makeLines()
		app := newBlameAppForTest(t, "main.go", lines, 90, 20, false, true)
		// Force viewport narrower than gutterTotal + minDiffBodyWidthForBlame.
		app.detailViewport.Width = 30
		app.detailSearchQuery = "abc1234"
		app.renderBlameSourceContent("main.go", true)
		if len(app.detailSearchMatches) != 0 {
			t.Fatalf("narrow pane must not match gutter hash, got %v", app.detailSearchMatches)
		}
		plain := stripANSI(app.detailViewport.View())
		if strings.Contains(plain, "abc1234") || strings.Contains(plain, "(local)") {
			t.Fatalf("narrow pane should hide gutter text, got %q", plain)
		}

		app.detailSearchQuery = "unblamed"
		app.renderBlameSourceContent("main.go", true)
		if !slices.Equal(app.detailSearchMatches, []int{2}) {
			t.Fatalf("narrow pane body search matches = %v, want [2]", app.detailSearchMatches)
		}
	})

	t.Run("gutter and body search highlighting boundaries", func(t *testing.T) {
		lines := []model.SourceBlameLine{
			{
				LineNo: 1,
				Text:   "alpha beta",
				Blame: model.BlameLine{
					Hash:       "abc1234",
					FullHash:   strings.Repeat("a", 40),
					AuthorName: "Alice",
					Date:       baseDate,
				},
			},
			{
				LineNo:  2,
				Text:    "gamma\tdelta 日本語",
				IsLocal: true,
			},
			{
				LineNo: 12,
				Text:   "plain body only",
				Blame: model.BlameLine{
					Hash:       "def5678",
					FullHash:   strings.Repeat("d", 40),
					AuthorName: "Bob",
					Date:       baseDate.Add(24 * time.Hour),
				},
			},
		}
		app := newBlameAppForTest(t, "file.go", lines, 140, 20, false, true)
		app.detailCursor = 2 // keep line 0 and 1 non-active so match highlight uses searchMatchStyle (bg 186)

		cases := []struct {
			query       string
			wantMatches []int
			wantBgCode  string
		}{
			{query: "abc1234", wantMatches: []int{0}, wantBgCode: "48;5;186"},
			{query: "2026-04-01", wantMatches: []int{0}, wantBgCode: "48;5;186"},
			{query: "Alice", wantMatches: []int{0}, wantBgCode: "48;5;186"},
			{query: "(local)", wantMatches: []int{1}, wantBgCode: "48;5;186"},
			{query: "日本語", wantMatches: []int{1}, wantBgCode: "48;5;186"},
			{query: "12", wantMatches: []int{0}, wantBgCode: ""}, // matches hash "abc1234" on line 0 only, NOT line number 12 on line 2!
			{query: "│", wantMatches: nil, wantBgCode: ""},
			{query: " │ ", wantMatches: nil, wantBgCode: ""},
			{query: "plain", wantMatches: []int{2}, wantBgCode: "48;5;214"}, // active row uses searchMatchActiveStyle
		}
		for _, tc := range cases {
			app.detailSearchQuery = tc.query
			app.renderBlameSourceContent("file.go", true)
			if !slices.Equal(app.detailSearchMatches, tc.wantMatches) {
				t.Errorf("query=%q: matches = %v, want %v", tc.query, app.detailSearchMatches, tc.wantMatches)
			}
			view := app.detailViewport.View()
			if tc.wantBgCode != "" && !strings.Contains(view, tc.wantBgCode) {
				t.Errorf("query=%q: expected highlight %q in view %q", tc.query, tc.wantBgCode, view)
			}
			if tc.wantBgCode == "" && tc.query == "12" {
				rows := strings.Split(view, "\n")
				if strings.Contains(rows[2], "48;5;186") || strings.Contains(rows[2], "48;5;214") {
					t.Errorf("query=%q must not highlight line number 12 on line index 2: %q", tc.query, rows[2])
				}
			}
		}
	})
}

func TestDiffVirtualRendering(t *testing.T) {
	enableTrueColor(t)

	diff := strings.Join([]string{
		"diff --git a/a.go b/a.go",
		"@@ -1,3 +1,3 @@",
		"-old " + strings.Repeat("1234567890", 3),
		"+new " + strings.Repeat("abcdefghij", 3) + "WRAPMATCH" + strings.Repeat("z", 10),
		" ctx 日本語\tend",
	}, "\n")
	entry := diffCacheEntry{
		patch: model.FilePatch{
			Diff:      diff,
			Truncated: true,
			Message:   "... diff truncated here for display check",
		},
	}

	report := &model.TreeReport{
		Root: &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Expanded: true,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "a.go", IsDir: false, Files: 1, Added: 1, Deleted: 1, Depth: 1},
			},
		},
	}

	app := NewAppModel(report, Options{
		NoColor: false,
		DiffLoader: func(context.Context, string, bool) (model.FilePatch, error) {
			return entry.patch, nil
		},
	})
	app.width = 120
	app.height = 12
	app.cursor = 1
	app.focus = focusDetail
	app.detailViewport = newDetailViewport(20, 3)
	app.detailSearchQuery = "WRAPMATCH"
	app.detailCursor = 3 // added line
	app.setDetailDiffContent("a.go", entry, true)

	if app.detailViewport.renderRange == nil {
		t.Fatalf("expected virtual renderRange in diff mode")
	}
	if !slices.Equal(app.detailSearchMatches, []int{3}) {
		t.Fatalf("detailSearchMatches = %v, want [3]", app.detailSearchMatches)
	}

	// Build full expected plain row list using wrapLine directly.
	var wantPlain []string
	for _, raw := range strings.Split(diff, "\n") {
		wantPlain = append(wantPlain, wrapLine(expandTabs(sanitizeDiffLine(raw)), 20)...)
	}
	truncPlain := wrapLine(expandTabs(sanitizeDiffLine(entry.patch.Message)), 20)
	logicalEnd := len(wantPlain)
	wantPlain = append(wantPlain, truncPlain...)

	if got := app.detailViewport.TotalLineCount(); got != len(wantPlain) {
		t.Fatalf("TotalLineCount() = %d, want %d", got, len(wantPlain))
	}

	// Verify exact visible rows across every scroll offset, covering top/bottom clipping
	// of multi-row wrapped lines and partial/full visibility of trailing Truncated notice.
	maxOff := len(wantPlain) - app.detailViewport.Height
	for off := 0; off <= maxOff; off++ {
		app.detailViewport.SetYOffset(off)
		rows := strings.Split(app.detailViewport.View(), "\n")
		if len(rows) != app.detailViewport.Height {
			t.Fatalf("off=%d: len(rows) = %d, want %d", off, len(rows), app.detailViewport.Height)
		}
		for i := 0; i < app.detailViewport.Height; i++ {
			got := strings.TrimRight(stripANSI(rows[i]), " ")
			want := strings.TrimRight(wantPlain[off+i], " ")
			if got != want {
				t.Errorf("off=%d row=%d: got %q, want %q", off, i, got, want)
			}
		}
	}

	// Verify search highlight spans across wrapped rows of logical line 3.
	addStart := app.detailLineRowStart[3]
	addEnd := app.detailLineRowEnd[3]
	if addEnd-addStart < 2 {
		t.Fatalf("expected added line to wrap across multiple rows, [%d,%d)", addStart, addEnd)
	}
	matchedWrapRows := 0
	for r := addStart; r < addEnd; r++ {
		app.detailViewport.SetYOffset(r)
		// Force single row inspection using renderRange directly so bottom doesn't pull neighbor rows.
		rendered := app.detailViewport.renderRange(r, r+1)
		if len(rendered) == 1 && strings.Contains(rendered[0], "48;5;214") {
			matchedWrapRows++
		}
	}
	if matchedWrapRows < 2 {
		t.Fatalf("expected search highlight across at least 2 wrapped rows of WRAPMATCH, got %d", matchedWrapRows)
	}

	// Verify partial truncation notice (last row of viewport equals first row of truncPlain).
	app.detailViewport.SetYOffset(logicalEnd - app.detailViewport.Height + 1)
	partialRows := strings.Split(stripANSI(app.detailViewport.View()), "\n")
	if got := strings.TrimRight(partialRows[len(partialRows)-1], " "); got != strings.TrimRight(truncPlain[0], " ") {
		t.Errorf("partial trunc row = %q, want %q", got, truncPlain[0])
	}

	// Verify NoColor cursor markers on wrapped diff lines.
	app.opts.NoColor = true
	app.detailViewport = newDetailViewport(20, 4)
	app.setDetailDiffContent("a.go", entry, true)
	ncStart := app.detailLineRowStart[3]
	ncRows := app.detailViewport.renderRange(ncStart, ncStart+2)
	if !strings.HasPrefix(ncRows[0], ">") || !strings.HasPrefix(ncRows[1], " ") {
		t.Fatalf("unexpected NoColor wrapped diff markers: %q", ncRows)
	}
}

func TestLogOnelineVirtualRendering(t *testing.T) {
	enableTrueColor(t)
	d := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	commits := []model.LogEntry{
		{
			Hash:       strings.Repeat("1", 40),
			ShortHash:  "1111111",
			AuthorName: "Alice",
			Date:       d,
			Subject:    "visible summary prefix " + strings.Repeat("x", 60) + " HIDDENTAILTOKEN",
		},
		{
			Hash:       strings.Repeat("2", 40),
			ShortHash:  "2222222",
			AuthorName: "Bob",
			Date:       d.Add(24 * time.Hour),
			Subject:    "2nd VISIBLESUBJ",
		},
		{
			Hash:       strings.Repeat("3", 40),
			ShortHash:  "3333333",
			AuthorName: "Carol",
			Date:       d.Add(48 * time.Hour),
			Subject:    "third commit",
		},
		{
			Hash:       strings.Repeat("4", 40),
			ShortHash:  "4444444",
			AuthorName: "Dave",
			Date:       d.Add(72 * time.Hour),
			Subject:    "fourth commit",
		},
	}
	report := &model.TreeReport{
		Root: &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Expanded: true,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "a.go", IsDir: false, Files: 1, Depth: 1},
			},
		},
	}
	app := NewAppModel(report, Options{
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Entries: commits, Truncated: true}, nil
		},
	})
	app.width = 120
	app.height = 12
	app.cursor = 1
	app.focus = focusDetail
	app.logMode = logModeOneline
	app.logCache[logCacheKey{path: "a.go", isDir: false, includeStats: false}] = logCacheEntry{
		log: model.PathLog{Entries: commits, Truncated: true},
	}
	app.detailViewport = newDetailViewport(50, 3)

	// Search matches hidden truncated tail of commit 0 subject.
	app.detailSearchQuery = "HIDDENTAILTOKEN"
	app.renderLogOnelineContent(app.currentNode(), true)
	if app.detailViewport.renderRange == nil {
		t.Fatalf("expected virtual renderRange in log oneline mode")
	}
	if !slices.Equal(app.detailSearchMatches, []int{0}) {
		t.Fatalf("hidden tail search matches = %v, want [0]", app.detailSearchMatches)
	}
	if got := app.detailViewport.TotalLineCount(); got != len(commits)+1 {
		t.Fatalf("TotalLineCount() = %d, want %d", got, len(commits)+1)
	}

	// Trailing truncated notice is absent at top, present at bottom.
	topPlain := stripANSI(app.detailViewport.View())
	if strings.Contains(topPlain, "showing latest 4 commits") {
		t.Fatalf("truncated notice should not appear at top: %q", topPlain)
	}
	if strings.Contains(topPlain, "HIDDENTAILTOKEN") {
		t.Fatalf("expected subject tail to be truncated at width 50: %q", topPlain)
	}

	app.detailViewport.SetYOffset(app.detailViewport.TotalLineCount() - app.detailViewport.Height)
	botPlain := stripANSI(app.detailViewport.View())
	if !strings.Contains(botPlain, "... (showing latest 4 commits)") {
		t.Fatalf("expected truncated notice at bottom: %q", botPlain)
	}

	// Visible search highlighting, cursor movement, and focus toggle.
	app.detailSearchQuery = "VISIBLESUBJ"
	app.detailCursor = 1
	app.renderLogOnelineContent(app.currentNode(), true)
	app.ensureDetailCursorVisible()
	raw := strings.Split(app.detailViewport.View(), "\n")
	if !strings.Contains(raw[1], "48;5;214") || !strings.Contains(raw[1], "48;5;237") {
		t.Errorf("expected active + match highlight on commit 1: %q", raw[1])
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if app.detailCursor != 2 {
		t.Fatalf("detailCursor after j = %d, want 2", app.detailCursor)
	}
	rawAfterJ := strings.Split(app.detailViewport.View(), "\n")
	if !strings.Contains(rawAfterJ[2], "48;5;237") {
		t.Errorf("expected active highlight on commit 2 after j: %q", rawAfterJ[2])
	}
	if !strings.Contains(rawAfterJ[1], "48;5;186") {
		t.Errorf("expected non-active match highlight on commit 1 after j: %q", rawAfterJ[1])
	}

	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusTree {
		t.Fatalf("expected focusTree after Tab")
	}
	for i, row := range strings.Split(app.detailViewport.View(), "\n") {
		if strings.Contains(row, "48;5;237") {
			t.Errorf("did not expect active row highlight on row %d when unfocused: %q", i, row)
		}
	}

	// Narrow width <= metaPlainWidth path still matches full subject.
	app.detailViewport = newDetailViewport(12, 3)
	app.detailSearchQuery = "HIDDENTAILTOKEN"
	app.renderLogOnelineContent(app.currentNode(), true)
	if !slices.Equal(app.detailSearchMatches, []int{0}) {
		t.Fatalf("narrow width matches = %v, want [0]", app.detailSearchMatches)
	}
	if got := len(strings.Split(app.detailViewport.View(), "\n")); got != 3 {
		t.Fatalf("narrow width row count = %d, want 3", got)
	}
}

func TestLogDetailVirtualRendering(t *testing.T) {
	enableTrueColor(t)
	d := time.Date(2026, 2, 10, 15, 30, 0, 0, time.UTC)
	commits := []model.LogEntry{
		{
			Hash:         strings.Repeat("a", 40),
			AuthorName:   "Alice",
			AuthorEmail:  "alice@example.com",
			Date:         d,
			StatsLoaded:  true,
			FilesChanged: 2,
			Added:        12,
			Deleted:      3,
			Message:      "first subject line\n\n" + strings.Repeat("wordwrap", 6) + "CLIPTOKEN",
		},
		{
			Hash:         strings.Repeat("b", 40),
			AuthorName:   "Bob",
			AuthorEmail:  "bob@example.com",
			Date:         d.Add(time.Hour),
			StatsLoaded:  true,
			FilesChanged: 1234,
			Added:        567890,
			Deleted:      123456, // overflows bodyWidth=40 so stats line wraps
			Message:      "second commit message",
		},
	}
	report := &model.TreeReport{
		Root: &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Expanded: true,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "a.go", IsDir: false, Files: 1, Depth: 1},
			},
		},
	}
	app := NewAppModel(report, Options{
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Entries: commits, Truncated: true}, nil
		},
	})
	app.width = 120
	app.height = 14
	app.cursor = 1
	app.focus = focusDetail
	app.logMode = logModeDetail
	app.logCache[logCacheKey{path: "a.go", isDir: false, includeStats: true}] = logCacheEntry{
		log: model.PathLog{Entries: commits, Truncated: true},
	}
	app.detailViewport = newDetailViewport(40, 4)

	// Separator line ('─') must NOT match search.
	app.detailSearchQuery = "─"
	app.renderLogDetailContent(app.currentNode(), true)
	if app.detailViewport.renderRange == nil {
		t.Fatalf("expected virtual renderRange in log detail mode")
	}
	if len(app.detailSearchMatches) != 0 {
		t.Fatalf("separator line must not match search, got %v", app.detailSearchMatches)
	}

	// Verify separator has commitKindNone while adjacent lines carry commit hashes.
	sepIdx := -1
	for i, dl := range app.detailLines {
		if dl.commitKind == commitKindNone {
			sepIdx = i
			break
		}
	}
	if sepIdx <= 0 || sepIdx >= len(app.detailLines)-1 {
		t.Fatalf("expected separator line between commits, sepIdx=%d len=%d", sepIdx, len(app.detailLines))
	}
	if app.detailLines[sepIdx-1].commitHash != commits[0].Hash || app.detailLines[sepIdx+1].commitHash != commits[1].Hash {
		t.Fatalf("unexpected commit hashes around separator: prev=%q next=%q",
			app.detailLines[sepIdx-1].commitHash, app.detailLines[sepIdx+1].commitHash)
	}

	// Stats line is searchable and highlighted.
	app.detailSearchQuery = "+12"
	app.detailCursor = 0
	app.renderLogDetailContent(app.currentNode(), true)
	if !slices.Equal(app.detailSearchMatches, []int{2}) {
		t.Fatalf("stats search matches = %v, want [2]", app.detailSearchMatches)
	}
	statsView := app.detailViewport.View()
	if !strings.Contains(statsView, "48;5;186") || !strings.Contains(stripANSI(statsView), "Stats: 2 files changed, +12 / -3") {
		t.Fatalf("expected highlighted stats line in view: %q", statsView)
	}

	// Wrapped body line clipped at top and bottom viewport boundaries.
	bodyLineIdx := 6
	bStart := app.detailLineRowStart[bodyLineIdx]
	bEnd := app.detailLineRowEnd[bodyLineIdx]
	if bEnd-bStart < 2 {
		t.Fatalf("expected body line %d to wrap, [%d,%d)", bodyLineIdx, bStart, bEnd)
	}
	// Clip body line at bottom (only its first visual row fits).
	app.detailSearchQuery = "CLIPTOKEN"
	app.renderLogDetailContent(app.currentNode(), true)
	if !slices.Equal(app.detailSearchMatches, []int{bodyLineIdx}) {
		t.Fatalf("wrapped body search matches = %v, want [%d]", app.detailSearchMatches, bodyLineIdx)
	}
	app.detailViewport.SetYOffset(bStart - app.detailViewport.Height + 1)
	botClip := strings.Split(stripANSI(app.detailViewport.View()), "\n")
	if !strings.HasPrefix(botClip[len(botClip)-1], "wordwrap") {
		t.Errorf("expected first wrapped row at bottom edge, got %q", botClip[len(botClip)-1])
	}
	// Clip body line at top (only its tail visual row shows).
	app.detailViewport.SetYOffset(bStart + 1)
	topClipRaw := strings.Split(app.detailViewport.View(), "\n")
	if !strings.Contains(stripANSI(topClipRaw[0]), "CLIPTOKEN") {
		t.Errorf("expected wrapped tail row at top edge, got %q", stripANSI(topClipRaw[0]))
	}
	if !strings.Contains(topClipRaw[0], "48;5;186") {
		t.Errorf("expected search highlight on clipped wrapped tail row, got %q", topClipRaw[0])
	}

	// Trailing truncated notice absent at top, present at bottom.
	app.detailViewport.SetYOffset(0)
	if strings.Contains(stripANSI(app.detailViewport.View()), "showing latest 2 commits") {
		t.Errorf("truncated notice must not appear at top")
	}
	app.detailViewport.SetYOffset(app.detailViewport.TotalLineCount() - app.detailViewport.Height)
	if !strings.Contains(stripANSI(app.detailViewport.View()), "... (showing latest 2 commits)") {
		t.Errorf("expected truncated notice at bottom")
	}

	// Overflowing stats line on commits[1] wraps and remains searchable.
	app.detailSearchQuery = "+567890"
	app.renderLogDetailContent(app.currentNode(), true)
	overflowStatsIdx := sepIdx + 3
	if app.detailLineRowEnd[overflowStatsIdx]-app.detailLineRowStart[overflowStatsIdx] < 2 {
		t.Errorf("expected overflowing stats line %d to wrap, [%d,%d)",
			overflowStatsIdx, app.detailLineRowStart[overflowStatsIdx], app.detailLineRowEnd[overflowStatsIdx])
	}
	if !slices.Equal(app.detailSearchMatches, []int{overflowStatsIdx}) {
		t.Errorf("overflowing stats search matches = %v, want [%d]", app.detailSearchMatches, overflowStatsIdx)
	}
}

func TestCommitDrillDiffVirtualRendering(t *testing.T) {
	enableTrueColor(t)
	hash := strings.Repeat("c", 40)
	diff := strings.Join([]string{
		"diff --git a/sub.go b/sub.go",
		"@@ -1,2 +1,2 @@",
		"-removed " + strings.Repeat("x", 30),
		"+added " + strings.Repeat("y", 9) + "DRILLWRAP" + strings.Repeat("z", 18),
	}, "\n")
	patch := model.FilePatch{
		Diff:      diff,
		Truncated: true,
		Message:   "... drill diff truncated over multiple rows here",
	}

	drillReport := model.CommitFilesReport{
		Commit: model.CommitInfo{Hash: hash, ShortHash: "ccccccc", AuthorName: "Alice", Message: "drill"},
		Tree: &model.TreeReport{
			Root: &model.TreeNode{
				Name: ".", Path: ".", IsDir: true, Expanded: true,
				Children: []*model.TreeNode{
					{Name: "sub.go", Path: "sub.go", IsDir: false, Files: 1, Added: 1, Deleted: 1, Depth: 1},
				},
			},
		},
	}

	app := NewAppModel(drillReport.Tree, Options{
		CommitFilesLoader: func(context.Context, string) (model.CommitFilesReport, error) {
			return drillReport, nil
		},
		CommitPatchLoader: func(context.Context, string, string, bool) (model.FilePatch, error) {
			return patch, nil
		},
	})
	app.width = 120
	app.height = 12
	_ = app.enterCommitDrilldown(hash)
	_ = app.handleCommitFilesLoaded(commitFilesLoadedMsg{seq: app.drillLoadSeq, hash: hash, report: drillReport})
	d := app.drill
	d.cursor = 1 // select sub.go
	_ = app.onDrillSelectionChanged()
	_ = app.handleCommitPatchLoaded(commitPatchLoadedMsg{
		seq:   d.patchLoadSeq,
		key:   commitPatchKey{hash: hash, path: "sub.go"},
		patch: patch,
	})

	d.focus = focusDetail
	d.detailViewport = newDetailViewport(20, 3)
	d.searchQuery = "DRILLWRAP"
	d.detailCursor = 3
	app.renderDrillDiffContent("sub.go", diffCacheEntry{patch: patch}, true)
	if d.detailViewport.renderRange == nil {
		t.Fatalf("expected virtual renderRange in commit drill diff mode")
	}
	if !slices.Equal(d.searchMatches, []int{3}) {
		t.Fatalf("drill searchMatches = %v, want [3]", d.searchMatches)
	}

	// Highlight spans wrapped rows.
	addStart, addEnd := d.detailLineRowStart[3], d.detailLineRowEnd[3]
	if addEnd-addStart < 2 {
		t.Fatalf("expected drill added line to wrap, [%d,%d)", addStart, addEnd)
	}
	matchedRows := 0
	for r := addStart; r < addEnd; r++ {
		rows := d.detailViewport.renderRange(r, r+1)
		if len(rows) == 1 && strings.Contains(rows[0], "48;5;214") {
			matchedRows++
		}
	}
	if matchedRows < 2 {
		t.Fatalf("expected DRILLWRAP highlight across >=2 wrapped rows, got %d", matchedRows)
	}

	// Trailing truncated notice visible only when scrolled to bottom.
	d.detailViewport.SetYOffset(0)
	if strings.Contains(stripANSI(d.detailViewport.View()), "drill diff truncated") {
		t.Fatalf("truncated notice should not appear at top")
	}
	d.detailViewport.SetYOffset(d.detailViewport.TotalLineCount() - d.detailViewport.Height)
	truncPlain := wrapLine(expandTabs(sanitizeDiffLine(patch.Message)), d.detailViewport.Width)
	botTruncRows := strings.Split(stripANSI(d.detailViewport.View()), "\n")
	for i, want := range truncPlain {
		if got := strings.TrimRight(botTruncRows[i], " "); got != strings.TrimRight(want, " ") {
			t.Fatalf("trunc row[%d] = %q, want %q", i, got, want)
		}
	}
	// Scroll one row higher to verify partial clipping of trailing truncated notice.
	d.detailViewport.SetYOffset(d.detailViewport.TotalLineCount() - d.detailViewport.Height - 1)
	partialTrunc := strings.Split(stripANSI(d.detailViewport.View()), "\n")
	if got := strings.TrimRight(partialTrunc[len(partialTrunc)-1], " "); got != strings.TrimRight(truncPlain[len(truncPlain)-2], " ") {
		t.Fatalf("partial trunc row = %q, want %q", got, truncPlain[len(truncPlain)-2])
	}

	// Cursor movement and Tab focus toggle.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if d.detailCursor != 2 {
		t.Fatalf("drill detailCursor after k = %d, want 2", d.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if d.detailCursor != 3 {
		t.Fatalf("drill detailCursor after j = %d, want 3", d.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if d.focus != focusTree {
		t.Fatalf("expected drill focusTree after Tab, got %v", d.focus)
	}
	d.detailViewport.SetYOffset(addStart)
	if strings.Contains(d.detailViewport.View(), "48;5;237") {
		t.Fatalf("did not expect active row highlight when drill detail is unfocused")
	}

	// Verify NoColor cursor markers.
	app.opts.NoColor = true
	d.focus = focusDetail
	app.renderDrillDiffContent("sub.go", diffCacheEntry{patch: patch}, true)
	ncStart := d.detailLineRowStart[3]
	ncRows := d.detailViewport.renderRange(ncStart, ncStart+2)
	if !strings.HasPrefix(ncRows[0], ">") || !strings.HasPrefix(ncRows[1], " ") {
		t.Fatalf("unexpected NoColor drill diff markers: %q", ncRows)
	}
}

func TestBlame20kSmokeAndViewport(t *testing.T) {
	lines := makeBlameLines20k()
	app := newBlameAppForTest(t, "huge.go", lines, 140, 26, false, true)
	if app.detailViewport.renderRange == nil {
		t.Fatalf("expected non-nil renderRange for 20k blame file")
	}

	cursorCol := 0
	if app.opts.NoColor {
		cursorCol = 1
	}
	gutterTotal := blameSourceGutterTotalWidth(app.opts.ShowBlameDate, blameLineNoWidth(len(lines)))
	bodyWidth := app.detailViewport.Width - cursorCol - gutterTotal
	wantTotalRows := 0
	for _, sl := range lines {
		wantTotalRows += wrappedRowCount(expandTabs(sanitizeDiffLine(sl.Text)), bodyWidth)
	}
	if got := app.detailViewport.TotalLineCount(); got != wantTotalRows {
		t.Fatalf("TotalLineCount() = %d, want %d", got, wantTotalRows)
	}

	// Wrap renderRange only to record invoked [top, bottom) bounds without changing output.
	origRender := app.detailViewport.renderRange
	var lastTop, lastBottom, callCount int
	app.detailViewport.renderRange = func(top, bottom int) []string {
		callCount++
		lastTop, lastBottom = top, bottom
		return origRender(top, bottom)
	}

	// Top view.
	topView := app.detailViewport.View()
	topRows := strings.Split(stripANSI(topView), "\n")
	if len(topRows) != app.detailViewport.Height {
		t.Fatalf("top row count = %d, want %d", len(topRows), app.detailViewport.Height)
	}
	if callCount != 1 || lastTop != 0 || lastBottom != app.detailViewport.Height {
		t.Fatalf("top renderRange call = (%d, [%d,%d)), want (1, [0,%d))",
			callCount, lastTop, lastBottom, app.detailViewport.Height)
	}
	if !strings.Contains(topRows[0], "localLine00001") {
		t.Errorf("expected line 1 at top, got %q", topRows[0])
	}

	// j / k navigation.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if app.detailCursor != 1 {
		t.Fatalf("cursor after j = %d, want 1", app.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if app.detailCursor != 0 {
		t.Fatalf("cursor after k = %d, want 0", app.detailCursor)
	}

	// G jumps to last line and renders only the bottom window.
	callCount = 0
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	if app.detailCursor != len(lines)-1 {
		t.Fatalf("cursor after G = %d, want %d", app.detailCursor, len(lines)-1)
	}
	botView := app.detailViewport.View()
	botRows := strings.Split(stripANSI(botView), "\n")
	if len(botRows) != app.detailViewport.Height {
		t.Fatalf("bottom row count = %d, want %d", len(botRows), app.detailViewport.Height)
	}
	wantBotTop := wantTotalRows - app.detailViewport.Height
	if callCount != 1 || lastTop != wantBotTop || lastBottom != wantTotalRows {
		t.Fatalf("bottom renderRange call = (%d, [%d,%d)), want (1, [%d,%d))",
			callCount, lastTop, lastBottom, wantBotTop, wantTotalRows)
	}
	botPlain := stripANSI(botView)
	if !strings.Contains(botPlain, "line_20000") || !strings.Contains(botPlain, "20000") {
		t.Errorf("expected line 20000 at bottom, got %q", botPlain)
	}
	// Verify trailing row matches the wrapped tail of line 20000.
	lastLineRows := wrapLine(expandTabs(sanitizeDiffLine(lines[len(lines)-1].Text)), bodyWidth)
	wantTail := lastLineRows[len(lastLineRows)-1]
	if got := strings.TrimSpace(botRows[len(botRows)-1]); !strings.HasSuffix(got, wantTail) {
		t.Errorf("bottom tail row = %q, want suffix %q", got, wantTail)
	}

	// g jumps back to top.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if app.detailCursor != 0 || app.detailViewport.YOffset != 0 {
		t.Fatalf("after g: cursor=%d yOff=%d, want 0, 0", app.detailCursor, app.detailViewport.YOffset)
	}

	// h toggles same-commit highlight and Tab toggles focus cleanly.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if app.highlightSameCommit {
		t.Fatalf("expected highlightSameCommit=false after h")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusTree {
		t.Fatalf("expected focusTree after Tab")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.focus != focusDetail {
		t.Fatalf("expected focusDetail after second Tab")
	}
}

func buildFilterTestTree() (*model.TreeNode, []*model.TreeNode) {
	leaf := func(name, path string, added, deleted, depth int) *model.TreeNode {
		return &model.TreeNode{
			Name:    name,
			Path:    path,
			IsDir:   false,
			Files:   1,
			Added:   added,
			Deleted: deleted,
			Net:     added - deleted,
			Depth:   depth,
		}
	}

	root := &model.TreeNode{
		Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true,
		Children: []*model.TreeNode{
			{
				Name: "empty_match/", Path: "empty_match/", IsDir: true, Depth: 1, Expanded: false,
			},
			{
				Name: "empty_other/", Path: "empty_other/", IsDir: true, Depth: 1, Expanded: true,
			},
			{
				// Directory name matches "match", but descendants do not.
				Name: "match_parent/", Path: "match_parent/", IsDir: true, Depth: 1, Expanded: false,
				Children: []*model.TreeNode{
					leaf("alpha.go", "match_parent/alpha.go", 3, 2, 2), // 5 lines
					leaf("beta.go", "match_parent/beta.go", 7, 3, 2),   // 10 lines
				},
			},
			{
				Name: "MATCH_DIR/", Path: "MATCH_DIR/", IsDir: true, Depth: 1, Expanded: true,
				Children: []*model.TreeNode{
					{
						Name: "deep/", Path: "MATCH_DIR/deep/", IsDir: true, Depth: 2, Expanded: false,
						Children: []*model.TreeNode{
							{
								Name: "nested/", Path: "MATCH_DIR/deep/nested/", IsDir: true, Depth: 3, Expanded: false,
								Children: []*model.TreeNode{
									leaf("leaf.go", "MATCH_DIR/deep/nested/leaf.go", 20, 30, 4), // 50 lines
									leaf("tiny.go", "MATCH_DIR/deep/nested/tiny.go", 0, 0, 4),   // 0 lines
								},
							},
						},
					},
				},
			},
			{
				Name: "pkg/", Path: "pkg/", IsDir: true, Depth: 1, Expanded: true,
				Children: []*model.TreeNode{
					leaf("dup.go", "pkg/dup.go", 4, 5, 2),          // 9 lines
					leaf("dup_dot.go", "./pkg/dup.go", 4, 5, 2),    // duplicate normalized path
					leaf("dup_slash.go", "pkg//dup.go", 25, 24, 2), // duplicate normalized path, 49 lines
					leaf("big.go", "pkg/big.go", 60, 40, 2),        // 100 lines
					leaf("match_file.go", "pkg/match_file.go", 2, 1, 2),
					leaf("zero_path", "", 1, 1, 2), // empty path fallback
					leaf("dot_path", ".", 2, 1, 2), // NormalizeRiskFilePath(".") == ""
				},
			},
			{
				Name: "collapsed_branch/", Path: "collapsed_branch/", IsDir: true, Depth: 1, Expanded: false,
				Children: []*model.TreeNode{
					leaf("hidden_match.go", "collapsed_branch/hidden_match.go", 30, 25, 2), // 55 lines
					leaf("hidden_small.go", "collapsed_branch/hidden_small.go", 1, 0, 2),   // 1 line
				},
			},
		},
	}

	var all []*model.TreeNode
	var collectAll func(n *model.TreeNode)
	collectAll = func(n *model.TreeNode) {
		all = append(all, n)
		for _, ch := range n.Children {
			collectAll(ch)
		}
	}
	collectAll(root)
	return root, all
}

func referenceVisiblePaths(root *model.TreeNode, query string, authorActive bool, touched map[string]struct{}, threshold thresholdMode, totalChanges int) []string {
	filterActive := query != "" || authorActive || threshold != thresholdOff
	var out []string
	var walk func(n *model.TreeNode)
	walk = func(n *model.TreeNode) {
		if filterActive && !nodeMatchesActiveFiltersWithThreshold(n, query, authorActive, touched, threshold, totalChanges) {
			return
		}
		out = append(out, n.Path)
		expanded := n.Expanded
		if query != "" || authorActive {
			expanded = true
		}
		if !n.IsDir || !expanded {
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return out
}

func TestEvaluateTreeFiltersEquivalence(t *testing.T) {
	if matches, hidden := evaluateTreeFilters(nil, "x", true, nil, thresholdLines10, 100); matches != nil || hidden != 0 {
		t.Fatalf("evaluateTreeFilters(nil) = (%v, %d), want (nil, 0)", matches, hidden)
	}

	root, allNodes := buildFilterTestTree()
	totalChanges := 0
	for _, n := range allNodes {
		if !n.IsDir {
			totalChanges += n.Added + n.Deleted
		}
	}
	root.Added = totalChanges

	queries := []string{"", "match", "empty", "nomatch", "MATCH"}
	thresholds := []thresholdMode{thresholdOff, thresholdPct1, thresholdPct5, thresholdLines10, thresholdLines50}
	authorVariants := []struct {
		name    string
		active  bool
		touched map[string]struct{}
	}{
		{name: "authorOff", active: false, touched: nil},
		{name: "authorNilTouched", active: true, touched: nil},
		{name: "authorEmptyTouched", active: true, touched: map[string]struct{}{}},
		{
			name:   "authorPartialTouched",
			active: true,
			touched: map[string]struct{}{
				"pkg/dup.go":                       {},
				"pkg/match_file.go":                {},
				"MATCH_DIR/deep/nested/leaf.go":    {},
				"collapsed_branch/hidden_small.go": {},
			},
		},
	}

	for _, q := range queries {
		for _, av := range authorVariants {
			for _, th := range thresholds {
				name := fmt.Sprintf("q=%q/%s/th=%d", q, av.name, th)
				t.Run(name, func(t *testing.T) {
					gotMatches, gotHidden := evaluateTreeFilters(root, q, av.active, av.touched, th, totalChanges)
					wantHidden := countThresholdHiddenFiles(root, q, av.active, av.touched, th, totalChanges)
					if gotHidden != wantHidden {
						t.Fatalf("hidden = %d, want %d", gotHidden, wantHidden)
					}
					for _, n := range allNodes {
						want := nodeMatchesActiveFiltersWithThreshold(n, q, av.active, av.touched, th, totalChanges)
						if gotMatches[n] != want {
							t.Errorf("node %q (dir=%v): got %v, want %v", n.Path, n.IsDir, gotMatches[n], want)
						}
					}

					report := &model.TreeReport{
						Root:    root,
						Summary: model.Summary{TotalAdded: totalChanges},
					}
					app := NewAppModel(report, Options{})
					app.filterQuery = q
					app.threshold = th
					if av.active {
						app.authorFilterKey = "alice"
						app.riskReport = &model.RiskReport{
							Authors: []model.AuthorSummary{
								{Key: "alice", TouchedFiles: av.touched},
							},
						}
					}
					app.rebuildVisibleNodes()
					if app.thresholdHiddenFiles != wantHidden {
						t.Fatalf("app.thresholdHiddenFiles = %d, want %d", app.thresholdHiddenFiles, wantHidden)
					}
					gotPaths := make([]string, len(app.visibleNodes))
					for i, fn := range app.visibleNodes {
						gotPaths[i] = fn.node.Path
					}
					wantPaths := referenceVisiblePaths(root, q, av.active, av.touched, th, totalChanges)
					if !slices.Equal(gotPaths, wantPaths) {
						t.Fatalf("visibleNodes = %v, want %v", gotPaths, wantPaths)
					}
				})
			}
		}
	}

	// Verify collapsed subtrees remain collapsed on no-filter fast path and threshold-only path.
	report := &model.TreeReport{Root: root, Summary: model.Summary{TotalAdded: totalChanges}}
	app := NewAppModel(report, Options{})
	app.rebuildVisibleNodes()
	for _, fn := range app.visibleNodes {
		if fn.node.Path == "collapsed_branch/hidden_match.go" || fn.node.Path == "match_parent/alpha.go" {
			t.Fatalf("no-filter fast path leaked collapsed descendant %q", fn.node.Path)
		}
	}
	app.threshold = thresholdLines10
	app.rebuildVisibleNodes()
	for _, fn := range app.visibleNodes {
		if fn.node.Path == "collapsed_branch/hidden_match.go" {
			t.Fatalf("threshold-only filter should not auto-expand collapsed directory, leaked %q", fn.node.Path)
		}
	}
}

func TestCommitDrillRebuildVisibleNodesEquivalence(t *testing.T) {
	if got := evaluateQueryFilter(nil, "match"); got != nil {
		t.Fatalf("evaluateQueryFilter(nil) = %v, want nil", got)
	}

	root, allNodes := buildFilterTestTree()
	queries := []string{"", "match", "empty", "nomatch", "MATCH"}
	for _, q := range queries {
		t.Run(fmt.Sprintf("q=%q", q), func(t *testing.T) {
			gotMatches := evaluateQueryFilter(root, q)
			for _, n := range allNodes {
				want := nodeMatchesQuery(n, q)
				if gotMatches[n] != want {
					t.Errorf("node %q: got %v, want %v", n.Path, gotMatches[n], want)
				}
			}

			d := &commitDrillState{
				report:      &model.CommitFilesReport{Tree: &model.TreeReport{Root: root}},
				filterQuery: q,
			}
			d.rebuildVisibleNodes()

			var wantPaths []string
			var walk func(n *model.TreeNode)
			walk = func(n *model.TreeNode) {
				if q != "" && !nodeMatchesQuery(n, q) {
					return
				}
				wantPaths = append(wantPaths, n.Path)
				expanded := n.Expanded
				if q != "" {
					expanded = true
				}
				if !n.IsDir || !expanded {
					return
				}
				for _, ch := range n.Children {
					walk(ch)
				}
			}
			walk(root)

			gotPaths := make([]string, len(d.visibleNodes))
			for i, fn := range d.visibleNodes {
				gotPaths[i] = fn.node.Path
			}
			if !slices.Equal(gotPaths, wantPaths) {
				t.Fatalf("drill visibleNodes = %v, want %v", gotPaths, wantPaths)
			}
		})
	}
}

func buildLargeBenchmarkTree() (*model.TreeReport, map[string]struct{}) {
	// 5 * 6 * 6 * 20 = 3600 files + 216 dirs = 3816 total nodes.
	const (
		topDirs   = 5
		midDirs   = 6
		leafDirs  = 6
		filesEach = 20
	)
	touched := make(map[string]struct{}, 900)
	root := &model.TreeNode{Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true}
	totalAdded := 0
	fileIdx := 0

	for i := 0; i < topDirs; i++ {
		d1 := &model.TreeNode{
			Name:     fmt.Sprintf("pkg%d/", i),
			Path:     fmt.Sprintf("pkg%d/", i),
			IsDir:    true,
			Depth:    1,
			Expanded: i%2 == 0,
		}
		for j := 0; j < midDirs; j++ {
			d2 := &model.TreeNode{
				Name:     fmt.Sprintf("sub%d/", j),
				Path:     fmt.Sprintf("pkg%d/sub%d/", i, j),
				IsDir:    true,
				Depth:    2,
				Expanded: j%2 == 0,
			}
			for k := 0; k < leafDirs; k++ {
				d3 := &model.TreeNode{
					Name:     fmt.Sprintf("mod%d/", k),
					Path:     fmt.Sprintf("pkg%d/sub%d/mod%d/", i, j, k),
					IsDir:    true,
					Depth:    3,
					Expanded: k%3 == 0,
				}
				for f := 0; f < filesEach; f++ {
					fileIdx++
					name := fmt.Sprintf("file_%02d.go", f)
					if f%5 == 0 {
						name = fmt.Sprintf("match_%02d.go", f)
					}
					path := d3.Path + name
					added := (fileIdx % 40) + 1
					deleted := fileIdx % 15
					totalAdded += added + deleted
					if fileIdx%4 == 0 {
						touched[path] = struct{}{}
					}
					d3.Children = append(d3.Children, &model.TreeNode{
						Name:    name,
						Path:    path,
						IsDir:   false,
						Files:   1,
						Added:   added,
						Deleted: deleted,
						Net:     added - deleted,
						Depth:   4,
					})
				}
				d2.Children = append(d2.Children, d3)
			}
			d1.Children = append(d1.Children, d2)
		}
		root.Children = append(root.Children, d1)
	}
	root.Added = totalAdded
	return &model.TreeReport{
		Root:    root,
		Summary: model.Summary{TotalAdded: totalAdded, TotalFiles: fileIdx},
	}, touched
}

func newBenchBlameApp(lines []model.SourceBlameLine, searchQuery string) *AppModel {
	report := &model.TreeReport{
		Root: &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Expanded: true,
			Children: []*model.TreeNode{
				{Name: "huge.go", Path: "huge.go", IsDir: false, Files: 1, Added: len(lines), Depth: 1},
			},
		},
	}
	app := NewAppModel(report, Options{
		ShowBlameDate: true,
		DiffLoader:    func(context.Context, string, bool) (model.FilePatch, error) { return model.FilePatch{}, nil },
		BlameLoader: func(context.Context, string) (model.FileBlame, error) {
			return model.FileBlame{SourceLines: lines}, nil
		},
	})
	app.width = 140
	app.height = 40
	app.cursor = 1
	app.showBlame = true
	app.highlightSameCommit = true
	app.focus = focusDetail
	app.detailSearchQuery = searchQuery
	app.blameCache["huge.go"] = blameCacheEntry{blame: model.FileBlame{SourceLines: lines}}
	app.syncDetailLayout()
	app.renderBlameSourceContent("huge.go", true)
	return app
}

func BenchmarkBlame20kCursorMove(b *testing.B) {
	lines := makeBlameLines20k()
	app := newBenchBlameApp(lines, "")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		delta := 1
		if app.detailCursor >= len(lines)-2 {
			delta = -100
		}
		_ = app.moveDetailCursor(delta)
		_ = app.detailViewport.View()
	}
}

func BenchmarkBlame20kLayout(b *testing.B) {
	lines := makeBlameLines20k()
	b.Run("no-search", func(b *testing.B) {
		app := newBenchBlameApp(lines, "")
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.renderBlameSourceContent("huge.go", false)
		}
	})
	b.Run("with-search", func(b *testing.B) {
		app := newBenchBlameApp(lines, "payload-012")
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.renderBlameSourceContent("huge.go", false)
		}
	})
}

func BenchmarkRebuildVisibleNodesLargeTree(b *testing.B) {
	report, touched := buildLargeBenchmarkTree()

	b.Run("no-filter", func(b *testing.B) {
		app := NewAppModel(report, Options{})
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.rebuildVisibleNodes()
		}
	})

	b.Run("query-only", func(b *testing.B) {
		app := NewAppModel(report, Options{})
		app.filterQuery = "match_0"
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.rebuildVisibleNodes()
		}
	})

	b.Run("query+author+threshold", func(b *testing.B) {
		app := NewAppModel(report, Options{})
		app.filterQuery = "match_0"
		app.threshold = thresholdLines10
		app.authorFilterKey = "alice"
		app.riskReport = &model.RiskReport{
			Authors: []model.AuthorSummary{{Key: "alice", TouchedFiles: touched}},
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			app.rebuildVisibleNodes()
		}
	})
}

func TestNarrowResizeSearchCancelRoundTrip_Blame(t *testing.T) {
	enableTrueColor(t)
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "main.go", Path: "main.go", Added: 10},
		},
	}
	report := &model.TreeReport{Root: root}
	app := NewAppModel(report, Options{
		DiffLoader: func(context.Context, string, bool) (model.FilePatch, error) {
			return model.FilePatch{Diff: "+hi\n"}, nil
		},
		BlameLoader: func(context.Context, string) (model.FileBlame, error) { return model.FileBlame{}, nil },
	})
	app.width = 160
	app.height = 24
	app.cursor = 1
	app.showBlame = true
	app.focus = focusDetail
	app.blameCache["main.go"] = blameCacheEntry{
		blame: model.FileBlame{
			Path: "main.go",
			SourceLines: []model.SourceBlameLine{
				{LineNo: 1, Text: "alpha body token", Blame: model.BlameLine{Hash: "1111111", FullHash: strings.Repeat("1", 40), AuthorName: "alice"}},
				{LineNo: 2, Text: "beta other line", Blame: model.BlameLine{Hash: "2222222", FullHash: strings.Repeat("2", 40), AuthorName: "bob"}},
			},
		},
	}
	app.syncDetailLayout()
	app.refreshDetailViewport(true)

	// Start searching "beta" from an active previous search "alpha".
	app.detailSearchQuery = "alpha"
	app.refreshDetailViewport(false)
	app.startDetailSearch()
	app.detailSearchQuery = "beta"
	app.refreshDetailViewport(false)
	if !slices.Equal(app.detailSearchMatches, []int{1}) {
		t.Fatalf("expected active search match [1], got %v", app.detailSearchMatches)
	}

	// Shrink below minTwoPaneWidth to abort active search, then restore exact same width.
	app.width = 60
	app.syncDetailLayout()
	if app.isDetailSearching {
		t.Fatalf("expected search canceled on narrow resize")
	}
	if app.detailSearchQuery != "alpha" {
		t.Fatalf("expected previous query restored, got %q", app.detailSearchQuery)
	}
	if app.lastDiffWidth != 0 {
		t.Fatalf("expected lastDiffWidth reset to 0 on search cancel, got %d", app.lastDiffWidth)
	}

	app.width = 160
	app.syncDetailLayout()
	app.focus = focusDetail
	if !slices.Equal(app.detailSearchMatches, []int{0}) {
		t.Fatalf("expected stale detailSearchMatches rebuilt to [0], got %v", app.detailSearchMatches)
	}
	view := app.detailViewport.View()
	rows := strings.Split(view, "\n")
	if len(rows) < 2 {
		t.Fatalf("unexpected row count: %d", len(rows))
	}
	if !strings.Contains(rows[0], "48;5;214") && !strings.Contains(rows[0], "48;5;186") {
		t.Errorf("expected restored 'alpha' highlight on row 0: %q", rows[0])
	}
	if strings.Contains(rows[1], "48;5;214") || strings.Contains(rows[1], "48;5;186") {
		t.Errorf("expected aborted 'beta' highlight gone on row 1: %q", rows[1])
	}
}

func TestNarrowResizeSearchCancelRoundTrip_Drill(t *testing.T) {
	enableTrueColor(t)
	hash := strings.Repeat("d", 40)
	fileNode := &model.TreeNode{Name: "a.go", Path: "a.go", Added: 2}
	root := &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true, Children: []*model.TreeNode{fileNode}}
	app := NewAppModel(&model.TreeReport{Root: root}, Options{
		CommitFilesLoader: func(context.Context, string) (model.CommitFilesReport, error) {
			return model.CommitFilesReport{Tree: &model.TreeReport{Root: root}}, nil
		},
		CommitPatchLoader: func(context.Context, string, string, bool) (model.FilePatch, error) {
			return model.FilePatch{Diff: " alpha line\n beta line\n"}, nil
		},
	})
	app.width = 160
	app.height = 24
	app.drill = &commitDrillState{
		hash:           hash,
		focus:          focusDetail,
		report:         &model.CommitFilesReport{Tree: &model.TreeReport{Root: root}},
		visibleNodes:   []flatNode{{node: fileNode}},
		cursor:         0,
		activeDiffPath: "a.go",
		detailViewport: newDetailViewport(40, 10),
	}
	key := commitPatchKey{hash: hash, path: "a.go"}
	app.commitPatchCache[key] = diffCacheEntry{patch: model.FilePatch{Diff: " alpha line\n beta line\n"}}
	app.syncDrillLayout()
	app.refreshDrillDetailViewport(true)

	d := app.drill
	d.searchQuery = "alpha"
	app.refreshDrillDetailViewport(false)
	d.searchPrevQuery = "alpha"
	d.searchPrevCursor = 0
	d.isSearching = true
	d.searchQuery = "beta"
	app.refreshDrillDetailViewport(false)
	if !slices.Equal(d.searchMatches, []int{1}) {
		t.Fatalf("expected active drill search match [1], got %v", d.searchMatches)
	}

	app.width = 60
	app.syncDrillLayout()
	if d.lastDiffWidth != 0 {
		t.Fatalf("expected drill lastDiffWidth reset to 0, got %d", d.lastDiffWidth)
	}

	app.width = 160
	app.syncDrillLayout()
	d.focus = focusDetail
	if !slices.Equal(d.searchMatches, []int{0}) {
		t.Fatalf("expected drill searchMatches rebuilt to [0], got %v", d.searchMatches)
	}
	rows := strings.Split(d.detailViewport.View(), "\n")
	if !strings.Contains(rows[0], "48;5;214") && !strings.Contains(rows[0], "48;5;186") {
		t.Errorf("expected restored 'alpha' highlight on drill row 0: %q", rows[0])
	}
	if strings.Contains(rows[1], "48;5;214") || strings.Contains(rows[1], "48;5;186") {
		t.Errorf("expected aborted 'beta' highlight gone on drill row 1: %q", rows[1])
	}
}

func TestRebuildVisibleNodes_NilChildNoFilter(t *testing.T) {
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Expanded: true,
		Children: []*model.TreeNode{
			nil,
			{Name: "ok.go", Path: "ok.go", Added: 1},
			nil,
		},
	}
	app := NewAppModel(&model.TreeReport{Root: root}, Options{})
	app.rebuildVisibleNodes()
	if len(app.visibleNodes) != 2 || app.visibleNodes[1].node.Path != "ok.go" {
		t.Fatalf("unexpected AppModel visibleNodes: %#v", app.visibleNodes)
	}

	d := &commitDrillState{
		report: &model.CommitFilesReport{Tree: &model.TreeReport{Root: root}},
	}
	d.rebuildVisibleNodes()
	if len(d.visibleNodes) != 2 || d.visibleNodes[1].node.Path != "ok.go" {
		t.Fatalf("unexpected commitDrillState visibleNodes: %#v", d.visibleNodes)
	}
}

func TestSelectionToDirClearsVirtualRenderRange(t *testing.T) {
	dir := &model.TreeNode{Name: "pkg", Path: "pkg", IsDir: true, Expanded: true}
	file := &model.TreeNode{Name: "a.go", Path: "a.go", Added: 5}
	root := &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true, Children: []*model.TreeNode{dir, file}}
	app := NewAppModel(&model.TreeReport{Root: root}, Options{
		DiffLoader: func(context.Context, string, bool) (model.FilePatch, error) {
			return model.FilePatch{Diff: "+hello\n"}, nil
		},
	})
	app.cursor = 2
	app.diffCache["a.go"] = diffCacheEntry{patch: model.FilePatch{Diff: "+hello\n"}}
	app.onSelectionChanged()
	if app.detailViewport.renderRange == nil {
		t.Fatalf("expected virtual renderRange set for file")
	}
	app.cursor = 1
	app.onSelectionChanged()
	if app.detailViewport.renderRange != nil {
		t.Fatalf("expected virtual renderRange cleared when selecting dir with logModeNone")
	}

	d := &commitDrillState{
		hash:           strings.Repeat("e", 40),
		report:         &model.CommitFilesReport{Tree: &model.TreeReport{Root: root}},
		visibleNodes:   []flatNode{{node: root}, {node: dir}, {node: file}},
		cursor:         2,
		detailViewport: newDetailViewport(40, 10),
	}
	app.drill = d
	app.commitPatchCache[commitPatchKey{hash: d.hash, path: "a.go"}] = diffCacheEntry{patch: model.FilePatch{Diff: "+drill\n"}}
	app.onDrillSelectionChanged()
	if d.detailViewport.renderRange == nil {
		t.Fatalf("expected drill virtual renderRange set for file")
	}
	d.cursor = 1
	app.onDrillSelectionChanged()
	if d.detailViewport.renderRange != nil {
		t.Fatalf("expected drill virtual renderRange cleared when selecting dir")
	}
}

func TestLogOnelineEllipsisNotHighlightedOnSearch(t *testing.T) {
	enableTrueColor(t)
	root := &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true}
	app := NewAppModel(&model.TreeReport{Root: root}, Options{})
	entry := model.LogEntry{
		Hash:       strings.Repeat("f", 40),
		ShortHash:  "fffffff",
		AuthorName: "alice",
		Subject:    "very long subject text that definitely truncates beyond width",
	}
	row := app.renderLogOnelineRowWithQuery(entry, 40, rowHighlightNone, "…")
	if !strings.Contains(stripANSI(row), "…") {
		t.Fatalf("expected truncation ellipsis in %q", row)
	}
	if strings.Contains(row, "48;5;186") || strings.Contains(row, "48;5;214") {
		t.Errorf("synthetic ellipsis must not be search-highlighted: %q", row)
	}
	if matches := compileSearchQuery("…").matches(logOnelineSearchText(entry)); matches {
		t.Errorf("logOnelineSearchText must not match synthetic ellipsis")
	}
}
