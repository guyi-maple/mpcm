# Provider、迭代与设计

未显式配置 Task Provider 时，使用 YAML，任务文件为当前目录的 `.mpcm/tasks.yaml`。按需通过 `mpcm provider task info`、`mpcm provider task check`、`mpcm provider coordination info` 和 `mpcm provider storage info` 检查配置。连接命令分别为 `provider task connect yaml|ones|jira`、`provider coordination connect git`、`provider storage connect file`；用各子命令的 `--help` 获取参数。常用连接参数：YAML 使用 `--path FILE`，文件存储使用 `--path DIR`，Git 使用 `--path REPO`（省略时为当前仓库）。YAML 和文件存储省略路径时会提示输入，JSON 模式须显式指定。多机协作需要共享实际协调仓库和数据，独立克隆不会共享协调状态；外部直接写入不受 MPCM 租约保护。

配置默认位于当前目录 `.mpcm/providers.yaml`，可通过 `MPCM_CONFIG` 指定；配置也保存当前迭代。`MPCM_CONFIG` 只控制配置文件的位置。默认文件存储位于当前目录的 `.mpcm-local/`。

用 `iteration list --formt-json` 查找迭代。优先使用用户明确指定的迭代，其次使用配置的 `current_iteration`；缺少当前迭代时，可使用唯一的活动迭代。多个活动迭代无法确定时，列出名称请用户选择。设计写入请求在默认 YAML 模式下没有活动迭代时，可用设计名称创建本地迭代。使用 `--iteration ID` 将操作限定在选中的迭代。

使用 `iteration create ID --name NAME` 创建本地迭代，`iteration list` 查看，`iteration current ID` 设置默认值；任务和设计操作可使用 `--iteration ID`。`iteration bind ID --provider-iteration REMOTE_ID` 绑定已有远端迭代，`iteration binding ID` 查看；绑定需要协调 Provider，不验证远端 ID，保存后不可修改。同一命名空间内远端迭代不能重复绑定。`iteration add-task ITERATION TASK` 关联已有任务，子任务的本地上级须先关联。

`design get` 读取设计；`design put --overview FILE --section ID=FILE` 保存总体设计及可重复的章节参数。此操作整体替换设计，未提供的章节不会保留。根据任务引用章节时，遵循 [任务工作流](tasks.md) 的租约和版本要求。设计保存与任务关联不是事务，失败后检查并修复已有结果。
