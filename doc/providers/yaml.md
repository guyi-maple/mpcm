# YAML Task Provider

YAML Provider 将任务保存在指定文件中，适合本地和受控共享文件场景。

```sh
mpcm provider task connect yaml --path /absolute/path/tasks.yaml
mpcm provider task check
```

连接时省略路径会提示输入；使用 `--formt-json` 时必须显式传入路径，避免交互提示混入机器输出。首次创建任务时生成任务文件。任务使用 `todo → doing → done`，每次状态变更更新版本；完成的任务不可继续修改。写入使用文件锁和临时文件替换，重写不保留手工注释。

父子关系通过任务的 `ParentID` 表达；同级检查读取后端直接子任务，自动上推需要租约和迭代锁。归档会标记完成任务，使其不出现在普通列表，但不会删除任务历史。多机时文件路径必须指向同一实际共享数据，锁语义取决于底层文件系统。

参见[本地快速开始](../getting-started/quickstart.md)和[自动完成上级](../guides/tasks-and-hierarchy.md)。
