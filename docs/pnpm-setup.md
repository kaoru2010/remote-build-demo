# pnpm セットアップガイド

## approve-builds とは

`pnpm approve-builds`は、npmパッケージのビルドスクリプト（`postinstall`等）の実行を明示的に承認するpnpmのセキュリティ機能です。

### なぜ必要？

- **セキュリティ**: パッケージが任意のコードを自動実行することを防ぐ
- **透明性**: どのパッケージが何を実行するかを明示的に制御
- **信頼性**: 承認したパッケージのみがスクリプトを実行可能

## セットアップ手順

### 1. 初回セットアップ（推奨方法）

```bash
# 1. 依存関係をインストール
pnpm add -D simple-git-hooks prettier prettier-plugin-toml

# 2. ビルドスクリプトを承認
pnpm approve-builds
# → simple-git-hooksを選択して承認

# 3. package.jsonのprepareスクリプトを実行
pnpm prepare
# または
pnpm run prepare
```

### 2. approve-buildsの操作

```bash
$ pnpm approve-builds
✔ Choose which packages to build (Press <space> to select, <a> to toggle all, <i> to invert selection) · simple-git-hooks

✔ The next packages will now be built: simple-git-hooks.
Do you approve? (y/N) · true
```

### 3. 確認方法

```bash
# Gitフックが正しく設定されているか確認
ls -la .git/hooks/pre-commit
cat .git/hooks/pre-commit

# テスト
echo "test   content" > test.md
git add test.md
git commit -m "test"  # pre-commitフックが動作するはず
```

## 現在のプロジェクト設定

このプロジェクトでは以下の設定になっています：

```json
{
  "scripts": {
    "prepare": "simple-git-hooks"
  },
  "simple-git-hooks": {
    "pre-commit": "pnpm format:check"
  }
}
```

## 代替手順（手動実行）

セキュリティをより重視する場合は、approve-buildsを使わず手動実行も可能です：

```bash
# ビルドスクリプトを承認せずに手動実行
npx simple-git-hooks

# または
pnpm exec simple-git-hooks
```

## トラブルシューティング

### approve-buildsでエラーが発生する場合

```bash
# 手動でGitフックを設定
npx simple-git-hooks

# 設定確認
cat .git/hooks/pre-commit
```

### フックが動作しない場合

```bash
# フックファイルに実行権限があるか確認
ls -la .git/hooks/pre-commit

# 手動でフックを再設定
npx simple-git-hooks
```

### フックをスキップしたい場合

```bash
# 一時的にスキップ
SKIP_SIMPLE_GIT_HOOKS=1 git commit -m "skip hooks"

# またはコミットオプション
git commit -m "message" --no-verify
```

## 参考情報

- [pnpm 公式ドキュメント - セキュリティ](https://pnpm.io/cli/audit)
- [simple-git-hooks GitHub](https://github.com/toplenboren/simple-git-hooks)
- [Prettier 公式ドキュメント](https://prettier.io/docs/en/)
