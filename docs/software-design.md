# Software Design Document: git-dirstat

> Japanese version: [software-design.ja.md](software-design.ja.md)

## 1. Introduction

### 1.1 Purpose
This document specifies the software architecture, modular decomposition, data models, and internal control flows for `git-dirstat`, a command-line tool that inspects changes in Git repositories and aggregates modifications by directory. It provides technical design specifications based on [`docs/git-dirstat-spec.md`](git-dirstat-spec.md).

### 1.2 Design Goals & Principles
- **Git CLI Engine & Zero CGO Dependencies**: All Git operations—repository discovery, revision/merge-base resolution, tag collection, core diff extraction, aggregation, churn, commit drill-down, Blame, Commit Detail, Commit Log, Commit List, Risk/Author history, and Added-line Signal scanning views—invoke the external `git` CLI (`>= 2.0.0` required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`) with zero CGO and zero `go-git`/`go-billy`/`sergi/go-diff`/`golang.org/x/sync` dependencies, shipping as a compact static binary (~5.5 MB). All subprocesses use stable machine-readable formats (`symbolic-ref`, `--porcelain`, `-z --format=...`, `--raw`, `--numstat`, `--name-only`, `-p -U0`, `merge-base`, `show-ref --tags -d`) with strict config/environment isolation and `context.Context` cancellation.
- **Unidirectional Pipeline Architecture**: Adheres to a clean, decoupled data pipeline: `CLI Input Resolution -> Git Diff Extraction -> Path Normalization & Depth Aggregation -> Presentation Formatting`.
- **Strict Git Semantic Fidelity**: Faithfully mirrors Git's standard range notations (`..`, `...`), merge base computation, and working tree diff mechanics (combining staged and unstaged changes while ignoring untracked files).
- **Deterministic Error & Exit Code Contracts**: Strictly enforces exit codes (`0` for success, `1` for Git/runtime errors, `2` for user input errors, `130` for signal/context cancellation) to ensure seamless integration into shell scripts and CI/CD pipelines.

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
        GitDiff["pkg/gitutil/diff.go: Streaming commit & working tree diff extraction (git CLI)"]
        GitWalk["pkg/gitutil/walker.go: Commit history traversal for churn analysis"]
        GitFileDiff["pkg/gitutil/filediff.go: On-demand single-file unified diff provider"]
        GitCLI["pkg/gitutil/gitcli.go: Cancelable git CLI helper (porcelain / -z)"]
        GitBlame["pkg/gitutil/blame.go: Full-file blame & commit detail provider (git CLI)"]
        GitLog["pkg/gitutil/log.go: Path commit history provider (git CLI)"]
        GitRisk["pkg/gitutil/risk.go: Async churn/author risk analyzer (git CLI)"]
        GitSignals["pkg/gitutil/signals.go: Streaming added-line signal scanner (git CLI)"]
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
        TUIApp["pkg/tui/app.go, update.go, view.go, tree.go, loaders.go: Core state, event loop, tree & async loaders"]
        TUIDetail["pkg/tui/detail_*.go: Diff, blame, log, nav, search & virtualized viewport"]
        TUIRisk["pkg/tui/risk.go: Risk display mode, header & directory risk rows"]
        TUISignals["pkg/tui/signals.go: Tree-wide added-line signal scan & badges"]
        TUICommitList["pkg/tui/commit_list.go: Left-pane commit list, merge filter & pagination"]
        TUIDrill["pkg/tui/commit_drill.go: Isolated single-commit drill-down view"]
        TUIModals["pkg/tui/help_modal.go, summary_modal.go: Tabbed help, release summary & author filter modals"]
        TUIFooter["pkg/tui/footer.go: Two-row status & priority-fitted keybind footer"]
        TUIStyles["pkg/tui/styles.go, textutil.go: Lipgloss styles, ANSI sanitization & width helpers"]
    end

    subgraph Domain Models
        Model["pkg/model: FileDiff, FilePatch, FileBlame, PathLog, CommitFilesReport, Entry, Summary, Report, TreeReport, ChurnReport, RiskReport, SignalReport, ReleaseSummary, ExitCodeError, Config"]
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
    CmdTUI --> GitSignals
    CmdTUI --> GitCommitDiff
    CmdTUI --> TUIApp
    TUIApp --> TUIDetail
    TUIApp --> TUIRisk
    TUIApp --> TUISignals
    TUIApp --> TUICommitList
    TUIApp --> TUIDrill
    TUIApp --> TUIModals
    TUIApp --> TUIFooter
    TUIApp -.-> TUIStyles
    TUIDrill -.-> TUIFooter
    TUIDrill -.-> TUIStyles
    TUIModals -.-> TUIStyles
    TUIFooter -.-> TUIStyles
    GitCommitDiff --> GitFileDiff
    GitCommitDiff --> TreeAgg
    GitBlame --> GitCLI
    GitLog --> GitCLI
    GitRisk --> GitCLI
    GitSignals --> GitCLI
    GitSignals -.-> PathFilter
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
    GitCLI -.-> Model
    GitBlame -.-> Model
    GitLog -.-> Model
    GitRisk -.-> Model
    GitSignals -.-> Model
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
[model.Config: TargetPath, Depth, Sort, Reverse, Exclude, Format, ShowPercent, ShowGraph, Tree, Interactive, NoColor, IgnoreWhitespace, MinPercent, MinLines, CommitOpts]
       │
       ▼ (gitutil.OpenRepository)
[RepositoryContext: RepoRoot, GitDir, IsBare, HasWorkTree, HeadHash]
       │
       ▼ (cmd.resolveExcludePatterns: .git-dirstat-ignore fallback)
[Config.Exclude: file-based patterns + CLI -e patterns]
       │
       ▼ (gitutil.ResolveCommits)
[ResolvedCommits: HeadHash, FromHash, ToHash, Commit1Hash, IsWorkingTree]
       │
       ▼ (aggregator.NewStreamAggregator & PathFilter)
[filter.PathFilter: TargetPrefix, ExcludePatterns]
       │
       ▼ (gitutil.DiffCommitsStream / DiffWorkingTreeStream with DiffOptions{PathFilter, IgnoreWhitespace})
[Stream callback: model.FileDiff (streaming --raw --numstat -z)]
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
  - `cmd/root.go`: Initializes the root Cobra command (`NewRootCommand`). Resolves CLI version via `resolveVersion` (link-time `-ldflags` override with `debug.ReadBuildInfo()` module version / VCS revision fallback). Supports `--format tree`, `--tree`, and interactive `-i / --interactive` flags. Normalizes `cmd.Context()` and propagates `ctx` to all `gitutil` calls (checking `ctx.Err()` before formatting output). Dispatches execution to standard aggregation, tree formatter, or interactive TUI.
  - `cmd/args.go`:
    - Separates commit arguments from `-- <target-path>` using `cmd.ArgsLenAtDash()`.
    - Prohibits simultaneous specification of `-t / --target` and `-- <target-path>` (Exit Code 2).
    - Parses 0-arg, 1-arg (`<commit>`), 2-arg (`<c1> <c2>`), two-dot (`..`), and three-dot (`...`) ranges. Automatically defaults omitted sides (e.g., `..feature`, `main..`) to `HEAD`.
    - Loads external exclude pattern files specified via `--exclude-from` via `filter.LoadPatternsFromFile`, placing file-based patterns before CLI `-e` / `--exclude` patterns in `Config.Exclude`. Non-existent or unreadable files fail immediately with Exit Code 2.
    - Provides `resolveExcludePatterns` (called after `gitutil.OpenRepository` in `cmd/root.go`, `cmd/tui.go`, and `cmd/churn.go`) to automatically load `<repoRoot>/.git-dirstat-ignore` when `--exclude-from` is not explicitly specified (prepending default-file patterns ahead of CLI `-e` patterns). Subdirectory ignore files are not loaded; unreadable files or directories fail with Exit Code 2.
    - Enforces `--depth >= 1`, valid sort fields (`files`, `added`, `deleted`, `net`, `path`, `percent`), supported formats (`table`, `json`, `csv`, `tsv`, `markdown`, `tree`), `--ignore-all-space` (`-w`), and threshold flags via `parseThresholdFlags` (`--min-percent` in `0`–`100`, `--min-lines >= 0`).
  - `cmd/churn.go`: Initializes the `churn` / `hotspot` subcommand. Validates time filters (`--since`, `--until`), walk depth, history count (`-n`), threshold flags (`--min-percent`, `--min-lines`), `-w` / `--ignore-all-space`, and options (`--fast`, `--no-merges`, `--first-parent`, `--top`). Mirrors `cmd/args.go` file-before-CLI exclude pattern precedence and passes `ctx` and `repoCtx` directly to `gitutil.WalkCommitHistoryStream` (checking `ctx.Err()` before formatting output).
  - `cmd/tui.go`: Initializes the `tui` subcommand (`RunInteractiveTUI`) and internal `runInteractiveTUI(cmd, cfg)` (reused by `cmd/root.go` for `-i` so `ParseAndValidate` runs only once). Checks `ctx.Err()` and enforces active terminal detection on `os.Stdin` via `isatty` before initializing the interactive terminal UI, constructs all 6 lock-free CLI providers (`FileDiffProvider`, `FileBlameProvider`, `FileLogProvider`, `RiskProvider`, `SignalProvider`, and `CommitDiffProvider`) directly from `*gitutil.RepositoryContext` with zero eager `git` subprocess calls (canceling any in-flight `git` subprocesses via `defer Close()`), and injects the 9 unified context-aware loaders (`DiffLoader`, `BlameLoader`, `CommitLoader`, `LogLoader`, `CommitListLoader`, `RiskLoader`, `SignalLoader`, `CommitFilesLoader`, `CommitPatchLoader`) into `tui.Run(ctx, report, opts)`.

### 3.2 `pkg/model` Package (Domain Entities)
- **Responsibilities**: Defines immutable data models, configuration structs, and domain errors shared across packages, with zero external dependencies.
- **Key Types**:
  - `Config`: Validated execution configuration (including `ShowPercent`, `ShowGraph`, `Tree`, `Interactive`, `NoColor`, `IgnoreWhitespace`, `MinPercent`, `MinLines`).
  - `CommitOptions`: Parsed commit range type (`CommitSpecType`) and ref strings.
  - `FileDiff`: Granular file-level modifications (`Path`, `Added`, `Deleted`, `IsBinary`, `Status` via `FileChangeStatus`: `A`/`M`/`D`).
  - `Entry`: Directory bucket metrics (`Path`, `IsRoot`, `Files`, `Added`, `Deleted`, `Net`, `Percent`).
  - `Summary`: Overall totals (`TotalFiles`, `TotalAdded`, `TotalDeleted`, `Net`).
  - `Report`: Top-level report containing target, depth, summary, and entries.
  - `TreeNode` & `TreeReport`: Hierarchical directory tree structure for tree formatter and TUI browser (including `Percent`, `Status`, `IsBinary`, `FileDiffs`).
  - `FilePatch`, `BlameLine`, `SourceBlameLine`, `CommitInfo`, `FileBlame`, `LogEntry`, `PathLog`, `CommitFilesReport` (`pkg/model/diff.go`): Domain models for on-demand unified diff previews, full-file blame alignment, commit detail panels, commit history logs, and single-commit drill-down views.
  - `RiskLevel`, `NodeRisk`, `AuthorSummary`, `RiskReport` (`pkg/model/risk.go`): Models and pure scoring helpers (`ClassifyCommitSubject`, `ComputeFileRiskScore`, path normalizers) for churn/author risk evaluation.
  - `SignalSeverity`, `SignalKind`, `SignalSpan`, `SignalCounts`, `SignalReport` (`pkg/model/signals.go`): Models and pure word-boundary matching helpers (`ScanLineSignals`, `FindLineSignalSpans`, `IsSignalWordRune`) for added-line attention keyword signals.
  - `DomainCategory`, `DomainStat`, `TopDirStat`, `StatusBreakdown`, `ReleaseSummary` (`pkg/model/summary.go`): Models and pure classification/summary builder (`ClassifyFileDomain`, `BuildReleaseSummary`) for the TUI Release Summary Dashboard.
  - `ChurnConfig`, `ChurnEntry`, `ChurnSummary` & `ChurnReport`: Models representing commit frequency, cumulative lines modified, summary totals, and hotspot ranks.
  - `ExitCodeError`: Carries integer exit codes (`1` or `2`) conforming to Go's `error` interface.

### 3.3 `pkg/filter` Package (Pre-filtering)
- **Responsibilities**: Positioned between `pkg/aggregator` and `pkg/gitutil` to avoid circular dependencies, provides fast target boundary matching and `.gitignore`-compatible exclusion checks (powered by `doublestar/v4` with brace expansion disabled and per-file last-match-wins negation) used by the git engine to skip unneeded diff computations, as well as pattern file loading.
- **Key Modules**:
  - `filter.go`:
    - `PathFilter`: Pre-compiles exclude patterns into validated `ignoreRule` entries (`doublestar.ValidatePattern`) and evaluates file paths (with leading `/` normalization) against the target directory prefix and exclusion rules using reverse-order short-circuiting (last match wins).
    - `ShouldProcess(path)`: Evaluates single path inclusion.
    - `ShouldProcessChange(from, to)`: Evaluates change pairs, safely handling file moves/renames across target boundaries.
    - `LoadPatternsFromFile(filePath)`: Reads `.gitignore`-compatible patterns from an external file line-by-line, skipping empty lines and column-0 `#` comments and stripping unescaped trailing spaces while preserving escapes (`\#`, `\!`, `\ `).

### 3.4 `pkg/gitutil` Package (Git Engine)
- **Responsibilities**: Interacts with Git repositories exclusively via the external `git` CLI (`gitcli.go`, `>= 2.0.0` required; `>= 2.31.0` recommended for single-pass merge-commit stats in Detailed Log and `churn`) using stable machine-readable formats with strict config/environment isolation and `context.Context` cancellation.
- **Key Modules**:
  - `pkg/gitutil/gitcli.go`:
    - Shared subprocess runner (`runGitCommand`, `runGitCommandWithStream`, `runGitCommandWithGitDir`, `runGitCommandWithGitDirStream`, `combineContexts`) using `exec.CommandContext` with no shell invocation, explicit config/env isolation (`buildGitEnv`: `GIT_OPTIONAL_LOCKS=0`, `LC_MESSAGES=C` with `LC_ALL` stripped and `LC_CTYPE` preserved, `GIT_TERMINAL_PROMPT=0`, and stripping inherited `GIT_DIR`, `GIT_WORK_TREE`, `GIT_COMMON_DIR`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, and `GIT_ALTERNATE_OBJECT_DIRECTORIES`; `--no-pager`, `-C` or `buildGitDirArgs` pinning `-C <gitDir> --git-dir=. --work-tree=.` for `core.worktree`/submodule safety, `-c core.quotepath=false`, `-c i18n.logOutputEncoding=UTF-8`, `-c log.showSignature=false`), and `withGitDiffConfigArgs` (`-c diff.algorithm=myers`, `-c diff.noprefix=false`, `-c diff.mnemonicPrefix=false`, `-c diff.relative=false`, `-c diff.renames=false`, `-c diff.interHunkContext=0`).
    - Shared provider lifecycle base `providerBase` (`newProviderBase`, non-blocking idempotent `Close()`, `requestContext(ctx)`) embedded in all 6 providers.
    - Shared pathspec/parsing/validation helpers: `gitTargetPathspec` (safe literal directory pathspec pushdown for Git `>= 2.0.0`, falling back when empty, leading `/`, `..`, or containing `:*?[]\`), `isValidObjectHash` / `normalizeObjectHash` / `isZeroObjectHash` (SHA-1 & SHA-256), `isBinaryBytes` / `isBinaryReader` / `isFileBinary` (8000-byte NUL sniff), `parseGitRawNumstatZStream` (strict NUL-terminated `--raw --numstat -z` streaming), `extractGitSubcommand`, and `hasDotDotSegment`.
  - `pkg/gitutil/filediff.go`:
    - `FileDiffProvider`: Lock-free external `git` CLI single-file unified diff generator embedding `providerBase` and accepting `*RepositoryContext` (zero eager `git` calls; in-memory validation only; non-WT commands use `--git-dir` pinning). Supports both commit-to-commit (`git cat-file --batch-check`/`blob`, `git diff` / `git diff-tree -p --root`) and working-tree comparisons (`resolveSafeRepoPath`, synthetic patch generation for untracked regular text files with TOCTOU size limit) with `Load`, `LoadWithOptions(path, ignoreWhitespace)` (`git diff -w`), `LoadContext`, and non-blocking idempotent `Close()`.
    - Enforces binary detection, 2 MiB per-side file size limit, 2,000-line output truncation (`if !hasHunk && !truncated`), internal `..` path rejection, and safe repository-root path validation for working tree reads.
  - `pkg/gitutil/blame.go`:
    - `FileBlameProvider`: Lock-free external `git` CLI (`git blame --porcelain`, `git cat-file --batch-check`, `git cat-file blob`, `git show -s -z --format=...`) single-file blame, full-file source alignment, and commit message loader embedding `providerBase` and accepting `*RepositoryContext` (zero eager `git` calls; `Load` / `LoadContext`, `LoadCommit` / `LoadCommitContext`, non-blocking idempotent `Close`). Aligns working-tree edits against `HEAD` blame via `git diff -U0 --inter-hunk-context=0` hunk parsing (`alignWorkingTreeBlameFromHunks`).
    - Enforces empty-file shortcut, 4 MiB file size limit, streaming binary detection and 20,000-line limit (aborting the `git cat-file blob` stream early), forward-compatible porcelain header parsing (ignoring unknown keys), identical-commit blob reuse fast path, internal `..` path rejection, and safe disk path validation (`resolveSafeRepoPath`).
  - `pkg/gitutil/commit_diff.go`:
    - `CommitDiffProvider`: Lock-free external `git` CLI single-commit drill-down loader embedding `providerBase` and accepting `*RepositoryContext` (zero eager `git` calls; `Close()` + `Context` cancellation). Computes repository-wide changed files via single `git log -n 1 -m --first-parent --root --raw --numstat -z` with NUL-terminated metadata framing (`%x00`, capped at 500 entries, constructing a fully-expanded `model.TreeReport` via `pkg/aggregator`) and single-file unified diffs (`LoadCommitFilePatch` / `LoadCommitFilePatchWithOptions` / `LoadCommitFilePatchWithOptionsContext`, peeling `trimmed+"^{commit}"` to reject non-commit hashes and reusing `loadCommitFilePatchCLI` from `filediff.go`).
  - `pkg/gitutil/log.go`:
    - `FileLogProvider`: External `git` CLI (`git log --no-color --no-decorate --no-use-mailmap -z [--skip=<n>] [-n <limit>] --format=...`, requiring Git >= 2.0.0) commit history loader for root, directory, and file paths embedding `providerBase` and accepting `*RepositoryContext` (zero eager `git` calls; `Load` / `LoadContext` / `LoadPageContext`, `RangeLabel`, non-blocking idempotent `Close`). Holds no persistent repository handle and no load-path mutex. Supports `HEAD` in working-tree mode and `FromCommit..ToCommit` in commit-diff mode using Git's native History Simplification, uses `:(literal)` pathspecs, applies `withGitDiffConfigArgs` and `--ignore-submodules=none` when parsing `--numstat` (`--diff-merges=first-parent --no-ext-diff --no-textconv --root --full-diff` with Git < 2.31 fallback leaving merge-commit `StatsLoaded=false`) including `-z` rename/binary entries in detail mode, caps results at 100 commits by default (`DefaultMaxLogEntries`; `LoadPageContext` supports `skip >= 0` and `maxEntries == 0` for unlimited reads), and rejects path traversal / negative-skip inputs.
  - `pkg/gitutil/risk.go`:
    - `RiskProvider`: External `git` CLI (`withGitDiffConfigArgs` + `log --no-color --no-decorate --no-use-mailmap --no-merges --no-ext-diff --no-textconv --ignore-submodules=none --root -z --name-only --format=...`, requiring Git >= 2.0.0) streaming churn/author risk analyzer embedding `providerBase` and accepting `*RepositoryContext` (zero eager `git` calls; `Load` / `LoadContext`, non-blocking idempotent `Close`). Streams one commit at a time via `runGitCommandWithGitDirStream` and `consumeGitRiskStream`, discarding non-target paths immediately against an immutable file-change snapshot extracted prior to `tui.Run` (`collectTreeFileChanges`; `normalizeRiskFileChanges` preserves 0-line binary/empty/mode-only files and clamps negative line counts to `0`), covering `FromCommit..ToCommit` in commit-diff mode or the last 90 days capped at 200 non-merge commits (working-tree mode, using `--since` rounded up to integer seconds and `-n cap+1`). Uses `model.ClassifyCommitSubject`, `model.ComputeFileRiskScore`, and shared `model.NormalizeRiskFilePath`/`NormalizeRiskDirPath` (`pkg/model/risk.go`), prefers real author display names over email-only entries, and computes exact unique commit/author rollups and max risk/file counts for ancestor directories via `walkAncestorDirs`.
  - `pkg/gitutil/signals.go`:
    - `SignalProvider`: Lock-free external `git` CLI (`withGitDiffConfigArgs` + `diff -p -U0` for working tree or `diff-tree -p -U0 -r --no-commit-id` for commit range, with optional `-w`, `--ignore-submodules=none`, `--no-ext-diff`, `--no-textconv`, `--no-color`, and `gitTargetPathspec`) streaming added-line signal scanner embedding `providerBase` and accepting `*RepositoryContext` (`SignalOptions`, `NewSignalProvider`, `LoadContext`, `parseSignalDiffStream`, zero eager `git` calls, non-blocking idempotent `Close`). Filters via `PathFilter.ShouldProcess`, skips binary/deleted files, handles >64KB lines safely via `bufio.Reader`, and returns a `model.SignalReport` without buffering patch bodies.
  - `repo.go`:
    - `OpenRepository(ctx, startPath)`: Discovers repository layout via `git rev-parse --git-dir --is-bare-repository --is-inside-work-tree` and conditionally calls `--show-toplevel` only when inside a worktree, returning `RepositoryContext{RepoRoot, GitDir, IsBare, HasWorkTree, HeadHash}`. Supports standard repos, linked worktrees (`git worktree add`, `--relative-paths`), bare hubs, `.git/`, and `.git/worktrees/<name>/` (setting `RepoRoot = GitDir` and `HasWorkTree = false` when outside a worktree).
    - Verifies `HEAD` resolves to a valid commit and caches the normalized commit SHA in `HeadHash` so downstream `ResolveCommits` avoids redundant `rev-parse` calls. If `git` is unavailable, no repository is found, or the repository has zero commits, terminates with Exit Code 1. Returns raw `context.Canceled`/`context.DeadlineExceeded` on cancellation.
  - `resolver.go`:
    - `ResolveCommits(ctx, repoCtx, opts)`: Resolves revisions (short/full SHA-1/SHA-256 hashes, tags, branches, `HEAD~n`) via `resolveCommitHash` (`git rev-parse --verify --quiet <ref>^{commit}` with `buildGitDirArgs`). Reuses `repoCtx.HeadHash` when valid and stores `Commit1Hash` on `ResolvedCommits` for three-dot ranges so `FormatComparisonRange` skips redundant `rev-parse` calls. Rejects empty and leading-`-` refs (zero hashes are rejected by `git rev-parse` and explicit `isZeroObjectHash` checks in callers).
    - Computes merge bases for three-dot ranges (`...`) via `resolveMergeBase`: returns immediately when `c1 == c2`, otherwise executes `git merge-base <c1> <c2>` with `buildGitDirArgs` (Git >= 2.0.0, treating exit code 1 with empty stderr as no common ancestor, and returning a runtime error when `git` is unavailable or output fails). If no common ancestor exists, fails with Exit Code 1.
    - Provides `FormatComparisonRange(ctx, repoCtx, opts, resolved)` to generate human-readable comparison-range header annotations (resolving the current branch via `git symbolic-ref --quiet HEAD` with `refs/heads/` stripped, plus shortened SHAs and branch/tag lookup via streaming `git show-ref --tags -d`, omitting tags gracefully if `git` fails) for the TUI.
  - `diff.go`:
    - `DiffCommitsStream(ctx, repoCtx, fromHash, toHash, opts DiffOptions, consumer DiffConsumer)`: Streams `git diff-tree --no-commit-id -r --raw --numstat -z` (appending `-w` when `opts.IgnoreWhitespace` is true) with `buildGitDirArgs`, `withGitDiffConfigArgs`, `--ignore-submodules=none`, and optional `-- <targetPrefix>` via `gitTargetPathspec(opts.PathFilter)`. Parses records via `parseGitRawNumstatZStream`, checks `ctx.Err()` before/after invoking `consumer`, and always filters with `opts.PathFilter.ShouldProcess(d.Path)` to guarantee 100% exclude compatibility. Returning a consumer error or canceling `ctx` terminates the child `git` process immediately inside `runGitCommandWithStreamExec` (raw `context.Canceled`/`context.DeadlineExceeded` returned unwrapped).
    - `DiffWorkingTreeStream(ctx, repoCtx, headHash, opts DiffOptions, consumer DiffConsumer)`: Guarded by `repoCtx.HasWorkTree`, streams `git -C <RepoRoot> diff --raw --numstat -z <headHash> -- [<targetPrefix>]` (appending `-w` when `opts.IgnoreWhitespace` is true) with the same config isolation flags, `gitTargetPathspec`, `parseGitRawNumstatZStream`, `ctx.Err()` checks, `PathFilter.ShouldProcess`, and immediate subprocess cancellation (untracked files excluded automatically).
    - Wrappers `DiffCommits` and `DiffWorkingTree` retain support for buffered callers.
  - `walker.go`:
    - `WalkCommitHistoryStream(ctx, repoCtx, opts, pathFilter, consumer)`: Streams `git log` (`buildGitDirArgs`, `--root -z --format=%x1e%H%x1f`, `--name-only` when `opts.Fast` or `--numstat` otherwise, conditional `-w`, `--no-merges`, `--first-parent`, `--since`, `--until`, `-n <MaxCount>`, `withGitDiffConfigArgs`, `--ignore-submodules=none`) with callback `func(commitHash string, diffs []model.FileDiff) error`. When `opts.MaxCount == 0` and `gitTargetPathspec(pathFilter)` succeeds, pushes down `-- <targetPrefix>` together with `--full-history` (even when `NoMerges` is true, preventing History Simplification from dropping side-branch commits merged via `-s ours` or relevant merge commits); when `opts.MaxCount > 0`, scans without pathspec to preserve the "latest N repository commits" contract. Uses `--diff-merges=first-parent` on Git >= 2.31 with an automatic Git `< 2.31` fallback that omits `-m`, requests `%P`, and diffs merge commits explicitly against parent 1 via `git diff-tree <p1> <hash>` (also applying `-w` when `opts.IgnoreWhitespace` is true and `gitTargetPathspec`). Checks `ctx.Err()` before/after invoking `consumer` and always retains `pathFilter.ShouldProcess`. Validates parent hashes and numstat integer counts strictly.

### 3.5 `pkg/aggregator` Package (Streaming Aggregation & Filtering)
- **Responsibilities**: Transforms streaming file diffs into grouped, normalized, and deterministically sorted bucket entries.
- **Key Capabilities**:
  - **Streaming Accumulator (`StreamAggregator`)**:
    - Accumulates metrics on-the-fly via `Consume(model.FileDiff)` with $O(D + F)$ memory complexity ($D$ = unique directory buckets, $F$ = unique changed file paths tracked in deduplication sets), piped directly from `cmd/root.go` without materializing an intermediate `[]model.FileDiff` slice.
    - Applies optional post-aggregation threshold filtering (`MinPercent`, `MinLines`, AND semantics) via `passesThreshold` / `meetsMinPercent` (exact `big.Rat` decimal comparison) in `Result()` while preserving unfiltered `Summary` totals and per-entry `Percent` values.
    - Backward-compatible `Aggregate(diffs, opts)` delegates to `StreamAggregator`.
  - **Hierarchical Tree Accumulator (`TreeAggregator`)**:
    - Builds a recursive directory tree (`*model.TreeNode`) representing nested folders with aggregated subtree metrics. When `MinPercent`/`MinLines` are set, filters leaf files and prunes empty non-root directories while preserving `Summary` and parent directory totals (matching TUI `t` behavior).
  - **Code Churn Accumulator (`ChurnAggregator`)**:
    - Aggregates per-commit touches, tracking commit counts, unique files, and cumulative line churn per directory. Applies optional `MinPercent` (evaluated against commit rate for `SortCommits` or churn share otherwise) and `MinLines` (against `Churn`) post-aggregation and before `--top`.
  - **Target Normalization & Boundary Check (`NormalizeTarget`)**:
    - Converts CWD-relative target paths to clean repository-root-relative paths with symlink fallback (`evalPathWithMissingTail`) to reconcile symlinked `cwd`/worktree paths against `git rev-parse --show-toplevel` real paths.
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
  - **Navigation & Exploration**: Supports keyboard controls (`↑`/`↓`/`j`/`k` for selection, `Enter`/`Space`/`→` to toggle expand/collapse on directory branches, `←`/`h` for collapsing/parent jump). Displays `[A]`/`[M]`/`[D]`/`[B]` change-status badges consistently across main `Directory Tree` file rows, right-pane file summary `Diff:` lines, `Details / Files` direct file rows, and Risk directory / `Top Risk Files` rows via the shared `statusBadgeSegments` helper.
  - **Commit List Mode (`pkg/tui/commit_list.go`, `C` key)**: Switches the left pane between `Directory Tree` (`leftPaneTree`) and `Commits` (`leftPaneCommits`) when `Options.CommitListLoader` or `Options.LogLoader` is configured, reusing `logCache` (`path: "."`, `isDir: true`, `includeStats: true`) for page 0 and `model.LogEntry.IsMerge`. When `Options.CommitListLoader` is set and `Truncated == true`, `+` loads the next 100 commits and `a` loads all remaining commits (`maxEntries == 0`) from either pane, deduplicating by hash into a freshly allocated slice so `logCache` (used by `L`) is never mutated. Right-pane preview reuses `Options.CommitFilesLoader` and `commitDrillCache` (sharing cached reports with single-commit drill-down) with independent scrolling, `m` merge-only filtering, `/` case-insensitive commit filtering, 3-step `Esc` unwinding, and `Enter` drill-down from either pane with lossless state restoration.
  - **Comparison Range Header (`Options.RangeLabel`)**: `cmd/tui.go` injects `gitutil.FormatComparisonRange(ctx, repoCtx, opts, resolved)` into the top TUI header, displaying working-tree branch/tag info, commit ranges (`..` / `...`), and shortened SHAs with deterministic tag lookup, ANSI sanitization, and style-safe plain-width truncation (`headerRangeStyle` / `--no-color`).
  - **On-Demand Colored Diff Preview & Hunk Jump**: Automatically fetches plain or whitespace-ignored unified diffs asynchronously via unified `Options.DiffLoader(ctx, path, ignoreWhitespace)` (injected from `cmd/tui.go` using `gitutil.FileDiffProvider.LoadContext`), cancels superseded/exited loads via `diffCancel` (leaving `diffCache`/`diffCacheIgnoreWS` unpolluted on `context.Canceled`/`context.DeadlineExceeded`, while still caching completed stale responses), guards against stale responses with a monotonic sequence counter, wraps lines by display width before applying `lipgloss` styles, and honors `--no-color`. Supports `]`/`[` hunk (`@@`) navigation with wrap-around and top-of-viewport alignment. Falls back to line-count summaries (and disables `w`) when `DiffLoader` is `nil`.
  - **Full-File Blame View, Line Sync & Commit Detail Panel**: Toggleable full-file blame view (`b` key for `Blame+Date` with `YYYY-MM-DD`, `B` for compact `Blame` without dates) via `Options.BlameLoader(ctx, path)` backed by `gitutil.FileBlameProvider.LoadContext` (`git blame --porcelain` with `context.Context` cancellation on supersede/mode-change/quit), aligning working-tree files against `HEAD` blame (marking uncommitted lines with dim gray italic `(local)` label and green source line text) and showing target commits in commit-diff mode (deleted fallback `[deleted]`), highlighting lines sharing the active line's commit ID (or `(local)` group) with `colorSameCommit` (or `*` under `--no-color`), toggleable ON/OFF in right-pane Blame focus via `h` (default ON, session-persistent, `[h] Highlight` / `[h] Highlight:off` footer hint, keeping active cursor and `K`/`J` block jumping intact). Switching between Diff and Blame/Blame+Date synchronizes the cursor to the corresponding source line number (deferring across async loads via `pendingLineSync`, centering viewport context, and yielding to active right-pane search queries). Both Diff and Blame modes share a logical line cursor (bold active line with selection background `colorSelected`, or `>` marker under `--no-color`, initial line 0) and a `Space`-toggled bottom commit detail panel (up to 14 rows, `Options.CommitLoader(ctx, hash)`) that fetches and auto-follows commit messages on demand.
  - **Commit Log View (`l` / `L`)**: Toggleable commit history view via `Options.LogLoader(ctx, path, isDir, includeStats)` backed by `gitutil.FileLogProvider.LoadContext` (`git log -z --format=...`, with `context.Context` cancellation; `l` for one-line commits with `Space` commit detail panel support; `L` for detailed commits with full message and commit-wide `--numstat` stats). Supports root, directory, and file nodes, persists across tree selection changes, skips diff loading while active, caches by `(path, isDir, includeStats)` while reusing cached detail entries for one-line mode, discards stale/canceled async responses without polluting caches, and cancels in-flight commands on selection changes, mode toggles, drill-down entry, `Q`/`Ctrl+C`, and exit (`defer model.cancelAllLoads()`). Exiting Log mode resumes any uncached main diff load automatically.
  - **Dynamic Pane Focus & Virtualized Scrolling**: Pressing `Tab` switches focus between the Tree pane and the right-hand detail pane backed by a lightweight virtualized `detailViewport` (`pkg/tui/detail_viewport.go`, supporting `j`/`k`, `u`/`d`, `PgUp`/`PgDn`, `g`/`G`, `Esc`). Detail renderers decouple layout/search indexing from rendering so only currently visible rows are wrapped and styled on demand (`View()`), keeping cursor moves, focus switches, and `h` highlight toggles O(log N + Height) even on 20,000-line Blame files. `rebuildVisibleNodes()` uses a no-filter fast path and single-pass bottom-up DFS filter memoization (`evaluateTreeFilters` / `evaluateQueryFilter`). At `80–159` cols, pane ratios dynamically toggle between `60:40` (Tree focused) and `30:70` (Detail focused); at `>=160` cols, pane widths remain fixed (`min(width * 32 / 100, 68)` left, remainder right) so focus switches do not trigger width shifts or viewport reflows. In 2-pane mode, `<`/`>`/`=` adjust/reset a shared `paneWidthOffset` (±`4` cols per press, clamped to min `20` left / `10` right with clamp-wall no-op protection so stored offsets are never silently overwritten; preserved across 1-pane resizes), reflected as `Width: ±N` in the status bar and `[</>] Width` (priority 3) in the footer.
  - **Right-Pane Incremental Search**: Pressing `/` in right-pane focus launches case-insensitive plain substring search across `Diff`, `Blame`/`Blame+Date`, `Log Oneline`, and `Log Detail` views (falling back to tree filter on non-searchable `Details / Files`), with wrap-aware rune-span highlighting (`searchMatchActiveStyle` / `searchMatchStyle`, unadorned under `--no-color`), `n`/`N` match jumping with wrap-around, 2-stage `Esc` clear-then-unfocus, and query persistence across mode switches on the same node.
  - **Interactive Sorting**: Pressing `s` dynamically re-sorts tree nodes by metrics without re-computing diffs.
  - **Churn / Author Risk Indicators (`Options.RiskLoader(ctx)`)**: Opt-in 3-stage mode (`riskModeOff` → `riskModeBadge` → `riskModeFull`) toggled via `c` in the Tree pane, defaulting to `Off` so startup incurs zero history-walk cost and existing Tree/right-pane layout and 6-field `s` sort cycle remain unchanged. First activation launches `RiskLoader` asynchronously (canceled on `Q`/`Ctrl+C`/exit without polluting `riskLoaded`/`riskErr`, kept running across commit drill-down and `c` toggle-off because `cancelViewLoads()` excludes `invalidateRiskLoad()`) and caches results via `riskLoadedMsg`. While active, displays `[!]` (HIGH) and `[~]` (MED) badges in the Tree pane (plus `Nc/Na` counts in `Badge+Churn` mode), reserves a 5th right-pane header line (`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`) when `contentHeight > 5`, renders risk/churn summaries and `Top Risk Files` in directory views, and appends `risk` / `commits` to the `s` sort cycle (resetting to `added` when toggled `Off`). The `?` help modal provides a terminal-bounded connected-tab overlay (`1 Keybindings` ⇄ `2 Risk Scoring`, switched via `Tab`/`Shift+Tab`/`←`/`→`/`h`/`l`/`1`/`2`) with vertical scrolling (`j`/`k`/`↑`/`↓`/`u`/`d`/`PgUp`/`PgDn`/`g`/`G`, reset on `?`/`Esc`/tab switch) and a compact unframed fallback for terminals smaller than `21×13`, summarizing the scoring rules alongside [tui-risk-guide.md](tui-risk-guide.md). Safe plain-tail truncation prevents splitting ANSI escapes, and `--no-color` omits all ANSI styling.
  - **Added-Line Signal Highlights (`Options.SignalLoader(ctx)`)**: Shared word-boundary matcher (`pkg/model/signals.go`) detects `FIXME`, `HACK`, `XXX`, `BUG`, `TEMP`, `panic(` (`SignalHigh`) and `TODO` (`SignalWarn`) on added diff lines (`+`). Both main Diff (`pkg/tui/detail_diff.go`) and commit drill-down (`pkg/tui/commit_drill.go`) highlight matching spans inline (priority: search match > signal > base), summarize counts in the `Diff:` header (`Signals: ...`), and jump across signal lines with `{` / `}`. In the Tree pane, `!` cycles opt-in tree-wide scanning (`signalModeOff` → `signalModeBadge` → `signalModeOnly`) backed by streaming `gitutil.SignalProvider` (`git diff -p -U0` / `git diff-tree -p -U0`, honoring `-w` and `PathFilter`, safely draining >64KB lines via `bufio.Reader`), showing `[!N]`/`[?N]` badges and unwinding `Only` back to `Badge` on `Esc`.
  - **Single-Commit Drill-Down (`Options.CommitFilesLoader(ctx, hash)` / `Options.CommitPatchLoader(ctx, hash, path, ignoreWhitespace)`)**: Pressing `Enter` on any committed line in `focusDetail` (`l`/`L` Log, Blame, or Diff with loaded blame) switches into an isolated `commitDrillState` (`pkg/tui/commit_drill.go`) backed by lock-free `gitutil.CommitDiffProvider` (`pkg/gitutil/commit_diff.go`, reusing `loadCommitFilePatchCLI` from `filediff.go`). Tracks independent `filesCancel` and `patchCancel` handles canceled on exit, re-enter of another commit, file switch, `w` toggle, and `Q`/`Ctrl+C`/quit without polluting `commitDrillCache`/`commitPatchCache` on cancellation. Shows a repository-wide, fully-expanded `Commit Files` tree with `[A]`/`[M]`/`[D]`/`[B]` badges (propagated via `FileDiff.Status` / `TreeNode.Status`) on the left and commit metadata/message or single-commit unified diff (with hunk navigation and incremental search) on the right, using session caches and sequence counters. Exiting via `Backspace` or left-pane `Esc` discards `m.drill`, resumes any uncached main diff load, and restores the main view losslessly.
  - **Release Summary Dashboard & Author Filter (`S` key)**: Implemented in `pkg/tui/summary_modal.go` and `pkg/model/summary.go`, sharing `renderModalTabBar` with the `?` Help modal. `1 Overview` computes status breakdown, domain balance (`ClassifyFileDomain`), and top 5 directories instantly from `TreeReport`; `2 Authors` reuses `RiskProvider`'s single-pass `RiskReport.Authors` cache (without enabling `riskMode`) and supports `Enter` author filtering combined with `/` path filtering, `t` threshold filtering, and `!` signal-only filtering (`Esc` unwinds path filter → author filter → threshold filter → signal-only filter).
  - **Whitespace-Ignore Toggle (`w`) & Threshold Filter (`t`)**: Unified `Options.DiffLoader` / `Options.CommitPatchLoader` always support `ignoreWhitespace` (backing the `w` toggle with separate session caches `diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`, cancellation, stale-response guards, and drill-down inheritance/restoration). `Options.IgnoreWhitespace` initializes the right-pane Diff view when `DiffLoader != nil` (populated from `-w` / `--ignore-all-space` in `cmd/tui.go`; subsequent `w` toggles affect only the right pane, not tree re-aggregation). `thresholdMode` (`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`) filters leaf nodes in `rebuildVisibleNodes()` via single-pass `evaluateTreeFilters` (matching the standalone reference helpers `nodeMatchesActiveFiltersWithThreshold` / `countThresholdHiddenFiles`) without altering aggregated totals or auto-expanding directories, reporting hidden counts via the single-pass result.
  - **External Context Lifecycle (`tui.Run(ctx, report, opts)`)**: Accepts `ctx context.Context`, assigns `AppModel.baseCtx = ctx`, and passes `tea.WithContext(ctx)` (plus optional `Stdin`/`Stdout`) to Bubble Tea so external `SIGINT`/`SIGTERM` cleanly terminates the program (returning an error wrapping `context.Canceled`/`context.DeadlineExceeded` for Exit Code `130` in `main.go`) and cancels all in-flight loader contexts.
  - **Two-Row Footer (`pkg/tui/footer.go`)**: Renders a fixed 2-row footer across main, drill-down, Commit List (`C`), and `/` input views (Row 1 status bar using `statusBarStyle`; Row 2 priority-fitted keybinding bar using `keyHintBarStyle` via `formatKeyHintRow` with right-pinned `[?] Help  [Q] Quit` / `[Ctrl+C] Quit` and whole-item omission on narrow terminals). `adjustScroll()` computes visible rows from `paneDimensions()` so scroll tracking aligns with the rendered tree height.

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
    Main->>Cmd: ExecuteContext(ctx) (signal.NotifyContext)
    Cmd->>Cmd: ParseAndValidate()
    alt Invalid Arguments or Conflicting Flags
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: Output to stderr & os.Exit(2)
    end

    Cmd->>Git: OpenRepository(ctx, cwd) (discover .git, cache HeadHash)
    alt Repository Not Found or Empty Repo
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: Output to stderr & os.Exit(1)
    end

    Cmd->>Cmd: resolveExcludePatterns() (.git-dirstat-ignore fallback)
    alt Unreadable Default Ignore File
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: Output to stderr & os.Exit(2)
    end

    Cmd->>Git: ResolveCommits(ctx, repoCtx, opts) (reuse HeadHash, resolve refs & merge base)
    alt Broken Ref or No Merge Base in 3-dot Range
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: Output to stderr & os.Exit(1)
    end

    Cmd->>Agg: NewStreamAggregator(opts)
    Agg->>Fltr: NewPathFilter(targetPrefix, exclude)
    Cmd->>Agg: agg.PathFilter()
    Agg-->>Cmd: pathFilter

    alt Zero Arguments (Working Tree vs HEAD)
        Cmd->>Git: DiffWorkingTreeStream(ctx, repoCtx, headHash, DiffOptions{PathFilter, IgnoreWhitespace}, agg.Consume)
    else 1-2 Commit Arguments (Commit vs Commit)
        Cmd->>Git: DiffCommitsStream(ctx, repoCtx, fromHash, toHash, DiffOptions{PathFilter, IgnoreWhitespace}, agg.Consume)
    end

    loop For each --raw --numstat -z record (optional -- <targetPrefix>)
        Git->>Git: parseGitRawNumstatZStream (zero patch generation)
        Git->>Fltr: ShouldProcess(d.Path)
        alt Out of Target or Excluded
            Git->>Git: Discard record immediately
        else Relevant File
            Git->>Agg: consumer(model.FileDiff)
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
| `2` | **User Input Error** | - `--depth < 1`<br>- Invalid `--sort` or `--format` options<br>- Invalid `--min-percent` (`< 0`, `> 100`, `NaN`, `Inf`) or `--min-lines < 0`<br>- Malformed range syntax (e.g., `....`)<br>- Combining range notation with additional commits or >2 positional commit args<br>- Multiple target paths after `--` or target path outside repository root<br>- Conflicting `-t` and `-- <path>`<br>- Unreadable exclude pattern file (`--exclude-from` or `<repo-root>/.git-dirstat-ignore`)<br>- Running interactive TUI in a non-terminal environment<br>- `churn` input errors (`--top < 0`, `--max-count < 0`, invalid `--since`/`--until`, >1 positional revision arg)<br>- Unrecognized flags (Cobra/pflag errors) | `model.NewInputError(format, ...)` |
| `130` | **Interrupted / Canceled** | - `SIGINT` / `SIGTERM` or context cancellation/deadline during execution (empty `stderr`) | `main.go` `run(ctx, ...)` |

- All error messages are written exclusively to `os.Stderr`.
- Cobra's `SilenceErrors: true` and `SilenceUsage: true` are configured so that `main.go` acts as the single source of truth for error reporting and exit code dispatching.

---

## 6. Testing Strategy & Quality Assurance

### 6.1 Test Levels
1. **Unit Testing**:
   - `main_test.go`: verifies exit code mapping (`0`/`1`/`2`/`130`), `nil` context normalization, and non-masking of unrelated input errors.
   - `cmd/`: `args_test.go`, `root_test.go`, `root_tui_unix_test.go`, `churn_test.go`, `tui_test.go` — validates positional argument permutations, range shorthands, flag validations, version resolution, exclude file loading (including single-read FIFO delegation for `-i`), `context.Context` cancellation, TUI wiring, and exit code 2 enforcement.
   - `pkg/filter/`: `filter_test.go` — verifies `.gitignore`-compatible matching, negation rules, escaping, and pattern file loading.
   - `pkg/model/`: `errors_test.go`, `risk_test.go`, `signals_test.go`, `summary_test.go` — tests exit-code error contracts, commit subject classification, risk scoring, signal keyword matching, domain classification, and release summary building.
   - `pkg/gitutil/`: `testhelper_test.go`, `gitcli_test.go`, `repo_test.go`, `resolver_test.go`, `resolver_range_test.go`, `diff_test.go`, `diff_workingtree_test.go`, `filediff_test.go`, `commit_diff_test.go`, `blame_test.go`, `log_test.go`, `risk_test.go`, `signals_test.go`, `walker_test.go`, `worktree_integration_test.go`, `providers_common_test.go` — uses `TestMain` template repositories, `fastImportTestRepo`, and `t.Parallel()` on env-free tests to exercise repository opening (standard, linked worktree, bare hub, `.git/`, `.git/worktrees/<name>/`, `core.worktree`/submodule subdir safety, bogus `GIT_*` env isolation), startup `git` invocation deduplication, git CLI helpers (`gitTargetPathspec`), revision/range resolution, comparison-range formatting, merge-base and tag lookup, binary/streaming diffs, `-t <target>` pathspec pushdown & fallback, mode-only changes, special/Unicode/tab/quoted paths, whitespace-ignored diffs, blame alignment, path logs (including hostile diff config isolation), risk analysis (including zero-line/binary files), added-line signal scanning, single-commit drill-down, history walking (including Git `< 2.31` fallback and `--full-history` under `-s ours` merges), context cancellation, and concurrent `Load`+`Close` race safety.
   - `pkg/aggregator/`: `aggregator_test.go`, `threshold_test.go`, `tree_test.go`, `tree_status_test.go`, `churn_aggregator_test.go` — verifies depth slicing, root file bucketization, threshold filtering, tree status propagation, churn accumulation, and deterministic sorting with tie-breaking.
   - `pkg/formatter/`: `formatter_test.go`, `table_additional_test.go`, `markdown_test.go`, `tree_test.go`, `churn_test.go` — asserts output layout across Table, JSON, CSV, TSV, Markdown, Tree, and Churn formats.
   - `pkg/tui/`: `app_test.go`, `cancel_context_test.go`, `commit_drill_test.go`, `commit_list_test.go`, `detail_blame_highlight_test.go`, `detail_blame_test.go`, `detail_diff_test.go`, `detail_log_test.go`, `detail_search_test.go`, `detail_sync_test.go`, `detail_viewport_test.go`, `diff_ws_threshold_test.go`, `footer_test.go`, `help_modal_test.go`, `pane_resize_test.go`, `risk_test.go`, `signals_test.go`, `summary_modal_test.go`, `tree_status_badge_test.go` — tests interactive tree navigation, status badges, diff/blame/log rendering, virtualized viewport rendering, context cancellation across all 9 loaders and `tui.Run(ctx, ...)`, right-pane search, line sync, risk mode, signal scanning/highlighting, commit list pagination, commit drill-down, help modal bounds/scrolling/compact fallback, summary modal, ANSI/control sanitization, tree/drill scroll clamping, whitespace-ignore/threshold toggles, pane resize, and responsive two-row footer rendering.
2. **Integration Testing (`test/e2e_test.go`, `test/churn_e2e_test.go`, `test/tree_e2e_test.go`, `test/signal_unix_test.go`)**:
   - Uses a shared binary (`sharedTestBinPath`) and template repository in `TestMain` with `c.Dir = dir` (`os.Chdir`-free) and parallel execution to test real Git workflows: branch creation, three-dot range merge bases, staged/unstaged changes, untracked exclusion, `-t <target>` pathspec pushdown combined with `.git-dirstat-ignore`/`-e` negation, and CLI exit codes.
   - `test/churn_e2e_test.go`: Verifies historical commit walks, `--since` / `--until` filters, `-t <target>` pathspec pushdown, `-n` latest-N contract, merge commits, and hotspot metric correctness.
   - `test/tree_e2e_test.go`: Verifies hierarchical ASCII/Unicode branch line generation and recursive depth rendering.
   - `test/signal_unix_test.go` (`//go:build unix`): Verifies `SIGINT` / `SIGTERM` cancellation produces Exit Code `130` with empty stdout/stderr.

### 6.2 Resource & Concurrency Safety
- Subprocess stdout pipes in `runGitCommandWithStreamExec` are always canceled on early stop/error, drained/closed, and reaped via `cmd.Wait()` so no zombie processes or leaked pipes remain.
- Memory consumption is controlled by streaming machine-readable `git` CLI records (`--raw --numstat -z`, `--name-only`, `-z --format=...`) with bounded line buffers and zero patch/object-tree heap expansion.
