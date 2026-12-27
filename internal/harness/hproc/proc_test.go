package hproc

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCommandReapsBackgroundChildren(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := Command(ctx, "sh", "-c", "sleep 60 & echo $! > "+marker+"; wait")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child := 0
	for range 100 {
		if raw, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(raw)) != "" {
			child, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if child == 0 {
		t.Fatal("background child was not started")
	}
	cancel()
	_ = cmd.Wait()
	KillGroup(cmd)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(child, 0); err == syscall.ESRCH {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("background child %d survived the harness process group kill", child)
}
