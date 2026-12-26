# awc

[English](README.en.md) | 中文

AutoWonder 客户端：把一个或多个本机 CLI（`pi`/`omp`、`codex`、`claude`）接入 AutoWonder 平台，按执行器身份接单、执行、回报。

- 单文件二进制，无 Node、无 npm、无运行时依赖
- GitHub Actions 交叉编译产出 `awc-<os>-<arch>.tar.gz` + `SHA256SUMS` + `checksums.json`
- 安装与升级走 `awc-install.sh`，`awc install` 负责切换本机版本

## 安装

```sh
curl -fsSL https://raw.githubusercontent.com/mcjac1024/awc/master/scripts/awc-install.sh | sh -s -- --version v0.8.0
```

安装后可自检：

```sh
awc --version
awc -probe
awc status
awc workers
```

## 托管运行时

平台创建一个运行时实例后，用安装页给出的命令接入：

```sh
awc connect --server-url https://<platform> --token <ticket> --runtime-instance-id <id>
```

接入后 `awc` 每 15 秒与平台对账一次期望绑定（`desired revision=… bindings=N workers=N`）， 平台新增一个执行智能体就多一个 worker，不需要重启。

### 单进程（默认）

默认 `AWC_WORKER_MODE=inprocess`：一个 `awc` 进程内以协程运行全部 worker， 所以一台机器无论接了几个执行智能体，进程数始终是 1。

```sh
awc workers --instance <id>
# mode=in-process updatedAt=… workers=8
# executor=10010 provider=pi mode=in-process health=ok restarts=0 panics=0
```

隔离边界：

| 故障 | 单进程模式 |
|---|---|
| worker panic | 被捕获、记录、标记退出，下一轮对账重启；其他 worker 不受影响 |
| worker 返回错误 | 同上 |
| 任务里的模型 CLI 崩溃 | CLI 是子进程，只影响该任务 |
| `os.Exit` / 运行时致命错误 | 会结束整个 `awc` 进程 |

需要连致命错误也隔离时切回进程模式（每个 worker 一个子进程）：

```sh
AWC_WORKER_MODE=process awc connect --server-url … --token … --runtime-instance-id <id>
```

健康快照写在 `<state>/workers.json`，`awc workers --json` 输出原始结构， `awc workers` 输出可读表格并把异常项标成 `DOWN` 或 `degraded`。 进程级的 goroutine 栈仍可用 `SIGQUIT` 获取。

## 交付行为

- 仓库任务由执行器代为提交推送，提交作者是执行该任务的员工，不是公共身份。
- 推送被拒（远端分支已被同一交付轮次推进）时，执行器会先把本轮提交 rebase 到远端分支顶端再推，前一次提交不会被丢弃或回退。
- 只读、只提交、只推送由平台下发的仓库策略决定（`policy.json`），执行器不自行放宽。

## 常用命令

```sh
awc connect --server-url <platform> --token <ticket> --runtime-instance-id <id>
awc runtime resume --server-url <platform>
awc service install|start|stop|status|uninstall [--instance ID]
awc restart [--instance ID]
awc logs [-f] [-n N]
awc start|stop|status|logs|doctor
awc workers [--json] [--instance ID]
```

## 构建

```sh
go build -trimpath -ldflags "-s -w -X main.buildVersion=$(git describe --tags --always)" -o dist/awc ./cmd/awc
```

发布：推送 `v*` 标签，或手动触发 `release` workflow（`gh workflow run release.yml -f tag=v0.8.0`）。 产物见 Releases，`checksums.json` 供 `awc-install.sh` 校验。

[运行 pi/omp 执行器](docs/development/pi.zh.md) · [运行 Codex 执行器](docs/development/codex.zh.md) · [运行 Claude Code 执行器](docs/development/claude.zh.md) · [执行器协议](docs/protocol/README.zh.md) · [文档维护约定](docs/README.zh.md)
