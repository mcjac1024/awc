package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mcjac1024/awc/internal/probe"
)

// LoopOptions configures the long-lived managed runtime.
type LoopOptions struct {
	ServerURL string
	// Release is this client's build, reported so the platform can show and
	// compare the version a machine actually runs.
	Release  string
	Ticket   string
	OS       string
	Arch     string
	Instance string
	Interval time.Duration
	// StateDir persists the manager credential so a restart does not need the
	// one-shot registration ticket again.
	StateDir string
	// WorkerRunner runs each bound executor inside this process instead of forking a
	// child `awc connect`. Nil keeps one child process per worker for crash isolation.
	WorkerRunner func(context.Context, WorkerSpec) error
	Providers    func(context.Context) []probe.Provider
	// Once enrolls, adopts and reports inventory a single time, then returns.
	// The launcher uses it to persist the manager credential before handing the
	// long-lived supervision to a service manager.
	Once bool
	// Binary is the awc executable used for worker children; defaults to os.Executable.
	Binary string
	// CLIPath is the local coding CLI the workers drive (omp/claude/codex).
	// Empty lets each child resolve it from its own PATH.
	CLIPath string
	// Log receives progress lines; defaults to stderr.
	Log func(string, ...any)
	// RequireInstallProof mirrors the platform's require-install-proof setting.
	// When false the client does not attempt the signed install transaction;
	// the instance is admitted on inventory alone.
	RequireInstallProof bool
}

// LoopReport is what the caller prints when the loop exits.
type LoopReport struct {
	Admission       string
	Lifecycle       string
	DesiredRevision Decimal
}

// persistedState survives restarts between the one-shot enrollment and later
// supervision runs.
type persistedState struct {
	ServerURL         string  `json:"serverUrl"`
	InstallationID    string  `json:"installationId"`
	InstanceID        Decimal `json:"instanceId"`
	ManagerCredential string  `json:"managerCredential"`
	OS                string  `json:"os"`
	Arch              string  `json:"arch"`
}

// RunLoop enrolls (once), adopts ownership, then reports inventory forever.
// Worker supervision builds on the desired snapshot returned here.
func RunLoop(ctx context.Context, opts LoopOptions) (LoopReport, error) {
	logf := opts.Log
	if logf == nil {
		logf = func(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }
	}
	if opts.Interval <= 0 {
		opts.Interval = 15 * time.Second
	}
	state, err := loadState(opts.StateDir)
	if err != nil {
		return LoopReport{}, err
	}
	// resume needs no arguments: the enrolled machine already knows where it
	// registered, so a restart is one word on the command line.
	if opts.ServerURL == "" {
		opts.ServerURL = state.ServerURL
	}
	if opts.ServerURL == "" {
		return LoopReport{}, fmt.Errorf("server URL unknown: pass --server-url or enroll first")
	}

	// The stored manager credential is reused; otherwise the one-shot
	// registration ticket authorizes enrollment.
	client := NewClient(opts.ServerURL, state.ManagerCredential)
	if state.ManagerCredential == "" {
		client.Credential = opts.Ticket
		enrollment, err := client.Enroll(ctx, opts.OS, opts.Arch)
		if err != nil {
			return LoopReport{}, fmt.Errorf("enroll: %w", err)
		}
		auth, err := client.Register(ctx, enrollment.RequestID, opts.OS, opts.Arch)
		if err != nil {
			return LoopReport{}, fmt.Errorf("register: %w", err)
		}
		state = persistedState{
			ServerURL:         opts.ServerURL,
			InstallationID:    enrollment.InstallationID,
			InstanceID:        auth.RuntimeInstanceID,
			ManagerCredential: auth.ManagerCredential,
			OS:                opts.OS,
			Arch:              opts.Arch,
		}
		if err := saveState(opts.StateDir, state); err != nil {
			return LoopReport{}, err
		}
		logf("enrolled instance=%d installation=%s", int64(state.InstanceID), state.InstallationID)
	}

	// Claim the epoch: the platform only accepts inventory from an owned
	// manager, and the expected epoch must match what the row currently holds.
	desiredEpoch := Decimal(0)
	if status, err := client.Status(ctx); err == nil {
		if fence, ok := status["controlFence"].(map[string]any); ok {
			desiredEpoch = decimalField(fence, "managerEpoch")
		}
	}
	fence, err := client.Adopt(ctx, desiredEpoch)
	if err != nil {
		return LoopReport{}, fmt.Errorf("adopt epoch %d: %w", int64(desiredEpoch), err)
	}
	logf("adopted managerEpoch=%d desiredRevision=%d commitRevision=%d",
		int64(fence.ManagerEpoch), int64(fence.DesiredRevision), int64(fence.CommitRevision))

	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()
	// The manager only reconciles on ticks: no second control loop can race the
	// platform's desired revision.
	var supervisor *Supervisor
	if !opts.Once {
		binary := opts.Binary
		if binary == "" {
			binary, _ = os.Executable()
		}
		supervisor = &Supervisor{
			Binary:            binary,
			ServerURL:         opts.ServerURL,
			InstallID:         state.InstallationID,
			Root:              filepath.Join(opts.StateDir, ".."),
			Log:               logf,
			Runner:            opts.WorkerRunner,
			StatePath:         filepath.Join(opts.StateDir, "workers.json"),
			ManagerCredential: state.ManagerCredential,
			ProviderOf: func(string) string {
				return opts.CLIPath
			},
		}
		defer supervisor.StopAll()
	}
	// A first install must be proven before the instance can be admitted: the
	// platform only dispatches once commitRevision>0. Do it once, up front.
	if opts.RequireInstallProof && !opts.Once && supervisor != nil && int64(fence.CommitRevision) == 0 {
		committed, err := install(ctx, client, state, opts, supervisor, fence.DesiredRevision, fence.ManagerEpoch)
		switch {
		case errors.Is(err, errNoRegisteredRelease):
			logf("first install deferred: %v", err)
		case err != nil:
			logf("first install: %v", err)
		case committed:
			logf("first install committed")
		}
	}

	var workers []WorkerProcess
	var report LoopReport
	for {
		providers := opts.Providers(ctx)
		ack, err := client.Inventory(ctx, InventoryReport{
			ManagerEpoch:     fence.ManagerEpoch,
			ObservedRevision: fence.DesiredRevision,
			ObservedRelease:  opts.Release,
			LifecycleState:   "READY",
			ResourceSummary:  ResourceSummary(providers),
		})
		if err != nil {
			logf("inventory failed: %v", err)
			if opts.Once {
				return report, fmt.Errorf("inventory: %w", err)
			}
		} else {
			report = LoopReport{Admission: ack.Admission, Lifecycle: ack.Lifecycle, DesiredRevision: ack.DesiredRevision}
			if snapshot, err := client.Desired(ctx, ack.DesiredRevision, ""); err == nil {
				if supervisor != nil {
					workers = supervisor.Reconcile(ctx, client, snapshot)
				}
				logf("desired revision=%d bindings=%d workers=%d",
					int64(snapshot.Revision), len(snapshot.Bindings), len(workers))
				// Follow the platform's desired revision. The next inventory must
				// report the revision we actually reconciled, or dispatch rejects us
				// with observed_revision != desired_revision and work stays deferred.
				if snapshot.Revision > fence.DesiredRevision {
					fence.DesiredRevision = snapshot.Revision
				}
			}
		}
		if opts.Once {
			return report, nil
		}
		select {
		case <-ctx.Done():
			return report, nil
		case <-ticker.C:
		}
	}
}

func stateFile(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "managed-state.json")
}

func loadState(dir string) (persistedState, error) {
	path := stateFile(dir)
	if path == "" {
		return persistedState{}, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return persistedState{}, nil
	}
	if err != nil {
		return persistedState{}, fmt.Errorf("read %s: %w", path, err)
	}
	var state persistedState
	if err := json.Unmarshal(raw, &state); err != nil {
		return persistedState{}, fmt.Errorf("decode %s: %w", path, err)
	}
	return state, nil
}

func saveState(dir string, state persistedState) error {
	path := stateFile(dir)
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	body, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o600)
}
