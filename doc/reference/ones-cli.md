# ONES 专属命令

命令位于 `mpcm provider task ones`。帮助可在未连接时查看；执行查询和设置需要连接 ONES。加 `--formt-json` 输出 JSON。

| 命令 | 作用 |
| --- | --- |
| `project search --name NAME` | 按名称关键词搜索项目 |
| `issue-type list [--project ID]` | 列出项目工作项类型 |
| `iteration list [--project ID]` / `iteration search --name NAME` | 列出或搜索远端迭代 |
| `status list` / `status mappings` | 查看项目状态及已配置的子任务统一状态映射 |
| `requirement list --iteration ID` | 读取远端迭代中的需求 |
| `check --requirement ID` | 检查指定需求当前可执行的工作流边 |
| `workflow show` | 查看需求业务步骤、路径和子任务流转配置 |
| `workflow transitions --task ID` | 查询工作项当前可执行的工作流 |
| `workflow set-status --step KEY --name NAME` | 设置需求业务步骤对应的状态名称 |
| `workflow set-route --from NAME --to NAME [--via NAME ...]` | 设置需求状态间的中间路径 |
| `workflow set-transition --state doing\|done --id ID` | 指定子任务统一目标状态使用的工作流 ID |
| `info` | 查看当前 ONES Provider 基本配置 |

需求和子任务的创建、流转和父需求重试使用通用 `task create`、`task transition`、`task cascade`。配置示例及恢复步骤见 [ONES 工作流指南](../guides/ones-workflows.md)。
