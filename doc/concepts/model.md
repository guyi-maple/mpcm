# 核心概念

## 迭代

迭代是本地任务归属、设计上下文和归档的范围。`iteration current` 保存默认选择；`--iteration` 可为单次任务或设计命令指定范围。每个任务在一个 Provider 命名空间内只能关联到一个本地迭代。

对于支持远端迭代的 Provider，可将本地迭代绑定到远端 ID。绑定本身不创建、不验证远端迭代；映射按 Provider 命名空间隔离且不可修改。详见[管理迭代和设计](../guides/iterations-and-design.md)。

## 设计与引用

设计包含一份总体说明和多个以 ID 标识的章节。`design put` 整体替换；`task refs` 替换任务的章节引用。`task context` 将任务、总体说明及引用的章节组合返回。设计正文和任务正文可能位于不同后端，更新它们不是一个事务。

## 任务和层级

任务有 ID、标题、描述、版本、统一状态和可选上级。创建时 `--parent` 指定同一迭代的已有任务；当前不支持修改上级。上级与子级有各自的状态和租约。一个任务完成后，CLI 会检查其上级的直接子任务；若都完成，尝试逐级领取并完成上级。

CLI 统一状态为 `todo`、`doing`、`done`；完成任务不可继续修改。YAML 允许 `todo → doing → done`。ONES 使用状态类别和可配置 ID 映射；实际允许的流转由 ONES 决定。详见[任务与层级](../guides/tasks-and-hierarchy.md)。

## Provider

- **Task Provider**：任务读写、状态、自检；内置 YAML 和 ONES，默认使用 YAML。
- **Coordination Provider**：任务租约、写入预留和恢复；内置 Git。
- **Storage Provider**：设计、引用、迭代、绑定和归档；内置文件实现。

Provider 之间通过接口协作，不共享跨后端事务。[系统架构](../architecture.md)说明边界。
