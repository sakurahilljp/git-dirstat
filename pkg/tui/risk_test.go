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
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func sampleRiskReport() model.RiskReport {
	return model.RiskReport{
		WindowLabel:     "last 90d",
		AnalyzedCommits: 12,
		Files: map[string]model.NodeRisk{
			"pkg/tree.go": {
				Commits:       5,
				Authors:       3,
				AuthorNames:   []string{"Alice", "Bob", "Carol"},
				FixCommits:    2,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
			},
			"pkg/app.go": {
				Commits:     2,
				Authors:     2,
				AuthorNames: []string{"Bob", "Dave"},
				FixCommits:  1,
				Score:       5,
				Level:       model.RiskMedium,
			},
			"README.md": {
				Commits:     1,
				Authors:     1,
				AuthorNames: []string{"Alice"},
				Score:       1,
				Level:       model.RiskLow,
			},
		},
		Dirs: map[string]model.NodeRisk{
			"": {
				Commits:       7,
				Authors:       4,
				AuthorNames:   []string{"Alice", "Bob", "Carol", "Dave"},
				FixCommits:    3,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
				HighFiles:     1,
				MedFiles:      1,
			},
			"pkg": {
				Commits:       6,
				Authors:       4,
				AuthorNames:   []string{"Alice", "Bob", "Carol", "Dave"},
				FixCommits:    3,
				RevertCommits: 1,
				Score:         12,
				Level:         model.RiskHigh,
				HighFiles:     1,
				MedFiles:      1,
			},
		},
	}
}

func TestAppModel_RiskLifecycleAsyncInitAndLoaded(t *testing.T) {
	rep := sampleRiskReport()
	loadCalls := 0
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   true,
		SortField: model.SortAdded,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+line\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			loadCalls++
			return rep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 200, Height: 30})

	// Starts in Off mode: no loading, no loader call on Init(), original UI preserved.
	if app.riskMode != riskModeOff {
		t.Fatalf("expected riskMode=riskModeOff initially, got %v", app.riskMode)
	}
	if app.riskLoading {
		t.Fatalf("expected riskLoading=false initially when riskMode is Off")
	}

	deliverLogTestCmd(app, app.Init())
	if loadCalls != 0 {
		t.Fatalf("expected RiskLoader not called on Init(), got %d calls", loadCalls)
	}

	offView := app.View()
	if !strings.Contains(offView, "[c] Risk") {
		t.Errorf("Off view missing '[c] Risk' footer hint:\n%s", offView)
	}
	if strings.Contains(offView, "Analyzing risk...") || strings.Contains(offView, "Risk:") || strings.Contains(offView, "[!]") || strings.Contains(offView, "[~]") {
		t.Errorf("Off view should not show risk UI:\n%s", offView)
	}

	// 1st 'c': Off -> Badge, triggers lazy async load.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if app.riskMode != riskModeBadge {
		t.Fatalf("expected riskMode=riskModeBadge after 1st c, got %v", app.riskMode)
	}
	if !app.riskLoading {
		t.Fatalf("expected riskLoading=true after 1st c")
	}
	if cmd == nil {
		t.Fatalf("expected non-nil command to load risk after 1st c")
	}

	loadingView := app.View()
	if !strings.Contains(loadingView, "Analyzing risk...") {
		t.Errorf("loading view missing 'Analyzing risk...':\n%s", loadingView)
	}
	if !strings.Contains(loadingView, "[c] Risk:badge") {
		t.Errorf("loading view missing '[c] Risk:badge':\n%s", loadingView)
	}
	if !strings.Contains(loadingView, "Risk: analyzing...") {
		t.Errorf("loading view missing 'Risk: analyzing...':\n%s", loadingView)
	}

	deliverLogTestCmd(app, cmd)
	if loadCalls != 1 {
		t.Fatalf("expected RiskLoader called once, got %d", loadCalls)
	}
	if app.riskLoading || !app.riskLoaded {
		t.Errorf("expected riskLoading=false and riskLoaded=true after load, got loading=%v loaded=%v", app.riskLoading, app.riskLoaded)
	}
	if app.riskErr != nil {
		t.Errorf("expected riskErr=nil, got %v", app.riskErr)
	}

	loadedView := app.View()
	if strings.Contains(loadedView, "Analyzing risk...") {
		t.Errorf("loaded view should not contain 'Analyzing risk...':\n%s", loadedView)
	}

	// Verify tree badges: [!] for HIGH (pkg/, pkg/tree.go, root), [~] for MED (pkg/app.go), none for LOW (README.md).
	for _, line := range strings.Split(loadedView, "\n") {
		if strings.Contains(line, "tree.go") && strings.Contains(line, "files") {
			if !strings.Contains(line, "[!]") {
				t.Errorf("expected [!] badge on pkg/tree.go tree row: %q", line)
			}
			if strings.Contains(line, "5c/3a") {
				t.Errorf("expected no Nc/Na metrics in Badge mode: %q", line)
			}
		}
		if strings.Contains(line, "app.go") && strings.Contains(line, "files") {
			if !strings.Contains(line, "[~]") {
				t.Errorf("expected [~] badge on pkg/app.go tree row: %q", line)
			}
		}
		if strings.Contains(line, "README.md") && strings.Contains(line, "files") {
			if strings.Contains(line, "[!]") || strings.Contains(line, "[~]") {
				t.Errorf("expected no risk badge on LOW README.md tree row: %q", line)
			}
		}
	}

	// Navigate to pkg/tree.go and confirm detail header updated.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	fileView := app.View()
	wantHeader := "Risk: HIGH (12)  |  5 commits · 3 authors (Alice, Bob, Carol) · 2 fix, 1 revert  [last 90d]"
	if !strings.Contains(fileView, wantHeader) {
		t.Errorf("detail header missing %q:\n%s", wantHeader, fileView)
	}

	// Without RiskLoader: no riskLoading, no [c] Risk, no Analyzing risk...
	noRiskApp := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	if noRiskApp.riskLoading {
		t.Errorf("expected riskLoading=false when RiskLoader == nil")
	}
	noRiskView := noRiskApp.View()
	if strings.Contains(noRiskView, "Analyzing risk...") || strings.Contains(noRiskView, "[c] Risk") {
		t.Errorf("view without RiskLoader should omit risk footer hints:\n%s", noRiskView)
	}
}

func TestAppModel_RiskLoadedResortsAndPreservesCursor(t *testing.T) {
	for _, sortField := range []string{model.SortRisk, model.SortCommits} {
		t.Run("sort_"+sortField, func(t *testing.T) {
			report := createTestTreeReport()
			app := NewAppModel(report, Options{
				NoColor:   true,
				SortField: model.SortAdded,
				RiskLoader: func(_ context.Context) (model.RiskReport, error) {
					return model.RiskReport{}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
			// Activate risk mode (starts loading), then select desired risk sort field before response arrives.
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
			app.opts.SortField = sortField
			app.syncSortFieldsForRiskMode()

			// Move cursor to pkg/app.go (initially second child of pkg/).
			_ = moveToFilePath(t, app, "pkg/app.go")
			if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
				t.Fatalf("failed to select pkg/app.go")
			}

			// Deliver risk report where pkg/app.go has higher score and commits than pkg/tree.go.
			rep := model.RiskReport{
				Files: map[string]model.NodeRisk{
					"pkg/app.go":  {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh},
					"pkg/tree.go": {Commits: 2, Authors: 1, Score: 1, Level: model.RiskLow},
				},
				Dirs: map[string]model.NodeRisk{
					"pkg": {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh, HighFiles: 1},
					"":    {Commits: 10, Authors: 4, Score: 14, Level: model.RiskHigh, HighFiles: 1},
				},
			}
			_, _ = app.Update(riskLoadedMsg{report: rep})

			pkgNode := report.Root.Children[0]
			if pkgNode.Path != "pkg/" || len(pkgNode.Children) != 2 {
				t.Fatalf("unexpected pkg/ node structure: %+v", pkgNode)
			}
			if pkgNode.Children[0].Path != "pkg/app.go" {
				t.Errorf("expected pkg/app.go resorted to index 0, got %s", pkgNode.Children[0].Path)
			}
			if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
				t.Errorf("cursor lost selected node after resort: got %v, want pkg/app.go", curr)
			}
		})
	}
}

func TestAppModel_RiskErrorHandling(t *testing.T) {
	report := createTestTreeReport()
	// Add a parent directory with 0 direct files to verify fallback under error.
	parentDir := &model.TreeNode{
		Name:     "parent/",
		Path:     "parent/",
		IsDir:    true,
		Files:    1,
		Added:    10,
		Deleted:  0,
		Net:      10,
		Depth:    1,
		Expanded: true,
		Children: []*model.TreeNode{
			{
				Name:    "sub.go",
				Path:    "parent/sub.go",
				IsDir:   false,
				Files:   1,
				Added:   10,
				Deleted: 0,
				Net:     10,
				Depth:   2,
			},
		},
	}
	report.Root.Children = append(report.Root.Children, parentDir)

	app := NewAppModel(report, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return model.RiskReport{}, errors.New("risk analysis failed")
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	_, _ = app.Update(riskLoadedMsg{err: errors.New("risk analysis failed")})

	if app.riskLoading {
		t.Errorf("expected riskLoading=false after error")
	}
	if app.riskErr == nil {
		t.Fatalf("expected riskErr to be populated")
	}

	// File view shows Risk: unavailable.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	fileView := app.View()
	if !strings.Contains(fileView, "Risk: unavailable") {
		t.Errorf("file view missing 'Risk: unavailable':\n%s", fileView)
	}

	// Directory with direct FileDiffs falls back to plain "• path (+A / -D)".
	_ = moveToFilePath(t, app, "pkg/")
	dirView := app.View()
	if !strings.Contains(dirView, "Risk: unavailable") {
		t.Errorf("dir view missing 'Risk: unavailable':\n%s", dirView)
	}
	if !strings.Contains(dirView, "• pkg/tree.go (+60 / -10)") {
		t.Errorf("dir view missing plain fallback row:\n%s", dirView)
	}

	// Directory with 0 direct files falls back to "(No direct files in this directory)".
	_ = moveToFilePath(t, app, "parent/")
	parentView := app.View()
	if !strings.Contains(parentView, "Risk: unavailable") {
		t.Errorf("parent dir view missing 'Risk: unavailable':\n%s", parentView)
	}
	if !strings.Contains(parentView, "(No direct files in this directory)") {
		t.Errorf("parent dir view missing empty fallback:\n%s", parentView)
	}
}

func TestAppModel_RiskMetricsToggleKeyC(t *testing.T) {
	t.Run("three_stage_cycle_and_cache_reuse", func(t *testing.T) {
		loadCalls := 0
		rep := sampleRiskReport()
		report := createTestTreeReport()
		report.Root.Children = append(report.Root.Children, &model.TreeNode{
			Name:     "top/",
			Path:     "top/",
			IsDir:    true,
			Files:    1,
			Added:    20,
			Depth:    1,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "hot.go", Path: "top/hot.go", IsDir: false, Files: 1, Added: 20, Depth: 2},
			},
		})
		rep.Files["top/hot.go"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh}
		rep.Dirs["top"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 1}

		app := NewAppModel(report, Options{
			NoColor:   true,
			SortField: model.SortAdded,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return rep, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Initial: Off.
		if app.riskMode != riskModeOff || loadCalls != 0 {
			t.Fatalf("expected Off with 0 calls, got mode=%v calls=%d", app.riskMode, loadCalls)
		}
		if v := app.View(); strings.Contains(v, "5c/3a") || strings.Contains(v, "[!]") || strings.Contains(v, "Risk:") {
			t.Errorf("unexpected risk UI in Off mode:\n%s", v)
		}

		// 1st c: Off -> Badge (loads once).
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if app.riskMode != riskModeBadge {
			t.Fatalf("expected Badge mode, got %v", app.riskMode)
		}
		deliverLogTestCmd(app, cmd)
		if loadCalls != 1 {
			t.Fatalf("expected 1 load call, got %d", loadCalls)
		}
		badgeView := app.View()
		if !strings.Contains(badgeView, "[!]") || strings.Contains(badgeView, "5c/3a") || !strings.Contains(badgeView, "[c] Risk:badge") {
			t.Errorf("unexpected Badge mode view:\n%s", badgeView)
		}

		// 2nd c: Badge -> Full (no reload).
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 1 {
			t.Fatalf("expected cached transition without reload, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if app.riskMode != riskModeFull {
			t.Fatalf("expected Full mode, got %v", app.riskMode)
		}
		fullView := app.View()
		if !strings.Contains(fullView, "[!]") || !strings.Contains(fullView, "5c/3a") || !strings.Contains(fullView, "[c] Risk:full") {
			t.Errorf("unexpected Full mode view:\n%s", fullView)
		}

		// Select top/ while active: verify Top Risk Files shows.
		_ = moveToFilePath(t, app, "top/")
		if !strings.Contains(app.View(), "Top Risk Files:") {
			t.Errorf("expected Top Risk Files in Full mode for top/:\n%s", app.View())
		}

		// Switch sort to risk while active, then toggle back to Off: sort resets to added while keeping cursor on top/.
		app.opts.SortField = model.SortRisk
		app.syncSortFieldsForRiskMode()
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || app.riskMode != riskModeOff {
			t.Fatalf("expected Off mode without reload, got mode=%v cmd=%v", app.riskMode, cmd)
		}
		if app.opts.SortField != model.SortAdded {
			t.Errorf("expected SortField reset to added when leaving risk mode, got %q", app.opts.SortField)
		}
		if curr := app.currentNode(); curr == nil || curr.Path != "top/" {
			t.Errorf("expected cursor preserved on top/, got %v", curr)
		}
		offAgain := app.View()
		if strings.Contains(offAgain, "5c/3a") || strings.Contains(offAgain, "[!]") || strings.Contains(offAgain, "Top Risk Files:") || strings.Contains(offAgain, "Risk:") {
			t.Errorf("expected Off mode to hide all risk UI even when cached:\n%s", offAgain)
		}
		if !strings.Contains(offAgain, "(No direct files in this directory)") {
			t.Errorf("expected Off mode to restore original empty dir message:\n%s", offAgain)
		}

		// Check direct dir reverts to plain bullet format in Off mode.
		_ = moveToFilePath(t, app, "pkg/")
		pkgOff := app.View()
		if !strings.Contains(pkgOff, "• pkg/tree.go (+60 / -10)") || strings.Contains(pkgOff, "[!]") {
			t.Errorf("expected Off mode pkg/ to revert to plain bullets:\n%s", pkgOff)
		}

		// 4th c: Off -> Badge reuses cache with zero extra calls.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 1 {
			t.Fatalf("expected cache reuse on re-enabling risk mode, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if app.riskMode != riskModeBadge {
			t.Fatalf("expected Badge mode, got %v", app.riskMode)
		}
		if !strings.Contains(app.View(), "[!]") {
			t.Errorf("expected cached badges shown immediately:\n%s", app.View())
		}
	})

	t.Run("toggle_off_while_loading_caches_silently", func(t *testing.T) {
		loadCalls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				loadCalls++
				return sampleRiskReport(), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		// Off -> Badge (starts load) -> Full -> Off (still loading).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if app.riskMode != riskModeOff || !app.riskLoading {
			t.Fatalf("expected mode=Off loading=true, got mode=%v loading=%v", app.riskMode, app.riskLoading)
		}
		// Now deliver result while Off.
		_, _ = app.Update(riskLoadedMsg{report: sampleRiskReport()})
		if app.riskMode != riskModeOff || app.riskLoading || !app.riskLoaded {
			t.Fatalf("expected silent cache in Off mode, got mode=%v loading=%v loaded=%v", app.riskMode, app.riskLoading, app.riskLoaded)
		}
		if v := app.View(); strings.Contains(v, "[!]") || strings.Contains(v, "Risk:") {
			t.Errorf("expected Off UI unaffected by late riskLoadedMsg:\n%s", v)
		}
		// Re-entering Badge shows cached result immediately without calling loader again.
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || loadCalls != 0 {
			t.Fatalf("expected instant cached display, got cmd=%v calls=%d", cmd, loadCalls)
		}
		if !strings.Contains(app.View(), "[!]") {
			t.Errorf("expected cached badge on re-enable:\n%s", app.View())
		}
	})

	t.Run("without_RiskLoader_noop", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		if cmd != nil || app.riskMode != riskModeOff {
			t.Errorf("expected c key to be a no-op when RiskLoader == nil")
		}
	})
}

func TestAppModel_RiskDetailHeaderLineCountAndPaneHeight(t *testing.T) {
	fileNode := &model.TreeNode{Name: "a.go", Path: "pkg/a.go", IsDir: false}
	withRisk := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return sampleRiskReport(), nil
		},
	})
	withoutRisk := NewAppModel(createTestTreeReport(), Options{NoColor: true})

	// When riskMode is Off, header line count remains 4 even with RiskLoader != nil.
	if got := withRisk.detailHeaderLineCount(fileNode); got != 4 {
		t.Errorf("withRisk(Off).detailHeaderLineCount(file) = %d, want 4", got)
	}
	_, _ = withRisk.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if got := withRisk.detailHeaderLineCount(fileNode); got != 5 {
		t.Errorf("withRisk(Badge).detailHeaderLineCount(file) = %d, want 5", got)
	}
	if got := withRisk.detailHeaderLineCount(nil); got != 4 {
		t.Errorf("withRisk(Badge).detailHeaderLineCount(nil) = %d, want 4", got)
	}
	if got := withoutRisk.detailHeaderLineCount(fileNode); got != 4 {
		t.Errorf("withoutRisk.detailHeaderLineCount(file) = %d, want 4", got)
	}

	diffText := "@@ -1,3 +1,3 @@\n ctx\n-old\n+new\n"
	blameData := model.FileBlame{
		Path:          "pkg/tree.go",
		IsWorkingTree: true,
		OldLines: []model.BlameLine{
			{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
			{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		},
		SourceLines: []model.SourceBlameLine{
			{LineNo: 1, Text: "ctx", Blame: model.BlameLine{Hash: "abcdef1", FullHash: "abcdef1234567890", AuthorName: "Alice"}},
			{LineNo: 2, Text: "new", IsLocal: true},
		},
	}
	commitInfo := model.CommitInfo{
		Hash:       "abcdef1234567890",
		ShortHash:  "abcdef1",
		AuthorName: "Alice",
		Date:       time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
		Message:    "fix: sample commit\n\nline 1\nline 2\nline 3\nline 4",
	}
	logData := model.PathLog{
		Entries: []model.LogEntry{
			{Hash: "abcdef1234567890", ShortHash: "abcdef1", AuthorName: "Alice", Date: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), Subject: "fix: log entry", Message: "fix: log entry\nbody", StatsLoaded: true, FilesChanged: 1, Added: 2, Deleted: 1},
		},
	}

	makeRiskApp := func() *AppModel {
		rep := createTestTreeReport()
		// Add a parent dir with 0 direct files and 1 HIGH descendant for Top Risk Files check.
		rep.Root.Children = append(rep.Root.Children, &model.TreeNode{
			Name:     "top/",
			Path:     "top/",
			IsDir:    true,
			Files:    1,
			Added:    20,
			Depth:    1,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "hot.go", Path: "top/hot.go", IsDir: false, Files: 1, Added: 20, Depth: 2},
			},
		})
		riskRep := sampleRiskReport()
		riskRep.Files["top/hot.go"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh}
		riskRep.Dirs["top"] = model.NodeRisk{Commits: 5, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 1}

		app := NewAppModel(rep, Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: diffText}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return blameData, nil
			},
			CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
				return commitInfo, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return logData, nil
			},
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return riskRep, nil
			},
		})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		deliverLogTestCmd(app, cmd)
		return app
	}

	dims := []struct {
		w int
		h int
	}{
		{80, 11}, {160, 11}, {211, 11},
		{80, 12}, {160, 12},
		{80, 16}, {160, 30}, {211, 30},
	}

	modes := []struct {
		name  string
		setup func(t *testing.T, app *AppModel)
	}{
		{
			name: "diff",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			},
		},
		{
			name: "blame",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "log_oneline",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "log_detail",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "commit_detail_open",
			setup: func(t *testing.T, app *AppModel) {
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
				deliverLogTestCmd(app, cmd)
			},
		},
		{
			name: "dir_direct_files",
			setup: func(t *testing.T, app *AppModel) {
				_ = moveToFilePath(t, app, "pkg/")
			},
		},
		{
			name: "dir_top_risk_files",
			setup: func(t *testing.T, app *AppModel) {
				_ = moveToFilePath(t, app, "top/")
			},
		},
	}

	for _, mode := range modes {
		for _, d := range dims {
			t.Run(fmt.Sprintf("%s_w%d_h%d", mode.name, d.w, d.h), func(t *testing.T) {
				app := makeRiskApp()
				_, _ = app.Update(tea.WindowSizeMsg{Width: d.w, Height: d.h})
				mode.setup(t, app)
				contentHeight, _, _, rightInnerWidth := app.paneDimensions()
				detail := app.renderDetailPane(rightInnerWidth, contentHeight)
				gotLines := len(strings.Split(detail, "\n"))
				if gotLines > contentHeight {
					t.Errorf("right pane overflowed contentHeight: got %d lines, contentHeight=%d (w=%d, h=%d, mode=%s)\n%s",
						gotLines, contentHeight, d.w, d.h, mode.name, detail)
				}
			})
		}
	}
}

func TestAppModel_RiskHeaderLineFormattingAndTruncation(t *testing.T) {
	t.Run("formatting_variants", func(t *testing.T) {
		tests := []struct {
			name        string
			node        *model.TreeNode
			report      model.RiskReport
			wantExact   string
			wantMissing []string
		}{
			{
				name: "missing_node_risk",
				node: &model.TreeNode{Path: "missing.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{},
				},
				wantExact: "Risk: -",
			},
			{
				name: "low_singular_no_fix_revert_no_window",
				node: &model.TreeNode{Path: "a.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"a.go": {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, Score: 0, Level: model.RiskLow},
					},
				},
				wantExact:   "Risk: LOW (0)  |  1 commit · 1 author (Alice)",
				wantMissing: []string{"fix", "revert", "…", "["},
			},
			{
				name: "risk_none_defaults_to_LOW",
				node: &model.TreeNode{Path: "none.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"none.go": {Commits: 0, Authors: 0, Score: 0, Level: model.RiskNone},
					},
				},
				wantExact: "Risk: LOW (0)  |  0 commits · 0 authors",
			},
			{
				name: "med_three_authors_exact_no_ellipsis_only_fix",
				node: &model.TreeNode{Path: "b.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "last 30d",
					Files: map[string]model.NodeRisk{
						"b.go": {Commits: 2, Authors: 3, AuthorNames: []string{"Alice", "Bob", "Carol"}, FixCommits: 2, Score: 5, Level: model.RiskMedium},
					},
				},
				wantExact:   "Risk: MED (5)  |  2 commits · 3 authors (Alice, Bob, Carol) · 2 fix  [last 30d]",
				wantMissing: []string{"revert", "…"},
			},
			{
				name: "high_four_authors_truncated_only_revert",
				node: &model.TreeNode{Path: "c.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "last 90d, 200 commits cap",
					Files: map[string]model.NodeRisk{
						"c.go": {Commits: 6, Authors: 4, AuthorNames: []string{"Alice", "Bob", "Carol", "Dave"}, RevertCommits: 1, Score: 9, Level: model.RiskHigh},
					},
				},
				wantExact:   "Risk: HIGH (9)  |  6 commits · 4 authors (Alice, Bob, Carol, …) · 1 revert  [last 90d, 200 commits cap]",
				wantMissing: []string{"fix", "Dave"},
			},
			{
				name: "authors_total_greater_than_names_len",
				node: &model.TreeNode{Path: "d.go", IsDir: false},
				report: model.RiskReport{
					Files: map[string]model.NodeRisk{
						"d.go": {Commits: 4, Authors: 5, AuthorNames: []string{"Alice", "Bob"}, Score: 5, Level: model.RiskMedium},
					},
				},
				wantExact: "Risk: MED (5)  |  4 commits · 5 authors (Alice, Bob, …)",
			},
			{
				name: "dir_high_and_med_counts",
				node: &model.TreeNode{Path: "pkg/", IsDir: true},
				report: model.RiskReport{
					Dirs: map[string]model.NodeRisk{
						"pkg": {Commits: 4, Authors: 2, AuthorNames: []string{"Alice", "Bob"}, FixCommits: 1, RevertCommits: 1, Score: 8, Level: model.RiskHigh, HighFiles: 2, MedFiles: 1},
					},
				},
				wantExact: "Risk: HIGH (2 high, 1 med)  |  4 commits · 2 authors (Alice, Bob) · 1 fix, 1 revert",
			},
			{
				name: "dir_zero_counts_omitted",
				node: &model.TreeNode{Path: "docs/", IsDir: true},
				report: model.RiskReport{
					Dirs: map[string]model.NodeRisk{
						"docs": {Commits: 1, Authors: 1, AuthorNames: []string{"Alice"}, Score: 1, Level: model.RiskLow},
					},
				},
				wantExact: "Risk: LOW  |  1 commit · 1 author (Alice)",
			},
			{
				name: "sanitizes_ansi_in_author_and_window_label",
				node: &model.TreeNode{Path: "sec.go", IsDir: false},
				report: model.RiskReport{
					WindowLabel: "win\x1b[31m90d\x1b[0m",
					Files: map[string]model.NodeRisk{
						"sec.go": {Commits: 1, Authors: 1, AuthorNames: []string{"\x1b]0;evil\x07Eve"}, Score: 0, Level: model.RiskLow},
					},
				},
				wantExact: "Risk: LOW (0)  |  1 commit · 1 author (Eve)  [win90d]",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				rep := tc.report
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					RiskLoader: func(_ context.Context) (model.RiskReport, error) {
						return rep, nil
					},
				})
				app.riskLoading = false
				app.riskReport = &rep
				got := app.renderRiskHeaderLine(tc.node, 140)
				if got != tc.wantExact {
					t.Errorf("renderRiskHeaderLine() = %q, want %q", got, tc.wantExact)
				}
				for _, m := range tc.wantMissing {
					if strings.Contains(got, m) {
						t.Errorf("renderRiskHeaderLine() unexpectedly contained %q in %q", m, got)
					}
				}
			})
		}
	})

	t.Run("narrow_width_ansi_safe_truncation", func(t *testing.T) {
		setTrueColorProfile(t)
		rep := sampleRiskReport()
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return rep, nil
			},
		})
		app.riskLoading = false
		app.riskReport = &rep
		node := &model.TreeNode{Path: "pkg/tree.go", IsDir: false}

		for _, w := range []int{4, 9, 10, 20, 40, 80} {
			line := app.renderRiskHeaderLine(node, w)
			assertValidANSISequences(t, line)
			plain := ansiEscapePattern.ReplaceAllString(line, "")
			if gotW := lipgloss.Width(plain); gotW > w {
				t.Errorf("width=%d: rendered plain width %d exceeds limit (%q)", w, gotW, plain)
			}
		}
	})
}

func TestAppModel_RiskDirectoryViewDirectAndTopRiskFiles(t *testing.T) {
	rep := &model.TreeReport{
		Target: ".",
		Root: &model.TreeNode{
			Name:     ".",
			Path:     ".",
			IsDir:    true,
			Files:    6,
			Added:    100,
			Deleted:  20,
			Net:      80,
			Expanded: true,
			Children: []*model.TreeNode{
				{
					Name:     "direct/",
					Path:     "direct/",
					IsDir:    true,
					Files:    3,
					Added:    60,
					Deleted:  10,
					Net:      50,
					Depth:    1,
					Expanded: false,
					FileDiffs: []model.FileDiff{
						{Path: "direct/low.go", Added: 10, Deleted: 2},
						{Path: "direct/med.go", Added: 20, Deleted: 3},
						{Path: "direct/high.go", Added: 30, Deleted: 5},
					},
				},
				{
					Name:     "parent/",
					Path:     "parent/",
					IsDir:    true,
					Files:    3,
					Added:    40,
					Deleted:  10,
					Net:      30,
					Depth:    1,
					Expanded: true,
					Children: []*model.TreeNode{
						{Name: "low.go", Path: "parent/low.go", IsDir: false, Added: 5, Deleted: 0, Depth: 2},
						{Name: "sub1/med.go", Path: "parent/sub1/med.go", IsDir: false, Added: 15, Deleted: 5, Depth: 2},
						{Name: "sub2/high.go", Path: "parent/sub2/high.go", IsDir: false, Added: 20, Deleted: 5, Depth: 2},
					},
				},
				{
					Name:     "quiet/",
					Path:     "quiet/",
					IsDir:    true,
					Files:    1,
					Added:    5,
					Depth:    1,
					Expanded: true,
					Children: []*model.TreeNode{
						{Name: "calm.go", Path: "quiet/calm.go", IsDir: false, Added: 5, Depth: 2},
					},
				},
			},
		},
	}

	riskRep := model.RiskReport{
		Files: map[string]model.NodeRisk{
			"direct/low.go":       {Commits: 0, Authors: 0, Score: 0, Level: model.RiskLow},
			"direct/med.go":       {Commits: 7, Authors: 2, Score: 5, Level: model.RiskMedium},
			"direct/high.go":      {Commits: 5, Authors: 3, FixCommits: 2, RevertCommits: 1, Score: 11, Level: model.RiskHigh},
			"parent/low.go":       {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
			"parent/sub1/med.go":  {Commits: 3, Authors: 2, Score: 4, Level: model.RiskMedium},
			"parent/sub2/high.go": {Commits: 6, Authors: 3, FixCommits: 1, Score: 8, Level: model.RiskHigh},
			"quiet/calm.go":       {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
		},
		Dirs: map[string]model.NodeRisk{
			"direct": {Commits: 7, Authors: 3, Score: 11, Level: model.RiskHigh, HighFiles: 1, MedFiles: 1},
			"parent": {Commits: 6, Authors: 3, Score: 8, Level: model.RiskHigh, HighFiles: 1, MedFiles: 1},
			"quiet":  {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
		},
	}

	app := NewAppModel(rep, Options{
		NoColor:   true,
		SortField: model.SortAdded,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	deliverLogTestCmd(app, cmd)
	app.opts.SortField = model.SortRisk
	app.syncSortFieldsForRiskMode()

	// 1. Direct FileDiffs sorted by risk: high (score 11), med (score 5), low (score 0).
	_ = moveToFilePath(t, app, "direct/")
	directView := app.renderDetailPane(100, 20)
	highIdx := strings.Index(directView, "[!] direct/high.go (+30 / -5)  5 commits · 3 authors · 2 fix, 1 revert")
	medIdx := strings.Index(directView, "[~] direct/med.go (+20 / -3)  7 commits · 2 authors")
	lowIdx := strings.Index(directView, "• direct/low.go (+10 / -2)")
	if highIdx < 0 || medIdx < 0 || lowIdx < 0 {
		t.Fatalf("missing expected direct file rows in:\n%s", directView)
	}
	if !(highIdx < medIdx && medIdx < lowIdx) {
		t.Errorf("expected SortRisk order high < med < low, got indices (%d, %d, %d)\n%s", highIdx, medIdx, lowIdx, directView)
	}

	// Switch to SortCommits: med (7c) should appear before high (5c) and low (0c).
	app.opts.SortField = model.SortCommits
	directCommitsView := app.renderDetailPane(100, 20)
	if strings.Index(directCommitsView, "direct/med.go") >= strings.Index(directCommitsView, "direct/high.go") {
		t.Errorf("expected SortCommits to place med (7c) before high (5c):\n%s", directCommitsView)
	}

	// 2. Parent directory with 0 direct files shows Top Risk Files (only MED/HIGH, relative path, score desc).
	_ = moveToFilePath(t, app, "parent/")
	parentView := app.renderDetailPane(100, 20)
	if !strings.Contains(parentView, "Top Risk Files:") {
		t.Fatalf("expected 'Top Risk Files:' heading:\n%s", parentView)
	}
	pHigh := strings.Index(parentView, "[!] sub2/high.go (+20 / -5)  6 commits · 3 authors · 1 fix")
	pMed := strings.Index(parentView, "[~] sub1/med.go (+15 / -5)  3 commits · 2 authors")
	if pHigh < 0 || pMed < 0 || pHigh >= pMed {
		t.Errorf("expected Top Risk Files sorted high then med with relative paths:\n%s", parentView)
	}
	if strings.Contains(parentView, "low.go") {
		t.Errorf("expected LOW descendant excluded from Top Risk Files:\n%s", parentView)
	}

	// Verify singular form ("1 commit · 1 author") in right-pane directory row.
	singularRow := app.renderDirectoryRiskFileRow(
		model.FileDiff{Path: "direct/one.go", Added: 5, Deleted: 1},
		model.NodeRisk{Commits: 1, Authors: 1, FixCommits: 1, Score: 2, Level: model.RiskLow},
		"",
		100,
	)
	if !strings.Contains(singularRow, "1 commit · 1 author · 1 fix") {
		t.Errorf("expected singular commit/author wording, got %q", singularRow)
	}

	// 3. Parent directory with 0 direct files and no MED/HIGH descendants shows empty fallback.
	_ = moveToFilePath(t, app, "quiet/")
	quietView := app.renderDetailPane(100, 20)
	if !strings.Contains(quietView, "(No direct files in this directory)") {
		t.Errorf("expected empty fallback when no MED/HIGH descendants:\n%s", quietView)
	}
}

func TestAppModel_RiskSortCyclingAndOrdering(t *testing.T) {
	t.Run("s_key_cycling_without_RiskLoader", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		want := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortAdded}
		for i, w := range want {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}
	})

	t.Run("s_key_cycling_with_RiskLoader_does_not_mutate_default", func(t *testing.T) {
		origLen := len(defaultSortFields)
		origLast := defaultSortFields[origLen-1]

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return model.RiskReport{}, nil
			},
		})
		// While riskMode is Off, s cycles only the 6 standard fields.
		wantOff := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortAdded}
		for i, w := range wantOff {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("Off step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}

		// Enable risk mode: s now includes risk and commits.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
		want := []string{model.SortDeleted, model.SortNet, model.SortPercent, model.SortFiles, model.SortPath, model.SortRisk, model.SortCommits, model.SortAdded}
		for i, w := range want {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
			if app.opts.SortField != w {
				t.Errorf("ON step %d: SortField = %q, want %q", i, app.opts.SortField, w)
			}
		}

		if len(defaultSortFields) != origLen || defaultSortFields[origLen-1] != origLast {
			t.Errorf("defaultSortFields was mutated: %v", defaultSortFields)
		}
	})

	t.Run("sortTreeChildrenWithRisk_ordering_and_reverse", func(t *testing.T) {
		dirA := &model.TreeNode{Name: "a/", Path: "a/", IsDir: true}
		dirB := &model.TreeNode{Name: "b/", Path: "b/", IsDir: true}
		fileTie1 := &model.TreeNode{Name: "f1.go", Path: "f1.go", IsDir: false, Added: 10}
		fileTie2 := &model.TreeNode{Name: "f2.go", Path: "f2.go", IsDir: false, Added: 50}
		fileHigh := &model.TreeNode{Name: "f3.go", Path: "f3.go", IsDir: false, Added: 5}
		fileCommitTop := &model.TreeNode{Name: "f4.go", Path: "f4.go", IsDir: false, Added: 1}

		risks := map[string]model.NodeRisk{
			"a/":    {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 2},
			"b/":    {Score: 8, Level: model.RiskHigh, HighFiles: 1, Commits: 2, Authors: 3},
			"f1.go": {Score: 3, Level: model.RiskMedium, Commits: 2, Authors: 1},
			"f2.go": {Score: 3, Level: model.RiskMedium, Commits: 2, Authors: 1},
			"f3.go": {Score: 9, Level: model.RiskHigh, Commits: 5, Authors: 2},
			"f4.go": {Score: 2, Level: model.RiskLow, Commits: 10, Authors: 1},
		}
		lookup := func(n *model.TreeNode) (model.NodeRisk, bool) {
			r, ok := risks[n.Path]
			return r, ok
		}

		namesOf := func(nodes []*model.TreeNode) string {
			out := make([]string, len(nodes))
			for i, n := range nodes {
				out[i] = n.Name
			}
			return strings.Join(out, ",")
		}

		// SortRisk desc (dirs first, tie-break f2 before f1 by Added+Deleted).
		nodes := []*model.TreeNode{fileTie1, dirA, fileCommitTop, fileTie2, fileHigh, dirB}
		sortTreeChildrenWithRisk(nodes, model.SortRisk, false, lookup)
		if got, want := namesOf(nodes), "b/,a/,f3.go,f2.go,f1.go,f4.go"; got != want {
			t.Errorf("SortRisk desc = %q, want %q", got, want)
		}

		// SortRisk reverse (dirs STILL first, reversed within dirs and files).
		sortTreeChildrenWithRisk(nodes, model.SortRisk, true, lookup)
		if got, want := namesOf(nodes), "a/,b/,f4.go,f1.go,f2.go,f3.go"; got != want {
			t.Errorf("SortRisk rev = %q, want %q", got, want)
		}

		// SortCommits desc (dirs first: a/ 4c > b/ 2c; files: f4 10c > f3 5c > f1/f2 2c alpha).
		sortTreeChildrenWithRisk(nodes, model.SortCommits, false, lookup)
		if got, want := namesOf(nodes), "a/,b/,f4.go,f3.go,f1.go,f2.go"; got != want {
			t.Errorf("SortCommits desc = %q, want %q", got, want)
		}

		// SortCommits reverse (dirs STILL first).
		sortTreeChildrenWithRisk(nodes, model.SortCommits, true, lookup)
		if got, want := namesOf(nodes), "b/,a/,f2.go,f1.go,f3.go,f4.go"; got != want {
			t.Errorf("SortCommits rev = %q, want %q", got, want)
		}

		// nil lookup safety.
		sortTreeChildrenWithRisk(nodes, model.SortRisk, false, nil)
		if !nodes[0].IsDir || !nodes[1].IsDir {
			t.Errorf("expected dirs-first even with nil riskLookup, got %q", namesOf(nodes))
		}
	})
}

func TestAppModel_RiskNoColorAndHelpOverlay(t *testing.T) {
	rep := createTestTreeReport()
	rep.Root.Children = append(rep.Root.Children, &model.TreeNode{
		Name:     "parent/",
		Path:     "parent/",
		IsDir:    true,
		Files:    1,
		Added:    20,
		Depth:    1,
		Expanded: true,
		Children: []*model.TreeNode{
			{Name: "hot.go", Path: "parent/hot.go", IsDir: false, Added: 20, Depth: 2},
		},
	})
	riskRep := sampleRiskReport()
	riskRep.Files["parent/hot.go"] = model.NodeRisk{Commits: 4, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh}
	riskRep.Dirs["parent"] = model.NodeRisk{Commits: 4, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh, HighFiles: 1}

	app := NewAppModel(rep, Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x\n"}, nil
		},
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})

	// Enable risk mode (Badge), deliver risk report, then cycle to Full.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if ansiEscapePattern.MatchString(app.View()) {
		t.Errorf("expected zero ANSI escapes in NoColor loading view")
	}
	_, _ = app.Update(riskLoadedMsg{report: riskRep})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})

	for _, path := range []string{"pkg/tree.go", "pkg/", "parent/"} {
		deliverLogTestCmd(app, moveToFilePath(t, app, path))
		view := app.View()
		if ansiEscapePattern.MatchString(view) {
			t.Errorf("expected zero ANSI escapes in NoColor view for %s", path)
		}
	}

	// Help overlay: zero ANSI escapes and documents 'c' 3-stage cycle and 'risk, commits' sort fields.
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 70})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	helpView := app.View()
	if ansiEscapePattern.MatchString(helpView) {
		t.Errorf("expected zero ANSI escapes in NoColor help overlay")
	}
	if !strings.Contains(helpView, "Cycle risk display (Off → Badge → Badge+Churn) in Tree pane") {
		t.Errorf("help overlay missing c cycle description:\n%s", helpView)
	}
	if !strings.Contains(helpView, "risk, commits") {
		t.Errorf("help overlay missing 'risk, commits' sort fields:\n%s", helpView)
	}
}

func TestAppModel_RiskDirectoryTruncationAtNarrow80(t *testing.T) {
	makeReport := func() (*model.TreeReport, model.RiskReport) {
		rep := &model.TreeReport{
			Target: ".",
			Summary: model.Summary{
				TotalFiles:   10,
				TotalAdded:   200,
				TotalDeleted: 40,
				Net:          160,
			},
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    10,
				Added:    200,
				Deleted:  40,
				Net:      160,
				Expanded: true,
				Children: []*model.TreeNode{
					{
						Name:     "direct/",
						Path:     "direct/",
						IsDir:    true,
						Files:    5,
						Added:    100,
						Deleted:  20,
						Net:      80,
						Depth:    1,
						Expanded: false,
						FileDiffs: []model.FileDiff{
							{Path: "direct/very_long_file_name_alpha.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_bravo.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_charlie.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_delta.go", Added: 20, Deleted: 4},
							{Path: "direct/very_long_file_name_echo.go", Added: 20, Deleted: 4},
						},
					},
					{
						Name:     "parent/",
						Path:     "parent/",
						IsDir:    true,
						Files:    5,
						Added:    100,
						Deleted:  20,
						Net:      80,
						Depth:    1,
						Expanded: false,
						Children: []*model.TreeNode{
							{Name: "h1.go", Path: "parent/deep/sub/very_long_hotspot_one.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "h2.go", Path: "parent/deep/sub/very_long_hotspot_two.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m1.go", Path: "parent/deep/sub/very_long_medium_one.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m2.go", Path: "parent/deep/sub/very_long_medium_two.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
							{Name: "m3.go", Path: "parent/deep/sub/very_long_medium_three.go", IsDir: false, Added: 20, Deleted: 4, Depth: 2},
						},
					},
				},
			},
		}
		riskRep := model.RiskReport{
			WindowLabel: "last 90d",
			Files: map[string]model.NodeRisk{
				"direct/very_long_file_name_alpha.go":       {Commits: 8, Authors: 4, FixCommits: 2, RevertCommits: 1, Score: 12, Level: model.RiskHigh},
				"direct/very_long_file_name_bravo.go":       {Commits: 6, Authors: 3, FixCommits: 1, Score: 8, Level: model.RiskHigh},
				"direct/very_long_file_name_charlie.go":     {Commits: 4, Authors: 2, Score: 4, Level: model.RiskMedium},
				"direct/very_long_file_name_delta.go":       {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
				"direct/very_long_file_name_echo.go":        {Commits: 1, Authors: 1, Score: 0, Level: model.RiskLow},
				"parent/deep/sub/very_long_hotspot_one.go":  {Commits: 7, Authors: 3, FixCommits: 2, Score: 9, Level: model.RiskHigh},
				"parent/deep/sub/very_long_hotspot_two.go":  {Commits: 5, Authors: 3, FixCommits: 1, Score: 7, Level: model.RiskHigh},
				"parent/deep/sub/very_long_medium_one.go":   {Commits: 3, Authors: 2, Score: 3, Level: model.RiskMedium},
				"parent/deep/sub/very_long_medium_two.go":   {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
				"parent/deep/sub/very_long_medium_three.go": {Commits: 2, Authors: 2, Score: 3, Level: model.RiskMedium},
			},
			Dirs: map[string]model.NodeRisk{
				"":       {Commits: 10, Authors: 4, Score: 12, Level: model.RiskHigh, HighFiles: 4, MedFiles: 5},
				"direct": {Commits: 8, Authors: 4, Score: 12, Level: model.RiskHigh, HighFiles: 2, MedFiles: 2},
				"parent": {Commits: 7, Authors: 3, Score: 9, Level: model.RiskHigh, HighFiles: 2, MedFiles: 3},
			},
		}
		return rep, riskRep
	}

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			rep, riskRep := makeReport()
			app := NewAppModel(rep, Options{
				NoColor:   noColor,
				SortField: model.SortAdded,
				RiskLoader: func(_ context.Context) (model.RiskReport, error) {
					return riskRep, nil
				},
			})
			// Width=80, Height=14 => contentHeight=8, rightInnerWidth=23 (tree focus).
			_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 14})
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
			deliverLogTestCmd(app, cmd)
			app.opts.SortField = model.SortRisk
			app.syncSortFieldsForRiskMode()

			contentHeight, _, _, rightInnerWidth := app.paneDimensions()
			if contentHeight != 8 || rightInnerWidth != 23 {
				t.Fatalf("unexpected dims at 80x14: contentHeight=%d rightInnerWidth=%d", contentHeight, rightInnerWidth)
			}

			for _, tc := range []struct {
				name     string
				path     string
				wantHead string
			}{
				{name: "direct_file_diffs", path: "direct/"},
				{name: "top_risk_files", path: "parent/", wantHead: "Top Risk Files:"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					_ = moveToFilePath(t, app, tc.path)
					detail := app.renderDetailPane(rightInnerWidth, contentHeight)
					if noColor {
						if ansiEscapePattern.MatchString(detail) {
							t.Errorf("unexpected ANSI escapes in NoColor detail pane:\n%q", detail)
						}
					} else {
						assertValidANSISequences(t, detail)
					}
					detailLines := strings.Split(detail, "\n")
					if len(detailLines) > contentHeight {
						t.Errorf("detail height overflow: got %d lines, max %d:\n%s", len(detailLines), contentHeight, detail)
					}
					for i, line := range detailLines {
						plain := ansiEscapePattern.ReplaceAllString(line, "")
						if w := lipgloss.Width(plain); w > rightInnerWidth {
							t.Errorf("line %d width=%d exceeds rightInnerWidth=%d (%q)", i, w, rightInnerWidth, plain)
						}
					}
					plainDetail := ansiEscapePattern.ReplaceAllString(detail, "")
					if tc.wantHead != "" && !strings.Contains(plainDetail, tc.wantHead) {
						t.Errorf("missing %q in:\n%s", tc.wantHead, plainDetail)
					}
					if !strings.Contains(plainDetail, "  ... (more files trun…") {
						t.Errorf("expected truncation marker in:\n%s", plainDetail)
					}

					fullView := app.View()
					if noColor {
						if ansiEscapePattern.MatchString(fullView) {
							t.Errorf("unexpected ANSI escapes in NoColor full View")
						}
					} else {
						assertValidANSISequences(t, fullView)
					}
					if gotRows := len(strings.Split(fullView, "\n")); gotRows > 14 {
						t.Errorf("full View height overflow: got %d rows, want <= 14", gotRows)
					}
				})
			}

			// Boundary heights: exact-fit (no truncation marker) and header-only height (no heading overflow).
			_ = moveToFilePath(t, app, "parent/")
			exactLines := strings.Split(app.renderDetailPane(rightInnerWidth, 11), "\n")
			if len(exactLines) != 11 {
				t.Errorf("exact-fit Top Risk Files len=%d, want 11", len(exactLines))
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(strings.Join(exactLines, "\n"), ""), "more files trunc") {
				t.Errorf("did not expect truncation marker when all 5 Top Risk Files fit exactly")
			}

			tight := app.renderDetailPane(rightInnerWidth, 6)
			if len(strings.Split(tight, "\n")) > 6 {
				t.Errorf("tight Top Risk Files overflowed height=6:\n%s", tight)
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(tight, ""), "Top Risk Files:") {
				t.Errorf("expected Top Risk Files heading suppressed when only 1 body line remains")
			}

			_ = moveToFilePath(t, app, "direct/")
			exactDirect := strings.Split(app.renderDetailPane(rightInnerWidth, 10), "\n")
			if len(exactDirect) != 10 {
				t.Errorf("exact-fit direct FileDiffs len=%d, want 10", len(exactDirect))
			}
			if strings.Contains(ansiEscapePattern.ReplaceAllString(strings.Join(exactDirect, "\n"), ""), "more files trunc") {
				t.Errorf("did not expect truncation marker when all 5 direct FileDiffs fit exactly")
			}

			// renderDirectoryRiskFileRow width <= prefixWidth for badged and unbadged rows.
			for _, w := range []int{1, 2, 3, 4} {
				highRow := app.renderDirectoryRiskFileRow(
					model.FileDiff{Path: "direct/a.go", Added: 1, Deleted: 1},
					model.NodeRisk{Level: model.RiskHigh, Score: 9},
					"",
					w,
				)
				lowRow := app.renderDirectoryRiskFileRow(
					model.FileDiff{Path: "direct/a.go", Added: 1, Deleted: 1},
					model.NodeRisk{Level: model.RiskLow, Score: 0},
					"",
					w,
				)
				if !noColor {
					assertValidANSISequences(t, highRow)
					assertValidANSISequences(t, lowRow)
				}
				if got := lipgloss.Width(ansiEscapePattern.ReplaceAllString(highRow, "")); got > w {
					t.Errorf("highRow width=%d exceeded limit %d (%q)", got, w, highRow)
				}
				if got := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lowRow, "")); got > w {
					t.Errorf("lowRow width=%d exceeded limit %d (%q)", got, w, lowRow)
				}
			}
		})
	}
}

func TestAppModel_SortFileDiffsForDetail_AllTieBreakersAndReverse(t *testing.T) {
	pathsOf := func(diffs []model.FileDiff) string {
		out := make([]string, len(diffs))
		for i, d := range diffs {
			out[i] = d.Path
		}
		return strings.Join(out, ",")
	}

	riskRep := model.RiskReport{
		Files: map[string]model.NodeRisk{
			// SortRisk chain:
			// 1) score_top (Score=10)
			// 2) lvl_high (Score=5, Level=RiskHigh synthetic)
			// 3) lvl_med_commits_hi (Score=5, Level=RiskMedium, Commits=7)
			// 4) diff_hi (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=120)
			// 5) path_a (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=40, Path=a.go)
			// 6) path_b (Score=5, Level=RiskMedium, Commits=4, Added+Deleted=40, Path=b.go)
			"score_top.go":  {Score: 10, Level: model.RiskHigh, Commits: 1, Authors: 1},
			"lvl_high.go":   {Score: 5, Level: model.RiskHigh, Commits: 1, Authors: 1},
			"commits_hi.go": {Score: 5, Level: model.RiskMedium, Commits: 7, Authors: 1},
			"diff_hi.go":    {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			"a.go":          {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			"b.go":          {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 1},
			// SortCommits chain:
			// 1) c_top (Commits=9)
			// 2) a_hi (Commits=5, Authors=4)
			// 3) s_hi (Commits=5, Authors=2, Score=8)
			// 4) c.go (Commits=5, Authors=2, Score=3, Path=c.go)
			// 5) d.go (Commits=5, Authors=2, Score=3, Path=d.go)
			"c_top.go": {Commits: 9, Authors: 1, Score: 1, Level: model.RiskLow},
			"a_hi.go":  {Commits: 5, Authors: 4, Score: 1, Level: model.RiskLow},
			"s_hi.go":  {Commits: 5, Authors: 2, Score: 8, Level: model.RiskHigh},
			"c.go":     {Commits: 5, Authors: 2, Score: 3, Level: model.RiskMedium},
			"d.go":     {Commits: 5, Authors: 2, Score: 3, Level: model.RiskMedium},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	app.riskMode = riskModeBadge
	app.riskReport = &riskRep

	t.Run("SortRisk_desc_and_reverse", func(t *testing.T) {
		base := []model.FileDiff{
			{Path: "b.go", Added: 20, Deleted: 20},
			{Path: "diff_hi.go", Added: 100, Deleted: 20},
			{Path: "score_top.go", Added: 1, Deleted: 0},
			{Path: "a.go", Added: 20, Deleted: 20},
			{Path: "lvl_high.go", Added: 1, Deleted: 0},
			{Path: "commits_hi.go", Added: 1, Deleted: 0},
		}

		app.opts.SortField = model.SortRisk
		app.opts.Reverse = false
		desc := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(desc)
		if got, want := pathsOf(desc), "score_top.go,lvl_high.go,commits_hi.go,diff_hi.go,a.go,b.go"; got != want {
			t.Errorf("SortRisk desc = %q, want %q", got, want)
		}

		app.opts.Reverse = true
		rev := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(rev)
		if got, want := pathsOf(rev), "b.go,a.go,diff_hi.go,commits_hi.go,lvl_high.go,score_top.go"; got != want {
			t.Errorf("SortRisk rev  = %q, want %q", got, want)
		}
	})

	t.Run("SortCommits_desc_and_reverse", func(t *testing.T) {
		base := []model.FileDiff{
			{Path: "d.go"},
			{Path: "s_hi.go"},
			{Path: "c_top.go"},
			{Path: "c.go"},
			{Path: "a_hi.go"},
		}

		app.opts.SortField = model.SortCommits
		app.opts.Reverse = false
		desc := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(desc)
		if got, want := pathsOf(desc), "c_top.go,a_hi.go,s_hi.go,c.go,d.go"; got != want {
			t.Errorf("SortCommits desc = %q, want %q", got, want)
		}

		app.opts.Reverse = true
		rev := append([]model.FileDiff(nil), base...)
		app.sortFileDiffsForDetail(rev)
		if got, want := pathsOf(rev), "d.go,c.go,s_hi.go,a_hi.go,c_top.go"; got != want {
			t.Errorf("SortCommits rev  = %q, want %q", got, want)
		}
	})

	t.Run("noop_when_inactive_or_non_risk_sort", func(t *testing.T) {
		orig := []model.FileDiff{{Path: "b.go"}, {Path: "a.go"}}
		cp := append([]model.FileDiff(nil), orig...)
		app.riskMode = riskModeOff
		app.opts.SortField = model.SortRisk
		app.sortFileDiffsForDetail(cp)
		if pathsOf(cp) != "b.go,a.go" {
			t.Errorf("expected no-op when riskMode=Off, got %q", pathsOf(cp))
		}

		app.riskMode = riskModeBadge
		app.opts.SortField = model.SortAdded
		app.sortFileDiffsForDetail(cp)
		if pathsOf(cp) != "b.go,a.go" {
			t.Errorf("expected no-op when SortField=SortAdded, got %q", pathsOf(cp))
		}
	})

	t.Run("collectTopRiskFiles_tie_breakers_and_nil_guards", func(t *testing.T) {
		if got := app.collectTopRiskFiles(nil); got != nil {
			t.Errorf("expected nil for nil dir, got %v", got)
		}
		tieDir := &model.TreeNode{
			Path:  "tie/",
			IsDir: true,
			Children: []*model.TreeNode{
				{Path: "b.go", IsDir: false},
				{Path: "a.go", IsDir: false},
				{Path: "commits_hi.go", IsDir: false},
				{Path: "lvl_high.go", IsDir: false},
				nil,
			},
		}
		got := app.collectTopRiskFiles(tieDir)
		gotPaths := make([]string, len(got))
		for i, item := range got {
			gotPaths[i] = item.diff.Path
		}
		want := "commits_hi.go,a.go,b.go,lvl_high.go"
		if strings.Join(gotPaths, ",") != want {
			t.Errorf("collectTopRiskFiles tie-break = %q, want %q", strings.Join(gotPaths, ","), want)
		}

		if _, ok := app.fileRiskByPath(""); ok {
			t.Errorf("expected false for empty file path")
		}
		app.riskReport = nil
		if _, ok := app.fileRiskByPath("a.go"); ok {
			t.Errorf("expected false when riskReport is nil")
		}
	})
}

func TestFormatCommitAuthorCounts(t *testing.T) {
	tests := []struct {
		commits int
		authors int
		want    string
	}{
		{0, 0, "0 commits · 0 authors"},
		{1, 1, "1 commit · 1 author"},
		{1, 2, "1 commit · 2 authors"},
		{2, 1, "2 commits · 1 author"},
		{5, 3, "5 commits · 3 authors"},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("%d_%d", tc.commits, tc.authors), func(t *testing.T) {
			if got := formatCommitAuthorCounts(tc.commits, tc.authors); got != tc.want {
				t.Errorf("formatCommitAuthorCounts(%d, %d) = %q, want %q", tc.commits, tc.authors, got, tc.want)
			}
		})
	}
}

func TestAppModel_CycleRiskModeAndSyncSortReset(t *testing.T) {
	t.Run("off_while_sort_commits_resets_to_added_and_preserves_cursor", func(t *testing.T) {
		riskRep := sampleRiskReport()
		// Give pkg/app.go more commits than pkg/tree.go so switching SortCommits -> SortAdded reorders them.
		riskRep.Files["pkg/app.go"] = model.NodeRisk{Commits: 9, Authors: 3, Score: 9, Level: model.RiskHigh}
		riskRep.Files["pkg/tree.go"] = model.NodeRisk{Commits: 2, Authors: 1, Score: 2, Level: model.RiskLow}

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:   true,
			SortField: model.SortAdded,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return riskRep, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Off -> Badge (load report) -> Full.
		deliverLogTestCmd(app, app.cycleRiskMode())
		if cmd := app.cycleRiskMode(); cmd != nil {
			t.Fatalf("expected nil cmd on Badge->Full, got %v", cmd)
		}
		if app.riskMode != riskModeFull {
			t.Fatalf("expected riskModeFull, got %v", app.riskMode)
		}

		// Set SortCommits and resort, then place cursor on pkg/app.go (now before pkg/tree.go).
		app.opts.SortField = model.SortCommits
		app.syncSortFieldsForRiskMode()
		app.resortTreePreservingCursor()
		_ = moveToFilePath(t, app, "pkg/app.go")
		idxBefore := app.cursor

		// Full -> Off resets SortField to SortAdded, restores defaultSortFields, and keeps cursor on pkg/app.go.
		if cmd := app.cycleRiskMode(); cmd != nil {
			t.Fatalf("expected nil cmd on Full->Off, got %v", cmd)
		}
		if app.riskMode != riskModeOff {
			t.Fatalf("expected riskModeOff, got %v", app.riskMode)
		}
		if app.opts.SortField != model.SortAdded {
			t.Errorf("SortField = %q, want %q", app.opts.SortField, model.SortAdded)
		}
		if len(app.sortFields) != len(defaultSortFields) || app.sortFields[app.sortIndex] != model.SortAdded {
			t.Errorf("sortFields=%v sortIndex=%d, want default with SortAdded", app.sortFields, app.sortIndex)
		}
		if curr := app.currentNode(); curr == nil || curr.Path != "pkg/app.go" {
			t.Fatalf("expected cursor preserved on pkg/app.go, got %v", curr)
		}
		if app.cursor == idxBefore {
			t.Errorf("expected pkg/app.go index to change after SortCommits->SortAdded resort (stayed at %d)", app.cursor)
		}
	})

	t.Run("off_while_sort_deleted_keeps_sort_deleted", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:   true,
			SortField: model.SortDeleted,
			RiskLoader: func(_ context.Context) (model.RiskReport, error) {
				return sampleRiskReport(), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

		// Off -> Badge -> Full -> Off while SortField == SortDeleted.
		deliverLogTestCmd(app, app.cycleRiskMode())
		_ = app.cycleRiskMode()
		_ = app.cycleRiskMode()

		if app.riskMode != riskModeOff {
			t.Fatalf("expected riskModeOff, got %v", app.riskMode)
		}
		if app.opts.SortField != model.SortDeleted {
			t.Errorf("SortField = %q, want %q", app.opts.SortField, model.SortDeleted)
		}
		if len(app.sortFields) != len(defaultSortFields) || app.sortFields[app.sortIndex] != model.SortDeleted {
			t.Errorf("sortFields=%v sortIndex=%d, want default pointing at SortDeleted", app.sortFields, app.sortIndex)
		}
	})
}

func TestAppModel_RenderDirectoryRiskFileRowStatColors(t *testing.T) {
	setTrueColorProfile(t)

	app := NewAppModel(createTestTreeReport(), Options{NoColor: false})
	appNC := NewAppModel(createTestTreeReport(), Options{NoColor: true})

	cases := []struct {
		name      string
		diff      model.FileDiff
		risk      model.NodeRisk
		baseDir   string
		wantRow   string
		forbidSub []string
	}{
		{
			name:    "high badge with mixed counts and churn",
			diff:    model.FileDiff{Path: "pkg/tree.go", Added: 12, Deleted: 4},
			risk:    model.NodeRisk{Level: model.RiskHigh, Commits: 5, Authors: 3, FixCommits: 2, RevertCommits: 1},
			baseDir: "pkg",
			wantRow: riskHighStyle.Render("[!]") + " tree.go (" +
				addedStyle.Render("+12") + " / " + deletedStyle.Render("-4") +
				")  5 commits · 3 authors · 2 fix, 1 revert",
		},
		{
			name:      "med badge with deleted only keeps +0 uncolored",
			diff:      model.FileDiff{Path: "pkg/app.go", Added: 0, Deleted: 7},
			risk:      model.NodeRisk{Level: model.RiskMedium, Commits: 2, Authors: 1},
			baseDir:   "pkg",
			wantRow:   riskMedStyle.Render("[~]") + " app.go (+0 / " + deletedStyle.Render("-7") + ")  2 commits · 1 author",
			forbidSub: []string{addedStyle.Render("+0")},
		},
		{
			name:      "low unbadged with added only keeps -0 uncolored",
			diff:      model.FileDiff{Path: "pkg/new.go", Added: 9, Deleted: 0},
			risk:      model.NodeRisk{Level: model.RiskLow},
			baseDir:   "pkg",
			wantRow:   "• new.go (" + addedStyle.Render("+9") + " / -0)",
			forbidSub: []string{deletedStyle.Render("-0")},
		},
		{
			name:      "high badge with zero counts leaves both uncolored",
			diff:      model.FileDiff{Path: "pkg/assets/icon.png", Added: 0, Deleted: 0},
			risk:      model.NodeRisk{Level: model.RiskHigh},
			baseDir:   "",
			wantRow:   riskHighStyle.Render("[!]") + " pkg/assets/icon.png (+0 / -0)",
			forbidSub: []string{addedStyle.Render("+0"), deletedStyle.Render("-0")},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := app.renderDirectoryRiskFileRow(tc.diff, tc.risk, tc.baseDir, 120)
			assertValidANSISequences(t, got)
			if got != tc.wantRow {
				t.Errorf("row got %q\nwant    %q", got, tc.wantRow)
			}
			for _, f := range tc.forbidSub {
				if strings.Contains(got, f) {
					t.Errorf("row %q unexpectedly contains %q", got, f)
				}
			}

			// Narrow truncation sweep including width <= prefixWidth, mid-path, mid-stat, mid-churn.
			for w := 1; w <= 60; w++ {
				narrow := app.renderDirectoryRiskFileRow(tc.diff, tc.risk, tc.baseDir, w)
				assertValidANSISequences(t, narrow)
				if gotW := lipgloss.Width(stripANSI(narrow)); gotW > w {
					t.Errorf("w=%d overflowed (%d > %d): %q", w, gotW, w, stripANSI(narrow))
				}
				if badge := tc.risk.Level.Badge(); badge != "" && w >= lipgloss.Width(badge) {
					wantBadge := app.styled(app.styleForRiskLevel(tc.risk.Level), badge)
					if !strings.HasPrefix(narrow, wantBadge) {
						t.Errorf("w=%d lost styled badge prefix %q: %q", w, wantBadge, narrow)
					}
				}
			}

			nc := appNC.renderDirectoryRiskFileRow(tc.diff, tc.risk, tc.baseDir, 120)
			if strings.ContainsRune(nc, '\x1b') {
				t.Errorf("NoColor row leaked ESC: %q", nc)
			}
			for w := 1; w <= 60; w++ {
				ncNarrow := appNC.renderDirectoryRiskFileRow(tc.diff, tc.risk, tc.baseDir, w)
				if strings.ContainsRune(ncNarrow, '\x1b') {
					t.Errorf("NoColor narrow row w=%d leaked ESC: %q", w, ncNarrow)
				}
				if lipgloss.Width(ncNarrow) > w {
					t.Errorf("NoColor narrow row w=%d overflowed: %q", w, ncNarrow)
				}
			}
		})
	}
}

func TestSortTreeChildrenWithRisk_DuplicateNamesStrictWeakOrdering(t *testing.T) {
	fields := []string{
		model.SortPath,
		model.SortFiles,
		model.SortDeleted,
		model.SortNet,
		model.SortPercent,
		model.SortRisk,
		model.SortCommits,
		model.SortAdded,
	}
	equalRisk := func(*model.TreeNode) (model.NodeRisk, bool) {
		return model.NodeRisk{
			Score:     5,
			Level:     model.RiskMedium,
			HighFiles: 1,
			Commits:   4,
			Authors:   2,
		}, true
	}
	pathsOf := func(nodes []*model.TreeNode) string {
		out := make([]string, len(nodes))
		for i, n := range nodes {
			out[i] = n.Path
		}
		return strings.Join(out, ",")
	}

	for _, field := range fields {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_reverse_%t", field, reverse), func(t *testing.T) {
				// All fields compared by sortTreeChildrenWithRisk tie within dirs and within files;
				// Path distinguishes elements. If comparator violated strict weak ordering by returning
				// true on ties when reverse=true, insertion sort swaps elements in this small slice.
				nodes := []*model.TreeNode{
					{Name: "dup.go", Path: "p1/dup.go", IsDir: false, Files: 1, Added: 5, Deleted: 5, Net: 0},
					{Name: "dup/", Path: "d1/", IsDir: true, Files: 1, Added: 5, Deleted: 5, Net: 0},
					{Name: "dup.go", Path: "p2/dup.go", IsDir: false, Files: 1, Added: 5, Deleted: 5, Net: 0},
					{Name: "dup/", Path: "d2/", IsDir: true, Files: 1, Added: 5, Deleted: 5, Net: 0},
					{Name: "dup.go", Path: "p3/dup.go", IsDir: false, Files: 1, Added: 5, Deleted: 5, Net: 0},
				}
				sortTreeChildrenWithRisk(nodes, field, reverse, equalRisk)
				if got, want := pathsOf(nodes), "d1/,d2/,p1/dup.go,p2/dup.go,p3/dup.go"; got != want {
					t.Errorf("sortTreeChildrenWithRisk(%s, reverse=%t) = %q, want %q", field, reverse, got, want)
				}

				// Large tied slice (64 items) must not panic or lose elements.
				big := make([]*model.TreeNode, 64)
				seen := make(map[string]bool, 64)
				for i := range big {
					p := fmt.Sprintf("dir%02d/dup.go", i)
					big[i] = &model.TreeNode{Name: "dup.go", Path: p, IsDir: false, Files: 1, Added: 5, Deleted: 5, Net: 0}
					seen[p] = true
				}
				sortTreeChildrenWithRisk(big, field, reverse, equalRisk)
				for _, n := range big {
					delete(seen, n.Path)
				}
				if len(seen) != 0 {
					t.Errorf("big slice lost paths: %v", seen)
				}
			})
		}
	}
}

func TestAppModel_SortFileDiffsForDetail_DuplicatePathsStrictWeakOrdering(t *testing.T) {
	riskRep := model.RiskReport{
		Files: map[string]model.NodeRisk{
			"dup.go": {Score: 5, Level: model.RiskMedium, Commits: 4, Authors: 2},
		},
	}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(_ context.Context) (model.RiskReport, error) {
			return riskRep, nil
		},
	})
	app.riskMode = riskModeBadge
	app.riskReport = &riskRep

	addedOf := func(diffs []model.FileDiff) string {
		out := make([]string, len(diffs))
		for i, d := range diffs {
			out[i] = fmt.Sprintf("%d", d.Added)
		}
		return strings.Join(out, ",")
	}

	for _, field := range []string{model.SortRisk, model.SortCommits} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_reverse_%t", field, reverse), func(t *testing.T) {
				app.opts.SortField = field
				app.opts.Reverse = reverse
				// Equal Path, risk metrics, and Added+Deleted=4; Added distinguishes elements.
				diffs := []model.FileDiff{
					{Path: "dup.go", Added: 3, Deleted: 1},
					{Path: "dup.go", Added: 2, Deleted: 2},
					{Path: "dup.go", Added: 1, Deleted: 3},
				}
				app.sortFileDiffsForDetail(diffs)
				if got, want := addedOf(diffs), "3,2,1"; got != want {
					t.Errorf("sortFileDiffsForDetail(%s, reverse=%t) added order = %q, want %q",
						field, reverse, got, want)
				}

				big := make([]model.FileDiff, 64)
				for i := range big {
					big[i] = model.FileDiff{Path: "dup.go", Added: i, Deleted: 64 - i}
				}
				app.sortFileDiffsForDetail(big)
				sum := 0
				for _, d := range big {
					sum += d.Added
				}
				if sum != 64*63/2 {
					t.Errorf("big duplicate diffs corrupted: sum(Added)=%d, want %d", sum, 64*63/2)
				}
			})
		}
	}
}
