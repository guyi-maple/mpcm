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
| Storage Provider | 保存迭代与成员、远端绑定、设计与章节引用、归档快照与阶段 |

CLI 入口为 `cmd/mpcm`，Core 契约位于 `internal/core`，`internal/providerconfig` 根据项目配置组装 Provider。各实现位于 `internal/yamltask`、`internal/onestask`、`internal/gitcoordination` 和 `internal/filestorage`。参见[支持的 Provider 与默认行为](README.md#支持的-provider-与默认行为)和 [Provider 契约](development/provider-contracts.md)。

## 数据流

任务流转时，CLI 在迭代范围内协调操作；Core 核对租约并预留写入，Task Provider 使用版本和后端工作流执行变更，Core 再结束写入预留。结果未知时保留恢复状态。子任务完成后，CLI 基于完整直接子任务集合检查上级；符合条件时为上级单独领取租约并逐级上推。

ONES 中的需求不是 CLI 普通任务。设计驱动的顶层任务使用自动创建并保存的需求作为承载；现有需求驱动时可通过专属命令创建子任务，再 `task sync`。ONES 一级子任务全部完成后，Provider 尝试推进需求状态。[ONES 工作流](guides/ones-workflows.md)说明配置和部分失败。

归档采用持久化阶段，先冻结并准备快照，再调用任务 Provider 归档、清理活动设计与引用，重试可从已保存阶段继续。各阶段细节见[归档与恢复](guides/archive-and-recovery.md)。

## 一致性边界

Git ref CAS 能协调使用同一仓库的参与者，不能撤销已发出的后端请求。文件系统的共享和 ONES 外部写入各自独立；子任务集合检查与父任务或需求流转不是原子操作。请阅读[租约与协作](concepts/coordination.md)及[多机协作](guides/collaboration.md)。
