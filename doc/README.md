# MPCM 文档

MPCM 是一个面向开发者和 AI Agent 的设计与任务管理 CLI。它将迭代、设计章节、任务状态和协作租约连接起来；任务可以保存在本地 YAML，也可以接入 ONES。CLI 不调用模型，需求分析和任务拆解由人或 Agent 完成。

## 开始使用

- [项目概览](getting-started/overview.md)：解决的问题、适用场景和边界。
- [安装](getting-started/installation.md)：发布包、源码构建与卸载。
- [本地快速开始](getting-started/quickstart.md)：用独立临时目录走通设计、任务和归档。

## 理解设计

- [核心概念](concepts/model.md)：迭代、设计、任务、状态及 Provider。
- [租约与协作](concepts/coordination.md)：写入保护、fencing token 和协作范围。
- [系统架构](architecture.md)：模块、数据流与一致性边界。

## 使用指南

- [管理迭代和设计](guides/iterations-and-design.md)
- [执行任务与自动完成上级](guides/tasks-and-hierarchy.md)
- [归档与恢复](guides/archive-and-recovery.md)
- [让 AI Agent 使用 MPCM](guides/ai-agents.md)
- [接入 ONES](guides/ones-setup.md)
- [ONES 需求驱动与工作流](guides/ones-workflows.md)
- [本地与多机协作](guides/collaboration.md)

## Provider

- [YAML 任务 Provider](providers/yaml.md)
- [ONES 任务 Provider](providers/ones.md)
- [Git 协调与文件存储](providers/git-and-file.md)

## 参考与开发

- [命令参考](reference/cli.md) 和 [ONES 专属命令](reference/ones-cli.md)
- [配置、数据与安全](reference/configuration.md)
- [故障排查](reference/troubleshooting.md)
- [Provider 契约](development/provider-contracts.md)
- [构建、测试与贡献](development/contributing.md)

以上页面面向当前源码版本。命令的完整参数以 `mpcm <command> --help` 为准；所有链接均为仓库内相对路径，适合后续整理为站点导航。
