package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sakurahilljp/git-dirstat/pkg/model"
)

func execTeaCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, sub := range batch {
			out = append(out, execTeaCmd(sub)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func runMsgsThroughApp(t *testing.T, app *AppModel, cmds ...tea.Cmd) {
	t.Helper()
	for _, cmd := range cmds {
		for _, msg := range execTeaCmd(cmd) {
			_, follow := app.Update(msg)
			if follow != nil {
				runMsgsThroughApp(t, app, follow)
			}
		}
	}
}

func waitForContextDone(t *testing.T, ctx context.Context, label string) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s context cancellation", label)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("%s ctx.Err() = %v, want context.Canceled", label, ctx.Err())
	}
}

func makeSamplePatch(path string) model.FilePatch {
	return model.FilePatch{
		Path: path,
		Diff: "@@ -1,1 +1,2 @@\n line1\n+line2\n",
	}
}

func makeSampleBlame(path, hash string) model.FileBlame {
	return model.FileBlame{
		Path: path,
		SourceLines: []model.SourceBlameLine{
			{
				LineNo: 1,
				Text:   "line1",
				Blame: model.BlameLine{
					Hash:       hash[:7],
					FullHash:   hash,
					AuthorName: "Alice",
					Date:       time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				},
			},
		},
	}
}

func makeSampleLog(path string, isDir, includeStats bool, hash string) model.PathLog {
	return model.PathLog{
		Path:     path,
		IsDir:    isDir,
		HasStats: includeStats,
		Entries: []model.LogEntry{
			{
				Hash:         hash,
				ShortHash:    hash[:7],
				AuthorName:   "Alice",
				AuthorEmail:  "alice@example.com",
				Date:         time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
				Subject:      "sample commit",
				Message:      "sample commit\n",
				FilesChanged: 1,
				Added:        1,
				StatsLoaded:  includeStats,
			},
		},
	}
}

func selectTreePath(t *testing.T, app *AppModel, path string) tea.Cmd {
	t.Helper()
	for i, fn := range app.visibleNodes {
		if fn.node != nil && fn.node.Path == path {
			app.cursor = i
			return app.onSelectionChanged()
		}
	}
	t.Fatalf("path %q not found in visibleNodes", path)
	return nil
}

func TestAppModel_ContextOnlyLoadersEnableViewsAndFooterHints(t *testing.T) {
	const hash = "1111111111111111111111111111111111111111"
	var blameCalls, commitCalls, logCalls int

	opts := Options{
		NoColor:       true,
		ShowBlameDate: true,
		DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
			return makeSamplePatch(path), nil
		},
		BlameLoader: func(ctx context.Context, path string) (model.FileBlame, error) {
			if ctx == nil {
				t.Errorf("BlameLoader received nil context")
			}
			blameCalls++
			return makeSampleBlame(path, hash), nil
		},
		CommitLoader: func(ctx context.Context, h string) (model.CommitInfo, error) {
			if ctx == nil {
				t.Errorf("CommitLoader received nil context")
			}
			commitCalls++
			return model.CommitInfo{
				Hash:       h,
				ShortHash:  h[:7],
				AuthorName: "Alice",
				Message:    "sample commit\n",
			}, nil
		},
		LogLoader: func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
			if ctx == nil {
				t.Errorf("LogLoader received nil context")
			}
			logCalls++
			return makeSampleLog(path, isDir, includeStats, hash), nil
		},
	}

	app := NewAppModel(createTestTreeReport(), opts)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	if !app.hasBlameLoader() || !app.hasCommitLoader() || !app.hasLogLoader() {
		t.Fatalf("expected all has*Loader() helpers true: blame=%v commit=%v log=%v",
			app.hasBlameLoader(), app.hasCommitLoader(), app.hasLogLoader())
	}
	if !app.showBlame {
		t.Errorf("expected showBlame=true when ShowBlameDate=true with BlameLoader and DiffLoader")
	}

	treeFooter := app.renderFooter()
	if !strings.Contains(treeFooter, "[b/B] Blame") || !strings.Contains(treeFooter, "[l/L] Log") {
		t.Errorf("expected blame and log hints in tree footer, got:\n%s", treeFooter)
	}

	// Select file and trigger blame load via BlameLoader.
	cmd := selectTreePath(t, app, "pkg/tree.go")
	runMsgsThroughApp(t, app, cmd)
	if blameCalls != 1 {
		t.Errorf("blameCalls = %d, want 1", blameCalls)
	}

	// Focus detail pane and open commit detail via Space -> triggers CommitLoader.
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
	detailFooter := app.renderFooter()
	if !strings.Contains(detailFooter, "Blame+Date") || !strings.Contains(detailFooter, "[l/L] Log") {
		t.Errorf("expected Blame+Date and log hints in detail footer, got:\n%s", detailFooter)
	}

	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	runMsgsThroughApp(t, app, cmd)
	if commitCalls != 1 {
		t.Errorf("commitCalls = %d, want 1", commitCalls)
	}

	// Switch to Log mode via 'l' -> triggers LogLoader and updates footer.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	runMsgsThroughApp(t, app, cmd)
	if logCalls != 1 {
		t.Errorf("logCalls = %d, want 1", logCalls)
	}
	logFooter := app.renderFooter()
	if !strings.Contains(logFooter, "Log (Oneline)") || !strings.Contains(logFooter, "[b/B] Blame") {
		t.Errorf("expected Log (Oneline) and blame hint in footer, got:\n%s", logFooter)
	}

	// Verify footer omits blame/log hints when no loaders are set.
	bare := NewAppModel(createTestTreeReport(), Options{NoColor: true})
	_, _ = bare.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	bareFooter := bare.renderFooter()
	if strings.Contains(bareFooter, "Blame") || strings.Contains(bareFooter, "Log") {
		t.Errorf("expected blame/log hints omitted without loaders, got:\n%s", bareFooter)
	}
}

func TestAppModel_RapidSelectionCancelsPreviousBlameAndLogContexts(t *testing.T) {
	t.Run("blame mode rapid cursor movement cancels previous ctx", func(t *testing.T) {
		ctxCh := make(chan context.Context, 4)
		var wg sync.WaitGroup

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return makeSamplePatch(path), nil
			},
			BlameLoader: func(ctx context.Context, path string) (model.FileBlame, error) {
				ctxCh <- ctx
				<-ctx.Done()
				return model.FileBlame{}, ctx.Err()
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

		// Move to pkg/tree.go and enable blame.
		_ = selectTreePath(t, app, "pkg/tree.go")
		_, cmdA := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA)
		}()
		ctxA := <-ctxCh

		// Rapidly move to pkg/app.go -> cancels ctxA.
		cmdB := selectTreePath(t, app, "pkg/app.go")
		waitForContextDone(t, ctxA, "blame pkg/tree.go")

		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdB)
		}()
		ctxB := <-ctxCh
		if ctxB.Err() != nil {
			t.Fatalf("ctxB should still be active before next selection change, got %v", ctxB.Err())
		}

		// Move to directory pkg/ -> cancels ctxB.
		_ = selectTreePath(t, app, "pkg/")
		waitForContextDone(t, ctxB, "blame pkg/app.go")
		wg.Wait()
	})

	t.Run("log mode rapid cursor movement cancels previous ctx", func(t *testing.T) {
		ctxCh := make(chan context.Context, 4)
		var wg sync.WaitGroup

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			LogLoader: func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
				ctxCh <- ctx
				<-ctx.Done()
				return model.PathLog{}, ctx.Err()
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

		// Enable log mode on root.
		_, cmd1 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmd1)
		}()
		ctx1 := <-ctxCh

		// Move down to pkg/ -> cancels ctx1.
		_, cmd2 := app.Update(tea.KeyMsg{Type: tea.KeyDown})
		waitForContextDone(t, ctx1, "log root")

		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmd2)
		}()
		ctx2 := <-ctxCh
		if ctx2.Err() != nil {
			t.Fatalf("ctx2 should still be active, got %v", ctx2.Err())
		}

		// Move down to pkg/tree.go -> cancels ctx2.
		_, cmd3 := app.Update(tea.KeyMsg{Type: tea.KeyDown})
		waitForContextDone(t, ctx2, "log pkg/")

		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmd3)
		}()
		ctx3 := <-ctxCh
		app.cancelAllLoads()
		waitForContextDone(t, ctx3, "log pkg/tree.go")
		wg.Wait()
	})
}

func TestAppModel_CanceledLoadedMsgsDoNotPolluteCache(t *testing.T) {
	cancelErrs := []struct {
		name string
		err  error
	}{
		{"context.Canceled", context.Canceled},
		{"context.DeadlineExceeded", context.DeadlineExceeded},
	}

	for _, ec := range cancelErrs {
		t.Run("blame_"+ec.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
			_ = selectTreePath(t, app, "pkg/tree.go")

			ctx, cancel := context.WithCancel(context.Background())
			app.blameCancel = cancel
			app.blameLoadSeq = 5
			app.blameLoading = true
			app.blameLoadingPath = "pkg/tree.go"

			// Mismatched seq: does not cache and does not clear loading state.
			_, _ = app.Update(blameLoadedMsg{seq: 4, path: "pkg/tree.go", err: ec.err})
			if len(app.blameCache) != 0 {
				t.Errorf("mismatched seq polluted blameCache: %v", app.blameCache)
			}
			if !app.blameLoading || app.blameLoadingPath != "pkg/tree.go" || ctx.Err() != nil {
				t.Errorf("mismatched seq unexpectedly cleared blameLoading or canceled ctx")
			}

			// Matching seq: does not cache, clears loading flag, cancels ctx.
			_, _ = app.Update(blameLoadedMsg{seq: 5, path: "pkg/tree.go", err: ec.err})
			if len(app.blameCache) != 0 {
				t.Errorf("matching seq polluted blameCache: %v", app.blameCache)
			}
			if app.blameLoading || app.blameLoadingPath != "" {
				t.Errorf("matching seq did not clear blameLoading state")
			}
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Errorf("expected blame cancel func to be called, ctx.Err()=%v", ctx.Err())
			}
		})

		t.Run("log_"+ec.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
			_ = selectTreePath(t, app, "pkg/")
			key := logCacheKey{path: "pkg/", isDir: true, includeStats: false}

			ctx, cancel := context.WithCancel(context.Background())
			app.logCancel = cancel
			app.logLoadSeq = 7
			app.logLoading = true
			app.logLoadingKey = key

			// Mismatched seq: does not cache and does not clear loading state.
			_, _ = app.Update(logLoadedMsg{seq: 6, key: key, err: ec.err})
			if len(app.logCache) != 0 {
				t.Errorf("mismatched seq polluted logCache: %v", app.logCache)
			}
			if !app.logLoading || app.logLoadingKey != key || ctx.Err() != nil {
				t.Errorf("mismatched seq unexpectedly cleared logLoading or canceled ctx")
			}

			// Matching seq: does not cache, clears loading flag, cancels ctx.
			_, _ = app.Update(logLoadedMsg{seq: 7, key: key, err: ec.err})
			if len(app.logCache) != 0 {
				t.Errorf("matching seq polluted logCache: %v", app.logCache)
			}
			if app.logLoading || app.logLoadingKey != (logCacheKey{}) {
				t.Errorf("matching seq did not clear logLoading state")
			}
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Errorf("expected log cancel func to be called, ctx.Err()=%v", ctx.Err())
			}
		})

		t.Run("commit_"+ec.name, func(t *testing.T) {
			const hash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			app := NewAppModel(createTestTreeReport(), Options{NoColor: true})

			ctx, cancel := context.WithCancel(context.Background())
			app.commitCancel = cancel
			app.commitLoadSeq = 9
			app.commitLoading = true
			app.commitLoadingHash = hash

			// Mismatched seq: does not cache and does not clear loading state.
			_, _ = app.Update(commitLoadedMsg{seq: 8, hash: hash, err: ec.err})
			if len(app.commitCache) != 0 {
				t.Errorf("mismatched seq polluted commitCache: %v", app.commitCache)
			}
			if !app.commitLoading || app.commitLoadingHash != hash || ctx.Err() != nil {
				t.Errorf("mismatched seq unexpectedly cleared commitLoading or canceled ctx")
			}

			// Matching seq: does not cache, clears loading flag, cancels ctx.
			_, _ = app.Update(commitLoadedMsg{seq: 9, hash: hash, err: ec.err})
			if len(app.commitCache) != 0 {
				t.Errorf("matching seq polluted commitCache: %v", app.commitCache)
			}
			if app.commitLoading || app.commitLoadingHash != "" {
				t.Errorf("matching seq did not clear commitLoading state")
			}
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Errorf("expected commit cancel func to be called, ctx.Err()=%v", ctx.Err())
			}
		})
	}
}

func attachActiveCancelContexts(app *AppModel) (blameCtx, logCtx, commitCtx context.Context) {
	blameCtx, app.blameCancel = context.WithCancel(context.Background())
	logCtx, app.logCancel = context.WithCancel(context.Background())
	commitCtx, app.commitCancel = context.WithCancel(context.Background())
	app.blameLoading = true
	app.blameLoadingPath = "pkg/tree.go"
	app.logLoading = true
	app.logLoadingKey = logCacheKey{path: "pkg/tree.go", isDir: false, includeStats: false}
	app.commitLoading = true
	app.commitLoadingHash = "1111111111111111111111111111111111111111"
	return blameCtx, logCtx, commitCtx
}

func assertAllContextsCanceled(t *testing.T, app *AppModel, blameCtx, logCtx, commitCtx context.Context, cmd tea.Cmd) {
	t.Helper()
	if !errors.Is(blameCtx.Err(), context.Canceled) {
		t.Errorf("blameCtx.Err() = %v, want context.Canceled", blameCtx.Err())
	}
	if !errors.Is(logCtx.Err(), context.Canceled) {
		t.Errorf("logCtx.Err() = %v, want context.Canceled", logCtx.Err())
	}
	if !errors.Is(commitCtx.Err(), context.Canceled) {
		t.Errorf("commitCtx.Err() = %v, want context.Canceled", commitCtx.Err())
	}
	if app.blameLoading || app.logLoading || app.commitLoading {
		t.Errorf("expected all loading flags cleared, got blame=%v log=%v commit=%v",
			app.blameLoading, app.logLoading, app.commitLoading)
	}
	if cmd == nil {
		t.Fatalf("expected tea.Quit cmd, got nil")
	}
	if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
		t.Errorf("expected tea.QuitMsg, got %T", cmd())
	}
}

func TestAppModel_QuitCancelsAllActiveContextsAcrossModes(t *testing.T) {
	nonInputModes := []struct {
		name  string
		setup func(*AppModel)
	}{
		{name: "tree focus", setup: func(app *AppModel) {}},
		{name: "detail focus", setup: func(app *AppModel) { app.focus = focusDetail }},
		{name: "help modal", setup: func(app *AppModel) { app.showHelp = true }},
		{name: "summary modal", setup: func(app *AppModel) { app.showSummary = true }},
		{name: "drill tree focus", setup: func(app *AppModel) {
			app.drill = &commitDrillState{
				hash:  "1111111111111111111111111111111111111111",
				focus: focusTree,
			}
		}},
		{name: "drill detail focus", setup: func(app *AppModel) {
			app.drill = &commitDrillState{
				hash:  "1111111111111111111111111111111111111111",
				focus: focusDetail,
			}
		}},
	}

	tests := []struct {
		name  string
		setup func(*AppModel)
		key   tea.KeyMsg
	}{
		{
			name:  "isFiltering ctrl+c",
			setup: func(app *AppModel) { app.isFiltering = true },
			key:   tea.KeyMsg{Type: tea.KeyCtrlC},
		},
		{
			name:  "isDetailSearching ctrl+c",
			setup: func(app *AppModel) { app.isDetailSearching = true },
			key:   tea.KeyMsg{Type: tea.KeyCtrlC},
		},
		{
			name: "drill isFiltering ctrl+c",
			setup: func(app *AppModel) {
				app.drill = &commitDrillState{
					hash:        "1111111111111111111111111111111111111111",
					isFiltering: true,
				}
			},
			key: tea.KeyMsg{Type: tea.KeyCtrlC},
		},
		{
			name: "drill isSearching ctrl+c",
			setup: func(app *AppModel) {
				app.drill = &commitDrillState{
					hash:        "1111111111111111111111111111111111111111",
					isSearching: true,
				}
			},
			key: tea.KeyMsg{Type: tea.KeyCtrlC},
		},
	}
	for _, mode := range nonInputModes {
		tests = append(tests,
			struct {
				name  string
				setup func(*AppModel)
				key   tea.KeyMsg
			}{
				name:  mode.name + " Q",
				setup: mode.setup,
				key:   tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}},
			},
			struct {
				name  string
				setup func(*AppModel)
				key   tea.KeyMsg
			}{
				name:  mode.name + " ctrl+c",
				setup: mode.setup,
				key:   tea.KeyMsg{Type: tea.KeyCtrlC},
			},
		)
	}

	t.Run("lowercase q does not cancel contexts or quit across non-input modes", func(t *testing.T) {
		for _, mode := range nonInputModes {
			t.Run(mode.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
				mode.setup(app)
				bCtx, lCtx, cCtx := attachActiveCancelContexts(app)

				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
				if cmd != nil {
					t.Fatalf("expected nil cmd on lowercase 'q' in %s, got non-nil", mode.name)
				}
				if bCtx.Err() != nil || lCtx.Err() != nil || cCtx.Err() != nil {
					t.Errorf("lowercase 'q' unexpectedly canceled active contexts in %s: blame=%v log=%v commit=%v", mode.name, bCtx.Err(), lCtx.Err(), cCtx.Err())
				}
				if !app.blameLoading || !app.logLoading || !app.commitLoading {
					t.Errorf("lowercase 'q' unexpectedly cleared loading flags in %s: blame=%v log=%v commit=%v", mode.name, app.blameLoading, app.logLoading, app.commitLoading)
				}
				app.cancelAllLoads()
			})
		}
	})

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
			tc.setup(app)
			bCtx, lCtx, cCtx := attachActiveCancelContexts(app)

			_, cmd := app.Update(tc.key)
			assertAllContextsCanceled(t, app, bCtx, lCtx, cCtx, cmd)
		})
	}
}

func TestAppModel_ToggleOffAndDrilldownCancelAndResume(t *testing.T) {
	const hash = "2222222222222222222222222222222222222222"

	newOpts := func(blameFn func(context.Context, string) (model.FileBlame, error),
		commitFn func(context.Context, string) (model.CommitInfo, error),
		logFn func(context.Context, string, bool, bool) (model.PathLog, error),
	) Options {
		return Options{
			NoColor: true,
			DiffLoader: func(_ context.Context, path string, _ bool) (model.FilePatch, error) {
				return makeSamplePatch(path), nil
			},
			BlameLoader:  blameFn,
			CommitLoader: commitFn,
			LogLoader:    logFn,
			CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: h, ShortHash: h[:7]},
					Tree:   createTestTreeReport(),
				}, nil
			},
		}
	}

	t.Run("toggle b and B off cancel in-flight blame context", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			showDate bool
			key      rune
		}{
			{"b off", true, 'b'},
			{"B off", false, 'B'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), newOpts(
					func(ctx context.Context, path string) (model.FileBlame, error) {
						return makeSampleBlame(path, hash), nil
					},
					nil,
					nil,
				))
				_ = selectTreePath(t, app, "pkg/tree.go")
				app.showBlame = true
				app.opts.ShowBlameDate = tc.showDate
				app.showCommitDetail = false
				bCtx, bCancel := context.WithCancel(context.Background())
				app.blameCancel = bCancel
				app.blameLoading = true
				app.blameLoadingPath = "pkg/tree.go"

				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.key}})
				if !errors.Is(bCtx.Err(), context.Canceled) {
					t.Errorf("expected blame ctx canceled on %q off, got %v", tc.key, bCtx.Err())
				}
				if app.showBlame || app.blameLoading {
					t.Errorf("expected showBlame=false and blameLoading=false, got showBlame=%v loading=%v", app.showBlame, app.blameLoading)
				}
			})
		}
	})

	t.Run("toggle l and L off cancel in-flight log context", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mode logMode
			key  rune
		}{
			{"l off", logModeOneline, 'l'},
			{"L off", logModeDetail, 'L'},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), newOpts(
					nil,
					nil,
					func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
						return makeSampleLog(path, isDir, includeStats, hash), nil
					},
				))
				_ = selectTreePath(t, app, "pkg/tree.go")
				app.logMode = tc.mode
				lCtx, lCancel := context.WithCancel(context.Background())
				app.logCancel = lCancel
				app.logLoading = true
				app.logLoadingKey = logCacheKey{path: "pkg/tree.go", isDir: false, includeStats: tc.mode == logModeDetail}

				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{tc.key}})
				if !errors.Is(lCtx.Err(), context.Canceled) {
					t.Errorf("expected log ctx canceled on %q off, got %v", tc.key, lCtx.Err())
				}
				if app.logMode != logModeNone || app.logLoading {
					t.Errorf("expected logModeNone and logLoading=false, got mode=%v loading=%v", app.logMode, app.logLoading)
				}
			})
		}
	})

	t.Run("enterCommitDrilldown cancels all active contexts and exit resumes uncached blame and commit", func(t *testing.T) {
		var blameCalls, commitCalls int
		app := NewAppModel(createTestTreeReport(), newOpts(
			func(ctx context.Context, path string) (model.FileBlame, error) {
				blameCalls++
				return makeSampleBlame(path, hash), nil
			},
			func(ctx context.Context, h string) (model.CommitInfo, error) {
				commitCalls++
				return model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "resumed\n"}, nil
			},
			nil,
		))
		_ = selectTreePath(t, app, "pkg/tree.go")
		app.showBlame = true
		app.showCommitDetail = true
		app.detailLines = []detailLogicalLine{
			{commitKind: commitKindCommit, commitHash: hash},
		}
		app.detailCursor = 0

		bCtx, lCtx, cCtx := attachActiveCancelContexts(app)
		_ = app.enterCommitDrilldown(hash)
		if !errors.Is(bCtx.Err(), context.Canceled) || !errors.Is(lCtx.Err(), context.Canceled) || !errors.Is(cCtx.Err(), context.Canceled) {
			t.Fatalf("expected all in-flight contexts canceled on drilldown enter: blame=%v log=%v commit=%v",
				bCtx.Err(), lCtx.Err(), cCtx.Err())
		}

		resumeCmd := app.exitCommitDrilldownCmd()
		if resumeCmd == nil {
			t.Fatalf("expected exitCommitDrilldownCmd to return resume commands for uncached blame and commit")
		}
		runMsgsThroughApp(t, app, resumeCmd)
		if blameCalls != 1 || commitCalls != 1 {
			t.Errorf("expected resumed blameCalls=1 commitCalls=1, got blame=%d commit=%d", blameCalls, commitCalls)
		}
	})

	t.Run("exitCommitDrilldownCmd resumes uncached log and commit loads", func(t *testing.T) {
		var logCalls, commitCalls int
		app := NewAppModel(createTestTreeReport(), newOpts(
			nil,
			func(ctx context.Context, h string) (model.CommitInfo, error) {
				commitCalls++
				return model.CommitInfo{Hash: h, ShortHash: h[:7], Message: "log resumed\n"}, nil
			},
			func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
				logCalls++
				return makeSampleLog(path, isDir, includeStats, hash), nil
			},
		))
		_ = selectTreePath(t, app, "pkg/tree.go")
		app.logMode = logModeOneline
		app.showCommitDetail = true
		app.detailLines = []detailLogicalLine{
			{commitKind: commitKindCommit, commitHash: hash},
		}
		app.detailCursor = 0

		bCtx, lCtx, cCtx := attachActiveCancelContexts(app)
		_ = app.enterCommitDrilldown(hash)
		if !errors.Is(bCtx.Err(), context.Canceled) || !errors.Is(lCtx.Err(), context.Canceled) || !errors.Is(cCtx.Err(), context.Canceled) {
			t.Fatalf("expected all contexts canceled on drilldown enter")
		}

		resumeCmd := app.exitCommitDrilldownCmd()
		if resumeCmd == nil {
			t.Fatalf("expected exitCommitDrilldownCmd to resume uncached log and commit loads")
		}
		runMsgsThroughApp(t, app, resumeCmd)
		if logCalls != 1 || commitCalls != 1 {
			t.Errorf("expected resumed logCalls=1 commitCalls=1, got log=%d commit=%d", logCalls, commitCalls)
		}
	})
}

func TestAppModel_RiskLoaderEnablesViewsAndFooter(t *testing.T) {
	var riskCalls int
	sampleReport := model.RiskReport{
		WindowLabel:     "last 90d",
		AnalyzedCommits: 3,
		Files: map[string]model.NodeRisk{
			"pkg/tree.go": {Commits: 3, Authors: 1, Score: 4, Level: model.RiskMedium},
		},
		Dirs: map[string]model.NodeRisk{
			"pkg": {Commits: 3, Authors: 1, Score: 4, Level: model.RiskMedium, MedFiles: 1},
			"":    {Commits: 3, Authors: 1, Score: 4, Level: model.RiskMedium, MedFiles: 1},
		},
		Authors: []model.AuthorSummary{
			{
				Key:          "alice@example.com",
				Name:         "Alice",
				Email:        "alice@example.com",
				Commits:      3,
				Files:        1,
				TopDirs:      []string{"pkg/"},
				TouchedFiles: map[string]struct{}{"pkg/tree.go": {}},
			},
		},
	}

	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		RiskLoader: func(ctx context.Context) (model.RiskReport, error) {
			if ctx == nil {
				t.Errorf("RiskLoader received nil context")
			}
			riskCalls++
			return sampleReport, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 140, Height: 40})

	if !app.hasRiskLoader() {
		t.Fatalf("expected hasRiskLoader() == true with RiskLoader set")
	}
	if footer := app.renderFooter(); !strings.Contains(footer, "[c] Risk") {
		t.Errorf("expected [c] Risk hint in footer, got:\n%s", footer)
	}

	// 1st 'c' switches to Badge mode and triggers RiskLoader.
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if app.riskMode != riskModeBadge || !app.riskLoading {
		t.Fatalf("after 1st c: riskMode=%v riskLoading=%v, want Badge, true", app.riskMode, app.riskLoading)
	}
	if footer := app.renderFooter(); !strings.Contains(footer, "[c] Risk:badge") || !strings.Contains(footer, "Analyzing risk...") {
		t.Errorf("expected badge loading footer, got:\n%s", footer)
	}
	runMsgsThroughApp(t, app, cmd)
	if riskCalls != 1 || app.riskLoading || !app.riskLoaded || app.riskErr != nil {
		t.Fatalf("after risk load: calls=%d loading=%v loaded=%v err=%v", riskCalls, app.riskLoading, app.riskLoaded, app.riskErr)
	}

	// 2nd 'c' cycles to Full mode; 3rd 'c' cycles back to Off without re-invoking loader.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if app.riskMode != riskModeFull || cmd != nil {
		t.Errorf("after 2nd c: riskMode=%v cmd=%v, want Full, nil", app.riskMode, cmd)
	}
	if footer := app.renderFooter(); !strings.Contains(footer, "[c] Risk:full") {
		t.Errorf("expected [c] Risk:full hint in footer, got:\n%s", footer)
	}
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if app.riskMode != riskModeOff || cmd != nil || riskCalls != 1 {
		t.Errorf("after 3rd c: riskMode=%v cmd=%v riskCalls=%d, want Off, nil, 1", app.riskMode, cmd, riskCalls)
	}

	// Open Summary modal via 'S' and switch to Authors tab ('2') -> shows loaded author, not unavailable.
	_, cmd = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}})
	if !app.showSummary || cmd != nil {
		t.Fatalf("expected Summary modal open with cached risk report, showSummary=%v cmd=%v", app.showSummary, cmd)
	}
	_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if app.summaryPage != summaryPageAuthors {
		t.Fatalf("summaryPage = %d, want %d", app.summaryPage, summaryPageAuthors)
	}
	authorsView := strings.Join(app.summaryAuthorsLines(74, 20), "\n")
	if strings.Contains(authorsView, "unavailable") || !strings.Contains(authorsView, "Alice") {
		t.Errorf("expected Authors tab to render Alice using RiskLoader, got:\n%s", authorsView)
	}
}

func TestAppModel_QuitCancelsActiveRiskContextAndNoCachePollution(t *testing.T) {
	t.Run("quit_from_c_and_S_cancels_active_risk_ctx", func(t *testing.T) {
		cases := []struct {
			name    string
			trigger tea.KeyMsg
			quit    tea.KeyMsg
		}{
			{
				name:    "c_then_Q",
				trigger: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}},
				quit:    tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}},
			},
			{
				name:    "S_then_ctrl+c",
				trigger: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}},
				quit:    tea.KeyMsg{Type: tea.KeyCtrlC},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ctxCh := make(chan context.Context, 1)
				var wg sync.WaitGroup

				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					RiskLoader: func(ctx context.Context) (model.RiskReport, error) {
						ctxCh <- ctx
						<-ctx.Done()
						return model.RiskReport{}, ctx.Err()
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

				_, loadCmd := app.Update(tc.trigger)
				if !app.riskLoading || loadCmd == nil {
					t.Fatalf("expected riskLoading=true and non-nil cmd after %q", tc.trigger.String())
				}

				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = execTeaCmd(loadCmd)
				}()
				riskCtx := <-ctxCh

				_, quitCmd := app.Update(tc.quit)
				waitForContextDone(t, riskCtx, tc.name+" risk")
				if app.riskLoading {
					t.Errorf("expected riskLoading=false after %q", tc.quit.String())
				}
				if quitCmd == nil {
					t.Fatalf("expected tea.Quit cmd, got nil")
				}
				if _, isQuit := quitCmd().(tea.QuitMsg); !isQuit {
					t.Errorf("expected tea.QuitMsg, got %T", quitCmd())
				}
				wg.Wait()
			})
		}
	})

	t.Run("canceled_riskLoadedMsg_does_not_cache_and_allows_retry", func(t *testing.T) {
		cancelErrs := []struct {
			name string
			err  error
		}{
			{"context.Canceled", context.Canceled},
			{"context.DeadlineExceeded", context.DeadlineExceeded},
		}

		for _, ec := range cancelErrs {
			t.Run("retry_via_c_"+ec.name, func(t *testing.T) {
				var calls int
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					RiskLoader: func(ctx context.Context) (model.RiskReport, error) {
						calls++
						return model.RiskReport{WindowLabel: "last 90d", AnalyzedCommits: 1}, nil
					},
				})

				ctx, cancel := context.WithCancel(context.Background())
				app.riskCancel = cancel
				app.riskLoading = true

				_, _ = app.Update(riskLoadedMsg{err: ec.err})
				if app.riskLoading || app.riskLoaded || app.riskErr != nil || app.riskReport != nil {
					t.Fatalf("unexpected state after %s: loading=%v loaded=%v err=%v report=%v",
						ec.name, app.riskLoading, app.riskLoaded, app.riskErr, app.riskReport)
				}
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Errorf("expected riskCancel to be invoked, ctx.Err()=%v", ctx.Err())
				}

				// Retry via 'c' succeeds because riskLoaded remained false.
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
				if cmd == nil || !app.riskLoading {
					t.Fatalf("expected 'c' retry to start risk load, cmd=%v loading=%v", cmd, app.riskLoading)
				}
				runMsgsThroughApp(t, app, cmd)
				if calls != 1 || app.riskLoading || !app.riskLoaded || app.riskErr != nil || app.riskReport == nil {
					t.Errorf("unexpected state after retry: calls=%d loading=%v loaded=%v err=%v report=%v",
						calls, app.riskLoading, app.riskLoaded, app.riskErr, app.riskReport)
				}
			})

			t.Run("retry_via_S_"+ec.name, func(t *testing.T) {
				var calls int
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					RiskLoader: func(ctx context.Context) (model.RiskReport, error) {
						calls++
						return model.RiskReport{WindowLabel: "last 90d", AnalyzedCommits: 2}, nil
					},
				})

				ctx, cancel := context.WithCancel(context.Background())
				app.riskCancel = cancel
				app.riskLoading = true

				_, _ = app.Update(riskLoadedMsg{err: ec.err})
				if app.riskLoading || app.riskLoaded || app.riskErr != nil || app.riskReport != nil {
					t.Fatalf("unexpected state after %s: loading=%v loaded=%v err=%v report=%v",
						ec.name, app.riskLoading, app.riskLoaded, app.riskErr, app.riskReport)
				}
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Errorf("expected riskCancel to be invoked, ctx.Err()=%v", ctx.Err())
				}

				// Retry via 'S' succeeds because riskLoaded remained false.
				_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}})
				if cmd == nil || !app.riskLoading {
					t.Fatalf("expected 'S' retry to start risk load, cmd=%v loading=%v", cmd, app.riskLoading)
				}
				runMsgsThroughApp(t, app, cmd)
				if calls != 1 || app.riskLoading || !app.riskLoaded || app.riskErr != nil || app.riskReport == nil {
					t.Errorf("unexpected state after retry: calls=%d loading=%v loaded=%v err=%v report=%v",
						calls, app.riskLoading, app.riskLoaded, app.riskErr, app.riskReport)
				}
			})
		}
	})
}

func TestAppModel_CommitDrilldownPreservesActiveRiskLoad(t *testing.T) {
	const hash = "3333333333333333333333333333333333333333"
	app := NewAppModel(createTestTreeReport(), Options{
		NoColor: true,
		CommitFilesLoader: func(_ context.Context, h string) (model.CommitFilesReport, error) {
			return model.CommitFilesReport{
				Commit: model.CommitInfo{Hash: h, ShortHash: h[:7]},
				Tree:   createTestTreeReport(),
			}, nil
		},
	})
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	bCtx, lCtx, cCtx := attachActiveCancelContexts(app)
	rCtx, rCancel := context.WithCancel(context.Background())
	app.riskCancel = rCancel
	app.riskLoading = true

	_ = app.enterCommitDrilldown(hash)

	if !errors.Is(bCtx.Err(), context.Canceled) || !errors.Is(lCtx.Err(), context.Canceled) || !errors.Is(cCtx.Err(), context.Canceled) {
		t.Fatalf("expected blame/log/commit contexts canceled on enterCommitDrilldown, got blame=%v log=%v commit=%v",
			bCtx.Err(), lCtx.Err(), cCtx.Err())
	}
	if app.blameLoading || app.logLoading || app.commitLoading {
		t.Errorf("expected blame/log/commit loading flags cleared, got blame=%v log=%v commit=%v",
			app.blameLoading, app.logLoading, app.commitLoading)
	}
	if rCtx.Err() != nil {
		t.Fatalf("expected active risk context to remain uncanceled on enterCommitDrilldown, got %v", rCtx.Err())
	}
	if !app.riskLoading || app.riskCancel == nil {
		t.Errorf("expected riskLoading=true and riskCancel non-nil, got loading=%v cancelNil=%v", app.riskLoading, app.riskCancel == nil)
	}

	// Exiting session via cancelAllLoads cancels the preserved risk context.
	app.cancelAllLoads()
	if !errors.Is(rCtx.Err(), context.Canceled) {
		t.Errorf("expected cancelAllLoads to cancel risk context, got %v", rCtx.Err())
	}
	if app.riskLoading {
		t.Errorf("expected riskLoading=false after cancelAllLoads")
	}
}

func TestAppModel_DiffLoadCancellationAndNoCachePollution(t *testing.T) {
	const hash = "4444444444444444444444444444444444444444"

	t.Run("rapid cursor movement cancels previous diff ctx", func(t *testing.T) {
		ctxCh := make(chan context.Context, 4)
		var wg sync.WaitGroup

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				ctxCh <- ctx
				<-ctx.Done()
				return model.FilePatch{}, ctx.Err()
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

		cmdA := selectTreePath(t, app, "pkg/tree.go")
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA)
		}()
		ctxA := <-ctxCh

		cmdB := selectTreePath(t, app, "pkg/app.go")
		waitForContextDone(t, ctxA, "diff pkg/tree.go")

		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdB)
		}()
		ctxB := <-ctxCh
		if ctxB.Err() != nil {
			t.Fatalf("ctxB should be active before moving to dir, got %v", ctxB.Err())
		}

		_ = selectTreePath(t, app, "pkg/")
		waitForContextDone(t, ctxB, "diff pkg/app.go")
		wg.Wait()
	})

	t.Run("w toggle cancels in-flight diff ctx on uncached and cached targets", func(t *testing.T) {
		ctxCh := make(chan context.Context, 4)
		var wg sync.WaitGroup

		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				ctxCh <- ctx
				<-ctx.Done()
				return model.FilePatch{}, ctx.Err()
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

		cmd1 := selectTreePath(t, app, "pkg/tree.go")
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmd1)
		}()
		ctx1 := <-ctxCh

		// Toggle w ON (uncached ignoreWS) -> cancels ctx1 and starts ctx2.
		_, cmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		waitForContextDone(t, ctx1, "diff normal before w on")

		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmd2)
		}()
		ctx2 := <-ctxCh

		// Seed normal cache so toggling w OFF hits cache while ctx2 is in flight.
		app.diffCache["pkg/tree.go"] = diffCacheEntry{patch: makeSamplePatch("pkg/tree.go")}
		_, cmd3 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmd3 != nil {
			t.Errorf("expected nil cmd on normal cache hit, got non-nil")
		}
		waitForContextDone(t, ctx2, "diff ignoreWS before w off cache hit")
		if app.diffLoading {
			t.Errorf("expected diffLoading=false after cached w toggle off")
		}
		wg.Wait()
	})

	t.Run("log mode cancels diff and exiting log or blame resumes uncached diff", func(t *testing.T) {
		diffCalls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				diffCalls++
				return makeSamplePatch(path), nil
			},
			BlameLoader: func(ctx context.Context, path string) (model.FileBlame, error) {
				return makeSampleBlame(path, hash), nil
			},
			LogLoader: func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
				return makeSampleLog(path, isDir, includeStats, hash), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		_ = selectTreePath(t, app, "pkg/tree.go")

		// Attach active diff cancel context to simulate in-flight diff load.
		dCtx, dCancel := context.WithCancel(context.Background())
		app.diffCancel = dCancel
		app.diffLoading = true
		app.loadingPath = "pkg/tree.go"

		// Enter Log oneline -> cancels diff.
		_, lCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		waitForContextDone(t, dCtx, "diff on entering log mode")
		if app.diffLoading {
			t.Fatalf("expected diffLoading=false in log mode")
		}
		runMsgsThroughApp(t, app, lCmd)

		// Exit Log -> restarts uncached diff load.
		_, exitCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
		if exitCmd == nil || !app.diffLoading {
			t.Fatalf("expected exit log to start uncached diff load")
		}
		runMsgsThroughApp(t, app, exitCmd)
		if diffCalls != 1 {
			t.Errorf("diffCalls = %d, want 1 after exiting log mode", diffCalls)
		}

		// Reset cache and test Log -> Blame -> Diff resumes uncached diff.
		delete(app.diffCache, "pkg/tree.go")
		_, lCmd2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
		runMsgsThroughApp(t, app, lCmd2)
		_, bCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		runMsgsThroughApp(t, app, bCmd)
		_, offBlameCmd := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'B'}})
		if offBlameCmd == nil || !app.diffLoading {
			t.Fatalf("expected exiting blame to start uncached diff load")
		}
		runMsgsThroughApp(t, app, offBlameCmd)
		if diffCalls != 2 {
			t.Errorf("diffCalls = %d, want 2 after Log->Blame->Diff", diffCalls)
		}
	})

	t.Run("drilldown enter cancels diff and exit resumes uncached diff", func(t *testing.T) {
		diffCalls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				diffCalls++
				return makeSamplePatch(path), nil
			},
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return model.CommitFilesReport{
					Commit: model.CommitInfo{Hash: h, ShortHash: h[:7]},
					Tree:   createTestTreeReport(),
				}, nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		_ = selectTreePath(t, app, "pkg/tree.go")
		dCtx, dCancel := context.WithCancel(context.Background())
		app.diffCancel = dCancel
		app.diffLoading = true
		app.loadingPath = "pkg/tree.go"

		_ = app.enterCommitDrilldown(hash)
		waitForContextDone(t, dCtx, "diff on drilldown enter")
		if app.diffLoading {
			t.Fatalf("expected diffLoading=false after drilldown enter")
		}

		resumeCmd := app.exitCommitDrilldownCmd()
		if resumeCmd == nil || !app.diffLoading {
			t.Fatalf("expected exitCommitDrilldownCmd to resume uncached diff load")
		}
		runMsgsThroughApp(t, app, resumeCmd)
		if diffCalls != 1 {
			t.Errorf("diffCalls = %d, want 1 after drilldown exit", diffCalls)
		}
	})

	t.Run("quit cancels active diff ctx across modes", func(t *testing.T) {
		cases := []struct {
			name  string
			setup func(*AppModel)
			key   tea.KeyMsg
		}{
			{"normal_Q", func(a *AppModel) {}, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}}},
			{"normal_ctrl+c", func(a *AppModel) {}, tea.KeyMsg{Type: tea.KeyCtrlC}},
			{"filter_ctrl+c", func(a *AppModel) { a.isFiltering = true }, tea.KeyMsg{Type: tea.KeyCtrlC}},
			{"search_ctrl+c", func(a *AppModel) { a.isDetailSearching = true }, tea.KeyMsg{Type: tea.KeyCtrlC}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
				tc.setup(app)
				dCtx, dCancel := context.WithCancel(context.Background())
				app.diffCancel = dCancel
				app.diffLoading = true
				app.loadingPath = "pkg/tree.go"

				_, cmd := app.Update(tc.key)
				waitForContextDone(t, dCtx, tc.name)
				if app.diffLoading {
					t.Errorf("expected diffLoading=false after %s", tc.name)
				}
				if cmd == nil {
					t.Fatalf("expected tea.Quit cmd, got nil")
				}
				if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
					t.Errorf("expected tea.QuitMsg, got %T", cmd())
				}
			})
		}
	})

	t.Run("canceled diffLoadedMsg does not pollute normal or ignoreWS cache", func(t *testing.T) {
		for _, ec := range []struct {
			name string
			err  error
		}{
			{"context.Canceled", context.Canceled},
			{"context.DeadlineExceeded", context.DeadlineExceeded},
			{"wrapped_context.Canceled", fmt.Errorf("git aborted: %w", context.Canceled)},
		} {
			for _, ignoreWS := range []bool{false, true} {
				name := ec.name
				if ignoreWS {
					name += "_ignoreWS"
				}
				t.Run(name, func(t *testing.T) {
					diffCalls := 0
					app := NewAppModel(createTestTreeReport(), Options{
						NoColor: true,
						DiffLoader: func(ctx context.Context, path string, ws bool) (model.FilePatch, error) {
							diffCalls++
							return makeSamplePatch(path), nil
						},
					})
					_ = selectTreePath(t, app, "pkg/tree.go")
					app.ignoreWhitespace = ignoreWS
					ctx, cancel := context.WithCancel(context.Background())
					app.diffCancel = cancel
					app.loadSeq = 5
					app.diffLoading = true
					app.loadingPath = "pkg/tree.go"
					app.loadingIgnoreWS = ignoreWS

					// Mismatched seq does not cache or reset loading state.
					_, _ = app.Update(diffLoadedMsg{seq: 4, path: "pkg/tree.go", ignoreWhitespace: ignoreWS, err: ec.err})
					if len(app.diffCache) != 0 || len(app.diffCacheIgnoreWS) != 0 {
						t.Errorf("mismatched seq polluted diff cache")
					}
					if !app.diffLoading || ctx.Err() != nil {
						t.Errorf("mismatched seq cleared loading state or canceled ctx")
					}

					// Matching seq does not cache, clears loading state, cancels ctx.
					_, _ = app.Update(diffLoadedMsg{seq: 5, path: "pkg/tree.go", ignoreWhitespace: ignoreWS, err: ec.err})
					if len(app.diffCache) != 0 || len(app.diffCacheIgnoreWS) != 0 {
						t.Errorf("matching seq polluted diff cache")
					}
					if app.diffLoading || app.loadingPath != "" || app.loadingIgnoreWS {
						t.Errorf("matching seq failed to reset diff loading state")
					}
					if !errors.Is(ctx.Err(), context.Canceled) {
						t.Errorf("expected diffCancel called, ctx.Err()=%v", ctx.Err())
					}

					// Retry succeeds because canceled result was not cached.
					retryCmd := app.ensureDiffLoaded(app.currentNode())
					if retryCmd == nil {
						t.Fatalf("expected retry ensureDiffLoaded to return non-nil cmd")
					}
					runMsgsThroughApp(t, app, retryCmd)
					if diffCalls != 1 {
						t.Errorf("diffCalls = %d, want 1 after retry", diffCalls)
					}
				})
			}
		}
	})

	t.Run("log mode file selection skips diff load and diffLoadedMsg in log mode does not render", func(t *testing.T) {
		diffCalls := 0
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				diffCalls++
				return makeSamplePatch(path), nil
			},
			LogLoader: func(ctx context.Context, path string, isDir, includeStats bool) (model.PathLog, error) {
				return makeSampleLog(path, isDir, includeStats, hash), nil
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		app.logMode = logModeOneline
		dCtx, dCancel := context.WithCancel(context.Background())
		app.diffCancel = dCancel
		app.diffLoading = true
		app.loadingPath = "pkg/app.go"
		bCtx, bCancel := context.WithCancel(context.Background())
		app.blameCancel = bCancel
		app.blameLoading = true

		cmd := selectTreePath(t, app, "pkg/tree.go")
		waitForContextDone(t, dCtx, "diff canceled during log-mode file switch")
		waitForContextDone(t, bCtx, "blame canceled during log-mode file switch")
		runMsgsThroughApp(t, app, cmd)
		if diffCalls != 0 {
			t.Errorf("expected DiffLoader skipped when selecting file in Log mode, got %d calls", diffCalls)
		}

		// Completed diffLoadedMsg arriving while in Log mode caches patch without overwriting log view.
		_, _ = app.Update(diffLoadedMsg{
			seq:              app.loadSeq,
			path:             "pkg/tree.go",
			ignoreWhitespace: false,
			patch:            makeSamplePatch("pkg/tree.go"),
		})
		if _, ok := app.diffCache["pkg/tree.go"]; !ok {
			t.Errorf("expected completed diffLoadedMsg during Log mode to populate diffCache")
		}
		if app.logMode != logModeOneline || strings.Contains(app.detailViewport.View(), "+line2") {
			t.Errorf("diffLoadedMsg unexpectedly overwrote Log view")
		}
	})
}

func TestAppModel_CommitDrillCancellationAndNoCachePollution(t *testing.T) {
	const (
		hash1 = "5555555555555555555555555555555555555555"
		hash2 = "6666666666666666666666666666666666666666"
	)

	makeDrillReport := func(h string) model.CommitFilesReport {
		root := &model.TreeNode{
			Name: ".", Path: ".", IsDir: true, Depth: 0, Expanded: true, Files: 2, Added: 4, Deleted: 2,
			Children: []*model.TreeNode{
				{Name: "a.go", Path: "a.go", Depth: 1, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
				{Name: "b.go", Path: "b.go", Depth: 1, Files: 1, Added: 2, Deleted: 1, Status: model.FileStatusModified},
			},
		}
		return model.CommitFilesReport{
			Commit: model.CommitInfo{Hash: h, ShortHash: h[:7]},
			Tree:   &model.TreeReport{Target: ".", Root: root},
		}
	}

	t.Run("CommitFilesLoader canceled on exit, re-enter, and quit", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			action func(app *AppModel)
		}{
			{"exitCommitDrilldownCmd", func(app *AppModel) { _ = app.exitCommitDrilldownCmd() }},
			{"reenter_other_commit", func(app *AppModel) {
				t.Cleanup(app.cancelAllLoads)
				_ = app.enterCommitDrilldown(hash2)
			}},
			{"quit_Q", func(app *AppModel) { _, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}}) }},
			{"drill_filter_ctrl+c", func(app *AppModel) {
				app.drill.filterInput.Cursor.BlinkSpeed = time.Millisecond
				app.drill.isFiltering = true
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
			}},
			{"drill_search_ctrl+c", func(app *AppModel) {
				app.drill.searchInput.Cursor.BlinkSpeed = time.Millisecond
				app.drill.isSearching = true
				_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctxCh := make(chan context.Context, 2)
				var wg sync.WaitGroup
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
						ctxCh <- ctx
						<-ctx.Done()
						return model.CommitFilesReport{}, ctx.Err()
					},
				})
				_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
				cmd := app.enterCommitDrilldown(hash1)
				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = execTeaCmd(cmd)
				}()
				filesCtx := <-ctxCh

				tc.action(app)
				waitForContextDone(t, filesCtx, tc.name)
				wg.Wait()
			})
		}
	})

	t.Run("CommitPatchLoader canceled on cursor move, w toggle (miss & hit), exit, re-enter, and quit", func(t *testing.T) {
		ctxCh := make(chan context.Context, 8)
		var wg sync.WaitGroup
		app := NewAppModel(createTestTreeReport(), Options{
			NoColor: true,
			CommitFilesLoader: func(ctx context.Context, h string) (model.CommitFilesReport, error) {
				return makeDrillReport(h), nil
			},
			CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWS bool) (model.FilePatch, error) {
				ctxCh <- ctx
				<-ctx.Done()
				return model.FilePatch{}, ctx.Err()
			},
		})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		runMsgsThroughApp(t, app, app.enterCommitDrilldown(hash1))

		// Select a.go -> starts ctxA.
		_, cmdA := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA)
		}()
		ctxA := <-ctxCh

		// Move to b.go -> cancels ctxA, starts ctxB.
		_, cmdB := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		waitForContextDone(t, ctxA, "drill patch a.go")
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdB)
		}()
		ctxB := <-ctxCh

		// Toggle w ON (cache miss) -> cancels ctxB, starts ctxBWS.
		_, cmdBWS := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		waitForContextDone(t, ctxB, "drill patch b.go normal")
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdBWS)
		}()
		ctxBWS := <-ctxCh

		// Seed normal cache for b.go and toggle w OFF (cache hit) -> cancels ctxBWS.
		normKey := commitPatchKey{hash: hash1, path: "b.go", ignoreWhitespace: false}
		app.commitPatchCache[normKey] = diffCacheEntry{patch: makeSamplePatch("b.go")}
		_, cmdHit := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
		if cmdHit != nil {
			t.Errorf("expected nil cmd on drill cache hit")
		}
		waitForContextDone(t, ctxBWS, "drill patch b.go ignoreWS on cache hit")

		// Move up to a.go -> starts ctxA2; move up to root dir -> cancels ctxA2.
		_, cmdA2 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA2)
		}()
		ctxA2 := <-ctxCh
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
		waitForContextDone(t, ctxA2, "drill patch a.go on moving to dir")

		// Move to a.go again and exit drill-down -> cancels ctxA3.
		_, cmdA3 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA3)
		}()
		ctxA3 := <-ctxCh
		_ = app.exitCommitDrilldownCmd()
		waitForContextDone(t, ctxA3, "drill patch on exit")

		// Re-enter hash1 (cached), select a.go, re-enter hash2 -> cancels ctxA4.
		runMsgsThroughApp(t, app, app.enterCommitDrilldown(hash1))
		_, cmdA4 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA4)
		}()
		ctxA4 := <-ctxCh
		runMsgsThroughApp(t, app, app.enterCommitDrilldown(hash2))
		waitForContextDone(t, ctxA4, "drill patch on re-enter commit")

		// Select a.go in hash2 and quit -> cancels ctxA5.
		_, cmdA5 := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = execTeaCmd(cmdA5)
		}()
		ctxA5 := <-ctxCh
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}})
		waitForContextDone(t, ctxA5, "drill patch on quit")
		wg.Wait()
	})

	t.Run("canceled commitFilesLoadedMsg and commitPatchLoadedMsg do not pollute cache", func(t *testing.T) {
		for _, ec := range []struct {
			name string
			err  error
		}{
			{"context.Canceled", context.Canceled},
			{"context.DeadlineExceeded", context.DeadlineExceeded},
		} {
			t.Run("files_"+ec.name, func(t *testing.T) {
				app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
				ctx, cancel := context.WithCancel(context.Background())
				app.drillLoadSeq = 3
				app.drill = &commitDrillState{hash: hash1, loading: true, filesCancel: cancel}

				_, _ = app.Update(commitFilesLoadedMsg{seq: 2, hash: hash1, err: ec.err})
				if len(app.commitDrillCache) != 0 || !app.drill.loading || ctx.Err() != nil {
					t.Errorf("mismatched seq corrupted drill files state")
				}

				_, _ = app.Update(commitFilesLoadedMsg{seq: 3, hash: hash1, err: ec.err})
				if len(app.commitDrillCache) != 0 {
					t.Errorf("matching seq polluted commitDrillCache: %v", app.commitDrillCache)
				}
				if app.drill.loading || !errors.Is(ctx.Err(), context.Canceled) {
					t.Errorf("matching seq did not clear loading or cancel ctx: loading=%v err=%v", app.drill.loading, ctx.Err())
				}
			})

			t.Run("patch_"+ec.name, func(t *testing.T) {
				var nilDrill *commitDrillState
				nilDrill.invalidatePatchLoad() // nil-receiver safety check

				patchCalls := 0
				app := NewAppModel(createTestTreeReport(), Options{
					NoColor: true,
					CommitPatchLoader: func(ctx context.Context, h, path string, ignoreWS bool) (model.FilePatch, error) {
						patchCalls++
						return makeSamplePatch(path), nil
					},
				})
				rep := makeDrillReport(hash1)
				ctx, cancel := context.WithCancel(context.Background())
				app.drill = &commitDrillState{
					hash:                 hash1,
					report:               &rep,
					cursor:               1,
					patchLoadSeq:         4,
					patchLoading:         true,
					patchLoadingPath:     "a.go",
					patchLoadingIgnoreWS: false,
					patchCancel:          cancel,
				}
				app.drill.rebuildVisibleNodes()
				key := commitPatchKey{hash: hash1, path: "a.go", ignoreWhitespace: false}

				_, _ = app.Update(commitPatchLoadedMsg{seq: 3, key: key, err: ec.err})
				if len(app.commitPatchCache) != 0 || !app.drill.patchLoading || ctx.Err() != nil {
					t.Errorf("mismatched seq corrupted drill patch state")
				}

				// Matching seq with mismatched ignoreWS returns early without resetting loading state.
				_, _ = app.Update(commitPatchLoadedMsg{seq: 4, key: commitPatchKey{hash: hash1, path: "a.go", ignoreWhitespace: true}, err: ec.err})
				if !app.drill.patchLoading || ctx.Err() != nil {
					t.Errorf("mismatched ignoreWS with matching seq unexpectedly cleared loading state or canceled ctx")
				}

				_, _ = app.Update(commitPatchLoadedMsg{seq: 4, key: key, err: ec.err})
				if len(app.commitPatchCache) != 0 {
					t.Errorf("matching seq polluted commitPatchCache: %v", app.commitPatchCache)
				}
				if app.drill.patchLoading || app.drill.patchLoadingPath != "" || !errors.Is(ctx.Err(), context.Canceled) {
					t.Errorf("matching seq did not clear patchLoading or cancel ctx: loading=%v err=%v", app.drill.patchLoading, ctx.Err())
				}

				// Retry succeeds because canceled result was not cached.
				retryCmd := app.onDrillSelectionChanged()
				if retryCmd == nil {
					t.Fatalf("expected retry onDrillSelectionChanged to return non-nil cmd")
				}
				runMsgsThroughApp(t, app, retryCmd)
				if patchCalls != 1 {
					t.Errorf("patchCalls = %d, want 1 after retry", patchCalls)
				}
			})
		}
	})
}

func TestRun_ExternalContextCancellation(t *testing.T) {
	t.Run("pre-canceled context returns context.Canceled immediately", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		err := Run(ctx, createTestTreeReport(), Options{
			NoColor: true,
			DiffLoader: func(ctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
				t.Errorf("DiffLoader must not be called when ctx is already canceled")
				return model.FilePatch{}, nil
			},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v, want context.Canceled", err)
		}
	})

	t.Run("pre-expired deadline returns context.DeadlineExceeded immediately", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()

		err := Run(ctx, createTestTreeReport(), Options{NoColor: true})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run() error = %v, want context.DeadlineExceeded", err)
		}
	})

	t.Run("nil baseCtx falls back to context.Background and nil Run ctx quits cleanly", func(t *testing.T) {
		app := &AppModel{}
		if got := app.loaderBaseContext(); got == nil {
			t.Fatalf("loaderBaseContext() returned nil for zero AppModel")
		}

		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})
		errCh := make(chan error, 1)
		go func() {
			//nolint:staticcheck // intentionally verify nil context normalization
			errCh <- Run(nil, createTestTreeReport(), Options{
				NoColor: true,
				Stdin:   pr,
				Stdout:  io.Discard,
			})
		}()
		go func() {
			_, _ = io.WriteString(pw, "Q")
		}()
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("Run(nil, ...) error = %v, want nil", err)
			}
		case <-time.After(2 * time.Second):
			_ = pw.Close()
			t.Fatalf("timed out waiting for Run(nil, ...) to exit on 'Q'")
		}
	})

	t.Run("active timeout exits Run cleanly with DeadlineExceeded", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})

		err := Run(ctx, createTestTreeReport(), Options{
			NoColor: true,
			Stdin:   pr,
			Stdout:  io.Discard,
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run() timeout error = %v, want wrapping context.DeadlineExceeded", err)
		}
	})

	t.Run("canceling active Run exits cleanly and cancels in-flight loader", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		pr, pw := io.Pipe()
		t.Cleanup(func() {
			_ = pw.Close()
			_ = pr.Close()
		})

		loaderCtxCh := make(chan context.Context, 1)
		singleFileReport := &model.TreeReport{
			Target:  "a.go",
			Summary: model.Summary{TotalFiles: 1, TotalAdded: 1, Net: 1},
			Root:    &model.TreeNode{Name: "a.go", Path: "a.go", IsDir: false, Depth: 0, Files: 1, Added: 1, Net: 1},
		}

		errCh := make(chan error, 1)
		go func() {
			errCh <- Run(ctx, singleFileReport, Options{
				NoColor: true,
				Stdin:   pr,
				Stdout:  io.Discard,
				DiffLoader: func(lctx context.Context, path string, ignoreWS bool) (model.FilePatch, error) {
					loaderCtxCh <- lctx
					<-lctx.Done()
					return model.FilePatch{}, lctx.Err()
				},
			})
		}()

		var loaderCtx context.Context
		select {
		case loaderCtx = <-loaderCtxCh:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatalf("timed out waiting for DiffLoader to start during Run")
		}

		cancel()
		waitForContextDone(t, loaderCtx, "DiffLoader under Run(ctx)")

		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Run() error = %v, want wrapping context.Canceled", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for Run() to exit after ctx cancel")
		}
	})
}
