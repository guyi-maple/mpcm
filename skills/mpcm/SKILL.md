---
name: mpcm
description: 使用 MPCM CLI 管理项目迭代、设计、任务、协作租约和归档，或接入 ONES 需求与工作流。
---

# MPCM

MPCM 连接迭代、设计、任务和协作后端；CLI 不调用模型。根据用户目标读取对应参考，不必预先读取全部文件：

- 配置或诊断 Provider、选择和绑定迭代、读取或保存设计：[迭代与配置](references/iterations.md)。
- 从设计拆分任务、从任务整理设计、创建和执行任务、管理层级与租约：[任务工作流](references/tasks.md)。
- ONES 项目、需求、子任务、状态映射及工作流：[ONES](references/ones.md)。
- 归档、部分失败或中断后的锁和租约恢复：[归档与恢复](references/recovery.md)。

以下参考中的命令片段均以 `mpcm` 开头执行。`mpcm version` 查看版本；`mpcm completion bash|zsh|fish|powershell` 生成 Shell 补全脚本。

先用 `mpcm --help` 和相关子命令的 `--help` 查询当前版本的完整参数；检查 Provider 与当前迭代。结构化输出显式使用拼写为 `--formt-json` 的选项。`task create` 的 `--description-file`、ONES 专属任务创建的同名参数以及 `design put` 的文件参数支持 `-` 表示标准输入；一次 `design put` 只能有一个文件参数使用标准输入。检查退出码、stderr 和 stdout：失败可能已有部分写入或返回恢复凭证。结果未知时先查询实际状态，避免盲目重复创建或流转；安全保管租约凭证，不提交到版本库。
