package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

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

	// Help modal (resize tall enough so the full Keybindings page fits without scrolling)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 70})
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
			{name: "nocolor_160", noColor: true, width: 160, wantTrunc: true},
			{name: "color_160", noColor: false, width: 160, wantTrunc: true},
			{name: "nocolor_180", noColor: true, width: 180, wantComplete: true},
			{name: "color_180", noColor: false, width: 180, wantTrunc: true},
			{name: "nocolor_200", noColor: true, width: 200, wantComplete: true},
			{name: "color_200", noColor: false, width: 200, wantComplete: true},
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
					for _, want := range []string{"[l/L] Log", "[C] Commits", "[</>] Width", "[Q] Quit"} {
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

func TestDetailBlame_SanitizesErrBinaryAndEmptyMessages(t *testing.T) {
	dirty := "msg\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\x1b[31m\x1bXsos\x1b\\\x1b^pm\x1b\\\x1b_apc\x1b\\\rline\nnext\tcol\x7f\u009b\x02\x1b"
	wantClean := "msglink line next    col"

	cases := []struct {
		name  string
		entry blameCacheEntry
		want  string
	}{
		{
			name:  "error message",
			entry: blameCacheEntry{err: errors.New(dirty)},
			want:  "Failed to load blame: " + wantClean,
		},
		{
			name:  "binary file message",
			entry: blameCacheEntry{blame: model.FileBlame{Path: "pkg/tree.go", IsBinary: true, Message: dirty}},
			want:  wantClean,
		},
		{
			name:  "skipped file message",
			entry: blameCacheEntry{blame: model.FileBlame{Path: "pkg/tree.go", Skipped: true, Message: dirty}},
			want:  wantClean,
		},
		{
			name:  "empty source message",
			entry: blameCacheEntry{blame: model.FileBlame{Path: "pkg/tree.go", SourceLines: nil, Message: dirty}},
			want:  wantClean,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
			app.detailViewport.Width = 100
			app.detailViewport.Height = 10
			app.blameCache["pkg/tree.go"] = tc.entry

			app.renderBlameSourceContent("pkg/tree.go", true)
			got := app.detailViewport.View()
			assertNoUnsafeControls(t, tc.name, got)
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want substring %q", got, tc.want)
			}
			if total := app.detailViewport.TotalLineCount(); total != 1 {
				t.Errorf("expected flattened single row (TotalLineCount=1), got %d: %q", total, got)
			}
		})
	}
}

func TestAppModel_SwitchToBlameCancelsInFlightDiffAndIgnoresStaleDiff(t *testing.T) {
	sourceLines := make([]model.SourceBlameLine, 40)
	for i := range sourceLines {
		sourceLines[i] = model.SourceBlameLine{
			LineNo: i + 1,
			Text:   fmt.Sprintf("blame source line %d", i+1),
			Blame:  model.BlameLine{Hash: "bbbbbbb", FullHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", AuthorName: "Bob"},
		}
	}

	for _, tc := range []struct {
		name     string
		blameKey rune
		wantDate bool
	}{
		{name: "blame_with_date_b", blameKey: 'b', wantDate: true},
		{name: "blame_compact_B", blameKey: 'B', wantDate: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diffCtx context.Context
			var diffCalls int
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(ctx context.Context, path string, _ bool) (model.FilePatch, error) {
					diffCalls++
					diffCtx = ctx
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+stale diff marker\n"}, ctx.Err()
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{Path: path, SourceLines: sourceLines}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 20})

			// Start an in-flight diff load for pkg/tree.go (do NOT deliver diffCmd yet).
			diffCmd := moveToFilePath(t, app, "pkg/tree.go")
			if diffCmd == nil || !app.diffLoading {
				t.Fatalf("expected in-flight diff load to start")
			}

			// Enter Detail focus and switch to Blame while the diff load is still in flight.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			_, blameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
			if !app.showBlame || app.opts.ShowBlameDate != tc.wantDate {
				t.Fatalf("expected showBlame=true showDate=%v, got %v/%v", tc.wantDate, app.showBlame, app.opts.ShowBlameDate)
			}

			// Invoke the diffCmd AFTER entering Blame (or inspect captured diffCtx if already running).
			// Note: app.diffCancel must already have been called by setBlameMode -> invalidateDiffLoad.
			inFlightMsg := diffCmd()
			if diffCalls != 1 || diffCtx == nil || !errors.Is(diffCtx.Err(), context.Canceled) {
				var err error
				if diffCtx != nil {
					err = diffCtx.Err()
				}
				t.Fatalf("expected in-flight diff context canceled on entering Blame, calls=%d err=%v", diffCalls, err)
			}

			// Deliver Blame data, then move cursor & scroll deep into the blame file.
			deliverLogTestCmd(app, blameCmd)
			_ = app.setDetailCursor(30)
			app.ensureDetailCursorVisible()
			wantCursor := app.detailCursor
			wantYOffset := app.detailViewport.YOffset
			if wantCursor != 30 || wantYOffset <= 0 {
				t.Fatalf("expected blame scrolled down before stale diff arrives: cursor=%d yOffset=%d", wantCursor, wantYOffset)
			}

			// 1. Deliver the canceled stale diffLoadedMsg from the invalidated load.
			_, _ = app.Update(inFlightMsg)
			if app.detailCursor != wantCursor || app.detailViewport.YOffset != wantYOffset {
				t.Errorf("canceled stale diffLoadedMsg mutated Blame position: cursor=%d/%d yOffset=%d/%d",
					app.detailCursor, wantCursor, app.detailViewport.YOffset, wantYOffset)
			}
			if vp := app.detailViewport.View(); strings.Contains(vp, "stale diff marker") || !strings.Contains(vp, "blame source line 31") {
				t.Errorf("canceled stale diffLoadedMsg overwrote Blame viewport: %q", vp)
			}

			// 2. Even a non-canceled diffLoadedMsg matching the current seq must not reset Blame cursor/YOffset.
			_, _ = app.Update(diffLoadedMsg{
				path:  "pkg/tree.go",
				patch: model.FilePatch{Path: "pkg/tree.go", Diff: "@@ -1 +1 @@\n+late same-seq diff marker\n"},
				seq:   app.loadSeq,
			})
			if app.detailCursor != wantCursor || app.detailViewport.YOffset != wantYOffset {
				t.Errorf("same-seq diffLoadedMsg reset Blame position: cursor=%d/%d yOffset=%d/%d",
					app.detailCursor, wantCursor, app.detailViewport.YOffset, wantYOffset)
			}
			if vp := app.detailViewport.View(); strings.Contains(vp, "late same-seq diff marker") || !strings.Contains(vp, "blame source line 31") {
				t.Errorf("same-seq diffLoadedMsg overwrote Blame viewport: %q", vp)
			}
			if cached, ok := app.diffCache["pkg/tree.go"]; !ok || !strings.Contains(cached.patch.Diff, "late same-seq diff marker") {
				t.Errorf("expected same-seq diffLoadedMsg to still populate diffCache for later switch back to Diff")
			}
		})
	}
}
