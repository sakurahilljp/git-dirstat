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
