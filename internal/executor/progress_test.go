package executor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProgressDetailCarriesTheToolNameOnly(t *testing.T) {
	var detail map[string]any
	if err := json.Unmarshal(progressDetail("bash"), &detail); err != nil {
		t.Fatalf("detail is not JSON: %v", err)
	}
	if len(detail) != 1 || detail["tool"] != "bash" {
		t.Fatalf("detail = %v, want exactly the tool name", detail)
	}
}

func TestProgressDetailNeverCarriesToolArguments(t *testing.T) {
	// The platform reads detail.tool; anything else would be an unbounded channel
	// from the model to the browser.
	body := string(progressDetail("bash"))
	for _, leaked := range []string{"arguments", "command", "path", "input", "result"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("detail leaked %q: %s", leaked, body)
		}
	}
}
