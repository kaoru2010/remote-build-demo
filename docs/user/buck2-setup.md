# Buck2セットアップガイド

Remote Build DemoサーバーをBuck2プロジェクトで使用する方法を説明します。

## 前提条件

1. **Remote Build Demoサーバーが起動していること**

   ```bash
   go run ./cmd/server
   ```

2. **Buck2がインストールされていること**
   - [Buck2公式インストールガイド](https://buck2.build/docs/getting_started/)を参照

## 設定方法

### 1. `.buckconfig`ファイルの設定

Buck2プロジェクトのルートディレクトリで、`.buckconfig`ファイルに以下を追加：

```ini
[build]
execution_platforms = prelude//platforms:default

[buck2_re_client]
engine_address = grpc://localhost:50051
cas_address = grpc://localhost:50051
action_cache_address = grpc://localhost:50051
instance_name = main
```

### 2. 設定の説明

| 設定項目               | 説明                                         |
| ---------------------- | -------------------------------------------- |
| `engine_address`       | Remote Execution APIサーバーのアドレス       |
| `cas_address`          | Content Addressable Storageのアドレス        |
| `action_cache_address` | アクションキャッシュのアドレス（オプション） |
| `instance_name`        | インスタンス名（任意の文字列）               |

## 使用方法

### 基本的なビルド

```bash
# Remote executionを使用してビルド
buck2 build //your/target:name --remote-only
```

### 実行例

```bash
# 例: hello_worldターゲットをリモートビルド
buck2 build root//:hello_world --remote-only
```

成功すると以下のような出力が表示されます：

```
BUILD SUCCEEDED
```

## Nix環境の切り替え

Docker-Nix実行環境では、`NIX_DEVELOP`環境変数を使用して異なるNix開発環境を切り替えることができます。

### 基本的な使い方

```python
# デフォルトのnix develop環境を使用
genrule(
    name = "hello_default",
    out = "out.txt",
    cmd = "echo Hello from default env > $OUT",
    exec_compatible_with = [
        "//platforms:config_setting_docker_nix",
    ],
)

# 特定のNix環境を指定
genrule(
    name = "hello_nodejs",
    out = "nodejs_out.txt",
    cmd = "echo Node.js: $(node --version) > $OUT",
    env = {
        "NIX_DEVELOP": ".#nodejs",  # nodejs環境を指定
    },
    exec_compatible_with = [
        "//platforms:config_setting_docker_nix",
    ],
)
```

### 利用可能な環境例

プロジェクトの`nix_root/flake.nix`で定義された環境を使用できます：

| 環境指定     | 説明                            |
| ------------ | ------------------------------- |
| （指定なし） | `nix develop`（デフォルト環境） |
| `".#hello"`  | GNU Hello、cowsayが利用可能     |
| `".#nodejs"` | Node.js、Yarnが利用可能         |

### 出力結果の確認

```bash
# ビルド実行（出力パスを取得）
buck2 build :hello_nodejs --show-simple-output

# 結果確認
cat buck-out/v2/gen/root/.../hello_nodejs/out/nodejs_out.txt
```

## トラブルシューティング

### よくある問題

1. **接続エラー**

   ```
   Error: Failed to connect to remote execution service
   ```

   **解決策**: Remote Build Demoサーバーが起動していることを確認してください。

2. **設定ファイルエラー**

   ```
   Error: Invalid buck2_re_client configuration
   ```

   **解決策**: `.buckconfig`の設定項目をもう一度確認してください。

3. **Nix環境エラー**
   ```
   Error: Nix environment .#unknown not found
   ```
   **解決策**: `nix_root/flake.nix`で定義されている環境名を確認してください。

### ログの確認

詳細なログを確認したい場合：

```bash
# 詳細ログ付きでビルド
buck2 build //your/target:name --remote-only -v 5
```

サーバーログで環境切り替えを確認：

```
🔧 [docker-nix] Using NIX_DEVELOP target: .#nodejs
```

## Execution Platform切り替え

Buck2でのExecutor（Docker-NixまたはDirect）切り替えについては：

**[Buck2 Execution Platform切り替えデモ](../../buck2_demo_root/README.md)**

## 参考リンク

- [Buck2公式ドキュメント](https://buck2.build/docs/)
- [Buck2 Remote Execution設定](https://buck2.build/docs/remote_execution/)

## 技術的な詳細が知りたい場合

より詳細な実装情報や技術的な知見については：

→ **[Buck2統合詳細ドキュメント](../development/buck2-integration.md)**
