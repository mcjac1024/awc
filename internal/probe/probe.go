// Package probe discovers the coding CLIs installed on this machine and reports
// their versions. Discovery is deliberately cheap: a PATH sweep on every call,
// with login-shell resolution (nvm/fnm shims, ~/.local/bin added only by rc
// files) behind a long-lived cache, so a dropped-in CLI appears within one
// discovery round without forking a shell every time.
package probe

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Provider is one CLI as this client can launch it.
type Provider struct {
	Name         string   `json:"name"`
	Path         string   `json:"path,omitempty"`
	Version      string   `json:"version,omitempty"`
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Descriptor names a provider and the commands that can satisfy it. The first
// command found on PATH wins; aliases cover distribution differences (omp is
// the downstream build of pi).
type Descriptor struct {
	Name         string
	Commands     []string
	Capabilities []string
}

// Descriptors is the finite set of providers this client knows how to launch.
// Adding an entry here is the only place a new CLI becomes selectable.
var Descriptors = []Descriptor{
	{Name: "pi", Commands: []string{"pi", "omp"}, Capabilities: []string{"model", "reasoning", "contextWindow"}},
	{Name: "codex", Commands: []string{"codex"}, Capabilities: []string{"model", "reasoning"}},
	{Name: "claude", Commands: []string{"claude"}, Capabilities: []string{"model", "reasoning"}},
	{Name: "cursor", Commands: []string{"cursor-agent"}, Capabilities: []string{"model"}},
	{Name: "qoder", Commands: []string{"qodercli"}, Capabilities: []string{"model", "reasoning", "contextWindow"}},
}

// versionTimeout bounds a single `--version` probe. A CLI that hangs must not
// stall a discovery round.
var versionTimeout = 5 * time.Second

// shellResolver is a seam: tests replace it to keep discovery hermetic.
var shellResolver = viaLoginShell

// All probes every descriptor concurrently and returns a stable, sorted slice.
func All(ctx context.Context) []Provider {
	paths := map[string]string{}
	wanted := map[string]struct{}{}
	for _, d := range Descriptors {
		for _, c := range d.Commands {
			wanted[c] = struct{}{}
		}
	}
	missing := make([]string, 0, len(wanted))
	for c := range wanted {
		if path, err := exec.LookPath(c); err == nil {
			paths[c] = path
		} else {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		for name, path := range shellResolver(ctx, missing) {
			if _, ok := paths[name]; !ok {
				paths[name] = path
			}
		}
	}

	out := make([]Provider, 0, len(Descriptors))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, d := range Descriptors {
		d := d
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := Provider{Name: d.Name, Capabilities: d.Capabilities}
			for _, c := range d.Commands {
				if path, ok := paths[c]; ok {
					p.Path = path
					break
				}
			}
			if p.Path != "" {
				// Availability means "can actually answer": a stale shim that
				// fails --version must not be offered to the platform, because
				// dispatching to it would fail at launch time.
				p.Version = versionOf(ctx, p.Path)
				p.Available = p.Version != ""
			}
			mu.Lock()
			out = append(out, p)
			mu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Resolve returns the absolute path for one provider name.
func Resolve(ctx context.Context, name string) (string, error) {
	for _, d := range Descriptors {
		if d.Name != name {
			continue
		}
		for _, c := range d.Commands {
			if path, err := exec.LookPath(c); err == nil {
				return path, nil
			}
		}
		if extra := shellResolver(ctx, d.Commands); len(extra) > 0 {
			for _, c := range d.Commands {
				if path, ok := extra[c]; ok {
					return path, nil
				}
			}
		}
		return "", fmt.Errorf("provider %q is not installed on this machine", name)
	}
	return "", fmt.Errorf("unknown provider %q", name)
}

// versionOf runs `<path> --version` and returns its first line, or "" when the
// probe fails: a CLI that exists but cannot answer is still advertised, since
// the platform decides whether to use it.
func versionOf(ctx context.Context, path string) string {
	cctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, path, "--version")
	// A CLI that hangs past the timeout may leave a child holding stdout; without
	// WaitDelay the read blocks until that child exits and discovery stalls.
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(out))
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if len(line) > 120 {
		line = line[:120]
	}
	return line
}

// viaLoginShell resolves command names through the user's login shell, which is
// the only way to see names installed by nvm/fnm or by an rc files' PATH
// export. The fork is expensive, so the answer is cached by environment
// fingerprint for shellTTL.
func viaLoginShell(ctx context.Context, names []string) map[string]string {
	shell := os.Getenv("SHELL")
	if shell == "" || len(names) == 0 {
		return nil
	}
	key := envFingerprint()
	shellCache.mu.Lock()
	if shellCache.key == key && time.Since(shellCache.at) < shellTTL {
		cached := make(map[string]string, len(shellCache.paths))
		for k, v := range shellCache.paths {
			cached[k] = v
		}
		shellCache.mu.Unlock()
		return cached
	}
	shellCache.mu.Unlock()

	script := "for n in " + strings.Join(names, " ") +
		"; do p=$(command -v \"$n\" 2>/dev/null) || continue; [ -n \"$p\" ] && printf '%s\\t%s\\n' \"$n\" \"$p\"; done"
	out, err := exec.CommandContext(ctx, shell, "-lc", script).Output()
	if err != nil {
		return nil
	}
	paths := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		name, path, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && name != "" && path != "" {
			paths[name] = path
		}
	}
	shellCache.mu.Lock()
	shellCache.key = key
	shellCache.at = time.Now()
	shellCache.paths = paths
	shellCache.mu.Unlock()
	return paths
}

// envFingerprint invalidates the cache immediately when the resolution inputs
// change, instead of waiting out the TTL for an answer about a different
// environment.
func envFingerprint() string {
	return strings.Join([]string{os.Getenv("PATH"), os.Getenv("SHELL"), os.Getenv("HOME")}, "\x00")
}

var shellTTL = 30 * time.Minute

var shellCache struct {
	mu    sync.Mutex
	key   string
	at    time.Time
	paths map[string]string
}

// PlatformName reports the runtime/arch pair used in artifact names.
func PlatformName() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}
