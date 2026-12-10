# Provider 契约

接口定义以 `internal/core` 为准，以下是扩展时的设计概览。Provider 在 `internal/providerconfig` 注册连接和专属命令，通过配置解析为 Core 服务。

## Task Provider

基础接口包括 `SelfCheck`、`List`、`Get`、`Create`、`UpdateStatus`、`Hierarchy`。`Hierarchy` 报告最大层级：顶层任务为第 1 层，`known=true,maxDepth=0` 表示无限制，`known=false` 表示未知；Agent 拆分任务前可运行 `mpcm task hierarchy-limit --formt-json`。任务必须暴露统一状态 `todo / doing / done` 和版本；完成任务的判定应与状态映射一致。`SelfCheck` 区分发现的问题和无法验证的事项，不能把未知当成通过。

任务类型和状态使用 Core 的统一类型：顶层 `requirement` 和直接 `subtask`，以及 `todo / doing / done`。Provider 内部负责后端类型、状态和工作流转换；通用 CLI 不传递后端状态 ID 或工作流 ID。Provider 专属命令及配置由对应实现提供，通过注册层分发。

实现可按能力支持远端迭代任务创建、同步和归档。同步应返回所选范围内可见且完整的需求和子任务，拒绝不完整分页。CLI 基于本地快照检查子任务并推进需求，不调用 Provider 的上级完成检查；外部变更不会自动反映在快照中。
更新失败时应区分**确认未应用**和**结果未知**。只有能保证未发生写入时才能使用 `core.NotApplied`；否则应保留协调恢复状态。远端工作流可能需要多个步骤，必须报告已完成的步骤并避免盲目重试。

## Coordination Provider

协调接口包含租约获取、续期、释放、写入预留和恢复。`credential`、generation/fence 与会话状态用于拒绝过期或竞争写入。实现必须考虑请求超时后结果未知、并发写入以及进程中断；不能依靠过期自动释放有未知写入的租约。

## Storage Provider

基础存储提供设计与引用；迭代、任务快照及成员、绑定、归档和阶段等由扩展接口提供。状态写入在 Provider 成功后保存本地；本地保存失败时保留恢复状态。迭代归档是可恢复的多阶段流程；保存快照与阶段推进应保持其幂等语义。任务引用按 Provider 命名空间隔离。

## Code Standards Provider 和 Code Standards Scan Provider

扫描契约位于 `internal/core/code_standards.go`。规范文档使用 `schema_version: 1`，按语言标识组织规则。首批语言标识是 `typescript` 和 `java`。每条规则包含 `id`、`kind`、`severity` 和可选的 `params`。同一语言的 ID 必须唯一，严重级别为 `warning` 或 `error`。参数保留字符串、布尔和数值类型，也可以使用由这些标量组成的列表。

CSP 验证通用结构并按语言提供规则。缺少对应语言时返回 `ErrNoCodeRules`，供调用方区分缺少规范和加载失败。显式空列表是有效的规则集。CSSP 声明完整文件名或后缀及其语言，负责校验规则语义、转换配置和执行扫描。成功结果含零条或多条违规，每条报告文件路径、从 1 开始的行列、规则 ID、级别和描述。规则转换失败与执行失败分别用 `ErrCodeRuleConversion` 和 `ErrCodeScanExecution` 标记。

本地 YAML CSP 位于 `internal/yamlstandards`。`Open(path)` 加载并验证一个 YAML 文档，拒绝未知字段、多文档和重复规则 ID。调用方可复用返回的 Provider，使同一次扫描按语言读取同一份快照。重新打开文件可读取更新。读文件或校验失败会在打开时返回，缺少某个语言则在查询时返回 `ErrNoCodeRules`。下面演示一份包含两个语言的规则文件。

```yaml
schema_version: 1
languages:
  typescript:
    rules:
      - id: restricted-imports
        kind: forbidden-imports
        severity: warning
        params:
          paths: ["example-module"]
  java:
    rules:
      - id: java-no-star-imports
        kind: forbidden-star-imports
        severity: error
```

CSSP 适配现有开源扫描工具，由工具解析源码并执行检查。首批设计使用 ESLint 与 typescript-eslint 扫描 TypeScript，使用 Checkstyle 扫描 Java。适配器显式映射支持的规则，调用本地工具并解析结构化报告。无法转换的规则或参数应报错。适配器根据工具状态和报告区分违规与执行失败，保留 MPCM 规则 ID，扫描时保持源码内容不变。

### TypeScript CSSP

`internal/eslintscan` 支持 `.ts` 和 `.tsx`。它从 `ToolDir` 解析已安装的 ESLint 9、typescript-eslint 8 和 TypeScript 5，通过 `NodePath` 运行 Node.js，省略时从 PATH 查找。扫描使用 CSP 提供的规则，可独立于目标项目的 ESLint 配置和 TypeScript 类型检查运行。它只读取源文件，扫描期间也不安装依赖。

| 规则类型 | 参数 | ESLint 规则 |
| --- | --- | --- |
| `forbidden-explicit-any` | 无 | `@typescript-eslint/no-explicit-any` |
| `forbidden-imports` | `paths`，非空模块路径列表，匹配静态导入和再导出 | `@typescript-eslint/no-restricted-imports` |

同一规则集中的每条规则必须能唯一映射回 MPCM 规则 ID。两个中间规则映射到同一个 ESLint 规则时，会报告配置转换失败。将 `MPCM_ESLINT_TEST_DIR` 指向安装好工具的目录后，可用 `go test ./internal/eslintscan` 运行真实工具的集成测试。

### Java CSSP

`internal/checkstylescan` 支持 `.java`。调用者通过 `JarPath` 指定本地 Checkstyle 独立发行 JAR，通过 `JavaPath` 指定兼容的 Java 运行时，省略时从 PATH 查找。适配器生成临时 XML 配置，扫描后清理配置，并根据 XML 报告和退出码区分违规与工具失败。

| 规则类型 | 参数 | Checkstyle 检查 |
| --- | --- | --- |
| `forbidden-star-imports` | 无 | `AvoidStarImport` |
| `max-line-length` | `max`，正整数，覆盖所有行 | `LineLength` |

Checkstyle 只报告行号时，适配器把列位置设为 1。将 `MPCM_CHECKSTYLE_TEST_JAR` 指向独立发行 JAR 后，可用 `go test ./internal/checkstylescan` 运行真实工具的集成测试。

新增 CLI 或 Provider 命令还须维护帮助、补全、终端文本与 `--formt-json` 输出，并测试实际行为。更多约束见仓库根目录 [`AGENTS.md`](../../AGENTS.md)。
