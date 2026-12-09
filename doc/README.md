# MPCM 文档

## Skill → CLI → Provider

- **Skill** 指导 Agent 读取项目上下文、拆解和领取任务、处理失败。[Agent 使用指南](guides/ai-agents.md)
- **CLI** 是开发者和 Agent 共用的入口，编排迭代、设计、任务流转和归档。[系统架构](architecture.md)
- **Provider** 分别实现任务数据、协作协调和上下文存储，可以独立配置。[配置与数据](reference/configuration.md)

## 支持的 Provider 与默认行为

| 类型 | 支持的实现 | 未配置时 |
| --- | --- | --- |
| Task | [YAML](providers/yaml.md)、[ONES](providers/ones.md)、[Jira Cloud](providers/jira.md) | 默认使用 YAML，任务文件为配置文件旁的 `tasks.yaml`，通常是 `.mpcm/tasks.yaml` |
| Coordination | [Git](providers/git-and-file.md#git-coordination) | 从当前目录发现 Git 仓库。发现失败时，依赖协调的操作须先连接有效仓库 |
| Storage | [File](providers/git-and-file.md#file-storage) | 使用 Provider 配置文件所在目录。配置文件默认为 `.mpcm/providers.yaml` |

## Provider 特殊能力

- [YAML](providers/yaml.md)支持本地任务文件、两级任务和保留历史的归档。
- [ONES](providers/ones.md)支持远端迭代同步、需求驱动建任务和需求状态流转。[接入 ONES](guides/ones-setup.md) · [ONES 工作流](guides/ones-workflows.md) · [ONES 专属命令](reference/ones-cli.md)
- [Jira Cloud](providers/jira.md)支持 Scrum sprint 绑定、任务同步、创建和状态流转。
- [Git](providers/git-and-file.md#git-coordination)将协调记录放在 Git refs 中。[本地与多机协作](guides/collaboration.md)
- [File](providers/git-and-file.md#file-storage)保存迭代任务快照、设计、引用及可恢复的归档状态。[归档与恢复](guides/archive-and-recovery.md)

## 开始使用

- [项目概览](getting-started/overview.md)：解决的问题、适用场景和边界。
- [安装](getting-started/installation.md)：发布包、源码构建与卸载。
- [本地快速开始](getting-started/quickstart.md)：用独立临时目录走通设计、任务和归档。

## 理解设计

- [核心概念](concepts/model.md)：迭代、设计、任务、状态及 Provider。
- [租约与协作](concepts/coordination.md)：写入保护、fencing token 和协作范围。

## 使用指南

- [管理迭代和设计](guides/iterations-and-design.md)
- [执行任务与自动完成上级](guides/tasks-and-hierarchy.md)

## 参考与开发

- [命令参考](reference/cli.md) 和 [ONES 专属命令](reference/ones-cli.md)
- [配置、数据与安全](reference/configuration.md)
- [故障排查](reference/troubleshooting.md)
- [Provider 契约](development/provider-contracts.md)
- [构建、测试与贡献](development/contributing.md)

以上页面面向当前源码版本。命令的完整参数以 `mpcm <command> --help` 为准。
