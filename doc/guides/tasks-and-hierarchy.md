# 执行任务与自动完成上级

## 创建与查看

```sh
mpcm task create --title '实现接口' --description '提供健康检查'
mpcm task create --title '编写测试' --description-file details.txt --parent PARENT_ID
mpcm task list
mpcm task get TASK_ID
mpcm task children PARENT_ID
mpcm task tree
mpcm task context TASK_ID
```

`--description` 与 `--description-file` 互斥，文件值为 `-` 时从标准输入读取。`--parent` 必须是同一迭代已有的本地任务。ONES 顶层任务没有显式 `--parent` 时由 Provider 自动创建或复用承载需求。

## 领取与流转

```sh
mpcm task lease claim TASK_ID --owner developer --ttl 5m --formt-json
mpcm task get TASK_ID --formt-json
mpcm task transition TASK_ID --actor developer --from todo --to doing \
  --version VERSION --credential CREDENTIAL --fence FENCE
# 完成工作、验证，然后再次 get 并使用最新 VERSION
mpcm task transition TASK_ID --actor developer --from doing --to done \
  --version VERSION --credential CREDENTIAL --fence FENCE
mpcm task lease release TASK_ID --owner developer --credential CREDENTIAL --fence FENCE
```

`VERSION` 来自最近一次 `task get`；凭证和 fence 来自 `claim`。不要将它们写入版本库。必要时使用 `task lease renew` 续租；各命令参数见 `--help` 和[命令参考](../reference/cli.md)。

## 自动完成上级

任务达到 `done` 后，CLI 查询后端中的全部直接子任务；若全部完成，单独领取上级并再次检查，然后推进上级。上级为 `todo` 时依次执行 `todo → doing → done`；上级已经 `doing` 时执行到 `done`。上推逐级进行，在外部需求边界停止。普通上级必须关联到当前本地迭代；不完整的子任务查询不会触发完成。

上级租约冲突、版本变化或 Provider 无法执行目标流转时，原子任务可能已经完成。核对实际状态及锁后，可以从已完成的子任务重试：

```sh
mpcm task cascade CHILD_ID --actor developer
```

若返回 `recovery` 凭证，安全保管它并按[恢复流程](archive-and-recovery.md)处理。ONES 有多个候选完成工作流时，可使用 `--parent-ones-workflow ID` 指定上级流转；它应适用于本次上推的各级上级任务。没有明确选择时不会猜测。
