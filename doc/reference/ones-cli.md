# ONES 专属命令

命令位于 `mpcm provider task ones`，运行前需要连接 ONES Task Provider。各级帮助可在未连接时查看；加 `--formt-json` 可输出 JSON。

| 命令 | 作用 |
| --- | --- |
| `project search --name NAME` | 按名称关键词搜索项目 |
| `issue-type list [--project ID]` | 列出工作项类型并读取分页 |
| `iteration list [--project ID]` | 列出迭代，受 ONES 返回数量限制 |
| `iteration search --name NAME [--project ID]` | 按名称关键词搜索迭代 |
| `status list` / `status mappings` | 查看 ONES 状态和已配置的任务统一状态映射 |
| `requirement list --iteration ID` | 读取迭代需求标题和描述 |
| `requirement approve --iteration ID` | 逐条将迭代需求推进至配置的评审通过步骤 |
| `requirement reconcile --iteration ID --requirement ID` | 检查一级子任务并在全部完成时推进需求 |
| `task create --iteration ID --requirement ID --title TEXT` | 在指定迭代需求下创建子任务 |
| `workflow show` | 查看业务步骤、当前名称和规则 |
| `workflow set-status --step KEY --name NAME` | 设置业务步骤对应的项目状态名 |
| `workflow set-route --from NAME --to NAME [--via NAME ...]` | 设置按顺序执行的中间状态 |
| `info` | 查看当前 ONES Provider 基本配置 |

专属创建支持 `--description` 或 `--description-file`，两者互斥。创建、批量推进和 reconcile 要求远端迭代绑定活动本地迭代，并使用迭代锁。批量推进可能部分成功；reconcile 会检查，不会替使用者完成子任务。

`workflow set-status` 的步骤键为 `planning`、`design`、`approved`、`development`、`development_done`。规则、默认名称及示例见 [ONES 工作流指南](../guides/ones-workflows.md)。
