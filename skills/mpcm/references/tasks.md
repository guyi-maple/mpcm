# 任务与设计工作流

## 从设计文档规划并写入任务

先读用户指定的文档。若用户指的是迭代中已保存的设计，用 `design get` 读取。按[迭代与配置](iterations.md)定位目标，读取已有任务；目标已绑定远端迭代时，先同步以核对远端已有任务。用 `task hierarchy-limit --formt-json` 确认层级能力。顶层为第 1 层，`known=false` 为未知，`known=true,maxDepth=0` 为无限制。

拆分可独立验收的任务，在描述中写明范围、依赖和验收条件。与已有任务核对后使用 `task create --title TEXT --description-file FILE` 写入缺少的工作。也可用 `--description` 写短描述，或用 `--parent ID` 在同一迭代的已有需求下创建子任务。需要关联设计时，先检查已保存的设计，保留既有章节和章节 ID，再保存所需内容并在租约下关联。创建和关联发生在两次操作中，中断后先核对已有结果。完成后汇报创建和复用的任务。

从任务整理设计时，先用 `task list` 和 `task get ID` 读取任务及描述，再用 `design put` 保存总体说明和章节。

## 同步与查找任务

按[迭代与配置](iterations.md)定位本地迭代，并从同一配置文件的 `task.name` 判断任务后端，缺省为 YAML。ONES 和 Jira Cloud 使用 `iteration binding ID` 确认绑定，使用 `task sync --iteration ID` 刷新后再用 `task list --iteration ID --formt-json` 读取列表。同步更新本地快照并保留已有成员。缺少绑定时，说明缺少的配置；同步失败时，把读到的列表标为本地快照，报告失败。YAML 直接用 `task list`。列出任务标题和状态供用户查看。

`task get ID`、`task children ID`、`task tree [ID]` 和 `task context ID` 可查看详情、层级与关联设计。

## 选择和执行任务

按[迭代与配置](iterations.md)定位迭代，再从任务列表中查找候选。已绑定远端迭代且本地列表需要更新时，先按上节同步。

- **领取一项任务**：在选定迭代中选择一项可独立开发的 `todo` 任务，优先选择没有未完成依赖的子任务。用 `task lease get ID --formt-json` 查看租约，选择可领取的任务。领取发生明确的租约冲突时，可以检查下一项候选。结果未知时先核对该任务的租约和状态。
- **领取指定任务**：根据 `task list --formt-json` 的标题匹配，优先唯一的完整标题，其次唯一且明确的部分匹配。使用返回的 ID。用户明确给出 ID 时可直接查它。无匹配时报告结果，有多个匹配时列出候选标题请用户选择。指定任务已完成、被占用或有未完成依赖时，说明原因。

执行任务时，使用选定迭代和同一个 OWNER。

1. 用 `task context ID` 获取任务、验收条件和关联设计。运行 `task lease claim ID --owner OWNER --ttl 5m --formt-json`，安全保存返回的 credential 和 fence，成功后才开始开发。必要时用 `task lease renew ID --owner OWNER --credential CREDENTIAL --fence FENCE --ttl 5m` 在到期前续租。
2. `task get ID --formt-json` 获取最新状态和版本。待办任务使用 `task transition ID --actor OWNER --from todo --to doing --version VERSION --credential CREDENTIAL --fence FENCE` 流转。
3. 完成实现和验证后，再次读取最新版本，从 `doing` 流转至 `done`。验证未通过且本次开发结束时，保留 `doing` 状态并说明原因。结束时用 `task lease release ID --owner OWNER --credential CREDENTIAL --fence FENCE` 释放自己的租约，汇报任务、改动和验证结果。

`task refs ID --version VERSION --credential CREDENTIAL --fence FENCE --ref SECTION` 整体替换章节引用；`--ref` 可重复，不提供则清空。版本来自最新任务，凭证和 fence 来自有效租约。

完成任务后 CLI 会检查直接子任务并尝试逐级完成上级；上推失败不代表原任务未完成。核对后可用 `task cascade ID --actor OWNER` 重试。ONES 有多个候选流转时需要选择 `--ones-workflow`，上级可用 `--parent-ones-workflow`。冲突、结果未知或返回 recovery 凭证时，参见 [归档与恢复](recovery.md)。

Jira 流转有多个同类目标状态时，用 `provider task jira workflow transitions --task ID` 查询状态 ID，并用 `provider task jira workflow set-status --state doing --id ID` 配置。请依据项目工作流选择，不要猜测。
