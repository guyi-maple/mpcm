# 系统架构

MPCM 将命令编排与后端实现分离。CLI 不需要知道任务存储的具体格式，但必须通过明确的 Provider 能力完成读取、协调和持久化。

```mermaid
flowchart LR
    User[开发者 / AI Agent] --> CLI[MPCM CLI]
    CLI --> Core[Core 服务与迭代编排]
    Core --> Task[Task Provider]
    Core --> Coord[Coordination Provider]
    Core --> Store[Storage Provider]
    Task --> YAML[YAML 文件]
    Task --> ONES[ONES MCP]
    Coord --> Git[共享 Git 仓库 refs]
    Store --> Files[文件存储]
```

## 职责

| 层 | 主要职责 | 不负责 |
| --- | --- | --- |
| CLI | 参数、输出、迭代锁、Provider 专属命令、任务上推 | 调用模型或保证外部客户端遵循锁 |
| Core | 统一任务协议、租约写入流程、迭代和归档编排 | 假设不同后端存在跨系统事务 |
| Task Provider | 任务、状态映射、版本、后端自检和可选迭代能力 | 保存 CLI 的设计章节引用 |
| Coordination Provider | 租约、写入预留、恢复 | 同步设计和任务文件 |
| Storage Provider | 设计、引用、迭代、绑定、归档 | 代替 Task Provider 修改任务 |

代码入口为 `cmd/mpcm`；主要契约位于 `internal/core`，实现分别位于 `internal/yamltask`、`internal/onestask`、`internal/gitcoordination` 和 `internal/filestorage`。具体扩展点见 [Provider 契约](development/provider-contracts.md)。

## 数据流

任务流转时，CLI 在迭代范围内协调操作；Core 核对租约并预留写入，Task Provider 使用版本和后端工作流执行变更，Core 再结束写入预留。结果未知时保留恢复状态。子任务完成后，CLI 基于完整直接子任务集合检查上级；符合条件时为上级单独领取租约并逐级上推。

ONES 中的需求不是 CLI 普通任务。设计驱动的顶层任务使用自动创建并保存的需求作为承载；现有需求驱动时可通过专属命令创建子任务，再 `task sync`。ONES 一级子任务全部完成后，Provider 尝试推进需求状态。[ONES 工作流](guides/ones-workflows.md)说明配置和部分失败。

归档采用持久化阶段，先冻结并准备快照，再调用任务 Provider 归档、清理活动设计与引用，重试可从已保存阶段继续。各阶段细节见[归档与恢复](guides/archive-and-recovery.md)。

## 一致性边界

Git ref CAS 能协调使用同一仓库的参与者，不能撤销已发出的后端请求。文件系统的共享和 ONES 外部写入各自独立；子任务集合检查与父任务或需求流转不是原子操作。请阅读[租约与协作](concepts/coordination.md)及[多机协作](guides/collaboration.md)。
