# Buck2 Demo Project - Execution Platform Switching

このプロジェクトは、Buck2でのExecution Platform切り替え機能のデモンストレーションです。

## 利用可能なプラットフォーム

- `//platforms:docker-nix-platform` - Docker-Nix Executorを使用
- `//platforms:direct-platform` - Direct Executorを使用

## ターゲット例

- `hello_world` - デフォルトプラットフォーム使用
- `hello_docker_nix` - Docker-Nixプラットフォーム指定 
- `hello_direct` - Directプラットフォーム指定

## 使用方法

### 1. デフォルト設定でビルド
```bash
buck2 build //:hello_world
```

### 2. 特定プラットフォームでビルド
```bash
# Docker-Nixプラットフォーム指定
buck2 build --execution-platforms=//platforms:docker-nix-platform //:hello_docker_nix

# Directプラットフォーム指定  
buck2 build --execution-platforms=//platforms:direct-platform //:hello_direct
```

### 3. .buckconfigでの設定変更
`execution_platforms`の値を変更して動的切り替え:

```ini
# すべてのプラットフォームを有効化（推奨）
execution_platforms = root//platforms:all_platforms

# 特定プラットフォームのみ有効化
execution_platforms = root//platforms:docker-nix-platform
execution_platforms = root//platforms:direct-platform
```

## プラットフォーム設定

各プラットフォームは`platforms/`ディレクトリで定義されています：

- `platforms/defs.bzl` - Docker-Nixプラットフォーム設定
- `platforms/direct.bzl` - Directプラットフォーム設定
- `platforms/BUCK` - プラットフォーム登録とコレクション定義