# Copyright (c) Meta Platforms, Inc. and affiliates.
#
# This source code is dual-licensed under either the MIT license found in the
# LICENSE-MIT file in the root directory of this source tree or the Apache
# License, Version 2.0 found in the LICENSE-APACHE file in the root directory
# of this source tree. You may select, at your option, one of the
# above-listed licenses.

def _platforms(ctx: AnalysisContext) -> list[Provider]:
    # ref: buck2/tests/core/build/test_uncategorized_data/anon_exec_deps/rules/rules.bzl
    #
    # We need to introduce a constraint to ensure our different execution
    # platforms are distinct. This is because exec_compatible_with selects a
    # ConfigurationInfo (which provides a config), not a ExecutionPlatformInfo
    # (instead it matches on it).
    #configuration_docker_nix = ConfigurationInfo(
    #    constraints = {
    #        ctx.attrs.configuration_docker_nix.label.raw_target(): ConstraintValueInfo(
    #            setting = ctx.attrs.configuration_docker_nix[ConstraintSettingInfo],
    #            label = ctx.label.raw_target(),
    #        ),
    #    },
    #    values = {},
    #)
    configuration_docker_nix = ctx.attrs._configuration_docker_nix[ConfigurationInfo]

    platform_docker_nix = ExecutionPlatformInfo(
        label = ctx.label.raw_target(),
        configuration = configuration_docker_nix,
        executor_config = CommandExecutorConfig(
            local_enabled = False,
            remote_enabled = True,
            use_limited_hybrid = False,
            # Configure execution strategy and platform properties
            remote_execution_properties = {
                "execution-strategy": "docker-nix",
                "OSFamily": "linux",
                "container-image": "docker://nativelink-toolchain-buck2:latest",
            },
            remote_execution_use_case = "buck2-default",
            remote_output_paths = "output_paths",
        ),
    )

    configuration_direct = ctx.attrs._configuration_direct[ConfigurationInfo]

    platform_direct = ExecutionPlatformInfo(
        label = ctx.label.raw_target(),
        configuration = configuration_direct,
        executor_config = CommandExecutorConfig(
            local_enabled = True,
            remote_enabled = True,
            use_limited_hybrid = False,
            # Configure for direct execution on the server host
            remote_execution_properties = {
                "execution-strategy": "direct",
                "OSFamily": "darwin", # or "linux" depending on your server OS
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
