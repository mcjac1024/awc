package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/mcjac1024/awc/internal/appdirs"
	aw "github.com/mcjac1024/awc/internal/autowonder"
	"github.com/mcjac1024/awc/internal/daemon"
	"github.com/mcjac1024/awc/internal/executor"
	"github.com/mcjac1024/awc/internal/harness"
	"github.com/mcjac1024/awc/internal/harness/claude"
	"github.com/mcjac1024/awc/internal/harness/codex"
	"github.com/mcjac1024/awc/internal/harness/opencode"
	"github.com/mcjac1024/awc/internal/harness/pi"
	"github.com/mcjac1024/awc/internal/managed"
	"github.com/mcjac1024/awc/internal/probe"
)

// runManaged performs first-contact against the platform and exits. Long-lived
// supervision (desired-state convergence, worker launch) is the next stage.
func runManaged(ctx context.Context, serverURL, ticket string) {
	if serverURL == "" || ticket == "" {
		log.Fatal("-managed requires -server-url and -connect <registration ticket>")
	}
	ack, err := managed.Connect(ctx, serverURL, ticket, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		log.Fatalf("managed connect failed: %v", err)
	}
	fmt.Printf("admission=%s lifecycle=%s desiredRevision=%d pending=%d\n",
		ack.Admission, ack.Lifecycle, int64(ack.DesiredRevision), len(ack.Pending))
}

// buildVersion is injected at build time: -ldflags "-X main.buildVersion=<tag>".
var buildVersion = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if dispatch(ctx, os.Args[1:]) {
		return
	}
	showVersion := flag.Bool("version", false, "print version and exit")
	managedMode := flag.Bool("managed", false, "enroll this machine as a managed runtime, report inventory, then exit")
	serverURL := flag.String("server-url", "", "platform base URL for -managed")
	connectFlag := flag.String("connect", "", "[deprecated] alias for -connect 0")
	showProbe := flag.Bool("probe", false, "print detected CLI providers as JSON and exit")
	admin := flag.String("listen", "127.0.0.1:8787", "local maintenance page address (multi-executor mode)")
	base := flag.String("url", "", "AutoWonder HTTP(S) base URL")
	id := flag.Int64("executor-id", 0, "registered executor ID")
	cap := flag.Int("capacity", 1, "maximum concurrent tasks and conversation turns")
	state := flag.String("state-dir", "", "persistent executor state directory")
	binary := flag.String("codex", "codex", "Codex executable")
	piBinary := flag.String("pi", "pi", "pi executable")
	claudeBinary := flag.String("claude", "", "Claude Code executable (default: local installation)")
	opencodeBinary := flag.String("opencode", "", "OpenCode executable (default: local installation)")
	provider := flag.String("harness", "codex", "single-executor harness: codex, claude, opencode or pi")
	models := flag.Bool("list-models", false, "print selectable harness models and exit")
	repos := map[string]string{}
	flag.Func("repo", "repo name=absolute local path (repeatable)", func(s string) error {
		name, path, ok := strings.Cut(s, "=")
		if !ok || name == "" || !filepath.IsAbs(path) {
			return fmt.Errorf("expected name=/absolute/path")
		}
		repos[name] = path
		return nil
	})
	var opts executor.FileOptions
	flag.Func("memory-mode", "single-executor memory mode: platform (default), provider-local, or none", func(mode string) error {
		if !executor.ValidMemoryMode(mode) {
			return fmt.Errorf("unknown memory mode %q", mode)
		}
		opts.MemoryMode, opts.MemoryRevision = mode, mode
		return nil
	})
	opts.RestartEnabled = runtime.GOOS == "darwin" || runtime.GOOS == "linux"
	flag.Func("attachment-origin", "trusted object storage origin for signed clarification attachments (repeatable)", func(v string) error {
		u, e := url.Parse(v)
		if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("expected an HTTP(S) origin")
		}
		opts.AttachmentOrigins = append(opts.AttachmentOrigins, v)
		return nil
	})
	flag.BoolVar(&opts.NativePlugins, "native-package-plugins", false, "allow trusted AutoWonder packages to load native Codex plugins, including their executable components")
	flag.BoolVar(&opts.Approvals, "interactive-approvals", false, "allow the platform user to decide one-time native Codex approvals")
	listen := flag.String("artifact-listen", "127.0.0.1:0", "artifact download listener")
	public := flag.String("artifact-url", "", "external base URL forwarding /artifacts/ to the artifact listener")
	flag.Parse()
	if *showVersion {
		fmt.Printf("awc %s (%s/%s)\n", buildVersion, runtime.GOOS, runtime.GOARCH)
		return
	}
	if *managedMode {
		runManaged(ctx, *serverURL, *connectFlag)
		return
	}
	if *showProbe {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"platform": probe.PlatformName(), "providers": probe.All(ctx)}); err != nil {
			log.Fatal(err)
		}
		return
	}
	backends := map[string]harness.Backend{daemon.PiHarness: pi.Backend{Binary: *piBinary}, daemon.CodexHarness: codex.Backend{Binary: *binary}, daemon.ClaudeHarness: claude.Backend{Binary: *claudeBinary}, daemon.OpencodeHarness: opencode.Backend{Binary: *opencodeBinary}}
	backend, ok := backends[*provider]
	if !ok {
		log.Fatal("unknown harness")
	}
	if *models {
		probe, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cat, err := backend.Models(probe)
		if err != nil {
			log.Fatal(err)
		}
		for _, v := range cat.Models {
			fmt.Printf("%s\t%s\n", v.ID, v.Name)
		}
		return
	}
	// Everything this client writes lives under a single root; no state beside
	// the binary and no per-user config directory.
	layout, err := appdirs.Resolve(os.Getenv("AWC_INSTANCE_ID"))
	if err != nil {
		log.Fatal(err)
	}
	if err := layout.Ensure(); err != nil {
		log.Fatal(err)
	}
	if *state == "" {
		*state = layout.State()
	}
	if *public != "" {
		u, err := url.Parse(*public)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			log.Fatal("invalid artifact URL")
		}
		store := &executor.ArtifactStore{Dir: filepath.Join(*state, "published"), PublicURL: *public}
		ln, err := net.Listen("tcp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		defer ln.Close()
		server := &http.Server{Handler: store, ReadHeaderTimeout: 5 * time.Second}
		defer server.Close()
		go server.Serve(ln)
		log.Printf("artifact listener %s", ln.Addr())
		opts.Artifacts = store
	}
	hostname, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	if *base == "" && *id == 0 {
		if opts.MemoryMode != "" {
			log.Fatal("set memory mode per executor in the maintenance page")
		}
		defaults := func(ctx context.Context, field, name string) (string, error) {
			switch field {
			case "hostname":
				return os.Hostname()
			case "reportedVersion":
				probe, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				if name == "" {
					name = "codex"
				}
				selected, ok := backends[name]
				if !ok {
					return "", errors.New("unknown harness")
				}
				v, err := selected.Version(probe)
				if err != nil {
					return "", err
				}
				return executor.DefaultVersion(name, v), nil
			default:
				return "", errors.New("unknown field")
			}
		}
		err = daemon.Serve(ctx, *admin, *state, defaults, func(ctx context.Context, p daemon.Profile, status func(string)) error {
			options := opts
			options.ConnectionState = status
			options.MemoryMode, options.MemoryRevision = p.MemoryMode, p.MemoryRevision
			options.ReportedVersion, options.VersionRevision = p.ReportedVersion, p.VersionRevision
			reportedHost := p.Hostname
			if reportedHost == "" {
				var err error
				reportedHost, err = os.Hostname()
				if err != nil {
					return err
				}
			}

			cfg := aw.Config{EventHook: p.EventHook, BaseURL: p.PlatformBaseURL(), ExecutorID: p.ID, Token: p.Token, Capacity: p.Capacity, Hostname: reportedHost}
			selected, ok := backends[p.Harness]
			if !ok {
				return fmt.Errorf("unknown harness %q", p.Harness)
			}
			return executor.Run(ctx, cfg, *state, selected, repos, options)
		})
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	cfg := aw.Config{BaseURL: *base, ExecutorID: *id, Token: os.Getenv("AUTOWONDER_TOKEN"), Capacity: *cap, Hostname: hostname}
	if err = executor.Run(ctx, cfg, *state, backend, repos, opts); err != nil && ctx.Err() == nil {
		if errors.Is(err, executor.ErrRestartRequested) {
			path, e := os.Executable()
			if e != nil {
				log.Fatal(e)
			}
			err = syscall.Exec(path, os.Args, os.Environ())
		}
		log.Fatal(err)
	}
}
