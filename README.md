# mpcm

mpcm（Project Context Manager）是面向 Coding Agent 和开发者的本地项目上下文与任务管理工具，由 Go CLI 和可安装的 skill 组成。项目仍处于早期开发阶段；接口和数据格式可能变化。

## 设计目标

- 将项目目标、技术选型、模块设计、任务和依赖组织为可审查的文件，帮助跨会话延续开发工作。
- 用确定性的 CLI 管理任务状态与依赖，提供版本检查和本地协作能力。
- 按任务提供必要的设计上下文，减少反复读取完整项目文档的开销；节省效果尚未通过基准验证。
- 独立于具体模型和 Coding Agent；CLI 本身不调用大模型或上传项目数据。

详细方案和未来契约见 [技术设计文档](project-context-manager-design.md)。该文档包含规划内容，不代表所有功能均已交付。

## 当前架构

```mermaid
flowchart TD
    User[开发者 / Coding Agent] --> Skill[mpcm skill]
    User --> CLI[mpcm CLI]
    Skill --> CLI
    View[mpcm-view 人类可读输出] --> CLI
    CLI --> App[应用服务与领域规则]
    App --> Context[设计章节和任务上下文]
    App --> Repo[仓储、工作区锁和恢复日志]
    Repo --> Files[.project：YAML 定义、单任务状态与 Markdown 设计]
    Files --> Git[Git 版本管理]
```

项目定义、任务索引、单任务状态和证据均保存在 `.project/` 中。每个任务使用 `task-<ID>.yaml`，可通过 Git 或文件复制恢复状态；本地锁不提供跨机器实时互斥。CLI 不会自动提交或推送 Git。

## 功能状态

| 功能 | 状态 | 说明 |
| --- | --- | --- |
| 项目初始化、查看和更新；模块列表与导入 | 已实现 | 使用 YAML 定义项目和任务，Markdown 编写模块设计 |
| 任务查询、状态更新、批量更新和项目状态汇总 | 已实现 | 支持分页、版本检查和状态规则 |
| 任务依赖、下一任务、领取与回收 | 已实现 | 协作范围为同一工作区的文件锁，不提供跨机器锁 |
| 设计章节读取、完整设计替换、任务上下文 | 部分实现 | 已有命令和代码，章节索引及上下文功能尚未完成阶段验收 |
| 安装 skill、macOS / Linux 发布包 | 已实现 | 发布由推送 Git 标签触发，提供 amd64 和 arm64 包 |
| 章节局部修改、关键词搜索、任务新增 | 未实现 | 计划中的功能 |
| 交接记录、远程协调与自动冲突处理 | 未实现 | 可通过 Git 或文件复制同步任务 YAML，冲突需人工处理 |
| 增量上下文、输出统计、性能基准和完整 skill 参考 | 未完成 | 不保证 token 节省比例 |
| Windows 发布包、远程协调和跨机器任务锁 | 未实现 | 远程协调属于后续扩展 |

## 安装和卸载

在 macOS 或 Linux（amd64 / arm64）上，安装最新 GitHub Release：

```bash
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/main/install.sh | sh
```

脚本校验发布包的 SHA-256，将 `mpcm` 和 `mpcm-view` 安装到 `~/.local/bin`，并将 Release 中的 skill 安装到 `~/.agents/skills/mpcm`。请确保 `~/.local/bin` 在 `PATH` 中；skill 是否自动发现取决于所用 Agent。重新运行会更新程序并覆盖同名 skill 文件。

卸载程序和 skill：

```bash
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/main/uninstall.sh | sh
```

卸载不会删除项目的 `.project` 数据。安装和卸载脚本也可先从仓库下载、审阅后在本地运行。

## 基本使用

### 让 AI 编码工具管理项目

在目标项目中启用或调用 `mpcm` skill，向 AI 编码工具描述项目目标、主要需求和已知约束。例如：

> 使用 mpcm 管理这个项目。请结合现有代码，把项目拆分为模块和可验收的任务，初始化工作区并检查定义。

skill 会指导 AI 检查仓库、梳理目标和依赖，自动生成项目定义、模块设计及任务文件，再调用 `mpcm init`、`mpcm module import` 和 `mpcm validate`。对于无法从现有信息确定的关键决策，AI 会向你确认。你不需要手动编写 `project.yaml` 或 `tasks.yaml`；生成后的定义保存在项目的 `.project/` 中，可以审阅和版本管理。

已有总体设计时，skill 会指导 AI 按任务拆分相关设计章节，并让任务引用自己需要的章节，避免在各模块复制完整设计。`mpcm task context <任务ID>` 返回项目目标、技术选型与约束，以及当前任务和直接依赖任务引用的设计章节；共享章节只返回一次，`taskIds` 标明引用它的任务。已有工作区的宽泛引用需要调整定义后才会变得精简。

后续可以直接向 AI 提出“查看当前进度”“选择下一项可执行任务”或“继续实现指定任务”。skill 会指导它查询任务和必要上下文、领取任务并根据实际结果更新状态。

### 直接查看进度

也可以在项目目录使用 CLI 查看结果：

```bash
mpcm project info
mpcm module list
mpcm status
mpcm task list --module <模块ID>
mpcm task get <任务ID>
mpcm task next
```

CLI 默认输出 JSON，适合脚本和 Agent；`mpcm-view status` 等命令提供人类可读输出。使用 `mpcm --help` 或 `mpcm task --help` 查看命令；在其他目录操作时可用 `--root` 指定项目目录。任务上下文功能仍在开发，预算采用 UTF-8 字节代理估算，并非模型实际 token 数。

## 从源码开发

需要与 `go.mod` 相符的 Go 版本：

```bash
go test ./...
go run ./cmd/mpcm --help
go run ./cmd/mpcm-view status
```

本仓库的开发任务保存在 `.project/` 中；本地运行状态不随定义文件同步。更多进度信息见 [DEVELOPMENT.md](DEVELOPMENT.md)。

## 许可证

[MIT License](LICENSE)
