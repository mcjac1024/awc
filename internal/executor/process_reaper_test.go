package executor

import (
	"os"
	"testing"
)

const psSample = `  3282 /Applications/Chrome --headless --user-data-dir=/root/task-10163/workspace/verify/chrome-prof about:blank
 27511 /Users/x/.awc/bin/awc runtime resume --server-url http://127.0.0.1:7001
  4242 /root/task-101630/workspace/verify/chrome-prof/x
  4343 node /root/task-10163/workspace/preview.js
`

func TestProcessesMentioningMatchesWholePathSegments(t *testing.T) {
	pids := processesMentioning(psSample, "/root/task-10163", os.Getpid())
	if len(pids) != 2 || pids[0] != 3282 || pids[1] != 4343 {
		t.Fatalf("pids=%v", pids)
	}
}

func TestProcessesMentioningSkipsSelfAndUnrelated(t *testing.T) {
	self := 27511
	if pids := processesMentioning(psSample, "/Users/x/.awc", self); len(pids) != 0 {
		t.Fatalf("killed itself: %v", pids)
	}
	if pids := processesMentioning(psSample, "/root/task-9", 1); len(pids) != 0 {
		t.Fatalf("unexpected match: %v", pids)
	}
}

// A missing path and an empty listing are both no-ops rather than panics.
func TestReapWithoutCandidatesIsQuiet(t *testing.T) {
	if got := reapWorkspaceProcesses(""); got != 0 {
		t.Fatalf("killed=%d", got)
	}
	if got := reapWorkspaceProcesses("/nonexistent/autowonder-task-dir"); got != 0 {
		t.Fatalf("killed=%d", got)
	}
}
