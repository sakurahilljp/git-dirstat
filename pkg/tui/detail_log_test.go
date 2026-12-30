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

func sampleLogEntries() []model.LogEntry {
	t1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	t2 := time.Date(2025, 11, 1, 9, 15, 0, 0, time.UTC)
	return []model.LogEntry{
		{
			Hash:         "1111111111111111111111111111111111111111",
			ShortHash:    "1111111",
			AuthorName:   "Alice",
			AuthorEmail:  "alice@example.com",
			Date:         t1,
			Subject:      "feat: add interactive log view with very long subject for truncation",
			Message:      "feat: add interactive log view\n\nBody line one.\r\nBody\tline two.",
			FilesChanged: 1,
			Added:        12,
			Deleted:      3,
			StatsLoaded:  true,
		},
		{
			Hash:         "2222222222222222222222222222222222222222",
			ShortHash:    "2222222",
			AuthorName:   "Bob",
			AuthorEmail:  "",
			Date:         t2,
			Subject:      "chore: cleanup",
			Message:      "",
			FilesChanged: 3,
			Added:        25,
			Deleted:      10,
			StatsLoaded:  true,
		},
	}
}

func TestAppModel_LogTreeExpandKeyChange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		logLoader func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error)
	}{
		{name: "without LogLoader", logLoader: nil},
		{
			name: "with LogLoader",
			logLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats}, nil
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:   true,
				LogLoader: tc.logLoader,
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			_ = moveToFilePath(t, app, "pkg/")
			initialCount := len(app.visibleNodes)
			if !app.currentNode().Expanded {
				t.Fatalf("expected pkg/ initially expanded")
			}

			// 'l' must NOT expand/collapse directory.
			_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
			deliverLogTestCmd(app, cmd)
			if !app.currentNode().Expanded || len(app.visibleNodes) != initialCount {
				t.Errorf("'l' unexpectedly toggled directory expansion: expanded=%v visible=%d (want %d)",
					app.currentNode().Expanded, len(app.visibleNodes), initialCount)
			}

			// Enter, Space, and Right still toggle directory expand/collapse.
			for _, key := range []tea.KeyMsg{
				{Type: tea.KeyEnter},
				{Type: tea.KeySpace},
				{Type: tea.KeyRight},
			} {
				wasExpanded := app.currentNode().Expanded
				_, _ = app.Update(key)
				if app.currentNode().Expanded == wasExpanded {
					t.Errorf("key %q failed to toggle directory expansion", key.String())
				}
				_, _ = app.Update(key)
				if app.currentNode().Expanded != wasExpanded {
					t.Errorf("key %q failed to toggle directory expansion back", key.String())
				}
			}
		})
	}
}

func TestAppModel_LogDisabledWhenLoaderNil(t *testing.T) {
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:   true,
		LogLoader: nil,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+x"}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})

	// Tree focus footer omits [l/L] Log.
	if footer := app.renderFooter(); strings.Contains(footer, "[l/L] Log") || strings.Contains(footer, "[l] Log") {
		t.Errorf("expected log binding omitted from tree footer when LogLoader==nil: %q", footer)
	}

	// Pressing l/L in tree focus does nothing.
	for _, r := range []rune{'l', 'L'} {
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		if cmd != nil || app.logMode != logModeNone {
			t.Errorf("tree %q with nil LogLoader: got cmd=%v mode=%v", string(r), cmd, app.logMode)
		}
	}

	// Pressing l/L in detail focus does nothing and footer omits log hints.
	dCmd := moveToFilePath(t, app, "pkg/tree.go")
	deliverLogTestCmd(app, dCmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if footer := app.renderFooter(); strings.Contains(footer, "[l/L] Log") || strings.Contains(footer, "[l] Log") || strings.Contains(footer, "[L] Detail") {
		t.Errorf("expected log bindings omitted from detail footer when LogLoader==nil: %q", footer)
	}
	for _, r := range []rune{'l', 'L'} {
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		if cmd != nil || app.logMode != logModeNone {
			t.Errorf("detail %q with nil LogLoader: got cmd=%v mode=%v", string(r), cmd, app.logMode)
		}
	}
}

func TestAppModel_LogSymmetricStateMachineBothPanes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantFocus paneFocus
		enterTab  bool
	}{
		{name: "tree_pane", wantFocus: focusTree, enterTab: false},
		{name: "detail_pane", wantFocus: focusDetail, enterTab: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor: true,
				DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
					return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+x"}, nil
				},
				LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
					return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
				},
			})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
			deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
			if tc.enterTab {
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
			}

			steps := []struct {
				key  rune
				want logMode
			}{
				{'l', logModeOneline},
				{'L', logModeDetail},
				{'l', logModeOneline},
				{'l', logModeNone},
				{'L', logModeDetail},
				{'L', logModeNone},
			}
			for i, st := range steps {
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{st.key}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != st.want {
					t.Errorf("step %d (%q): logMode = %v, want %v", i, string(st.key), app.logMode, st.want)
				}
				if app.focus != tc.wantFocus {
					t.Errorf("step %d (%q): focus changed to %v, want %v", i, string(st.key), app.focus, tc.wantFocus)
				}
			}
		})
	}
}

func TestAppModel_LogFollowsTreeCursorAndResetsDetailState(t *testing.T) {
	type call struct {
		path         string
		isDir        bool
		includeStats bool
	}
	var calls []call
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			calls = append(calls, call{path: path, isDir: isDir, includeStats: includeStats})
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			return model.CommitInfo{Hash: hash, ShortHash: hash[:7], AuthorName: "Alice", Message: "msg-" + hash[:7]}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	// Enter oneline log on root ".".
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 1 || calls[0] != (call{path: ".", isDir: true, includeStats: false}) {
		t.Fatalf("unexpected initial log call: %+v", calls)
	}

	// Open commit detail panel and move detailCursor to 1.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, spaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	deliverLogTestCmd(app, spaceCmd)
	if !app.showCommitDetail || app.detailCursor != 1 {
		t.Fatalf("expected commit detail open at cursor 1, got open=%v cursor=%d", app.showCommitDetail, app.detailCursor)
	}

	// Return to tree and move to pkg/tree.go: log mode persists, detailCursor resets, panel closes.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
	if app.logMode != logModeOneline {
		t.Errorf("expected logModeOneline preserved, got %v", app.logMode)
	}
	if app.detailCursor != 0 {
		t.Errorf("expected detailCursor reset to 0, got %d", app.detailCursor)
	}
	if app.showCommitDetail {
		t.Errorf("expected commit detail panel closed after changing path")
	}
	last := calls[len(calls)-1]
	if last != (call{path: "pkg/tree.go", isDir: false, includeStats: false}) {
		t.Errorf("expected log load for pkg/tree.go, got %+v", last)
	}

	// Switch to detail log and move to README.md: loads with includeStats=true.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	deliverLogTestCmd(app, moveToFilePath(t, app, "README.md"))
	if app.logMode != logModeDetail {
		t.Errorf("expected logModeDetail preserved, got %v", app.logMode)
	}
	last = calls[len(calls)-1]
	if last != (call{path: "README.md", isDir: false, includeStats: true}) {
		t.Errorf("expected detail log load for README.md, got %+v", last)
	}
}

func TestAppModel_LogToggleOffAndBlameInteractions(t *testing.T) {
	newApp := func() *AppModel {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return model.FilePatch{Path: path, Diff: "@@ -1 +1 @@\n+diffline"}, nil
			},
			BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
				return model.FileBlame{
					Path: path,
					SourceLines: []model.SourceBlameLine{
						{LineNo: 1, Text: "blameline", Blame: model.BlameLine{Hash: "1111111", FullHash: "1111111111111111111111111111111111111111", AuthorName: "Alice"}},
					},
				}, nil
			},
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
		return app
	}

	t.Run("toggle off returns to Diff even when entered from Blame", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			blameKey rune
			logKey   rune
		}{
			{"blameDate_then_oneline", 'b', 'l'},
			{"blame_then_detail", 'B', 'L'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				deliverLogTestCmd(app, cmd)
				if !app.showBlame {
					t.Fatalf("expected showBlame=true after %q", string(tc.blameKey))
				}
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode == logModeNone || app.showBlame {
					t.Fatalf("expected log mode active and showBlame=false, got mode=%v showBlame=%v", app.logMode, app.showBlame)
				}
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != logModeNone || app.showBlame {
					t.Errorf("expected normal Diff view after toggling off %q, got mode=%v showBlame=%v", string(tc.logKey), app.logMode, app.showBlame)
				}
				if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Diff" {
					t.Errorf("header title = %q, want %q", title, "Details / Diff")
				}
			})
		}
	})

	t.Run("toggle off on directory returns to Details / Files", func(t *testing.T) {
		app := newApp()
		_ = moveToFilePath(t, app, "pkg/")
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Files" {
			t.Errorf("header title = %q, want %q", title, "Details / Files")
		}
	})

	t.Run("b/B on file exits log mode into Blame+Date/Blame", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			logKey   rune
			blameKey rune
			wantDate bool
		}{
			{"oneline_to_blameDate", 'l', 'b', true},
			{"oneline_to_blame", 'l', 'B', false},
			{"detail_to_blameDate", 'L', 'b', true},
			{"detail_to_blame", 'L', 'B', false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				deliverLogTestCmd(app, cmd)
				if app.logMode != logModeNone {
					t.Errorf("expected logModeNone after %q on file, got %v", string(tc.blameKey), app.logMode)
				}
				if !app.showBlame || app.opts.ShowBlameDate != tc.wantDate {
					t.Errorf("got showBlame=%v showDate=%v, want true/%v", app.showBlame, app.opts.ShowBlameDate, tc.wantDate)
				}
			})
		}
	})

	t.Run("b/B on directory leaves log mode unchanged", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			logKey   rune
			wantMode logMode
			blameKey rune
		}{
			{"oneline_b", 'l', logModeOneline, 'b'},
			{"oneline_B", 'l', logModeOneline, 'B'},
			{"detail_b", 'L', logModeDetail, 'b'},
			{"detail_B", 'L', logModeDetail, 'B'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := newApp()
				_ = moveToFilePath(t, app, "pkg/")
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.logKey}})
				deliverLogTestCmd(app, cmd)
				_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.blameKey}})
				if cmd != nil {
					t.Errorf("expected nil cmd pressing %q on directory in log mode", string(tc.blameKey))
				}
				if app.logMode != tc.wantMode || app.showBlame {
					t.Errorf("expected logMode=%v showBlame=false, got logMode=%v showBlame=%v", tc.wantMode, app.logMode, app.showBlame)
				}
			})
		}
	})
}

func TestAppModel_LogOnelineRendering(t *testing.T) {
	t.Run("fields, width truncation, no-color marker, and truncation note", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				entries := sampleLogEntries()
				entries = append(entries, model.LogEntry{
					Hash:       "3333333333333333333333333333333333333333",
					ShortHash:  "",
					AuthorName: "\x1b[31mEve\x1b[0m",
					Subject:    "",
				})
				return model.PathLog{Path: path, IsDir: isDir, Entries: entries, Truncated: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		view := app.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in NoColor oneline log:\n%q", view)
		}
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Log [top 3]" {
			t.Errorf("header title = %q, want %q", title, "Details / Log [top 3]")
		}

		rows := strings.Split(app.detailViewport.View(), "\n")
		if !strings.HasPrefix(rows[0], ">1111111 2025-11-02 Alice   ") {
			t.Errorf("row 0 unexpected prefix: %q", rows[0])
		}
		if !strings.Contains(rows[0], "…") {
			t.Errorf("expected truncated long subject with ellipsis in row 0: %q", rows[0])
		}
		if !strings.HasPrefix(rows[1], " 2222222 2025-11-01 Bob      chore: cleanup") {
			t.Errorf("row 1 unexpected content: %q", rows[1])
		}
		if !strings.Contains(rows[2], "3333333") || !strings.Contains(rows[2], "Eve") || !strings.Contains(rows[2], "(no subject)") {
			t.Errorf("row 2 expected short hash, sanitized author, and '(no subject)': %q", rows[2])
		}
		if !strings.Contains(rows[3], "... (showing latest 3 commits)") {
			t.Errorf("missing truncation note row: %q", rows[3])
		}

		// Very narrow width <= metaPlainWidth (28) truncates row cleanly.
		app.detailViewport.Width = 20
		app.refreshDetailViewport(false)
		narrowRows := strings.Split(app.detailViewport.View(), "\n")
		if gotW := lipgloss.Width(narrowRows[0]); gotW > 20 {
			t.Errorf("narrow row width = %d, want <= 20: %q", gotW, narrowRows[0])
		}
	})

	t.Run("color mode highlights focused row", func(t *testing.T) {
		prev := lipgloss.ColorProfile()
		lipgloss.SetColorProfile(termenv.TrueColor)
		t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: false,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, Entries: sampleLogEntries()}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		if strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("expected no active highlight while focusTree")
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if !strings.Contains(app.detailViewport.View(), "48;5;237") {
			t.Errorf("expected active highlight 48;5;237 while focusDetail")
		}
	})

	t.Run("loading, empty, and error states", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if title := app.detailHeaderTitle(app.currentNode(), 60); !strings.Contains(title, "[loading...]") {
			t.Errorf("expected [loading...] header, got %q", title)
		}
		// Duplicate ensureLogLoaded while same key is already in-flight returns nil.
		if dupCmd := app.ensureLogLoaded(app.currentNode(), false); dupCmd != nil {
			t.Errorf("expected nil cmd when same log key is already loading")
		}
		if !strings.Contains(app.View(), "Loading log...") {
			t.Errorf("expected 'Loading log...' text in view")
		}

		// Empty history with default message.
		_, _ = app.Update(logLoadedMsg{
			seq: app.logLoadSeq,
			key: logCacheKey{path: ".", isDir: true, includeStats: false},
			log: model.PathLog{Path: ".", IsDir: true},
		})
		if !strings.Contains(app.detailViewport.View(), "No commits found for this path") {
			t.Errorf("expected default empty message, got %q", app.detailViewport.View())
		}

		// Empty history with custom message.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: false}] = logCacheEntry{
			log: model.PathLog{Path: ".", IsDir: true, Message: "Custom empty notice"},
		}
		app.refreshDetailViewport(true)
		if !strings.Contains(app.detailViewport.View(), "Custom empty notice") {
			t.Errorf("expected custom empty message, got %q", app.detailViewport.View())
		}

		// Error state.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: false}] = logCacheEntry{
			err: errors.New("\x1b[31mlog boom\x1b[0m"),
		}
		app.refreshDetailViewport(true)
		if title := app.detailHeaderTitle(app.currentNode(), 60); !strings.Contains(title, "[error]") {
			t.Errorf("expected [error] header, got %q", title)
		}
		vp := app.detailViewport.View()
		if !strings.Contains(vp, "Failed to load log: log boom") || strings.Contains(vp, "\x1b[") {
			t.Errorf("unexpected error viewport content: %q", vp)
		}
	})
}

func TestAppModel_LogDetailRendering(t *testing.T) {
	t.Run("full hash, timestamp, author/email, singular/plural stats, multiline wrap, empty msg, separators, truncation", func(t *testing.T) {
		entries := sampleLogEntries()
		// Add a third commit without StatsLoaded and with a very long line to verify wrapping.
		entries = append(entries, model.LogEntry{
			Hash:        "3333333333333333333333333333333333333333",
			ShortHash:   "3333333",
			AuthorName:  "Carol",
			AuthorEmail: "carol@example.com",
			Subject:     "wrap",
			Message:     strings.Repeat("wordwrap", 10),
			StatsLoaded: false,
		})

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: entries, Truncated: true}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 45})
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		view := app.View()
		if strings.Contains(view, "\x1b[") {
			t.Errorf("found ANSI escape sequence in NoColor detail log:\n%q", view)
		}
		if title := app.detailHeaderTitle(app.currentNode(), 60); title != "Details / Log [Detail] [top 3]" {
			t.Errorf("header title = %q, want %q", title, "Details / Log [Detail] [top 3]")
		}

		vp := app.detailViewport.View()
		for _, want := range []string{
			">1111111111111111111111111111111111111111  2025-11-02 14:30",
			"Author: Alice <alice@example.com>",
			"Stats: 1 file changed, +12 / -3",
			"Body line one.",
			"Body    line two.",
			"2222222222222222222222222222222222222222  2025-11-01 09:15",
			"Author: Bob",
			"Stats: 3 files changed, +25 / -10",
			"(empty commit message)",
			strings.Repeat("─", 20),
			"... (showing latest 3 commits)",
		} {
			if !strings.Contains(vp, want) {
				t.Errorf("detail log viewport missing %q:\n%s", want, vp)
			}
		}
		if strings.Contains(vp, "Author: Bob <") {
			t.Errorf("expected no angle brackets when AuthorEmail is empty:\n%s", vp)
		}
		// Third commit has StatsLoaded=false so only two "Stats:" lines should appear.
		if gotCount := strings.Count(vp, "Stats:"); gotCount != 2 {
			t.Errorf("expected 2 Stats lines, got %d:\n%s", gotCount, vp)
		}

		// Narrow width wraps long hash, stats line, and body cleanly without exceeding width.
		app.detailViewport.Width = 24
		app.refreshDetailViewport(true)
		for i, row := range strings.Split(app.detailViewport.View(), "\n") {
			if gotW := lipgloss.Width(row); gotW > 24 {
				t.Errorf("narrow detail row %d width = %d, want <= 24: %q", i, gotW, row)
			}
		}
	})

	t.Run("loading, empty, and error states", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
				return model.PathLog{}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		if !strings.Contains(app.View(), "Loading detailed log...") {
			t.Errorf("expected 'Loading detailed log...' text in view")
		}

		// Empty state.
		_, _ = app.Update(logLoadedMsg{
			seq: app.logLoadSeq,
			key: logCacheKey{path: ".", isDir: true, includeStats: true},
			log: model.PathLog{Path: ".", IsDir: true, HasStats: true},
		})
		if !strings.Contains(app.detailViewport.View(), "No commits found for this path") {
			t.Errorf("expected empty history message, got %q", app.detailViewport.View())
		}

		// Error state.
		app.logCache[logCacheKey{path: ".", isDir: true, includeStats: true}] = logCacheEntry{
			err: errors.New("detail boom"),
		}
		app.refreshDetailViewport(true)
		if !strings.Contains(app.detailViewport.View(), "Failed to load log: detail boom") {
			t.Errorf("expected error message, got %q", app.detailViewport.View())
		}
	})
}

func TestAppModel_LogCacheReuseDetailToOneline(t *testing.T) {
	type call struct {
		path         string
		isDir        bool
		includeStats bool
	}
	var calls []call
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			calls = append(calls, call{path: path, isDir: isDir, includeStats: includeStats})
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})

	// Load detail log ('L') -> 1 call with includeStats=true.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 1 || !calls[0].includeStats {
		t.Fatalf("expected 1 detail load call, got %+v", calls)
	}

	// Switch to oneline log ('l') -> MUST reuse cached detail entry with 0 extra calls.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if cmd != nil {
		t.Errorf("expected nil cmd when reusing cached detail log for oneline view")
	}
	if len(calls) != 1 {
		t.Errorf("expected cache reuse (1 total call), got %d: %+v", len(calls), calls)
	}
	if !strings.Contains(app.detailViewport.View(), "1111111 2025-11-02 Alice") {
		t.Errorf("expected oneline view rendered from cached detail entry, got:\n%s", app.detailViewport.View())
	}

	// Conversely, loading oneline first on another path and then detail MUST call LogLoader with includeStats=true.
	deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/"))
	if len(calls) != 2 || calls[1].includeStats {
		t.Fatalf("expected oneline call for pkg/, got %+v", calls)
	}
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, cmd)
	if len(calls) != 3 || !calls[2].includeStats || calls[2].path != "pkg/" {
		t.Errorf("expected separate detail load call for pkg/, got %+v", calls)
	}
}

func TestAppModel_LogCommitDetailPanelSpaceBehavior(t *testing.T) {
	t1 := time.Date(2025, 11, 2, 14, 30, 0, 0, time.UTC)
	var commitCalls []string

	// DiffLoader and BlameLoader intentionally nil; directory selected.
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor:     true,
		DiffLoader:  nil,
		BlameLoader: nil,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
		},
		CommitLoader: func(_ context.Context, hash string) (model.CommitInfo, error) {
			commitCalls = append(commitCalls, hash)
			return model.CommitInfo{
				Hash:       hash,
				ShortHash:  hash[:7],
				AuthorName: "Author-" + hash[:3],
				Date:       t1,
				Message:    "Full commit msg for " + hash[:7],
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	_ = moveToFilePath(t, app, "pkg/")

	// Enter oneline log and focus right pane.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Space opens commit detail panel even on directory with nil DiffLoader/BlameLoader.
	_, spaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	deliverLogTestCmd(app, spaceCmd)
	if !app.showCommitDetail {
		t.Fatalf("expected showCommitDetail=true in oneline log on directory")
	}
	if len(commitCalls) != 1 || commitCalls[0] != "1111111111111111111111111111111111111111" {
		t.Fatalf("unexpected commit loader calls: %+v", commitCalls)
	}
	if view := app.View(); !strings.Contains(view, "Full commit msg for 1111111") {
		t.Errorf("expected commit detail panel content in view:\n%s", view)
	}

	// Move down to commit 2 -> updates commit detail panel.
	_, downCmd := app.Update(tea.KeyMsg{Type: tea.KeyDown})
	deliverLogTestCmd(app, downCmd)
	if len(commitCalls) != 2 || commitCalls[1] != "2222222222222222222222222222222222222222" {
		t.Fatalf("unexpected commit loader calls after moving cursor: %+v", commitCalls)
	}
	if view := app.View(); !strings.Contains(view, "Full commit msg for 2222222") {
		t.Errorf("expected commit 2 detail in view:\n%s", view)
	}

	// Space again closes commit detail panel.
	_, closeCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if closeCmd != nil || app.showCommitDetail {
		t.Errorf("expected commit detail panel closed, got cmd=%v open=%v", closeCmd, app.showCommitDetail)
	}

	// Switching to detail log ('L') disables Space.
	_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	deliverLogTestCmd(app, lCmd)
	_, detailSpaceCmd := app.Update(tea.KeyMsg{Type: tea.KeySpace})
	if detailSpaceCmd != nil || app.showCommitDetail {
		t.Errorf("expected Space to be no-op in detail log, got cmd=%v open=%v", detailSpaceCmd, app.showCommitDetail)
	}

	// When CommitLoader is nil, Space in oneline log is a safe no-op.
	appNoCommit := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, Entries: sampleLogEntries()}, nil
		},
	})
	_, _ = appNoCommit.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	_, cmd = appNoCommit.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(appNoCommit, cmd)
	_, _ = appNoCommit.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, spaceNoCommit := appNoCommit.Update(tea.KeyMsg{Type: tea.KeySpace})
	if spaceNoCommit != nil || appNoCommit.showCommitDetail {
		t.Errorf("expected Space no-op when CommitLoader==nil, got cmd=%v open=%v", spaceNoCommit, appNoCommit.showCommitDetail)
	}
}

func TestAppModel_LogStaleAndCrossModeMsgProtection(t *testing.T) {
	manyEntries := make([]model.LogEntry, 30)
	for i := range manyEntries {
		manyEntries[i] = model.LogEntry{
			Hash:       fmt.Sprintf("%040d", i+1),
			ShortHash:  fmt.Sprintf("%07d", i+1),
			AuthorName: "Dev",
			Date:       time.Date(2025, 11, 1, 0, 0, 0, 0, time.UTC),
			Subject:    fmt.Sprintf("commit-entry-%02d", i+1),
		}
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return model.FilePatch{Path: path, Diff: "+fresh-diff"}, nil
		},
		BlameLoader: func(_ context.Context, path string) (model.FileBlame, error) {
			return model.FileBlame{Path: path, SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "fresh-blame"}}}, nil
		},
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: manyEntries}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 16})
	_ = moveToFilePath(t, app, "pkg/tree.go")
	diffSeq := app.loadSeq

	// Enter oneline log and load entries.
	_, logCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, logCmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

	// Scroll down so YOffset > 0.
	for i := 0; i < 15; i++ {
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	scrollBefore := app.detailViewport.YOffset
	if scrollBefore <= 0 {
		t.Fatalf("expected YOffset > 0 after scrolling down, got %d", scrollBefore)
	}
	vpBefore := app.detailViewport.View()

	// 1. Stale logLoadedMsg (wrong seq) must be cached but not overwrite viewport or scroll.
	staleKey := logCacheKey{path: "README.md", isDir: false, includeStats: false}
	_, _ = app.Update(logLoadedMsg{
		seq: app.logLoadSeq - 1,
		key: staleKey,
		log: model.PathLog{Path: "README.md", IsDir: false, Entries: []model.LogEntry{{ShortHash: "aaaaaaa", Subject: "STALE-LOG"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("stale logLoadedMsg altered active log view or scroll offset")
	}
	if _, ok := app.logCache[staleKey]; !ok {
		t.Errorf("expected stale logLoadedMsg to still populate logCache")
	}

	// 2. Late diffLoadedMsg with matching seq while in log mode must be cached without overwriting or resetting scroll.
	_, _ = app.Update(diffLoadedMsg{
		seq:   diffSeq,
		path:  "pkg/tree.go",
		patch: model.FilePatch{Path: "pkg/tree.go", Diff: "+LATE-DIFF"},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("diffLoadedMsg overwrote or reset scroll in active log view")
	}
	if _, ok := app.diffCache["pkg/tree.go"]; !ok {
		t.Errorf("expected diffLoadedMsg to still populate diffCache")
	}

	// 3. Late blameLoadedMsg with matching seq while in log mode must be cached without overwriting or resetting scroll.
	_, _ = app.Update(blameLoadedMsg{
		seq:   app.blameLoadSeq,
		path:  "pkg/tree.go",
		blame: model.FileBlame{Path: "pkg/tree.go", SourceLines: []model.SourceBlameLine{{LineNo: 1, Text: "LATE-BLAME"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("blameLoadedMsg overwrote or reset scroll in active log view")
	}
	if _, ok := app.blameCache["pkg/tree.go"]; !ok {
		t.Errorf("expected blameLoadedMsg to still populate blameCache")
	}

	// 4. logLoadedMsg with matching seq but mismatched isDir does not overwrite or reset scroll.
	mismatchKey := logCacheKey{path: "pkg/tree.go", isDir: true, includeStats: false}
	_, _ = app.Update(logLoadedMsg{
		seq: app.logLoadSeq,
		key: mismatchKey,
		log: model.PathLog{Path: "pkg/tree.go", IsDir: true, Entries: []model.LogEntry{{ShortHash: "bbbbbbb", Subject: "WRONG-ISDIR"}}},
	})
	if app.detailViewport.YOffset != scrollBefore || app.detailViewport.View() != vpBefore {
		t.Errorf("mismatched isDir logLoadedMsg altered active log view or scroll offset")
	}
}

func TestAppModel_LogHelpAndFooterStrings(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	logLoader := func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
		return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
	}
	diffLoader := func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
		return model.FilePatch{Path: path, Diff: "+x"}, nil
	}
	blameLoader := func(_ context.Context, path string) (model.FileBlame, error) {
		return model.FileBlame{Path: path}, nil
	}

	t.Run("footer with LogLoader only (no BlameLoader)", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true, LogLoader: logLoader})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		if f := app.renderFooter(); !strings.Contains(f, "[l/L] Log") || strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
			t.Errorf("unexpected tree footer: %q", f)
		}

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if f := app.renderFooter(); !strings.Contains(f, "Focus: Diff") || !strings.Contains(f, "[l] Log") || !strings.Contains(f, "[L] Detail") || strings.Contains(f, "[b/B] Blame") || strings.Contains(f, "[b] Blame") || strings.Contains(f, "[B] Blame") {
			t.Errorf("unexpected detail diff footer: %q", f)
		}

		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		fOneline := app.renderFooter()
		for _, want := range []string{"Focus: Log", "[Space] Commit", "[l] Log", "[L] Detail"} {
			if !strings.Contains(fOneline, want) {
				t.Errorf("oneline log footer missing %q: %q", want, fOneline)
			}
		}
		if strings.Contains(fOneline, "[b/B] Blame") || strings.Contains(fOneline, "[b] Blame") || strings.Contains(fOneline, "[B] Blame") {
			t.Errorf("oneline log footer unexpectedly showed blame binding: %q", fOneline)
		}

		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		fDetail := app.renderFooter()
		for _, want := range []string{"Focus: Log", "[d/u/PgUp/PgDn] Page", "[l] Log", "[L] Detail"} {
			if !strings.Contains(fDetail, want) {
				t.Errorf("detail log footer missing %q: %q", want, fDetail)
			}
		}
		if strings.Contains(fDetail, "[Space] Commit") || strings.Contains(fDetail, "[b/B] Blame") || strings.Contains(fDetail, "[b] Blame") || strings.Contains(fDetail, "[B] Blame") {
			t.Errorf("detail log footer unexpectedly contained disabled bindings: %q", fDetail)
		}
	})

	t.Run("footer with both LogLoader and BlameLoader plus color width", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:     false,
			DiffLoader:  diffLoader,
			BlameLoader: blameLoader,
			LogLoader:   logLoader,
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		deliverLogTestCmd(app, moveToFilePath(t, app, "pkg/tree.go"))
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})

		// Diff mode footer includes [l/L] Log, [b] Blame+Date, and [B] Blame.
		if f := app.renderFooter(); !strings.Contains(f, "[l/L] Log") || !strings.Contains(f, "[b] Blame+Date") || !strings.Contains(f, "[B] Blame") || strings.Contains(f, "[b/B] Blame") {
			t.Errorf("diff footer with both loaders missing/unexpected bindings: %q", f)
		}

		// Blame+Date mode footer also includes [l/L] Log, [b] Blame+Date, and [B] Blame.
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
		deliverLogTestCmd(app, bCmd)
		if f := app.renderFooter(); !strings.Contains(f, "Focus: Blame") || !strings.Contains(f, "[l/L] Log") || !strings.Contains(f, "[b] Blame+Date") || !strings.Contains(f, "[B] Blame") || strings.Contains(f, "[b/B] Blame") {
			t.Errorf("blame footer with both loaders missing/unexpected bindings: %q", f)
		}

		// Oneline log footer includes [b/B] Blame and fits 2 rows <= width.
		_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		deliverLogTestCmd(app, cmd)
		fOneline := app.renderFooter()
		onelineRows := strings.Split(fOneline, "\n")
		if !strings.Contains(fOneline, "[b/B] Blame") || len(onelineRows) != 2 || lipgloss.Width(fOneline) > 160 {
			t.Errorf("unexpected oneline log color footer (rows=%d w=%d): %q", len(onelineRows), lipgloss.Width(fOneline), fOneline)
		}

		// Detail log footer includes [b/B] Blame and fits 2 rows <= width.
		_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		deliverLogTestCmd(app, cmd)
		fDetail := app.renderFooter()
		detailRows := strings.Split(fDetail, "\n")
		if !strings.Contains(fDetail, "[b/B] Blame") || len(detailRows) != 2 || lipgloss.Width(fDetail) > 160 {
			t.Errorf("unexpected detail log color footer (rows=%d w=%d): %q", len(detailRows), lipgloss.Width(fDetail), fDetail)
		}

		// Help modal documents l, L, Space, and → (resize tall enough so full page fits).
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 70})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		helpView := app.View()
		for _, want := range []string{
			"→             Expand directory",
			"Toggle commit detail panel (Diff / Blame / Oneline Log)",
			"Toggle one-line commit log (Normal / Blame / Detail ⇄ Log)",
			"Toggle detailed commit log (Normal / Blame / Log ⇄ Detail)",
		} {
			if !strings.Contains(helpView, want) {
				t.Errorf("help modal missing %q:\n%s", want, helpView)
			}
		}

		// Close help and move back to a directory: [b/B] Blame hint should be hidden in Log mode on directories.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		app.cursor = 0
		deliverLogTestCmd(app, app.onSelectionChanged())
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if fDir := app.renderFooter(); strings.Contains(fDir, "[b/B] Blame") || strings.Contains(fDir, "[b] Blame") || strings.Contains(fDir, "[B] Blame") {
			t.Errorf("expected log footer on directory to hide blame binding: %q", fDir)
		}
	})
}

func TestAppModel_LogTruncationFooterVisibleOnEndJump(t *testing.T) {
	many := make([]model.LogEntry, 30)
	for i := range many {
		many[i] = model.LogEntry{
			Hash:       fmt.Sprintf("%040x", i+1),
			ShortHash:  fmt.Sprintf("%07x", i+1),
			AuthorName: "Dev",
			Date:       time.Date(2025, 11, 1, 12, 0, 0, 0, time.UTC),
			Subject:    fmt.Sprintf("commit %02d", i+1),
		}
	}
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		LogLoader: func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
			return model.PathLog{
				Path:      path,
				IsDir:     isDir,
				Entries:   many,
				Truncated: true,
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 18})
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	deliverLogTestCmd(app, cmd)
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})

	vpView := app.detailViewport.View()
	if !strings.Contains(vpView, "commit 30") || !strings.Contains(vpView, "... (showing latest 30 commits)") {
		t.Errorf("expected last commit and truncation footer visible after 'G':\n%s", vpView)
	}
}

func TestAppModel_LogRangeLabelHeader(t *testing.T) {
	curr := &model.TreeNode{Path: "pkg/tree.go", IsDir: false}
	loader := func(_ context.Context, path string, isDir bool, includeStats bool) (model.PathLog, error) {
		return model.PathLog{Path: path, IsDir: isDir, HasStats: includeStats, Entries: sampleLogEntries()}, nil
	}

	tests := []struct {
		name      string
		rangeLbl  string
		mode      logMode
		loading   bool
		cacheErr  error
		truncated bool
		width     int
		want      string
	}{
		{
			name:     "oneline with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			width:    60,
			want:     "Details / Log [abc1234..def5678]",
		},
		{
			name:     "detail with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeDetail,
			width:    60,
			want:     "Details / Log [Detail] [abc1234..def5678]",
		},
		{
			name:     "loading with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			loading:  true,
			width:    60,
			want:     "Details / Log [abc1234..def5678] [loading...]",
		},
		{
			name:     "error with range label",
			rangeLbl: "abc1234..def5678",
			mode:     logModeOneline,
			cacheErr: errors.New("boom"),
			width:    60,
			want:     "Details / Log [abc1234..def5678] [error]",
		},
		{
			name:      "truncated oneline with range label",
			rangeLbl:  "abc1234..def5678",
			mode:      logModeOneline,
			truncated: true,
			width:     60,
			want:      "Details / Log [abc1234..def5678] [top 2]",
		},
		{
			name:      "truncated detail with range label",
			rangeLbl:  "abc1234..def5678",
			mode:      logModeDetail,
			truncated: true,
			width:     60,
			want:      "Details / Log [Detail] [abc1234..def5678] [top 2]",
		},
		{
			name:     "empty range label omits brackets",
			rangeLbl: "",
			mode:     logModeOneline,
			width:    60,
			want:     "Details / Log",
		},
		{
			name:     "whitespace range label omits brackets",
			rangeLbl: "   \t  ",
			mode:     logModeDetail,
			width:    60,
			want:     "Details / Log [Detail]",
		},
		{
			name:     "sanitizes ANSI and control chars",
			rangeLbl: "\x1b[31mabc1234\x1b[0m\r\n\x1b]0;title\x07..def5678\tend",
			mode:     logModeOneline,
			width:    80,
			want:     "Details / Log [abc1234  ..def5678    end]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{
				NoColor:       true,
				LogLoader:     loader,
				LogRangeLabel: tc.rangeLbl,
			})
			app.logMode = tc.mode
			includeStats := tc.mode == logModeDetail
			key := logCacheKey{path: curr.Path, isDir: curr.IsDir, includeStats: includeStats}
			if tc.loading {
				app.logLoading = true
				app.logLoadingKey = key
			} else if tc.cacheErr != nil {
				app.logCache[key] = logCacheEntry{err: tc.cacheErr}
			} else {
				app.logCache[key] = logCacheEntry{
					log: model.PathLog{
						Path:      curr.Path,
						IsDir:     curr.IsDir,
						HasStats:  includeStats,
						Entries:   sampleLogEntries(),
						Truncated: tc.truncated,
					},
				}
			}

			got := app.detailHeaderTitle(curr, tc.width)
			if got != tc.want {
				t.Errorf("detailHeaderTitle() = %q, want %q", got, tc.want)
			}
			if strings.ContainsAny(got, "\x1b\x07\r\n\t") {
				t.Errorf("detailHeaderTitle() leaked control/escape chars: %q", got)
			}
		})
	}

	t.Run("narrow width truncates cleanly with ellipsis", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor:       true,
			LogLoader:     loader,
			LogRangeLabel: "abc1234..def5678",
		})
		app.logMode = logModeDetail
		got := app.detailHeaderTitle(curr, 20)
		if gotW := lipgloss.Width(got); gotW > 20 {
			t.Errorf("width = %d, want <= 20: %q", gotW, got)
		}
		if !strings.HasSuffix(got, "…") {
			t.Errorf("expected trailing ellipsis on narrow header, got %q", got)
		}
	})
}

func TestLogOnelineEllipsisLiteralVsSynthetic(t *testing.T) {
	enableTrueColor(t)
	root := &model.TreeNode{Name: ".", Path: ".", IsDir: true, Expanded: true}
	metaPlainWidth := blameHashWidth + 1 + blameDateWidth + 1 + blameAuthorWidth + 1

	makeEntry := func(subject string) model.LogEntry {
		return model.LogEntry{
			Hash:       strings.Repeat("1", 40),
			ShortHash:  "1111111",
			AuthorName: "Alice",
			Date:       time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC),
			Subject:    subject,
		}
	}

	t.Run("normal branch literal trailing ellipsis fitting width is highlighted", func(t *testing.T) {
		app := NewAppModel(&model.TreeReport{Root: root}, Options{})
		entry := makeEntry("wait…")
		exactWidth := metaPlainWidth + lipgloss.Width(entry.Subject)

		for _, tc := range []struct {
			name   string
			width  int
			hl     rowHighlight
			wantBg string
		}{
			{name: "exact fit none", width: exactWidth, hl: rowHighlightNone, wantBg: "48;5;186"},
			{name: "exact fit current", width: exactWidth, hl: rowHighlightCurrent, wantBg: "48;5;214"},
			{name: "extra slack none", width: exactWidth + 10, hl: rowHighlightNone, wantBg: "48;5;186"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				row, matched := app.formatLogOnelineRowWithQuery(entry, tc.width, tc.hl, "…")
				if !matched {
					t.Fatalf("expected literal trailing ellipsis to match, got matched=false for %q", row)
				}
				if !strings.Contains(row, tc.wantBg) {
					t.Errorf("expected highlight %s for literal trailing ellipsis, got %q", tc.wantBg, row)
				}
				if rendered := app.renderLogOnelineRowWithQuery(entry, tc.width, tc.hl, "…"); rendered != row {
					t.Errorf("renderLogOnelineRowWithQuery mismatch:\ngot =%q\nwant=%q", rendered, row)
				}
				_, visMatched := app.formatLogOnelineRowInternal(entry, tc.width, tc.hl, "…", false)
				if !visMatched {
					t.Errorf("expected checkFullMatch=false to also match literal trailing ellipsis")
				}
			})
		}
	})

	t.Run("normal branch overflowing subject ending with ellipsis leaves synthetic ellipsis unhighlighted", func(t *testing.T) {
		app := NewAppModel(&model.TreeReport{Root: root}, Options{})
		entry := makeEntry("abcdef…")
		width := metaPlainWidth + lipgloss.Width("abcdef") // 1 column short of full subject

		row, fullMatched := app.formatLogOnelineRowWithQuery(entry, width, rowHighlightNone, "…")
		if strings.Contains(row, "48;5;186") || strings.Contains(row, "48;5;214") {
			t.Errorf("synthetic ellipsis must not be highlighted: %q", row)
		}
		if !strings.HasSuffix(stripANSI(row), "…") {
			t.Errorf("expected trailing ellipsis in %q", stripANSI(row))
		}
		if !fullMatched {
			t.Errorf("expected checkFullMatch=true to detect literal ellipsis in full subject")
		}
		rowVis, visMatched := app.formatLogOnelineRowInternal(entry, width, rowHighlightNone, "…", false)
		if visMatched {
			t.Errorf("expected checkFullMatch=false not to match synthetic ellipsis")
		}
		if rowVis != row {
			t.Errorf("rendered mismatch between checkFullMatch true/false")
		}

		// When an earlier literal ellipsis survives truncation, only that literal
		// ellipsis is highlighted while the synthetic trailing ellipsis stays unhighlighted.
		entryInternal := makeEntry("a…bcdefgh")
		intRow, intMatched := app.formatLogOnelineRowWithQuery(entryInternal, metaPlainWidth+5, rowHighlightNone, "…")
		if !intMatched {
			t.Fatalf("expected internal literal ellipsis to match: %q", intRow)
		}
		if got := strings.Count(intRow, "48;5;186"); got != 1 {
			t.Errorf("expected exactly 1 highlighted literal ellipsis, got %d in %q", got, intRow)
		}
		if !strings.HasSuffix(stripANSI(intRow), "…") {
			t.Errorf("expected trailing synthetic ellipsis in %q", stripANSI(intRow))
		}
		idx := strings.LastIndex(intRow, "48;5;186")
		afterHighlight := intRow[idx:]
		plainTail := stripANSI(afterHighlight)
		if !strings.HasSuffix(plainTail, "…") {
			t.Errorf("expected trailing rune after last highlight to be synthetic ellipsis: %q", intRow)
		}
		if strings.Count(plainTail, "…") < 2 {
			t.Errorf("expected literal ellipsis followed by unhighlighted synthetic ellipsis, got tail %q", afterHighlight)
		}
		resetIdx := strings.Index(afterHighlight, "\x1b[0m")
		lastEllipsisIdx := strings.LastIndex(afterHighlight, "…")
		if resetIdx < 0 || lastEllipsisIdx < resetIdx {
			t.Errorf("expected synthetic trailing ellipsis after highlight reset, got tail %q", afterHighlight)
		}
	})

	t.Run("narrow branch fits vs truncates including width 1 and checkFullMatch", func(t *testing.T) {
		app := NewAppModel(&model.TreeReport{Root: root}, Options{})
		ellipsisEntry := makeEntry("subject ends with hidden-tail…")
		plainEntry := makeEntry("subject ends with hidden-tail")

		// width == 0 does not truncate in truncateToWidthWithFlag, so a literal
		// trailing ellipsis in plain text is highlighted on the narrow branch.
		rowNoTrunc, matchedNoTrunc := app.formatLogOnelineRowWithQuery(ellipsisEntry, 0, rowHighlightNone, "…")
		if !matchedNoTrunc || !strings.Contains(rowNoTrunc, "48;5;186") {
			t.Errorf("width=0 literal trailing ellipsis expected matched=true with highlight, got matched=%v row=%q", matchedNoTrunc, rowNoTrunc)
		}

		// Positive width == metaPlainWidth with zero-width subject also takes the
		// non-truncated narrow path cleanly without panicking or losing highlights.
		zwEntry := makeEntry("\u200b")
		rowZW, matchedZW := app.formatLogOnelineRowWithQuery(zwEntry, metaPlainWidth, rowHighlightCurrent, "Alice")
		if !matchedZW || !strings.Contains(rowZW, "48;5;214") {
			t.Errorf("zero-width subject at metaPlainWidth expected matched=true with active highlight, got matched=%v row=%q", matchedZW, rowZW)
		}

		for _, w := range []int{1, 10, metaPlainWidth} {
			// Truncated entry whose full subject contains "…": synthetic ellipsis is
			// never highlighted, checkFullMatch=true detects the hidden literal "…",
			// and checkFullMatch=false reports false.
			row, fullMatched := app.formatLogOnelineRowWithQuery(ellipsisEntry, w, rowHighlightNone, "…")
			if gotW := lipgloss.Width(stripANSI(row)); gotW > w {
				t.Errorf("width=%d rendered width=%d > %d: %q", w, gotW, w, row)
			}
			if !strings.HasSuffix(stripANSI(row), "…") {
				t.Errorf("width=%d expected trailing ellipsis in %q", w, stripANSI(row))
			}
			if strings.Contains(row, "48;5;186") || strings.Contains(row, "48;5;214") {
				t.Errorf("width=%d synthetic ellipsis must not be highlighted: %q", w, row)
			}
			if !fullMatched {
				t.Errorf("width=%d expected checkFullMatch=true to detect hidden literal ellipsis", w)
			}
			_, visMatched := app.formatLogOnelineRowInternal(ellipsisEntry, w, rowHighlightNone, "…", false)
			if visMatched {
				t.Errorf("width=%d expected checkFullMatch=false not to match synthetic ellipsis", w)
			}

			// Truncated entry with NO "…" anywhere returns false for both modes.
			rowPlain, matchedPlain := app.formatLogOnelineRowWithQuery(plainEntry, w, rowHighlightNone, "…")
			if matchedPlain || strings.Contains(rowPlain, "48;5;") {
				t.Errorf("width=%d plain entry query='…' expected false without highlight, got matched=%v row=%q", w, matchedPlain, rowPlain)
			}

			// Hidden non-ellipsis token beyond truncation is detected only when checkFullMatch=true.
			rowHidden, matchedHidden := app.formatLogOnelineRowWithQuery(plainEntry, w, rowHighlightNone, "hidden-tail")
			if !matchedHidden || strings.Contains(rowHidden, "48;5;") {
				t.Errorf("width=%d hidden-tail checkFullMatch=true expected true without highlight, got matched=%v row=%q", w, matchedHidden, rowHidden)
			}
			_, visHidden := app.formatLogOnelineRowInternal(plainEntry, w, rowHighlightNone, "hidden-tail", false)
			if visHidden {
				t.Errorf("width=%d hidden-tail checkFullMatch=false expected false", w)
			}
			if rendered := app.renderLogOnelineRowWithQuery(plainEntry, w, rowHighlightNone, "hidden-tail"); rendered != rowHidden {
				t.Errorf("width=%d renderLogOnelineRowWithQuery mismatch", w)
			}
		}

		// At width == 1, even a query matching the first char leaves the synthetic "…" unhighlighted.
		rowW1, matchedW1 := app.formatLogOnelineRowWithQuery(plainEntry, 1, rowHighlightNone, "1")
		if stripANSI(rowW1) != "…" || strings.Contains(rowW1, "48;5;") || !matchedW1 {
			t.Errorf("width=1 query='1' got row=%q matched=%v, want unhighlighted '…' and matched=true", rowW1, matchedW1)
		}
		_, visW1 := app.formatLogOnelineRowInternal(plainEntry, 1, rowHighlightNone, "1", false)
		if visW1 {
			t.Errorf("width=1 query='1' checkFullMatch=false expected false")
		}

		// NoColor mode emits zero ANSI escapes for truncated narrow rows.
		appNoColor := NewAppModel(&model.TreeReport{Root: root}, Options{NoColor: true})
		ncRow, ncMatched := appNoColor.formatLogOnelineRowWithQuery(ellipsisEntry, 1, rowHighlightCurrent, "…")
		if ncRow != "…" || !ncMatched || strings.Contains(ncRow, "\x1b[") {
			t.Errorf("NoColor width=1 got row=%q matched=%v", ncRow, ncMatched)
		}
	})
}
