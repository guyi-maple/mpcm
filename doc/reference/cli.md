# CLI 命令参考

用 `mpcm --help`、`mpcm COMMAND --help` 和更深层子命令帮助获取当前版本完整参数。表中的 `ID` 为本地标识，ONES 专属命令中的远端标识另见 [ONES 命令](ones-cli.md)。

## 全局选项

| 选项 | 作用 |
| --- | --- |
| `--iteration ID` | 为一次任务或设计操作选择本地迭代 |
| `--formt-json` | 输出机器可读 JSON；注意选项名的拼写 |
| `--help` | 显示命令帮助 |

默认输出终端文本。错误写入 stderr，退出状态非零。操作部分成功时 stdout 可能包含已完成任务或恢复凭证；不要将非零退出码等同于“没有写入”。

## Provider 与工具

| 命令 | 用途 |
| --- | --- |
| `provider task connect yaml\|ones\|jira` | 指定 YAML 任务文件或连接远端 Provider。默认使用当前目录的 `.mpcm/tasks.yaml` |
| `provider task info` / `provider task check` | 查看连接 / 通用只读自检；ONES 指定需求检查使用 `provider task ones check --requirement ID` |
| `provider coordination connect git` / `info` | 配置 / 查看 Git 协调 |
| `provider storage connect file` / `info` | 配置 / 查看文件存储 |
| `provider task ones ...` / `provider task jira ...` | Provider 专属查询和工作流配置 |
| `completion bash\|zsh\|fish\|powershell` | 输出对应 Shell 的补全脚本 |
| `version` | 输出版本 |

连接参数用 `mpcm provider task connect ones --help` 等查看。补全安装说明用 `mpcm completion --help` 查看。

## 迭代和设计

| 命令 | 用途 |
| --- | --- |
| `iteration create ID --name NAME` | 创建本地迭代 |
| `iteration list` / `current ID` | 列表 / 保存默认选择 |
| `iteration bind ID --provider-iteration ID` / `binding ID` | 绑定 / 查看远端迭代 |
| `iteration add-task ITERATION TASK` | 关联已有任务 |
| `iteration archive check\|run\|show\|status\|lock ID` | 检查、运行、读取快照、查看阶段或锁 |
| `iteration archive recover ID` | 确认核对后恢复迭代锁 |
| `design get` | 读取当前迭代设计 |
| `design put --overview FILE [--section ID=FILE ...]` | 整体替换设计 |

`iteration archive ID` 也可直接执行归档。恢复选项和副作用见[归档与恢复](../guides/archive-and-recovery.md)。

## 任务

| 命令 | 用途 |
| --- | --- |
| `task create --title TEXT` | 不带 `--parent` 创建需求；带父需求 ID 创建直接子任务，可选 `--description` 或 `--description-file` |
| `task sync` | 同步绑定远端迭代的需求和子任务，刷新本地快照并保留现有成员 |
| `task list` / `get ID` / `context ID` | 从本地快照读取列表 / 详情 / 任务及关联设计 |
| `task hierarchy-limit` | 查看所选 Provider 的任务层级能力 |
| `task children ID` / `tree [ID]` | 直接子任务 / 层级 |
| `task refs ID` | 在租约下整体替换章节引用 |
| `task transition ID` | 在租约下使用版本和统一状态流转 |
| `task cascade ID --actor USER` | 从已完成子任务重试完成父需求 |
| `task lease claim\|get\|renew\|release` | 领取、查看、续租、释放 |
| `task lease recover\|finish-recovery` | 启动并完成任务租约恢复 |

`task transition` 需要 `--actor`、`--from`、`--to`、`--version`、`--credential`、`--fence`。有多个候选工作流时使用所选 Provider 的专属配置；见 [ONES 工作流](../guides/ones-workflows.md)、[Jira Cloud](../providers/jira.md)和[任务与层级](../guides/tasks-and-hierarchy.md)。
