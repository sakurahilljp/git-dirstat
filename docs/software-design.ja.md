# ソフトウェア設計書: git-dirstat

> 英語版: [software-design.md](software-design.md)

## 1. はじめに

### 1.1 目的
本書は、Git リポジトリ内の変更を調査し、ディレクトリ単位で変更統計を集計するコマンドラインツール `git-dirstat` のソフトウェアアーキテクチャ、モジュール分割、データモデル、および内部制御フローを規定する。[`docs/git-dirstat-spec.md`](git-dirstat-spec.md) に基づく技術設計仕様を提供する。

### 1.2 設計目標・原則
- **Pure Go かつ CGO 依存ゼロ**: ホストマシンにネイティブ `git` CLI や外部 C ライブラリをインストールすることなく、完全に自己完結した静的バイナリとして動作する。
- **単方向パイプラインアーキテクチャ**: 疎結合で明快なデータパイプライン（`CLI 入力解決 -> Git 差分抽出 -> パス正規化・深さ別集計 -> 出力フォーマット変換`）に従う。
- **Git セマンティクスへの厳密な準拠**: Git 標準の範囲指定記法（`..`、`...`）、マージベース計算、およびワーキングツリー差分計算（ステージ済み・未ステージの変更を合算し、未追跡ファイルは除外）を忠実に再現する。
- **決定的なエラー・終了コード契約**: シェルスクリプトや CI/CD パイプラインへ安全に統合できるよう、終了コード（`0`: 正常終了、`1`: Git／実行時エラー、`2`: ユーザー入力エラー）を厳格に運用する。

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
        GitDiff["pkg/gitutil/diff.go: 並列ストリーミング差分抽出 (commit / working tree)"]
        GitWalk["pkg/gitutil/walker.go: Churn 分析用コミット履歴走査"]
        GitFileDiff["pkg/gitutil/filediff.go: オンデマンド単一ファイル unified diff プロバイダ"]
        GitBlame["pkg/gitutil/blame.go: 全行 Blame・コミット詳細プロバイダ"]
        GitLog["pkg/gitutil/log.go: パス別コミット履歴プロバイダ"]
        GitRisk["pkg/gitutil/risk.go: 非同期 Churn / Author リスク分析"]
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
        TUIApp["pkg/tui/app.go: ツリー・Diff・Blame・Log ブラウザ"]
        TUIDrill["pkg/tui/commit_drill.go: 独立した単一コミットドリルダウン画面"]
        TUISummary["pkg/tui/summary_modal.go: タブ式リリースサマリー・Author フィルタモーダル"]
        TUIFooter["pkg/tui/footer.go: 2 行ステータス・優先度付きキーバインドフッター"]
        TUIStyles["pkg/tui/styles.go: Lipgloss スタイル定義"]
    end

    subgraph Domain["ドメインモデル"]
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

### 2.2 パイプラインデータフロー

```text
[CLI 引数・フラグ]
       │
       ▼ (cmd.ParseAndValidate)
[model.Config: TargetPath, Depth, Sort, Reverse, Exclude, Format, Workers, ShowPercent, ShowGraph, Tree, Interactive, NoColor, CommitOpts]
       │
       ▼ (gitutil.OpenRepository)
[RepositoryContext: Repo, RepoRoot]
       │
       ▼ (cmd.resolveExcludePatterns: .git-dirstat-ignore 自動読込)
[Config.Exclude: ファイル指定パターン + CLI -e パターン]
       │
       ▼ (gitutil.ResolveCommits)
[ResolvedCommits: baseCommit, toCommit, isWorkingTree]
       │
       ▼ (aggregator.NewStreamAggregator & PathFilter)
[filter.PathFilter: TargetPrefix, ExcludePatterns]
       │
       ▼ (gitutil.DiffCommitsStream / DiffWorkingTreeStream with DiffOptions{PathFilter, Workers})
[ストリームコールバック: model.FileDiff (パッチを逐次 GC)]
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
  - `cmd/root.go`: ルート Cobra コマンド（`NewRootCommand`）を初期化する。`resolveVersion` で CLI バージョンを解決する（リンク時 `-ldflags` 上書きを優先し、`debug.ReadBuildInfo()` のモジュールバージョン / VCS リビジョンにフォールバック）。`--format tree`、`--tree`、対話型 `-i / --interactive` フラグに対応し、通常集計・ツリー出力・対話型 TUI のいずれかへ処理を振り分ける。
  - `cmd/args.go`:
    - `cmd.ArgsLenAtDash()` を使い、コミット引数と `-- <target-path>` を分離する。
    - `-t / --target` と `-- <target-path>` の同時指定を禁止する（終了コード `2`）。
    - 0 引数、1 引数（`<commit>`）、2 引数（`<c1> <c2>`）、2 点範囲（`..`）、3 点範囲（`...`）を解析し、省略された側（例: `..feature`、`main..`）は自動的に `HEAD` として補完する。
    - `--exclude-from` で指定された外部除外パターンファイルを `filter.LoadPatternsFromFile` で読み込み、CLI の `-e` / `--exclude` パターンより前に `Config.Exclude` へ格納する。存在しない・読めないファイルは即座に終了コード `2` で失敗する。
    - `resolveExcludePatterns`（`cmd/root.go`、`cmd/tui.go`、`cmd/churn.go` で `gitutil.OpenRepository` 直後に呼出）を提供し、`--exclude-from` 未指定時に `<repoRoot>/.git-dirstat-ignore` を自動読込して CLI `-e` パターンより前に配置する。サブディレクトリ内の ignore ファイルは読み込まず、読めないファイルやディレクトリの場合は終了コード `2` で失敗する。
    - `--depth >= 1`、`--workers >= 0`（`1` = 直列、`0` = CPU コア数へ自動スケール）、有効なソート項目（`files`, `added`, `deleted`, `net`, `path`, `percent`）、対応フォーマット（`table`, `json`, `csv`, `tsv`, `markdown`, `tree`）を検証する。
  - `cmd/churn.go`: `churn` / `hotspot` サブコマンドを初期化する。期間フィルタ（`--since`, `--until`）、探索深さ、履歴件数（`-n`）、および各オプション（`--fast`, `--no-merges`, `--first-parent`, `--top`）を検証する。除外パターンの優先順位（ファイル指定 → CLI 指定）は `cmd/args.go` と同一。
  - `cmd/tui.go`: `tui` サブコマンドを初期化する。対話型 UI 起動前に `isatty` で `os.Stdin` が端末（TTY）であることを確認し、`FileDiffProvider`、`FileBlameProvider`、`FileLogProvider`、`RiskProvider`、`CommitDiffProvider` を構築する（独立した `*git.Repository` ハンドルを開く 4 プロバイダ — `FileBlameProvider`、`FileLogProvider`、`RiskProvider`、`CommitDiffProvider` — は `defer Close()` でライフサイクル管理）。各ローダを `tui.Run` へ注入する。

### 3.2 `pkg/model` パッケージ（ドメインエンティティ）
- **責務**: 外部依存ゼロで、パッケージ間を横断するイミュータブルなデータモデル、設定構造体、およびドメインエラーを定義する。
- **主要型**:
  - `Config`: 検証済みの実行設定（`Workers`, `ShowPercent`, `ShowGraph`, `Tree`, `Interactive`, `NoColor` を含む）。
  - `CommitOptions`: 解析済みコミット比較種別（`CommitSpecType`）および参照文字列。
  - `FileDiff`: ファイル単位の変更情報（`Path`, `Added`, `Deleted`, `IsBinary`, `FileChangeStatus` による `Status`: `A`/`M`/`D`）。
  - `Entry`: ディレクトリバケットの集計値（`Path`, `IsRoot`, `Files`, `Added`, `Deleted`, `Net`, `Percent`）。
  - `Summary`: 全体の合計値（`TotalFiles`, `TotalAdded`, `TotalDeleted`, `Net`）。
  - `Report`: 対象パス、深さ、サマリー、エントリ一覧を保持するトップレベルレポート。
  - `TreeNode` & `TreeReport`: ツリーフォーマッタおよび TUI ブラウザ向けの階層ディレクトリツリー構造（`Percent`, `Status`, `IsBinary`, `FileDiffs` を含む）。
  - `FilePatch`, `BlameLine`, `SourceBlameLine`, `CommitInfo`, `FileBlame`, `LogEntry`, `PathLog`, `CommitFilesReport`（`pkg/model/diff.go`）: オンデマンド unified diff プレビュー、全行 Blame 対応付け、コミット詳細パネル、コミット履歴ログ、および単一コミットドリルダウン用のドメインモデル。
  - `RiskLevel`, `NodeRisk`, `AuthorSummary`, `RiskReport`（`pkg/model/risk.go`）: Churn / Author リスク評価用のモデルと純粋ヘルパー関数（`ClassifyCommitSubject`, `ComputeFileRiskScore`, パス正規化関数）。
  - `DomainCategory`, `DomainStat`, `TopDirStat`, `StatusBreakdown`, `ReleaseSummary`（`pkg/model/summary.go`）: TUI リリースサマリーダッシュボード用のモデルと純粋な分類・集計ビルダ（`ClassifyFileDomain`, `BuildReleaseSummary`）。
  - `ChurnConfig`, `ChurnEntry` & `ChurnReport`: コミット頻度、累積変更行数、ホットスポット順位を表すモデル。
  - `ExitCodeError`: Go の `error` インターフェースを満たし、整数終了コード（`1` または `2`）を保持するエラー型。

### 3.3 `pkg/filter` パッケージ（事前フィルタリング）
- **責務**: Git エンジン側で不要な差分計算をスキップするための高速な対象境界判定・`.gitignore` 互換除外判定（`doublestar/v4` 利用、ブレース展開無効、ファイル単位の後勝ち否定評価）、およびパターンファイル読込を提供する。
- **主要モジュール**:
  - `filter.go`:
    - `PathFilter`: 除外パターンを検証済み `ignoreRule`（`doublestar.ValidatePattern`）へ事前コンパイルし、対象ディレクトリプレフィックス（先頭 `/` を正規化）と除外ルールを逆順短絡評価（後勝ち）する。
    - `ShouldProcess(path)`: 単一パスの処理対象判定を行う。
    - `ShouldProcessChange(from, to)`: 変更ペアを評価し、対象境界をまたぐ移動・リネームを安全に取り扱う。
    - `LoadPatternsFromFile(filePath)`: 外部ファイルから `.gitignore` 互換パターンを 1 行ずつ読み込み、空行と先頭列 `#` コメントをスキップし、エスケープ（`\#`, `\!`, `\ `）を保持したまま非エスケープの末尾スペースを除去する。

### 3.4 `pkg/gitutil` パッケージ（Git エンジン）
- **責務**: 外部プロセスを起動せず、`go-git/v5` のみで Git リポジトリへアクセスする。
- **主要モジュール**:
  - `pkg/gitutil/filediff.go`:
    - `FileDiffProvider`: スレッドセーフ（`sync.Mutex`）なオンデマンド単一ファイル unified diff 生成器。`go-git`（`utils/diff.Do` + `plumbing/format/diff.UnifiedEncoder`）を用いてコミット間比較・ワーキングツリー比較の両方をサポートする。`Load` および `LoadWithOptions(path, ignoreWhitespace)`（行単位の ASCII 空白正規化を行い、元の行テキストと正確なハンク行番号を復元）を提供する。
    - バイナリ判定、片側 2 MiB のファイルサイズ上限、2,000 行の出力打ち切り、およびワーキングツリー読込時の安全なリポジトリルート相対パス検証を強制する。
  - `pkg/gitutil/blame.go`:
    - `FileBlameProvider`: Pure Go（`git.Blame`）による単一ファイル Blame、全行ソース対応付け、コミットメッセージ読込を担う。`FileDiffProvider` との `go-git` `ObjectStorage` データ競合を防ぐため、専用の `sync.Mutex` を持つ独立した `*git.Repository` ハンドルを開く（`Load`, `LoadCommit`, `Close`）。
    - 空ファイルの早期返却、1 MiB のファイルサイズ上限、バイナリ判定、ストリーミング 5,000 行上限、および共通の安全なディスクパス検証（`resolveSafeRepoPath`）を実施する。
  - `pkg/gitutil/commit_diff.go`:
    - `CommitDiffProvider`: 遅延オープン・`sync.Mutex` 保護・`Close()` 対応の Pure Go 単一コミットドリルダウンローダ。リポジトリ全体の変更ファイル一覧（`LoadCommitFiles`: 第 1 親との差分、ルートコミットは空ツリーとの差分、上限 500 件、`pkg/aggregator` 経由で全展開済みの `model.TreeReport` を構築）および単一ファイル unified diff（`LoadCommitFilePatch` / `LoadCommitFilePatchWithOptions`: `filediff.go` の `diffTreesForFile` を再利用）を計算する。
  - `pkg/gitutil/log.go`:
    - `FileLogProvider`: ルート・ディレクトリ・ファイル向けの Pure Go コミット履歴ローダ。専用 `sync.Mutex` 付き独立 `*git.Repository` ハンドルを開く（`Load`, `RangeLabel`, `Close`）。ワーキングツリーモードでは `HEAD` から走査（`repo.Log` + `LogOrderCommitterTime` + `PathFilter`）し、コミット差分モードでは厳密な DAG 範囲フィルタ（`reachable(ToCommit) \ reachable(FromCommit)`、ベース除外集合を遅延キャッシュし `object.DiffTree` でパス判定）を適用する。デフォルト上限は 100 件（`DefaultMaxLogEntries`）。必要に応じてコミット全体の統計（`Commit.Stats()`）を算出し、マージコミットを含め、パストラバーサル入力を拒否する。
  - `pkg/gitutil/risk.go`:
    - `RiskProvider`: Pure Go の非同期 Churn / Author リスク分析器。最初の非空 `Load` 呼出時に専用 `sync.Mutex` 付きの独立 `*git.Repository` ハンドルを遅延オープンする（`Load`, `Close`、`Close` 後の呼出もガード）。パッチ生成を行わず `object.DiffTree` のみを 1 コミットあたり 1 パス走査し、対象はコミット差分モードなら `FromCommit..ToCommit` の非マージコミット、ワーキングツリーモードなら直近 90 日かつ最大 200 件の非マージコミットに限定する。検査対象は `tui.Run` 前に抽出した不変スナップショット（`collectTreeFileChanges`）に絞り、`pkg/model/risk.go` の `model.ClassifyCommitSubject`、`model.ComputeFileRiskScore`、および共通正規化関数 `model.NormalizeRiskFilePath` / `NormalizeRiskDirPath` を使用する。メールのみより実表示名を優先し、`walkAncestorDirs` で親ディレクトリの正確なユニークコミット数／Author 数および最大リスク・該当ファイル数をロールアップする。
  - `repo.go`:
    - `OpenRepository(startPath)`: `DetectDotGit: true` と `EnableDotGitCommonDir: true` を指定して CWD から上位へ `.git` を探索する（`commondir` 参照をたどることで `git worktree` 環境へ完全対応）。
    - `repo.Head()` を検証し、`.git` が見つからない場合やコミットが 0 件の空リポジトリは終了コード `1` で終了する。
  - `resolver.go`:
    - `repo.ResolveRevision()` によりリビジョン（短縮・完全 SHA ハッシュ、タグ、ブランチ、`HEAD~n`）を解決する。
    - 3 点範囲（`...`）では `c1.MergeBase(c2)` でマージベースを算出する。共通祖先が存在しない場合は終了コード `1` で失敗する。
    - TUI ヘッダ向けにブランチ・タグ情報および短縮 SHA を含む比較範囲ラベルを生成する `FormatComparisonRange(repo, opts, resolved)` を提供する。
  - `diff.go`:
    - `DiffCommitsStream(fromCommit, toCommit, opts DiffOptions, consumer DiffConsumer)`: `change.Patch()` を呼ぶ前に `opts.PathFilter` で事前フィルタを行い、メモリスパイクを排除する。`golang.org/x/sync/errgroup` で `opts.Workers`（`<= 0` は `runtime.GOMAXPROCS(0)`）を上限とした並列ワーカー抽出を行い、バッファ付きチャネル経由で単一コンシューマ goroutine へ渡してパッチを逐次 GC する。
    - `DiffWorkingTreeStream(repo, headCommit, repoRoot, opts DiffOptions, consumer DiffConsumer)`: 同じ `DiffOptions`（`PathFilter`, `Workers`）と `errgroup` ワーカープールを用いて `wt.Status()` を走査する。新規・削除ファイルにはチャンクバッファストリーミング（`countLinesFromReader`）、バイナリにはストリーム比較を用い、巨大ファイルの一括メモリ確保を防ぐ。
    - レガシーなバッファ呼び出し向け後方互換ラッパーとして `DiffCommits` および `DiffWorkingTree` を維持する。
  - `walker.go`:
    - `WalkCommitHistoryStream(repo, opts, filter, consumer)`: Churn 分析向けに `--since`, `--until`, `--max-count`, `--no-merges`, `--first-parent` を適用しながらコミットグラフ履歴を走査する。

### 3.5 `pkg/aggregator` パッケージ（ストリーミング集計・フィルタリング）
- **責務**: ストリーミングで受け取るファイル差分を、グループ化・正規化・決定的にソートされたバケットエントリへ変換する。
- **主要機能**:
  - **ストリーミングアキュムレータ（`StreamAggregator`）**:
    - `Consume(model.FileDiff)` によりメモリ計算量 $O(D)$（$D$ = ユニークディレクトリバケット数）で逐次集計する。
    - 後方互換の `Aggregate(diffs, opts)` は内部で `StreamAggregator` へ委譲する。
  - **階層ツリーアキュムレータ（`TreeAggregator`）**:
    - サブツリーメトリクスを集約した再帰的ディレクトリツリー（`*model.TreeNode`）を構築する。
  - **コード Churn アキュムレータ（`ChurnAggregator`）**:
    - コミット単位の変更を集計し、ディレクトリごとのコミット数、ユニークファイル数、累積変更行数を追跡する。
  - **対象パス正規化・境界判定（`NormalizeTarget`）**:
    - CWD 相対の対象パスをクリーンなリポジトリルート相対パスへ変換する。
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
  - **ナビゲーション・探索**: キーボード操作（`↑`/`↓`/`j`/`k` で選択移動、`Enter`/`Space`/`→` でディレクトリ開閉トグル、`←`/`h` で折りたたみ・親ノード移動）に対応。
  - **比較範囲ヘッダ（`Options.RangeLabel`）**: `cmd/tui.go` が Pure Go（`go-git`）の `gitutil.FormatComparisonRange(repo, opts, resolved)` を上部 TUI ヘッダへ注入し、ワーキングツリーのブランチ／タグ情報、コミット範囲（`..` / `...`）、短縮 SHA を、決定的なタグ検索・ANSI サニタイズ・スタイル安全幅切り詰め（`headerRangeStyle` / `--no-color`）付きで表示する。
  - **オンデマンド色付き Diff プレビュー & Hunk ジャンプ**: `Options.DiffLoader`（`cmd/tui.go` から `gitutil.FileDiffProvider` を注入）経由でプレーン unified diff を非同期取得・キャッシュし、単調増加シーケンス番号で古い応答を破棄、表示幅で折り返してから `lipgloss` スタイルを適用し、`--no-color` を尊重する。`]` / `[` でハンク（`@@`）間をラップアラウンド移動しビューポート上端へ揃える。`DiffLoader` が `nil` の場合は行数サマリー表示へフォールバックする。
  - **全行 Blame 表示・行番号同期・コミット詳細パネル**: `Options.BlameLoader`（`gitutil.FileBlameProvider`）により、Pure Go 全行 Blame 表示（`b`: `YYYY-MM-DD` 付き `Blame+Date`、`B`: 日付なしのコンパクト `Blame`）を切り替え可能。ワーキングツリーモードでは実ファイルを `HEAD` Blame へ対応付け（未コミット行は緑色の `(local)` 表示）、コミット差分モードでは対象コミットを表示する（削除ファイルは `[deleted]` フォールバック）。現在行と同一コミット ID（または `(local)` グループ）の行を `colorSameCommit`（`--no-color` では `*`）で強調表示し、右ペイン Blame フォーカス時の `h` キーで ON/OFF 切替可能（初期値 ON、セッション保持、フッター `[h] Highlight` / `[h] Highlight:off`、カーソルおよび `K`/`J` ブロックジャンプは維持）。Diff ⇄ Blame/Blame+Date 切替時は対応するソース行番号へカーソルを同期する（非同期読込中は `pendingLineSync` で遅延し、ビューポート中央付近に配置、有効な右ペイン検索が優先）。Diff・Blame 共通の論理行カーソル（選択背景 `colorSelected` + 太字、`--no-color` では `>`、初期値 0）および `Space` で開閉する下部コミット詳細パネル（最大 14 行、`Options.CommitLoader`、カーソル移動に自動追従）を備える。
  - **コミットログ表示（`l` / `L`）**: `Options.LogLoader`（`gitutil.FileLogProvider`）により、Pure Go コミット履歴表示（`l`: `Space` コミット詳細パネル対応の 1 行ログ、`L`: 全メッセージとコミット全体統計を含む詳細ログ）を切り替え可能。ルート・ディレクトリ・ファイルの全ノードに対応し、ツリー選択変更時もモードを維持し、`(path, isDir, includeStats)` でキャッシュ（詳細キャッシュを 1 行表示へ再利用）しつつ古い非同期応答を破棄する。
  - **動的ペインフォーカス・スクロール**: `Tab` でツリーペインと `bubbles/viewport` 駆動の右ペイン（`j`/`k`, `u`/`d`, `PgUp`/`PgDn`, `g`/`G`, `Esc`）のフォーカスを切り替える。端末幅 `80–159` 桁では `60:40`（ツリーフォーカス）⇄ `30:70`（右ペインフォーカス）を動的に切り替え、`>=160` 桁では左ペイン幅を `min(width * 32 / 100, 68)`、残りを右ペインとして固定し、フォーカス切替時の幅変動・リフローを防ぐ。
  - **右ペインインクリメンタル検索**: 右ペインフォーカス時の `/` で、`Diff`、`Blame`/`Blame+Date`、`Log Oneline`、`Log Detail` を横断して大文字・小文字を区別しない部分文字列検索を開始する（検索不可の `Details / Files` ではツリーフィルタへフォールバック）。折り返し対応のルーン範囲ハイライト（`searchMatchActiveStyle` / `searchMatchStyle`、`--no-color` では装飾なし）、`n`/`N` ラップアラウンド移動、2 段階 `Esc`（検索解除 → フォーカス復帰）、同一ノード内モード切替時のクエリ保持をサポートする。
  - **対話型ソート**: `s` キーで差分再計算なしにツリーノードをメトリクス順に動的再ソートする。
  - **Churn / Author リスク指標（`Options.RiskLoader`）**: ツリーペインの `c` で切り替えるオプトイン 3 段階モード（`riskModeOff` → `riskModeBadge` → `riskModeFull`）。初期値 `Off` のため起動時履歴走査コストはゼロで、既存レイアウトと 6 項目 `s` ソートサイクルを維持する。初回有効化時に `RiskLoader` を非同期実行して `riskLoadedMsg` をキャッシュする（実行中に `Off` へ戻した場合も静かにキャッシュし、有効時かつ `SortField` が `risk` / `commits` の場合は選択パスを維持して自動再ソート）。有効時はツリーへ `[!]`（HIGH）／`[~]`（MED）バッジ（`Badge+Churn` 時は `Nc/Na` 件数も追加）を表示し、`contentHeight > 5` のとき右ペイン 5 行目ヘッダ（`detailHeaderLineCountForHeight` / `showRiskHeaderLineForHeight`）を確保し、ディレクトリ画面にリスク／Churn サマリーと `Top Risk Files` を表示し、`s` サイクルに `risk` / `commits` を追加する（`Off` 復帰時に `added` へリセット）。`?` ヘルプモーダルは固定サイズ連結タブ（`1 Keybindings` ⇄ `2 Risk Scoring`、`Tab`/`Shift+Tab`/`←`/`→`/`h`/`l`/`1`/`2` で切替）として [tui-risk-guide.md](tui-risk-guide.md) と連携した採点基準を要約表示する。安全なプレーンテール切り詰めにより ANSI エスケープ分断を防ぎ、`--no-color` 時はすべての ANSI 装飾を省く。
  - **単一コミットドリルダウン（`Options.CommitFilesLoader` / `Options.CommitPatchLoader`）**: `focusDetail` でコミット行（`l`/`L` ログ、Blame、または Blame 読込済み Diff）上で `Enter` を押すと、遅延オープン・`sync.Mutex` 保護の `gitutil.CommitDiffProvider`（`pkg/gitutil/commit_diff.go`、`filediff.go` の `diffTreesForFile` を再利用）をバックエンドとする独立した `commitDrillState`（`pkg/tui/commit_drill.go`）へ遷移する。左ペインに全展開・リポジトリ全体の `[A]`/`[M]`/`[D]`/`[B]` バッジ付き `Commit Files` ツリー（`FileDiff.Status` / `TreeNode.Status` 伝播）、右ペインにコミットメタデータ／メッセージまたは単一コミット unified diff（ハンクジャンプ・インクリメンタル検索対応）を表示し、セッションキャッシュとシーケンスカウンタを用いる。`Backspace` または左ペイン `Esc` で `m.drill` を破棄し、メイン画面状態を欠損なく復元する。
  - **リリースサマリーダッシュボード & Author フィルタ（`S` キー）**: `pkg/tui/summary_modal.go` と `pkg/model/summary.go` に実装され、`?` ヘルプモーダルと `renderModalTabBar` を共有する。`1 Overview` は `TreeReport` から即座にステータス内訳・ドメインバランス（`ClassifyFileDomain`）・上位 5 ディレクトリを集計し、`2 Authors` は `riskMode` を有効化せずに `RiskProvider` の 1 パス `RiskReport.Authors` キャッシュを再利用して `Enter` による Author フィルタを提供する（`/` パスフィルタおよび `t` しきい値フィルタと併用でき、`Esc` はパス → Author → しきい値の順で解除）。
  - **空白無視トグル（`w`）& しきい値フィルタ（`t`）**: `Options.DiffLoaderWithOptions` / `Options.CommitPatchLoaderWithOptions` が `w` トグルを支え、個別セッションキャッシュ（`diffCacheIgnoreWS` / `commitPatchKey.ignoreWhitespace`）、古い応答の破棄ガード、ドリルダウンへの継承・復元を行う。`thresholdMode`（`Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L`）は `rebuildVisibleNodes()` 内で `nodeMatchesActiveFiltersWithThreshold` によりリーフノードを絞り込み、集計値変更や折りたたみディレクトリ自動展開を行わず、`countThresholdHiddenFiles` で非表示件数を通知する。
  - **2 行フッター（`pkg/tui/footer.go`）**: メイン画面・ドリルダウン・`/` 入力ビューの全体で固定 2 行フッターを描画する（1 行目: `statusBarStyle` のステータスバー、2 行目: `keyHintBarStyle` と `formatKeyHintRow` による優先度付きキーバインドバー。右端に `[?] Help  [q] Quit`／入力時は `[Ctrl+C] Quit` を固定し、狭幅端末では項目単位で省略）。`adjustScroll()` は `paneDimensions()` から表示行数を算出し、描画ツリー高さとスクロール追従を一致させる。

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
    Main->>Cmd: Execute()
    Cmd->>Cmd: ParseAndValidate()
    alt 不正な引数またはフラグ競合
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: stderr へ出力して os.Exit(2)
    end

    Cmd->>Git: OpenRepository() (.git 検出)
    alt リポジトリ未検出または空リポジトリ
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: stderr へ出力して os.Exit(1)
    end

    Cmd->>Cmd: resolveExcludePatterns() (.git-dirstat-ignore 自動読込)
    alt デフォルト除外ファイル読込不可
        Cmd-->>Main: ExitCodeError (Code: 2)
        Main->>User: stderr へ出力して os.Exit(2)
    end

    Cmd->>Git: ResolveCommits() (参照解決・マージベース算出)
    alt 参照解決失敗または 3 点範囲で共通祖先なし
        Git-->>Main: ExitCodeError (Code: 1)
        Main->>User: stderr へ出力して os.Exit(1)
    end

    Cmd->>Agg: NewStreamAggregator(opts)
    Agg->>Fltr: NewPathFilter(targetPrefix, exclude)
    Cmd->>Agg: agg.PathFilter()
    Agg-->>Cmd: pathFilter

    alt 0 引数 (ワーキングツリー vs HEAD)
        Cmd->>Git: DiffWorkingTreeStream(repo, headCommit, repoRoot, DiffOptions{PathFilter, Workers}, agg.Consume)
    else 1〜2 コミット引数 (コミット vs コミット)
        Cmd->>Git: DiffCommitsStream(fromCommit, toCommit, DiffOptions{PathFilter, Workers}, agg.Consume)
    end

    loop 各変更ファイル
        Git->>Fltr: ShouldProcessChange(from, to)
        alt 対象外または除外対象
            Git->>Git: パッチ計算をスキップ (差分 CPU/RAM 消費ゼロ)
        else 対象ファイル
            Git->>Git: 単一ファイルパッチ計算 / ストリーム行数カウント
            Git->>Agg: consumer(model.FileDiff) (パッチを即時 GC)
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
| `2` | **ユーザー入力エラー** | - `--depth < 1` または `--workers < 0`<br>- 不正な `--sort` または `--format` 指定<br>- 不正な範囲構文（例: `....`）<br>- 範囲記法と追加コミット引数の併用<br>- `-t` と `-- <path>` の同時指定<br>- 読込不能な除外パターンファイル（`--exclude-from` または `<repo-root>/.git-dirstat-ignore`）<br>- 非端末環境での対話型 TUI 起動<br>- `churn` 入力エラー（`--top < 0`、`--max-count < 0`、不正な `--since`／`--until`、位置リビジョン引数 2 個以上）<br>- 未定義フラグ（Cobra / pflag エラー） | `model.NewInputError(format, ...)` |

- すべてのエラーメッセージは `os.Stderr` のみに書き出す。
- `main.go` をエラー報告および終了コード決定の単一窓口とするため、Cobra の `SilenceErrors: true` および `SilenceUsage: true` を設定している。

---

## 6. テスト戦略・品質保証

### 6.1 テストレベル
1. **単体テスト**:
   - `cmd/`: `args_test.go`, `root_test.go`, `churn_test.go`, `tui_test.go` — 位置引数の組み合わせ、範囲省略記法、フラグ検証、バージョン解決、除外ファイル読込、TUI 配線、終了コード `2` 検証を実施。
   - `pkg/filter/`: `filter_test.go` — `.gitignore` 互換マッチング、否定ルール、エスケープ、パターンファイル読込を検証。
   - `pkg/model/`: `errors_test.go`, `risk_test.go`, `summary_test.go` — 終了コードエラー契約、コミット件名分類、リスクスコア算出、ドメイン分類、リリースサマリー生成をテスト。
   - `pkg/gitutil/`: `gitutil_test.go`, `diff_workingtree_test.go`, `binary_test.go`, `binary_compare_test.go`, `streaming_test.go`, `resolver_additional_test.go`, `resolver_range_test.go`, `filediff_test.go`, `blame_test.go`, `log_test.go`, `risk_test.go`, `commit_diff_test.go`, `walker_test.go` — リポジトリオープン、空リポジトリ、リビジョン／範囲解決、比較範囲ラベル生成、バイナリ／ストリーミング／並列差分、空白無視差分、Blame 対応付け、パス別ログ、リスク分析、単一コミットドリルダウン、履歴走査を検証。
   - `pkg/aggregator/`: `aggregator_test.go`, `tree_test.go`, `tree_status_test.go`, `churn_aggregator_test.go` — 深さスライス、ルートファイルバケット化、ツリーステータス伝播、Churn 蓄積、タイブレーク付き決定的ソートを検証。
   - `pkg/formatter/`: `formatter_test.go`, `table_additional_test.go`, `markdown_test.go`, `tree_test.go`, `churn_test.go` — Table、JSON、CSV、TSV、Markdown、Tree、Churn の各出力形式を検証。
   - `pkg/tui/`: `app_test.go`, `commit_drill_test.go`, `summary_modal_test.go`, `diff_ws_threshold_test.go`, `footer_test.go` — 対話型ツリー操作、Diff／Blame／Log 描画、右ペイン検索、リスクモード、コミットドリルダウン、サマリーモーダル、空白無視／しきい値トグル、レスポンシブ 2 行フッターをテスト。
2. **結合テスト（`test/e2e_test.go`, `test/churn_e2e_test.go`, `test/tree_e2e_test.go`）**:
   - ディスク上に隔離された Git リポジトリを作成し、ブランチ作成、3 点範囲のマージベース、ステージ済み／未ステージ変更、未追跡ファイル除外、CLI 終了コードなど実ワークフローを検証する。
   - `test/churn_e2e_test.go`: コミット履歴走査、`--since` / `--until` フィルタ、ホットスポットメトリクスの正確性を検証。
   - `test/tree_e2e_test.go`: 階層 ASCII/Unicode 罫線生成および再帰的な深さ描画を検証。

### 6.2 リソースおよび並行処理の安全性
- 差分抽出中のファイルディスクリプタ（`io.ReadCloser`）は完了時に明示的にクローズし、大規模リポジトリでもリソースリークゼロを保証する。
- 差分チャンクのストリーミング処理と重複するオブジェクトツリー読込の回避により、メモリ消費を制御する。
