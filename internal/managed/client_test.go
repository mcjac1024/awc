package managed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnrollAdoptsRegistrationCredential(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/runtime-control/v1/enrollment" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		gotBody = string(buf)
		_, _ = w.Write([]byte(`{"success":true,"data":{"schema":"1","installationId":"boot-1","requestId":"req-1","registrationCredential":"reg-cred","manifest":{"releaseKey":"1.0.0"}}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "ticket-1")
	enrollment, err := client.Enroll(context.Background(), "darwin", "arm64")
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if gotAuth != "Bearer ticket-1" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if enrollment.InstallationID != "boot-1" || enrollment.RequestID != "req-1" {
		t.Fatalf("enrollment = %+v", enrollment)
	}
	if client.Credential != "reg-cred" {
		t.Fatalf("client credential = %q, want the registration credential", client.Credential)
	}
	if gotBody == "" {
		t.Fatal("enrollment body was not sent")
	}
}

func TestRegisterSwitchesToManagerCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer reg-cred" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":{"runtimeInstanceId":"10003","bootstrapCredential":"boot-cred","managerCredential":"mgr-cred"}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "reg-cred")
	auth, err := client.Register(context.Background(), "req-1", "darwin", "arm64")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if auth.RuntimeInstanceID != 10003 {
		t.Fatalf("instance id = %d", auth.RuntimeInstanceID)
	}
	if client.Credential != "mgr-cred" {
		t.Fatalf("client credential = %q, want the manager credential", client.Credential)
	}
}

func TestInventorySerializesDecimalsAsStrings(t *testing.T) {
	var decoded map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&decoded); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		_, _ = w.Write([]byte(`{"data":{"desiredRevision":"11","changed":true,"controlFence":{"managerEpoch":"3","desiredRevision":"11","commitRevision":"2"},"admission":"OPEN","lifecycle":"READY"}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "mgr-cred")
	ack, err := client.Inventory(context.Background(), InventoryReport{
		ManagerEpoch:     3,
		ObservedRevision: 11,
		ObservedRelease:  "1.0.0-awc.1",
		LifecycleState:   "READY",
		ResourceSummary:  `{"providers":[]}`,
	})
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if ack.Admission != "OPEN" || ack.DesiredRevision != 11 {
		t.Fatalf("ack = %+v", ack)
	}
	if decoded["managerEpoch"] != "3" || decoded["observedRevision"] != "11" {
		t.Fatalf("decimals must be JSON strings, got %v / %v", decoded["managerEpoch"], decoded["observedRevision"])
	}
	if ack.ControlFence == nil || ack.ControlFence.CommitRevision != 2 {
		t.Fatalf("fence = %+v", ack.ControlFence)
	}
}

func TestDesiredCarriesRevisionAndToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("revision"); got != "7" {
			t.Errorf("revision = %q", got)
		}
		if got := r.URL.Query().Get("pageToken"); got != "p2" {
			t.Errorf("pageToken = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"revision":"7","bindings":[{"executorId":"10016","agentId":"10002","configVersion":"1","providerId":"pi","desiredState":"RUNNING"}],"tombstones":[],"nextPageToken":"p3"}}`))
	}))
	defer srv.Close()

	snapshot, err := NewClient(srv.URL, "mgr-cred").Desired(context.Background(), 7, "p2")
	if err != nil {
		t.Fatalf("desired: %v", err)
	}
	if len(snapshot.Bindings) != 1 || snapshot.Bindings[0].ProviderID != "pi" {
		t.Fatalf("bindings = %+v", snapshot.Bindings)
	}
	if snapshot.NextPageToken != "p3" {
		t.Fatalf("nextPageToken = %q", snapshot.NextPageToken)
	}
}

func TestErrorStatusSurfacesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":false,"message":"stale inventory"}`))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, "mgr-cred").Inventory(context.Background(), InventoryReport{})
	if err == nil {
		t.Fatal("expected an error for a 400 response")
	}
}
