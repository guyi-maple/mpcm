# ONES 需求与工作流

先[连接 ONES 并绑定迭代](ones-setup.md)。下面的 `ONES_SPRINT_ID` 和 `REQUIREMENT_ID` 是远端 ID，需替换为实际值。

## 创建与同步

设计驱动时，先用 `design put` 保存设计，再通过通用命令创建需求和子任务：

```sh
mpcm task create --title '实现功能' --description '需求与验收条件'
mpcm task create --title '实现接口' --parent REQUIREMENT_ID
mpcm task list
```

不带 `--parent` 创建 ONES 需求；带父需求 ID 创建 ONES 子任务。父需求必须已关联当前迭代；CLI 不再创建隐藏的承载需求。创建成功后任务直接保存到本地。

已有远端需求和子任务时，可先查看并同步：

```sh
mpcm provider task ones requirement list --iteration ONES_SPRINT_ID
mpcm task sync
mpcm task list
```

同步读取绑定迭代中的需求及子任务并刷新本地快照，不删除已有本地关联。查询超过 ONESQL 当前 1000 条上限会报错；请求失败时先核对输出，再决定是否重试。

## 配置需求步骤

```sh
mpcm provider task ones workflow show
mpcm provider task check
mpcm provider task ones check --requirement REQUIREMENT_ID
```

| 业务步骤 | 默认 ONES 状态名称 | 统一状态 |
| --- | --- | --- |
| `planning` | 待规划 | `todo` |
| `design` | 方案设计中 | `todo` |
| `approved` | 方案评审通过 | `todo` |
| `development` | 研发中 | `doing` |
| `development_done` | 研发完成 | `done` |

项目状态名称不同时，可配置精确名称和路径：

```sh
mpcm provider task ones workflow set-status --step design --name '设计准备'
mpcm provider task ones workflow set-status --step development_done --name '开发完毕'
mpcm provider task ones workflow set-route --from '待规划' --to '评审通过' \
  --via '设计准备' --via '审批中'
```

`--via` 可重复；省略时表示直接流转。配置保存在本地 Provider 连接，不修改 ONES。Provider 按名称寻找路径，并逐步执行具体工作项可用的流转；失败可能停在中间状态，需先核对再重试。

## 配置子任务流转

子任务读取优先使用连接时的 `--status-map`，否则使用 ONES 状态类别。执行流转时需要映射可执行工作流的目标状态；多个候选时，先查询工作流 ID，再按统一目标状态配置：

```sh
mpcm provider task ones status list
mpcm provider task ones status mappings
mpcm provider task ones workflow transitions --task TASK_ID
mpcm provider task ones workflow set-transition --state doing --id WORKFLOW_ID
```

`--state` 可为 `doing` 或 `done`。配置仅影响本地连接；指定流转不可用或不能唯一匹配时不会猜测。ONES 需求流转使用上面的业务步骤和路径，与子任务的工作流 ID 配置分开。

## 完成与恢复

领取不再自动修改父需求。子任务完成后，CLI 检查本地迭代快照中该需求的直接子任务；全部完成时尝试领取并推进需求。此判断不会查询远端其他子任务，应先同步并确认账号的可见范围。若自动完成失败，先核对本地、远端和锁状态，再用 `mpcm task cascade CHILD_ID --actor USER` 重试。[归档与恢复](archive-and-recovery.md)
