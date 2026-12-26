# awc

AutoWonder 客户端守护进程（自建实现）。把一个或多个本机 CLI（`omp`/`pi`、`codex`、`claude`）接入 AutoWonder 平台，
按执行器身份接单、执行、回报。

- 单文件二进制，无 Node、无 npm、无运行时依赖
- 由 GitHub Actions 交叉编译产出 `awc-<os>-<arch>.tar.gz` + `SHA256SUMS` + `checksums.json`
- 安装与升级走 `awc-install.sh`（curl | bash），不使用 npx

## 状态

| 阶段 | 内容 | 状态 |
|---|---|---|
| M0 | 执行器协议 + 三个 provider 适配器（代码基座） | ✅ 可构建可运行 |
| M1 | `awc` 子命令面（connect/start/stop/status/version/workers） | ✅ 可用 |
| M2 | CLI 探测与上报（`awc -probe`、resourceSummary） | ✅ 可用 |
| M3 | 托管运行时协议（`/api/runtime-control/v1`） | ✅ 可用 |
| M4 | `awc-install.sh` 安装/升级/服务化 | ✅ 可用 |
| M5 | 单进程 worker（协程 + panic 兜底）与 `awc workers` 健康视图 | ✅ 可用 |

## 构建

```sh
go build -trimpath -ldflags "-s -w -X main.buildVersion=$(git describe --tags --always)" -o dist/awc ./cmd/awc
tar -C dist -czf dist/awc-$(go env GOOS)-$(go env GOARCH).tar.gz awc
```

发布：推送 `v*` 标签，或手动触发 `release` workflow。产物见 Releases。

## 单一根目录

客户端产生的所有内容都在一个 `~/.awc` 下，多实例各占一个子目录：

```
~/.awc/
├── bin/awc                      # 软链 → releases/<digest>/bin/awc（共享）
├── releases/<digest>/...        # 不可变安装，保留上一版用于回滚（共享）
├── logs/                        # 轮转日志（共享）
└── instances/
    ├── 123/
    │   ├── config.json          # 0600
    │   ├── state/               # 执行器状态、会话、产物
    │   └── run/                 # pid、双开锁
    └── 456/
```

二进制与发布版本共享，**凭据与运行状态按实例隔离**（两个实例不会共用同一个 token 或会话目录）。
不写全局 bin 目录、不写 `~/Library/Application Support`、不在二进制旁边留文件。整棵树 0700。

覆盖：`AWC_ROOT=/some/dir`；实例目录由 `AWC_INSTANCE_ID` 决定（缺省 `local`）。

## 用法（M0 形态）

```sh
AUTOWONDER_TOKEN=<executor token> ./awc \
  -harness pi -pi /opt/homebrew/bin/omp \
  -url http://127.0.0.1:7001 -executor-id <id> -capacity 2
```

`-harness` 取值：`pi`（=omp）、`codex`、`claude`。

## 许可与来源

MIT。基于 [yesz1520/autowonder-switch](https://github.com/yesz1520/autowonder-switch)（MIT）派生，
保留其版权声明；`internal/daemon/ui/dist` 为其维护页构建产物。
本仓库与阿里云无隶属关系，不代表官方发行。
