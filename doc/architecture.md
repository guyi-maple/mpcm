# 架构与技术方案

Task Provider 管理任务，提供普通读写，不要求事务或 CAS。CLI 管理设计文档及任务与章节的关联。Coordination Provider 管理任务的租约和写入预留，不提供跨存储事务。Storage Provider 管理整体设计和任务章节关联。

Git 协调实现使用共享仓库中每任务一个 ref，并用 `git update-ref` 的旧值检查实现 CAS。所有参与者必须访问同一个仓库；独立克隆不构成协调。调用流程为 Agent 或开发者 → CLI → Coordination Provider / Task Provider。CLI 通过 Coordination Provider 接口领取、续期和协调写入，不直接执行 Git 操作；Git ref CAS 是 Coordination Provider 的一种实现。CLI 是受控写入入口，不要求独立的常驻服务。项目范围内的任务写入均通过 CLI 入口协调。

## 租约与写入

领取生成随机租约凭证和递增 fencing token；Git 记录凭证摘要，不记录明文。所有既有任务的状态或设计引用修改需要提供凭证和 token。写入前 CAS 将租约标记为 writing；成功后恢复 active。后端返回错误或结果未知时进入 recovery_required，进程崩溃也会留下 writing，不自动释放。写入期间不能发起另一次写入或释放租约，但原持有者可以续期；续期不会清除写入预留。

租约过期不允许其他 Agent 自动领取。原持有者可以续租；用户确认原 Agent 停止后，可对到期租约发起恢复。对于 writing 状态，只有租约到期后才可发起恢复。用户必须确认所有旧的后端请求已结束并核对任务状态，然后才能完成恢复；仅确认进程退出并不足以证明远程请求已结束。

时间使用执行进程的系统时钟，部署需要同步时钟并提供安全余量。Git CAS 无法撤回已经发出的后端请求，因此结果未知时必须保留恢复状态，直到确认旧请求已结束。

## CLI

`task lease claim ID --owner NAME` 输出凭证和 fencing token，妥善保存凭证。`task refs` 和 `task transition` 需要 `--credential` 和 `--fence`。`task lease renew` 续期，`task lease release` 在确认任务操作结束后释放。`task lease get` 查看状态；`task lease recover` 在用户确认原 Agent 停止后启动恢复，`task lease finish-recovery --confirm-reconciled` 在人工核实旧请求已经终止且任务状态已核对后开放重新领取。

通过 `provider task connect yaml --path PATH` 和 `provider coordination connect git --path PATH` 保存项目配置，后续 CLI 命令使用统一的 TaskProvider 和 CoordinationProvider 接口。配置默认存放在当前目录的 `.mpcm/providers.yaml`，可用 `MPCM_CONFIG` 指定其他文件。YAML Task Provider 使用文件级锁与临时文件替换；状态流转为 `todo → doing → done`。Git Coordination Provider 默认使用当前项目仓库；指定 `--path` 时使用相应 Git 仓库。通过 `provider storage connect file --path PATH` 可指定本地 Storage Provider 的目录；若未显式配置，默认使用配置文件所在目录。`file` 实现分别保存 `design.yaml` 与 `designrefs.yaml`。多机器使用时须让这些文件位于相同的共享存储；Git 协调记录不会同步它们。

## ONES 需求与任务同步

ONES Task Provider 仅管理“子任务”类型。CLI 顶层任务在绑定迭代下自动创建并复用一个承载需求；承载需求 ID 按本地迭代和任务命名空间持久保存。已有需求可通过 ONES 专属命令按远端迭代查询，再按需求 ID 创建子任务；专属创建使用对应本地迭代锁，并检查归档阶段。`task sync` 通过 Provider 的迭代查询接口获取完整任务集合后，以相同的迭代锁逐项添加成员；重复同步不会重复记录，不删除本地成员。远端创建结果未知时保留协调锁并要求核对，避免重复创建。ONESQL 查询超过 1000 条拒绝返回不完整结果。
