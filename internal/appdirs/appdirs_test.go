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

	layout, err := Resolve("123")
	if err != nil {
		t.Fatal(err)
	}
	if layout.Root != "/custom/root" {
		t.Fatalf("root = %q, want /custom/root", layout.Root)
	}
	if want := filepath.Join("/custom/root", "instances", "123"); layout.InstanceDir() != want {
		t.Fatalf("instance dir = %q, want %q", layout.InstanceDir(), want)
	}
}

func TestResolveDefaultsToAwcInHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AWC_ROOT", "")
	t.Setenv("AUTOWONDER_MANAGED_ROOT", "")

	layout, err := Resolve("456")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".awc"); layout.Root != want {
		t.Fatalf("root = %q, want %q", layout.Root, want)
	}
	if want := filepath.Join(home, ".awc", "instances", "456"); layout.InstanceDir() != want {
		t.Fatalf("instance dir = %q, want %q", layout.InstanceDir(), want)
	}
}

func TestResolveWithoutInstanceUsesLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AWC_ROOT", "")
	t.Setenv("AUTOWONDER_MANAGED_ROOT", "")

	layout, err := Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".awc", "instances", "local"); layout.InstanceDir() != want {
		t.Fatalf("instance dir = %q, want %q", layout.InstanceDir(), want)
	}
}

func TestEnsureKeepsSharedAndInstanceDirsPrivate(t *testing.T) {
	root := filepath.Join(t.TempDir(), "awc-root")
	layout := Layout{Root: root, Instance: "123"}

	if err := layout.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	for _, dir := range []string{
		layout.Root, layout.Bin(), layout.Releases(), layout.Logs(),
		layout.InstanceDir(), layout.State(), layout.Run(),
	} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if perm := info.Mode().Perm(); perm != 0o700 {
			t.Fatalf("%s perm = %o, want 700", dir, perm)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "instances", "123", "state")); err != nil {
		t.Fatalf("instance state dir missing: %v", err)
	}
}

func TestEnsureRejectsEmptyRoot(t *testing.T) {
	if err := (Layout{}).Ensure(); err == nil {
		t.Fatal("empty root must fail rather than create directories in the cwd")
	}
}
