# Workspace Copy Strategy for Docker + Nix Execution

## 概要

Remote Execution APIでInput/Output処理を実装する際に、Docker + Nix環境でのワーキングディレクトリ管理について採用した戦略を記録します。

## 問題

Remote Execution APIでは以下のワークフローが必要です：

1. **Input Root Digest**からファイル構造をCASから復元
2. 復元したファイル構造でコマンドを実行
3. 実行結果として生成されたOutput filesを収集してCASに保存

Docker + Nix環境では、`docker-compose.yml`で以下のようにマウント設定されています：

```yaml
services:
  nix-shell:
    volumes:
      - .:/workspace # nix_rootディレクトリが/workspaceにマウント
```

この設定では、ホストマシンの任意のテンポラリディレクトリを直接Dockerコンテナ内にマウントできません。

## 採用した解決策：Copy & Copy-back Strategy

### 戦略の流れ

1. **ワーキングディレクトリ準備**

   ```go
   workDir, err := os.MkdirTemp("", "remote-exec-work-")
   // Input Root Digestを展開
   s.casStore.ExpandDirectory(action.InputRootDigest, workDir)
   ```

2. **nix_root/workspaceへコピー**

   ```go
   workspaceDir := filepath.Join(nixRootPath, "workspace")
   copyDirectory(workDir, workspaceDir)
   ```

3. **Docker + Nix環境で実行**

   ```bash
   cd workspace && {command}
   ```

4. **結果をワーキングディレクトリにコピーバック**

   ```go
   copyDirectory(workspaceDir, workDir)
   ```

5. **Output収集**
   ```go
   s.casStore.CollectOutputs(workDir, cmd.OutputFiles, cmd.OutputDirectories)
   ```

### 実装の詳細

#### copyDirectory関数

```go
func copyDirectory(src, dst string) error {
    // ディレクトリを再帰的にコピー
    // ファイル権限（executable bit等）を保持
    // シンボリックリンクも適切に処理
}
```

#### copyFile関数

```go
func copyFile(src, dst string) error {
    // ファイル内容とパーミッションを保持してコピー
    // executable bitが重要（script.sh等）
}
```

## この戦略の利点

1. **Docker Volume制約の回避**: 任意のテンポラリディレクトリでも動作
2. **ファイル権限保持**: executable bitやシンボリンクが適切に処理
3. **クリーンな分離**: 実行ごとに独立したワーキングディレクトリ
4. **エラー処理**: 実行失敗時でもOutput収集が可能

## この戦略の欠点

1. **ディスクI/O**: ファイルコピーによるオーバーヘッド
2. **ディスク容量**: 2倍のディスク容量が必要（元のworkDir + workspace）
3. **大きなファイル**: 大きなInput/Outputファイルでの性能影響

## 今後の改善案

### Option 1: Docker Volume Mount 改善

```yaml
services:
  nix-shell:
    volumes:
      - ${WORK_DIR}:/workspace # 動的にワーキングディレクトリをマウント
```

課題：docker-compose.ymlでの環境変数展開

### Option 2: docker run with -v フラグ

```bash
docker run -v "${workDir}:/workspace" -w /workspace \
  git.lix.systems/lix-project/lix \
  nix develop --command bash -c "${command}"
```

課題：nix_root/flake.nixとnix.confの場所

### Option 3: Bind Mount Strategy

```go
// ホストのnix_rootディレクトリにシンボリックリンクでworkspaceを作成
os.Symlink(workDir, filepath.Join(nixRootPath, "workspace"))
```

課題：シンボリックリンクの権限問題

### Option 4: tmpfs or Memory Mount

メモリベースのtmpfsを活用してI/O性能を改善

## 関連ファイル

- `cmd/server/main.go`: `copyDirectory()`, `copyFile()`, `executeInDockerNix()`
- `nix_root/docker-compose.yml`: Dockerマウント設定
- `docs/execution-metadata.md`: 実行メタデータの説明

## 変更履歴

- 2025/07/23: 初回実装とドキュメント作成
