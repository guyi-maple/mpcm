# 本地快速开始

本例使用 YAML 任务、文件存储和 Git 协调，不需要 ONES 或模型服务。示例创建独立目录和 Git 仓库；需已安装 `mpcm`、Git、Python 3。所有文件均留在临时目录中，便于检查。

## 1. 初始化隔离工作区

```sh
WORK_DIR=$(mktemp -d)
cd "$WORK_DIR"
export MPCM_CONFIG="$WORK_DIR/config/providers.yaml"
git init -q
mpcm provider task check
```

本例通过 `MPCM_CONFIG` 将连接配置放在 `config/`。默认任务文件仍是 `.mpcm/tasks.yaml`，设计和迭代数据保存在 `.mpcm-local/`。CLI 使用刚初始化的 Git 仓库协调写入。接下来的命令请在同一目录和 Shell 中运行。[Provider 默认行为](../README.md#支持的-provider-与默认行为)

## 2. 创建迭代和设计

```sh
mpcm iteration create sprint-1 --name '第一个迭代'
mpcm iteration current sprint-1
printf '提供一个健康检查接口。\n' > overview.txt
printf 'GET /health 返回服务健康状态。\n' > api.txt
mpcm design put --overview overview.txt --section api=api.txt
mpcm design get
```

`design put` 替换整个迭代设计；不是追加单个章节。若要保留章节，重新提供它们。

## 3. 创建并领取任务

```sh
mpcm task create --title '实现健康检查' --description '实现 GET /health' --formt-json
mpcm task list
mpcm task lease claim 1 --owner developer --ttl 10m --formt-json > lease.json
```

首次创建的 YAML 任务在全新文件中通常为 `1`；请以创建输出中的 `id` 为准。`lease.json` 含明文凭证，限制文件访问并在操作结束后删除。以下命令使用 Python 读取凭证，避免复制到屏幕：

```sh
chmod 600 lease.json
CREDENTIAL=$(python3 -c 'import json; print(json.load(open("lease.json"))["credential"])')
FENCE=$(python3 -c 'import json; print(json.load(open("lease.json"))["fence"])')
mpcm task refs 1 --version 1 --ref api --credential "$CREDENTIAL" --fence "$FENCE"
mpcm task context 1
```

`task refs` 使用当前任务版本，但其修改不一定改变 Task Provider 的版本。后续操作应始终重新读取版本：

```sh
mpcm task get 1 --formt-json
# 将下面的 VERSION 替换为 task get 返回的 version
mpcm task transition 1 --actor developer --from todo --to doing \
  --version VERSION --credential "$CREDENTIAL" --fence "$FENCE"
# 在此实现功能并完成验证；再次读取最新版本
mpcm task get 1 --formt-json
mpcm task transition 1 --actor developer --from doing --to done \
  --version VERSION --credential "$CREDENTIAL" --fence "$FENCE"
mpcm task lease release 1 --owner developer --credential "$CREDENTIAL" --fence "$FENCE"
rm -f lease.json
unset CREDENTIAL FENCE
```

不要把示例中的 `VERSION` 当成实际版本；每次填入刚读取的值。凭证会出现在进程参数中，使用共享机器时需考虑本机进程可见性。

## 4. 检查和归档

```sh
mpcm iteration archive check sprint-1
mpcm iteration archive run sprint-1
mpcm iteration archive show sprint-1
```

归档要求迭代任务完成且设计有总体说明；它会清理该迭代的活动设计与引用。了解具体语义和失败恢复，请阅读[归档与恢复](../guides/archive-and-recovery.md)。
