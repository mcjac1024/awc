package executor

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	aw "github.com/mcjac1024/awc/internal/autowonder"
)

// One segment spans a workflow step, including review and revision attempts.
type stepTiming struct {
	dispatch   int64
	step       workflowStep
	start      time.Time
	segment    string
	send       func(aw.Outgoing)
	mu         sync.Mutex
	waiting    int
	waitStart  time.Time
	wait       time.Duration
	operations map[string]*timedOperation
}

type timedOperation struct {
	Target    string `json:"target"`
	Operation string `json:"operation"`
	Kind      string `json:"kind"`
	Count     int    `json:"count"`
	Duration  int64  `json:"durationMs"`
}

func startTiming(dispatch int64, step workflowStep, send func(aw.Outgoing)) *stepTiming {
	if !step.timed {
		return nil
	}
	t := &stepTiming{dispatch: dispatch, step: step, start: time.Now(), segment: aw.NewResultID(), send: send, operations: make(map[string]*timedOperation)}
	t.emit("step.started", t.start, nil)
	return t
}

func (t *stepTiming) emit(kind string, at time.Time, detail any) {
	event := map[string]any{"eventType": kind, "eventId": aw.NewResultID(), "eventTime": at.UnixMilli(), "stepId": t.step.ID, "stepName": t.step.Name, "message": kind}
	if detail != nil {
		event["timing"] = detail
	}
	data, err := json.Marshal(event)
	if err == nil {
		t.send(&aw.TaskProgress{DispatchID: t.dispatch, RuntimeEvent: data})
	}
}

// Concurrent questions can overlap. Count their union once in the step total.
func (t *stepTiming) beginWait(operation string) func() {
	if t == nil {
		return func() {}
	}
	t.mu.Lock()
	start := time.Now()
	if t.waiting == 0 {
		t.waitStart = start
	}
	t.waiting++
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		end := time.Now()
		t.waiting--
		if t.waiting == 0 {
			t.wait += end.Sub(t.waitStart)
		}
		op := t.operations[operation]
		if op == nil {
			op = &timedOperation{Target: "platform", Operation: operation, Kind: "external"}
			t.operations[operation] = op
		}
		op.Count++
		op.Duration += end.Sub(start).Milliseconds()
	}
}

func (t *stepTiming) recordTurn(start time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	op := t.operations["turn"]
	if op == nil {
		op = &timedOperation{Target: "harness", Operation: "turn", Kind: "execution"}
		t.operations["turn"] = op
	}
	op.Count++
	op.Duration += time.Since(start).Milliseconds()
}

func (t *stepTiming) finish(ctx context.Context, failed bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	end := time.Now()
	elapsed := end.Sub(t.start).Milliseconds()
	wait := t.wait
	if t.waiting > 0 {
		wait += end.Sub(t.waitStart)
	}
	external := min(wait.Milliseconds(), elapsed)
	ops := make([]timedOperation, 0, len(t.operations))
	for _, op := range t.operations {
		ops = append(ops, *op)
	}
	t.mu.Unlock()
	for _, op := range ops {
		t.emit("operation.timing", end, op)
	}
	t.emit("step.timing", end, map[string]any{
		"version": 1, "segmentId": t.segment, "complete": true,
		"elapsedMs": elapsed, "processingMs": elapsed - external,
		"externalWaitMs": external, "otherWaitMs": 0, "unknownMs": 0,
		"observationDelayMs": 0, "operations": ops,
	})
	kind := "step.completed"
	if failed {
		kind = "step.failed"
		if ctx.Err() != nil {
			kind = "step.cancelled"
		}
	}
	t.emit(kind, end, nil)
}
