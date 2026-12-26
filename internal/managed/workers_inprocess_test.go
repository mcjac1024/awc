package managed

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// In-process mode must keep the supervision contract: one goroutine per binding, no OS
// process, and the supervisor sees the worker as exited once its runner returns.
func TestStartInProcessRunsWorkerWithoutForkingAProcess(t *testing.T) {
	var started atomic.Int32
	var released = make(chan error, 1)
	supervisor := &Supervisor{
		Root: t.TempDir(),
		Log:  func(string, ...any) {},
		Runner: func(ctx context.Context, spec WorkerSpec) error {
			started.Add(1)
			if spec.ExecutorID != 7 || spec.Harness != "pi" || spec.Credential != "cred" {
				t.Errorf("unexpected spec: %+v", spec)
			}
			if spec.StateDir == "" {
				t.Error("in-process worker needs its own state directory")
			}
			select {
			case err := <-released:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	auth := BindingAuthorization{ExecutorID: 7, Credential: "cred"}
	child := supervisor.startInProcess(context.Background(), BindingSpec{ExecutorID: 7}, auth, "pi",
		t.TempDir(), supervisor.logfOrNop())

	if child.cmd != nil {
		t.Fatal("in-process worker must not fork")
	}
	if child.proc.PID != 0 {
		t.Fatal("in-process worker has no process id")
	}
	if !child.inProcess {
		t.Fatal("worker not marked in-process")
	}
	deadline := time.Now().Add(2 * time.Second)
	for started.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if started.Load() != 1 {
		t.Fatal("runner was not invoked")
	}
	if child.exited.Load() {
		t.Fatal("worker marked exited while still running")
	}

	released <- errors.New("boom")
	select {
	case <-child.done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker goroutine did not finish")
	}
	if !child.exited.Load() {
		t.Fatal("exited worker must be reported so the supervisor can restart it")
	}
}

func TestStartInProcessStopsWhenContextIsCancelled(t *testing.T) {
	supervisor := &Supervisor{
		Root: t.TempDir(),
		Log:  func(string, ...any) {},
		Runner: func(ctx context.Context, _ WorkerSpec) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	child := supervisor.startInProcess(ctx, BindingSpec{ExecutorID: 9},
		BindingAuthorization{ExecutorID: 9}, "pi", t.TempDir(), supervisor.logfOrNop())
	cancel()
	select {
	case <-child.done:
	case <-time.After(2 * time.Second):
		t.Fatal("worker ignored cancellation")
	}
}

// A panicking worker must not take the runtime down with it.
func TestInProcessWorkerPanicIsContained(t *testing.T) {
	var logMu sync.Mutex
	var logs []string
	supervisor := &Supervisor{
		Root: t.TempDir(),
		Log:  func(format string, args ...any) { logMu.Lock(); logs = append(logs, format); logMu.Unlock() },
		Runner: func(_ context.Context, spec WorkerSpec) error {
			if spec.ExecutorID == 1 {
				panic("worker one exploded")
			}
			<-make(chan struct{}) // healthy worker keeps running
			return nil
		},
	}
	panicking := supervisor.startInProcess(context.Background(), BindingSpec{ExecutorID: 1},
		BindingAuthorization{ExecutorID: 1}, "pi", t.TempDir(), supervisor.logfOrNop())
	healthyCtx, stopHealthy := context.WithCancel(context.Background())
	healthy := supervisor.startInProcess(healthyCtx, BindingSpec{ExecutorID: 2},
		BindingAuthorization{ExecutorID: 2}, "pi", t.TempDir(), supervisor.logfOrNop())
	defer stopHealthy()

	select {
	case <-panicking.done:
	case <-time.After(2 * time.Second):
		t.Fatal("panicking worker was not stopped")
	}
	if !panicking.exited.Load() {
		t.Fatal("panicking worker must be marked exited so it can be restarted")
	}
	if healthy.exited.Load() {
		t.Fatal("healthy worker was taken down by another worker's panic")
	}
	logMu.Lock()
	contained := false
	for _, line := range logs {
		if strings.Contains(line, "panicked") {
			contained = true
		}
	}
	logMu.Unlock()
	if !contained {
		t.Fatal("panic was not logged")
	}
}

// The persisted table is what `awc workers` reads, so a crashed worker must leave a trace.
func TestPersistedWorkerStateNamesTheFailedWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workers.json")
	supervisor := &Supervisor{
		Root:      t.TempDir(),
		StatePath: path,
		Log:       func(string, ...any) {},
		Runner: func(_ context.Context, spec WorkerSpec) error {
			if spec.ExecutorID == 5 {
				panic("boom")
			}
			<-make(chan struct{})
			return nil
		},
	}
	broken := supervisor.startInProcess(context.Background(), BindingSpec{ExecutorID: 5},
		BindingAuthorization{ExecutorID: 5}, "pi", t.TempDir(), supervisor.logfOrNop())
	healthyCtx, stop := context.WithCancel(context.Background())
	defer stop()
	supervisor.running = map[int64]*workerChild{5: broken}
	supervisor.running[6] = supervisor.startInProcess(healthyCtx, BindingSpec{ExecutorID: 6},
		BindingAuthorization{ExecutorID: 6}, "pi", t.TempDir(), supervisor.logfOrNop())

	select {
	case <-broken.done:
	case <-time.After(2 * time.Second):
		t.Fatal("broken worker did not stop")
	}
	supervisor.mu.Lock()
	supervisor.persist()
	supervisor.mu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		WorkerMode string `json:"workerMode"`
		Workers    []struct {
			ExecutorID int64  `json:"executorId"`
			Panics     int32  `json:"panics"`
			LastError  string `json:"lastError"`
			Running    bool   `json:"running"`
		} `json:"workers"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state.WorkerMode != "in-process" {
		t.Fatalf("mode not reported: %q", state.WorkerMode)
	}
	if len(state.Workers) != 2 {
		t.Fatalf("expected two workers, got %d", len(state.Workers))
	}
	var brokenRow, healthyRow *int
	for i := range state.Workers {
		if state.Workers[i].ExecutorID == 5 {
			brokenRow = &i
		}
		if state.Workers[i].ExecutorID == 6 {
			healthyRow = &i
		}
	}
	if brokenRow == nil || healthyRow == nil {
		t.Fatal("worker rows missing")
	}
	if state.Workers[*brokenRow].Panics != 1 || !strings.Contains(state.Workers[*brokenRow].LastError, "boom") {
		t.Fatalf("panic not recorded: %+v", state.Workers[*brokenRow])
	}
	if !state.Workers[*healthyRow].Running {
		t.Fatal("healthy worker reported down")
	}
}
