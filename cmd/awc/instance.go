package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mcjac1024/awc/internal/appdirs"
)

// currentPointer records the instance a bare command defaults to. The
// installer writes it, so `awc status` after an install needs no environment.
const currentPointer = "current"

// layoutFor resolves root and instance for a command that may not have been
// given either. Nothing is created here: read-only commands must not leave a
// directory behind.
func layoutFor(explicit string) (appdirs.Layout, error) {
	root, err := appdirs.RootPath()
	if err != nil {
		return appdirs.Layout{}, err
	}
	return appdirs.Layout{Root: root, Instance: resolveInstance(root, explicit)}, nil
}

// resolveInstance picks the instance a command acts on. An explicit flag wins,
// then AWC_INSTANCE_ID (set by the service unit), then the installer's pointer,
// then the only directory that exists, then the most recently used one.
func resolveInstance(root, explicit string) string {
	if explicit != "" {
		return explicit
	}
	if id := os.Getenv("AWC_INSTANCE_ID"); id != "" {
		return id
	}
	if raw, err := os.ReadFile(filepath.Join(root, currentPointer)); err == nil {
		if id := strings.TrimSpace(string(raw)); id != "" {
			return id
		}
	}
	ids := instanceIDs(root)
	if len(ids) == 1 {
		return ids[0]
	}
	if len(ids) > 1 {
		return mostRecentInstance(root, ids)
	}
	return "local"
}

// rememberInstance points bare commands at the runtime that was just enrolled
// or supervised.
func rememberInstance(root, instance string) {
	if root == "" || instance == "" || instance == "local" {
		return
	}
	_ = os.WriteFile(filepath.Join(root, currentPointer), []byte(instance+"\n"), 0o600)
}

func instanceIDs(root string) []string {
	entries, err := os.ReadDir(filepath.Join(root, "instances"))
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	return ids
}

// mostRecentInstance prefers an instance whose process is still alive, then
// the one that wrote state last. Both signals cover the two ways a runtime
// runs: foreground (pid file) and service-managed (state writes only).
func mostRecentInstance(root string, ids []string) string {
	best := ids[0]
	bestLive := false
	var bestAt time.Time
	for _, id := range ids {
		dir := filepath.Join(root, "instances", id)
		_, live := runningPID(filepath.Join(dir, "run"))
		at := touchedAt(dir)
		switch {
		case live && !bestLive:
			best, bestLive, bestAt = id, true, at
		case live == bestLive && at.After(bestAt):
			best, bestAt = id, at
		}
	}
	return best
}

// touchedAt is when this instance last enrolled or wrote runtime state.
func touchedAt(dir string) time.Time {
	var latest time.Time
	for _, name := range []string{"config.json", "state"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	if latest.IsZero() {
		if info, err := os.Stat(dir); err == nil {
			return info.ModTime()
		}
	}
	return latest
}

// serviceState reports the supervisor's view. A service-managed runtime has no
// pid file, so `awc status` would otherwise call a live instance "stopped".
func serviceState(instance string) string {
	label := serviceLabel(instance)
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.Command("launchctl", "print", "gui/"+strconv.Itoa(os.Getuid())+"/"+label).Output()
		if err != nil {
			return ""
		}
		state, pid := launchdState(string(out))
		switch {
		case state == "":
			return "loaded"
		case pid != "":
			return state + " pid=" + pid
		default:
			return state
		}
	case "linux":
		out, err := exec.Command("systemctl", "--user", "is-active", label+".service").Output()
		if err != nil {
			return ""
		}
		if state := strings.TrimSpace(string(out)); state != "" && state != "inactive" && state != "unknown" {
			return state
		}
	}
	return ""
}

// serviceRunning reports a supervisor state that is alive or on its way up.
// launchd reports "spawn scheduled" between bootstrap and exec, which is not a
// stop: treating it as one makes `restart` look like it killed the runtime.
func serviceRunning(state string) bool {
	return strings.HasPrefix(state, "running") ||
		strings.Contains(state, "pid=") ||
		state == "spawn scheduled" ||
		state == "starting"
}

// servicePhase is the word a reader expects for that state.
func servicePhase(state string) string {
	if strings.HasPrefix(state, "running") || strings.Contains(state, "pid=") {
		return "running"
	}
	return "starting"
}

// launchdState reads the top-level `state` and the first `pid` of a
// `launchctl print` dump. Nested per-process blocks repeat "state = active";
// the job's own state is the first one, and it is the one that matters.
func launchdState(out string) (string, string) {
	state, pid := "", ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if value, ok := strings.CutPrefix(line, "state = "); ok && state == "" {
			state = value
			continue
		}
		if value, ok := strings.CutPrefix(line, "pid = "); ok && pid == "" {
			pid = value
		}
	}
	return state, pid
}
