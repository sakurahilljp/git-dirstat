# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.13.1] - 2026-12-31

### Changed
- Wrapped Cobra flag-parsing errors at the source via a shared `setFlagErrorFunc` helper applied to `root`, `churn`, and `tui` commands (`cmd/root.go`, `cmd/churn.go`, `cmd/tui.go`), returning `*model.ExitCodeError{Code: 2}` while preserving `Unwrap()` identity and cancellation handling, and removed brittle `strings.Contains` error-message matching in `main.go`.
- Added `truncateToWidthWithFlag` in `pkg/tui/textutil.go` and updated `formatLogOnelineRowInternal` (`pkg/tui/detail_log.go`) to distinguish truncated rows with an explicit boolean instead of inferring truncation from string inequality and a trailing `…` suffix.
- Deduplicated shared CLI parsing helpers (`parseDepthFlag`, `parseExcludeFlags`, `parsePositionalAndTarget`) across `cmd/args.go` and `cmd/churn.go`, extracted `splitCommitRange` in `cmd/args.go`, simplified `parseDate` unit matching with `strings.TrimSuffix`, and simplified `resolveChurnCommitRange` (`pkg/gitutil/walker.go`) using `strings.Cut`.
- Expanded unit tests covering flag-error wrapping, CLI/range parsing helpers, `resolveChurnCommitRange`, `parseDate` singular/plural units, `truncateToWidthWithFlag`, and literal vs. synthetic trailing ellipsis rendering in Detailed Log rows.
- Refined `AGENTS.md` guidelines covering local tag approval, `push.followTags` cautions, squash & fast-forward integration defaults, read-only diff review, static/race checks, and documentation parity.

## [0.13.0] - 2026-12-30

### Fixed
- Computed dynamic `Files`, `Added`, `Deleted`, and `Percent` column widths in the TUI Release Summary Dashboard (`S`) `1 Overview` tab (`Domain Balance` and `Top Directories`) so large counts stay aligned without overflowing fixed widths, shrinking the `Domain Balance` inline bar width when needed to fit `innerWidth`.
- Preserved zero-line changed files (binary, empty added/deleted, mode-only) and clamped negative line counts to `0` in `gitutil.RiskProvider` (`normalizeRiskFileChanges`), preventing silent omission from Risk mode (`c`) and Summary modal `2 Authors` rollups.
- Applied `withGitDiffConfigArgs` and `--ignore-submodules=none` to `gitutil.FileLogProvider` when `includeStats == true` (including the Git `< 2.31` fallback) so user Git diff configs cannot skew Detailed Log or Commit List statistics.
- Eliminated duplicate `ParseAndValidate` calls on `git-dirstat -i` by passing the already-validated `*model.Config` to `runInteractiveTUI`, fixing single-read `--exclude-from` inputs (such as process substitution).
- Clamped the TUI Help modal (`?`) to terminal dimensions with scrolling (`j`/`k`/`↑`/`↓`/`u`/`d`/`PgUp`/`PgDn`/`g`/`G`, reset on `?`/`Esc`/tab switch) and added a compact unframed fallback for terminals smaller than `21×13`.
- Hardened TUI ANSI/control-character sanitization (`sanitizeDiffLine`) to trim trailing `\r`, replace embedded `\r` with a space, and strip OSC/DCS/SOS/PM/APC, CSI, charset/2-byte ESC, bare `\x1b`, C0 (except `\t`/`\n`), DEL, and C1 controls (including raw bytes `0x80`–`0x9f`), and applied `sanitizeBlameField` to error, empty-diff/blame, and truncated-message paths in Diff, Blame, and Commit Drill-down views.
- Clamped `scrollOffset` to `[0, max(0, len(visibleNodes)-visibleRows)]` in both Directory Tree (`adjustScroll`, invoked at the end of `rebuildVisibleNodes`) and Commit Drill-down (`drillAdjustScroll`), preventing blank Tree panes after filtering or terminal height growth.
- Guarded `handleDiffLoaded` while Blame mode is active and canceled in-flight diff loads on entering Blame (`setBlameMode`), preventing late diff responses from resetting Blame scroll position.
- Fixed CLI/formatter/aggregator/filter/gitutil edge cases: `churn` `TOTAL` row outputs `0.0%` / `**0.0%**` on empty reports (preserving `100.0%` for binary-only commits), Markdown path cells strip backticks and escape `|`, `table`/`churn_table`/`churn_markdown` propagate `io.Writer` errors, `table`/`churn_table` measure `dir` width by rune count with a `graphWidth >= 5` floor, `parseDate` checks `strconv.Atoi` and `time.Duration` overflow, `signals.go` splits long added lines on UTF-8 rune boundaries, `main.go` maps `"bad flag syntax"` to Exit Code `2`, bare repositories skip `<gitDir>/.git-dirstat-ignore`, `SortPercent` in `churn` compares exact `Churn`, `OpenRepository` distinguishes non-empty-repo `HEAD^{commit}` failures from empty repos, `LoadPatternsFromFile` raises scanner buffer limit to 1 MiB, and mixed range notation (`a..b...c`, `a...b..c`) exits with code `2`.
- Fixed TUI layout, sorting, footer, and Summary modal polish issues: clamped 1-pane `leftWidth >= 1` and matched `max(1, leftWidth-4)` padding width in `renderMainPanes` / `renderDrillMainPanes`, clamped `detailViewport.YOffset` after `refresh*DetailViewport(false)` on height/width growth in `syncDetailLayout` / `syncDrillLayout`, fixed strict weak ordering (`less(a, a) == false`) when `reverse == true` in `sortTreeChildrenWithRisk` / `sortFileDiffsForDetail`, retained `IgnoreWS: on` / `Highlight: off` during right-pane search (main and drill-down), displayed `IgnoreWS: on` and `[w] IgnoreWS` on file rows in Tree/Commit Files footers, cleared `d.searchPendingJump` on narrow shrink in `syncDrillLayout`, preserved cursor path on Tree `s` sort via `resortTreePreservingCursor()`, and added `u`/`d`/`ctrl+u`/`ctrl+d`/`pgup`/`pgdown`/`g`/`home`/`G`/`end` scrolling (stepping by visible author rows) to the Summary modal `2 Authors` tab.

### Changed
- Added user-facing `RELEASE_NOTES.md` and `RELEASE_NOTES.ja.md`, restructured `AGENTS.md` with standalone `docs/git-cli-policy.md`, and synchronized specifications, software design docs (EN/JA), guides, `README.md`, `roadmap.md`, and `known-issues.md` with the current implementation.

## [0.12.7] - 2026-12-28

### Added
- Added on-demand pagination and load-all support to TUI Commit List mode (`C` key): initial load stays at 100 commits, and when more commits exist (`Truncated == true`), press `+` to load the next 100 commits or `a` to load all remaining commits from either pane (with inline loading/error/retry status, bottom-row and zero-match filter hints, hash deduplication, preserved cursor/filter state, and safe non-aliasing append that leaves `L` root `logCache` untouched). Added `gitutil.FileLogProvider.LoadPageContext` (with `--skip=<n>` and `maxEntries == 0` unlimited support) and optional `tui.Options.CommitListLoader` (falling back to single-shot `LogLoader(".", true, true)` when nil).

## [0.12.6] - 2026-12-28

### Added
- Added added-line attention keyword signal highlighting and tree-wide scanning in the interactive TUI: highlights `FIXME`, `HACK`, `XXX`, `BUG`, `TEMP`, `panic(` (`High`, bold white on red background) and `TODO` (`Warn`, bold white on amber background) inside added diff lines (`+`, case-sensitive word-boundary match, search highlights taking priority) in both main Diff and commit drill-down views, summarizes counts in the right-pane `Diff:` header (`Signals: ...`), adds `{` / `}` jumping across signal lines, and provides opt-in tree-wide scanning via `gitutil.SignalProvider` / `tui.Options.SignalLoader` (`!` key cycles `Off` → `Badge` (`[!N]`/`[?N]`) → `Only`, with `Esc` unwinding `Only` back to `Badge`; respects `-w` and `PathFilter`, streams `git diff -p -U0` / `git diff-tree -p -U0` without buffering patch bodies, handles >64KB lines safely, and supports `context.Context` cancellation).

## [0.12.5] - 2026-12-28

### Added
- Added `--min-percent` (`0`–`100`, exact rational comparison) and `--min-lines` (`>= 0`) CLI threshold filters across root (flat and `--tree`) and `churn` commands (AND semantics when combined, Exit Code `2` on invalid/out-of-range/`NaN`/`Inf` values). Filtering runs post-aggregation so `Summary` (`TOTAL`) and `Percent` reflect the full unfiltered diff: flat reports filter directory buckets, `--tree` filters leaf files and prunes empty non-root directories (preserving directory totals and matching TUI `t` behavior), and `churn` filters before `--top` (evaluating `--min-percent` against commit rate when `--sort commits`, or churn share otherwise, and `--min-lines` against `Churn`). Zero-line binary entries/files are excluded when `--min-lines` is active or when `--min-percent` compares line/churn share (they are kept in `churn --sort commits --min-percent` if their commit rate meets the threshold). Interactive `tui` remains out of scope (uses its built-in `t` presets).
- Added `-w` / `--ignore-all-space` CLI flag across root (`git-dirstat`, `--tree`, `-i`), `tui`, and `churn` commands (equivalent to `git diff -w` / `git log -w`, Git `>= 2.0.0` compatible): added `IgnoreWhitespace bool` to `model.Config`, `model.ChurnConfig`, `gitutil.DiffOptions`, `gitutil.ChurnWalkOptions` (including the Git `< 2.31` `diffCommitFirstParent` fallback), and `tui.Options` (initializes right-pane Diff view in ignore-whitespace mode when `DiffLoader != nil`; toggling `w` inside the TUI continues to toggle only the right-pane Diff view). Whitespace-only and CRLF-only files are omitted natively by `git`, mixed changes report only non-whitespace line counts, blank-line-only changes and binary files remain included, and `churn --fast -w` compares blob contents to omit whitespace-only changes.
- Added left-pane `Directory Tree ⇄ Commit List` toggle mode (`C` key) in the interactive TUI (when `LogLoader` is configured): reuses `LogLoader(".", true, true)` / `logCache` to browse commits in the active comparison range with `[merge]` badges, `m` merge-only filtering, `/` case-insensitive commit filtering, 3-step `Esc` unwinding (`filter` → `merge-only` → `Tree`), right-pane scrollable commit metadata & changed-file preview (reusing `commitDrillCache` and `[A]`/`[M]`/`[D]`/`[B]` status badges), and `Enter` commit drill-down from either pane with lossless state restoration. Added `IsMerge bool` to `model.LogEntry` (populated unconditionally in `pkg/gitutil/log.go`, including Git `< 2.31` fallback).
- Displayed `[A]` / `[M]` / `[D]` / `[B]` change-status badges consistently across the main interactive TUI view (reusing `statusBadgeSegments` and commit drill-down styles): file rows in the left-pane `Directory Tree` (preserving `colorSelected` cursor highlight and bolding), the file summary `Diff:` header line in the right pane, `Details / Files` direct file rows, and Risk directory / `Top Risk Files` rows.

### Changed
- Raised the documented minimum external `git` CLI version requirement from `>= 1.9.0` to `>= 2.0.0` (no runtime `git --version` check added; compatibility guards for flags introduced in Git `2.9+` / `2.13+` / `2.24+` and the Git `< 2.31` fallback for `--diff-merges=first-parent` are preserved).

## [0.12.4] - 2026-12-28

### Added
- Interactive TUI pane width adjustment in 2-pane mode (`>=80` cols) across both main and commit drill-down views: press `<` / `>` to narrow/widen the left pane by `4` columns (clamped to min `20` left / `10` right while preserving the stored offset at clamp walls and across 1-pane resizes) and `=` to reset to the default width. Non-zero offsets appear as `Width: ±N` in the status bar, `[</>] Width` is added as a priority-3 footer hint, and help/documentation are updated.

## [0.12.3] - 2026-12-27

### Fixed
- Colorized `Added` / `Deleted` / `Net` stats consistently across the interactive TUI: right-pane `Details / Files` direct file rows, directory/file summary `Net` lines, `DiffLoader == nil` fallback, Risk directory rows, top header bar, Commit Drill-down header/tree/detail/`Direct Files:` rows, and Release Summary Dashboard (`S`) `1 Overview` tab (preserving `helpModalBg` background; keeping `summaryOverviewLinesForHeight` plain). Also fixed deleted-only entries (`+0/-N`) remaining uncolored and `-0` being colored red on added-only entries in the left-pane `Directory Tree`.
- Added ANSI-safe display-width truncation (`renderTruncatedSegments`) and kept the last rendered segment's style on the trailing `…` when truncating cleanly at a segment boundary.
- Sanitized `report.Target`, tree node names (`n.Name`), `curr.Path`, and direct file `f.Path` in `pkg/tui/view.go` via `sanitizeBlameField` to strip ANSI/OSC escapes and control characters.
- Rendered selected rows segment-by-segment in both `Directory Tree` and `Commit Files` so internal SGR resets no longer drop the `colorSelected` cursor background highlight across names, diff stats, risk badges, or status badges.

### Changed
- Split monolithic `pkg/tui/app.go` and `pkg/tui/app_test.go` into cohesive feature-aligned files with helper deduplication, dead-code removal, and updated TUI architecture diagrams (`docs/software-design.md`, `docs/software-design.ja.md`).

## [0.12.2] - 2026-12-27

### Fixed
- Separated the Release Summary Dashboard (`S`) Overview header into two lines (`Range:` and `Target: ... | Files: ...`), prioritizing `Files` stats by truncating only `Target` when narrow so comparison ranges and diff totals no longer truncate at standard widths (at `80x24` with a comparison range, `Other/Bin` is clipped in favor of keeping the two-line header intact).
- Increased the Release Summary Dashboard body height cap from 23 to 24 rows so the 24-line Overview renders without compaction at terminal heights `>= 36` rows (also showing one additional row on the Authors tab).

## [0.12.1] - 2026-12-27

### Changed
- Changed the interactive TUI quit keybinding from `q` / `Ctrl+C` to `Q` (`Shift+q`) / `Ctrl+C` (disabling lowercase `q` across non-input modes to prevent accidental exits; typing `q` or `Q` in filter/search inputs inserts the character, while `Ctrl+C` remains available everywhere). Updated the footer hint (`[Q] Quit`), help modal, and documentation accordingly.

## [0.12.0] - 2026-12-27

### Removed
- **BREAKING CHANGE**: Completely removed the `-W` / `--workers` CLI flag and `Workers` struct fields (`model.Config.Workers`, `gitutil.DiffOptions.Workers`, `gitutil.ChurnWalkOptions.Workers`). Passing `-W` or `--workers` now exits with Exit Code 2 (unknown flag). Concurrency is handled natively by the external `git` CLI streaming engine.

### Changed
- **Git CLI native architecture migration**:
  - **BREAKING (Go API)**: Added `ctx context.Context` as the first parameter to `gitutil.OpenRepository`, `ResolveCommits`, `FormatComparisonRange`, `DiffCommits`, `DiffCommitsStream`, `DiffWorkingTree`, `DiffWorkingTreeStream`, and `WalkCommitHistoryStream` (`nil` normalized to `context.Background()`).
  - **BREAKING (Go API)**: Unified all 5 provider constructors (`NewFileDiffProvider`, `NewFileBlameProvider`, `NewFileLogProvider`, `NewRiskProvider`, `NewCommitDiffProvider`) to accept `*RepositoryContext` with zero eager `git` subprocess calls (in-memory validation only, embedding shared `providerBase` lifecycle management and removing `verifyGitRepository` / `verifyGitWorkTree` / `verifyGitCommit`).
  - **BREAKING (Go API)**: Consolidated `tui.Options` from 13 loader fields to 7 `context.Context`-aware loaders (`DiffLoader`, `BlameLoader`, `CommitLoader`, `LogLoader`, `RiskLoader`, `CommitFilesLoader`, `CommitPatchLoader`), removing `*LoaderContext` and `*WithOptions` duplicates, and updated `tui.Run(ctx, report, opts)` to accept `context.Context` (`tea.WithContext(ctx)`).
  - **Startup `git` invocation reduction & worktree safety**: Cached `RepositoryContext.HeadHash` and `ResolvedCommits.Commit1Hash` to eliminate redundant `rev-parse` calls (WT TUI startup reduced from 14 → 5 `git` invocations; Bare: 2), and pinned `buildGitDirArgs` to `"-C", gitDir, "--git-dir=.", "--work-tree=."` for `core.worktree`/submodule subdirectory safety.
  - **Signal & cancellation handling**: Wired `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)` in `main.go` (Exit Code `130`, empty `stderr`, explicit `stop()` before `os.Exit`), propagated `cmd.Context()` across all commands and `gitutil` streams (pre/post-consumer `ctx.Err()` guards returning raw `context.Canceled`/`context.DeadlineExceeded`), added `diffCancel` and `commitDrillState.{filesCancel,patchCancel}` with non-cache-pollution in the TUI, skipped diff loading while in Log mode, and resumed uncached diff loads upon exiting Log/Blame/drill-down.
  - **Safe `-t <target>` pathspec pushdown**: Added `gitTargetPathspec` (`pkg/gitutil/gitcli.go`, Git `>= 1.9.0` compatible) to push literal directory prefixes down to `git diff-tree`, `git diff`, `diffCommitFirstParent`, and `git log` (with `--full-history` when `MaxCount == 0` so `-s ours` side-branch commits and merges are preserved, falling back to full traversal for glob/magic characters `:*?[]\`, leading `/`, or `..`, and always retaining Go-side `PathFilter.ShouldProcess` for 100% exclude compatibility).
  - **Test suite parallelization & coverage**: Reused `TestMain` template repositories, `fastImportTestRepo`, shared E2E binary (`sharedTestBinPath`), `c.Dir = dir` (no `os.Chdir`), `t.Parallel()` on env-free tests, and `Cursor.BlinkSpeed = time.Millisecond` in TUI drill-down tests; added Unix-only `test/signal_unix_test.go` (`TestE2E_SignalCancellation`) and comprehensive cancellation/pathspec unit & E2E tests.
- **Complete migration off `go-git` to external `git` CLI (`>= 1.9.0` required; `>= 2.31.0` recommended)** — completely eliminated `github.com/go-git/go-git/v5`, `github.com/go-git/go-billy/v5`, `github.com/sergi/go-diff`, and `golang.org/x/sync` from `go.mod`, `go.sum`, production code, and all test suites (zero remaining references across the repository; CGO-free static binary reduced to `5.1 MB`).
  - Migrated repository discovery (`RepositoryContext{RepoRoot, GitDir, IsBare, HasWorkTree}` via `rev-parse --git-dir --is-bare-repository --is-inside-work-tree` + conditional `--show-toplevel`), commit/branch resolution (`symbolic-ref --quiet HEAD`), core diff streaming (`DiffCommitsStream` via `git --git-dir=<GitDir> diff-tree --raw --numstat -z`, `DiffWorkingTreeStream` via `git -C <RepoRoot> diff --raw --numstat -z`), single-file diff (`FileDiffProvider`), commit drill-down (`CommitDiffProvider`), working-tree blame alignment (`FileBlameProvider` via `git diff -U0 --inter-hunk-context=0`), and churn history walking (`WalkCommitHistoryStream`, callback updated to `func(commitHash string, diffs []model.FileDiff) error`) to lock-free, cancelable `git` CLI calls.
  - Added unified config/env isolation (`buildGitEnv` stripping inherited `GIT_DIR` / `GIT_WORK_TREE` / `GIT_COMMON_DIR` / `GIT_INDEX_FILE` / `GIT_OBJECT_DIRECTORY` / `GIT_ALTERNATE_OBJECT_DIRECTORIES` and `LC_ALL` while preserving `LC_CTYPE`; `withGitDiffConfigArgs` prepending `-c diff.algorithm=myers`, `-c diff.noprefix=false`, `-c diff.mnemonicPrefix=false`, `-c diff.relative=false`, `-c diff.renames=false`, `-c diff.interHunkContext=0`, paired with caller-supplied `--ignore-submodules=none`, `--no-ext-diff`, `--no-textconv`, `--no-color`). Replaced `--no-renames` in `RiskProvider` with `withGitDiffConfigArgs` + `--ignore-submodules=none` for full Git `>= 1.9.0` compatibility.
  - Added Git `< 2.31` fallback in `WalkCommitHistoryStream` when `--diff-merges=first-parent` is rejected (re-runs without `-m` using `--format=%x1e%H%x1f%P%x1f` and diffs merge commits explicitly against parent 1 via `git diff-tree <p1> <hash>` so `-s ours` merges are never misattributed from parent 2). Note: `churn` `--since` / `--until` filtering and commit ordering now follow native `git log` committer-time semantics instead of `go-git`'s `Author.When`.
  - Extracted shared `verifyGitWorkTree` helper (`pkg/gitutil/gitcli.go`) and enforced it in both `NewFileDiffProvider` and `NewFileBlameProvider` working-tree modes (rejecting bare repos, `.git/`, and `.git/worktrees/<name>/`); added symlink fallback (`evalPathWithMissingTail`) in `aggregator.NormalizeTarget` for symlinked worktrees; hardened commit drill-down NUL header framing (`%x00`), `^{commit}` peeling, `MaxDiffLines` truncation reporting, internal `..` path rejection, and untracked-file TOCTOU guards.
  - Deleted temporary `pkg/gitutil/legacy_bridge.go` and obsolete `pkg/gitutil/binary_compare_test.go`; migrated all test suites to hermetic `git` CLI helpers (`pkg/gitutil/testhelper_test.go`), reorganized `pkg/gitutil` tests into source-aligned and cross-cutting files (`repo_test.go`, `resolver_test.go`, `diff_test.go`, `worktree_integration_test.go`, `providers_common_test.go`, etc.), and added comprehensive worktree, bare-hub, symlink, env-isolation, Git `< 2.31` fallback, special-path, and concurrent `Load`+`Close` race tests (`pkg/gitutil` coverage **90.7%**).
  - Resolves `go-git v5` `loose-*.pack` / `TreeWalker.Next()` and `relativeworktrees` limitations (see `docs/known-issues.md`).
- Migrated startup three-dot `MergeBase` (`ResolveCommits`) and TUI comparison-range tag collection (`collectTagsForCommits` in `FormatComparisonRange`) to external `git` CLI (`git --git-dir=<gitDir> merge-base` and streaming `git --git-dir=<gitDir> show-ref --tags -d`, Git >= 1.9.0 compatible) with no `go-git` fallback, removing `c1.MergeBase(c2)`, `repo.Tags()`, and `repo.TagObject()` dependencies (`pkg/gitutil/gitcli.go`, `pkg/gitutil/resolver.go`).
  - Added `--git-dir` subprocess helpers (`buildGitDirEnv`, `buildGitDirArgs`, `runGitCommandWithGitDir`, `runGitCommandWithGitDirStream`) that strip inherited repo-override env vars (`GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`) so bare repos and `git worktree` `commondir` layouts resolve authoritatively even inside git hooks.
  - Fast-paths identical commits (`c1.Hash == c2.Hash`) without spawning `git`, treats `git merge-base` exit code 1 (empty stderr) as no common ancestor, returns a runtime error when `git` is unavailable or storage is non-filesystem for three-dot `merge-base`, and treats `git show-ref --tags -d` exit code 1 (empty stderr) or unavailable `git` / non-filesystem storage as zero tags (omitting tag annotations gracefully).
  - Generalized `errGitNotFoundMsg` in `pkg/gitutil/gitcli.go` to cover all external `git` CLI callers.
  - Updated `AGENTS.md`, `README.md`, `docs/git-dirstat-spec.md`, `docs/software-design.md`, and `docs/software-design.ja.md` to reflect the updated hybrid Git engine policy.
- Virtualized TUI right-pane rendering and memoized tree rebuilds (`pkg/tui/detail_viewport.go`, `pkg/tui/app.go`, `pkg/tui/commit_drill.go`) to eliminate full-buffer re-wrapping/re-styling on cursor moves and redundant recursive filter walks.
  - Replaced `bubbles/viewport` in `AppModel` and `commitDrillState` with a lightweight `detailViewport` supporting `SetVirtualContent(totalRows, renderRange)` (zero per-line `ansi.StringWidth` scan in `SetContent`, live `focus`/`detailCursor`/`highlightSameCommit` reads during `View()`), decoupling layout/search indexing from visible-row rendering across Blame, Diff, Log Oneline, Log Detail, and Commit Drill Diff views.
  - Added printable-ASCII fast paths for `wrappedRowCount`, `wrapLine`, `wrapLineWithSpans`, and precompiled case-insensitive search (`compileSearchQuery` / `findASCIIFoldSpans`, preserving full Unicode folding such as Kelvin sign `\u212a`).
  - Removed redundant `refreshDetailViewport` / `refreshDrillDetailViewport` calls on cursor moves, `Tab`/`Esc` focus toggles (when width is unchanged), `h` highlight toggles, and the duplicate second call during incremental search.
  - Optimized `AppModel.rebuildVisibleNodes()` and `commitDrillState.rebuildVisibleNodes()` with a no-filter fast path (skipping collapsed subtrees) and single-pass bottom-up DFS memoization (`evaluateTreeFilters` / `evaluateQueryFilter`, precomputing `strings.ToLower(query)` once and counting deduplicated `thresholdHiddenFiles` in the same pass).
  - Updated `docs/software-design.md` and `docs/software-design.ja.md`.
- Migrated TUI **Risk & Author history analysis (`RiskProvider`)** from `go-git` (`*git.Repository` + full-ancestor `From..To` expansion + per-commit `object.DiffTree`) to streaming external `git log --no-merges --no-renames --no-ext-diff --no-textconv --root -z --name-only` using `pkg/gitutil/gitcli.go` (preserving Git >= 1.9.0 compatibility via `--no-use-mailmap`).
  - Eliminates `From..To` full-ancestor expansion, full commit slice buffering, load-path `sync.Mutex`, and a 3rd independent `*git.Repository` handle (leaving only `CommitDiffProvider` lazily opening an independent handle in the TUI).
  - Keeps `NewRiskProvider` lazy (zero startup cost), makes `Close()` non-blocking/idempotent, and wires `RiskLoaderContext` cancellation through `pkg/tui/app.go`, `pkg/tui/summary_modal.go`, `pkg/tui/footer.go`, and `cmd/tui.go` (canceling on `q`/`Ctrl+C`/exit while keeping active risk loads alive across commit drill-down and `c` toggle-off; gracefully disabling Risk/Authors if `git` is absent from `PATH`).
  - Updated `AGENTS.md`, `README.md`, `docs/git-dirstat-spec.md`, `docs/software-design.md`, `docs/software-design.ja.md`, and `docs/tui-risk-guide.md`.
- Migrated TUI on-demand **Blame (`FileBlameProvider`)** and **Commit Log (`FileLogProvider`)** backends from `go-git` to external `git` CLI via a new helper (`pkg/gitutil/gitcli.go`) using stable machine-readable formats (`git blame --porcelain`, `git log -z --format=... --numstat`, `git show -s -z --format=...`, `git cat-file`) with config/environment isolation (`GIT_OPTIONAL_LOCKS=0`, `LC_MESSAGES=C`, `GIT_TERMINAL_PROMPT=0`, `-c core.quotepath=false`, `-c i18n.logOutputEncoding=UTF-8`, `-c log.showSignature=false`).
  - Eliminates `go-git` merge-history blame explosion, full-tree `DiffTree` log scans, `From..To` full-ancestor expansion, and 2 independent `*git.Repository` handles (reducing `.idx` / `offsetHash` / 96 MiB LRU memory duplication in large repositories).
  - Removed load-path `sync.Mutex` serialization in both providers and made `Close()` non-blocking and idempotent.
  - Added end-to-end `context.Context` cancellation (`LoadContext` / `LoadCommitContext` wired via `BlameLoaderContext` / `CommitLoaderContext` / `LogLoaderContext` in `pkg/tui/app.go` and `cmd/tui.go`), terminating superseded or exited `git` subprocesses immediately on cursor moves, mode toggles, commit drill-down entry, `q`, `Ctrl+C`, and exit without polluting session caches with canceled errors.
  - Raised default blame limits from `1 MiB` / `5,000` lines to `4 MiB` / `20,000` lines (`DefaultMaxBlameFileBytes`, `DefaultMaxBlameLines`).
  - Updated `AGENTS.md`, `README.md`, `docs/git-dirstat-spec.md`, `docs/software-design.md`, and `docs/software-design.ja.md` to document the hybrid `go-git` + `git` CLI policy (minimum `git` >= 1.9.0 using `--no-use-mailmap`; >= 2.31.0 recommended for merge-commit stats in Detailed Log).

## [0.11.0] - 2026-12-26

### Added
- Added **whitespace-ignore Diff toggle (`w` key)** and **minor-change threshold filter (`t` key)** in the interactive TUI (`pkg/gitutil/filediff.go`, `pkg/gitutil/commit_diff.go`, `cmd/tui.go`, `pkg/tui/app.go`, `pkg/tui/summary_modal.go`, `pkg/tui/commit_drill.go`).
  - `FileDiffProvider.LoadWithOptions` and `CommitDiffProvider.LoadCommitFilePatchWithOptions` perform pure-Go line-oriented ASCII whitespace normalization (`' '`, `'\t'`, `'\r'`, `'\n'`, `'\v'`, `'\f'`, preserving UTF-8 / full-width spaces) while reconstructing original line text and exact `@@` hunk line numbers (`git diff -w` equivalent; emits `"No non-whitespace changes"` for whitespace-only edits).
  - Pressing `w` in the main Diff view or commit drill-down Diff view toggles ignore-whitespace (`[ignore-ws]` header, `[w] IgnoreWS` / `[w] IgnoreWS:on` footer) with separate session caches (`diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`), stale-response guards, search/Blame line-sync compatibility, and inheritance into drill-down (restored losslessly on exit).
  - Pressing `t` in the Tree pane cycles `Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L` → `Off` without auto-expanding collapsed directories, preserving cursor path when retained, composing AND with `/` path and `S` author filters, displaying hidden file counts in the title (`[>=1%: N hidden]`) and footer (`Min: >=1% (N hidden)`, `[t] Min`), and extending Tree-focus `Esc` to a 3-stage unwind (path filter → author filter → threshold filter).
- Added a fixed-size tabbed **Release Summary Dashboard** modal (`S` key) and interactive **Author filter** in the TUI (`pkg/model/summary.go`, `pkg/model/risk.go`, `pkg/gitutil/risk.go`, `pkg/tui/summary_modal.go`, `pkg/tui/app.go`).
  - `1 Overview` tab computes instant change-status breakdowns (`A`/`M`/`D`/`Binary`), deterministic domain balance (`Code`, `Tests`, `Config/Infra`, `Docs`, `Other/Bin`) with inline bars, `Top Directories` (top 5, grouping root files), and an optional 1-line risk/author summary when history is loaded.
  - `2 Authors` tab shares the existing single-pass `gitutil.RiskProvider` history scan and cache without enabling `riskMode`, listing deduplicated authors (commits, files, fix/revert counts, top 2 directories) in a scrollable view.
  - Pressing `Enter` on an author toggles filtering of the Directory Tree (auto-expanding matching dirs, composable with `/` path filter, indicated by `Directory Tree [Author: <name>]` and footer `Author: <name> ([Esc] Clear)`, cleared via `c` inside the modal or 2-stage `Esc` in the Tree pane).
  - Extracted shared `renderModalTabBar` helper so `?` Help and `S` Summary modals share identical connected box-drawing tabs and remain mutually exclusive (with `S` ignored inside text inputs and commit drill-down).
- Added single-commit drill-down mode (`Enter` on commit lines in `l`/`L` Log, Blame, or Diff with loaded blame) in the interactive TUI (`pkg/model/diff.go`, `pkg/model/tree.go`, `pkg/gitutil/diff.go`, `pkg/gitutil/filediff.go`, `pkg/gitutil/commit_diff.go`, `pkg/aggregator/tree.go`, `cmd/tui.go`, `pkg/tui/commit_drill.go`, `pkg/tui/app.go`, `pkg/tui/styles.go`).
  - Added `model.FileChangeStatus` (`A`/`M`/`D`), `FileDiff.Status`, `TreeNode.Status`, and `TreeNode.IsBinary`, propagated from `DiffCommitsStream`, `DiffWorkingTreeStream`, and `TreeAggregator` (`TreeNode.Status`/`IsBinary` use `omitempty` JSON tags; CLI `-f json` output via `model.Report`/`model.Entry` is unchanged).
  - Added pure-Go `gitutil.CommitDiffProvider` (lazy `*git.Repository` open + `sync.Mutex` + `Close()`, reusing extracted `diffTreesForFile` helper) to load repository-wide changed files and single-file unified diffs against a commit's 1st parent (or an empty tree for root commits), marking merges (`[Merge]`) and capping huge commits at 500 entries (`DefaultMaxCommitDrillFiles`).
  - Displays a dedicated `Commit Drill-down` view with a fully-expanded `Commit Files` tree (`[A]`/`[M]`/`[D]`/`[B]` badges, `j`/`k`, `Space`/`Enter`/`→`/`←`/`h`, `o`/`O`, `s` sort preserving cursor path, `/` live path filter) on the left and commit metadata/full message (on dir/root) or single-commit unified diff (`[`/`]` hunk jump, `/` incremental search + `n`/`N`, scrolling) on the right, with session caching and stale-sequence guards.
  - Exits cleanly via `Backspace` (from either pane) or left-pane `Esc`, restoring the main TUI view state losslessly (`cursor`, `scrollOffset`, `logMode`, `showBlame`, `detailCursor`, `detailSearchQuery`, `filterQuery`, `riskMode`).
- Integrated opt-in asynchronous churn, author count, and risk scoring indicators into the interactive TUI (Phase 1) (`pkg/model/risk.go`, `pkg/model/stats.go`, `pkg/gitutil/risk.go`, `cmd/tui.go`, `pkg/tui/app.go`, `pkg/tui/styles.go`).
  - Defaults to `Off` with zero startup history-walk cost and preserves the original Tree/right-pane layout and 6-field `s` sort cycle; pressing `c` in the Tree pane cycles `Off` → `Badge` (`[!]` / `[~]` + right-pane risk summary and `Top Risk Files`) → `Badge+Churn` (adds `Nc/Na` counts) → `Off`, loading lazily once on first activation and caching results for the session.
  - Uses a dedicated pure-Go `gitutil.RiskProvider` (independent `*git.Repository` handle + `sync.Mutex` + `Close()`) running `object.DiffTree` only (skipping patch generation and merge commits) against an immutable snapshot of changed files (`collectTreeFileChanges`), covering `FromCommit..ToCommit` in commit-diff mode or the last 90 days (capped at 200 non-merge commits) in working-tree mode.
  - Computes transparent per-file risk scores (`LOW` / `MED` / `HIGH`) from unique commit count, normalized unique authors, word-boundary `fix`/`revert` subject classification (preventing double counting on `Revert "fix: ..."`), and diff size; rolls up exact unique commit/author counts and max risk/file counts to ancestor directories.
  - Reserves a 5th right-pane header line while Risk mode is active (`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`), appends `risk` and `commits` to the `s` sort cycle only while active (resetting to `added` when toggled `Off` while preserving cursor path), and handles late `riskLoadedMsg` responses silently if toggled back `Off` while loading.
  - Added a fixed-size tabbed `?` help modal (`1 Keybindings` ⇄ `2 Risk Scoring`, connected box-drawing tabs switched via `Tab`/`Shift+Tab`/`←`/`→`/`h`/`l`/`1`/`2`) summarizing the scoring formula, thresholds, history window, and directory rollup rules, plus the dedicated user guide [docs/tui-risk-guide.md](docs/tui-risk-guide.md).
- Display resolved comparison range and branch/tag annotations in the TUI top header via `gitutil.FormatComparisonRange` and `tui.Options.RangeLabel` (`Working Tree (main)`, `v0.9.0..v0.10.0`, `main...feature`, detached HEAD/SHA shortening, ANSI sanitization, and width-safe truncation) (`pkg/gitutil/resolver.go`, `cmd/tui.go`, `pkg/tui/app.go`, `pkg/tui/styles.go`).
- Added Diff hunk navigation keybindings `]` (next hunk) and `[` (previous hunk) with wrap-around, viewport top alignment, footer hint (`[[/]] Hunk`), and help modal documentation (`pkg/tui/app.go`).

### Changed
- Split the TUI footer into a fixed **2-row layout** (Row 1 status bar + Row 2 priority-fitted keybinding bar with right-pinned `[?] Help  [q] Quit` / `[Ctrl+C] Quit`) across main, commit drill-down, and input views (`pkg/tui/footer.go`, `pkg/tui/styles.go`, `pkg/tui/app.go`, `pkg/tui/commit_drill.go`). Low-priority hints omit whole with a single trailing ellipsis instead of truncating mid-token on narrow terminals; the layout height budget fits `80x24` without shrinking panes.
- Added `ctrl+c` quit handling during main tree `/` filtering to match the `[Ctrl+C] Quit` footer hint, aligned `syncFilterInputWidth()` / `syncDrillFilterInputWidth()` with search input width handling, and aligned `AppModel.adjustScroll()` visible-row calculation with `paneDimensions()` and `drillAdjustScroll()` (also re-clamping on `WindowSizeMsg` resize).
- Keep TUI left/right pane widths fixed on wide terminals (`>=160` cols: left pane `32%` capped at `68` cols, right pane uses remaining width) so `Tab` / `Shift+Tab` / `Esc` focus changes no longer shift pane ratios or trigger viewport reflows, while retaining `60:40` ↔ `30:70` focus-dependent resizing on `80–159` cols (`pkg/tui/app.go`).
- Switching between `Diff` and `Blame` / `Blame+Date` (`b` / `B`) now synchronizes the cursor to the corresponding source line number (preferring exact matches, falling back to nearest line, honoring deleted files, centering viewport context, and deferring across async loads) instead of resetting to line 0 (`pkg/tui/app.go`). Active right-pane search queries still take precedence.
- Synchronized specification and software design documents (`docs/git-dirstat-spec.md`, `docs/software-design.md`) with the current implementation and added the Japanese software design document (`docs/software-design.ja.md`) with cross-links in `docs/software-design.md` and `README.md`.

## [0.10.0] - 2026-12-26

### Changed
- In TUI right-pane focus (`focusDetail`), `/` now starts incremental right-pane search on scrollable views (`Diff`, `Blame`/`Blame+Date`, `Log Oneline`, `Log Detail`) and falls back to the tree path filter when viewing directory `Details / Files` (or when `DiffLoader` is `nil` outside Log mode); `Esc` now clears an active right-pane search first before returning focus to the tree (`pkg/tui/app.go`).
- Swapped TUI `b` and `B` blame keybindings so `b` toggles `Blame+Date` (with `YYYY-MM-DD`) and `B` toggles compact `Blame` (without dates), updated Detail-focus Diff/Blame footers to `[b] Blame+Date  [B] Blame`, and updated Tree-focus and Log-mode footers from `[b] Blame` to `[b/B] Blame` consistently with `[l/L] Log` and `[o/O] All` (`pkg/tui/app.go`).
- **BREAKING**: Removed the `--blame-date` CLI flag (and `model.Config.ShowBlameDate`) from `git-dirstat` (`-i`) and `git-dirstat tui` (`cmd/root.go`, `cmd/tui.go`, `cmd/args.go`, `pkg/model/options.go`).
  - Passing `--blame-date` now fails as an unknown flag with Exit Code `2`.
  - Commit date display in the blame gutter remains available in the TUI via the `b` key (`Blame+Date` mode; `B` toggles compact `Blame` without dates).
- **BREAKING**: Removed the `--exclude-file` alias and unified exclude pattern file loading onto `--exclude-from` across `git-dirstat`, `tui`, and `churn` (`cmd/args.go`, `cmd/churn.go`, `cmd/root.go`, `cmd/tui.go`).
  - Passing `--exclude-file` now fails as an unknown flag with Exit Code `2`.
  - Eliminates the ordering ambiguity when mixing `--exclude-from` and `--exclude-file`.
- **BREAKING**: Changed exclude pattern syntax across `.git-dirstat-ignore`, `--exclude-from`, and `-e` / `--exclude` to `.gitignore`-compatible rules powered by `doublestar/v4` (`pkg/filter/filter.go`, `cmd/args.go`, `cmd/churn.go`, `cmd/root.go`, `cmd/tui.go`).
  - Supports negation (`!`) with per-file last-match-wins evaluation (e.g., `build/` followed by `!build/keep.go`), trailing `/` directory matching (`vendor/`), leading `/` anchoring (`/vendor/` vs `vendor/`), basename matching across directories (`vendor`, `*.log`), `**` patterns (`/**`, `src/**.go`, `**/b/c`, `vendor/**`), and `\#` / `\!` / `\ ` escapes.
  - Disables `doublestar` brace expansion (`{a,b}` is now treated literally).
  - Treats only unescaped `#` at column 0 as a comment line in pattern files (indented `#` is no longer a comment) and strips only unescaped trailing spaces (preserving leading spaces and `\ `).
  - Evaluates file-based patterns (`.git-dirstat-ignore` or `--exclude-from`) before CLI `-e` / `--exclude` flags so CLI negation rules can override file-based exclusions.

### Added
- Added `h` keybinding in TUI right-pane Blame focus (`Blame` / `Blame+Date`) to toggle same-commit background highlighting ON/OFF (`pkg/tui/app.go`).
  - Defaults to ON and persists across file switches, view-mode switches, and `Tab` focus toggles within the TUI session (no CLI flag added).
  - When OFF, suppresses `colorSameCommit` blue background, `sameCommitHashStyle` bold hash emphasis, and `--no-color` `*` markers for matching commit and `(local)` lines while keeping the active line cursor and `Shift+↑/↓` / `K`/`J` block jumping active.
  - Shows `[h] Highlight` / `[h] Highlight:off` in the Blame focus footer (header unchanged) and documents `h` in the `?` help modal.
- Added vim/less-style incremental search in the TUI right pane (`/` to search, `n`/`N` to jump forward/backward with wrap-around, 2-stage `Esc` to clear then unfocus) across `Diff`, `Blame`/`Blame+Date`, `Log Oneline`, and `Log Detail` views (`pkg/tui/app.go`, `pkg/tui/styles.go`).
  - Case-insensitive plain substring matching (rune-based via `unicode.ToLower`) with wrap-aware highlighting across wrapped display rows.
  - Searches diff lines, blame source body plus visible gutter metadata (excluding line numbers and `│`, or body only when narrow), oneline log rows including untruncated subjects, and detailed log text lines (excluding `───` commit separators).
  - Previews the first match at or after the starting cursor while typing; `Enter` confirms (empty clears), `Esc` cancels and restores prior query and cursor, and `Ctrl+C` quits cleanly.
  - Clears query on file/directory switch or exiting Log mode onto `Details / Files`, and preserves query across view-mode switches on the same node (including async loads) and `Tab` focus toggles.
  - Highlights matched substrings with active amber (`214`) vs inactive yellow (`186`) styles in color mode, suppresses inline ANSI styling under `--no-color`, and prioritizes `/<query> [current/total]  |  [n/N] Match  [Esc] Clear` in the right-pane footer.
- Automatically load `.git-dirstat-ignore` from the repository root directory across `git-dirstat` (including `--tree` and `-i`), `tui`, and `churn` when `--exclude-from` is not explicitly specified (`cmd/args.go`, `cmd/root.go`, `cmd/tui.go`, `cmd/churn.go`).
  - Only the repository root `.git-dirstat-ignore` is loaded; files in subdirectories are ignored.
  - Explicit `--exclude-from` takes precedence over `.git-dirstat-ignore` (when specified, `.git-dirstat-ignore` is not loaded).
  - Merges patterns with `-e` / `--exclude`, silently ignores missing files (including dangling symlinks), and returns Exit Code `2` if the file is unreadable or is a directory.

## [0.9.0] - 2026-12-25

### Added
- Added pure-Go commit log views (`l` for one-line log, `L` for detailed log) in the TUI right pane for root, directory, and file nodes (`pkg/gitutil/log.go`, `pkg/model/diff.go`, `pkg/tui`, `cmd/tui.go`).
  - Uses an independent `*git.Repository` handle with its own `sync.Mutex` (`FileLogProvider` with `Load`, `RangeLabel`, and `Close`) ordered by committer time, returning history from `HEAD` in working-tree mode or restricting to `FromCommit..ToCommit` (excluding `FromCommit` and its ancestors via commit-graph reachability, shown as `[from..to]` in the header) in commit-diff mode, including merge commits, excluding uncommitted `(local)` changes, and capped at 100 commits with a truncation notice.
  - One-line log displays `<shortHash> <YYYY-MM-DD> <author> <subject>` (1 commit per row, truncated with `…`), reusing cached detail entries and supporting the `Space`-toggled bottom commit detail panel in right-pane focus (including on directories and when diff/blame loaders are unset).
  - Detailed log displays full hash, timestamp, author/email, commit-wide change stats (`N file(s) changed, +A / -D`), and wrapped full commit message separated by horizontal rules (`Space` disabled).
  - Symmetric `l` / `L` toggles work in both panes without moving focus, persist across tree navigation, and always return to normal view (`Diff`/`Files`) on toggle-off; `b`/`B` leave log mode unchanged when a directory is selected.

### Changed
- Reassigned `l` in the TUI tree pane from directory expand/collapse to one-line commit log view (`Enter`, `Space`, and `→` remain for directory expansion/collapse).

## [0.8.0] - 2026-12-25

### Added
- Added pure-Go full-file blame view, logical line cursor, and commit detail panel in the TUI right pane (`pkg/gitutil/blame.go`, `pkg/model/diff.go`, `pkg/tui`, `cmd/tui.go`, `cmd/root.go`, `cmd/args.go`):
  - Uses `go-git`'s `git.Blame` via an independent repository handle and dedicated mutex (`FileBlameProvider` with `Load`, `LoadCommit`, and `Close`) so blame and commit lookups run asynchronously without blocking diff preview or introducing `ObjectStorage` data races.
  - Pressing `b` (default OFF, Tree or Diff focus) switches the right pane from unified diff to the **full source file** with dynamic line numbers and blame gutter (`hash author line │ `). Working-tree mode displays the actual disk file aligned against `HEAD` blame, marking uncommitted added/modified lines with `(local)` and subtle green text (deleted files fall back to `HEAD` with `[deleted]`); commit-diff mode displays the target commit (falling back to the base commit with `[deleted]`). In Blame view, lines sharing the active line's commit ID (or `(local)` group) are highlighted across full row width with a muted blue background (`colorSameCommit`) and bright bold hash (or `*` marker under `--no-color`), and `Shift+↑`/`K` and `Shift+↓`/`J` jump between matching contiguous block starts (wrapping around).
  - Added optional commit date display (`YYYY-MM-DD`) via `--blame-date` (on `git-dirstat tui` and `git-dirstat -i`, opening directly in `Blame+Date` mode) and symmetric `b` (`Blame` toggle) / `B` (`Blame+Date` toggle) keybindings.
  - Added a logical line cursor (initial position line 0) in the right pane for both Diff and Blame modes (`↑`/`↓`/`j`/`k`, `u`/`d`/`PgUp`/`PgDn`, `g`/`G`), rendering the active line in bold with the left-pane selection background highlight (`colorSelected` full-row width, or a `>` marker under `--no-color`). Resets to line 0 on file switch or `Diff ⇄ Blame/Blame+Date` transitions (preserves cursor on `Blame ⇄ Blame+Date`).
  - Pressing `Space` in the right pane toggles a bottom commit detail panel (up to 14 rows) showing short hash, author, date, and commit message (auto-following the cursor, working on demand even in Diff mode, and showing subtle notices on `(local)` or non-commit lines). Resets closed on file switch.
  - Includes binary detection, empty-file handling, size/line limits (1 MiB / 5,000 lines), stale-response sequence protection, display-width-aware wrapping with aligned continuation gutters, narrow-pane auto-omission (`[narrow]`), ANSI/newline sanitization, and full `--no-color` support.

## [0.7.2] - 2026-12-24

### Changed
- Documented `-W` / `--workers` (including `>= 0` validation and exit code `2` on `--workers < 0`) in `docs/git-dirstat-spec.md` (§4, §7, §9.2) and `README.md`, and marked known issues 2.3–2.5 as resolved in `docs/known-issues.md`.

### Fixed
- Fixed a data race in `DiffWorkingTreeStream` (`pkg/gitutil/diff.go`) under parallel execution (`-W 0` / `-W > 1`) by resolving `headTree.File(normPath)` on the producer goroutine before spawning `errgroup` workers, avoiding unsynchronized concurrent mutation of `go-git`'s `(*Tree).FindEntry` cache map.
- Rejected negative `--workers` (`-W`) values with exit code `2` input error (`workers must be non-negative, got <N>`) in `ParseAndValidate` (`cmd/args.go`), matching the `(1 = serial, 0 = auto)` help text and existing non-negative flag conventions.

## [0.7.1] - 2026-12-24

### Added
- Added `-W` / `--workers` flag to `git-dirstat tui` (`cmd/tui.go`) matching the root command (default `1` for serial execution, `0` for auto-scaling to CPU cores).

### Fixed
- Fixed `git-dirstat tui` failing with `Error: invalid format flag: flag accessed but not defined: format` by guarding optional `--format` and `--workers` flag lookups in `ParseAndValidate` (`cmd/args.go`) and defaulting `format` to `table` and `workers` to `1` when omitted from a subcommand.
- Propagated invalid `--workers` flag errors instead of silently ignoring them in `ParseAndValidate` (`cmd/args.go`).
- Prevented commands without a `--workers` flag (such as `git-dirstat tui` prior to adding `-W`/`--workers`) from silently defaulting `workers` to `0` (auto-parallel mode) instead of `1` (serial).

## [0.7.0] - 2026-12-24

### Added
- Resolved `--version` automatically from Go build info (`runtime/debug.ReadBuildInfo()`) when `-ldflags` is not provided (`cmd/root.go`), displaying the installed module version for `go install github.com/sakurahilljp/git-dirstat@latest` / `@vX.Y.Z`, pseudo-version for local VCS builds on Go 1.24+, and `v0.0.0+<short-sha>[-dirty]` as a VCS fallback when `Main.Version` is `(devel)` or empty.
- Documented `go install` installation instructions in `README.md`.

### Changed
- Upgraded `github.com/go-git/go-git/v5` from `v5.19.2` to `v5.19.5` (includes packfile delta fixes, `commondir` close leak fix, `go-billy/v5 v5.9.2`, `pjbgf/sha1cd v0.8.0`, `golang.org/x/sys v0.50.0`, `golang.org/x/text v0.44.0`, and security dependency updates for `golang.org/x/crypto v0.60.0` and `golang.org/x/net v0.64.0`).
- Updated Go requirement documentation in `README.md`, `AGENTS.md`, and `docs/git-dirstat-spec.md` to `Go 1.26` to match `go.mod` (`go 1.26.0`, required by `go-git/v5 >= v5.19.3`).
- Tidied `go.mod` dependencies (`golang.org/x/sync` upgraded `v0.23.0` → `v0.25.0` and promoted to direct; `github.com/muesli/termenv v0.16.0` promoted from indirect to direct; removed unused `github.com/klauspost/cpuid/v2`).

## [0.6.0] - 2026-12-23

### Added
- Added on-demand colored unified diff preview in the interactive TUI right pane (`pkg/gitutil/filediff.go`, `pkg/tui`, `cmd/tui.go`):
  - Automatically loads single-file unified diffs asynchronously via `go-git` when selecting a file, with caching and sequence-based stale-response protection.
  - Added binary detection, per-file size limit (2 MiB), max diff line truncation (2,000 lines), and working-tree path traversal guard.
  - Added `Tab` focus toggle switching pane ratios between `60:40` (Tree focused) and `30:70` (Diff focused).
  - Added `bubbles/viewport` scrolling in the Diff pane (`j`/`k`/`↑`/`↓`, `u`/`d`, `PgUp`/`PgDn`, `g`/`G`, `Esc`/`Tab`) with display-width-aware line wrapping before styling.
  - Wired `--no-color` support throughout the TUI to suppress ANSI escape codes when requested.
  - Preserved fallback display (`File diff: +X / -Y`) when `DiffLoader` is not provided.

## [0.5.0] - 2026-09-29

### Added
- Added Worker Pool concurrent patch calculation (`--workers` / `-W`):
  - Parallelized Myers diff patch generation across multiple goroutines in `gitutil.DiffCommitsStream`, `gitutil.DiffWorkingTreeStream`, and `gitutil.WalkCommitHistoryStream` (`churn`).
  - Added `-W` / `--workers` flag: defaults to `1` (serial execution to preserve conservative legacy behavior), accepts `0` for auto-scaling to available logical CPU cores (`runtime.GOMAXPROCS(0)`), or custom worker count.
  - Robust concurrency lifecycle: uses `golang.org/x/sync/errgroup` with cancellable context propagation to prevent worker deadlocks on consumer errors and cleanly join goroutines.

## [0.4.0] - 2026-09-28

### Added
- Added hierarchical Tree View (`--tree` / `-f tree`) rendering directory changes in an indented tree structure with clean Unicode branch lines (`├── `, `└── `, `│   `), integrated with `--stat`, `--percent`, `--graph`, and `--depth`.
- Added interactive terminal UI browser (`-i` / `--interactive` / `tui` subcommand) powered by `bubbletea` and `lipgloss`:
  - 2-pane layout displaying interactive directory tree navigation on the left and direct modified file diffs on the right.
  - Interactive controls: `↑`/`↓`/`j`/`k` navigation, `Space`/`Enter` expand/collapse, `o`/`O` expand/collapse all, `s` cycle sort fields, `p` toggle percent, `g` toggle graph, `/` live path filtering, `?` help modal overlay, and `q` quit.
  - Graceful fallback and error reporting in non-terminal / pipe environments.
- Added `pkg/model/tree.go` defining `TreeNode` and `TreeReport`.
- Added `pkg/aggregator/tree.go` implementing `TreeAggregator` for hierarchical Trie construction, bottom-up roll-up calculations, and sorting.
- Added `pkg/formatter/tree.go` implementing `TreeFormatter` for formatted CLI tree rendering.
- Added `pkg/tui` package containing Elm-architecture Bubbletea application model, styles, and headless test suite.

## [0.3.0] - 2026-09-28

### Changed
- Refactored git diff processing from buffered slices to a streaming pipeline (`DiffCommitsStream`, `DiffWorkingTreeStream`, and `StreamAggregator`), drastically reducing peak memory footprint by 80–95% on large repositories.
- Switched working tree line counting to chunked 32KB buffer reading (`countLinesFromReader`), eliminating full-file string allocations in memory.
- Optimized binary file comparison using streaming chunk readers.
- Consolidated exclusion and target boundary filtering into `pkg/filter/PathFilter` to eliminate duplicate logic.

### Added
- Added `churn` sub-command (with alias `hotspot`) for historical code churn and hotspot analysis across commit histories.
  - Supports `--since`, `--until`, `-n` / `--max-count`, `--no-merges` (default true), `--first-parent`, and `--fast` (speedy commit frequency count skipping patch computation).
  - Metrics tracked per directory: `Commits`, `Files`, `Added`, `Deleted`, `Churn` (added+deleted), and `Percent`.
  - Supports sorting by `commits` (default), `churn`, `files`, `added`, `deleted`, `path`, or `percent`, with `--top N` truncation.
  - Full output format support: `table` (with `--graph`), `markdown`, `json`, `csv`, and `tsv`.
  - Comprehensive user guide added in `docs/hotspot-analysis-guide.md`.
- Added `--format markdown` (alias: `-f md`) output format supporting GitHub Flavored Markdown (GFM) tables with code span path protection and bold totals.
- Added `--percent` CLI flag to display directory modification ratio (percentage of total added + deleted lines).
- Added `--graph` CLI flag to display proportional inline change bar graph (`+` for additions in green, `-` for deletions in red).
- Added `--stat` CLI flag as an ergonomic shortcut to enable both `--percent` and `--graph` simultaneously.
- Supported `--sort percent` to sort entries by modification percentage / line churn.
- Added `Percent float64` field to `model.Entry`, automatically serialized to JSON output and optionally to CSV/TSV (`--percent`).
- Added `--exclude-from` and `--exclude-file` CLI flags allowing users to load exclusion glob patterns from external files (e.g., `.gitignore`, `.dirstatignore`), with support for multi-value flags, blank line skipping, and `#` comments.
- Added `pkg/filter.LoadPatternsFromFile` helper for line-by-line file pattern parsing.
- New `pkg/filter` package providing early pre-filtering for target boundaries and `doublestar` glob exclusions, skipping expensive Myers diff computations for out-of-scope files.
- Comprehensive architectural documentation for memory optimization in `docs/memory-optimization-architecture.md`.
- Expanded test coverage for streaming diff extraction, active working tree states, and binary file detection.
- Documented complete external CLI specifications in `README.md`, including revision syntax, range resolution, deterministic tie-breaking, zero-diff behaviors, and detailed exit code conditions.

### Fixed
- Synchronized `README.md` output examples (Table, JSON, CSV) with `git-dirstat-spec.md` and actual CLI formatting schemas.
- Updated end-to-end execution sequence diagram in `docs/software-design.md` to accurately reflect the streaming pipeline.

## [0.2.0] - 2026-09-10

### Fixed
- Fixed repository discovery and reference resolution failure in directories created via `git worktree` by enabling `EnableDotGitCommonDir` in `go-git`.

### Added
- Comprehensive boundary and error condition unit tests for CLI argument and range parsing.
- Subagent definition files for `code-reviewer` and `test-specialist`.
- Formal operational guardrails and guidelines in `AGENTS.md`.

## [0.1.0] - 2026-09-10

### Added
- Initial release of `git-dirstat` CLI tool.
- Pure Go Git diff aggregation engine using `go-git` without external Git binary dependencies.
- Git revision and range resolution:
  - Working tree diff against HEAD (0 arguments, staged + unstaged changes).
  - Single commit comparison against HEAD commit (`<commit>`).
  - Two-dot commit range (`<commit1>..<commit2>`).
  - Three-dot merge-base commit range (`<commit1>...<commit2>`).
  - Two explicit commits (`<commit1> <commit2>`).
  - Target subdirectory filtering via `--target <path>` or positional `-- <path>`.
- Aggregation and filtering pipeline:
  - Directory depth aggregation via `--depth` (minimum 1).
  - Glob pattern exclusions via `--exclude` (using `bmatcuk/doublestar/v4`).
  - Boundary filtering and path normalization.
  - Root directory files grouping (`(root files)` / `<target>/ (root files)`).
  - Deterministic sorting by `path`, `files`, `insertions`, `deletions`, `net` (signed), or `total` (default: `total`), with `--reverse` support.
- Output formatters:
  - Table formatter with column alignment, thousand separators, and ANSI color highlighting (with automatic TTY detection and `--no-color` flag).
  - JSON formatter (`--format json`) with structured schema.
  - CSV (`--format csv`) and TSV (`--format tsv`) formatters.
- Quality assurance and build:
  - Comprehensive unit tests for CLI args, aggregator, formatters, and git utilities.
  - End-to-End (E2E) integration test suite verifying mock Git repositories.
  - Multi-platform cross-compilation Makefile (`darwin`, `linux`, `windows` for `amd64` and `arm64`).
- Documentation:
  - Tool specification (`docs/git-dirstat-spec.md`).
  - Architecture and software design document (`docs/software-design.md`).
  - Code review report (`docs/code-review-report.md`).
- Project License:
  - MIT License (`LICENSE`).
