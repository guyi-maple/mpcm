# MPCM

**面向开发者和 AI Agent 的项目上下文与任务管理 CLI。**

MPCM 将迭代、设计文档、任务状态和协作租约连接起来，帮助人和 Agent 在共享上下文中拆解、领取、执行和交付任务。它支持从设计驱动任务，也支持接入现有 ONES 需求；MPCM 本身不调用模型。

[快速开始](doc/getting-started/quickstart.md) · [完整文档](doc/README.md) · [架构设计](doc/architecture.md) · [ONES 接入](doc/guides/ones-setup.md)

## 工作方式

```text
开发者 / AI Agent
       ↓
   MPCM CLI
       ↓
   统一任务与协作编排
       ├── Task Provider          YAML / ONES
       ├── Coordination Provider  Git 租约与写入协调
       └── Storage Provider       设计、迭代与归档文件
```

Provider 将任务后端、协调机制和上下文存储分开。多机协作需要访问同一个实际协调仓库和共享数据；外部系统直接写入不受 MPCM 租约保护。详见[系统架构](doc/architecture.md)。

## 已实现

- **设计与迭代**：管理迭代、总体设计和章节，将任务关联到相关上下文，完成后生成归档快照。
- **任务执行**：创建层级任务，使用 `todo → doing → done` 跟踪进度；同级任务完成后尝试逐级完成上级。
- **协作与恢复**：通过租约、版本和 fencing token 协调写入，并提供中断和结果未知时的恢复流程。
- **任务后端**：支持本地 YAML 和 ONES；ONES 支持需求驱动创建、迭代同步及可配置的需求状态和流转规则。
- **Agent 友好**：提供命令行帮助、Shell 补全、`--formt-json` 输出，以及项目自带的 [Agent skill](skills/mpcm/SKILL.md)。

## 后续方向

以下是拟探索的方向，具体范围和优先级尚未确定：

- 扩展更多任务平台和存储 Provider。
- 改进任务进度汇总、可视化和团队协作体验。
- 在后端接口支持的情况下，增强工作流发现和配置诊断。

## 安装与卸载

**macOS / Linux**：直接下载安装脚本；脚本需要 `curl` 和 Python 3，从 GitHub Releases 列表选择最新正式版，校验 SHA-256，并安装 CLI 和 Agent skill。

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/install.sh | sh
mpcm version
```

**Windows**：从 [GitHub Releases](https://github.com/guyi-maple/mpcm/releases) 下载对应架构的安装程序。也可以使用 Go 从源码构建：

```sh
go build -o mpcm ./cmd/mpcm
```

macOS / Linux 可直接下载并执行卸载脚本：

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/uninstall.sh | sh
```

Windows 使用系统应用卸载入口。卸载不会清理项目数据。安装要求和其他方式见[安装文档](doc/getting-started/installation.md)。

## 文档与贡献

从[本地快速开始](doc/getting-started/quickstart.md)运行完整示例，或查看[文档目录](doc/README.md)、[命令参考](doc/reference/cli.md)和[贡献指南](doc/development/contributing.md)。欢迎通过 Issue 或 Pull Request 提出问题和改进。

项目以 [LICENSE](LICENSE) 中的许可证发布。
