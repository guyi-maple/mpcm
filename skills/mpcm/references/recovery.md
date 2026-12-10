# 归档与恢复

`iteration archive check ID` 检查归档条件；总体设计须非空、所有成员完成且没有未解决的任务写入。`iteration archive run ID` 执行（也可 `iteration archive ID`），`status ID` 查看阶段，`show ID` 读取快照。成功后清理活动设计和引用；ONES 保留远端工作项，YAML 将归档任务从普通列表隐藏。归档按阶段持久化，中断后核对状态并重新运行以继续，不要假设失败没有副作用。

恢复迭代锁：先 `iteration archive lock ID --formt-json`，确认旧进程停止、旧写入请求结束并核对实际状态，再使用 `iteration archive recover ID --session SESSION_ID --actor OPERATOR --reason REASON --confirm-reconciled`。恢复锁不等于解除已保存的归档冻结；必要时继续归档。

恢复任务租约时，先用 `task lease get ID --formt-json` 检查状态和 session。对于已到期或处于恢复状态的会话，确认原执行者停止后，使用 `task lease recover ID --session SESSION_ID --actor OPERATOR --reason REASON --confirm-stopped`。确认旧请求结束并核对状态后执行 `task lease finish-recovery ID --confirm-reconciled`。原持有者在适用条件下可续租。自动完成上级失败时，安全保存返回的恢复凭证并核对任务租约、迭代锁和远端状态，再用 `task cascade CHILD_ID --actor OWNER` 重试。ONES 需求的手动流转失败时，先用 `task sync` 刷新状态，再根据当前状态决定是否用 `task transition` 重试。
