# mpcm

mpcm（Project Context Manager）是面向 Coding Agent 和开发者的本地项目上下文与任务管理工具，由 Go CLI 和可安装的 skill 组成。项目仍处于早期开发阶段；接口和数据格式可能变化。

## 设计目标

- 将项目目标、技术选型、迭代设计、任务和依赖组织为可审查的文件，帮助跨会话延续开发工作。
- 用确定性的 CLI 管理任务状态与依赖，提供版本检查和本地协作能力。
- 按任务提供必要的设计上下文，减少反复读取完整项目文档的开销；合成基准及其局限见 [基准报告](BENCHMARK.md)。
- 独立于具体模型和 Coding Agent；CLI 不调用大模型，只有用户显式执行同步时才向配置的 Git 远端传输状态数据。

详细方案和未来契约见 [技术设计文档](project-context-manager-design.md)。该文档包含规划内容，不代表所有功能均已交付。

## 当前架构

```mermaid
flowchart TD
    User[开发者 / Coding Agent] --> Skill[mpcm skill]
    User --> CLI[mpcm CLI]
    Skill --> CLI
    CLI --> App[应用服务与领域规则]
    App --> Context[设计章节和任务上下文]
    App --> Repo[仓储和工作区锁]
    Repo --> Files[.project：YAML 定义、单任务状态与 Markdown 设计]
    Files --> Git[Git 版本管理]
```

项目定义、任务索引、单任务状态和证据均保存在 `.project/` 中。每个任务使用 `task-<ID>.yaml`，可通过 Git 或文件复制恢复状态；本地锁不提供跨机器实时互斥。CLI 只有在显式执行 `mpcm sync` 时才提交和推送状态分支。

## 功能状态

| 功能 | 状态 | 说明 |
| --- | --- | --- |
| 项目初始化、查看和更新；迭代列表与导入 | 已实现 | 导入使用操作日志恢复中断的多文件写入 |
| 任务查询、状态更新、批量更新和项目状态汇总 | 已实现 | 支持分页、版本检查与多文件操作恢复；冲突需显式处理 |
| 任务依赖、下一任务、领取与回收 | 已实现 | 同一工作区支持领取、续租、会话校验和过期回收；不同工作区不共享锁 |
| 设计章节读取、完整设计替换、任务上下文 | 部分实现 | 支持读取章节、组装上下文、校验哈希及完整设计替换 |
| 安装 skill、macOS / Linux / Windows 发布包 | 已实现 | 发布由推送 Git 标签触发，提供 amd64 和 arm64 包；Windows 另提供图形安装程序 |
| 关键词搜索、增量上下文、输出统计 | 已实现 | 搜索分页；仅在显式确认且章节哈希匹配时省略旧内容 |
| 章节局部修改、任务新增 | 未实现 | 计划中的功能 |
| 状态分支同步 | 部分实现 | 可显式同步 Git 状态分支；分叉需人工处理，不提供跨机器实时锁 |
| 交接记录、远程协调与自动冲突处理 | 未实现 | 跨机器冲突需人工处理 |
| 性能基准与 skill 参考 | 部分实现 | 已有合成基准；不保证实际 token 或费用节省比例 |
| 远程协调和跨机器任务锁 | 未实现 | 属于后续扩展 |

## 安装和卸载

### macOS / Linux

在 macOS 或 Linux（amd64 / arm64）上，安装最新 GitHub Release：

```bash
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/main/install.sh | sh
```

脚本校验发布包的 SHA-256，将 `mpcm` 安装到 `~/.local/bin`，并将 Release 中的 skill 安装到 `~/.agents/skills/mpcm`。请确保 `~/.local/bin` 在 `PATH` 中；skill 是否自动发现取决于所用 Agent。重新运行会更新程序并覆盖同名 skill 文件。

卸载程序和 skill：

```bash
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/main/uninstall.sh | sh
```

### Windows

支持 Windows amd64 / arm64，无需管理员权限。前往 [GitHub Releases](https://github.com/guyi-maple/mpcm/releases/latest)，根据系统架构下载对应的安装程序：

- `mpcm-setup-windows-amd64.exe`：Intel 或 AMD 64 位 Windows。
- `mpcm-setup-windows-arm64.exe`：ARM64 Windows。

双击安装程序并按向导操作。安装程序默认将 `mpcm.exe` 放在 `%LOCALAPPDATA%\Programs\mpcm`，并安装 skill 到 `%USERPROFILE%\.agents\skills\mpcm`；安装时会把程序目录加入当前用户的 PATH。安装完成后重新打开终端，再运行 `mpcm --help`。已有终端通常不会自动更新环境变量。

在 Windows“设置 → 应用”中卸载 mpcm。卸载程序只移除它添加的 PATH 条目，保留原有 PATH 项和项目数据。若通过旧的脚本或 ZIP 安装过 mpcm，旧版位于 `%USERPROFILE%\.local\bin`，可能在 PATH 中优先于新版；请先卸载旧版或调整 PATH 顺序。

安装程序随新标签的 GitHub Release 生成，并包含在 `SHA256SUMS` 中。安装程序目前未进行代码签名，Windows 可能显示发布者未知或 SmartScreen 提示；可以先核对发布包的 SHA-256。

所有平台卸载都不会删除项目的 `.project` 或 `.mpcm-state` 数据。Linux 和 macOS 的安装及卸载脚本可先从仓库下载、审阅后在本地运行。

## 基本使用

### 让 AI 编码工具管理项目

在目标项目中启用或调用 `mpcm` skill，向 AI 编码工具描述项目目标、主要需求和已知约束。例如：

> 使用 mpcm 管理这个项目。请结合现有代码，把项目拆分为迭代和可验收的任务，初始化工作区并检查定义。

skill 会指导 AI 检查仓库、梳理目标和依赖，自动生成项目定义、迭代设计及任务文件，再调用 `mpcm init`、`mpcm iteration import` 和 `mpcm validate`。对于无法从现有信息确定的关键决策，AI 会向你确认。你不需要手动编写 `project.yaml` 或 `tasks.yaml`；生成后的定义保存在项目的 `.project/` 中，可以审阅和版本管理。

已有总体设计时，skill 会指导 AI 按任务拆分相关设计章节，并让任务引用自己需要的章节，避免在各迭代复制完整设计。`mpcm task context <任务ID>` 返回项目目标、技术选型与约束，以及当前任务和直接依赖任务引用的设计章节；共享章节去重并用 `taskIds` 标明引用来源。已有工作区的宽泛引用需要调整定义后才会变得精简。

后续可以直接向 AI 提出“查看当前进度”“选择下一项可执行任务”或“继续实现指定任务”。skill 会指导它查询任务和必要上下文、领取任务并根据实际结果更新状态。

### 直接查看进度

也可以在项目目录使用 CLI 查看结果：

```bash
mpcm project info
mpcm iteration list
mpcm status
mpcm task list --iteration <迭代ID>
mpcm task get <任务ID>
mpcm task next
```

文件 provider 领取任务后需保存返回的 `sessionId`；续租和状态更新使用该会话。ONES provider 按远端状态领取，不使用远端租约。

CLI 默认输出适合终端阅读的文本；脚本和 Agent 可使用 `--format json` 获取结构化输出。使用 `mpcm --help` 或 `mpcm task --help` 查看命令；在其他目录操作时可用 `--root` 指定项目目录。任务上下文预算采用完整 JSON 输出的 UTF-8 字节代理估算，并非模型实际 token 数。

### 搜索、增量上下文和统计

```bash
mpcm search --query "关键词" --limit 20 --format json
mpcm stats --format json
```

搜索返回任务或设计章节的有限片段；使用返回的 `nextCursor` 和相同的搜索条件获取下一页。`stats` 汇总本地 CLI 标准输出的字节数，并以 UTF-8 字节数作为 token 代理，不能用于计算实际模型费用。统计仅记录时间、命令路径和字节数，保存在本机 `.project/locks/` 中，不记录参数或输出内容，也不会随状态同步；记录失败不会影响命令执行，清理锁目录会清除统计。

若当前会话仍完整持有此前读取的章节内容，可从上次 JSON 结果的 `data.sections` 制作清单：

```json
{"schemaVersion": 1, "sections": [{"iteration": "core", "section": "api", "hash": "sha256:..."}]}
```

将实际章节哈希写入文件后运行 `mpcm task context ID --known-manifest manifest.json --reuse-known`。两个参数必须同时提供；只有哈希匹配的章节正文才会被省略，`omitted` 列出省略项。新会话或不能确认旧正文仍可用时，应直接使用完整上下文，不使用增量选项。

### 旧工作区

当前版本使用精简的任务索引和独立任务文件。遇到旧格式或缺失索引时，命令会报错，不会自动覆盖或删除数据。请先备份整个 `.project`；旧工作区不自动迁移，需要在新的空目录重新初始化并导入项目及迭代定义，原有运行状态不会自动恢复。不要在未备份时删除旧工作区。

## 跨开发分支共享状态

在已初始化项目的主 worktree 中执行：

```bash
mpcm state migrate
```

命令会复制并验证现有 `.project`，在主 worktree 的 `.mpcm-state/` 下创建当前 Git 仓库的关联 worktree，并创建 `mpcm/state` 分支；原 `.project` 保留为备份。迁移后同一 Git 仓库的关联 worktree 自动访问这一共享目录和同一把本地锁。请将代码分支中已跟踪的 `.project` 移除，并加入忽略规则，避免旧副本误导开发者。不要删除共享目录中的 `.project/locks`，运行中的会话依赖它。

新克隆仓库后，先在仓库目录连接远端状态，之后才能查看或同步进度：

```bash
mpcm state attach
mpcm status
mpcm sync
```

使用 `mpcm sync` 将共享状态提交并与 `origin` 的 `mpcm/state` 分支同步。同步只允许快进；远端分叉或推送失败时保留本地提交并报错，需要显式处理冲突。不会修改代码分支或其暂存区。另一台机器可运行 `mpcm state attach` 从已存在的远端状态分支创建本地共享副本；如果本地存在 `.project`，连接会拒绝执行；先备份并协调旧数据，避免遗漏本地修改。

认证交给 Git 已配置的凭据助手或 SSH：在交互终端中，Git 可以调用凭据助手、系统认证窗口或提示输入；mpcm 不保存用户名或密码。没有交互终端时自动禁用提示，也可显式运行 `mpcm sync --no-interactive`，适合 Agent 和 CI。`mpcm sync --check` 只检查远端可读性、状态分支和凭据助手配置，不提交、fetch 或推送；它不能证明有推送权限。`--check` 可与 `--no-interactive` 组合。第三方凭据助手应遵守 Git 的非交互配置。

同步前应确认状态数据适合提交到远端；命令不会自动筛除任务定义和证据中的敏感内容。此方案只协调同一仓库关联 worktree 的本地会话，不提供跨机器的实时领取锁。各机器离线修改可能造成分叉，Git 同步不会阻止重复领取。

## 从源码开发

需要与 `go.mod` 相符的 Go 版本：

Windows 可在 PowerShell 中执行以下命令；测试中的 Git 同步与 worktree 场景需要安装 Git 并加入 `PATH`。原生 Windows 验证结果及边界见 [开发记录](DEVELOPMENT.md#windows-验证2026-12-03)。

```bash
go test ./...
go run ./cmd/mpcm --help
go run ./cmd/mpcm status
```

Windows 本地构建：

```powershell
go build -o mpcm.exe ./cmd/mpcm
.\mpcm.exe --help
```

本仓库的开发任务和运行状态保存在共享状态 worktree 的 `.project/` 中，使用 `mpcm sync` 显式同步。更多进度信息见 [DEVELOPMENT.md](DEVELOPMENT.md)。

## 许可证

[MIT License](LICENSE)

### 替换迭代设计

使用 `mpcm iteration hashes ITERATION --format json` 获取当前 `designHash` 和 `tasksHash`，再运行 `mpcm iteration replace-design ITERATION --design design.md --tasks tasks.yaml --expected-design-hash HASH --expected-tasks-hash HASH`。任务文件采用导入时的完整任务定义格式；替换必须保留全部任务 ID，且只允许修改 `designRefs`。命令检查所有任务的设计引用，并保留任务状态；哈希过期时拒绝写入。任务定义哈希不包含运行状态。

### 当前用户与任务执行人

运行 `mpcm user set alice` 设置当前工作区的本地用户 ID，使用 `mpcm user show` 查看。信息保存在 `.project/locks/current-user.json`，由该目录的 Git 忽略规则排除，不随共享状态同步；清理锁目录会删除该信息。用户 ID 是本地声明，不是身份认证。

任务 YAML 可以添加 `assignee: alice`；已有待领取任务可运行 `mpcm task assign TASK-ID --user alice` 设置，传入 `--user ""` 清除。领取有执行人的任务时，本地用户 ID 必须与 `assignee` 完全一致；无执行人的任务不受此限制。`--actor` 仍是会话租约的标识，与当前用户 ID 分开使用。

### Provider 连接（开发中）

`mpcm connect file` 选择现有文件 provider；`mpcm connect ones.cn` 委托 ONES provider 检查其配置，然后保存选择。选择记录保存在当前工作区的 `.mpcm-local/provider`，目录中的忽略规则使它不随 Git 提交；没有记录时默认使用 `file`。`mpcm provider show` 显示当前选择。连接失败不会改变已有选择。

首次执行 `mpcm connect ones.cn` 时使用默认 MCP 地址 `https://mcp.ones.cn/mcp`，提示输入 ONES 的 MCP 手工 token（并非 OpenAPI token），然后通过 MCP 初始化和工具列表验证连接，搜索并选择项目，并尝试匹配工作项字段；目前尚未关联或同步 ONES 迭代；设计引用和验收条件没有可靠的内置对应字段时保持未映射。token 输入不回显，保存在 `~/.mpcm/provider/ones-mcp.token`；连接配置保存在当前工作区的 `.mpcm-provider.yaml`。已有配置或 token 会复用。MCP 服务地址及手工 token 的获取方式见 ONES 个人中心与 MCP 管理入口；当前只支持手工 token，尚不支持 OAuth 浏览器授权。

ONES 任务命令、项目选择及当前分支设计管理仍在开发中；选择 ONES 后，尚未接通的命令会报错，避免误用本地任务状态。旧的 OpenAPI 项目配置不会自动迁移；请备份旧配置后重新连接。

连接后可用 `mpcm provider tools NAME --format json` 查看 ONES MCP 工具的实时参数定义，或用 `mpcm provider projects [关键词] --format json` 只读搜索项目。ONES 服务每次最多返回 50 个项目；结果过多时请增加关键词。

在 ONES 模式下，可先运行 `mpcm provider projects [关键词] --format json`，再用 `mpcm provider select-project 项目ID` 选择项目；选择前会通过 MCP 验证项目可访问，项目 ID 存在当前工作区的 `.mpcm-provider.yaml`。`mpcm iteration design 迭代ID --full` 在 ONES 模式下读取当前工作区的 `.project/iterations/迭代ID/design.md`，可随当前代码分支管理。ONES 工作项可通过已接入的任务命令访问。

重新运行 `mpcm connect ones.cn` 可重新选择项目并匹配默认字段；向导未完成前不会修改已有项目配置。ONES 模式的 `mpcm iteration design` 读取当前工作区的设计文件；相应文件需要由 Git 跟踪才能随分支切换。

ONES 模式下，`mpcm task get 工作项UUID` 查询工作项；章节引用来自同步后的本地任务文件，而不写入远端描述。`mpcm task refs-set 工作项UUID --file refs.json` 修改本地引用，文件格式为 `[{"iteration":"core","section":"intro"}]`；`mpcm task refs-batch --file updates.json` 支持批量本地更新，数组各项包含 `id` 和 `refs`。添加引用后，待规划的需求会按实际可执行工作流依次进入方案设计中、方案评审通过；关联已保存但状态流转失败时命令会报告失败，重新运行可继续处理。同步时也会处理已有本地引用的需求。

`mpcm task claim 工作项UUID` 可领取状态为方案评审通过或待开始的任务。开发中、研发中或进行中任务默认拒绝；显式 `--force` 会将工作项负责人改为当前 ONES 用户，不创建远端租约。远端状态检查与更新不是原子锁；请求结果未知时先重新读取。ONES 不支持 `task renew`；`task transition <ID> --workflow <工作流ID>` 使用当前可执行工作流，不依赖租约。

### ONES 迭代同步

通过 `mpcm iteration list` 查询远端迭代，使用 `mpcm iteration bind <本地迭代ID> <ONES迭代ID>` 建立关联，再用 `mpcm iteration sync <本地迭代ID>` 同步任务。同步保留本地状态和远端已移除的任务；远端迭代外的父任务记录在 `remoteParentId`，不会被视为本地任务。同步冲突需先核查本地和远端变化。

AI 可以使用本地任务文件保存设计章节关联；将任务与设计匹配的分析由 Agent 完成。

连接 ONES 后，可使用 `mpcm task list --iteration <远端迭代ID>` 查询任务，使用 `mpcm task create --iteration <远端迭代ID> --title <标题> --description <描述>` 创建顶层需求，添加 `--parent <远端任务ID>` 创建子任务。创建操作不自动重试；若结果未知，应先查询远端确认。ONES 迭代列表最多返回 50 条；ONES 任务列表支持 `--status <远端状态ID>`、`--limit` 和 `--cursor`；游标绑定结果快照，数据变化后需要重新查询。

批量创建可使用 `mpcm task create-batch --iteration <远端迭代ID> --file <任务计划YAML> --receipt <回执文件>`。回执记录计划哈希、目标和已创建的工作项 ID；再次执行时必须沿用同一回执。网络异常后若回执包含 `inFlight`，需先到远端核实该任务创建结果，不能删除回执后直接重试。顶层任务创建为需求，下级任务创建为子任务。验收标准和范围写入描述，设计引用在创建前校验，保留在本地计划，不写入远端描述；当前不支持带依赖、指定负责人、非普通优先级或外部父任务的计划，会在写入前拒绝。

### 当前迭代

创建、导入或同步迭代成功后，CLI 会将当前迭代写入代码工作区的 `.mpcm-local/current-iteration.json`。该选择绑定当前 provider 和项目，不随共享状态同步。使用 `mpcm iteration current` 查看、`mpcm iteration use <ID>` 切换。`mpcm task list`、`task create`、`task create-batch`、`task next` 和 `task bulk-update` 在未指定 `--iteration` 时使用当前迭代；显式参数优先。文件模式下尚未设置当前迭代时，列表和下一任务保留原有的全项目查询行为。ONES 模式的当前迭代 ID 是远端 ID；切换项目后须重新选择。

ONES 前置依赖应使用有方向的工作项关联字段。`mpcm task dependency-field <字段ID>` 校验并设置当前项目使用的字段，`mpcm task dependencies <任务ID>` 查询依赖；同步会将该字段的依赖写入本地任务定义，并在本地与远端均发生变更时报告冲突。ONES 的通用“关联”是双向关系，不包含前置方向，不能直接作为依赖字段。
