# メモリ最適化・省メモリ化アーキテクチャ設計書

本ドキュメントは、変更量やコミット数の多い大規模 Git リポジトリを処理する際のメモリ使用量を最小化するための、ストリーミング＆早期プレフィルタリング・アーキテクチャについて解説します。

> [!NOTE]
> 初期バージョンでは `go-git/v5` 上での個別 `change.Patch()` 逐次 GC を導入していました。現在は `go-git` 依存を完全廃止し、外部 `git` CLI（`--raw --numstat -z` / `--name-only`）を直接ストリーミング解析することで、パッチ本文のヒープ展開そのものを発生させずにさらなる省メモリ・高速化を実現しています。

---

## 1. 背景と課題

従来の `git-dirstat` は、実装のシンプルさを重視した**一括バッファ型パイプライン**を採用していました。しかし、変更ファイル数や行数が多いリポジトリで以下の構造的ボトルネックによりメモリ消費が急増（メモリスパイク）する課題がありました。

1. **`changes.Patch()` による全ファイル差分の一括ヒープ展開**:
   2つのツリー間の差分を算出する際、`changes.Patch()` を呼び出すことで、変更されたすべてのファイルに対して一括で Myers diff を計算し、全行のパッチテキスト（チャンク）を巨大な単一オブジェクトとしてメモリ上に保持していました。
2. **ターゲット・除外フィルタの遅延評価（後段フィルタリング）**:
   `--target` や `--exclude` を指定した場合でも、まずリポジトリ全体の全ファイルのパッチを計算してメモリに載せ、後段の `aggregator.Aggregate` で不要なデータを破棄していました。
3. **作業ツリー比較におけるファイル丸ごと読み込み**:
   未コミット差分の計算時に、ファイル全体をメモリ文字列（`string`）やバイト列（`[]byte`）として読み込んで改行を数えていました。
4. **中間スライスの蓄積**:
   `DiffCommits` が `[]model.FileDiff` というスライスに全差分を保持してから `aggregator` に引き渡していました。

---

## 2. アーキテクチャの変更点（新旧比較）

従来の「一括生成・後段フィルタリング」から、**「早期プレフィルタ・個別ストリーミング生成・オンザフライ集計」**へとパイプラインを刷新しました。

### 従来のアーキテクチャ (Before: Buffered & Post-Filtered)
```mermaid
flowchart TD
    GitChanges["Git Tree Changes (全ファイル)"] --> BulkPatch["changes.Patch() (一括パッチ生成 / メモリピーク)"]
    BulkPatch --> Slice["[]model.FileDiff (中間スライス蓄積)"]
    Slice --> AggFilter["aggregator.Aggregate (後段で Target/Exclude 判定)"]
    AggFilter --> Report["model.Report"]
```

### 刷新後のアーキテクチャ (After: Streaming `git` CLI & Pre-Filtered)
```mermaid
flowchart TD
    GitCLI["git CLI ストリーム\n(--raw --numstat -z / --name-only)"] --> Parse["逐次パース\n(行単位バッファ / パッチ生成なし)"]
    Parse --> FastCheck{"pkg/filter.PathFilter\n(早期プレフィルタ)"}
    FastCheck -->|対象外 / Exclude| Skip["即座に破棄 (集計メモリ確保ゼロ)"]
    FastCheck -->|対象範囲内| Consumer["DiffConsumer コールバック\n(model.FileDiff を逐次渡送)"]
    Consumer --> StreamAgg["aggregator.StreamAggregator\n(ディレクトリバケットへ直接集計)"]
    StreamAgg --> Report["model.Report"]
```

---

## 3. コンポーネント別の詳細設計

### 3.1 `pkg/filter` パッケージの新設
- **責務**: ファイルパスがターゲットディレクトリ内にあるか、および除外パターン（`.gitignore` 互換ルール層＋`doublestar/v4`）に合致するかを判定する軽量プレディケートを提供します。
- **循環依存の排除**: `pkg/aggregator` と `pkg/gitutil` の中間に位置し、両者から参照可能な独立したユーティリティとして配置。
- **リネーム/移動の考慮**: `ShouldProcessChange(fromPath, toPath)` により、ファイルがディレクトリ境界をまたいで移動した場合でも、片側が対象であれば漏れなくパッチ計算対象として認識します。

### 3.2 `pkg/gitutil` のストリーミング化（外部 `git` CLI）
- **`DiffCommitsStream`**:
  - `git --git-dir=<GitDir> diff-tree --no-commit-id -r --raw --numstat -z` を `withGitDiffConfigArgs` / `--ignore-submodules=none` 付きでストリーミング実行。
  - パッチ本文を生成せず、NUL 区切りの `--raw`（ステータス）と `--numstat`（追加／削除行数）を `parseGitRawNumstatZStream` で逐次解析し、`pathFilter.ShouldProcess(d.Path)` で対象外パスを即座に破棄します。
  - コンシューマがエラーを返した場合は、`runGitCommandWithStreamExec` が子プロセスを即座にキャンセルしてエラーを伝播します。
- **`DiffWorkingTreeStream`**:
  - `git -C <RepoRoot> diff --raw --numstat -z <headHash> --` をストリーミング実行（`repoCtx.HasWorkTree` を事前検証）。未追跡ファイルは自動除外され、staged / unstaged の変更を HEAD 対比で統合します。
  - 巨大バイナリや大規模テキストファイルでも Go ヒープ側へファイル全体を読み込みません。
- **`WalkCommitHistoryStream`（`churn`） / `RiskProvider`（TUI リスク分析）**:
  - `git log --root -z --format=...` と `--numstat` / `--name-only` を 1 コミットずつストリーミング処理し、対象外パスを即破棄します。
- **後方互換性**: 既存の `DiffCommits` および `DiffWorkingTree` は、`DiffCommitsStream` / `DiffWorkingTreeStream` のラッパーとして維持。

### 3.3 `pkg/aggregator` の `StreamAggregator`
- **責務**: コールバック経由で逐次渡される `model.FileDiff` をオンザフライでディレクトリバケットへ集計。
- **メモリ特性**: メモリ使用量は「変更ファイル数」ではなく「集計先のディレクトリバケット数（`Entry` 数）」のみに比例（$O(D)$、ここで $D$ はユニークディレクトリ数）。数十万ファイルのコミットでもヒープ消費は極小に抑えられます。
- **後方互換性**: 既存の `Aggregate(diffs []model.FileDiff, opts)` は内部で `StreamAggregator` に委譲し、既存のテストコードとの互換性を保証。

### 3.4 `cmd/root.go` パイプラインの結合
CLI エントリーポイントにおいて、`StreamAggregator` と `DiffCommitsStream` / `DiffWorkingTreeStream` を直接パイプで結合。中間スライス（`[]model.FileDiff`）のアロケーションを完全に撤廃しました。

---

## 4. 性能およびリソースへの影響

| 指標 | 従来アーキテクチャ | 新ストリーミングアーキテクチャ | 効果 |
| :--- | :--- | :--- | :--- |
| **メモリ（RAM）ピーク値** | 差分全ファイルの総パッチサイズに比例（数十MB〜数GB） | **行バッファ分の `--raw --numstat -z` ストリーム ＋ $O(D)$ ディレクトリバケットに比例** | **大幅削減（パッチ展開ゼロ）** |
| **不要ファイルの CPU 負荷** | リポジトリ全ファイルのパッチを愚直に計算 | **早期フィルタで Myers diff 計算を完全スキップ** | **ターゲット指定時に数倍〜数十倍高速化** |
| **GC（ガベージコレクション）オーバヘッド** | 巨大ヒープ割り当てによる GC 頻発・Stop-The-World | **メモリアロケーション激減により GC 負荷最小化** | **実行時間・CPU スループットの向上** |

---

## 5. 互換性および品質基準

- **CLI 契約・出力スキーマ**: 全フラグ（`-t`, `-d`, `-s`, `-r`, `-f`, `-e`）、出力フォーマット（Table, JSON, CSV, TSV）、終了コード（`0`, `1`, `2`）の出力結果は 100% 変更前と一致します。
- **Git セマンティクス**: ワーキングツリーの Staged/Unstaged 合算、Untracked 除外、3点レンジマージベース比較、ディレクトリ間移動（リネーム未検知での削除＋追加）などの Git 動作仕様を完全に維持しています。
