package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func buildSignalTestReport() *model.TreeReport {
	high := &model.TreeNode{Name: "high.go", Path: "pkg/high.go", Added: 20, Deleted: 5, Net: 15, Files: 1, Percent: 20.0, Depth: 2}
	warn := &model.TreeNode{Name: "warn.go", Path: "pkg/warn.go", Added: 15, Deleted: 3, Net: 12, Files: 1, Percent: 15.0, Depth: 2}
	clean := &model.TreeNode{Name: "clean.go", Path: "pkg/clean.go", Added: 10, Deleted: 2, Net: 8, Files: 1, Percent: 10.0, Depth: 2}
	pkgDir := &model.TreeNode{
		Name:     "pkg/",
		Path:     "pkg/",
		IsDir:    true,
		Depth:    1,
		Expanded: true,
		Files:    3,
		Added:    45,
		Deleted:  10,
		Net:      35,
		Percent:  45.0,
		Children: []*model.TreeNode{high, warn, clean},
	}

	docTodo := &model.TreeNode{Name: "todo.go", Path: "docs/todo.go", Added: 25, Deleted: 0, Net: 25, Files: 1, Percent: 25.0, Depth: 2}
	docsDir := &model.TreeNode{
		Name:     "docs/",
		Path:     "docs/",
		IsDir:    true,
		Depth:    1,
		Expanded: false, // intentionally collapsed to confirm Only mode auto-expands
		Files:    1,
		Added:    25,
		Deleted:  0,
		Net:      25,
		Percent:  25.0,
		Children: []*model.TreeNode{docTodo},
	}

	readme := &model.TreeNode{Name: "README.md", Path: "README.md", Added: 30, Deleted: 0, Net: 30, Files: 1, Percent: 30.0, Depth: 1}
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Depth:    0,
		Expanded: true,
		Files:    5,
		Added:    100,
		Deleted:  10,
		Net:      90,
		Percent:  100.0,
		Children: []*model.TreeNode{pkgDir, docsDir, readme},
	}
	return &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: 5, TotalAdded: 100, TotalDeleted: 10, Net: 90},
		Root:    root,
	}
}

func sampleSignalReport() model.SignalReport {
	return model.SignalReport{
		Files: map[string]model.SignalCounts{
			"pkg/high.go":  {High: 2, Warn: 1, Total: 3, FIXME: 1, Panic: 1, TODO: 1},
			"pkg/warn.go":  {Warn: 2, Total: 2, TODO: 2},
			"docs/todo.go": {Warn: 1, Total: 1, TODO: 1},
		},
		Dirs: map[string]model.SignalCounts{
			"":     {High: 2, Warn: 4, Total: 6, FIXME: 1, Panic: 1, TODO: 4},
			"pkg":  {High: 2, Warn: 3, Total: 5, FIXME: 1, Panic: 1, TODO: 3},
			"docs": {Warn: 1, Total: 1, TODO: 1},
		},
	}
}

func TestSignalInlineDiffHighlighting_MainAndDrill(t *testing.T) {
	enableTrueColor(t)

	diffText := strings.Join([]string{
		"diff --git a/pkg/high.go b/pkg/high.go",
		"--- a/pkg/high.go",
		"+++ b/pkg/high.go",
		"@@ -1,4 +1,6 @@",
		" // TODO: context line",
		"-// FIXME: deleted line",
		"+// FIXME: broken",
		"+// HACK XXX BUG TEMP panic(err)",
		"+// 日本語 TODO コメント",
		"+// clean added line",
	}, "\n") + "\n"

	t.Run("main diff colors high/warn signals, skips deleted/context, and applies search > signal > base", func(t *testing.T) {
		app := NewAppModel(buildSignalTestReport(), Options{
			NoColor: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		cmd := moveToFilePath(t, app, "pkg/high.go")
		deliverLogTestCmd(app, cmd)

		// Verify header Signals summary line.
		plainView := stripANSI(app.View())
		if !strings.Contains(plainView, "Signals: FIXME:1 HACK:1 XXX:1 BUG:1 TEMP:1 panic:1 TODO:1") {
			t.Errorf("main view missing Signals summary line:\n%s", plainView)
		}

		rows := strings.Split(app.detailViewport.View(), "\n")
		// Context line (row 4) and deleted line (row 5) must NOT have signal ANSI colors (48;5;160 / 48;5;172).
		ctxRow := rows[app.detailLineRowStart[4]]
		if strings.Contains(ctxRow, "48;5;172") || strings.Contains(ctxRow, "48;5;160") {
			t.Errorf("context line unexpectedly has signal color: %q", ctxRow)
		}
		delRow := rows[app.detailLineRowStart[5]]
		if strings.Contains(delRow, "48;5;172") || strings.Contains(delRow, "48;5;160") {
			t.Errorf("deleted line unexpectedly has signal color: %q", delRow)
		}

		// Added FIXME line (row 6): white-on-red (38;5;231;48;5;160) on FIXME, green 38;5;42 on base text.
		fixmeRow := rows[app.detailLineRowStart[6]]
		if !strings.Contains(fixmeRow, "48;5;160mFIXME") || !strings.Contains(fixmeRow, "38;5;231") {
			t.Errorf("added FIXME line missing white-on-red ANSI on FIXME: %q", fixmeRow)
		}
		if !strings.Contains(fixmeRow, "38;5;42m+// ") {
			t.Errorf("added FIXME line missing green base ANSI: %q", fixmeRow)
		}

		// All other high keywords on row 7.
		allHighRow := rows[app.detailLineRowStart[7]]
		for _, tok := range []string{"HACK", "XXX", "BUG", "TEMP", "panic("} {
			if !strings.Contains(allHighRow, "48;5;160m"+tok) {
				t.Errorf("row 7 missing high signal ANSI for %q: %q", tok, allHighRow)
			}
		}

		// Added Unicode + TODO line (row 8): white-on-amber (38;5;231;48;5;172) on TODO.
		todoRow := rows[app.detailLineRowStart[8]]
		if !strings.Contains(todoRow, "48;5;172mTODO") || !strings.Contains(todoRow, "38;5;231") {
			t.Errorf("added Unicode TODO line missing white-on-amber ANSI: %q", todoRow)
		}

		// Direct check of search > signal > base priority on partial overlap (inactive row).
		searchSpans := findCaseInsensitiveRuneSpans("+// FIXME: broken", "XME")
		sigSpans := model.FindLineSignalSpans("+// FIXME: broken", true)
		rendered := app.renderTextWithSearchAndSignals(
			"+// FIXME: broken",
			diffAddedStyle,
			searchMatchStyle,
			rowHighlightNone,
			searchSpans,
			sigSpans,
		)
		// Base "+// " -> green (42), "FI" -> high signal white-on-red (38;5;231;48;5;160), "XME" -> search bg (186), ": broken" -> green (42).
		if !strings.Contains(rendered, "38;5;42m+// ") {
			t.Errorf("expected base green before signal: %q", rendered)
		}
		if !strings.Contains(rendered, "48;5;160mFI") || !strings.Contains(rendered, "38;5;231") {
			t.Errorf("expected white-on-red signal for non-overlapped 'FI': %q", rendered)
		}
		if !strings.Contains(rendered, "48;5;186mXME") {
			t.Errorf("expected search match bg 48;5;186 winning over signal for 'XME': %q", rendered)
		}
		if !strings.Contains(rendered, "38;5;42m: broken") {
			t.Errorf("expected base green after signal: %q", rendered)
		}

		// Full overlap search over TODO on active row.
		fullSearch := findCaseInsensitiveRuneSpans("+TODO", "todo")
		fullSig := model.FindLineSignalSpans("+TODO", true)
		renderedFull := app.renderTextWithSearchAndSignals(
			"+TODO",
			app.styleForHighlight(diffAddedStyle, rowHighlightCurrent),
			app.searchMatchStyleForHighlight(rowHighlightCurrent),
			rowHighlightCurrent,
			fullSearch,
			fullSig,
		)
		if !strings.Contains(renderedFull, "48;5;214mTODO") {
			t.Errorf("expected active search match bg 48;5;214 to win over warn signal: %q", renderedFull)
		}

		// Non-overlapping search and signal on same line both rendered.
		nonOverlapSearch := findCaseInsensitiveRuneSpans("+// TODO: findme", "findme")
		nonOverlapSig := model.FindLineSignalSpans("+// TODO: findme", true)
		renderedBoth := app.renderTextWithSearchAndSignals(
			"+// TODO: findme",
			diffAddedStyle,
			searchMatchStyle,
			rowHighlightNone,
			nonOverlapSearch,
			nonOverlapSig,
		)
		if !strings.Contains(renderedBoth, "48;5;172mTODO") || !strings.Contains(renderedBoth, "38;5;231") || !strings.Contains(renderedBoth, "48;5;186mfindme") {
			t.Errorf("expected both signal and search highlights rendered: %q", renderedBoth)
		}

		// Active row focus on FIXME line keeps 48;5;237 background on signal span.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(keyRune('}'))
		activeRows := strings.Split(app.detailViewport.View(), "\n")
		activeFixme := activeRows[app.detailLineRowStart[6]]
		if !strings.Contains(activeFixme, "48;5;237") || !strings.Contains(activeFixme, "48;5;160mFIXME") || !strings.Contains(activeFixme, "38;5;231") {
			t.Errorf("active FIXME row should retain cursor bg 237 and white-on-red signal highlight: %q", activeFixme)
		}
	})

	t.Run("commit drill-down diff highlights signals and shows Signals header line", func(t *testing.T) {
		hash := "aaaaaaa111111111111111111111111111111111"
		drillRep := makeDrillReport(hash, false, 1, false)
		app := NewAppModel(buildSignalTestReport(), Options{
			NoColor: false,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "+x\n"}, nil
			},
			CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
				return drillRep, nil
			},
			CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		deliverLogTestCmd(app, app.enterCommitDrilldown(hash))

		// Navigate to pkg/add.go in drill-down tree.
		for app.drill.currentNode() == nil || app.drill.currentNode().Path != "pkg/add.go" {
			_, cmd := app.Update(keyRune('j'))
			deliverLogTestCmd(app, cmd)
			if app.drill.cursor >= len(app.drill.visibleNodes)-1 {
				break
			}
		}
		if app.drill.currentNode() == nil || app.drill.currentNode().Path != "pkg/add.go" {
			t.Fatalf("failed to navigate to pkg/add.go in drill-down")
		}

		plain := stripANSI(app.View())
		if !strings.Contains(plain, "Signals: FIXME:1 HACK:1 XXX:1 BUG:1 TEMP:1 panic:1 TODO:1") {
			t.Errorf("drill-down view missing Signals header summary:\n%s", plain)
		}
		rawVP := app.drill.detailViewport.View()
		if !strings.Contains(rawVP, "48;5;160mFIXME") || !strings.Contains(rawVP, "48;5;172mTODO") {
			t.Errorf("drill-down viewport missing signal ANSI highlights:\n%q", rawVP)
		}
		// Focus drill detail and search partially over FIXME.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(keyRune('/'))
		typeRunes(app, "XME")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		rawVP = app.drill.detailViewport.View()
		if !strings.Contains(rawVP, "48;5;214mXME") && !strings.Contains(rawVP, "48;5;186mXME") {
			t.Errorf("drill-down search highlight should override signal on XME: %q", rawVP)
		}
	})
}

func TestSignalWrapLineWithSpansAndSignals(t *testing.T) {
	t.Run("wraps splitting both signal and search spans accurately", func(t *testing.T) {
		text := "+1234 FIXME 7890"
		sigSpans := model.FindLineSignalSpans(text, true) // [6, 11) FIXME
		searchSpans := []textSpan{{start: 5, end: 9}}     // " FIX"
		lines, wSearch, wSig := wrapLineWithSpansAndSignals(text, 8, searchSpans, sigSpans)
		if len(lines) != 2 || lines[0] != "+1234 FI" || lines[1] != "XME 7890" {
			t.Fatalf("unexpected wrapped lines: %#v", lines)
		}
		wantSig := [][]model.SignalSpan{
			{{Start: 6, End: 8, Kind: model.SignalFIXME, Severity: model.SignalHigh}},
			{{Start: 0, End: 3, Kind: model.SignalFIXME, Severity: model.SignalHigh}},
		}
		if !reflect.DeepEqual(wSig, wantSig) {
			t.Errorf("wrapped signal spans = %+v, want %+v", wSig, wantSig)
		}
		wantSearch := [][]textSpan{
			{{start: 5, end: 8}},
			{{start: 0, end: 1}},
		}
		if !reflect.DeepEqual(wSearch, wantSearch) {
			t.Errorf("wrapped search spans = %+v, want %+v", wSearch, wantSearch)
		}
	})

	t.Run("wide CJK characters wrap preserving rune-indexed signal spans", func(t *testing.T) {
		text := "+日本語 TODO テスト"
		sigSpans := model.FindLineSignalSpans(text, true) // rune [5, 9)
		lines, _, wSig := wrapLineWithSpansAndSignals(text, 10, nil, sigSpans)
		if len(lines) < 2 {
			t.Fatalf("expected wrapping into >=2 lines, got %#v", lines)
		}
		// Reconstruct which characters are covered by signal spans across wrapped lines.
		var covered strings.Builder
		for i, ln := range lines {
			runes := []rune(ln)
			for _, sp := range wSig[i] {
				covered.WriteString(string(runes[sp.Start:sp.End]))
			}
		}
		if covered.String() != "TODO" {
			t.Errorf("reconstructed signal span text = %q, want %q (lines=%#v, spans=%+v)", covered.String(), "TODO", lines, wSig)
		}
	})

	t.Run("edge cases: empty spans, zero width, empty text, fits without wrap", func(t *testing.T) {
		lines, ws, wSig := wrapLineWithSpansAndSignals("+hello", 3, nil, nil)
		if len(lines) != 2 || wSig != nil || len(ws) != 2 {
			t.Errorf("empty signalSpans unexpected: lines=%#v ws=%+v wSig=%+v", lines, ws, wSig)
		}

		sig := []model.SignalSpan{{Start: 1, End: 5, Kind: model.SignalTODO, Severity: model.SignalWarn}}
		lines, _, wSig = wrapLineWithSpansAndSignals("+TODO", 0, nil, sig)
		if len(lines) != 1 || !reflect.DeepEqual(wSig[0], sig) {
			t.Errorf("maxWidth=0 unexpected: lines=%#v wSig=%+v", lines, wSig)
		}
		lines, _, wSig = wrapLineWithSpansAndSignals("+TODO", 20, nil, sig)
		if len(lines) != 1 || !reflect.DeepEqual(wSig[0], sig) {
			t.Errorf("fits without wrap unexpected: lines=%#v wSig=%+v", lines, wSig)
		}
		if got := projectSignalSpans(nil, 0, 5); got != nil {
			t.Errorf("projectSignalSpans(nil) = %+v, want nil", got)
		}
		if got := projectSignalSpans(sig, 5, 5); got != nil {
			t.Errorf("projectSignalSpans(empty range) = %+v, want nil", got)
		}
		// Span strictly before and strictly after chunk.
		multi := []model.SignalSpan{
			{Start: 0, End: 3, Kind: model.SignalXXX, Severity: model.SignalHigh},
			{Start: 10, End: 14, Kind: model.SignalTODO, Severity: model.SignalWarn},
		}
		if got := projectSignalSpans(multi, 4, 8); got != nil {
			t.Errorf("projectSignalSpans(no overlap) = %+v, want nil", got)
		}
	})
}

func TestSignalInlineDiff_NoColorMode(t *testing.T) {
	diffText := "@@ -1 +1,2 @@\n+// FIXME: bad\n+// TODO: note\n"
	hash := "bbbbbbb222222222222222222222222222222222"

	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
		CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
			return makeDrillReport(hash, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))

	// Main view NoColor check.
	mainView := app.View()
	if strings.Contains(mainView, "\x1b[") {
		t.Errorf("NoColor main view contains ANSI escapes: %q", mainView)
	}
	if !strings.Contains(mainView, "Signals: FIXME:1 TODO:1") {
		t.Errorf("NoColor main view missing Signals summary:\n%s", mainView)
	}
	// Focus detail and jump to signal; verify '>' cursor marker without ANSI.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(keyRune('}'))
	vp := app.detailViewport.View()
	if strings.Contains(vp, "\x1b[") {
		t.Errorf("NoColor viewport contains ANSI escapes: %q", vp)
	}
	if !strings.Contains(vp, ">+// FIXME: bad") {
		t.Errorf("NoColor viewport missing '>' prefix on active signal row:\n%s", vp)
	}

	// Drill-down NoColor check.
	deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
	for app.drill.currentNode() == nil || app.drill.currentNode().Path != "pkg/add.go" {
		_, cmd := app.Update(keyRune('j'))
		deliverLogTestCmd(app, cmd)
	}
	drillView := app.View()
	if strings.Contains(drillView, "\x1b[") {
		t.Errorf("NoColor drill view contains ANSI escapes")
	}
	if !strings.Contains(drillView, "Signals: FIXME:1 TODO:1") {
		t.Errorf("NoColor drill view missing Signals summary:\n%s", drillView)
	}
}

func TestSignalDiffHeaderSummaryLine_OmittedWhenCleanOrNonDiff(t *testing.T) {
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			if path == "pkg/clean.go" {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-// FIXME: deleted\n TODO context\n+clean line\n"}, nil
			}
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+// FIXME: added\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "// FIXME: blame"}}}, nil
		},
		LogLoader: func(_ context.Context, path string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Path: path}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

	// Clean file (only deleted/context signals) omits Signals:.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/clean.go"))
	if strings.Contains(app.View(), "Signals:") {
		t.Errorf("clean file view should omit Signals: line:\n%s", app.View())
	}

	// File with added signal shows Signals: in diff mode, omits in blame and log modes.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
	if !strings.Contains(app.View(), "Signals: FIXME:1") {
		t.Fatalf("expected Signals: FIXME:1 in diff view:\n%s", app.View())
	}
	_, bCmd := app.Update(keyRune('B'))
	deliverLogTestCmd(app, bCmd)
	if strings.Contains(app.View(), "Signals:") {
		t.Errorf("blame view should omit Signals: line")
	}
	_, lCmd := app.Update(keyRune('l'))
	deliverLogTestCmd(app, lCmd)
	if strings.Contains(app.View(), "Signals:") {
		t.Errorf("log view should omit Signals: line")
	}
}

func TestSignalDiffJump_MainAndDrill(t *testing.T) {
	diffWithSignals := strings.Join([]string{
		"diff --git a/pkg/high.go b/pkg/high.go",
		"--- a/pkg/high.go",
		"+++ b/pkg/high.go",
		"@@ -1,5 +1,7 @@",
		" line 1",       // idx 4
		"+// FIXME: s1", // idx 5 (signal)
		"-// BUG: del",  // idx 6 (deleted, skip)
		"+clean added",  // idx 7 (skip)
		"+// TODO: s2",  // idx 8 (signal)
		" context",      // idx 9 (skip)
		"+panic(s3)",    // idx 10 (signal)
	}, "\n") + "\n"

	t.Run("main diff { and } wrap forward and backward and ignore non-diff modes", func(t *testing.T) {
		app := NewAppModel(buildSignalTestReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				if path == "pkg/clean.go" {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+plain\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: diffWithSignals}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "x"}}}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.pendingLineSync = pendingLineSync{active: true, toBlame: true, newLineNo: 1}
		app.detailSearchPendingJump = true

		// Forward: 0 -> 5 -> 8 -> 10 -> wrap to 5.
		for _, want := range []int{5, 8, 10, 5} {
			_, _ = app.Update(keyRune('}'))
			if app.detailCursor != want {
				t.Fatalf("after '}' detailCursor = %d, want %d", app.detailCursor, want)
			}
			if app.pendingLineSync.active || app.detailSearchPendingJump {
				t.Errorf("jumpDiffSignal did not clear pending sync/search flags")
			}
		}
		// Backward: 5 -> wrap to 10 -> 8 -> 5.
		for _, want := range []int{10, 8, 5} {
			_, _ = app.Update(keyRune('{'))
			if app.detailCursor != want {
				t.Fatalf("after '{' detailCursor = %d, want %d", app.detailCursor, want)
			}
		}

		// In Blame view, { and } are no-ops.
		_, bCmd := app.Update(keyRune('B'))
		deliverLogTestCmd(app, bCmd)
		prevCursor := app.detailCursor
		_, _ = app.Update(keyRune('}'))
		_, _ = app.Update(keyRune('{'))
		if app.detailCursor != prevCursor {
			t.Errorf("signal jump should be no-op in Blame mode: cursor moved %d -> %d", prevCursor, app.detailCursor)
		}

		// Switch back to diff on clean file: no-op.
		_, bCmd = app.Update(keyRune('B'))
		deliverLogTestCmd(app, bCmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/clean.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(keyRune('}'))
		if app.detailCursor != 0 {
			t.Errorf("signal jump on clean file moved cursor to %d", app.detailCursor)
		}
	})

	t.Run("drill-down { and } wrap forward and backward", func(t *testing.T) {
		hash := "ccccccc333333333333333333333333333333333"
		app := NewAppModel(buildSignalTestReport(), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
				return makeDrillReport(hash, false, 1, false), nil
			},
			CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffWithSignals}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
		deliverLogTestCmd(app, app.enterCommitDrilldown(hash))

		// On dir node, jump is a no-op.
		app.jumpDrillDiffSignal(1)
		if app.drill.detailCursor != 0 {
			t.Errorf("expected no-op on drill dir node")
		}

		for app.drill.currentNode() == nil || app.drill.currentNode().Path != "pkg/add.go" {
			_, cmd := app.Update(keyRune('j'))
			deliverLogTestCmd(app, cmd)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.drill.searchPendingJump = true

		for _, want := range []int{5, 8, 10, 5} {
			_, _ = app.Update(keyRune('}'))
			if app.drill.detailCursor != want {
				t.Fatalf("drill '}' detailCursor = %d, want %d", app.drill.detailCursor, want)
			}
			if app.drill.searchPendingJump {
				t.Errorf("jumpDrillDiffSignal should clear searchPendingJump")
			}
		}
		for _, want := range []int{10, 8, 5} {
			_, _ = app.Update(keyRune('{'))
			if app.drill.detailCursor != want {
				t.Fatalf("drill '{' detailCursor = %d, want %d", app.drill.detailCursor, want)
			}
		}
	})

	t.Run("nextWrappedIndex unit cases", func(t *testing.T) {
		if _, ok := nextWrappedIndex(nil, 0, 1); ok {
			t.Errorf("empty indices should return ok=false")
		}
		if got, ok := nextWrappedIndex([]int{4}, 4, 1); !ok || got != 4 {
			t.Errorf("single forward = (%d, %v), want (4, true)", got, ok)
		}
		if got, ok := nextWrappedIndex([]int{4}, 4, -1); !ok || got != 4 {
			t.Errorf("single backward = (%d, %v), want (4, true)", got, ok)
		}
		if got, ok := nextWrappedIndex([]int{2, 7, 12}, 5, 1); !ok || got != 7 {
			t.Errorf("forward from middle = (%d, %v), want (7, true)", got, ok)
		}
		if got, ok := nextWrappedIndex([]int{2, 7, 12}, 15, 1); !ok || got != 2 {
			t.Errorf("forward wrap = (%d, %v), want (2, true)", got, ok)
		}
		if got, ok := nextWrappedIndex([]int{2, 7, 12}, 0, -1); !ok || got != 12 {
			t.Errorf("backward wrap = (%d, %v), want (12, true)", got, ok)
		}
	})
}

func TestSignalModeCycle_LazyLoadAndCache(t *testing.T) {
	t.Run("nil SignalLoader disables ! key and hides footer hint", func(t *testing.T) {
		app := NewAppModel(buildSignalTestReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		if cmd := app.cycleSignalMode(); cmd != nil {
			t.Errorf("expected nil cmd when SignalLoader is nil")
		}
		_, cmd := app.Update(keyRune('!'))
		if cmd != nil || app.signalMode != signalModeOff {
			t.Errorf("expected '!' to be no-op without SignalLoader")
		}
		if strings.Contains(app.View(), "[!] Signals") {
			t.Errorf("footer should hide [!] Signals when SignalLoader is nil")
		}
	})

	t.Run("Off -> Badge -> Only -> Off lazy load, single in-flight request, cache reuse", func(t *testing.T) {
		calls := 0
		rep := sampleSignalReport()
		app := NewAppModel(buildSignalTestReport(), Options{
			NoColor: true,
			SignalLoader: func(_ context.Context) (model.SignalReport, error) {
				calls++
				return rep, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})

		deliverLogTestCmd(app, app.Init())
		if calls != 0 || app.signalMode != signalModeOff {
			t.Fatalf("expected 0 calls and Off mode on Init, got calls=%d mode=%v", calls, app.signalMode)
		}
		if !strings.Contains(app.View(), "[!] Signals") {
			t.Errorf("Off view missing '[!] Signals' hint:\n%s", app.View())
		}

		// 1st '!': Off -> Badge, starts async load (do not run cmd yet to test in-flight state).
		_, cmd1 := app.Update(keyRune('!'))
		if app.signalMode != signalModeBadge || !app.signalLoading || cmd1 == nil {
			t.Fatalf("after 1st '!': mode=%v loading=%v cmdNil=%v", app.signalMode, app.signalLoading, cmd1 == nil)
		}
		if !strings.Contains(app.View(), "Scanning signals...") {
			t.Errorf("loading view missing 'Scanning signals...':\n%s", app.View())
		}

		// 2nd '!' while still loading: Badge -> Only, must NOT spawn duplicate load.
		_, cmd2 := app.Update(keyRune('!'))
		if app.signalMode != signalModeOnly || cmd2 != nil {
			t.Fatalf("after 2nd '!': mode=%v cmd=%v, want Only and nil cmd", app.signalMode, cmd2)
		}
		if !strings.Contains(app.View(), "[Signals: scanning...]") {
			t.Errorf("loading Only view missing '[Signals: scanning...]':\n%s", app.View())
		}

		// Move cursor onto pkg/high.go so we verify cursor preservation on load completion.
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
		deliverLogTestCmd(app, cmd1)
		if calls != 1 || !app.signalLoaded || app.signalLoading {
			t.Fatalf("after load completion: calls=%d loaded=%v loading=%v", calls, app.signalLoaded, app.signalLoading)
		}
		if app.currentNode() == nil || app.currentNode().Path != "pkg/high.go" {
			t.Errorf("cursor path not preserved after signalLoadedMsg: %v", app.currentNode())
		}

		// Only mode hides clean.go and README.md (2 hidden) and auto-expands docs/.
		gotPaths := visiblePaths(app)
		wantOnly := []string{".", "pkg/", "pkg/high.go", "pkg/warn.go", "docs/", "docs/todo.go"}
		if !reflect.DeepEqual(gotPaths, wantOnly) {
			t.Fatalf("Only mode paths = %v, want %v", gotPaths, wantOnly)
		}
		onlyView := app.View()
		if !strings.Contains(onlyView, "[Signals: only, 2 hidden]") {
			t.Errorf("Only view tree title missing hidden count:\n%s", onlyView)
		}
		if !strings.Contains(onlyView, "Signals: only (2 hidden)") {
			t.Errorf("Only view footer missing hidden count:\n%s", onlyView)
		}
		if !strings.Contains(onlyView, "[!] Signals:only") {
			t.Errorf("Only view footer missing '[!] Signals:only':\n%s", onlyView)
		}

		// 3rd '!': Only -> Off, restores full tree and removes badges.
		_, cmd3 := app.Update(keyRune('!'))
		deliverLogTestCmd(app, cmd3)
		if app.signalMode != signalModeOff {
			t.Fatalf("expected Off after 3rd '!', got %v", app.signalMode)
		}
		offView := app.View()
		if strings.Contains(offView, "[!6]") || strings.Contains(offView, "[?1]") {
			t.Errorf("Off view should not render signal badges:\n%s", offView)
		}

		// 4th '!': Off -> Badge reuses cached report (still 1 call).
		_, cmd4 := app.Update(keyRune('!'))
		deliverLogTestCmd(app, cmd4)
		if app.signalMode != signalModeBadge || calls != 1 {
			t.Fatalf("expected cached Badge mode with calls=1, got mode=%v calls=%d", app.signalMode, calls)
		}
		if !strings.Contains(app.View(), "[!] Signals:badge") || !strings.Contains(app.View(), "Signals: badge") {
			t.Errorf("Badge view missing footer indicators:\n%s", app.View())
		}
	})
}

func TestSignalTreeBadges_FilesAndDirs(t *testing.T) {
	enableTrueColor(t)

	rep := sampleSignalReport()
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: false,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	_, cmd := app.Update(keyRune('!'))
	deliverLogTestCmd(app, cmd)

	view := app.View()
	plain := stripANSI(view)
	// Root (".") -> Dirs[""] total=6 high=2 -> [!6]
	// pkg/ -> Dirs["pkg"] total=5 high=2 -> [!5]
	// pkg/high.go -> total=3 high=2 -> [!3]
	// pkg/warn.go -> total=2 warn=2 -> [?2]
	// docs/ -> Dirs["docs"] total=1 warn=1 -> [?1]
	for _, want := range []string{"[!6]", "[!5]", "[!3]", "[?2]", "[?1]"} {
		if !strings.Contains(plain, want) {
			t.Errorf("tree missing badge %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(view, "48;5;160m[!3]") {
		t.Errorf("high signal badge [!3] missing white-on-red ANSI")
	}
	if !strings.Contains(view, "48;5;172m[?2]") {
		t.Errorf("warn signal badge [?2] missing white-on-amber ANSI")
	}
	// Clean file and README.md have no badges.
	for _, line := range strings.Split(plain, "\n") {
		if (strings.Contains(line, "clean.go") || strings.Contains(line, "README.md")) &&
			(strings.Contains(line, "[!") || strings.Contains(line, "[?")) {
			t.Errorf("clean node unexpectedly shows signal badge: %q", line)
		}
	}
}

func TestSignalEscUnwinding(t *testing.T) {
	rep := sampleSignalReport()
	risk := model.RiskReport{
		Authors: []model.AuthorSummary{
			{Key: "alice@example.com", Name: "Alice", TouchedFiles: map[string]struct{}{"pkg/high.go": {}, "pkg/warn.go": {}}},
		},
	}
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return rep, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return risk, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	app.signalLoaded = true
	app.signalReport = &rep
	app.signalMode = signalModeOnly
	app.riskLoaded = true
	app.riskReport = &risk
	app.filterQuery = "pkg"
	app.filterInput.SetValue("pkg")
	app.authorFilterKey = "alice@example.com"
	app.authorFilterName = "Alice"
	app.threshold = thresholdLines10
	app.rebuildVisibleNodes()

	// 1st Esc clears filterQuery.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.filterQuery != "" || app.authorFilterKey == "" || app.threshold == thresholdOff || app.signalMode != signalModeOnly {
		t.Fatalf("after 1st Esc: filter=%q author=%q thresh=%v sig=%v", app.filterQuery, app.authorFilterKey, app.threshold, app.signalMode)
	}
	// 2nd Esc clears authorFilterKey.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.authorFilterKey != "" || app.threshold == thresholdOff || app.signalMode != signalModeOnly {
		t.Fatalf("after 2nd Esc: author=%q thresh=%v sig=%v", app.authorFilterKey, app.threshold, app.signalMode)
	}
	// 3rd Esc clears threshold.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.threshold != thresholdOff || app.signalMode != signalModeOnly {
		t.Fatalf("after 3rd Esc: thresh=%v sig=%v", app.threshold, app.signalMode)
	}
	// 4th Esc steps signalOnly -> signalModeBadge (NOT Off).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.signalMode != signalModeBadge {
		t.Fatalf("after 4th Esc: signalMode = %v, want signalModeBadge", app.signalMode)
	}
	// 5th Esc leaves signalModeBadge intact.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.signalMode != signalModeBadge {
		t.Fatalf("after 5th Esc: signalMode = %v, want signalModeBadge", app.signalMode)
	}
}

func TestSignalLoaded_CanceledNotCached(t *testing.T) {
	for _, cancelErr := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(cancelErr.Error(), func(t *testing.T) {
			calls := 0
			app := NewAppModel(buildSignalTestReport(), Options{
				NoColor: true,
				SignalLoader: func(_ context.Context) (model.SignalReport, error) {
					calls++
					if calls == 1 {
						return model.SignalReport{}, cancelErr
					}
					return sampleSignalReport(), nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

			_, cmd1 := app.Update(keyRune('!'))
			deliverLogTestCmd(app, cmd1)
			if calls != 1 || app.signalLoaded || app.signalLoading || app.signalReport != nil || app.signalErr != nil {
				t.Fatalf("canceled load should not cache: calls=%d loaded=%v loading=%v rep=%v err=%v",
					calls, app.signalLoaded, app.signalLoading, app.signalReport, app.signalErr)
			}

			// Next '!' switches Badge -> Only and starts reload because canceled load was not cached.
			_, cmd2 := app.Update(keyRune('!'))
			if cmd2 == nil || !app.signalLoading {
				t.Fatalf("expected reload command on switching to Only while uncached: cmdNil=%v loading=%v", cmd2 == nil, app.signalLoading)
			}
			deliverLogTestCmd(app, cmd2)
			if calls != 2 || !app.signalLoaded || app.signalReport == nil {
				t.Fatalf("expected retry load to succeed and cache: calls=%d loaded=%v", calls, app.signalLoaded)
			}
		})
	}
}

func TestSignalLoaded_ErrorState(t *testing.T) {
	calls := 0
	sentinel := errors.New("git diff failed")
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			calls++
			return model.SignalReport{}, sentinel
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

	_, cmd := app.Update(keyRune('!'))
	deliverLogTestCmd(app, cmd)
	if !app.signalLoaded || app.signalErr == nil || app.signalReport != nil {
		t.Fatalf("expected cached error state: loaded=%v err=%v rep=%v", app.signalLoaded, app.signalErr, app.signalReport)
	}
	if !strings.Contains(app.View(), "Signals: error") {
		t.Errorf("Badge error view missing 'Signals: error':\n%s", app.View())
	}

	// Switch to Only mode: shows [Signals: error] and keeps all nodes visible.
	_, cmd2 := app.Update(keyRune('!'))
	if cmd2 != nil || calls != 1 {
		t.Fatalf("expected error state cached without retry: calls=%d cmd=%v", calls, cmd2)
	}
	if !strings.Contains(app.View(), "[Signals: error]") {
		t.Errorf("Only error view missing '[Signals: error]':\n%s", app.View())
	}
	if len(app.visibleNodes) == 0 {
		t.Errorf("Only mode with error should keep files visible")
	}

	// Off -> Badge still does not retry cached error.
	_, _ = app.Update(keyRune('!'))
	_, cmd3 := app.Update(keyRune('!'))
	if cmd3 != nil || calls != 1 {
		t.Errorf("expected cached error not retried on Off->Badge: calls=%d cmd=%v", calls, cmd3)
	}
}

func TestSignalOnly_EmptyReport(t *testing.T) {
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return model.SignalReport{
				Files: map[string]model.SignalCounts{},
				Dirs:  map[string]model.SignalCounts{},
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	_, cmd := app.Update(keyRune('!')) // Badge
	_, _ = app.Update(keyRune('!'))    // Only
	deliverLogTestCmd(app, cmd)

	if len(app.visibleNodes) != 0 {
		t.Fatalf("expected 0 visible nodes for empty signal report, got %d", len(app.visibleNodes))
	}
	view := app.View()
	if !strings.Contains(view, "(No added signal keywords found)") {
		t.Errorf("missing empty signal state message:\n%s", view)
	}
	if !strings.Contains(view, "Press [!] to cycle or [Esc] to show all") {
		t.Errorf("missing empty signal hint:\n%s", view)
	}

	// Esc steps Only -> Badge and restores all nodes.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.signalMode != signalModeBadge || len(app.visibleNodes) == 0 {
		t.Errorf("Esc should restore tree in Badge mode: mode=%v visible=%d", app.signalMode, len(app.visibleNodes))
	}
}

func TestSignalOnly_CombinedWithFilterAndThreshold(t *testing.T) {
	rep := sampleSignalReport()
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return rep, nil
		},
	})
	app.signalLoaded = true
	app.signalReport = &rep
	app.signalMode = signalModeOnly
	app.filterQuery = "pkg" // matches pkg/high.go (25L, sig), pkg/warn.go (18L, sig), pkg/clean.go (12L, no sig)
	app.threshold = thresholdLines10
	app.rebuildVisibleNodes()

	want := []string{".", "pkg/", "pkg/high.go", "pkg/warn.go"}
	if got := visiblePaths(app); !reflect.DeepEqual(got, want) {
		t.Errorf("combined filter paths = %v, want %v", got, want)
	}
	// Only pkg/clean.go passed base filter (pkg + >=10L) and failed signal filter.
	if app.signalHiddenFiles != 1 {
		t.Errorf("signalHiddenFiles = %d, want 1", app.signalHiddenFiles)
	}
}

func TestSignalFooterHintsAndHelpModal(t *testing.T) {
	hash := "ddddddd444444444444444444444444444444444"
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+// TODO: x\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "x"}}}, nil
		},
		LogLoader: func(_ context.Context, path string, _ bool, _ bool) (model.PathLog, error) {
			return model.PathLog{Path: path}, nil
		},
		CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
			return makeDrillReport(hash, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+// TODO: y\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Diff view shows [{/}] Signal even when SignalLoader is nil.
	if !strings.Contains(app.View(), "[{/}] Signal") {
		t.Errorf("main diff footer missing '[{/}] Signal':\n%s", app.View())
	}
	// Blame view omits [{/}] Signal.
	_, bCmd := app.Update(keyRune('B'))
	deliverLogTestCmd(app, bCmd)
	if strings.Contains(app.View(), "[{/}] Signal") {
		t.Errorf("blame footer should not show '[{/}] Signal'")
	}
	// Log view omits [{/}] Signal.
	_, lCmd := app.Update(keyRune('l'))
	deliverLogTestCmd(app, lCmd)
	if strings.Contains(app.View(), "[{/}] Signal") {
		t.Errorf("log footer should not show '[{/}] Signal'")
	}

	// Commit drill-down file diff footer shows [{/}] Signal; dir footer omits it.
	deliverLogTestCmd(app, app.enterCommitDrilldown(hash))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if strings.Contains(app.View(), "[{/}] Signal") {
		t.Errorf("drill dir footer should not show '[{/}] Signal'")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	for app.drill.currentNode() == nil || app.drill.currentNode().Path != "pkg/add.go" {
		_, cmd := app.Update(keyRune('j'))
		deliverLogTestCmd(app, cmd)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !strings.Contains(app.View(), "[{/}] Signal") {
		t.Errorf("drill file diff footer missing '[{/}] Signal':\n%s", app.View())
	}

	// Help modal Keybindings page documents signal keys and all 7 keywords.
	app.exitCommitDrilldown()
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 70})
	_, _ = app.Update(keyRune('?'))
	helpView := app.View()
	for _, want := range []string{
		"{, }",
		"Off → Badge → Only",
		"FIXME", "HACK", "XXX", "BUG", "TEMP", "panic(", "TODO",
	} {
		if !strings.Contains(helpView, want) {
			t.Errorf("help modal missing %q:\n%s", want, helpView)
		}
	}
}

func TestBuildSignalLineData(t *testing.T) {
	lines := []string{
		"diff --git a/a.go b/a.go",
		"@@ -1 +1,2 @@",
		"-// FIXME: deleted",
		" // TODO: context",
		"+// FIXME: one TODO: two",
		"+plain",
	}
	kinds := []diffLineKind{
		diffLineFileHeader,
		diffLineHunkHeader,
		diffLineDeleted,
		diffLineContext,
		diffLineAdded,
		diffLineAdded,
	}
	perLine, total := buildSignalLineData(lines, kinds)
	if len(perLine) != len(lines) {
		t.Fatalf("perLine len = %d, want %d", len(perLine), len(lines))
	}
	for _, idx := range []int{0, 1, 2, 3, 5} {
		if len(perLine[idx]) != 0 {
			t.Errorf("expected no spans at line %d, got %+v", idx, perLine[idx])
		}
	}
	if len(perLine[4]) != 2 {
		t.Fatalf("expected 2 spans at line 4, got %+v", perLine[4])
	}
	wantTotal := model.SignalCounts{High: 1, Warn: 1, Total: 2, FIXME: 1, TODO: 1}
	if total != wantTotal {
		t.Errorf("total = %+v, want %+v", total, wantTotal)
	}
}

func TestSignals_StaleHeaderClearedDuringAsyncLoadAndToggle(t *testing.T) {
	sigDiff := "@@ -1 +1,2 @@\n+// FIXME: bug\n+// TODO: note\n"
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: sigDiff}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
	if app.activeDiffSignals.Total != 2 {
		t.Fatalf("expected activeDiffSignals.Total == 2 on pkg/high.go, got %+v", app.activeDiffSignals)
	}

	// Move to uncached pkg/warn.go without running its returned loader cmd yet.
	_ = moveToFilePath(t, app, "pkg/warn.go")
	if app.activeDiffSignals.Total != 0 {
		t.Fatalf("expected activeDiffSignals reset during loading pkg/warn.go, got %+v", app.activeDiffSignals)
	}
	if strings.Contains(app.View(), "Signals:") {
		t.Fatalf("expected no stale Signals: header while loading pkg/warn.go:\n%s", app.View())
	}

	// Return to pkg/high.go and press 'w' to trigger uncached ignore-ws diff load.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
	if app.activeDiffSignals.Total != 2 {
		t.Fatalf("expected activeDiffSignals.Total == 2 after returning to pkg/high.go, got %+v", app.activeDiffSignals)
	}
	_ = app.toggleIgnoreWhitespace()
	if app.activeDiffSignals.Total != 0 {
		t.Fatalf("expected activeDiffSignals reset during uncached ignore-ws load, got %+v", app.activeDiffSignals)
	}
}

func TestSignals_HandleSignalLoadedDeferredInDrilldownAndCommitList(t *testing.T) {
	diffCalls := 0
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			diffCalls++
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+plain\n"}, nil
		},
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return model.SignalReport{}, nil
		},
		CommitFilesLoader: func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			return makeDrillReport(hash, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+ok\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Prime pkg/high.go so activeDiffPath is pkg/high.go.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/high.go"))
	baseDiffCalls := diffCalls

	// Switch to Only mode (defer signalLoadedMsg until drill-down is active).
	app.signalMode = signalModeOnly
	app.signalLoading = true
	deliverLogTestCmd(app, app.enterCommitDrilldown("abc1234"))
	beforeSignal := diffCalls

	cmd := app.handleSignalLoaded(signalLoadedMsg{
		report: model.SignalReport{
			Files: map[string]model.SignalCounts{
				"pkg/warn.go": {Warn: 1, Total: 1, TODO: 1},
			},
			Dirs: map[string]model.SignalCounts{
				"":    {Warn: 1, Total: 1, TODO: 1},
				"pkg": {Warn: 1, Total: 1, TODO: 1},
			},
		},
	})
	if cmd != nil {
		t.Fatalf("expected nil cmd when signalLoadedMsg arrives during drill-down")
	}
	if diffCalls != beforeSignal {
		t.Fatalf("expected no main-view diff load during drill-down (calls %d -> %d)", beforeSignal, diffCalls)
	}

	// Exiting drill-down when cursor shifted to pkg/warn.go should trigger onSelectionChanged and load pkg/warn.go.
	exitCmd := app.exitCommitDrilldownCmd()
	if exitCmd == nil {
		t.Fatalf("expected exitCommitDrilldownCmd to load newly selected pkg/warn.go")
	}
	deliverLogTestCmd(app, exitCmd)
	if app.activeDiffPath != "pkg/warn.go" || diffCalls <= baseDiffCalls {
		t.Errorf("expected pkg/warn.go loaded after exit, activeDiffPath=%q diffCalls=%d (base=%d)", app.activeDiffPath, diffCalls, baseDiffCalls)
	}

	// Same guard when leftMode is leftPaneCommits.
	app.leftMode = leftPaneCommits
	app.signalLoading = true
	beforeCommitList := diffCalls
	cmd2 := app.handleSignalLoaded(signalLoadedMsg{
		report: model.SignalReport{
			Files: map[string]model.SignalCounts{"pkg/high.go": {High: 1, Total: 1, FIXME: 1}},
			Dirs:  map[string]model.SignalCounts{"": {High: 1, Total: 1, FIXME: 1}, "pkg": {High: 1, Total: 1, FIXME: 1}},
		},
	})
	if cmd2 != nil || diffCalls != beforeCommitList {
		t.Errorf("expected nil cmd and no diff load in Commit List mode (cmd=%v calls %d -> %d)", cmd2 != nil, beforeCommitList, diffCalls)
	}
}

func TestSignals_EmptyStateWordingWithCombinedFilter(t *testing.T) {
	rep := model.SignalReport{
		Files: map[string]model.SignalCounts{"pkg/high.go": {Warn: 1, Total: 1, TODO: 1}},
		Dirs:  map[string]model.SignalCounts{"": {Warn: 1, Total: 1, TODO: 1}, "pkg": {Warn: 1, Total: 1, TODO: 1}},
	}
	app := NewAppModel(buildSignalTestReport(), Options{
		NoColor: true,
		SignalLoader: func(_ context.Context) (model.SignalReport, error) {
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	app.signalMode = signalModeOnly
	app.signalLoaded = true
	app.signalReport = &rep
	app.filterQuery = "nonexistent"
	app.rebuildVisibleNodes()
	view := app.View()
	if !strings.Contains(view, "(No matching files have added signal keywords)") {
		t.Errorf("expected combined-filter empty state wording, got:\n%s", view)
	}
}
