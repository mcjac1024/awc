package executor

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"strings"
)

// gitIdentity is the commit author for one task. It travels in the context because
// every git call for that task derives from it, and a process serves several jobs
// concurrently — a package-level value would leak one agent's name into another's
// commits.
type gitIdentity struct {
	Name  string
	Email string
}

type identityKey struct{}

func withAuthor(ctx context.Context, name, email string) context.Context {
	name = sanitizeAuthor(name)
	if name == "" {
		return ctx
	}
	if email == "" {
		email = "executor@localhost"
	}
	return context.WithValue(ctx, identityKey{}, gitIdentity{Name: name, Email: email})
}

func authorOf(ctx context.Context) (string, string) {
	if ctx != nil {
		if id, ok := ctx.Value(identityKey{}).(gitIdentity); ok {
			return id.Name, id.Email
		}
	}
	return "AutoWonder", "executor@localhost"
}

// sanitizeAuthor keeps the value a plain display name: no control characters, no
// leading dashes that a git flag parser could read as an option, bounded length.
func sanitizeAuthor(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f || r == '<' || r == '>' || r == '\n' {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 120 {
			break
		}
	}
	return strings.TrimPrefix(strings.TrimSpace(b.String()), "-")
}

// packageAuthor reads the agent identity the platform stamped into the package.
func packageAuthor(pkg string) (string, string) {
	z, err := zip.OpenReader(pkg)
	if err != nil {
		return "", ""
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "manifest.json" {
			continue
		}
		rd, err := f.Open()
		if err != nil {
			return "", ""
		}
		var manifest struct{ AgentID, AgentName string }
		err = json.NewDecoder(io.LimitReader(rd, 1<<20)).Decode(&manifest)
		rd.Close()
		if err != nil {
			return "", ""
		}
		name := sanitizeAuthor(manifest.AgentName)
		id := strings.TrimSpace(manifest.AgentID)
		email := "executor@localhost"
		if id != "" {
			email = "agent-" + sanitizeAuthor(id) + "@autowonder.local"
		}
		return name, email
	}
	return "", ""
}
