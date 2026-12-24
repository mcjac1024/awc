# 自建托管运行时（Managed Runtime）落地方案

> 目标：不依赖官方 npm 客户端，用自研守护进程接入 AutoWonder 平台，走**运行时下发**通道：
> 平台负责登记版本、签名清单、下发安装包、升级、启停；客户端负责上报本机已安装的 CLI，
> 并按平台下发的执行器身份拉起对应 CLI 执行任务。

## 1. 验收标准（Definition of Done）

全部满足才算完成，缺一不算：

| # | 验收项 | 判定方式 |
|---|---|---|
| 1 | 平台「运行时实例」显示 `READY / 可接任务` | `runtime_instance.lifecycle_state=READY, admission_state=OPEN` |
| 2 | 列表能看到自建运行时的版本号与机器名 | 页面 + `GET /api/runtime-instances` |
| 3 | 上报本机 CLI 清单（名称、路径、版本、可用性） | inventory 里出现 `providers[]`，页面可见 |
| 4 | 「创建执行智能体」后平台自动拉起 worker，无需人工跑命令 | `exec:online:<id>` 出现，无需终端操作 |
| 5 | 派单 → CLI 执行 → 结果/用量回报闭环 | dispatch 状态到 `SUCCEEDED`，产物可见 |
| 6 | 平台一键升级客户端，**不打断正在跑的任务** | 升级后 `observed_release` 变化，任务不中断 |
| 7 | 客户端文件被篡改时拒绝启动并上报 | 改任一组件字节 → readiness 校验失败 → 实例 `CLOSED` |
| 8 | 平台重启后实例自动恢复 `READY`，无需人工介入 | 平台 `up -d` 后 60s 内恢复 |

## 2. 总体架构

```mermaid
flowchart TB
  subgraph S["平台（服务端，不改代码）"]
    RC["Release 目录<br/>managed-release-catalog"]
    CT["/api/runtime-control/v1<br/>enroll/register/desired/inventory/operations"]
    AR["/api/runtime-artifacts<br/>安装包下载"]
  end
  subgraph H["开发机"]
    M["awd manager<br/>（托管角色）"]
    W1["awd worker<br/>执行器 A"]
    W2["awd worker<br/>执行器 B"]
    P["CLI 探测<br/>PATH + 登录 shell"]
    C1["omp / codex / claude"]
  end
  M -->|enroll / register| CT
  M -->|inventory + readiness| CT
  M -->|desired 轮询| CT
  M -->|下载安装包/校验清单| AR
  RC -->|平台签名下发| M
  M -->|拉起 + 监督| W1
  M -->|拉起 + 监督| W2
  W1 -->|执行器协议 WS| CT
  M --> P
  P --> C1
  W1 --> C1
```

要点：**一个二进制、两种角色**。`manager` 对平台负责生命周期；`worker` 只管跑一条执行器身份。二者同仓构建、同包分发，避免版本错配。

## 3. 仓库与代码布局（基于本 fork 扩展）

```
cmd/awd/                    # 单一入口：awd manager | awd worker
internal/managed/           # 托管协议（新增）
  enroll.go                 #   一次性注册（含机器密钥）
  register.go               #   manager 注册 + 能力声明
  desired.go                #   desired 轮询与收敛
  inventory.go              #   inventory + readiness 上报
  operations.go             #   upgrade/stop 的 phase → commit → proof
  credentials.go            #   凭据 prepare/activate/rotate
  fence.go                  #   ControlFence / ExecutionFence 语义
  bootrecord.go             #   启动记录、stop receipt
internal/probe/             # CLI 探测（新增）
  probe.go                  #   PATH + 登录 shell 解析 + TTL 缓存
  version.go                #   --version 解析
internal/harness/           # 已有：codex / claude / pi 适配器
internal/executor/          # 已有：派单、会话、用量、产物
internal/release/           # 组件自检（新增）
  verify.go                 #   逐文件 sha256 比对清单
scripts/
  package-release.sh        # 构建 + 打包 + 生成 components + catalog 条目
  install.sh                # 目标机安装脚本（供平台下发的 entrypoint 调用）
```

## 4. 平台侧配置（一次配好，永久生效）

平台已支持私有发布目录，无需改代码：

| 配置项 | 值 | 作用 |
|---|---|---|
| `autowonder.runtime.managed-release-catalog` | 挂载的 `catalog.json` | 私有发布目录 |
| `autowonder.runtime.managed-signing-key-file` | Ed25519 PKCS8 私钥 | 平台为我们的清单签名 |
| `autowonder.runtime.new-runtime-recommended-version` | 我们发布的版本号 | 决定页面推荐版本、避免误升级到官方版 |

清单条目（`UnsignedManifest`，schema 固定为 1）：

```json
[{
  "schema": 1, "releaseKey": "1.0.0-awd.1",
  "os": "darwin", "arch": "arm64",
  "artifactURL": "http://<平台>/artifacts/awd-1.0.0-darwin-arm64.tar.gz",
  "digest": "<tar.gz sha256>",
  "entrypoint": "bin/awd",
  "bootstrapABI": 1,
  "keyId": "awd-v1",
  "components": [{"path": "bin/awd", "sha256": "..."}]
}]
```

安装包托管：直接用平台自带的 S3（compose 里已有 rustfs）建 `runtime-artifacts` 桶，`artifactURL` 指向平台反代地址；不引入新的分发设施。

## 5. 协议契约（必须严格对齐服务端）

### 5.1 接口清单（`/api/runtime-control/v1`）

`enrollment` `register` `status` `desired` `inventory` `releases/{digest}`
`operations` `operations/active` `operations/phase` `operations/commit` `operations/commit-proof`
`operations/failure` `operations/stop-proof` `operations/workers/prepare`
`credentials/prepare` `credentials/activate` `credentials/rotate`
`bindings/handoff` `bindings/{id}/authorization` `adopt` `disconnect`
`client-maintenance` `client-maintenance/upgrade` `bootstrap`

DTO 以 `ManagedProtocol.java`（`Envelope / ControlFence / ExecutionFence / DesiredSnapshot / WorkerSnapshot / BootRecord / BootPending / RecoveryObservation`）和服务端校验代码为准，实现时逐字段对照。

### 5.2 readiness 的硬条件（服务端原文，缺一即 CLOSED）

1. `proof.instanceRef` 等于行的 `(installationId, id, tenantId, workspaceId)`；
2. `proof.controlFence` 等于行的 `(managerEpoch, desiredRevision, commitRevision)`；
3. `managerEpoch > 0`、`commitRevision > 0`、**无活跃 operation**、`lifecycle != STOPPED`；
4. 存在**已 COMMITTED 的 upgrade operation**，且 `targetRelease == row.desiredRelease`；
5. 若 stop 比 upgrade 更晚，需要 stop receipt 有效；
6. 各 worker 的组件摘要与清单逐项一致。

> 这六条是历史上「实例一直卡在不可接任务」的根因集合。落地方案必须从第一次安装就走「upgrade operation + boot record」，**不能直接改文件塞进去**。

### 5.3 状态机（客户端视角）

```mermaid
stateDiagram-v2
  [*] --> ENROLLED: enrollment
  ENROLLED --> REGISTERED: register + 能力声明
  REGISTERED --> CONVERGING: desired 变化
  CONVERGING --> READY: inventory 上报 readiness 通过
  READY --> CONVERGING: 新 operation（升级/停用）
  READY --> DEGRADED: 校验失败/worker 掉线
  DEGRADED --> READY: 恢复上报
  READY --> STOPPED: stop 完成 + receipt
```

## 6. CLI 探测与上报

算法（参考 multica 的 `agents_probe.go`，已验证可行）：

1. `exec.LookPath` 扫标准命令名：`omp` `pi` `codex` `claude` `cursor-agent` `qodercli`；
2. 未命中的，一次 fork 登录 shell（`$SHELL -lc`）解析 nvm/fnm/`~/.local/bin` 场景，结果缓存 30 分钟；`PATH`/`SHELL`/`HOME` 变化立即失效；
3. 每个 CLI 探 `--version`（超时 5s），失败视为不可用但不阻断其它项；
4. 上报字段：`name` `path` `version` `available` `supportsModel` `supportsReasoning` `supportsContext`；
5. 平台侧把 provider 名映射到 `client_kind`（`pi→OMP_CLI`、`codex→CODEX_CLI`、`claude→CLAUDE_CODE`）。

探测结果既用于 inventory 展示，也用于「创建执行智能体」时校验目标 CLI 是否存在。

## 7. 执行、回收与升级

| 场景 | 行为 |
|---|---|
| 派单 | manager 为每次派单生成 worker（或复用空闲 worker），带 `ExecutionGrant` + fence |
| 空闲回收 | 超过 `idleTimeout` 的 worker 退出，保留执行器身份 |
| 崩溃恢复 | worker 崩溃 → manager 上报 `RecoveryObservation`，未完成 dispatch 交回平台按 lease 判定 |
| 平台重启 | manager 重连后重新 register + inventory，**主动作废本地过期 lease**，避免孤儿拖垮实例 |
| 升级 | 先 `/operations/phase` 进入 PREPARED → 下载新包 → 校验收据 → 等任务跑完 → 切换二进制 → boot record → commit（**multica 的"空闲再切"语义**） |
| 回滚 | 保留上一版本目录，commit 失败则回退并上报 `operations/failure` |

## 8. 安全模型

- **双密钥分离**：平台持私钥签清单；客户端内置对应公钥验签。任一侧私钥泄露不影响另一侧。
- **组件自检**：启动前逐文件比对清单 sha256，任何不一致立即退出并上报（不静默降级）。
- **机器身份**：enrollment 生成 Ed25519 机器密钥，后续请求用该密钥签名，替代长期 token。
- **凭据轮换**：`credentials/prepare → activate → rotate` 三段式，旧凭据在新凭据生效后失效。
- **不做的事**：不关闭平台任何校验、不复用官方 keyId、不接受未签名清单。

## 9. 发布流水线

```
make build            # 可复现构建（-trimpath -buildvcs=false）
scripts/package-release.sh 1.0.0-awd.1
  ├─ tar czf awd-1.0.0-darwin-arm64.tar.gz bin/awd
  ├─ 逐文件 sha256 → components[]
  ├─ 计算 tar.gz digest
  ├─ 追加 catalog.json 条目（未签名）
  └─ 上传 rustfs：runtime-artifacts/awd-1.0.0-darwin-arm64.tar.gz
平台侧：bump recommended-version → 重启
客户端：desired 变化 → 走升级流程
```

发布一次 = 一条命令；平台侧只改一个推荐版本号。

## 10. 失败与降级矩阵

| 故障 | 平台侧表现 | 客户端行为 |
|---|---|---|
| 清单验签失败 | 实例 `CLOSED` | 拒绝启动，日志写明 keyId/digest |
| 组件摘要不符 | 实例 `CLOSED` | 拒绝启动，列出不符文件 |
| 升级中途断电 | operation 停在 PREPARED | 重启后继续或回滚，不进入 READY |
| worker 崩溃 | dispatch 超时 | manager 上报 recovery，重新拉起 |
| 平台不可达 | 实例 `OFFLINE` | 指数退避重连，保留本地状态 |

## 11. 交付顺序（同一套设计，无中间态）

1. 仓库骨架 + 打包流水线 + 平台三项配置 → 能下载到自己的包（验收 7、8 的基础）；
2. `enroll / register / desired / inventory` → 实例首次 `READY`（验收 1、2、7、8）；
3. `probe` 上报 CLIs → 页面可见（验收 3）；
4. worker 拉起 + 执行器协议 → 自动接单（验收 4、5）；
5. `operations` 升级链路 → 不打断任务升级（验收 6）。

每步都以本方案第 1 节对应验收项判定，不做临时方案。
