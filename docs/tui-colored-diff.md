# TUI 色付き Diff プレビュー機能 拡張記録

本ドキュメントは、インタラクティブ TUI（`git-dirstat tui` / `-i`）の右ペインを拡張し、選択中ファイルの unified diff をオンデマンドで色付き表示できるようにした設計・実装内容を記録したものです。

---

## 1. 背景と課題

従来の TUI 右ペイン（[pkg/tui/app.go](../pkg/tui/app.go)）では、ディレクトリ選択時は配下ファイルの一覧を表示していたものの、ファイル（葉ノード）選択時は以下のサマリー行のみが表示されていました。

```text
  File diff: +185 / -41
```

また、`git-dirstat` は大規模リポジトリでの省メモリ化のため、行数集計後にパッチ本文を即座に破棄するストリーミングアーキテクチャを採用しています（[memory-optimization-architecture.md](memory-optimization-architecture.md)）。そのため、全ファイルの差分本文をメモリに事前保持せず、**省メモリ特性を維持しながら色付き `git diff` を閲覧できる仕組み**が必要でした。

---

## 2. 確定した設計方針

| 項目 | 採用方針 | 理由 |
| :--- | :--- | :--- |
| **差分取得方式** | オンデマンド単一ファイル生成 ＋ メモリキャッシュ | ストリーミング設計と整合し、初期起動コストとメモリ消費を最小化 |
| **Git エンジン** | 外部 `git` CLI（`>= 1.9.0`、ロックフリー、`context.Context` キャンセル対応） | 現在は `go-git` 依存を完全廃止し、`AGENTS.md` の Git CLI Engine Policy に準拠（初期導入時は `go-git v5` で実装） |
| **読み込みタイミング** | ファイルへカーソルを合わせた時点で自動非同期ロード | 操作の即時性と探索体験を両立（`loadSeq` で連続移動時の競合を防止） |
| **左右ペイン幅比率** | 80〜159 列では通常 `60:40` / 右フォーカス時 `30:70`、160 列以上のワイド端末では固定（左 32%・上限 68 列、残り右） | 狭い画面では `Tab` で横幅を確保し、広い画面ではフォーカス切替時のレイアウト揺れと折り返し再計算を防止 |
| **長い diff 行の扱い** | 右ペイン幅で折り返し（wrap） | 横スクロールなしで全体を読みやすく表示。折り返し後に色付けし途中切れを防止 |
| **後方互換性** | `DiffLoader == nil` 時は従来表示へフォールバック | 既存呼び出し元・テストとの互換性を維持 |

---

## 3. アーキテクチャ

### 3.1 コンポーネント構成とデータフロー

```mermaid
flowchart LR
    CmdTUI["cmd/tui.go\n(DI 配線)"] -->|NewFileDiffProvider| Provider["pkg/gitutil/filediff.go\n(FileDiffProvider)"]
    CmdTUI -->|Options.DiffLoader| App["pkg/tui/app.go\n(AppModel)"]
    Cursor["カーソル移動\n(ファイル選択)"] --> Cache{"diffCache\nヒット?"}
    Cache -->|Yes| Wrap["サニタイズ / タブ展開\n折り返し / lipgloss 色付け"]
    Cache -->|No| Async["tea.Cmd 非同期ロード"]
    Async --> Provider
    Provider -->|model.FilePatch| Msg["diffLoadedMsg\n(seq 一致チェック)"]
    Msg --> Cache
    Wrap --> Viewport["detailViewport\n(仮想スクロール右ペイン)"]
```

### 3.2 非同期ロード・競合防止シーケンス

素早い `j`/`k` 連続移動や `/` フィルタ入力中に古いファイルの diff が後から返ってきても、現在選択中ファイルの表示を上書きしないよう単調増加カウンタ `loadSeq` で制御しています。

```mermaid
sequenceDiagram
    actor User
    participant App as pkg/tui/app.go
    participant Loader as FileDiffProvider.LoadContext

    User->>App: j で fileA.go を選択
    App->>App: loadSeq=1, diffLoading=true
    App-->>Loader: tea.Cmd (seq=1, fileA.go)
    User->>App: j で fileB.go を選択
    App->>App: loadSeq=2, diffLoading=true
    App-->>Loader: tea.Cmd (seq=2, fileB.go)
    Loader-->>App: diffLoadedMsg (seq=1, fileA.go)
    App->>App: fileA.go をキャッシュ保存 / seq!=2 のため描画スキップ
    Loader-->>App: diffLoadedMsg (seq=2, fileB.go)
    App->>App: fileB.go をキャッシュ保存 / viewport を更新
```

---

## 4. 変更ファイルと責務

| ファイル | 種別 | 内容 |
| :--- | :---: | :--- |
| [pkg/model/diff.go](../pkg/model/diff.go) | 更新 | 単一ファイル diff 結果を表す `model.FilePatch`（`Path`, `Diff`, `IsBinary`, `Truncated`, `Message`）を追加 |
| [pkg/gitutil/filediff.go](../pkg/gitutil/filediff.go) | 新規 | コミット間・ワーキングツリー両対応のロックフリーな `FileDiffProvider`（現在は外部 `git` CLI `git diff` / `git diff-tree`・コンテキスト 3 行でプレーン unified diff を生成。初期導入時は `go-git` の `UnifiedEncoder` で実装） |
| [cmd/tui.go](../cmd/tui.go) | 更新 | `gitutil.NewFileDiffProvider`（`*RepositoryContext` 受取・eager `git` 起動ゼロ）を初期化し、`diffProvider.LoadContext` を `tui.Options.DiffLoader` へ注入 |
| [pkg/tui/styles.go](../pkg/tui/styles.go) | 更新 | ファイルヘッダー、ハンクヘッダー、追加、削除、コンテキスト、メタ情報用の `lipgloss` スタイルを追加 |
| [pkg/tui/app.go](../pkg/tui/app.go) | 更新 | 非同期ロード・キャッシュ、`Tab` フォーカス切替（80〜159 列は `60:40` ⇔ `30:70`、160 列以上は固定幅）、仮想スクロール `detailViewport`（`pkg/tui/detail_viewport.go`）、行サニタイズ・折り返し・ハンク認識色付け、オプトイン式 Churn/Author リスク指標（`c` 3 段階切替: `Off` → `Badge` → `Badge+Churn`、初回 ON 時に遅延非同期ロード、ON 時のみ右ペインリスク行・`Top Risk Files`・`risk`/`commits` ソート有効、詳細は [tui-risk-guide.md](tui-risk-guide.md)）、固定サイズ・タブ形式ヘルプモーダル（`1 Keybindings` ⇄ `2 Risk Scoring`）、`--no-color` 完全対応、ヘルプ／フッター更新 |
| [pkg/model/risk.go](../pkg/model/risk.go) | 新規 | リスクレベル（`LOW`/`MED`/`HIGH`）、`NodeRisk` / `RiskReport`、`ClassifyCommitSubject`、`ComputeFileRiskScore`、`NormalizeRiskDirPath` |
| [pkg/gitutil/risk.go](../pkg/gitutil/risk.go) | 新規 | ロックフリーな外部 `git` CLI（`git -c diff.renames=false ... log --no-merges --ignore-submodules=none --root -z --name-only`）による非同期 `RiskProvider`（マージ除外、コミット範囲／Working Tree 直近 90 日・200 件上限） |
| [pkg/gitutil/filediff_test.go](../pkg/gitutil/filediff_test.go) | 新規 | コミット間・ワーキングツリー・境界値・パストラバーサル・symlink 脱出・並行実行の単体テスト |
| [pkg/tui/app_test.go](../pkg/tui/app_test.go) | 更新 | 非同期ロード・キャッシュ・`seq` 競合防止・色付け・`NoColor`・折り返し・フォーカス切替・スクロール・サニタイズ等のテスト |
| [README.md](../README.md) / [CHANGELOG.md](../CHANGELOG.md) / [docs/software-design.md](software-design.md) / [docs/git-dirstat-spec.md](git-dirstat-spec.md) | 更新 | ユーザー向け説明、変更履歴、設計書、仕様書を同期 |

---

## 5. 安全ガード・品質対策

- **並行安全性**: 現在は外部 `git` CLI（`exec.CommandContext`）ベースで常駐リポジトリハンドルやロード経路の `sync.Mutex` を持たないロックフリー実装（初期導入時は `go-git` の `*object.Tree` 競合回避のため `sync.Mutex` で直列化）。
- **バイナリ判定**: コミット間ではハッシュ一致時に `"No textual changes"`、不一致／片側バイナリ時に `IsBinary: true`（`"Binary file (diff unavailable)"`）を返却。ワーキングツリーでは `git diff --quiet` を用いて判定します（なお、追跡済みバイナリファイルのモード変更のみでは `git diff --quiet` が終了コード `1` を返すため `"Binary file (diff unavailable)"` を表示。詳細は [known-issues.md](known-issues.md) §3.1 を参照）。
- **サイズ・行数上限**:
  - 1 ファイル片側あたり **2 MiB**（`DefaultMaxDiffFileBytes`）を超える場合は `git cat-file --batch-check`（コミット間）や `os.Stat` / `io.LimitReader`（ワーキングツリー未追跡ファイル等）の事前検査で打ち切り。
  - unified diff 出力が **2,000 行**（`DefaultMaxDiffLines`）を超える場合は先頭 2,000 行に打ち切り、末尾に通知メッセージを表示。
- **パス安全性（ワーキングツリー）**:
  - `repoRoot` 外への相対パストラバーサル（`../` 等）を拒否（Exit Code 2 相当の `InputError`）。
  - `filepath.EvalSymlinks` によりリポジトリ外を指す symlink からの読み取りを拒否（`evalRepoRoot` は初期化時にキャッシュ）。
  - `fi.Mode().IsRegular()` で通常ファイル以外（FIFO 等）でのブロックを防止。
- **描画・エスケープ安全性**:
  - 折り返し・色付け前に末尾 `\r` と埋め込み ANSI/OSC エスケープを除去（`sanitizeDiffLine`）、タブを 4 スペースへ展開。
  - 折り返し後にスタイルを適用するため、長い `+`/`-` 行の折り返し2行目以降にも正しく色が付与され、ANSI シーケンスの途中切断が発生しない。
  - `inHunk` 状態を追跡し、ハンク内の `--- `（SQL コメントや Markdown 水平線削除など）や `+++ ` をファイルヘッダーとして誤判定しないように処理。
  - `Path:` ヘッダーはペイン幅に収まるよう `truncateToWidth` で省略し、固定 4 行ヘッダー（Risk モード ON かつ `contentHeight > 5` 時はリスク行を含む 5 行）の崩れを防止。
  - `--no-color` 指定時は全ペイン・ヘッダー・diff 行・ヘルプモーダル・フィルタ入力（`bubbles/cursor` の反転エスケープ含む）で ANSI カラー出力を完全に抑止。

---

## 6. 操作方法（キーバインド）

※端末幅 80〜159 列ではフォーカスに応じて `60:40` ⇔ `30:70` に切り替わります。160 列以上のワイド端末では幅が固定（左 32%・上限 68 列、残り右）されます。

| キー | ツリーペインフォーカス時 | Diff ペインフォーカス時 |
| :--- | :--- | :--- |
| `Tab` / `Shift+Tab` | Diff ペインへ切替（端末幅 80 以上） | ツリーペインへ戻る |
| `↑` / `k` | カーソル上移動 | 1 行上スクロール |
| `↓` / `j` | カーソル下移動 | 1 行下スクロール |
| `u` / `Ctrl+U` / `d` / `Ctrl+D` | - | 半ページ上 / 下スクロール |
| `PgUp` / `PgDn` | - | 1 ページ上 / 下スクロール |
| `g` / `G` | グラフ表示トグル (`g`) | diff 先頭 / 末尾ジャンプ |
| `Esc` | フィルタ解除 / ヘルプ閉じる | ツリーペインへ戻る |
| `/` | パスフィルタ入力 | ツリーペインへ戻ってフィルタ入力 |
| `?` / `q` / `Ctrl+C` | ヘルプ / 終了 | ヘルプ / 終了 |

> [!NOTE]
> 端末幅が 80 列未満の場合は従来どおりツリーペインのみを表示し、`Tab` による切替は無効化されます。

---

## 7. 検証結果と今後の改善候補

### 検証結果
- `code-reviewer` サブエージェントレビュー: **APPROVED**（軽微指摘の `inHunk` 判定、`CR`/ANSI サニタイズ、`IsRegular()`、`Path:` 切り詰め、`colorPrimary` 再利用等を反映済み）
- `go vet ./...`: PASS
- `go test -race ./pkg/tui`: PASS
- `go test -race ./pkg/gitutil -run "TestFileDiffProvider|TestFormatByteSize"`: PASS
- `go test ./...`: PASS
- `make build`: PASS

### 既知の関連事項・将来の改善候補
1. **既存コードの data race（解消済み）**: 初期導入時に `go-git` 時代の `DiffWorkingTreeStream`（`headTree.File` の並列呼び出し）で検出された data race は、その後の修正および外部 `git` CLI 全面移行（`FileDiffProvider` を含むロックフリー化）により完全に解消済みです。
2. **デバウンス（任意）**: 現在はロックフリーな外部 `git` CLI 実行および `LoadContext` による即時キャンセルへ移行済み（`FileDiffProvider.mu` 待機は解消済み）。超大規模リポジトリでの連続カーソル移動時のサブプロセス起動回数をさらに抑えたい場合は、`tea.Tick` による 50〜100ms のデバウンスが今後の候補です。
3. **`--no-color` 時のフォーカス境界表現**: `NoColor` モードでもフォーカス中のペイン枠を `ThickBorder()` / `DoubleBorder()` で区別すると視認性がさらに向上します。
4. **エラー結果のキャッシュ戦略**: 現在は一時的な読み込みエラーもセッション中キャッシュされるため、再試行キーやエラー非キャッシュ化を検討できます。

---

## 8. 全体 Blame ビュー・行カーソル・コミット詳細パネル（`b` / `B` / `Space`）

右側ペインを拡張し、**ファイル全体 Blame 表示**・**論理行カーソル**・**コミット詳細サブペイン** を実装しました（現在は外部 `git` CLI `git blame --porcelain` / `git show -s -z` ベースでロックフリー・`context.Context` キャンセル対応。初期導入時は `go-git v5` で実装）。

- **ロックフリーな外部 `git` CLI 実行**: `pkg/gitutil/blame.go` の `FileBlameProvider` は常駐リポジトリハンドルやロード経路の `sync.Mutex` を持たず、`exec.CommandContext` ベースで実行・即時キャンセルします（`Load` / `LoadContext`, `LoadCommit` / `LoadCommitContext`, `Close`）。これにより diff プレビューをブロックせず、並列実行しても data race を起こしません。
- **操作・表示**:
  - `b`: `Blame+Date`（日付あり）モードトグル（`Diff`/`Blame` ⇄ `Blame+Date`）。`Diff` からの遷移時は対応するソース行番号へ同期ジャンプ（非同期ロード時は完了後に自動適用、検索有効時は検索ジャンプを優先）、`Blame` からの遷移時はカーソル維持。
  - `B`: `Blame`（日付なし）モードトグル（`Diff`/`Blame+Date` ⇄ `Blame`）。`Diff` からの遷移時は対応するソース行番号へ同期ジャンプ（非同期ロード時は完了後に自動適用、検索有効時は検索ジャンプを優先）、`Blame+Date` からの遷移時はカーソル維持。
  - ガター形式は動的桁幅の行番号付き（`hash:7 author:8 line │ `、日時付き時は `hash:7 YYYY-MM-DD author:8 line │ `）。
  - Working Tree 比較時は実ファイル（ディスク）全体を表示し、`HEAD` との差分で未変更行に `HEAD` blame、追加・未コミット変更行に `(local)`＋控えめな緑色テキストを適用（削除ファイルは `HEAD` にフォールバックし `[deleted]`）。コミット間比較時は `ToCommit` 全体を表示（削除ファイルは `FromCommit` にフォールバックし `[deleted]`）。
  - Blame 表示かつ右ペインフォーカス時は、現在行と同じコミット ID（および `(local)` 同士）を持つ全行を控えめな青系背景（`colorSameCommit` / `24`、行幅全体）＋明るい太字ハッシュで強調（`--no-color` 時は行頭に `*` マーカー）。デフォルトはオンで、右ペイン Blame 表示中に `h` キーでオン／オフを切替可能（セッション中はファイル・モード切替・`Tab` 移動をまたいで状態を維持、フッターに `[h] Highlight` / `[h] Highlight:off` を表示）。オフ時も現在行カーソル表示と、`Shift+↑`/`K` および `Shift+↓`/`J` による同一コミット（または `(local)`）の連続ブロック先頭への前後ジャンプ（先頭／末尾でラップアラウンド、ブロックが 1 つだけの時は移動しない）は維持されます。
  - 右側ペインフォーカス時は Diff / Blame 共通で論理行カーソル（初期位置 0 行目）を持ち、`↑`/`k`・`↓`/`j`・`u`/`d`・`PgUp`/`PgDn`・`g`/`G` で移動。Diff 表示時は `]`/`[` でハンク（`@@ ... @@`）先頭間をラップアラウンド移動（移動後はハンクヘッダをビューポート上部に配置）。カラー時は現在論理行の全折り返し行を左ペインと同じ背景色（`colorSelected`、行幅全体）＋太字表示、`--no-color` 時は ANSI エスケープを抑止し先頭に `>` マーカーを表示。
  - 上部ヘッダには `gitutil.FormatComparisonRange` で生成された比較範囲・ブランチ／タグ情報（`Options.RangeLabel`、例: `Working Tree (main)`, `v0.9.0..v0.10.0`, `main...feature`）を常時表示（プレーン幅で切り詰め、`--no-color` およびサニタイズ対応）。
  - 右側ペインで `Space` を押すと下側にコミット詳細パネル（最大 14 行）を表示／再押下で非表示。Diff モードでもオンデマンドで blame → commit を取得し、カーソル移動に自動追従。`(local)` 行・diff ヘッダー等ではパネルを開いたまま案内を表示し、ファイル切替時に閉じる。
- **安全ガード**: バイナリ・空ファイル・4 MiB 超・20,000 行超を安全にスキップし、本文幅が 16 桁未満となる狭いペインでは自動的にガターを省略（`[narrow]`）。Working Tree 読み取りは共通の `resolveSafeRepoPath` でパストラバーサル／symlink 脱出を拒否。`AuthorName`・コミットメッセージも ANSI/OSC・改行サニタイズを実施し、`--no-color` では ANSI エスケープを完全抑止します。

---

## 9. コミットログビュー（`l` / `L`）

右側ペインで、選択中のルート・ディレクトリ・ファイルに対するコミット履歴を表示できます（現在は外部 `git` CLI `git log -z --format=...` ベースでロックフリー・`context.Context` キャンセル対応。初期導入時は `go-git v5` で実装）。

- **ロックフリーな外部 `git` CLI 実行**: `pkg/gitutil/log.go` の `FileLogProvider` は常駐リポジトリハンドルやロード経路の `sync.Mutex` を持たず、`exec.CommandContext` ベースで実行・即時キャンセルします（`Load` / `LoadContext`, `Close`）。
- **キー操作・状態遷移**:
  - `l`: ワンライナーログ（`<shortHash:7> <YYYY-MM-DD> <author:8> <subject>`、1 コミット 1 行で幅超過時は `…` 省略）
  - `L`: 詳細ログ（フルハッシュ・日時・著者・メール・コミット全体の変更統計 `N file(s) changed, +A / -D`・フルメッセージ折り返し、コミット間を区切り線 `─` で分離）
  - 左右どちらのペインでも有効でフォーカスは移動せず、ツリー移動中もログモードを維持します。左ペインのディレクトリ開閉は `enter` / `Space` / `→` を使用します。
  - 再押下時は常に通常表示（ファイル: `Diff`、ディレクトリ: `Files`）へ戻ります。`b`/`B` はファイル選択時のみ Blame へ切り替わり、ディレクトリ選択時はログモードを維持します。
- **範囲・件数制限・キャッシュ**: Working Tree 時は `HEAD` からの履歴、コミット指定時は `FromCommit..ToCommit`（`FromCommit` とその祖先を除外した `reachable(ToCommit) \ reachable(FromCommit)`、ヘッダーに `[<from>..<to>]` を表示、0 件時は `"No commits in this range for this path"`）をコミット時刻順（マージコミット含む、未コミット `(local)` なし）で直近 100 件まで取得し、超過時は末尾に `... (showing latest 100 commits)` を表示。`(path, isDir, includeStats)` でキャッシュし、詳細ログがキャッシュ済みの場合はワンライナー表示で再利用します。
- **右ペイン操作**: ワンライナー表示では `Space` で下部コミット詳細パネルを開閉でき（ディレクトリや `DiffLoader`/`BlameLoader` 未設定時でも動作）、詳細ログ表示では行カーソル / スクロール移動のみ（`Space` 無効）となります。

---

## 10. 右ペイン内検索（`/` / `n` / `N` / 2段階 `Esc`）

右側ペインにフォーカスがある場合、スクロール可能な全 4 ビュー（`Diff` / `Blame`・`Blame+Date` / `Log Oneline` / `Log Detail`）で vim/less 風のハイライト＋ジャンプ検索を利用できます。

- **フォーカス連動の `/`**: 左ペイン（`focusTree`）では従来どおりツリーフィルタ、右ペイン（`focusDetail`）では右ペイン検索を開始します。ディレクトリ選択時の `Details / Files`（Log 非表示）や `DiffLoader == nil`（非 Log）など検索対象外の状態では、左ペインへ戻ってツリーフィルタを開きます。
- **マッチング・折り返し対応**: `unicode.ToLower` による rune ベースの大文字・小文字を区別しないプレーンテキスト部分一致（非重複・左から右）で論理行ごとに一致スパンを算出します。折り返し行（`wrapLineWithSpans`）をまたぐ一致も検出し、各表示行にまたがってハイライトします。
- **ビューごとの検索対象範囲**:
  - `Diff`: 各差分行テキスト（タブ展開・サニタイズ後）。
  - `Blame` / `Blame+Date`: ソース本文＋表示中のガター項目（ハッシュ・日付（表示時）・著者名、または `(local)`）。行番号と ` │ ` は除外し、幅不足でガター非表示時は本文のみ。
  - `Log Oneline`: ハッシュ・日付・著者・件名（表示上 `…` で切り詰められた件名の末尾もヒット対象）。
  - `Log Detail`: ハッシュ/日時・著者/メール・Stats・コミットメッセージ各行（コミット間の罫線 `───` は除外）。
- **操作と状態遷移**:
  - 入力中はインクリメンタルにハイライトし、開始時カーソル以降で最初の一致行へプレビュー移動（以降になければ先頭へラップ）。`Enter` で確定（空ならクリア）、入力中 `Esc` で開始前のクエリ・カーソルへ復元、`Ctrl+C` で終了。
  - 確定後は `n` / `N` で一致する論理行間を前後ジャンプ（末尾↔先頭ラップ、コミット詳細パネル表示中は自動追従）。`Esc` は 2 段階動作（検索有効時はクリアして右ペイン維持、検索なし時は左ペインへ戻る）。
  - 別ファイル／ディレクトリへの移動や `Details / Files` への復帰時にクリアし、同一ノード内でのモード切替（`Diff ⇄ Blame ⇄ Blame+Date ⇄ Log Oneline ⇄ Log Detail`）および非同期ロード完了時はクエリを保持して自動再検索します（モード種別切替時は先頭一致行へ移動、`Blame ⇄ Blame+Date` や `Tab` 往復時は現在カーソルを維持）。
- **表示と `--no-color`**: カラー時は一致した部分文字列のみ強調（現在行: `searchMatchActiveStyle` アンバー背景＋太字濃色、他行: `searchMatchStyle` 淡黄背景＋濃色）。`--no-color` 時はインライン ANSI 装飾を抑止し、`>` カーソルとフッターの件数バッジ（`[3/12]`、`[-/12]`、`[0/0]`、`[No match]`）で位置を示します。確定後の右ペインフッターは `/query [3/12]  |  [n/N] Match  [Esc] Clear  ...` を優先表示します。

---

## 11. コミット起点ドリルダウン（`Enter` / `Backspace` / `Esc`）

右ペインのコミット行（`l` ワンライナーログ、`L` 詳細ログの本文／メタ行含む、Blame、Blame ロード済み Diff）で `Enter` を押すと、そのコミットで変更された**リポジトリ全体のファイル一覧と単一コミット Diff** を独立した 2 ペイン画面で確認できます。

- **バックエンド**: `pkg/gitutil/commit_diff.go` の `CommitDiffProvider`（ロックフリーな外部 `git` CLI、`Close()` + `Context` キャンセル、第 1 親との比較、ルートコミットは空ツリー比較、マージは `[Merge]` 注記、500 ファイル上限）が `filediff.go` の `loadCommitFilePatchCLI` を再利用して単一ファイル Diff を生成します。`commitDrillState` は `filesCancel` / `patchCancel` を独立管理し、脱出・再進入・ファイル切替・`w` トグル・終了時にキャンセルします（`context.Canceled` / `context.DeadlineExceeded` はキャッシュ非汚染）。
- **状態隔離・完全復帰**: すべての状態は `commitDrillState`（[pkg/tui/commit_drill.go](../pkg/tui/commit_drill.go)）に閉じ込めて保持されるため、`Backspace` または左ペインの `Esc`（フィルタ未適用時）で元の画面（カーソル・スクロール・Log/Blame・検索・フィルタ・Risk）へ完全に復帰します。
- **左ペイン（`Commit Files`）**: 初期全展開のディレクトリツリー。ファイル行に `[A]`/`[M]`/`[D]`/`[B]` バッジを表示し、`j`/`k`、`Space`/`Enter`/`→`/`←`/`h`、`o`/`O`、`s`（カーソル保持ソート）、`/` パスフィルタに対応。
- **右ペイン**: ディレクトリ／ルート選択時はコミット全文と直下ファイル一覧、ファイル選択時は単一コミット統一 Diff（`[`/`]` Hunk ジャンプ、`/` インクリメンタル検索、`n`/`N`、スクロール）を表示します。

---

## 12. リリース・サマリーダッシュボード（`S` キー）＆ Author 絞り込み

`S` キー（入力モード・ドリルダウン中を除く、`?` ヘルプとは排他制御）で、固定サイズ・接続タブ式のダッシュボードを開閉できます（[pkg/tui/summary_modal.go](../pkg/tui/summary_modal.go)、[pkg/model/summary.go](../pkg/model/summary.go)）。

- **`1 Overview` タブ（即時計算）**: 比較範囲・Target・総行数、変更種別内訳（`A`/`M`/`D`/`Binary`）、領域バランス（`Code` / `Tests` / `Config/Infra` / `Docs` / `Other/Bin` のインラインバー）、`Top Directories`（最大 5 件）、および履歴ロード済み時のリスク 1 行サマリーを表示します。
- **`2 Authors` タブ（キャッシュ共有）**: `RiskProvider` の 1 パス走査（`RiskReport.Authors`）を `c` キーの Risk モードと共有（`riskMode` は `Off` のまま変更せず、起動時コストゼロ）。`↑`/`↓` でスクロールし、`Enter` で選択 Author に該当するファイルだけへツリーを絞り込めます（`/` パスフィルタと AND 併用可、`c` またはツリー側の `Esc` で解除）。

---

## 13. 空白無視 Diff トグル（`w`）＆ しきい値フィルタ（`t`）

- **空白無視トグル（`w` キー）**: 一本化された `Options.DiffLoader` / `Options.CommitPatchLoader`（`FileDiffProvider.LoadContext` / `CommitDiffProvider.LoadCommitFilePatchWithOptionsContext`）により、ネイティブ `git diff -w`（`--no-ext-diff --no-textconv` 等と設定隔離）による差分を右ペインに表示します。通常 Diff と別キャッシュで保持され、`diffCancel` / `patchCancel` によるキャンセル制御（キャンセル時はキャッシュ非汚染）、`Details / Diff [ignore-ws]`（ドリルダウンでは `Commit / Diff [ignore-ws]`）ヘッダ・`[w] IgnoreWS:on` フッタで状態を示します。Blame 行同期・検索・ドリルダウン引き継ぎ／復帰に対応。
- **しきい値フィルタ（`t` キー）**: メイン左ペインで `Off` → `>=1%` → `>=5%` → `>=10L` → `>=50L` → `Off` の 5 段階を循環し、微小変更や 0 行バイナリファイルを非表示にします。`/` パスフィルタ・`S` Author フィルタと AND 合成し、展開状態・カーソル位置を維持しつつ非表示件数（`[>=1%: N hidden]` / `Min: >=1% (N hidden)`）を明示します。Tree フォーカス時の `Esc` は `/` → Author → `t` の 3 段階で解除されます。

---

## 14. 2 段フッタ（ステータスバー ＋ キーヒント分離）

メイン画面・コミットドリルダウン画面・テキスト入力（`/` フィルタ／検索）のフッタを **常時 2 行** に統一しました（[pkg/tui/footer.go](../pkg/tui/footer.go)）。

- **1 行目（ステータスバー: `statusBarStyle`）**: 現在のフォーカス／ソート／有効なフィルタやトグル状態（`Filter:` / `Author:` / `Min:` / `Risk:` / `IgnoreWS: on` / `Highlight: off` / 検索バッジ）を表示。
- **2 行目（キーヒント: `keyHintBarStyle`）**: 右端に `[?] Help  [q] Quit`（入力中は `[Ctrl+C] Quit`）を常時固定。幅不足時は文字途中で切らず、優先度の低い項目から丸ごと省略して末尾に `…` を表示します。
- 従来の余白行を活用したレイアウトのため、`80x24` でもメインペインの高さを削らずレイアウト予算内に収まります（メイン右フォーカス時の極狭左ペインでは、既存のツリー行折り返しにより 1 行伸びる場合があります）。
