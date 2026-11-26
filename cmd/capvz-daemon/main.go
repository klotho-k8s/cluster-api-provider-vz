/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Command capvz-daemon is the host-side daemon for the Cluster API vz provider.
// It runs on the macOS/Apple-Silicon host (as a launchd LaunchAgent) and exposes
// the VM lifecycle over an authenticated, TLS gRPC API. The controller (a Linux
// pod) drives Virtualization.framework through this daemon.
//
// The daemon holds no VM objects of its own. Each VM is a launchd-supervised
// capvz-runner process; the daemon manages those services, keeps a small on-disk
// registry, and drives each runner over a Unix control socket. Bouncing the
// daemon never stops a VM: launchd keeps the runners alive, and the daemon
// re-adopts them on startup.
//
// The bearer token is read from VZ_DAEMON_TOKEN (or --token-file) and must match
// the token the controller presents (shared as a Kubernetes Secret).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// version is stamped at build time via -ldflags.
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	if err := dispatch(os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "capvz-daemon:", err)
		os.Exit(1)
	}
}

func dispatch(cmd string, args []string) error {
	switch cmd {
	case "run":
		return runForeground(runFlags(args))
	case "version", "--version", "-v":
		fmt.Println("capvz-daemon", version)
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `capvz-daemon - host-side gRPC daemon for the Cluster API vz provider

Commands:
  run         Run the daemon in the foreground (launchd runs it this way too).
  version     Print the version.

Flags (run):
  --listen          host:port to bind (default port 7443; empty host picks a non-loopback IP).
  --data-dir        directory for the cert/key, registry and per-VM files (default alongside the exe).
  --run-dir         short directory for per-VM control sockets (default `+defaultRunDir+`).
  --runner-bin      path to the capvz-runner binary (default: capvz-runner next to this exe).
  --tls-cert        TLS certificate file (optional; self-signed if unset).
  --tls-key         TLS key file (optional; self-signed if unset).
  --tls-hosts       extra DNS name/IP for the self-signed cert SANs (repeatable).
  --token-file      file holding the bearer token (used when VZ_DAEMON_TOKEN is unset).

Environment:
  VZ_DAEMON_TOKEN   bearer token required on every RPC (share with the controller).
`)
}

// defaultDataDir is the directory next to the executable where cert/key, the
// registry and per-VM files live by default.
func defaultDataDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "data"
	}
	return filepath.Join(filepath.Dir(exe), "data")
}

// defaultRunnerBin is capvz-runner next to this executable.
func defaultRunnerBin() string {
	exe, err := os.Executable()
	if err != nil {
		return "capvz-runner"
	}
	return filepath.Join(filepath.Dir(exe), "capvz-runner")
}

// stringSlice is a repeatable string flag (e.g. --tls-hosts a --tls-hosts b).
type stringSlice []string

func (s *stringSlice) String() string { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// runFlags parses the run flags.
func runFlags(args []string) serveConfig {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cfg := serveConfig{token: os.Getenv(tokenEnv)}
	var tlsHosts stringSlice
	fs.StringVar(&cfg.listen, "listen", os.Getenv("VZ_DAEMON_LISTEN"), "host:port to bind (empty host picks a non-loopback IP)")
	fs.StringVar(&cfg.dataDir, "data-dir", defaultDataDir(), "directory for the cert/key, registry and per-VM files")
	fs.StringVar(&cfg.runDir, "run-dir", defaultRunDir, "short directory for per-VM control sockets")
	fs.StringVar(&cfg.runnerBin, "runner-bin", defaultRunnerBin(), "path to the capvz-runner binary")
	fs.StringVar(&cfg.certFile, "tls-cert", "", "TLS certificate file")
	fs.StringVar(&cfg.keyFile, "tls-key", "", "TLS key file")
	fs.StringVar(&cfg.tokenFile, "token-file", os.Getenv("VZ_DAEMON_TOKEN_FILE"), "file holding the bearer token (used when VZ_DAEMON_TOKEN is unset)")
	fs.Var(&tlsHosts, "tls-hosts", "extra DNS name or IP to add to the self-signed cert SANs (repeatable)")
	_ = fs.Parse(args)
	cfg.tlsHosts = tlsHosts
	return cfg
}

// runForeground runs the daemon until an interrupt signal.
func runForeground(cfg serveConfig) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, cfg, func(f string, a ...any) { fmt.Printf(f+"\n", a...) })
}
