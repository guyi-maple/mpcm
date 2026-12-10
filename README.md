# MPCM

MPCM 是面向开发者和 AI Agent 的项目上下文与任务管理 CLI。它把迭代设计、任务及其验收条件、任务状态和协作租约组织在同一套工作流程中，让 Agent 能找到实现所需的上下文，并把执行结果写回任务。

可以从设计出发拆出需求和子任务，也可以从已有的 ONES 需求或 Jira Cloud sprint 开始，同步任务后补充设计。开发者和 Agent 使用同一套命令。需求分析、代码实现和测试由开发者或 Agent 完成。

## 安装与卸载

### macOS / Linux

安装脚本支持 amd64 和 arm64。需安装 `curl`、Python 3，以及 `sha256sum` 或 `shasum`。脚本从 GitHub Releases 选择最新正式版，校验 SHA-256，然后安装 CLI 到 `~/.local/bin/mpcm`，并将 Agent Skill 安装到 `~/.agents/skills/mpcm`。运行前请确认 `~/.local/bin` 已加入 `PATH`。

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/install.sh | sh
mpcm version
```

运行卸载脚本会移除 CLI 和 Skill，保留项目的配置、任务、设计和归档数据。

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/uninstall.sh | sh
```

### 从源码构建

在仓库根目录运行以下命令。所需 Go 版本见 [go.mod](go.mod)。

```sh
go build -o mpcm ./cmd/mpcm
./mpcm version
```

源码方式下，按 Agent 的技能加载方式配置 [`skills/mpcm/`](skills/mpcm/SKILL.md)。卸载时，删除构建产物和手动复制的 Skill。默认的 Git 协调 Provider 需要本机安装 Git。[安装文档](doc/getting-started/installation.md)

## 整体架构

```mermaid
flowchart LR
    Agent[AI Agent] --> Skill[MPCM Skill]
    Skill -->|指导调用| CLI[MPCM CLI]
    Dev[开发者] --> CLI
    CLI --> Core[Core]
    Core --> Task[Task Provider]
    Core --> Coordination[Coordination Provider]
    Core --> Storage[Storage Provider]
```

- **Skill** 给 Agent 提供拆任务、领取任务、执行和恢复的操作指导。[MPCM Skill](skills/mpcm/SKILL.md)
- **CLI 与 Core** 编排迭代、设计、任务流转和归档。CLI 默认输出终端文本，加 `--formt-json` 可获取 JSON，也可用 `mpcm completion` 生成 Shell 补全脚本。[命令参考](doc/reference/cli.md)
- **Provider** 分别处理任务读写、租约与写入协调、迭代上下文存储。任务列表和详情读取本地快照，绑定远端迭代后可用 `task sync` 刷新。状态变更先写入 Task Provider，成功后更新本地快照。[系统架构](doc/architecture.md)

## 已实现功能与 Provider

| 功能 | 当前能力 |
| --- | --- |
| 迭代与设计 | 创建、选择迭代，绑定已有的 ONES 迭代或 Jira Scrum sprint，保存总体设计和章节 |
| 任务与上下文 | 创建需求和直接子任务，查询任务树，把任务关联到设计章节，通过 `task context` 获取任务和相关设计 |
| 执行与协作 | 领取、续租和释放租约，按任务版本推进 `todo → doing → done`。直接子任务完成后，CLI 根据本地快照检查并尝试完成父需求 |
| 归档与恢复 | 对使用 YAML 或 ONES 的迭代执行归档检查、保存快照，并在中断后按记录的阶段恢复。[归档与恢复](doc/guides/archive-and-recovery.md) |

### 支持的 Provider 与默认行为

| 类型 | Provider | 能力与默认行为 |
| --- | --- | --- |
| 任务 | [YAML](doc/providers/yaml.md) | 默认任务后端，将任务保存在当前目录的 `.mpcm/tasks.yaml`。支持本地任务、父子关系和归档历史 |
| 任务 | [ONES](doc/providers/ones.md) | 通过 ONES MCP 同步迭代中的需求和子任务，支持创建任务及配置工作流和状态映射 |
| 任务 | [Jira Cloud](doc/providers/jira.md) | 绑定 Scrum sprint，同步 Story、Task 和子任务，支持创建任务与配置状态流转 |
| 协调 | [Git](doc/providers/git-and-file.md#git-coordination) | 默认发现当前 Git 仓库，通过专用 refs 管理租约和写入协调。访问同一实际仓库的执行者可以共享协调状态 |
| 存储 | [File](doc/providers/git-and-file.md#file-storage) | 默认使用当前目录的 `.mpcm-local/`。保存迭代、任务快照、设计、章节引用和归档状态 |

在 Git 仓库中可直接使用默认的 YAML、Git 和 File 组合。[配置与数据位置](doc/reference/configuration.md)

## 在 Agent 中使用

在项目仓库中打开已加载 MPCM Skill 的 Agent，直接用一句话交代要做的事。

| 场景 | 可以直接对 Agent 说 |
| --- | --- |
| 从设计文档开始 | 使用《接口设计.md》规划任务列表，并将任务列表同步到 MPCM。 |
| 从已有工作流开始 | 使用 MPCM 读取任务列表并同步。 |
| 领取一项任务 | 使用 MPCM 领取任务并进行开发。 |
| 按名称领取指定任务 | 使用 MPCM 领取「实现健康检查」任务进行开发。 |

Agent 会根据当前迭代和任务列表查找所需的 ID。连接 ONES 或 Jira Cloud 并绑定迭代后，读取并同步会先刷新远端任务，再展示本地列表。使用本地 YAML 时直接读取本地列表。[Agent 使用指南](doc/guides/ai-agents.md) · [本地快速开始](doc/getting-started/quickstart.md)

## 文档与贡献

[文档目录](doc/README.md) · [贡献指南](doc/development/contributing.md) · [许可证](LICENSE)
