# git-dirstat

A fast, lightweight CLI tool written in Go that analyzes and aggregates Git diffs (insertions, deletions, net line changes, and modified file counts) grouped by directory.

Powered by the native `git` CLI (`>= 2.0.0` required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`) with zero CGO dependencies and zero `go-git` dependency, `git-dirstat` ships as a compact static binary (~5.5 MB) with full `git worktree`, bare-hub, and `git maintenance` compatibility. All diff extraction, aggregation, churn, commit drill-down, Blame, Commit Log, Commit List, Risk/Author history, and Added-line Signal scanning operations stream stable machine-readable outputs (`symbolic-ref`, `--porcelain`, `-z --format=...`, `--raw`, `--numstat`, `--name-only`, `-p -U0`, `merge-base`, `show-ref --tags -d`) with strict config/environment isolation and `context.Context` cancellation for high speed, low memory footprint, and immediate responsiveness on large repositories.

---

## Features

- **Native `git` CLI Streaming Engine**: All repository discovery, diff extraction, aggregation, churn, commit drill-down, Blame, Commit Log, and Risk/Author history operations stream stable machine-readable `git` CLI output with explicit config/environment isolation and `exec.CommandContext` cancellation—no `go-git` dependency, zero CGO, and full compatibility with modern Git features (`git maintenance`, `relativeworktrees`, bare hubs).
- **Git Worktree Support**: Full compatibility with `git worktree` environments via automatic pointer and `commondir` reference resolution.
- **Rich Revision & Range Support**:
  - Uncommitted working tree diff against `HEAD` (staged + unstaged modifications).
  - Single commit or branch against `HEAD` (`<commit>`).
  - Two-dot commit range (`<commit1>..<commit2>`).
  - Three-dot merge-base range (`<commit1>...<commit2>`).
  - Two explicit commits (`<commit1> <commit2>`).
- **Flexible Scoping & Aggregation**:
  - Hierarchical directory depth control (`--depth` / `-d`).
  - Scoped subdirectories (`--target` / `-t` or `-- <target-path>`).
  - File/directory exclusions using `.gitignore`-compatible patterns (`--exclude` / `-e`), external pattern files (`--exclude-from`), or an automatic `.git-dirstat-ignore` file at the repository root.
  - Direct root file grouping (`(root files)` / `<target>/ (root files)`).
- **Multiple Output Formats**:
  - **Table**: Formatted ANSI-colored CLI table with automatic TTY detection.
  - **Tree View (`--tree` / `-f tree`)**: Indented hierarchical directory tree with clean Unicode branch lines.
  - **Markdown (`-f markdown`)**: GFM table format ready for GitHub PR comments and summaries.
  - **JSON**: Machine-readable JSON output with detailed per-directory statistics.
  - **CSV / TSV**: Delimited plain text for spreadsheet analysis and CI/CD pipelines.
- **Interactive TUI Browser (`-i` / `tui`)**: Interactive terminal UI (powered by `bubbletea` & `lipgloss`) for expanding/collapsing directories, dynamic sorting, live filtering, and file details inspection.
- **Flexible Sorting**: Sort results by `added` (default), `deleted`, `net`, `files`, `percent`, or `path`, with reverse order support (`--reverse` / `-r`).
- **Hotspot & Code Churn Analysis (`churn` / `hotspot`)**: Walk commit history to detect frequently modified directories, cumulative code churn, and refactoring hotspots ([User Guide](docs/hotspot-analysis-guide.md)).
- **Binary File Support**: Modified binary files (e.g. images, archives, compiled binaries) are counted in `Files` (`+1`), with line counts set to zero (`Added: 0`, `Deleted: 0`, `Net: 0`).


---

## Installation

### Prerequisites
- Go 1.26 or later
- External `git` CLI >= 2.0.0 in `PATH` (required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`)

### Using `go install`

Install the latest released version directly with Go:

```bash
go install github.com/sakurahilljp/git-dirstat@latest
```

To install a specific version tag:

```bash
go install github.com/sakurahilljp/git-dirstat@vX.Y.Z
```

Ensure `$(go env GOPATH)/bin` (or `$GOBIN` if configured) is in your `PATH`.

> **Note:** On `v0.6.0` and earlier releases, `git-dirstat --version` prints `v0.0.0` when installed via `go install`. Automatic version detection from Go build info takes effect starting with `v0.7.0`.

### From Source

Clone the repository and build using the provided `Makefile`:

```bash
git clone https://github.com/sakurahilljp/git-dirstat.git
cd git-dirstat
make build
```

The compiled binary will be placed at `./dist/git-dirstat`. You can move it to any directory in your `PATH`:

```bash
sudo install -m 755 dist/git-dirstat /usr/local/bin/git-dirstat
```

### Cross-Compilation

To build binaries for all supported platforms (Linux and macOS for `amd64` and `arm64`, and Windows for `amd64`):

```bash
make build-all
```

The output binaries will be created under the `dist/` directory.

---

## Usage

```bash
git-dirstat [OPTIONS] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>] [-- <target-path>]
```

or via the flag syntax:

```bash
git-dirstat [OPTIONS] [-t <target-path>] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>]
```

### Argument Resolution & Revision Syntax

- **Supported Revisions**: Branch names (`main`), tag names (`v1.0.0`), full SHA hashes, short SHA hashes ($\ge 7$ chars), and relative revisions (`HEAD~1`, `HEAD~3`).
- **Commit Range Resolution**:
  - **Zero arguments**: Compares current `HEAD` against the working tree (combining staged and unstaged modifications; untracked files excluded).
  - **One commit argument (`<commit>`)**: Compares `<commit>` against current `HEAD`.
  - **Two-dot range (`<commit1>..<commit2>`)**: Compares `<commit1>` against `<commit2>`. If either side is omitted (e.g. `..feature` or `main..`), the missing side automatically defaults to `HEAD`.
  - **Three-dot range (`<commit1>...<commit2>`)**: Compares the **merge base** (common ancestor) of `<commit1>` and `<commit2>` against `<commit2>`. If either side is omitted, the missing side defaults to `HEAD`.
  - **Two arguments (`<commit1> <commit2>`)**: Compares `<commit1>` against `<commit2>`.
- **Syntax Restrictions**:
  - Combining range notation (`..` or `...`) with additional commit arguments is prohibited (Exit Code 2).
  - Specifying both `-t / --target` and `-- <target-path>` simultaneously is prohibited (Exit Code 2).

### Examples

#### 1. Analyze Uncommitted Changes in Working Tree
Inspect all staged and unstaged modifications against the current `HEAD`:
```bash
git-dirstat
```

#### 2. Compare a Branch or Commit with HEAD
```bash
git-dirstat main
```

#### 3. Compare Commit Ranges
Two-dot range:
```bash
git-dirstat v1.0.0..v1.1.0
```

Three-dot range (compares changes from the merge base of `main` and `feature` to `feature`):
```bash
git-dirstat main...feature
```

Compare two arbitrary commits:
```bash
git-dirstat a1b2c3d e4f5g6h
```

#### 4. Scope to a Subdirectory
You can filter changes to a target directory using `--target` or `-- <target-path>`:
```bash
git-dirstat --target pkg/
# or equivalently:
git-dirstat -- pkg/
```

#### 5. Adjust Directory Depth
Aggregate changes at depth 2 (e.g. `pkg/aggregator/` instead of `pkg/`):
```bash
git-dirstat -d 2
```

#### 6. Exclude Patterns
Exclude test files, generated documentation, or vendor folders using `.gitignore`-compatible patterns (supporting `/`, trailing `/`, `**`, negation `!`, and `\#` / `\!` / `\ ` escapes; brace expansion `{a,b}` is disabled):
```bash
# Via command-line patterns (evaluated after file-based patterns, so -e '!...' overrides files)
git-dirstat -e "**/*_test.go" -e "docs/" -e "vendor/"

# Via pattern file (one .gitignore pattern per line; comments start with '#' at column 0)
# If .git-dirstat-ignore exists at the repository root, it is loaded automatically
# unless --exclude-from is explicitly specified.
git-dirstat --exclude-from .dirstatignore

# Both can be combined (CLI -e patterns take precedence over file patterns)
git-dirstat --exclude-from .gitignore -e "tmp/" -e '!vendor/keep.go'
```

#### 7. Change Sorting
Sort by modified file count in ascending order:
```bash
git-dirstat -s files -r
```

Sort by net lines changed:
```bash
git-dirstat -s net
```

#### 8. Output Formats
Output as JSON:
```bash
git-dirstat -f json
```

Output as CSV or TSV:
```bash
git-dirstat -f csv > stats.csv
git-dirstat -f tsv > stats.tsv
```

Output as Markdown (GFM table for GitHub PR / Summary):
```bash
git-dirstat -f markdown
# or short alias:
git-dirstat -f md --stat
```

#### 9. Percentage & Inline Bar Graph
Display change percentages and visual inline bar graphs:
```bash
# Display both percent and inline bar graph
git-dirstat --stat

# Display percentage column only
git-dirstat --percent

# Display inline bar graph only
git-dirstat --graph
```

#### 10. Hierarchical Tree View (`--tree` / `-f tree`)
Visualize directory hierarchy with clean Unicode branch lines:
```bash
# Output full tree view with stat bars
git-dirstat --tree --stat

# Scope depth in tree view
git-dirstat --tree -d 2

# Output as tree format
git-dirstat -f tree
```

#### 11. Interactive TUI Browser (`-i` / `tui`)
Explore and drill down into directory changes with a full-featured terminal UI:
```bash
# Launch interactive mode
git-dirstat -i
# or via subcommand
git-dirstat tui

# Compare commits in TUI
git-dirstat tui main..feature

# Ignore whitespace changes in aggregation and initial right-pane Diff view
git-dirstat tui -w main..feature
```
- **Navigation**: `↑`/`↓` (`k`/`j`) to move cursor, `Space`/`Enter`/`→` to toggle/expand directories, `←`/`h` to collapse or step to parent, `Tab` to switch focus between Tree and Diff/Blame/Log (on `80–159`-col terminals, toggles `60:40` ↔ `30:70`; on wide terminals `>=160` cols, keeps pane widths fixed with `32%` left capped at `68` cols and the remainder right). In 2-pane mode (`>=80` cols), press `<`/`>` to narrow/widen the left pane by `4` columns (clamped to min `20` left / `10` right, shown as `Width: ±N` in the status bar while non-zero) and `=` to reset to the default width.
- **Diff / Blame Pane**: When a file is selected, its unified diff is loaded on demand with syntax colors (respecting `--no-color`) and wrapped to pane width. The top header shows the active comparison range (`Working Tree (main)`, `v0.9.0..v0.10.0`, `main...feature`, etc. with branch/tag annotations). When focused (`Tab`), move the logical line cursor (bold active line, or `>` under `--no-color`, starting at line 1) with `j`/`k`/`↑`/`↓`, `u`/`d`/`PgUp`/`PgDn`, and `g`/`G`, and jump between Diff hunks (`@@`) with `]`/`[` (wrapping around). Press `/` to run incremental case-insensitive search (highlighting matches and jumping across `Diff`, `Blame`/`Blame+Date`, and `Log` views; falls back to tree filter on directory `Details / Files`), `n`/`N` to jump to the next/previous match (wrapping around), and `Esc` to clear active search first or return focus to the tree.
- **Churn / Author Risk Indicators (opt-in via `c`)**: Press `c` in the Tree pane to cycle `Off` (default; zero history-walk cost, original UI unchanged) → `Badge` (`[!]` HIGH / `[~]` MED + right-pane risk summary and `Top Risk Files`) → `Badge+Churn` (adds `Nc/Na` counts in the Tree pane) → `Off`. On first activation, asynchronously analyzes non-merge commit history (`FromCommit..ToCommit` in commit-diff mode, or recent 90 days / 200 commits in working-tree mode) by streaming `git -c diff.renames=false ... log --no-merges --ignore-submodules=none --root -z --name-only` with `context.Context` cancellation (no line-level patch generation; requires `git` >= 2.0.0 in `PATH`) and caches the result for the session. While Risk mode is active, `risk` and `commits` are appended to the `s` sort cycle (reverting to `added` when turned `Off` if active). See the [TUI Risk Scoring Guide](docs/tui-risk-guide.md) or press `?` → `Tab` / `2` inside the TUI for the scoring criteria.
- **Added-Line Signal Keyword Highlights (`!` / `{` / `}`)**: Added diff lines (`+`) in both the main Diff view and commit drill-down automatically highlight `FIXME`, `HACK`, `XXX`, `BUG`, `TEMP`, `panic(` (`High`, bold white on red background) and `TODO` (`Warn`, bold white on amber background) using case-sensitive word-boundary matching (active `/` search highlights take precedence), summarize counts in the `Diff:` header (`Signals: ...`), and let you jump between signal lines with `}` / `{`. Press `!` in the Tree pane to cycle opt-in tree-wide scanning (`Off` → `Badge` (`[!N]` / `[?N]`) → `Only` → `Off`; `Esc` unwinds `Only` back to `Badge`). On first activation, `gitutil.SignalProvider` streams `git diff -p -U0` / `git diff-tree -p -U0` asynchronously (honoring `-w` and exclude rules, canceling cleanly via `context.Context`).
- **Full-File Blame View**: Press `b` (in either pane) to toggle full-file `Blame+Date` (`hash YYYY-MM-DD author line │ `), or `B` to toggle compact `Blame` (`hash author line │ `). Powered by `git blame --porcelain` with `context.Context` cancellation for fast, low-memory execution on large merge histories (requires `git` in `PATH`). Switching between `Diff` and `Blame`/`Blame+Date` automatically syncs the cursor to the corresponding source line number (centering it in the viewport; active search takes precedence). When already in `Blame`, `b` switches to `Blame+Date` (keeping cursor); when in `Blame+Date`, `B` switches to `Blame` (keeping cursor). In working-tree mode, uncommitted added/modified lines show `(local)` in dim gray italic with green source line text. Matching commit blocks (or `(local)` groups) are highlighted by default (toggleable ON/OFF with `h` in right-pane Blame focus, persisted for the session; footer shows `[h] Highlight` / `[h] Highlight:off`) and can be jumped between with `Shift+↑`/`K` and `Shift+↓`/`J` (wrapping around, unaffected when highlight is off).
- **Commit Log View (`l` / `L`)**: Press `l` (in either pane) to toggle one-line commit history (`hash YYYY-MM-DD author subject`) for the selected directory or file, or `L` to toggle detailed commit history (full hash, author, email, date, full message, and commit-wide change stats). Powered by `git log -z --format=...` (`--numstat` in detail mode) with `context.Context` cancellation and standard Git History Simplification (requires `git` in `PATH`). In working-tree mode, history starts at `HEAD`; in commit-diff mode, history is limited to commits after the base commit (`FromCommit..ToCommit`, shown as `[from..to]` in the header; latest 100 commits, including merges). Moving in the tree keeps Log mode active; pressing `l`/`L` again returns to normal view (`Diff`/`Files`). When focused on the right pane in one-line log mode, press `Space` to toggle the bottom commit detail panel.
- **Commit Detail Panel**: When focused on the right pane (in Diff, Blame, or one-line Log mode), press `Space` to toggle a compact commit detail panel at the bottom showing hash, author, date, and commit message for the active line (auto-following cursor movement).
- **Actions**: `o`/`O` to expand/collapse all, `s` to cycle sort fields (includes `risk` and `commits` while Risk mode is active), `p` to toggle percent, `g` to toggle graphs (in Tree pane), `c` to cycle opt-in risk display (`Off` → `Badge` → `Badge+Churn`) in Tree pane, `!` to cycle opt-in added-line signal scan (`Off` → `Badge` → `Only`) in Tree pane, `{`/`}` to jump between added signal keyword lines in Diff view, `S` to toggle the tabbed Release Summary Dashboard (`Overview` / `Authors` with `Enter` author tree filtering), `t` to cycle minor-change threshold filter (`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`) in Tree pane, `<`/`>`/`=` to adjust/reset pane widths (2-pane mode), `w` to toggle ignore-whitespace in Diff view (including commit drill-down), `b`/`B` to toggle full-file blame+date/blame, `l`/`L` to toggle one-line/detailed commit log, `Enter` on a commit line in Detail focus to drill down into that commit's repository-wide changed files and diffs (`Esc`/`Backspace` to return), `C` to toggle left-pane Commit List mode (`m` for merge-only, `+`/`a` to load more/all), `/` to filter paths (Tree) or search detail content (Detail) with `n`/`N`, `?` for help, `Q` / `Ctrl+C` to quit.
- **Two-Pane Layout**: Browse the tree on the left (file rows show `[A]`/`[M]`/`[D]`/`[B]` change-status badges matching commit drill-down), and inspect directory file lists (with status badges and risk rows when enabled) or colored single-file diffs on the right.
- **Commit List Mode (`C`)**: Toggle the left pane between `Directory Tree` and a chronological `Commits` list for the active range (backed by `CommitListLoader` / `FileLogProvider.LoadPageContext`, falling back to `LogLoader(".", true, true)` when unset; reuses `logCache` for page 0 and `CommitFilesLoader` caches). Initially loads the latest 100 commits; when more exist, press `+` to load the next 100 commits or `a` to load all remaining commits (works from either pane, keeps existing list/filter/cursor intact, and does not overwrite `L`'s `logCache` entry). Filter commits with `/`, toggle merge-only commits with `m`, preview commit metadata/changed files on the right (with `[A]`/`[M]`/`[D]`/`[B]` badges and `[merge]` tags), and press `Enter` from either pane to drill down into the full commit diff view.

#### 12. Hotspot & Code Churn Analysis (`churn` / `hotspot`)
Inspect historical commit frequency and cumulative code modifications:
```bash
# Analyze repository commit history (default: HEAD)
git-dirstat churn

# Filter by time period
git-dirstat churn --since="1 month ago"

# Limit commit count with visual bar graph and depth 2
git-dirstat churn -n 100 -d 2 --graph

# Sort by cumulative churn (added + deleted) and show top 5
git-dirstat churn --sort churn --top 5

# Super-fast mode for large repos (skips Myers line diff)
git-dirstat churn --fast --since="1 year ago"

# Ignore whitespace changes when diffing lines
git-dirstat churn -w --sort churn

# Generate GitHub PR / CI summary in Markdown
git-dirstat churn -n 50 -f markdown --stat
```
For in-depth analysis concepts and patterns, see the [Hotspot Analysis Guide](docs/hotspot-analysis-guide.md).

---

## Options

| Flag | Short | Default | Description |
| :--- | :---: | :---: | :--- |
| `--target` | `-t` | `.` | Base directory path to scope aggregation (relative to CWD). |
| `--depth` | `-d` | `1` | Directory tree depth relative to target path (must be $\ge 1$). |
| `--sort` | `-s` | `added` | Sort column: `added`, `deleted`, `net`, `files`, `path`, or `percent`. |
| `--reverse` | `-r` | `false` | Sort in ascending order instead of descending. |
| `--format` | `-f` | `table` | Output format: `table`, `json`, `csv`, `tsv`, `markdown` (alias: `md`), or `tree`. |
| `--tree` | | `false` | Output hierarchical tree view with Unicode branch lines. |
| `--interactive` | `-i` | `false` | Launch interactive terminal UI (TUI) to explore directory hierarchy. |
| `--percent` | | `false` | Display change percentage column. |
| `--graph` | | `false` | Display proportional inline change bar graph column. |
| `--stat` | | `false` | Display both percentage and inline bar graph columns. |
| `--exclude` | `-e` | `[]` | Exclude paths matching `.gitignore`-compatible patterns (evaluated after file-based patterns). Repeatable. |
| `--exclude-from` | | `[]` | Exclude paths matching `.gitignore`-compatible patterns from file(s). Repeatable. Defaults to `<repo-root>/.git-dirstat-ignore` if present. |
| `--no-color` | | `false` | Suppress ANSI color codes across table, `--tree`, `churn`, and interactive TUI output. |
| `--ignore-all-space` | `-w` | `false` | Ignore whitespace changes when diffing lines (equivalent to `git diff -w`). Also supported by `churn` and `tui` (sets initial right-pane Diff state; note `--fast -w` in `churn` still compares blob contents). |
| `--min-percent` | | `0` | Exclude entries below this change percentage (`0`–`100`). Applied post-aggregation while keeping `TOTAL` and percentages based on the full diff. Supported by flat, `--tree`, and `churn` (uses commit rate with `--sort commits`, churn share otherwise). |
| `--min-lines` | | `0` | Exclude entries with fewer than this many changed lines (`Added + Deleted`). Applied with AND semantics when combined with `--min-percent`. Supported by flat, `--tree`, and `churn`. |
| `--version` | `-v` | | Print version information and exit. |
| `--help` | `-h` | | Print help and usage information. |

---

## Diff & Aggregation Behavior

- **Root Files Grouping**: Files located directly inside the target directory without deeper subdirectories are grouped into:
  - Table / CSV / TSV: `<target>/ (root files)` (or `(root files)` if target is repository root `.`).
  - JSON: directory `path` set to target (e.g. `src/` or `.`) with `"is_root": true`.
- **Sorting & Deterministic Tie-Breaking**:
  - Default sort field is `added` descending.
  - When sorting by `net`, values are evaluated as signed numbers (`+10 > 0 > -20` descending).
  - Deterministic tie-breaking: rows with identical values are always sorted alphabetically by `path` in ascending order.
  - The `--reverse` (`-r`) flag reverses the overall sorted order.
- **Binary Files**: Modified binary files (e.g. images, PDFs, archives, compiled binaries) are counted as `+1` in `Files`, with `Added: 0`, `Deleted: 0`, and `Net: 0`.
- **Renames & Moves**: Rename detection is intentionally not performed. Moved files are aggregated as deletions at the source path and additions at the destination path.
- **Exclude Patterns & Files**: Exclude patterns (from `-e` / `--exclude`, `--exclude-from`, or `.git-dirstat-ignore`) use `.gitignore`-compatible syntax powered by `doublestar/v4` with brace expansion (`{a,b}`) disabled. Negation (`!`) uses simple per-file last-match-wins evaluation (even after a parent directory rule such as `build/` followed by `!build/keep.go`). Invalid patterns (e.g., `[abc`) are silently treated as non-matching. When `.git-dirstat-ignore` exists at the repository root (top directory only; files in subdirectories are not loaded), its patterns are loaded automatically across `git-dirstat`, `tui`, and `churn`. If `--exclude-from` is explicitly specified, `.git-dirstat-ignore` is ignored and only the explicitly specified file(s) are loaded. In pattern files, lines starting with `#` at column 0 are comments (indented `#` is literal), unescaped trailing spaces are stripped, and `\#` / `\!` / `\ ` escapes are preserved. Patterns are evaluated with file-based patterns first, followed by CLI `-e / --exclude` flags (so `-e '!...'` can override file-based exclusions).
- **Untracked Files**: When analyzing uncommitted changes in the working tree, untracked files are excluded. Only tracked files with staged or unstaged modifications are included.
- **Zero-Diff Behavior**: When no changes exist:
  - **Table**: Prints table headers and a `TOTAL` row with all zeroes.
  - **JSON**: Outputs `"summary"` with all zeroes and `"entries": []` (empty array).
  - **CSV / TSV**: Emits only the column header line without data rows.

---

## Output Examples

### Table Output (Default)

```text
Target: . (Depth: 1)

Directory                         Files       Added     Deleted          Net
----------------------------------------------------------------------------
pkg/                                  4         704          90         +614
cmd/                                  3         354          30         +324
(root files)                          5          68          10          +58
----------------------------------------------------------------------------
TOTAL                                12        1126         130         +996
```

### JSON Output (`-f json`)

```json
{
  "target": ".",
  "depth": 1,
  "summary": {
    "total_files": 12,
    "total_added": 1126,
    "total_deleted": 130,
    "net": 996
  },
  "entries": [
    {
      "path": "pkg/",
      "is_root": false,
      "files": 4,
      "added": 704,
      "deleted": 90,
      "net": 614,
      "percent": 63.2
    },
    {
      "path": "cmd/",
      "is_root": false,
      "files": 3,
      "added": 354,
      "deleted": 30,
      "net": 324,
      "percent": 30.6
    },
    {
      "path": ".",
      "is_root": true,
      "files": 5,
      "added": 68,
      "deleted": 10,
      "net": 58,
      "percent": 6.2
    }
  ]
}
```

### CSV Output (`-f csv`)

```csv
path,files,added,deleted,net
pkg/,4,704,90,614
cmd/,3,354,30,324
(root files),5,68,10,58
```

---

## Exit Codes

All error messages are written to standard error (`stderr`).

| Code | Category | Description |
| :---: | :--- | :--- |
| `0` | **Success** | Operation completed successfully (including zero diffs found). |
| `1` | **Git / Runtime Error** | `.git` repository not found, empty repository without commits, unresolvable commit/branch/tag ref, invalid commit hash, or no common ancestor found in three-dot range (`...`). |
| `2` | **User Input Error** | Unrecognized flags, `--depth < 1`, invalid `--sort` or `--format` values, conflicting `-t` and `-- <target-path>`, malformed range syntax, combining range notation with extra commit arguments, or unreadable exclude pattern file (via `--exclude-from` or `.git-dirstat-ignore` at the repository root). |
| `130` | **Interrupted / Canceled** | Execution interrupted by `SIGINT` / `SIGTERM` or context cancellation/deadline (`stderr` empty). |

---

## Documentation

- [Tool Specification](docs/git-dirstat-spec.md): Detailed specification and functional requirements.
- [Hotspot & Code Churn Analysis Guide](docs/hotspot-analysis-guide.md): Using `churn` / `hotspot` to identify high-frequency and high-churn directories (Japanese).
- [Exclude Patterns Reference Guide](docs/exclude-patterns-guide.md): `.gitignore`-compatible syntax, evaluation precedence, escaping rules, and examples (Japanese).
- [Software Design Document](docs/software-design.md) ([日本語版](docs/software-design.ja.md)): Architectural design, package structure, and data flow.
- [TUI Risk Scoring Guide](docs/tui-risk-guide.md): Risk scoring criteria, thresholds, history window, and directory rollup rules for the interactive TUI (Japanese).
- [Known Issues](docs/known-issues.md): Known `git` CLI engine behaviors (e.g. binary mode-only WT preview, pre-1973 `approxidate`) and history of resolved `go-git v5` issues (`loose-*.pack`, symlinked CWD, `relativeworktrees`, `--workers`).
- [Release Notes](RELEASE_NOTES.md) ([日本語版](RELEASE_NOTES.ja.md)): User-facing release summaries, highlights, and upgrade notes (`v0.12.0` onward).
- [Changelog](CHANGELOG.md): History of notable changes.

---

## License

This project is licensed under the [MIT License](LICENSE).
