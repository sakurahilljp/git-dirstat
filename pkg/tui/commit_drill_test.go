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

func keyRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func typeRunes(m *AppModel, s string) tea.Cmd {
	var last tea.Cmd
	for _, r := range s {
		_, last = m.Update(keyRune(r))
	}
	return last
}

func stripANSI(s string) string {
	return ansiEscapePattern.ReplaceAllString(s, "")
}

func makeDrillReport(hash string, isMerge bool, parentCount int, truncated bool) model.CommitFilesReport {
	short := hash
	if len(short) > 7 {
		short = short[:7]
	}
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    5,
		Added:    32,
		Deleted:  12,
		Net:      20,
		Percent:  100.0,
		Depth:    0,
		Expanded: true,
		FileDiffs: []model.FileDiff{
			{Path: "README.md", Added: 2, Deleted: 1, Status: model.FileStatusModified},
		},
		Children: []*model.TreeNode{
			{
				Name:     "pkg/",
				Path:     "pkg/",
				IsDir:    true,
				Files:    3,
				Added:    30,
				Deleted:  11,
				Net:      19,
				Percent:  93.2,
				Depth:    1,
				Expanded: true,
				FileDiffs: []model.FileDiff{
					{Path: "pkg/add.go", Added: 20, Deleted: 0, Status: model.FileStatusAdded},
					{Path: "pkg/del.go", Added: 0, Deleted: 11, Status: model.FileStatusDeleted},
				},
				Children: []*model.TreeNode{
					{
						Name:     "sub/",
						Path:     "pkg/sub/",
						IsDir:    true,
						Files:    1,
						Added:    10,
						Deleted:  0,
						Net:      10,
						Percent:  22.7,
						Depth:    2,
						Expanded: true,
						FileDiffs: []model.FileDiff{
							{Path: "pkg/sub/deep.go", Added: 10, Deleted: 0, Status: model.FileStatusAdded},
						},
						Children: []*model.TreeNode{
							{
								Name:    "deep.go",
								Path:    "pkg/sub/deep.go",
								IsDir:   false,
								Files:   1,
								Added:   10,
								Deleted: 0,
								Net:     10,
								Percent: 22.7,
								Depth:   3,
								Status:  model.FileStatusAdded,
							},
						},
					},
					{
						Name:    "add.go",
						Path:    "pkg/add.go",
						IsDir:   false,
						Files:   1,
						Added:   20,
						Deleted: 0,
						Net:     20,
						Percent: 45.5,
						Depth:   2,
						Status:  model.FileStatusAdded,
					},
					{
						Name:    "del.go",
						Path:    "pkg/del.go",
						IsDir:   false,
						Files:   1,
						Added:   0,
						Deleted: 11,
						Net:     -11,
						Percent: 25.0,
						Depth:   2,
						Status:  model.FileStatusDeleted,
					},
				},
			},
			{
				Name:     "assets/",
				Path:     "assets/",
				IsDir:    true,
				Files:    1,
				Added:    0,
				Deleted:  0,
				Net:      0,
				Percent:  0.0,
				Depth:    1,
				Expanded: true,
				FileDiffs: []model.FileDiff{
					{Path: "assets/logo.png", Added: 0, Deleted: 0, IsBinary: true, Status: model.FileStatusModified},
				},
				Children: []*model.TreeNode{
					{
						Name:     "logo.png",
						Path:     "assets/logo.png",
						IsDir:    false,
						Files:    1,
						Added:    0,
						Deleted:  0,
						Net:      0,
						Percent:  0.0,
						Depth:    2,
						Status:   model.FileStatusModified,
						IsBinary: true,
					},
				},
			},
			{
				Name:    "README.md",
				Path:    "README.md",
				IsDir:   false,
				Files:   1,
				Added:   2,
				Deleted: 1,
				Net:     1,
				Percent: 6.8,
				Depth:   1,
				Status:  model.FileStatusModified,
			},
		},
	}

	msg := ""
	totalMatched := 5
	if truncated {
		totalMatched = 50
		msg = "Showing first 5 of 50 changed entries"
	}

	return model.CommitFilesReport{
		Commit: model.CommitInfo{
			Hash:        hash,
			ShortHash:   short,
			AuthorName:  "Alice Dev",
			AuthorEmail: "alice@example.com",
			Date:        time.Date(2026, 5, 1, 14, 30, 0, 0, time.UTC),
			Message:     "feat: drill-down commit\n\nSecond paragraph line 1.\nSecond paragraph line 2.\n",
		},
		IsMerge:      isMerge,
		ParentCount:  parentCount,
		Tree:         &model.TreeReport{Target: ".", Summary: model.Summary{TotalFiles: 5, TotalAdded: 32, TotalDeleted: 12, Net: 20}, Root: root},
		TotalMatched: totalMatched,
		Truncated:    truncated,
		Message:      msg,
	}
}

func makeMultiHunkDiff() string {
	var b strings.Builder
	b.WriteString("diff --git a/pkg/add.go b/pkg/add.go\n")
	b.WriteString("index 1111111..2222222 100644\n")
	b.WriteString("--- a/pkg/add.go\n")
	b.WriteString("+++ b/pkg/add.go\n")
	b.WriteString("@@ -1,4 +1,5 @@\n")
	b.WriteString(" package pkg\n")
	b.WriteString("+func alpha() { return needle }\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&b, " // context line %d\n", i)
	}
	b.WriteString("@@ -30,4 +31,5 @@\n")
	b.WriteString(" func middle() {}\n")
	b.WriteString("+var beta = \"NEEDLE\"\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&b, " // second block %d\n", i)
	}
	b.WriteString("@@ -60,3 +62,4 @@\n")
	b.WriteString(" func tail() {}\n")
	b.WriteString("+var gamma = needle\n")
	return b.String()
}

func execCmd(m *AppModel, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var next []tea.Cmd
		for _, sub := range batch {
			if c := execCmd(m, sub); c != nil {
				next = append(next, c)
			}
		}
		return batchCmds(next...)
	}
	_, next := m.Update(msg)
	return next
}

func runCmdLoop(m *AppModel, cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 32; steps++ {
		c := queue[0]
		queue = queue[1:]
		if next := execCmd(m, c); next != nil {
			queue = append(queue, next)
		}
	}
}

func setupDrillModel(t *testing.T, opts Options) (*AppModel, string, string) {
	t.Helper()
	hash1 := strings.Repeat("1", 40)
	hash2 := strings.Repeat("2", 40)
	report := createTestTreeReport()
	app := NewAppModel(report, opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return app, hash1, hash2
}

func selectDrillNodeByPath(t *testing.T, app *AppModel, path string) tea.Cmd {
	t.Helper()
	if app.drill == nil {
		t.Fatalf("drill is nil")
	}
	for i, fn := range app.drill.visibleNodes {
		if fn.node != nil && fn.node.Path == path {
			app.drill.cursor = i
			app.drillAdjustScroll()
			return app.onDrillSelectionChanged()
		}
	}
	t.Fatalf("node path %q not found in drill visibleNodes", path)
	return nil
}

func TestCommitDrill_EntryPoints(t *testing.T) {
	hash1 := strings.Repeat("a", 40)
	hash2 := strings.Repeat("b", 40)
	logEntries := []model.LogEntry{
		{
			Hash:         hash1,
			ShortHash:    hash1[:7],
			AuthorName:   "Alice",
			AuthorEmail:  "alice@example.com",
			Date:         time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC),
			Subject:      "first subject",
			Message:      "first subject\n\nbody line one\n",
			FilesChanged: 2,
			Added:        10,
			Deleted:      3,
			StatsLoaded:  true,
		},
		{
			Hash:        hash2,
			ShortHash:   hash2[:7],
			AuthorName:  "Bob",
			AuthorEmail: "bob@example.com",
			Date:        time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC),
			Subject:     "second subject",
			Message:     "second subject\n",
		},
	}

	makeOpts := func(withCommitLoader bool) Options {
		opts := Options{
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{
					Path: path,
					Diff: "diff --git a/pkg/tree.go b/pkg/tree.go\n@@ -1,2 +1,3 @@\n line1\n+added local\n line2\n",
				}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path:          path,
					IsWorkingTree: true,
					OldLines: []model.BlameLine{
						{Hash: hash1[:7], FullHash: hash1, AuthorName: "Alice", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)},
						{Hash: hash2[:7], FullHash: hash2, AuthorName: "Bob", Date: time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)},
					},
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "line1", Blame: model.BlameLine{Hash: hash1[:7], FullHash: hash1, AuthorName: "Alice"}},
						{LineNo: 2, Text: "added local", IsLocal: true},
						{LineNo: 3, Text: "line2", Blame: model.BlameLine{Hash: hash2[:7], FullHash: hash2, AuthorName: "Bob"}},
					},
				}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: logEntries}, nil
			},
		}
		if withCommitLoader {
			opts.CommitFilesLoader = func(_ context.Context, hash string) (model.CommitFilesReport, error) {
				return makeDrillReport(hash, false, 1, false), nil
			}
			opts.CommitPatchLoader = func(_ context.Context, hash, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: makeMultiHunkDiff()}, nil
			}
		}
		return opts
	}

	t.Run("oneline log Enter opens drill-down", func(t *testing.T) {
		app, _, _ := setupDrillModel(t, makeOpts(true))
		runCmdLoop(app, keyCmd(app, keyRune('l')))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // focusDetail
		cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter})
		if app.drill == nil || app.drill.hash != hash1 {
			t.Fatalf("expected drill-down for %s, got %+v", hash1, app.drill)
		}
		runCmdLoop(app, cmd)
		if app.drill.report == nil {
			t.Fatalf("expected drill report loaded")
		}
	})

	t.Run("detailed log Enter works on header/meta/stats/body and is no-op on separator", func(t *testing.T) {
		app, _, _ := setupDrillModel(t, makeOpts(true))
		runCmdLoop(app, keyCmd(app, keyRune('L')))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Check all lines of commit 1 (0..6) open hash1, separator (7) is no-op, commit 2 (8) opens hash2.
		for i := 0; i < len(app.detailLines); i++ {
			app.detailCursor = i
			line := app.detailLines[i]
			cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter})
			if line.commitKind == commitKindNone {
				if app.drill != nil {
					t.Errorf("line %d (separator) should be no-op, opened drill %s", i, app.drill.hash)
				}
				continue
			}
			if app.drill == nil || app.drill.hash != line.commitHash {
				t.Errorf("line %d expected drill %s, got %+v", i, line.commitHash, app.drill)
				continue
			}
			runCmdLoop(app, cmd)
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		}
		// Explicitly verify we saw a separator line and both commit hashes.
		var sawSep, sawH1, sawH2 bool
		for _, l := range app.detailLines {
			if l.commitKind == commitKindNone {
				sawSep = true
			} else if l.commitHash == hash1 {
				sawH1 = true
			} else if l.commitHash == hash2 {
				sawH2 = true
			}
		}
		if !sawSep || !sawH1 || !sawH2 {
			t.Fatalf("expected separator + both hashes in detailed log: sep=%v h1=%v h2=%v", sawSep, sawH1, sawH2)
		}
	})

	t.Run("blame view committed line opens drill-down and local line is no-op", func(t *testing.T) {
		app, _, _ := setupDrillModel(t, makeOpts(true))
		app.cursor = 2 // pkg/tree.go
		runCmdLoop(app, app.onSelectionChanged())
		runCmdLoop(app, keyCmd(app, keyRune('B')))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Committed line 0 -> hash1
		app.detailCursor = 0
		runCmdLoop(app, keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter}))
		if app.drill == nil || app.drill.hash != hash1 {
			t.Fatalf("expected drill %s on committed blame line, got %+v", hash1, app.drill)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})

		// Local uncommitted line 1 -> no-op
		app.detailCursor = 1
		cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || app.drill != nil {
			t.Fatalf("expected no-op on local blame line, got drill=%+v", app.drill)
		}
	})

	t.Run("diff view with blame loaded opens drill-down on committed line", func(t *testing.T) {
		app, _, _ := setupDrillModel(t, makeOpts(true))
		app.cursor = 2 // pkg/tree.go
		runCmdLoop(app, app.onSelectionChanged())
		// Pre-load blame while staying in Diff view (toggle blame on then off).
		runCmdLoop(app, keyCmd(app, keyRune('B')))
		runCmdLoop(app, keyCmd(app, keyRune('B')))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		var committedIdx, localIdx = -1, -1
		for i, l := range app.detailLines {
			if l.commitKind == commitKindCommit && committedIdx == -1 {
				committedIdx = i
			}
			if l.commitKind == commitKindLocal && localIdx == -1 {
				localIdx = i
			}
		}
		if committedIdx == -1 || localIdx == -1 {
			t.Fatalf("expected both committed and local lines in diff view: committed=%d local=%d lines=%+v", committedIdx, localIdx, app.detailLines)
		}

		app.detailCursor = localIdx
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if app.drill != nil {
			t.Fatalf("expected no-op on local diff line")
		}

		app.detailCursor = committedIdx
		runCmdLoop(app, keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter}))
		if app.drill == nil || app.drill.hash != hash1 {
			t.Fatalf("expected drill %s on committed diff line, got %+v", hash1, app.drill)
		}
	})

	t.Run("no-op when CommitFilesLoader is nil", func(t *testing.T) {
		app, _, _ := setupDrillModel(t, makeOpts(false))
		runCmdLoop(app, keyCmd(app, keyRune('l')))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || app.drill != nil {
			t.Fatalf("expected no-op when CommitFilesLoader is nil")
		}
	})
}

func keyCmd(m *AppModel, msg tea.KeyMsg) tea.Cmd {
	_, cmd := m.Update(msg)
	return cmd
}

func TestCommitDrill_AsyncLoadingStaleErrorsAndCache(t *testing.T) {
	hash1 := strings.Repeat("a", 40)
	hash2 := strings.Repeat("b", 40)
	errHash := strings.Repeat("e", 40)

	var filesCalls = make(map[string]int)
	var patchCalls = make(map[string]int)

	opts := Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			filesCalls[hash]++
			if hash == errHash {
				return model.CommitFilesReport{}, errors.New("boom files")
			}
			return makeDrillReport(hash, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, hash, path string, _ bool) (model.FilePatch, error) {
			patchCalls[hash+":"+path]++
			if path == "pkg/del.go" {
				return model.FilePatch{}, errors.New("boom patch")
			}
			return model.FilePatch{Path: path, Diff: makeMultiHunkDiff()}, nil
		},
	}

	app := NewAppModel(createTestTreeReport(), opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Enter drill-down (before async msg arrives -> loading state)
	cmd1 := app.enterCommitDrilldown(hash1)
	if app.drill == nil || !app.drill.loading {
		t.Fatalf("expected loading state")
	}
	loadingView := app.View()
	if !strings.Contains(loadingView, "Loading changed files...") ||
		!strings.Contains(loadingView, "Loading commit files...") ||
		!strings.Contains(loadingView, "Loading commit metadata...") {
		t.Errorf("unexpected loading view:\n%s", loadingView)
	}
	seq1 := app.drillLoadSeq

	// Deliver stale msg with old seq / wrong hash
	staleReport := makeDrillReport(hash2, true, 2, false)
	_, _ = app.Update(commitFilesLoadedMsg{seq: seq1 - 1, hash: hash1, report: staleReport})
	if !app.drill.loading || app.drill.report != nil {
		t.Fatalf("stale seq message should not resolve active drill state")
	}

	// Execute real loader message
	runCmdLoop(app, cmd1)
	if app.drill.loading || app.drill.report == nil || app.drill.report.Commit.Hash != hash1 {
		t.Fatalf("expected report for hash1 loaded, got %+v", app.drill)
	}
	if filesCalls[hash1] != 1 {
		t.Fatalf("expected 1 files loader call, got %d", filesCalls[hash1])
	}

	// Exit and re-enter -> cache reuse (no second call)
	app.exitCommitDrilldown()
	cmdReuse := app.enterCommitDrilldown(hash1)
	if cmdReuse != nil {
		runCmdLoop(app, cmdReuse)
	}
	if filesCalls[hash1] != 1 {
		t.Errorf("expected cached report reused without second call, got %d", filesCalls[hash1])
	}

	// Patch loading state + stale patch rejection
	patchCmd := selectDrillNodeByPath(t, app, "pkg/add.go")
	if !app.drill.patchLoading {
		t.Fatalf("expected patchLoading=true")
	}
	if !strings.Contains(app.View(), "Loading diff...") {
		t.Errorf("expected Loading diff... in view")
	}
	pSeq := app.drill.patchLoadSeq
	_, _ = app.Update(commitPatchLoadedMsg{
		seq:   pSeq - 1,
		key:   commitPatchKey{hash: hash1, path: "pkg/add.go"},
		patch: model.FilePatch{Path: "pkg/add.go", Diff: "STALE DIFF"},
	})
	if !app.drill.patchLoading || strings.Contains(app.drill.detailViewport.View(), "STALE DIFF") {
		t.Fatalf("stale patch message should not overwrite active loading state")
	}
	runCmdLoop(app, patchCmd)
	if !strings.Contains(app.drill.detailViewport.View(), "func alpha()") {
		t.Errorf("expected loaded diff content, got:\n%s", app.drill.detailViewport.View())
	}
	if patchCalls[hash1+":pkg/add.go"] != 1 {
		t.Fatalf("expected 1 patch call, got %d", patchCalls[hash1+":pkg/add.go"])
	}

	// Error patch load + cache reuse
	errPatchCmd := selectDrillNodeByPath(t, app, "pkg/del.go")
	runCmdLoop(app, errPatchCmd)
	if !strings.Contains(app.drill.detailViewport.View(), "Failed to load diff: boom patch") {
		t.Errorf("expected patch error in view, got:\n%s", app.drill.detailViewport.View())
	}
	// Move back to pkg/add.go (cached -> nil cmd) and pkg/del.go (cached error -> nil cmd)
	if c := selectDrillNodeByPath(t, app, "pkg/add.go"); c != nil {
		t.Errorf("expected nil cmd on cached patch reuse")
	}
	if c := selectDrillNodeByPath(t, app, "pkg/del.go"); c != nil {
		t.Errorf("expected nil cmd on cached error patch reuse")
	}
	if patchCalls[hash1+":pkg/add.go"] != 1 || patchCalls[hash1+":pkg/del.go"] != 1 {
		t.Errorf("expected cached patch calls == 1, got %+v", patchCalls)
	}

	// Stale commitFilesLoadedMsg for wrong hash while active
	_, _ = app.Update(commitFilesLoadedMsg{seq: app.drillLoadSeq, hash: hash2, report: staleReport})
	if app.drill.hash != hash1 || app.drill.report.Commit.Hash != hash1 {
		t.Fatalf("wrong hash msg must not overwrite active drill")
	}

	// CommitFilesLoader error display & caching
	errCmd := app.enterCommitDrilldown(errHash)
	runCmdLoop(app, errCmd)
	errView := app.View()
	if !strings.Contains(errView, "Failed to load commit") || !strings.Contains(errView, "boom files") {
		t.Errorf("expected commit error in view:\n%s", errView)
	}
	app.exitCommitDrilldown()
	if c := app.enterCommitDrilldown(errHash); c != nil {
		t.Errorf("expected cached commit error to return nil cmd")
	}
	if app.drill.loadErr == nil || filesCalls[errHash] != 1 {
		t.Errorf("expected cached error reused once, got err=%v calls=%d", app.drill.loadErr, filesCalls[errHash])
	}

	// Nil CommitPatchLoader fallback
	appNoPatch := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, hash string) (model.CommitFilesReport, error) {
			return makeDrillReport(hash, false, 1, false), nil
		},
	})
	_, _ = appNoPatch.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(appNoPatch, appNoPatch.enterCommitDrilldown(hash1))
	_ = selectDrillNodeByPath(t, appNoPatch, "pkg/add.go")
	if !strings.Contains(appNoPatch.drill.detailViewport.View(), "Patch diff unavailable") {
		t.Errorf("expected Patch diff unavailable, got %q", appNoPatch.drill.detailViewport.View())
	}
}

func TestCommitDrill_LeftTreePaneInteractions(t *testing.T) {
	hash := strings.Repeat("c", 40)
	opts := Options{
		ShowPercent: true,
		ShowGraph:   true,
		NoColor:     true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, h, p string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: p, Diff: makeMultiHunkDiff()}, nil
		},
	}

	app := NewAppModel(createTestTreeReport(), opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
	app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond

	view := app.View()
	// Initial full expansion includes deepest file deep.go
	for _, want := range []string{"deep.go", "[A]", "[M]", "[D]", "[B]", "45.5%", "■"} {
		if !strings.Contains(view, want) {
			t.Errorf("expected %q in initial drill tree view:\n%s", want, view)
		}
	}

	// Navigation j/k
	_, _ = app.Update(keyRune('j'))
	if app.drill.cursor != 1 {
		t.Fatalf("expected cursor 1 after j, got %d", app.drill.cursor)
	}
	_, _ = app.Update(keyRune('k'))
	if app.drill.cursor != 0 {
		t.Fatalf("expected cursor 0 after k, got %d", app.drill.cursor)
	}

	// Collapse/expand with Space, right, Enter on dir, left/h
	selectDrillNodeByPath(t, app, "pkg/")
	_, _ = app.Update(keyRune(' '))
	if app.drill.currentNode().Expanded {
		t.Errorf("expected Space to collapse pkg/")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRight})
	if !app.drill.currentNode().Expanded {
		t.Errorf("expected Right to expand pkg/")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.drill.currentNode().Expanded {
		t.Errorf("expected Enter on dir to collapse pkg/")
	}
	_, _ = app.Update(keyRune(' ')) // re-expand
	_, _ = app.Update(keyRune('h')) // collapses expanded dir
	if app.drill.currentNode().Expanded {
		t.Errorf("expected h to collapse expanded dir")
	}
	// h on collapsed dir jumps to parent (root)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if app.drill.currentNode().Path != "." {
		t.Errorf("expected Left on collapsed dir to step to root, got %q", app.drill.currentNode().Path)
	}

	// O collapses all except root; o expands all
	_, _ = app.Update(keyRune('O'))
	for _, fn := range app.drill.visibleNodes {
		if fn.node.Path != "." && fn.node.IsDir && fn.node.Expanded {
			t.Errorf("expected dir %q collapsed after O", fn.node.Path)
		}
	}
	if !app.drill.report.Tree.Root.Expanded {
		t.Errorf("expected root to stay expanded after O")
	}
	_, _ = app.Update(keyRune('o'))
	foundDeep := false
	for _, fn := range app.drill.visibleNodes {
		if fn.node.Path == "pkg/sub/deep.go" {
			foundDeep = true
		}
	}
	if !foundDeep {
		t.Errorf("expected deep.go visible after o")
	}

	// Sort cycle s
	wantSorts := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortAdded}
	for _, wantSort := range wantSorts {
		_, _ = app.Update(keyRune('s'))
		if app.drill.sortField != wantSort {
			t.Errorf("expected sortField %q, got %q", wantSort, app.drill.sortField)
		}
		if !strings.Contains(app.View(), "Sort: "+wantSort) {
			t.Errorf("expected footer to show Sort: %s", wantSort)
		}
	}

	// Enter on file moves focus to right diff pane (>=80 cols)
	runCmdLoop(app, selectDrillNodeByPath(t, app, "pkg/add.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.drill.focus != focusDetail {
		t.Fatalf("expected focusDetail after Enter on file at width=120, got %v", app.drill.focus)
	}
	// Tab returns to tree
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.drill.focus != focusTree {
		t.Fatalf("expected focusTree after Tab")
	}

	// Live path filter / + typing + Enter + Esc clear
	_, _ = app.Update(keyRune('/'))
	if !app.drill.isFiltering {
		t.Fatalf("expected isFiltering=true")
	}
	typeRunes(app, "deep")
	if len(app.drill.visibleNodes) == 0 {
		t.Fatalf("expected matching nodes for 'deep'")
	}
	foundOnlyDeepPath := true
	for _, fn := range app.drill.visibleNodes {
		if !fn.node.IsDir && fn.node.Path != "pkg/sub/deep.go" {
			foundOnlyDeepPath = false
		}
	}
	if !foundOnlyDeepPath {
		t.Errorf("filter 'deep' left unexpected file nodes: %+v", app.drill.visibleNodes)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.drill.isFiltering || app.drill.filterQuery != "deep" {
		t.Fatalf("expected committed filter 'deep', got isFiltering=%v query=%q", app.drill.isFiltering, app.drill.filterQuery)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill.filterQuery != "" || app.drill == nil {
		t.Fatalf("expected Esc to clear filter while staying in drill, got drill=%v query=%q", app.drill, app.drill.filterQuery)
	}
}

func TestCommitDrill_RightPaneInfoDiffHunkAndSearch(t *testing.T) {
	hash := strings.Repeat("d", 40)
	opts := Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, true, 2, true), nil
		},
		CommitPatchLoader: func(_ context.Context, h, p string, _ bool) (model.FilePatch, error) {
			if p == "assets/logo.png" {
				return model.FilePatch{Path: p, IsBinary: true, Message: "Binary file (diff unavailable)"}, nil
			}
			return model.FilePatch{
				Path:      p,
				Diff:      makeMultiHunkDiff(),
				Truncated: true,
				Message:   "... (diff truncated at 40 lines)",
			}, nil
		},
	}

	app := NewAppModel(createTestTreeReport(), opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 180, Height: 28})
	runCmdLoop(app, app.enterCommitDrilldown(hash))

	// Root dir info: full hash, merge notice, truncation note, full commit message, direct file badge
	rootView := app.View()
	for _, want := range []string{
		hash,
		"[Merge: 2 parents, diff vs 1st parent]",
		"Showing first 5 of 50 changed entries",
		"feat: drill-down commit",
		"Second paragraph line 1.",
		"Direct Files:",
		"[M]",
		"README.md",
	} {
		if !strings.Contains(rootView, want) {
			t.Errorf("expected %q in root dir info view:\n%s", want, rootView)
		}
	}

	// Binary file patch view
	runCmdLoop(app, selectDrillNodeByPath(t, app, "assets/logo.png"))
	if !strings.Contains(app.View(), "Binary file (diff unavailable)") {
		t.Errorf("expected binary notice in right pane")
	}

	// Directory without direct files (add empty dir to tree temporarily)
	emptyDir := &model.TreeNode{Name: "empty/", Path: "empty/", IsDir: true, Depth: 1, Expanded: true}
	app.drill.report.Tree.Root.Children = append(app.drill.report.Tree.Root.Children, emptyDir)
	app.drill.rebuildVisibleNodes()
	_ = selectDrillNodeByPath(t, app, "empty/")
	if !strings.Contains(app.View(), "(No direct files in this directory)") {
		t.Errorf("expected empty dir message in right pane:\n%s", app.View())
	}
	// Pressing / in detail focus on a dir switches to tree and opens filter
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // focusDetail
	_, _ = app.Update(keyRune('/'))
	if app.drill.focus != focusTree || !app.drill.isFiltering {
		t.Errorf("expected / on dir detail to focus tree and start filtering")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Multi-hunk file diff navigation, hunk jumps, and search
	runCmdLoop(app, selectDrillNodeByPath(t, app, "pkg/add.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter}) // focusDetail
	// Scroll to bottom to verify truncation note rendered at end of diff viewport.
	_, _ = app.Update(keyRune('G'))
	if !strings.Contains(app.drill.detailViewport.View(), "diff truncated at 40 lines") {
		t.Errorf("expected truncation note at bottom of diff viewport:\n%s", app.drill.detailViewport.View())
	}
	_, _ = app.Update(keyRune('g'))

	// Scrolling: j/k, u/d, pgup/pgdown, g/G
	_, _ = app.Update(keyRune('j'))
	if app.drill.detailCursor != 1 {
		t.Fatalf("expected detailCursor 1 after j, got %d", app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('k'))
	if app.drill.detailCursor != 0 {
		t.Fatalf("expected detailCursor 0 after k, got %d", app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('d'))
	afterD := app.drill.detailCursor
	if afterD <= 0 {
		t.Fatalf("expected d to move cursor down, got %d", afterD)
	}
	_, _ = app.Update(keyRune('u'))
	if app.drill.detailCursor != 0 {
		t.Fatalf("expected u to move cursor back to 0, got %d", app.drill.detailCursor)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if app.drill.detailCursor <= 0 {
		t.Fatalf("expected PgDn to move cursor down")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if app.drill.detailCursor != 0 {
		t.Fatalf("expected PgUp to return to 0, got %d", app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('G'))
	if app.drill.detailCursor != len(app.drill.detailLines)-1 {
		t.Fatalf("expected G to jump to last line %d, got %d", len(app.drill.detailLines)-1, app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('g'))
	if app.drill.detailCursor != 0 {
		t.Fatalf("expected g to jump to 0, got %d", app.drill.detailCursor)
	}

	// Hunk jump ] and [ with wrap-around
	hunks := diffHunkStarts(app.drill.detailLines)
	if len(hunks) != 3 {
		t.Fatalf("expected 3 hunks, got %d: %v", len(hunks), hunks)
	}
	_, _ = app.Update(keyRune(']'))
	if app.drill.detailCursor != hunks[0] {
		t.Errorf("first ] expected %d, got %d", hunks[0], app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune(']'))
	if app.drill.detailCursor != hunks[1] {
		t.Errorf("second ] expected %d, got %d", hunks[1], app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune(']'))
	if app.drill.detailCursor != hunks[2] {
		t.Errorf("third ] expected %d, got %d", hunks[2], app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune(']')) // wrap around
	if app.drill.detailCursor != hunks[0] {
		t.Errorf("wrap ] expected %d, got %d", hunks[0], app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('[')) // wrap backward
	if app.drill.detailCursor != hunks[2] {
		t.Errorf("wrap [ expected %d, got %d", hunks[2], app.drill.detailCursor)
	}

	// Incremental search / + n/N + Esc cancel + Esc clear
	app.drill.detailCursor = 0
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "needle")
	if len(app.drill.searchMatches) != 3 {
		t.Fatalf("expected 3 case-insensitive matches for 'needle', got %v", app.drill.searchMatches)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.drill.isSearching || app.drill.searchQuery != "needle" {
		t.Fatalf("expected committed search 'needle'")
	}
	firstMatch := app.drill.detailCursor
	_, _ = app.Update(keyRune('n'))
	secondMatch := app.drill.detailCursor
	if secondMatch <= firstMatch {
		t.Errorf("expected n to advance match: first=%d second=%d", firstMatch, secondMatch)
	}
	_, _ = app.Update(keyRune('n'))
	thirdMatch := app.drill.detailCursor
	_, _ = app.Update(keyRune('n')) // wrap around
	if app.drill.detailCursor != firstMatch {
		t.Errorf("expected n to wrap to %d, got %d", firstMatch, app.drill.detailCursor)
	}
	_, _ = app.Update(keyRune('N')) // wrap back
	if app.drill.detailCursor != thirdMatch {
		t.Errorf("expected N to wrap back to %d, got %d", thirdMatch, app.drill.detailCursor)
	}

	// Starting a new search and pressing Esc cancels and restores previous query & cursor
	savedCursor := app.drill.detailCursor
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "zzz_no_match")
	if !strings.Contains(app.View(), "[No match]") {
		t.Errorf("expected [No match] badge in footer")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill.searchQuery != "needle" || app.drill.detailCursor != savedCursor {
		t.Errorf("Esc cancel search should restore query='needle' cursor=%d, got query=%q cursor=%d",
			savedCursor, app.drill.searchQuery, app.drill.detailCursor)
	}
}

func TestCommitDrill_LosslessUnwindAndBackspaceExit(t *testing.T) {
	hash := strings.Repeat("f", 40)
	opts := Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{
				Path:  path,
				IsDir: isDir,
				Entries: []model.LogEntry{
					{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Subject: "needle commit"},
				},
			}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return model.RiskReport{Files: map[string]model.NodeRisk{}, Dirs: map[string]model.NodeRisk{}}, nil
		},
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, h, p string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: p, Diff: makeMultiHunkDiff()}, nil
		},
	}

	app := NewAppModel(createTestTreeReport(), opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	// Configure rich main view state
	app.cursor = 2
	app.scrollOffset = 1
	app.filterQuery = "tree"
	runCmdLoop(app, keyCmd(app, keyRune('c'))) // riskModeBadge
	runCmdLoop(app, keyCmd(app, keyRune('l'))) // logModeOneline
	app.detailSearchQuery = "needle"
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // focusDetail
	app.detailCursor = 0

	// Capture state snapshot
	snapCursor := app.cursor
	snapScroll := app.scrollOffset
	snapLogMode := app.logMode
	snapShowBlame := app.showBlame
	snapDetailCursor := app.detailCursor
	snapDetailSearch := app.detailSearchQuery
	snapFilter := app.filterQuery
	snapRisk := app.riskMode
	snapFocus := app.focus

	// Enter drill-down, set left filter, focus right file diff, set right search
	runCmdLoop(app, keyCmd(app, tea.KeyMsg{Type: tea.KeyEnter}))
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "add")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	runCmdLoop(app, selectDrillNodeByPath(t, app, "pkg/add.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter}) // focusDetail
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "needle")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Esc chain: 1) clear right search, 2) return to left pane, 3) clear left filter, 4) exit drill
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill == nil || app.drill.searchQuery != "" || app.drill.focus != focusDetail {
		t.Fatalf("Esc 1 should clear right search and stay in detail focus")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill == nil || app.drill.focus != focusTree || app.drill.filterQuery != "add" {
		t.Fatalf("Esc 2 should return to tree focus keeping filter")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill == nil || app.drill.filterQuery != "" {
		t.Fatalf("Esc 3 should clear left filter and stay in drill")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.drill != nil {
		t.Fatalf("Esc 4 should exit drill")
	}

	assertMainPreserved := func(label string) {
		t.Helper()
		if app.cursor != snapCursor ||
			app.scrollOffset != snapScroll ||
			app.logMode != snapLogMode ||
			app.showBlame != snapShowBlame ||
			app.detailCursor != snapDetailCursor ||
			app.detailSearchQuery != snapDetailSearch ||
			app.filterQuery != snapFilter ||
			app.riskMode != snapRisk ||
			app.focus != snapFocus {
			t.Errorf("%s: main state not preserved: got cursor=%d scroll=%d log=%v blame=%v dcursor=%d dsearch=%q filter=%q risk=%v focus=%v",
				label, app.cursor, app.scrollOffset, app.logMode, app.showBlame, app.detailCursor, app.detailSearchQuery, app.filterQuery, app.riskMode, app.focus)
		}
	}
	assertMainPreserved("after Esc chain")

	// Backspace directly from tree pane
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if app.drill != nil {
		t.Fatalf("Backspace from tree pane should exit drill")
	}
	assertMainPreserved("after Backspace from tree")

	// Backspace directly from right diff pane with active search
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	runCmdLoop(app, selectDrillNodeByPath(t, app, "pkg/add.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "needle")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if app.drill != nil {
		t.Fatalf("Backspace from right diff pane should exit drill")
	}
	assertMainPreserved("after Backspace from detail")
}

func TestCommitDrill_GlobalQuitAndHelpModal(t *testing.T) {
	hash := strings.Repeat("5", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
	app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond

	// ? opens help modal while drill is active (use tall height so full keybindings page fits)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 70})
	_, _ = app.Update(keyRune('?'))
	if !app.showHelp || app.helpPage != helpPageKeys {
		t.Fatalf("expected help modal open on page Keys")
	}
	if !strings.Contains(app.View(), "Open commit drill-down") {
		t.Errorf("expected drill-down help entry in modal")
	}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})

	// Tab switches help tab without changing drill focus
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.helpPage != helpPageRisk || app.drill.focus != focusTree {
		t.Fatalf("expected Tab to switch help page to Risk while drill stays active, page=%d focus=%v", app.helpPage, app.drill.focus)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if app.showHelp || app.drill == nil {
		t.Fatalf("expected Esc to close help modal without exiting drill")
	}

	for _, focus := range []paneFocus{focusTree, focusDetail} {
		app.drill.focus = focus

		// Lowercase q does NOT quit
		_, cmd := app.Update(keyRune('q'))
		if cmd != nil || app.drill == nil {
			t.Fatalf("expected lowercase q to be ignored in commit drill-down (focus=%v), cmd=%v drill=%v", focus, cmd, app.drill)
		}

		// Q quits globally
		_, cmd = app.Update(keyRune('Q'))
		if cmd == nil || cmd() != tea.Quit() {
			t.Fatalf("expected Q to emit tea.Quit (focus=%v)", focus)
		}

		// ctrl+c quits globally
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil || cmd() != tea.Quit() {
			t.Fatalf("expected ctrl+c to emit tea.Quit (focus=%v)", focus)
		}
	}
}

func TestCommitDrill_ResponsiveLayoutsAndBounds(t *testing.T) {
	hash := strings.Repeat("6", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, h, p string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: p, Diff: makeMultiHunkDiff()}, nil
		},
	})

	// Narrow terminal (width=70 < 80): single pane fallback
	_, _ = app.Update(tea.WindowSizeMsg{Width: 70, Height: 25})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	narrowView := app.View()
	if strings.Contains(narrowView, "Commit / Info") || strings.Contains(narrowView, "Commit / Diff") {
		t.Errorf("narrow terminal should hide right pane:\n%s", narrowView)
	}
	runCmdLoop(app, selectDrillNodeByPath(t, app, "pkg/add.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if app.drill.focus != focusTree {
		t.Errorf("Enter on file at width=70 should stay in focusTree")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if app.drill.focus != focusTree {
		t.Errorf("Tab at width=70 should stay in focusTree")
	}

	// Resize wide -> focus detail + start search -> resize narrow -> resets focus and exits search
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "needle")
	_, _ = app.Update(tea.WindowSizeMsg{Width: 70, Height: 25})
	if app.drill.focus != focusTree || app.drill.isSearching {
		t.Errorf("resize to narrow should reset focus to tree and exit search: focus=%v isSearching=%v",
			app.drill.focus, app.drill.isSearching)
	}

	// Tiny height (11 and 12): zero panic, renders header/pane/footer
	for _, h := range []int{11, 12} {
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: h})
		v := app.View()
		if v == "" || !strings.Contains(v, "Commit Drill-down") {
			t.Errorf("unexpected empty/invalid view at height=%d", h)
		}
	}

	// Wide terminal (200 and 240 >= 160): fixed left pane width regardless of focus
	for _, tc := range []struct {
		width    int
		wantLeft int
	}{
		{width: 200, wantLeft: 64},
		{width: 240, wantLeft: 68},
	} {
		_, _ = app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 30})
		_, leftTree, _, _ := app.paneDimensionsForFocus(focusTree)
		_, leftDetail, _, _ := app.paneDimensionsForFocus(focusDetail)
		if leftTree != tc.wantLeft || leftDetail != tc.wantLeft {
			t.Errorf("width=%d expected fixed left width %d, got tree=%d detail=%d",
				tc.width, tc.wantLeft, leftTree, leftDetail)
		}
	}
}

func TestCommitDrill_ANSISanitizationAndNoColor(t *testing.T) {
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prevProfile) })

	hash := strings.Repeat("7", 40)
	malicious := "\x1b[31mRED\x1b[0m"
	osc := "\x1b]0;pwned\x07"
	evilReport := model.CommitFilesReport{
		Commit: model.CommitInfo{
			Hash:        hash,
			ShortHash:   hash[:7],
			AuthorName:  "Eve " + malicious,
			AuthorEmail: "eve" + osc + "@example.com",
			Date:        time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC),
			Message:     "subj " + malicious + "\n\nbody " + osc + "\x1b[2Jclear\n",
		},
		Tree: &model.TreeReport{
			Target:  ".",
			Summary: model.Summary{TotalFiles: 1, TotalAdded: 1},
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    1,
				Added:    1,
				Depth:    0,
				Expanded: true,
				FileDiffs: []model.FileDiff{
					{Path: "evil_" + malicious + ".txt", Added: 1, Status: model.FileStatusAdded},
				},
				Children: []*model.TreeNode{
					{
						Name:   "evil_" + malicious + ".txt",
						Path:   "evil_" + malicious + ".txt",
						IsDir:  false,
						Files:  1,
						Added:  1,
						Depth:  1,
						Status: model.FileStatusAdded,
					},
				},
			},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return evilReport, nil
		},
		CommitPatchLoader: func(_ context.Context, h, p string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{
				Path: p,
				Diff: "@@ -0,0 +1 @@\n+hello " + malicious + " " + osc + "\n",
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
	app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond

	rootView := app.View()
	if strings.ContainsRune(rootView, '\x1b') {
		t.Errorf("NoColor drill root view leaked ESC bytes: %q", rootView)
	}
	if !strings.Contains(rootView, "> ") {
		t.Errorf("NoColor drill root view missing ASCII '>' cursor marker")
	}

	// File diff view
	app.drill.cursor = 1
	runCmdLoop(app, app.onDrillSelectionChanged())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	diffView := app.View()
	if strings.ContainsRune(diffView, '\x1b') {
		t.Errorf("NoColor drill diff view leaked ESC bytes: %q", diffView)
	}

	// Filter input & search input views
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "hello")
	if strings.ContainsRune(app.View(), '\x1b') {
		t.Errorf("NoColor drill search input leaked ESC bytes")
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc}) // back to tree
	_, _ = app.Update(keyRune('/'))
	typeRunes(app, "evil")
	if strings.ContainsRune(app.View(), '\x1b') {
		t.Errorf("NoColor drill filter input leaked ESC bytes")
	}
}

func TestCommitDrill_FooterEnterFilesVisibility(t *testing.T) {
	hash := strings.Repeat("8", 40)
	baseOpts := func(withCommit, withBlame, withLog bool) Options {
		opts := Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
			},
		}
		if withCommit {
			opts.CommitFilesLoader = func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return makeDrillReport(h, false, 1, false), nil
			}
		}
		if withBlame {
			opts.BlameLoader = func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{Path: path, OldLines: []model.BlameLine{{Hash: hash[:7], FullHash: hash}}}, nil
			}
		}
		if withLog {
			opts.LogLoader = func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, Entries: []model.LogEntry{{Hash: hash, ShortHash: hash[:7]}}}, nil
			}
		}
		return opts
	}

	cases := []struct {
		name       string
		withCommit bool
		withBlame  bool
		withLog    bool
		logKey     rune
		selectFile bool
		focusDet   bool
		wantHint   bool
	}{
		{name: "tree focus hides hint", withCommit: true, withBlame: true, withLog: true, focusDet: false, wantHint: false},
		{name: "dir detail focus with blame outside log hides hint", withCommit: true, withBlame: true, withLog: false, selectFile: false, focusDet: true, wantHint: false},
		{name: "file diff focus with blame shows hint", withCommit: true, withBlame: true, withLog: false, selectFile: true, focusDet: true, wantHint: true},
		{name: "file diff focus without blame or log hides hint", withCommit: true, withBlame: false, withLog: false, selectFile: true, focusDet: true, wantHint: false},
		{name: "log oneline focus shows hint", withCommit: true, withBlame: false, withLog: true, logKey: 'l', focusDet: true, wantHint: true},
		{name: "log detail focus shows hint", withCommit: true, withBlame: false, withLog: true, logKey: 'L', focusDet: true, wantHint: true},
		{name: "nil CommitFilesLoader hides hint", withCommit: false, withBlame: true, withLog: true, logKey: 'l', focusDet: true, wantHint: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), baseOpts(tc.withCommit, tc.withBlame, tc.withLog))
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
			if tc.selectFile {
				_, _ = app.Update(keyRune('o'))
				found := false
				for i, fn := range app.visibleNodes {
					if fn.node != nil && !fn.node.IsDir {
						app.cursor = i
						runCmdLoop(app, app.onSelectionChanged())
						found = true
						break
					}
				}
				if !found {
					t.Fatal("test setup: no file node found in tree")
				}
			}
			if tc.logKey != 0 {
				runCmdLoop(app, keyCmd(app, keyRune(tc.logKey)))
			}
			if tc.focusDet {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			}
			footer := stripANSI(app.renderFooter())
			got := strings.Contains(footer, "[Enter] Files")
			if got != tc.wantHint {
				t.Errorf("footer [Enter] Files = %v, want %v (footer=%q)", got, tc.wantHint, footer)
			}
		})
	}
}

func TestCommitDrill_TextInputBlocksGlobalQAndHelp(t *testing.T) {
	hash := strings.Repeat("c", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, h, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-old\n+query?\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
	app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond

	// 1. Drill filter mode: typing 'q', 'Q', and '?' inserts text; does NOT quit or open help.
	_, _ = app.Update(keyRune('/'))
	if !app.drill.isFiltering {
		t.Fatal("expected drill filtering mode")
	}
	if containsQuitMsg(keyCmd(app, keyRune('q'))) {
		t.Fatal("typing 'q' during drill filter triggered tea.Quit")
	}
	if containsQuitMsg(keyCmd(app, keyRune('Q'))) {
		t.Fatal("typing 'Q' during drill filter triggered tea.Quit")
	}
	_, _ = app.Update(keyRune('?'))
	if app.showHelp {
		t.Fatal("typing '?' during drill filter opened help modal")
	}
	if got := app.drill.filterInput.Value(); got != "qQ?" {
		t.Errorf("drill filter input = %q, want %q", got, "qQ?")
	}
	// ctrl+c during drill filter must quit.
	if cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+c during drill filter did not trigger tea.Quit")
	}
	// Exit filter input, then clear active filter query "qQ?".
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// 2. Drill search mode: select a file, focus right pane, start search.
	fileIdx := -1
	for i, fn := range app.drill.visibleNodes {
		if fn.node != nil && !fn.node.IsDir {
			fileIdx = i
			break
		}
	}
	if fileIdx < 0 {
		t.Fatal("test setup: no file node found in drill tree after clearing filter")
	}
	app.drill.cursor = fileIdx
	runCmdLoop(app, app.onDrillSelectionChanged())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(keyRune('/'))
	if !app.drill.isSearching {
		t.Fatal("expected drill search mode")
	}
	if containsQuitMsg(keyCmd(app, keyRune('q'))) {
		t.Fatal("typing 'q' during drill search triggered tea.Quit")
	}
	if containsQuitMsg(keyCmd(app, keyRune('Q'))) {
		t.Fatal("typing 'Q' during drill search triggered tea.Quit")
	}
	_, _ = app.Update(keyRune('?'))
	if app.showHelp {
		t.Fatal("typing '?' during drill search opened help modal")
	}
	if got := app.drill.searchInput.Value(); got != "qQ?" {
		t.Errorf("drill search input = %q, want %q", got, "qQ?")
	}
	// ctrl+c during drill search must quit.
	if cmd := keyCmd(app, tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("ctrl+c during drill search did not trigger tea.Quit")
	}
}

func TestCommitDrill_CacheImmutabilityOnReentry(t *testing.T) {
	hash := strings.Repeat("d", 40)
	loads := 0
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			loads++
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, h, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
	app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond

	initialPaths := make([]string, len(app.drill.visibleNodes))
	for i, fn := range app.drill.visibleNodes {
		initialPaths[i] = fn.node.Path
	}

	// Mutate sort order and collapse all directories.
	_, _ = app.Update(keyRune('s'))
	if app.drill.sortField == defaultSortFields[0] {
		t.Fatalf("expected sortField to change from %q", defaultSortFields[0])
	}
	_, _ = app.Update(keyRune('O'))
	collapsedCount := len(app.drill.visibleNodes)
	if collapsedCount >= len(initialPaths) {
		t.Fatalf("expected collapsing dirs to shrink visibleNodes (collapsed=%d, initial=%d)", collapsedCount, len(initialPaths))
	}

	// Exit with Backspace and re-enter same commit (served from cache).
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	if loads != 1 {
		t.Fatalf("expected cache hit (loads=1), got loads=%d", loads)
	}
	if app.drill.sortField != "added" {
		t.Errorf("re-entry sortField = %q, want %q", app.drill.sortField, "added")
	}
	if !strings.Contains(stripANSI(app.renderDrillFooter()), "Sort: added") {
		t.Errorf("re-entry footer missing Sort: added: %q", stripANSI(app.renderDrillFooter()))
	}
	reentryPaths := make([]string, len(app.drill.visibleNodes))
	for i, fn := range app.drill.visibleNodes {
		reentryPaths[i] = fn.node.Path
	}
	if strings.Join(reentryPaths, ",") != strings.Join(initialPaths, ",") {
		t.Errorf("re-entry tree mutated by prior session:\ngot:  %v\nwant: %v", reentryPaths, initialPaths)
	}
}

func TestCommitDrill_NarrowDiffSummaryTruncation(t *testing.T) {
	hash := strings.Repeat("e", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return model.CommitFilesReport{
				Commit: model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "narrow test"},
				Tree: &model.TreeReport{
					Target:  ".",
					Summary: model.Summary{TotalFiles: 1, TotalAdded: 12345, TotalDeleted: 6789, Net: 5556},
					Root: &model.TreeNode{
						Name:     ".",
						Path:     ".",
						IsDir:    true,
						Files:    1,
						Added:    12345,
						Deleted:  6789,
						Net:      5556,
						Expanded: true,
						Children: []*model.TreeNode{
							{
								Name:     "blob.bin",
								Path:     "blob.bin",
								IsDir:    false,
								Files:    1,
								Added:    12345,
								Deleted:  6789,
								Net:      5556,
								Status:   model.FileStatusModified,
								IsBinary: true,
							},
						},
					},
				},
			}, nil
		},
		CommitPatchLoader: func(_ context.Context, h, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, IsBinary: true, Message: "Binary file (diff unavailable)"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	runCmdLoop(app, app.enterCommitDrilldown(hash))

	app.drill.cursor = 1 // select blob.bin
	runCmdLoop(app, app.onDrillSelectionChanged())

	contentHeight, _, _, rightInnerWidth := app.paneDimensionsForFocus(app.drill.focus)
	rendered := app.renderDrillDetailPane(rightInnerWidth, contentHeight)
	lines := strings.Split(rendered, "\n")
	if len(lines) < 3 {
		t.Fatalf("expected at least 3 header lines, got %d: %q", len(lines), rendered)
	}
	if gotW := lipgloss.Width(stripANSI(lines[2])); gotW > rightInnerWidth {
		t.Errorf("narrow Diff summary line overflows width %d (got %d): %q", rightInnerWidth, gotW, lines[2])
	}
	if len(lines) > contentHeight {
		t.Errorf("narrow drill detail pane overflowed height %d (got %d lines)", contentHeight, len(lines))
	}
}

func TestCommitDrill_StatColors(t *testing.T) {
	setTrueColorProfile(t)
	hash := strings.Repeat("f", 40)
	date := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)

	newDrillApp := func(noColor bool, rep model.CommitFilesReport) *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: noColor,
			CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
				return rep, nil
			},
			CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Message: "ok"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		runCmdLoop(app, app.enterCommitDrilldown(hash))
		return app
	}

	t.Run("renderDrillHeader colors added/deleted and preserves headerInfoStyle and headerRangeStyle", func(t *testing.T) {
		cases := []struct {
			name      string
			added     int
			deleted   int
			truncated bool
			totalM    int
			wantAdd   string
			wantDel   string
			forbidSub []string
		}{
			{
				name:    "mixed counts",
				added:   12,
				deleted: 4,
				wantAdd: addedStyle.Render("+12"),
				wantDel: deletedStyle.Render("-4"),
			},
			{
				name:      "added only",
				added:     9,
				deleted:   0,
				wantAdd:   addedStyle.Render("+9"),
				wantDel:   headerInfoStyle.Render("-0"),
				forbidSub: []string{deletedStyle.Render("-0")},
			},
			{
				name:      "deleted only",
				added:     0,
				deleted:   7,
				wantAdd:   headerInfoStyle.Render("+0"),
				wantDel:   deletedStyle.Render("-7"),
				forbidSub: []string{addedStyle.Render("+0")},
			},
			{
				name:      "all zero",
				added:     0,
				deleted:   0,
				wantAdd:   headerInfoStyle.Render("+0"),
				wantDel:   headerInfoStyle.Render("-0"),
				forbidSub: []string{addedStyle.Render("+0"), deletedStyle.Render("-0")},
			},
			{
				name:      "truncated keeps suffix headerInfoStyle",
				added:     5,
				deleted:   3,
				truncated: true,
				totalM:    10,
				wantAdd:   addedStyle.Render("+5"),
				wantDel:   deletedStyle.Render("-3"),
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rep := model.CommitFilesReport{
					Commit:       model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Date: date, Message: "stat colors"},
					Truncated:    tc.truncated,
					TotalMatched: tc.totalM,
					Tree: &model.TreeReport{
						Target:  ".",
						Summary: model.Summary{TotalFiles: 3, TotalAdded: tc.added, TotalDeleted: tc.deleted, Net: tc.added - tc.deleted},
						Root:    &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true},
					},
				}
				app := newDrillApp(false, rep)
				header := app.renderDrillHeader()
				assertValidANSISequences(t, header)

				wantRange := headerRangeStyle.Render(hash[:7] + " stat colors")
				if !strings.Contains(header, wantRange) {
					t.Errorf("drill header missing headerRangeStyle %q; got %q", wantRange, header)
				}
				wantStats := tc.wantAdd + headerInfoStyle.Render(" / ") + tc.wantDel
				if !strings.Contains(header, wantStats) {
					t.Errorf("drill header missing stats %q; got %q", wantStats, header)
				}
				if tc.truncated {
					wantSuffix := headerInfoStyle.Render(" [first 3/10]")
					if !strings.Contains(header, wantSuffix) {
						t.Errorf("drill header missing truncated suffix %q; got %q", wantSuffix, header)
					}
				}
				for _, f := range tc.forbidSub {
					if strings.Contains(header, f) {
						t.Errorf("drill header unexpectedly contains %q: %q", f, header)
					}
				}

				for w := 1; w <= 110; w += 3 {
					app.width = w
					narrow := app.renderDrillHeader()
					line := strings.TrimSuffix(narrow, "\n")
					assertValidANSISequences(t, line)
					titleW := lipgloss.Width(app.styled(drillTitleStyle, "Commit Drill-down"))
					if w > titleW+2 && lipgloss.Width(stripANSI(line)) > w {
						t.Errorf("w=%d drill header overflowed (%d > %d): %q", w, lipgloss.Width(stripANSI(line)), w, stripANSI(line))
					}
				}

				appNC := newDrillApp(true, rep)
				if nc := appNC.renderDrillHeader(); strings.ContainsRune(nc, '\x1b') {
					t.Errorf("NoColor drill header leaked ESC: %q", nc)
				}
			})
		}
	})

	t.Run("renderDrillTreePane colors non-cursor diff stats", func(t *testing.T) {
		root := &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Files:    4,
			Added:    10,
			Deleted:  8,
			Net:      2,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "del.go", Path: "del.go", Files: 1, Added: 0, Deleted: 5, Net: -5, Status: model.FileStatusDeleted},
				{Name: "add.go", Path: "add.go", Files: 1, Added: 5, Deleted: 0, Net: 5, Status: model.FileStatusAdded},
				{Name: "mix.go", Path: "mix.go", Files: 1, Added: 5, Deleted: 3, Net: 2, Status: model.FileStatusModified},
				{Name: "zero.bin", Path: "zero.bin", Files: 1, Added: 0, Deleted: 0, Net: 0, Status: model.FileStatusModified, IsBinary: true},
			},
		}
		rep := model.CommitFilesReport{
			Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "tree"},
			Tree:   &model.TreeReport{Target: ".", Summary: model.Summary{TotalFiles: 4, TotalAdded: 10, TotalDeleted: 8, Net: 2}, Root: root},
		}
		app := newDrillApp(false, rep)
		app.drill.cursor = 0
		tree := app.renderDrillTreePane(80, 20)
		assertValidANSISequences(t, tree)

		for _, want := range []string{
			"+0/" + deletedStyle.Render("-5"),
			addedStyle.Render("+5") + "/-0",
			addedStyle.Render("+5") + "/" + deletedStyle.Render("-3"),
			"+0/-0",
		} {
			if !strings.Contains(tree, want) {
				t.Errorf("drill tree missing %q:\n%s", want, tree)
			}
		}
		if strings.Contains(tree, addedStyle.Render("+0")) || strings.Contains(tree, deletedStyle.Render("-0")) {
			t.Errorf("drill tree colored zero stat:\n%s", tree)
		}

		appNC := newDrillApp(true, rep)
		appNC.drill.cursor = 0
		if nc := appNC.renderDrillTreePane(80, 20); strings.ContainsRune(nc, '\x1b') {
			t.Errorf("NoColor drill tree leaked ESC: %q", nc)
		}
	})

	t.Run("renderDrillDetailPane colors dir Net and file Diff/Net with badges", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			net     int
			wantNet string
		}{
			{name: "dir positive net", net: 6, wantNet: addedStyle.Render("+6")},
			{name: "dir negative net", net: -3, wantNet: deletedStyle.Render("-3")},
			{name: "dir zero net", net: 0, wantNet: "+0"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := &model.TreeNode{
					Name:     ".",
					Path:     ".",
					IsDir:    true,
					Files:    2,
					Added:    10,
					Deleted:  10 - tc.net,
					Net:      tc.net,
					Expanded: true,
				}
				rep := model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "dir net"},
					Tree:   &model.TreeReport{Target: ".", Root: root},
				}
				app := newDrillApp(false, rep)
				app.drill.cursor = 0
				rendered := app.renderDrillDetailPane(80, 20)
				assertValidANSISequences(t, rendered)
				lines := strings.Split(rendered, "\n")
				want := "Files: 2  |  Net: " + tc.wantNet
				if lines[2] != want {
					t.Errorf("dir Net line = %q, want %q", lines[2], want)
				}
				if tc.net == 0 && (strings.Contains(lines[2], addedStyle.Render("+0")) || strings.Contains(lines[2], deletedStyle.Render("+0"))) {
					t.Errorf("dir zero Net unexpectedly colored: %q", lines[2])
				}

				for w := 1; w <= 26; w++ {
					narrow := app.renderDrillDetailPane(w, 20)
					for _, l := range strings.Split(narrow, "\n") {
						assertValidANSISequences(t, l)
						if lipgloss.Width(stripANSI(l)) > w {
							t.Errorf("w=%d dir detail overflowed: %q", w, stripANSI(l))
						}
					}
				}

				appNC := newDrillApp(true, rep)
				if nc := appNC.renderDrillDetailPane(80, 20); strings.ContainsRune(nc, '\x1b') {
					t.Errorf("NoColor drill dir detail leaked ESC: %q", nc)
				}
			})
		}

		fileCases := []struct {
			name      string
			status    model.FileChangeStatus
			isBinary  bool
			added     int
			deleted   int
			net       int
			wantPref  string
			wantAdd   string
			wantDel   string
			wantNet   string
			forbidSub []string
		}{
			{
				name:     "modified binary mixed positive net",
				status:   model.FileStatusModified,
				isBinary: true,
				added:    12,
				deleted:  4,
				net:      8,
				wantPref: statusModifiedStyle.Render("[M]") + statusBinaryStyle.Render("[B]") + "  ",
				wantAdd:  addedStyle.Render("+12"),
				wantDel:  deletedStyle.Render("-4"),
				wantNet:  addedStyle.Render("+8"),
			},
			{
				name:      "added only",
				status:    model.FileStatusAdded,
				added:     7,
				deleted:   0,
				net:       7,
				wantPref:  statusAddedStyle.Render("[A]") + "  ",
				wantAdd:   addedStyle.Render("+7"),
				wantDel:   "-0",
				wantNet:   addedStyle.Render("+7"),
				forbidSub: []string{deletedStyle.Render("-0")},
			},
			{
				name:      "deleted only",
				status:    model.FileStatusDeleted,
				added:     0,
				deleted:   9,
				net:       -9,
				wantPref:  statusDeletedStyle.Render("[D]") + "  ",
				wantAdd:   "+0",
				wantDel:   deletedStyle.Render("-9"),
				wantNet:   deletedStyle.Render("-9"),
				forbidSub: []string{addedStyle.Render("+0")},
			},
			{
				name:      "unknown status all zero",
				status:    model.FileStatusUnknown,
				added:     0,
				deleted:   0,
				net:       0,
				wantPref:  "",
				wantAdd:   "+0",
				wantDel:   "-0",
				wantNet:   "+0",
				forbidSub: []string{addedStyle.Render("+0"), deletedStyle.Render("-0")},
			},
			{
				name:     "balanced non-zero net zero",
				status:   model.FileStatusModified,
				added:    5,
				deleted:  5,
				net:      0,
				wantPref: statusModifiedStyle.Render("[M]") + "  ",
				wantAdd:  addedStyle.Render("+5"),
				wantDel:  deletedStyle.Render("-5"),
				wantNet:  "+0",
			},
		}

		for _, tc := range fileCases {
			t.Run(tc.name, func(t *testing.T) {
				node := &model.TreeNode{
					Name:     "f.go",
					Path:     "pkg/f.go",
					IsDir:    false,
					Files:    1,
					Added:    tc.added,
					Deleted:  tc.deleted,
					Net:      tc.net,
					Status:   tc.status,
					IsBinary: tc.isBinary,
				}
				rep := model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "file"},
					Tree: &model.TreeReport{
						Target: ".",
						Root: &model.TreeNode{
							Name:     ".",
							Path:     ".",
							IsDir:    true,
							Expanded: true,
							Children: []*model.TreeNode{node},
						},
					},
				}
				app := newDrillApp(false, rep)
				app.drill.cursor = 1
				rendered := app.renderDrillDetailPane(80, 12)
				assertValidANSISequences(t, rendered)
				lines := strings.Split(rendered, "\n")
				want := tc.wantPref + "Diff: " + tc.wantAdd + " / " + tc.wantDel + "  |  Net: " + tc.wantNet
				if lines[2] != want {
					t.Errorf("file summary line = %q\nwant               %q", lines[2], want)
				}
				for _, f := range tc.forbidSub {
					if strings.Contains(lines[2], f) {
						t.Errorf("file summary unexpectedly contains %q: %q", f, lines[2])
					}
				}

				for w := 1; w <= 36; w++ {
					narrow := app.renderDrillDetailPane(w, 12)
					for _, l := range strings.Split(narrow, "\n") {
						assertValidANSISequences(t, l)
						if lipgloss.Width(stripANSI(l)) > w {
							t.Errorf("w=%d file detail overflowed (%d > %d): %q", w, lipgloss.Width(stripANSI(l)), w, stripANSI(l))
						}
					}
				}

				appNC := newDrillApp(true, rep)
				appNC.drill.cursor = 1
				if nc := appNC.renderDrillDetailPane(80, 12); strings.ContainsRune(nc, '\x1b') {
					t.Errorf("NoColor drill file detail leaked ESC: %q", nc)
				}
			})
		}
	})

	t.Run("appendDrillDirInfo colors Direct Files stats and handles narrow truncation", func(t *testing.T) {
		dir := &model.TreeNode{
			Name:  "pkg/",
			Path:  "pkg/",
			IsDir: true,
			Files: 5,
			FileDiffs: []model.FileDiff{
				{Path: "pkg/mixed.go", Added: 10, Deleted: 4, Status: model.FileStatusModified},
				{Path: "pkg/added.go", Added: 8, Deleted: 0, Status: model.FileStatusAdded},
				{Path: "pkg/deleted.go", Added: 0, Deleted: 6, Status: model.FileStatusDeleted},
				{Path: "pkg/bin.png", Added: 0, Deleted: 0, Status: model.FileStatusModified, IsBinary: true},
				{Path: "pkg/plain.txt", Added: 2, Deleted: 1, Status: model.FileStatusUnknown},
			},
		}
		rep := model.CommitFilesReport{
			Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Date: date, Message: "direct files"},
			Tree:   &model.TreeReport{Target: ".", Root: dir},
		}
		app := newDrillApp(false, rep)
		var lines []string
		app.appendDrillDirInfo(&lines, app.drill, dir, 100, 30)
		joined := strings.Join(lines, "\n")
		assertValidANSISequences(t, joined)

		for _, want := range []string{
			statusModifiedStyle.Render("[M]") + " pkg/mixed.go (" + addedStyle.Render("+10") + " / " + deletedStyle.Render("-4") + ")",
			statusAddedStyle.Render("[A]") + " pkg/added.go (" + addedStyle.Render("+8") + " / -0)",
			statusDeletedStyle.Render("[D]") + " pkg/deleted.go (+0 / " + deletedStyle.Render("-6") + ")",
			statusModifiedStyle.Render("[M]") + statusBinaryStyle.Render("[B]") + " pkg/bin.png (+0 / -0)",
			"pkg/plain.txt (" + addedStyle.Render("+2") + " / " + deletedStyle.Render("-1") + ")",
		} {
			if !strings.Contains(joined, want) {
				t.Errorf("appendDrillDirInfo missing %q;\ngot:\n%s", want, joined)
			}
		}
		if strings.Contains(joined, addedStyle.Render("+0")) || strings.Contains(joined, deletedStyle.Render("-0")) {
			t.Errorf("appendDrillDirInfo unexpectedly colored zero count:\n%s", joined)
		}

		// Narrow width sweep including w <= badgeWidth.
		for w := 1; w <= 42; w++ {
			var narrowLines []string
			app.appendDrillDirInfo(&narrowLines, app.drill, dir, w, 30)
			for _, l := range narrowLines {
				assertValidANSISequences(t, l)
				if lipgloss.Width(stripANSI(l)) > w {
					t.Errorf("w=%d appendDrillDirInfo line overflowed (%d > %d): %q",
						w, lipgloss.Width(stripANSI(l)), w, stripANSI(l))
				}
			}
		}

		appNC := newDrillApp(true, rep)
		var ncLines []string
		appNC.appendDrillDirInfo(&ncLines, appNC.drill, dir, 100, 30)
		if nc := strings.Join(ncLines, "\n"); strings.ContainsRune(nc, '\x1b') {
			t.Errorf("NoColor appendDrillDirInfo leaked ESC: %q", nc)
		}
	})
}

func TestCommitDrill_TreePaneCursorRowBackground(t *testing.T) {
	setTrueColorProfile(t)
	hash := strings.Repeat("a", 40)
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    5,
		Added:    10,
		Deleted:  8,
		Net:      2,
		Percent:  100.0,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "add.go", Path: "add.go", Files: 1, Added: 5, Deleted: 0, Net: 5, Percent: 27.8, Status: model.FileStatusAdded},
			{Name: "del.go", Path: "del.go", Files: 1, Added: 0, Deleted: 5, Net: -5, Percent: 27.8, Status: model.FileStatusDeleted},
			{Name: "mix.go", Path: "mix.go", Files: 1, Added: 5, Deleted: 3, Net: 2, Percent: 44.4, Status: model.FileStatusModified},
			{Name: "mod_bin.png", Path: "mod_bin.png", Files: 1, Added: 0, Deleted: 0, Net: 0, Percent: 0.0, Status: model.FileStatusModified, IsBinary: true},
			{Name: "unk_bin.dat", Path: "unk_bin.dat", Files: 1, Added: 0, Deleted: 0, Net: 0, Percent: 0.0, Status: model.FileStatusUnknown, IsBinary: true},
		},
	}
	rep := model.CommitFilesReport{
		Commit: model.CommitInfo{Hash: hash, ShortHash: hash[:7], Message: "cursor bg"},
		Tree: &model.TreeReport{
			Target:  ".",
			Summary: model.Summary{TotalFiles: 5, TotalAdded: 10, TotalDeleted: 8, Net: 2},
			Root:    root,
		},
	}

	newDrillApp := func(noColor bool) *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:     noColor,
			ShowPercent: true,
			ShowGraph:   true,
			CommitFilesLoader: func(_ context.Context, _ string) (model.CommitFilesReport, error) {
				return rep, nil
			},
			CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Message: "ok"}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		runCmdLoop(app, app.enterCommitDrilldown(hash))
		return app
	}

	cases := []struct {
		name      string
		cursor    int
		wantRow   string
		wantPlain string
	}{
		{
			name:   "dir row",
			cursor: 0,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("▼ ") +
				dirStyle.Bold(true).Background(colorSelected).Render(".") +
				cursorStyle.Render(" (5 files, ") +
				addedStyle.Bold(true).Background(colorSelected).Render("+10") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-8") +
				cursorStyle.Render(" 100.0%") +
				cursorStyle.Render(" "+strings.Repeat("■", 10)) +
				cursorStyle.Render(")"),
			wantPlain: "> ▼ . (5 files, +10/-8 100.0% " + strings.Repeat("■", 10) + ")",
		},
		{
			name:   "added [A] file with added-only stats",
			cursor: 1,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				statusAddedStyle.Bold(true).Background(colorSelected).Render("[A]") +
				cursorStyle.Render(" ") +
				fileStyle.Bold(true).Background(colorSelected).Render("add.go") +
				cursorStyle.Render(" (") +
				addedStyle.Bold(true).Background(colorSelected).Render("+5") +
				cursorStyle.Render("/") +
				cursorStyle.Render("-0") +
				cursorStyle.Render(" 27.8%") +
				cursorStyle.Render(" "+strings.Repeat("■", 3)) +
				cursorStyle.Render(")"),
			wantPlain: "> ├──   [A] add.go (+5/-0 27.8% " + strings.Repeat("■", 3) + ")",
		},
		{
			name:   "deleted [D] file with deleted-only stats",
			cursor: 2,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				statusDeletedStyle.Bold(true).Background(colorSelected).Render("[D]") +
				cursorStyle.Render(" ") +
				fileStyle.Bold(true).Background(colorSelected).Render("del.go") +
				cursorStyle.Render(" (") +
				cursorStyle.Render("+0") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-5") +
				cursorStyle.Render(" 27.8%") +
				cursorStyle.Render(" "+strings.Repeat("■", 3)) +
				cursorStyle.Render(")"),
			wantPlain: "> ├──   [D] del.go (+0/-5 27.8% " + strings.Repeat("■", 3) + ")",
		},
		{
			name:   "modified [M] file with mixed stats",
			cursor: 3,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				statusModifiedStyle.Bold(true).Background(colorSelected).Render("[M]") +
				cursorStyle.Render(" ") +
				fileStyle.Bold(true).Background(colorSelected).Render("mix.go") +
				cursorStyle.Render(" (") +
				addedStyle.Bold(true).Background(colorSelected).Render("+5") +
				cursorStyle.Render("/") +
				deletedStyle.Bold(true).Background(colorSelected).Render("-3") +
				cursorStyle.Render(" 44.4%") +
				cursorStyle.Render(" "+strings.Repeat("■", 4)) +
				cursorStyle.Render(")"),
			wantPlain: "> ├──   [M] mix.go (+5/-3 44.4% " + strings.Repeat("■", 4) + ")",
		},
		{
			name:   "modified binary [M][B] file with zero stats",
			cursor: 4,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("├──   ") +
				statusModifiedStyle.Bold(true).Background(colorSelected).Render("[M]") +
				statusBinaryStyle.Bold(true).Background(colorSelected).Render("[B]") +
				cursorStyle.Render(" ") +
				fileStyle.Bold(true).Background(colorSelected).Render("mod_bin.png") +
				cursorStyle.Render(" (") +
				cursorStyle.Render("+0") +
				cursorStyle.Render("/") +
				cursorStyle.Render("-0") +
				cursorStyle.Render(" 0.0%") +
				cursorStyle.Render(" ") +
				cursorStyle.Render(")"),
			wantPlain: "> ├──   [M][B] mod_bin.png (+0/-0 0.0% )",
		},
		{
			name:   "unknown binary [B] file with zero stats",
			cursor: 5,
			wantRow: cursorStyle.Render("> ") +
				cursorStyle.Render("└──   ") +
				statusBinaryStyle.Bold(true).Background(colorSelected).Render("[B]") +
				cursorStyle.Render(" ") +
				fileStyle.Bold(true).Background(colorSelected).Render("unk_bin.dat") +
				cursorStyle.Render(" (") +
				cursorStyle.Render("+0") +
				cursorStyle.Render("/") +
				cursorStyle.Render("-0") +
				cursorStyle.Render(" 0.0%") +
				cursorStyle.Render(" ") +
				cursorStyle.Render(")"),
			wantPlain: "> └──   [B] unk_bin.dat (+0/-0 0.0% )",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newDrillApp(false)
			app.drill.cursor = tc.cursor
			lines := strings.Split(app.renderDrillTreePane(120, 20), "\n")
			rowIdx := tc.cursor + 1 // skip title line
			if rowIdx >= len(lines) {
				t.Fatalf("cursor row %d out of range (%d lines)", rowIdx, len(lines))
			}
			row := lines[rowIdx]
			assertAllVisibleTextHasBG(t, row, "237")
			if row != tc.wantRow {
				t.Errorf("drill cursor row mismatch:\ngot:  %q\nwant: %q", row, tc.wantRow)
			}

			appNC := newDrillApp(true)
			appNC.drill.cursor = tc.cursor
			ncRendered := appNC.renderDrillTreePane(120, 20)
			if strings.ContainsRune(ncRendered, '\x1b') {
				t.Errorf("NoColor drill tree pane leaked ESC: %q", ncRendered)
			}
			ncLines := strings.Split(ncRendered, "\n")
			if ncLines[rowIdx] != tc.wantPlain {
				t.Errorf("NoColor drill cursor row = %q, want %q", ncLines[rowIdx], tc.wantPlain)
			}
		})
	}
}

func TestCommitDrill_SanitizesErrEmptyAndTruncatedMessages(t *testing.T) {
	dirty := "drill\x1b]0;title\x07\x1b[33m\x1bPdcs\x1b\\\x1b(0\rline\nnext\tcol\x7f\u0085\x03\x1b"
	wantClean := "drill line next    col"

	hash := strings.Repeat("d", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	app.drill.detailViewport.Width = 100
	app.drill.detailViewport.Height = 10

	t.Run("error message sanitized and flattened", func(t *testing.T) {
		app.renderDrillDiffContent("pkg/add.go", diffCacheEntry{err: errors.New(dirty)}, true)
		got := app.drill.detailViewport.View()
		assertNoUnsafeControls(t, "drill diff err", got)
		if !strings.Contains(got, "Failed to load diff: "+wantClean) {
			t.Errorf("unexpected sanitized drill err: %q", got)
		}
		if total := app.drill.detailViewport.TotalLineCount(); total != 1 {
			t.Errorf("expected flattened single row (TotalLineCount=1), got %d: %q", total, got)
		}
	})

	t.Run("empty diff message sanitized and flattened", func(t *testing.T) {
		app.renderDrillDiffContent("pkg/add.go", diffCacheEntry{
			patch: model.FilePatch{Path: "pkg/add.go", Diff: "", Message: dirty},
		}, true)
		got := app.drill.detailViewport.View()
		assertNoUnsafeControls(t, "drill diff empty message", got)
		if !strings.Contains(got, wantClean) {
			t.Errorf("unexpected sanitized drill empty message: %q", got)
		}
		if total := app.drill.detailViewport.TotalLineCount(); total != 1 {
			t.Errorf("expected flattened single row (TotalLineCount=1), got %d: %q", total, got)
		}
	})

	t.Run("truncated diff message sanitized and keeps exact totalRows", func(t *testing.T) {
		app.renderDrillDiffContent("pkg/add.go", diffCacheEntry{
			patch: model.FilePatch{
				Path:      "pkg/add.go",
				Diff:      "@@ -1 +1 @@\n+ok",
				Truncated: true,
				Message:   dirty,
			},
		}, true)
		got := app.drill.detailViewport.View()
		assertNoUnsafeControls(t, "drill diff truncated message", got)
		if !strings.Contains(got, wantClean) {
			t.Errorf("unexpected sanitized drill truncated message: %q", got)
		}
		if total := app.drill.detailViewport.TotalLineCount(); total != 3 {
			t.Errorf("drill detailViewport.TotalLineCount() = %d, want 3", total)
		}
	})
}

func TestCommitDrill_ScrollOffsetClampsOnHeightGrowth(t *testing.T) {
	hash := strings.Repeat("e", 40)
	files := make([]*model.TreeNode, 0, 25)
	for i := 0; i < 25; i++ {
		files = append(files, &model.TreeNode{
			Name:  fmt.Sprintf("file-%02d.go", i),
			Path:  fmt.Sprintf("file-%02d.go", i),
			IsDir: false,
			Added: 10,
			Depth: 1,
		})
	}
	rep := model.CommitFilesReport{
		Commit: model.CommitInfo{
			Hash:      hash,
			ShortHash: hash[:7],
		},
		Tree: &model.TreeReport{
			Target: hash,
			Root: &model.TreeNode{
				Name:     "(root)",
				Path:     "",
				IsDir:    true,
				Expanded: true,
				Files:    len(files),
				Added:    250,
				Children: files,
			},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 12})
	runCmdLoop(app, app.enterCommitDrilldown(hash))

	totalNodes := len(app.drill.visibleNodes)
	if totalNodes != 26 {
		t.Fatalf("expected 26 drill visible nodes, got %d", totalNodes)
	}
	app.drill.cursor = 22
	app.drill.scrollOffset = 18
	app.drillAdjustScroll()

	// Grow height so maxOffset shrinks from >15 down to totalNodes-visibleRows.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	contentHeight, _, _, _ := app.paneDimensionsForFocus(app.drill.focus)
	visibleRows := contentHeight - 2
	wantMax := totalNodes - visibleRows
	if wantMax < 0 {
		wantMax = 0
	}
	if app.drill.scrollOffset > wantMax {
		t.Errorf("after height growth to 24: drill.scrollOffset=%d > maxOffset=%d (visibleRows=%d total=%d)",
			app.drill.scrollOffset, wantMax, visibleRows, totalNodes)
	}
	if app.drill.scrollOffset != wantMax {
		t.Errorf("after height growth to 24: drill.scrollOffset=%d, want %d", app.drill.scrollOffset, wantMax)
	}

	// Grow height past totalNodes -> scrollOffset must clamp all the way to 0.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	if app.drill.scrollOffset != 0 {
		t.Errorf("after height growth to 50: drill.scrollOffset=%d, want 0", app.drill.scrollOffset)
	}
}

func TestCommitDrill_SyncDrillLayoutClampsViewportYOffsetOnHeightGrowth(t *testing.T) {
	hash := strings.Repeat("f", 40)
	var diff strings.Builder
	diff.WriteString("@@ -1,1 +1,60 @@\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&diff, "+drill line %02d\n", i)
	}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diff.String()}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 14})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	moveDrillToPath(t, app, "pkg/add.go")

	totalLines := app.drill.detailViewport.TotalLineCount()
	if totalLines <= 40 {
		t.Fatalf("expected >40 rendered drill diff lines, got %d", totalLines)
	}

	app.drill.detailCursor = len(app.drill.detailLines) - 1
	app.drill.detailViewport.SetYOffset(totalLines)
	initialYOffset := app.drill.detailViewport.YOffset
	wantInitial := totalLines - app.drill.detailViewport.Height
	if initialYOffset != wantInitial || initialYOffset <= 0 {
		t.Fatalf("initial drill YOffset = %d, want %d (>0)", initialYOffset, wantInitial)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	wantMid := max(0, totalLines-app.drill.detailViewport.Height)
	if app.drill.detailViewport.YOffset != wantMid {
		t.Errorf("after drill height growth to 40: YOffset = %d, want %d (total=%d height=%d)",
			app.drill.detailViewport.YOffset, wantMid, totalLines, app.drill.detailViewport.Height)
	}
	if app.drill.detailViewport.YOffset >= initialYOffset || app.drill.detailViewport.YOffset <= 0 {
		t.Errorf("expected drill YOffset to strictly decrease yet stay > 0: initial=%d got=%d",
			initialYOffset, app.drill.detailViewport.YOffset)
	}

	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 100})
	if app.drill.detailViewport.YOffset != 0 {
		t.Errorf("after drill height growth to 100: YOffset = %d, want 0", app.drill.detailViewport.YOffset)
	}
}

func TestCommitDrill_SyncDrillLayoutClearsSearchPendingJumpOnShrink(t *testing.T) {
	hash := strings.Repeat("a", 40)
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return makeDrillReport(h, false, 1, false), nil
		},
		CommitPatchLoader: func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1,1 +1,2 @@\n+foo\n+bar\n"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runCmdLoop(app, app.enterCommitDrilldown(hash))
	moveDrillToPath(t, app, "pkg/add.go")

	d := app.drill
	d.focus = focusDetail
	d.isSearching = true
	d.searchQuery = "foo"
	d.searchInput.SetValue("foo")
	d.searchPrevQuery = "prev"
	d.searchPrevCursor = 2
	d.searchAnchorCursor = 1
	d.searchPendingJump = true

	// Shrink below minTwoPaneWidth (80) while searching in detail focus.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 79, Height: 30})
	if d.focus != focusTree {
		t.Errorf("focus = %v, want focusTree", d.focus)
	}
	if d.isSearching {
		t.Errorf("expected isSearching=false after shrink below minTwoPaneWidth")
	}
	if d.searchPendingJump {
		t.Errorf("expected searchPendingJump=false after shrink below minTwoPaneWidth")
	}
	if d.searchQuery != "prev" || d.searchPrevQuery != "" || d.searchPrevCursor != 0 || d.searchAnchorCursor != 0 {
		t.Errorf("unexpected restored search state: query=%q prev=%q prevCursor=%d anchor=%d",
			d.searchQuery, d.searchPrevQuery, d.searchPrevCursor, d.searchAnchorCursor)
	}

	// Widening back must keep searchPendingJump cleared.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if d.searchPendingJump {
		t.Errorf("expected searchPendingJump to remain false after widening back")
	}
}

func TestCommitDrill_FilesFooterIgnoreWS(t *testing.T) {
	hash := strings.Repeat("b", 40)
	cases := []struct {
		name       string
		width      int
		withLoader bool
		ignoreWS   bool
		wantStatus bool
		wantHint   string
		forbidHint string
	}{
		{
			name:       "toggleable off wide",
			width:      160,
			withLoader: true,
			ignoreWS:   false,
			wantStatus: false,
			wantHint:   "[w] IgnoreWS",
			forbidHint: "[w] IgnoreWS:on",
		},
		{
			name:       "toggleable on wide",
			width:      160,
			withLoader: true,
			ignoreWS:   true,
			wantStatus: true,
			wantHint:   "[w] IgnoreWS:on",
		},
		{
			name:       "not toggleable hides status and hint",
			width:      160,
			withLoader: false,
			ignoreWS:   true,
			wantStatus: false,
			forbidHint: "[w] IgnoreWS",
		},
		{
			name:       "toggleable on narrow keeps status badge",
			width:      80,
			withLoader: true,
			ignoreWS:   true,
			wantStatus: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{
				NoColor: true,
				CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
					return makeDrillReport(h, false, 1, false), nil
				},
			}
			if tc.withLoader {
				opts.CommitPatchLoader = func(_ context.Context, _, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n-a\n+b\n"}, nil
				}
			}
			app := NewAppModel(createTestTreeReport(), opts)
			_, _ = app.Update(tea.WindowSizeMsg{Width: tc.width, Height: 24})
			runCmdLoop(app, app.enterCommitDrilldown(hash))
			app.drill.focus = focusTree
			app.drill.ignoreWhitespace = tc.ignoreWS

			// On root directory node, w is a no-op so footer hides IgnoreWS badge and hint.
			if dirOut := app.renderDrillFooter(); strings.Contains(dirOut, "IgnoreWS") {
				t.Errorf("expected root dir Commit Files footer to omit IgnoreWS, got %q", dirOut)
			}

			// Move cursor to the first file node so diff/IgnoreWS is active.
			for i, fn := range app.drill.visibleNodes {
				if fn.node != nil && !fn.node.IsDir {
					app.drill.cursor = i
					break
				}
			}

			out := app.renderDrillFooter()
			rows := strings.Split(out, "\n")
			if len(rows) != 2 {
				t.Fatalf("expected 2 footer rows, got %d: %q", len(rows), out)
			}
			hasStatus := strings.Contains(rows[0], "IgnoreWS: on")
			if hasStatus != tc.wantStatus {
				t.Errorf("row1 IgnoreWS: on = %v, want %v; row1=%q", hasStatus, tc.wantStatus, rows[0])
			}
			if tc.wantHint != "" && !strings.Contains(rows[1], tc.wantHint) {
				t.Errorf("row2 missing %q: %q", tc.wantHint, rows[1])
			}
			if tc.forbidHint != "" && strings.Contains(rows[1], tc.forbidHint) {
				t.Errorf("row2 unexpectedly contains %q: %q", tc.forbidHint, rows[1])
			}

			// In Detail focus with active search, IgnoreWS: on must stay visible when effective.
			if tc.withLoader && tc.ignoreWS {
				app.drill.focus = focusDetail
				app.drill.searchQuery = "a"
				searchOut := app.renderDrillFooter()
				searchRows := strings.Split(searchOut, "\n")
				if !strings.Contains(searchRows[0], "IgnoreWS: on") {
					t.Errorf("drill search row1 missing IgnoreWS: on: %q", searchRows[0])
				}
			}
		})
	}
}
