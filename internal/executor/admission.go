package executor

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	aw "github.com/mcjac1024/awc/internal/autowonder"
)

// admissionPrepare answers TASK_ADMISSION_PREPARE: it attests the local
// execution environment with the manager credential, then answers ready. Until
// both happen the platform keeps the dispatch deferred, so this is the gate
// every managed execution passes through before TASK_DISPATCH/CONVERSATION_TURN.
func (r *runtime) admissionPrepare(ctx context.Context, s *aw.Session, q *aw.TaskAdmissionPrepare) error {
	log.Printf("admission prepare received requestId=%s", q.Preparation.RequestID)
	credential := os.Getenv("AWC_MANAGER_CREDENTIAL")
	if credential == "" {
		return fmt.Errorf("admission prepare requires AWC_MANAGER_CREDENTIAL to attest")
	}
	prep := q.Preparation
	if err := r.attestPrepared(ctx, credential, prep); err != nil {
		return fmt.Errorf("attest prepared: %w", err)
	}
	log.Printf("admission attested requestId=%s", prep.RequestID)

	ready := &aw.TaskAdmissionReady{RequestID: prep.RequestID}
	if prep.Fence.DispatchID != nil {
		if id, err := strconv.ParseInt(*prep.Fence.DispatchID, 10, 64); err == nil {
			ready.DispatchID = &id
		}
	}
	if prep.Fence.ConversationTurnID != nil {
		if id, err := strconv.ParseInt(*prep.Fence.ConversationTurnID, 10, 64); err == nil {
			ready.TurnID = &id
		}
	}
	return s.Send(ctx, ready)
}

// attestPrepared builds the unit/budget/scope facts and posts them to the
// platform. The platform flips the preparation to PREPARED, which is what lets
// the coordinator accept our subsequent TASK_ADMISSION_READY.
func (r *runtime) attestPrepared(ctx context.Context, credential string, prep aw.Preparation) error {
	execRoot := filepath.Join(r.dir, "executions", prep.RequestID)
	if err := os.MkdirAll(execRoot, 0o700); err != nil {
		return err
	}
	reservation := newAdmissionID()
	capacity := r.capacity
	if capacity <= 0 {
		capacity = 1
	}
	body := aw.PreparedAttestation{
		RequestID:    prep.RequestID,
		Fence:        prep.Fence,
		ControlFence: prep.ControlFence,
		Unit: aw.WorkerUnit{
			UnitID:         fmt.Sprintf("awc-worker-%d", r.executorID),
			InvocationID:   newAdmissionID(),
			BootID:         newAdmissionID(),
			ProcessBirthID: newAdmissionID(),
			Cgroup:         "awc",
			ChildBirthIds:  []string{},
		},
		Budget: aw.ExecutionBudget{
			ReservationID:    reservation,
			InstanceRef:      prep.InstanceRef,
			ExecutorID:       prep.Fence.ExecutorID,
			WorkerGeneration: prep.Fence.WorkerGeneration,
			ExecutionEpoch:   prep.Fence.ExecutionEpoch,
			Limits: aw.BudgetLimits{
				LocalProcessSlots: strconv.Itoa(capacity),
				RemoteSessions:    strconv.Itoa(capacity),
				ToolSlots:         "8",
				EventBufferBytes:  "8388608",
				DiskBytes:         "1073741824",
				UsagePartitions:   map[string]string{},
			},
			PrivateRoots:     []string{execRoot},
			PinnedSharedRefs: []string{},
		},
		Scope: aw.ExecutionScope{
			ReservationID: reservation,
			ExecutionRoot: execRoot,
			OperationRef:  "awc-admission-" + prep.RequestID,
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	endpoint := r.base + "/api/runtime-control/v1/admissions/prepared"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("admissions/prepared HTTP %d: %s", resp.StatusCode, string(detail))
	}
	return nil
}

// verifyGrant presents the execution grant to the platform and returns the
// result-origin capsule to echo on result frames. verify uses the WORKER
// credential (ExecutionWorkerAuthFilter), unlike attestation which uses the
// manager credential.
func (r *runtime) verifyGrant(ctx context.Context, grant aw.ExecutionGrant) (string, error) {
	payload, err := json.Marshal(map[string]any{"grant": grant})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		r.base+"/api/runtime-execution/v1/verify", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+r.workerToken)
	// ExecutionWorkerAuthFilter requires the executor id header alongside the
	// bearer token; without it the request is rejected with a bare 401.
	req.Header.Set("X-Executor-Id", strconv.FormatInt(r.executorID, 10))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("verify HTTP %d: %s", resp.StatusCode, string(detail))
	}
	var proof aw.ProofResponse
	if err := json.NewDecoder(resp.Body).Decode(&proof); err != nil {
		return "", err
	}
	if proof.ResultOriginCapsule == "" {
		return "", fmt.Errorf("verify returned no result origin capsule")
	}
	return proof.ResultOriginCapsule, nil
}

// newAdmissionID returns a random 128-bit hex identifier for unit and
// reservation identities. These only need to be unique, not ordered.
func newAdmissionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}
