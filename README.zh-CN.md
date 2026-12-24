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
| M1 | `awc` 子命令面（connect/start/stop/status/version） | 进行中 |
| M2 | CLI 探测与上报 | 计划 |
| M3 | 托管运行时协议（`/api/runtime-control/v1`） | 计划 |
| M4 | `awc-install.sh` 安装/升级/服务化 | 计划 |

## 构建

```sh
go build -trimpath -ldflags "-s -w -X main.buildVersion=$(git describe --tags --always)" -o dist/awc ./cmd/awc
tar -C dist -czf dist/awc-$(go env GOOS)-$(go env GOARCH).tar.gz awc
```

发布：推送 `v*` 标签，或手动触发 `release` workflow。产物见 Releases。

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
