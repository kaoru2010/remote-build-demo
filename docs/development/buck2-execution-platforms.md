# Buck2 Execution Platforms とExecutor使い分けガイド

このドキュメントは、Buck2でのExecution Platformsの概念と、executor（実行環境）の使い分け方法について説明します。

## 概要

Buck2では、ビルドターゲットごとに異なる実行環境（executor）を選択することができます。
例えば、コンパイル処理は高性能なDocker環境で実行し、軽量な処理は直接ホストマシンで実行するといった使い分けが可能です。

### 主要概念

[Buck2公式ドキュメント](https://buck2.build/docs/rule_authors/configurations_by_example/#execution-platforms)によると、Execution Platformsを理解するための3つの主要概念があります：

1. **execution platforms** - ビルドツールの実行環境を定義
2. **exec deps** - 実行プラットフォームを継承する依存関係
3. **execution platform resolution** - 実行プラットフォームの選択プロセス

また、Buck2内部では `ExecutionPlatformInfo` と `ExecutionPlatformRegistrationInfo` に基づいて実行プラットフォームとそのリストが管理されています。利用可能な実行プラットフォームのリストは `.buckconfig` の `build.execution_platforms` 設定キーによって提供されます。

### このプロジェクトでの追加概念

- **exec_compatible_with**: ターゲットがどの実行環境で実行されるかを制約
- **Constraint Settings/Values**: 実行環境の種類を定義する制約システム

## 実装アーキテクチャ

### 1. Constraints定義 (`constraints/BUCK`)

```starlark
constraint_setting(
    name = "executor",
    visibility = ["PUBLIC"],
)

constraint_value(
    name = "executor-direct",
    constraint_setting = ":executor",
    visibility = ["PUBLIC"],
)

constraint_value(
    name = "executor-docker-nix",
    constraint_setting = ":executor",
    visibility = ["PUBLIC"],
)
```

**重要な概念:**

- `constraint_setting`: 制約グループの定義（この場合は "executor"）
- `constraint_value`: 具体的な制約値（"direct" や "docker-nix"）
- 一つのconstraint_settingに対して、実行時には一つのconstraint_valueのみが有効

### 2. Config Settings定義 (`platforms/BUCK`)

```starlark
config_setting(
    name = "config_setting_docker_nix",
    constraint_values = [
        "//constraints:executor-docker-nix",
    ],
)

config_setting(
    name = "config_setting_direct",
    constraint_values = [
        "//constraints:executor-direct",
    ],
)
```

**重要なポイント:**

- `config_setting`は論理的な条件をグループ化
- `exec_compatible_with`で直接参照される
- 複数のconstraint_valueを組み合わせ可能（AND条件）

### 3. Execution Platform実装 (`platforms/defs.bzl`)

```starlark
def _platforms(ctx: AnalysisContext) -> list[Provider]:
    # Docker-Nix実行環境の設定
    configuration_docker_nix = ctx.attrs._configuration_docker_nix[ConfigurationInfo]

    platform_docker_nix = ExecutionPlatformInfo(
        label = ctx.label.raw_target(),
        configuration = configuration_docker_nix,
        executor_config = CommandExecutorConfig(
            local_enabled = False,
            remote_enabled = True,
            use_limited_hybrid = False,
            remote_execution_properties = {
                "execution-strategy": "docker-nix",
                "OSFamily": "linux",
                "container-image": "docker://nativelink-toolchain-buck2:latest",
            },
            remote_execution_use_case = "buck2-default",
            remote_output_paths = "output_paths",
        ),
    )

    # Direct実行環境の設定
    configuration_direct = ctx.attrs._configuration_direct[ConfigurationInfo]

    platform_direct = ExecutionPlatformInfo(
        label = ctx.label.raw_target(),
        configuration = configuration_direct,
        executor_config = CommandExecutorConfig(
            local_enabled = True,
            remote_enabled = True,
            use_limited_hybrid = False,
            remote_execution_properties = {
                "execution-strategy": "direct",
                "OSFamily": "darwin",
            },
            remote_execution_use_case = "buck2-direct",
            remote_output_paths = "output_paths",
        ),
    )

    return [
        DefaultInfo(),
        ExecutionPlatformRegistrationInfo(
            platforms = [
                platform_docker_nix,
                platform_direct,
            ],
        ),
    ]

platforms = rule(
    impl = _platforms,
    attrs = {
        "_configuration_docker_nix": attrs.default_only(attrs.dep(default="//platforms:config_setting_docker_nix")),
        "_configuration_direct": attrs.default_only(attrs.dep(default="//platforms:config_setting_direct")),
    },
)
```

**重要な実装ポイント:**

1. **ConfigurationInfoの取得**: `config_setting`から`ConfigurationInfo`を取得し、各実行プラットフォームに紐付け
2. **ExecutionPlatformInfo**: 各実行環境の詳細設定を定義
3. **ExecutionPlatformRegistrationInfo**: 複数の実行プラットフォームを登録

### 4. ターゲットでの使用方法

```starlark
# Docker-Nix環境でのみ実行
genrule(
    name = "hello_docker_nix",
    out = "docker_nix_out.txt",
    cmd = "echo BUILT BY DOCKER-NIX EXECUTOR> $OUT",
    exec_compatible_with = [
        "//platforms:config_setting_docker_nix",
    ],
)

# Direct環境でのみ実行
genrule(
    name = "hello_direct",
    out = "direct_out.txt",
    cmd = "echo BUILT BY DIRECT EXECUTOR> $OUT",
    exec_compatible_with = [
        "//platforms:config_setting_direct",
    ],
)

# 制約なし（どの環境でも実行可能、最初に利用可能なプラットフォームが選択される）
genrule(
    name = "hello_world",
    out = "out.txt",
    cmd = "echo BUILT BY BUCK2> $OUT",
)
```

## exec_compatible_withの詳細

### 基本動作

- `exec_compatible_with`は**必須制約**を定義
- 指定された`config_setting`の条件を**すべて満たす**実行プラットフォームのみが選択対象
- 複数の`config_setting`を指定した場合は**AND条件**

### 制約の解決プロセス

1. Buck2がターゲットの`exec_compatible_with`を確認
2. 登録されている全実行プラットフォームから、制約を満たすものを検索
3. 条件を満たすプラットフォームが見つからない場合はエラー
4. 複数見つかった場合は、登録順序（`ExecutionPlatformRegistrationInfo`の`platforms`リスト順）で最初のものを選択

### よくあるエラーと対処法

#### 1. "No compatible execution platform found"

```bash
Error: No compatible execution platform found for target //...:target_name
```

**原因**: 指定された制約を満たす実行プラットフォームが存在しない

**対処法**:

- `config_setting`の`constraint_values`が正しく設定されているか確認
- 実行プラットフォームの`configuration`が適切に設定されているか確認

#### 2. 制約が無視される

**原因**: `config_setting`と`ExecutionPlatformInfo`の`configuration`の不一致

**対処法**:

- `platforms/defs.bzl`で`ctx.attrs._configuration_*[ConfigurationInfo]`を正しく使用
- `constraint_setting`と`constraint_value`の関係を確認

## 実行例

```bash
# すべてのターゲットをビルド（各々の制約に応じて適切なexecutorが選択される）
buck2 build //...

# 特定のターゲットのみビルド
buck2 build //:hello_docker_nix  # Docker-Nix環境で実行
buck2 build //:hello_direct      # Direct環境で実行
```

## Buck2設定 (`.buckconfig`)

```ini
[build]
execution_platforms = root//platforms:platforms
```

この設定により、`platforms/BUCK`で定義された実行プラットフォームが使用されます。

## 参考資料

- [Buck2 Configurations](https://buck2.build/docs/rule_authors/configurations/)
- [Buck2 Configurations By Example](https://buck2.build/docs/rule_authors/configurations_by_example/)
- [Buck2 Prelude Platforms](https://github.com/facebook/buck2/blob/main/prelude/platforms/)

## 補足: compatible_with vs exec_compatible_with

- **`compatible_with`**: ターゲット自体がどのプラットフォームでビルド可能かを制約（非推奨の使用法）
- **`exec_compatible_with`**: ビルドツール（genruleのコマンド等）がどの実行環境で実行されるかを制約（推奨）

現在の実装では`exec_compatible_with`を使用してexecutorの選択を行っています。
