# 让 AI Agent 使用 MPCM

MPCM 提供结构化上下文和受协调的任务写入，本身不调用模型。仓库提供 [`skills/mpcm/SKILL.md`](../../skills/mpcm/SKILL.md)，包含从设计拆分任务、从任务整理设计、领取和完成任务的操作指导。发布包安装脚本会将该 skill 安装到 `~/.agents/skills/mpcm`；其他 Agent 运行环境请按照其技能加载约定配置。

## 用自然语言发起任务

可以直接使用 [README 中的四句示例](../../README.md#在-agent-中使用)。Agent 优先使用指定或已配置的迭代，通过 CLI 查找任务 ID。按名称领取时优先匹配完整标题，多个匹配时请用户选择。未指定任务时，Agent 从可领取的待办中选一项，并在取得租约后开始开发。

从设计规划并同步到 MPCM，会将计划中缺少的任务写入当前 Task Provider。读取任务列表并同步时，已绑定的 ONES 或 Jira Cloud 迭代会先刷新本地快照，再展示列表。默认 YAML 模式直接读取本地任务。

## 推荐执行循环

1. 运行 `mpcm provider task check`，确认 Provider 和未验证项；选择本地迭代。
2. 需要远端最新数据时先运行 `mpcm task sync`；用 `mpcm design get --formt-json`、`mpcm task list --formt-json` 和 `mpcm task context ID --formt-json` 获取设计与任务上下文。
3. 明确任务验收条件，执行 `task lease claim` 并安全保存凭证和 fence。
4. 读取最新版本，使用 `task transition` 标记进行中；实现和验证实际工作后，再用最新版本标记完成。
5. 检查上级自动完成结果，释放自己的租约并报告实际完成、测试和失败。

脚本需要显式使用拼写为 `--formt-json` 的开关。stdout 是结果，stderr 是错误；检查退出码。部分失败时 stdout 可能已经包含完成的任务或上级恢复凭证，不能只根据非零退出码判断“没有写入”。

## 两种输入

- **设计驱动**：读取设计，由人或 Agent 拆分任务，创建时写入可验收描述并通过 `task refs` 关联章节。
- **ONES 需求驱动**：先按远端迭代查询需求并同步本地快照，整理设计，再使用通用命令在需求下创建子任务。详见 [ONES 需求驱动](ones-workflows.md)。

结果未知时，先读实际状态，确认旧请求结束并按[恢复流程](archive-and-recovery.md)处理；不要让 Agent 盲目重试创建或状态流转。
