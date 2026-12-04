# mpcm

mpcm 提供设计与任务管理 CLI，供开发者和 Agent 使用。连接 provider 后，日常命令不需要指定 provider 或存储路径：

```sh
mpcm provider task connect yaml --path /tmp/mpcm-tasks.yaml
mpcm provider coordination connect git
mpcm provider storage connect file --path /tmp/mpcm-storage
mpcm iteration create sprint-1 --name '迭代一'
mpcm iteration current sprint-1
mpcm task create --title '实现接口'
mpcm task list
mpcm task lease claim 1 --owner agent
# 使用返回的 credential 和 fence 执行 task transition；完成后执行 task lease release
```

连接命令将 provider 名称后的选项交给该 provider 处理；省略 `--path` 时，YAML Provider 会提示输入路径；Git Coordination Provider 使用当前项目的 Git 仓库。验证成功后才保存配置。

`mpcm provider task --help`、`mpcm provider coordination --help` 和 `mpcm provider storage --help` 显示对应入口；例如 `mpcm provider task info` 查看当前任务 provider 的配置。ONES 专属命令使用 `mpcm provider task ones --help` 查看。`connect <名称> --help` 显示该 provider 的连接选项。

连接配置保存在当前目录的 `.mpcm/providers.yaml`，跨命令生效；重新运行 connect 可切换对应 provider。路径在连接时转成绝对路径。也可设置 `MPCM_CONFIG` 指定配置文件位置。未显式连接 Coordination Provider 时，默认使用当前项目的 Git 仓库；可通过 `mpcm provider coordination connect git --path REPO` 指定其他普通或裸仓库。协调信息保存在该仓库的专用 Git refs 中；所有协作的 CLI 必须访问同一个仓库，不同克隆不会自动共享这些 refs。

YAML 任务文件首次创建任务时生成，整体重写时不保留手工注释。设计与任务章节关联通过 Storage Provider 管理。`file` 实现将数据分别保存在指定目录的 `design.yaml` 和 `designrefs.yaml`；不显式连接时默认使用配置文件所在目录；可通过 `design put` 保存设计、通过 `task refs` 关联章节。任务状态更新需要有效租约；异常恢复前应确认在途请求已结束并核对任务状态。 多机器协作时需确保这些本地文件使用相同的共享存储；Git 协调仓库不会同步设计和章节关联。

命令默认输出终端文本；传入 `--formt-json` 输出机器可读 JSON（脚本应显式使用此选项）。需要交互输入路径的 YAML 和 File Provider 连接使用 JSON 时须提供 `--path`，以避免提示文本混入结果。`task create --description` 接收文本；使用 `--description-file FILE` 从文件读取，`--description-file -` 从标准输入读取。设计正文的文件选项同样支持 `-`；结果写入标准输出，错误写入标准错误并返回非零状态。查看 `mpcm --help` 和子命令帮助获取参数。构建及测试：`go build ./cmd/mpcm`，`go test ./...`。具体契约见[技术方案](doc/architecture.md)。

ONES Task Provider 可以通过 `mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID --token-file /absolute/path/to/token` 配置；`--url` 默认为 ONES MCP 地址。Token 文件须仅当前用户可访问，项目配置只保存文件路径。连接时会只读检查项目工作项类型和字段。状态通过统一协议映射，版本使用 `serverUpdateStamp`。

也可通过名称连接（名称区分大小写、精确匹配）：

```sh
mpcm provider task connect ones --project-name MPCM --issue-type-name 子任务 \
  --token-file /absolute/path/to/token
```

项目和工作项类型分别可选择 ID 或名称，支持混用。名称重复时会列出候选 ID，需使用对应 ID 重新连接；项目名称搜索达到 50 条时可能被截断，也需使用项目 ID。解析与验证成功后配置保存 ID，连接失败不会覆盖原配置。

ONES Task Provider 仅接受工作项类型“子任务”；原来连接“需求”的配置需要重新连接。连接后可使用 `ones` 命名空间中的命令：

```sh
mpcm provider task ones project search --name MPCM
mpcm provider task ones issue-type list
mpcm provider task ones iteration list
mpcm provider task ones iteration search --name 测试
# 需要 JSON 时使用：
mpcm provider task ones iteration list --formt-json
# 迭代和工作项类型命令可用 --project 指定其他项目 ID
```

工作项类型列表默认使用已连接项目，并自动读取所有分页。迭代查询默认使用已连接项目，ONES 最多返回 50 条；结果较多时可按名称缩小范围。可在每个命令后添加 `--help` 查看参数。

归档迭代时，CLI 会拒绝存在在途写入的归档，重新检查所有任务均已完成，然后保存包含功能清单、设计说明和章节正文的快照。Task Provider 确认归档后，CLI 删除该迭代的活动设计和章节关联文件。ONES 中映射为 `done` 的任务视为完成，归档时保留原工作项。

```sh
mpcm iteration archive check sprint-1
mpcm iteration archive sprint-1
mpcm iteration archive status sprint-1
mpcm iteration archive show sprint-1
```

如果中断后锁仍被占用，用 `mpcm iteration archive lock sprint-1` 查看会话。待锁到期并确认原进程已停止、在途请求和数据均已核对后，使用 `mpcm iteration archive recover sprint-1 --session SESSION --actor USER --reason REASON --confirm-reconciled` 恢复锁，再运行同一个归档命令。已保存的归档阶段会继续冻结写入，重试时从该阶段继续。

Shell 补全由 Cobra 提供，运行 `mpcm completion --help` 查看 Bash、Zsh、Fish 和 PowerShell 的安装方式。Provider 的连接名称和选项也支持补全；例如输入 `mpcm provider task connect ` 后按 Tab。使用 `mpcm provider task --help` 查看连接入口和 Provider 专属命令，使用 `mpcm provider task connect ones --help` 查看连接选项。

对于 ONES 等支持远端迭代的任务 Provider，连接 Task Provider 后即可创建本地迭代并绑定已有的远端迭代 ID。绑定需要协调锁防止与归档并发；默认使用当前 Git 仓库，也可显式指定其他协调仓库。多机协作必须使用所有参与者共同访问的同一个仓库；不同克隆不会自动共享协调状态。


```sh
mpcm iteration create sprint-1 --name '迭代一'
mpcm iteration bind sprint-1 --provider-iteration ONES_SPRINT_ID
mpcm iteration binding sprint-1
mpcm iteration current sprint-1
mpcm task create --title '实现功能'
```

映射按任务 Provider 命名空间隔离，保存在 Storage Provider 中；不同协作者应共享同一存储。绑定只记录标识，不创建或验证远端迭代；同一命名空间内映射不可修改，远端迭代不能绑定多个本地迭代。ONES 创建任务要求先绑定，并将远端 ID 作为所属迭代字段传入；YAML Provider 仍使用本地迭代归属，不要求绑定。使用 `mpcm task sync` 可将绑定迭代内的 ONES 子任务关联到本地迭代；同步只增不删，可重复执行，任务的内容和状态仍以 ONES 为准。

## 统一任务状态

CLI 与所有 Task Provider 使用 `todo`（待处理）、`doing`（进行中）和 `done`（完成）；`task transition --from/--to` 使用这些值。`done` 不可继续修改。YAML 原有状态和数据无需迁移，仍只允许 `todo → doing → done`。Provider 必须返回这些状态，并依据相同映射判断完成。

ONES 读取时将 `to_do`、`in_progress`、`done` 类别分别映射为统一状态；配置的状态 ID 映射优先。使用 `mpcm provider task ones status list` 查看项目状态 ID，并通过连接命令重复传入 `--status-map ID=todo|doing|done` 指定映射（每次重连均须传入全部自定义映射）；`mpcm provider task ones status mappings` 可查看已配置的映射。例如：

```sh
mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID --token-file /absolute/path/to/token \
  --status-map PLANNING_ID=todo --status-map DESIGN_ID=doing --status-map CLOSED_ID=done
```

ONES 流转时所有当前可执行工作流的目标状态都必须有显式映射；映射到目标统一状态的工作流必须恰好有一个，缺失或歧义时不会选择工作流。多种 ONES 状态可映射到同一统一状态，但 CLI 不能表达同一统一状态内部的流转。当多个工作流均映射到目标统一状态时，错误会列出候选 ID；核对后可使用 `task transition --ones-workflow ID` 明确选择，所选工作流仍须从当前状态出发且映射到目标状态。历史配置仍可读取 ONES 的已知类别；原来使用 ONES 状态 ID 作为 `--from/--to` 的调用需要改用统一状态。映射未知类别时会报错而非猜测。

## 任务层级

创建任务时使用 `--parent` 指定同一迭代中的上级任务；子任务可以继续作为上级，一个任务也可以有多个直接子任务：

```sh
mpcm task create --title '父任务'
mpcm task create --title '子任务' --parent PARENT_ID
mpcm task create --title '更深一层' --parent CHILD_ID
mpcm task children PARENT_ID
mpcm task tree PARENT_ID
mpcm task tree
```

`task get` 和 `task context` 会显示直接上级；`children` 只列出直接子任务，`tree` 显示完整层级。父子关系在创建时确定，当前不支持修改上级。每个任务仍有独立状态和租约；迭代归档要求该迭代所有成员完成，归档快照保留上级 ID。YAML Provider 不设层级深度上限。ONES 使用原生父工作项关系，其工作项类型配置和服务端可能限制可创建的层级；服务端拒绝时 CLI 会返回错误。

## ONES 需求驱动的工作流程

先使用 `--issue-type-name 子任务` 连接 ONES，并将本地迭代绑定到 ONES 迭代。已有设计时，通过 `mpcm task create` 创建顶层任务会自动创建并复用当前迭代的承载需求；通过 `--parent` 创建下级任务时使用指定的本地父任务。承载需求映射按迭代和 Provider 命名空间保存在 Storage Provider 中，多人协作需共享该存储。

当 ONES 迭代已有需求时，读取需求标题和完整描述，Agent 可据此整理设计：

```sh
mpcm provider task ones requirement list --iteration ONES_SPRINT_ID
mpcm provider task ones task create --iteration ONES_SPRINT_ID \
  --requirement REQUIREMENT_ID --title '实现功能' --description '实现说明'
mpcm iteration current sprint-1
mpcm task sync
```

专属创建命令要求 ONES 迭代已绑定到活动的本地迭代，并确认需求属于该项目和迭代；它使用本地迭代协调锁，创建后不会自动加入 CLI 任务清单，需执行 `task sync`。同步在读取全部结果成功后逐项关联，不删除现有任务；部分关联失败时先检查协调锁并按恢复流程处理，再重试。ONES 查询最多 1000 条，超过时会报错而非静默遗漏。

## Task Provider 自检与 ONES 工作流配置

`mpcm provider task check` 对当前 Task Provider 做只读自检；发现问题时返回非零状态，输出 `issues`。`unverified` 列出不能验证的部分。ONES MCP 只提供具体工作项当前状态可执行的流转，不能只读获取完整流转图；可用 `mpcm provider task check --requirement REQUIREMENT_ID` 检查该需求当前状态的下一步，其余状态仍报告为未验证。加 `--formt-json` 获取结构化结果。

ONES 使用 `planning`、`design`、`approved`、`development` 和 `development_done` 表示业务步骤，默认分别对应“待规划”、“方案设计中”、“方案评审通过”、“研发中”和“研发完成”。查看步骤和配置：

```sh
mpcm provider task ones workflow show
mpcm provider task ones workflow set-status --step design --name '设计准备'
mpcm provider task ones workflow set-route --from '待规划' --to '方案评审通过' --via '设计准备' --via '审批中'
mpcm provider task check --requirement REQUIREMENT_ID
```

`set-route` 按名称精确匹配起点和终点，重复 `--via` 指定顺序；省略 `--via` 表示直接流转。每一步执行前都重新核验 ONES 唯一可执行工作流，失败可能已到达中间状态，需要查看错误及远端状态后恢复。配置只保存在本地 Provider 连接，不修改 ONES 项目设置；重连同一 ONES 项目保留该配置，切换项目时使用该项目的默认配置。任务状态的 `--status-map` 与上述需求步骤映射是不同配置。

ONES 一级子任务通过 CLI 流转到 `done` 后，Provider 查询该需求下所有直接一级子任务；全部完成时将需求从配置的 `development` 流转到 `development_done`。查询与 ONES 外部写入并非原子操作，其他客户端并发操作可能影响结果。子任务完成但需求检查失败时，先核对任务、需求与协调锁，处理保留的恢复状态，再用 `mpcm provider task ones requirement reconcile --iteration ONES迭代ID --requirement 需求ID` 重新检查；该操作不会完成子任务。

### 自动完成上级任务

通过 `task transition --to done` 完成任务后，CLI 查询该任务上级的全部直接子任务；若全部完成，会自动领取上级租约并推进上级状态，并继续逐级检查。上级为 `todo` 时先流转到 `doing` 再流转到 `done`。ONES 外部需求由 ONES Provider 的需求状态逻辑处理；普通上级任务必须属于当前本地迭代。查询不完整、上级被领取或后端不允许所需流转时不会强行完成上级；已完成的子任务保持完成。

如果上推中断，先按错误信息核对任务与租约，并处理任何保留的迭代锁；若输出包含 `recovery` 凭证，请妥善保存并按租约恢复流程核对在途请求。核对后从已完成的子任务重试：

```sh
mpcm task cascade CHILD_TASK_ID --actor USER
```

ONES 上级任务若有多个映射到 `done` 的可执行流转，CLI 不会猜测；可在 `task transition` 或 `task cascade` 上使用 `--parent-ones-workflow WORKFLOW_ID` 明确选择上级完成流转。该 ID 应适用于本次上推中需要完成的各级 ONES 上级任务。

同一迭代的 CLI 写入使用迭代协调锁；其他客户端直接修改后端时，读取子任务与完成上级不是跨系统原子事务。
