// Package appdirs keeps every artifact this client produces under one root.
// Nothing is written outside it: no global bin directory, no per-user config
// directory, no temporary state beside the binary.
package appdirs

import (
	"fmt"
	"os"
	"path/filepath"
)

// Layout is the single directory tree the client owns.
//
//	$AWC_ROOT/
//	├── bin/awc                 symlink to releases/<digest>/bin/awc
//	├── releases/<digest>/...   immutable installs, kept for rollback
//	├── config.json             0600
//	├── state/                  executor state, sessions, published artifacts
//	├── logs/                   rotating logs
//	└── run/                    pid file, double-start lock
type Layout struct {
	Root string
}

// Resolve picks the root. Precedence: AWC_ROOT, then the platform's
// AUTOWONDER_MANAGED_ROOT, then ~/.aw-r<instance>, then ~/.awc.
func Resolve(instanceID string) (Layout, error) {
	for _, env := range []string{"AWC_ROOT", "AUTOWONDER_MANAGED_ROOT"} {
		if value := os.Getenv(env); value != "" {
			abs, err := filepath.Abs(value)
			if err != nil {
				return Layout{}, fmt.Errorf("%s: %w", env, err)
			}
			return Layout{Root: abs}, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Layout{}, fmt.Errorf("resolve home directory: %w", err)
	}
	if instanceID != "" {
		return Layout{Root: filepath.Join(home, ".aw-r"+instanceID)}, nil
	}
	return Layout{Root: filepath.Join(home, ".awc")}, nil
}

func (l Layout) Bin() string      { return filepath.Join(l.Root, "bin") }
func (l Layout) Releases() string { return filepath.Join(l.Root, "releases") }
func (l Layout) Config() string   { return filepath.Join(l.Root, "config.json") }
func (l Layout) State() string    { return filepath.Join(l.Root, "state") }
func (l Layout) Logs() string     { return filepath.Join(l.Root, "logs") }
func (l Layout) Run() string      { return filepath.Join(l.Root, "run") }

// Ensure creates the tree with 0700 so credentials in config.json and state
// are not readable by other users.
func (l Layout) Ensure() error {
	if l.Root == "" {
		return fmt.Errorf("empty root")
	}
	for _, dir := range []string{l.Root, l.Bin(), l.Releases(), l.State(), l.Logs(), l.Run()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}
