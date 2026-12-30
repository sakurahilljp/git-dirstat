# Release Notes

User-facing release notes for **git-dirstat**, written from the perspective of CLI and TUI users (newest version first).

- **Language**: English | [日本語](RELEASE_NOTES.ja.md)
- For Go API changes, internal architecture details, and versions prior to `v0.12.0`, see [CHANGELOG.md](CHANGELOG.md).

---

## v0.13.1 (2026-12-31)

A maintenance patch release focused on internal code quality, consistent CLI flag error handling, and expanded test coverage. No breaking changes or workflow changes are included.

### Improvements
- **Hardened CLI flag error classification**: Invalid flag syntax and parsing errors across the root, `churn`, and `tui` commands are now classified directly by the command parser rather than by matching error-message text, preserving exit code `2` without relying on fragile string matching.
- **Internal cleanup & test coverage**: Deduplicated shared CLI flag/target-path parsing across commands, simplified commit-range parsing helpers, replaced ellipsis-suffix truncation inference in Detailed Log rendering with an explicit flag, and expanded unit tests across CLI, Git range parsing, and TUI log formatting.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0131---2026-12-31).

---

## v0.13.0 (2026-12-30)

A stability, accuracy, and polish release addressing pre-release code audit findings across the CLI, core engine, and interactive TUI, plus full documentation alignment.

### Improvements & Fixes (TUI)
- **Scrollable, terminal-bounded Help modal (`?`)**: Fits cleanly inside `80×24` and `100×30` terminals with vertical scrolling (`j`/`k`/`↑`/`↓`/`u`/`d`/`PgUp`/`PgDn`/`g`/`G`, reset on `?`, `Esc`, or tab switch) and a compact unframed layout on tiny terminals (`< 21×13`).
- **Dynamic column widths in Summary modal (`S`)**: `1 Overview` (`Domain Balance` and `Top Directories`) now adapts `Files`, `Added`, `Deleted`, and `Percent` widths to large counts without truncation, shrinking the inline bar only when needed.
- **Expanded scrolling in Summary `2 Authors` tab**: Supports half-page (`u`/`d`/`Ctrl+u`/`Ctrl+d`), full-page (`PgUp`/`PgDn`), and top/bottom (`g`/`G`/`Home`/`End`) movement scaled to the actual visible author rows.
- **Safer terminal rendering & scroll handling**: Hardens ANSI/control-character sanitization across Diff, Blame, and Commit Drill-down error/message paths; prevents blank Directory Tree panes after filtering or terminal height growth; keeps Blame scroll position when switching away from an in-flight Diff load; preserves the selected item path on `s` sort; and clamps 1-pane widths and viewport offsets cleanly on resize.
- **Consistent status bars and footer hints**: Retains `IgnoreWS: on` / `Highlight: off` during right-pane search (main and commit drill-down), and displays `IgnoreWS: on` and `[w] IgnoreWS` on file rows in Tree / `Commit Files` footers when toggleable.

### Improvements & Fixes (CLI & Core)
- **Accurate Risk & Log results**: Zero-line changed files (binary, empty added/deleted, mode-only) are no longer dropped from Risk mode (`c`) or `2 Authors` rollups; Detailed Log and Commit List stats now isolate user Git diff/submodule configs.
- **Single-read `--exclude-from` support for `git-dirstat -i`**: Validates arguments once so process substitution (e.g., `--exclude-from <(printf 'vendor/\n')`) works reliably.
- **Cleaner formatting & error handling**: Empty `churn` reports show `0.0%` instead of `100.0%` (binary-only commits keep `100.0%`); Markdown tables escape `|` and strip backticks in paths; table formatters propagate write errors and align non-ASCII directory names by rune count; malformed flag syntax (`---bad`) and mixed ranges (`a..b...c`) exit with code `2`; overflowing relative `--since`/`--until` dates fail validation cleanly; bare repositories skip `.git-dirstat-ignore`; ignore files support lines up to 1 MiB; and non-empty-repo `HEAD` resolution errors are distinguished from empty repositories.
- **Documentation**: Added user-facing [RELEASE_NOTES.md](RELEASE_NOTES.md) / [RELEASE_NOTES.ja.md](RELEASE_NOTES.ja.md) and synchronized `README.md`, specifications, design docs, and user guides with the current implementation.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0130---2026-12-30).

---

## v0.12.7 (2026-12-28)

TUI Commit List mode (`C`) can now browse beyond the initial 100 commits on demand.

### New Features
- **Pagination and load-all in Commit List mode (`C`)**: Initial loading remains at 100 commits for responsiveness. When more commits are available, press `+` to load the next 100 commits or `a` to load all remaining commits from either pane.
  - Shows inline loading, error, and retry status (`[+] Retry`) as well as hints when a filter matches zero loaded commits.
  - Deduplicates appended commits while preserving your cursor position, active filters, and the `L` root log cache.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0127---2026-12-28).

---

## v0.12.6 (2026-12-28)

Added-line attention keyword highlighting and tree-wide scanning make risky spots such as leftover `TODO` or `FIXME` comments easier to spot during review.

### New Features
- **Added-line signal highlighting in TUI Diff views**: Automatically highlights attention keywords inside added (`+`) lines in both the main Diff and commit drill-down Diff views (case-sensitive, whole-word matching; active search highlights take priority):
  - **High** (bold white on red background): `FIXME`, `HACK`, `XXX`, `BUG`, `TEMP`, `panic(`
  - **Warn** (bold white on amber background): `TODO`
- **Signal summary and navigation**: Displays signal counts in the right-pane `Diff:` header (`Signals: ...`), and lets you jump between signal lines with `{` / `}`.
- **Tree-wide signal scan (`!`)**: Press `!` to cycle `Off` → `Badge` (`[!N]` / `[?N]`) → `Only` (filter the tree to files containing signals; `Esc` unwinds `Only` back to `Badge`). Respects `-w` and exclude rules.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0126---2026-12-28).

---

## v0.12.5 (2026-12-28)

A major usability release adding whitespace-ignore and threshold filter flags to the CLI, Commit List browsing (`C`) and unified change-status badges to the TUI, and raising the required `git` version to `2.0.0`.

### Highlights
- **Ignore whitespace in CLI (`-w` / `--ignore-all-space`)**: Available on the root command (including `--tree` and `-i`), `tui`, and `churn`—omitting whitespace-only and CRLF-only changes so reports focus on substantive edits (blank-line-only changes and binary files remain included; `churn --fast -w` also skips whitespace-only edits).
  ```bash
  git-dirstat -w
  git-dirstat churn -w
  git-dirstat tui -w
  ```
  In `tui`, `-w` starts the right-pane Diff view in ignore-whitespace mode (pressing `w` inside the TUI continues to toggle only the right-pane Diff view).
- **Threshold filters in CLI (`--min-percent` / `--min-lines`)**: Hide minor changes across root (flat and `--tree`) and `churn` reports.
  ```bash
  git-dirstat --tree --min-percent 5
  git-dirstat churn --min-lines 20 --top 10
  ```
  - Combining both flags applies AND semantics. Valid ranges are `0`–`100` for `--min-percent` and `>= 0` for `--min-lines`; invalid values exit with code `2`.
  - Filtering runs after aggregation, so `TOTAL` and `Percent` still reflect the full unfiltered diff.
  - `--tree` hides files below the threshold and prunes empty non-root directories; `churn` filters before `--top` (evaluating `--min-percent` against commit rate when `--sort commits`, or churn share otherwise). Zero-line binary files are excluded when line/churn thresholds apply (kept in `churn --sort commits --min-percent` if their commit rate qualifies). The interactive `tui` keeps its built-in `t` presets.

### New Features
- **TUI Commit List mode (`C`)**: Toggle the left pane between `Directory Tree` and the comparison range's `Commit List`:
  - Shows `[merge]` badges, `m` to filter merges only, `/` for case-insensitive filtering, and 3-step `Esc` unwinding (`filter` → `merge-only` → `Tree`).
  - Previews commit metadata and changed files in the right pane; press `Enter` from either pane to open commit drill-down.
- **Unified `[A]` / `[M]` / `[D]` / `[B]` status badges**: Displayed consistently across the main `Directory Tree`, right-pane `Diff:` header, `Details / Files`, and Risk directory / `Top Risk Files` rows so added, modified, deleted, and binary files are clear at a glance.

### Breaking / Requirements
- **Minimum `git` CLI version raised to `>= 2.0.0`** (previously `>= 1.9.0`). `git >= 2.31.0` remains recommended for single-pass merge-commit stats in Detailed Log and `churn`.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0125---2026-12-28).

---

## v0.12.4 (2026-12-28)

You can now adjust the left/right pane split interactively in wide TUI sessions.

### New Features
- **Interactive pane width adjustment (`<` / `>` / `=`)**: In 2-pane mode (terminal width `>= 80` cols) across both main and commit drill-down views:
  - Press `<` / `>` to narrow or widen the left pane by `4` columns (clamped to min `20` left / `10` right, preserving your offset across narrow resizes).
  - Press `=` to reset to the default width.
  - Non-zero adjustments appear as `Width: ±N` in the status bar, with `[</>] Width` in the footer hints.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0124---2026-12-28).

---

## v0.12.3 (2026-12-27)

Polished TUI color consistency, cursor highlighting, and display safety across all views.

### Improvements & Fixes
- **Consistent `Added` / `Deleted` / `Net` coloring**: Colorized previously plain stats across `Details / Files`, directory/file summary `Net` lines, Risk rows, top header bar, Commit Drill-down, and the Release Summary Dashboard (`S`) `1 Overview` tab. Fixed deleted-only entries (`+0/-N`) staying uncolored and `-0` appearing red on added-only entries.
- **Selection highlight & truncation fixes**: Kept the active cursor background intact across badges and diff stats, and preserved styling on trailing `…` ellipsis characters when truncating lines.
- **Terminal safety**: Sanitized displayed paths and node names to strip ANSI/OSC escape sequences and control characters.

For implementation details and internal refactoring notes, see [CHANGELOG.md](CHANGELOG.md#0123---2026-12-27).

---

## v0.12.2 (2026-12-27)

Improved readability of the Release Summary Dashboard (`S`) on standard terminal sizes.

### Improvements & Fixes
- **Two-line Overview header**: Split the `S` Overview header into `Range:` and `Target: ... | Files: ...` lines, truncating `Target` first on narrow screens so comparison ranges and totals stay visible.
- **Slightly taller modal body**: Raised the body height cap from 23 to 24 rows so the full Overview renders without compaction on taller terminals (`>= 36` rows), and the `Authors` tab shows one extra row.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0122---2026-12-27).

---

## v0.12.1 (2026-12-27)

Changed the TUI quit key to prevent accidental exits while navigating.

### Breaking / Interaction Change
- **Quit key changed from `q` to `Q` (`Shift+q`)**: Lowercase `q` no longer exits the TUI in non-input modes. `Ctrl+C` remains available everywhere, and typing `q` / `Q` inside filter or search inputs inserts the character as expected.

For implementation details, see [CHANGELOG.md](CHANGELOG.md#0121---2026-12-27).

---

## v0.12.0 (2026-12-27)

A milestone architecture release migrating **git-dirstat** completely off `go-git` to the native `git` CLI engine, delivering a smaller binary, faster startup, immediate `Ctrl+C` cancellation, and smoother TUI responsiveness.

### Highlights
- **Pure `git` CLI engine (zero `go-git`, zero CGO)**: Compact static binary (~`5.1 MB`), resolving earlier `go-git v5` compatibility issues with `git worktree`, `relativeworktrees`, bare hubs, and `loose-*.pack` files.
- **Faster startup & lower overhead**: Eliminated redundant repository discovery calls (working-tree TUI startup dropped from 14 → 5 `git` invocations; bare repos: 2) and added safe `-t <target>` pathspec pushdown.
- **Instant cancellation (`Ctrl+C` / `SIGTERM`)**: Running `git` subprocesses terminate immediately on interruption and exit with code `130` (empty `stderr`).
- **Smoother TUI**: Virtualized right-pane rendering and memoized tree filtering eliminate sluggishness on cursor moves and large diffs.
- **Larger Blame limits**: Raised default full-file Blame limits from `1 MiB` / `5,000` lines to **`4 MiB` / `20,000` lines**.

### Breaking Changes & Behavior Notes
- **Removed `-W` / `--workers` CLI flag**: Concurrency is now handled natively by the `git` CLI streaming engine. Passing `-W` or `--workers` exits with code `2` (unknown flag).
- **External `git` CLI required**: Requires `git` in `PATH` (`>= 1.9.0` at `v0.12.0`; raised to `>= 2.0.0` in `v0.12.5`; `>= 2.31.0` recommended).
- **`churn` date filtering & commit ordering**: `--since` / `--until` filtering and commit order now follow native `git log` committer-time semantics instead of author time.

For Go API breaking changes and complete migration details, see [CHANGELOG.md](CHANGELOG.md#0120---2026-12-27).
