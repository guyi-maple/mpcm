# 使用指南

## 安装与卸载

macOS 和 Linux 用户可使用根目录的 `install.sh` 安装最新 Release；脚本将 `mpcm` 放在 `~/.local/bin`，将 skill 放在 `~/.agents/skills/mpcm`，并校验发布包的 SHA-256。使用 `uninstall.sh` 卸载 CLI 和 skill，项目数据保留。脚本可以先下载和审阅再运行。

Windows 用户从 [GitHub Releases](https://github.com/guyi-maple/mpcm/releases/latest) 选择 `mpcm-setup-windows-amd64.exe` 或 `mpcm-setup-windows-arm64.exe`，双击安装并重新打开终端。可在系统设置的应用列表中卸载；项目数据保留。安装程序未签名，Windows 可能提示发布者未知。

从源码构建需要 `go.mod` 指定的 Go 版本：

```bash
go build -o mpcm ./cmd/mpcm
go test ./...
```

## 创建本地项目

可以直接让 Coding Agent 使用 mpcm skill 根据需求或现有设计生成项目定义、迭代设计和任务。手动操作时，先准备以下三个文件。完整字段说明见[文件格式](../skills/mpcm/references/schemas.md)。

`project.yaml`：

```yaml
schemaVersion: 1
id: example
name: 示例项目
objective: 实现示例服务
technology:
  language: Go
constraints: []
iterations:
  - id: core
    name: 核心迭代
    dependencies: []
```

`design.md`：

```markdown
## 接口设计
<!-- pcm:section=api -->
提供一个健康检查接口。
```

`tasks.yaml`：

```yaml
schemaVersion: 1
iterationId: core
tasks:
  - id: CORE-001
    title: 实现健康检查
    description: 实现并验证健康检查接口
    priority: normal
    dependencies: []
    designRefs:
      - iteration: core
        section: api
    acceptanceCriteria:
      - 接口按约定返回结果
```

在目标项目目录执行：

```bash
mpcm connect file
mpcm init --file project.yaml
mpcm iteration import core --design design.md --tasks tasks.yaml
mpcm validate
mpcm task list
mpcm task context CORE-001
```

导入后，CLI 在 `.project/` 中维护项目定义、设计、任务索引和独立任务文件。新建迭代可使用 `mpcm iteration create --name <名称>`，或指定本地 ID：`mpcm iteration create <ID> --name <名称>`。创建或导入迭代会设置当前迭代；使用 `mpcm iteration current` 查看，`mpcm iteration use <ID>` 切换。

## 连接 ONES

在项目目录执行 `mpcm connect ones.cn`，按提示输入 ONES MCP token 并选择项目。token 保存在 `~/.mpcm/provider/ones-mcp.token`，项目连接配置保存在工作区。重新执行连接命令可重新选择项目。

```bash
mpcm iteration list
mpcm iteration create --name <名称> --start YYYY-MM-DD
mpcm task list --iteration <远端迭代ID> --format json
mpcm task create --iteration <远端迭代ID> --title <标题> --description <描述>
```

远端创建可附带 `--end YYYY-MM-DD`；远端生成迭代 ID，因此不能指定本地 ID。创建下级任务可在 `task create` 中指定 `--parent <父任务ID>`。顶层任务映射为 ONES 需求，下级任务映射为子任务。列表支持统一状态筛选及分页，查询帮助请运行 `mpcm task list --help`。

要将远端迭代任务同步到本地设计，先在已初始化的本地项目中准备迭代，再绑定远端迭代：

```bash
mpcm iteration bind <本地迭代ID> <远端迭代ID>
mpcm iteration sync <本地迭代ID>
```

同步后，Agent 可以依据远端任务描述整理设计，也可以分析现有设计并关联任务。设计章节引用保存在本地，不写入远端描述；待规划需求在关联后会尝试依次进入方案设计中和方案评审通过。引用可通过 `mpcm task refs-set` 或 `mpcm task refs-batch` 更新；完整设计和任务计划可通过 `mpcm iteration apply-plan` 提交。具体输入和安全流程见 [mpcm skill](../skills/mpcm/SKILL.md)。

批量创建工作项使用 `mpcm task create-batch --iteration <远端迭代ID> --file <任务计划YAML> --receipt <回执文件>`，重复执行须复用同一回执。如果请求结果未知或回执包含 `inFlight`，先查询远端核实，避免重复创建。当前批量创建对依赖、负责人、优先级和外部父任务有约束，详见 skill。

## 任务与上下文

```bash
mpcm task list --status pending --format json
mpcm task get <任务ID>
mpcm task dependencies <任务ID>
mpcm task context <任务ID>
mpcm task claim <任务ID> --actor <执行者>
mpcm task workflows <任务ID>
```

文件 provider 使用领取返回的 `sessionId` 管理会话和租约，续租及状态更新需要相应会话信息。ONES 按远端状态领取，不创建远端租约；开发中的任务默认不能领取，显式 `--force` 可强制领取。各命令的参数以 `--help` 为准。

`task context` 返回任务及其直接依赖相关的设计章节。上下文预算使用完整 JSON 输出的 UTF-8 字节代理估算，不等同于模型实际 token 数。文件 provider 支持在确认会话仍持有之前正文时，结合 `--known-manifest` 和 `--reuse-known` 省略未变化章节。

## 共享文件状态

在已初始化项目的主 Git worktree 执行 `mpcm state migrate`，可将本地 `.project` 复制到共享状态 worktree，并保留原目录作为备份。同一仓库的关联 worktree 可访问共享状态。用 `mpcm sync` 显式提交并同步 `mpcm/state` 分支；新克隆可使用 `mpcm state attach` 连接已有状态。`mpcm sync --check --no-interactive` 可在不提交或推送的情况下检查远端读取和配置。

同步只允许快进；分叉或推送失败需要人工处理。状态数据可能包含任务描述和证据，同步前应确认其适合提交到远端。同一机器上的工作区锁不提供跨机器实时互斥。

## 能力与一致性边界

- 统一的命令和字段不代表所有 provider 都支持相同操作。ONES 暂不支持续租、下一任务、指派、恢复和批量状态更新；状态流转到 `review` 或 `completed` 所需证据尚不能验证，会拒绝执行。
- 文件 provider 的强制领取不可用。ONES 的状态检查和领取更新不是原子锁；结果未知时应重新读取，不盲目重试。
- ONES 迭代列表最多返回 50 条；结果的 `complete` 字段表明是否能确认返回完整。任务分页游标绑定结果快照，数据变化后需重新查询。
- 文件和 ONES 的批量创建计划及重试语义存在差异。同步不会自动删除本地保留的任务，冲突需要核查。
- 当前章节引用在本地维护；CLI 不提供跨机器的实时领取锁，也不会自动处理 Git 分叉。
