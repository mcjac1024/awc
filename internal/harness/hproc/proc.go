package hproc

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// Command starts a harness CLI in its own process group. A coding agent launches browsers,
// servers and watchers whose working directories are arbitrary; killing only the direct child
// leaves them running. The group lets the executor reclaim the whole tree.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

// KillGroup reaps children that outlived the harness process (headless Chrome, dev servers).
// The group id is the dead leader's pid and is never reused while members survive.
func KillGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
