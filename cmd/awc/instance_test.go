package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// resolveInstance decides which runtime a bare `awc status` speaks about, so
// each precedence step is pinned: getting it wrong reports the wrong instance
// as stopped.
func TestResolveInstancePrecedence(t *testing.T) {
	root := t.TempDir()
	instances := filepath.Join(root, "instances")
	for _, id := range []string{"10032", "10033"} {
		if err := os.MkdirAll(filepath.Join(instances, id), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("AWC_INSTANCE_ID", "")

	if got := resolveInstance(root, "explicit"); got != "explicit" {
		t.Errorf("explicit flag: got %q", got)
	}

	t.Setenv("AWC_INSTANCE_ID", "10032")
	if got := resolveInstance(root, ""); got != "10032" {
		t.Errorf("env: got %q", got)
	}
	t.Setenv("AWC_INSTANCE_ID", "")

	if err := os.WriteFile(filepath.Join(root, currentPointer), []byte("10033\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveInstance(root, ""); got != "10033" {
		t.Errorf("current pointer: got %q", got)
	}
	if err := os.Remove(filepath.Join(root, currentPointer)); err != nil {
		t.Fatal(err)
	}

	// No pointer: the instance that wrote state most recently wins, because a
	// service-managed runtime leaves no pid file to tell them apart.
	older := time.Now().Add(-time.Hour)
	newer := time.Now()
	for id, at := range map[string]time.Time{"10032": older, "10033": newer} {
		dir := filepath.Join(instances, id, "state")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := resolveInstance(root, ""); got != "10033" {
		t.Errorf("most recent: got %q", got)
	}

	if got := resolveInstance(t.TempDir(), ""); got != "local" {
		t.Errorf("empty root falls back to local: got %q", got)
	}
}

func TestResolveInstanceSingleDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AWC_INSTANCE_ID", "")
	if err := os.MkdirAll(filepath.Join(root, "instances", "10034"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := resolveInstance(root, ""); got != "10034" {
		t.Errorf("only instance should be chosen: got %q", got)
	}
}

// launchctl print repeats "state = active" inside per-process blocks; the job
// state is the first one.
func TestLaunchdStateIgnoresNestedBlocks(t *testing.T) {
	out := "gui/501/com.autowonder.awc.10033 = {\n\tstate = running\n\tprogram = /x\n\tpid = 40099\n\tprocess = {\n\t\tstate = active\n\t}\n}\n"
	state, pid := launchdState(out)
	if state != "running" || pid != "40099" {
		t.Fatalf("got state=%q pid=%q", state, pid)
	}
}
