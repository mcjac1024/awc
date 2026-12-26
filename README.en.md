# awc

English | [中文](README.md)

AutoWonder client: connects one or more local CLIs (`pi`/`omp`, `codex`, `claude`) to an AutoWonder platform and executes the tasks assigned to each executor identity.

- Single binary, no Node, no npm, no runtime dependencies
- GitHub Actions cross-compiles `awc-<os>-<arch>.tar.gz` plus `SHA256SUMS` and `checksums.json`
- Installed and upgraded by `awc-install.sh`; `awc install` switches the local version

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/mcjac1024/awc/master/scripts/awc-install.sh | sh -s -- --version v0.8.0
```

Self-checks after installing:

```sh
awc --version
awc -probe
awc status
awc workers
```

## Managed runtime

After the platform creates a runtime instance, connect with the command from its setup page:

```sh
awc connect --server-url https://<platform> --token <ticket> --runtime-instance-id <id>
```

Once connected, `awc` reconciles the desired bindings every 15 seconds (`desired revision=… bindings=N workers=N`). A new execution agent on the platform adds a worker without a restart.

### Single process (default)

`AWC_WORKER_MODE=inprocess` is the default: every worker runs as a goroutine inside one `awc` process, so a machine keeps one process no matter how many execution agents it serves.

```sh
awc workers --instance <id>
# mode=in-process updatedAt=… workers=8
# executor=10010 provider=pi mode=in-process health=ok restarts=0 panics=0
```

Isolation boundaries:

| Failure | Single-process mode |
|---|---|
| worker panic | recovered, logged, marked exited and restarted on the next reconcile; other workers keep running |
| worker error | same as a panic |
| the model CLI crashes | it is a child process, so only that task is affected |
| `os.Exit` / fatal runtime error | ends the whole `awc` process |

When fatal errors must be isolated too, switch to process-per-worker:

```sh
AWC_WORKER_MODE=process awc connect --server-url … --token … --runtime-instance-id <id>
```

The health snapshot is written to `<state>/workers.json`. `awc workers --json` prints it raw and `awc workers` prints a table that marks unhealthy workers as `DOWN` or `degraded`. Process-wide goroutine stacks remain available through `SIGQUIT`.

## Delivery behaviour

- Repository tasks are committed and pushed by the executor, and the commit author is the employee that ran the task, not a shared identity.
- When a push is rejected because the remote branch already moved within the same delivery round, the executor rebases its commit onto the remote tip instead of failing: the earlier commit is never dropped or rewound.
- Read, commit and push rights come from the platform's repository policy (`policy.json`); the executor never widens them.

## Commands

```sh
awc connect --server-url <platform> --token <ticket> --runtime-instance-id <id>
awc runtime resume --server-url <platform>
awc service install|start|stop|status|uninstall [--instance ID]
awc restart [--instance ID]
awc logs [-f] [-n N]
awc start|stop|status|logs|doctor
awc workers [--json] [--instance ID]
```

## Build

```sh
go build -trimpath -ldflags "-s -w -X main.buildVersion=$(git describe --tags --always)" -o dist/awc ./cmd/awc
```

Release: push a `v*` tag, or dispatch the workflow (`gh workflow run release.yml -f tag=v0.8.0`). Assets, `SHA256SUMS` and `checksums.json` (the manifest `awc-install.sh` verifies) land in Releases.

[Run a pi/omp executor](docs/development/pi.md) · [Run a Codex executor](docs/development/codex.md) · [Run a Claude Code executor](docs/development/claude.md) · [Executor protocol](docs/protocol/README.md) · [Documentation guidelines](docs/README.md)
