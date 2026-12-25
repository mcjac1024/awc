package managed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
)

// operation is the platform's view of one upgrade/stop transaction.
type operation struct {
	OperationID     string          `json:"operationId"`
	OperationType   string          `json:"operationType"`
	RequestID       string          `json:"requestId"`
	Phase           string          `json:"phase"`
	OpVersion       string          `json:"opVersion"`
	TargetRelease   string          `json:"targetRelease"`
	TargetDigest    string          `json:"targetDigest"`
	FrozenInventory json.RawMessage `json:"frozenInventory"`
}

// errNoRegisteredRelease means the platform has no release row for this OS/arch
// yet. The install cannot be proven until a local package has been uploaded.
var errNoRegisteredRelease = errors.New("no release is registered on the platform for this machine; upload a local package first")

// activeOperation returns the in-flight operation, or nil when none exists.
func activeOperation(ctx context.Context, client *Client) (*operation, error) {
	var raw json.RawMessage
	err := client.do(ctx, http.MethodGet, "/api/runtime-control/v1/operations/active", nil, &raw)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var op operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return nil, err
	}
	return &op, nil
}

// requestOperation asks the platform for a candidate UPGRADE operation. It is
// idempotent per requestId, so a crashed client can simply ask again.
func requestOperation(ctx context.Context, client *Client, state persistedState, osName, arch string, epoch Decimal) (*operation, error) {
	body := map[string]any{
		"requestId":     fmt.Sprintf("awc-install-%d", state.InstanceID),
		"operationType": "UPGRADE",
		"managerEpoch":  epoch,
		"os":            osName,
		"arch":          arch,
	}
	var op operation
	if err := client.do(ctx, http.MethodPost, "/api/runtime-control/v1/operations", body, &op); err != nil {
		return nil, err
	}
	return &op, nil
}

// operationPhases is the platform's mandatory phase order. advance() rejects any
// jump that is not exactly one step forward.
var operationPhases = []string{"REQUESTED", "STAGING", "WAITING_FOR_IDLE", "DRAINING", "SWITCHING", "VERIFYING"}

// advanceToVerifying walks the operation one phase at a time until it is
// VERIFYING, which is what makes the platform expect a commit-proof next. Each
// step consumes the current opVersion, so the version is incremented locally.
func advanceToVerifying(ctx context.Context, client *Client, op *operation, epoch Decimal) error {
	index := func(phase string) int {
		for i, p := range operationPhases {
			if p == phase {
				return i
			}
		}
		return -1
	}
	version, err := strconv.ParseInt(op.OpVersion, 10, 64)
	if err != nil {
		version = 0
	}
	for op.Phase != "VERIFYING" {
		current := index(op.Phase)
		if current < 0 || current+1 >= len(operationPhases) {
			return fmt.Errorf("operation phase %q cannot advance", op.Phase)
		}
		next := operationPhases[current+1]
		body := map[string]any{
			"requestId":       op.RequestID,
			"phase":           next,
			"expectedVersion": decimalOf(version),
			"managerEpoch":    epoch,
		}
		if err := client.do(ctx, http.MethodPost, "/api/runtime-control/v1/operations/phase", body, nil); err != nil {
			return err
		}
		version++
		op.Phase = next
		op.OpVersion = strconv.FormatInt(version, 10)
	}
	return nil
}

// commitProof sends the candidate receipt. The platform either accepts the
// installation (after which the instance can be admitted) or names the exact
// fact it disagrees with; that error is returned verbatim so it can be logged.
func commitProof(ctx context.Context, client *Client, op *operation, epoch Decimal, source, actual map[string]any, workers []map[string]any) error {
	receipt := map[string]any{
		"txId":             op.RequestID,
		"targetDigest":     op.TargetDigest,
		"commitRevision":   commitRevisionOf(actual),
		"actualBootRecord": actual,
		"frozenInventory":  []any{},
		"closedWorkers":    []any{},
		"workers":          workers,
		"sourceBootRecord": source,
		"unstartedStopped": []any{},
		"stoppedHandoffs":  []any{},
	}
	body := map[string]any{
		"requestId":    op.RequestID,
		"managerEpoch": epoch,
		"receipt":      receipt,
	}
	return client.do(ctx, http.MethodPost, "/api/runtime-control/v1/operations/commit-proof", body, nil)
}

// install performs the first-install transaction end to end: ask for a
// candidate, verify it, then prove the resulting boot record. Until the proof
// is accepted the instance stays CLOSED, which is why this must run before the
// instance can receive work. Returns true when a commit was accepted.
func install(ctx context.Context, client *Client, state persistedState, opts LoopOptions, sup *Supervisor, revision, epoch Decimal) (bool, error) {
	op, err := activeOperation(ctx, client)
	if err != nil {
		return false, err
	}
	if op == nil {
		op, err = requestOperation(ctx, client, state, opts.OS, opts.Arch, epoch)
		if err != nil {
			return false, err
		}
	}
	if op.TargetDigest == "" {
		return false, errNoRegisteredRelease
	}
	if op.Phase != "VERIFYING" {
		if err := advanceToVerifying(ctx, client, op, epoch); err != nil {
			return false, err
		}
	}

	// Ensure the candidate workers exist before listing them in the proof.
	snapshot, err := client.Desired(ctx, revision, "")
	if err != nil {
		return false, err
	}
	alive := sup.Reconcile(ctx, client, snapshot)

	// A first install has no source artifact: the pre-commit record is empty at
	// revision 1, and the committed record is revision 2 with the new digest
	// active. Both stay CLOSED, exactly as confirmProof requires.
	source := bootEnvelope(1, "", "", &bootPending{
		TxID: op.RequestID, TargetDigest: op.TargetDigest, Phase: "VERIFYING",
		FrozenInventory: []any{},
	}, "CLOSED")
	actual := bootEnvelope(2, op.TargetDigest, "", &bootPending{
		TxID: op.RequestID, TargetDigest: op.TargetDigest, Phase: "COMMITTED",
		FrozenInventory: []any{},
	}, "CLOSED")

	workers := []map[string]any{}
	for _, w := range alive {
		workers = append(workers, workerSnapshot(w))
	}
	if err := commitProof(ctx, client, op, epoch, source, actual, workers); err != nil {
		return false, err
	}
	return true, nil
}
