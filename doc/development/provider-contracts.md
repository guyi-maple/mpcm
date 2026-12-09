# Provider 契约

接口定义以 `internal/core` 为准，以下是扩展时的设计概览。Provider 在 `internal/providerconfig` 注册连接和专属命令，通过配置解析为 Core 服务。

## Task Provider

基础接口包括 `SelfCheck`、`List`、`Get`、`Create`、`UpdateStatus`、`Hierarchy`。`Hierarchy` 报告最大层级：顶层任务为第 1 层，`known=true,maxDepth=0` 表示无限制，`known=false` 表示未知；Agent 拆分任务前可运行 `mpcm task hierarchy-limit --formt-json`。任务必须暴露统一状态 `todo / doing / done` 和版本；完成任务的判定应与状态映射一致。`SelfCheck` 区分发现的问题和无法验证的事项，不能把未知当成通过。

任务类型和状态使用 Core 的统一类型：顶层 `requirement` 和直接 `subtask`，以及 `todo / doing / done`。Provider 内部负责后端类型、状态和工作流转换；通用 CLI 不传递后端状态 ID 或工作流 ID。Provider 专属命令及配置由对应实现提供，通过注册层分发。

实现可按能力支持远端迭代任务创建、同步和归档。同步应返回所选范围内可见且完整的需求和子任务，拒绝不完整分页。CLI 基于本地快照检查子任务并推进需求，不调用 Provider 的上级完成检查；外部变更不会自动反映在快照中。
更新失败时应区分**确认未应用**和**结果未知**。只有能保证未发生写入时才能使用 `core.NotApplied`；否则应保留协调恢复状态。远端工作流可能需要多个步骤，必须报告已完成的步骤并避免盲目重试。

## Coordination Provider

协调接口包含租约获取、续期、释放、写入预留和恢复。`credential`、generation/fence 与会话状态用于拒绝过期或竞争写入。实现必须考虑请求超时后结果未知、并发写入以及进程中断；不能依靠过期自动释放有未知写入的租约。

## Storage Provider

基础存储提供设计与引用；迭代、任务快照及成员、绑定、归档和阶段等由扩展接口提供。状态写入在 Provider 成功后保存本地；本地保存失败时保留恢复状态。迭代归档是可恢复的多阶段流程；保存快照与阶段推进应保持其幂等语义。任务引用按 Provider 命名空间隔离。

新增 CLI 或 Provider 命令还须维护帮助、补全、终端文本与 `--formt-json` 输出，并测试实际行为。更多约束见仓库根目录 [`AGENT.md`](../../AGENT.md)。
