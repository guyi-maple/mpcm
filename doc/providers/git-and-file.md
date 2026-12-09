# Git 协调与文件存储 Provider

## Git Coordination

未显式配置时，CLI 从当前目录发现 Git 仓库。可以用以下命令指定协调仓库并查看当前选择。

```sh
mpcm provider coordination connect git --path /absolute/path/to/repository
mpcm provider coordination info
```

Git Provider 将任务和迭代协调记录存入共享仓库的专用 refs，以 CAS 保护状态。省略路径时发现当前项目 Git 仓库。它不要求项目工作树干净，也不通过普通提交同步协调 refs。协作方必须访问同一实际仓库，不能假设普通 `git push` 或独立克隆自动共享这些 refs。

## File Storage

未显式配置时，CLI 使用 Provider 配置文件所在目录。可以用以下命令自定义存储目录并查看当前选择。

```sh
mpcm provider storage connect file --path /absolute/path/to/storage
mpcm provider storage info
```

文件存储保存迭代、任务成员、远端绑定、承载需求映射、设计、引用、归档及归档阶段。归档阶段会持久化，归档重试可从已保存的阶段继续。设计和引用按迭代隔离；清理、归档及协作需保留整个存储目录，而不只是某个 `design.yaml`。

更多使用条件见[多机协作](../guides/collaboration.md)和[配置与数据](../reference/configuration.md)。
