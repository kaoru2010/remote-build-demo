# Buck2 Integration with Remote Execution

## 概要

Buck2 build systemとRemote Execution APIの連携について、実装時に発見した重要な知見と対応方法を記録します。

## Buck2のRemote Execution使用方法

### 基本的な使用方法

```bash
# Buck2でremote executionを使用
cd buck2_demo_root
buck2 build root//:hello_world --remote-only
```

### 設定ファイル

Buck2のremote execution設定は`.buckconfig`で行います：

```ini
[build]
execution_platforms = prelude//platforms:default

[buck2_re_client]
engine_address = grpc://localhost:50051
cas_address = grpc://localhost:50051
action_cache_address = grpc://localhost:50051
instance_name = main
```

## 重要な発見: OutputPaths vs OutputFiles

### 問題の症状

```
Required outputs are missing: Action failed to produce outputs:
`buck-out/v2/gen/root/200212f73efcd57d/__hello_world__/out/out.txt`
```

### 根本原因

Buck2はRemote Execution API v2の**新しい`OutputPaths`フィールド**を使用しており、従来の`OutputFiles`/`OutputDirectories`は空でした：

```
📋 Command OutputFiles: []          ← 空！
📋 Command OutputDirectories: []    ← 空！
📋 Command OutputPaths: [buck-out/v2/gen/root/200212f73efcd57d/__hello_world__/out/out.txt]  ← 実際の期待パス
```

### 解決策

`CollectOutputsWithPaths`関数を実装して、両方のAPIに対応：

```go
func (c *CASStore) CollectOutputsWithPaths(workDir string, outputFiles []string, outputDirs []string, outputPaths []string) (
	[]*remoteexecution.OutputFile, []*remoteexecution.OutputDirectory, error) {

	// Legacy OutputFiles/OutputDirectories処理
	// ...

	// 新しいOutputPaths処理
	for _, outputPath := range outputPaths {
		stat, err := os.Stat(fullPath)
		if stat.IsDir() {
			// ディレクトリとして収集
		} else {
			// ファイルとして収集
		}
	}
}
```

## Buck2のディレクトリ構造

### 典型的な出力パス構造

```
buck-out/
├── v2/
│   ├── gen/                    # 生成されたファイル
│   │   └── root/
│   │       └── {hash}/         # ターゲット固有のハッシュ
│   │           └── __hello_world__/
│   │               ├── out/    # 出力ディレクトリ
│   │               │   └── out.txt
│   │               ├── sh/     # スクリプト
│   │               │   └── genrule.sh
│   │               └── srcs/   # ソースファイル
│   └── tmp/                    # 一時ディレクトリ
│       └── root/
│           └── {hash}/
│               └── genrule/
```

### 環境変数とパス解決

Buck2 genruleでは以下の環境変数が設定されます：

```bash
OUT="../out/out.txt"                                    # 相対パス
SRCDIR="./."                                           # カレントディレクトリ
BUCK_SCRATCH_PATH="buck-out/v2/tmp/root/{hash}/genrule" # 一時作業領域
```

実行時のワーキングディレクトリは：

```
{workDir}/buck-out/v2/gen/root/{hash}/__hello_world__/sh/
```

従って、`../out/out.txt`は以下に解決されます：

```
{workDir}/buck-out/v2/gen/root/{hash}/__hello_world__/out/out.txt
```

## Input Root Digest構造

Buck2は複雑なディレクトリ構造をInput Root Digestとして送信します：

### CASでの展開ログ例

```
📂 Expanding directory 2acd7109 to {workDir}
📁 Retrieved directory: 0 files, 1 dirs, 0 symlinks (from 2acd7109)
📂 Expanding directory bb74f033 to {workDir}/buck-out
📂 Expanding directory 4123c5c6 to {workDir}/buck-out/v2
  ├── 📂 gen/     (172ca27e)
  └── 📂 tmp/     (5f234c60)
📂 Expanding directory 172ca27e to {workDir}/buck-out/v2/gen
📂 Expanding directory ade05ff5 to {workDir}/buck-out/v2/gen/root
📂 Expanding directory 0c2d936e to {workDir}/buck-out/v2/gen/root/200212f73efcd57d
📂 Expanding directory 6d33e4c9 to {workDir}/buck-out/v2/gen/root/200212f73efcd57d/__hello_world__
  ├── 📂 out/     (e3b0c442) - 空ディレクトリ
  ├── 📂 sh/      (913c8c52) - genrule.sh含む
  └── 📂 srcs/    (e3b0c442) - 空ディレクトリ
```

### 重要なポイント

1. **出力ディレクトリは事前に作成される**: `out/`ディレクトリは空で事前に存在
2. **実行スクリプトも含まれる**: `sh/genrule.sh`が実行可能として配置
3. **階層的なハッシュ構造**: 各ディレクトリレベルが個別のDigestを持つ

## Docker + Nix実行環境での対応

### Copy & Copy-back戦略

Buck2の複雑なディレクトリ構造も含めて、以下の戦略で処理：

1. **Input展開**: CASからワーキングディレクトリに完全なディレクトリツリーを復元
2. **Copy to nix_root**: ワーキングディレクトリをnix_root/workspaceにコピー
3. **Docker実行**: Nix環境でgenruleスクリプトを実行
4. **Copy back**: 結果をワーキングディレクトリにコピーバック
5. **Output収集**: OutputPathsに基づいてファイルを収集

### 実行ログ例

```
📂 Copied working directory to: /path/to/nix_root/workspace
🐳 Executing in Docker + Nix: [/usr/bin/env bash -e buck-out/v2/gen/root/.../genrule.sh]
✅ Command succeeded
📂 Copied back results to working directory
🔍 Debug: Output path is file: buck-out/v2/gen/root/.../out/out.txt
📄 Collected output file: buck-out/v2/gen/root/.../out/out.txt (digest: 38013c6b)
```

## トラブルシューティング

### 一般的な問題と解決方法

#### 1. "Required outputs are missing"エラー

**症状**: Buck2でビルドは成功するが出力ファイルが見つからない  
**原因**: OutputPaths未対応  
**解決**: `CollectOutputsWithPaths`関数でOutputPaths処理を実装

#### 2. ディレクトリ構造の不整合

**症状**: 相対パス解決がうまくいかない  
**原因**: ワーキングディレクトリの基準が異なる  
**解決**: デバッグログでディレクトリ構造を詳細確認

#### 3. Docker環境でのファイルアクセス問題

**症状**: スクリプトが見つからない、権限エラー  
**原因**: Copy戦略でのファイル権限やパス問題  
**解決**: Copy時にファイル権限を適切に保持

## 実装の改善点

### 現在の制限

1. **Copy & Copy-back戦略**: ディスクI/Oオーバーヘッド
2. **ディスク容量**: 2倍の容量が必要
3. **大きなビルド**: 大量のファイルでの性能影響

### 将来の改善案

1. **直接Dockerマウント**: ワーキングディレクトリの直接マウント
2. **SymLink戦略**: シンボリックリンクによる効率化
3. **SelectiveSync**: 必要なファイルのみコピー

## テスト方法

### 基本的なテスト

```bash
# サーバー起動
cd cmd/server && go build -o server main.go && ./server

# Buck2テスト
cd buck2_demo_root && buck2 build root//:hello_world --remote-only
```

### 期待される結果

```
BUILD SUCCEEDED
```

### デバッグ情報確認

サーバーログで以下を確認：

- Input Root Digest展開過程
- ワーキングディレクトリの内容リスト
- OutputPaths処理状況
- Output収集結果

## 関連ファイル

- `cmd/server/main.go`: OutputPaths対応実装
- `docs/workspace-copy-strategy.md`: Copy戦略の詳細
- `buck2_demo_root/.buckconfig`: Buck2設定
- `buck2_demo_root/root/BUCK`: genruleターゲット定義

## 変更履歴

- 2025/07/23: 初回作成、OutputPaths対応とBuck2連携の知見記録
