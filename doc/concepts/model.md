# 核心概念

## 迭代

迭代是本地任务归属、设计上下文和归档的范围。`iteration current` 保存默认选择；`--iteration` 可为单次任务或设计命令指定范围。每个任务在一个 Provider 命名空间内只能关联到一个本地迭代。

对于支持远端迭代的 Provider，可将本地迭代绑定到远端 ID。绑定本身不创建、不验证远端迭代；映射按 Provider 命名空间隔离且不可修改。详见[管理迭代和设计](../guides/iterations-and-design.md)。

## 设计与引用

设计包含一份总体说明和多个以 ID 标识的章节。`design put` 整体替换；`task refs` 替换任务的章节引用。`task context` 将任务、总体说明及引用的章节组合返回。设计正文和任务正文可能位于不同后端，更新它们不是一个事务。

## 任务和层级

任务类型只有 `requirement`（需求）和 `subtask`（子任务）。不带 `--parent` 创建需求；带 `--parent REQUIREMENT_ID` 创建其直接子任务，父需求必须属于当前迭代。子任务不能再有子任务，也不能修改上级。需求和子任务各有状态、版本及租约。

CLI 统一状态为 `todo`、`doing`、`done`；完成任务不可继续修改。Provider 负责转换后端类型和状态。子任务完成后，CLI 检查本地快照中同一需求的直接子任务；全部完成时尝试领取并完成需求。`task hierarchy-limit` 显示所选 Provider 的层级能力。详见[任务与层级](../guides/tasks-and-hierarchy.md)。

任务创建或同步后保存在本地；`task list`、`task get` 读取本地快照，不会自动发现远端变化。远端变更需执行 `task sync` 刷新；按本地数据判断完成前，要确认同步和可见范围完整。
## Provider

- **Task Provider**：任务读写、状态、自检；内置 YAML、ONES 和 Jira Cloud，默认使用 YAML。
- **Coordination Provider**：任务租约、写入预留和恢复；内置 Git。
- **Storage Provider**：设计、引用、迭代、绑定和归档；内置文件实现。

Provider 之间通过接口协作，不共享跨后端事务。[系统架构](../architecture.md)说明边界。
