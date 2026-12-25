# 除外パターン リファレンスガイド（`.git-dirstat-ignore` / `--exclude`）

`git-dirstat` の除外ルールは **`.gitignore` 互換シンタックス** を採用しています（内部では `doublestar/v4` に `.gitignore` 互換ルール層を組み合わせた実装です）。このドキュメントでは、除外ファイルおよびコマンドラインオプションの記法・評価順序・本家 `.gitignore` との差異をまとめます。

---

## 1. 適用対象と読み込みルール

### 1.1 適用されるコマンド
- `git-dirstat`（通常出力、`--tree` / `-f tree`、`-i`）
- `git-dirstat tui`
- `git-dirstat churn`（エイリアス: `hotspot`）

### 1.2 除外ファイルの自動読み込み
- `--exclude-from` / `--exclude-file` のいずれも指定しない場合、**リポジトリルート直下の `.git-dirstat-ignore`** が存在すれば自動的に読み込みます。
- サブディレクトリ内の `.git-dirstat-ignore` は読み込みません（カレントディレクトリがサブディレクトリであっても、リポジトリルート直下のみを参照します）。
- `--exclude-from` または `--exclude-file` が明示的に指定された場合は、`.git-dirstat-ignore` は**読み込まれず**、指定したファイルのみが使用されます。

### 1.3 評価順序と優先順位
すべてのルールは **先頭から順に評価され、最後にマッチしたルールが勝つ（後勝ち）** 仕組みです。

1. 除外ファイル由来のパターン
   - 自動読み込み時は `<repo-root>/.git-dirstat-ignore`
   - 明示指定時は `--exclude-from` の指定順 → `--exclude-file` の指定順
2. コマンドラインの `-e` / `--exclude` パターン（指定順）

そのため、ファイル内で除外したパスを `-e '!...'` で一時的に再包含できます。

```bash
# .git-dirstat-ignore の vendor/ を維持しつつ、vendor/keep.go だけ集計に含める
git-dirstat -e '!vendor/keep.go'
```

> **Note:** 否定パターン `!` をシェルで指定する場合は、ヒストリ展開を防ぐためシングルクォート（`'!vendor/keep.go'`）で囲んでください。

> **補足:** `--exclude-from` と `--exclude-file` を同一コマンドに混在させて指定した場合は、全 `--exclude-from` ファイルの後に全 `--exclude-file` ファイルが評価されます。順序を厳密に制御したい場合は `--exclude-from`（または `--exclude-file`）のいずれかに統一してください。

---

## 2. ファイルの行パースルール

除外ファイル（`.git-dirstat-ignore`、`--exclude-from`、`--exclude-file`）では、各行に対して次のルールを適用します。

| 記述 | 扱い | 備考 |
| :--- | :--- | :--- |
| 空行 | スキップ | スペースのみの行も末尾スペース除去後に空となるためスキップ |
| `# comment` | コメント（スキップ） | **行頭（1 列目）が `#` の行のみ**コメント扱い |
| `  # text` | パターン（リテラル） | 行頭に空白があるためコメントではない |
| `*.txt # note` | パターン（リテラル） | 行中 `#` はコメントではない |
| `\#hash.txt` | リテラル `#hash.txt` | 先頭 `\#` はコメントではなく `#` にマッチ |
| `\!bang.txt` | リテラル `!bang.txt` | 先頭 `\!` は否定ではなく `!` にマッチ |
| `foo   ` | `foo` | エスケープされていない末尾の ASCII スペースは除去 |
| `foo\ ` | `foo ` | `\ ` はエスケープ済みスペースとして保持 |
| `foo\   ` | `foo ` | エスケープ済みスペースより後ろの非エスケープスペースのみ除去 |
| `foo\\ ` | `foo\\` | `\\` はリテラル `\` なので直後のスペースは非エスケープ扱いとなり除去 |
| `  foo` / `\t` | そのまま保持 | 行頭の空白・タブは除去しない |
| `\r\n` / `\r` | 行末のみ除去 | CRLF・末尾 `\r` を除去 |

※ コマンドラインの `-e` / `--exclude` に渡した文字列は行パース（`#` コメント判定・末尾スペース除去）を通らず、そのままパターンとしてコンパイルされます。

---

## 3. パターン構文リファレンス

### 3.1 基本のマッチングとアンカー（`/`）

パターンはリポジトリルートからの相対パス（スラッシュ `/` 区切り）に対して評価されます。

| パターン | アンカー | マッチ対象の例 | マッチしない例 |
| :--- | :---: | :--- | :--- |
| `vendor` | 全階層 | `vendor`, `src/vendor`, `vendor/a.go`, `src/vendor/a.go` | `myvendor/a.go` |
| `/vendor` | ルート固定 | `vendor`, `vendor/a.go` | `src/vendor`, `src/vendor/a.go` |
| `vendor/` | 全階層（dir のみ） | `vendor/a.go`, `src/vendor/a.go` | `vendor`（同名ファイル）, `src/vendor` |
| `/vendor/` | ルート固定（dir のみ） | `vendor/a.go` | `vendor`（同名ファイル）, `src/vendor/a.go` |
| `*.log` | 全階層 | `app.log`, `logs/app.log` | `app.log.bak` |
| `/*.go` | ルート固定 | `main.go` | `src/main.go` |
| `src/generated` | ルート固定 | `src/generated`, `src/generated/a.go` | `pkg/src/generated/a.go` |
| `src/generated/` | ルート固定（dir のみ） | `src/generated/a.go` | `src/generated`（同名ファイル） |
| `a\/b` | ルート固定 | `a/b`（`/` を含むためルート固定扱い） | `x/a/b` |
| `foo\/` | 全階層（通常） | `foo/` ではなくエスケープ済み `/` として評価（dir のみ指定にならない） | - |

### 3.2 ワイルドカードと `**`

| パターン | 説明 | マッチ例 | 非マッチ例 |
| :--- | :--- | :--- | :--- |
| `*` | `/` 以外の 0 文字以上にマッチ | `*.go` → `main.go` | `a/b.go`（ただし `*.go` 自体は全階層一致） |
| `?` | `/` 以外の 1 文字にマッチ | `file?.txt` → `file1.txt` | `file12.txt` |
| `[abc]` / `[a-z]` | 文字クラス | `file[0-9].txt` → `file3.txt` | `filea.txt` |
| `[!abc]` / `[^abc]` | 文字クラス否定 | `file[!0].txt` → `file1.txt` | `file0.txt` |
| `/**` / `**` | すべてのファイルにマッチ | `main.go`, `src/a/b.go` | - |
| `**/` / `/**/` | 任意のディレクトリ配下のファイルにマッチ | `src/a.go`, `a/b/c.go` | `main.go`（ルート直下） |
| `vendor/**` | `vendor` ディレクトリ配下の全ファイルにマッチ | `vendor/a.go`, `vendor/sub/b.go` | `vendor`（同名ファイル） |
| `dir/**/` | `dir` 配下のサブディレクトリ内ファイルにマッチ | `dir/sub/a.go` | `dir/a.go`, `dir` |
| `src/**.go` | `src/*.go` と同等（`src` 直下の `.go`） | `src/main.go` | `src/sub/main.go` |
| `**/b/c` | 任意階層の `b/c`（ファイルまたは配下）にマッチ（バックトラック対応） | `b/c`, `a/b/c`, `x/b/y/b/c`, `a/b/c/d.go` | `a/b/x/c` |
| `a/**/b` | `a` と `b` の間の 0 個以上のディレクトリにマッチ | `a/b`, `a/x/b`, `a/x/y/b` | `x/a/b` |

> **Note:** ブレース展開（`*.{js,ts}` など）は **無効** です。`{` と `}` はリテラル文字として扱われるため、`*.js` と `*.ts` は別行に記述してください。

### 3.3 否定パターン（`!`）と再除外

先頭に `!` を付けると、それより前で除外されたパスを再び集計対象に含めることができます。

```gitignore
# vendor 配下を除外しつつ、keep.go のみ再包含
vendor/
!vendor/keep.go

# 全ログを除外 → important.log のみ含める → やっぱり除外（後勝ち）
*.log
!important.log
important.log

# すべて除外して src/main.go のみ残す
/**
!src/main.go
```

- `!` 単体や `/` 単体、`//` のように正規化後に空となるパターンは無視されます。
- 先頭が `\!` のパターンは否定ではなく、リテラル `!` から始まるファイル名にマッチします。
- `  !foo` のように `!` の前に空白がある場合は否定になりません。

### 3.4 エスケープ文字（`\`）

- `\#` → リテラル `#`（行頭でもコメントにならない）
- `\!` → リテラル `!`（先頭でも否定にならない）
- `\ ` → リテラルスペース（行末でも除去されない）
- `\\` → リテラル `\`
- `\{` / `\}` → すでにエスケープ済みの `{` / `}` も二重エスケープせずリテラルとして一致

### 3.5 不正パターンの扱い

閉じられていない文字クラス（例: `[abc`）などの不正なパターンが含まれていてもエラー終了はせず、コンパイル時に不一致ルールとして静かに無視されます（後続の有効なルールは通常どおり評価されます）。

---

## 4. 本家 `.gitignore` との差異

| 項目 | 本家 `.gitignore` | `git-dirstat` |
| :--- | :--- | :--- |
| 親ディレクトリ除外後の `!dir/a.go` | 再包含されない（`dir/` 除外時は配下を走査しないため） | **ファイル単位のシンプルな後勝ち評価**のため再包含される |
| サブディレクトリの ignore ファイル | 各ディレクトリで再帰的に適用 | リポジトリルート直下の `.git-dirstat-ignore` のみ |
| コマンドライン上書き | なし（`git check-ignore` 等） | ファイル由来パターン → CLI `-e` の順で評価 |
| ファイル読み込みエラー | 通常無視 | 読み取り不可またはディレクトリの場合は **Exit Code `2`** |

> **参考（本家と一致している点）:** ブレース展開 `{a,b}` の無効化（リテラル扱い）および不正パターン（`[abc` 等）の不一致扱いは、本家 `.gitignore` と同様です。また、通常の `go-git` のファイルパス（末尾 `/` を持たない blob パス）を前提に評価します。

---

## 5. エラー処理（Exit Code）

| 状況 | 挙動 |
| :--- | :--- |
| `<repo-root>/.git-dirstat-ignore` が存在しない（リンク切れのシンボリックリンクを含む） | サイレントにスキップ |
| `<repo-root>/.git-dirstat-ignore` が読み取り不可・ディレクトリ | **Exit Code `2`**（`--exclude-from` / `--exclude-file` 明示時は無視されるためエラーにならない） |
| `--exclude-from` / `--exclude-file` が存在しない・読み取り不可・ディレクトリ | **Exit Code `2`** |
| パターンが不正（例: `[abc`） | エラーにせず不一致扱い |

---

## 6. 実用レシピ

### リポジトリルートに置く `.git-dirstat-ignore` の例

```gitignore
# 依存パッケージ・ビルド成果物
vendor/
node_modules/
dist/
build/

# 自動生成コード・ロックファイル
*.pb.go
*.gen.go
*.lock
package-lock.json

# 生成物のうち特定のファイルだけ集計に含める
!pkg/api/schema.gen.go

# テストファイル
**/*_test.go

# 特殊文字を含むファイル
\#temp
\!important.txt
trailing\ 
```

### 一時的に除外を解除・追加する例

```bash
# 全ファイルを除外して特定ディレクトリだけ確認
git-dirstat -e '/**' -e '!pkg/filter/'

# .git-dirstat-ignore のルールに対して一時的に除外を追加
git-dirstat -e '*.md'

# 既存の .gitignore をそのまま流用（.git-dirstat-ignore は無視される）
git-dirstat --exclude-from .gitignore -e 'docs/'
```

### リンク
- [README.md](../README.md)
- [Tool Specification](git-dirstat-spec.md)
- [Software Design Document](software-design.md)
