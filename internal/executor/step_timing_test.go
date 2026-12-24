package executor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	aw "github.com/mcjac1024/awc/internal/autowonder"
)

func TestStageTimingWithoutGates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.zip")
	for _, enabled := range []bool{true, false} {
		files := map[string]string{"sdlc.json": `{"currentStepId":2,"steps":[{"id":1},{"id":2},{"id":3}]}`}
		if enabled {
			files["policy.json"] = `{"stageTimingEnabled":true}`
		}
		if err := os.WriteFile(path, archive(t, files), 0600); err != nil {
			t.Fatal(err)
		}
		steps, err := gatedSteps(path, false)
		if err != nil {
			t.Fatal(err)
		}
		if !enabled {
			if len(steps) != 0 {
				t.Fatal("unexpected step splitting")
			}
			continue
		}
		if len(steps) != 2 || steps[0].ID != "2" || !steps[1].timed {
			t.Fatalf("wrong steps: %+v", steps)
		}
		for _, terminal := range []string{"step.completed", "step.failed", "step.cancelled"} {
			ctx, cancel := context.WithCancel(t.Context())
			type event struct {
				EventType string
				StepID    int
				Timing    struct {
					ElapsedMs, ExternalWaitMs, ProcessingMs int64
					Operations                              []timedOperation
				}
			}
			var events []event
			timing := startTiming(77, steps[0], func(msg aw.Outgoing) {
				frame := msg.(*aw.TaskProgress)
				if frame.DispatchID != 77 {
					t.Fatal("wrong dispatch")
				}
				var e event
				if err := json.Unmarshal(frame.RuntimeEvent, &e); err != nil {
					t.Fatal(err)
				}
				events = append(events, e)
				if e.StepID != 2 {
					t.Fatal("wrong step")
				}
			})
			done := timing.beginWait("input")
			timing.waitStart = timing.waitStart.Add(-time.Millisecond)
			timing.start = timing.start.Add(-2 * time.Millisecond)
			done()
			if terminal == "step.cancelled" {
				cancel()
			}
			timing.finish(ctx, terminal != "step.completed")
			cancel()
			if len(events) != 4 || events[0].EventType != "step.started" || events[1].EventType != "operation.timing" || events[2].EventType != "step.timing" || events[3].EventType != terminal {
				t.Fatal(events)
			}
			summary := events[2].Timing
			if summary.ExternalWaitMs < 1 || summary.ProcessingMs+summary.ExternalWaitMs != summary.ElapsedMs || len(summary.Operations) != 1 {
				t.Fatal(summary)
			}
		}
	}
}
