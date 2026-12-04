# 归档与恢复

## 归档一个完成的迭代

```sh
mpcm iteration archive check sprint-1
mpcm iteration archive run sprint-1
mpcm iteration archive status sprint-1
mpcm iteration archive show sprint-1
```

`check` 只检查，不执行归档。归档要求总体设计非空、所有迭代成员完成，且没有未解决的任务写入。快照包含总体设计、章节、任务内容、父任务 ID 和引用的章节正文。归档成功后清理该迭代活动设计与引用；ONES 保留远端工作项，YAML Provider 将已归档任务从普通列表隐藏。

归档有持久化阶段：冻结、保存快照、归档任务、清理源数据、完成。中断后，确认恢复条件并重新运行可从已保存阶段继续；不要假设失败代表没有产生任何结果。

## 恢复迭代锁

```sh
mpcm iteration archive lock sprint-1 --formt-json
# 核对 session_id、到期状态、原进程及远端请求后执行：
mpcm iteration archive recover sprint-1 --session SESSION_ID --actor OPERATOR \
  --reason '已核对任务和远端请求' --confirm-reconciled
```

恢复前必须确认先前进程停止、所有旧写入请求已结束，且已核对实际状态。归档阶段已经保存时，恢复锁不等于解除归档冻结；继续执行归档。

## 恢复任务租约

`mpcm task lease get TASK_ID --formt-json` 检查状态和 `session_id`。原持有者可在适用条件下使用 `renew`；若需撤销已到期或处于恢复状态的会话，确认原执行者已停止后：

```sh
mpcm task lease recover TASK_ID --session SESSION_ID --actor OPERATOR \
  --reason '原执行者已停止' --confirm-stopped
# 再确认所有旧请求已结束、状态已核对：
mpcm task lease finish-recovery TASK_ID --confirm-reconciled
```

不要盲目重试结果未知的远端创建或流转。自动完成上级失败时，输出可能包含上级租约 `recovery` 凭证；妥善保存，先核对任务租约与迭代锁，再使用 `task cascade`。ONES 需求检查或流转失败时，可在恢复后使用 `provider task ones requirement reconcile`；见 [ONES 工作流](ones-workflows.md)。
