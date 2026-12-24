package probe

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeCLI writes an executable that answers --version with the given text.
func fakeCLI(t *testing.T, dir, name, version string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	body := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo '" + version + "'; exit 0; fi\nexit 0\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// hermetic pins PATH/SHELL/HOME and disables the login-shell fallback so a test
// never sees the developer's real machine.
func hermetic(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PATH", dir)
	t.Setenv("SHELL", "")
	t.Setenv("HOME", dir)
	shellResolver = viaLoginShell
	shellCache.mu.Lock()
	shellCache.key = ""
	shellCache.paths = nil
	shellCache.mu.Unlock()
	t.Cleanup(func() { shellResolver = viaLoginShell })
}

func providerByName(ps []Provider, name string) (Provider, bool) {
	for _, p := range ps {
		if p.Name == name {
			return p, true
		}
	}
	return Provider{}, false
}

func TestAllReportsOnlyInstalledProviders(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)
	fakeCLI(t, dir, "omp", "omp/19.8.14")

	got := All(context.Background())

	pi, ok := providerByName(got, "pi")
	if !ok {
		t.Fatal("pi descriptor missing from result")
	}
	if !pi.Available || pi.Path != filepath.Join(dir, "omp") {
		t.Fatalf("pi provider not resolved through the omp alias: %+v", pi)
	}
	if pi.Version != "omp/19.8.14" {
		t.Fatalf("version = %q, want omp/19.8.14", pi.Version)
	}
	codex, _ := providerByName(got, "codex")
	if codex.Available {
		t.Fatalf("codex must be unavailable when absent from PATH: %+v", codex)
	}
}

func TestAllRejectsProviderThatCannotAnswer(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	claude, _ := providerByName(All(context.Background()), "claude")

	if claude.Available {
		t.Fatal("a CLI whose --version fails must not be advertised: launching it would fail later")
	}
	if claude.Version != "" {
		t.Fatalf("version = %q, want empty", claude.Version)
	}
}

func TestAllUsesLoginShellFallbackAndCachesIt(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)
	real := fakeCLI(t, dir, "codex-real", "codex-cli 0.5.2")

	calls := 0
	shellResolver = func(context.Context, []string) map[string]string {
		calls++
		return map[string]string{"codex": real}
	}

	first := All(context.Background())
	second := All(context.Background())

	for _, got := range [][]Provider{first, second} {
		codex, _ := providerByName(got, "codex")
		if !codex.Available || codex.Path != real || codex.Version != "codex-cli 0.5.2" {
			t.Fatalf("login-shell resolution not applied: %+v", codex)
		}
	}
	if calls != 2 {
		t.Fatalf("resolver calls = %d, want one per All (the cache lives inside viaLoginShell)", calls)
	}
}

func TestResolveUnknownProvider(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)

	if _, err := Resolve(context.Background(), "nope"); err == nil {
		t.Fatal("unknown provider must fail")
	}
	if _, err := Resolve(context.Background(), "codex"); err == nil {
		t.Fatal("installed-missing provider must fail")
	}
}

func TestVersionOfHonoursTimeout(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)
	path := filepath.Join(dir, "slow")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n/bin/sleep 5\necho late\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := versionTimeout
	versionTimeout = 200 * time.Millisecond
	t.Cleanup(func() { versionTimeout = old })

	start := time.Now()
	if got := versionOf(context.Background(), path); got != "" {
		t.Fatalf("version = %q, want empty on timeout", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("probe blocked for %s, timeout not applied", elapsed)
	}
}

func TestEnvFingerprintInvalidatesShellCache(t *testing.T) {
	dir := t.TempDir()
	hermetic(t, dir)
	t.Setenv("SHELL", "/bin/sh")

	calls := 0
	shellResolver = func(ctx context.Context, names []string) map[string]string {
		calls++
		return viaLoginShell(ctx, names)
	}

	viaLoginShell(context.Background(), []string{"codex"})
	viaLoginShell(context.Background(), []string{"codex"})
	if calls != 0 {
		t.Fatalf("unexpected resolver use: %d", calls)
	}

	t.Setenv("PATH", dir+":/usr/bin")
	viaLoginShell(context.Background(), []string{"codex"})

	shellCache.mu.Lock()
	cached := shellCache.key
	shellCache.mu.Unlock()
	if cached != envFingerprint() {
		t.Fatal("cache key must follow the environment fingerprint")
	}
}
