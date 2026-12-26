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
	"sync"
	"time"

	aw "github.com/mcjac1024/awc/internal/autowonder"
)

// preparedMu guards preparations, keyed by dispatch/turn id. TASK_ADMISSION_PREPARE
// carries the requestId+fence the worker later needs to claim the execution grant
// (dispatch results are committed against a claimed capsule, not one in the frame).
var preparedMu sync.Mutex
var preparations = map[int64]aw.Preparation{}

func rememberPreparation(dir string, prep aw.Preparation) {
	preparedMu.Lock()
	defer preparedMu.Unlock()
	store := func(id int64) {
		preparations[id] = prep
		persistPreparation(dir, id, prep)
	}
	if prep.Fence.DispatchID != nil {
		if id, err := strconv.ParseInt(*prep.Fence.DispatchID, 10, 64); err == nil {
			store(id)
		}
	}
	if prep.Fence.ConversationTurnID != nil {
		if id, err := strconv.ParseInt(*prep.Fence.ConversationTurnID, 10, 64); err == nil {
			store(id)
		}
	}
}

func recallPreparation(dir string, id int64) (aw.Preparation, bool) {
	preparedMu.Lock()
	p, ok := preparations[id]
	preparedMu.Unlock()
	if ok {
		return p, true
	}
	return loadPreparation(dir, id)
}

// dispatchProof is the claimed grant+capsule for an in-flight dispatch. Every
// managed dispatch frame (TASK_ACK/PROGRESS/RESULT/PAUSED) must carry it, so the
// runtime injects it centrally on send rather than at each call site.
type dispatchProof struct {
	grant   *aw.ExecutionGrant
	capsule string
}

var proofMu sync.Mutex
var dispatchProofs = map[int64]dispatchProof{}

func rememberProof(id int64, grant *aw.ExecutionGrant, capsule string) {
	if id <= 0 {
		return
	}
	proofMu.Lock()
	defer proofMu.Unlock()
	dispatchProofs[id] = dispatchProof{grant: grant, capsule: capsule}
}

func recallProof(id int64) (dispatchProof, bool) {
	proofMu.Lock()
	defer proofMu.Unlock()
	p, ok := dispatchProofs[id]
	return p, ok
}

func forgetProof(id int64) {
	proofMu.Lock()
	defer proofMu.Unlock()
	delete(dispatchProofs, id)
}

// preparationPath is the on-disk record of a preparation. The requestId+fence
// must survive worker restarts: a dispatch can outlive the process that was
// prepared for it, and claiming its grant needs the original fence.
func preparationPath(dir string, id int64) string {
	return filepath.Join(dir, "preparations", strconv.FormatInt(id, 10)+".json")
}

func persistPreparation(dir string, id int64, prep aw.Preparation) {
	path := preparationPath(dir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	raw, err := json.Marshal(prep)
	if err != nil {
		return
	}
	_ = os.WriteFile(path, raw, 0o600)
}

func loadPreparation(dir string, id int64) (aw.Preparation, bool) {
	raw, err := os.ReadFile(preparationPath(dir, id))
	if err != nil {
		return aw.Preparation{}, false
	}
	var prep aw.Preparation
	if err := json.Unmarshal(raw, &prep); err != nil {
		return aw.Preparation{}, false
	}
	return prep, true
}

// claimExecution posts /runtime-execution/v1/claim with the remembered fence and
// returns the platform-issued grant + result origin capsule for this dispatch.
func (r *runtime) claimExecution(ctx context.Context, dispatchID int64) (grant *aw.ExecutionGrant, capsule string, err error) {
	prep, ok := recallPreparation(r.dir, dispatchID)
	if !ok {
		return nil, "", fmt.Errorf("no remembered preparation for dispatch %d", dispatchID)
	}
	body, err := json.Marshal(map[string]any{
		"requestId": prep.RequestID,
		"fence":     prep.Fence,
	})
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		r.base+"/api/runtime-execution/v1/claim", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.workerToken)
	req.Header.Set("X-Executor-Id", strconv.FormatInt(r.executorID, 10))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("claim HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var proof struct {
		Grant               *aw.ExecutionGrant `json:"grant"`
		ResultOriginCapsule string             `json:"resultOriginCapsule"`
	}
	if err := json.Unmarshal(raw, &proof); err != nil {
		return nil, "", err
	}
	return proof.Grant, proof.ResultOriginCapsule, nil
}

// admissionPrepare answers TASK_ADMISSION_PREPARE: it attests the local
// execution environment with the manager credential, then answers ready. Until
// both happen the platform keeps the dispatch deferred, so this is the gate
// every managed execution passes through before TASK_DISPATCH/CONVERSATION_TURN.
func (r *runtime) admissionPrepare(ctx context.Context, s *aw.Session, q *aw.TaskAdmissionPrepare) error {
	log.Printf("admission prepare received requestId=%s", q.Preparation.RequestID)
	credential := r.managerCredential
	if credential == "" {
		credential = os.Getenv("AWC_MANAGER_CREDENTIAL")
	}
	if credential == "" {
		return fmt.Errorf("admission prepare requires AWC_MANAGER_CREDENTIAL to attest")
	}
	prep := q.Preparation
	if err := r.attestPrepared(ctx, credential, prep); err != nil {
		return fmt.Errorf("attest prepared: %w", err)
	}
	rememberPreparation(r.dir, prep)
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

// renewGrant extends the execution lease (the platform caps it at 90s) and
// returns the refreshed grant + capsule. Long-running omp tasks must renew
// periodically or every TASK_PROGRESS/RESULT is rejected as an expired proof.
func (r *runtime) renewGrant(ctx context.Context, grant aw.ExecutionGrant) (*aw.ExecutionGrant, string, error) {
	payload, err := json.Marshal(map[string]any{"grant": grant})
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		r.base+"/api/runtime-execution/v1/renew", bytes.NewReader(payload))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+r.workerToken)
	req.Header.Set("X-Executor-Id", strconv.FormatInt(r.executorID, 10))
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("renew HTTP %d: %s", resp.StatusCode, string(detail))
	}
	var proof aw.ProofResponse
	if err := json.NewDecoder(resp.Body).Decode(&proof); err != nil {
		return nil, "", err
	}
	g := proof.Grant
	return &g, proof.ResultOriginCapsule, nil
}

// keepProofAlive renews an execution lease while a dispatch or turn runs. The
// platform caps a lease at 90s (and may configure as little as 30s), so a task
// that outlives it must refresh or every TASK_*/CONVERSATION_TURN_* frame is
// rejected as an expired proof. The refreshed grant+capsule replace the stored
// proof, and injectProof echoes the newest one on each send.
func (r *runtime) keepProofAlive(ctx context.Context, id int64, grant aw.ExecutionGrant) {
	r.keepProofAliveEvery(ctx, id, grant, 20*time.Second)
}

func (r *runtime) keepProofAliveEvery(ctx context.Context, id int64, grant aw.ExecutionGrant, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	current := grant
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshed, capsule, err := r.renewGrant(ctx, current)
			if err != nil {
				log.Printf("proof %d renew failed: %v", id, err)
				continue
			}
			if refreshed == nil {
				continue
			}
			current = *refreshed
			// Keep a capsule the renewal did not rotate.
			proof, ok := recallProof(id)
			next := ""
			if ok {
				next = proof.capsule
			}
			if capsule != "" {
				next = capsule
			}
			rememberProof(id, refreshed, next)
		}
	}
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
