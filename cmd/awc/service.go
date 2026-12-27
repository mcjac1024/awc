package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mcjac1024/awc/internal/appdirs"
	"github.com/mcjac1024/awc/internal/managed"
	"github.com/mcjac1024/awc/internal/probe"
)

// serviceLabel is stable per instance: the platform may hold several runtimes
// on one machine, and each must survive its own terminal closing.
func serviceLabel(instance string) string {
	if instance == "" {
		instance = "local"
	}
	return "com.autowonder.awc." + instance
}

func serviceInstance() string {
	root, err := appdirs.RootPath()
	if err != nil {
		return "local"
	}
	return resolveInstance(root, "")
}

func layoutForInstance() (appdirs.Layout, error) {
	layout, err := layoutFor("")
	if err != nil {
		return layout, err
	}
	return layout, layout.Ensure()
}

// runtimeResume continues supervision from the persisted manager credential.
// It is what the service manager runs on every boot: no ticket, no terminal.
func runtimeResume(ctx context.Context, args []string) bool {
	serverURL := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--server-url" && i+1 < len(args):
			serverURL = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--server-url="):
			serverURL = strings.TrimPrefix(args[i], "--server-url=")
		}
	}
	layout, err := layoutForInstance()
	if err != nil {
		log.Fatal(err)
	}
	if serverURL == "" {
		serverURL = os.Getenv("AWC_SERVER_URL")
	}
	// The supervised entry point must honour the same one-process switch as `awc connect`;
	// without it a service-installed runtime always forked one child per binding, and a child
	// restart killed its in-flight dispatch.
	var workerRunner func(context.Context, managed.WorkerSpec) error
	if os.Getenv("AWC_WORKER_MODE") != "process" {
		workerRunner = inProcessWorker(serverURL)
	}
	report, err := managed.RunLoop(ctx, managed.LoopOptions{
		ServerURL:           serverURL,
		WorkerRunner:        workerRunner,
		OS:                  osName(),
		Arch:                archName(),
		Instance:            serviceInstance(),
		StateDir:            layout.State(),
		Interval:            15 * time.Second,
		Providers:           probe.All,
		Release:             buildVersion,
		RequireInstallProof: requireInstallProof(),
	})
	if err != nil {
		log.Fatalf("managed runtime failed: %v", err)
	}
	fmt.Printf("admission=%s lifecycle=%s desiredRevision=%d\n", report.Admission, report.Lifecycle, int64(report.DesiredRevision))
	return true
}

// serviceCmd replaces a foreground runtime with a supervised one.
func serviceCmd(ctx context.Context, args []string) bool {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, "usage: awc service install|start|restart|stop|status|uninstall [--instance ID] [--server-url URL]\n")
		os.Exit(2)
	}
	action := args[0]
	serverURL := ""
	instance := serviceInstance()
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--server-url" && i+1 < len(args):
			serverURL = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--server-url="):
			serverURL = strings.TrimPrefix(args[i], "--server-url=")
		case args[i] == "--instance" && i+1 < len(args):
			instance = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--instance="):
			instance = strings.TrimPrefix(args[i], "--instance=")
		}
	}
	layout, err := appdirs.Resolve(instance)
	if err != nil {
		log.Fatal(err)
	}
	if err := layout.Ensure(); err != nil {
		log.Fatal(err)
	}
	if action == "install" || action == "start" {
		rememberInstance(layout.Root, instance)
	}
	switch runtime.GOOS {
	case "darwin":
		return launchdService(action, layout, instance, serverURL)
	case "linux":
		return systemdService(action, layout, instance, serverURL)
	default:
		fmt.Fprintf(os.Stderr, "awc service: %s needs launchd or systemd; start the runtime in the foreground instead\n", runtime.GOOS)
		os.Exit(2)
		return true
	}
}

func serviceProgram(layout appdirs.Layout, instance, serverURL string) []string {
	argv := []string{filepath.Join(layout.Bin(), "awc"), "runtime", "resume"}
	if serverURL != "" {
		argv = append(argv, "--server-url", serverURL)
	}
	return argv
}

func launchdPath(instance string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", serviceLabel(instance)+".plist"), nil
}

func launchdService(action string, layout appdirs.Layout, instance, serverURL string) bool {
	plist, err := launchdPath(instance)
	if err != nil {
		log.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	domain := "gui/" + uid
	target := domain + "/" + serviceLabel(instance)
	run := func(name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	switch action {
	case "install", "start", "restart":
		// Rewrite the unit on install, on restart that names a new server, and
		// when it is missing. A bare restart keeps the existing unit: its
		// environment is what makes the runtime reach the platform at all.
		if action == "install" || (action == "restart" && serverURL != "") || !fileExists(plist) {
			if err := os.MkdirAll(filepath.Dir(plist), 0o700); err != nil {
				log.Fatal(err)
			}
			argv := serviceProgram(layout, instance, serverURL)
			var b strings.Builder
			b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
			b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
			b.WriteString(`<plist version="1.0"><dict>` + "\n")
			fmt.Fprintf(&b, "<key>Label</key><string>%s</string>\n", serviceLabel(instance))
			b.WriteString("<key>ProgramArguments</key><array>\n")
			for _, a := range argv {
				fmt.Fprintf(&b, "<string>%s</string>\n", a)
			}
			b.WriteString("</array>\n")
			b.WriteString("<key>RunAtLoad</key><true/>\n<key>KeepAlive</key><true/>\n")
			b.WriteString("<key>ProcessType</key><string>Background</string>\n")
			b.WriteString("<key>EnvironmentVariables</key><dict>")
			fmt.Fprintf(&b, "<key>AWC_INSTANCE_ID</key><string>%s</string>", instance)
			fmt.Fprintf(&b, "<key>AWC_ROOT</key><string>%s</string>", layout.Root)
			if serverURL != "" {
				fmt.Fprintf(&b, "<key>AWC_SERVER_URL</key><string>%s</string>", serverURL)
			}
			b.WriteString("</dict>\n")
			fmt.Fprintf(&b, "<key>StandardOutPath</key><string>%s</string>\n", filepath.Join(layout.Logs(), instance+".log"))
			fmt.Fprintf(&b, "<key>StandardErrorPath</key><string>%s</string>\n", filepath.Join(layout.Logs(), instance+".log"))
			b.WriteString("</dict></plist>\n")
			if err := os.WriteFile(plist, []byte(b.String()), 0o600); err != nil {
				log.Fatal(err)
			}
		}
		// Nothing to unload on a first install; keep that out of the transcript.
		bootout := exec.Command("launchctl", "bootout", target)
		bootout.Stderr = io.Discard
		bootout.Stdout = io.Discard
		_ = bootout.Run()
		if err := run("launchctl", "bootstrap", domain, plist); err != nil {
			log.Fatalf("launchctl bootstrap: %v", err)
		}
		verb := "started"
		if action == "restart" {
			verb = "restarted"
		}
		// bootstrap returns before exec, so report the settled state instead of
		// whatever launchd happened to be doing in that instant.
		logPath := filepath.Join(layout.Logs(), instance+".log")
		state := waitForService(instance, 5*time.Second)
		fmt.Printf("service %s %s instance=%s state=%q log=%s\n", serviceLabel(instance), verb, instance, state, logPath)
		if !serviceRunning(state) {
			fmt.Fprintf(os.Stderr, "warning: %s is not running yet; see %s\n", serviceLabel(instance), logPath)
		}
	case "stop":
		if err := run("launchctl", "bootout", target); err != nil {
			log.Fatalf("launchctl bootout: %v", err)
		}
		fmt.Printf("service %s stopped\n", serviceLabel(instance))
	case "status":
		out, err := exec.Command("launchctl", "print", target).CombinedOutput()
		if err != nil {
			fmt.Printf("service %s not loaded (instance=%s)\n", serviceLabel(instance), instance)
			return true
		}
		fmt.Printf("service %s loaded instance=%s\n", serviceLabel(instance), instance)
		fmt.Print(string(out))
	case "uninstall":
		_ = run("launchctl", "bootout", target)
		if err := os.Remove(plist); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
		fmt.Printf("service %s removed\n", serviceLabel(instance))
	default:
		fmt.Fprintf(os.Stderr, "awc service: unknown action %q\n", action)
		os.Exit(2)
	}
	return true
}

func systemdUnitPath(instance string) (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user", serviceLabel(instance)+".service"), nil
}

func systemdService(action string, layout appdirs.Layout, instance, serverURL string) bool {
	unit, err := systemdUnitPath(instance)
	if err != nil {
		log.Fatal(err)
	}
	name := serviceLabel(instance) + ".service"
	run := func(args ...string) error {
		cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	switch action {
	case "install", "start":
		if action == "install" || !fileExists(unit) {
			if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
				log.Fatal(err)
			}
			argv := serviceProgram(layout, instance, serverURL)
			var b strings.Builder
			b.WriteString("[Unit]\nDescription=AutoWonder awc runtime " + instance + "\n\n[Service]\n")
			b.WriteString("ExecStart=" + strings.Join(argv, " ") + "\n")
			b.WriteString("Environment=AWC_INSTANCE_ID=" + instance + "\n")
			b.WriteString("Environment=AWC_ROOT=" + layout.Root + "\n")
			if serverURL != "" {
				b.WriteString("Environment=AWC_SERVER_URL=" + serverURL + "\n")
			}
			b.WriteString("Restart=always\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n")
			if err := os.WriteFile(unit, []byte(b.String()), 0o600); err != nil {
				log.Fatal(err)
			}
			if err := run("daemon-reload"); err != nil {
				log.Fatalf("systemctl daemon-reload: %v", err)
			}
		}
		if err := run("enable", "--now", name); err != nil {
			log.Fatalf("systemctl enable: %v", err)
		}
		fmt.Printf("service %s started instance=%s\n", name, instance)
	case "stop":
		if err := run("disable", "--now", name); err != nil {
			log.Fatalf("systemctl disable: %v", err)
		}
		fmt.Printf("service %s stopped\n", name)
	case "restart":
		if !fileExists(unit) {
			fmt.Fprintf(os.Stderr, "service %s is not installed\n\ninstall it with the command from the runtime instance page, then retry\n", name)
			os.Exit(2)
		}
		if err := run("restart", name); err != nil {
			log.Fatalf("systemctl restart: %v", err)
		}
		fmt.Printf("service %s restarted instance=%s\n", name, instance)
	case "status":
		_ = exec.Command("systemctl", "--user", "status", "--no-pager", name).Run()
		out, _ := exec.Command("systemctl", "--user", "is-active", name).Output()
		fmt.Printf("service %s %s\n", name, strings.TrimSpace(string(out)))
	case "uninstall":
		_ = run("disable", "--now", name)
		if err := os.Remove(unit); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
		_ = run("daemon-reload")
		fmt.Printf("service %s removed\n", name)
	default:
		fmt.Fprintf(os.Stderr, "awc service: unknown action %q\n", action)
		os.Exit(2)
	}
	return true
}

// waitForService polls the supervisor until the job is up, so a restart does
// not report the transient "spawn scheduled" as its result.
func waitForService(instance string, timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	for {
		state := serviceState(instance)
		if strings.HasPrefix(state, "running") || time.Now().After(deadline) {
			return state
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
