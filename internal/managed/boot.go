package managed

import (
	"encoding/json"
	"fmt"
)

// The platform validates these facts field by field in
// RuntimeInstanceOperationService.confirmProof. They describe the boot record
// as it existed BEFORE the commit (pending VERIFYING) and AFTER it (pending
// COMMITTED). Nothing here is declared optimistically: the commit revision
// only advances once the platform acknowledges the proof.
type bootPending struct {
	TxID            string      `json:"txId"`
	TargetDigest    string      `json:"targetDigest"`
	Phase           string      `json:"phase"`
	FrozenInventory interface{} `json:"frozenInventory"`
}

// bootEnvelope returns the {"mode":"managed","schema":"bootRecord/v1","payload":…}
// envelope the platform's ManagedProtocol.managed() demands.
func bootEnvelope(revision int64, active, lastGood string, pending *bootPending, admission string) map[string]any {
	return map[string]any{
		"mode":   "managed",
		"schema": "bootRecord/v1",
		"payload": map[string]any{
			"revision":       decimalOf(revision),
			"active":         active,
			"lastGood":       lastGood,
			"pending":        pending,
			"admissionState": admission,
		},
	}
}

func decimalOf(v int64) Decimal { return Decimal(v) }

// workerSnapshot builds the managed workerSnapshot/v1 envelope for one binding.
// A candidate must not report executions before the commit is accepted, so the
// executions list is always empty here.
func workerSnapshot(w WorkerProcess) map[string]any {
	// unitId is stable per binding; processBirthId changes whenever the child
	// is (re)started, which is exactly what the platform compares on upgrade.
	return map[string]any{
		"mode":   "managed",
		"schema": "workerSnapshot/v1",
		"payload": map[string]any{
			"executorId":        w.ExecutorID,
			"generation":        w.Generation,
			"unitId":            fmt.Sprintf("awc-worker-%d", int64(w.ExecutorID)),
			"processBirthId":    fmt.Sprintf("%d-%d", w.PID, w.StartedAt.UnixNano()),
			"canonicalDataRoot": w.DataRoot,
			"storageRevision":   decimalOf(0),
			"state":             "RUNNING",
			"executions":        []any{},
			"pins":              []string{},
			"proxyScope":        "",
		},
	}
}

// commitRevisionOf extracts the numeric revision from a boot envelope payload.
func commitRevisionOf(boot map[string]any) Decimal {
	payload, _ := boot["payload"].(map[string]any)
	if payload == nil {
		return decimalOf(0)
	}
	if rev, ok := payload["revision"].(Decimal); ok {
		return rev
	}
	raw, _ := json.Marshal(payload["revision"])
	var d Decimal
	_ = json.Unmarshal(raw, &d)
	return d
}
