package autowonder

// Managed admission protocol (prepare -> attest -> ready).
//
// The platform's ManagedAdmissionCoordinator sends TASK_ADMISSION_PREPARE on the
// executor websocket, then waits up to 5s for the worker to attest its local
// execution environment (POST /api/runtime-control/v1/admissions/prepared) and
// answer TASK_ADMISSION_READY. Without this exchange the dispatch stays
// deferred, so a managed worker must implement it before it can execute.

// InstanceRef identifies the runtime instance an execution belongs to.
type InstanceRef struct {
	InstallationID    string `json:"installationId"`
	RuntimeInstanceID string `json:"runtimeInstanceId"`
	TenantID          string `json:"tenantId"`
	WorkspaceID       string `json:"workspaceId"`
}

// ControlFence pins the manager epoch and revisions an execution is admitted under.
type ControlFence struct {
	ManagerEpoch    string `json:"managerEpoch"`
	DesiredRevision string `json:"desiredRevision"`
	CommitRevision  string `json:"commitRevision"`
}

// ExecutionFence identifies one execution epoch of one worker. Exactly one of
// DispatchID/ConversationTurnID is set. The platform's DecimalDeserializer throws
// on an explicit null, so a null target must be omitted rather than serialized.
type ExecutionFence struct {
	ExecutorID         string  `json:"executorId"`
	WorkerGeneration   string  `json:"workerGeneration"`
	ExecutionEpoch     string  `json:"executionEpoch"`
	DispatchID         *string `json:"dispatchId,omitempty"`
	ConversationTurnID *string `json:"conversationTurnId,omitempty"`
	Attempt            string  `json:"attempt"`
}

// Preparation is the admission offer the platform sends. Only the fields the
// worker must echo back are modelled; unit/budget/scope are supplied by us.
type Preparation struct {
	RequestID    string         `json:"requestId"`
	InstanceRef  InstanceRef    `json:"instanceRef"`
	ControlFence ControlFence   `json:"controlFence"`
	Fence        ExecutionFence `json:"fence"`
	ExpiresAt    string         `json:"expiresAt"`
	State        string         `json:"state"`
}

// TaskAdmissionPrepare is the inbound admission offer.
type TaskAdmissionPrepare struct {
	ExecutorID  string      `json:"executorId"`
	SessionID   string      `json:"sessionId"`
	Preparation Preparation `json:"preparation"`
}

func (*TaskAdmissionPrepare) Kind() string { return "TASK_ADMISSION_PREPARE" }
func (*TaskAdmissionPrepare) incoming()    {}

// TaskAdmissionReady tells the platform the worker attested and is ready. The
// platform matches requestId against the pending preparation and opens the
// admission, so the dispatch can proceed.
type TaskAdmissionReady struct {
	DispatchID *int64 `json:"dispatchId,omitempty"`
	TurnID     *int64 `json:"turnId,omitempty"`
	RequestID  string `json:"requestId"`
}

func (*TaskAdmissionReady) Kind() string { return "TASK_ADMISSION_READY" }
func (*TaskAdmissionReady) outgoing()    {}

// WorkerUnit is the local process identity an execution runs under.
type WorkerUnit struct {
	UnitID         string   `json:"unitId"`
	InvocationID   string   `json:"invocationId"`
	BootID         string   `json:"bootId"`
	ProcessBirthID string   `json:"processBirthId"`
	Cgroup         string   `json:"cgroup"`
	ChildBirthIds  []string `json:"childBirthIds"`
}

// BudgetLimits bounds what an execution may consume. Values are decimals-as-strings.
type BudgetLimits struct {
	LocalProcessSlots string            `json:"localProcessSlots"`
	RemoteSessions    string            `json:"remoteSessions"`
	ToolSlots         string            `json:"toolSlots"`
	EventBufferBytes  string            `json:"eventBufferBytes"`
	DiskBytes         string            `json:"diskBytes"`
	UsagePartitions   map[string]string `json:"usagePartitions"`
}

// ExecutionBudget reserves resources and the private roots an execution may use.
type ExecutionBudget struct {
	ReservationID    string       `json:"reservationId"`
	InstanceRef      InstanceRef  `json:"instanceRef"`
	ExecutorID       string       `json:"executorId"`
	WorkerGeneration string       `json:"workerGeneration"`
	ExecutionEpoch   string       `json:"executionEpoch"`
	Limits           BudgetLimits `json:"limits"`
	PrivateRoots     []string     `json:"privateRoots"`
	PinnedSharedRefs []string     `json:"pinnedSharedRefs"`
}

// ExecutionScope binds a reservation to a concrete execution root.
type ExecutionScope struct {
	ReservationID string `json:"reservationId"`
	ExecutionRoot string `json:"executionRoot"`
	OperationRef  string `json:"operationRef"`
}

// ExecutionGrant is the platform-issued execution license carried on
// TASK_DISPATCH / CONVERSATION_TURN frames. The worker presents it to
// /api/runtime-execution/v1/verify to obtain the result-origin capsule.
type ExecutionGrant struct {
	Fence         ExecutionFence `json:"fence"`
	ExpiresAt     string         `json:"expiresAt"`
	CredentialRef string         `json:"credentialRef"`
}

// ProofResponse is the verify/claim reply. ResultOriginCapsule is the HMAC
// proof the worker must echo on every result frame (TASK_RESULT, turn events
// and turn acks); without it the platform rejects the result.
type ProofResponse struct {
	InstanceRef         InstanceRef    `json:"instanceRef"`
	Grant               ExecutionGrant `json:"grant"`
	ReservationID       string         `json:"reservationId"`
	ServerTime          string         `json:"serverTime"`
	ResultOriginCapsule string         `json:"resultOriginCapsule"`
}

// PreparedAttestation is the body of POST /api/runtime-control/v1/admissions/prepared.
type PreparedAttestation struct {
	RequestID    string          `json:"requestId"`
	Fence        ExecutionFence  `json:"fence"`
	ControlFence ControlFence    `json:"controlFence"`
	Unit         WorkerUnit      `json:"unit"`
	Budget       ExecutionBudget `json:"budget"`
	Scope        ExecutionScope  `json:"scope"`
}
