package opencode

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/mcjac1024/awc/internal/harness"
)

// Exercise the installed CLI: version, the real model catalog and one headless turn.
// The turn needs a usable provider login and network, so it stays opt-in.
func TestInstalledCLI(t *testing.T) {
	if os.Getenv("AUTOWONDER_TEST_OPENCODE") != "1" {
		t.Skip("requires installed opencode CLI")
	}
	b := Backend{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	version, err := b.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	t.Logf("version=%s", version)

	cat, err := b.Models(ctx)
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(cat.Models) == 0 || cat.Default == "" {
		t.Fatalf("empty catalog: %+v", cat)
	}
	t.Logf("models=%d default=%s", len(cat.Models), cat.Default)

	var streamed []string
	reply, err := b.Run(ctx, harness.Request{
		Directory: t.TempDir(),
		Model:     cat.Default,
		Prompt:    "Reply with exactly one word: pong",
	}, harness.Hooks{Message: func(text string) { streamed = append(streamed, text) }})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if reply.Text == "" || reply.Session == "" {
		t.Fatalf("incomplete reply: %+v", reply)
	}
	if reply.Usage == nil || reply.Usage.Provider != "opencode" || reply.Usage.Input == 0 {
		t.Fatalf("usage=%+v", reply.Usage)
	}
	t.Logf("text=%q session=%s input=%d output=%d streamed=%d", reply.Text, reply.Session, reply.Usage.Input, reply.Usage.Output, len(streamed))
}
