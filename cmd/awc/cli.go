package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mcjac1024/awc/internal/appdirs"
	aw "github.com/mcjac1024/awc/internal/autowonder"
	"github.com/mcjac1024/awc/internal/daemon"
	"github.com/mcjac1024/awc/internal/executor"
	"github.com/mcjac1024/awc/internal/harness"
	"github.com/mcjac1024/awc/internal/harness/claude"
	"github.com/mcjac1024/awc/internal/harness/codex"
	"github.com/mcjac1024/awc/internal/harness/opencode"
	"github.com/mcjac1024/awc/internal/harness/pi"
	"github.com/mcjac1024/awc/internal/managed"
	"github.com/mcjac1024/awc/internal/probe"
)

// dispatch handles subcommands and the platform's connect form. It returns
// true when the process is finished (the caller returns from main).
// A legacy flag invocation is left untouched so `awc -harness pi ...` keeps
// working for single-executor use.
func dispatch(ctx context.Context, args []string) bool {
	return dispatchWithService(ctx, args, serviceCmd, os.Stdout)
}

func dispatchWithService(ctx context.Context, args []string, runService func(context.Context, []string) bool, output io.Writer) bool {
	if len(args) == 0 {
		return false
	}
	if helpRequested(args) {
		fmt.Fprint(output, usageText)
		return true
	}
	switch args[0] {
	case "connect":
		return connect(ctx, args[1:])
	case "install":
		return install(args[1:])
	case "status":
		return status()
	case "workers":
		return workersCmd(args[1:])
	case "stop":
		return stop()
	case "logs":
		return showLogs(args[1:])
	case "doctor":
		return doctor(ctx)
	case "start":
		return start(args[1:])
	case "runtime":
		return runtimeCmd(ctx, args[1:])
	case "service":
		return runService(ctx, args[1:])
	case "restart":
		return runService(ctx, append([]string{"restart"}, args[1:]...))
	}
	if strings.HasPrefix(args[0], "-") {
		return false
	}
	fmt.Fprintf(os.Stderr, "unknown command %q\n", args[0])
	fmt.Fprint(os.Stderr, usageText)
	os.Exit(2)
	return true
}

func helpRequested(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

const usageText = `awc — AutoWonder client

  awc install [--root DIR] [--source PATH]   安装/切换版本（写 ~/.awc）
  awc connect --server-url URL --token TOKEN 托管模式（注册、上报、常驻）
  awc connect --ws-url URL --token TOKEN --executor-id ID --provider pi
                                             执行器模式（直连平台）
  awc runtime enroll --bootstrap-url URL [--ticket-stdin] [--package-file TARBALL]
                                             平台下发的安装脚本入口（官方 launcherPath 契约）
  awc runtime resume --server-url URL        从已保存的凭据继续（服务管理器用）
  awc service install|start|stop|status|uninstall [--instance ID] [--server-url URL]
                                             交给 launchd/systemd 常驻，关终端不停
  awc restart [--instance ID]                重启已在跑的运行时（等同 service restart）
  在任一子命令后加 --help 只显示用法，不会执行服务操作。
  awc logs [-f] [-n N]                       看当前实例日志，-f 跟随
  awc start|stop|status|logs|doctor          进程与诊断
  awc workers [--json] [--instance ID]       各 worker 健康状况（重启/panic/最后错误）
  awc -probe | -version                      探测本机 CLI / 版本
`

// connect normalizes the platform's connect form. Executor mode is rewritten
// into the legacy flag set; managed mode runs the runtime-control loop.
func connect(ctx context.Context, args []string) bool {
	opts := map[string]string{}
	for i := range args {
		if !strings.HasPrefix(args[i], "--") {
			continue
		}
		key := strings.TrimPrefix(args[i], "--")
		if eq := strings.IndexByte(key, '='); eq >= 0 {
			opts[key[:eq]] = key[eq+1:]
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			opts[key] = args[i+1]
			i++
		}
	}
	token := opts["token"]
	if token == "" {
		token = os.Getenv("AUTOWONDER_TOKEN")
	}
	if token == "" {
		log.Fatal("connect requires --token or AUTOWONDER_TOKEN")
	}

	if serverURL := opts["server-url"]; serverURL != "" {
		instance := opts["runtime-instance-id"]
		os.Setenv("AWC_INSTANCE_ID", instance)
		layout, err := appdirs.Resolve(instance)
		if err != nil {
			log.Fatal(err)
		}
		if err := layout.Ensure(); err != nil {
			log.Fatal(err)
		}
		var workerRunner func(context.Context, managed.WorkerSpec) error
		if os.Getenv("AWC_WORKER_MODE") != "process" {
			workerRunner = inProcessWorker(serverURL)
		}
		report, err := managed.RunLoop(ctx, managed.LoopOptions{
			ServerURL:           serverURL,
			Ticket:              token,
			OS:                  osName(),
			Arch:                archName(),
			Instance:            instance,
			StateDir:            layout.State(),
			Interval:            15 * time.Second,
			Providers:           probe.All,
			Release:             buildVersion,
			RequireInstallProof: requireInstallProof(),
			WorkerRunner:        workerRunner,
		})
		if err != nil {
			log.Fatalf("managed runtime failed: %v", err)
		}
		fmt.Printf("admission=%s lifecycle=%s desiredRevision=%d\n", report.Admission, report.Lifecycle, int64(report.DesiredRevision))
		return true
	}

	// Executor mode: hand the legacy flag set what it expects.
	wsURL := opts["ws-url"]
	if wsURL == "" {
		log.Fatal("connect requires --server-url (managed) or --ws-url (executor)")
	}
	base := strings.TrimSuffix(strings.TrimSuffix(wsURL, "/ws/executor"), "/")
	// The daemon needs an HTTP(S) origin; the platform hands out ws(s)://.
	base = strings.Replace(base, "wss://", "https://", 1)
	base = strings.Replace(base, "ws://", "http://", 1)
	provider := opts["provider"]
	if provider == "" {
		provider = "codex"
	}
	executorID, err := strconv.ParseInt(opts["executor-id"], 10, 64)
	if err != nil || executorID <= 0 {
		log.Fatal("connect requires --executor-id")
	}
	os.Setenv("AUTOWONDER_TOKEN", token)
	os.Setenv("AWC_INSTANCE_ID", opts["runtime-instance-id"])
	os.Args = []string{os.Args[0],
		"-url", base,
		"-executor-id", strconv.FormatInt(executorID, 10),
		"-harness", provider,
	}
	if v := opts["max-tasks"]; v != "" {
		os.Args = append(os.Args, "-capacity", v)
	}
	if v := opts["pi"]; v != "" {
		os.Args = append(os.Args, "-pi", v)
	}
	if v := opts["state-dir"]; v != "" {
		os.Args = append(os.Args, "-state-dir", v)
	}
	return false
}

// extractRelease unpacks a release archive into a temporary directory and
// returns the binary inside it. Only a single regular awc member is accepted:
// an archive is untrusted input, so nothing else may land on disk.
func extractRelease(archive string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "awc-release-")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	file, err := os.Open(archive)
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		cleanup()
		return "", func() {}, err
	}
	defer gz.Close()
	tarReader := tar.NewReader(gz)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			cleanup()
			return "", func() {}, err
		}
		if header.Typeflag != tar.TypeReg || filepath.Base(header.Name) != "awc" || header.Size > 1<<30 {
			continue
		}
		out, err := os.OpenFile(filepath.Join(dir, "awc"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
		if err != nil {
			cleanup()
			return "", func() {}, err
		}
		if _, err := io.Copy(out, tarReader); err != nil {
			out.Close()
			cleanup()
			return "", func() {}, err
		}
		out.Close()
		return filepath.Join(dir, "awc"), cleanup, nil
	}
	cleanup()
	return "", func() {}, fmt.Errorf("%s: no awc binary in archive", archive)
}

// install places this binary into the shared releases tree and points bin/awc
// at it, so every instance uses one launcher and rollback is a symlink flip.
func install(args []string) bool {
	root, source := "", ""
	for i := range args {
		switch args[i] {
		case "--root":
			if i+1 < len(args) {
				root = args[i+1]
				i++
			}
		case "--source":
			if i+1 < len(args) {
				source = args[i+1]
				i++
			}
		}
	}
	if root != "" {
		os.Setenv("AWC_ROOT", root)
	}
	layout, err := appdirs.Resolve(os.Getenv("AWC_INSTANCE_ID"))
	if err != nil {
		log.Fatal(err)
	}
	if err := layout.Ensure(); err != nil {
		log.Fatal(err)
	}
	if source == "" {
		source, err = os.Executable()
		if err != nil {
			log.Fatal(err)
		}
	}
	// Published releases ship as awc-<os>-<arch>.tar.gz; installing the archive
	// itself used to write it where the binary belongs and leave a broken link.
	if strings.HasSuffix(source, ".tar.gz") {
		unpacked, cleanup, err := extractRelease(source)
		if err != nil {
			log.Fatal(err)
		}
		defer cleanup()
		source = unpacked
	}
	sum, err := fileSHA256(source)
	if err != nil {
		log.Fatal(err)
	}
	digest := sum[:16]
	releaseDir := filepath.Join(layout.Releases(), digest, "bin")
	if err := os.MkdirAll(releaseDir, 0o700); err != nil {
		log.Fatal(err)
	}
	target := filepath.Join(releaseDir, "awc")
	if err := copyExecutable(source, target); err != nil {
		log.Fatal(err)
	}
	link := filepath.Join(layout.Bin(), "awc")
	if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
		log.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("installed %s -> %s\n", digest, link)
	return true
}

func start(args []string) bool {
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	if err := layout.Ensure(); err != nil {
		log.Fatal(err)
	}
	if pid, ok := runningPID(layout.Run()); ok {
		fmt.Printf("already running pid=%d\n", pid)
		return true
	}
	if len(args) == 0 {
		log.Fatal("start requires the connect arguments, e.g. awc start connect --server-url ...")
	}
	self, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	logFile, err := os.OpenFile(filepath.Join(layout.Logs(), "daemon.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	defer logFile.Close()
	cmd := exec.Command(self, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(), "AWC_INSTANCE_ID="+os.Getenv("AWC_INSTANCE_ID"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		log.Fatal(err)
	}
	pidPath := filepath.Join(layout.Run(), "awc.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("started pid=%d log=%s\n", cmd.Process.Pid, filepath.Join(layout.Logs(), "daemon.log"))
	return true
}

func stop() bool {
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	pid, ok := runningPID(layout.Run())
	if !ok {
		fmt.Println("not running")
		return true
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		log.Fatal(err)
	}
	_ = process.Signal(syscall.SIGTERM)
	for range 60 {
		if !processAlive(pid) {
			_ = os.Remove(filepath.Join(layout.Run(), "awc.pid"))
			fmt.Printf("stopped pid=%d\n", pid)
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = process.Signal(syscall.SIGKILL)
	fmt.Printf("killed pid=%d\n", pid)
	return true
}

func status() bool {
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	if pid, ok := runningPID(layout.Run()); ok {
		fmt.Printf("running instance=%s pid=%d root=%s\n", layout.Instance, pid, layout.Root)
		return true
	}
	state := serviceState(layout.Instance)
	if serviceRunning(state) {
		fmt.Printf("%s instance=%s via=%s state=%q log=%s\n", servicePhase(state), layout.Instance, supervisorName(), state, instanceLog(layout))
		return true
	}
	if state != "" {
		fmt.Printf("stopped instance=%s via=%s state=%q\n\nstart it: awc service start --instance %s\n", layout.Instance, supervisorName(), state, layout.Instance)
		return true
	}
	fmt.Printf("stopped instance=%s root=%s\n\nstart it: awc service start --instance %s\n", layout.Instance, layout.Root, layout.Instance)
	fmt.Println("instances:", strings.Join(instanceIDs(layout.Root), " "))
	return true
}

// supervisorName tells the reader which init system owns the process.
func supervisorName() string {
	if runtime.GOOS == "darwin" {
		return "launchd"
	}
	return "systemd"
}

// instanceLog is where the supervisor writes this instance's output.
func instanceLog(layout appdirs.Layout) string {
	return filepath.Join(layout.Logs(), layout.Instance+".log")
}

func showLogs(args []string) bool {
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	lines := "200"
	follow := false
	for i := range args {
		switch {
		case args[i] == "-n" && i+1 < len(args):
			lines = args[i+1]
		case args[i] == "-f":
			follow = true
		}
	}
	// A supervised runtime writes <instance>.log; a foreground one writes
	// daemon.log. Read whichever this instance actually produced.
	path := instanceLog(layout)
	if !fileExists(path) {
		path = filepath.Join(layout.Logs(), "daemon.log")
	}
	if !fileExists(path) {
		fmt.Fprintf(os.Stderr, "no log yet for instance %s (%s)\n", layout.Instance, path)
		return false
	}
	tailArgs := []string{"-n", lines}
	if follow {
		tailArgs = append(tailArgs, "-f")
	}
	tailArgs = append(tailArgs, path)
	cmd := exec.Command("tail", tailArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if follow {
			return true
		}
		log.Fatal(err)
	}
	return true
}

func doctor(ctx context.Context) bool {
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("root          %s\n", layout.Root)
	fmt.Printf("instance      %s\n", layout.Instance)
	if pid, ok := runningPID(layout.Run()); ok {
		fmt.Printf("process       running pid=%d\n", pid)
	} else if state := serviceState(layout.Instance); state != "" {
		fmt.Printf("process       running via=%s state=%q\n", supervisorName(), state)
	} else {
		fmt.Println("process       stopped")
	}
	fmt.Printf("log           %s\n", instanceLog(layout))
	names := make([]string, 0, len(probe.Descriptors))
	for _, d := range probe.Descriptors {
		names = append(names, d.Name)
	}
	fmt.Printf("providers     %s\n", strings.Join(names, " "))
	for _, p := range probe.All(ctx) {
		state := "unavailable"
		if p.Available {
			state = p.Version
			if state == "" {
				state = "available"
			}
		}
		fmt.Printf("  %-7s %-11s %s\n", p.Name, state, p.Path)
	}
	return true
}

func runningPID(runDir string) (int, bool) {
	raw, err := os.ReadFile(filepath.Join(runDir, "awc.pid"))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	if !processAlive(pid) {
		return 0, false
	}
	return pid, true
}

func processAlive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyExecutable(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// requireInstallProof reports whether the client should perform the signed
// install transaction. It is opt-in: the local "install and go" flow needs no
// artifact registration. Set AWC_REQUIRE_INSTALL_PROOF=true to enforce it.
func requireInstallProof() bool {
	v := strings.TrimSpace(os.Getenv("AWC_REQUIRE_INSTALL_PROOF"))
	return v == "1" || strings.EqualFold(v, "true")
}

func osName() string { return runtime.GOOS }

func archName() string { return runtime.GOARCH }

// runtimeCmd implements the launcher contract the platform's bootstrap script
// uses: it receives the one-shot registration ticket on stdin and then hands
// the machine to the managed supervision loop.
func runtimeCmd(ctx context.Context, args []string) bool {
	if len(args) > 0 && args[0] == "resume" {
		return runtimeResume(ctx, args[1:])
	}
	if len(args) == 0 || args[0] != "enroll" {
		fmt.Fprint(os.Stderr, "usage: awc runtime enroll --bootstrap-url URL [--ticket-stdin [--once]] | awc runtime resume --server-url URL\n")
		os.Exit(2)
	}
	opts := map[string]string{}
	flags := map[string]bool{}
	for i := 1; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "--") {
			continue
		}
		key := strings.TrimPrefix(args[i], "--")
		if eq := strings.IndexByte(key, '='); eq >= 0 {
			opts[key[:eq]] = key[eq+1:]
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			opts[key] = args[i+1]
			i++
			continue
		}
		flags[key] = true
	}
	serverURL := opts["bootstrap-url"]
	if serverURL == "" {
		serverURL = os.Getenv("AWC_BOOTSTRAP_URL")
	}
	if serverURL == "" {
		log.Fatal("runtime enroll requires --bootstrap-url")
	}
	ticket := opts["ticket"]
	if flags["ticket-stdin"] || ticket == "" {
		line, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<16))
		if err != nil {
			log.Fatalf("read ticket: %v", err)
		}
		ticket = strings.TrimSpace(string(line))
	}
	if ticket == "" {
		log.Fatal("runtime enroll requires a registration ticket on stdin or --ticket")
	}
	if instance := opts["runtime-instance-id"]; instance != "" {
		os.Setenv("AWC_INSTANCE_ID", instance)
	}
	once := flags["once"]
	if tarball := opts["package-file"]; tarball != "" {
		install([]string{"--source", tarball})
	}
	layout, err := layoutFor("")
	if err != nil {
		log.Fatal(err)
	}
	if err := layout.Ensure(); err != nil {
		log.Fatal(err)
	}
	rememberInstance(layout.Root, layout.Instance)
	report, err := managed.RunLoop(ctx, managed.LoopOptions{
		ServerURL:           serverURL,
		Ticket:              ticket,
		OS:                  osName(),
		Arch:                archName(),
		Instance:            layout.Instance,
		StateDir:            layout.State(),
		Interval:            15 * time.Second,
		Providers:           probe.All,
		Release:             buildVersion,
		Once:                once,
		RequireInstallProof: requireInstallProof(),
	})
	if err != nil {
		log.Fatalf("managed runtime failed: %v", err)
	}
	fmt.Printf("admission=%s lifecycle=%s desiredRevision=%d\n", report.Admission, report.Lifecycle, int64(report.DesiredRevision))
	return true
}

// inProcessWorker runs one bound executor inside the manager process, so a runtime
// with N executors stays one OS process. Crash isolation is traded for a single process.
func inProcessWorker(serverURL string) func(context.Context, managed.WorkerSpec) error {
	return func(ctx context.Context, spec managed.WorkerSpec) error {
		backends := map[string]harness.Backend{
			daemon.PiHarness:       pi.Backend{Binary: "pi"},
			daemon.CodexHarness:    codex.Backend{Binary: "codex"},
			daemon.ClaudeHarness:   claude.Backend{Binary: "claude"},
			daemon.OpencodeHarness: opencode.Backend{Binary: "opencode"},
		}
		backend, ok := backends[spec.Harness]
		if !ok {
			return fmt.Errorf("unknown harness %q", spec.Harness)
		}
		if spec.CLIPath != "" {
			switch spec.Harness {
			case daemon.PiHarness:
				backend = pi.Backend{Binary: spec.CLIPath}
			case daemon.CodexHarness:
				backend = codex.Backend{Binary: spec.CLIPath}
			case daemon.ClaudeHarness:
				backend = claude.Backend{Binary: spec.CLIPath}
			case daemon.OpencodeHarness:
				backend = opencode.Backend{Binary: spec.CLIPath}
			}
		}
		host, err := os.Hostname()
		if err != nil {
			host = "unknown"
		}
		capacity := spec.Capacity
		if capacity <= 0 {
			capacity = 4
		}
		cfg := aw.Config{BaseURL: serverURL, ExecutorID: int64(spec.ExecutorID),
			Token: spec.Credential, Capacity: capacity, Hostname: host,
			ManagerCredential: spec.ManagerCredential, WorkerGeneration: int64(spec.WorkerGeneration)}
		opts := executor.FileOptions{MemoryMode: "platform", MemoryRevision: "platform"}
		return executor.Run(ctx, cfg, spec.StateDir, backend, nil, opts)
	}
}

// workersCmd prints the manager's reconciled worker table. It reads the state file the
// manager writes, so it works while the runtime runs and names the worker that failed.
func workersCmd(args []string) bool {
	asJSON := false
	instance := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			asJSON = true
		case args[i] == "--instance" && i+1 < len(args):
			instance = args[i+1]
			i++
		}
	}
	layout, err := appdirs.Resolve(instance)
	if err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(layout.State(), "workers.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("no worker state at %s (runtime not running in managed mode?)\n", path)
		return true
	}
	if asJSON {
		fmt.Println(string(raw))
		return true
	}
	var state struct {
		UpdatedAt  string `json:"updatedAt"`
		WorkerMode string `json:"workerMode"`
		Workers    []struct {
			ExecutorID int64  `json:"executorId"`
			Provider   string `json:"provider"`
			Mode       string `json:"mode"`
			StartedAt  string `json:"startedAt"`
			Restarts   int32  `json:"restarts"`
			Panics     int32  `json:"panics"`
			LastError  string `json:"lastError"`
			Running    bool   `json:"running"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("mode=%s updatedAt=%s workers=%d\n", state.WorkerMode, state.UpdatedAt, len(state.Workers))
	for _, w := range state.Workers {
		health := "ok"
		if !w.Running {
			health = "DOWN"
		} else if w.LastError != "" || w.Panics > 0 {
			health = "degraded"
		}
		fmt.Printf("executor=%d provider=%s mode=%s health=%s restarts=%d panics=%d", w.ExecutorID, w.Provider, w.Mode, health, w.Restarts, w.Panics)
		if w.LastError != "" {
			fmt.Printf(" lastError=%q", w.LastError)
		}
		fmt.Println()
	}
	return true
}
