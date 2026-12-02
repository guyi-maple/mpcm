# mpcm

项目正在按设计文档实施，当前仅提供早期 CLI 基础。运行 `go test ./...` 测试，使用 `go run ./cmd/mpcm --help` 查看帮助，`go run ./cmd/mpcm version` 查看版本。当前支持项目、模块和任务的基础管理；部分后续阶段功能仍在开发。

## 本项目开发进度

开发任务已导入本仓库的 `.project/` 工作区。使用 `go run ./cmd/mpcm status` 查看摘要，`go run ./cmd/mpcm task next` 查看下一项。运行状态当前仅保存在本地 SQLite；跨机器导出和同步尚未实现，复制定义文件不会复制当前任务状态。

## 人类可读的终端输出

安装人类可读的命令（确保 Go 的 `GOBIN` 或 `GOPATH/bin` 已加入 `PATH`）：

```bash
go install ./cmd/mpcm-view
mpcm-view status
mpcm-view task list --module implementation
mpcm-view task get P2-01
```

`mpcm-view` 在进程内复用 `mpcm` 的命令逻辑，透传参数与标准输入、保留退出码，并将 JSON 响应排版为可读文本；帮助和非 JSON 输出原样显示。它可单独运行，无需安装 `mpcm` 可执行文件。机器集成可以另外安装 `mpcm` 并使用其 JSON 输出。
