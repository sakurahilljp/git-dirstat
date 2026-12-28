# git-dirstat ロードマップ（未着手アイデア）

本ドキュメントは、`git-dirstat` の**未着手の機能拡張アイデア**を CLI・TUI 横断で一元管理する内部メモです。

- **前提方針**: 外部 `git` CLI エンジン（`>= 2.0.0` 必須、`>= 2.31.0` 推奨）、`context.Context` キャンセル対応、`go-git` / `go-billy` / `sergi/go-diff` / `golang.org/x/sync` 依存ゼロ（詳細は [AGENTS.md](../AGENTS.md)）
- **実装済み機能**: [CHANGELOG.md](../CHANGELOG.md)、[git-dirstat-spec.md](git-dirstat-spec.md)、[software-design.md](software-design.md)（[日本語版](software-design.ja.md)）を参照

---

## 1. CLI 拡張候補

| 優先度 | 機能案 | 想定フラグ | 難易度 | 主な価値・備考 |
| :---: | :--- | :--- | :---: | :--- |
| 高 | **しきい値フィルタ** | `--threshold`, `--min-percent`, `--min-lines` | 低 | `git diff --dirstat=3` のように微小変更を除外（または `other` に集約）。TUI 側は `t` キーで実装済み。 |
| 中 | **空白・改行コード変更の無視** | `-w`, `--ignore-all-space` | 中 | フォーマッタ適用やインデント修正のノイズ除去（`git diff -w` 連携）。TUI 側は `w` キーで実装済み。 |
| 中 | **Untracked ファイルの取り込み** | `-u`, `--include-untracked` | 中 | `git add` 前の新規ファイルを含めた作業ツリー分析（現在は Staged + Unstaged のみ）。 |
| 中 | **拡張子 / 言語別集計** | `--by-ext`, `--by-lang` | 中 | 実装コード・テスト・設定・ドキュメントの比率を分離集計。 |
| 中 | **変更量バジェット・品質ゲート** | `--max-lines`, `--fail-on-change` | 低〜中 | 閾値超過や保護対象ディレクトリ変更時に非ゼロ終了コード（例: Exit Code 3）を返し CI でブロック。 |

---

## 2. TUI 拡張候補

SW チームリーダーによるリリース前確認・リスク洗い出しの強化を軸とした未着手候補です。

### 2.1 レビュー進捗マーキング＆要注意メモ
- **概要**: 左ペインでファイル単位に **確認済み (`✓`)** / **要注意 (`!`)** をトグルし、ディレクトリ行に進捗（例: `pkg/tui/ (4/6 reviewed, 1 flagged)`）を集計表示する。
- **関連機能**: 「未確認のみ」「要注意のみ」フィルタ、要注意ファイル一覧の Markdown チェックリスト出力。
- **注意**: 従来の `m` キー案はコミット一覧モードのマージ絞り込み（`m`）と競合するため、実装時にキー割り当てを再設計すること。

### 2.2 TUI 内での比較範囲・タグ切替
- **概要**: 上部ヘッダの `Range: ...` を TUI を終了せずに切り替えられるピッカー（タグ・ブランチ・`Working Tree`）。
- **技術メモ**: Git `>= 2.0.0` 互換の ref 一覧取得、`ResolveCommits` / ストリーミング diff / `FormatComparisonRange` の再実行、`tui.Options` 全 7 ローダーの再生成、`RangeLabel` / `LogRangeLabel` と `RiskLoader` 用 `collectTreeFileChanges` スナップショットの更新、全キャッシュと進行中ロードの世代管理付きリセットが必要。

### 2.3 リスク分析 Phase 2
- **概要**: 実装済みのリスク指標（`c` キー、[tui-risk-guide.md](tui-risk-guide.md)）の拡張。
- **候補**:
  - リスクレベル絞り込み（例: `All` / `Med+` / `High` 切替）
  - Log ビュー（`l` / `L`）やコミット一覧での `fix` / `revert` コミット強調

### 2.4 テスト未更新ハイライト (`[no-test]`)
- **概要**: 本番コード（例: `foo.go`, `bar.ts`）が一定行数以上変更されているにもかかわらず、同一ディレクトリや対応テストファイル（`*_test.go`, `*.spec.ts` 等）に変更がない場合に `[no-test]` バッジを付与し、フィルタ抽出を可能にする。

### 2.5 要確認シグナル強調
- **概要**: 追加・変更行に含まれる `TODO` / `FIXME` / `HACK` / `panic` や、削除比率が極端に高いファイル・機密設定変更を Diff / ツリー上で色・バッジにより強調する。

---

## 3. 非対象・廃止済みメモ

誤って再提案しないための記録です。

- **`--workers` / `-W`（並行パッチ計算）**: 外部 `git` CLI ストリーミング（`--raw --numstat -z`）への移行に伴い廃止済み。パッチ本文のヒープ展開を行わない現行方式で代替されている（経緯は [known-issues.md](known-issues.md) を参照）。
