# mpcm 原始技术设计与实施规范

> 历史规划：本文保留早期模块模型和预期方案，其中部分已被迭代、provider 及当前实现取代。当前行为请参阅[架构说明](architecture.md)和[使用指南](guide.md)。

> 版本：1.0（实施基线） | 交付对象：Codex、Claude Code 等 Coding Agent
> 本文是待实现的工程规范，不代表 CLI 已经实现或性能已经实测。

> **实施状态**：当前使用纯文件存储，每个任务独立保存定义与状态，不依赖 SQLite。本文包含目标设计和尚未实现的命令；当前可用功能以 README 和 CLI 帮助为准。

## 1. 项目目标与范围

构建一个独立于具体模型和 Coding Agent 的 Skill + CLI，以确定性程序管理大型软件项目的目标、技术选型、模块设计、依赖、任务状态及跨会话交接。通过最小化工具输出、按任务加载设计章节、文件状态聚合和局部修改，减少重复文档输入及人工维护成本。

必须支持：

1. 输入项目总体目标、技术选型、模块列表及模块依赖。
2. 输入指定模块的设计方案和任务列表。
3. 查询指定模块任务状态。
4. 修改指定模块一个或多个任务的状态。
5. 查询所有模块的任务状态，默认聚合摘要，可选分页详情。
6. 按任务组装上下文、按章节读取和修改设计、计算下一可执行任务。

非目标：第一版不实现 MCP、向量数据库、LLM 自动摘要、远程中央任务调度、代码自动生成。CLI 内部不调用任何大模型、不发送项目数据到外部服务。

### 1.1 技术选型

- Go：跨平台独立二进制，支持 Linux/macOS/Windows（amd64、arm64，Windows arm64 可作为扩展）。
- Cobra：CLI 路由；YAML v3 兼容解析器：配置导入；Goldmark 或同等 Markdown AST 解析器：章节索引。
- 文件存储：Markdown + YAML 为唯一持久化数据源；查询直接读取文件，不依赖 SQLite。
- Markdown + YAML：人类可审查、Git 可合并的项目定义及状态快照。
- Git：版本审计，CLI 默认不自动 commit、push、切换分支。
- 依赖版本由实施 Agent 根据目标 Go 版本和兼容性锁定在 go.mod/go.sum，不要求盲目使用最新版本。

## 2. 架构

```mermaid
flowchart TD
    A[Coding Agent] --> B[SKILL.md]
    A --> C[mpcm CLI]
    B -.调用规范.-> C
    C --> D[Application Services]
    D --> E[Domain: Project / Module / Task / Design]
    D --> F[Context Builder / Dependency Resolver]
    D --> G[Repository / Workspace Lock]
    G --> I[Markdown / YAML：项目、设计和独立任务]
    G --> L[本地任务锁与恢复日志]
    I --> J[Git / 文件复制]
```

### 2.1 代码目录

```text
mpcm/
  cmd/mpcm/main.go
  internal/
    cli/             # 参数校验、输出、退出码
    application/     # 用例与事务边界
    domain/          # 实体、状态机、依赖规则
    repository/      # 文件读写、锁与恢复
    context/         # 章节检索、预算、上下文组装
    workspace/       # 根目录发现、安全路径、初始化
    output/          # compact JSON、text、分页
  skill/
    SKILL.md
    scripts/         # 发布时装配二进制或启动器
    references/commands.md
    references/schemas.md
    templates/project.yaml
    templates/tasks.yaml
    templates/design.md
  tests/fixtures/
  go.mod
  go.sum
  README.md
```

### 2.2 项目工作区目录

```text
<project>/
  AGENTS.md                  # 用户已有文件不得覆盖
  .project/
    project.yaml             # 项目定义，Git 跟踪
    modules/<module-id>/
      design.md              # 模块设计，按任务划分稳定章节
      tasks.yaml             # 任务 ID、名称索引
      task-<任务ID>.yaml      # 单任务定义、状态与证据
      task-<任务ID>.lock      # 本地会话锁，不跟踪
    decisions/               # 可选 ADR
    locks/                   # 工作区锁，不跟踪
    operation.json           # 未完成的多文件操作日志，不跟踪
```

**权威数据划分**：项目、设计、任务定义及运行状态均以文件为权威。查询直接读取和校验文件；每次状态变更原子写回该任务文件。任务索引不重复存储状态。新机器复制或通过 Git 获取 `.project` 中的项目定义、设计、任务索引和任务文件即可恢复状态，无需数据库、`export` 或 `sync`。锁和临时恢复日志属于本地运行数据，不能用于跨机器协调。旧工作区无需迁移历史状态；转换或重新初始化必须明确提示会重置旧状态，不能静默删除旧文件或数据库。

## 3. 数据契约

### 3.1 项目定义（project.yaml）

```yaml
schemaVersion: 1
id: ai-content-platform
name: AI 内容资产平台
objective: 构建可编排 Agent 和工具的内容资产生成平台
technology:
  language: Java 21
  framework: Spring Boot
  database: PostgreSQL
constraints:
  - 数据库变更使用 Liquibase
  - 禁止跨模块直接访问 Repository
modules:
  - id: asset
    name: 资产中心
    dependencies: []
  - id: workflow
    name: 工作流引擎
    dependencies: [asset]
```

ID 使用 `[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}`；模块 ID 在项目内唯一，任务 ID 全项目唯一。禁止路径分隔符、重复键、未知字段、缺失必填项；技术选型为字符串映射。模块依赖必须存在且形成 DAG；错误需指出循环路径。模块依赖表达架构关系，不默认阻塞整个模块的所有任务；执行顺序由任务依赖明确控制。

### 3.2 模块任务批量导入格式（示例输入）

以下格式供模块导入使用；运行时使用第 3.4 节的任务索引和单任务文件。

```yaml
schemaVersion: 1
moduleId: workflow
tasks:
  - id: WF-001
    title: 实现持久化工作流状态机
    description: 实现定义、运行实例及状态转换
    priority: high
    dependencies: []
    designRefs:
      - module: workflow
        section: state-machine
      - module: asset
        section: api-contract
    scope: [workflow-service]
    forbiddenScope: [asset-service]
    acceptanceCriteria:
      - 非法状态转换被拒绝
      - 重启后可以恢复执行状态
  - id: WF-002
    title: 实现恢复调度器
    description: 扫描并恢复未结束实例
    priority: normal
    dependencies: [WF-001]
    designRefs:
      - module: workflow
        section: recovery
    acceptanceCriteria:
      - 重复恢复不会重复提交同一个步骤
```

priority 枚举 high/normal/low，默认 normal。新任务初始 pending；定义文件不包含运行状态。description、acceptanceCriteria、designRefs 为必填（引用数组允许空但须显式声明）。依赖支持跨模块任务 ID，须存在且无环。分模块导入时可暂存未解析引用；暂存模块不可领取任务，全部引用解析后 `validate` 才通过。禁止删除有状态历史或被其他任务依赖的任务；第一版不提供删除命令。

### 3.3 设计文档

```markdown
# 工作流引擎

## 状态机
<!-- pcm:section=state-machine -->
状态必须持久化；状态转换采用乐观锁。

## 恢复机制
<!-- pcm:section=recovery -->
重启后扫描未完成实例，恢复操作必须幂等。
```

使用显式稳定 section ID，不依赖标题 slug；标记必须紧邻二级标题之后，模块内唯一。章节范围为标题起始至下一同级标题之前，子标题包含在其父章节内。未标记的前言可通过完整设计读取，但不纳入自动任务上下文。解析使用 AST，代码围栏中的伪标记不得识别。每章节索引记录起止字节、标题、SHA-256、估算 token；修改后重建对应模块索引。任务 designRefs 失效时阻止领取及上下文组装，不能静默忽略。

### 3.4 单任务文件与索引

`tasks.yaml` 包含 `schemaVersion: 1`、`moduleId` 和 `tasks`，其中每项只有 `id` 与 `title`。`task-<任务ID>.yaml` 包含 `schemaVersion: 1`、`moduleId`、第 3.2 节的单个任务定义及 `state`。导入时接受第 3.2 节的批量定义输入，生成索引和独立文件；它不是运行时文件格式。索引与文件的 ID、名称必须一致，任务 ID 在项目内唯一；缺失、多余或不一致应由 `validate` 报错，不自动覆盖。

`state` 至少包含 `status`、递增的 `version`、`updatedAt`，以及按状态需要保存的 `owner`、`sessionId`、`leaseUntil`、`reason`、`acceptedContextHash` 和完整验收证据。证据与状态同文件更新，确保复制后可以继续验收；事件历史及交接信息如需保留，也应明确存入受版本管理的文件。时间使用 UTC RFC3339。未知字段、重复键、非法 ID 和不完整状态拒绝读取，避免静默丢失信息。

## 4. CLI 接口契约

本节描述目标接口，其中部分命令尚未实现；实际可用命令以 `mpcm --help` 为准。

全局参数：`--root <path>` 指定项目目录，默认向上搜索最近的 `.project/project.yaml`；`--format json|text` 默认 text；`--limit` 默认 50、最大 200；`--cursor` 不透明分页游标。写入命令默认简短响应。所有业务数据输出 stdout，诊断输出 stderr，不输出彩色字符或进度条到 JSON。

| 命令 | 行为 |
|---|---|
| `mpcm init --file project.yaml` | 初始化；已存在时拒绝覆盖 |
| `mpcm project info` | 项目目标、技术选型、全局约束 |
| `mpcm project update --file project.yaml --expected-hash HASH` | 更新项目定义并校验依赖；禁止隐式删除模块 |
| `mpcm module list` | 模块及依赖摘要 |
| `mpcm module import workflow --design design.md --tasks tasks.yaml` | 导入模块；首次创建，重复相同内容幂等 |
| `mpcm module design workflow --section recovery` | 读取指定章节；`--sections` 仅列索引，`--full` 显式读取完整模块 |
| `mpcm module patch workflow --section recovery --file body.md --expected-hash HASH` | 替换指定章节正文，不改变稳定 ID 与其他章节 |
| `mpcm task list --module workflow --status pending` | 分页查询任务摘要 |
| `mpcm task get WF-001` | 单个任务完整定义及运行状态 |
| `mpcm task add --module workflow --file task.yaml` | 新增单个任务，校验定义 |
| `mpcm task update WF-001 --status review --expected-version 2 --actor agent-a --session ID` | 校验会话锁并 CAS 更新任务 |
| `mpcm task bulk-update --module workflow --file updates.yaml` | 批量状态变更，全成功或全回滚，每条必须带版本 |
| `mpcm status` | 全项目聚合统计 |
| `mpcm status --details --limit 50` | 跨模块分页任务详情 |
| `mpcm task next --module workflow --limit 1` | 下一可执行任务，不自动领取 |
| `mpcm task claim WF-001 --actor agent-a --lease 30m` | 原子领取，生成并返回会话 ID |
| `mpcm task renew WF-001 --actor agent-a --session ID --expected-version 3 --lease 30m` | 验证会话并延续租约 |
| `mpcm task context WF-001 --max-tokens 6000` | 组装当前任务上下文 |
| `mpcm task handoff WF-001 --file handoff.md --actor agent-a` | 保存交接 |
| `mpcm search --query 状态机 --module workflow --limit 10` | 章节及任务关键词检索 |
| `mpcm validate` | 检查 schema、引用、依赖、索引一致性 |
| `mpcm task unlock ID --actor USER --reason TEXT` | 用户确认原会话已停止后强制解除本地锁并记录原因 |

状态直接保存在任务文件中，不需要 `export` 或数据库 `sync`；使用 Git 或文件复制在机器间传递，合并后运行 `mpcm validate`。
| `mpcm stats` | CLI 本地输出量统计（估算，不是模型账单） |

文件参数支持 `-` 表示 stdin；限制输入大小（默认每文件 10 MiB，可配置）。读取完整设计必须显式 `--full`；大结果需分页或明确确认扩大输出上限。版本冲突不得自动强制覆盖。

### 4.1 输出示例

`task list`：

```json
{"ok":true,"data":{"items":[{"id":"WF-001","title":"实现状态机","status":"pending","version":1,"ready":true}],"nextCursor":null}}
```

`status`：

```json
{"ok":true,"data":{"total":3,"completed":1,"pending":1,"running":1,"review":0,"blocked":0,"failed":0,"modules":[{"id":"workflow","total":3,"completed":1,"ready":1}]}}
```

`task update`：

```json
{"ok":true,"data":{"id":"WF-001","status":"review","version":3}}
```

错误响应：

```json
{"ok":false,"error":{"code":"VERSION_CONFLICT","message":"Task version has changed","details":{"currentVersion":4}}}
```

退出码：0 成功；2 参数或 schema 错误；3 对象不存在；4 版本冲突/会话锁冲突；5 依赖未满足/非法状态；6 I/O 错误；7 恢复待处理；8 CONTEXT_BUDGET_EXCEEDED。稳定错误码供 Agent 分支处理。分页按稳定键排序（模块、任务 ID），游标绑定筛选条件与数据版本；数据变化时拒绝旧游标并提示重新查询。

## 5. 任务状态机与并发

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running: claim
    running --> review: submit evidence
    review --> completed: acceptance passed
    running --> blocked: reason
    running --> failed: reason
    review --> running: rework
    blocked --> pending: unblock
    failed --> pending: retry
    running --> pending: release or expired lease recovery
    completed --> pending: explicit reopen
```

- 领取条件：模块已导入且引用有效，任务 pending，所有显式依赖 completed，当前无有效租约。
- `task update` 不能绕过 claim 进入 running；进入 review 要求 `--evidence-file`，包含测试命令、结果、验收项和相关代码版本。程序只验证证据结构，不能证明测试确实运行或通过；Skill 要求 Agent 如实执行测试。
- 进入 completed 必须来自 review、所有验收项已通过，且依赖仍满足、当前关键设计哈希与执行时一致；否则退回检查。
- blocked/failed/reopen 必须提供 reason。已完成任务重新打开时，若存在已领取或完成的下游任务，默认拒绝；由维护者显式处理受影响任务后再试。
- CAS：持有工作区锁读取任务文件，检查期望版本和会话 ID，再原子替换文件并递增版本。批量更新先校验所有最终状态与依赖，通过恢复日志协调多文件提交。
- claim 使用排他创建 `task-<ID>.lock`，锁中保存会话 ID；在工作区锁和恢复日志保护下更新任务文件，确保中断后可恢复。renew、release 和状态更新必须验证会话 ID。
- 租约默认 30 分钟，最长 24 小时；过期不等于代码已停止，禁止自动启动覆盖同一工作目录。通过显式 `task recover ID --actor ... --reason ...` 在确认原 Agent 停止后回收，保留交接记录。
- actor 是本地协作标识，不是安全认证；真正的权限由操作系统及仓库控制。
- 本地文件锁只协调共享且支持排他创建的同一文件系统；独立 Git worktree 和不同机器不共享锁，第一版不承诺分布式互斥。

### 5.1 下一任务算法

筛选 pending 且全部依赖 completed 且模块设计索引有效的任务；按 priority high > normal > low、module ID、task ID 稳定排序。`task next` 无副作用，无任务时返回空数组及阻塞原因计数，不能将“无任务”误判为项目完成。

## 6. 上下文组装与 Token 控制

### 6.1 `task context` 算法

1. 查询任务定义、状态、验收标准以及全局不可省略约束。
2. 加载任务所属模块的基础描述和显式 designRefs；跨模块仅取声明的接口契约章节。
3. 加载直接任务依赖的 ID、状态与必要交接摘要；默认不递归加载全部设计或历史记录。
4. 按 module+section+hash 去重；优先级为全局硬约束、当前任务、验收、必需设计、接口契约、可选交接。
5. 使用最终序列化输出估算 token（包含 JSON 包装和元数据）；缺少目标模型 tokenizer 时采用 UTF-8 字节数作为保守工程预算代理，不声称是精确 token 数或严格数学上界。可选实现本地 tokenizer，明确模型及算法。
6. 不在句子或代码块中间截断必需约束；必需内容超预算返回 CONTEXT_BUDGET_EXCEEDED、所需预算估计及章节索引，不声称上下文完整。可选内容超预算可省略并返回 omitted 列表。
7. 返回 contextHash（由项目定义、任务定义、必要章节内容哈希及相关契约的规范化清单计算）、版本及来源。验收时复核该哈希；仅运行状态变化不应引起设计哈希变化。

```json
{"ok":true,"data":{"taskId":"WF-001","project":{"objective":"内容资产生成平台","constraints":["状态必须持久化"]},"task":{"title":"实现状态机","acceptanceCriteria":["非法状态转换被拒绝"]},"sections":[{"module":"workflow","section":"state-machine","hash":"sha256:...","content":"..."}],"dependencies":[],"budget":{"requested":6000,"estimated":3200,"method":"utf8-byte-proxy","complete":true},"omitted":[],"contextHash":"sha256:..."}}
```

### 6.2 增量上下文

P1 支持 `--known-manifest <file>`，以明确的章节哈希清单为依据仅返回变化章节；调用者必须声明旧内容仍然处于当前模型上下文，否则禁止使用该模式。新会话默认完整任务上下文；不得用旧 hash 假装已读取内容。`--max-tokens` 默认 6000，可调，输出元数据标明预算方法。

### 6.3 输出控制

默认查询仅返回 ID、标题、状态、版本、ready 等必要字段；不返回设计、任务正文和历史日志。查询所有模块默认聚合；搜索只返回匹配章节 ID、标题、有限片段（例如 160 字符）。禁止把完整文档放入 stdout 错误信息。统计 CLI 输出字节、估算 token、命令名及时间，不保存输出正文或密钥。

### 6.4 效果衡量

构造 20 模块/300 任务测试项目，使用相同 tokenizer 或统一代理量度比较全量读文档、模块读取、任务上下文三种模式；记录首次导入成本、每次任务输出、累计输出及遗漏关键约束数量。目标：在任务上下文必需信息完整的前提下，合成测试项目文档输入比全量基线下降至少 80%。该目标不是对真实模型计费的保证；实际费用还受推理、代码、缓存及工具输出影响。初次设计生成本身不会因 CLI 消失。

## 7. 文件一致性、同步与安全

- 单文件写入：持有工作区锁，检查期望版本和内容哈希，在同目录写临时文件并 fsync，原子替换后同步目录。状态与验收证据同文件持久化。
- 多文件写入（如导入、批量更新、领取与锁变更）：先完整校验并持有工作区锁，持久化操作意图、旧/新哈希及临时路径；中断后在任何读写前确定性完成或报告恢复冲突。测试每个中断阶段；不能把部分写入报告为成功。
- 领取时排他创建任务锁，锁内存会话 ID；所有状态修改校验它。锁与任务状态更新通过恢复日志协调。正常完成或释放时解除锁；异常退出不自动假设会话停止。`task unlock` 仅在用户确认原会话停止后使用，记录原因。会话 ID 是协作标识，不是安全认证。
- Git 或文件复制用于跨机器传递权威文件；锁不随之传递。两台机器独立修改同一任务时，Git 或人工比较共同基线并显式解决冲突；不得按时间或较大版本静默覆盖。复制本身不提供实时互斥。
- `module patch` 保留稳定 ID，使用 expected-hash 检测并发编辑。设计变更不得自动改变已完成状态；完成前检查上下文哈希。
- 工作区路径规范化并检查 symlink，禁止路径穿越；限制文件大小并拒绝恶意 YAML。CLI 不执行设计文档中的命令，不将凭据写入设计或状态，不覆盖已有 AGENTS.md 和 .gitignore。

## 8. Skill 实施文本

将以下内容保存为 `skill/SKILL.md`；详细命令与 schema 拆分至 references，按需加载，避免 Skill 本身膨胀。

```markdown
---
name: mpcm
description: 管理大型软件项目目标、模块设计、依赖、任务状态及跨会话交接。用于项目初始化、模块设计、开发计划、持续编码、进度查询和设计变更。
---

# mpcm

## 原则
- 使用 mpcm 管理项目知识及任务；任务文件是状态来源，使用 CLI 进行状态变更以执行版本和会话检查。
- 默认只读摘要、当前任务及必要设计章节，不扫描全部设计或历史任务。
- 遵守全局约束；上下文不足时按需查询，不猜测、不忽略验收标准。
- 不重复读取当前会话已有且哈希未变的内容；新会话必须重新获取必要上下文。
- 只输出与当前工作相关的代码、测试及变更摘要。

## 初始化
1. 明确总体目标、技术选型、模块列表和依赖。
2. 创建 project.yaml，通过 mpcm init 导入。
3. 按模块生成设计与任务 YAML，声明稳定章节 ID 和任务依赖。
4. 使用 module import 导入；执行 validate 检查完整性。

## 持续开发
1. 使用 status 查询摘要；用户已指定任务时直接 task get。
2. 使用 task next 选择可执行任务；通过 task claim 原子领取。
3. 使用 task context 获取当前任务必要上下文，记录 contextHash。
4. 只读取相关源代码，实施任务并执行真实测试。
5. 如有设计变化，先说明原因与影响，经必要确认后 module patch。
6. 通过 task update 提交 review 与验收证据；满足验收才标记 completed。
7. 阻塞时记录原因；未完成时保存 handoff，不伪造完成状态。
8. 结束前输出任务 ID、状态、测试结果、剩余风险；按项目协作要求通过 Git 或文件复制同步。

## 异常处理
- 文件冲突或格式无效：停止更新并明确报告，解决后重新查询。
- VERSION_CONFLICT: 重新读取状态，不强制覆盖。
- CONTEXT_BUDGET_EXCEEDED: 增加预算或逐章节读取所有必需内容。
- 依赖未满足: 不绕过领取校验。
- 设计引用失效: 修复引用后再编码。

仅在需要命令详情时读取 references/commands.md；创建定义时读取 references/schemas.md 和对应模板。
```

安装时将 skill 目录放到目标 Coding Agent 支持的技能目录；路径、发现机制与可执行权限由目标宿主决定。提供各平台二进制和校验和、`mpcm version`、`mpcm doctor`；Skill 运行前检查 CLI 是否可用，缺失时明确报错，不静默下载或执行未知程序。

## 9. 分阶段实施任务

以下是替代原 SQLite 路线的新计划，允许重做此前已完成的核心路径，不要求兼容旧数据。各项均为待实现；完成后须通过相应测试。P3-01 包含 F-01 至 F-06 的完整交付，不能仅凭其中某一项完成就标记完成。

| ID | 依赖 | 实施内容 | 验收标准 |
|---|---|---|---|
| F-01 | 无 | 定义任务索引和单任务 YAML 格式，导入时生成独立文件 | 严格校验格式、唯一 ID、索引一致性；旧工作区重置有明确提示 |
| F-02 | F-01 | 以文件读取替换项目、模块、任务及状态查询的 SQLite 路径 | 查询、分页、依赖与聚合正确；不创建或读取数据库 |
| F-03 | F-01 | 实现文件原子替换和多文件操作日志 | 故障注入覆盖各阶段；恢复完成或明确报告冲突，不静默丢数据 |
| F-04 | F-02、F-03 | 实现会话锁、领取、释放及强制解锁 | 并发领取仅一人成功；错误会话不得修改；用户确认后可解锁 |
| F-05 | F-03、F-04 | 状态变更、版本检查、验收证据和批量操作写入独立任务文件 | 版本冲突拒绝覆盖；状态与证据持久化；批量操作可恢复 |
| F-06 | F-02、F-05 | 设计章节与任务上下文改为文件读取 | 返回总体摘要及当前和直接依赖任务的必要设计；内容去重、预算和哈希正确 |
| F-07 | F-06 | 跨电脑恢复、并发冲突、中断恢复端到端测试 | 复制受版本管理的文件后恢复状态和证据；并发与故障场景通过 |
| F-08 | F-07 | 更新 skill、README、安装和发布说明，移除不再使用的 SQLite 代码和依赖 | 文档与实际 CLI 一致；完整测试及平台构建通过 |
| F-09 | F-08 | 搜索、增量上下文、统计和性能基准 | 结果有界；估算方法和实测结果可复现 |
| F-10 | F-08 | 可选远程协调与跨机器任务锁 | 单独设计评审后实施，不纳入首版 |

## 10. 测试与交付验收

### 10.1 测试矩阵

| 类别 | 必测场景 |
|---|---|
| Schema | 重复键、未知字段、非法 ID、循环依赖、缺失引用、超大输入 |
| 状态机 | 正常路径、非法跳转、依赖未完成、缺证据、重新打开 |
| 并发 | 两进程领取、过期租约、CAS、批量回滚、设计同时更新 |
| 文件恢复 | 文件替换前后崩溃、DB 提交前后崩溃、只读目录、磁盘写失败 |
| 章节 | Unicode、CRLF、代码围栏、重复标记、局部更新保持其他字节不变 |
| 上下文 | 重复引用、跨模块契约、预算不足、旧 manifest、新会话、设计变化 |
| 同步 | 新机器、相同快照、双方冲突、旧快照、定义变更不丢状态 |
| 安全 | symlink、路径穿越、恶意 YAML、文档内命令不执行 |
| 性能 | 20 模块/300 任务；扩展 100 模块/10000 任务；输出量、延迟及峰值内存 |
| 兼容性 | Linux/macOS/Windows 原生 smoke test；无 CGO 目标构建 |

### 10.2 端到端验收流程

```bash
mpcm init --file fixtures/project.yaml
mpcm module import asset --design fixtures/asset.md --tasks fixtures/asset.yaml
mpcm module import workflow --design fixtures/workflow.md --tasks fixtures/workflow.yaml
mpcm validate
mpcm status
mpcm task next --module workflow
mpcm task claim WF-001 --actor agent-a
# 将 claim 返回的 sessionId 设置为 SESSION_ID
mpcm task context WF-001 --max-tokens 6000
# 执行实际编码及测试，生成 evidence.yaml；版本由命令返回值取得
mpcm task update WF-001 --status review --expected-version 2 --actor agent-a --session "$SESSION_ID" --evidence-file evidence.yaml
mpcm task update WF-001 --status completed --expected-version 3 --actor agent-a --session "$SESSION_ID"
mpcm status
```

上述版本号假定初始版本 1、claim 后 2、review 后 3，且期间无 renew；实际必须使用返回版本。测试 fixture 应确保 WF-001 的依赖已满足。验收证据 schema：`schemaVersion: 1`、`contextHash`、`codeRevision`（可用 Git HEAD 加工作区 diff 哈希）、`checks`（criterion、passed、evidence）、`tests`（command、exitCode、summary）。所有验收项必须覆盖；测试失败禁止 completed，除非任务无可执行测试且明确记录人工验收依据。证据只证明程序收到声明，不替代实际测试。

### 10.3 发布清单

- 可编译 Go 源代码、go.mod/go.sum、嵌入式 SQL 迁移。
- 各目标平台 CLI 二进制、SHA-256 校验和。
- 完整 Skill 目录（SKILL.md、references、templates、scripts）。
- 示例项目、命令示例、安装和卸载说明、数据恢复及同步说明。
- 单元/集成/并发/E2E 测试和 CI 配置；实际基准报告（明确测量方法）。
- 已知限制及未实现功能清单，不以 mock 或 TODO 冒充已完成。

## 11. 编码 Agent 启动指令

将本文作为实施基线。先检查仓库已有代码和约束；若为空仓库，从 P1-01 开始。将实施任务拆分为可独立验收的提交。优先完成 P1/P2/P3，未经需求变更不得擅自引入网络服务或 LLM。对于本文未指定的实现细节，选择最小可行方案并记录 ADR；如遇矛盾，以数据一致性、必需上下文完整性、安全性优先。每阶段结束执行测试并记录真实结果；不得标记未测试功能为完成。第一阶段在本工具尚不可用时，使用独立小任务文件维护自身进度；工具通过验收后再迁移到自身 CLI 管理，避免引导循环。

## 12. 决策与已知限制

- Go、Markdown/YAML、命令命名及目录为实施基线；运行状态以文件为权威。
- 使用单任务 YAML 作为状态权威，通过 Git 或文件复制跨机器恢复；跨机器实时协作不是首版能力。
- Token 预算为估计，不能保证模型实际计费或缓存命中；节省比例须通过基准测试验证。
- Skill 的自动发现与执行遵循各宿主机制，不能保证所有 Coding Agent 自动遵守；可在仓库 AGENTS.md 添加简短调用入口作为补充。
- 本文为设计文档，未编写或运行 CLI、未验证依赖库具体版本、未进行实际性能测试。
