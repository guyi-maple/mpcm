# 构建、测试与贡献

## 本地开发

```sh
git clone https://github.com/guyi-maple/mpcm.git
cd mpcm
go test ./...
go vet ./...
go build ./cmd/mpcm
```

Go 版本以 `go.mod` 为准。提交前检查 `git diff` 和 `git status`，不要提交 Token、本地 Provider 配置、租约凭证或 IDE 文件。贡献时沿用仓库的 [`AGENT.md`](../../AGENT.md) 规范：业务逻辑注释、命令帮助、补全、文本与 JSON 输出及测试应同步维护。

## 结构

| 路径 | 责任 |
| --- | --- |
| `cmd/mpcm` | CLI 入口 |
| `internal/cli` | 命令、帮助、补全、任务上推 |
| `internal/core` | 统一接口、租约编排、迭代和归档 |
| `internal/onestask` | ONES MCP 适配、状态和需求工作流 |
| `internal/yamltask` | YAML 任务实现 |
| `internal/gitcoordination` | Git 协调实现 |
| `internal/filestorage` | 文件存储实现 |
| `internal/providerconfig` | Provider 连接和配置 |
| `skills/mpcm` | Agent 使用指导 |

CI 覆盖 Linux、macOS、Windows 的测试、`go vet` 和构建；发布流程另外构建 Linux 与 macOS 的 amd64、arm64 发布包。新 Provider 从[Provider 契约](provider-contracts.md)开始，讨论数据完整性、并发、结果未知及恢复，再添加有意义的测试。真实 ONES 写入验证应使用明确的测试范围，并记录实际结果；不要把模拟测试描述成远端验证。
