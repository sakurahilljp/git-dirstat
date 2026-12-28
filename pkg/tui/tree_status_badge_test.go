package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

type statusBadgeCase struct {
	name      string
	fileName  string
	path      string
	status    model.FileChangeStatus
	isBinary  bool
	added     int
	deleted   int
	wantPlain string
	wantColor func(hl rowHighlight, noColor bool, m *AppModel) string
}

func allStatusBadgeCases() []statusBadgeCase {
	renderStyled := func(m *AppModel, hl rowHighlight, st model.FileChangeStatus, isBinary bool) string {
		var b strings.Builder
		if st != model.FileStatusUnknown {
			b.WriteString(m.styleForHighlight(m.styleForFileStatus(st), hl).Render("[" + string(st) + "]"))
		}
		if isBinary {
			b.WriteString(m.styleForHighlight(statusBinaryStyle, hl).Render("[B]"))
		}
		return b.String()
	}

	raw := []struct {
		name      string
		fileName  string
		status    model.FileChangeStatus
		isBinary  bool
		added     int
		deleted   int
		wantPlain string
	}{
		{name: "added", fileName: "add.go", status: model.FileStatusAdded, isBinary: false, added: 5, deleted: 0, wantPlain: "[A]"},
		{name: "modified", fileName: "mod.go", status: model.FileStatusModified, isBinary: false, added: 6, deleted: 2, wantPlain: "[M]"},
		{name: "deleted", fileName: "del.go", status: model.FileStatusDeleted, isBinary: false, added: 0, deleted: 4, wantPlain: "[D]"},
		{name: "binary_only", fileName: "unk.dat", status: model.FileStatusUnknown, isBinary: true, added: 0, deleted: 0, wantPlain: "[B]"},
		{name: "added_binary", fileName: "new.png", status: model.FileStatusAdded, isBinary: true, added: 0, deleted: 0, wantPlain: "[A][B]"},
		{name: "modified_binary", fileName: "upd.png", status: model.FileStatusModified, isBinary: true, added: 0, deleted: 0, wantPlain: "[M][B]"},
		{name: "deleted_binary", fileName: "old.png", status: model.FileStatusDeleted, isBinary: true, added: 0, deleted: 0, wantPlain: "[D][B]"},
		{name: "unknown_non_binary", fileName: "plain.go", status: model.FileStatusUnknown, isBinary: false, added: 1, deleted: 0, wantPlain: ""},
	}

	out := make([]statusBadgeCase, len(raw))
	for i, c := range raw {
		tc := c
		out[i] = statusBadgeCase{
			name:      tc.name,
			fileName:  tc.fileName,
			path:      "pkg/" + tc.fileName,
			status:    tc.status,
			isBinary:  tc.isBinary,
			added:     tc.added,
			deleted:   tc.deleted,
			wantPlain: tc.wantPlain,
			wantColor: func(hl rowHighlight, noColor bool, m *AppModel) string {
				if noColor {
					return tc.wantPlain
				}
				return renderStyled(m, hl, tc.status, tc.isBinary)
			},
		}
	}
	return out
}

func makeStatusBadgeTreeReport() *model.TreeReport {
	cases := allStatusBadgeCases()
	var totalAdded, totalDeleted int
	var fileDiffs []model.FileDiff
	var pkgChildren []*model.TreeNode
	for _, c := range cases {
		totalAdded += c.added
		totalDeleted += c.deleted
		fileDiffs = append(fileDiffs, model.FileDiff{
			Path:     c.path,
			Added:    c.added,
			Deleted:  c.deleted,
			Status:   c.status,
			IsBinary: c.isBinary,
		})
	}
	totalChanges := totalAdded + totalDeleted
	pct := func(a, d int) float64 {
		if totalChanges == 0 {
			return 0
		}
		return float64(a+d) / float64(totalChanges) * 100
	}

	for _, c := range cases {
		pkgChildren = append(pkgChildren, &model.TreeNode{
			Name:     c.fileName,
			Path:     c.path,
			IsDir:    false,
			Files:    1,
			Added:    c.added,
			Deleted:  c.deleted,
			Net:      c.added - c.deleted,
			Percent:  pct(c.added, c.deleted),
			Depth:    2,
			Status:   c.status,
			IsBinary: c.isBinary,
		})
	}

	// Intentionally populate Status and IsBinary on directory nodes to verify
	// renderTreePane never emits status badges for directories.
	pkgDir := &model.TreeNode{
		Name:      "pkg",
		Path:      "pkg",
		IsDir:     true,
		Files:     len(pkgChildren),
		Added:     totalAdded,
		Deleted:   totalDeleted,
		Net:       totalAdded - totalDeleted,
		Percent:   100.0,
		Depth:     1,
		Expanded:  true,
		Status:    model.FileStatusAdded,
		IsBinary:  true,
		FileDiffs: fileDiffs,
		Children:  pkgChildren,
	}
	root := &model.TreeNode{
		Name:     ".",
		Path:     ".",
		IsDir:    true,
		Files:    len(pkgChildren),
		Added:    totalAdded,
		Deleted:  totalDeleted,
		Net:      totalAdded - totalDeleted,
		Percent:  100.0,
		Depth:    0,
		Expanded: true,
		Status:   model.FileStatusModified,
		IsBinary: true,
		Children: []*model.TreeNode{pkgDir},
	}

	return &model.TreeReport{
		Target: ".",
		Summary: model.Summary{
			TotalFiles:   len(pkgChildren),
			TotalAdded:   totalAdded,
			TotalDeleted: totalDeleted,
			Net:          totalAdded - totalDeleted,
		},
		Root: root,
	}
}

func expectedTreeDiffStatPlainAndStyled(m *AppModel, added, deleted int, neutral lipgloss.Style, hl rowHighlight) string {
	addSt := neutral
	if added > 0 {
		addSt = m.styleForHighlight(addedStyle, hl)
	}
	delSt := neutral
	if deleted > 0 {
		delSt = m.styleForHighlight(deletedStyle, hl)
	}
	return m.styled(addSt, fmt.Sprintf("+%d", added)) +
		m.styled(neutral, "/") +
		m.styled(delSt, fmt.Sprintf("-%d", deleted))
}

func expectedInlineDiffStat(m *AppModel, added, deleted int) string {
	addSt := lipgloss.Style{}
	if added > 0 {
		addSt = addedStyle
	}
	delSt := lipgloss.Style{}
	if deleted > 0 {
		delSt = deletedStyle
	}
	return m.styled(addSt, fmt.Sprintf("+%d", added)) +
		" / " +
		m.styled(delSt, fmt.Sprintf("-%d", deleted))
}

func TestTreeStatusBadges_LeftTreePane(t *testing.T) {
	cases := allStatusBadgeCases()

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			rep := makeStatusBadgeTreeReport()
			app := NewAppModel(rep, Options{NoColor: noColor})
			app.width = 160
			app.height = 30

			// Verify directory rows never emit badges even when Status/IsBinary are set.
			t.Run("directories_unbadged", func(t *testing.T) {
				for _, cursorIdx := range []int{0, 1} {
					app.cursor = cursorIdx
					lines := strings.Split(app.renderTreePane(120, 20), "\n")
					rootRow := lines[1]
					pkgRow := lines[2]
					for label, row := range map[string]string{"root": rootRow, "pkg": pkgRow} {
						plain := stripANSI(row)
						for _, bad := range []string{"[A]", "[M]", "[D]", "[B]"} {
							if strings.Contains(plain, bad) {
								t.Errorf("cursor=%d dir %s unexpectedly contained badge %q: %q", cursorIdx, label, bad, plain)
							}
						}
						if noColor {
							if strings.ContainsRune(row, '\x1b') {
								t.Errorf("NoColor dir row leaked ESC: %q", row)
							}
						} else {
							assertValidANSISequences(t, row)
						}
					}
					if !noColor {
						assertAllVisibleTextHasBG(t, lines[cursorIdx+1], "237")
					}
				}
			})

			// Verify every file badge combination in both unselected and selected states.
			for i, tc := range cases {
				t.Run("file_"+tc.name, func(t *testing.T) {
					nodeIdx := i + 2 // skip root (0) and pkg (1)
					rowIdx := nodeIdx + 1
					prefix := "    ├──   "
					if i == len(cases)-1 {
						prefix = "    └──   "
					}

					// Unselected state: move cursor to root (0).
					app.cursor = 0
					lines := strings.Split(app.renderTreePane(120, 20), "\n")
					gotUnselected := lines[rowIdx]
					var wantUnselected string
					if tc.wantPlain != "" {
						wantUnselected = "  " + prefix +
							tc.wantColor(rowHighlightNone, noColor, app) + " " +
							app.styled(fileStyle, tc.fileName) +
							fmt.Sprintf(" (1 files, ") +
							expectedTreeDiffStatPlainAndStyled(app, tc.added, tc.deleted, lipgloss.Style{}, rowHighlightNone) +
							")"
					} else {
						wantUnselected = "  " + prefix +
							app.styled(fileStyle, tc.fileName) +
							fmt.Sprintf(" (1 files, ") +
							expectedTreeDiffStatPlainAndStyled(app, tc.added, tc.deleted, lipgloss.Style{}, rowHighlightNone) +
							")"
					}
					if noColor {
						if strings.ContainsRune(gotUnselected, '\x1b') {
							t.Errorf("NoColor unselected row leaked ESC: %q", gotUnselected)
						}
					} else {
						assertValidANSISequences(t, gotUnselected)
					}
					if gotUnselected != wantUnselected {
						t.Errorf("unselected row mismatch:\ngot:  %q\nwant: %q", gotUnselected, wantUnselected)
					}

					// Selected cursor state: cursor on this file row.
					app.cursor = nodeIdx
					selLines := strings.Split(app.renderTreePane(120, 20), "\n")
					gotSelected := selLines[rowIdx]
					var wantSelected string
					if tc.wantPlain != "" {
						wantSelected = app.styled(cursorStyle, "> ") +
							app.styled(cursorStyle, prefix) +
							tc.wantColor(rowHighlightCurrent, noColor, app) +
							app.styled(cursorStyle, " ") +
							app.styled(app.styleForHighlight(fileStyle, rowHighlightCurrent), tc.fileName) +
							app.styled(cursorStyle, " (1 files, ") +
							expectedTreeDiffStatPlainAndStyled(app, tc.added, tc.deleted, cursorStyle, rowHighlightCurrent) +
							app.styled(cursorStyle, ")")
					} else {
						wantSelected = app.styled(cursorStyle, "> ") +
							app.styled(cursorStyle, prefix) +
							app.styled(app.styleForHighlight(fileStyle, rowHighlightCurrent), tc.fileName) +
							app.styled(cursorStyle, " (1 files, ") +
							expectedTreeDiffStatPlainAndStyled(app, tc.added, tc.deleted, cursorStyle, rowHighlightCurrent) +
							app.styled(cursorStyle, ")")
					}
					if noColor {
						if strings.ContainsRune(gotSelected, '\x1b') {
							t.Errorf("NoColor selected row leaked ESC: %q", gotSelected)
						}
					} else {
						assertValidANSISequences(t, gotSelected)
						assertAllVisibleTextHasBG(t, gotSelected, "237")
					}
					if gotSelected != wantSelected {
						t.Errorf("selected row mismatch:\ngot:  %q\nwant: %q", gotSelected, wantSelected)
					}
				})
			}

			// Verify coexistence with ShowPercent, ShowGraph, and Risk modes (badge and full).
			for _, rm := range []struct {
				name string
				mode riskDisplayMode
			}{
				{name: "risk_badge", mode: riskModeBadge},
				{name: "risk_full", mode: riskModeFull},
			} {
				t.Run("coexist_percent_graph_"+rm.name, func(t *testing.T) {
					riskRep := &model.RiskReport{
						Dirs: map[string]model.NodeRisk{
							"":    {Commits: 10, Authors: 4, Level: model.RiskHigh},
							"pkg": {Commits: 10, Authors: 4, Level: model.RiskHigh},
						},
						Files: map[string]model.NodeRisk{
							"pkg/mod.go":  {Commits: 8, Authors: 3, Level: model.RiskHigh},
							"pkg/del.go":  {Commits: 4, Authors: 2, Level: model.RiskMedium},
							"pkg/new.png": {Commits: 1, Authors: 1, Level: model.RiskLow},
						},
					}
					rApp := NewAppModel(rep, Options{
						NoColor:     noColor,
						ShowPercent: true,
						ShowGraph:   true,
						RiskLoader: func(context.Context) (model.RiskReport, error) {
							return *riskRep, nil
						},
					})
					rApp.width = 160
					rApp.height = 30
					rApp.riskMode = rm.mode
					rApp.riskLoaded = true
					rApp.riskReport = riskRep

					// Check selected modified+high file (cursor=3 -> pkg/mod.go).
					rApp.cursor = 3
					lines := strings.Split(rApp.renderTreePane(140, 20), "\n")
					modRow := lines[4]
					delRow := lines[5]
					newBinRow := lines[7]

					wantRiskSuffix := func(lvl model.RiskLevel, commits, authors int, hl rowHighlight, neutral lipgloss.Style) string {
						var s string
						if b := lvl.Badge(); b != "" {
							s += rApp.styled(neutral, " ") + rApp.styled(rApp.styleForHighlight(rApp.styleForRiskLevel(lvl), hl), b)
						}
						if rm.mode == riskModeFull {
							s += rApp.styled(neutral, " ") + rApp.styled(rApp.styleForHighlight(riskMetricStyle, hl), fmt.Sprintf("%dc/%da", commits, authors))
						}
						return s
					}

					wantModRow := rApp.styled(cursorStyle, "> ") +
						rApp.styled(cursorStyle, "    ├──   ") +
						rApp.styled(rApp.styleForHighlight(statusModifiedStyle, rowHighlightCurrent), "[M]") +
						rApp.styled(cursorStyle, " ") +
						rApp.styled(rApp.styleForHighlight(fileStyle, rowHighlightCurrent), "mod.go") +
						rApp.styled(cursorStyle, " (1 files, ") +
						expectedTreeDiffStatPlainAndStyled(rApp, 6, 2, cursorStyle, rowHighlightCurrent) +
						rApp.styled(cursorStyle, " 44.4%") +
						rApp.styled(cursorStyle, " ■■■■") +
						rApp.styled(cursorStyle, ")") +
						wantRiskSuffix(model.RiskHigh, 8, 3, rowHighlightCurrent, cursorStyle)

					if modRow != wantModRow {
						t.Errorf("selected mod row mismatch:\ngot:  %q\nwant: %q", modRow, wantModRow)
					}
					if !noColor {
						assertValidANSISequences(t, modRow)
						assertAllVisibleTextHasBG(t, modRow, "237")
					} else if strings.ContainsRune(modRow, '\x1b') {
						t.Errorf("NoColor mod row leaked ESC: %q", modRow)
					}

					// Unselected deleted+medium row and added+binary+low row.
					wantDelPlain := "      ├──   [D] del.go (1 files, +0/-4 22.2% ■■) [~]"
					if rm.mode == riskModeFull {
						wantDelPlain += " 4c/2a"
					}
					if got := stripANSI(delRow); got != wantDelPlain {
						t.Errorf("del row plain = %q, want %q", got, wantDelPlain)
					}
					wantNewBinPlain := "      ├──   [A][B] new.png (1 files, +0/-0 0.0% )"
					if rm.mode == riskModeFull {
						wantNewBinPlain += " 1c/1a"
					}
					if got := stripANSI(newBinRow); got != wantNewBinPlain {
						t.Errorf("new.png row plain = %q, want %q", got, wantNewBinPlain)
					}
				})
			}

			// Verify ANSI escapes in filename are sanitized while badge remains intact.
			t.Run("sanitizes_filename_keeps_badge", func(t *testing.T) {
				evilRep := &model.TreeReport{
					Target:  ".",
					Summary: model.Summary{TotalFiles: 1, TotalAdded: 2},
					Root: &model.TreeNode{
						Name:     ".",
						Path:     ".",
						IsDir:    true,
						Files:    1,
						Added:    2,
						Expanded: true,
						Children: []*model.TreeNode{
							{
								Name:   "bad_\x1b[31mRED\x1b[0m.go",
								Path:   "bad_\x1b[31mRED\x1b[0m.go",
								Files:  1,
								Added:  2,
								Net:    2,
								Depth:  1,
								Status: model.FileStatusAdded,
							},
						},
					},
				}
				eApp := NewAppModel(evilRep, Options{NoColor: noColor})
				eApp.cursor = 0
				lines := strings.Split(eApp.renderTreePane(120, 10), "\n")
				row := lines[2]
				if strings.Contains(row, "\x1b[31m") {
					t.Errorf("leaked malicious ANSI SGR into tree row: %q", row)
				}
				wantPlain := "  └──   [A] bad_RED.go (1 files, +2/-0)"
				if got := stripANSI(row); got != wantPlain {
					t.Errorf("sanitized tree row plain = %q, want %q", got, wantPlain)
				}
			})
		})
	}
}

func TestTreeStatusBadges_DetailFileSummary(t *testing.T) {
	cases := allStatusBadgeCases()

	for _, noColor := range []bool{false, true} {
		for _, withDiffLoader := range []bool{false, true} {
			t.Run(fmt.Sprintf("noColor_%v_diffLoader_%v", noColor, withDiffLoader), func(t *testing.T) {
				if !noColor {
					setTrueColorProfile(t)
				}
				rep := makeStatusBadgeTreeReport()
				opts := Options{NoColor: noColor}
				if withDiffLoader {
					opts.DiffLoader = func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
						return model.FilePatch{Path: path, Message: "ok"}, nil
					}
				}
				app := NewAppModel(rep, opts)
				app.width = 160
				app.height = 30

				for i, tc := range cases {
					t.Run(tc.name, func(t *testing.T) {
						app.cursor = i + 2
						detail := app.renderDetailPane(100, 16)
						lines := strings.Split(detail, "\n")
						if len(lines) < 3 {
							t.Fatalf("expected at least 3 header lines, got %d: %q", len(lines), detail)
						}
						got := lines[2]

						net := tc.added - tc.deleted
						var want string
						if tc.wantPlain != "" {
							want = tc.wantColor(rowHighlightNone, noColor, app) + "  "
						}
						want += "Diff: " +
							expectedInlineDiffStat(app, tc.added, tc.deleted) +
							"  |  Net: " +
							app.styled(app.netStatStyle(net, lipgloss.Style{}), fmt.Sprintf("%+d", net))

						if noColor {
							if strings.ContainsRune(got, '\x1b') {
								t.Errorf("NoColor Diff line leaked ESC: %q", got)
							}
						} else {
							assertValidANSISequences(t, got)
						}
						if got != want {
							t.Errorf("Diff line mismatch:\ngot:  %q\nwant: %q", got, want)
						}

						// Unknown non-binary must start cleanly with "Diff: " (no extra leading spaces).
						if tc.wantPlain == "" && !strings.HasPrefix(stripANSI(got), "Diff: ") {
							t.Errorf("unknown/non-binary Diff line had unexpected prefix: %q", stripANSI(got))
						}

						// Narrow truncation sweep across badge, spacing, and stat boundaries.
						for w := 1; w <= 50; w++ {
							narrow := app.renderDetailPane(w, 16)
							nLines := strings.Split(narrow, "\n")
							if len(nLines) < 3 {
								t.Fatalf("w=%d expected >= 3 lines, got %d", w, len(nLines))
							}
							diffLine := nLines[2]
							if noColor {
								if strings.ContainsRune(diffLine, '\x1b') {
									t.Errorf("NoColor narrow w=%d leaked ESC: %q", w, diffLine)
								}
							} else {
								assertValidANSISequences(t, diffLine)
							}
							if gotW := lipgloss.Width(stripANSI(diffLine)); gotW > w {
								t.Errorf("w=%d Diff line overflowed (%d > %d): %q", w, gotW, w, stripANSI(diffLine))
							}
						}
					})
				}
			})
		}
	}
}

func TestTreeStatusBadges_DetailDirectoryNonRisk(t *testing.T) {
	cases := allStatusBadgeCases()

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			rep := makeStatusBadgeTreeReport()
			// Also include a sanitized ANSI path entry.
			pkgNode := rep.Root.Children[0]
			evilPath := "pkg/evil_\x1b[31mRED\x1b[0m.go"
			pkgNode.FileDiffs = append(pkgNode.FileDiffs, model.FileDiff{
				Path:     evilPath,
				Added:    2,
				Deleted:  1,
				Status:   model.FileStatusModified,
				IsBinary: false,
			})

			app := NewAppModel(rep, Options{NoColor: noColor})
			app.width = 160
			app.height = 30
			app.cursor = 1 // pkg directory

			detail := app.renderDetailPane(100, 20)
			lines := strings.Split(detail, "\n")
			// Header lines: title (0), Path (1), Files/Net (2), separator (3), rows start at 4.
			if gotRows := len(lines) - 4; gotRows != len(cases)+1 {
				t.Fatalf("expected %d directory file rows, got %d:\n%s", len(cases)+1, gotRows, detail)
			}

			for i, tc := range cases {
				got := lines[4+i]
				var want string
				if tc.wantPlain != "" {
					want = "• " + tc.wantColor(rowHighlightNone, noColor, app) + " " + tc.path + " (" +
						expectedInlineDiffStat(app, tc.added, tc.deleted) + ")"
				} else {
					want = "• " + tc.path + " (" +
						expectedInlineDiffStat(app, tc.added, tc.deleted) + ")"
				}
				if noColor {
					if strings.ContainsRune(got, '\x1b') {
						t.Errorf("NoColor row %s leaked ESC: %q", tc.name, got)
					}
				} else {
					assertValidANSISequences(t, got)
				}
				if got != want {
					t.Errorf("dir row %s mismatch:\ngot:  %q\nwant: %q", tc.name, got, want)
				}
			}

			evilRow := lines[4+len(cases)]
			if strings.Contains(evilRow, "\x1b[31m") {
				t.Errorf("evil dir row leaked malicious ANSI SGR: %q", evilRow)
			}
			wantEvil := "• " + app.styled(statusModifiedStyle, "[M]") + " pkg/evil_RED.go (" +
				expectedInlineDiffStat(app, 2, 1) + ")"
			if evilRow != wantEvil {
				t.Errorf("evil dir row mismatch:\ngot:  %q\nwant: %q", evilRow, wantEvil)
			}

			// Narrow truncation sweep across "• ", badges, paths, and stats.
			for w := 1; w <= 50; w++ {
				narrow := app.renderDetailPane(w, 20)
				nLines := strings.Split(narrow, "\n")
				for rowIdx := 4; rowIdx < len(nLines); rowIdx++ {
					row := nLines[rowIdx]
					if noColor {
						if strings.ContainsRune(row, '\x1b') {
							t.Errorf("NoColor narrow w=%d row=%d leaked ESC: %q", w, rowIdx, row)
						}
					} else {
						assertValidANSISequences(t, row)
					}
					if gotW := lipgloss.Width(stripANSI(row)); gotW > w {
						t.Errorf("w=%d row=%d overflowed (%d > %d): %q", w, rowIdx, gotW, w, stripANSI(row))
					}
				}
			}
		})
	}
}

func TestTreeStatusBadges_RiskDirectoryAndTopRiskFiles(t *testing.T) {
	makeFixture := func() (*model.TreeReport, *model.RiskReport) {
		directDiffs := []model.FileDiff{
			{Path: "direct/mod.go", Added: 60, Deleted: 10, Status: model.FileStatusModified, IsBinary: false},
			{Path: "direct/del.go", Added: 0, Deleted: 20, Status: model.FileStatusDeleted, IsBinary: false},
			{Path: "direct/logo.png", Added: 0, Deleted: 0, Status: model.FileStatusAdded, IsBinary: true},
			{Path: "direct/plain.go", Added: 1, Deleted: 0, Status: model.FileStatusUnknown, IsBinary: false},
		}
		directDir := &model.TreeNode{
			Name:      "direct",
			Path:      "direct",
			IsDir:     true,
			Files:     len(directDiffs),
			Added:     61,
			Deleted:   30,
			Net:       31,
			Depth:     1,
			Expanded:  true,
			FileDiffs: directDiffs,
			Children: []*model.TreeNode{
				{Name: "mod.go", Path: "direct/mod.go", Files: 1, Added: 60, Deleted: 10, Net: 50, Depth: 2, Status: model.FileStatusModified},
				{Name: "del.go", Path: "direct/del.go", Files: 1, Added: 0, Deleted: 20, Net: -20, Depth: 2, Status: model.FileStatusDeleted},
				{Name: "logo.png", Path: "direct/logo.png", Files: 1, Added: 0, Deleted: 0, Net: 0, Depth: 2, Status: model.FileStatusAdded, IsBinary: true},
				{Name: "plain.go", Path: "direct/plain.go", Files: 1, Added: 1, Deleted: 0, Net: 1, Depth: 2, Status: model.FileStatusUnknown},
			},
		}
		parentSub := &model.TreeNode{
			Name:     "sub",
			Path:     "parent/sub",
			IsDir:    true,
			Files:    4,
			Added:    15,
			Deleted:  8,
			Net:      7,
			Depth:    2,
			Expanded: true,
			Children: []*model.TreeNode{
				{Name: "hot.go", Path: "parent/sub/hot.go", Files: 1, Added: 10, Deleted: 2, Net: 8, Depth: 3, Status: model.FileStatusModified},
				{Name: "gone.go", Path: "parent/sub/gone.go", Files: 1, Added: 0, Deleted: 6, Net: -6, Depth: 3, Status: model.FileStatusDeleted},
				{Name: "asset.bin", Path: "parent/sub/asset.bin", Files: 1, Added: 0, Deleted: 0, Net: 0, Depth: 3, Status: model.FileStatusAdded, IsBinary: true},
				{Name: "unk.go", Path: "parent/sub/unk.go", Files: 1, Added: 5, Deleted: 0, Net: 5, Depth: 3, Status: model.FileStatusUnknown},
			},
		}
		parentDir := &model.TreeNode{
			Name:     "parent",
			Path:     "parent",
			IsDir:    true,
			Files:    4,
			Added:    15,
			Deleted:  8,
			Net:      7,
			Depth:    1,
			Expanded: true,
			// No direct FileDiffs: detail pane renders "Top Risk Files:" from descendants.
			Children: []*model.TreeNode{parentSub},
		}
		rep := &model.TreeReport{
			Target:  ".",
			Summary: model.Summary{TotalFiles: 8, TotalAdded: 76, TotalDeleted: 38, Net: 38},
			Root: &model.TreeNode{
				Name:     ".",
				Path:     ".",
				IsDir:    true,
				Files:    8,
				Added:    76,
				Deleted:  38,
				Net:      38,
				Depth:    0,
				Expanded: true,
				Children: []*model.TreeNode{directDir, parentDir},
			},
		}
		riskRep := &model.RiskReport{
			Dirs: map[string]model.NodeRisk{
				"":           {Level: model.RiskHigh, HighFiles: 3, MedFiles: 3, Commits: 12, Authors: 4},
				"direct":     {Level: model.RiskHigh, HighFiles: 1, MedFiles: 1, Commits: 8, Authors: 3},
				"parent":     {Level: model.RiskHigh, HighFiles: 2, MedFiles: 2, Commits: 9, Authors: 3},
				"parent/sub": {Level: model.RiskHigh, HighFiles: 2, MedFiles: 2, Commits: 9, Authors: 3},
			},
			Files: map[string]model.NodeRisk{
				"direct/mod.go":        {Level: model.RiskHigh, Score: 90, Commits: 8, Authors: 3, FixCommits: 2},
				"direct/del.go":        {Level: model.RiskMedium, Score: 50, Commits: 4, Authors: 2},
				"direct/logo.png":      {Level: model.RiskLow, Score: 10, Commits: 1, Authors: 1},
				"parent/sub/hot.go":    {Level: model.RiskHigh, Score: 95, Commits: 9, Authors: 3, FixCommits: 1},
				"parent/sub/gone.go":   {Level: model.RiskHigh, Score: 80, Commits: 7, Authors: 2},
				"parent/sub/asset.bin": {Level: model.RiskMedium, Score: 60, Commits: 3, Authors: 2},
				"parent/sub/unk.go":    {Level: model.RiskMedium, Score: 40, Commits: 2, Authors: 1},
			},
		}
		return rep, riskRep
	}

	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			rep, riskRep := makeFixture()
			app := NewAppModel(rep, Options{
				NoColor:   noColor,
				SortField: model.SortAdded,
				RiskLoader: func(context.Context) (model.RiskReport, error) {
					return *riskRep, nil
				},
			})
			app.width = 160
			app.height = 30
			app.riskMode = riskModeFull
			app.riskLoaded = true
			app.riskReport = riskRep

			t.Run("direct_files_with_risk_active", func(t *testing.T) {
				_ = moveToFilePath(t, app, "direct")
				detail := app.renderDetailPane(110, 20)
				lines := strings.Split(detail, "\n")
				// Header: title(0), Path(1), Files/Net(2), Risk(3), separator(4), rows start at 5.
				if len(lines) != 9 {
					t.Fatalf("expected 9 lines, got %d:\n%s", len(lines), detail)
				}
				wantRows := []string{
					app.styled(riskHighStyle, "[!]") + " " + app.styled(statusModifiedStyle, "[M]") +
						" direct/mod.go (" + expectedInlineDiffStat(app, 60, 10) + ")  8 commits · 3 authors · 2 fix",
					app.styled(riskMedStyle, "[~]") + " " + app.styled(statusDeletedStyle, "[D]") +
						" direct/del.go (" + expectedInlineDiffStat(app, 0, 20) + ")  4 commits · 2 authors",
					"• " + app.styled(statusAddedStyle, "[A]") + app.styled(statusBinaryStyle, "[B]") +
						" direct/logo.png (+0 / -0)  1 commit · 1 author",
					"• direct/plain.go (" + expectedInlineDiffStat(app, 1, 0) + ")",
				}
				for i, want := range wantRows {
					got := lines[5+i]
					if noColor {
						if strings.ContainsRune(got, '\x1b') {
							t.Errorf("NoColor direct risk row %d leaked ESC: %q", i, got)
						}
					} else {
						assertValidANSISequences(t, got)
					}
					if got != want {
						t.Errorf("direct risk row %d mismatch:\ngot:  %q\nwant: %q", i, got, want)
					}
				}
			})

			t.Run("top_risk_files_on_parent_dir", func(t *testing.T) {
				_ = moveToFilePath(t, app, "parent")
				detail := app.renderDetailPane(110, 20)
				lines := strings.Split(detail, "\n")
				// Header: title(0), Path(1), Files/Net(2), Risk(3), separator(4), "Top Risk Files:"(5), rows start at 6.
				if len(lines) != 10 {
					t.Fatalf("expected 10 lines, got %d:\n%s", len(lines), detail)
				}
				if got := stripANSI(lines[5]); got != "Top Risk Files:" {
					t.Fatalf("expected Top Risk Files header at line 5, got %q", got)
				}
				wantRows := []string{
					app.styled(riskHighStyle, "[!]") + " " + app.styled(statusModifiedStyle, "[M]") +
						" sub/hot.go (" + expectedInlineDiffStat(app, 10, 2) + ")  9 commits · 3 authors · 1 fix",
					app.styled(riskHighStyle, "[!]") + " " + app.styled(statusDeletedStyle, "[D]") +
						" sub/gone.go (" + expectedInlineDiffStat(app, 0, 6) + ")  7 commits · 2 authors",
					app.styled(riskMedStyle, "[~]") + " " + app.styled(statusAddedStyle, "[A]") + app.styled(statusBinaryStyle, "[B]") +
						" sub/asset.bin (+0 / -0)  3 commits · 2 authors",
					app.styled(riskMedStyle, "[~]") + " sub/unk.go (" + expectedInlineDiffStat(app, 5, 0) + ")  2 commits · 1 author",
				}
				for i, want := range wantRows {
					got := lines[6+i]
					if noColor {
						if strings.ContainsRune(got, '\x1b') {
							t.Errorf("NoColor top risk row %d leaked ESC: %q", i, got)
						}
					} else {
						assertValidANSISequences(t, got)
					}
					if got != want {
						t.Errorf("top risk row %d mismatch:\ngot:  %q\nwant: %q", i, got, want)
					}
				}
			})

			t.Run("renderDirectoryRiskFileRow_ultra_narrow", func(t *testing.T) {
				rowCases := []struct {
					name string
					diff model.FileDiff
					risk model.NodeRisk
				}{
					{
						name: "high_modified",
						diff: model.FileDiff{Path: "pkg/mod.go", Added: 12, Deleted: 4, Status: model.FileStatusModified},
						risk: model.NodeRisk{Level: model.RiskHigh, Commits: 5, Authors: 2},
					},
					{
						name: "med_added_binary",
						diff: model.FileDiff{Path: "pkg/new.bin", Added: 0, Deleted: 0, Status: model.FileStatusAdded, IsBinary: true},
						risk: model.NodeRisk{Level: model.RiskMedium, Commits: 3, Authors: 1},
					},
					{
						name: "low_deleted_binary",
						diff: model.FileDiff{Path: "pkg/old.bin", Added: 0, Deleted: 0, Status: model.FileStatusDeleted, IsBinary: true},
						risk: model.NodeRisk{Level: model.RiskLow},
					},
					{
						name: "low_binary_only",
						diff: model.FileDiff{Path: "pkg/unk.dat", Added: 0, Deleted: 0, Status: model.FileStatusUnknown, IsBinary: true},
						risk: model.NodeRisk{Level: model.RiskLow},
					},
					{
						name: "high_unknown_non_binary",
						diff: model.FileDiff{Path: "pkg/plain.go", Added: 1, Deleted: 0, Status: model.FileStatusUnknown},
						risk: model.NodeRisk{Level: model.RiskHigh, Commits: 4, Authors: 2},
					},
				}

				for _, rc := range rowCases {
					t.Run(rc.name, func(t *testing.T) {
						for w := 1; w <= 45; w++ {
							row := app.renderDirectoryRiskFileRow(rc.diff, rc.risk, "pkg", w)
							if noColor {
								if strings.ContainsRune(row, '\x1b') {
									t.Errorf("NoColor w=%d leaked ESC: %q", w, row)
								}
							} else {
								assertValidANSISequences(t, row)
							}
							if gotW := lipgloss.Width(stripANSI(row)); gotW > w {
								t.Errorf("w=%d overflowed (%d > %d): %q", w, gotW, w, stripANSI(row))
							}
							if badge := rc.risk.Level.Badge(); badge != "" && w >= lipgloss.Width(badge) {
								wantBadge := app.styled(app.styleForRiskLevel(rc.risk.Level), badge)
								if !strings.HasPrefix(row, wantBadge) {
									t.Errorf("w=%d lost risk badge prefix %q: %q", w, wantBadge, row)
								}
							}
						}
					})
				}
			})
		})
	}
}

func TestTreeStatusBadges_AppViewE2E_80x24(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		for _, focus := range []struct {
			name string
			mode paneFocus
		}{
			{name: "focusTree", mode: focusTree},
			{name: "focusDetail", mode: focusDetail},
		} {
			t.Run(fmt.Sprintf("noColor_%v_%s", noColor, focus.name), func(t *testing.T) {
				if !noColor {
					setTrueColorProfile(t)
				}
				rep := makeStatusBadgeTreeReport()
				app := NewAppModel(rep, Options{NoColor: noColor})
				_, _ = app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				app.focus = focus.mode

				// 1. Directory selected: left tree shows file badges, right pane shows "• [X] path".
				app.cursor = 1 // pkg
				dirView := app.View()
				assertViewWithinBounds(t, dirView, 80, 24, noColor, focus.mode == focusTree)
				plainDirView := stripANSI(dirView)
				dirWant := []string{"• [A] pkg/add.go", "• [M] pkg/mod.go", "• [D] pkg/del.go", "• [B] pkg/unk.dat", "• [A][B] pkg/new.png", "• [M][B] pkg/upd.png", "• [D][B] pkg/old.png", "• pkg/plain.go"}
				if focus.mode == focusTree {
					dirWant = append(dirWant, "[A] add.go", "[M] mod.go", "[D] del.go", "[B] unk.dat", "[A][B] new.png")
				} else {
					dirWant = append(dirWant, "[A]", "[M]", "[D]", "[B]", "[A][B]", "[M][B]", "[D][B]")
				}
				for _, want := range dirWant {
					if !strings.Contains(plainDirView, want) {
						t.Errorf("dir View missing %q:\n%s", want, plainDirView)
					}
				}

				// 2. File selected: left tree and right Diff summary both show status badges.
				app.cursor = 6 // pkg/new.png ([A][B])
				fileView := app.View()
				assertViewWithinBounds(t, fileView, 80, 24, noColor, focus.mode == focusTree)
				plainFileView := stripANSI(fileView)
				fileWant := []string{"[A][B]  Diff: +0 / -0"}
				if focus.mode == focusTree {
					fileWant = append(fileWant, "[A][B] new.png")
				} else {
					fileWant = append(fileWant, "[A][B]")
				}
				for _, want := range fileWant {
					if !strings.Contains(plainFileView, want) {
						t.Errorf("file View missing %q:\n%s", want, plainFileView)
					}
				}
			})
		}
	}
}

func assertViewWithinBounds(t *testing.T, view string, maxWidth, maxHeight int, noColor, checkHeight bool) {
	t.Helper()
	if noColor {
		if strings.ContainsRune(view, '\x1b') {
			t.Errorf("NoColor View leaked ESC")
		}
	} else {
		assertValidANSISequences(t, view)
	}
	lines := strings.Split(view, "\n")
	if checkHeight && len(lines) > maxHeight {
		t.Errorf("View height %d exceeds %d", len(lines), maxHeight)
	}
	for i, line := range lines {
		if w := lipgloss.Width(stripANSI(line)); w > maxWidth {
			t.Errorf("View line %d width %d exceeds %d: %q", i, w, maxWidth, stripANSI(line))
		}
	}
}
