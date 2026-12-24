# 既知の潜在的問題レポート (Known Issues)

本ドキュメントは、`git-dirstat` の調査過程で確認された潜在的な問題（主に依存ライブラリ `go-git v5` に起因する制約・不具合）と、その原因・回避策・将来の恒久対策案を記録したものです。

- **調査日**: 2026-12-23
- **対象バージョン**: `git-dirstat v0.5.0` / `github.com/go-git/go-git/v5 v5.19.2`（2026-12-24 に `v5.19.5` 更新時にも全項目未解消であることを確認）
- **対応方針**: 運用上の回避策が確立している項目についてはコード修正を行わず記録に留める（一部解消済み項目は各見出しに明記）。

---

## 1. `loose-*.pack` 未認識と `TreeWalker` エラー握りつぶしによるサイレント全削除

### 1.1 概要・症状

`git maintenance` の `loose-objects` タスク等によって `objects/pack/loose-<hash>.pack` / `loose-<hash>.idx` が生成されたリポジトリで、`git-dirstat <from>..<to>` を実行すると、以下のいずれかの症状が発生する場合がある。

- **`-t <dir>/` 指定時**:
  比較元（`<from>`）側の `<dir>/` 配下の全ファイル（未変更ファイルを含む）が、エラーなし（終了コード `0`）で **`Added: 0, Deleted: 全行数`** として出力される。
- **`-t` なし（リポジトリ全体）時**:
  対象 blob が `loose-*.pack` 内にあると、`Error: failed to create patch for <path>: object not found` のようにエラーが直接表面化する。

なお、本現象は `git worktree` 環境・メインリポジトリのいずれでも発生し得る（worktree 固有の不具合ではない）。

### 1.2 根本原因

`go-git v5` 上流の **2 つの不具合の組み合わせ** によって発生する。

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

### 1.5 回避策

対象リポジトリで以下を実行し、`loose-*.pack` を通常の `pack-*.pack` に統合する。

```sh
git gc
# または
git repack -a -d
```

> [!NOTE]
> `git maintenance` の `loose-objects` タスクが有効な環境では、再度 `loose-*.pack` が生成されて再発する可能性がある。

### 1.6 将来の恒久対策案

1. **`go-git v6` への移行**: 安定版リリース後に `/v6` へ移行し、PR #2553・#2556 の修正を取り込む。
2. **`go-git v5` 維持時の独自対策**:
   - `objects/pack/loose-*.pack` / `loose-*.idx` を読める storage 拡張またはラッパーを導入する。
   - `object.DiffTree` に委譲せず `Tree.Entries` を直接走査し、`GetTree` エラー時にサイレント打ち切りせずエラーを返すようにする。

---

## 2. その他の潜在的問題（調査時に確認）

### 2.1 シンボリックリンク経由の CWD で `target path "." is outside repository root` エラーになる

- **現象**:
  macOS の `/var` → `/private/var` などシンボリックリンクを含むパスでリポジトリ／worktree に入り `git-dirstat` を実行すると、`os.Getwd()` が未解決パスのまま `aggregator.NormalizeTarget()` に渡される一方、`wt.Filesystem.Root()` が解決済みパスを返すため、次のエラーで終了する場合がある。
  ```text
  Error: target path "." is outside repository root "<resolved-path>"
  ```
- **回避策**: `cd -P <dir>` で物理パスに移動してから実行する。
- **将来の恒久対策案**: `NormalizeTarget()` または呼び出し側で `filepath.EvalSymlinks` 等を用いて `repoRoot` と `cwd` の正規化基準を揃える。

### 2.2 `extensions.relativeworktrees` を使用した worktree に未対応

- **現象**:
  `git worktree add --relative-paths` で作成された worktree では、`go-git v5.19.2` が `relativeworktrees` 拡張に未対応のため、以下のエラーでオープンに失敗する。
  ```text
  Error: failed to open git repository: core.repositoryformatversion does not support extension: relativeworktrees
  ```
- **回避策**: 相対パスオプションを付けない通常の `git worktree add` を使用する。
- **備考**: `go-git v5.19.5` 時点でも未対応（ソースコード上に `relativeworktrees` の実装なし）。
- **将来の恒久対策案**: `go-git` 上流の拡張対応状況に応じてバージョンアップを検討する。

### 2.3 `DiffWorkingTreeStream` の並列実行時（`-W 0` / `-W > 1`）のデータ競合（解消済み）

- **現象（解消前）**:
  ワーキングツリー差分取得時（`gitutil.DiffWorkingTreeStream`）に `-W 0`（自動並列）または `-W > 1` を指定すると、`errgroup` ワーカーが共有の `headTree` に対して `headTree.File(normPathCapture)` をミューテックスなしで並列呼び出ししていたため（`go-git` の `(*Tree).FindEntry` が内部キャッシュマップ `t.t` をロックなしで初期化・読み書きする）、`go test -race ./...` 等でデータ競合が検出された。
- **対応内容**:
  [pkg/gitutil/diff.go](../pkg/gitutil/diff.go#L275-L291) にて、`headTree.File(normPath)` の呼び出しを `workerG.Go` 起動前の呼び出し元（プロデューサー）ゴルーチン側へ移動し、解決済みの `headFile` と `headExists` を各ワーカーのクロージャにキャプチャするよう修正済み。`headTree` の内部キャッシュマップおよび `GetBlob` 経由のストア参照が並列に走らないようになり、`headFile.IsBinary()` やコンテンツ読み込み・差分計算はワーカー固有の `*object.File` に対して並列実行される。
- **備考**:
  `git-dirstat tui` では `v0.7.0` 以前、`--workers` 未定義により暗黙に `workers = 0`（並列）になる潜在不具合があったが（実際は `--format` 未定義エラーで先に終了していたため未発症）、`cmd/tui.go` および `cmd/args.go` の修正で既定値 `1` に統一済み。

### 2.4 負の `--workers` 値の扱いとヘルプ表記の不一致（解消済み）

- **現象（解消前）**:
  `--workers`（`-W`）のヘルプ表記は `(1 = serial, 0 = auto)` となっているが（[cmd/root.go](../cmd/root.go#L216)、[cmd/tui.go](../cmd/tui.go#L49)）、修正前の `cmd/args.go` では負の整数をエラーにせず通過させており、[pkg/gitutil/diff.go](../pkg/gitutil/diff.go#L69-L72) / [L225-L228](../pkg/gitutil/diff.go#L225-L228)（および [pkg/gitutil/walker.go](../pkg/gitutil/walker.go#L227-L230)）が `workers <= 0` をすべて `runtime.GOMAXPROCS(0)`（自動並列）として解釈していた。
- **対応内容**:
  CLI 層（[cmd/args.go](../cmd/args.go#L58-L60)）で `workers < 0` を終了コード `2` の入力エラー（`workers must be non-negative, got %d`）として拒否するよう修正済み。なお、`pkg/gitutil` はライブラリ API としてのゼロ値互換を維持するため `workers <= 0` = `runtime.GOMAXPROCS(0)` のまま変更していない。

### 2.5 `docs/git-dirstat-spec.md` への `--workers`（`-W`）記載漏れ（解消済み）

- **現象（解消前）**:
  `README.md` には `-W` / `--workers` が記載済みだったが、[docs/git-dirstat-spec.md](../docs/git-dirstat-spec.md) のオプション一覧（§4 / §9.2）には未反映となっていた。
- **対応内容**:
  [docs/git-dirstat-spec.md](../docs/git-dirstat-spec.md) の §4（Options & Flags）、§7（Exit Code `2` の `--workers < 0`）、§9.2（`#### Options` 節での `--workers` / `-W` および §4 共通オプション範囲の明記）に反映済み。あわせて [README.md](../README.md) の `--workers` 説明（`>= 0`）と Exit Code `2` 行（`--workers < 0`）も更新済み。
