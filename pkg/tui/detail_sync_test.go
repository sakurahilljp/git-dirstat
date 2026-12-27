package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

// --- TUI Usability Enhancements: Diff↔Blame Sync, Hunk Jump, Header RangeLabel ---

func makeBlameLines(n int, hashFn func(lineNo int) (hash string, isLocal bool)) []model.SourceBlameLine {
	lines := make([]model.SourceBlameLine, n)
	for i := 0; i < n; i++ {
		ln := i + 1
		h, local := "", false
		if hashFn != nil {
			h, local = hashFn(ln)
		}
		short := h
		if len(short) > 7 {
			short = short[:7]
		}
		lines[i] = model.SourceBlameLine{
			LineNo:  ln,
			Text:    fmt.Sprintf("line %d content", ln),
			IsLocal: local,
			Blame: model.BlameLine{
				Hash:       short,
				FullHash:   h,
				AuthorName: "Alice",
				Date:       time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
			},
		}
	}
	return lines
}

func makeSyncTestApp(t *testing.T, width, height int, diffText string, blame model.FileBlame, commits map[string]model.CommitInfo) *AppModel {
	t.Helper()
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
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			if info, ok := commits[hash]; ok {
				return info, nil
			}
			return model.CommitInfo{}, fmt.Errorf("missing commit %s", hash)
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: width, Height: height})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	return app
}

func TestFindDiffIndexForSync_PriorityAndTieBreak(t *testing.T) {
	tests := []struct {
		name          string
		lines         []detailLogicalLine
		targetLine    int
		useOld        bool
		fromTopCursor bool
		wantIdx       int
		wantMatched   bool
	}{
		{
			name:        "targetLine <= 0 returns false",
			lines:       []detailLogicalLine{{diffKind: diffLineAdded, newLineNo: 1}},
			targetLine:  0,
			wantIdx:     0,
			wantMatched: false,
		},
		{
			name:        "empty lines returns false",
			lines:       nil,
			targetLine:  5,
			wantIdx:     0,
			wantMatched: false,
		},
		{
			name: "prefers added over deleted and hunk header",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "prefers context over deleted and hunk header",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineContext, oldLineNo: 5, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "prefers deleted over hunk header when no added/context",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 5},
			},
			targetLine:  5,
			wantIdx:     1,
			wantMatched: true,
		},
		{
			name: "matches hunk header when no content line matches",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 5},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 6},
			},
			targetLine:  5,
			wantIdx:     0,
			wantMatched: true,
		},
		{
			name: "deleted file matches deleted/context oldLineNo over hunk header and ignores added",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 0},
				{diffKind: diffLineAdded, oldLineNo: 5, newLineNo: 1},
				{diffKind: diffLineDeleted, oldLineNo: 5, newLineNo: 0},
			},
			targetLine:  5,
			useOld:      true,
			wantIdx:     2,
			wantMatched: true,
		},
		{
			name: "deleted file matches hunk header oldLineNo when no deleted/context",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 5, newLineNo: 0},
				{diffKind: diffLineDeleted, oldLineNo: 6, newLineNo: 0},
			},
			targetLine:  5,
			useOld:      true,
			wantIdx:     0,
			wantMatched: true,
		},
		{
			name: "outside hunks prefers content over hunk header on distance tie",
			lines: []detailLogicalLine{
				{diffKind: diffLineHunkHeader, oldLineNo: 10, newLineNo: 10},
				{diffKind: diffLineContext, oldLineNo: 12, newLineNo: 12},
			},
			targetLine:  11,
			wantIdx:     1,
			wantMatched: true,
		},
		{
			name: "top cursor outside hunks returns no match so cursor stays at 0",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineHunkHeader, oldLineNo: 10, newLineNo: 10},
				{diffKind: diffLineContext, oldLineNo: 10, newLineNo: 10},
			},
			targetLine:    1,
			fromTopCursor: true,
			wantIdx:       0,
			wantMatched:   false,
		},
		{
			name: "top cursor with exact match jumps to match",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineHunkHeader, oldLineNo: 1, newLineNo: 1},
				{diffKind: diffLineAdded, oldLineNo: 0, newLineNo: 1},
			},
			targetLine:    1,
			fromTopCursor: true,
			wantIdx:       2,
			wantMatched:   true,
		},
		{
			name: "only meta/file-header lines returns false",
			lines: []detailLogicalLine{
				{diffKind: diffLineFileHeader},
				{diffKind: diffLineMeta},
			},
			targetLine:  3,
			wantIdx:     0,
			wantMatched: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotIdx, gotMatched := findDiffIndexForSync(tc.lines, tc.targetLine, tc.useOld, tc.fromTopCursor)
			if gotIdx != tc.wantIdx || gotMatched != tc.wantMatched {
				t.Errorf("findDiffIndexForSync() = (%d, %v), want (%d, %v)", gotIdx, gotMatched, tc.wantIdx, tc.wantMatched)
			}
		})
	}
}

func TestAppModel_DiffBlameLineSync_DiffToBlame(t *testing.T) {
	const diffText = "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/pkg/tree.go\n" +
		"+++ b/pkg/tree.go\n" +
		"@@ -1,4 +1,4 @@\n" +
		" ctx1\n" +
		"-del2\n" +
		"+add2\n" +
		" ctx3\n"
	// Line indices:
	// 0: diff --git (old=0, new=0)
	// 4: @@ -1,4 +1,4 @@ (old=1, new=1)
	// 5: " ctx1" (old=1, new=1)
	// 6: "-del2" (old=2, new=2)
	// 7: "+add2" (old=0, new=2)
	// 8: " ctx3" (old=3, new=3)

	blame := model.FileBlame{
		SourceLines: makeBlameLines(4, nil),
	}

	cases := []struct {
		name       string
		diffCursor int
		wantBlame  int // 0-based index in SourceLines
	}{
		{name: "file header stays at 0", diffCursor: 0, wantBlame: 0},
		{name: "hunk header syncs to newLineNo=1", diffCursor: 4, wantBlame: 0},
		{name: "context line syncs to newLineNo=1", diffCursor: 5, wantBlame: 0},
		{name: "deleted line syncs to newLineNo=2", diffCursor: 6, wantBlame: 1},
		{name: "added line syncs to newLineNo=2", diffCursor: 7, wantBlame: 1},
		{name: "context line 3 syncs to newLineNo=3", diffCursor: 8, wantBlame: 2},
	}

	for _, key := range []rune{'b', 'B'} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("key=%c/%s", key, tc.name), func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
				app.setDetailCursor(tc.diffCursor)

				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)

				if !app.showBlame {
					t.Fatalf("expected showBlame=true after %c", key)
				}
				if app.detailCursor != tc.wantBlame {
					t.Errorf("detailCursor = %d, want %d", app.detailCursor, tc.wantBlame)
				}
			})
		}
	}

	t.Run("deleted line past new EOF clamps to nearest last line", func(t *testing.T) {
		eofDiff := "@@ -1,5 +1,2 @@\n ctx1\n ctx2\n-old3\n-old4\n-old5\n"
		shortBlame := model.FileBlame{SourceLines: makeBlameLines(2, nil)}
		app := makeSyncTestApp(t, 120, 30, eofDiff, shortBlame, nil)
		app.setDetailCursor(5) // -old5 (old=5, new=3)

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)

		if app.detailCursor != 1 {
			t.Errorf("detailCursor = %d, want 1 (clamped to EOF line 2)", app.detailCursor)
		}
	})

	t.Run("deleted file uses oldLineNo", func(t *testing.T) {
		delDiff := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"deleted file mode 100644\n" +
			"--- a/pkg/tree.go\n" +
			"+++ /dev/null\n" +
			"@@ -2,4 +0,0 @@\n" +
			"-line2\n" +
			"-line3\n" +
			"-line4\n" +
			"-line5\n"
		delBlame := model.FileBlame{
			IsDeleted:   true,
			SourceLines: makeBlameLines(5, nil),
		}

		for _, tc := range []struct {
			name       string
			diffCursor int
			wantBlame  int
		}{
			{name: "hunk header uses oldLineNo=2", diffCursor: 4, wantBlame: 1},
			{name: "deleted line uses oldLineNo=4", diffCursor: 7, wantBlame: 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, delDiff, delBlame, nil)
				app.setDetailCursor(tc.diffCursor)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
				deliverLogTestCmd(app, cmd)
				if app.detailCursor != tc.wantBlame {
					t.Errorf("detailCursor = %d, want %d", app.detailCursor, tc.wantBlame)
				}
			})
		}
	})
}

func TestAppModel_DiffBlameLineSync_BlameToDiff(t *testing.T) {
	t.Run("exact match priority via both b and B", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"--- a/pkg/tree.go\n" +
			"+++ b/pkg/tree.go\n" +
			"@@ -5,1 +5,1 @@\n" +
			"-old\n" +
			"+new\n"
		// 3: @@ (new=5), 4: -old (new=5), 5: +new (new=5) -> +new must win.
		blame := model.FileBlame{SourceLines: makeBlameLines(8, nil)}

		for _, key := range []rune{'b', 'B'} {
			t.Run(fmt.Sprintf("key=%c", key), func(t *testing.T) {
				app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)
				app.setDetailCursor(4) // LineNo=5

				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				deliverLogTestCmd(app, cmd)
				if app.showBlame {
					t.Fatalf("expected showBlame=false after second %c", key)
				}
				if app.detailCursor != 5 {
					t.Errorf("detailCursor = %d, want 5 (+new)", app.detailCursor)
				}
			})
		}
	})

	t.Run("deleted file syncs using oldLineNo", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"deleted file mode 100644\n" +
			"--- a/pkg/tree.go\n" +
			"+++ /dev/null\n" +
			"@@ -1,4 +0,0 @@\n" +
			"-one\n" +
			"-two\n" +
			"-three\n" +
			"-four\n"
		blame := model.FileBlame{IsDeleted: true, SourceLines: makeBlameLines(4, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(2) // LineNo=3

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 7 {
			t.Errorf("detailCursor = %d, want 7 (-three)", app.detailCursor)
		}
	})

	t.Run("line outside hunks jumps to nearest content line preferring content over hunk header", func(t *testing.T) {
		diffText := "@@ -1,2 +1,2 @@\n" +
			" line1\n" +
			"+line2\n" +
			"@@ -4,1 +4,1 @@\n" +
			" line4\n"
		// index 2 is +line2 (new=2, dist=1 from 3); index 3 is @@ (new=4, dist=1 from 3).
		blame := model.FileBlame{SourceLines: makeBlameLines(6, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(2) // LineNo=3 (outside hunks)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 2 {
			t.Errorf("detailCursor = %d, want 2 (+line2)", app.detailCursor)
		}
	})

	t.Run("top cursor outside hunks stays at diff index 0", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"@@ -10,2 +10,2 @@\n" +
			" line10\n" +
			"+line11\n"
		blame := model.FileBlame{SourceLines: makeBlameLines(12, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(0) // LineNo=1 (outside hunks)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 0 {
			t.Errorf("detailCursor = %d, want 0", app.detailCursor)
		}
	})

	t.Run("top cursor with exact match jumps to matching diff line", func(t *testing.T) {
		diffText := "diff --git a/pkg/tree.go b/pkg/tree.go\n" +
			"--- a/pkg/tree.go\n" +
			"+++ b/pkg/tree.go\n" +
			"@@ -1,1 +1,1 @@\n" +
			"-old1\n" +
			"+new1\n"
		blame := model.FileBlame{SourceLines: makeBlameLines(3, nil)}
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		app.setDetailCursor(0) // LineNo=1 (matches +new1 at index 5)

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		deliverLogTestCmd(app, cmd)
		if app.detailCursor != 5 {
			t.Errorf("detailCursor = %d, want 5 (+new1)", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_TrailingNewlineIgnored(t *testing.T) {
	diffText := "@@ -1,1 +1,1 @@\n-old\n+new\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(3, nil)}
	app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)

	if len(app.detailLines) != 4 {
		t.Fatalf("expected 4 split diff lines, got %d", len(app.detailLines))
	}
	trailing := app.detailLines[3]
	if trailing.diffKind != diffLineMeta || trailing.oldLineNo != 0 || trailing.newLineNo != 0 {
		t.Errorf("trailing line = %+v, want diffLineMeta with zero line numbers", trailing)
	}

	// Diff -> Blame from trailing empty line must not trigger sync.
	app.setDetailCursor(3)
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.pendingLineSync.active {
		t.Errorf("expected pendingLineSync inactive from trailing empty element")
	}
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 0 {
		t.Errorf("detailCursor after sync from trailing element = %d, want 0", app.detailCursor)
	}

	// Blame -> Diff from line 2 (which would have matched the trailing empty line if it
	// were treated as a context line with newLineNo=2) must NOT land on index 3.
	app.setDetailCursor(1) // LineNo=2
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor == 3 {
		t.Errorf("detailCursor = 3 (trailing empty element), must not be treated as a source line")
	}
	if app.detailCursor != 1 {
		t.Errorf("detailCursor = %d, want 1 (nearest content line -old, dist=1)", app.detailCursor)
	}
}

func TestAppModel_DiffBlameLineSync_AsyncPendingLoad(t *testing.T) {
	diffText := "@@ -1,5 +1,5 @@\n ctx1\n ctx2\n ctx3\n+add4\n ctx5\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(5, nil)}

	t.Run("Diff to Blame while blameLoading", func(t *testing.T) {
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.setDetailCursor(4) // +add4 (new=4)

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.blameLoading {
			t.Fatalf("expected blameLoading=true before delivering blameLoadedMsg")
		}
		if !app.pendingLineSync.active || !app.pendingLineSync.toBlame || app.pendingLineSync.newLineNo != 4 {
			t.Fatalf("unexpected pendingLineSync: %+v", app.pendingLineSync)
		}
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0 while loading, got %d", app.detailCursor)
		}

		deliverLogTestCmd(app, cmd)
		if app.pendingLineSync.active {
			t.Errorf("expected pendingLineSync cleared after blameLoadedMsg")
		}
		if app.detailCursor != 3 {
			t.Errorf("detailCursor = %d, want 3 (LineNo=4)", app.detailCursor)
		}
	})

	t.Run("Blame to Diff while diffLoading", func(t *testing.T) {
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
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		// Intentionally do NOT deliver diffCmd so diffLoading remains true.
		_ = moveToFilePath(t, app, "pkg/tree.go")
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if !app.diffLoading {
			t.Fatalf("expected diffLoading=true")
		}

		// Toggle into Blame and deliver blameLoadedMsg while diffLoading is still true.
		_, blameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, blameCmd)
		app.setDetailCursor(3) // LineNo=4

		// Switch back to Diff while diffLoading is still true.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		if app.showBlame {
			t.Fatalf("expected showBlame=false")
		}
		if !app.pendingLineSync.active || app.pendingLineSync.toBlame || app.pendingLineSync.sourceLineNo != 4 {
			t.Fatalf("unexpected pendingLineSync: %+v", app.pendingLineSync)
		}

		// Deliver the in-flight diffLoadedMsg matching app.loadSeq.
		_, _ = app.Update(diffLoadedMsg{
			seq:   app.loadSeq,
			path:  "pkg/tree.go",
			patch: model.FilePatch{Path: "pkg/tree.go", Diff: diffText},
		})
		if app.pendingLineSync.active {
			t.Errorf("expected pendingLineSync cleared after diffLoadedMsg")
		}
		if app.detailCursor != 4 {
			t.Errorf("detailCursor = %d, want 4 (+add4)", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_Cancellation(t *testing.T) {
	diffText := "@@ -1,4 +1,4 @@\n ctx1\n ctx2\n+add3\n ctx4\n"
	blame := model.FileBlame{SourceLines: makeBlameLines(4, nil)}

	setupPending := func(t *testing.T) (*AppModel, tea.Cmd) {
		t.Helper()
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.setDetailCursor(3) // +add3 (new=3)
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if !app.pendingLineSync.active {
			t.Fatalf("expected pendingLineSync.active=true")
		}
		return app, cmd
	}

	t.Run("cursor move clears pendingLineSync", func(t *testing.T) {
		app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
		app.pendingLineSync = pendingLineSync{active: true, toBlame: true, newLineNo: 3}
		_ = app.moveDetailCursor(1)
		if app.pendingLineSync.active {
			t.Errorf("expected moveDetailCursor to clear pendingLineSync")
		}

		app.pendingLineSync = pendingLineSync{active: true, toBlame: true, newLineNo: 3}
		_ = app.setDetailCursor(2)
		if app.pendingLineSync.active {
			t.Errorf("expected setDetailCursor to clear pendingLineSync")
		}
	})

	t.Run("file switch clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to tree
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/app.go"))
		if app.pendingLineSync.active {
			t.Errorf("expected file switch to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd) // stale msg for pkg/tree.go
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0 after stale blame msg, got %d", app.detailCursor)
		}
	})

	t.Run("directory switch clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab}) // back to tree
		// Move up from pkg/tree.go to pkg/
		_, dirCmd := app.Update(tea.KeyMsg{Type: tea.KeyUp})
		deliverLogTestCmd(app, dirCmd)
		if app.currentNode() == nil || !app.currentNode().IsDir {
			t.Fatalf("expected directory selected, got %+v", app.currentNode())
		}
		if app.pendingLineSync.active {
			t.Errorf("expected directory switch to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd)
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
		}
	})

	for _, key := range []rune{'l', 'L'} {
		t.Run(fmt.Sprintf("mode switch %c clears pendingLineSync", key), func(t *testing.T) {
			app, pendingCmd := setupPending(t)
			_, logCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			deliverLogTestCmd(app, logCmd)
			if app.pendingLineSync.active {
				t.Errorf("expected %c to clear pendingLineSync", key)
			}
			deliverLogTestCmd(app, pendingCmd)
			if app.detailCursor != 0 {
				t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
			}
		})
	}

	t.Run("search start clears pendingLineSync", func(t *testing.T) {
		app, pendingCmd := setupPending(t)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
		if !app.isDetailSearching {
			t.Fatalf("expected isDetailSearching=true")
		}
		if app.pendingLineSync.active {
			t.Errorf("expected search start to clear pendingLineSync")
		}
		deliverLogTestCmd(app, pendingCmd)
		if app.detailCursor != 0 {
			t.Errorf("expected detailCursor=0, got %d", app.detailCursor)
		}
	})
}

func TestAppModel_DiffBlameLineSync_SearchPrecedence(t *testing.T) {
	diffText := "@@ -1,5 +1,5 @@\n alpha\n beta\n needle\n delta\n epsilon\n"
	blameLines := makeBlameLines(5, nil)
	blameLines[2].Text = "needle here" // index 2 (LineNo=3)
	blame := model.FileBlame{SourceLines: blameLines}

	app := makeSyncTestApp(t, 120, 30, diffText, blame, nil)
	// Start search for "needle" and confirm with Enter.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	typeDetailSearch(app, "needle")
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})

	// Move cursor away from match to line 5 (epsilon, index 5) so line sync would pick index 4.
	app.setDetailCursor(5)

	// Diff -> Blame (async load): search jump must win -> index 2 ("needle here"), not index 4.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if app.pendingLineSync.active {
		t.Errorf("expected pendingLineSync inactive when detailSearchQuery is set")
	}
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 2 {
		t.Errorf("Diff->Blame with active search: detailCursor = %d, want 2", app.detailCursor)
	}

	// Move cursor in Blame to line 5 (index 4) so line sync would pick diff index 5.
	app.setDetailCursor(4)

	// Blame -> Diff: search jump must win -> diff index 3 (" needle"), not index 5.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 3 {
		t.Errorf("Blame->Diff with active search: detailCursor = %d, want 3", app.detailCursor)
	}
}

func TestAppModel_DiffBlameLineSync_ViewportCentering(t *testing.T) {
	var diffBuilder strings.Builder
	diffBuilder.WriteString("@@ -1,60 +1,60 @@\n")
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&diffBuilder, " line %d\n", i)
	}
	blame := model.FileBlame{SourceLines: makeBlameLines(60, nil)}

	app := makeSyncTestApp(t, 120, 30, diffBuilder.String(), blame, nil)
	vpHeight := app.detailViewport.Height
	if vpHeight < 10 {
		t.Fatalf("unexpectedly small viewport height: %d", vpHeight)
	}

	// Middle line (line 30 -> diff index 30 -> blame index 29).
	app.setDetailCursor(30)
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	wantMid := app.detailLineRowStart[29] - vpHeight/3
	if app.detailViewport.YOffset != wantMid {
		t.Errorf("middle sync YOffset = %d, want %d (startRow=%d, vpHeight=%d)",
			app.detailViewport.YOffset, wantMid, app.detailLineRowStart[29], vpHeight)
	}

	// Near top (line 2 -> blame index 1 -> diff index 2) clamps to 0.
	app.setDetailCursor(1)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailViewport.YOffset != 0 {
		t.Errorf("top sync YOffset = %d, want 0", app.detailViewport.YOffset)
	}

	// Near bottom (line 58 -> diff index 58 -> blame index 57) clamps to maxOff.
	app.setDetailCursor(58)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	maxOff := app.detailViewport.TotalLineCount() - vpHeight
	if app.detailViewport.YOffset != maxOff {
		t.Errorf("bottom sync YOffset = %d, want %d", app.detailViewport.YOffset, maxOff)
	}
}

func TestAppModel_DiffBlameLineSync_CommitDetailAutoFollow(t *testing.T) {
	hash1 := "1111111111111111111111111111111111111111"
	hash2 := "2222222222222222222222222222222222222222"
	diffText := "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"
	blameLines := makeBlameLines(3, func(lineNo int) (string, bool) {
		if lineNo == 2 {
			return hash2, false
		}
		return hash1, false
	})
	blame := model.FileBlame{
		SourceLines: blameLines,
		OldLines: []model.BlameLine{
			{Hash: hash1[:7], FullHash: hash1},
			{Hash: hash2[:7], FullHash: hash2},
			{Hash: hash1[:7], FullHash: hash1},
		},
	}
	commits := map[string]model.CommitInfo{
		hash1: {Hash: hash1, ShortHash: hash1[:7], AuthorName: "Alice", Message: "first commit message"},
		hash2: {Hash: hash2, ShortHash: hash2[:7], AuthorName: "Bob", Message: "second commit message"},
	}

	app := makeSyncTestApp(t, 120, 30, diffText, blame, commits)
	app.setDetailCursor(2) // line2 (hash2)

	// Open commit detail panel.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	deliverLogTestCmd(app, cmd)
	if !app.showCommitDetail {
		t.Fatalf("expected showCommitDetail=true")
	}

	// Switch Diff -> Blame: synced cursor is line2 (index 1, hash2).
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 1 {
		t.Fatalf("detailCursor = %d, want 1", app.detailCursor)
	}
	if _, ok := app.commitCache[hash2]; !ok {
		t.Errorf("expected commitCache to contain hash2 after Diff->Blame sync")
	}
	panel := app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "second commit message") {
		t.Errorf("commit detail panel did not follow hash2: %q", panel)
	}

	// Move in Blame to line1 (index 0, hash1) and switch Blame -> Diff.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	deliverLogTestCmd(app, cmd)
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	deliverLogTestCmd(app, cmd)
	if app.detailCursor != 1 {
		t.Fatalf("detailCursor after Blame->Diff = %d, want 1 (line1)", app.detailCursor)
	}
	if _, ok := app.commitCache[hash1]; !ok {
		t.Errorf("expected commitCache to contain hash1 after Blame->Diff sync")
	}
	panel = app.renderCommitDetailPanel(60, 6)
	if !strings.Contains(panel, "first commit message") {
		t.Errorf("commit detail panel did not follow hash1: %q", panel)
	}
}

func TestAppModel_DiffBlameLineSync_NonRenderableBlame(t *testing.T) {
	diffText := "@@ -1,3 +1,3 @@\n line1\n line2\n line3\n"
	tests := []struct {
		name  string
		blame model.FileBlame
		err   error
	}{
		{name: "binary blame", blame: model.FileBlame{IsBinary: true, Message: "Binary file"}},
		{name: "skipped blame", blame: model.FileBlame{Skipped: true, Message: "Too large"}},
		{name: "error blame", err: errors.New("blame boom")},
		{name: "empty source lines", blame: model.FileBlame{SourceLines: nil}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: diffText}, nil
				},
				BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
					return tc.blame, tc.err
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			app.setDetailCursor(2)

			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
			if !app.pendingLineSync.active {
				t.Fatalf("expected pendingLineSync.active=true while loading")
			}
			deliverLogTestCmd(app, cmd)
			if app.pendingLineSync.active {
				t.Errorf("expected pendingLineSync cleared for non-renderable blame")
			}
			if app.detailCursor != 0 {
				t.Errorf("detailCursor = %d, want 0", app.detailCursor)
			}
		})
	}
}

func TestAppModel_DiffBlameLineSync_ToggleDateWhileLoadingPreservesPendingSync(t *testing.T) {
	sourceLines := make([]model.SourceBlameLine, 10)
	for i := range sourceLines {
		sourceLines[i] = model.SourceBlameLine{
			LineNo: i + 1,
			Text:   fmt.Sprintf("line %d", i+1),
			Blame:  model.BlameLine{Hash: "aaaaaaa", FullHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", AuthorName: "Dev"},
		}
	}
	diffText := "@@ -1,8 +1,8 @@\n line1\n line2\n line3\n line4\n line5\n-line6\n+line6-mod\n line7\n"

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: diffText}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: sourceLines}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	_, _ = app.Update(dCmd())
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Cursor on +line6-mod (newLineNo=6, index 7).
	_ = app.setDetailCursor(7)
	_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if !app.blameLoading || !app.pendingLineSync.active || !app.pendingLineSync.toBlame {
		t.Fatalf("expected active pendingLineSync while blameLoading, got loading=%v sync=%+v", app.blameLoading, app.pendingLineSync)
	}

	// Switch Blame+Date -> Blame before async load completes; pendingLineSync must survive.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
	if !app.pendingLineSync.active || !app.pendingLineSync.toBlame || app.pendingLineSync.newLineNo != 6 {
		t.Fatalf("expected pendingLineSync preserved across b->B during load, got %+v", app.pendingLineSync)
	}

	// Deliver blame result; cursor should land on line 6 (index 5).
	_, _ = app.Update(bCmd())
	if app.detailCursor != 5 {
		t.Errorf("detailCursor = %d after async blame load, want 5 (line 6)", app.detailCursor)
	}
	if app.opts.ShowBlameDate {
		t.Errorf("expected ShowBlameDate=false after B")
	}
}
