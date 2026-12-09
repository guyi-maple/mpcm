# 配置、数据与安全

## 配置位置

CLI 默认读取当前目录的 `.mpcm/providers.yaml`。设置 `MPCM_CONFIG=/path/to/providers.yaml` 可指定其他文件。配置记录所选 Provider、设置及当前迭代；路径在相应连接操作中转换为绝对路径。

未显式配置时，File 使用配置文件所在目录，Git 从当前目录发现仓库。Task Provider 默认使用 YAML，任务文件与配置文件同目录。参见[支持的 Provider](../README.md#支持的-provider-与默认行为)。

| 数据 | 所在位置 |
| --- | --- |
| Provider 选择和当前迭代 | Provider 配置文件 |
| YAML 任务 | 配置文件旁的 `tasks.yaml`，或 `provider task connect yaml --path` 指定的文件 |
| Git 协调记录 | 选定 Git 仓库中的专用 refs |
| 迭代、任务快照与成员、绑定、设计、引用、归档 | File Storage 目录；默认配置文件所在目录。任务快照与成员保存在 `iteration-tasks.yaml` |
| ONES / Jira Cloud 远端工作项 | 对应远端系统；本地 Storage 另存迭代任务快照 |
| ONES / Jira API Token | 使用者提供的受限权限文件；配置仅保存路径 |

当前开发版本没有从旧版仅含任务 ID 的迭代成员数据自动迁移到完整快照的功能。旧数据需要另行保留和核对；可使用新的空存储目录开始，不要直接删除未备份的数据。

配置、状态和工作项属于不同存储，不是原子备份。多机协作要求共享各自需要的实际资源；见[多机协作](../guides/collaboration.md)。

## 安全处理

Token 文件必须为普通文件且权限仅允许所有者访问。租约凭证仅在领取时返回明文；自动上推出错时也可能在 `recovery` 字段返回。不要把 Token、租约凭证、Provider 配置或本地数据误加入版本库。检查当前仓库的忽略规则，不要假设所有本地目录都已被忽略。

## ONES 配置的两层含义

`--status-map STATUS_ID=todo|doing|done` 是子任务统一状态映射，重连需重新提供；`workflow set-status` 是需求业务步骤到状态**名称**的映射，`workflow set-route` 设置需求状态间的中间步骤，`workflow set-transition` 选择子任务流转 ID。重连相同 ONES 地址和项目保留需求工作流配置；连接其他项目不会沿用该项目配置。

详细参数见[接入 ONES](../guides/ones-setup.md)。

Jira 使用 `workflow set-status --state doing|done --id STATUS_ID` 配置目标状态，详见 [Jira Cloud](../providers/jira.md)。
