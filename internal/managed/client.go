package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client speaks the runtime-control protocol. Credential is the registration
// ticket until Register succeeds, then the manager credential.
type Client struct {
	BaseURL    string
	Credential string
	HTTP       *http.Client
}

// NewClient wires a client for one platform origin.
func NewClient(baseURL, credential string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Credential: credential,
		HTTP:       &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode %s: %w", path, err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Credential)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	if out == nil {
		return nil
	}
	// The platform wraps payloads in Result{data:...}; unwrap when present.
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err == nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		payload = envelope.Data
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// Enroll registers this machine and returns the credential for Register.
func (c *Client) Enroll(ctx context.Context, osName, archName string) (Enrollment, error) {
	var out Enrollment
	err := c.do(ctx, http.MethodPost, "/api/runtime-control/v1/enrollment",
		EnrollmentRequest{OS: osName, Arch: archName}, &out)
	if err != nil {
		return Enrollment{}, err
	}
	if out.RegistrationCredential != "" {
		c.Credential = out.RegistrationCredential
	}
	return out, nil
}

// Register exchanges the enrollment for a manager credential.
func (c *Client) Register(ctx context.Context, requestID, osName, archName string) (InitialAuthorization, error) {
	var out InitialAuthorization
	body := map[string]string{"requestId": requestID, "os": osName, "arch": archName}
	if err := c.do(ctx, http.MethodPost, "/api/runtime-control/v1/register", body, &out); err != nil {
		return InitialAuthorization{}, err
	}
	if out.ManagerCredential != "" {
		c.Credential = out.ManagerCredential
	}
	return out, nil
}

// Adopt claims manager ownership for this epoch. The platform bumps the epoch
// and returns the fence; without it inventory is rejected (managerEpoch must be
// positive before presence is recorded).
func (c *Client) Adopt(ctx context.Context, expectedEpoch Decimal) (ControlFence, error) {
	var out ControlFence
	body := map[string]any{"expectedEpoch": expectedEpoch}
	err := c.do(ctx, http.MethodPost, "/api/runtime-control/v1/adopt", body, &out)
	return out, err
}

// Inventory reports lifecycle and (optionally) a readiness proof.
func (c *Client) Inventory(ctx context.Context, report InventoryReport) (InventoryAck, error) {
	var out InventoryAck
	err := c.do(ctx, http.MethodPost, "/api/runtime-control/v1/inventory", report, &out)
	return out, err
}

// Status fetches the instance status document.
func (c *Client) Status(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/runtime-control/v1/status", nil, &out)
	return out, err
}

// BindingAuthorization is the worker credential and immutable configuration the
// platform issues for one managed binding. The credential is the executor token
// a worker uses on /ws/executor.
type BindingAuthorization struct {
	ExecutorID       Decimal         `json:"executorId"`
	WorkerGeneration Decimal         `json:"workerGeneration"`
	Credential       string          `json:"credential"`
	ConfigVersion    Decimal         `json:"configVersion"`
	ConfigRef        string          `json:"configRef"`
	ConfigSha256     string          `json:"configSha256"`
	Config           json.RawMessage `json:"config"`
	ProviderIdentity struct {
		ProviderID string `json:"providerId"`
	} `json:"providerIdentity"`
}

// BindingAuthorization fetches the current worker credential for one binding.
// configRef pins the observation to the exact configuration the manager applied.
func (c *Client) BindingAuthorization(ctx context.Context, executorID Decimal, configRef string) (BindingAuthorization, error) {
	query := url.Values{}
	query.Set("nativeTransportProtocol", "v1")
	if configRef != "" {
		query.Set("configRef", configRef)
	}
	var out BindingAuthorization
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/runtime-control/v1/bindings/%d/authorization?%s",
		int64(executorID), query.Encode()), nil, &out)
	return out, err
}

// Desired fetches the binding snapshot for one revision.
func (c *Client) Desired(ctx context.Context, revision Decimal, pageToken string) (DesiredSnapshot, error) {
	query := url.Values{}
	query.Set("revision", fmt.Sprint(int64(revision)))
	if pageToken != "" {
		query.Set("pageToken", pageToken)
	}
	var out DesiredSnapshot
	err := c.do(ctx, http.MethodGet, "/api/runtime-control/v1/desired?"+query.Encode(), nil, &out)
	return out, err
}
