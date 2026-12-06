---
name: mpcm
description: 根据设计拆分任务、根据任务生成设计，并通过 CLI 领取和完成任务。
---

# mpcm

CLI 不调用模型。先确认 provider 已装配，运行 `mpcm --help` 了解命令；输入使用命令选项和普通文本文件，`-` 代表标准输入。默认输出面向终端；Agent 或脚本需要结构化结果时显式使用 `--formt-json`，例如 `mpcm task lease claim ID --owner 身份 --formt-json`。错误时检查 stderr 和退出状态，不声称未执行的操作成功。

## 从设计拆分任务

运行 `mpcm design get`，根据整体设计与详细章节拆分可验收的任务。将任务描述写入文本文件，通过 `mpcm task create --title 标题 --description-file 文件` 逐个创建；先用 `mpcm task lease claim ID --owner 身份` 领取，再提供返回的 `--credential` 和 `--fence` 调用 `mpcm task refs` 关联章节，结束后释放租约。失败后先查询实际状态，避免重复创建。

## 从任务生成设计

用 `mpcm task list` 获取任务列表，再对每项使用 `mpcm task get ID` 获取描述，综合形成整体设计和详细设计。将正文分别保存为文本文件，以 `mpcm design put --overview 总体文件 --section 章节ID=章节文件` 保存；按实际对应关系逐个更新任务引用。保存设计与关联不是事务，失败后检查并修复已有结果。

## 执行任务

用 `mpcm task get ID` 获取状态和版本，先以 `mpcm task lease claim ID --owner 身份` 领取租约，再携带返回的凭证与 fencing token 执行状态转换；只有成功后才开始工作。用 `mpcm task context ID` 获取任务、总体设计和相关详细设计。完成真实实现及验证后重新读取任务，以最新版本执行状态转换。冲突或提交结果未知时重新读取，不强制覆盖；报告实际验证和未解决问题。

通过 `mpcm provider task connect yaml --path 路径` 和 `mpcm provider coordination connect git --path 仓库路径` 配置后续命令使用的 provider；本地 YAML 后端的状态为 `todo → doing → done`。

## ONES 需求驱动开发

ONES Task Provider 必须连接“子任务”类型。已有设计时，`mpcm task create` 自动创建或复用迭代的承载需求；已有 ONES 需求时，先使用 `mpcm provider task ones requirement list --iteration ONES迭代ID --formt-json` 读取需求说明，再整理并保存设计。逐项使用 `mpcm provider task ones task create --iteration ONES迭代ID --requirement 需求ID --title 标题 --description-file 文件` 创建子任务，最后对已绑定的当前本地迭代运行 `mpcm task sync`。同步不会删除现有任务。
