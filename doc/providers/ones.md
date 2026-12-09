# ONES Task Provider

ONES Provider 通过 MCP 读写 ONES，把配置的子任务工作项映射为 MPCM 任务，并将需求作为外部父工作项。需要显式[连接 ONES](../guides/ones-setup.md)，并具备相应的项目权限。

## 特殊能力

| 能力 | 行为 |
| --- | --- |
| 绑定与同步迭代 | 将本地迭代绑定到 ONES 迭代。使用 `mpcm task sync` 把远端子任务加入本地迭代成员 |
| 从设计创建任务 | 使用通用命令 `mpcm task create` 创建顶层任务时，自动为当前迭代创建或复用承载需求 |
| 从已有需求创建任务 | 查询迭代需求及其描述，在指定需求下创建子任务，再同步到本地迭代 |
| 推进需求工作流 | 可批量推进评审状态。领取子任务会检查需求状态，并在需要时尝试推进至研发中。直接一级子任务全部完成时，尝试将需求推进至研发完成 |
| 适配项目状态 | 通过状态 ID 映射子任务的 `todo / doing / done`。独立配置需求业务步骤对应的状态名称及中间流转路径 |

ONES 子任务版本来自 `serverUpdateStamp`。MCP 只能查询具体工作项当前状态下可执行的流转，CLI 会逐步核对路径，自检会将无法确认的项目标记为 `unverified`。需求完成检查要求直接子任务查询结果完整。外部客户端的写入仍可能与 CLI 操作并发。

[连接和绑定迭代](../guides/ones-setup.md) · [需求工作流与失败处理](../guides/ones-workflows.md) · [ONES 专属命令](../reference/ones-cli.md)
