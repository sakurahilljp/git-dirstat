# メモリ使用量・スケーリング調査レポート

- 調査日: 2026-12-31
- 対象バージョン: `v0.13.1`（`7785fbd`）
- 計測環境: macOS（`/usr/bin/time -l`）、ビルド済みバイナリサイズ `8.0 MB`
- 結論: **実用上のメモリ課題は現時点でないため、`--tree` 省メモリ化の試作は破棄（将来再検討できるよう記録）**

> **計測指標の見方（macOS `/usr/bin/time -l`）**
> - **RSS（Resident Set Size）**: プロセスが実際に物理メモリ（RAM）上に常駐させているメモリサイズ。仮想メモリ全体（VSZ）やスワップアウト済みの領域は含まれず、共有ライブラリなどのページが計算上含まれる場合がある。
> - **`maximum resident set size`（MaxRSS）**: 実行中に到達した RSS の最大値。macOS の `/usr/bin/time -l` では **子プロセス（ここでは外部 `git` CLI）の最大 RSS も含まれる** ため、`git-dirstat` 単体の使用量より大きく出ることがある。
> - **`peak memory footprint`**: 対象プロセス**単体**が消費した物理メモリのピーク値（macOS 固有の指標で、ダーティメモリ等を含み共有領域の重複を抑えた値）。`git-dirstat` 本体と外部 `git` の消費を切り分けるため、本レポートでは MaxRSS と併記している。

---

## 1. コードベースの構造的なメモリ見積もり

外部 `git` CLI をストリーミングで呼び出す設計（`go-git` 不使用）のため、全体的に軽量。

| コンポーネント | 保持データ・上限定数 | 参照 |
| --- | --- | --- |
| `StreamAggregator`（CLI flat） | ディレクトリ別 `files map[string]struct{}` と合計値のみ（パッチ本文は非保持） | [pkg/aggregator/aggregator.go](../pkg/aggregator/aggregator.go) |
| `TreeAggregator`（CLI `--tree` / TUI） | `rawDiffs []model.FileDiff`、各ノードの `filesSet`、`internalTreeNode`、最終 `model.TreeNode`（`FileDiffs` 保持） | [pkg/aggregator/tree.go](../pkg/aggregator/tree.go) |
| `ChurnAggregator`（CLI `churn`） | 読み込みバッファ `64 KiB`。バケットごとに `commits` / `files` の `map[string]struct{}` を全期間保持 | [pkg/gitutil/walker.go](../pkg/gitutil/walker.go), [pkg/aggregator/churn_aggregator.go](../pkg/aggregator/churn_aggregator.go) |
| `SignalProvider`（TUI） | `64 KiB` バッファでストリーミング走査。保持するのはファイル/ディレクトリ別の `SignalCounts`（整数のみ） | [pkg/gitutil/signals.go](../pkg/gitutil/signals.go), [pkg/model/signals.go](../pkg/model/signals.go) |
| `RiskProvider`（TUI） | 作業ツリー解析はデフォルト `90 日 / 最大 200 コミット` 制限。保持するのはスコアと `AuthorSummary` | [pkg/gitutil/risk.go](../pkg/gitutil/risk.go) |
| TUI キャッシュ（上限・エビクションなし） | Diff: `2 MiB / 2,000 行`、Blame: `4 MiB / 20,000 行`、Commit Drill: `500 ファイル`、Log: 初期 `100 件`（`[a]` で全件保持） | [pkg/tui/app.go](../pkg/tui/app.go), [pkg/gitutil/filediff.go](../pkg/gitutil/filediff.go), [pkg/gitutil/blame.go](../pkg/gitutil/blame.go), [pkg/gitutil/commit_diff.go](../pkg/gitutil/commit_diff.go), [pkg/gitutil/log.go](../pkg/gitutil/log.go) |

---

## 2. 実リポジトリでの実測（`git-dirstat` 自身）

- リポジトリ規模: **112 コミット / HEAD 141 ファイル**

| コマンド / モード | 実行時間 | Footprint（本体） | MaxRSS（子 `git` 含む） |
| --- | ---: | ---: | ---: |
| `--version`（ベースライン） | 0.36s | 4.16 MiB | 6.84 MiB |
| `v0.12.0..HEAD`（flat / 37 commits, 105 files） | 0.12s | 4.69 MiB | 15.02 MiB |
| `<ROOT>..HEAD`（flat / 112 commits, 141 files） | 0.08s | 5.05 MiB | 10.36 MiB |
| `--tree v0.12.0..HEAD`（105 files） | 0.08s | 5.11 MiB | 15.02 MiB |
| `--tree <ROOT>..HEAD`（141 files） | 0.07s | 5.41 MiB | 10.36 MiB |
| `churn --depth 1`（112 commits） | 0.16s | 5.42 MiB | 24.00 MiB |
| `churn --depth 5`（112 commits） | 0.14s | 5.34 MiB | 24.61 MiB |
| `churn --no-merges --depth 5` | — | 5.36 MiB | 24.53 MiB |
| 参考: `git log --numstat --format="%H"` 単体 | — | 16.94 MiB | 23.98 MiB |

### 所見
- `git-dirstat` 本体の物理メモリは **約 4.2〜5.4 MiB** と非常に軽量。
- `churn` の MaxRSS（24.0〜24.6 MiB）の大半は子プロセス `git log` 由来（単体でも MaxRSS 24.0 MiB）。

---

## 3. 合成リポジトリでのスケーリング計測（CLI）

スクラッチ領域に `git fast-import` で 5 階層ディレクトリの bare リポジトリを生成して計測（計測後に削除済み）。

### 3.1. ファイル数スケール（1,000 〜 200,000 ファイル / `base..main`）

同一内容の単一 blob を全ファイルから参照（`git-dirstat` が扱う `--raw --numstat -z` のメタデータ規模を計測）。

> **`git diff-tree` について**
> - 2 つのコミット（ツリーオブジェクト）間の差分を機械処理向けに出力する Git の配管（plumbing）コマンド。
> - `git-dirstat` のコミット間差分集計（[pkg/gitutil/diff.go](../pkg/gitutil/diff.go) の `DiffCommitsStream`）が内部で呼び出しているため、外部 `git` プロセス単体の消費量ベースラインとして併せて計測している。
> - 計測時の主なオプション:
>   - `-r`: サブディレクトリを再帰的に展開
>   - `--raw`: 変更ステータス（`A` / `M` / `D` 等）とモード・ハッシュ情報を出力
>   - `--numstat`: ファイルごとの追加・削除行数（バイナリは `-`）を出力
>   - `-z`: レコード／パスを NUL 区切りで出力し、非 ASCII や特殊文字のエスケープ崩れを防ぐ
>   - 本番の `DiffCommitsStream` では上記に加え `--no-commit-id`・`--no-ext-diff`・`--no-textconv`・`--no-color`・`--ignore-submodules=none` 等を付与している。

| Files | `git diff-tree` Time | `git diff-tree` Footprint | `git diff-tree` MaxRSS | `flat` Time | `flat` Footprint | `flat` MaxRSS | `tree` Time | `tree` Footprint | `tree` MaxRSS |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | 0.01s | 2.92 MiB | 7.98 MiB | 0.42s* | 6.27 MiB | 9.30 MiB | 0.07s | 8.52 MiB | 11.69 MiB |
| 5,000 | 0.02s | 4.97 MiB | 10.03 MiB | 0.07s | 9.61 MiB | 12.89 MiB | 0.08s | 13.33 MiB | 16.53 MiB |
| 20,000 | 0.05s | 11.83 MiB | 16.92 MiB | 0.11s | 12.92 MiB | 16.81 MiB | 0.13s | 33.67 MiB | 36.92 MiB |
| 50,000 | 0.10s | 25.56 MiB | 30.80 MiB | 0.19s | 22.09 MiB | 30.64 MiB | 0.23s | 76.72 MiB | 79.92 MiB |
| 100,000 | 0.20s | 48.61 MiB | 53.97 MiB | 0.33s | 34.27 MiB | 53.92 MiB | 0.42s | 148.34 MiB | 151.55 MiB |
| **200,000** | 0.39s | 96.02 MiB | 101.58 MiB | **0.61s** | **66.61 MiB** | **101.55 MiB** | **0.82s** | **292.16 MiB** | **295.28 MiB** |

<small>*1,000 files の `flat` のみ新規ビルドバイナリの初回起動オーバーヘッドを含む。</small>

- **限界コスト（50k → 200k の傾き）**
  - `flat`: **約 311 bytes / file**（200k ファイルでも `git diff-tree` 単体 `96.0 MiB` より省メモリ）
  - `tree`: **約 1,506 bytes / file（1.47 KiB / file）**（`flat` の約 4.4 倍）

#### `--tree` が重くなる原因
[pkg/aggregator/tree.go](../pkg/aggregator/tree.go) で 1 ファイルあたり以下が重複確保されている:
1. `root`・全祖先ディレクトリ（5 階層）・**葉ノード自身**の `filesSet map[string]struct{}` に同一パスを登録（葉ごとの空でない 1 要素マップ確保 × 200k 回）。
2. 全葉ノードで空の `children map[string]*internalTreeNode` を確保（× 200k 回）。
3. `rawDiffs` に全件保持しつつ、親ディレクトリの `fileDiffs` にもコピー。
4. `Result()` 時に `internalTreeNode` と `model.TreeNode` のツリーが一時的に共存。

### 3.2. コミット数スケール（`churn` / 4 files per commit / 1,000 file pool / 5 階層）

| Commits | Mode | Time | Footprint（本体） | MaxRSS（子 `git` 含む） |
| ---: | --- | ---: | ---: | ---: |
| 500 | `git log --numstat`（参考） | 0.03s | 4.08 MiB | 10.05 MiB |
| 500 | `churn --depth 1` | 0.08s | 6.19 MiB | 10.00 MiB |
| 500 | `churn --depth 5` | 0.07s | 6.38 MiB | 10.00 MiB |
| 2,000 | `git log --numstat`（参考） | 0.10s | 9.91 MiB | 18.61 MiB |
| 2,000 | `churn --depth 1` | 0.17s | 9.25 MiB | 18.56 MiB |
| 2,000 | `churn --depth 5` | 0.17s | 9.27 MiB | 18.48 MiB |
| 10,000 | `git log --numstat`（参考） | 0.55s | 39.56 MiB | 63.06 MiB |
| 10,000 | `churn --depth 1` | 0.75s | **11.78 MiB** | 63.03 MiB |
| 10,000 | `churn --depth 5` | 0.74s | **11.08 MiB** | 62.94 MiB |

- **10,000 コミットでも `git-dirstat` 本体は約 11〜12 MiB**。MaxRSS（約 63 MiB）は外部 `git log` とほぼ一致し、子プロセス側が支配的。
- ※ 本条件は「1 コミットあたり 4 ファイル更新」のため `--depth 1` と `--depth 5` の差はほぼ出なかった。1 コミットで多数ディレクトリを横断変更する履歴ではバケット別 `commits` マップがより増えやすい。

---

## 4. `--tree` 省メモリ化プロトタイプの検証結果（破棄済み）

`feature/tree-memory-opt` ブランチで以下を試作・計測し、その後変更を破棄してブランチを削除済み。

### 試作内容（`FileDiffs` 保持など既存契約を維持）
1. 全ノードの `filesSet` を廃止し、葉ノード新規作成時のみ祖先・`TotalFiles` の整数カウンタを更新。
2. `rawDiffs` と `internalTreeNode` を廃止し、`Consume` 中に `*model.TreeNode` を直接構築（ディレクトリのみ `treeDirIndex` マップを持ち、`Result()` 完了後に解放）。
3. 葉ノードでの `children` マップ確保を廃止。
4. `strings.Split` を `/` 走査へ置き換え、しきい値非適用時は `Children` をインプレースでソート。

### Before / After（1,000 〜 200,000 ファイル）

| Files | Before Footprint | After Footprint | 削減率 | Before MaxRSS | After MaxRSS | Before Time | After Time |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1,000 | 8.52 MiB | 6.38 MiB | -25.1% | 11.69 MiB | 9.38 MiB | 0.07s | 0.06s |
| 5,000 | 13.33 MiB | 9.44 MiB | -29.2% | 16.53 MiB | 12.69 MiB | 0.08s | 0.07s |
| 20,000 | 33.67 MiB | 16.92 MiB | -49.7% | 36.92 MiB | 20.09 MiB | 0.13s | 0.12s |
| 50,000 | 76.72 MiB | 32.63 MiB | -57.5% | 79.92 MiB | 35.89 MiB | 0.23s | 0.19s |
| 100,000 | 148.34 MiB | 63.00 MiB | -57.5% | 151.55 MiB | 66.25 MiB | 0.42s | 0.32s |
| **200,000** | **292.16 MiB** | **107.69 MiB** | **-63.1%** | **295.28 MiB** | **110.92 MiB** | **0.82s** | **0.59s** |

- 50k → 200k の限界コスト: **1,506 → 525 bytes / file**（約 1/2.9）
- 200k ファイル時の実行時間: **0.82s → 0.59s（-28.0%）**
- 既存テスト（`pkg/aggregator`, `cmd`, `pkg/tui`, `test`）はすべて通過。

### トレードオフ（今回は不採用とした理由）
1. **コードの複雑化**: `Consume`（収集）と `Result`（構築）の 2 段分離が崩れ、`Consume` 内の状態管理が増える。
2. **`Result()` の破壊性**: `t.root` をインプレースで間引き・ソートし `t.rootDir = nil` にするため、`Result()` 後の `Consume()` 呼び出しで nil pointer panic のリスクがある（ガード必須）。再呼び出し時は同一の `t.root` を共有する。
3. **特殊パス境界**: `"a/b"` と `"a/./b"` の混在（現行は `TotalFiles=2` / `root.Files=1`、試作は両方 `1`）、ファイル／ディレクトリの同名衝突時の `IsDir`/`Files` 整合性に配慮が必要。
4. **現状の優先度**: 200k ファイル差分でも現行実装で 0.82s / 292 MiB に収まっており、実用上の問題がまだ発生していない。

---

## 5. 将来再検討するときのメモ

必要になった場合の着手ポイント・チェックリスト:

- [ ] **`TreeAggregator` 最適化を再適用する場合**
  - `Result()` 後の `Consume()` ガード（エラー返却または明示契約）を追加。
  - 境界テストを追加（`Result()` 後 `Consume()`、`"a/b"` + `"a/./b"`、ファイル/ディレクトリ名衝突、しきい値で 0 件残るケース、階層 `depth > 16`、重複 `Result()` 呼び出し）。
  - さらに削減したい場合は、CLI `--tree` 専用に `node.FileDiffs` 保持を省くオプションを検討。
- [ ] **未計測で将来確認したい項目**
  - TUI モード（`-i`）で巨大ファイル（例: 20,000 行）の Blame / Diff を多数開いたときのキャッシュ累積量（`runtime.MemStats` / `pprof`）。
  - 1 コミットで数百ディレクトリを同時更新する履歴に対する `churn --depth 5` の `ChurnAggregator` メモリ増加。
