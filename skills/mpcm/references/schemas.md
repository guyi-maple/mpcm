# 输入与证据格式

创建定义时参考以下格式，根据实际需求填写，不添加未确认的需求。CLI 会拒绝未知字段、重复键和 YAML 别名。

```yaml
schemaVersion: 1
id: example
name: 示例项目
objective: 项目目标
technology:
  language: Go
constraints: []
modules:
  - id: core
    name: 核心模块
    dependencies: []
```

项目和模块 ID 由字母、数字、`_`、`-` 组成，以字母或数字开头，最长 64 字符；模块依赖必须存在且无环。技术选型的键和值均为字符串。

模块设计使用 Markdown，在标题后紧邻稳定标记；任务引用应指向实际存在的章节：

```markdown
## API
<!-- pcm:section=api -->
接口设计。
```

```yaml
schemaVersion: 1
moduleId: core
tasks:
  - id: CORE-001
    title: 实现接口
    description: 实现并验证接口
    priority: normal
    dependencies: []
    designRefs:
      - module: core
        section: api
    acceptanceCriteria:
      - 接口按约定返回结果
```

任务 ID 在整个项目中唯一，格式与模块 ID 相同。`priority` 为 `high`、`normal` 或 `low`；任务依赖必须存在且无环。`designRefs` 和 `acceptanceCriteria` 必须显式提供列表。可选 `scope`、`forbiddenScope` 为字符串列表。

提交 review 的证据 YAML 包含 `schemaVersion: 1`、领取时的 `contextHash`、`codeRevision`、`checks` 和 `tests`；每个 check 包含 `criterion`、`passed`、`evidence`，每个 test 包含 `command`、`exitCode`、`summary`。按实际执行情况填写，覆盖任务验收项；具体规则和参数以 CLI 的帮助及实际错误为准。
