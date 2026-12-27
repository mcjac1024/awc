package executor

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// reapWorkspaceProcesses terminates processes whose command line still points into a
// finished task directory. A verify step may start a browser or a preview server that
// outlives the model turn; without this the runtime leaks processes for every such task.
// Only processes naming this path are touched, and the caller never passes a live task dir.
func reapWorkspaceProcesses(dirs ...string) int {
	var names []string
	for _, dir := range dirs {
		if dir != "" {
			names = append(names, dir)
		}
	}
	if goruntime.GOOS == "windows" || len(names) == 0 {
		return 0
	}
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return 0
	}
	listing := string(out)
	self := os.Getpid()
	var targets []int
	for _, name := range names {
		targets = append(targets, processesMentioning(listing, name, self)...)
	}
	if len(targets) == 0 {
		return 0
	}
	killed := 0
	for _, pid := range targets {
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			continue
		}
		killed++
	}
	// A browser that ignores SIGTERM would survive the task forever.
	time.Sleep(500 * time.Millisecond)
	for _, pid := range targets {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	return killed
}

// processesMentioning parses `ps -axo pid=,command=` output. The path must appear as a
// whole path segment so `/x/task-1` never matches `/x/task-10`, and pid 0/self are skipped.
func processesMentioning(out, dir string, self int) []int {
	var pids []int
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimLeft(line, " ")
		if line == "" {
			continue
		}
		pidText, command, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(pidText))
		if err != nil || pid <= 0 || pid == self {
			continue
		}
		if mentionsPath(command, dir) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func mentionsPath(command, dir string) bool {
	for offset := 0; ; {
		index := strings.Index(command[offset:], dir)
		if index < 0 {
			return false
		}
		end := offset + index + len(dir)
		if end == len(command) || strings.ContainsRune("/ \t\"'=", rune(command[end])) {
			return true
		}
		offset = end
	}
}

// reapHistoricalWorkspaces clears processes left by task directories this executor no longer
// runs. It runs once at startup, before the first task is accepted.
func (r *runtime) reapHistoricalWorkspaces() {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return
	}
	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || (!strings.HasPrefix(entry.Name(), "task-") && !strings.HasPrefix(entry.Name(), "conv-")) {
			continue
		}
		dirs = append(dirs, filepath.Join(r.dir, entry.Name()))
	}
	if killed := reapWorkspaceProcesses(dirs...); killed > 0 {
		log.Printf("reaped %d processes left by finished tasks", killed)
	}
}
