# ONES Task Provider

ONES Provider 通过 MCP 访问项目。ONES 的“需求”映射为 MPCM 的 `requirement`，“子任务”映射为 `subtask`；两者都是本地迭代任务，层级为需求 → 直接子任务。连接时指定 ONES 项目和“子任务”类型，Provider 在项目中识别“需求”类型。[连接 ONES](../guides/ones-setup.md)

| 能力 | 行为 |
| --- | --- |
| 迭代同步 | 绑定已有 ONES 迭代，用 `task sync` 导入需求和子任务并刷新本地快照 |
| 创建 | `task create` 创建需求；传入 `--parent REQUIREMENT_ID` 创建其直接子任务 |
| 完成需求 | CLI 根据本地快照中的直接子任务判断，符合条件时领取并流转父需求 |
| 适配工作流 | 子任务按状态 ID 配置统一状态映射；需求按业务步骤名称与路径配置。多候选子任务流转可在 Provider 中设置工作流 ID |
| 归档 | 检查 ONES 任务完成状态，保留远端工作项 |

读取任务时，需求的配置步骤与子任务状态类别或映射转换为 `todo / doing / done`。版本来自 `serverUpdateStamp`。MCP 只能查询具体工作项当前状态下可执行的流转；自检无法验证整个工作流图。

[连接和绑定迭代](../guides/ones-setup.md) · [ONES 工作流](../guides/ones-workflows.md) · [ONES 专属命令](../reference/ones-cli.md)
