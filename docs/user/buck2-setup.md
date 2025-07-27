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

### ログの確認

詳細なログを確認したい場合：

```bash
# 詳細ログ付きでビルド
buck2 build //your/target:name --remote-only -v 5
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
