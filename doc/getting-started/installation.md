# 安装

## 前置条件

源码构建需要 Git 和 Go；版本要求以仓库根目录 `go.mod` 的 `go` 指令为准。当前指令为 Go 1.26.0。Git Coordination Provider 需要可执行的 Git。连接 ONES 还需要可访问 ONES MCP 的网络和有效凭据。

## 使用发布包

安装脚本支持 macOS、Linux 的 amd64 和 arm64，需要 `curl` 和 Python 3。脚本从 [GitHub Releases](https://github.com/guyi-maple/mpcm/releases) 列表按发布时间选择最新正式版（不含草稿或预发布），从同一个发布记录下载平台包及 `SHA256SUMS`，验证校验和后安装到 `~/.local/bin/mpcm`，并安装 Agent skill 到 `~/.agents/skills/mpcm`。若最新正式版缺少对应资产则报错，不回退到旧版本。GitHub API 的网络或请求频率限制可能导致查询失败。可先阅读[安装脚本](https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/install.sh)，然后直接下载并执行：

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/install.sh | sh
mpcm version
```

确保 `~/.local/bin` 在 `PATH` 中。发布包目前提供 Linux 和 macOS 的 amd64、arm64 版本。

GitHub Actions 打包时会把触发发布的 Git tag 写入二进制。安装该发布包后，`mpcm version` 会显示完整标签，例如 `v0.1.2`。

## 从源码构建

```sh
git clone https://github.com/guyi-maple/mpcm.git
cd mpcm
go test ./...
go build -o mpcm ./cmd/mpcm
./mpcm version
```

直接从源码构建时，`./mpcm version` 显示源码中的默认开发版本号。项目自带的 skill 位于 `skills/mpcm/`，可按所用 Agent 的技能目录要求安装。

## 卸载

macOS / Linux 可直接下载并执行卸载脚本，删除其安装的本地命令和 `~/.agents/skills/mpcm`：

```sh
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/refs/heads/main/uninstall.sh | sh
```

卸载脚本不清理项目的任务、设计、Provider 配置或协调仓库，请自行决定如何保留这些数据。

下一步：[本地快速开始](quickstart.md)。
