# YAML Task Provider

YAML Provider 将任务保存在指定文件中，适合本地和受控共享文件场景。它是默认的 Task Provider，使用 Provider 配置文件旁的 `tasks.yaml`。配置文件位于默认位置时，任务文件为 `.mpcm/tasks.yaml`。

## 查看与更改任务文件

```sh
mpcm provider task info
mpcm provider task check
```

可以用 `mpcm provider task connect yaml --path /absolute/path/tasks.yaml` 指定其他文件。

连接时省略路径会提示输入；使用 `--formt-json` 时必须显式传入路径，避免交互提示混入机器输出。首次创建任务时生成任务文件。

## 特殊能力

任务使用 `todo → doing → done`，每次状态变更更新版本；完成的任务不可继续修改。写入使用文件锁和临时文件替换，重写不保留手工注释。

父子关系通过 `ParentID` 表达，只支持需求和直接子任务两层；CLI 从本地快照检查同级子任务，自动完成需求需要租约和迭代锁。归档会标记完成的 YAML 后端任务，使它们不出现在该后端的普通列表，但不会删除任务历史；CLI 的 `task list` 读取本地迭代快照。多机时文件路径必须指向同一实际共享数据，锁语义取决于底层文件系统。

参见[本地快速开始](../getting-started/quickstart.md)和[自动完成上级](../guides/tasks-and-hierarchy.md)。
