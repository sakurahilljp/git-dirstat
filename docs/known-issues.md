# 既知の潜在的問題レポート (Known Issues)

本ドキュメントは、`git-dirstat` の調査過程で確認された潜在的な問題（現行 `git` CLI エンジンの既知挙動、および過去に依存していた `go-git v5` 起因の解消済み制約）と、その原因・回避策を記録したものです。

- **調査日**: 2026-12-23（最終更新: 2026-12-27 / `go-git` 依存完全廃止・外部 `git` CLI 全面移行）
- **対応方針**: `go-git v5` 起因の制約および `-W` / `--workers` 関連項目は**すべて解消・廃止済み**。現行 `git` CLI エンジンにおける軽微な既知挙動を §3 に記録する。

---

## 1. `loose-*.pack` 未認識と `TreeWalker` エラー握りつぶしによるサイレント全削除（解消済み）

> [!NOTE]
> **解消済み**: `go-git` 依存を完全廃止し、全 Git 操作を外部 `git` CLI（移行時 `>= 1.9.0`、現行要件 `>= 2.0.0`）へ全面移行したことで本問題は根本解消されました。以下は履歴記録です。

### 1.1 概要・症状

`git maintenance` の `loose-objects` タスク等によって `objects/pack/loose-<hash>.pack` / `loose-<hash>.idx` が生成されたリポジトリで、`git-dirstat <from>..<to>` を実行すると、以下のいずれかの症状が発生する場合がある。

- **`-t <dir>/` 指定時**:
  比較元（`<from>`）側の `<dir>/` 配下の全ファイル（未変更ファイルを含む）が、エラーなし（終了コード `0`）で **`Added: 0, Deleted: 全行数`** として出力される。
- **`-t` なし（リポジトリ全体）時**:
  対象 blob が `loose-*.pack` 内にあると、`Error: failed to create patch for <path>: object not found` のようにエラーが直接表面化する。

なお、本現象は `git worktree` 環境・メインリポジトリのいずれでも発生し得る（worktree 固有の不具合ではない）。

### 1.2 根本原因（当時）

`go-git v5` 上流の **2 つの不具合の組み合わせ** によって発生していた。

1. **`loose-*.pack` / `loose-*.idx` が無視される**
   - `github.com/go-git/go-git/v5/storage/filesystem/dotgit/dotgit.go` の `DotGit.objectPacks()` および `objectPackPath()` は、`packPrefix = "pack-"` で始まるファイルのみを認識する。
   - そのため `git maintenance` が生成する `loose-<hash>.pack` 内のオブジェクトは `go-git` から `plumbing.ErrObjectNotFound` に見える。
   - 古いコミットのオブジェクトが通常の `pack-<hash>.pack` に、新しいコミットのオブジェクトが `loose-<hash>.pack` に配置されていると、「比較元は読めるのに比較先だけ欠損する」という非対称な状態が生じる。

2. **`TreeWalker.Next()` が `GetTree()` のエラーを `io.EOF` に握りつぶす**
   - `github.com/go-git/go-git/v5/plumbing/object/tree.go` の `TreeWalker.Next()` は、ディレクトリエントリに対する `GetTree()` がエラーを返しても、それを `io.EOF` に変換して返す。
   - `object.DiffTree` が利用する `transformChildren()`（`plumbing/object/treenoder.go`）は `io.EOF` を正常終了とみなして走査を打ち切るため、エラーが発生したディレクトリおよびそれ以降（辞書順）の全エントリがサイレントに欠落する。
   - `git-dirstat` の `DiffCommitsStream`（[pkg/gitutil/diff.go](../pkg/gitutil/diff.go)）は `-t <dir>/` 指定時でもルートツリー全体で `object.DiffTree(fromTree, toTree)` を呼び出す。そのため、`<dir>/` 自体または辞書順で `<dir>/` より前にある 1 ディレクトリの tree 読み込み失敗に巻き込まれ、`<dir>/` 全体が `AddRecursiveDelete` 扱いとなる。

```mermaid
flowchart TD
    A["git maintenance が loose-*.pack を生成"] --> B["go-git v5 objectPacks() が loose-*.pack を無視"]
    B --> C{"欠損オブジェクトの種別"}
    C -->|"blob"| D["change.Patch() が object not found でエラー終了"]
    C -->|"tree (比較先ルート直下)"| E["TreeWalker.Next() が GetTree エラーを io.EOF に変換"]
    E --> F["transformChildren() が正常終了扱いで打ち切り"]
    F --> G["対象ディレクトリ以降が比較先ツリーから欠落"]
    G --> H["比較元の全ファイルが Added: 0 / Deleted: 全行数（終了コード 0）"]
```

### 1.3 合成リポジトリでの再現確認

以下のような最小構成の合成リポジトリで同一症状を再現できることを確認済み。

1. `v0.1.0` タグ上に `aaa/a.txt`、`src/root.txt`、`src/sub1/f1.txt`、`src/sub2/f2.txt` をコミット。
2. `develop` ブランチで `aaa/a.txt`・`src/root.txt` を変更、`src/sub1/new.txt` を追加してコミット（`src/sub2/f2.txt` は未変更）。
3. `develop:aaa` の tree オブジェクト（辞書順で `src/` より前）を `.git/objects/` から一時退避して読み込み失敗を模擬。
4. `git-dirstat v0.1.0..develop -t src/` を実行すると、終了コード `0` で未変更ファイルを含む `src/` 配下全 3 ファイルが `Added: 0, Deleted: 全行数` として出力される。

### 1.4 上流 `go-git` の修正状況（2026-12-23 時点）

| 問題 | 上流 Issue / PR | `go-git v5` 最新 (`v5.19.5`) | `go-git v6` 最新 (`v6.0.0-beta.2`) |
| :--- | :--- | :--- | :--- |
| `loose-*.pack` が読めない | Issue [#2345](https://github.com/go-git/go-git/issues/2345) / PR [#2553](https://github.com/go-git/go-git/pull/2553) (`storage: filesystem, Read loose- packs from git maintenance`) | 未解決（バックポートなし） | 解決済み（`v6.0.0-beta.1` 以降） |
| `TreeWalker.Next()` がサブツリー読み込みエラーを `io.EOF` に握りつぶす | PR [#2556](https://github.com/go-git/go-git/pull/2556) (`plumbing: object, Report unreadable subtrees from TreeWalker`) | 未解決（バックポートなし） | 解決済み（`v6` 系に反映） |

### 1.5 当時の回避策（履歴）

対象リポジトリで以下を実行し、`loose-*.pack` を通常の `pack-*.pack` に統合する。

```sh
git gc
# または
git repack -a -d
```

> [!NOTE]
> `git maintenance` の `loose-objects` タスクが有効な環境では、再度 `loose-*.pack` が生成されて再発する可能性がある。

### 1.6 当時の恒久対策案（履歴・外部 `git` CLI 移行により解消済み）

1. **`go-git v6` への移行**: 安定版リリース後に `/v6` へ移行し、PR #2553・#2556 の修正を取り込む。
2. **`go-git v5` 維持時の独自対策**:
   - `objects/pack/loose-*.pack` / `loose-*.idx` を読める storage 拡張またはラッパーを導入する。
   - `object.DiffTree` に委譲せず `Tree.Entries` を直接走査し、`GetTree` エラー時にサイレント打ち切りせずエラーを返すようにする。

---

## 2. その他の潜在的問題（調査時に確認）

### 2.1 シンボリックリンク経由の CWD で `target path "." is outside repository root` エラーになる（解消済み）

- **現象（解消前）**:
  macOS の `/var` → `/private/var` などシンボリックリンクを含むパスでリポジトリ／worktree に入り `git-dirstat` を実行すると、`os.Getwd()` が未解決パスのまま `aggregator.NormalizeTarget()` に渡される一方、リポジトリルートが解決済みパスを返すため、次のエラーで終了する場合があった。
  ```text
  Error: target path "." is outside repository root "<resolved-path>"
  ```
- **対応内容**: [pkg/aggregator/aggregator.go](../pkg/aggregator/aggregator.go) の `NormalizeTarget()` に symlink フォールバック（`evalPathWithMissingTail`）を追加し、シンボリックリンク経由の CWD / worktree サブディレクトリから実行しても正しく正規化できるよう解消済み。

### 2.2 `extensions.relativeworktrees` を使用した worktree に未対応（解消済み）

- **現象（解消前）**:
  `git worktree add --relative-paths` で作成された worktree では、`go-git v5` が `relativeworktrees` 拡張に未対応のため、オープンに失敗していた。
  ```text
  Error: failed to open git repository: core.repositoryformatversion does not support extension: relativeworktrees
  ```
- **対応内容**: `go-git` 依存を完全廃止し、外部 `git` CLI（`git rev-parse --git-dir --is-bare-repository --is-inside-work-tree`）へ移行したことで、`extensions.relativeworktrees` を含むリンク済み worktree や bare hub 構成へ完全対応済み。

### 2.3 `DiffWorkingTreeStream` の並列実行時（`-W 0` / `-W > 1`）のデータ競合（解消済み・`-W` 廃止済み）

- **現象（解消前）**:
  `go-git` 時代に `-W 0`（自動並列）または `-W > 1` を指定すると、共有 `headTree` への並列アクセスでデータ競合が発生していた。
- **対応内容**: `go-git` 時代にプロデューサー側へ移動して修正した後、外部 `git` CLI ストリーミング移行（Phase B）に伴い `-W` / `--workers` オプションおよび `errgroup` ワーカープール自体を**廃止済み**。

### 2.4 負の `--workers` 値の扱いとヘルプ表記の不一致（解消済み・`-W` 廃止済み）

- **現象（解消前）**:
  `--workers`（`-W`）の負値バリデーション漏れとヘルプ表記不一致が存在していた。
- **対応内容**: CLI 層での拒否修正後、外部 `git` CLI 全面移行に伴い `-W` / `--workers` オプション自体を**廃止済み**。

### 2.5 `docs/git-dirstat-spec.md` への `--workers`（`-W`）記載漏れ（解消済み・`-W` 廃止済み）

- **対応内容**: 過去に仕様書へ反映済み。外部 `git` CLI 全面移行に伴い `-W` / `--workers` の記述は各ドキュメントから削除済み。

---

## 3. 現行 `git` CLI エンジンの既知挙動

### 3.1 Working Tree `FileDiffProvider` におけるバイナリファイルのモード変更のみ

- **現象**:
  追跡済みのバイナリファイルに対して権限変更のみ（例: `chmod +x`、内容変更なし）を行った場合、ワーキングツリーモードの `FileDiffProvider`（[pkg/gitutil/filediff.go](../pkg/gitutil/filediff.go)）では `git diff --quiet` が終了コード `1` を返すため、コミット間比較の `"No textual changes"` ではなく `"Binary file (diff unavailable)"` を表示する。
- **影響**: 表示メッセージのみの差異であり、集計行数（`+0 / -0`）や終了コードには影響しない。

### 3.2 `churn --since` / `--until` における 1973 年以前の Unix epoch 値（`approxidate`）

- **現象**:
  外部 `git log` の `approxidate` パーサ仕様により、負数または極端に小さい Unix epoch 値（`< 100000000`、概ね 1973 年以前）を `--since` / `--until` に渡すと、エラーにならず現在時刻や日付（day-of-month）としてフォールバック解釈される場合がある。
- **対応状況**: [pkg/gitutil/walker.go](../pkg/gitutil/walker.go) および [pkg/gitutil/risk.go](../pkg/gitutil/risk.go) で負数 epoch の `@` プレフィックスを省略する防御を実施済み。通常の開発リポジトリ（近代的な日時）では影響しない。
