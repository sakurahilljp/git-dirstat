# ソフトウェア設計書: git-dirstat

> 英語版: [software-design.md](software-design.md)

## 1. はじめに

### 1.1 目的
本書は、Git リポジトリ内の変更を調査し、ディレクトリ単位で変更統計を集計するコマンドラインツール `git-dirstat` のソフトウェアアーキテクチャ、モジュール分割、データモデル、および内部制御フローを規定する。[`docs/git-dirstat-spec.md`](git-dirstat-spec.md) に基づく技術設計仕様を提供する。

### 1.2 設計目標・原則
- **Git CLI エンジン・CGO 依存ゼロ**: リポジトリ検出・リビジョン／マージベース解決・タグ収集・コア差分抽出・集計・Churn・単一コミットドリルダウン・Blame・コミット詳細・コミットログ・コミット一覧・Risk/Author 履歴・追加行シグナルスキャンのすべての Git 操作は、外部 `git` CLI（`>= 2.0.0` 必須、Detailed Log および `churn` の単一パスマージコミット統計表示には `>= 2.31.0` 推奨）を呼び出して実行する。CGO 依存ゼロかつ `go-git` / `go-billy` / `sergi/go-diff` / `golang.org/x/sync` への依存ゼロであり、コンパクトな静的バイナリ（約 5.5 MB）として配布される。すべてのサブプロセスは安定した機械可読フォーマット（`symbolic-ref`, `--porcelain`, `-z --format=...`, `--raw`, `--numstat`, `--name-only`, `-p -U0`, `merge-base`, `show-ref --tags -d`）と厳格な設定／環境変数隔離および `context.Context` キャンセル対応を用いる。
- **単方向パイプラインアーキテクチャ**: 疎結合で明快なデータパイプライン（`CLI 入力解決 -> Git 差分抽出 -> パス正規化・深さ別集計 -> 出力フォーマット変換`）に従う。
- **Git セマンティクスへの厳密な準拠**: Git 標準の範囲指定記法（`..`、`...`）、マージベース計算、およびワーキングツリー差分計算（ステージ済み・未ステージの変更を合算し、未追跡ファイルは除外）を忠実に再現する。
- **決定的なエラー・終了コード契約**: シェルスクリプトや CI/CD パイプラインへ安全に統合できるよう、終了コード（`0`: 正常終了、`1`: Git／実行時エラー、`2`: ユーザー入力エラー、`130`: シグナル／コンテキストキャンセル）を厳格に運用する。

---

## 2. システムアーキテクチャ・全体設計

### 2.1 レイヤードアーキテクチャ
本アプリケーションは、CLI 層、コアエンジンパイプライン、ドメインモデル、プレゼンテーション層、および対話型 TUI 層の 5 つの主要レイヤーで構成される。

```mermaid
flowchart TD
    subgraph CLI["CLI 層"]
        Main["main.go: エントリポイント・終了コード変換"]
        CmdRoot["cmd/root.go: Cobra ルートコマンド定義・実行"]
        CmdArgs["cmd/args.go: 位置引数・フラグ解析"]
        CmdChurn["cmd/churn.go: Churn / Hotspot サブコマンド"]
        CmdTUI["cmd/tui.go: 対話型 TUI サブコマンド・プロバイダ配線"]
    end

    subgraph Core["コアエンジンパイプライン"]
        GitRepo["pkg/gitutil/repo.go: リポジトリ検出・検証"]
        GitResolve["pkg/gitutil/resolver.go: リビジョン・マージベース・範囲ラベル解決"]
        PathFilter["pkg/filter/filter.go: 対象パス・除外パターン事前フィルタ"]
        GitDiff["pkg/gitutil/diff.go: ストリーミング差分抽出 (commit / working tree, git CLI)"]
        GitWalk["pkg/gitutil/walker.go: Churn 分析用コミット履歴走査"]
        GitFileDiff["pkg/gitutil/filediff.go: オンデマンド単一ファイル unified diff プロバイダ"]
        GitCLI["pkg/gitutil/gitcli.go: キャンセル可能な git CLI ヘルパー (porcelain / -z)"]
        GitBlame["pkg/gitutil/blame.go: 全行 Blame・コミット詳細プロバイダ (git CLI)"]
        GitLog["pkg/gitutil/log.go: パス別コミット履歴プロバイダ (git CLI)"]
        GitRisk["pkg/gitutil/risk.go: 非同期 Churn / Author リスク分析 (git CLI)"]
        GitSignals["pkg/gitutil/signals.go: ストリーミング追加行シグナルスキャン (git CLI)"]
        GitCommitDiff["pkg/gitutil/commit_diff.go: 単一コミットドリルダウンプロバイダ"]
        Aggregator["pkg/aggregator/aggregator.go: StreamAggregator バケット集計"]
        TreeAgg["pkg/aggregator/tree.go: TreeAggregator 階層ツリー集計"]
        ChurnAgg["pkg/aggregator/churn_aggregator.go: ChurnAggregator 頻度・変更量蓄積"]
    end

    subgraph Presentation["プレゼンテーション層"]
        FmtTable["pkg/formatter/table.go: Table 出力・ANSI カラー制御"]
        FmtJSON["pkg/formatter/json.go: JSON スキーマエンコーダ"]
        FmtDelimited["pkg/formatter/delimited.go: CSV / TSV エンコーダ"]
        FmtMarkdown["pkg/formatter/markdown.go: GitHub Flavored Markdown テーブル"]
        FmtTree["pkg/formatter/tree.go: Unicode 階層ツリー表示"]
        FmtChurn["pkg/formatter/churn*.go: Churn 用 Table / JSON / Markdown / CSV・TSV"]
    end

    subgraph TUI["対話型 TUI 層"]
        TUIApp["pkg/tui/app.go, update.go, view.go, tree.go, loaders.go: コア状態・イベントループ・ツリー・非同期ロード"]
        TUIDetail["pkg/tui/detail_*.go: Diff・Blame・Log・ナビ・検索・仮想スクロール Viewport"]
        TUIRisk["pkg/tui/risk.go: リスク表示モード・ヘッダー・ディレクトリリスク行"]
        TUISignals["pkg/tui/signals.go: ツリー横断追加行シグナルスキャン・バッジ"]
        TUICommitList["pkg/tui/commit_list.go: 左ペインコミット一覧・マージ絞り込み・ページング"]
        TUIDrill["pkg/tui/commit_drill.go: 独立した単一コミットドリルダウン画面"]
        TUIModals["pkg/tui/help_modal.go, summary_modal.go: タブ式ヘルプ・リリースサマリー・Author フィルタモーダル"]
        TUIFooter["pkg/tui/footer.go: 2 行ステータス・優先度付きキーバインドフッター"]
        TUIStyles["pkg/tui/styles.go, textutil.go: Lipgloss スタイル・ANSI サニタイズ・幅計算ヘルパー"]
    end

    subgraph Domain["ドメインモデル"]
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

### 2.2 パイプラインデータフロー

```text
[CLI 引数・フラグ]
       │
       ▼ (cmd.ParseAndValidate)
[model.Config: TargetPath, Depth, Sort, Reverse, Exclude, Format, ShowPercent, ShowGraph, Tree, Interactive, NoColor, IgnoreWhitespace, MinPercent, MinLines, CommitOpts]
       │
       ▼ (gitutil.OpenRepository)
[RepositoryContext: RepoRoot, GitDir, IsBare, HasWorkTree, HeadHash]
       │
       ▼ (cmd.resolveExcludePatterns: .git-dirstat-ignore 自動読込)
[Config.Exclude: ファイル指定パターン + CLI -e パターン]
       │
       ▼ (gitutil.ResolveCommits)
[ResolvedCommits: HeadHash, FromHash, ToHash, Commit1Hash, IsWorkingTree]
       │
       ▼ (aggregator.NewStreamAggregator & PathFilter)
[filter.PathFilter: TargetPrefix, ExcludePatterns]
       │
       ▼ (gitutil.DiffCommitsStream / DiffWorkingTreeStream with DiffOptions{PathFilter, IgnoreWhitespace})
[ストリームコールバック: model.FileDiff (--raw --numstat -z ストリーミング)]
       │
       ▼ (aggregator.Consume 逐次集計)
[model.Report: Target, Depth, Summary, []Entry]
       │
       ▼ (formatter.Format)
[標準出力: Table / JSON / CSV / TSV / Markdown / Tree]
```

---

## 3. パッケージ・モジュール詳細設計

### 3.1 `cmd` パッケージ（CLI インターフェース）
- **責務**:
  - Cobra を用いたコマンドラインフラグの解析、検証、デフォルト値設定。
  - コミット指定および位置引数の処理。
  - フラグ間の排他制御および構文検証。
- **主要モジュール**:
  - `cmd/root.go`: ルート Cobra コマンド（`NewRootCommand`）を初期化する。`resolveVersion` で CLI バージョンを解決する（リンク時 `-ldflags` 上書きを優先し、`debug.ReadBuildInfo()` のモジュールバージョン / VCS リビジョンにフォールバック）。`--format tree`、`--tree`、対話型 `-i / --interactive` フラグに対応し、`cmd.Context()` を全 `gitutil` 呼出へ伝播（出力整形前に `ctx.Err()` を検証）した上で通常集計・ツリー出力・対話型 TUI へ処理を振り分ける。
  - `cmd/args.go`:
    - `cmd.ArgsLenAtDash()` を使い、コミット引数と `-- <target-path>` を分離する。
    - `-t / --target` と `-- <target-path>` の同時指定を禁止する（終了コード `2`）。
    - 0 引数、1 引数（`<commit>`）、2 引数（`<c1> <c2>`）、2 点範囲（`..`）、3 点範囲（`...`）を解析し、省略された側（例: `..feature`、`main..`）は自動的に `HEAD` として補完する。
    - `--exclude-from` で指定された外部除外パターンファイルを `filter.LoadPatternsFromFile` で読み込み、CLI の `-e` / `--exclude` パターンより前に `Config.Exclude` へ格納する。存在しない・読めないファイルは即座に終了コード `2` で失敗する。
    - `resolveExcludePatterns`（`cmd/root.go`、`cmd/tui.go`、`cmd/churn.go` で `gitutil.OpenRepository` 直後に呼出）を提供し、`--exclude-from` 未指定時に `<repoRoot>/.git-dirstat-ignore` を自動読込して CLI `-e` パターンより前に配置する。サブディレクトリ内の ignore ファイルは読み込まず、読めないファイルやディレクトリの場合は終了コード `2` で失敗する。
    - `--depth >= 1`、有効なソート項目（`files`, `added`, `deleted`, `net`, `path`, `percent`）、対応フォーマット（`table`, `json`, `csv`, `tsv`, `markdown`, `tree`）、`--ignore-all-space`（`-w`）、および `parseThresholdFlags` によるしきい値フラグ（`--min-percent`: `0`–`100`、`--min-lines >= 0`）を検証する。
  - `cmd/churn.go`: `churn` / `hotspot` サブコマンドを初期化する。期間フィルタ（`--since`, `--until`）、探索深さ、履歴件数（`-n`）、しきい値フラグ（`--min-percent`, `--min-lines`）、`-w` / `--ignore-all-space`、および各オプション（`--fast`, `--no-merges`, `--first-parent`, `--top`）を検証する。除外パターンの優先順位（ファイル指定 → CLI 指定）は `cmd/args.go` と同一であり、`ctx` と `repoCtx` を `gitutil.WalkCommitHistoryStream` へ直接渡す（出力整形前に `ctx.Err()` を検証）。
  - `cmd/tui.go`: `tui` サブコマンド（`RunInteractiveTUI`）および内部ヘルパー `runInteractiveTUI(cmd, cfg)`（`-i` 起動時に `cmd/root.go` から再利用し `ParseAndValidate` の二重実行を防止）を提供する。`ctx.Err()` の検証および `isatty` による `os.Stdin` 端末（TTY）確認を行った上で、6 つのロックフリーな CLI プロバイダ（`FileDiffProvider`、`FileBlameProvider`、`FileLogProvider`、`RiskProvider`、`SignalProvider`、`CommitDiffProvider`）を `*gitutil.RepositoryContext` から直接構築する（コンストラクタ時の `git` 起動ゼロ、`defer Close()` により実行中サブプロセスを即座にキャンセル）。一本化された 9 つのコンテキスト対応ローダ（`DiffLoader`, `BlameLoader`, `CommitLoader`, `LogLoader`, `CommitListLoader`, `RiskLoader`, `SignalLoader`, `CommitFilesLoader`, `CommitPatchLoader`）を `tui.Run(ctx, report, opts)` へ注入する。

### 3.2 `pkg/model` パッケージ（ドメインエンティティ）
- **責務**: 外部依存ゼロで、パッケージ間を横断するイミュータブルなデータモデル、設定構造体、およびドメインエラーを定義する。
- **主要型**:
  - `Config`: 検証済みの実行設定（`ShowPercent`, `ShowGraph`, `Tree`, `Interactive`, `NoColor`, `IgnoreWhitespace`, `MinPercent`, `MinLines` を含む）。
  - `CommitOptions`: 解析済みコミット比較種別（`CommitSpecType`）および参照文字列。
  - `FileDiff`: ファイル単位の変更情報（`Path`, `Added`, `Deleted`, `IsBinary`, `FileChangeStatus` による `Status`: `A`/`M`/`D`）。
  - `Entry`: ディレクトリバケットの集計値（`Path`, `IsRoot`, `Files`, `Added`, `Deleted`, `Net`, `Percent`）。
  - `Summary`: 全体の合計値（`TotalFiles`, `TotalAdded`, `TotalDeleted`, `Net`）。
  - `Report`: 対象パス、深さ、サマリー、エントリ一覧を保持するトップレベルレポート。
  - `TreeNode` & `TreeReport`: ツリーフォーマッタおよび TUI ブラウザ向けの階層ディレクトリツリー構造（`Percent`, `Status`, `IsBinary`, `FileDiffs` を含む）。
  - `FilePatch`, `BlameLine`, `SourceBlameLine`, `CommitInfo`, `FileBlame`, `LogEntry`, `PathLog`, `CommitFilesReport`（`pkg/model/diff.go`）: オンデマンド unified diff プレビュー、全行 Blame 対応付け、コミット詳細パネル、コミット履歴ログ、および単一コミットドリルダウン用のドメインモデル。
  - `RiskLevel`, `NodeRisk`, `AuthorSummary`, `RiskReport`（`pkg/model/risk.go`）: Churn / Author リスク評価用のモデルと純粋ヘルパー関数（`ClassifyCommitSubject`, `ComputeFileRiskScore`, パス正規化関数）。
  - `SignalSeverity`, `SignalKind`, `SignalSpan`, `SignalCounts`, `SignalReport`（`pkg/model/signals.go`）: 追加行の要確認キーワードシグナル検出用のモデルと純粋な単語境界マッチャー（`ScanLineSignals`, `FindLineSignalSpans`, `IsSignalWordRune`）。
  - `DomainCategory`, `DomainStat`, `TopDirStat`, `StatusBreakdown`, `ReleaseSummary`（`pkg/model/summary.go`）: TUI リリースサマリーダッシュボード用のモデルと純粋な分類・集計ビルダ（`ClassifyFileDomain`, `BuildReleaseSummary`）。
  - `ChurnConfig`, `ChurnEntry`, `ChurnSummary` & `ChurnReport`: コミット頻度、累積変更行数、サマリー合計、ホットスポット順位を表すモデル。
  - `ExitCodeError`: Go の `error` インターフェースを満たし、整数終了コード（`1` または `2`）を保持するエラー型。

### 3.3 `pkg/filter` パッケージ（事前フィルタリング）
- **責務**: 循環依存を避けるため `pkg/aggregator` と `pkg/gitutil` の中間に位置し、Git エンジン側で不要な差分計算をスキップするための高速な対象境界判定・`.gitignore` 互換除外判定（`doublestar/v4` 利用、ブレース展開無効、ファイル単位の後勝ち否定評価）、およびパターンファイル読込を提供する。
- **主要モジュール**:
  - `filter.go`:
    - `PathFilter`: 除外パターンを検証済み `ignoreRule`（`doublestar.ValidatePattern`）へ事前コンパイルし、評価対象のファイルパス（先頭 `/` を正規化）を対象ディレクトリプレフィックスおよび除外ルール（逆順短絡評価・後勝ち）と照合する。
    - `ShouldProcess(path)`: 単一パスの処理対象判定を行う。
    - `ShouldProcessChange(from, to)`: 変更ペアを評価し、対象境界をまたぐ移動・リネームを安全に取り扱う。
    - `LoadPatternsFromFile(filePath)`: 外部ファイルから `.gitignore` 互換パターンを 1 行ずつ読み込み、空行と先頭列 `#` コメントをスキップし、エスケープ（`\#`, `\!`, `\ `）を保持したまま非エスケープの末尾スペースを除去する。

### 3.4 `pkg/gitutil` パッケージ（Git エンジン）
- **責務**: すべての Git リポジトリ操作を、厳格な設定／環境変数隔離と `context.Context` キャンセル対応を備えた安定した機械可読フォーマットの外部 `git` CLI（`gitcli.go`、`>= 2.0.0` 必須、Detailed Log および `churn` の単一パスマージコミット統計には `>= 2.31.0` 推奨）経由のみで実行する。
- **主要モジュール**:
  - `pkg/gitutil/gitcli.go`:
    - シェルを介さず `exec.CommandContext` を用いる共通サブプロセス実行ヘルパー（`runGitCommand`, `runGitCommandWithStream`, `runGitCommandWithGitDir`, `runGitCommandWithGitDirStream`, `combineContexts`）。設定・環境変数を明示的に固定（`buildGitEnv`: `GIT_OPTIONAL_LOCKS=0`, `LC_MESSAGES=C`（`LC_ALL` 除去・`LC_CTYPE` 保持）, `GIT_TERMINAL_PROMPT=0`、継承された `GIT_DIR`・`GIT_WORK_TREE`・`GIT_COMMON_DIR`・`GIT_INDEX_FILE`・`GIT_OBJECT_DIRECTORY`・`GIT_ALTERNATE_OBJECT_DIRECTORIES` を除去；`--no-pager`, `-C` または `core.worktree`/サブモジュール対策として `-C <gitDir> --git-dir=. --work-tree=.` を固定する `buildGitDirArgs`, `-c core.quotepath=false`, `-c i18n.logOutputEncoding=UTF-8`, `-c log.showSignature=false`）し、Diff 系共通設定 `withGitDiffConfigArgs`（`-c diff.algorithm=myers`, `-c diff.noprefix=false`, `-c diff.mnemonicPrefix=false`, `-c diff.relative=false`, `-c diff.renames=false`, `-c diff.interHunkContext=0`）を提供する。
    - 全 6 プロバイダが埋め込む共通ライフサイクル基盤 `providerBase`（`newProviderBase`、非ブロックかつ冪等な `Close()`、`requestContext(ctx)`）。
    - 共通の pathspec・解析・検証ヘルパー: `gitTargetPathspec`（Git `>= 2.0.0` 向けの安全なリテラルディレクトリ pathspec プッシュダウン判定。空・先頭 `/`・`..`・`:*?[]\` を含む場合は全走査へフォールバック）、`isValidObjectHash` / `normalizeObjectHash` / `isZeroObjectHash`（SHA-1 および SHA-256 対応）、`isBinaryBytes` / `isBinaryReader` / `isFileBinary`（先頭 8,000 バイト NUL 判定）、`parseGitRawNumstatZStream`（厳格な NUL 区切り `--raw --numstat -z` ストリームパーサ）、`extractGitSubcommand`、`hasDotDotSegment`。
  - `pkg/gitutil/filediff.go`:
    - `FileDiffProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取るロックフリーな外部 `git` CLI 単一ファイル unified diff 生成器（コンストラクタ時の `git` 起動ゼロ・インメモリ検証のみ、非 WT 操作は `--git-dir` 固定）。コミット間比較（`git cat-file --batch-check`/`blob`, `git diff` / `git diff-tree -p --root`）およびワーキングツリー比較（`resolveSafeRepoPath`, 未追跡通常テキストファイル向け TOCTOU 上限付き合成パッチ生成）の両方をサポートし、`Load`、`LoadWithOptions(path, ignoreWhitespace)`（`git diff -w`）、`LoadContext`、非ブロックかつ冪等な `Close()` を提供する。
    - バイナリ判定、片側 2 MiB のファイルサイズ上限、2,000 行の出力打ち切り（`if !hasHunk && !truncated`）、内部 `..` パスの拒否、およびワーキングツリー読込時の安全なリポジトリルート相対パス検証を強制する。
  - `pkg/gitutil/blame.go`:
    - `FileBlameProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取るロックフリーな外部 `git` CLI（`git blame --porcelain`, `git cat-file --batch-check`, `git cat-file blob`, `git show -s -z --format=...`）単一ファイル Blame・全行ソース対応付け・コミットメッセージ読込器（コンストラクタ時の `git` 起動ゼロ、`Load` / `LoadContext`, `LoadCommit` / `LoadCommitContext`, 非ブロックかつ冪等な `Close`）。ワーキングツリー編集と `HEAD` Blame の対応付けは `git diff -U0 --inter-hunk-context=0` のハンク解析（`alignWorkingTreeBlameFromHunks`）で行う。
    - 空ファイルの早期返却、4 MiB のファイルサイズ上限、ストリーミングによるバイナリ判定・20,000 行上限（`git cat-file blob` を早期中断）、未知ヘッダを無視する前方互換な porcelain パーサ、同一コミット blob 再利用の高速パス、内部 `..` パス拒否、および共通の安全なディスクパス検証（`resolveSafeRepoPath`）を実施する。
  - `pkg/gitutil/commit_diff.go`:
    - `CommitDiffProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取るロックフリーな外部 `git` CLI 単一コミットドリルダウンローダ（コンストラクタ時の `git` 起動ゼロ、`Close()` および `Context` キャンセル対応）。単発の `git log -n 1 -m --first-parent --root --raw --numstat -z` と NUL 終端メタデータフレーミング（`%x00`、上限 500 件、`pkg/aggregator` 経由で全展開済みの `model.TreeReport` を構築）でリポジトリ全体の変更ファイル一覧を取得し、単一ファイル unified diff（`LoadCommitFilePatch` / `LoadCommitFilePatchWithOptions` / `LoadCommitFilePatchWithOptionsContext`）は `trimmed+"^{commit}"` で非コミットハッシュを拒否した上で `filediff.go` の `loadCommitFilePatchCLI` を再利用する。
  - `pkg/gitutil/log.go`:
    - `FileLogProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取る外部 `git` CLI（`git log --no-color --no-decorate --no-use-mailmap -z [--skip=<n>] [-n <limit>] --format=...`、Git >= 2.0.0 必須）ルート・ディレクトリ・ファイル向けコミット履歴ローダ（コンストラクタ時の `git` 起動ゼロ、`Load` / `LoadContext` / `LoadPageContext`, `RangeLabel`, 非ブロックかつ冪等な `Close`）。常駐リポジトリハンドルおよびロード経路のミューテックスを持たない。ワーキングツリーモードでは `HEAD`、コミット差分モードでは `FromCommit..ToCommit` を Git 本体の History Simplification で走査し、`--` 以降は `:(literal)` pathspec を用いる。詳細モードでは `withGitDiffConfigArgs` と `--ignore-submodules=none` を適用した上で `--numstat`（`--diff-merges=first-parent --no-ext-diff --no-textconv --root --full-diff`、Git < 2.31 フォールバック時はマージコミットを `StatsLoaded=false` に保持）の `-z` リネーム／バイナリエントリを解析する。デフォルト上限は 100 件（`DefaultMaxLogEntries`、`LoadPageContext` は `skip >= 0` と `maxEntries == 0` 無制限読み込みに対応）、パストラバーサルおよび負の `skip` 入力を拒否する。
  - `pkg/gitutil/risk.go`:
    - `RiskProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取る外部 `git` CLI（`withGitDiffConfigArgs` + `log --no-color --no-decorate --no-use-mailmap --no-merges --no-ext-diff --no-textconv --ignore-submodules=none --root -z --name-only --format=...`、Git >= 2.0.0 必須）ストリーミング Churn / Author リスク分析器（コンストラクタ時の `git` 起動ゼロ、`Load` / `LoadContext`, 非ブロックかつ冪等な `Close`）。`runGitCommandWithGitDirStream` と `consumeGitRiskStream` で 1 コミットずつ逐次処理して対象外パスを即破棄し、対象は `tui.Run` 前に抽出した不変スナップショット（`collectTreeFileChanges`、`normalizeRiskFileChanges` は 0 行バイナリ／空ファイル／モード変更のみを保持し負値を `0` へクランプ）、範囲はコミット差分モードなら `FromCommit..ToCommit`、ワーキングツリーモードなら直近 90 日かつ最大 200 件の非マージコミット（秒単位切り上げの `--since` と `-n cap+1`）とする。`pkg/model/risk.go` の `model.ClassifyCommitSubject`、`model.ComputeFileRiskScore`、および共通正規化関数 `model.NormalizeRiskFilePath` / `NormalizeRiskDirPath` を使用し、メールのみより実表示名を優先、`walkAncestorDirs` で親ディレクトリの正確なユニークコミット数／Author 数および最大リスク・該当ファイル数をロールアップする。
  - `pkg/gitutil/signals.go`:
    - `SignalProvider`: `providerBase` を埋め込み `*RepositoryContext` を受け取るロックフリーな外部 `git` CLI（ワーキングツリーは `diff -p -U0`、コミット範囲は `diff-tree -p -U0 -r --no-commit-id`、`withGitDiffConfigArgs`・任意の `-w`・`--ignore-submodules=none`・`--no-ext-diff`・`--no-textconv`・`--no-color`・`gitTargetPathspec` を付与）ストリーミング追加行シグナルスキャナ（`SignalOptions`, `NewSignalProvider`, `LoadContext`, `parseSignalDiffStream`、コンストラクタ時の `git` 起動ゼロ、非ブロックかつ冪等な `Close`）。`PathFilter.ShouldProcess` で絞り込み、バイナリ・削除ファイルをスキップし、`bufio.Reader` で 64KB 超行を安全に読み取ってパッチ本文を保持せずに `model.SignalReport` を返す。
  - `repo.go`:
    - `OpenRepository(ctx, startPath)`: `git rev-parse --git-dir --is-bare-repository --is-inside-work-tree` でリポジトリ構成を検出し、ワーキングツリー内の場合のみ条件付きで `--show-toplevel` を呼び出し、`RepositoryContext{RepoRoot, GitDir, IsBare, HasWorkTree, HeadHash}` を返す。通常リポジトリ、リンク済み worktree（`git worktree add`、`--relative-paths`）、bare hub、`.git/`、および `.git/worktrees/<name>/` に対応（ワーキングツリー外では `RepoRoot = GitDir`・`HasWorkTree = false` とする）。
    - `HEAD` が有効なコミットへ解決できることを検証し、正規化済み SHA を `HeadHash` に保持して後続 `ResolveCommits` の重複 `rev-parse` を排除する。`git` 不在、リポジトリ未検出、またはコミット 0 件の空リポジトリの場合は終了コード `1` で終了し、キャンセル時は生の `context.Canceled`/`context.DeadlineExceeded` を返す。
  - `resolver.go`:
    - `ResolveCommits(ctx, repoCtx, opts)`: `resolveCommitHash`（`buildGitDirArgs` + `rev-parse --verify --quiet <ref>^{commit}`）によりリビジョン（短縮・完全 SHA-1/SHA-256 ハッシュ、タグ、ブランチ、`HEAD~n`）を解決する。有効な `repoCtx.HeadHash` を再利用し、3 点範囲では `ResolvedCommits.Commit1Hash` を保持して `FormatComparisonRange` の重複 `rev-parse` を排除する。空文字列および先頭 `-` の ref を拒否する（ゼロハッシュは `git rev-parse` および呼び出し元の明示的な `isZeroObjectHash` チェックで拒否）。
    - 3 点範囲（`...`）では `resolveMergeBase` でマージベースを算出する（`c1 == c2` は即時返却、通常は `buildGitDirArgs` + `merge-base <c1> <c2>`、Git >= 2.0.0。`stderr` 空の終了コード `1` は共通祖先なしとして確定し、`git` 不在や出力異常時は終了コード `1` のランタイムエラーを返す）。共通祖先が存在しない場合は終了コード `1` で失敗する。
    - TUI ヘッダ向けに現在ブランチ解決（`git symbolic-ref --quiet HEAD`、`refs/heads/` 除去）、短縮 SHA、およびブランチ・タグ情報（ストリーミング `git show-ref --tags -d` を使用し、`git` 不在や取得失敗時はタグ注釈を省略して縮退）を含む比較範囲ラベルを生成する `FormatComparisonRange(ctx, repoCtx, opts, resolved)` を提供する。
  - `diff.go`:
    - `DiffCommitsStream(ctx, repoCtx, fromHash, toHash, opts DiffOptions, consumer DiffConsumer)`: `buildGitDirArgs`、`withGitDiffConfigArgs`、`--ignore-submodules=none`、および `gitTargetPathspec(opts.PathFilter)` による任意の `-- <targetPrefix>` を付けて `git diff-tree --no-commit-id -r --raw --numstat -z`（`opts.IgnoreWhitespace` 時は `-w` を付与）をストリーミング実行し、`parseGitRawNumstatZStream` でレコードを解析、`consumer` 前後の `ctx.Err()` 検証および `opts.PathFilter.ShouldProcess(d.Path)` による厳密な除外判定を行う。コンシューマエラーやキャンセル時は `runGitCommandWithStreamExec` が子プロセスを即座に終了し、キャンセル時は生の `context.Canceled`/`context.DeadlineExceeded` を返す。
    - `DiffWorkingTreeStream(ctx, repoCtx, headHash, opts DiffOptions, consumer DiffConsumer)`: `repoCtx.HasWorkTree` を検証の上、同じ設定隔離フラグ（`opts.IgnoreWhitespace` 時は `-w` を付与）、`gitTargetPathspec`、`parseGitRawNumstatZStream`、`ctx.Err()` 検証、`PathFilter.ShouldProcess`、および即時キャンセル制御で `git -C <RepoRoot> diff --raw --numstat -z <headHash> -- [<targetPrefix>]` をストリーミング実行する（未追跡ファイルは自動除外）。
    - レガシーなバッファ呼び出し向けラッパーとして `DiffCommits` および `DiffWorkingTree` を維持する。
  - `walker.go`:
    - `WalkCommitHistoryStream(ctx, repoCtx, opts, pathFilter, consumer)`: `buildGitDirArgs` + `git log`（`--root -z --format=%x1e%H%x1f`、`opts.Fast` 時は `--name-only`／通常時は `--numstat`、条件付きの `-w`・`--no-merges`・`--first-parent`・`--since`・`--until`・`-n <MaxCount>`、`withGitDiffConfigArgs`、`--ignore-submodules=none`）をストリーミング実行し、`func(commitHash string, diffs []model.FileDiff) error` へ渡す。`opts.MaxCount == 0` かつ `gitTargetPathspec(pathFilter)` が成功する場合は、`--full-history`（`NoMerges` 時も含め `-s ours` マージ配下のサイドブランチコミットやマージコミットの欠落を防止）と `-- <targetPrefix>` を付与し、`opts.MaxCount > 0` 時は「リポジトリ最新 N コミット」契約を維持するため pathspec を付与しない。Git >= 2.31 では `--diff-merges=first-parent` を用い、Git `< 2.31` 環境では `-m` を省略して `%P` を取得し、マージコミットを明示的に `git diff-tree <p1> <hash>` で第 1 親比較するフォールバック（`opts.IgnoreWhitespace` 時の `-w` および `gitTargetPathspec` 対応、`-s ours` マージの第 2 親誤帰属を防止）へ自動切替する。`consumer` 前後の `ctx.Err()` 検証・`pathFilter.ShouldProcess` 最終判定・親ハッシュおよび `--numstat` 整数値の厳格検証を実施する。

### 3.5 `pkg/aggregator` パッケージ（ストリーミング集計・フィルタリング）
- **責務**: ストリーミングで受け取るファイル差分を、グループ化・正規化・決定的にソートされたバケットエントリへ変換する。
- **主要機能**:
  - **ストリーミングアキュムレータ（`StreamAggregator`）**:
    - `cmd/root.go` から中間スライス `[]model.FileDiff` を確保せず直接パイプ結合され、`Consume(model.FileDiff)` によりメモリ計算量 $O(D + F)$（$D$ = ユニークディレクトリバケット数、$F$ = 重複排除セットに保持するユニーク変更ファイルパス数）で逐次集計する。
    - `Result()` にて `passesThreshold` / `meetsMinPercent`（`big.Rat` による厳密な 10 進比較）で任意の集計後しきい値フィルタ（`MinPercent`、`MinLines`、AND 条件）を適用しつつ、フィルタ前の `Summary` 合計と各エントリの `Percent` を保持する。
    - 後方互換の `Aggregate(diffs, opts)` は内部で `StreamAggregator` へ委譲する。
  - **階層ツリーアキュムレータ（`TreeAggregator`）**:
    - サブツリーメトリクスを集約した再帰的ディレクトリツリー（`*model.TreeNode`）を構築する。`MinPercent`/`MinLines` 指定時はリーフファイルを絞り込み、空になった非ルートディレクトリを剪定しつつ、`Summary` および親ディレクトリの元集計値を保持する（TUI `t` と整合）。
  - **コード Churn アキュムレータ（`ChurnAggregator`）**:
    - コミット単位の変更を集計し、ディレクトリごとのコミット数、ユニークファイル数、累積変更行数を追跡する。任意の `MinPercent`（`SortCommits` 時はコミット関与率、それ以外は Churn シェア基準）と `MinLines`（`Churn` 基準）を集計後かつ `--top` 適用前に評価する。
  - **対象パス正規化・境界判定（`NormalizeTarget`）**:
    - CWD 相対の対象パスをクリーンなリポジトリルート相対パスへ変換する。シンボリックリンク経由の `cwd`/worktree パスと `git rev-parse --show-toplevel` の実パスとの差異を吸収するため、symlink フォールバック（`evalPathWithMissingTail`）を備える。
    - 集計前に対象境界外のファイルを除外する。
  - **深さスライス・ルート直下ファイル処理（`getBucketKey`）**:
    - 対象からの相対パスを `/` で分割する。
    - サブディレクトリを持たず対象ディレクトリ直下に位置するファイルはルートファイル（`is_root: true`）にまとめる。
    - サブディレクトリ配下のファイルは `--depth` セグメントまで切り出し、末尾に `/` を付与する。
  - **メトリクス集計**:
    - バケットごとのユニークファイル集合（`map[string]struct{}`）を追跡する。
    - `Added`、`Deleted` を合算し、符号付き差分 `Net = Added - Deleted` を算出する。
  - **決定的ソート（`sortEntries`, `sortTreeNodes`, `sortChurnEntries`）**:
    - `sortEntries`（`aggregator.go`）: フラットレポートを数値項目（`added`, `deleted`, `net`, `files`, `percent`）で降順ソート（同値は `path` 昇順でタイブレーク）し、`path` 指定時は昇順ソートする。
    - `sortTreeNodes`（`tree.go`）: 階層ツリーの子要素をディレクトリ優先で並べ、数値項目（`added`, `deleted`, `net`, `files`, `percent`）は降順（同値は `name` 昇順）、`path` 指定時は `name` 昇順でソートする。
    - `sortChurnEntries`（`churn_aggregator.go`）: Churn レポートを数値項目（`commits`, `churn`, `files`, `added`, `deleted`, `percent`）で降順ソート、`path` 指定時は昇順ソートする。`commits` の同値は `churn` → `path`、`churn` の同値は `commits` → `path` の順でタイブレークし、その他の数値項目は直接 `path` でタイブレークする。
    - `--reverse`（`-r`）指定時は全体の順序を反転する。

### 3.6 `pkg/formatter` パッケージ（出力フォーマット）
- **責務**: `Formatter` または `ChurnFormatter` インターフェースを実装し、`model.Report`、`model.TreeReport`、`model.ChurnReport` を各出力形式へレンダリングする。
- **主要モジュール**:
  - `table.go`: 列幅の動的計算、ANSI カラー、割合列、比例インラインバーグラフ（`--stat`）に対応。
  - `json.go`: スキーマ準拠の JSON 出力を生成。
  - `delimited.go`: RFC 4180 準拠の CSV / TSV ストリームを生成。
  - `markdown.go`: パスをコードスパンで保護し、合計行を太字にした GitHub Flavored Markdown テーブルを生成。
  - `tree.go`: 指標列・比例バーグラフ付きの Unicode 階層ツリー（`├──`, `└──`）を描画。
  - `churn_*.go`: コード Churn / ホットスポットレポート専用フォーマッタ（Table, JSON, CSV, TSV, Markdown）。

### 3.7 `pkg/tui` パッケージ（対話型ターミナル UI）
- **責務**: `bubbletea` を用いてディレクトリ差分階層の探索・ドリルダウンおよび単一ファイル色付き差分表示を行う対話型ターミナル UI を提供する。
- **主要機能**:
  - **端末保護**: `cmd/tui.go` にて `os.Stdin` に対する `isatty.IsTerminal()` / `isatty.IsCygwinTerminal()` 判定を実施し、非対話パイプラインでは終了コード `2` で安全に終了する。
  - **ナビゲーション・探索**: キーボード操作（`↑`/`↓`/`j`/`k` で選択移動、`Enter`/`Space`/`→` でディレクトリ開閉トグル、`←`/`h` で折りたたみ・親ノード移動）に対応。共通ヘルパー `statusBadgeSegments` により、メイン `Directory Tree` のファイル行・右ペインのファイルサマリー `Diff:` 行・`Details / Files` 直接ファイル行・Risk ディレクトリ／`Top Risk Files` 行へ `[A]`/`[M]`/`[D]`/`[B]` 変更種別バッジを統一表示する。
  - **コミット一覧モード（`pkg/tui/commit_list.go`、`C` キー）**: `Options.CommitListLoader` または `Options.LogLoader` 設定時に、左ペインを `Directory Tree`（`leftPaneTree`）と `Commits`（`leftPaneCommits`）の間で切り替える。先頭ページは `logCache`（`path: "."`, `isDir: true`, `includeStats: true`）と `model.LogEntry.IsMerge` を再利用し、`CommitListLoader` 設定かつ `Truncated == true` のときは左右どちらのペインからでも `+`（次の 100 件追加読み込み）／`a`（残り全件読み込み、`maxEntries == 0`）が可能（ハッシュ重複排除＋新規スライス確保により `L` 側の `logCache` を汚染しない）。右ペインのプレビューは `Options.CommitFilesLoader` および `commitDrillCache` を単一コミットドリルダウンと共有する。`m` のマージコミット絞り込み、`/` の大文字小文字を区別しないフィルタ、3 段階 `Esc` 解除、左右どちらのペインからでも `Enter` でドリルダウンし復帰時に選択・フィルタ・スクロール状態を完全保持する。
  - **比較範囲ヘッダ（`Options.RangeLabel`）**: `cmd/tui.go` が `gitutil.FormatComparisonRange(ctx, repoCtx, opts, resolved)` を上部 TUI ヘッダへ注入し、ワーキングツリーのブランチ／タグ情報、コミット範囲（`..` / `...`）、短縮 SHA を、決定的なタグ検索・ANSI サニタイズ・スタイル安全幅切り詰め（`headerRangeStyle` / `--no-color`）付きで表示する。
  - **オンデマンド色付き Diff プレビュー & Hunk ジャンプ**: 一本化された `Options.DiffLoader(ctx, path, ignoreWhitespace)`（`cmd/tui.go` から `gitutil.FileDiffProvider.LoadContext` を注入）経由で通常／空白無視 unified diff を非同期取得・キャッシュし、`diffCancel` によるキャンセル（`context.Canceled`/`context.DeadlineExceeded` は `diffCache`/`diffCacheIgnoreWS` を汚染せず、完了済み stale 応答のキャッシュは維持）、単調増加シーケンス番号による競合防止、表示幅での折り返し後の `lipgloss` スタイル適用、`--no-color` 尊重を行う。`]` / `[` でハンク（`@@`）間をラップアラウンド移動しビューポート上端へ揃える。`DiffLoader` が `nil` の場合は行数サマリー表示へフォールバックし、`w` トグルも無効化する。
  - **全行 Blame 表示・行番号同期・コミット詳細パネル**: `Options.BlameLoader(ctx, path)`（`gitutil.FileBlameProvider.LoadContext`、`git blame --porcelain` + `context.Context` キャンセル）により、全行 Blame 表示（`b`: `YYYY-MM-DD` 付き `Blame+Date`、`B`: 日付なしのコンパクト `Blame`）を切り替え可能。ワーキングツリーモードでは実ファイルを `HEAD` Blame へ対応付け（未コミット行は灰斜体の `(local)` ラベル＋緑色の本文で表示）、コミット差分モードでは対象コミットを表示する（削除ファイルは `[deleted]` フォールバック）。現在行と同一コミット ID（または `(local)` グループ）の行を `colorSameCommit`（`--no-color` では `*`）で強調表示し、右ペイン Blame フォーカス時の `h` キーで ON/OFF 切替可能（初期値 ON、セッション保持、フッター `[h] Highlight` / `[h] Highlight:off`、カーソルおよび `K`/`J` ブロックジャンプは維持）。Diff ⇄ Blame/Blame+Date 切替時は対応するソース行番号へカーソルを同期する（非同期読込中は `pendingLineSync` で遅延し、ビューポート中央付近に配置、有効な右ペイン検索が優先）。Diff・Blame 共通の論理行カーソル（選択背景 `colorSelected` + 太字、`--no-color` では `>`、初期値 0）および `Space` で開閉する下部コミット詳細パネル（最大 14 行、`Options.CommitLoader(ctx, hash)`、カーソル移動に自動追従）を備える。
  - **コミットログ表示（`l` / `L`）**: `Options.LogLoader(ctx, path, isDir, includeStats)`（`gitutil.FileLogProvider.LoadContext`、`git log -z --format=...` + `context.Context` キャンセル）により、コミット履歴表示（`l`: `Space` コミット詳細パネル対応の 1 行ログ、`L`: 全メッセージとコミット全体 `--numstat` 統計を含む詳細ログ）を切り替え可能。ルート・ディレクトリ・ファイルの全ノードに対応し、ツリー選択変更時もモードを維持し、ログ表示中は Diff ロードをスキップし、`(path, isDir, includeStats)` でキャッシュ（詳細キャッシュを 1 行表示へ再利用）する。古い応答やキャンセル済み応答はキャッシュを汚染せず破棄し、選択変更・モード切替・ドリルダウン遷移・`Q`/`Ctrl+C`・終了時（`defer model.cancelAllLoads()`）に実行中コマンドを即座にキャンセルする。ログ解除時は未キャッシュのメイン Diff ロードを自動再開する。
  - **動的ペインフォーカス・仮想スクロール**: `Tab` でツリーペインと軽量仮想ビューポート `detailViewport`（`pkg/tui/detail_viewport.go`）駆動の右ペイン（`j`/`k`, `u`/`d`, `PgUp`/`PgDn`, `g`/`G`, `Esc`）のフォーカスを切り替える。右ペイン各レンダラはレイアウト／検索インデックス構築と行描画を分離し、`View()` 時に可視範囲のみを折り返し・スタイル適用するため、20,000 行規模の Blame でもカーソル移動・フォーカス切替・`h` ハイライト切替を $O(\log N + \text{Height})$ に保つ。`rebuildVisibleNodes()` はフィルタ未適用時の高速パスと単一ボトムアップ DFS メモ化（`evaluateTreeFilters` / `evaluateQueryFilter`）を用いる。端末幅 `80–159` 桁では `60:40`（ツリーフォーカス）⇄ `30:70`（右ペインフォーカス）を動的に切り替え、`>=160` 桁では左ペイン幅を `min(width * 32 / 100, 68)`、残りを右ペインとして固定し、フォーカス切替時の幅変動・リフローを防ぐ。2 ペイン時は `<`/`>`/`=` で共通 `paneWidthOffset` を ±`4` 桁ずつ微調整・リセットでき（左最小 `20` 桁・右最小 `10` 桁でクランプ、クランプ壁ではオフセットをサイレント上書きしない no-op 保護あり、1 ペイン幅へのリサイズ時も値保持）、非ゼロ時はステータスバーに `Width: ±N`、フッターに `[</>] Width`（優先度 3）を表示する。
  - **右ペインインクリメンタル検索**: 右ペインフォーカス時の `/` で、`Diff`、`Blame`/`Blame+Date`、`Log Oneline`、`Log Detail` を横断して大文字・小文字を区別しない部分文字列検索を開始する（検索不可の `Details / Files` ではツリーフィルタへフォールバック）。折り返し対応のルーン範囲ハイライト（`searchMatchActiveStyle` / `searchMatchStyle`、`--no-color` では装飾なし）、`n`/`N` ラップアラウンド移動、2 段階 `Esc`（検索解除 → フォーカス復帰）、同一ノード内モード切替時のクエリ保持をサポートする。
  - **対話型ソート**: `s` キーで差分再計算なしにツリーノードをメトリクス順に動的再ソートする。
  - **Churn / Author リスク指標（`Options.RiskLoader(ctx)`）**: ツリーペインの `c` で切り替えるオプトイン 3 段階モード（`riskModeOff` → `riskModeBadge` → `riskModeFull`）。初期値 `Off` のため起動時履歴走査コストはゼロで、既存レイアウトと 6 項目 `s` ソートサイクルを維持する。初回有効化時に `RiskLoader` を非同期実行して `riskLoadedMsg` をキャッシュする（`Q`/`Ctrl+C`/終了時にキャンセルし `riskLoaded`/`riskErr` を汚染せず、`cancelViewLoads()` は `invalidateRiskLoad()` を含めないためドリルダウン遷移や `c` の `Off` 切替時は実行継続して静かにキャッシュ）。有効時はツリーへ `[!]`（HIGH）／`[~]`（MED）バッジ（`Badge+Churn` 時は `Nc/Na` 件数も追加）を表示し、`contentHeight > 5` のとき右ペイン 5 行目ヘッダ（`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`）を確保し、ディレクトリ画面にリスク／Churn サマリーと `Top Risk Files` を表示し、`s` サイクルに `risk` / `commits` を追加する（`Off` 復帰時に `added` へリセット）。`?` ヘルプモーダルは端末サイズにクランプされる連結タブ（`1 Keybindings` ⇄ `2 Risk Scoring`、`Tab`/`Shift+Tab`/`←`/`→`/`h`/`l`/`1`/`2` で切替）として縦スクロール（`j`/`k`/`↑`/`↓`/`u`/`d`/`PgUp`/`PgDn`/`g`/`G`、`?`/`Esc`/タブ切替時にリセット）および `21×13` 未満の極小端末向けコンパクト表示に対応し、[tui-risk-guide.md](tui-risk-guide.md) と連携した採点基準を要約表示する。安全なプレーンテール切り詰めにより ANSI エスケープ分断を防ぎ、`--no-color` 時はすべての ANSI 装飾を省く。
  - **追加行シグナル強調（`Options.SignalLoader(ctx)`）**: 共通の単語境界マッチャー（`pkg/model/signals.go`）で追加行（`+`）内の `FIXME` / `HACK` / `XXX` / `BUG` / `TEMP` / `panic(`（`SignalHigh`）と `TODO`（`SignalWarn`）を検出する。メイン Diff（`pkg/tui/detail_diff.go`）およびコミットドリルダウン（`pkg/tui/commit_drill.go`）の双方でインライン強調（優先度: 検索一致 > シグナル > ベース行）、`Diff:` ヘッダの件数表示（`Signals: ...`）、`{` / `}` による前後ジャンプを提供する。ツリーペインでは `!` キーでオプトインの横断スキャン（`signalModeOff` → `signalModeBadge` → `signalModeOnly`）を切り替え、ストリーミング `gitutil.SignalProvider`（`git diff -p -U0` / `git diff-tree -p -U0`、`-w` / `PathFilter` 対応、`bufio.Reader` による 64KB 超行の安全な読み取り）で `[!N]` / `[?N]` バッジを表示し、`Esc` で `Only` を `Badge` へ解除する。
  - **単一コミットドリルダウン（`Options.CommitFilesLoader(ctx, hash)` / `Options.CommitPatchLoader(ctx, hash, path, ignoreWhitespace)`）**: `focusDetail` でコミット行（`l`/`L` ログ、Blame、または Blame 読込済み Diff）上で `Enter` を押すと、ロックフリーな `gitutil.CommitDiffProvider`（`pkg/gitutil/commit_diff.go`、`filediff.go` の `loadCommitFilePatchCLI` を再利用）をバックエンドとする独立した `commitDrillState`（`pkg/tui/commit_drill.go`）へ遷移する。`filesCancel` / `patchCancel` を独立管理し、脱出・別コミット再進入・ファイル切替・`w` トグル・`Q`/`Ctrl+C`/終了時にキャンセルし、キャンセル応答で `commitDrillCache` / `commitPatchCache` を汚染しない。左ペインに全展開・リポジトリ全体の `[A]`/`[M]`/`[D]`/`[B]` バッジ付き `Commit Files` ツリー（`FileDiff.Status` / `TreeNode.Status` 伝播）、右ペインにコミットメタデータ／メッセージまたは単一コミット unified diff（ハンクジャンプ・インクリメンタル検索対応）を表示し、セッションキャッシュとシーケンスカウンタを用いる。`Backspace` または左ペイン `Esc` で `m.drill` を破棄し、未キャッシュのメイン Diff ロードを再開しつつメイン画面状態を欠損なく復元する。
  - **リリースサマリーダッシュボード & Author フィルタ（`S` キー）**: `pkg/tui/summary_modal.go` と `pkg/model/summary.go` に実装され、`?` ヘルプモーダルと `renderModalTabBar` を共有する。`1 Overview` は `TreeReport` から即座にステータス内訳・ドメインバランス（`ClassifyFileDomain`）・上位 5 ディレクトリを集計し、`2 Authors` は `riskMode` を有効化せずに `RiskProvider` の 1 パス `RiskReport.Authors` キャッシュを再利用して `Enter` による Author フィルタを提供する（`/` パスフィルタ、`t` しきい値フィルタ、`!` シグナルのみフィルタと併用でき、`Esc` はパス → Author → しきい値 → シグナルのみの順で解除）。
  - **空白無視トグル（`w`）& しきい値フィルタ（`t`）**: 一本化された `Options.DiffLoader` / `Options.CommitPatchLoader` が常に `ignoreWhitespace` をサポートして `w` トグルを支え、個別セッションキャッシュ（`diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`）、キャンセル制御、古い応答の破棄ガード、ドリルダウンへの継承・復元を行う。`Options.IgnoreWhitespace` は `DiffLoader != nil` 時に右ペイン Diff の初期状態を決定する（`cmd/tui.go` が `-w` / `--ignore-all-space` から注入。以降の `w` トグルは右ペインのみ対象で左ペイン集計の再実行はしない）。`thresholdMode`（`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`）は `rebuildVisibleNodes()` 内で単一パスの `evaluateTreeFilters`（参照ヘルパー `nodeMatchesActiveFiltersWithThreshold` / `countThresholdHiddenFiles` と等価）によりリーフノードを絞り込み、集計値変更や折りたたみディレクトリ自動展開を行わず、同じ走査パスで非表示件数を算出して通知する。
  - **外部 Context 連携（`tui.Run(ctx, report, opts)`）**: `ctx context.Context` を受け取って `AppModel.baseCtx = ctx` に設定し、`tea.WithContext(ctx)`（および任意の `Stdin`/`Stdout`）付きで Bubble Tea を起動する。外部 `SIGINT`/`SIGTERM` 時は即座に終了（`main.go` 側で Exit Code `130` へマップするため `context.Canceled`/`context.DeadlineExceeded` をラップしたエラーを返却）し、実行中の全ローダー Context をキャンセルする。
  - **2 行フッター（`pkg/tui/footer.go`）**: メイン画面・ドリルダウン・コミット一覧モード（`C`）・`/` 入力ビューの全体で固定 2 行フッターを描画する（1 行目: `statusBarStyle` のステータスバー、2 行目: `keyHintBarStyle` と `formatKeyHintRow` による優先度付きキーバインドバー。右端に `[?] Help  [Q] Quit`／入力時は `[Ctrl+C] Quit` を固定し、狭幅端末では項目単位で省略）。`adjustScroll()` は `paneDimensions()` から表示行数を算出し、描画ツリー高さとスクロール追従を一致させる。

---

## 4. 処理フロー・シーケンス

### 4.1 エンドツーエンド実行シーケンス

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

    User->>Main: git-dirstat [OPTIONS] [ARGS] を実行
    Main->>Cmd: ExecuteContext(ctx) (signal.NotifyContext)
    Cmd->>Cmd: ParseAndValidate()
    alt 不正な引数またはフラグ競合
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: stderr へ出力して os.Exit(2)
    end

    Cmd->>Git: OpenRepository(ctx, cwd) (.git 検出・HeadHash 保持)
    alt リポジトリ未検出または空リポジトリ
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: stderr へ出力して os.Exit(1)
    end

    Cmd->>Cmd: resolveExcludePatterns() (.git-dirstat-ignore 自動読込)
    alt デフォルト除外ファイル読込不可
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: stderr へ出力して os.Exit(2)
    end

    Cmd->>Git: ResolveCommits(ctx, repoCtx, opts) (HeadHash 再利用・参照解決・マージベース算出)
    alt 参照解決失敗または 3 点範囲で共通祖先なし
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: stderr へ出力して os.Exit(1)
    end

    Cmd->>Agg: NewStreamAggregator(opts)
    Agg->>Fltr: NewPathFilter(targetPrefix, exclude)
    Cmd->>Agg: agg.PathFilter()
    Agg-->>Cmd: pathFilter

    alt 0 引数 (ワーキングツリー vs HEAD)
        Cmd->>Git: DiffWorkingTreeStream(ctx, repoCtx, headHash, DiffOptions{PathFilter, IgnoreWhitespace}, agg.Consume)
    else 1〜2 コミット引数 (コミット vs コミット)
        Cmd->>Git: DiffCommitsStream(ctx, repoCtx, fromHash, toHash, DiffOptions{PathFilter, IgnoreWhitespace}, agg.Consume)
    end

    loop 各 --raw --numstat -z レコード (任意の -- <targetPrefix>)
        Git->>Git: parseGitRawNumstatZStream (パッチ生成ゼロ)
        Git->>Fltr: ShouldProcess(d.Path)
        alt 対象外または除外対象
            Git->>Git: レコードを即座に破棄
        else 対象ファイル
            Git->>Agg: consumer(model.FileDiff)
            Agg->>Agg: バケットメトリクス蓄積
        end
    end
    Git-->>Cmd: nil (成功)

    Cmd->>Agg: agg.Result()
    Agg->>Agg: エントリソート・サマリー算出
    Agg-->>Cmd: model.Report

    Cmd->>Fmt: Format(stdout, report)
    Fmt->>User: 標準出力 (Table / JSON / CSV / TSV / Markdown — Tree は TreeAggregator + TreeFormatter 経由)
    Cmd-->>Main: nil (成功)
    Main->>User: os.Exit(0)
```

---

## 5. エラーハンドリング・終了コード戦略

POSIX 規約および仕様書 §7 に従い、エラーは厳格に分類される。

| 終了コード | 分類 | 発生条件 | 実装 |
| :---: | :--- | :--- | :--- |
| `0` | **成功** | 処理の正常完了（差分 0 件を含む）。 | `os.Exit(0)` |
| `1` | **Git／実行時エラー** | - `.git` リポジトリディレクトリが見つからない<br>- コミットが 0 件の空リポジトリ<br>- 解決不能なコミットハッシュ、破損したタグ／ブランチ<br>- 3 点範囲で共通祖先が存在しない | `model.NewRuntimeError(format, ...)` |
| `2` | **ユーザー入力エラー** | - `--depth < 1`<br>- 不正な `--sort` または `--format` 指定<br>- 不正な `--min-percent`（`< 0`, `> 100`, `NaN`, `Inf`）または `--min-lines < 0`<br>- 不正な範囲構文（例: `....`）<br>- 範囲記法と追加コミット引数の併用、または 3 件以上の位置コミット引数<br>- `--` 以降の複数対象パス、またはリポジトリルート外の対象パス<br>- `-t` と `-- <path>` の同時指定<br>- 読込不能な除外パターンファイル（`--exclude-from` または `<repo-root>/.git-dirstat-ignore`）<br>- 非端末環境での対話型 TUI 起動<br>- `churn` 入力エラー（`--top < 0`、`--max-count < 0`、不正な `--since`／`--until`、位置リビジョン引数 2 個以上）<br>- 未定義フラグ（Cobra / pflag エラー） | `model.NewInputError(format, ...)` |
| `130` | **中断／キャンセル** | - `SIGINT` / `SIGTERM` またはコンテキストキャンセル・タイムアウトによる中断（`stderr` 空） | `main.go` `run(ctx, ...)` |

- すべてのエラーメッセージは `os.Stderr` のみに書き出す。
- `main.go` をエラー報告および終了コード決定の単一窓口とするため、Cobra の `SilenceErrors: true` および `SilenceUsage: true` を設定している。

---

## 6. テスト戦略・品質保証

### 6.1 テストレベル
1. **単体テスト**:
   - `main_test.go`: 終了コードマップ（`0`/`1`/`2`/`130`）、`nil` ctx 正規化、無関係な入力エラーの非マスクを検証。
   - `cmd/`: `args_test.go`, `root_test.go`, `root_tui_unix_test.go`, `churn_test.go`, `tui_test.go` — 位置引数の組み合わせ、範囲省略記法、フラグ検証、バージョン解決、除外ファイル読込（`-i` の単一読込 FIFO 委譲検証を含む）、`context.Context` キャンセル、TUI 配線、終了コード `2` 検証を実施。
   - `pkg/filter/`: `filter_test.go` — `.gitignore` 互換マッチング、否定ルール、エスケープ、パターンファイル読込を検証。
   - `pkg/model/`: `errors_test.go`, `risk_test.go`, `signals_test.go`, `summary_test.go` — 終了コードエラー契約、コミット件名分類、リスクスコア算出、シグナルキーワード検出、ドメイン分類、リリースサマリー生成をテスト。
   - `pkg/gitutil/`: `testhelper_test.go`, `gitcli_test.go`, `repo_test.go`, `resolver_test.go`, `resolver_range_test.go`, `diff_test.go`, `diff_workingtree_test.go`, `filediff_test.go`, `commit_diff_test.go`, `blame_test.go`, `log_test.go`, `risk_test.go`, `signals_test.go`, `walker_test.go`, `worktree_integration_test.go`, `providers_common_test.go` — `TestMain` テンプレートリポジトリ複製・`fastImportTestRepo`・環境非依存テストの `t.Parallel()` を用い、リポジトリオープン（通常、リンク済み worktree、bare hub、`.git/`、`.git/worktrees/<name>/`、`core.worktree`/サブモジュール対策、不正な `GIT_*` 環境隔離）、起動時 `git` 呼出回数重複排除、git CLI ヘルパー（`gitTargetPathspec`）、リビジョン／範囲解決、比較範囲ラベル生成、マージベース・タグ収集、バイナリ／ストリーミング差分、`-t <target>` pathspec プッシュダウンとフォールバック、モードのみ変更、特殊文字／Unicode／タブ／クォートパス、空白無視差分、Blame 対応付け、パス別ログ（Git diff 設定隔離を含む）、リスク分析（0 行／バイナリファイル保持を含む）、追加行シグナルスキャン、単一コミットドリルダウン、履歴走査（Git `< 2.31` フォールバックおよび `-s ours` マージ下の `--full-history` を含む）、コンテキストキャンセル、および `Load`+`Close` 並行レース安全性を検証。
   - `pkg/aggregator/`: `aggregator_test.go`, `threshold_test.go`, `tree_test.go`, `tree_status_test.go`, `churn_aggregator_test.go` — 深さスライス、ルートファイルバケット化、しきい値フィルタ、ツリーステータス伝播、Churn 蓄積、タイブレーク付き決定的ソートを検証。
   - `pkg/formatter/`: `formatter_test.go`, `table_additional_test.go`, `markdown_test.go`, `tree_test.go`, `churn_test.go` — Table、JSON、CSV、TSV、Markdown、Tree、Churn の各出力形式を検証。
   - `pkg/tui/`: `app_test.go`, `cancel_context_test.go`, `commit_drill_test.go`, `commit_list_test.go`, `detail_blame_highlight_test.go`, `detail_blame_test.go`, `detail_diff_test.go`, `detail_log_test.go`, `detail_search_test.go`, `detail_sync_test.go`, `detail_viewport_test.go`, `diff_ws_threshold_test.go`, `footer_test.go`, `help_modal_test.go`, `pane_resize_test.go`, `risk_test.go`, `signals_test.go`, `summary_modal_test.go`, `tree_status_badge_test.go` — 対話型ツリー操作、ステータスバッジ、Diff／Blame／Log 描画、仮想ビューポート、全 9 ローダーと `tui.Run(ctx, ...)` のコンテキストキャンセル、右ペイン検索、行同期、リスクモード、シグナルスキャン／強調、コミット一覧ページング、コミットドリルダウン、ヘルプモーダル上限クランプ／スクロール／コンパクト表示、サマリーモーダル、ANSI/制御文字サニタイズ、ツリー／ドリルダウンのスクロールクランプ、空白無視／しきい値トグル、ペイン幅調整、レスポンシブ 2 行フッターをテスト。
2. **結合テスト（`test/e2e_test.go`, `test/churn_e2e_test.go`, `test/tree_e2e_test.go`, `test/signal_unix_test.go`）**:
   - `TestMain` で共有バイナリ（`sharedTestBinPath`）とテンプレートリポジトリを生成し、`c.Dir = dir`（`os.Chdir` 不使用）で並列実行する。ブランチ作成、3 点範囲のマージベース、ステージ済み／未ステージ変更、未追跡ファイル除外、`-t <target>` pathspec プッシュダウンと `.git-dirstat-ignore`/`-e` 否定ルールの組み合わせ、CLI 終了コードなど実ワークフローを検証する。
   - `test/churn_e2e_test.go`: コミット履歴走査、`--since` / `--until` フィルタ、`-t <target>` pathspec プッシュダウン、`-n` 最新 N 件契約、マージコミット、ホットスポットメトリクスの正確性を検証。
   - `test/tree_e2e_test.go`: 階層 ASCII/Unicode 罫線生成および再帰的な深さ描画を検証。
   - `test/signal_unix_test.go`（`//go:build unix`）: `SIGINT` / `SIGTERM` 送信時に終了コード `130` かつ空の stdout/stderr で終了することを検証。

### 6.2 リソースおよび並行処理の安全性
- `runGitCommandWithStreamExec` 内のサブプロセス標準出力パイプは、早期中断・エラー時に必ずキャンセル・クローズされ、`cmd.Wait()` で確実に回収されるため、ゾンビプロセスやパイプリークを発生させない。
- 機械可読な `git` CLI 出力（`--raw --numstat -z`, `--name-only`, `-z --format=...`）を制限付きバッファで逐次ストリーミング処理し、パッチ本文やオブジェクトツリーのヒープ展開を行わないことでメモリ消費を制御する。
