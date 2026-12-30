# CLI Tool Specification: git-dirstat

## 1. Overview

`git-dirstat` is a command-line tool that inspects changes between commits (or working tree state) in a Git repository and aggregates modifications—including changed file count, lines added, lines deleted, and net change—aggregated by directory.

Implemented in **Go** using the external **`git` CLI** (`>= 2.0.0` required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`), `git-dirstat` ships as a CGO-free static binary with zero `go-git` dependency. All repository discovery, revision/merge-base resolution, tag collection, commit/working-tree diff extraction, churn history walking, single-file Diff, commit drill-down, Blame (`b`/`B`), Commit Detail (`Space`), Commit Log (`l`/`L`), Commit List (`C`), Risk/Author history (`c`/`S`), and Added-line Signal scanning (`!`) views stream stable machine-readable output formats (`symbolic-ref`, `--porcelain`, `-z --format=...`, `--raw`, `--numstat`, `--name-only`, `-p -U0`, `merge-base`, `show-ref --tags -d`) with explicit config/environment isolation and immediate `context.Context` cancellation.

---

## 2. Technical Stack & Environment

| Item | Specification / Technology |
| :--- | :--- |
| **Language** | Go (>= 1.26) |
| **Core Engine** | External `git` CLI (`>= 2.0.0` required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`) via `exec.CommandContext` (zero `go-git`, CGO-free) |
| **CLI Parser** | `github.com/spf13/cobra` |
| **Pattern Matcher** | `github.com/bmatcuk/doublestar/v4` |
| **TUI Framework** | `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/bubbles`, `github.com/charmbracelet/lipgloss` |
| **TTY Detection** | `github.com/mattn/go-isatty` |
| **Build Target** | Statically linked binary (`CGO_ENABLED=0`) |
| **Supported Platforms** | Linux (x86_64, aarch64), macOS (Intel, Apple Silicon), Windows (x64) |
| **Prerequisites** | External `git` CLI `>= 2.0.0` in `PATH` (required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`); valid Git repository (worktree, linked worktree, or bare repository for commit comparisons) |

---

## 3. Command-Line Syntax

```bash
git-dirstat [OPTIONS] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>] [-- <target-path>]
```

or via the flag syntax:

```bash
git-dirstat [OPTIONS] [-t <target-path>] [<commit> [<commit>] | <commit>..<commit> | <commit>...<commit>]
```

### 3.1 Argument Resolution

* **Commit Specifications:**
  * **Zero arguments:** Compares current `HEAD` against working tree (aggregates both Staged and Unstaged changes; Untracked files are excluded).
  * **One argument:**
    * Single commit (`<commit>`): Compares `<commit>` against current `HEAD`.
    * Two-dot range (`<commit1>..<commit2>`): Compares `<commit1>` (base / from) against `<commit2>` (target / to). Equivalent to `<commit1> <commit2>`. If either side is omitted (e.g., `<commit>..` or `..<commit>`), the missing side defaults to `HEAD`.
    * Three-dot range (`<commit1>...<commit2>`): Compares the **merge base** (common ancestor) of `<commit1>` and `<commit2>` against `<commit2>`. This mirrors Git's pull request diff semantic. If either side is omitted, the missing side defaults to `HEAD`.
  * **Two arguments (`<commit1> <commit2>`):** Compares `<commit1>` (base / from) against `<commit2>` (target / to).
  * *Note:* Combining range notation (`..` / `...`) with additional commit positional arguments is prohibited and results in an error (Exit Code 2).
  * Supported revisions include full/short SHA hashes (>= 7 chars), branch names, tag names, and relative revisions such as `HEAD~n`.

* **Target Path (`<target-path>` / `-t, --target`):**
  * Evaluated relative to the execution current working directory (CWD), and normalized internally to a repository-root-relative path.
  * Defaults to repository root (`.`) if omitted.
  * Specifying both `-t / --target` and `-- <target-path>` simultaneously is prohibited and results in an error (Exit Code 2).

---

## 4. Options & Flags

| Flag | Short | Default | Type | Description |
| --- | --- | --- | --- | --- |
| `--target` | `-t` | `.` | string | Base directory path to scope aggregation (CWD-relative, equivalent to `-- <path>`) |
| `--depth` | `-d` | `1` | int | Directory tree depth relative to target path (must be >= 1) |
| `--sort` | `-s` | `added` | string | Sort field: `files`, `added`, `deleted`, `net`, `path`, `percent` |
| `--reverse` | `-r` | `false` | bool | Sort in ascending order (default: descending) |
| `--format` | `-f` | `table` | string | Output format: `table`, `json`, `csv`, `tsv`, `markdown` (alias: `md`), `tree` |
| `--tree` | | `false` | bool | Output hierarchical tree view (alias for `--format tree`) |
| `--interactive` | `-i` | `false` | bool | Launch interactive terminal UI (TUI) to explore directory hierarchy |
| `--percent` | | `false` | bool | Display change percentage column |
| `--graph` | | `false` | bool | Display proportional inline change bar graph column |
| `--stat` | | `false` | bool | Display both percentage and inline bar graph columns |
| `--exclude` | `-e` | None | []string | File/path patterns to exclude (`.gitignore`-compatible syntax, evaluated after file-based patterns; multi-value allowed) |
| `--exclude-from` | | None | []string | Read `.gitignore`-compatible exclusion patterns from file(s) (one pattern per line). Defaults to `<repo-root>/.git-dirstat-ignore` if present. |
| `--no-color` | | `false` | bool | Suppress ANSI color escapes (auto-disabled if stdout is non-TTY) |
| `--ignore-all-space` | `-w` | `false` | bool | Ignore whitespace changes when diffing lines (equivalent to `git diff -w`; omits whitespace-only and CRLF-only files, retains blank-line and binary changes) |
| `--min-percent` | | `0` | float | Exclude entries below this change percentage (`0`–`100`, exact decimal comparison). Applied post-aggregation (flat: bucket level; `--tree`: leaf files with empty non-root dirs pruned); `Summary` and `Percent` remain based on the full unfiltered diff. |
| `--min-lines` | | `0` | int | Exclude entries with fewer than this many changed lines (`Added + Deleted`, `>= 0`). Combined with `--min-percent` via AND semantics; excludes 0-line binary entries when active. |
| `--version` | `-v` | - | - | Print version information and exit |
| `--help` | `-h` | - | - | Print command usage instructions and exit |

---

## 5. Functional Requirements & Core Logic

### 5.1 Diff Extraction via git CLI

1. **Repository Discovery:**
   * Discover repository metadata via `git rev-parse --git-dir --is-bare-repository --is-inside-work-tree` (with conditional `--show-toplevel` only when inside a worktree), populating `RepositoryContext{RepoRoot, GitDir, HeadHash, IsBare, HasWorkTree}` for full compatibility with standard repos, linked worktrees (`git worktree add`, including `--relative-paths`), bare hubs, `.git/`, and `.git/worktrees/<name>/`. `HeadHash` is cached from `rev-parse --verify --quiet HEAD^{commit}` (when `HEAD` resolves) to avoid redundant startup `rev-parse` calls.
   * If `git` is unavailable, no Git repository is found, or the repository has no commits yet (empty repository), exit with Exit Code 1.

2. **Revision Resolution:**
   * Resolve passed references (tags, branches, short/full SHA-1/SHA-256 hashes, `HEAD~n`) via `buildGitDirArgs` (`git -C <GitDir> --git-dir=. --work-tree=. rev-parse --verify --quiet <ref>^{commit}`, rejecting empty and leading-`-` refs; zero hashes are rejected by `git rev-parse` and explicit `isZeroObjectHash` checks in callers).
   * **Two-dot (`..`) range:** Resolve left commit as `FromHash` and right commit as `ToHash`.
   * **Three-dot (`...`) range:** Resolve both commits (caching `ResolvedCommits.Commit1Hash` for reuse in `FormatComparisonRange`), then find their common ancestor. When `c1 == c2`, return `c1` immediately; otherwise execute `git -C <GitDir> --git-dir=. --work-tree=. merge-base <c1> <c2>` (Git >= 2.0.0, returning Exit Code 1 if `git` is unavailable or `git merge-base` fails/produces invalid output). If multiple merge bases exist, choose the first; if no common ancestor exists (`git merge-base` exit code 1 with empty stderr), terminate with Exit Code 1. Set the merge base commit as `FromHash` and `commit2` as `ToHash`.

3. **Diff & Patch Processing:**
   * **Commit comparison:** Stream `git -C <GitDir> --git-dir=. --work-tree=. diff-tree --no-commit-id -r --raw --numstat -z ... -- [<targetPrefix>]` with `withGitDiffConfigArgs` (`-c diff.algorithm=myers`, `-c diff.noprefix=false`, `-c diff.mnemonicPrefix=false`, `-c diff.relative=false`, `-c diff.renames=false`, `-c diff.interHunkContext=0`) and `--ignore-submodules=none`, `--no-ext-diff`, `--no-textconv`, `--no-color`. Safe literal `--target` prefixes are pushed down via `gitTargetPathspec` (falling back to `--` on `:*?[]\`, leading `/`, or `..` segments), while Go-side `PathFilter.ShouldProcess` is always retained.
   * **Working tree comparison (0 arguments):** Requires `HasWorkTree == true` (rejects bare repos and internal `.git/` dirs). Stream `git -C <RepoRoot> diff --raw --numstat -z <headHash> -- [<targetPrefix>]` with the same config isolation flags and `gitTargetPathspec` pushdown. Combines staged and unstaged diffs; untracked files are excluded.
   * **Binary Files:** Binary files (`-` in `--numstat`) are counted as `+1` in `Files`, with `Added: 0`, `Deleted: 0`, and `Net: 0`.
   * **Renames / Moves:** Rename detection is disabled via `-c diff.renames=false` (Git >= 2.0.0 compatible; `--no-renames` is avoided). Moved files are aggregated as deletions in the source directory and additions in the destination directory.

### 5.2 Target Filtering & Exclusions

* Evaluate each file path against normalized `--target`. Files outside the base directory boundary are discarded prior to aggregation.
* Apply exclusions based on provided `--exclude` patterns and/or pattern files passed via `--exclude-from`, or automatically from `.git-dirstat-ignore` at the repository root.
  * When `--exclude-from` is not explicitly specified, `<repo-root>/.git-dirstat-ignore` is loaded automatically if it exists (across root, `--tree`, `-i` / `tui`, and `churn`). Files named `.git-dirstat-ignore` in subdirectories are ignored.
  * When `--exclude-from` is explicitly specified, `.git-dirstat-ignore` is **not** loaded; only the specified file(s) are used.
  * Matching uses `.gitignore`-compatible syntax powered by `doublestar/v4` against repository-root-relative paths (e.g., `vendor/`, `/vendor/`, `vendor/**`, `src/**.go`, `**/b/c`, `/**`, `!keep.go`).
    * Brace expansion (`{a,b}`) is disabled; unescaped `{` and `}` are matched literally.
    * Negation (`!`) uses simple per-file last-match-wins evaluation (e.g., `build/` followed by `!build/keep.go` re-includes `build/keep.go`).
    * Trailing `/` matches contents under directories of that name (not a regular file with the same name).
    * Patterns containing `/` (other than a trailing `/`) are anchored to the repository root; patterns without `/` match at any depth (both files and directory subtrees).
    * Malformed patterns (e.g., `[abc`) are silently treated as non-matching.
  * In pattern files, each line contains one pattern: lines starting with `#` at column 0 are comments (indented `#` is literal), unescaped trailing spaces are stripped (leading spaces and `\ ` are preserved), CRLF endings are handled, and empty lines are skipped. Escaped leading `\#` and `\!` match literal `#` and `!`.
  * Multiple files and CLI flags can be specified together; file-based patterns (`.git-dirstat-ignore` or `--exclude-from`) are evaluated first, followed by CLI `-e` / `--exclude` patterns so CLI rules (including `!`) can override file-based exclusions.
  * If an explicitly specified exclude file or an existing `<repo-root>/.git-dirstat-ignore` is unreadable or is a directory, terminate with Exit Code `2`.
  * For full syntax details, escaping rules, differences from Git's native `.gitignore`, and examples, see [docs/exclude-patterns-guide.md](exclude-patterns-guide.md).

### 5.3 Relative Pathing & Depth Aggregation

Paths are evaluated relative to the specified `--target`:

1. **Path Normalization:**
   * Strip target directory prefix.
   * Example: Given `--target src/` and file `src/components/button/index.tsx`, relative path becomes `components/button/index.tsx`.

2. **Depth Slicing (`--depth`):**
   * Segment path using `/`.
   * **`--depth 1`:** Extract root segment → `components/` (aggregated key: `src/components/`).
   * **`--depth 2`:** Extract up to second segment → `components/button/` (aggregated key: `src/components/button/`).
   * **Root files directly under target:** Files located directly inside the target directory without further subdirectories are grouped into:
     * Human-readable / Table / CSV / TSV: `<target>/ (root files)` (or `(root files)` if target is repository root `.`).
     * JSON: `path` contains the directory path (e.g., `src/` or `.`), with `is_root: true`.

3. **Accumulator Metrics:**
   * `Files`: Count of unique modified files in bucket.
   * `Added`: Sum of added lines.
   * `Deleted`: Sum of deleted lines.
   * `Net`: Calculated signed delta (`Added - Deleted`).

### 5.4 Sorting & Tie-Breaking

* Results are sorted by the field specified in `--sort` (default: `added`).
* When `--sort net` is specified, values are sorted by signed numerical value (e.g., `+10 > 0 > -20` descending).
* **Tie-Breaking:** If values are equal, rows are deterministically sorted by `path` in ascending alphabetical order.
* The `--reverse` (`-r`) flag reverses the overall sorted order.

---

## 6. Output Formats & Examples

### 6.1 Table Output (`--format table`, default)

Standard table with borders, column alignment, and a summary `TOTAL` row:

```bash
git-dirstat v1.0.0 HEAD -t src/ -d 1
```

```text
Target: src/ (Depth: 1)

Directory                     Files       Added     Deleted         Net
-----------------------------------------------------------------------
src/components/                  15         820         150        +670
src/services/                     8         450         120        +330
src/utils/                        3         120          35         +85
src/ (root files)                 2          30           5         +25
-----------------------------------------------------------------------
TOTAL                            28        1420         310       +1110
```

When no changes are detected, table header and zero total are displayed:

```text
Target: src/ (Depth: 1)

Directory                     Files       Added     Deleted         Net
-----------------------------------------------------------------------
TOTAL                             0           0           0           0
```

### 6.2 JSON Output (`--format json`)

Machine-readable JSON representation. Root file entries maintain clean directory paths with `is_root: true`:

```bash
git-dirstat main feature-x -t backend/ -d 2 -f json
```

```json
{
  "target": "backend/",
  "depth": 2,
  "summary": {
    "total_files": 12,
    "total_added": 580,
    "total_deleted": 95,
    "net": 485
  },
  "entries": [
    {
      "path": "backend/api/handlers/",
      "is_root": false,
      "files": 6,
      "added": 340,
      "deleted": 45,
      "net": 295,
      "percent": 57
    },
    {
      "path": "backend/db/migrations/",
      "is_root": false,
      "files": 4,
      "added": 180,
      "deleted": 10,
      "net": 170,
      "percent": 28.1
    },
    {
      "path": "backend/",
      "is_root": true,
      "files": 2,
      "added": 60,
      "deleted": 40,
      "net": 20,
      "percent": 14.8
    }
  ]
}
```

When no changes are detected:

```json
{
  "target": "backend/",
  "depth": 2,
  "summary": {
    "total_files": 0,
    "total_added": 0,
    "total_deleted": 0,
    "net": 0
  },
  "entries": []
}
```

### 6.3 CSV & TSV Output (`--format csv`, `--format tsv`)

Delimited outputs contain a single header row followed by data records only (no `TOTAL` row):

```bash
git-dirstat -t src/ -f csv
```

```text
path,files,added,deleted,net
src/components/,15,820,150,670
src/services/,8,450,120,330
src/utils/,3,120,35,85
src/ (root files),2,30,5,25
```

TSV uses tab separators (`\t`) with the same schema. When `--percent` (or `--stat`) is enabled, a trailing `percent` column (`%.1f`, without `%`) is appended to both the header and each row. If no changes exist, only the header line is emitted.

### 6.4 Markdown Output (`--format markdown` / `-f md`)

GitHub Flavored Markdown (GFM) table suitable for pull request summaries and `$GITHUB_STEP_SUMMARY`. Paths are enclosed in code spans to protect underscore-separated identifiers, and totals are rendered in bold:

```bash
git-dirstat -t src/ -f markdown --stat
```

```markdown
**Target:** `src/` (Depth: 1)

| Directory | Files | Added | Deleted | Net | Percent | Graph |
| :--- | ---: | ---: | ---: | ---: | ---: | :--- |
| `src/components/` | 15 | 820 | 150 | +670 | 56.1% | `++++++++++--` |
| `src/services/` | 8 | 450 | 120 | +330 | 32.9% | `++++++-` |
| `src/utils/` | 3 | 120 | 35 | +85 | 9.0% | `+-` |
| `src/ (root files)` | 2 | 30 | 5 | +25 | 2.0% | `+` |
| **TOTAL** | **28** | **1420** | **310** | **+1110** | **100.0%** | `++++++++++++++++----` |
```

### 6.5 Tree Output (`--format tree` / `--tree`)

Hierarchical tree visualization with Unicode branch lines (`├──`, `└──`). Displays directory nesting with collapsible-like visual clarity:

```bash
git-dirstat -t src/ -d 2 -f tree --stat
```

```text
Target: src/
Files: 28  Added: +1420  Deleted: -310  Net: +1110

Directory        Files  Added  Deleted    Net  Percent  Graph
src/                28   1420      310  +1110   100.0%  ++++++++++++++++----
├── components/     15    820      150   +670    56.1%  +++++++++--
│   ├── button/      8    450       80   +370    30.6%  +++++-
│   └── modal/       7    370       70   +300    25.4%  ++++-
├── services/        8    450      120   +330    32.9%  ++++++-
├── utils/           3    120       35    +85     9.0%  +-
├── index.ts         1     20        3    +17     1.3%  +
└── main.ts          1     10        2     +8     0.7%  +
```

---

## 7. Error Handling & Exit Codes

All errors are reported to `stderr`.

| Exit Code | Category | Error Scenario |
| --- | --- | --- |
| `0` | Success | Operation completed successfully (including zero diffs) |
| `1` | Git / Runtime | `.git` repository not found, repository has no commits, broken ref, invalid commit hash, or no common ancestor in `...` range |
| `2` | User Input | Invalid argument, malformed range notation, combining range syntax with extra commits, more than 2 positional commit arguments, multiple target paths after `--`, target path outside repository root, `--depth < 1`, invalid `--min-percent` (`< 0`, `> 100`, `NaN`, `Inf`) or `--min-lines < 0`, unrecognized flag, conflicting `-t` and `-- <path>`, unreadable exclude pattern file (via `--exclude-from` or `<repo-root>/.git-dirstat-ignore`), running interactive TUI in a non-terminal environment, or `churn` input errors (`--top < 0`, `--max-count < 0`, invalid `--since`/`--until` date, or more than 1 positional revision range argument) |
| `130` | Interrupted / Canceled | Execution interrupted by `SIGINT` / `SIGTERM` or context cancellation/deadline (`stderr` empty) |

---

## 8. Build & Distribution

Compile standalone static binaries using standard Go tooling:

```bash
# Linux (amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/git-dirstat-linux-amd64 .

# macOS (Apple Silicon - arm64)
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o dist/git-dirstat-darwin-arm64 .

# Windows (x64)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dist/git-dirstat-windows-amd64.exe .
```

---

## 9. Subcommands

In addition to the primary dirstat aggregation, `git-dirstat` provides specialized subcommands for historical hotspot analysis and interactive exploration.

### 9.1 Code Churn & Hotspot Analysis (`git-dirstat churn` / `git-dirstat hotspot`)

Analyzes Git commit history over time to detect architectural hotspots by calculating commit frequency and code churn (cumulative added and deleted lines) aggregated by directory.

#### Syntax

```bash
git-dirstat churn [OPTIONS] [<revision-range>] [-- <target-path>]
```

Alias: `git-dirstat hotspot`

#### Options & Flags

| Flag | Short | Default | Type | Description |
| --- | --- | --- | --- | --- |
| `--target` | `-t` | `.` | string | Base directory path to scope analysis (CWD-relative) |
| `--depth` | `-d` | `1` | int | Aggregation depth relative to target path (must be >= 1) |
| `--sort` | `-s` | `commits` | string | Sort field: `commits`, `churn`, `files`, `added`, `deleted`, `path`, `percent` |
| `--reverse` | `-r` | `false` | bool | Sort in ascending order (default: descending) |
| `--top` | | `0` | int | Limit output to top N directories (0: unlimited) |
| `--format` | `-f` | `table` | string | Output format: `table`, `json`, `csv`, `tsv`, `markdown` (alias: `md`) |
| `--since` | | `""` | string | Include commits after date (`YYYY-MM-DD`, `YYYY/MM/DD`, `YYYY-MM-DD HH:MM:SS`, `RFC3339`, or relative `<N> hours/days/weeks/months/years ago`) |
| `--until` | | `""` | string | Include commits before date (`YYYY-MM-DD`, `YYYY/MM/DD`, `YYYY-MM-DD HH:MM:SS`, `RFC3339`, or relative `<N> hours/days/weeks/months/years ago`) |
| `--max-count` | `-n` | `0` | int | Maximum number of commits to walk (0: unlimited) |
| `--no-merges` | | `true` | bool | Skip merge commits with multiple parents |
| `--first-parent` | | `false` | bool | Follow only the first parent commit upon merge commits |
| `--fast` | | `false` | bool | Skip line-level diffs; compute commit counts and modified files rapidly |
| `--ignore-all-space` | `-w` | `false` | bool | Ignore whitespace changes when diffing lines (equivalent to `git log -w`; commits with only whitespace changes are skipped; with `--fast`, Git still inspects blob contents) |
| `--min-percent` | | `0` | float | Exclude entries below this percentage (`0`–`100`; evaluated against commit involvement rate with `--sort commits` or churn share otherwise) before `--top`. |
| `--min-lines` | | `0` | int | Exclude entries with churn (`Added + Deleted`) below this many lines (`>= 0`) before `--top`. |
| `--percent` | | `false` | bool | Display percentage column (commit involvement rate or churn share) |
| `--graph` | | `false` | bool | Display visual proportional bar graph |
| `--stat` | | `false` | bool | Enable both `--percent` and `--graph` columns |
| `--exclude` | `-e` | None | []string | `.gitignore`-compatible exclusion patterns (evaluated after file-based patterns) |
| `--exclude-from` | | None | []string | Read `.gitignore`-compatible exclusion patterns from file(s). Defaults to `<repo-root>/.git-dirstat-ignore` if present. |
| `--no-color` | | `false` | bool | Suppress ANSI color escapes |

#### Output Example (Table with `--stat`)

```bash
git-dirstat churn -n 50 --depth 1 --stat
```

```text
Directory           Commits   Files     Added   Deleted     Churn   Percent   Graph
-----------------------------------------------------------------------------------------
pkg/                     32      18     +1450      -210      1660     64.0%   ++++++++++--
cmd/                     21       6      +480       -65       545     42.0%   ++++-
docs/                    14       4      +310       -40       350     28.0%   ++
(root files)              8       3       +95       -15       110     16.0%   +
-----------------------------------------------------------------------------------------
TOTAL                    50      31     +2335      -330      2665    100.0%   ++++++++++++-
```

---

### 9.2 Interactive Terminal UI (`git-dirstat tui` / `-i, --interactive`)

Launches a full-screen, interactive Terminal User Interface (TUI) to explore directory trees, drill down into nested packages, and inspect modifications.

#### Invocation

```bash
# Via dedicated subcommand:
git-dirstat tui [OPTIONS] [<commit> [<commit>] | <range>] [-- <target-path>]

# Or via the root interactive flag:
git-dirstat -i [OPTIONS] [<commit> [<commit>] | <range>] [-- <target-path>]
```

#### Options

`git-dirstat tui` supports the common options defined in §4 except `--format` (`-f`), `--tree`, `--interactive` (`-i`), `--min-percent`, `--min-lines`, and `--version` (`-v`). Interactive threshold filtering is controlled via the `t` key inside the TUI (passing `--min-percent` / `--min-lines` alongside `git-dirstat -i` validates the flags on the root command but ignores them in TUI mode, matching `--format` / `--tree`).

#### Terminal Requirement & Error Handling

- Requires an interactive TTY on `os.Stdin` (checked via `isatty`).
- If invoked in non-interactive environments (pipes, scripts, CI/CD runners without TTY allocation), exits immediately with **Exit Code 2** (`cannot run interactive TUI in non-terminal environment`).

#### Keybindings & Controls

| Key | Action |
| --- | --- |
| `↑` / `k` | Move cursor up (Tree) / Move line cursor up (Diff / Blame / Log) |
| `↓` / `j` | Move cursor down (Tree) / Move line cursor down (Diff / Blame / Log) |
| `[` / `]` | Jump to previous / next diff hunk (`@@ ... @@`, Diff, wraps around, aligns hunk near top) |
| `Shift+↑` / `K` | Jump to previous block sharing active commit ID or `(local)` (Blame, wraps around) |
| `Shift+↓` / `J` | Jump to next block sharing active commit ID or `(local)` (Blame, wraps around) |
| `Tab` / `Shift+Tab` | Toggle focus between Tree and Diff/Blame/Log panes (`60:40` ↔ `30:70` at `80–159` cols; fixed `32%` left capped at `68` cols at `>=160` cols) |
| `<` / `>` | Narrow / widen left pane by 4 columns (2-pane mode `>=80` cols, clamped to min `20` left / `10` right) |
| `=` | Reset pane width adjustment to default (2-pane mode `>=80` cols) |
| `Enter` | Expand or collapse selected directory branch (Tree) / Open single-commit drill-down from commit lines in Log, Blame, or Diff (Detail) |
| `Backspace` | Exit single-commit drill-down immediately (returning to main view) |
| `Space` | Expand or collapse directory (Tree) / Toggle commit detail panel (Diff / Blame / Oneline Log) |
| `←` / `h` | Collapse current directory / jump to parent (Tree) |
| `h` | Toggle same-commit line highlight ON/OFF (Blame, Detail; default ON, session-persistent) |
| `→` | Expand or collapse selected directory (Tree) |
| `u` / `Ctrl+u` / `d` / `Ctrl+d` / `PgUp` / `PgDn` | Scroll right pane half page / full page (Diff / Blame / Log) |
| `g` / `Home` / `G` / `End` | Toggle graph (Tree, `g`) / Jump to top or bottom of right pane (Detail) |
| `o` / `O` | Expand all / collapse all directories except root (Tree) |
| `s` | Cycle sort order (Added, Deleted, Net, Percent, Files, Path; plus Risk, Commits while Risk mode is active) |
| `p` | Toggle percentage column (Tree) |
| `c` | Cycle opt-in risk display (`Off` → `Badge` → `Badge+Churn`) in Tree pane (when `RiskLoader` is set) |
| `!` | Cycle opt-in added-line signal scan (`Off` → `Badge` → `Only`) in Tree pane (when `SignalLoader` is set) |
| `{` / `}` | Jump to prev / next added signal keyword line, wrapping around (Detail Diff & commit drill-down) |
| `S` | Toggle fixed-size tabbed Release Summary Dashboard (`1 Overview` ⇄ `2 Authors`; `Enter` filters tree by author, `c` clears filter) |
| `t` | Cycle minor-change threshold filter (`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`) in Tree pane |
| `w` | Toggle ASCII whitespace-ignoring Diff view (`git diff -w` equivalent, main Diff & commit drill-down) |
| `b` | Toggle full-file `Blame+Date` mode (`Diff` / `Blame` / `Log`* ⇄ `Blame+Date`) (*files only) |
| `B` | Toggle full-file `Blame` mode (`Diff` / `Blame+Date` / `Log`* ⇄ `Blame`) (*files only) |
| `l` | Toggle one-line commit log mode (`Normal` / `Blame` / `Detail` ⇄ `Log`) |
| `L` | Toggle detailed commit log mode (`Normal` / `Blame` / `Log` ⇄ `Detail`) |
| `C` | Toggle left pane between `Directory Tree` and `Commits` list mode (when `CommitListLoader` or `LogLoader` is set) |
| `m` | Toggle merge-only filter (`Commits` list mode) |
| `+` / `a` | Load next 100 / all remaining commits (`Commits` list mode, when `CommitListLoader` is set and truncated) |
| `/` | Filter tree by path (Tree) / Incremental search in Diff, Blame, or Log (Detail; falls back to Tree filter on `Details / Files`) |
| `n` / `N` | Jump to next / previous search match, wrapping around (Detail) |
| `Esc` | Clear active search (Detail) / Return to Tree pane (Detail) / 4-stage unwind: path filter → author filter → threshold filter → signal-only filter (Tree) / 3-stage unwind: filter → merge-only → Directory Tree (Commits list) / Exit drill-down from `Commit Files` (when no filter is active) / Close modal |
| `?` | Toggle terminal-bounded tabbed help modal overlay (`1 Keybindings` ⇄ `2 Risk Scoring`; switch tabs with `Tab` / `Shift+Tab` / `←` / `→` / `h` / `l` / `1` / `2`; scroll with `j`/`k`/`↑`/`↓`/`u`/`d`/`PgUp`/`PgDn`/`g`/`G`; compact unframed fallback below `21×13`) |
| `Q` / `Ctrl+C` | Exit interactive TUI |

#### On-Demand Diff Preview

- When a file node is selected and `DiffLoader` is provided (default for `git-dirstat tui` / `-i`), the right pane loads a single-file unified diff asynchronously via lock-free `FileDiffProvider.LoadContext` (backed by external `git cat-file --batch-check` / `blob` and streaming `git diff` / `git diff-tree -p --root` with `context.Context` cancellation and non-blocking `Close()`), cancels superseded/exited loads without polluting caches (`context.Canceled` / `context.DeadlineExceeded`), caches results, and wraps lines to the pane width before applying syntax colors. External `SIGINT`/`SIGTERM` cancels `tui.Run(ctx, ...)` cleanly via `tea.WithContext(ctx)` (Exit Code `130`).
- File rows in the main `Directory Tree`, right-pane file summary `Diff:` line, `Details / Files` direct file rows, and Risk directory / `Top Risk Files` rows display `[A]` / `[M]` / `[D]` / `[B]` change-status badges (reusing `statusBadgeSegments` and commit drill-down styles; omitted when `Status` is unknown and `IsBinary` is `false`; directory rows remain unbadged; plain text under `--no-color`).
- The top TUI header displays the active comparison range (with branch/tag annotations and shortened SHAs) via `gitutil.FormatComparisonRange` and `Options.RangeLabel` (e.g., `Working Tree (main)`, `v0.9.0..v0.10.0`, `main...feature`), sanitized and truncated in plain text prior to styling (`headerRangeStyle` / `--no-color`).
- When Diff view is active and right-pane focused, `]` / `[` jump to the next / previous hunk header (`@@ ... @@`), wrapping around and aligning the hunk header to the top of the viewport (clamped at the bottom).
- Binary files, files exceeding 2 MiB per side, and diffs exceeding 2,000 lines are safely reported/truncated.
- `--no-color` suppresses ANSI escape sequences across all panes, diff lines, overlays, and filter input.
- When `BlameLoader` is provided (default for `git-dirstat tui` / `-i`), pressing `b` switches the right pane from unified diff to the full source file with dynamic line numbers and blame metadata including `YYYY-MM-DD` commit dates (`FileBlameProvider.LoadContext`, backed by external `git blame --porcelain` with `context.Context` cancellation and non-blocking `Close()`). In working-tree mode, the real disk file is aligned against `HEAD` blame via `git diff -U0 --inter-hunk-context=0` hunk parsing (`alignWorkingTreeBlameFromHunks`) and uncommitted added/modified lines show `(local)` in dim gray italic with green source line text (deleted files fall back to `HEAD` with `[deleted]`); in commit-diff mode, the target commit is displayed (falling back to the base commit with `[deleted]`). Lines sharing the active line's commit ID (or `(local)` group) are highlighted by default with a muted blue background and bright bold hash (or `*` marker under `--no-color`); press `h` in right-pane Blame focus to toggle this highlighting ON/OFF (persisted for the session, shown as `[h] Highlight` / `[h] Highlight:off` in the footer) while keeping the active line cursor and `Shift+↑/↓` / `K`/`J` block jumping enabled. Press `B` to toggle compact `Blame` without dates.
- When the right pane is focused, `↑`/`k`, `↓`/`j`, `u`/`d`, `PgUp`/`PgDn`, and `g`/`G` move a logical line cursor (initial position line 0), highlighting the active line in bold with the same selection background as the tree pane (or with a leading `>` marker under `--no-color`). Cursor resets to line 0 on file switch or exiting Log mode. Switching between `Diff` and `Blame`/`Blame+Date` synchronizes the cursor to the corresponding source line number (exact match preferred, nearest line fallback, deleted files use old line numbers, deferred across async loads via `pendingLineSync`, centered near 1/3 viewport height; active right-pane search queries take precedence). Cursor is preserved between `Blame` and `Blame+Date`.
- Pressing `Space` in the right pane (in Diff, Blame, or Oneline Log mode) toggles a bottom commit detail panel (up to 14 rows) showing short hash, author, timestamp, and commit message for the active line via `CommitLoader`, auto-following cursor movement and displaying subtle notices on `(local)` or non-commit lines. Switching files closes the panel.
- Binary files, empty files, files exceeding 4 MiB, or files exceeding 20,000 lines are safely skipped. When pane width is too narrow (`bodyWidth < 16`), the blame gutter is omitted with `[narrow]` in the header.
- When `LogLoader` is provided (default for `git-dirstat tui` / `-i`), pressing `l` toggles one-line commit log (`<shortHash> <YYYY-MM-DD> <author> <subject>`) and `L` toggles detailed commit log (full hash, author, email, date, full message, and commit-wide change stats) for the selected root, directory, or file via `FileLogProvider.LoadContext` (backed by external `git log -z --format=...` and `--numstat` with `--no-use-mailmap` and `--diff-merges=first-parent --root --full-diff` in detail mode, automatic fallback for Git < 2.31 leaving merge-commit stats unloaded, `context.Context` cancellation, and non-blocking `Close()`). In working-tree mode, history starts from `HEAD`; in commit-diff mode, history is restricted to `FromCommit..ToCommit` (`git log <from>..<to>`, shown as `[<from>..<to>]` in the header via `Options.LogRangeLabel`, showing `"No commits in this range for this path"` when empty). Commits follow standard Git History Simplification (TREESAME pruning on merge commits), exclude uncommitted `(local)` changes, and are capped at 100 commits with a truncation footer notice. Log mode works in both panes without shifting focus, persists across tree navigation, skips background diff loading while active, always exits back to normal view (`Diff`/`Files`, restarting uncached diff loads), ignores `b`/`B` when a directory is selected, and reuses cached detail entries for one-line view. In right-pane focus, `Space` toggles the bottom commit detail panel in one-line log mode (even for directories) and is disabled in detailed log mode.
- Pressing `/` in right-pane focus starts incremental, case-insensitive plain substring search across all four scrollable views (`Diff`, `Blame` / `Blame+Date`, `Log Oneline`, and `Log Detail`), falling back to Tree filter when viewing directory `Details / Files` (or when `DiffLoader` is `nil` outside Log mode). Search covers diff line text, blame body plus visible gutter metadata (excluding line numbers and `│`, or body only when narrow), oneline log rows including untruncated subjects, and detailed log text lines (excluding `───` commit separators), detecting and highlighting matches across line-wrap boundaries. Typing previews the first match at or after the starting cursor (wrapping if needed); `Enter` confirms (empty clears), `Esc` cancels and restores prior query and cursor, `n`/`N` jump between matching logical lines (wrapping around and following commit details when open), and `Esc` after confirmation clears search first before returning focus to the Tree pane. Queries clear on file/directory changes or exiting Log mode onto `Details / Files`, and persist across view-mode switches on the same node (including async loads). Matched substrings are highlighted in color mode (active amber background vs inactive yellow background) and unadorned under `--no-color` (tracked via `>` cursor and footer match badge `[current/total]`, `[-/total]`, `[0/0]`, or `[No match]`).
- When `RiskLoader` is provided (default for `git-dirstat tui` / `-i`), risk display is **opt-in** and defaults to `Off` (zero startup history-walk cost, original 4-line right-pane header, plain directory list, and 6-field `s` sort cycle unchanged). Pressing `c` in the Tree pane cycles `Off` → `Badge` → `Badge+Churn` → `Off` (footer shows `[c] Risk`, `[c] Risk:badge`, `[c] Risk:full`). On the first switch away from `Off`, `gitutil.RiskProvider` streams `git -c diff.renames=false ... log --no-merges --ignore-submodules=none --no-ext-diff --no-textconv --root -z --name-only` (with `context.Context` cancellation and non-blocking `Close()`, requiring `git` >= 2.0.0 in `PATH`) asynchronously against an immutable snapshot of changed files and caches the result for the session. In commit-diff mode it scans `FromCommit..ToCommit`; in working-tree mode it scans the last 90 days capped at 200 non-merge commits (annotated via `WindowLabel`). File risk scores (`LOW` ≤ 2, `MED` 3–5, `HIGH` ≥ 6) combine commit count, unique normalized authors, word-boundary `fix`/`revert` subject matches (revert takes precedence so `Revert "fix: ..."` is counted once), and diff size uniformly across all files. Directories roll up exact unique commits/authors and bubble up max score/level plus `HighFiles`/`MedFiles` counts. While active, the Tree pane shows `[!]`/`[~]` badges (plus `Nc/Na` in `Badge+Churn` mode), the right pane reserves an extra header line (`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`) for risk breakdown, directory file lists show churn/risk summaries (or `Top Risk Files` for parent directories without direct files), and `risk` / `commits` are appended to the `s` sort cycle (resetting to `added` when toggled back `Off`). See [tui-risk-guide.md](tui-risk-guide.md) and page 2 (`Risk Scoring`) of the `?` help modal for the full scoring reference.
- When `CommitFilesLoader` is provided (default for `git-dirstat tui` / `-i`), pressing `Enter` in right-pane focus on any committed line (in `l` Oneline Log, `L` Detailed Log including body/meta lines, Blame, or Diff with loaded blame) opens an isolated **Commit Drill-down** view powered by lock-free `gitutil.CommitDiffProvider` (file list via `git log -n 1 -m --first-parent --root --raw --numstat -z` with NUL-framed metadata header `%x00`; single-file patches via `git show -s` with `trimmed+"^{commit}"` peeling and `loadCommitFilePatchCLI` from `filediff.go`; full `Close()` / `Context` cancellation on exit, re-enter, file switch, `w` toggle, and quit without cache pollution). The left pane displays a fully-expanded, repository-wide `Commit Files` tree with `[A]`/`[M]`/`[D]`/`[B]` change-status badges (diffed against the 1st parent, or an empty tree for root commits; merges marked `[Merge]`; capped at 500 entries via `DefaultMaxCommitDrillFiles`), and the right pane displays commit metadata/full message (on directory/root nodes) or the single-commit unified diff (with `[/]` hunk navigation and `/` incremental search). Pressing `Backspace` (from either pane) or `Esc` from the `Commit Files` pane (when no filter is active) returns to the exact prior main view state without loss (restarting any uncached main diff load).
- Pressing `S` outside text input and commit drill-down opens a fixed-size connected-tab **Release Summary Dashboard** modal (`1 Overview` / `2 Authors`, mutually exclusive with `?` Help). `1 Overview` displays instant change-status breakdown (`A`/`M`/`D`/`Binary`), deterministic domain balance (`Code`, `Tests`, `Config/Infra`, `Docs`, `Other/Bin`), `Top Directories` (top 5), and optional risk summary line. `2 Authors` shares the existing single-pass `gitutil.RiskProvider` history scan/cache without enabling `riskMode`, allowing `↑`/`↓` scrolling and `Enter` to filter the Directory Tree by author (composable with `/` path filter, indicated in the Tree title and footer, cleared via `c` inside the modal or 4-stage `Esc` in Tree focus; applying an author filter from Commit List mode returns to `Directory Tree`).
- When `CommitListLoader` or `LogLoader` is provided, pressing `C` toggles the left pane between `Directory Tree` and a **Commit List** mode (`pkg/tui/commit_list.go`) covering the active comparison range. Page 0 loads the latest 100 commits via `CommitListLoader(ctx, 0, 100)` (or falls back to single-shot `LogLoader(".", true, true)` when `CommitListLoader` is `nil`, sharing `logCache[commitListRootLogKey]`). When `Truncated == true` and `CommitListLoader` is configured, pressing `+` loads the next 100 commits and `a` loads all remaining commits (`maxEntries == 0`) from either pane without clearing the existing list, filter, or cursor; appended pages deduplicate by commit hash and allocate a fresh slice so `logCache[commitListRootLogKey]` (used by `L`) is never mutated. Inline status and footer hints display loading/retry/error states, including when a filter matches 0 loaded commits. Rows show short hash, date, `[merge]` badge (backed by `model.LogEntry.IsMerge`, omitting diff stats when `StatsLoaded == false`), sanitized subject, and optional `(+A/-D)` stats. Inside Commit List mode, `/` filters case-insensitively across hash, author, email, subject, and message; `m` toggles merge-only commits; `Esc` unwinds `filter` → `merge-only` → `Directory Tree`; and `Tab` switches focus to the scrollable right-pane preview showing commit metadata, merge notice (`[Merge: N parents, diff vs 1st parent]` / `[Merge]`), wrapped message, and changed files with `[A]`/`[M]`/`[D]`/`[B]` badges (reusing `CommitFilesLoader` and `commitDrillCache`). Pressing `Enter` from either pane opens single-commit drill-down and restores the Commit List cursor, filter, merge-only state, and scroll on exit.
- When `DiffLoader` / `CommitPatchLoader` are provided (default for `git-dirstat tui` / `-i`), pressing `w` in the main Diff view or commit drill-down Diff view toggles native `git diff -w` whitespace-ignoring comparison (ASCII `' '`, `'\t'`, `'\r'`, preserving UTF-8 / full-width spaces; emits `"No non-whitespace changes"` when only whitespace differs). Passing `-w` / `--ignore-all-space` to `git-dirstat tui` / `-i` both applies `-w` to initial tree aggregation and initializes the right-pane Diff view in ignore-whitespace mode (via `Options.IgnoreWhitespace`; subsequent `w` toggles affect only the right-pane Diff view, not tree re-aggregation). Cached separately (`diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`), canceled on supersede/toggle, inherited into drill-down and restored on exit, and indicated by `[ignore-ws]` header and `[w] IgnoreWS` / `[w] IgnoreWS:on` footer hints.
- Pressing `t` in the main Tree pane cycles a 5-stage minor-change threshold filter (`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L` → `Off`) evaluated per leaf file using exact integer percentage comparison (`(Added + Deleted) * 100 >= pct * totalChanges`) or line counts (`Added + Deleted >= minLines`), excluding 0-line binary files while active. It composes with `/` path, `S` author, and `!` signal-only filters without modifying aggregated metrics or auto-expanding collapsed directories, preserves the cursor path when retained, displays hidden counts in the Tree title (`[>=1%: N hidden]`) and footer (`Min: >=1% (N hidden)`, `[t] Min`), and unwinds via the 3rd stage of Tree-focus `Esc`.
- In 2-pane mode (`width >= 80`), pressing `<` / `>` outside text inputs and modals narrows/widens the left pane by `4` columns (`paneWidthStep = 4`, shared `paneWidthOffset` across main and commit drill-down views) clamped to `[20, width - 10 - 5]`, and pressing `=` resets the offset to `0`. Presses already pinned at a clamp wall leave `paneWidthOffset` untouched without triggering redundant relayouts; narrow 1-pane mode (`< 80` cols) ignores the keys while preserving `paneWidthOffset` for restoration when widened. Non-zero offsets are shown as `Width: ±N` in the status bar (non-search states), and `[</>] Width` is appended as a priority-3 footer hint.
- Added diff lines (`+`) in both main Diff and commit drill-down views highlight attention keywords using case-sensitive word-boundary matching (`pkg/model/signals.go`): **High** (`FIXME`, `HACK`, `XXX`, `BUG`, `TEMP`, `panic(`) in bold white on red background and **Warn** (`TODO`) in bold white on amber background (`search match > signal > base` priority; unadorned under `--no-color`). Counts appear in the `Diff:` header (`Signals: ...`), and `{` / `}` jump between signal lines (wrapping around). When `SignalLoader` is provided (default for `git-dirstat tui` / `-i`), pressing `!` in the Tree pane cycles `Off` (default; zero scan cost) → `Badge` (`[!N]` when High is present, `[?N]` when Warn-only) → `Only` (filters tree to signal-bearing files, auto-expanding matching dirs; 4th-stage `Esc` returns to `Badge`) → `Off`. On first activation, `gitutil.SignalProvider` streams `git diff -p -U0` / `git diff-tree -p -U0` (honoring `-w` and `PathFilter`, skipping binary and deleted files, handling >64KB lines safely, and canceling cleanly via `context.Context`).
- The TUI footer uses a fixed **2-row layout** across main, commit drill-down, Commit List mode (`C`), and `/` text-input views: Row 1 shows status/context (`Sort:`, `Filter:`, `Author:`, `Min:`, `Risk:`, `Signals:` / `Scanning signals...`, `Width:`, `Focus:`, `IgnoreWS: on`, `Highlight: off`, active search badge, or input prompt); Row 2 displays priority-fitted keybinding hints with `[?] Help  [Q] Quit` (or `[Ctrl+C] Quit` during input) permanently pinned to the right edge. When terminal width is tight, lower-priority hints are omitted whole with a single trailing ellipsis rather than truncated mid-token. The layout height budget fits `80x24` without shrinking panes (note: in main `focusDetail` at `80x24`, long unwrapped tree entries may wrap within the 24-column outer / 20-column inner left pane).
