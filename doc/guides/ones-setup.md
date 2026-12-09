# 接入 ONES

ONES Task Provider 通过 ONES MCP 访问项目，将 ONES 的需求和子任务分别映射为 CLI 的 `requirement` 和 `subtask`。连接时指定项目的子任务类型，Provider 按名称识别需求类型。

## 连接

先准备 ONES MCP Token 文件：它必须是普通文件且仅当前用户可访问。Token 本身不要提交到版本库；Provider 配置只保存文件路径。

```sh
chmod 600 /absolute/path/to/ones-token
mpcm provider task connect ones --project-name PROJECT_NAME \
  --issue-type-name 子任务 --token-file /absolute/path/to/ones-token
```

也可用 `--project PROJECT_ID`、`--issue-type TYPE_ID`；项目和类型分别选择名称或 ID，不能对同一项同时提供两种。名称精确匹配，重名需改用 ID。`--url` 默认 ONES MCP 地址。连接会只读核对类型与字段；原先连接“需求”类型的配置需重新连接到“子任务”。

```sh
mpcm provider task ones project search --name PROJECT_NAME
mpcm provider task ones issue-type list
mpcm provider task ones iteration list
mpcm provider task ones status list
mpcm provider task check
```

项目名称搜索和迭代查询有服务端返回数量限制；项目搜索满 50 条可能截断，应使用项目 ID。类型列表会读取分页。

## 状态映射

CLI 任务使用 `todo / doing / done`；ONES 读取时优先使用显式 `--status-map ID=todo|doing|done`，否则尝试按 ONES `to_do / in_progress / done` 类别映射。执行任务流转时，所有当前可执行工作流的目标状态都必须显式配置映射；映射到目标统一状态的候选必须唯一，否则命令报错。多个候选时，通过 `provider task ones workflow transitions --task ID` 查看可执行流转，再用 `workflow set-transition --state doing|done --id ID` 配置。

```sh
mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID \
  --token-file /absolute/path/to/ones-token \
  --status-map STATUS_A=todo --status-map STATUS_B=doing --status-map STATUS_C=done
mpcm provider task ones status mappings
```

这些 ID 只是示例占位符，请通过状态查询和项目工作流确认。重连时需要重新提供全部任务状态映射；同一 ONES 项目的需求工作流配置会保留。需求的业务步骤名称另行配置，见 [ONES 工作流](ones-workflows.md)。

## 绑定本地迭代

```sh
mpcm iteration create sprint-1 --name '第一迭代'
mpcm iteration bind sprint-1 --provider-iteration ONES_SPRINT_ID
mpcm iteration current sprint-1
```

远端迭代必须已存在；绑定只记录 ID，不验证或创建远端迭代。Provider 命名空间按 ONES 地址和项目隔离。多人使用同一项目时还需共享存储与协调仓库，见[多机协作](collaboration.md)。
