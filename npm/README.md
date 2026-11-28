# @volcengine/cli

Volcengine CLI (`ve`) is the unified command-line entry point for Volcengine, for developers, automation scripts and AI agents: generic OpenAPI calls, credential and profile management, SSO/Console Login, Proxy-CLI, Skills and MCP.

火山引擎 CLI（`ve`）是火山引擎的统一命令行入口，面向开发者、自动化脚本与 AI Agent，提供通用 OpenAPI 调用、凭证与 profile 管理、SSO/Console Login、Proxy-CLI、Skill 与 MCP 能力。

- Source code and full documentation: <https://github.com/volcengine/volcengine-cli>
- Docs / 文档: [Getting Started](https://github.com/volcengine/volcengine-cli/blob/master/docs/1-GettingStarted.md) | [入门](https://github.com/volcengine/volcengine-cli/blob/master/docs/1-GettingStarted-zh.md)

## Install / 安装

```shell
npm install -g @volcengine/cli
ve version
```

This package provides the `ve` command. During installation it downloads the prebuilt `ve` binary for your platform and verifies it against the published SHA256 checksums. It also installs the core Volcengine Skills; a Skill installation failure does not fail the CLI installation, and `VOLCENGINE_CLI_SKIP_SKILLS=1` skips it.

本包提供 `ve` 命令。安装时会下载当前平台的预编译 `ve` 并按发布的 SHA256 校验；同时安装火山引擎核心 Skill，Skill 安装失败不影响 CLI 安装，设置 `VOLCENGINE_CLI_SKIP_SKILLS=1` 可跳过。

Prebuilt release archives and source builds are documented in the [repository README](https://github.com/volcengine/volcengine-cli#readme).

## Quick start / 快速上手

```shell
ve configure set --profile default --region cn-beijing --access-key AK --secret-key SK
ve sts GetCallerIdentity
```

Or use environment variables / 也可以使用环境变量：

```shell
export VOLCENGINE_ACCESS_KEY=AK
export VOLCENGINE_SECRET_KEY=SK
export VOLCENGINE_REGION=cn-beijing
ve sts GetCallerIdentity
```

Upgrade / 升级：`ve upgrade`

## Documentation / 文档

| Topic | English | 中文 |
| --- | --- | --- |
| Getting started | [1-GettingStarted](https://github.com/volcengine/volcengine-cli/blob/master/docs/1-GettingStarted.md) | [入门](https://github.com/volcengine/volcengine-cli/blob/master/docs/1-GettingStarted-zh.md) |
| Authentication | [2-Authentication](https://github.com/volcengine/volcengine-cli/blob/master/docs/2-Authentication.md) | [认证与登录](https://github.com/volcengine/volcengine-cli/blob/master/docs/2-Authentication-zh.md) |
| Configuration | [3-Configuration](https://github.com/volcengine/volcengine-cli/blob/master/docs/3-Configuration.md) | [配置管理](https://github.com/volcengine/volcengine-cli/blob/master/docs/3-Configuration-zh.md) |
| Usage | [4-Usage](https://github.com/volcengine/volcengine-cli/blob/master/docs/4-Usage.md) | [使用指南](https://github.com/volcengine/volcengine-cli/blob/master/docs/4-Usage-zh.md) |
| Advanced usage | [5-Advanced](https://github.com/volcengine/volcengine-cli/blob/master/docs/5-Advanced.md) | [高级用法](https://github.com/volcengine/volcengine-cli/blob/master/docs/5-Advanced-zh.md) |
| MCP server | [6-MCP](https://github.com/volcengine/volcengine-cli/blob/master/docs/6-MCP.md) | [MCP 服务](https://github.com/volcengine/volcengine-cli/blob/master/docs/6-MCP-zh.md) |
| Proxy-CLI | [7-ProxyCLI](https://github.com/volcengine/volcengine-cli/blob/master/docs/7-ProxyCLI.md) | [Proxy-CLI](https://github.com/volcengine/volcengine-cli/blob/master/docs/7-ProxyCLI-zh.md) |

## License

Apache-2.0
