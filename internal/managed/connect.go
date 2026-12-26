package managed

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/mcjac1024/awc/internal/probe"
)

// ResourceSummary renders the machine's discovered CLIs for the inventory
// upload. The platform stores it opaquely and the console reads providers from
// it; keeping the field additive means older platforms simply ignore it.
func ResourceSummary(providers []probe.Provider) string {
	summary := map[string]any{"providers": providers}
	// The console also reads machine.os/hostname from this same opaque blob;
	// keeping them here means one report carries both the CLI list and the box.
	machine := map[string]any{"os": probe.PlatformName()}
	if host, err := os.Hostname(); err == nil && host != "" {
		machine["hostname"] = host
	}
	summary["machine"] = machine
	body, err := json.Marshal(summary)
	if err != nil {
		return `{"providers":[]}`
	}
	return string(body)
}

// Connect performs the first-contact sequence: enroll, register, then report
// inventory with the discovered CLI list. It returns the admission verdict so
// the caller can explain why an instance is (not yet) able to accept work.
func Connect(ctx context.Context, baseURL, ticket, osName, archName string) (InventoryAck, error) {
	client := NewClient(baseURL, ticket)

	enrollment, err := client.Enroll(ctx, osName, archName)
	if err != nil {
		return InventoryAck{}, fmt.Errorf("enroll: %w", err)
	}
	fmt.Fprintf(os.Stderr, "enrolled installation=%s request=%s instance=%s\n",
		enrollment.InstallationID, enrollment.RequestID, instanceLabel(enrollment.Instance))

	auth, err := client.Register(ctx, enrollment.RequestID, osName, archName)
	if err != nil {
		return InventoryAck{}, fmt.Errorf("register: %w", err)
	}
	fmt.Fprintf(os.Stderr, "registered runtimeInstanceId=%d\n", int64(auth.RuntimeInstanceID))

	// Claim the epoch before reporting: the platform rejects inventory from an
	// unclaimed manager (managerEpoch must be positive).
	fence, err := client.Adopt(ctx, 0)
	if err != nil {
		return InventoryAck{}, fmt.Errorf("adopt: %w", err)
	}
	fmt.Fprintf(os.Stderr, "adopted managerEpoch=%d desiredRevision=%d commitRevision=%d\n",
		int64(fence.ManagerEpoch), int64(fence.DesiredRevision), int64(fence.CommitRevision))

	status, err := client.Status(ctx)
	if err != nil {
		return InventoryAck{}, fmt.Errorf("status: %w", err)
	}
	epoch := fence.ManagerEpoch
	revision := fence.DesiredRevision
	release := stringField(status, "desiredRelease")

	report := InventoryReport{
		ManagerEpoch:     epoch,
		ObservedRevision: revision,
		ObservedRelease:  release,
		LifecycleState:   "READY",
		ResourceSummary:  ResourceSummary(probe.All(ctx)),
	}
	ack, err := client.Inventory(ctx, report)
	if err != nil {
		return InventoryAck{}, fmt.Errorf("inventory: %w", err)
	}
	return ack, nil
}

func instanceLabel(ref *InstanceRef) string {
	if ref == nil {
		return "none"
	}
	return fmt.Sprint(int64(ref.InstanceID))
}

// decimalField reads a decimal the platform may render as string or number.
func decimalField(document map[string]any, key string) Decimal {
	switch v := document[key].(type) {
	case string:
		var d Decimal
		if err := d.UnmarshalJSON([]byte(`"` + v + `"`)); err == nil {
			return d
		}
	case float64:
		return Decimal(int64(v))
	}
	return 0
}

func stringField(document map[string]any, key string) string {
	if s, ok := document[key].(string); ok {
		return s
	}
	return ""
}
