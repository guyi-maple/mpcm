# ONES 需求驱动与工作流

先[连接 ONES 并绑定迭代](ones-setup.md)。本页的 `ONES_SPRINT_ID`、`REQUIREMENT_ID` 是需要替换的远端 ID，不是本地迭代 ID。

## 两种创建方式

**设计驱动**：已有设计时，使用 `mpcm task create --title '实现功能'` 创建顶层任务。若没有指定上级，Provider 会为当前本地迭代与 ONES 命名空间创建或复用承载需求，并尝试把需求推进到配置的 `approved` 步骤。承载 ID 保存在 Storage Provider 中。

**需求驱动**：先读取迭代需求，整理设计，再创建子任务并同步：

```sh
mpcm provider task ones requirement list --iteration ONES_SPRINT_ID
mpcm provider task ones task create --iteration ONES_SPRINT_ID \
  --requirement REQUIREMENT_ID --title '实现功能' --description '验收说明'
mpcm task sync
```

专属创建要求远端迭代绑定到活动本地迭代、需求属于该项目和迭代；它会尝试将需求推进到 `design` 步骤。创建后需 `task sync` 才加入 CLI 迭代成员。同步只新增关联、不删除旧成员，可重复执行；查询超过 ONESQL 当前 1000 条上限会报错。

需要批量将迭代中的需求推进到 `approved` 时：

```sh
mpcm provider task ones requirement approve --iteration ONES_SPRINT_ID
```

批量操作不是原子事务；按输出核对每个需求的成功、失败和可能的部分结果。

## 需求业务步骤

```sh
mpcm provider task ones workflow show
mpcm provider task check
mpcm provider task check --requirement REQUIREMENT_ID
```

| 稳定步骤 | 默认状态名称 | 用途 |
| --- | --- | --- |
| `planning` | 待规划 | 新需求初始规划 |
| `design` | 方案设计中 | 需求方案设计 |
| `approved` | 方案评审通过 | 允许领取子任务 |
| `development` | 研发中 | 领取后进入开发 |
| `development_done` | 研发完成 | 直接一级子任务全部完成 |

项目可更改状态名称和路径。为步骤映射项目的**精确名称**，或为起点和终点指定按顺序执行的中间状态：

```sh
mpcm provider task ones workflow set-status --step design --name '设计准备'
mpcm provider task ones workflow set-status --step development_done --name '开发完毕'
mpcm provider task ones workflow set-route --from '待规划' --to '方案评审通过' \
  --via '设计准备' --via '审批中'
```

`--via` 可重复；不提供时表示直接流转。规则按 ONES 状态名称精确匹配，使用者应根据项目流程设置。配置保存在本地 Provider 连接中，不修改 ONES 项目；任务统一状态的 ID 映射是另一套配置。

默认从 `planning` 到 `approved` 经 `design`；执行时逐步查询具体工作项的可执行流转，每一步必须恰好有一个匹配项。失败可能已经到达中间状态；核对后重试，存在多个不同后续路径时不会猜测。

## 领取与完成

领取 ONES 子任务时，Provider 沿任务上级找到需求，仅允许需求处于 `approved` 或 `development`；领取后若处于 `approved`，尝试推进到 `development`。若领取成功但后续更新失败，输出包含租约凭证，必须安全保存并核对。

CLI 将直接挂在需求下的一级子任务置为 `done` 后，Provider 查询该需求的所有直接一级子任务；全部完成且查询结果完整时，尝试将需求推进至 `development_done`。数量不一致、不可见或分页不完整时会拒绝推进。该检查与 ONES 外部写入并非原子操作。

子任务完成但需求检查或流转失败时，先核对真实状态、旧请求及保留的任务/迭代锁；恢复后可重复执行：

```sh
mpcm provider task ones requirement reconcile --iteration ONES_SPRINT_ID \
  --requirement REQUIREMENT_ID
```

该命令重新检查直接子任务并在符合条件时推进需求，不会完成子任务；结果显示需求当前状态。自检只能检查项目状态名称和指定需求**当前**可执行的边，ONES MCP 不提供按类型读取完整工作流图的工具，未覆盖部分会报告为 `unverified`。
