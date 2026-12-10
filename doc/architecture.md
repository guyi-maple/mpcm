# 系统架构

MPCM 的使用链路是 **Skill → CLI → Provider**。Skill 提供执行指导，CLI 编排通用操作，Provider 将这些操作落实到具体后端。开发者也可以直接调用 CLI。

```mermaid
flowchart LR
    Agent[AI Agent] --> Skill[MPCM Skill]
    Skill -->|指导 Agent 调用| CLI[MPCM CLI]
    User[开发者] --> CLI
    CLI --> Core[Core 服务与迭代编排]
    Core --> Task[Task Provider]
    Core --> Coord[Coordination Provider]
    Core --> Store[Storage Provider]
    Task --> YAML[YAML 文件]
    Task --> ONES[ONES MCP]
    Task --> Jira[Jira Cloud API]
    Coord --> Git[Git 仓库 refs]
    Store --> Files[文件存储]
```

## 各层职责

| 层 | 职责 |
| --- | --- |
| Skill | Agent 加载[操作指导](../skills/mpcm/SKILL.md)，按任务读取参考资料，并在分析、拆解、执行及恢复时调用 CLI |
| CLI | 提供通用命令、参数校验、输出和 Provider 专属命令入口。CLI 和 Core 一起编排迭代锁、任务流转、上级自动完成和归档 |
| Task Provider | 读写任务、映射统一状态、提供版本和自检，并按后端能力支持迭代同步等操作 |
| Coordination Provider | 管理任务租约、迭代锁、写入预留和恢复 |
| Storage Provider | 保存迭代、任务快照与成员、远端绑定、设计与章节引用、归档快照与阶段 |

CLI 入口为 `cmd/mpcm`，Core 契约位于 `internal/core`。`internal/providerconfig` 直接读写 CLI 的项目配置文件，并据此组装各 Provider。连接处理器负责验证参数并返回设置，配置由 CLI 统一加锁、原子写入。各实现位于 `internal/yamltask`、`internal/onestask`、`internal/jiratask`、`internal/gitcoordination` 和 `internal/filestorage`。参见[配置位置](reference/configuration.md)和 [Provider 契约](development/provider-contracts.md)。

## 数据流

`task list`、`task get` 和 `task context` 从 File Storage 的本地迭代快照读取任务；`task sync` 从绑定的远端迭代读取需求与子任务，并刷新本地快照。新增任务先由 Task Provider 创建，再保存到本地。Provider 负责将后端类型、状态和工作流转换为统一模型；`providerconfig` 组装实现并分发专属命令。

任务流转时，CLI 在迭代范围内协调操作；Core 核对本地状态和租约并预留写入，先调用 Task Provider 执行远端变更，成功后保存本地快照，再结束写入预留。远端成功但本地保存失败时保留恢复状态，须核对后处理。子任务完成后，CLI 检查当前迭代本地快照中的直接子任务；全部完成时单独领取并推进父需求。该判断以本地数据为准，执行前应同步并确认可见范围。
归档采用持久化阶段，先冻结并准备快照，再调用任务 Provider 归档、清理活动设计与引用，重试可从已保存阶段继续。各阶段细节见[归档与恢复](guides/archive-and-recovery.md)。

## 一致性边界

Git ref CAS 能协调使用同一仓库的参与者，不能撤销已发出的后端请求。文件系统的共享和 ONES 外部写入各自独立；本地快照与远端数据不会自动同步，父需求判断只覆盖本地已保存的子任务。请阅读[租约与协作](concepts/coordination.md)及[多机协作](guides/collaboration.md)。
