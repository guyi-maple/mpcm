# ONES

连接 ONES Task Provider 时，`provider task connect ones` 要求项目选择器 `--project ID` 或 `--project-name NAME` 二选一，以及子任务类型选择器 `--issue-type ID` 或 `--issue-type-name 子任务` 二选一；还须提供仅所有者可访问的普通文件 `--token-file FILE`。可选 `--url URL` 和可重复的 `--status-map STATUS_ID=todo|doing|done`。状态映射在重连时整体替换；按项目实际状态配置，不要猜测。然后绑定已有远端迭代；参见 [迭代与配置](iterations.md)。`provider task ones` 下的 ID 是 ONES 远端 ID，普通任务和迭代命令使用本地 ID。各级 `--help` 提供完整参数。

连接后可用 `project search --name NAME`、`issue-type list [--project ID]`、`iteration list [--project ID]`、`iteration search --name NAME [--project ID]`、`status list`、`status mappings` 和 `info` 查看项目与配置。迭代列表和搜索最多返回 50 项，需求同步查询超过 1000 项会报错。用 `provider task check` 检查连接配置，用 `provider task ones check --requirement ID` 检查指定需求当前可执行的边。

用 `task create` 在绑定的本地迭代中创建需求，加 `--parent REQUIREMENT_ID` 可创建其直接子任务。复用远端需求时，先用 `provider task ones requirement list --iteration REMOTE_ID` 查看，再执行 `task sync --iteration LOCAL_ID` 刷新快照和关联。

用 `task transition` 流转需求。子任务完成后，MPCM 根据本地迭代快照检查同一需求下的直接子任务，并在全部完成时尝试推进父需求。自动推进失败时，核对实际状态后用 `task cascade CHILD_ID --actor OWNER` 重试。

`workflow show` 查看业务步骤和规则。`workflow set-status --step KEY --name NAME` 设置精确状态名称，KEY 为 `planning`、`design`、`approved`、`development`、`development_done`。`workflow set-route --from NAME --to NAME --via NAME` 配置路径，`--via` 可重复，省略时表示直接流转。子任务流转前用 `workflow transitions --task ID` 和 `status list` 核对可执行流转及目标状态。连接时用 `--status-map` 显式映射这些目标状态。若同一统一状态有多个候选，用 `workflow set-transition --state doing|done --id WORKFLOW_ID` 选择实际流转。这些设置保存在本地 Provider 配置。领取租约和变更任务状态分别执行。
