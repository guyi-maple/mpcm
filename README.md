# mpcm

mpcm 提供设计与任务管理 CLI，供开发者和 Agent 使用。Agent 根据设计拆分任务，或根据任务和描述生成设计；CLI 不调用模型。

当前通过 `--test-state` 显式启用测试 provider。测试数据存储在指定的本地文件中，可供多次命令共享；它只用于验证流程。正式 provider 尚未实现。

```sh
printf '总体设计\n' > /tmp/overview.md
printf '接口详细设计\n' > /tmp/api.md
mpcm --test-state /tmp/mpcm-test/state.json design put --overview /tmp/overview.md --section api=/tmp/api.md
printf '完成 API\n' | mpcm --test-state /tmp/mpcm-test/state.json task create --title '实现接口' --description -
mpcm --test-state /tmp/mpcm-test/state.json task lease claim 1 --owner agent
# 将输出的 credential 和 fence 分别保存为 LEASE_CREDENTIAL 和 LEASE_FENCE
mpcm --test-state /tmp/mpcm-test/state.json task refs 1 --version 1 --ref api --credential "$LEASE_CREDENTIAL" --fence "$LEASE_FENCE"
mpcm --test-state /tmp/mpcm-test/state.json task transition 1 --actor agent --version 2 --from todo --to doing --credential "$LEASE_CREDENTIAL" --fence "$LEASE_FENCE"
mpcm --test-state /tmp/mpcm-test/state.json task context 1
mpcm --test-state /tmp/mpcm-test/state.json task transition 1 --actor agent --version 3 --from doing --to done --credential "$LEASE_CREDENTIAL" --fence "$LEASE_FENCE"
mpcm --test-state /tmp/mpcm-test/state.json task lease release 1 --owner agent --credential "$LEASE_CREDENTIAL" --fence "$LEASE_FENCE"
```

命令通过参数和普通文本文件接收输入，`-` 表示标准输入；结果写入标准输出，错误写入标准错误并返回非零状态。`task list` 每行输出 ID、状态、版本及引号转义的标题，以制表符分隔；其他输出为可读文本。查看 `mpcm --help` 和子命令帮助获取参数。

构建及测试：`go build ./cmd/mpcm`，`go test ./...`。具体契约见[技术方案](doc/architecture.md)，Agent 工作流见 [Skill](skills/mpcm/SKILL.md)。
