// Package opencode adapts the installed OpenCode CLI to the executor.
//
// One turn is `opencode run --format json`, which writes newline-delimited events
// (step_start, tool_use, text, step_finish, error). The prompt travels on stdin so a
// large workitem package never hits the argv limit.
package opencode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/mcjac1024/awc/internal/harness"
	"github.com/mcjac1024/awc/internal/harness/hproc"
	"github.com/mcjac1024/awc/internal/harness/toolbridge"
)

type Backend struct{ Binary string }

func (Backend) Provider() string { return "opencode" }

// Executable lets the executor reuse this CLI for packaged MCP hosts.
func (b Backend) Executable() string { return b.binary() }

func (b Backend) binary() string {
	if b.Binary != "" {
		return b.Binary
	}
	return "opencode"
}

func (b Backend) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := hproc.Command(ctx, b.binary(), args...)
	cmd.Env = os.Environ()
	return cmd
}

func (b Backend) Version(ctx context.Context) (string, error) {
	out, err := b.command(ctx, "--version").Output()
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "opencode ")
	if line == "" {
		return "", errors.New("opencode reported no version")
	}
	return line, nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// modelLine is one row of `opencode models`: a provider-qualified model id.
var modelLine = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][^\s]*$`)

// Models reads the local catalog. `opencode models` prints one `provider/model`
// per line and nothing else, so a line that does not look like an id is skipped
// instead of corrupting the catalog.
func (b Backend) Models(ctx context.Context) (harness.Catalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := b.command(ctx, "models")
	cmd.Dir = os.TempDir()
	out, err := cmd.Output()
	if err != nil {
		return harness.Catalog{}, err
	}
	var cat harness.Catalog
	seen := map[string]struct{}{}
	for _, line := range strings.Split(ansi.ReplaceAllString(string(out), ""), "\n") {
		line = strings.TrimSpace(line)
		if !modelLine.MatchString(line) {
			continue
		}
		if _, dup := seen[line]; dup {
			continue
		}
		seen[line] = struct{}{}
		cat.Models = append(cat.Models, harness.Model{ID: line, Name: line})
	}
	if len(cat.Models) == 0 {
		return harness.Catalog{}, errors.New("opencode returned no model catalog")
	}
	cat.Default = cat.Models[0].ID
	return cat, nil
}

var sessionID = regexp.MustCompile(`^ses_[A-Za-z0-9]+$`)

// event is one line of `opencode run --format json`.
type event struct {
	Type      string `json:"type"`
	Session   string `json:"sessionID"`
	Part      part   `json:"part"`
	Error     struct{ Name, Message string }
	Timestamp int64 `json:"timestamp"`
}

type part struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	Tool   string `json:"tool"`
	Reason string `json:"reason"`
	Tokens struct {
		Input     int64 `json:"input"`
		Output    int64 `json:"output"`
		Reasoning int64 `json:"reasoning"`
		Cache     struct {
			Read  int64 `json:"read"`
			Write int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
	State struct {
		Status string `json:"status"`
	} `json:"state"`
}

// promptText folds the executor-owned instructions into the message body: the CLI
// has no append-system-prompt flag, and the reply contract must reach the model.
func promptText(q harness.Request) string {
	var b strings.Builder
	if q.Instructions != "" {
		b.WriteString(q.Instructions)
		b.WriteString("\n\n")
	}
	if q.OutputSchema != nil {
		if schema, err := json.Marshal(q.OutputSchema); err == nil {
			b.WriteString("Return only JSON matching this schema: ")
			b.Write(schema)
			b.WriteString("\n\n")
		}
	}
	b.WriteString(q.Prompt)
	return b.String()
}

// bridgeConfig renders the platform tool server as project configuration. The file
// lives under .opencode/ so it never becomes part of the delivered repository.
func writeBridgeConfig(dir, url string) (string, error) {
	if url == "" {
		return "", nil
	}
	path := dir + "/.opencode/opencode.json"
	config := map[string]any{"mcp": map[string]any{"servers": map[string]any{
		"switch": map[string]any{"type": "remote", "url": url, "oauth": false},
	}}}
	if existing, err := os.ReadFile(path); err == nil {
		var merged map[string]any
		if json.Unmarshal(existing, &merged) == nil {
			servers, _ := merged["mcp"].(map[string]any)
			if servers == nil {
				servers = map[string]any{}
				merged["mcp"] = servers
			}
			set, _ := servers["servers"].(map[string]any)
			if set == nil {
				set = map[string]any{}
				servers["servers"] = set
			}
			set["switch"] = map[string]any{"type": "remote", "url": url, "oauth": false}
			if data, err := json.Marshal(merged); err == nil {
				return path, os.WriteFile(path, data, 0600)
			}
		}
	}
	if err := os.MkdirAll(dir+"/.opencode", 0o755); err != nil {
		return "", err
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0600)
}

func (b Backend) Run(ctx context.Context, q harness.Request, h harness.Hooks) (harness.Reply, error) {
	var reply harness.Reply
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	bridge, closeBridge, err := toolbridge.Open(ctx, harness.Request{Platform: q.Platform, Ask: q.Ask})
	if err != nil {
		return reply, err
	}
	defer closeBridge()
	args := []string{"run", "--format", "json"}
	configPath, err := writeBridgeConfig(q.Directory, bridge)
	if err != nil {
		return reply, err
	}
	if q.Session != "" {
		args = append(args, "--session", q.Session)
	} else {
		// Scripted runs stay out of the local session list.
		args = append(args, "--archived")
	}
	if q.Model != "" {
		args = append(args, "--model", q.Model)
	}
	if q.Approvals {
		args = append(args, "--auto")
	}
	for _, path := range q.Images {
		args = append(args, "--file", path)
	}
	cmd := b.command(ctx, args...)
	cmd.Dir = q.Directory
	if configPath != "" {
		// The project config is discovered from the working directory; the env var
		// only makes the intent explicit for nested invocations.
		cmd.Env = append(cmd.Env, "OPENCODE_CONFIG="+configPath)
	}
	if q.MemoryMode != "provider-local" {
		cmd.Env = append(cmd.Env, "OPENCODE_DISABLE_AUTO_MEMORY=1")
	}
	for name, value := range q.Environment {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Stdin = strings.NewReader(promptText(q))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return reply, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		return reply, err
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			cmd.Wait()
		}
	}()
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 16384), 32<<20)
	var text strings.Builder
	var usage harness.Usage
	usage.Provider = "opencode"
	failed := ""
	steps := 0
	for scan.Scan() {
		line := scan.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var v event
		if json.Unmarshal(line, &v) != nil {
			// A CLI may print a warning on stdout; only well-formed events count.
			continue
		}
		if v.Session != "" && reply.Session == "" {
			if !sessionID.MatchString(v.Session) {
				return reply, errors.New("opencode returned an unexpected session id")
			}
			if q.Session != "" && v.Session != q.Session && !q.Fork {
				return reply, errors.New("opencode returned an unexpected session")
			}
			reply.Session = v.Session
			if h.Session != nil {
				if err = h.Session(v.Session); err != nil {
					return reply, err
				}
			}
		}
		switch v.Type {
		case "text":
			if v.Part.Text == "" {
				continue
			}
			text.WriteString(v.Part.Text)
			if h.Message != nil {
				h.Message(v.Part.Text)
			}
		case "tool_use":
			if v.Part.Tool == "" {
				continue
			}
			if h.Tool != nil {
				h.Tool(v.Part.Tool)
			}
			if h.ToolResult != nil && v.Part.State.Status == "completed" {
				h.ToolResult(v.Part.Tool)
			}
		case "step_finish":
			steps++
			usage.Input += v.Part.Tokens.Input
			usage.Output += v.Part.Tokens.Output
			usage.Reasoning += v.Part.Tokens.Reasoning
			usage.CacheRead += v.Part.Tokens.Cache.Read
			usage.CacheWrite += v.Part.Tokens.Cache.Write
		case "error":
			failed = strings.TrimSpace(strings.TrimSpace(v.Error.Name) + " " + strings.TrimSpace(v.Error.Message))
		}
	}
	if ctx.Err() != nil {
		return reply, ctx.Err()
	}
	if err = scan.Err(); err != nil {
		return reply, err
	}
	waitErr := cmd.Wait()
	hproc.KillGroup(cmd)
	if waitErr != nil {
		detail := strings.TrimSpace(ansi.ReplaceAllString(stderr.String(), ""))
		if detail == "" {
			detail = failed
		}
		if detail != "" {
			return reply, fmt.Errorf("opencode did not complete the turn: %s: %s", waitErr, tail(detail, 800))
		}
		return reply, fmt.Errorf("opencode did not complete the turn: %w", waitErr)
	}
	if failed != "" {
		return reply, errors.New("opencode did not complete the turn: " + tail(failed, 800))
	}
	reply.Text = text.String()
	if reply.Text == "" && steps == 0 {
		return reply, errors.New("incomplete opencode response")
	}
	reply.Usage = &usage
	return reply, nil
}

// tail keeps the last n bytes of a diagnostic so a long CLI trace stays readable.
func tail(value string, n int) string {
	if len(value) <= n {
		return value
	}
	return "…" + value[len(value)-n:]
}
