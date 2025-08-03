# Buck2 Demo Project - Execution Platform Switching

このプロジェクトは、Buck2でのExecution Platform切り替え機能のデモンストレーションです。

## 利用可能なプラットフォーム

- `//platforms:docker-nix-platform` - Docker-Nix Executorを使用
- `//platforms:direct-platform` - Direct Executorを使用

## ターゲット例

### 基本ターゲット
- `hello_world` - デフォルトプラットフォーム使用
- ~~`hello_docker_nix`~~ → `hello_docker_nix_default` に変更
- `hello_direct` - Directプラットフォーム指定

### NIX_DEVELOP環境切り替えテスト
- `hello_docker_nix_default` - デフォルトNix環境（bash + bats）
- `hello_docker_nix_hello` - Hello環境（GNU Hello + cowsay）
- `hello_docker_nix_nodejs` - Node.js環境（Node.js + Yarn）

## 使用方法

### 1. デフォルト設定でビルド
```bash
buck2 build //:hello_world
```

### 2. 特定プラットフォームでビルド
```bash
# Docker-Nixプラットフォーム指定
buck2 build --execution-platforms=//platforms:docker-nix-platform //:hello_docker_nix_default

# Directプラットフォーム指定  
buck2 build --execution-platforms=//platforms:direct-platform //:hello_direct
```

### 3. NIX_DEVELOP環境切り替えテスト

異なるNix開発環境を使った実行をテストできます：

```bash
# デフォルト環境でのビルド
buck2 build :hello_docker_nix_default --show-simple-output
cat $(buck2 build :hello_docker_nix_default --show-simple-output)

# Hello環境でのビルド（GNU Hello + cowsay利用）
buck2 build :hello_docker_nix_hello --show-simple-output  
cat $(buck2 build :hello_docker_nix_hello --show-simple-output)

# Node.js環境でのビルド（Node.js + Yarn利用）
buck2 build :hello_docker_nix_nodejs --show-simple-output
cat $(buck2 build :hello_docker_nix_nodejs --show-simple-output)
```

**出力例**:
```bash
# デフォルト環境
BUILT BY DOCKER-NIX DEFAULT ENV
GNU bash, version 5.2.37(1)-release (aarch64-unknown-linux-gnu)

# Hello環境  
BUILT BY DOCKER-NIX HELLO ENV
hello (GNU Hello) 2.12.2
=== Cowsay Test ===
 _________________
< Hello from Nix! >
 -----------------
        \   ^__^
         \  (oo)\_______

# Node.js環境
BUILT BY DOCKER-NIX NODEJS ENV  
v22.16.0
1.22.22
```

### 4. .buckconfigでの設定変更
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

## NIX_DEVELOP機能の仕組み

genruleで`env`パラメータを使用してNix環境を指定：

```python
genrule(
    name = "my_nodejs_task",
    out = "result.txt",
    cmd = "node --version > $OUT",
    env = {
        "NIX_DEVELOP": ".#nodejs",  # Node.js環境を指定
    },
    exec_compatible_with = [
        "//platforms:config_setting_docker_nix",
    ],
)
```

利用可能な環境：
- `""` (空) - デフォルト環境 (`nix develop`)
- `".#hello"` - Hello環境 (`nix develop .#hello`)
- `".#nodejs"` - Node.js環境 (`nix develop .#nodejs`)

環境定義は[../nix_root/flake.nix](../nix_root/flake.nix)で確認できます。
