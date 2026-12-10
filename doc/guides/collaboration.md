# 本地与多机协作

## 单机

本地 YAML、文件存储和 Git 协调适合个人试用。配置默认位于执行目录的 `.mpcm/providers.yaml`；默认任务文件是执行目录的 `.mpcm/tasks.yaml`，默认迭代数据保存在 `.mpcm-local/`。在同一目录启动 CLI 可以复用默认数据路径。跨目录使用同一份任务和迭代数据时，通过各 Provider 的连接参数显式指向共享位置。

```sh
mpcm provider task connect yaml --path /absolute/path/tasks.yaml
mpcm provider coordination connect git --path /absolute/path/repository
mpcm provider storage connect file --path /absolute/path/storage
```

如果未显式配置 Git Coordination，CLI 会尝试使用当前 Git 仓库；未配置文件 Storage 时，默认使用当前目录的 `.mpcm-local/`。

## 多机或多 Agent

所有参与者必须满足以下条件：

1. 访问同一个实际 Git 协调仓库，不能只使用互不共享 refs 的独立克隆。
2. 访问同一份 Storage Provider 数据，包括迭代、绑定、任务快照及成员、设计、引用与归档。
3. 使用同一 Task Provider 数据。YAML 文件需要共享；ONES 或 Jira Cloud 连接需要指向同一项目。
4. 同步系统时钟，并确保文件系统和 Git 仓库支持这些实现依赖的锁及原子操作。

Provider 配置和绝对路径是本机配置；不同机器上的路径可不同，但应指向实际共享资源。Git 协调 refs 不会自动传播到其他克隆，也不会同步远端任务或文件存储。文件锁、Git CAS 和远端工作流不能组成跨后端事务。参与者若绕过 CLI 直接写入远端任务后端，不受迭代锁和任务租约约束。

每个执行者应独立领取任务、保存凭证并遵循[恢复流程](archive-and-recovery.md)。
