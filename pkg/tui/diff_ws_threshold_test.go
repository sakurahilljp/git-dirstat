package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func buildThresholdTestReport() *model.TreeReport {
	// Total changes: 1000 lines (plus 1 binary file with 0 lines).
	// big.go:     500 (50.0%) -> passes >=1%, >=5%, >=10L, >=50L
	// mid.go:      50 ( 5.0%) -> passes >=1%, >=5%, >=10L, >=50L (exact boundary)
	// ten.go:      10 ( 1.0%) -> passes >=1%, >=10L (exact boundary); fails >=5%, >=50L
	// small.go:     9 ( 0.9%) -> fails all thresholds
	// tiny.go:      1 ( 0.1%) -> fails all thresholds
	// img.png:      0 ( 0.0%, binary) -> fails all thresholds
	// docs/a.md:  430 (43.0%) -> passes all thresholds
	big := &model.TreeNode{Name: "big.go", Path: "pkg/big.go", Added: 400, Deleted: 100, Net: 300, Files: 1, Percent: 50.0, Depth: 2}
	mid := &model.TreeNode{Name: "mid.go", Path: "pkg/mid.go", Added: 30, Deleted: 20, Net: 10, Files: 1, Percent: 5.0, Depth: 2}
	ten := &model.TreeNode{Name: "ten.go", Path: "pkg/ten.go", Added: 6, Deleted: 4, Net: 2, Files: 1, Percent: 1.0, Depth: 2}
	small := &model.TreeNode{Name: "small.go", Path: "pkg/small.go", Added: 5, Deleted: 4, Net: 1, Files: 1, Percent: 0.9, Depth: 2}
	tiny := &model.TreeNode{Name: "tiny.go", Path: "pkg/tiny.go", Added: 1, Deleted: 0, Net: 1, Files: 1, Percent: 0.1, Depth: 2}
	img := &model.TreeNode{Name: "img.png", Path: "pkg/img.png", Added: 0, Deleted: 0, Net: 0, Files: 1, Percent: 0.0, Depth: 2, IsBinary: true}

	pkgDir := &model.TreeNode{
		Name:     "pkg/",
		Path:     "pkg/",
		IsDir:    true,
		Depth:    1,
		Expanded: true,
		Files:    6,
		Added:    442,
		Deleted:  128,
		Net:      314,
		Percent:  57.0,
		Children: []*model.TreeNode{big, mid, ten, small, tiny, img},
	}

	docFile := &model.TreeNode{Name: "guide.md", Path: "docs/guide.md", Added: 430, Deleted: 0, Net: 430, Files: 1, Percent: 43.0, Depth: 2}
	docsDir := &model.TreeNode{
		Name:     "docs/",
		Path:     "docs/",
		IsDir:    true,
		Depth:    1,
		Expanded: false, // intentionally collapsed to verify t does not auto-expand
		Files:    1,
		Added:    430,
		Deleted:  0,
		Net:      430,
		Percent:  43.0,
		Children: []*model.TreeNode{docFile},
	}

	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Depth:    0,
		Expanded: true,
		Files:    7,
		Added:    872,
		Deleted:  128,
		Net:      744,
		Percent:  100.0,
		Children: []*model.TreeNode{pkgDir, docsDir},
	}

	return &model.TreeReport{
		Target: ".",
		Summary: model.Summary{
			TotalFiles:   7,
			TotalAdded:   872,
			TotalDeleted: 128,
			Net:          744,
		},
		Root: root,
	}
}

func buildSimpleFileReport(path string) *model.TreeReport {
	f := &model.TreeNode{Name: path, Path: path, Added: 3, Deleted: 1, Net: 2, Files: 1, Percent: 100.0, Depth: 1}
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Depth:    0,
		Expanded: true,
		Files:    1,
		Added:    3,
		Deleted:  1,
		Net:      2,
		Percent:  100.0,
		Children: []*model.TreeNode{f},
	}
	return &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: 1, TotalAdded: 3, TotalDeleted: 1, Net: 2},
		Root:    root,
	}
}

func visiblePaths(m *AppModel) []string {
	out := make([]string, len(m.visibleNodes))
	for i, fn := range m.visibleNodes {
		out[i] = fn.node.Path
	}
	return out
}

func TestIgnoreWhitespace_ToggleCacheAndFocus(t *testing.T) {
	normalCalls := 0
	ignCalls := 0
	normalPatch := model.FilePatch{
		Path: "a.go",
		Diff: "--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n-\tx := 1\n+    x := 1\n-y := 2\n+y := 3\n",
	}
	ignPatch := model.FilePatch{
		Path: "a.go",
		Diff: "--- a/a.go\n+++ b/a.go\n@@ -2,1 +2,1 @@\n-y := 2\n+y := 3\n",
	}

	app := NewAppModel(buildSimpleFileReport("a.go"), Options{
		NoColor: true,
		DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
			if ignoreWhitespace {
				ignCalls++
				return ignPatch, nil
			}
			normalCalls++
			return normalPatch, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Move from root to a.go and deliver initial normal diff.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cmd != nil {
		_, _ = app.Update(cmd())
	}
	if normalCalls != 1 || ignCalls != 0 {
		t.Fatalf("unexpected initial calls: normal=%d ign=%d", normalCalls, ignCalls)
	}

	// Toggle w from Tree focus -> loads ignore-ws patch.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if !app.ignoreWhitespace {
		t.Fatalf("expected ignoreWhitespace=true after w")
	}
	if cmd == nil {
		t.Fatalf("expected async load command for ignore-ws diff")
	}
	_, _ = app.Update(cmd())
	if ignCalls != 1 {
		t.Fatalf("expected ignCalls=1, got %d", ignCalls)
	}

	view := app.View()
	if !strings.Contains(view, "Details / Diff [ignore-ws]") {
		t.Errorf("expected header to include [ignore-ws]:\n%s", view)
	}
	if strings.Contains(view, "x := 1") || !strings.Contains(view, "y := 3") {
		t.Errorf("expected ignore-ws diff body to hide whitespace line and show logic line:\n%s", view)
	}

	// Switch focus to Detail and verify footer hint shows [w] IgnoreWS:on.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if f := app.renderFooter(); !strings.Contains(f, "[w] IgnoreWS:on") {
		t.Errorf("expected footer to contain [w] IgnoreWS:on, got %q", f)
	}

	// Toggle w back off from Detail focus -> hits cache immediately (no reload).
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if cmd != nil {
		t.Fatalf("expected cached toggle-off to return nil cmd")
	}
	if app.ignoreWhitespace {
		t.Fatalf("expected ignoreWhitespace=false")
	}
	if normalCalls != 1 || ignCalls != 1 {
		t.Errorf("expected cache hit without extra loads: normal=%d ign=%d", normalCalls, ignCalls)
	}
	if f := app.renderFooter(); !strings.Contains(f, "[w] IgnoreWS") || strings.Contains(f, "IgnoreWS:on") {
		t.Errorf("expected footer to contain [w] IgnoreWS, got %q", f)
	}

	// Toggle w on again -> hits ignore-ws cache immediately (no reload).
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if cmd != nil {
		t.Fatalf("expected cached ignore-ws toggle to return nil cmd")
	}
	if ignCalls != 1 {
		t.Errorf("expected ignCalls to remain 1 on cache hit, got %d", ignCalls)
	}
}

func TestIgnoreWhitespace_StaleAsyncResponseIgnored(t *testing.T) {
	app := NewAppModel(buildSimpleFileReport("a.go"), Options{
		NoColor: true,
		DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
			if ignoreWhitespace {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+ignorews\n"}, nil
			}
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+normal\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Select a.go (seq 1, normal).
	_, cmd1 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	msgNormal := cmd1()
	// Immediately toggle w before normal resolves (seq 2, ignoreWS).
	_, cmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	msgIgn := cmd2()

	// Deliver ignoreWS first, then stale normal.
	_, _ = app.Update(msgIgn)
	_, _ = app.Update(msgNormal)

	if !strings.Contains(app.detailViewport.View(), "+ignorews") {
		t.Errorf("stale normal response overwrote ignore-ws view:\n%s", app.detailViewport.View())
	}
	if _, ok := app.diffCache["a.go"]; !ok {
		t.Errorf("expected stale normal response to still populate diffCache")
	}
}

func TestIgnoreWhitespace_DisabledStatesAndSearchSync(t *testing.T) {
	// 1. Nil DiffLoader: w is a no-op and footer omits [w] IgnoreWS.
	appNil := NewAppModel(buildSimpleFileReport("a.go"), Options{
		NoColor: true,
	})
	_, _ = appNil.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_, cmd := appNil.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cmd != nil {
		_, _ = appNil.Update(cmd())
	}
	_, _ = appNil.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = appNil.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if appNil.ignoreWhitespace {
		t.Errorf("expected w to be no-op when DiffLoader is nil")
	}
	if strings.Contains(appNil.renderFooter(), "IgnoreWS") {
		t.Errorf("expected footer to omit IgnoreWS when loader nil: %q", appNil.renderFooter())
	}

	// 2. Directory, Blame, and Log modes ignore w.
	appModes := NewAppModel(buildSimpleFileReport("a.go"), Options{
		NoColor: true,
		DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
			if ignoreWhitespace {
				return model.FilePatch{Path: path, Diff: "@@ -2,1 +2,1 @@\n-keep\n+target-hit\n"}, nil
			}
			return model.FilePatch{Path: path, Diff: "@@ -1,2 +1,2 @@\n-alpha\n+alpha\n-keep\n+target-hit\n"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "keep"}, {LineNo: 2, Text: "target-hit"}}}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Entries: []model.LogEntry{{Hash: "abcdef1234567", ShortHash: "abcdef1", Subject: "init"}}}, nil
		},
	})
	_, _ = appModes.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Root directory selected: w ignored.
	_, _ = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if appModes.ignoreWhitespace {
		t.Errorf("expected w ignored on directory node")
	}
	// Move to file a.go.
	_, cmd = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = appModes.Update(cmd())
	// Blame mode: w ignored.
	_, cmd = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if cmd != nil {
		_, _ = appModes.Update(cmd())
	}
	_, _ = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if appModes.ignoreWhitespace {
		t.Errorf("expected w ignored in Blame mode")
	}
	// Log mode: w ignored.
	_, cmd = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if cmd != nil {
		_, _ = appModes.Update(cmd())
	}
	_, _ = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if appModes.ignoreWhitespace {
		t.Errorf("expected w ignored in Log mode")
	}
	// Exit Log -> Diff, start search for "target-hit", toggle w -> jumps to match in ignore-ws patch.
	_, _ = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	_, _ = appModes.Update(tea.KeyMsg{Type: tea.KeyTab})
	appModes.detailSearchQuery = "target-hit"
	_, cmd = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if cmd != nil {
		_, _ = appModes.Update(cmd())
	}
	if !appModes.ignoreWhitespace || len(appModes.detailSearchMatches) != 1 || appModes.detailCursor != appModes.detailSearchMatches[0] {
		t.Errorf("expected search jump after w toggle: ws=%v matches=%v cursor=%d", appModes.ignoreWhitespace, appModes.detailSearchMatches, appModes.detailCursor)
	}
	// Toggle to Blame+Date from ignore-ws Diff preserves line sync cleanly.
	_, cmd = appModes.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if cmd != nil {
		_, _ = appModes.Update(cmd())
	}
	if !appModes.showBlame {
		t.Errorf("expected b to switch to Blame+Date from ignore-ws Diff")
	}
}

func TestIgnoreWhitespace_CommitDrilldownInheritanceAndRestore(t *testing.T) {
	hash := "1234567890abcdef1234567890abcdef12345678"
	root := &model.TreeNode{
		Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 2, Deleted: 1,
		Children: []*model.TreeNode{
			{Name: "x.go", Path: "x.go", Depth: 1, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
		},
	}
	app := NewAppModel(buildSimpleFileReport("a.go"), Options{
		NoColor: true,
		DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
			if ignoreWhitespace {
				return model.FilePatch{Path: path, Diff: "", Message: "No non-whitespace changes"}, nil
			}
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
		},
		CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
			return model.CommitFilesReport{
				Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "drill commit"},
				Tree:   &model.TreeReport{Target: ".", Root: cloneTreeNode(root)},
			}, nil
		},
		CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
			if ignoreWhitespace {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+logic-only\n"}, nil
			}
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+ws-and-logic\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	_, _ = app.Update(cmd())
	// Turn on ignoreWhitespace in main view.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	_, _ = app.Update(cmd())
	if !app.ignoreWhitespace {
		t.Fatalf("expected main ignoreWhitespace=true")
	}

	// Enter commit drill-down -> inherits ignoreWhitespace=true.
	cmd = app.enterCommitDrilldown(hash)
	if cmd != nil {
		_, _ = app.Update(cmd())
	}
	if app.drill == nil || !app.drill.ignoreWhitespace {
		t.Fatalf("expected drill-down to inherit ignoreWhitespace=true")
	}
	// Move to x.go in drill-down -> loads ignore-ws patch.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if cmd != nil {
		_, _ = app.Update(cmd())
	}
	view := app.View()
	if !strings.Contains(view, "Commit / Diff [ignore-ws]") || !strings.Contains(view, "+logic-only") {
		t.Errorf("expected drill ignore-ws diff view, got:\n%s", view)
	}
	// Focus drill detail and toggle w OFF independently.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if f := app.renderDrillFooter(); !strings.Contains(f, "[w] IgnoreWS:on") {
		t.Errorf("expected drill footer [w] IgnoreWS:on, got %q", f)
	}
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	if cmd != nil {
		_, _ = app.Update(cmd())
	}
	if app.drill.ignoreWhitespace || !strings.Contains(app.View(), "+ws-and-logic") {
		t.Errorf("expected drill toggle off to show normal commit patch")
	}
	// Exit drill-down via Backspace -> main view retains ignoreWhitespace=true.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if app.drill != nil || !app.ignoreWhitespace {
		t.Errorf("expected main ignoreWhitespace=true restored after drill exit")
	}
}

func TestThresholdFilter_FullCycleBoundariesAndPreservation(t *testing.T) {
	rep := buildThresholdTestReport()
	app := NewAppModel(rep, Options{NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	// Stage 0: Off -> pkg/ (expanded) has 6 files, docs/ is collapsed.
	if app.threshold != thresholdOff || app.thresholdHiddenFiles != 0 {
		t.Fatalf("expected initial threshold Off, got %v hidden=%d", app.threshold, app.thresholdHiddenFiles)
	}

	// Move cursor to pkg/mid.go (50L / 5% -> survives every threshold!).
	for i, fn := range app.visibleNodes {
		if fn.node.Path == "pkg/mid.go" {
			app.cursor = i
			break
		}
	}

	// Stage 1: >=1% -> big(50%), mid(5%), ten(1%), docs/guide(43%) pass; small(0.9%), tiny(0.1%), img(0%) hidden (3).
	// docs/ MUST remain collapsed!
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if app.threshold != thresholdPct1 || app.thresholdHiddenFiles != 3 {
		t.Fatalf("stage >=1%%: got mode=%v hidden=%d, want 3", app.threshold, app.thresholdHiddenFiles)
	}
	paths := strings.Join(visiblePaths(app), ",")
	for _, want := range []string{"pkg/big.go", "pkg/mid.go", "pkg/ten.go", "docs/"} {
		if !strings.Contains(paths, want) {
			t.Errorf(">=1%% missing %s in %s", want, paths)
		}
	}
	for _, forbid := range []string{"pkg/small.go", "pkg/tiny.go", "pkg/img.png", "docs/guide.md"} {
		if strings.Contains(paths, forbid) {
			t.Errorf(">=1%% unexpectedly contains %s in %s", forbid, paths)
		}
	}
	if got := app.currentNode(); got == nil || got.Path != "pkg/mid.go" {
		t.Errorf("expected cursor preserved on pkg/mid.go, got %v", got)
	}
	treeView := app.View()
	if !strings.Contains(treeView, "[>=1%: 3 hidden]") || !strings.Contains(treeView, "Min: >=1% (3 hidden)") {
		t.Errorf("expected threshold title and footer indicators:\n%s", treeView)
	}

	// Stage 2: >=5% -> big, mid, docs/guide pass; ten, small, tiny, img hidden (4).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if app.threshold != thresholdPct5 || app.thresholdHiddenFiles != 4 {
		t.Fatalf("stage >=5%%: got mode=%v hidden=%d, want 4", app.threshold, app.thresholdHiddenFiles)
	}
	paths = strings.Join(visiblePaths(app), ",")
	if strings.Contains(paths, "pkg/ten.go") || !strings.Contains(paths, "pkg/mid.go") {
		t.Errorf(">=5%% boundary mismatch: %s", paths)
	}

	// Stage 3: >=10L -> big, mid, ten, docs/guide pass; small(9), tiny(1), img(0) hidden (3).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if app.threshold != thresholdLines10 || app.thresholdHiddenFiles != 3 {
		t.Fatalf("stage >=10L: got mode=%v hidden=%d, want 3", app.threshold, app.thresholdHiddenFiles)
	}
	paths = strings.Join(visiblePaths(app), ",")
	if !strings.Contains(paths, "pkg/ten.go") || strings.Contains(paths, "pkg/small.go") {
		t.Errorf(">=10L boundary mismatch: %s", paths)
	}

	// Stage 4: >=50L -> big(500), mid(50), docs/guide(430) pass; ten, small, tiny, img hidden (4).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if app.threshold != thresholdLines50 || app.thresholdHiddenFiles != 4 {
		t.Fatalf("stage >=50L: got mode=%v hidden=%d, want 4", app.threshold, app.thresholdHiddenFiles)
	}
	paths = strings.Join(visiblePaths(app), ",")
	if !strings.Contains(paths, "pkg/mid.go") || strings.Contains(paths, "pkg/ten.go") {
		t.Errorf(">=50L boundary mismatch: %s", paths)
	}

	// Stage 5: Off -> all restored, cursor still on pkg/mid.go.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if app.threshold != thresholdOff || app.thresholdHiddenFiles != 0 {
		t.Fatalf("expected Off after 5th t press, got %v hidden=%d", app.threshold, app.thresholdHiddenFiles)
	}
	if got := app.currentNode(); got == nil || got.Path != "pkg/mid.go" {
		t.Errorf("expected cursor preserved on pkg/mid.go after Off, got %v", got)
	}
}

func TestThresholdFilter_CompositionEmptyStateAndThreeStageEsc(t *testing.T) {
	rep := buildThresholdTestReport()
	app := NewAppModel(rep, Options{NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Attach risk report with author Alice touching pkg/small.go and pkg/mid.go.
	app.riskReport = &model.RiskReport{
		Authors: []model.AuthorSummary{
			{
				Key:  "alice@example.com",
				Name: "Alice",
				TouchedFiles: map[string]struct{}{
					"pkg/small.go": {},
					"pkg/mid.go":   {},
				},
			},
		},
	}

	// Apply author filter (Alice), path filter ("small"), and threshold >=10L -> 0 files match!
	app.authorFilterKey = "alice@example.com"
	app.authorFilterName = "Alice"
	app.filterQuery = "small"
	app.filterInput.SetValue("small")
	app.threshold = thresholdLines10
	app.rebuildVisibleNodes()

	if len(app.visibleNodes) != 0 || app.thresholdHiddenFiles != 1 {
		t.Fatalf("expected 0 visible nodes and 1 hidden file, got visible=%d hidden=%d", len(app.visibleNodes), app.thresholdHiddenFiles)
	}
	if !strings.Contains(app.View(), "No matching files meet threshold >=10L") {
		t.Errorf("expected empty threshold guidance message:\n%s", app.View())
	}

	// Esc 1: clears path filter; author + threshold remain (only pkg/mid.go survives).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.filterQuery != "" || app.authorFilterKey == "" || app.threshold != thresholdLines10 {
		t.Fatalf("Esc 1 failed: q=%q author=%q thr=%v", app.filterQuery, app.authorFilterKey, app.threshold)
	}
	if app.thresholdHiddenFiles != 1 {
		t.Errorf("expected 1 Alice file (small.go) hidden by >=10L, got %d", app.thresholdHiddenFiles)
	}

	// Esc 2: clears author filter; threshold remains.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.authorFilterKey != "" || app.threshold != thresholdLines10 {
		t.Fatalf("Esc 2 failed: author=%q thr=%v", app.authorFilterKey, app.threshold)
	}

	// Esc 3: clears threshold filter.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.threshold != thresholdOff || app.thresholdHiddenFiles != 0 {
		t.Fatalf("Esc 3 failed: thr=%v hidden=%d", app.threshold, app.thresholdHiddenFiles)
	}
}

func TestThresholdFilter_ZeroTotalChangesAndEmptyMessage(t *testing.T) {
	bin := &model.TreeNode{Name: "only.bin", Path: "only.bin", IsBinary: true, Depth: 1, Files: 1}
	rep := &model.TreeReport{
		Target:  ".",
		Summary: model.Summary{TotalFiles: 1, TotalAdded: 0, TotalDeleted: 0, Net: 0},
		Root:    &model.TreeNode{Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Children: []*model.TreeNode{bin}},
	}
	app := NewAppModel(rep, Options{NoColor: true})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}}) // >=1%
	if len(app.visibleNodes) != 0 || app.thresholdHiddenFiles != 1 {
		t.Fatalf("expected binary file hidden safely when totalChanges==0: visible=%d hidden=%d", len(app.visibleNodes), app.thresholdHiddenFiles)
	}
	view := app.View()
	for _, want := range []string{"No files meet threshold >=1%", "[t] to cycle", "[Esc] to clear"} {
		if !strings.Contains(view, want) {
			t.Errorf("expected empty-state threshold message to contain %q:\n%s", want, view)
		}
	}
}

func TestIgnoreWhitespaceAndThreshold_ResponsiveWidthsAndNoColor(t *testing.T) {
	for _, w := range []int{80, 90, 120, 160} {
		for _, noColor := range []bool{false, true} {
			t.Run(fmt.Sprintf("w%d_nc%v", w, noColor), func(t *testing.T) {
				app := NewAppModel(buildThresholdTestReport(), Options{
					NoColor: noColor,
					DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
						if ignoreWhitespace {
							return model.FilePatch{}, errors.New("boom")
						}
						return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: w, Height: 28})
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
				footer := app.renderFooter()
				rows := strings.Split(footer, "\n")
				if len(rows) != 2 {
					t.Errorf("expected 2-row footer at width %d: %q", w, footer)
				}
				for i, row := range rows {
					if lipgloss.Width(row) > w {
						t.Errorf("footer row %d width %d exceeds terminal width %d: %q", i, lipgloss.Width(row), w, row)
					}
				}
				if noColor && strings.Contains(footer, "\x1b[") {
					t.Errorf("unexpected ANSI escape in NoColor footer: %q", footer)
				}
			})
		}
	}
}

func TestIgnoreWhitespace_BlockedDuringTextInput(t *testing.T) {
	hash := "abcdef1234567890abcdef1234567890abcdef12"
	drillRoot := &model.TreeNode{
		Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 2, Deleted: 1,
		Children: []*model.TreeNode{
			{Name: "x.go", Path: "x.go", Depth: 1, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
		},
	}

	newApp := func() *AppModel {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+ws\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "msg"},
					Tree:   &model.TreeReport{Target: ".", Root: cloneTreeNode(drillRoot)},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-x\n+ws\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-x\n+y\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		return app
	}

	t.Run("main tree filter input captures w", func(t *testing.T) {
		app := newApp()
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.ignoreWhitespace {
			t.Errorf("expected ignoreWhitespace to remain false during tree filter")
		}
		if app.filterInput.Value() != "w" {
			t.Errorf("expected filter input to receive 'w', got %q", app.filterInput.Value())
		}
	})

	t.Run("main detail search input captures w", func(t *testing.T) {
		app := newApp()
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.ignoreWhitespace {
			t.Errorf("expected ignoreWhitespace to remain false during detail search")
		}
		if app.detailSearchInput.Value() != "w" {
			t.Errorf("expected detail search input to receive 'w', got %q", app.detailSearchInput.Value())
		}
	})

	t.Run("drill tree filter input captures w", func(t *testing.T) {
		app := newApp()
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.drill.ignoreWhitespace {
			t.Errorf("expected drill.ignoreWhitespace to remain false during drill filter")
		}
		if app.drill.filterInput.Value() != "w" {
			t.Errorf("expected drill filter input to receive 'w', got %q", app.drill.filterInput.Value())
		}
	})

	t.Run("drill detail search input captures w", func(t *testing.T) {
		app := newApp()
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.drill.ignoreWhitespace {
			t.Errorf("expected drill.ignoreWhitespace to remain false during drill search")
		}
		if app.drill.searchInput.Value() != "w" {
			t.Errorf("expected drill search input to receive 'w', got %q", app.drill.searchInput.Value())
		}
	})
}

func TestIgnoreWhitespace_ErrorCacheIsolationAndMidFlightSwitch(t *testing.T) {
	t.Run("error in ignore-ws cache does not corrupt normal diffCache", func(t *testing.T) {
		normalLoads := 0
		ignLoads := 0
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					ignLoads++
					return model.FilePatch{}, errors.New("ignore-ws boom")
				}
				normalLoads++
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+normal-ok\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(cmd())

		// Toggle on -> loads error into diffCacheIgnoreWS.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		_, _ = app.Update(cmd())
		if !strings.Contains(app.detailViewport.View(), "ignore-ws boom") {
			t.Fatalf("expected error shown in ignore-ws view, got:\n%s", app.detailViewport.View())
		}
		if app.diffCache["a.go"].err != nil || app.diffCacheIgnoreWS["a.go"].err == nil {
			t.Fatalf("cache isolation broken: normal=%+v ign=%+v", app.diffCache["a.go"], app.diffCacheIgnoreWS["a.go"])
		}

		// Toggle off -> cached normal diff shown cleanly, no reload.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil {
			t.Fatalf("expected cache hit returning nil cmd")
		}
		if !strings.Contains(app.detailViewport.View(), "+normal-ok") {
			t.Errorf("expected cached normal diff restored, got:\n%s", app.detailViewport.View())
		}

		// Toggle back on -> cached error reused without re-invoking loader.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil {
			t.Fatalf("expected cached error hit returning nil cmd")
		}
		if !strings.Contains(app.detailViewport.View(), "ignore-ws boom") {
			t.Errorf("expected cached error shown, got:\n%s", app.detailViewport.View())
		}
		if normalLoads != 1 || ignLoads != 1 {
			t.Errorf("expected no extra loads: normal=%d ign=%d", normalLoads, ignLoads)
		}
	})

	t.Run("stale ignore-ws response ignored after toggling back or switching file mid-flight", func(t *testing.T) {
		root := &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 2, Added: 6, Deleted: 2,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "a.go", Depth: 1, Files: 1, Added: 3, Deleted: 1},
				{Name: "b.go", Path: "b.go", Depth: 1, Files: 1, Added: 3, Deleted: 1},
			},
		}
		rep := &model.TreeReport{
			Target:  ".",
			Summary: model.Summary{TotalFiles: 2, TotalAdded: 6, TotalDeleted: 2, Net: 4},
			Root:    root,
		}
		app := NewAppModel(rep, Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+ignws-" + path + "\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+normal-" + path + "\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		// Move to a.go (load normal, resolve).
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(cmd())

		// Toggle w ON (seq 2, ignoreWS on a.go) -> capture message without delivering.
		_, cmdIgnA := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msgIgnA := cmdIgnA()

		// Toggle w OFF immediately before msgIgnA arrives -> hits normal cache for a.go.
		_, cmdOff := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmdOff != nil {
			t.Fatalf("expected cache hit on toggle off")
		}
		// Now deliver stale msgIgnA (ignoreWhitespace=true).
		_, _ = app.Update(msgIgnA)
		if !strings.Contains(app.detailViewport.View(), "+normal-a.go") {
			t.Errorf("stale ignoreWS msg overwrote normal view:\n%s", app.detailViewport.View())
		}
		if _, ok := app.diffCacheIgnoreWS["a.go"]; !ok {
			t.Errorf("expected stale ignoreWS msg to still cache a.go")
		}

		// Now switch to b.go while toggling w on b.go mid-flight, then switch back to a.go.
		_, cmdB := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		msgNormB := cmdB()
		_, cmdIgnB := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msgIgnB := cmdIgnB()
		// Move back to a.go (hits diffCacheIgnoreWS["a.go"]).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})

		// Deliver stale b.go messages (both normal and ignoreWS).
		_, _ = app.Update(msgNormB)
		_, _ = app.Update(msgIgnB)
		if !strings.Contains(app.detailViewport.View(), "+ignws-a.go") {
			t.Errorf("stale b.go messages overwrote a.go ignore-ws view:\n%s", app.detailViewport.View())
		}
		if _, ok := app.diffCacheIgnoreWS["b.go"]; !ok {
			t.Errorf("expected b.go ignore-ws response cached")
		}
	})
}

func TestCommitDrilldown_IgnoreWhitespace_EdgeCases(t *testing.T) {
	hash := "1234567890abcdef1234567890abcdef12345678"
	makeDrillRoot := func() *model.TreeNode {
		return &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 2, Added: 4, Deleted: 2,
			Children: []*model.TreeNode{
				{
					Name: "sub/", Path: "sub/", IsDir: true, Depth: 1, Expanded: true, Files: 1, Added: 2, Deleted: 1,
					Children: []*model.TreeNode{
						{Name: "y.go", Path: "sub/y.go", Depth: 2, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
					},
				},
				{Name: "x.go", Path: "x.go", Depth: 1, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
			},
		}
	}

	t.Run("nil CommitPatchLoader disables w and omits footer hint and inheritance", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+ws\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "c"},
					Tree:   &model.TreeReport{Target: ".", Root: makeDrillRoot()},
				}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(cmd())
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		_, _ = app.Update(cmd())
		if !app.ignoreWhitespace {
			t.Fatalf("expected main ignoreWhitespace=true")
		}

		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		if app.drill.ignoreWhitespace {
			t.Fatalf("expected drill NOT to inherit ignoreWhitespace when CommitPatchLoader is nil")
		}
		// Move to x.go (past ., sub/, sub/y.go)
		for i := 0; i < 3; i++ {
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
			if cmd != nil {
				_, _ = app.Update(cmd())
			}
		}
		// Tree focus w is a no-op.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil || app.drill.ignoreWhitespace {
			t.Errorf("expected tree-focus w to be no-op")
		}
		// Detail focus w is a no-op and footer omits IgnoreWS.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil || app.drill.ignoreWhitespace {
			t.Errorf("expected detail-focus w to be no-op")
		}
		if f := app.renderDrillFooter(); strings.Contains(f, "IgnoreWS") {
			t.Errorf("expected drill footer to omit IgnoreWS, got %q", f)
		}
	})

	t.Run("directory selected makes w a no-op", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "c"},
					Tree:   &model.TreeReport{Target: ".", Root: makeDrillRoot()},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				t.Fatalf("loader must not be called for directory")
				return model.FilePatch{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		// Root dir selected
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil || app.drill.ignoreWhitespace {
			t.Errorf("expected w on root dir to be no-op")
		}
		// Move to sub/ dir
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil || app.drill.ignoreWhitespace {
			t.Errorf("expected w on sub/ dir to be no-op")
		}
		// Detail focus on dir
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil || app.drill.ignoreWhitespace {
			t.Errorf("expected detail-focus w on dir to be no-op")
		}
	})

	t.Run("stale commitPatchLoadedMsg guard on rapid w toggle and cache error isolation", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "c"},
					Tree:   &model.TreeReport{Target: ".", Root: makeDrillRoot()},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{}, errors.New("drill-ws-err")
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+drill-normal\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		// Move to sub/y.go (seq 1, normal). Capture without delivering yet.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, cmdNorm := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		msgNorm := cmdNorm()

		// Rapidly toggle w ON (seq 2, ignoreWS -> error), then OFF (seq 3, normal), then ON (seq 4, ignoreWS -> error).
		_, cmdIgn1 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msgIgn1 := cmdIgn1()
		_, cmdNorm2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msgNorm2 := cmdNorm2()
		_, cmdIgn2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msgIgn2 := cmdIgn2()

		// Deliver latest first, then stale earlier responses.
		_, _ = app.Update(msgIgn2)
		_, _ = app.Update(msgNorm2)
		_, _ = app.Update(msgIgn1)
		_, _ = app.Update(msgNorm)

		if !strings.Contains(app.drill.detailViewport.View(), "drill-ws-err") {
			t.Errorf("stale responses overwrote latest drill ignore-ws view:\n%s", app.drill.detailViewport.View())
		}
		normKey := commitPatchKey{hash: hash, path: "sub/y.go", ignoreWhitespace: false}
		ignKey := commitPatchKey{hash: hash, path: "sub/y.go", ignoreWhitespace: true}
		if app.commitPatchCache[normKey].err != nil || app.commitPatchCache[ignKey].err == nil {
			t.Errorf("commitPatchCache isolation failed: norm=%+v ign=%+v", app.commitPatchCache[normKey], app.commitPatchCache[ignKey])
		}
	})

	t.Run("searchPendingJump works on both cache miss and cache hit after w toggle", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "c"},
					Tree:   &model.TreeReport{Target: ".", Root: makeDrillRoot()},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -3,1 +3,1 @@\n-k\n+needle\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n-ws1\n+ws1\n-ws2\n+ws2\n-k\n+needle\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		// Move to sub/y.go and load normal patch.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		_, _ = app.Update(cmd())

		// Set search query and toggle w ON (cache miss -> searchPendingJump=true).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.drill.searchQuery = "needle"
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if !app.drill.searchPendingJump {
			t.Fatalf("expected searchPendingJump=true on cache miss")
		}
		_, _ = app.Update(cmd())
		if app.drill.searchPendingJump {
			t.Errorf("expected searchPendingJump cleared after async delivery")
		}
		if len(app.drill.searchMatches) != 1 || app.drill.detailCursor != app.drill.searchMatches[0] {
			t.Errorf("expected cursor jumped to match on cache miss: matches=%v cursor=%d", app.drill.searchMatches, app.drill.detailCursor)
		}

		// Toggle w OFF (cache hit) -> jumps to match in normal patch immediately.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd != nil {
			t.Fatalf("expected cache hit returning nil cmd")
		}
		if app.drill.searchPendingJump {
			t.Errorf("expected searchPendingJump=false on cache hit")
		}
		if len(app.drill.searchMatches) != 1 || app.drill.detailCursor != app.drill.searchMatches[0] {
			t.Errorf("expected cursor jumped to match on cache hit: matches=%v cursor=%d", app.drill.searchMatches, app.drill.detailCursor)
		}
	})

	t.Run("searchPendingJump is ignored while actively searching and cleared on manual move", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor: true,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "pending"},
					Tree:   &model.TreeReport{Target: ".", Root: makeDrillRoot()},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1,3 +1,3 @@\n line0\n-old\n+hit\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		cmd := app.enterCommitDrilldown(hash)
		_, _ = app.Update(cmd())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})   // sub/
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}) // file
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.drill.searchQuery = "hit"

		// Toggle w (cache miss -> searchPendingJump=true), then enter search mode before msg arrives.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		msg := cmd()
		app.drill.isSearching = true
		app.drill.detailCursor = 0
		_, _ = app.Update(msg)
		if app.drill.detailCursor != 0 {
			t.Errorf("expected active search mode to suppress pending jump, got cursor=%d", app.drill.detailCursor)
		}

		// Manual move clears searchPendingJump.
		app.drill.isSearching = false
		app.drill.searchPendingJump = true
		app.moveDrillDetailCursor(1)
		if app.drill.searchPendingJump {
			t.Errorf("expected moveDrillDetailCursor to clear searchPendingJump")
		}
	})

	t.Run("detail focus footer stays single line at width 80 with all loaders and ignore-ws", func(t *testing.T) {
		for _, noColor := range []bool{false, true} {
			app := NewAppModel(buildSimpleFileReport("a.go"), Options{
				NoColor: noColor,
				DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return model.FileBlame{}, nil
				},
				LogLoader: func(_ context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
					return model.PathLog{}, nil
				},
				CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
					return model.CommitFilesReport{}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
			if cmd != nil {
				_, _ = app.Update(cmd())
			}
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
			if cmd != nil {
				_, _ = app.Update(cmd())
			}
			footer := app.renderFooter()
			rows := strings.Split(footer, "\n")
			if len(rows) != 2 {
				t.Errorf("noColor=%v: detail footer expected 2 rows at 80 cols: %q", noColor, footer)
			}
			for i, row := range rows {
				if lipgloss.Width(row) > 80 {
					t.Errorf("noColor=%v: detail footer row %d width %d > 80: %q", noColor, i, lipgloss.Width(row), row)
				}
			}
			if !strings.Contains(footer, "[w] IgnoreWS:on") {
				t.Errorf("noColor=%v: detail footer missing [w] IgnoreWS:on: %q", noColor, footer)
			}
			if noColor && strings.Contains(footer, "\x1b[") {
				t.Errorf("unexpected ANSI escape in NoColor detail footer: %q", footer)
			}
		}
	})
}

func TestThresholdFilter_EdgeCasesAndHelpDocs(t *testing.T) {
	t.Run("reportTotalChanges fallback and nil guards", func(t *testing.T) {
		if got := reportTotalChanges(nil); got != 0 {
			t.Errorf("reportTotalChanges(nil) = %d, want 0", got)
		}
		repFallback := &model.TreeReport{
			Summary: model.Summary{TotalAdded: 0, TotalDeleted: 0},
			Root:    &model.TreeNode{Added: 12, Deleted: 8},
		}
		if got := reportTotalChanges(repFallback); got != 20 {
			t.Errorf("reportTotalChanges fallback = %d, want 20", got)
		}
		if got := thresholdMode(99).Label(); got != "" {
			t.Errorf("unknown threshold label = %q, want empty", got)
		}
		if thresholdOff.Matches(nil, 100) {
			t.Errorf("expected nil node to never match threshold")
		}
		if !thresholdMode(99).Matches(&model.TreeNode{Added: 1}, 100) {
			t.Errorf("expected default threshold case to return true")
		}
	})

	t.Run("countThresholdHiddenFiles deduplicates duplicate leaf paths and handles nil/off", func(t *testing.T) {
		if got := countThresholdHiddenFiles(nil, "", false, nil, thresholdLines10, 100); got != 0 {
			t.Errorf("nil root = %d, want 0", got)
		}
		dup1 := &model.TreeNode{Name: "small.go", Path: "./pkg/small.go", Added: 2, Deleted: 1}
		dup2 := &model.TreeNode{Name: "small.go", Path: "pkg/small.go", Added: 2, Deleted: 1}
		emptyPath := &model.TreeNode{Name: "rootfile", Path: "", Added: 1, Deleted: 0}
		other := &model.TreeNode{Name: "tiny.go", Path: "pkg/tiny.go", Added: 1, Deleted: 0}
		root := &model.TreeNode{
			Name: ".", Path: ".", IsDir: true,
			Children: []*model.TreeNode{dup1, dup2, emptyPath, other, nil},
		}
		if got := countThresholdHiddenFiles(root, "", false, nil, thresholdOff, 100); got != 0 {
			t.Errorf("thresholdOff = %d, want 0", got)
		}
		// dup1 and dup2 normalize to the same key pkg/small.go -> counted once; emptyPath + other -> 3 total.
		if got := countThresholdHiddenFiles(root, "", false, nil, thresholdLines10, 100); got != 3 {
			t.Errorf("dedup hidden count = %d, want 3", got)
		}
	})

	t.Run("nodeMatchesActiveFiltersWithThreshold nil node and directory query matching", func(t *testing.T) {
		if nodeMatchesActiveFiltersWithThreshold(nil, "pkg", false, nil, thresholdLines10, 100) {
			t.Errorf("expected nil node to return false")
		}
		smallChild := &model.TreeNode{Name: "small.go", Path: "pkg/small.go", Added: 3, Deleted: 2}
		bigChild := &model.TreeNode{Name: "big.go", Path: "pkg/big.go", Added: 20, Deleted: 5}
		onlySmallDir := &model.TreeNode{Name: "tiny/", Path: "tiny/", IsDir: true, Children: []*model.TreeNode{smallChild}}
		mixedDir := &model.TreeNode{Name: "pkg/", Path: "pkg/", IsDir: true, Children: []*model.TreeNode{smallChild, bigChild}}
		if nodeMatchesActiveFiltersWithThreshold(onlySmallDir, "tiny", false, nil, thresholdLines10, 100) {
			t.Errorf("expected dir whose name matches query but has no child meeting threshold to return false")
		}
		if !nodeMatchesActiveFiltersWithThreshold(onlySmallDir, "tiny", false, nil, thresholdOff, 100) {
			t.Errorf("expected dir matching query to return true when threshold is Off")
		}
		if !nodeMatchesActiveFiltersWithThreshold(mixedDir, "pkg", false, nil, thresholdLines10, 100) {
			t.Errorf("expected dir with qualifying child to return true")
		}
	})

	t.Run("t ignored in focusDetail, cursor fallback when selected file hidden, and Esc stage 3 preserves visible cursor", func(t *testing.T) {
		app := NewAppModel(buildThresholdTestReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

		// Select pkg/small.go (9L -> hidden by >=1% / >=10L).
		for i, fn := range app.visibleNodes {
			if fn.node.Path == "pkg/small.go" {
				app.cursor = i
				break
			}
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyTab}) // focusDetail
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
		if app.threshold != thresholdOff {
			t.Fatalf("expected t to be ignored while focusDetail, got %v", app.threshold)
		}

		// Return to Tree focus and press t -> pkg/small.go disappears, cursor falls back cleanly.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
		if app.threshold != thresholdPct1 {
			t.Fatalf("expected thresholdPct1, got %v", app.threshold)
		}
		curr := app.currentNode()
		if curr == nil || curr.Path == "pkg/small.go" {
			t.Fatalf("expected valid cursor fallback away from hidden pkg/small.go, got %v", curr)
		}

		// Move cursor to visible pkg/big.go and clear threshold with Esc -> cursor remains on pkg/big.go.
		for i, fn := range app.visibleNodes {
			if fn.node.Path == "pkg/big.go" {
				app.cursor = i
				break
			}
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.threshold != thresholdOff {
			t.Fatalf("expected Esc to clear threshold, got %v", app.threshold)
		}
		if got := app.currentNode(); got == nil || got.Path != "pkg/big.go" {
			t.Errorf("expected Esc stage 3 to preserve cursor on pkg/big.go, got %v", got)
		}
	})

	t.Run("Help modal documents w and t keybindings", func(t *testing.T) {
		var all strings.Builder
		for page := 0; page < helpPageCount; page++ {
			for _, line := range helpPageBodyLines(page) {
				all.WriteString(line)
				all.WriteByte('\n')
			}
		}
		text := all.String()
		if !strings.Contains(text, "Toggle ignore whitespace") || !strings.Contains(text, "w  ") {
			t.Errorf("Help modal missing 'w' ignore-whitespace entry:\n%s", text)
		}
		if !strings.Contains(text, "Cycle threshold filter") || !strings.Contains(text, ">=50L") {
			t.Errorf("Help modal missing 't' threshold-filter entry:\n%s", text)
		}
	})
}

func TestIgnoreWhitespace_InitFromOptions(t *testing.T) {
	t.Run("Options.IgnoreWhitespace true with DiffLoader initializes enabled and loads ignore-ws on Init", func(t *testing.T) {
		normalCalls := 0
		ignCalls := 0
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor:          true,
			IgnoreWhitespace: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					ignCalls++
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+ign-init\n"}, nil
				}
				normalCalls++
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+normal-init\n"}, nil
			},
		})

		if !app.ignoreWhitespace || !app.effectiveIgnoreWhitespace() {
			t.Fatalf("expected ignoreWhitespace and effectiveIgnoreWhitespace true, got %v/%v", app.ignoreWhitespace, app.effectiveIgnoreWhitespace())
		}

		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		// Position cursor on file a.go so Init() dispatches DiffLoader directly.
		app.cursor = 1
		cmd := app.Init()
		if cmd == nil {
			t.Fatal("expected Init() to return async diff load command for selected file")
		}
		_, _ = app.Update(cmd())

		if ignCalls != 1 || normalCalls != 0 {
			t.Fatalf("expected Init() to request ignoreWhitespace=true once, got ign=%d normal=%d", ignCalls, normalCalls)
		}

		view := app.View()
		if !strings.Contains(view, "Details / Diff [ignore-ws]") || !strings.Contains(view, "+ign-init") {
			t.Errorf("expected ignore-ws header and diff body:\n%s", view)
		}

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if footer := app.renderFooter(); !strings.Contains(footer, "[w] IgnoreWS:on") {
			t.Errorf("expected footer to contain [w] IgnoreWS:on, got %q", footer)
		}

		// Toggling w turns ignore-ws off and loads normal patch.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.ignoreWhitespace || app.effectiveIgnoreWhitespace() {
			t.Fatalf("expected ignoreWhitespace disabled after pressing w")
		}
		if cmd == nil {
			t.Fatal("expected async load command for normal diff after toggling off")
		}
		_, _ = app.Update(cmd())
		if normalCalls != 1 {
			t.Fatalf("expected normalCalls=1, got %d", normalCalls)
		}
		if strings.Contains(app.View(), "[ignore-ws]") || !strings.Contains(app.detailViewport.View(), "+normal-init") {
			t.Errorf("expected normal diff view after toggle off:\n%s", app.View())
		}
		if footer := app.renderFooter(); !strings.Contains(footer, "[w] IgnoreWS") || strings.Contains(footer, "IgnoreWS:on") {
			t.Errorf("expected footer to show [w] IgnoreWS without :on, got %q", footer)
		}
	})

	t.Run("Options.IgnoreWhitespace true with nil DiffLoader stays disabled", func(t *testing.T) {
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor:          true,
			IgnoreWhitespace: true,
		})
		if app.ignoreWhitespace || app.effectiveIgnoreWhitespace() {
			t.Fatalf("expected ignoreWhitespace and effectiveIgnoreWhitespace false when DiffLoader is nil, got %v/%v", app.ignoreWhitespace, app.effectiveIgnoreWhitespace())
		}

		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		app.cursor = 1
		if cmd := app.Init(); cmd != nil {
			t.Fatalf("expected nil Init() cmd when DiffLoader is nil")
		}
		if strings.Contains(app.View(), "[ignore-ws]") {
			t.Errorf("unexpected [ignore-ws] header when DiffLoader is nil:\n%s", app.View())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if strings.Contains(app.renderFooter(), "IgnoreWS") {
			t.Errorf("unexpected IgnoreWS hint in footer when DiffLoader is nil: %q", app.renderFooter())
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if app.ignoreWhitespace || app.effectiveIgnoreWhitespace() {
			t.Errorf("expected pressing w to remain a no-op when DiffLoader is nil")
		}
	})

	t.Run("Options.IgnoreWhitespace false defaults to normal diff on Init", func(t *testing.T) {
		normalCalls := 0
		ignCalls := 0
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor:          true,
			IgnoreWhitespace: false,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					ignCalls++
				} else {
					normalCalls++
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+normal\n"}, nil
			},
		})
		if app.ignoreWhitespace || app.effectiveIgnoreWhitespace() {
			t.Fatalf("expected ignoreWhitespace false")
		}
		app.cursor = 1
		cmd := app.Init()
		if cmd == nil {
			t.Fatal("expected Init() load cmd")
		}
		_, _ = app.Update(cmd())
		if normalCalls != 1 || ignCalls != 0 {
			t.Errorf("got normal=%d ign=%d, want 1/0", normalCalls, ignCalls)
		}
	})

	t.Run("Options.IgnoreWhitespace true inherited by commit drill-down", func(t *testing.T) {
		hash := "abcdef1234567890abcdef1234567890abcdef12"
		drillRoot := &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 1, Added: 1, Deleted: 1,
			Children: []*model.TreeNode{
				{Name: "x.go", Path: "x.go", Depth: 1, Files: 1, Added: 1, Deleted: 1, Status: model.FileStatusModified},
			},
		}
		app := NewAppModel(buildSimpleFileReport("a.go"), Options{
			NoColor:          true,
			IgnoreWhitespace: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "drill"},
					Tree:   &model.TreeReport{Target: ".", Root: cloneTreeNode(drillRoot)},
				}, nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWhitespace bool) (model.FilePatch, error) {
				if ignoreWhitespace {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-x\n+ign-drill\n"}, nil
				}
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-x\n+norm-drill\n"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if cmd := app.enterCommitDrilldown(hash); cmd != nil {
			_, _ = app.Update(cmd())
		}
		if app.drill == nil || !app.drill.ignoreWhitespace {
			t.Fatalf("expected drill-down to inherit initial IgnoreWhitespace=true")
		}
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		if cmd != nil {
			_, _ = app.Update(cmd())
		}
		if !strings.Contains(app.View(), "Commit / Diff [ignore-ws]") || !strings.Contains(app.View(), "+ign-drill") {
			t.Errorf("expected drill ignore-ws view:\n%s", app.View())
		}
	})
}
