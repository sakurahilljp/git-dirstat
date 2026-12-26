# Software Design Document: git-dirstat

> Japanese version: [software-design.ja.md](software-design.ja.md)

## 1. Introduction

### 1.1 Purpose
This document specifies the software architecture, modular decomposition, data models, and internal control flows for `git-dirstat`, a command-line tool that inspects changes in Git repositories and aggregates modifications by directory. It provides technical design specifications based on [`docs/git-dirstat-spec.md`](git-dirstat-spec.md).

### 1.2 Design Goals & Principles
- **Pure Go & Zero CGO Dependencies**: Operates as a completely self-contained static binary without requiring the native `git` CLI or external C libraries installed on the host machine.
- **Unidirectional Pipeline Architecture**: Adheres to a clean, decoupled data pipeline: `CLI Input Resolution -> Git Diff Extraction -> Path Normalization & Depth Aggregation -> Presentation Formatting`.
- **Strict Git Semantic Fidelity**: Faithfully mirrors Git's standard range notations (`..`, `...`), merge base computation, and working tree diff mechanics (combining staged and unstaged changes while ignoring untracked files).
- **Deterministic Error & Exit Code Contracts**: Strictly enforces exit codes (`0` for success, `1` for Git/runtime errors, `2` for user input errors) to ensure seamless integration into shell scripts and CI/CD pipelines.

---

## 2. System Architecture & High-Level Design

### 2.1 Layered Architecture
The application is structured into five primary layers: the CLI Layer, Core Engine Pipeline, Domain Models, Presentation Layer, and Interactive TUI Layer.

```mermaid
flowchart TD
    subgraph CLI Layer
        Main["main.go: Entry point & Exit Code mapping"]
        CmdRoot["cmd/root.go: Cobra command definition & execution"]
        CmdArgs["cmd/args.go: Positional & flag argument parsing"]
        CmdChurn["cmd/churn.go: Churn & hotspot subcommand"]
        CmdTUI["cmd/tui.go: Interactive TUI subcommand & provider wiring"]
    end

    subgraph Core Engine Pipeline
        GitRepo["pkg/gitutil/repo.go: Repository discovery & validation"]
        GitResolve["pkg/gitutil/resolver.go: Revision, merge-base & range label resolution"]
        PathFilter["pkg/filter/filter.go: Pre-filtering target & exclude patterns"]
        GitDiff["pkg/gitutil/diff.go: Concurrent streaming commit & working tree diff extraction"]
        GitWalk["pkg/gitutil/walker.go: Commit history traversal for churn analysis"]
        GitFileDiff["pkg/gitutil/filediff.go: On-demand single-file unified diff provider"]
        GitBlame["pkg/gitutil/blame.go: Full-file blame & commit detail provider"]
        GitLog["pkg/gitutil/log.go: Path commit history provider"]
        GitRisk["pkg/gitutil/risk.go: Async churn/author risk analyzer"]
        GitCommitDiff["pkg/gitutil/commit_diff.go: Single-commit drill-down provider"]
        Aggregator["pkg/aggregator/aggregator.go: StreamAggregator bucket aggregation"]
        TreeAgg["pkg/aggregator/tree.go: TreeAggregator hierarchical tree aggregation"]
        ChurnAgg["pkg/aggregator/churn_aggregator.go: ChurnAggregator frequency & churn accumulation"]
    end

    subgraph Presentation Layer
        FmtTable["pkg/formatter/table.go: Table output & ANSI color control"]
        FmtJSON["pkg/formatter/json.go: JSON schema encoder"]
        FmtDelimited["pkg/formatter/delimited.go: CSV & TSV encoder"]
        FmtMarkdown["pkg/formatter/markdown.go: GitHub Flavored Markdown table"]
        FmtTree["pkg/formatter/tree.go: Unicode hierarchical tree view"]
        FmtChurn["pkg/formatter/churn*.go: Churn table, JSON, markdown & CSV/TSV"]
    end

    subgraph Interactive TUI Layer
        TUIApp["pkg/tui/app.go: Interactive terminal tree, diff, blame & log browser"]
        TUIDrill["pkg/tui/commit_drill.go: Isolated single-commit drill-down view"]
        TUISummary["pkg/tui/summary_modal.go: Tabbed release summary & author filter modal"]
        TUIFooter["pkg/tui/footer.go: Two-row status & priority-fitted keybind footer"]
        TUIStyles["pkg/tui/styles.go: Lipgloss style definitions"]
    end

    subgraph Domain Models
        Model["pkg/model: FileDiff, FilePatch, FileBlame, PathLog, CommitFilesReport, Entry, Summary, Report, TreeReport, ChurnReport, RiskReport, ReleaseSummary, ExitCodeError, Config"]
    end

    Main --> CmdRoot
    CmdRoot --> CmdArgs
    CmdRoot --> CmdChurn
    CmdRoot --> CmdTUI
    CmdRoot --> GitRepo
    GitRepo --> GitResolve
    CmdRoot --> Aggregator
    CmdRoot --> TreeAgg
    CmdChurn --> ChurnAgg
    CmdTUI --> TreeAgg
    CmdTUI --> GitFileDiff
    CmdTUI --> GitBlame
    CmdTUI --> GitLog
    CmdTUI --> GitRisk
    CmdTUI --> GitCommitDiff
    CmdTUI --> TUIApp
    TUIApp --> TUIDrill
    TUIApp --> TUISummary
    TUIApp --> TUIFooter
    TUIApp -.-> TUIStyles
    TUIDrill -.-> TUIFooter
    TUIDrill -.-> TUIStyles
    TUISummary -.-> TUIStyles
    TUIFooter -.-> TUIStyles
    GitCommitDiff --> GitFileDiff
    GitCommitDiff --> TreeAgg
    Aggregator --> PathFilter
    TreeAgg --> PathFilter
    ChurnAgg --> PathFilter
    PathFilter -.-> GitDiff
    GitResolve --> GitDiff
    GitDiff -->|Stream callback: FileDiff| Aggregator
    GitDiff -->|Stream callback: FileDiff| TreeAgg
    GitWalk -->|Stream callback: Commit diffs| ChurnAgg
    Aggregator --> FmtTable
    Aggregator --> FmtJSON
    Aggregator --> FmtDelimited
    Aggregator --> FmtMarkdown
    TreeAgg --> FmtTree
    ChurnAgg --> FmtChurn
    TreeAgg --> TUIApp

    GitDiff -.-> Model
    GitWalk -.-> Model
    GitFileDiff -.-> Model
    GitBlame -.-> Model
    GitLog -.-> Model
    GitRisk -.-> Model
    GitCommitDiff -.-> Model
    Aggregator -.-> Model
    TreeAgg -.-> Model
    ChurnAgg -.-> Model
    FmtTable -.-> Model
    FmtJSON -.-> Model
    FmtDelimited -.-> Model
    FmtMarkdown -.-> Model
    FmtTree -.-> Model
    FmtChurn -.-> Model
    TUIApp -.-> Model
```

### 2.2 Pipeline Data Flow

```text
[CLI Arguments & Flags]
       │
       ▼ (cmd.ParseAndValidate)
[model.Config: TargetPath, Depth, Sort, Reverse, Exclude, Format, Workers, ShowPercent, ShowGraph, Tree, Interactive, NoColor, CommitOpts]
       │
       ▼ (gitutil.OpenRepository)
[RepositoryContext: Repo, RepoRoot]
       │
       ▼ (cmd.resolveExcludePatterns: .git-dirstat-ignore fallback)
[Config.Exclude: file-based patterns + CLI -e patterns]
       │
       ▼ (gitutil.ResolveCommits)
[ResolvedCommits: baseCommit, toCommit, isWorkingTree]
       │
       ▼ (aggregator.NewStreamAggregator & PathFilter)
[filter.PathFilter: TargetPrefix, ExcludePatterns]
       │
       ▼ (gitutil.DiffCommitsStream / DiffWorkingTreeStream with DiffOptions{PathFilter, Workers})
[Stream callback: model.FileDiff (individual patch GC)]
       │
       ▼ (aggregator.Consume on-the-fly)
[model.Report: Target, Depth, Summary, []Entry]
       │
       ▼ (formatter.Format)
[Standard Output: Table / JSON / CSV / TSV / Markdown / Tree]
```

---

## 3. Detailed Package & Module Design

### 3.1 `cmd` Package (CLI Interface)
- **Responsibilities**:
  - Command-line flag parsing, validation, and default value assignment using Cobra.
  - Processing commit specifications and positional arguments.
  - Enforcing mutual exclusivity and syntax correctness.
- **Key Modules**:
  - `cmd/root.go`: Initializes the root Cobra command (`NewRootCommand`). Resolves CLI version via `resolveVersion` (link-time `-ldflags` override with `debug.ReadBuildInfo()` module version / VCS revision fallback). Supports `--format tree`, `--tree`, and interactive `-i / --interactive` flags. Dispatches execution to standard aggregation, tree formatter, or interactive TUI.
  - `cmd/args.go`:
    - Separates commit arguments from `-- <target-path>` using `cmd.ArgsLenAtDash()`.
    - Prohibits simultaneous specification of `-t / --target` and `-- <target-path>` (Exit Code 2).
    - Parses 0-arg, 1-arg (`<commit>`), 2-arg (`<c1> <c2>`), two-dot (`..`), and three-dot (`...`) ranges. Automatically defaults omitted sides (e.g., `..feature`, `main..`) to `HEAD`.
    - Loads external exclude pattern files specified via `--exclude-from` via `filter.LoadPatternsFromFile`, placing file-based patterns before CLI `-e` / `--exclude` patterns in `Config.Exclude`. Non-existent or unreadable files fail immediately with Exit Code 2.
    - Provides `resolveExcludePatterns` (called after `gitutil.OpenRepository` in `cmd/root.go`, `cmd/tui.go`, and `cmd/churn.go`) to automatically load `<repoRoot>/.git-dirstat-ignore` when `--exclude-from` is not explicitly specified (prepending default-file patterns ahead of CLI `-e` patterns). Subdirectory ignore files are not loaded; unreadable files or directories fail with Exit Code 2.
    - Enforces `--depth >= 1`, `--workers >= 0` (`1` = serial, `0` = auto-scale to CPU cores), valid sort fields (`files`, `added`, `deleted`, `net`, `path`, `percent`), and supported formats (`table`, `json`, `csv`, `tsv`, `markdown`, `tree`).
  - `cmd/churn.go`: Initializes the `churn` / `hotspot` subcommand. Validates time filters (`--since`, `--until`), walk depth, history count (`-n`), and options (`--fast`, `--no-merges`, `--first-parent`, `--top`). Mirrors `cmd/args.go` file-before-CLI exclude pattern precedence.
  - `cmd/tui.go`: Initializes the `tui` subcommand. Enforces active terminal detection on `os.Stdin` via `isatty` before initializing the interactive terminal UI, constructs `FileDiffProvider`, `FileBlameProvider`, `FileLogProvider`, `RiskProvider`, and `CommitDiffProvider` (managing lifecycle via `defer Close()` for the four providers that open independent `*git.Repository` handles: `FileBlameProvider`, `FileLogProvider`, `RiskProvider`, and `CommitDiffProvider`), and injects their loaders into `tui.Run`.

### 3.2 `pkg/model` Package (Domain Entities)
- **Responsibilities**: Defines immutable data models, configuration structs, and domain errors shared across packages, with zero external dependencies.
- **Key Types**:
  - `Config`: Validated execution configuration (including `Workers`, `ShowPercent`, `ShowGraph`, `Tree`, `Interactive`, `NoColor`).
  - `CommitOptions`: Parsed commit range type (`CommitSpecType`) and ref strings.
  - `FileDiff`: Granular file-level modifications (`Path`, `Added`, `Deleted`, `IsBinary`, `Status` via `FileChangeStatus`: `A`/`M`/`D`).
  - `Entry`: Directory bucket metrics (`Path`, `IsRoot`, `Files`, `Added`, `Deleted`, `Net`, `Percent`).
  - `Summary`: Overall totals (`TotalFiles`, `TotalAdded`, `TotalDeleted`, `Net`).
  - `Report`: Top-level report containing target, depth, summary, and entries.
  - `TreeNode` & `TreeReport`: Hierarchical directory tree structure for tree formatter and TUI browser (including `Percent`, `Status`, `IsBinary`, `FileDiffs`).
  - `FilePatch`, `BlameLine`, `SourceBlameLine`, `CommitInfo`, `FileBlame`, `LogEntry`, `PathLog`, `CommitFilesReport` (`pkg/model/diff.go`): Domain models for on-demand unified diff previews, full-file blame alignment, commit detail panels, commit history logs, and single-commit drill-down views.
  - `RiskLevel`, `NodeRisk`, `AuthorSummary`, `RiskReport` (`pkg/model/risk.go`): Models and pure scoring helpers (`ClassifyCommitSubject`, `ComputeFileRiskScore`, path normalizers) for churn/author risk evaluation.
  - `DomainCategory`, `DomainStat`, `TopDirStat`, `StatusBreakdown`, `ReleaseSummary` (`pkg/model/summary.go`): Models and pure classification/summary builder (`ClassifyFileDomain`, `BuildReleaseSummary`) for the TUI Release Summary Dashboard.
  - `ChurnConfig`, `ChurnEntry` & `ChurnReport`: Models representing commit frequency, cumulative lines modified, and hotspot ranks.
  - `ExitCodeError`: Carries integer exit codes (`1` or `2`) conforming to Go's `error` interface.

### 3.3 `pkg/filter` Package (Pre-filtering)
- **Responsibilities**: Provides fast target boundary matching and `.gitignore`-compatible exclusion checks (powered by `doublestar/v4` with brace expansion disabled and per-file last-match-wins negation) used by the git engine to skip unneeded diff computations, as well as pattern file loading.
- **Key Modules**:
  - `filter.go`:
    - `PathFilter`: Pre-compiles exclude patterns into validated `ignoreRule` entries (`doublestar.ValidatePattern`) and evaluates target directory prefix (with leading `/` normalization) and exclusion rules using reverse-order short-circuiting (last match wins).
    - `ShouldProcess(path)`: Evaluates single path inclusion.
    - `ShouldProcessChange(from, to)`: Evaluates change pairs, safely handling file moves/renames across target boundaries.
    - `LoadPatternsFromFile(filePath)`: Reads `.gitignore`-compatible patterns from an external file line-by-line, skipping empty lines and column-0 `#` comments and stripping unescaped trailing spaces while preserving escapes (`\#`, `\!`, `\ `).

### 3.4 `pkg/gitutil` Package (Git Engine)
- **Responsibilities**: Interacts with Git repositories via `go-git/v5` without spawning external processes.
- **Key Modules**:
  - `pkg/gitutil/filediff.go`:
    - `FileDiffProvider`: Thread-safe (`sync.Mutex`) on-demand single-file unified diff generator supporting both commit-to-commit and working-tree comparisons using `go-git` (`utils/diff.Do` + `plumbing/format/diff.UnifiedEncoder`). Provides `Load` and `LoadWithOptions(path, ignoreWhitespace)` (line-oriented ASCII whitespace normalization restoring original text and exact hunk line numbers).
    - Enforces binary detection, 2 MiB per-side file size limit, 2,000-line output truncation, and safe repository-root path validation for working tree reads.
  - `pkg/gitutil/blame.go`:
    - `FileBlameProvider`: Pure-Go (`git.Blame`) single-file blame, full-file source alignment, and commit message loader opening an independent `*git.Repository` handle with its own `sync.Mutex` (plus `Load`, `LoadCommit`, and `Close`) to avoid `go-git` `ObjectStorage` data races alongside `FileDiffProvider`.
    - Enforces empty-file shortcut, 1 MiB file size limit, binary detection, streaming 5,000-line limit, and shared safe disk path validation (`resolveSafeRepoPath`).
  - `pkg/gitutil/commit_diff.go`:
    - `CommitDiffProvider`: Lazy-opening, mutex-guarded (`sync.Mutex` + `Close()`) pure-Go single-commit drill-down loader. Computes repository-wide changed files (`LoadCommitFiles`, diffed against 1st parent or an empty tree for root commits, capped at 500 entries, constructing a fully-expanded `model.TreeReport` via `pkg/aggregator`) and single-file unified diffs (`LoadCommitFilePatch` / `LoadCommitFilePatchWithOptions`, reusing `diffTreesForFile` from `filediff.go`).
  - `pkg/gitutil/log.go`:
    - `FileLogProvider`: Pure-Go commit history loader for root, directory, and file paths opening an independent `*git.Repository` handle with its own `sync.Mutex` (`Load`, `RangeLabel`, `Close`). Walks `HEAD` (`repo.Log` with `LogOrderCommitterTime` and `PathFilter`) in working-tree mode, and enforces exact DAG range filtering (`reachable(ToCommit) \ reachable(FromCommit)` with lazily cached base exclusions and `object.DiffTree` path checks) in commit-diff mode. Caps results at 100 commits by default (`DefaultMaxLogEntries`), optionally computes commit-wide statistics (`Commit.Stats()`), includes merge commits, and rejects path traversal inputs.
  - `pkg/gitutil/risk.go`:
    - `RiskProvider`: Pure-Go asynchronous churn/author risk analyzer that opens an independent `*git.Repository` handle lazily on the first non-empty `Load` call with its own `sync.Mutex` (`Load`, `Close`, guarding calls after `Close`). Inspects only `object.DiffTree` (no patch generation) in a single pass per commit over non-merge commits in `FromCommit..ToCommit` (commit-diff mode) or the last 90 days capped at 200 non-merge commits (working-tree mode), restricting inspection to an immutable file-change snapshot extracted prior to `tui.Run` (`collectTreeFileChanges`). Uses `model.ClassifyCommitSubject`, `model.ComputeFileRiskScore`, and shared `model.NormalizeRiskFilePath`/`NormalizeRiskDirPath` (`pkg/model/risk.go`), prefers real author display names over email-only entries, and computes exact unique commit/author rollups and max risk/file counts for ancestor directories via `walkAncestorDirs`.
  - `repo.go`:
    - `OpenRepository(startPath)`: Discovers `.git` upward from CWD with `DetectDotGit: true` and `EnableDotGitCommonDir: true` (guaranteeing seamless compatibility with `git worktree` environments by traversing `commondir` references).
    - Verifies `repo.Head()`. If `.git` is not found or repository has zero commits, terminates with Exit Code 1.
  - `resolver.go`:
    - Resolves revisions (short/full SHA hashes, tags, branches, `HEAD~n`) via `repo.ResolveRevision()`.
    - Computes merge bases for three-dot ranges (`...`) using `c1.MergeBase(c2)`. If no common ancestor exists, fails with Exit Code 1.
    - Provides `FormatComparisonRange(repo, opts, resolved)` to generate human-readable comparison-range header annotations (with branch/tag lookup and shortened SHAs) for the TUI.
  - `diff.go`:
    - `DiffCommitsStream(fromCommit, toCommit, opts DiffOptions, consumer DiffConsumer)`: Streams tree diffs using `opts.PathFilter` for pre-filtering before calling `change.Patch()`, completely eliminating bulk memory spikes. Executes diff extraction concurrently with `golang.org/x/sync/errgroup` bounded by `opts.Workers` (`<= 0` resolves to `runtime.GOMAXPROCS(0)`), delivering results through a buffered channel to the single consumer goroutine so patches are processed and garbage collected incrementally.
    - `DiffWorkingTreeStream(repo, headCommit, repoRoot, opts DiffOptions, consumer DiffConsumer)`: Traverses `wt.Status()` using the same `DiffOptions` (`PathFilter`, `Workers`) and `errgroup` worker pool. Employs chunked buffer streaming (`countLinesFromReader`) for new/deleted files, and stream comparison for binary files, preventing large file allocations.
    - Backward-compatible wrappers `DiffCommits` and `DiffWorkingTree` retain support for legacy buffered consumers.
  - `walker.go`:
    - `WalkCommitHistoryStream(repo, opts, filter, consumer)`: Traverses commit graph history applying `--since`, `--until`, `--max-count`, `--no-merges`, and `--first-parent` filters for churn analysis.

### 3.5 `pkg/aggregator` Package (Streaming Aggregation & Filtering)
- **Responsibilities**: Transforms streaming file diffs into grouped, normalized, and deterministically sorted bucket entries.
- **Key Capabilities**:
  - **Streaming Accumulator (`StreamAggregator`)**:
    - Accumulates metrics on-the-fly via `Consume(model.FileDiff)` with $O(D)$ memory complexity ($D$ = number of unique directory buckets).
    - Backward-compatible `Aggregate(diffs, opts)` delegates to `StreamAggregator`.
  - **Hierarchical Tree Accumulator (`TreeAggregator`)**:
    - Builds a recursive directory tree (`*model.TreeNode`) representing nested folders with aggregated subtree metrics.
  - **Code Churn Accumulator (`ChurnAggregator`)**:
    - Aggregates per-commit touches, tracking commit counts, unique files, and cumulative line churn per directory.
  - **Target Normalization & Boundary Check (`NormalizeTarget`)**:
    - Converts CWD-relative target paths to clean repository-root-relative paths.
    - Discards files outside the target path boundary before aggregation.
  - **Depth Slicing & Root File Handling (`getBucketKey`)**:
    - Splits paths relative to target by `/`.
    - Files located directly inside the target directory without subdirectories are grouped into root files (`is_root: true`).
    - Files in subdirectories are sliced up to `--depth` segments and suffixed with `/`.
  - **Metrics Accumulation**:
    - Tracks unique file sets per bucket (`map[string]struct{}`).
    - Sums `Added`, `Deleted`, and computes signed delta `Net = Added - Deleted`.
  - **Deterministic Sorting (`sortEntries`, `sortTreeNodes`, `sortChurnEntries`)**:
    - `sortEntries` (`aggregator.go`): Sorts flat reports descending by numeric fields (`added`, `deleted`, `net`, `files`, `percent`) with ascending alphabetical tie-breaking on `path`, or ascending when sorting by `path`.
    - `sortTreeNodes` (`tree.go`): Sorts hierarchical tree children with directories placed before files, then descending by numeric fields (`added`, `deleted`, `net`, `files`, `percent`) with ascending `name` tie-breaking, or ascending by `name` when sorting by `path`.
    - `sortChurnEntries` (`churn_aggregator.go`): Sorts churn reports descending by numeric fields (`commits`, `churn`, `files`, `added`, `deleted`, `percent`) or ascending by `path`. Ties on `commits` break by `churn` then `path`; ties on `churn` break by `commits` then `path`; other numeric fields tie-break directly on `path`.
    - Reverses order when `--reverse` (`-r`) is active.

### 3.6 `pkg/formatter` Package (Presentation)
- **Responsibilities**: Renders `model.Report`, `model.TreeReport`, and `model.ChurnReport` into target output formats implementing the `Formatter` or `ChurnFormatter` interfaces.
- **Key Modules**:
  - `table.go`: Dynamically computes column widths, supports ANSI colors, percent columns, and proportional inline bar graphs (`--stat`).
  - `json.go`: Produces schema-compliant JSON representations.
  - `delimited.go`: Generates RFC 4180 compliant CSV or TSV streams.
  - `markdown.go`: Renders GitHub Flavored Markdown tables with code-spanned paths and bold summary totals.
  - `tree.go`: Renders hierarchical Unicode trees (`├──`, `└──`) with metric columns and proportional bar graphs.
  - `churn_*.go`: Specialized formatters (Table, JSON, CSV, TSV, Markdown) for code churn and hotspot reports.

### 3.7 `pkg/tui` Package (Interactive Terminal UI)
- **Responsibilities**: Provides an interactive terminal UI powered by `bubbletea` to explore and drill down the directory diff hierarchy and inspect colored single-file diffs.
- **Key Capabilities**:
  - **Terminal Protection**: TTY detection is performed on `os.Stdin` via `isatty.IsTerminal()` / `isatty.IsCygwinTerminal()` in `cmd/tui.go`; fails cleanly with Exit Code 2 in non-interactive pipelines.
  - **Navigation & Exploration**: Supports keyboard controls (`↑`/`↓`/`j`/`k` for selection, `Enter`/`Space`/`→` to toggle expand/collapse on directory branches, `←`/`h` for collapsing/parent jump).
  - **Comparison Range Header (`Options.RangeLabel`)**: `cmd/tui.go` injects `gitutil.FormatComparisonRange(repo, opts, resolved)` (pure Go via `go-git`) into the top TUI header, displaying working-tree branch/tag info, commit ranges (`..` / `...`), and shortened SHAs with deterministic tag lookup, ANSI sanitization, and style-safe plain-width truncation (`headerRangeStyle` / `--no-color`).
  - **On-Demand Colored Diff Preview & Hunk Jump**: Automatically fetches plain unified diffs asynchronously via `Options.DiffLoader` (injected from `cmd/tui.go` using `gitutil.FileDiffProvider`), caches results, guards against stale responses with a monotonic sequence counter, wraps lines by display width before applying `lipgloss` styles, and honors `--no-color`. Supports `]`/`[` hunk (`@@`) navigation with wrap-around and top-of-viewport alignment. Falls back to line-count summaries when `DiffLoader` is `nil`.
  - **Full-File Blame View, Line Sync & Commit Detail Panel**: Toggleable pure-Go full-file blame view (`b` key for `Blame+Date` with `YYYY-MM-DD`, `B` for compact `Blame` without dates) via `Options.BlameLoader` backed by `gitutil.FileBlameProvider`, aligning working-tree files against `HEAD` blame (marking uncommitted lines `(local)` in green) and showing target commits in commit-diff mode (deleted fallback `[deleted]`), highlighting lines sharing the active line's commit ID (or `(local)` group) with `colorSameCommit` (or `*` under `--no-color`), toggleable ON/OFF in right-pane Blame focus via `h` (default ON, session-persistent, `[h] Highlight` / `[h] Highlight:off` footer hint, keeping active cursor and `K`/`J` block jumping intact). Switching between Diff and Blame/Blame+Date synchronizes the cursor to the corresponding source line number (deferring across async loads via `pendingLineSync`, centering viewport context, and yielding to active right-pane search queries). Both Diff and Blame modes share a logical line cursor (bold active line with selection background `colorSelected`, or `>` marker under `--no-color`, initial line 0) and a `Space`-toggled bottom commit detail panel (up to 14 rows, `Options.CommitLoader`) that fetches and auto-follows commit messages on demand.
  - **Commit Log View (`l` / `L`)**: Toggleable pure-Go commit history view via `Options.LogLoader` backed by `gitutil.FileLogProvider` (`l` for one-line commits with `Space` commit detail panel support; `L` for detailed commits with full message and commit-wide stats). Supports root, directory, and file nodes, persists across tree selection changes, caches by `(path, isDir, includeStats)` while reusing cached detail entries for one-line mode, and guards against stale async responses.
  - **Dynamic Pane Focus & Scrolling**: Pressing `Tab` switches focus between the Tree pane and the Diff pane backed by `bubbles/viewport` (`j`/`k`, `u`/`d`, `PgUp`/`PgDn`, `g`/`G`, `Esc`). At `80–159` cols, pane ratios dynamically toggle between `60:40` (Tree focused) and `30:70` (Detail focused); at `>=160` cols, pane widths remain fixed (`min(width * 32 / 100, 68)` left, remainder right) so focus switches do not trigger width shifts or viewport reflows.
  - **Right-Pane Incremental Search**: Pressing `/` in right-pane focus launches case-insensitive plain substring search across `Diff`, `Blame`/`Blame+Date`, `Log Oneline`, and `Log Detail` views (falling back to tree filter on non-searchable `Details / Files`), with wrap-aware rune-span highlighting (`searchMatchActiveStyle` / `searchMatchStyle`, unadorned under `--no-color`), `n`/`N` match jumping with wrap-around, 2-stage `Esc` clear-then-unfocus, and query persistence across mode switches on the same node.
  - **Interactive Sorting**: Pressing `s` dynamically re-sorts tree nodes by metrics without re-computing diffs.
  - **Churn / Author Risk Indicators (`Options.RiskLoader`)**: Opt-in 3-stage mode (`riskModeOff` → `riskModeBadge` → `riskModeFull`) toggled via `c` in the Tree pane, defaulting to `Off` so startup incurs zero history-walk cost and existing Tree/right-pane layout and 6-field `s` sort cycle remain unchanged. First activation launches `RiskLoader` asynchronously and caches results via `riskLoadedMsg` (silently caching if toggled back `Off` mid-flight, re-sorting automatically when active and `SortField` is `risk` or `commits` while preserving the selected node path). While active, displays `[!]` (HIGH) and `[~]` (MED) badges in the Tree pane (plus `Nc/Na` counts in `Badge+Churn` mode), reserves a 5th right-pane header line (`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`) when `contentHeight > 5`, renders risk/churn summaries and `Top Risk Files` in directory views, and appends `risk` / `commits` to the `s` sort cycle (resetting to `added` when toggled `Off`). The `?` help modal provides a fixed-size connected-tab overlay (`1 Keybindings` ⇄ `2 Risk Scoring`, switched via `Tab`/`Shift+Tab`/`←`/`→`/`h`/`l`/`1`/`2`) summarizing the scoring rules alongside [tui-risk-guide.md](tui-risk-guide.md). Safe plain-tail truncation prevents splitting ANSI escapes, and `--no-color` omits all ANSI styling.
  - **Single-Commit Drill-Down (`Options.CommitFilesLoader` / `Options.CommitPatchLoader`)**: Pressing `Enter` on any committed line in `focusDetail` (`l`/`L` Log, Blame, or Diff with loaded blame) switches into an isolated `commitDrillState` (`pkg/tui/commit_drill.go`) backed by lazy, mutex-guarded `gitutil.CommitDiffProvider` (`pkg/gitutil/commit_diff.go`, reusing `diffTreesForFile` from `filediff.go`). Shows a repository-wide, fully-expanded `Commit Files` tree with `[A]`/`[M]`/`[D]`/`[B]` badges (propagated via `FileDiff.Status` / `TreeNode.Status`) on the left and commit metadata/message or single-commit unified diff (with hunk navigation and incremental search) on the right, using session caches and sequence counters. Exiting via `Backspace` or left-pane `Esc` discards `m.drill` and restores the main view losslessly.
  - **Release Summary Dashboard & Author Filter (`S` key)**: Implemented in `pkg/tui/summary_modal.go` and `pkg/model/summary.go`, sharing `renderModalTabBar` with the `?` Help modal. `1 Overview` computes status breakdown, domain balance (`ClassifyFileDomain`), and top 5 directories instantly from `TreeReport`; `2 Authors` reuses `RiskProvider`'s single-pass `RiskReport.Authors` cache (without enabling `riskMode`) and supports `Enter` author filtering combined with `/` path filtering and `t` threshold filtering (`Esc` unwinds path filter → author filter → threshold filter).
  - **Whitespace-Ignore Toggle (`w`) & Threshold Filter (`t`)**: `Options.DiffLoaderWithOptions` / `Options.CommitPatchLoaderWithOptions` back the `w` toggle with separate session caches (`diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`), stale-response guards, and drill-down inheritance/restoration. `thresholdMode` (`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`) filters leaf nodes in `rebuildVisibleNodes()` via `nodeMatchesActiveFiltersWithThreshold` without altering aggregated totals or auto-expanding directories, reporting hidden counts via `countThresholdHiddenFiles`.
  - **Two-Row Footer (`pkg/tui/footer.go`)**: Renders a fixed 2-row footer across main, drill-down, and `/` input views (Row 1 status bar using `statusBarStyle`; Row 2 priority-fitted keybinding bar using `keyHintBarStyle` via `formatKeyHintRow` with right-pinned `[?] Help  [q] Quit` / `[Ctrl+C] Quit` and whole-item omission on narrow terminals). `adjustScroll()` computes visible rows from `paneDimensions()` so scroll tracking aligns with the rendered tree height.

---

## 4. Process Flow & Sequence

### 4.1 End-to-End Execution Sequence

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant Main as main.go
    participant Cmd as cmd/root & args
    participant Agg as pkg/aggregator (StreamAggregator)
    participant Fltr as pkg/filter (PathFilter)
    participant Git as pkg/gitutil
    participant Fmt as pkg/formatter

    User->>Main: Execute git-dirstat [OPTIONS] [ARGS]
    Main->>Cmd: Execute()
    Cmd->>Cmd: ParseAndValidate()
    alt Invalid Arguments or Conflicting Flags
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: Output to stderr & os.Exit(2)
    end

    Cmd->>Git: OpenRepository() (discover .git)
    alt Repository Not Found or Empty Repo
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: Output to stderr & os.Exit(1)
    end

    Cmd->>Cmd: resolveExcludePatterns() (.git-dirstat-ignore fallback)
    alt Unreadable Default Ignore File
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: Output to stderr & os.Exit(2)
    end

    Cmd->>Git: ResolveCommits() (resolve refs & merge base)
    alt Broken Ref or No Merge Base in 3-dot Range
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: Output to stderr & os.Exit(1)
    end

    Cmd->>Agg: NewStreamAggregator(opts)
    Agg->>Fltr: NewPathFilter(targetPrefix, exclude)
    Cmd->>Agg: agg.PathFilter()
    Agg-->>Cmd: pathFilter

    alt Zero Arguments (Working Tree vs HEAD)
        Cmd->>Git: DiffWorkingTreeStream(repo, headCommit, repoRoot, DiffOptions{PathFilter, Workers}, agg.Consume)
    else 1-2 Commit Arguments (Commit vs Commit)
        Cmd->>Git: DiffCommitsStream(fromCommit, toCommit, DiffOptions{PathFilter, Workers}, agg.Consume)
    end

    loop For each changed file
        Git->>Fltr: ShouldProcessChange(from, to)
        alt Out of Target or Excluded
            Git->>Git: Skip patch computation (0 diff CPU/RAM)
        else Relevant File
            Git->>Git: Compute single file patch / stream count lines
            Git->>Agg: consumer(model.FileDiff) (immediate patch GC)
            Agg->>Agg: Bucket metrics accumulation
        end
    end
    Git-->>Cmd: nil (Success)

    Cmd->>Agg: agg.Result()
    Agg->>Agg: Sort entries & calculate summary
    Agg-->>Cmd: model.Report

    Cmd->>Fmt: Format(stdout, report)
    Fmt->>User: Standard Output (Table / JSON / CSV / TSV / Markdown — Tree via TreeAggregator + TreeFormatter)
    Cmd-->>Main: nil (Success)
    Main->>User: os.Exit(0)
```

---

## 5. Error Handling & Exit Code Strategy

Following POSIX conventions and Section 7 of the specification, errors are strictly categorized:

| Exit Code | Classification | Trigger Scenarios | Implementation |
| :---: | :--- | :--- | :--- |
| `0` | **Success** | Successful execution (including zero diffs found). | `os.Exit(0)` |
| `1` | **Git / Runtime Error** | - `.git` repository directory not found<br>- Repository has no commits yet<br>- Unresolvable commit hash, broken tag/branch<br>- No common ancestor in three-dot range | `model.NewRuntimeError(format, ...)` |
| `2` | **User Input Error** | - `--depth < 1` or `--workers < 0`<br>- Invalid `--sort` or `--format` options<br>- Malformed range syntax (e.g., `....`)<br>- Combining range notation with additional commits<br>- Conflicting `-t` and `-- <path>`<br>- Unreadable exclude pattern file (`--exclude-from` or `<repo-root>/.git-dirstat-ignore`)<br>- Running interactive TUI in a non-terminal environment<br>- `churn` input errors (`--top < 0`, `--max-count < 0`, invalid `--since`/`--until`, >1 positional revision arg)<br>- Unrecognized flags (Cobra/pflag errors) | `model.NewInputError(format, ...)` |

- All error messages are written exclusively to `os.Stderr`.
- Cobra's `SilenceErrors: true` and `SilenceUsage: true` are configured so that `main.go` acts as the single source of truth for error reporting and exit code dispatching.

---

## 6. Testing Strategy & Quality Assurance

### 6.1 Test Levels
1. **Unit Testing**:
   - `cmd/`: `args_test.go`, `root_test.go`, `churn_test.go`, `tui_test.go` — validates positional argument permutations, range shorthands, flag validations, version resolution, exclude file loading, TUI wiring, and exit code 2 enforcement.
   - `pkg/filter/`: `filter_test.go` — verifies `.gitignore`-compatible matching, negation rules, escaping, and pattern file loading.
   - `pkg/model/`: `errors_test.go`, `risk_test.go`, `summary_test.go` — tests exit-code error contracts, commit subject classification, risk scoring, domain classification, and release summary building.
   - `pkg/gitutil/`: `gitutil_test.go`, `diff_workingtree_test.go`, `binary_test.go`, `binary_compare_test.go`, `streaming_test.go`, `resolver_additional_test.go`, `resolver_range_test.go`, `filediff_test.go`, `blame_test.go`, `log_test.go`, `risk_test.go`, `commit_diff_test.go`, `walker_test.go` — exercises repository opening, empty repos, revision/range resolution, comparison-range formatting, binary/streaming/concurrent diffs, whitespace-ignored diffs, blame alignment, path logs, risk analysis, single-commit drill-down, and history walking.
   - `pkg/aggregator/`: `aggregator_test.go`, `tree_test.go`, `tree_status_test.go`, `churn_aggregator_test.go` — verifies depth slicing, root file bucketization, tree status propagation, churn accumulation, and deterministic sorting with tie-breaking.
   - `pkg/formatter/`: `formatter_test.go`, `table_additional_test.go`, `markdown_test.go`, `tree_test.go`, `churn_test.go` — asserts output layout across Table, JSON, CSV, TSV, Markdown, Tree, and Churn formats.
   - `pkg/tui/`: `app_test.go`, `commit_drill_test.go`, `summary_modal_test.go`, `diff_ws_threshold_test.go`, `footer_test.go` — tests interactive tree navigation, diff/blame/log rendering, right-pane search, risk mode, commit drill-down, summary modal, whitespace-ignore/threshold toggles, and responsive two-row footer rendering.
2. **Integration Testing (`test/e2e_test.go`, `test/churn_e2e_test.go`, `test/tree_e2e_test.go`)**:
   - Creates isolated Git repositories on disk to test real Git workflows: branch creation, three-dot range merge bases, staged/unstaged changes, untracked exclusion, and CLI exit codes.
   - `test/churn_e2e_test.go`: Verifies historical commit walks, `--since` / `--until` filters, and hotspot metric correctness.
   - `test/tree_e2e_test.go`: Verifies hierarchical ASCII/Unicode branch line generation and recursive depth rendering.

### 6.2 Resource & Concurrency Safety
- File descriptors (`io.ReadCloser`) in diff extraction are explicitly closed upon completion to guarantee zero resource leakage even in large repositories.
- Memory consumption is controlled by streaming diff chunks and avoiding duplicate object tree loads.
