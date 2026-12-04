# 故障排查

| 现象 | 检查与处理 |
| --- | --- |
| `provider not configured` | 确认当前工作目录或 `MPCM_CONFIG`，使用 `provider ... connect` 配置。 |
| ONES `AccessDenied` | 核对 Token 权限、项目和工作项可见性；不要仅凭此错误删除远端工作项。若本地关联已过期，先备份并核对实际归属。 |
| ONES 提示必须使用子任务类型 | 重新连接项目的“子任务”类型；按需重新提供全部 `--status-map`。 |
| 没有迭代或远端绑定 | 使用 `iteration current`、`iteration binding`；远端 ID 需事先存在。 |
| 状态映射缺失或工作流有多个候选 | 用 `status list` 和 `status mappings` 核对 ID；按需重连映射，并在确认后选择 `--ones-workflow` 或 `--parent-ones-workflow`。 |
| `task provider check` 包含 `unverified` | ONES MCP 无法只读检查完整工作流图；可用 `--requirement ID` 检查该工作项当前可执行的边。 |
| 子任务已完成但需求未完成 | 读取 ONES 实际状态和所有直接一级子任务；先恢复锁，再使用 `requirement reconcile`。 |
| 上级未自动完成 | 查看是否还有未完成同级任务、上级租约冲突或工作流错误；核对后运行 `task cascade CHILD_ID --actor USER`。 |
| 租约过期、`writing` 或 `recovery_required` | 不要假设旧请求已停止；按[恢复流程](../guides/archive-and-recovery.md)确认并恢复。 |
| ONES 查询数量超限或父项数量不一致 | 检查分页、工作项可见性及其他子项类型；不要把不完整结果当成全部完成。 |

对于未知结果，保留输出中的 ID、阶段和恢复凭证，先查询事实，再决定下一步。凭证不要贴入公开日志。
