package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// WorkerProcess is one managed executor: a child `awc connect` that owns the
// executor websocket and the local CLI it drives. The manager never speaks the
// executor protocol itself, so a worker crash cannot wedge the control loop.
type WorkerProcess struct {
	ExecutorID   Decimal
	Generation   Decimal
	ConfigRef    string
	ConfigSha256 string
	ConfigVer    Decimal
	Provider     string
	DataRoot     string
	StartedAt    time.Time
	PID          int
	State        string
}

type workerChild struct {
	proc    WorkerProcess
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	done    chan struct{}
	restart int
	// inProcess workers run inside the manager; exited reports that the goroutine returned.
	inProcess bool
	exited    atomic.Bool
	// lastError keeps the most recent failure so `awc workers` can name the broken worker.
	lastError atomic.Value
	panics    atomic.Int32
	restarts  atomic.Int32
}

// WorkerSpec carries everything an in-process worker needs to connect on its own.
type WorkerSpec struct {
	ExecutorID Decimal
	Harness    string
	Credential string
	// ManagerCredential and WorkerGeneration are per binding, so they travel in the spec
	// instead of the process-wide environment an in-process worker cannot vary.
	ManagerCredential string
	WorkerGeneration  Decimal
	StateDir          string
	Capacity          int
	CLIPath           string
}

// Supervisor reconciles the desired binding list with running child processes.
// It is driven once per inventory tick; there is no second control loop.
type Supervisor struct {
	Binary     string
	ServerURL  string
	InstallID  string
	Root       string
	Log        func(string, ...any)
	ProviderOf func(providerID string) string
	// Runner replaces the worker subprocess with an in-process goroutine, which keeps the
	// runtime at one OS process. A nil Runner keeps process isolation.
	Runner func(context.Context, WorkerSpec) error
	// StatePath receives the reconciled worker table so `awc workers` can report it from
	// another process, including workers that already crashed.
	StatePath string
	// WorkerRunner is the LoopOptions name for Runner; both point at the same hook.
	WorkerRunner func(context.Context, WorkerSpec) error
	// ManagerCredential lets each worker attest admissions itself
	// (POST /admissions/prepared requires the manager principal, not the worker one).
	ManagerCredential string

	mu      sync.Mutex
	running map[int64]*workerChild
}

// cliName is the executable each harness drives.
func cliName(harness string) string {
	switch harness {
	case "pi":
		return "omp"
	case "claude":
		return "claude"
	case "codex":
		return "codex"
	case "opencode":
		return "opencode"
	default:
		return harness
	}
}

// lookupCLI resolves a coding CLI even when the manager runs under launchd or
// systemd, whose PATH does not include the user's package-manager directories.
func lookupCLI(harness string) string {
	name := cliName(harness)
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
		filepath.Join(home, ".local", "bin", name),
		filepath.Join(home, "bin", name),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// providerFlag maps the platform's provider id onto the CLI selector the
// executor harness expects, and the flag that carries the local binary path.
func providerLaunch(providerID string) (harness string, flag string) {
	switch providerID {
	case "pi":
		return "pi", "--pi"
	case "claude":
		return "claude", "--claude"
	case "codex":
		return "codex", "--codex"
	case "opencode":
		return "opencode", "--opencode"
	default:
		return providerID, ""
	}
}

// Reconcile starts missing workers and stops workers whose binding disappeared.
// It returns the snapshots of the workers that are alive after the pass.
func (s *Supervisor) Reconcile(ctx context.Context, client *Client, snapshot DesiredSnapshot) []WorkerProcess {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		s.running = map[int64]*workerChild{}
	}
	logf := s.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}

	want := map[int64]BindingSpec{}
	for _, binding := range snapshot.Bindings {
		if strings.EqualFold(binding.DesiredState, "STOPPED") {
			continue
		}
		want[int64(binding.ExecutorID)] = binding
	}

	// Stop workers whose binding was removed or stopped.
	for id, child := range s.running {
		if _, ok := want[id]; ok {
			continue
		}
		logf("worker %d: binding removed, stopping", id)
		child.cancel()
		delete(s.running, id)
	}

	var alive []WorkerProcess
	for id, binding := range want {
		child, ok := s.running[id]
		if ok && child.proc.ConfigRef == binding.ConfigRef {
			if !child.exited.Load() && (child.cmd == nil || child.cmd.ProcessState == nil) {
				alive = append(alive, child.proc)
				continue
			}
			logf("worker %d: exited, restarting", id)
			child.restarts.Add(1)
			delete(s.running, id)
		}
		started, err := s.start(ctx, client, binding)
		if err != nil {
			logf("worker %d: start failed: %v", id, err)
			continue
		}
		s.running[id] = started
		alive = append(alive, started.proc)
	}
	s.persist()
	return alive
}

// persist writes the worker table so an operator can inspect which worker is unhealthy
// without attaching to the manager process.
func (s *Supervisor) persist() {
	if s.StatePath == "" {
		return
	}
	type row struct {
		ExecutorID int64  `json:"executorId"`
		Provider   string `json:"provider"`
		Mode       string `json:"mode"`
		StartedAt  string `json:"startedAt"`
		Restarts   int32  `json:"restarts"`
		Panics     int32  `json:"panics"`
		LastError  string `json:"lastError,omitempty"`
		Running    bool   `json:"running"`
	}
	rows := make([]row, 0, len(s.running))
	for id, child := range s.running {
		mode := "process"
		if child.inProcess {
			mode = "in-process"
		}
		last := ""
		if v, ok := child.lastError.Load().(string); ok {
			last = v
		}
		rows = append(rows, row{
			ExecutorID: id,
			Provider:   child.proc.Provider,
			Mode:       mode,
			StartedAt:  child.proc.StartedAt.UTC().Format(time.RFC3339),
			Restarts:   child.restarts.Load(),
			Panics:     child.panics.Load(),
			LastError:  last,
			Running:    !child.exited.Load(),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ExecutorID < rows[j].ExecutorID })
	payload, err := json.MarshalIndent(map[string]any{
		"updatedAt":  time.Now().UTC().Format(time.RFC3339),
		"workerMode": s.workerMode(),
		"workers":    rows,
	}, "", "  ")
	if err != nil {
		return
	}
	tmp := s.StatePath + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, s.StatePath)
}

func (s *Supervisor) workerMode() string {
	if s.Runner != nil {
		return "in-process"
	}
	return "process"
}

func (s *Supervisor) start(ctx context.Context, client *Client, binding BindingSpec) (*workerChild, error) {
	auth, err := client.BindingAuthorization(ctx, binding.ExecutorID, binding.ConfigRef)
	if err != nil {
		return nil, err
	}
	harness, binaryFlag := providerLaunch(auth.ProviderIdentity.ProviderID)
	if harness == "" {
		harness = binding.ProviderID
	}

	root := filepath.Join(s.Root, "workers", fmt.Sprint(int64(binding.ExecutorID)))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	logPath := filepath.Join(root, "worker.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}

	wsURL := strings.Replace(s.ServerURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1)
	wsURL = strings.TrimSuffix(wsURL, "/") + "/ws/executor"

	if s.Runner != nil {
		return s.startInProcess(ctx, binding, auth, harness, root, s.logfOrNop()), nil
	}

	args := []string{"connect",
		"--ws-url", wsURL,
		"--token", auth.Credential,
		"--executor-id", fmt.Sprint(int64(binding.ExecutorID)),
		"--provider", harness,
		"--memory-mode", "platform",
		"--max-tasks", "4",
	}
	if binaryFlag != "" {
		path := s.ProviderOf(harness)
		if path == "" {
			path = lookupCLI(harness)
		}
		if path == "" {
			logFile.Close()
			return nil, fmt.Errorf("%s CLI not found on this machine", cliName(harness))
		}
		args = append(args, binaryFlag, path)
	}
	for _, option := range launchOptions(auth.Config) {
		args = append(args, option[0], option[1])
	}

	workerCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(workerCtx, s.Binary, args...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"AWC_INSTANCE_ID=worker-"+fmt.Sprint(int64(binding.ExecutorID)),
		"AWC_ROOT="+root,
		"AWC_WORKER_GENERATION="+fmt.Sprint(int64(auth.WorkerGeneration)),
		"AWC_MANAGER_CREDENTIAL="+s.ManagerCredential,
	)
	if err := cmd.Start(); err != nil {
		cancel()
		logFile.Close()
		return nil, err
	}
	child := &workerChild{
		proc: WorkerProcess{
			ExecutorID:   binding.ExecutorID,
			Generation:   auth.WorkerGeneration,
			ConfigRef:    auth.ConfigRef,
			ConfigSha256: auth.ConfigSha256,
			ConfigVer:    auth.ConfigVersion,
			Provider:     harness,
			DataRoot:     root,
			StartedAt:    time.Now(),
			PID:          cmd.Process.Pid,
			State:        "IDLE",
		},
		cmd:    cmd,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		logFile.Close()
		close(child.done)
	}()
	s.Log("worker %d: started pid=%d provider=%s", int64(binding.ExecutorID), cmd.Process.Pid, harness)
	return child, nil
}

// launchOptions converts the platform's frozen launch config into CLI flags.
// Only the documented keys are forwarded; anything else is left to the CLI's
// own configuration rather than guessed into a flag.
func (s *Supervisor) logfOrNop() func(string, ...any) {
	if s.Log == nil {
		return func(string, ...any) {}
	}
	return s.Log
}

// startInProcess runs the worker inside the manager process. It keeps the same
// supervision contract: the goroutine owns one executor connection, and the
// supervisor restarts it once it returns.
func (s *Supervisor) startInProcess(ctx context.Context, binding BindingSpec, auth BindingAuthorization,
	harness, root string, logf func(string, ...any)) *workerChild {
	workerCtx, cancel := context.WithCancel(ctx)
	child := &workerChild{
		cancel:    cancel,
		done:      make(chan struct{}),
		inProcess: true,
		proc: WorkerProcess{
			ExecutorID:   binding.ExecutorID,
			Generation:   auth.WorkerGeneration,
			ConfigRef:    auth.ConfigRef,
			ConfigSha256: auth.ConfigSha256,
			ConfigVer:    auth.ConfigVersion,
			Provider:     harness,
			DataRoot:     root,
			StartedAt:    time.Now(),
			State:        "IDLE",
		},
	}
	cliPath := ""
	if s.ProviderOf != nil {
		cliPath = s.ProviderOf(harness)
	}
	spec := WorkerSpec{
		ExecutorID:        binding.ExecutorID,
		Harness:           harness,
		Credential:        auth.Credential,
		ManagerCredential: s.ManagerCredential,
		WorkerGeneration:  auth.WorkerGeneration,
		StateDir:          filepath.Join(root, "runtime"),
		Capacity:          4,
		CLIPath:           cliPath,
	}
	go func() {
		defer close(child.done)
		defer child.exited.Store(true)
		// One worker must not take the runtime with it: a panic is contained here and the
		// supervisor starts a fresh worker on the next reconcile.
		defer func() {
			if recovered := recover(); recovered != nil {
				child.panics.Add(1)
				child.lastError.Store(fmt.Sprintf("panic: %v", recovered))
				logf("worker %d: in-process worker panicked: %v", int64(binding.ExecutorID), recovered)
			}
		}()
		if err := s.Runner(workerCtx, spec); err != nil && workerCtx.Err() == nil {
			child.lastError.Store(err.Error())
			logf("worker %d: in-process worker stopped: %v", int64(binding.ExecutorID), err)
		}
	}()
	logf("worker %d: started in-process provider=%s", int64(binding.ExecutorID), harness)
	return child
}

func launchOptions(raw json.RawMessage) [][2]string {
	if len(raw) == 0 {
		return nil
	}
	var config struct {
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoningEffort"`
		ContextWindow   string `json:"contextWindow"`
	}
	if json.Unmarshal(raw, &config) != nil {
		return nil
	}
	var out [][2]string
	if config.Model != "" {
		out = append(out, [2]string{"--model", config.Model})
		if config.ReasoningEffort != "" {
			out = append(out, [2]string{"--reasoning-effort", config.ReasoningEffort})
		}
		if config.ContextWindow != "" {
			out = append(out, [2]string{"--context-window", config.ContextWindow})
		}
	}
	return out
}

// StopAll terminates every child; used when the manager shuts down.
func (s *Supervisor) StopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, child := range s.running {
		s.Log("worker %d: stopping", id)
		child.cancel()
	}
	s.running = map[int64]*workerChild{}
}
