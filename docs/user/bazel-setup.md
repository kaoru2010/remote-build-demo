# Bazelセットアップガイド

Remote Build DemoサーバーをBazelプロジェクトで使用する方法を説明します。

## ⚠️ 現在のステータス

**この機能は現在開発中です。**

Buck2との互換性確認が完了次第、Bazel対応を進める予定です。

## 予定されている設定方法

### 1. `.bazelrc`ファイルの設定（予定）

```
# Remote Execution設定（予定）
build --remote_executor=grpc://localhost:50051
build --remote_cache=grpc://localhost:50051
```

### 2. WORKSPACE設定（予定）

詳細な設定方法は開発完了後に追加予定です。

## 開発状況を追跡したい場合

→ **[開発者向けドキュメント](../../DEVELOPMENT.md)**

## 現在利用可能な代替手段

- **[Buck2セットアップガイド](buck2-setup.md)** - 現在サポート済み
