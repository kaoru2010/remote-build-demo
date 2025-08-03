# Nix-based Execution Environment

## 概要

Remote Build Execution において、再現性とセキュリティを最重視したsandbox実行環境として Docker + Nix の組み合わせを採用しています。

## アーキテクチャ

```
Remote Execution Request
         ↓
    gRPC Server
         ↓
   Docker Compose
         ↓
    Nix Environment (Container)
         ↓
    Sandboxed Execution
```

## 技術スタック

### Docker + Nix の組み合わせ

- **Docker**: コンテナによる完全隔離
- **Nix**: 決定論的パッケージ管理
- **Lix**: Nixの高性能実装を使用

### 設定ファイル構成

```
nix_root/
├── docker-compose.yml    # Docker Compose 設定
├── flake.nix            # Nix Flakes 環境定義（複数環境対応）
├── flake.lock           # 依存関係ロックファイル
├── nix.conf             # Nix 設定
└── shell.nix            # レガシー互換性用
```

## 実行フロー

### 1. 環境初期化

```bash
# Docker volume の作成
docker volume create nix-store

# Nix 環境の初回起動
docker compose run --rm nix-shell nix develop
```

### 2. コマンド実行プロセス

1. **Action/Command 解析**: CAS から実行仕様を取得
2. **環境変数設定**: Command に含まれる環境変数を適用
3. **Nix環境選択**: `NIX_DEVELOP`環境変数に基づいて適切な開発環境を決定
4. **スクリプト生成**:
   ```bash
   export VAR1="value1"; export VAR2="value2"; export NIX_DEVELOP=".#nodejs"; actual_command
   ```
5. **Docker実行**:

   ```bash
   # デフォルト環境の場合
   docker compose run --rm nix-shell \
     nix develop --command bash -c "generated_script"

   # 特定環境指定の場合
   docker compose run --rm nix-shell \
     nix develop .#nodejs --command bash -c "generated_script"
   ```

### 3. NIX_DEVELOP環境切り替えメカニズム

**実装詳細**:

```go
// cmd/server/internal/executor/docker_nix.go
func (e *DockerNixExecutor) buildDockerCommandWithContext(ctx context.Context, script string, execCtx *ExecutionContext) *exec.Cmd {
    // NIX_DEVELOP 環境変数から nix develop のパラメータを取得
    nixDevelopTarget := execCtx.Environment["NIX_DEVELOP"]

    var dockerArgs []string
    if nixDevelopTarget != "" {
        // NIX_DEVELOP が指定されている場合は、そのパラメータを使用
        log.Printf("🔧 [%s] Using NIX_DEVELOP target: %s", e.Name(), nixDevelopTarget)
        dockerArgs = []string{
            "compose", "run", "--rm", "nix-shell",
            "nix", "develop", nixDevelopTarget, "--command", "bash", "-c", script,
        }
    } else {
        // デフォルトの nix develop を使用
        dockerArgs = []string{
            "compose", "run", "--rm", "nix-shell",
            "nix", "develop", "--command", "bash", "-c", script,
        }
    }
    return exec.CommandContext(ctx, "docker", dockerArgs...)
}
```

### 4. 実行時間最適化

- **初回実行**: ~2-3秒（環境初期化含む）
- **2回目以降**: ~1秒（Nixストア・Docker layerキャッシュ活用）
- **環境切り替え**: 初回~10-15秒、2回目以降~2-3秒（環境ごとのキャッシュ）

## 設計原則

### 再現性 (Reproducibility)

**Nix Flakes による決定論的環境**:

- `flake.lock` によるバージョン完全固定
- 同一の `flake.lock` = 同一の実行環境
- プラットフォーム間での一貫性保証

**複数環境の管理**:

```nix
# flake.nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { nixpkgs, ... }: {
    devShells.default = pkgs.mkShell {
      buildInputs = with pkgs; [
        bash      # バージョン固定
        bats      # テストツール
      ];
    };

    # 追加環境の定義
    devShells.hello = pkgs.mkShell {
      buildInputs = with pkgs; [
        bash bats hello cowsay
      ];
    };

    devShells.nodejs = pkgs.mkShell {
      buildInputs = with pkgs; [
        bash bats nodejs yarn
      ];
    };
  };
}
```

### セキュリティ (Security)

**多層防御**:

1. **Docker コンテナ隔離**: ホストシステムからの完全分離
2. **rootユーザー実行**: 権限境界の明確化
3. **Nix sandbox**: パッケージレベルでの分離
4. **ネットワーク制御**: 必要に応じたアクセス制限

### 拡張性 (Extensibility)

**ビルドツール追加**:

```nix
buildInputs = with pkgs; [
  bash
  bats
  # 言語ツール
  go
  nodejs
  python3
  # ビルドツール
  gnumake
  cmake
  bazel
  # システムツール
  git
  curl
  jq
];
```

## パフォーマンス特性

### ベンチマーク結果

| 項目         | 初回実行  | 2回目以降 |
| ------------ | --------- | --------- |
| 環境起動     | 1.5s      | 0.3s      |
| コマンド実行 | 0.5s      | 0.5s      |
| **合計**     | **~2.0s** | **~0.8s** |

### 最適化要因

1. **Docker layer キャッシュ**: 同一イメージの再利用
2. **Nix store 永続化**: `/nix/store` のボリューム保持
3. **フェッチキャッシュ**: パッケージダウンロードの最小化

## 実際の使用例

### 基本的なコマンド実行

```bash
# echo コマンド（デフォルト環境）
Command: ["echo", "Hello Nix!"]
Environment: []
# 実行: nix develop --command bash -c "echo Hello Nix!"
# 実行時間: ~1秒

# 環境変数付きコマンド
Command: ["env"]
EnvironmentVariables: [
  {Name: "CUSTOM_VAR", Value: "test_value"}
]
# 出力: CUSTOM_VAR=test_value
```

### NIX_DEVELOP環境切り替え

```bash
# Node.js環境でのコマンド実行
Command: ["node", "--version"]
EnvironmentVariables: [
  {Name: "NIX_DEVELOP", Value: ".#nodejs"}
]
# 実行: nix develop .#nodejs --command bash -c "node --version"
# 出力: v22.16.0
# 実行時間: 初回~15秒、2回目以降~3秒

# Hello環境でのコマンド実行
Command: ["hello", "--version"]
EnvironmentVariables: [
  {Name: "NIX_DEVELOP", Value: ".#hello"}
]
# 実行: nix develop .#hello --command bash -c "hello --version"
# 出力: hello (GNU Hello) 2.12.2
```

### Buck2との統合例

```python
# BUCK ファイルでの環境指定
genrule(
    name = "nodejs_build",
    out = "package.json",
    cmd = "npm init -y && mv package.json $OUT",
    env = {
        "NIX_DEVELOP": ".#nodejs",
    },
    exec_compatible_with = [
        "//platforms:config_setting_docker_nix",
    ],
)
```

### 複雑なビルドワークフロー（将来拡張）

```bash
# Go プロジェクトビルド例
Command: ["go", "build", "-o", "output", "./main.go"]
EnvironmentVariables: [
  {Name: "GOOS", Value: "linux"},
  {Name: "GOARCH", Value: "amd64"},
  {Name: "NIX_DEVELOP", Value: ".#go"}
]
```

## 運用上の考慮事項

### ディスク使用量

- **Nix store**: 使用したパッケージに応じて増加
- **Docker volumes**: 永続化ボリュームサイズ管理
- **定期クリーンアップ**: 不要なartifactの削除

### モニタリング

```bash
# Docker volume 使用量確認
docker volume inspect nix-store

# 実行中コンテナ確認
docker ps --filter "ancestor=git.lix.systems/lix-project/lix"

# ログ確認
docker compose logs nix-shell
```

### トラブルシューティング

**よくある問題と解決方法**:

1. **Volume 未作成**:

   ```bash
   Error: nix-store volume not found
   Solution: docker volume create nix-store
   ```

2. **権限エラー**:

   ```bash
   # ホスト側の権限確認
   ls -la nix_root/
   chmod -R 755 nix_root/
   ```

3. **ネットワークエラー**:
   ```bash
   # Docker network 確認
   docker network ls
   docker compose down && docker compose up
   ```

## 将来の拡張計画

### カスタムビルド環境

- ~~特定プロジェクト用の `flake.nix` 動的生成~~ ✅ **完了**: `NIX_DEVELOP`による環境切り替え対応
- 言語・フレームワーク別の最適化テンプレート
- マルチアーキテクチャ対応（x86_64, aarch64）
- プロジェクト固有のカスタム環境定義

### NIX_DEVELOP機能の拡張

- **動的環境作成**: リクエスト時の依存関係に基づく自動環境生成
- **環境プリセット**: よく使用される開発環境の事前定義とキャッシュ
- **並列環境管理**: 複数のNix環境を同時に維持・切り替え
- **環境メトリクス**: 各環境の使用率・パフォーマンス測定

### 高度なキャッシュ戦略

- Nix binary cache との統合
- 共有可能なビルド成果物キャッシュ
- 分散実行環境での効率的な同期
- **環境別キャッシュ戦略**: NIX_DEVELOP環境ごとの最適化されたキャッシュ

### セキュリティ強化

- 最小権限原則の適用
- ネットワークアクセス制限の詳細制御
- 実行時間・リソース制限の動的調整
- **環境別セキュリティポリシー**: NIX_DEVELOP環境ごとの権限制御

## まとめ

Docker + Nix による実行環境は、Remote Build Execution において以下の価値を提供します:

- **100%再現可能** なビルド環境
- **完全に隔離された** セキュアな実行
- **高性能な** キャッシュ活用
- **柔軟な** ツールチェーン拡張

この設計により、従来のremote executionシステムを大幅に上回る品質と信頼性を実現しています。
