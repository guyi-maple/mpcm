# mpcm

mpcm 提供设计与任务管理 CLI，供开发者和 Agent 使用。连接 provider 后，日常命令不需要指定 provider 或存储路径：

```sh
git init --bare /tmp/mpcm-coordination.git
mpcm provider task connect yaml --path /tmp/mpcm-tasks.yaml
mpcm provider coordination connect git --path /tmp/mpcm-coordination.git
mpcm task create --title '实现接口'
mpcm task list
mpcm task lease claim 1 --owner agent
# 使用返回的 credential 和 fence 执行 task transition；完成后执行 task lease release
```

连接命令将 provider 名称后的选项交给该 provider 处理；省略 `--path` 时，当前的 YAML 和 Git provider 会提示输入路径。验证成功后才保存配置。

连接配置保存在当前目录的 `.mpcm/providers.yaml`，跨命令生效；重新运行 connect 可切换对应 provider。路径在连接时转成绝对路径。也可设置 `MPCM_CONFIG` 指定配置文件位置。Git 协调仓库须事先创建，所有协作的 CLI 须使用同一个仓库。

YAML 任务文件首次创建任务时生成，整体重写时不保留手工注释。设计引用操作还需要 DesignStore，目前没有可通过 CLI 连接的正式实现。任务状态更新需要有效租约；异常恢复前应确认在途请求已结束并核对任务状态。

命令通过参数和普通文本文件接收输入，`-` 表示标准输入；结果写入标准输出，错误写入标准错误并返回非零状态。查看 `mpcm --help` 和子命令帮助获取参数。构建及测试：`go build ./cmd/mpcm`，`go test ./...`。具体契约见[技术方案](doc/architecture.md)。
