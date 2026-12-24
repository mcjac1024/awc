// Package managed implements the runtime-control side of the AutoWonder
// managed protocol: enrollment, registration, inventory reporting and desired
// state. The platform validates every field server-side (RuntimeReadinessVerifier,
// RuntimeInstanceService.reportInventory), so the shapes here mirror the server
// records exactly and are serialized with decimals as JSON strings.
package managed

import (
	"encoding/json"
	"strconv"
)

// Decimal is a non-negative integer the platform serializes as a JSON string.
type Decimal int64

// MarshalJSON writes the decimal as a JSON string, matching the server's
// DecimalSerializer; the server parses noncanonical numbers on read paths only.
func (d Decimal) MarshalJSON() ([]byte, error) {
	return json.Marshal(strconv.FormatInt(int64(d), 10))
}

func (d *Decimal) UnmarshalJSON(data []byte) error {
	// The platform writes decimals as strings, but accepts numbers on read paths.
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		var v int64
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return err
		}
		*d = Decimal(v)
		return nil
	}
	var v int64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*d = Decimal(v)
	return nil
}

// EnrollmentRequest is the body of POST /enrollment.
type EnrollmentRequest struct {
	OS      string `json:"os"`
	Arch    string `json:"arch"`
	Include *bool  `json:"includeInstance,omitempty"`
}

// Enrollment is the response of POST /enrollment. The registration credential
// is the bearer token for the subsequent /register call.
type Enrollment struct {
	Schema                 string         `json:"schema"`
	Endpoint               string         `json:"endpoint"`
	InstallationID         string         `json:"installationId"`
	RequestID              string         `json:"requestId"`
	RegistrationCredential string         `json:"registrationCredential"`
	Manifest               map[string]any `json:"manifest"`
	Instance               *InstanceRef   `json:"instance,omitempty"`
}

// InstanceRef identifies the instance every request is scoped to.
type InstanceRef struct {
	InstallationID string  `json:"installationId"`
	InstanceID     Decimal `json:"instanceId"`
	TenantID       Decimal `json:"tenantId"`
	WorkspaceID    Decimal `json:"workspaceId"`
}

// InitialAuthorization is the response of POST /register.
type InitialAuthorization struct {
	RuntimeInstanceID   Decimal `json:"runtimeInstanceId"`
	BootstrapCredential string  `json:"bootstrapCredential"`
	ManagerCredential   string  `json:"managerCredential"`
	Manifest            any     `json:"manifest"`
}

// ControlFence is the monotonic triple the manager must echo back.
type ControlFence struct {
	ManagerEpoch    Decimal `json:"managerEpoch"`
	DesiredRevision Decimal `json:"desiredRevision"`
	CommitRevision  Decimal `json:"commitRevision"`
}

// InventoryReport is the body of POST /inventory.
type InventoryReport struct {
	ManagerEpoch     Decimal    `json:"managerEpoch"`
	ObservedRevision Decimal    `json:"observedRevision"`
	ObservedRelease  string     `json:"observedRelease"`
	LifecycleState   string     `json:"lifecycleState"`
	ResourceSummary  string     `json:"resourceSummary"`
	Readiness        *Readiness `json:"readiness,omitempty"`
}

// Readiness is the proof the platform verifies before opening admission.
type Readiness struct {
	InstanceRef  InstanceRef      `json:"instanceRef"`
	ControlFence ControlFence     `json:"controlFence"`
	Workers      []WorkerSnapshot `json:"workers"`
}

// WorkerSnapshot describes one managed worker process.
type WorkerSnapshot struct {
	ExecutorID        Decimal  `json:"executorId"`
	Generation        Decimal  `json:"generation"`
	UnitID            string   `json:"unitId"`
	ProcessBirthID    string   `json:"processBirthId"`
	CanonicalDataRoot string   `json:"canonicalDataRoot"`
	StorageRevision   Decimal  `json:"storageRevision"`
	State             string   `json:"state"`
	Pins              []string `json:"pins,omitempty"`
	ProxyScope        string   `json:"proxyScope,omitempty"`
}

// InventoryAck is the response of POST /inventory.
type InventoryAck struct {
	DesiredRevision Decimal       `json:"desiredRevision"`
	Changed         bool          `json:"changed"`
	ControlFence    *ControlFence `json:"controlFence,omitempty"`
	Admission       string        `json:"admission,omitempty"`
	Lifecycle       string        `json:"lifecycle,omitempty"`
	Pending         []Decimal     `json:"pending,omitempty"`
}

// BindingSpec is one executor the platform wants running on this instance.
type BindingSpec struct {
	ExecutorID     Decimal `json:"executorId"`
	AgentID        Decimal `json:"agentId"`
	ConfigVersion  Decimal `json:"configVersion"`
	ProviderID     string  `json:"providerId"`
	DesiredState   string  `json:"desiredState"`
	DesiredRelease string  `json:"desiredRelease,omitempty"`
	ConfigRef      string  `json:"configRef,omitempty"`
}

// DesiredSnapshot is the response of GET /desired.
type DesiredSnapshot struct {
	Revision      Decimal       `json:"revision"`
	Bindings      []BindingSpec `json:"bindings"`
	Tombstones    []Decimal     `json:"tombstones"`
	NextPageToken string        `json:"nextPageToken,omitempty"`
}
