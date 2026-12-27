package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mcjac1024/awc/internal/harness"
)

// fakeCLI installs a shell script that answers like the real CLI for one command.
func fakeCLI(t *testing.T, body string) Backend {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	path := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return Backend{Binary: path}
}

func TestVersionStripsProgramName(t *testing.T) {
	b := fakeCLI(t, `echo "opencode 0.4.7"`)
	got, err := b.Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != "0.4.7" {
		t.Fatalf("version=%q", got)
	}
}

func TestModelsKeepsOnlyProviderQualifiedIDs(t *testing.T) {
	b := fakeCLI(t, `printf 'warning: cache stale\nanthropic/claude-sonnet-5-5\nopenai/gpt-5\nopencode/big-pickle\n'`)
	cat, err := b.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Models) != 3 || cat.Default != "anthropic/claude-sonnet-5-5" {
		t.Fatalf("catalog=%+v", cat)
	}
}

func TestModelsFailsWithoutCatalog(t *testing.T) {
	b := fakeCLI(t, `printf 'no providers configured\n'`)
	if _, err := b.Models(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}

// runStream drives Run against a stub that prints the documented event stream.
func runStream(t *testing.T, stream string, q harness.Request) (harness.Reply, []string, []string) {
	t.Helper()
	dir := t.TempDir()
	script := "cat >/dev/null\ncat <<'EOF'\n" + stream + "EOF\n"
	b := fakeCLI(t, script)
	var messages, tools []string
	reply, err := b.Run(context.Background(), withDirectory(q, dir), harness.Hooks{
		Message: func(text string) { messages = append(messages, text) },
		Tool:    func(name string) { tools = append(tools, name) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return reply, messages, tools
}

func withDirectory(q harness.Request, dir string) harness.Request {
	q.Directory = dir
	return q
}

const turnStream = `{"type":"step_start","timestamp":1,"sessionID":"ses_abc123","part":{"type":"step-start"}}
{"type":"tool_use","timestamp":2,"sessionID":"ses_abc123","part":{"tool":"bash","state":{"status":"completed"}}}
{"type":"text","timestamp":3,"sessionID":"ses_abc123","part":{"type":"text","text":"done: "}}
{"type":"text","timestamp":4,"sessionID":"ses_abc123","part":{"type":"text","text":"42"}}
{"type":"step_finish","timestamp":5,"sessionID":"ses_abc123","part":{"type":"step-finish","reason":"tool-calls","tokens":{"input":100,"output":20,"reasoning":5,"cache":{"read":7,"write":3}}}}
{"type":"step_finish","timestamp":6,"sessionID":"ses_abc123","part":{"type":"step-finish","reason":"stop","tokens":{"input":10,"output":2}}}
`

func TestRunJoinsTextAndSumsUsage(t *testing.T) {
	reply, messages, tools := runStream(t, turnStream, harness.Request{Prompt: "hi"})
	if reply.Text != "done: 42" {
		t.Fatalf("text=%q", reply.Text)
	}
	if reply.Session != "ses_abc123" {
		t.Fatalf("session=%q", reply.Session)
	}
	if len(messages) != 2 || len(tools) != 1 || tools[0] != "bash" {
		t.Fatalf("messages=%v tools=%v", messages, tools)
	}
	u := reply.Usage
	if u == nil || u.Provider != "opencode" || u.Input != 110 || u.Output != 22 || u.Reasoning != 5 || u.CacheRead != 7 || u.CacheWrite != 3 {
		t.Fatalf("usage=%+v", u)
	}
}

func TestRunRejectsAnUnexpectedSession(t *testing.T) {
	b := fakeCLI(t, "cat >/dev/null\ncat <<'EOF'\n"+turnStream+"EOF\n")
	_, err := b.Run(context.Background(), harness.Request{Directory: t.TempDir(), Prompt: "hi", Session: "ses_other"}, harness.Hooks{})
	if err == nil {
		t.Fatal("expected a session mismatch")
	}
}

func TestRunReportsStreamError(t *testing.T) {
	stream := `{"type":"step_start","sessionID":"ses_a1","part":{"type":"step-start"}}
{"type":"error","sessionID":"ses_a1","error":{"name":"ProviderAuthError","message":"no api key"}}
`
	b := fakeCLI(t, "cat >/dev/null\ncat <<'EOF'\n"+stream+"EOF\nexit 1\n")
	_, err := b.Run(context.Background(), harness.Request{Directory: t.TempDir(), Prompt: "hi"}, harness.Hooks{})
	if err == nil || !strings.Contains(err.Error(), "no api key") {
		t.Fatalf("err=%v", err)
	}
}

func TestPromptTextCarriesInstructionsAndSchema(t *testing.T) {
	got := promptText(harness.Request{Prompt: "task", Instructions: "rules", OutputSchema: map[string]any{"type": "object"}})
	if !strings.HasPrefix(got, "rules") || !strings.Contains(got, `{"type":"object"}`) || !strings.HasSuffix(got, "task") {
		t.Fatalf("prompt=%q", got)
	}
}

func TestWriteBridgeConfigMergesExistingServers(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".opencode", "opencode.json")
	if err := os.WriteFile(path, []byte(`{"mcp":{"servers":{"other":{"type":"remote","url":"https://example.test/mcp"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := writeBridgeConfig(dir, "http://127.0.0.1:9/mcp")
	if err != nil || got != path {
		t.Fatalf("path=%q err=%v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		MCP struct {
			Servers map[string]struct{ URL string }
		}
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.MCP.Servers["switch"].URL != "http://127.0.0.1:9/mcp" || parsed.MCP.Servers["other"].URL == "" {
		t.Fatalf("config=%s", data)
	}
}

func TestWriteBridgeConfigSkippedWithoutBridge(t *testing.T) {
	dir := t.TempDir()
	got, err := writeBridgeConfig(dir, "")
	if err != nil || got != "" {
		t.Fatalf("path=%q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".opencode")); !os.IsNotExist(err) {
		t.Fatal("no directory may be created without a bridge")
	}
}
