# 管理迭代和设计

## 创建和选择迭代

```sh
mpcm iteration create sprint-1 --name '第一迭代'
mpcm iteration list
mpcm iteration current sprint-1
```

`current` 将选择写入 Provider 配置。也可以为一次任务或设计操作显式指定 `--iteration sprint-1`。当前迭代不自动创建远端迭代。

需要绑定已有远端迭代时：

```sh
mpcm iteration bind sprint-1 --provider-iteration ONES_SPRINT_ID
mpcm iteration binding sprint-1
```

绑定需要协调 Provider。映射一旦保存不可修改，同一 Provider 命名空间内一个远端迭代不能绑定多个本地迭代；绑定不验证远端 ID。已有任务可用 `mpcm iteration add-task sprint-1 TASK_ID` 关联，同一命名空间内任务不能重复归属其他迭代，子任务的本地上级需先关联。

## 保存设计

```sh
mpcm design put --overview overview.txt --section api=api.txt --section data=data.txt
mpcm design get
```

`--overview` 必填；`--section` 可重复。文件内容按文本读取，一个文件参数可以使用 `-` 表示标准输入。该命令整体替换设计，不会保留未重新提供的章节。设计与任务关联通过任务租约写入：

```sh
mpcm task refs TASK_ID --version VERSION --credential CREDENTIAL --fence FENCE --ref api --ref data
mpcm task context TASK_ID
```

不提供 `--ref` 会清空引用。`VERSION`、凭证和 fence 必须来自实际任务和有效租约；取得方法见[执行任务](tasks-and-hierarchy.md)。

完成后可[归档迭代](archive-and-recovery.md)。
