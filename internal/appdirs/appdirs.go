// Package appdirs keeps every artifact this client produces under one root,
// with one subdirectory per runtime instance. Nothing is written outside it:
// no global bin directory, no per-user config directory, no state beside the
// binary.
package appdirs

import (
	"fmt"
	"os"
	"path/filepath"
)

// RootName is the single directory this client owns.
const RootName = ".awc"

// Layout is the directory tree for one root and, optionally, one instance.
//
//	~/.awc/
//	├── bin/awc                      symlink to releases/<digest>/bin/awc
//	├── releases/<digest>/...        immutable installs, kept for rollback
//	├── logs/                        rotating logs (shared)
//	└── instances/
//	    ├── 123/
//	    │   ├── config.json          0600
//	    │   ├── state/               executor state, sessions, artifacts
//	    │   └── run/                 pid file, double-start lock
//	    └── 456/
type Layout struct {
	Root string
	// Instance names the per-instance directory. Empty resolves to "local",
	// which keeps a single unmanaged executor self-contained.
	Instance string
}

// RootPath picks the root alone. Precedence: AWC_ROOT, then the platform's
// AUTOWONDER_MANAGED_ROOT, then ~/.awc.
func RootPath() (string, error) {
	for _, env := range []string{"AWC_ROOT", "AUTOWONDER_MANAGED_ROOT"} {
		if value := os.Getenv(env); value != "" {
			abs, err := filepath.Abs(value)
			if err != nil {
				return "", fmt.Errorf("%s: %w", env, err)
			}
			return abs, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, RootName), nil
}

// Resolve picks the root and one instance directory.
func Resolve(instanceID string) (Layout, error) {
	name := instanceID
	if name == "" {
		name = "local"
	}
	root, err := RootPath()
	if err != nil {
		return Layout{}, err
	}
	return Layout{Root: root, Instance: name}, nil
}

// Bin holds the launcher symlink shared by every instance.
func (l Layout) Bin() string { return filepath.Join(l.Root, "bin") }

// Releases holds immutable installs shared by every instance.
func (l Layout) Releases() string { return filepath.Join(l.Root, "releases") }

// Logs is shared: one place to look when several instances run.
func (l Layout) Logs() string { return filepath.Join(l.Root, "logs") }

// InstanceDir isolates per-instance state so two instances never share a
// credential or a session directory.
func (l Layout) InstanceDir() string {
	name := l.Instance
	if name == "" {
		name = "local"
	}
	return filepath.Join(l.Root, "instances", name)
}

func (l Layout) Config() string { return filepath.Join(l.InstanceDir(), "config.json") }
func (l Layout) State() string  { return filepath.Join(l.InstanceDir(), "state") }
func (l Layout) Run() string    { return filepath.Join(l.InstanceDir(), "run") }

// Ensure creates the tree with 0700 so credentials and state are not readable
// by other users.
func (l Layout) Ensure() error {
	if l.Root == "" {
		return fmt.Errorf("empty root")
	}
	for _, dir := range []string{l.Root, l.Bin(), l.Releases(), l.Logs(), l.InstanceDir(), l.State(), l.Run()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}
