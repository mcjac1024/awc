package appdirs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePrefersAwcRoot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AWC_ROOT", "/custom/root")
	t.Setenv("AUTOWONDER_MANAGED_ROOT", "/managed/root")

	layout, err := Resolve("10022")
	if err != nil {
		t.Fatal(err)
	}
	if layout.Root != "/custom/root" {
		t.Fatalf("root = %q, want /custom/root", layout.Root)
	}
}

func TestResolveUsesManagedRootWhenAwcRootAbsent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AWC_ROOT", "")
	t.Setenv("AUTOWONDER_MANAGED_ROOT", "/managed/root")

	layout, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if layout.Root != "/managed/root" {
		t.Fatalf("root = %q, want /managed/root", layout.Root)
	}
}

func TestResolveFallsBackToInstanceThenHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AWC_ROOT", "")
	t.Setenv("AUTOWONDER_MANAGED_ROOT", "")

	withInstance, err := Resolve("10022")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".aw-r10022"); withInstance.Root != want {
		t.Fatalf("root = %q, want %q", withInstance.Root, want)
	}

	withoutInstance, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".awc"); withoutInstance.Root != want {
		t.Fatalf("root = %q, want %q", withoutInstance.Root, want)
	}
}

func TestEnsureCreatesPrivateTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), "awc-root")
	layout := Layout{Root: root}

	if err := layout.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	for _, dir := range []string{layout.Root, layout.Bin(), layout.Releases(), layout.State(), layout.Logs(), layout.Run()} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("%s is not a directory", dir)
		}
		if perm := info.Mode().Perm(); perm != 0o700 {
			t.Fatalf("%s perm = %o, want 700", dir, perm)
		}
	}
}

func TestEnsureRejectsEmptyRoot(t *testing.T) {
	if err := (Layout{}).Ensure(); err == nil {
		t.Fatal("empty root must fail rather than create directories in the cwd")
	}
}
