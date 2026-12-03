# mpcm 核心设计

本设计摘录自仓库总体设计；总体设计包含未来规划，具体交付以任务验收标准为准。

## storage
<!-- pcm:section=storage -->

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


## cli
<!-- pcm:section=cli -->

## 4. CLI 接口契约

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


## workflow
<!-- pcm:section=workflow -->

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


## context
<!-- pcm:section=context -->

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


## recovery
<!-- pcm:section=recovery -->

## 7. 文件一致性、同步与安全

- 单文件写入：持有工作区锁，检查期望版本和内容哈希，在同目录写临时文件并 fsync，原子替换后同步目录。状态与验收证据同文件持久化。
- 多文件写入（如导入、批量更新、领取与锁变更）：先完整校验并持有工作区锁，持久化操作意图、旧/新哈希及临时路径；中断后在任何读写前确定性完成或报告恢复冲突。测试每个中断阶段；不能把部分写入报告为成功。
- 领取时排他创建任务锁，锁内存会话 ID；所有状态修改校验它。锁与任务状态更新通过恢复日志协调。正常完成或释放时解除锁；异常退出不自动假设会话停止。`task unlock` 仅在用户确认原会话停止后使用，记录原因。会话 ID 是协作标识，不是安全认证。
- Git 或文件复制用于跨机器传递权威文件；锁不随之传递。两台机器独立修改同一任务时，Git 或人工比较共同基线并显式解决冲突；不得按时间或较大版本静默覆盖。复制本身不提供实时互斥。
- `module patch` 保留稳定 ID，使用 expected-hash 检测并发编辑。设计变更不得自动改变已完成状态；完成前检查上下文哈希。
- 工作区路径规范化并检查 symlink，禁止路径穿越；限制文件大小并拒绝恶意 YAML。CLI 不执行设计文档中的命令，不将凭据写入设计或状态，不覆盖已有 AGENTS.md 和 .gitignore。


## delivery
<!-- pcm:section=delivery -->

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
