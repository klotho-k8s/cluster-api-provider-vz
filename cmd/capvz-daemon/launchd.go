/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"text/template"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/registry"
)

// runnerPlistTemplate is the per-VM launchd service the daemon writes and
// bootstraps. launchd owns the runner process: bouncing the daemon never stops a
// VM, and launchd relaunches a crashed runner. KeepAlive is intentionally
// SuccessfulExit=false so a clean guest shutdown (runner exits 0) does NOT get
// relaunched, while a crash does.
const runnerPlistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>{{ .Label }}</string>
  <key>ProgramArguments</key>
  <array>
    <string>{{ .RunnerBin }}</string>
    <string>--vmid={{ .VMID }}</string>
    <string>--name={{ .Name }}</string>
    <string>--cluster={{ .Cluster }}</string>
    <string>--machine={{ .Machine }}</string>
    <string>--disk={{ .DiskImage }}</string>
    <string>--seed={{ .SeedImage }}</string>
    <string>--efi-store={{ .EFIStore }}</string>
    <string>--cpus={{ .CPUCount }}</string>
    <string>--memory-bytes={{ .MemoryBytes }}</string>
    <string>--mac={{ .MAC }}</string>
    <string>--control-socket={{ .ControlSocket }}</string>
  </array>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>StandardOutPath</key>
  <string>{{ .LogPath }}</string>
  <key>StandardErrorPath</key>
  <string>{{ .LogPath }}</string>
  <key>ProcessType</key>
  <string>Interactive</string>
</dict>
</plist>
`

var runnerPlist = template.Must(template.New("runner").Parse(runnerPlistTemplate))

// plistData is the template context for a runner plist.
type plistData struct {
	*registry.Entry
	RunnerBin string
}

// writeRunnerPlist renders the per-VM launchd plist for e to e.PlistPath.
func writeRunnerPlist(e *registry.Entry, runnerBin string) error {
	var buf bytes.Buffer
	if err := runnerPlist.Execute(&buf, plistData{Entry: e, RunnerBin: runnerBin}); err != nil {
		return fmt.Errorf("launchd: render plist: %w", err)
	}
	if err := os.WriteFile(e.PlistPath, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("launchd: write plist %s: %w", e.PlistPath, err)
	}
	return nil
}

// guiDomain is the launchd per-user GUI domain target (gui/<uid>). The daemon
// runs as the logged-in user (via its own LaunchAgent), so its VMs live in that
// user's GUI domain.
func guiDomain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}

// bootstrapService loads and starts e's runner service in the user GUI domain.
// It is idempotent enough for reconcile: an already-bootstrapped label returns a
// non-nil error that the caller treats as "already loaded".
func bootstrapService(ctx context.Context, e *registry.Entry) error {
	out, err := runLaunchctl(ctx, "bootstrap", guiDomain(), e.PlistPath)
	if err != nil {
		return fmt.Errorf("launchd: bootstrap %s: %w: %s", e.Label, err, out)
	}
	return nil
}

// bootoutService stops and unloads e's runner service. A service that is not
// loaded is treated as success.
func bootoutService(ctx context.Context, e *registry.Entry) error {
	target := guiDomain() + "/" + e.Label
	out, err := runLaunchctl(ctx, "bootout", target)
	if err != nil {
		// bootout on an absent service returns an error; treat "no such process"
		// as already gone.
		if bytes.Contains([]byte(out), []byte("No such process")) || bytes.Contains([]byte(out), []byte("Could not find")) {
			return nil
		}
		return fmt.Errorf("launchd: bootout %s: %w: %s", e.Label, err, out)
	}
	return nil
}

// serviceLoaded reports whether e's runner label is currently known to launchd.
func serviceLoaded(ctx context.Context, e *registry.Entry) bool {
	target := guiDomain() + "/" + e.Label
	_, err := runLaunchctl(ctx, "print", target)
	return err == nil
}

// runLaunchctl runs launchctl with args and returns combined output.
func runLaunchctl(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "launchctl", args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
