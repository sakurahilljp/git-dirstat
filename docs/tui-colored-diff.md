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
| **Git エンジン** | 純 Go（`go-git v5` のみ、外部 `git` 禁止） | プロジェクト規約（[AGENTS.md](../AGENTS.md)）に準拠、追加パッケージ不要 |
| **読み込みタイミング** | ファイルへカーソルを合わせた時点で自動非同期ロード | 操作の即時性と探索体験を両立（`loadSeq` で連続移動時の競合を防止） |
| **左右ペイン幅比率** | 通常 `60:40`、右ペインフォーカス時 `30:70` | ツリー探索の視認性と diff 閲覧時の横幅を `Tab` で両立 |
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
    Wrap --> Viewport["bubbles/viewport\n(右ペイン描画)"]
```

### 3.2 非同期ロード・競合防止シーケンス

素早い `j`/`k` 連続移動や `/` フィルタ入力中に古いファイルの diff が後から返ってきても、現在選択中ファイルの表示を上書きしないよう単調増加カウンタ `loadSeq` で制御しています。

```mermaid
sequenceDiagram
    actor User
    participant App as pkg/tui/app.go
    participant Loader as FileDiffProvider.Load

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
| [pkg/gitutil/filediff.go](../pkg/gitutil/filediff.go) | 新規 | コミット間・ワーキングツリー両対応の `FileDiffProvider`。`utils/diff.Do` + `plumbing/format/diff.UnifiedEncoder`（コンテキスト 3 行）でプレーン unified diff を生成 |
| [cmd/tui.go](../cmd/tui.go) | 更新 | `gitutil.NewFileDiffProvider` を初期化し、`diffProvider.Load` を `tui.Options.DiffLoader` へ注入 |
| [pkg/tui/styles.go](../pkg/tui/styles.go) | 更新 | ファイルヘッダー、ハンクヘッダー、追加、削除、コンテキスト、メタ情報用の `lipgloss` スタイルを追加 |
| [pkg/tui/app.go](../pkg/tui/app.go) | 更新 | 非同期ロード・キャッシュ、`Tab` フォーカス切替（`60:40` ⇔ `30:70`）、`bubbles/viewport` スクロール、行サニタイズ・折り返し・ハンク認識色付け、`--no-color` 完全対応、ヘルプ／フッター更新 |
| [pkg/gitutil/filediff_test.go](../pkg/gitutil/filediff_test.go) | 新規 | コミット間・ワーキングツリー・境界値・パストラバーサル・symlink 脱出・並行実行の単体テスト |
| [pkg/tui/app_test.go](../pkg/tui/app_test.go) | 更新 | 非同期ロード・キャッシュ・`seq` 競合防止・色付け・`NoColor`・折り返し・フォーカス切替・スクロール・サニタイズ等のテスト |
| [README.md](../README.md) / [CHANGELOG.md](../CHANGELOG.md) / [docs/software-design.md](software-design.md) / [docs/git-dirstat-spec.md](git-dirstat-spec.md) | 更新 | ユーザー向け説明、変更履歴、設計書、仕様書を同期 |

---

## 5. 安全ガード・品質対策

- **並行安全性**: `go-git` の `*object.Tree`（`FindEntry` 内部キャッシュ）は並列呼び出しに安全でないため、`FileDiffProvider.Load` を `sync.Mutex` で直列化。
- **バイナリ判定**: コミット間ではハッシュ一致時に `"No textual changes"`、不一致／片側バイナリ時に `IsBinary: true`（`"Binary file (diff unavailable)"`）を返却。ワーキングツリーでも `compareBinaryFiles` で同様に判定。
- **サイズ・行数上限**:
  - 1 ファイル片側あたり **2 MiB**（`DefaultMaxDiffFileBytes`）を超える場合は `Contents()` / `os.ReadFile` 前に打ち切り。
  - unified diff 出力が **2,000 行**（`DefaultMaxDiffLines`）を超える場合は先頭 2,000 行に打ち切り、末尾に通知メッセージを表示。
- **パス安全性（ワーキングツリー）**:
  - `repoRoot` 外への相対パストラバーサル（`../` 等）を拒否（Exit Code 2 相当の `InputError`）。
  - `filepath.EvalSymlinks` によりリポジトリ外を指す symlink からの読み取りを拒否（`evalRepoRoot` は初期化時にキャッシュ）。
  - `fi.Mode().IsRegular()` で通常ファイル以外（FIFO 等）でのブロックを防止。
- **描画・エスケープ安全性**:
  - 折り返し・色付け前に末尾 `\r` と埋め込み ANSI/OSC エスケープを除去（`sanitizeDiffLine`）、タブを 4 スペースへ展開。
  - 折り返し後にスタイルを適用するため、長い `+`/`-` 行の折り返し2行目以降にも正しく色が付与され、ANSI シーケンスの途中切断が発生しない。
  - `inHunk` 状態を追跡し、ハンク内の `--- `（SQL コメントや Markdown 水平線削除など）や `+++ ` をファイルヘッダーとして誤判定しないように処理。
  - `Path:` ヘッダーはペイン幅に収まるよう `truncateToWidth` で省略し、固定 4 行ヘッダーの崩れを防止。
  - `--no-color` 指定時は全ペイン・ヘッダー・diff 行・ヘルプモーダル・フィルタ入力（`bubbles/cursor` の反転エスケープ含む）で ANSI カラー出力を完全に抑止。

---

## 6. 操作方法（キーバインド）

| キー | ツリーペインフォーカス時 (`60:40`) | Diff ペインフォーカス時 (`30:70`) |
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
1. **既存コードの data race（本拡張スコープ外）**: `go test -race ./...` 実行時、既存の [pkg/gitutil/diff.go](../pkg/gitutil/diff.go) `DiffWorkingTreeStream`（`headTree.File` の並列呼び出し）で data race が検出されます。本機能の新規コード（`FileDiffProvider`）は `sync.Mutex` で保護済みです。
2. **デバウンス / キャンセル制御**: 超大規模ファイル連続移動時の `FileDiffProvider.mu` 待機を短縮するため、`tea.Tick` による 50〜100ms のデバウンスや世代チェック導入が今後の候補です。
3. **`--no-color` 時のフォーカス境界表現**: `NoColor` モードでもフォーカス中のペイン枠を `ThickBorder()` / `DoubleBorder()` で区別すると視認性がさらに向上します。
4. **エラー結果のキャッシュ戦略**: 現在は一時的な読み込みエラーもセッション中キャッシュされるため、再試行キーやエラー非キャッシュ化を検討できます。
