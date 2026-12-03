# 文件格式与证据格式

创建定义时参考以下格式，根据实际需求填写，不添加未确认的需求。CLI 会拒绝未知字段、重复键和 YAML 别名。

# `project.yaml`

```yaml
schemaVersion: 1
id: example
name: 示例项目
objective: 项目目标
technology:
  language: Go
constraints: []
iterations:
  - id: core
    name: 核心迭代
    dependencies: []
```

项目和迭代 ID 由字母、数字、`_`、`-` 组成，以字母或数字开头，最长 64 字符；迭代依赖必须存在且无环。技术选型的键和值均为字符串。

迭代设计使用 `design.md`，在标题后紧邻稳定标记；任务引用应指向实际存在的章节：

```markdown
## API
<!-- pcm:section=api -->
接口设计。
```

# 导入任务定义

`mpcm iteration import` 接受以下批量定义。导入后，它不再是任务运行状态的来源：CLI 会生成 `tasks.yaml` 索引及每项任务对应的 `task-<ID>.yaml`。

```yaml
schemaVersion: 1
iterationId: core
tasks:
  - id: CORE-001
    title: 实现接口
    description: 实现并验证接口
    priority: normal
    dependencies: []
    designRefs:
      - iteration: core
        section: api
    acceptanceCriteria:
      - 接口按约定返回结果
```

任务 ID 在整个项目中唯一，格式与迭代 ID 相同。`priority` 为 `high`、`normal` 或 `low`；任务依赖必须存在且无环。`designRefs` 和 `acceptanceCriteria` 必须显式提供列表。可选 `scope`、`forbiddenScope` 为字符串列表。

# `tasks.yaml`：迭代任务索引

运行时索引只保留任务 ID 和标题，不能重复保存状态、证据或任务正文。它与同目录的每一个任务文件必须一一对应：

```yaml
schemaVersion: 1
iterationId: core
tasks:
  - id: CORE-001
    title: 实现接口
```

# `task-<ID>.yaml`：任务权威文件

每个任务单独保存其完整定义和运行状态。状态更新应通过 CLI 执行版本和本地锁检查；一次更新只会原子替换该任务文件。复制 `.project` 中的项目定义、设计、索引和任务文件即可恢复任务状态。

```yaml
schemaVersion: 1
iterationId: core
id: CORE-001
title: 实现接口
description: 实现并验证接口
priority: normal
dependencies: []
designRefs:
  - iteration: core
    section: api
acceptanceCriteria:
  - 接口按约定返回结果
state:
  status: pending
  version: 1
  updatedAt: "2026-12-03T00:00:00Z"
```

`state.status` 只能为 `pending`、`running`、`review`、`completed`、`blocked` 或 `failed`。`version` 从 `1` 开始并在每次状态更新后递增；`updatedAt` 使用 UTC RFC3339 时间。按状态需要可写入 `owner`、`sessionId`、`leaseUntil`、`reason`、`acceptedContextHash` 和 `evidence`。未知字段、重复键、YAML 锚点或别名均应被拒绝。

# Review 证据

提交 review 时，证据写入该任务文件的 `state.evidence`。必须提供以下证据字段：

```yaml
schemaVersion: 1
contextHash: "sha256:..."
codeRevision: "<git HEAD 和工作区 diff 标识>"
checks:
  - criterion: 接口按约定返回结果
    passed: true
    evidence: 集成测试覆盖正常与错误响应
tests:
  - command: go test ./...
    exitCode: 0
    summary: 所有测试通过
```

每个 `check` 包含 `criterion`、`passed`、`evidence`，并覆盖全部验收项；每个 `test` 包含 `command`、`exitCode`、`summary`。提交 completed 时验收项必须通过，测试退出码必须为 0。按实际执行情况填写，覆盖任务验收项；证据不会替代真实测试。
