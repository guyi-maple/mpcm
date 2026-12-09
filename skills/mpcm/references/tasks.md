# 任务与设计工作流

设计驱动时先 `mpcm design get`，再用 `mpcm task hierarchy-limit --formt-json` 查询层级能力：顶层为第 1 层，`known=false` 为未知，`known=true,maxDepth=0` 为无限制；未知时不要假定可无限嵌套。拆分可验收的任务，使用 `task create --title TEXT --description-file FILE` 创建，并在租约下关联章节。从任务整理设计时先 `task list`，逐项 `task get ID` 读取描述，形成总体及章节后用 `design put` 保存，再关联对应章节。创建和关联不是事务，失败时先核对已有结果。

`task create` 也支持 `--description` 或 `--parent ID`；描述选项互斥，上级须是同一迭代的本地任务。用 `task list`、`get ID`、`children ID`、`tree [ID]` 和 `context ID` 查看任务、层级及关联设计。`task sync` 从绑定的 ONES 迭代导入配置的任务类型，新增迭代成员且不删除已有成员；需要协调 Provider 和迭代绑定。

执行任务：

1. `task lease claim ID --owner OWNER --ttl 5m --formt-json`，安全保存返回的 credential 和 fence；成功后才开始工作。必要时用 `task lease renew ID --owner OWNER --credential CREDENTIAL --fence FENCE --ttl 5m` 续租；领取和续租默认 TTL 为 1 分钟。
2. `task get ID --formt-json` 获取最新版本。使用 `task transition ID --actor OWNER --from todo --to doing --version VERSION --credential CREDENTIAL --fence FENCE` 流转。YAML 状态为 `todo → doing → done`。
3. 用 `task context ID` 获取上下文，完成实现和验证后再次读取最新版本，再从 `doing` 流转至 `done`。使用 `task lease release ID --owner OWNER --credential CREDENTIAL --fence FENCE` 释放自己的租约。

`task refs ID --version VERSION --credential CREDENTIAL --fence FENCE --ref SECTION` 整体替换章节引用；`--ref` 可重复，不提供则清空。版本来自最新任务，凭证和 fence 来自有效租约。

完成任务后 CLI 会检查直接子任务并尝试逐级完成上级；上推失败不代表原任务未完成。核对后可用 `task cascade ID --actor OWNER` 重试。ONES 有多个候选流转时需要选择 `--ones-workflow`，上级可用 `--parent-ones-workflow`。冲突、结果未知或返回 recovery 凭证时，参见 [归档与恢复](recovery.md)。

Jira 流转有多个同类目标状态时，用 `provider task jira workflow transitions --task ID` 查询状态 ID，并用 `provider task jira workflow set-status --state doing --id ID` 配置。请依据项目工作流选择，不要猜测。
