package executor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	aw "github.com/mcjac1024/awc/internal/autowonder"
)

func TestProofContextUsesRefreshedGrantOnHTTPWrite(t *testing.T) {
	dispatchID := "701"
	fence := aw.ExecutionFence{ExecutorID: "42", WorkerGeneration: "3", ExecutionEpoch: "9", DispatchID: &dispatchID, Attempt: "1"}
	oldGrant := &aw.ExecutionGrant{Fence: fence, ExpiresAt: "2026-12-25T10:00:00Z", CredentialRef: "example-old"}
	currentGrant := &aw.ExecutionGrant{Fence: fence, ExpiresAt: "2026-12-25T10:01:00Z", CredentialRef: "example-current"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/daemon/dispatches/701/artifacts" || r.URL.Query().Get("token") != "worker-token" || r.URL.Query().Get("resultOriginCapsule") != "origin-701" {
			http.Error(w, "bad managed artifact request", http.StatusBadRequest)
			return
		}
		var got aw.ExecutionGrant
		if err := json.Unmarshal([]byte(r.Header.Get("X-Autowonder-Execution-Grant")), &got); err != nil {
			http.Error(w, "missing execution grant", http.StatusUnauthorized)
			return
		}
		if got.CredentialRef != currentGrant.CredentialRef || got.ExpiresAt != currentGrant.ExpiresAt {
			http.Error(w, "stale execution grant", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"files":[{"index":0,"path":"result.md","status":"ACCEPTED"}]}`)
	}))
	defer server.Close()
	client, err := aw.New(aw.Config{BaseURL: server.URL, ExecutorID: 42, Token: "worker-token"})
	if err != nil {
		t.Fatal(err)
	}
	const id = int64(701)
	rememberProof(id, oldGrant, "origin-701")
	defer forgetProof(id)
	r := &runtime{}
	ctx := r.proofContext(context.Background(), id)
	rememberProof(id, currentGrant, "origin-701")
	if _, err := client.UploadArtifacts(ctx, id, []aw.UploadFile{{Name: "result.md", Reader: strings.NewReader("done")}}, "artifact-key", nil, "origin-701"); err != nil {
		t.Fatal(err)
	}
}

func TestTaskRejectsCapsuleWithoutExecutionGrant(t *testing.T) {
	r := &runtime{}
	err := r.task(context.Background(), nil, &aw.TaskDispatch{DispatchID: 703, ResultOriginCapsule: "origin-703"})
	if err == nil || !strings.Contains(err.Error(), "capsule without execution grant") {
		t.Fatalf("incomplete managed task proof was accepted: %v", err)
	}
}

func TestConversationRejectsCapsuleWithoutExecutionGrant(t *testing.T) {
	r := &runtime{}
	err := r.turn(context.Background(), nil, &aw.ConversationTurn{ConversationID: 7, TurnID: 703, ResultOriginCapsule: "origin-703"})
	if err == nil || !strings.Contains(err.Error(), "capsule without execution grant") {
		t.Fatalf("incomplete managed conversation proof was accepted: %v", err)
	}
}

func TestKeepProofAliveStoresRenewedGrantAndCapsule(t *testing.T) {
	dispatchID := "702"
	fence := aw.ExecutionFence{ExecutorID: "42", WorkerGeneration: "3", ExecutionEpoch: "10", DispatchID: &dispatchID, Attempt: "1"}
	initial := aw.ExecutionGrant{Fence: fence, ExpiresAt: "2026-12-25T10:00:00Z", CredentialRef: "example-old"}
	refreshed := aw.ExecutionGrant{Fence: fence, ExpiresAt: "2026-12-25T10:01:00Z", CredentialRef: "example-current"}
	firstRenewal := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/runtime-execution/v1/renew" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer worker-token" || r.Header.Get("X-Executor-Id") != "42" {
			http.Error(w, "bad renewal request", http.StatusUnauthorized)
			return
		}
		var body struct {
			Grant aw.ExecutionGrant `json:"grant"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad renewal body", http.StatusBadRequest)
			return
		}
		if body.Grant.CredentialRef == initial.CredentialRef {
			select {
			case firstRenewal <- struct{}{}:
			default:
			}
		}
		_ = json.NewEncoder(w).Encode(aw.ProofResponse{Grant: refreshed, ResultOriginCapsule: "origin-renewed"})
	}))
	defer server.Close()
	const id = int64(702)
	rememberProof(id, &initial, "origin-initial")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r := &runtime{base: server.URL, workerToken: "worker-token", executorID: 42}
	go func() {
		defer close(done)
		r.keepProofAliveEvery(ctx, id, initial, 5*time.Millisecond)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("proof keepalive did not stop after cancellation")
		}
		forgetProof(id)
	}()
	select {
	case <-firstRenewal:
	case <-time.After(time.Second):
		t.Fatal("proof keepalive did not renew the active grant")
	}
	deadline := time.After(time.Second)
	for {
		proof, ok := recallProof(id)
		if ok && proof.grant != nil && proof.grant.CredentialRef == refreshed.CredentialRef && proof.capsule == "origin-renewed" {
			return
		}
		select {
		case <-deadline:
			t.Fatal("renewed grant and origin capsule were not stored")
		case <-time.After(time.Millisecond):
		}
	}
}
