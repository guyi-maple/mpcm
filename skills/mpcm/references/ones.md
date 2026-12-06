# ONES

连接 ONES Task Provider 时，`provider task connect ones` 要求项目选择器 `--project ID` 或 `--project-name NAME` 二选一，以及子任务类型选择器 `--issue-type ID` 或 `--issue-type-name 子任务` 二选一；还须提供仅所有者可访问的普通文件 `--token-file FILE`。可选 `--url URL` 和可重复的 `--status-map STATUS_ID=todo|doing|done`。状态映射在重连时整体替换；按项目实际状态配置，不要猜测。然后绑定已有远端迭代；参见 [迭代与配置](iterations.md)。`provider task ones` 下的 ID 是 ONES 远端 ID，普通任务和迭代命令使用本地 ID。各级 `--help` 提供完整参数。

发现项目和配置（连接后）：`project search --name NAME`、`issue-type list [--project ID]`、`iteration list [--project ID]`、`iteration search --name NAME [--project ID]`、`status list`、`status mappings`、`info`。迭代列表和搜索最多返回 50 项；需求同步查询超过 1000 项会报错。`provider task check` 可检查配置，`--requirement ID` 可检查指定需求当前可执行的边；未验证的部分不能视为已通过。

已有设计时，普通 `task create` 的顶层任务会自动创建或复用承载需求。需求驱动时先用 `provider task ones requirement list --iteration REMOTE_ID` 读取需求并整理设计，然后对每项执行 `provider task ones task create --iteration REMOTE_ID --requirement REQUIREMENT_ID --title TEXT --description-file FILE`，最后对绑定的活动本地迭代执行 `task sync`。专属创建要求需求属于该项目和迭代，并尝试推进需求至设计步骤；同步只新增关联。

`requirement approve --iteration REMOTE_ID` 批量推进需求至评审通过，可能部分成功。`requirement reconcile --iteration REMOTE_ID --requirement ID` 检查直接子任务并在全部完成时推进需求，不会替用户完成子任务。两者及专属创建使用迭代锁，要求远端迭代绑定活动本地迭代。

`workflow show` 查看业务步骤和规则；`workflow set-status --step KEY --name NAME` 设置精确状态名称，KEY 为 `planning`、`design`、`approved`、`development`、`development_done`；`workflow set-route --from NAME --to NAME --via NAME` 配置路径，`--via` 可重复，不提供表示直接流转。配置是本地 Provider 配置，与任务统一状态 ID 映射不同。根据实际项目状态选择，不猜测多个候选流转。领取子任务要求需求处于 approved 或 development，领取后的需求推进可能失败并返回租约凭证；核对实际状态并安全保存凭证。
