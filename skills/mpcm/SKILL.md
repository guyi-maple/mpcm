---
name: mpcm
description: 用户要求用 MPCM 从设计文档规划并写入任务、读取并同步任务列表、领取待办或按名称领取任务进行开发时使用。也支持管理迭代、设计、租约、归档及 ONES 和 Jira Cloud 工作流。
---

# MPCM

MPCM 连接迭代、设计、任务和协作后端。先识别用户要完成的操作，再读取对应参考。

- **从设计文档规划任务并同步到 MPCM**：读取指定文档，拆出可独立验收的任务并写入当前迭代。[任务工作流](references/tasks.md#从设计文档规划并写入任务)
- **读取任务列表并同步**：在已绑定的 ONES 或 Jira Cloud 迭代中先同步再读取；YAML 直接读取本地列表。[同步与查找任务](references/tasks.md#同步与查找任务)
- **领取任务并开发**：从当前迭代选一项可执行待办；用户给出任务名称时，按名称查找后领取。使用查询返回的 ID 执行租约和状态流转。[选择和执行任务](references/tasks.md#选择和执行任务)
- **配置 Provider、定位迭代和读写设计**：[迭代与配置](references/iterations.md)。
- **ONES 项目和状态映射**：[ONES](references/ones.md)。
- **归档、部分失败或中断后的锁和租约恢复**：[归档与恢复](references/recovery.md)。

以下参考中的命令片段均以 `mpcm` 开头执行。`mpcm version` 查看版本；`mpcm completion bash|zsh|fish|powershell` 生成 Shell 补全脚本。

先用 `mpcm --help` 和相关子命令的 `--help` 查询当前版本的完整参数；检查 Provider 与当前迭代。结构化输出显式使用拼写为 `--formt-json` 的选项。`task create` 的 `--description-file`、ONES 专属任务创建的同名参数以及 `design put` 的文件参数支持 `-` 表示标准输入；一次 `design put` 只能有一个文件参数使用标准输入。检查退出码、stderr 和 stdout：失败可能已有部分写入或返回恢复凭证。结果未知时先查询实际状态，避免盲目重复创建或流转；安全保管租约凭证，不提交到版本库。
