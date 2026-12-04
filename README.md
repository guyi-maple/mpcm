# mpcm

mpcm 提供设计与任务管理 CLI，供开发者和 Agent 使用。连接 provider 后，日常命令不需要指定 provider 或存储路径：

```sh
git init --bare /tmp/mpcm-coordination.git
mpcm provider task connect yaml --path /tmp/mpcm-tasks.yaml
mpcm provider coordination connect git --path /tmp/mpcm-coordination.git
mpcm provider storage connect file --path /tmp/mpcm-storage
mpcm iteration create sprint-1 --name '迭代一'
mpcm iteration current sprint-1
mpcm task create --title '实现接口'
mpcm task list
mpcm task lease claim 1 --owner agent
# 使用返回的 credential 和 fence 执行 task transition；完成后执行 task lease release
```

连接命令将 provider 名称后的选项交给该 provider 处理；省略 `--path` 时，当前的 YAML 和 Git provider 会提示输入路径。验证成功后才保存配置。

连接后，`mpcm provider task --help` 和 `mpcm provider coordination --help` 和 `mpcm provider storage --help` 显示当前 provider 自己提供的命令；例如 `mpcm provider task info` 查看当前任务 provider 的配置。`connect <名称> --help` 显示该 provider 的连接选项。

连接配置保存在当前目录的 `.mpcm/providers.yaml`，跨命令生效；重新运行 connect 可切换对应 provider。路径在连接时转成绝对路径。也可设置 `MPCM_CONFIG` 指定配置文件位置。Git 协调仓库须事先创建，所有协作的 CLI 须使用同一个仓库。

YAML 任务文件首次创建任务时生成，整体重写时不保留手工注释。设计与任务章节关联通过 Storage Provider 管理。`file` 实现将数据分别保存在指定目录的 `design.yaml` 和 `designrefs.yaml`；不显式连接时默认使用配置文件所在目录；可通过 `design put` 保存设计、通过 `task refs` 关联章节。任务状态更新需要有效租约；异常恢复前应确认在途请求已结束并核对任务状态。 多机器协作时需确保这些本地文件使用相同的共享存储；Git 协调仓库不会同步设计和章节关联。

命令通过参数和普通文本文件接收输入，`-` 表示标准输入；结果写入标准输出，错误写入标准错误并返回非零状态。查看 `mpcm --help` 和子命令帮助获取参数。构建及测试：`go build ./cmd/mpcm`，`go test ./...`。具体契约见[技术方案](doc/architecture.md)。

ONES Task Provider 可以通过 `mpcm provider task connect ones --project PROJECT_ID --issue-type TYPE_ID --token-file /absolute/path/to/token` 配置；`--url` 默认为 ONES MCP 地址。Token 文件须仅当前用户可访问，项目配置只保存文件路径。连接时会只读检查项目工作项类型和字段。状态使用 ONES 状态 ID，版本使用 `serverUpdateStamp`。

连接 ONES Task Provider 后，可使用 provider 专属只读命令：

```sh
mpcm provider task project search --name MPCM
mpcm provider task issue-type list
# 可用 --project 指定其他项目 ID
```

工作项类型列表默认使用已连接项目，并自动读取所有分页。可在每个命令后添加 `--help` 查看参数。

归档迭代时，CLI 会拒绝存在在途写入的归档，重新检查所有任务均已完成，然后保存包含功能清单、设计说明和章节正文的快照。Task Provider 确认归档后，CLI 删除该迭代的活动设计和章节关联文件。ONES 以「已关闭」为完成状态，保留原工作项。

```sh
mpcm iteration archive check sprint-1
mpcm iteration archive sprint-1
mpcm iteration archive status sprint-1
mpcm iteration archive show sprint-1
```

如果中断后锁仍被占用，用 `mpcm iteration archive lock sprint-1` 查看会话。待锁到期并确认原进程已停止、在途请求和数据均已核对后，使用 `mpcm iteration archive recover sprint-1 --session SESSION --actor USER --reason REASON --confirm-reconciled` 恢复锁，再运行同一个归档命令。已保存的归档阶段会继续冻结写入，重试时从该阶段继续。
