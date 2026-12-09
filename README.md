# MPCM

**面向开发者和 AI Agent 的项目上下文与任务管理工具。**

MPCM 将设计、迭代、任务和协作租约放进同一工作流程，支持从设计拆分任务，也支持从已有 ONES 需求开始。

[快速开始](doc/getting-started/quickstart.md) · [完整文档](doc/README.md) · [系统架构](doc/architecture.md) · [ONES 接入](doc/guides/ones-setup.md) · [Jira Cloud 接入](doc/providers/jira.md)

## Skill → CLI → Provider

1. **Skill 指导 Agent 执行。** [MPCM Skill](skills/mpcm/SKILL.md) 告诉 Agent 如何读取设计、拆分任务、领取租约和处理失败。
2. **CLI 提供统一入口。** 开发者和 Agent 都可以直接运行 `mpcm`。CLI 负责设计、迭代、任务流转和归档的编排，提供 Shell 补全和 `--formt-json` 输出。需求分析、实现和验证由开发者或 Agent 完成。
3. **Provider 实现后端能力。** CLI 分别使用任务、协调和存储三类 Provider 读写数据。切换任务后端时，通用命令仍使用同一套迭代、任务和租约模型。

## 支持的 Provider 与默认行为

| 类型 | 当前实现 | 未配置时 |
| --- | --- | --- |
| 任务 `task` | [YAML](doc/providers/yaml.md)、[ONES](doc/providers/ones.md)、[Jira Cloud](doc/providers/jira.md) | 默认使用 YAML，任务文件位于 Provider 配置文件旁，通常是 `.mpcm/tasks.yaml` |
| 协调 `coordination` | [Git](doc/providers/git-and-file.md#git-coordination) | 自动发现当前 Git 仓库。仓库发现失败时，需要协调的操作须先连接有效仓库 |
| 存储 `storage` | [File](doc/providers/git-and-file.md#file-storage) | 使用 Provider 配置文件所在目录，通常是当前目录下的 `.mpcm/` |

任务模型为“需求 → 子任务”两层；CLI 从本地快照读取任务，状态变更先写入 Task Provider，成功后更新本地。远端变更需要通过 `task sync` 刷新。详见[任务与层级](doc/guides/tasks-and-hierarchy.md)。

在 Git 仓库中可直接使用本地模式。要更换 YAML 文件，可运行 `mpcm provider task connect yaml --path /path/to/tasks.yaml`。[配置与数据位置](doc/reference/configuration.md)

## Provider 特殊能力

| Provider | 特有能力 |
| --- | --- |
| [YAML](doc/providers/yaml.md) | 把任务和父子关系保存在本地 YAML 文件中，归档后保留任务历史 |
| [ONES](doc/providers/ones.md) | 将 ONES 需求和子任务同步到本地迭代，通过配置的工作流流转状态 |
| [Jira Cloud](doc/providers/jira.md) | 绑定 Scrum sprint，同步 Story、Task 和子任务，并配置状态流转 |
| [Git](doc/providers/git-and-file.md#git-coordination) | 通过专用 Git refs 协调租约和写入，多执行者可访问同一实际仓库共享协调状态 |
| [File](doc/providers/git-and-file.md#file-storage) | 保存迭代任务快照、设计、任务引用和归档快照，持久化归档阶段以支持重试 |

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

也可以使用 Go 从源码构建：

```sh
go build -o mpcm ./cmd/mpcm
```

macOS / Linux 可直接下载并执行卸载脚本：

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/uninstall.sh | sh
```

卸载不会清理项目数据。安装要求和其他方式见[安装文档](doc/getting-started/installation.md)。

## 文档与贡献

从[本地快速开始](doc/getting-started/quickstart.md)运行完整示例，或查看[文档目录](doc/README.md)、[命令参考](doc/reference/cli.md)和[贡献指南](doc/development/contributing.md)。欢迎通过 Issue 或 Pull Request 提出问题和改进。

项目以 [LICENSE](LICENSE) 中的许可证发布。
