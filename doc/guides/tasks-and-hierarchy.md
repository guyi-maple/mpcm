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

`--description` 与 `--description-file` 互斥，文件值为 `-` 时从标准输入读取。不带 `--parent` 创建需求；`--parent` 必须是同一迭代中已有的需求，创建的是直接子任务。子任务不能再有子任务。任务保存在本地快照；查看任务前需选择迭代或使用 `--iteration ID`，远端变更不会自动出现在列表中。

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

子任务达到 `done` 后，CLI 检查当前迭代本地快照中属于同一需求的直接子任务。若全部完成，CLI 单独领取需求、再次检查，然后推进需求：`todo` 先到 `doing` 再到 `done`，已在 `doing` 时直接尝试 `done`。

此判断以本地快照为准，不会查询远端是否有未同步的子任务。使用远端 Provider 时，应先 `task sync` 并确认账号可见范围和本地任务集完整；远端随后发生的更改也不会自动进入本地。
上级租约冲突、版本变化或 Provider 无法执行目标流转时，原子任务可能已经完成。核对实际状态及锁后，可以从已完成的子任务重试：

```sh
mpcm task cascade CHILD_ID --actor developer
```

若返回 `recovery` 凭证，安全保管它并按[恢复流程](archive-and-recovery.md)处理。多个候选流转通过对应 Provider 的专属配置处理；见 [ONES 工作流](ones-workflows.md)和 [Jira Cloud](../providers/jira.md)。
