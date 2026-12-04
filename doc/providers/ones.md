# ONES Task Provider

ONES Provider 使用 MCP，将配置的“子任务”工作项适配为 CLI 任务；需求是外部父工作项。版本来自 ONES 的 `serverUpdateStamp`，任务统一状态通过类别和显式状态 ID 映射得到。读取详细信息、工作流查询及执行均依赖 ONES 权限和网络。

- [接入、状态映射与迭代绑定](../guides/ones-setup.md)
- [需求驱动、业务步骤与路径配置](../guides/ones-workflows.md)
- [ONES 专属命令](../reference/ones-cli.md)

当前 MCP 提供指定工作项当前状态的可执行流转，不提供按类型查询完整状态流转图。CLI 不推断未观察到的路径；自检会标记 `unverified`，执行前逐步核对工作流。查询有分页和数量上限，结果不完整时应中止并核对。

Token 从用户提供的本地文件读取；不可将凭证放在命令输出、Git 或文档中。ONES 外部并发写入不受本地 CLI 租约完全约束。
