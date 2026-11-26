/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/grpc"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/agent"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/registry"
	pb "github.com/klotho-k8s/cluster-api-provider-vz/proto/vzagent/v1"
)

// tokenEnv is the environment variable the daemon reads its bearer token from.
// The same token is shared with the controller (as a Kubernetes Secret).
const tokenEnv = "VZ_DAEMON_TOKEN"

// defaultPort is the daemon's default TLS gRPC port.
const defaultPort = "7443"

// defaultRunDir is a short directory for per-VM control sockets. macOS limits
// AF_UNIX paths (sun_path) to ~104 bytes, so sockets must not live deep under a
// long data dir.
const defaultRunDir = "/tmp/capvz"

// serveConfig is the resolved runtime configuration of the daemon server.
type serveConfig struct {
	listen    string   // host:port to bind; empty host => a non-loopback IP is chosen and logged
	token     string   // bearer token (from env); if empty, tokenFile is read
	tokenFile string   // file holding the bearer token
	certFile  string   // TLS cert; empty => self-signed into dataDir
	keyFile   string   // TLS key; empty => self-signed into dataDir
	dataDir   string   // where cert/key, the registry and per-VM files live
	runDir    string   // short dir for control sockets
	runnerBin string   // path to the capvz-runner binary
	tlsHosts  []string // extra SANs to add to the self-signed cert
	sans      []string // resolved SAN list (set by resolve)
}

// registryDir is where the daemon keeps its on-disk VM registry.
func (c serveConfig) registryDir() string { return filepath.Join(c.dataDir, "registry") }

// bearerToken returns the configured token, reading tokenFile when no token came
// from the environment.
func (c serveConfig) bearerToken() (string, error) {
	if c.token != "" {
		return c.token, nil
	}
	if c.tokenFile != "" {
		b, err := os.ReadFile(c.tokenFile)
		if err != nil {
			return "", fmt.Errorf("daemon: read token file: %w", err)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return "", nil
}

// resolve fixes the concrete bind address and the TLS SAN list, logging the
// chosen bind. When no listen host is given it picks the first non-loopback IPv4
// so the daemon does not silently listen on every interface.
func (c *serveConfig) resolve(logf func(string, ...any)) {
	host, port, err := net.SplitHostPort(c.listen)
	if err != nil {
		host, port = c.listen, ""
	}
	if port == "" {
		port = defaultPort
	}

	sans := append([]string{"localhost", "127.0.0.1"}, c.tlsHosts...)
	if hn, herr := os.Hostname(); herr == nil && hn != "" {
		sans = append(sans, hn)
	}

	switch host {
	case "":
		if ip := firstNonLoopbackIPv4(); ip != "" {
			host = ip
			logf("no --listen host given; binding to %s:%s (pass --listen to override)", host, port)
		} else {
			host = "0.0.0.0"
			logf("no --listen host given and no non-loopback address found; binding to all interfaces on port %s", port)
		}
		sans = append(sans, nonLoopbackIPv4s()...)
	case "0.0.0.0", "::":
		logf("WARNING: binding to all interfaces (%s); the daemon controls VMs, prefer --listen <host-ip>:%s", c.listen, port)
		sans = append(sans, nonLoopbackIPv4s()...)
	default:
		sans = append(sans, host)
	}

	c.listen = net.JoinHostPort(host, port)
	c.sans = dedupeStrings(sans)
}

// resolveTLS returns the cert and key paths to serve with, generating a
// self-signed pair (covering c.sans) into dataDir on first run when none were
// provided. resolve must have run first.
func (c serveConfig) resolveTLS() (certFile, keyFile string, err error) {
	if c.certFile != "" && c.keyFile != "" {
		return c.certFile, c.keyFile, nil
	}
	cert := filepath.Join(c.dataDir, "daemon.crt")
	key := filepath.Join(c.dataDir, "daemon.key")
	if fileExists(cert) && fileExists(key) {
		return cert, key, nil
	}
	if err := os.MkdirAll(c.dataDir, 0o700); err != nil {
		return "", "", fmt.Errorf("daemon: data dir: %w", err)
	}
	hosts := c.sans
	if len(hosts) == 0 {
		hosts = []string{"localhost", "127.0.0.1"}
	}
	certPEM, keyPEM, err := agent.GenerateSelfSigned(hosts, 10*365*24*time.Hour)
	if err != nil {
		return "", "", err
	}
	if err := agent.WriteKeyPair(cert, key, certPEM, keyPEM); err != nil {
		return "", "", err
	}
	return cert, key, nil
}

// firstNonLoopbackIPv4 returns the first non-loopback IPv4 address, or "".
func firstNonLoopbackIPv4() string {
	if ips := nonLoopbackIPv4s(); len(ips) > 0 {
		return ips[0]
	}
	return ""
}

// nonLoopbackIPv4s returns the host's non-loopback IPv4 addresses.
func nonLoopbackIPv4s() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			out = append(out, v4.String())
		}
	}
	return out
}

// dedupeStrings returns xs with duplicates and empties removed, order preserved.
func dedupeStrings(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// buildServer wires the gRPC server: TLS, the token interceptor, and the
// launchd-backed vz service. It opens the registry and runs a reconcile pass so
// live runners are re-adopted after a daemon restart. resolve must have run on
// cfg first.
func buildServer(ctx context.Context, cfg serveConfig, logf func(string, ...any)) (*grpc.Server, error) {
	token, err := cfg.bearerToken()
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, errors.New("daemon: a bearer token is required (set " + tokenEnv + " or --token-file)")
	}
	certFile, keyFile, err := cfg.resolveTLS()
	if err != nil {
		return nil, err
	}
	tlsOpt, err := agent.ServerTLS(certFile, keyFile)
	if err != nil {
		return nil, err
	}

	store, err := registry.Open(cfg.registryDir())
	if err != nil {
		return nil, err
	}
	backend, err := newHostBackend(store, cfg.dataDir, cfg.runDir, cfg.runnerBin, logf)
	if err != nil {
		return nil, err
	}
	// Re-adopt any live runners and re-bootstrap desired-running VMs whose runner
	// is gone. Never stops a running VM.
	backend.reconcile(ctx)

	srv := grpc.NewServer(tlsOpt, grpc.UnaryInterceptor(agent.TokenAuthInterceptor(token)))
	pb.RegisterVZAgentServer(srv, agent.NewServer(backend))
	return srv, nil
}

// serve runs the daemon until ctx is cancelled (or the listener fails).
func serve(ctx context.Context, cfg serveConfig, logf func(string, ...any)) error {
	cfg.resolve(logf)
	srv, err := buildServer(ctx, cfg, logf)
	if err != nil {
		return err
	}
	lis, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return fmt.Errorf("daemon: listen %s: %w", cfg.listen, err)
	}
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	logf("capvz-daemon serving on %s (TLS, token auth)", cfg.listen)
	if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("daemon: serve: %w", err)
	}
	return nil
}
