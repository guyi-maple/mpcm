# Jira Cloud 任务 Provider

连接前准备 Jira Cloud 站点地址、Atlassian 账号邮箱、项目 key、任务类型 ID 和 API token。将 token 单独写入仅所有者可读的文件，例如 `chmod 600 ~/.jira-token`。连接会只读检查项目访问权限；配置中保存文件路径而非 token。

连接前可使用只读查询命令发现项目 key 和任务类型 ID，无需先连接 provider：

```sh
mpcm provider task jira project list --url https://example.atlassian.net --email user@example.com --token-file ~/.jira-token
mpcm provider task jira issue-type list --url https://example.atlassian.net --email user@example.com --token-file ~/.jira-token --project PROJ
```

项目列表可用 `--name` 筛选；任务类型输出中 `SUBTASK` 为 `true` 的 ID 用于 `--subtask-type`，Story（故事）类型的 ID 用于 `--issue-type`。两个命令都支持 `--formt-json`，结果仅包含账号有权限查看的项目和类型，不修改连接配置。选择所需 ID 后连接：

```sh
mpcm provider task connect jira --url https://example.atlassian.net --email user@example.com --token-file ~/.jira-token --project PROJ --issue-type 10001 --subtask-type 10002
mpcm provider task check
```

`--subtask-type` 可选；创建子任务时必须提供。项目工作流、权限和必填字段由 Jira 控制。状态分类 new、indeterminate、done 分别映射为 todo、doing、done；没有配置目标状态且目标分类存在多个可执行流转时会拒绝操作。任务版本使用 Jira 的 updated 字段，流转前检查版本和状态。网络错误或写入后验证失败时须先在 Jira 核对，再重试。

项目任务搜索使用 Cloud 的增强 JQL 搜索与分页，其结果可能最终一致。CLI 根据本地迭代快照中的子任务判断是否自动完成需求；该判断不实时查询 Jira。当前 Jira Provider 不支持迭代归档操作。Jira 的层级及必填字段限制可能阻止创建。描述通过 ADF 文本读取，复杂格式不会完整保留。

当前仅支持 Cloud；HTTP 客户端通过接口隔离，未来 Server 仍需适配认证、端点、分页及字段格式，不能只更改 URL 和 token。

## Sprint 绑定与同步

将本地迭代绑定到已有 Jira Scrum sprint 的数字 ID，然后导入该 sprint 内当前账号可见、属于已配置项目的任务：

```sh
mpcm iteration bind LOCAL_ITERATION --provider-iteration 123
mpcm iteration current LOCAL_ITERATION
mpcm task sync
```

`task create` 会在绑定的 sprint 创建任务：顶层任务先创建，再移入 sprint；如果第二步失败，错误会给出任务 key，需在 Jira 核对并用 `iteration add-task` 关联已有任务，避免重复创建。Jira 子任务继承父任务的 sprint，创建前父任务必须在绑定 sprint 内可见。顶层任务只能移入 future 或 active sprint；连接账号需要相应 Jira 权限。同步将 Jira Story（故事）、Task（任务）及识别到的子任务映射到本地需求和子任务；其他类型不会一律当作需求。Provider 还会读取已发现需求的子任务，因为 sprint 列表可能不包含它们。同步先读取远端结果并校验层级，再逐条写入本地快照；远端分页读取失败不会导入部分结果，本地写入中断则可能部分成功。重复同步会刷新已有快照、不删除已有本地关联。结果受 Jira 可见权限和搜索一致性影响。

## 配置状态流转

Jira 项目可能有多个同属 `doing` 的状态（如进行中和审查中）。已连接后可使用 `mpcm provider task jira status list` 按任务类型列出项目状态，或添加 `--issue-type ID` 筛选；`--formt-json` 输出 JSON。项目状态列表不代表某个任务当前可执行的流转。先查询该任务当前可执行的流转，使用返回的 `status_id` 配置目标；配置仅保存在本地 provider 配置中，不会更改 Jira 工作流：

```sh
mpcm provider task jira status list --issue-type 10004
mpcm provider task jira workflow transitions --task SCRUM-7
mpcm provider task jira workflow set-status --state doing --id 3
mpcm provider task jira workflow show --formt-json
```

支持配置 `doing`、`done`；未配置时按 Jira 状态分类匹配。若指定状态不可达或匹配多个流转，操作会拒绝执行，不会猜测。配置的状态 ID 在不同任务工作流间必须可用。

`mpcm task hierarchy-limit --formt-json` 查看当前 provider 的任务层级上限：顶层算第 1 层；当前 Jira 实现配置子任务类型时最多 2 层，否则为 1 层。
