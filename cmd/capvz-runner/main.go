/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Command capvz-runner hosts exactly one Virtualization.framework VM. launchd
// starts one runner per VM (labeled io.klotho.capvz.<vmid>); capvz-daemon fills
// in the arguments from its registry. The runner holds the single VZVirtualMachine
// with its own run loop — vz objects are run-loop/main-thread affine, so one run
// loop per process is the whole point of this split — boots a Linux guest from a
// disk image plus a NoCloud cloud-init seed, and exposes a Unix control socket
// back to the daemon (status and stop). It exits when its VM stops.
//
// Identity (vmid/cluster/machine) is carried in the arguments and the daemon's
// registry, which gives adopt-by-name recovery for a lost status write, the same
// resilience the Proxmox and Hyper-V providers have.
//
// The VM lifecycle itself (the cgo into Virtualization.framework via
// github.com/Code-Hex/vz/v3) only compiles on macOS; see run_darwin.go. On other
// platforms run_other.go provides a stub so the controller side still builds.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// runnerConfig is the fully-resolved spec for the one VM this process runs.
type runnerConfig struct {
	VMID          string
	Name          string
	Cluster       string
	Machine       string
	DiskImage     string // per-VM boot disk (raw arm64 cloud image copy)
	SeedImage     string // NoCloud cloud-init seed image (optional)
	EFIStore      string // EFI variable store path (created if absent)
	CPUCount      int
	MemoryBytes   int64
	MAC           string // locally-administered MAC (stable DHCP lease / IP)
	ControlSocket string // Unix socket the daemon connects to
}

func main() {
	cfg, err := parseFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "capvz-runner:", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runVM(ctx, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "capvz-runner:", err)
		os.Exit(1)
	}
}

// parseFlags resolves the runner configuration from command-line arguments.
func parseFlags(args []string) (runnerConfig, error) {
	fs := flag.NewFlagSet("capvz-runner", flag.ContinueOnError)
	var cfg runnerConfig
	fs.StringVar(&cfg.VMID, "vmid", "", "VM UUID assigned by the daemon")
	fs.StringVar(&cfg.Name, "name", "", "VM name")
	fs.StringVar(&cfg.Cluster, "cluster", "", "owning Cluster API cluster name")
	fs.StringVar(&cfg.Machine, "machine", "", "owning Cluster API machine name")
	fs.StringVar(&cfg.DiskImage, "disk", "", "path to the VM boot disk image")
	fs.StringVar(&cfg.SeedImage, "seed", "", "path to the NoCloud cloud-init seed image")
	fs.StringVar(&cfg.EFIStore, "efi-store", "", "path to the EFI variable store (created if absent)")
	fs.IntVar(&cfg.CPUCount, "cpus", 2, "number of virtual CPUs")
	fs.Int64Var(&cfg.MemoryBytes, "memory-bytes", 2*1024*1024*1024, "memory in bytes")
	fs.StringVar(&cfg.MAC, "mac", "", "network MAC address (locally administered)")
	fs.StringVar(&cfg.ControlSocket, "control-socket", "", "Unix control socket path the daemon connects to")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if cfg.VMID == "" || cfg.DiskImage == "" || cfg.ControlSocket == "" {
		return cfg, fmt.Errorf("--vmid, --disk and --control-socket are required")
	}
	return cfg, nil
}
