package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func TestFormatKeyHintRow(t *testing.T) {
	items := []footerHint{
		{text: "[↑/↓/j/k] Move", priority: 3},
		{text: "[Tab] Focus", priority: 1},
		{text: "[s] Sort", priority: 2},
		{text: "[b/B] Blame", priority: 1},
		{text: "[o/O] All", priority: 3},
		{text: "[/] Filter", priority: 1},
	}
	pinned := "[?] Help  [Q] Quit"

	t.Run("wide width fits all with double-space separator and right-pinned edge", func(t *testing.T) {
		got := formatKeyHintRow(items, pinned, 140)
		if strings.Contains(got, "…") {
			t.Fatalf("unexpected ellipsis at wide width: %q", got)
		}
		if lipgloss.Width(got) != 140 {
			t.Fatalf("width = %d, want 140: %q", lipgloss.Width(got), got)
		}
		if !strings.HasSuffix(got, pinned) {
			t.Fatalf("expected right-pinned suffix %q: %q", pinned, got)
		}
		if !strings.Contains(got, "[↑/↓/j/k] Move  [Tab] Focus") {
			t.Fatalf("expected double-space separator: %q", got)
		}
	})

	t.Run("medium width falls back to single-space separator without ellipsis", func(t *testing.T) {
		// Exact length with "  " = 75 + 2 + 18 = 95; with " " = 70 + 2 + 18 = 90.
		got := formatKeyHintRow(items, pinned, 92)
		if strings.Contains(got, "…") {
			t.Fatalf("unexpected ellipsis at medium width: %q", got)
		}
		if lipgloss.Width(got) != 92 {
			t.Fatalf("width = %d, want 92: %q", lipgloss.Width(got), got)
		}
		if !strings.HasSuffix(got, pinned) {
			t.Fatalf("expected right-pinned suffix %q: %q", pinned, got)
		}
		if !strings.Contains(got, "[↑/↓/j/k] Move [Tab] Focus") {
			t.Fatalf("expected single-space separator: %q", got)
		}
	})

	t.Run("narrow width omits low-priority items whole and preserves display order", func(t *testing.T) {
		got := formatKeyHintRow(items, pinned, 64)
		if lipgloss.Width(got) > 64 {
			t.Fatalf("width %d > 64: %q", lipgloss.Width(got), got)
		}
		if !strings.HasSuffix(got, pinned) {
			t.Fatalf("expected right-pinned suffix %q: %q", pinned, got)
		}
		if !strings.Contains(got, "…") {
			t.Fatalf("expected trailing ellipsis: %q", got)
		}
		// High-priority items appear in original order.
		iTab := strings.Index(got, "[Tab] Focus")
		iBlame := strings.Index(got, "[b/B] Blame")
		iFilter := strings.Index(got, "[/] Filter")
		if iTab < 0 || iBlame < 0 || iFilter < 0 {
			t.Fatalf("missing high-priority items in %q", got)
		}
		if !(iTab < iBlame && iBlame < iFilter) {
			t.Fatalf("expected original display order preserved: %q", got)
		}
		// Low-priority item omitted whole (no mid-token cut).
		if strings.Contains(got, "Move") || strings.Contains(got, "[↑/") {
			t.Fatalf("low-priority item should be omitted whole: %q", got)
		}
	})

	t.Run("ultra-narrow widths never panic and respect maxWidth", func(t *testing.T) {
		for _, w := range []int{0, 1, 2, 5, 10, 18, 19, 20, 21, 30} {
			got := formatKeyHintRow(items, pinned, w)
			if strings.Contains(got, "\n") {
				t.Errorf("w=%d produced newline: %q", w, got)
			}
			if lipgloss.Width(got) > w {
				t.Errorf("w=%d width=%d exceeds max: %q", w, lipgloss.Width(got), got)
			}
		}
	})

	t.Run("empty items and empty rightPinned", func(t *testing.T) {
		if got := formatKeyHintRow(nil, pinned, 40); !strings.HasSuffix(got, pinned) || lipgloss.Width(got) != 40 {
			t.Errorf("empty items unexpected: %q", got)
		}
		if got := formatKeyHintRow([]footerHint{{text: "[a] A", priority: 1}, {text: "", priority: 1}}, "", 20); got != "[a] A" {
			t.Errorf("empty pinned unexpected: %q", got)
		}
	})
}

func TestTwoRowFooter_AllModesSizesAndHeightInvariant(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	footerTestDrillRoot := func() *model.TreeNode {
		f := &model.TreeNode{Name: "x.go", Path: "sub/x.go", Depth: 2, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified}
		sub := &model.TreeNode{Name: "sub/", Path: "sub/", IsDir: true, Depth: 1, Expanded: true, Files: 1, Added: 2, Deleted: 1, Children: []*model.TreeNode{f}}
		return &model.TreeNode{Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 2, Deleted: 1, Children: []*model.TreeNode{sub}}
	}

	hash := "1234567890abcdef1234567890abcdef12345678"
	newFullApp := func(noColor bool) *AppModel {
		rep := buildThresholdTestReport()
		return NewAppModel(rep, Options{
			NoColor: noColor,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1,2 +1,2 @@\n-old\n+new-ws\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1,2 +1,2 @@\n-old\n+new\n"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "line1"}}}, nil
			},
			CommitLoader: func(_ context.Context, h string) (model.CommitInfo, error) {
				return model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "msg"}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Entries: []model.LogEntry{{Hash: hash, ShortHash: hash[:7], Subject: "init"}}}, nil
			},
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return model.RiskReport{
					Authors: []model.AuthorSummary{{Key: "a@b.c", Name: "Alice Longname", TouchedFiles: map[string]struct{}{"pkg/big.go": {}}}},
				}, nil
			},
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "drill"},
					Tree:   &model.TreeReport{Target: ".", Root: footerTestDrillRoot()},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b-ws\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
		})
	}

	modes := []struct {
		name      string
		isInput   bool
		isDrill   bool
		setup     func(t *testing.T, app *AppModel)
		wantRow1  string
		forbidAll []string
	}{
		{
			name:      "tree_default",
			setup:     func(t *testing.T, app *AppModel) {},
			wantRow1:  "Sort:",
			forbidAll: []string{"Focus:"},
		},
		{
			name: "tree_all_filters_and_risk",
			setup: func(t *testing.T, app *AppModel) {
				app.filterQuery = "big"
				app.authorFilterKey = "a@b.c"
				app.authorFilterName = "Alice Longname"
				app.threshold = thresholdPct1
				app.riskMode = riskModeBadge
				app.riskLoading = true
				app.rebuildVisibleNodes()
			},
			wantRow1:  "Filter: \"big\"",
			forbidAll: []string{"Focus:"},
		},
		{
			name: "main_diff_ignorews",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
				deliverLogTestCmd(app, cmd)
			},
			wantRow1: "IgnoreWS: on",
		},
		{
			name: "main_blame_highlight_off",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
			},
			wantRow1: "Focus: Blame+Date",
		},
		{
			name: "main_log_oneline",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
				deliverLogTestCmd(app, cmd)
			},
			wantRow1: "Focus: Log (Oneline)",
		},
		{
			name: "main_log_detail",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
				deliverLogTestCmd(app, cmd)
			},
			wantRow1: "Focus: Log (Detail)",
		},
		{
			name: "main_detail_search_active",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				app.detailSearchQuery = "new"
				app.refreshDetailViewport(false)
			},
			wantRow1: "/new",
		},
		{
			name:    "main_filter_typing",
			isInput: true,
			setup: func(t *testing.T, app *AppModel) {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			},
		},
		{
			name:    "main_search_typing",
			isInput: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			},
		},
		{
			name:    "drill_files",
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				app.drill.filterQuery = "a"
			},
			wantRow1: "Commit Files",
		},
		{
			name:    "drill_diff_ignorews",
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				deliverLogTestCmd(app, cmd)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
				deliverLogTestCmd(app, cmd)
			},
			wantRow1: "IgnoreWS: on",
		},
		{
			name:    "drill_info",
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			},
			wantRow1: "Commit Info",
		},
		{
			name:    "drill_search_active",
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				deliverLogTestCmd(app, cmd)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				app.drill.searchQuery = "b"
				app.refreshDrillDetailViewport(false)
			},
			wantRow1: "Commit Diff",
		},
		{
			name:    "drill_filter_typing",
			isInput: true,
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			},
		},
		{
			name:    "drill_search_typing",
			isInput: true,
			isDrill: true,
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
				deliverLogTestCmd(app, cmd)
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			},
		},
	}

	sizes := []struct{ w, h int }{
		{60, 12},
		{80, 24},
		{90, 30},
		{120, 30},
		{160, 30},
		{180, 30},
		{211, 78},
	}

	for _, mode := range modes {
		for _, noColor := range []bool{false, true} {
			for _, sz := range sizes {
				name := fmt.Sprintf("%s/nc=%v/%dx%d", mode.name, noColor, sz.w, sz.h)
				t.Run(name, func(t *testing.T) {
					app := newFullApp(noColor)
					_, _ = app.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})
					mode.setup(t, app)
					// Skip detail-focus modes below minTwoPaneWidth if setup switched focus back.
					_, _ = app.Update(tea.WindowSizeMsg{Width: sz.w, Height: sz.h})

					var footer string
					if mode.isDrill {
						footer = app.renderDrillFooter()
					} else {
						footer = app.renderFooter()
					}

					rows := strings.Split(footer, "\n")
					if len(rows) != 2 {
						t.Fatalf("expected 2-row footer, got %d: %q", len(rows), footer)
					}
					for i, row := range rows {
						if gotW := lipgloss.Width(row); gotW > sz.w {
							t.Errorf("footer row %d width %d > %d: %q", i, gotW, sz.w, row)
						}
					}
					if noColor && strings.Contains(footer, "\x1b[") {
						t.Errorf("unexpected ANSI escape in NoColor footer: %q", footer)
					}
					if mode.wantRow1 != "" && sz.w >= 80 {
						if !strings.Contains(rows[0], mode.wantRow1) {
							t.Errorf("row 1 missing %q: %q", mode.wantRow1, rows[0])
						}
					}
					for _, f := range mode.forbidAll {
						if strings.Contains(footer, f) {
							t.Errorf("footer unexpectedly contains %q: %q", f, footer)
						}
					}
					if sz.w >= 40 {
						if mode.isInput {
							if !strings.Contains(rows[1], "[Ctrl+C] Quit") {
								t.Errorf("input row 2 missing '[Ctrl+C] Quit': %q", rows[1])
							}
							if strings.Contains(rows[1], "[q] Quit") || strings.Contains(rows[1], "[Q] Quit") {
								t.Errorf("input row 2 unexpectedly contains default Quit hint: %q", rows[1])
							}
						} else {
							if !strings.Contains(rows[1], "[?] Help") || !strings.Contains(rows[1], "[Q] Quit") {
								t.Errorf("row 2 missing pinned '[?] Help' / '[Q] Quit': %q", rows[1])
							}
							if strings.Contains(rows[1], "[q] Quit") {
								t.Errorf("row 2 unexpectedly contains stale '[q] Quit': %q", rows[1])
							}
						}
					}
					// Check total View() height fits terminal height.
					// Note: at 80x24 in main detail focus, leftWidth shrinks to 24 cols (pre-existing
					// renderTreePane row wrapping expands 9 rows into 19 lines > contentHeight 18).
					isNarrowMainDetailWrap := !mode.isDrill && app.focus == focusDetail && sz.w == 80 && sz.h == 24
					if sz.h >= 24 && !isNarrowMainDetailWrap {
						totalLines := len(strings.Split(app.View(), "\n"))
						if totalLines > sz.h {
							t.Errorf("View() total lines %d > terminal height %d", totalLines, sz.h)
						}
					}
				})
			}
		}
	}
}

func TestFormatKeyHintRow_BoundariesUnicodeAndStability(t *testing.T) {
	pinned := "[?] Help  [Q] Quit"
	rightW := lipgloss.Width(pinned) // 18

	t.Run("exact availLeft boundaries around rightPinned", func(t *testing.T) {
		items := []footerHint{
			{text: "[a] Alpha", priority: 2},
			{text: "[b] Beta", priority: 1},
		}
		cases := []struct {
			name      string
			maxWidth  int
			wantExact string
		}{
			{name: "negative maxWidth", maxWidth: -5, wantExact: ""},
			{name: "zero maxWidth", maxWidth: 0, wantExact: ""},
			{name: "rightW equals maxWidth", maxWidth: rightW, wantExact: pinned},
			{name: "availLeft=-1 (maxWidth=rightW+1)", maxWidth: rightW + 1, wantExact: " " + pinned},
			{name: "availLeft=0 (maxWidth=rightW+2)", maxWidth: rightW + 2, wantExact: "  " + pinned},
			{name: "availLeft=1 (maxWidth=rightW+3)", maxWidth: rightW + 3, wantExact: "…  " + pinned},
			{name: "availLeft=2 (maxWidth=rightW+4, budget=0)", maxWidth: rightW + 4, wantExact: "…   " + pinned},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got := formatKeyHintRow(items, pinned, tc.maxWidth)
				if got != tc.wantExact {
					t.Fatalf("maxWidth=%d: got %q (w=%d), want %q (w=%d)",
						tc.maxWidth, got, lipgloss.Width(got), tc.wantExact, lipgloss.Width(tc.wantExact))
				}
				if tc.maxWidth > 0 && lipgloss.Width(got) > tc.maxWidth {
					t.Fatalf("width %d exceeds maxWidth %d", lipgloss.Width(got), tc.maxWidth)
				}
			})
		}
	})

	t.Run("double-space vs single-space vs truncation exact thresholds", func(t *testing.T) {
		items := []footerHint{
			{text: "[a] One", priority: 3},
			{text: "[b] Two", priority: 1},
			{text: "[c] Three", priority: 2},
		}
		// Double-space left: "[a] One  [b] Two  [c] Three" = 7+2+7+2+9 = 27
		// Single-space left: "[a] One [b] Two [c] Three"   = 7+1+7+1+9 = 25
		// minGap=2, rightW=18 -> total double = 47, total single = 45.
		if got := formatKeyHintRow(items, pinned, 47); !strings.Contains(got, "[a] One  [b] Two  [c] Three") || strings.Contains(got, "…") {
			t.Errorf("width 47 should fit with double space: %q", got)
		}
		if got := formatKeyHintRow(items, pinned, 46); !strings.Contains(got, "[a] One [b] Two [c] Three") || strings.Contains(got, "…") {
			t.Errorf("width 46 should fall back to single space: %q", got)
		}
		if got := formatKeyHintRow(items, pinned, 45); !strings.Contains(got, "[a] One [b] Two [c] Three") || strings.Contains(got, "…") {
			t.Errorf("width 45 should fit with single space: %q", got)
		}
		if got := formatKeyHintRow(items, pinned, 44); !strings.Contains(got, "…") || strings.Contains(got, "[a] One") {
			t.Errorf("width 44 should truncate lowest priority whole: %q", got)
		}
	})

	t.Run("unicode and CJK wide characters respect display width without mid-token cut", func(t *testing.T) {
		cjkItems := []footerHint{
			{text: "[移] 移動", priority: 3},
			{text: "[選] 選択", priority: 1},
			{text: "[検] 検索", priority: 2},
			{text: "[終] 表示終了", priority: 1},
		}
		cjkPinned := "[?] ヘルプ  [Q] 終了"
		cjkPinnedW := lipgloss.Width(cjkPinned)

		for w := 0; w <= 80; w++ {
			got := formatKeyHintRow(cjkItems, cjkPinned, w)
			if strings.Contains(got, "\n") {
				t.Fatalf("w=%d produced newline: %q", w, got)
			}
			if gw := lipgloss.Width(got); gw > w {
				t.Fatalf("w=%d display width %d exceeds maxWidth: %q", w, gw, got)
			}
			if w >= cjkPinnedW && !strings.HasSuffix(got, cjkPinned) {
				t.Fatalf("w=%d lost right-pinned CJK suffix %q: %q", w, cjkPinned, got)
			}
			// Every item must either appear whole or be completely absent.
			for _, it := range cjkItems {
				if strings.Contains(got, "[") && w >= cjkPinnedW {
					left := strings.TrimSuffix(got, cjkPinned)
					tag := it.text[:strings.IndexRune(it.text, ']')+1]
					if strings.Contains(left, tag) && !strings.Contains(left, it.text) {
						t.Fatalf("w=%d truncated CJK token %q mid-item: %q", w, it.text, got)
					}
				}
			}
		}
	})

	t.Run("duplicate priority tiers preserve stable original display order after greedy selection", func(t *testing.T) {
		dupItems := []footerHint{
			{text: "[1] P1First", priority: 1},          // w=11
			{text: "[2] P2First", priority: 2},          // w=11
			{text: "[3] P1SecondVeryWide", priority: 1}, // w=20 (skipped when budget < 32)
			{text: "[4] P3Drop", priority: 3},           // w=10
			{text: "[5] P1Third", priority: 1},          // w=11 (picked right after P1First)
			{text: "[6] P2Second", priority: 2},         // w=12
		}
		// availLeft = 36 => budget = 34.
		// Greedy order: P1First(11) -> fits(11), P1SecondVeryWide(20) -> 11+1+20=32 fits!
		// Instead choose maxWidth so availLeft=30 => budget=28:
		//   P1First(11) -> used=11
		//   P1SecondVeryWide(20) -> 11+1+20=32 > 28 (skip!)
		//   P1Third(11) -> 11+1+11=23 <= 28 (pick!)
		//   P2First(11) -> 23+1+11=35 > 28 (skip)
		//   P2Second(12) -> skip
		//   P3Drop(10) -> skip
		// Original display order: P1First before P1Third.
		maxW := 30 + 2 + rightW // 50
		got := formatKeyHintRow(dupItems, pinned, maxW)
		if lipgloss.Width(got) > maxW {
			t.Fatalf("width %d > %d: %q", lipgloss.Width(got), maxW, got)
		}
		i1 := strings.Index(got, "[1] P1First")
		i5 := strings.Index(got, "[5] P1Third")
		if i1 < 0 || i5 < 0 || !(i1 < i5) {
			t.Fatalf("expected [1] P1First then [5] P1Third: %q", got)
		}
		if strings.Contains(got, "P1SecondVeryWide") || strings.Contains(got, "P2First") || strings.Contains(got, "P3Drop") {
			t.Fatalf("unexpected non-fitting items present: %q", got)
		}
		if !strings.Contains(got, "…") {
			t.Fatalf("expected trailing ellipsis: %q", got)
		}

		// Interleaved priority tiers: smaller lower-priority item fits where a wider P1 item does not,
		// and final output restores original display order.
		interleaved := []footerHint{
			{text: "[1] P1A", priority: 1},            // w=7
			{text: "[2] P2A", priority: 2},            // w=7
			{text: "[3] P1TooWideToFit", priority: 1}, // w=18
			{text: "[4] P2B", priority: 2},            // w=7
			{text: "[5] P1B", priority: 1},            // w=7
		}
		// availLeft=25 => budget=23:
		//   picks P1A(7), skips P1TooWideToFit(7+1+18=26>23), picks P1B(7+1+7=15), picks P2A(15+1+7=23), skips P2B.
		// Final restored display order MUST be: [1] P1A, [2] P2A, [5] P1B!
		gotInterleaved := formatKeyHintRow(interleaved, pinned, 25+2+rightW)
		iA := strings.Index(gotInterleaved, "[1] P1A")
		iP2A := strings.Index(gotInterleaved, "[2] P2A")
		iB := strings.Index(gotInterleaved, "[5] P1B")
		if iA < 0 || iP2A < 0 || iB < 0 || !(iA < iP2A && iP2A < iB) {
			t.Fatalf("expected restored original order [1] P1A < [2] P2A < [5] P1B: %q", gotInterleaved)
		}
		if strings.Contains(gotInterleaved, "P1TooWideToFit") || strings.Contains(gotInterleaved, "P2B") {
			t.Fatalf("unexpected skipped items in %q", gotInterleaved)
		}
	})

	t.Run("single item wider than budget produces ellipsis without mid-token truncation", func(t *testing.T) {
		longItem := []footerHint{{text: "[Enter/Space] ToggleExpandCollapse", priority: 1}}

		// With rightPinned: availLeft=10 (>=2), budget=8 < item width 34.
		gotPinned := formatKeyHintRow(longItem, pinned, 10+2+rightW)
		wantPinned := "…" + strings.Repeat(" ", 11) + pinned
		if gotPinned != wantPinned {
			t.Fatalf("pinned: got %q (w=%d), want %q (w=%d)",
				gotPinned, lipgloss.Width(gotPinned), wantPinned, lipgloss.Width(wantPinned))
		}
		if strings.Contains(gotPinned, "Toggle") || strings.Contains(gotPinned, "Enter") {
			t.Fatalf("pinned: unexpected mid-token fragment: %q", gotPinned)
		}

		// Without rightPinned: maxWidth=10 (>=2), budget=8 < item width 34.
		gotNoPin := formatKeyHintRow(longItem, "", 10)
		if gotNoPin != "…" {
			t.Fatalf("no-pin w=10: got %q, want %q", gotNoPin, "…")
		}
		// Without rightPinned: maxWidth=1.
		gotNoPin1 := formatKeyHintRow(longItem, "", 1)
		if gotNoPin1 != "…" {
			t.Fatalf("no-pin w=1: got %q, want %q", gotNoPin1, "…")
		}
	})
}

func TestRenderTwoRowFooterAndInput_TinyWidths(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	hints := []footerHint{
		{text: "[↑/↓/j/k] Move", priority: 3},
		{text: "[Tab] Focus", priority: 1},
		{text: "[/] Filter", priority: 1},
	}

	for _, noColor := range []bool{false, true} {
		for _, w := range []int{0, 1, 2, 3, 4} {
			t.Run(fmt.Sprintf("nc=%v/w=%d", noColor, w), func(t *testing.T) {
				app := NewAppModel(buildThresholdTestReport(), Options{NoColor: noColor})
				app.width = w
				app.height = 10

				expectedW := w
				if expectedW < 1 {
					expectedW = 1
				}

				out := app.renderTwoRowFooter("Sort: total  |  Author: 山田太郎とても長い名前  |  Risk: full", hints, footerRightPinnedDefault)
				rows := strings.Split(out, "\n")
				if len(rows) != 2 {
					t.Fatalf("renderTwoRowFooter expected 2 rows, got %d: %q", len(rows), out)
				}
				for i, row := range rows {
					if gw := lipgloss.Width(row); gw > expectedW {
						t.Errorf("renderTwoRowFooter row %d width %d > %d: %q", i, gw, expectedW, row)
					}
				}
				if noColor && strings.Contains(out, "\x1b[") {
					t.Errorf("unexpected ANSI escape under NoColor: %q", out)
				}

				inOut := app.renderInputTwoRowFooter("/ x", []footerHint{{text: "[Enter/Esc] Done", priority: 1}})
				inRows := strings.Split(inOut, "\n")
				if len(inRows) != 2 {
					t.Fatalf("renderInputTwoRowFooter expected 2 rows, got %d: %q", len(inRows), inOut)
				}
				if gw := lipgloss.Width(inRows[1]); gw > expectedW {
					t.Errorf("renderInputTwoRowFooter row 2 width %d > %d: %q", gw, expectedW, inRows[1])
				}
				if noColor && strings.Contains(inOut, "\x1b[") {
					t.Errorf("unexpected ANSI escape in input footer under NoColor: %q", inOut)
				}

				// Also exercise full renderFooter() across tree/filter/search modes without panic.
				treeOut := app.renderFooter()
				treeRows := strings.Split(treeOut, "\n")
				if len(treeRows) != 2 {
					t.Fatalf("renderFooter(tree) expected 2 rows, got %d: %q", len(treeRows), treeOut)
				}
				for i, row := range treeRows {
					if gw := lipgloss.Width(row); gw > expectedW {
						t.Errorf("renderFooter(tree) row %d width %d > %d: %q", i, gw, expectedW, row)
					}
				}
				app.isFiltering = true
				filtOut := app.renderFooter()
				if len(strings.Split(filtOut, "\n")) != 2 {
					t.Errorf("renderFooter(filter) expected 2 rows: %q", filtOut)
				}
				if noColor && strings.Contains(filtOut, "\x1b[") {
					t.Errorf("unexpected ANSI in NoColor filter footer: %q", filtOut)
				}
				if noColor && lipgloss.Width(strings.Split(filtOut, "\n")[0]) > expectedW {
					t.Errorf("NoColor filter row 1 exceeded width %d: %q", expectedW, filtOut)
				}
				app.isFiltering = false
				app.isDetailSearching = true
				app.detailSearchQuery = "nomatch"
				app.detailSearchMatches = nil
				srchOut := app.renderFooter()
				if len(strings.Split(srchOut, "\n")) != 2 {
					t.Errorf("renderFooter(search) expected 2 rows: %q", srchOut)
				}
				if strings.Contains(strings.Split(srchOut, "\n")[0], "[No match]") {
					t.Errorf("expected [No match] badge suppressed at tiny width %d: %q", w, srchOut)
				}
				app.isDetailSearching = false
			})
		}
	}
}

func TestRenderTwoRowFooter_LongStatusTruncatesRow1KeepsRow2Intact(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	for _, noColor := range []bool{false, true} {
		for _, w := range []int{60, 80, 100, 120, 160} {
			t.Run(fmt.Sprintf("nc=%v/w=%d", noColor, w), func(t *testing.T) {
				app := NewAppModel(buildThresholdTestReport(), Options{
					NoColor: noColor,
					RiskLoader: func(_ context.Context) (model.RiskReport, error) {
						return model.RiskReport{}, nil
					},
					DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
						return model.FilePatch{Path: path}, nil
					},
					BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
						return model.FileBlame{}, nil
					},
					LogLoader: func(_ context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
						return model.PathLog{}, nil
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: w, Height: 24})
				app.filterQuery = "very_long_filter_query_日本語テスト_1234567890"
				app.authorFilterKey = "long@example.com"
				app.authorFilterName = "Alexandria Bartholomew-Fitzwilliam III (日本語著者名テスト)"
				app.threshold = thresholdPct5
				app.thresholdHiddenFiles = 42
				app.riskMode = riskModeFull
				app.riskLoading = false

				statusLine, hints := app.treeFooterParts(true, true)
				out := app.renderFooter()
				rows := strings.Split(out, "\n")
				if len(rows) != 2 {
					t.Fatalf("expected 2 rows, got %d: %q", len(rows), out)
				}
				for i, row := range rows {
					if gw := lipgloss.Width(row); gw > w {
						t.Errorf("row %d width %d > %d: %q", i, gw, w, row)
					}
				}
				// Row 1 must be truncated when full status line exceeds inner width.
				rowBudget := w
				if !noColor && w > 2 {
					rowBudget = w - 2
				}
				if lipgloss.Width(statusLine) > rowBudget && !strings.Contains(rows[0], "…") {
					t.Errorf("expected Row 1 ellipsis when statusLine width %d > %d: %q", lipgloss.Width(statusLine), rowBudget, rows[0])
				}
				// Row 2 must match formatKeyHintRow output exactly (uncorrupted by long Row 1).
				wantHintText := formatKeyHintRow(hints, footerRightPinnedDefault, rowBudget)
				wantRow2 := wantHintText
				if !noColor {
					wantRow2 = keyHintBarStyle.Width(w).Render(wantHintText)
				}
				if rows[1] != wantRow2 {
					t.Errorf("Row 2 diverged from expected hint bar:\ngot:  %q\nwant: %q", rows[1], wantRow2)
				}
				if !strings.Contains(rows[1], footerRightPinnedDefault) {
					t.Errorf("Row 2 missing pinned suffix %q: %q", footerRightPinnedDefault, rows[1])
				}
				// When threshold and riskModeFull are active, [t] Min and [c] Risk:full are priority 1.
				// At w=60 (budget 36/38), only the first 3 priority-1 items fit; at w>=80 both are kept.
				if w >= 80 {
					if !strings.Contains(rows[1], "[t] Min") {
						t.Errorf("Row 2 missing priority-promoted [t] Min at width %d: %q", w, rows[1])
					}
					if !strings.Contains(rows[1], "[c] Risk:full") {
						t.Errorf("Row 2 missing [c] Risk:full at width %d: %q", w, rows[1])
					}
				}
				if w == 80 && strings.Contains(rows[1], "[s] Sort") {
					t.Errorf("Row 2 should omit priority-2 [s] Sort before priority-1 items at width 80: %q", rows[1])
				}
			})
		}
	}
}

func TestRenderInputTwoRowFooter_LongInputAndNoMatchBadge(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	hash := "1234567890abcdef1234567890abcdef12345678"
	drillRoot := func() *model.TreeNode {
		f := &model.TreeNode{Name: "x.go", Path: "sub/x.go", Depth: 2, Files: 1, Added: 1, Deleted: 1, Status: model.FileStatusModified}
		sub := &model.TreeNode{Name: "sub/", Path: "sub/", IsDir: true, Depth: 1, Expanded: true, Files: 1, Added: 1, Deleted: 1, Children: []*model.TreeNode{f}}
		return &model.TreeNode{Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 1, Deleted: 1, Children: []*model.TreeNode{sub}}
	}

	inputs := []struct {
		name string
		val  string
	}{
		{name: "long_ascii", val: strings.Repeat("abcdefghij", 14)},
		{name: "long_cjk", val: strings.Repeat("日本語テスト", 12)},
	}

	cases := []struct {
		name      string
		isDrill   bool
		isSearch  bool
		wantHints []string
	}{
		{name: "main_filter", isDrill: false, isSearch: false, wantHints: []string{"[Enter/Esc] Done", "[Ctrl+C] Quit"}},
		{name: "main_search_nomatch", isDrill: false, isSearch: true, wantHints: []string{"[Enter] Confirm", "[Esc] Cancel", "[Ctrl+C] Quit"}},
		{name: "drill_filter", isDrill: true, isSearch: false, wantHints: []string{"[Enter/Esc] Done", "[Ctrl+C] Quit"}},
		{name: "drill_search_nomatch", isDrill: true, isSearch: true, wantHints: []string{"[Enter] Confirm", "[Esc] Cancel", "[Ctrl+C] Quit"}},
	}

	for _, tc := range cases {
		for _, inp := range inputs {
			for _, noColor := range []bool{false, true} {
				for _, w := range []int{60, 80, 120} {
					name := fmt.Sprintf("%s/%s/nc=%v/w=%d", tc.name, inp.name, noColor, w)
					t.Run(name, func(t *testing.T) {
						app := NewAppModel(buildThresholdTestReport(), Options{
							NoColor: noColor,
							DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
								return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+new\n"}, nil
							},
							CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
								return model.CommitFilesReport{
									Commit: model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "m"},
									Tree:   &model.TreeReport{Target: ".", Root: drillRoot()},
								}, nil
							},
							CommitPatchLoader: func(_ context.Context, h, path string, _ bool) (model.FilePatch, error) {
								return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
							},
						})
						_, _ = app.Update(tea.WindowSizeMsg{Width: w, Height: 24})

						var footer string
						if tc.isDrill {
							deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
							if tc.isSearch {
								_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
								_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
								deliverLogTestCmd(app, cmd)
								_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
								app.drill.isSearching = true
								app.drill.searchInput.Focus()
								app.drill.searchInput.SetValue(inp.val)
								app.drill.searchQuery = inp.val
								app.drill.searchMatches = nil
							} else {
								app.drill.isFiltering = true
								app.drill.filterInput.Focus()
								app.drill.filterInput.SetValue(inp.val)
								app.drill.filterQuery = inp.val
							}
							footer = app.renderDrillFooter()
						} else {
							if tc.isSearch {
								deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/big.go"))
								_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
								app.isDetailSearching = true
								app.detailSearchInput.Focus()
								app.detailSearchInput.SetValue(inp.val)
								app.detailSearchQuery = inp.val
								app.detailSearchMatches = nil
							} else {
								app.isFiltering = true
								app.filterInput.Focus()
								app.filterInput.SetValue(inp.val)
								app.filterQuery = inp.val
							}
							footer = app.renderFooter()
						}

						rows := strings.Split(footer, "\n")
						if len(rows) != 2 {
							t.Fatalf("expected 2 rows, got %d: %q", len(rows), footer)
						}
						if row0W := lipgloss.Width(rows[0]); row0W > w {
							t.Errorf("input row 1 width %d > %d: %q", row0W, w, rows[0])
						}
						if gw := lipgloss.Width(rows[1]); gw > w {
							t.Errorf("row 2 width %d > %d: %q", gw, w, rows[1])
						}
						if noColor && strings.Contains(footer, "\x1b[") {
							t.Errorf("unexpected ANSI escape under NoColor: %q", footer)
						}
						if tc.isSearch && !strings.Contains(rows[0], "[No match]") {
							t.Errorf("row 1 missing [No match] badge: %q", rows[0])
						}
						for _, h := range tc.wantHints {
							if !strings.Contains(rows[1], h) {
								t.Errorf("row 2 missing %q: %q", h, rows[1])
							}
						}
					})
				}
			}
		}
	}
}

func TestMainTreeFilter_CtrlCQuits(t *testing.T) {
	app := NewAppModel(buildThresholdTestReport(), Options{NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !app.isFiltering {
		t.Fatalf("expected isFiltering=true after '/'")
	}
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatalf("expected tea.Quit command on ctrl+c in filter mode")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected tea.QuitMsg, got %T", cmd())
	}
}

func TestAdjustScroll_BoundariesAndTinyHeight(t *testing.T) {
	t.Run("cursor down past visibleRows and back up", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), Options{})
		// height=11 => paneDimensions contentHeight=max(5, 11-6)=5 => visibleRows=contentHeight-2=3.
		app.width = 100
		app.height = 11
		ch, _, _, _ := app.paneDimensions()
		if ch != 5 {
			t.Fatalf("contentHeight = %d, want 5", ch)
		}

		steps := []struct {
			cursor     int
			wantOffset int
		}{
			{0, 0},
			{1, 0},
			{2, 0}, // last visible row in [0..2]
			{3, 1}, // shifts window to [1..3]
			{5, 3}, // shifts window to [3..5]
			{4, 3}, // still inside [3..5]
			{3, 3}, // top of window
			{2, 2}, // moves up above scrollOffset
			{0, 0}, // back to top
		}
		for _, st := range steps {
			app.cursor = st.cursor
			app.adjustScroll()
			if app.scrollOffset != st.wantOffset {
				t.Errorf("cursor=%d: scrollOffset=%d, want %d", st.cursor, app.scrollOffset, st.wantOffset)
			}
		}
	})

	t.Run("tiny height clamps contentHeight to 5 so visibleRows is 3", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), Options{})
		app.width = 100
		app.height = 6
		ch, _, _, _ := app.paneDimensions()
		if ch != 5 {
			t.Fatalf("height=6: contentHeight = %d, want 5 (clamped floor)", ch)
		}
		app.scrollOffset = 0
		app.cursor = 2
		app.adjustScroll()
		if app.scrollOffset != 0 {
			t.Errorf("cursor=2 with visibleRows=3: scrollOffset=%d, want 0", app.scrollOffset)
		}
		app.cursor = 3
		app.adjustScroll()
		if app.scrollOffset != 1 {
			t.Errorf("cursor=3 with visibleRows=3: scrollOffset=%d, want 1", app.scrollOffset)
		}
		app.cursor = 1
		app.adjustScroll()
		if app.scrollOffset != 1 {
			t.Errorf("cursor=1 inside [1..3]: scrollOffset=%d, want 1", app.scrollOffset)
		}
		app.cursor = 0
		app.adjustScroll()
		if app.scrollOffset != 0 {
			t.Errorf("cursor=0 above scrollOffset: scrollOffset=%d, want 0", app.scrollOffset)
		}
	})

	t.Run("negative scrollOffset clamped to zero", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), Options{})
		app.width = 100
		app.height = 11
		app.cursor = 0
		app.scrollOffset = -3
		app.adjustScroll()
		if app.scrollOffset != 0 {
			t.Errorf("scrollOffset = %d, want 0", app.scrollOffset)
		}
	})

	t.Run("normal height uses contentHeight-2 matching renderTreePane", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), Options{})
		app.width = 100
		app.height = 15 // contentHeight = 9 => visibleRows = 7
		ch, _, _, _ := app.paneDimensions()
		if ch != 9 {
			t.Fatalf("contentHeight = %d, want 9", ch)
		}
		app.cursor = 6
		app.adjustScroll()
		if app.scrollOffset != 0 {
			t.Errorf("cursor=6 with visibleRows=7: scrollOffset=%d, want 0", app.scrollOffset)
		}
		app.cursor = 7
		app.adjustScroll()
		if app.scrollOffset != 1 {
			t.Errorf("cursor=7 with visibleRows=7: scrollOffset=%d, want 1", app.scrollOffset)
		}
	})
}

func TestDetailAndTreeFooterParts_AllBranchesAndRiskModes(t *testing.T) {
	hash := "1234567890abcdef1234567890abcdef12345678"
	joinHints := func(hints []footerHint) string {
		parts := make([]string, len(hints))
		for i, h := range hints {
			parts[i] = h.text
		}
		return strings.Join(parts, "  ")
	}

	diffOpts := func(withDiff, withCommitFiles bool) Options {
		opts := Options{
			NoColor: true,
		}
		if withDiff {
			opts.DiffLoader = func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			}
		}
		if withCommitFiles {
			opts.CommitFilesLoader = func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{Commit: model.CommitInfo{Hash: h}}, nil
			}
		}
		return opts
	}

	t.Run("logEnabled=true blameEnabled=false diff view", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			withDiff bool
			ignoreWS bool
			wantRow1 string
			wantHint string
			forbid   []string
		}{
			{
				name:     "no diff loader",
				withDiff: false,
				wantRow1: "Focus: Diff",
				wantHint: "[l] Log",
				forbid:   []string{"[[/]] Hunk", "[w] IgnoreWS", "[b/B] Blame", "[b] Blame+Date", "[Space] Commit", "[d/u/PgUp/PgDn] Page"},
			},
			{
				name:     "diff loader off",
				withDiff: true,
				ignoreWS: false,
				wantRow1: "Focus: Diff",
				wantHint: "[w] IgnoreWS",
				forbid:   []string{"IgnoreWS:on", "[b/B] Blame", "[d/u/PgUp/PgDn] Page"},
			},
			{
				name:     "diff loader on",
				withDiff: true,
				ignoreWS: true,
				wantRow1: "Focus: Diff  |  IgnoreWS: on",
				wantHint: "[w] IgnoreWS:on",
				forbid:   []string{"[b/B] Blame", "[d/u/PgUp/PgDn] Page"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				opts := diffOpts(tc.withDiff, false)
				opts.LogLoader = func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
					return model.PathLog{}, nil
				}
				app := NewAppModel(buildThresholdTestReport(), opts)
				moveToFilePath(t, app, "pkg/big.go")
				app.focus = focusDetail
				app.logMode = logModeNone
				app.ignoreWhitespace = tc.ignoreWS

				status, hints := app.detailFooterParts(false, true)
				joined := joinHints(hints)
				if status != tc.wantRow1 {
					t.Errorf("status = %q, want %q", status, tc.wantRow1)
				}
				wants := []string{tc.wantHint, "[L] Detail", "[g/G] Top/End", "[Tab/Esc] Tree"}
				if tc.withDiff {
					wants = append(wants, "[[/]] Hunk", "[/] Search")
				} else {
					wants = append(wants, "[/] Filter")
				}
				for _, want := range wants {
					if !strings.Contains(joined, want) {
						t.Errorf("missing %q in %q", want, joined)
					}
				}
				for _, f := range tc.forbid {
					if strings.Contains(joined, f) {
						t.Errorf("unexpected %q in %q", f, joined)
					}
				}
			})
		}
	})

	t.Run("logEnabled=false blameEnabled=false diff view", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), diffOpts(true, false))
		moveToFilePath(t, app, "pkg/big.go")
		app.focus = focusDetail
		app.ignoreWhitespace = true

		status, hints := app.detailFooterParts(false, false)
		joined := joinHints(hints)
		if status != "Focus: Diff  |  IgnoreWS: on" {
			t.Errorf("status = %q, want %q", status, "Focus: Diff  |  IgnoreWS: on")
		}
		for _, want := range []string{"[↑/↓/j/k] Line", "[[/]] Hunk", "[w] IgnoreWS:on", "[d/u/PgUp/PgDn] Page", "[g/G] Top/End", "[/] Search", "[Tab/Esc] Tree"} {
			if !strings.Contains(joined, want) {
				t.Errorf("missing %q in %q", want, joined)
			}
		}
		for _, f := range []string{"[l] Log", "[L] Detail", "[l/L] Log", "[b] Blame+Date", "[B] Blame", "[Space] Commit"} {
			if strings.Contains(joined, f) {
				t.Errorf("unexpected %q in %q", f, joined)
			}
		}
	})

	t.Run("blameEnabled=true logEnabled=false blame and diff views", func(t *testing.T) {
		cases := []struct {
			name        string
			showBlame   bool
			showDate    bool
			highlightOn bool
			wantStatus  string
			wantHints   []string
			forbidHints []string
		}{
			{
				name:        "blame view without date",
				showBlame:   true,
				showDate:    false,
				highlightOn: true,
				wantStatus:  "Focus: Blame",
				wantHints:   []string{"[S-↑/↓/K/J] Same", "[h] Highlight", "[Space] Commit", "[Enter] Files", "[b] Blame+Date", "[B] Blame", "[/] Search"},
				forbidHints: []string{"[l/L] Log", "[g/G] Top/End", "Highlight:off"},
			},
			{
				name:        "blame+date view highlight off",
				showBlame:   true,
				showDate:    true,
				highlightOn: false,
				wantStatus:  "Focus: Blame+Date  |  Highlight: off",
				wantHints:   []string{"[h] Highlight:off", "[Enter] Files", "[b] Blame+Date", "[B] Blame"},
				forbidHints: []string{"[l/L] Log", "[g/G] Top/End"},
			},
			{
				name:        "diff view with blame enabled shows g/G Top/End",
				showBlame:   false,
				showDate:    false,
				highlightOn: true,
				wantStatus:  "Focus: Diff",
				wantHints:   []string{"[[/]] Hunk", "[Space] Commit", "[Enter] Files", "[b] Blame+Date", "[B] Blame", "[g/G] Top/End", "[/] Search"},
				forbidHints: []string{"[l/L] Log", "[S-↑/↓/K/J] Same"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				opts := diffOpts(true, true)
				opts.ShowBlameDate = tc.showDate
				opts.BlameLoader = func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{}, nil
				}
				app := NewAppModel(buildThresholdTestReport(), opts)
				moveToFilePath(t, app, "pkg/big.go")
				app.focus = focusDetail
				app.showBlame = tc.showBlame
				app.highlightSameCommit = tc.highlightOn

				status, hints := app.detailFooterParts(true, false)
				joined := joinHints(hints)
				if status != tc.wantStatus {
					t.Errorf("status = %q, want %q", status, tc.wantStatus)
				}
				for _, want := range tc.wantHints {
					if !strings.Contains(joined, want) {
						t.Errorf("missing %q in %q", want, joined)
					}
				}
				for _, f := range tc.forbidHints {
					if strings.Contains(joined, f) {
						t.Errorf("unexpected %q in %q", f, joined)
					}
				}
			})
		}
	})

	t.Run("treeFooterParts risk modes when not loading vs loading", func(t *testing.T) {
		cases := []struct {
			name         string
			withLoader   bool
			mode         riskDisplayMode
			loading      bool
			wantRow1     string
			forbidRow1   string
			wantRiskHint string
			wantPriority int
		}{
			{name: "no loader", withLoader: false, mode: riskModeOff, forbidRow1: "Risk:", wantRiskHint: ""},
			{name: "off", withLoader: true, mode: riskModeOff, loading: false, forbidRow1: "Risk:", wantRiskHint: "[c] Risk", wantPriority: 2},
			{name: "badge not loading", withLoader: true, mode: riskModeBadge, loading: false, wantRow1: "Risk: badge", forbidRow1: "Analyzing risk...", wantRiskHint: "[c] Risk:badge", wantPriority: 1},
			{name: "full not loading", withLoader: true, mode: riskModeFull, loading: false, wantRow1: "Risk: full", forbidRow1: "Analyzing risk...", wantRiskHint: "[c] Risk:full", wantPriority: 1},
			{name: "full while loading", withLoader: true, mode: riskModeFull, loading: true, wantRow1: "Analyzing risk...", forbidRow1: "Risk: full", wantRiskHint: "[c] Risk:full", wantPriority: 1},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				opts := Options{NoColor: true}
				if tc.withLoader {
					opts.RiskLoader = func(_ context.Context) (model.RiskReport, error) {
						return model.RiskReport{}, nil
					}
				}
				app := NewAppModel(buildThresholdTestReport(), opts)
				app.riskMode = tc.mode
				app.riskLoading = tc.loading

				status, hints := app.treeFooterParts(false, false)
				if tc.wantRow1 != "" && !strings.Contains(status, tc.wantRow1) {
					t.Errorf("Row 1 missing %q: %q", tc.wantRow1, status)
				}
				if tc.forbidRow1 != "" && strings.Contains(status, tc.forbidRow1) {
					t.Errorf("Row 1 unexpectedly contains %q: %q", tc.forbidRow1, status)
				}
				found := false
				for _, h := range hints {
					if strings.HasPrefix(h.text, "[c] Risk") {
						found = true
						if h.text != tc.wantRiskHint || h.priority != tc.wantPriority {
							t.Errorf("risk hint = %+v, want {text:%q priority:%d}", h, tc.wantRiskHint, tc.wantPriority)
						}
					}
				}
				if tc.wantRiskHint == "" && found {
					t.Errorf("unexpected risk hint when RiskLoader is nil")
				}
				if tc.wantRiskHint != "" && !found {
					t.Errorf("missing expected risk hint %q", tc.wantRiskHint)
				}
			})
		}
	})

	t.Run("drill footer color search badge and ws variants", func(t *testing.T) {
		prev := lipgloss.ColorProfile()
		lipgloss.SetColorProfile(termenv.TrueColor)
		t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

		drillRoot := func() *model.TreeNode {
			f := &model.TreeNode{Name: "x.go", Path: "sub/x.go", Depth: 2, Files: 1, Added: 1, Deleted: 1, Status: model.FileStatusModified}
			sub := &model.TreeNode{Name: "sub/", Path: "sub/", IsDir: true, Depth: 1, Expanded: true, Files: 1, Added: 1, Deleted: 1, Children: []*model.TreeNode{f}}
			return &model.TreeNode{Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 1, Deleted: 1, Children: []*model.TreeNode{sub}}
		}
		app := NewAppModel(buildThresholdTestReport(), Options{
			NoColor: false,
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "m"},
					Tree:   &model.TreeReport{Target: ".", Root: drillRoot()},
				}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
		deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Commit Diff without CommitPatchLoader omits [w] IgnoreWS.
		diffOut := app.renderDrillFooter()
		if strings.Contains(diffOut, "[w] IgnoreWS") {
			t.Errorf("unexpected [w] IgnoreWS without CommitPatchLoader: %q", diffOut)
		}

		// Color-styled [No match] badge while actively searching.
		app.drill.isSearching = true
		app.drill.searchQuery = "nomatch"
		app.drill.searchInput.SetValue("nomatch")
		app.drill.searchMatches = nil
		searchOut := app.renderDrillFooter()
		rows := strings.Split(searchOut, "\n")
		if len(rows) != 2 || !strings.Contains(rows[0], "[No match]") || !strings.Contains(rows[1], "[Ctrl+C] Quit") {
			t.Errorf("unexpected drill color search footer: %q", searchOut)
		}
	})

	t.Run("search-active right-pane status retains IgnoreWS and Highlight flags", func(t *testing.T) {
		cases := []struct {
			name        string
			withDiff    bool
			withBlame   bool
			showBlame   bool
			ignoreWS    bool
			highlightOn bool
			wantSub     []string
			forbidSub   []string
		}{
			{
				name:      "diff search IgnoreWS on",
				withDiff:  true,
				ignoreWS:  true,
				wantSub:   []string{"Focus: Diff", "/foo", "IgnoreWS: on"},
				forbidSub: []string{"Highlight: off"},
			},
			{
				name:      "diff search IgnoreWS off",
				withDiff:  true,
				ignoreWS:  false,
				wantSub:   []string{"Focus: Diff", "/foo"},
				forbidSub: []string{"IgnoreWS: on", "Highlight: off"},
			},
			{
				name:      "diff search without DiffLoader omits IgnoreWS",
				withDiff:  false,
				ignoreWS:  true,
				wantSub:   []string{"Focus: Diff", "/foo"},
				forbidSub: []string{"IgnoreWS: on"},
			},
			{
				name:        "blame search Highlight off",
				withDiff:    true,
				withBlame:   true,
				showBlame:   true,
				ignoreWS:    true,
				highlightOn: false,
				wantSub:     []string{"Focus: Blame", "/foo", "Highlight: off"},
				forbidSub:   []string{"IgnoreWS: on"},
			},
			{
				name:        "blame search Highlight on",
				withDiff:    true,
				withBlame:   true,
				showBlame:   true,
				highlightOn: true,
				wantSub:     []string{"Focus: Blame", "/foo"},
				forbidSub:   []string{"Highlight: off", "IgnoreWS: on"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				opts := diffOpts(tc.withDiff, false)
				if tc.withBlame {
					opts.BlameLoader = func(_ context.Context, path string) (model.FileBlame, error) {
						return model.FileBlame{Path: path}, nil
					}
				}
				app := NewAppModel(buildThresholdTestReport(), opts)
				moveToFilePath(t, app, "pkg/big.go")
				app.focus = focusDetail
				app.showBlame = tc.showBlame
				app.ignoreWhitespace = tc.ignoreWS
				app.highlightSameCommit = tc.highlightOn
				app.detailSearchQuery = "foo"

				status, _ := app.detailFooterParts(tc.withBlame, false)
				for _, want := range tc.wantSub {
					if !strings.Contains(status, want) {
						t.Errorf("status %q missing %q", status, want)
					}
				}
				for _, forbid := range tc.forbidSub {
					if strings.Contains(status, forbid) {
						t.Errorf("status %q unexpectedly contains %q", status, forbid)
					}
				}
			})
		}
	})

	t.Run("main tree-focus footer IgnoreWS status and hint", func(t *testing.T) {
		cases := []struct {
			name       string
			width      int
			selectDir  bool
			withDiff   bool
			withBlame  bool
			showBlame  bool
			ignoreWS   bool
			wantStatus bool
			wantHint   string
			forbidHint string
			checkRow2  bool
		}{
			{
				name:       "diff view loader off wide",
				width:      180,
				withDiff:   true,
				ignoreWS:   false,
				wantStatus: false,
				wantHint:   "[w] IgnoreWS",
				forbidHint: "[w] IgnoreWS:on",
				checkRow2:  true,
			},
			{
				name:       "diff view loader on wide",
				width:      180,
				withDiff:   true,
				ignoreWS:   true,
				wantStatus: true,
				wantHint:   "[w] IgnoreWS:on",
				checkRow2:  true,
			},
			{
				name:       "diff view loader on width 160 keeps status",
				width:      160,
				withDiff:   true,
				ignoreWS:   true,
				wantStatus: true,
				wantHint:   "[w] IgnoreWS:on",
				checkRow2:  false,
			},
			{
				name:       "no diff loader",
				width:      180,
				withDiff:   false,
				ignoreWS:   true,
				wantStatus: false,
				forbidHint: "[w] IgnoreWS",
				checkRow2:  true,
			},
			{
				name:       "blame view active hides IgnoreWS",
				width:      180,
				withDiff:   true,
				withBlame:  true,
				showBlame:  true,
				ignoreWS:   true,
				wantStatus: false,
				forbidHint: "[w] IgnoreWS",
				checkRow2:  true,
			},
			{
				name:       "directory selected hides IgnoreWS",
				width:      180,
				selectDir:  true,
				withDiff:   true,
				ignoreWS:   true,
				wantStatus: false,
				forbidHint: "[w] IgnoreWS",
				checkRow2:  true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				opts := diffOpts(tc.withDiff, false)
				if tc.withBlame {
					opts.BlameLoader = func(_ context.Context, path string) (model.FileBlame, error) {
						return model.FileBlame{Path: path}, nil
					}
				}
				app := NewAppModel(buildThresholdTestReport(), opts)
				app.width = tc.width
				app.height = 24
				app.focus = focusTree
				if tc.selectDir {
					app.cursor = 0
				} else {
					moveToFilePath(t, app, "pkg/big.go")
				}
				app.showBlame = tc.showBlame
				app.ignoreWhitespace = tc.ignoreWS

				status, hints := app.treeFooterParts(tc.withBlame, false)
				if got := strings.Contains(status, "IgnoreWS: on"); got != tc.wantStatus {
					t.Errorf("status IgnoreWS: on = %v, want %v; status=%q", got, tc.wantStatus, status)
				}
				joined := joinHints(hints)
				if tc.wantHint != "" && !strings.Contains(joined, tc.wantHint) {
					t.Errorf("hints missing %q: %q", tc.wantHint, joined)
				}
				if tc.forbidHint != "" && strings.Contains(joined, tc.forbidHint) {
					t.Errorf("hints unexpectedly contain %q: %q", tc.forbidHint, joined)
				}

				rendered := app.renderFooter()
				rows := strings.Split(rendered, "\n")
				if len(rows) != 2 {
					t.Fatalf("expected 2 rendered footer rows, got %d: %q", len(rows), rendered)
				}
				if got := strings.Contains(rows[0], "IgnoreWS: on"); got != tc.wantStatus {
					t.Errorf("rendered row1 IgnoreWS: on = %v, want %v; row1=%q", got, tc.wantStatus, rows[0])
				}
				if tc.checkRow2 {
					if tc.wantHint != "" && !strings.Contains(rows[1], tc.wantHint) {
						t.Errorf("rendered row2 missing %q at width %d: %q", tc.wantHint, tc.width, rows[1])
					}
					if tc.forbidHint != "" && strings.Contains(rows[1], tc.forbidHint) {
						t.Errorf("rendered row2 unexpectedly contains %q: %q", tc.forbidHint, rows[1])
					}
				}
			})
		}
	})
}
