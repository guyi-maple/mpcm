# mpcm

**让 Coding Agent 和开发者围绕同一份项目上下文持续协作。**

mpcm（Project Context Manager）用迭代组织设计、任务和依赖，为每个任务提供相关的设计章节与执行上下文。它由跨平台 CLI 和 Agent skill 组成，可使用本地文件管理项目，也可连接 ONES 同步迭代和任务。

- **设计关联任务**：将迭代设计拆成章节，按任务获取相关上下文，减少反复读取完整文档。
- **管理开发周期**：创建迭代和多级任务，跟踪状态、前置依赖及任务领取。
- **结合现有工作流**：连接 provider 后使用相同的业务命令；本地文件可通过 Git 管理，ONES 可同步远端工作项。
- **与模型无关**：CLI 管理数据和执行规则，设计分析、任务拆分和编码由你使用的 Coding Agent 完成。

## 安装

macOS / Linux（amd64、arm64）：

```bash
curl -fsSL https://raw.githubusercontent.com/guyi-maple/mpcm/main/install.sh | sh
```

安装脚本会校验发布包，将 CLI 安装到 `~/.local/bin`，并将 skill 安装到 `~/.agents/skills/mpcm`。请确保 CLI 目录位于 `PATH` 中，skill 是否自动加载取决于所用 Agent。

Windows 用户可从 [GitHub Releases](https://github.com/guyi-maple/mpcm/releases/latest) 下载对应架构的安装程序。安装完成后重新打开终端。更多安装、源码构建和卸载说明见[使用指南](doc/guide.md#安装与卸载)。

## 快速开始

在项目目录中，让支持 skill 的 Coding Agent 使用 mpcm：

> 使用 mpcm 管理这个项目。根据现有设计和代码创建迭代、拆分任务，并验证项目定义。

Agent 会根据项目情况准备定义、设计和任务，通过 CLI 初始化并校验。也可以让 Agent 从已有迭代任务整理设计，或将现有任务与设计章节关联。**AI 分析由 Agent 执行；mpcm CLI 不内置大模型。**

在终端查看和使用：

```bash
mpcm project info                  # 查看项目
mpcm iteration list                # 查看迭代
mpcm iteration use <迭代ID>         # 选择当前迭代
mpcm task list                     # 查看当前迭代任务
mpcm task get <任务ID>              # 查看任务详情
mpcm task context <任务ID>          # 获取任务相关上下文
```

已有 ONES 项目时，在项目目录运行 `mpcm connect ones.cn` 并按提示连接和选择项目，之后继续使用上述迭代和任务命令。远端迭代与本地设计的关联及任务同步步骤见 [ONES 使用指南](doc/guide.md#连接-ones)。使用本地文件时可通过 `mpcm connect file` 切换。

命令行默认输出文本；添加 `--format json` 可供脚本和 Agent 使用。通过 `mpcm --help` 或 `mpcm task --help` 查看命令，也可从[使用指南](doc/guide.md)开始手动初始化项目。

## 架构

```mermaid
flowchart LR
    User[开发者 / Coding Agent] --> Skill[mpcm skill]
    User --> CLI[mpcm CLI]
    Skill --> CLI
    CLI --> Service[统一 provider 接口]
    Service --> File[文件 provider]
    Service --> ONES[ONES provider]
    File --> Workspace[项目定义、设计和任务文件]
    ONES --> Remote[ONES 迭代和工作项]
    ONES --> Workspace
    Workspace -. 可选 .-> Git[Git 状态分支]
```

CLI 通过统一接口使用最近一次连接的 provider，provider 负责适配各自的数据和工作流。设计章节与任务引用保存在本地；ONES 模式可将远端任务与本地设计关联。不同 provider 支持的操作存在差异，不支持时命令会返回错误。更多信息见[架构说明](doc/architecture.md)。

## 文档

- [使用指南](doc/guide.md)：文件项目、ONES 同步、任务操作和常见限制。
- [架构说明](doc/architecture.md)：provider、数据组织、上下文和一致性边界。
- [任务与文件格式](skills/mpcm/references/schemas.md)：项目定义、任务定义和证据格式。
- [原始设计文档](doc/original-design.md)：早期规划，仅供背景参考。

## 许可证

[MIT](LICENSE)
