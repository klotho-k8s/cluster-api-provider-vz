/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package registry is capvz-daemon's small on-disk record of the VMs it manages.
// The daemon itself holds no VM objects: every VM is a launchd-supervised
// capvz-runner process, and this registry is how the daemon remembers which VMs
// exist, their specs, and where each runner's control socket and launchd service
// live. It is a directory of one JSON file per VM, so the daemon can re-adopt
// live runners on startup by scanning it (see the daemon's reconcile step).
package registry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Entry is the daemon's record of one VM.
type Entry struct {
	// VMID is the UUID the daemon assigned; it is the stable identity in the
	// providerID (vz://<host>/<vmid>).
	VMID string `json:"vmid"`
	// Name is the VM name (the controller's lookup key).
	Name string `json:"name"`
	// Cluster and Machine are the owning Cluster API identities, carried so a
	// runner can be re-adopted by name after the daemon restarts.
	Cluster string `json:"cluster,omitempty"`
	Machine string `json:"machine,omitempty"`

	// BaseImage is the path to the base cloud image the controller named.
	BaseImage string `json:"baseImage"`
	// DiskImage is the per-VM working boot disk (a copy of BaseImage).
	DiskImage string `json:"diskImage"`
	// SeedImage is the NoCloud cloud-init seed image (set by AttachCloudInit).
	SeedImage string `json:"seedImage,omitempty"`
	// EFIStore is the per-VM EFI variable store path.
	EFIStore string `json:"efiStore"`
	// LogPath is where the runner writes the guest serial console.
	LogPath string `json:"logPath"`

	// CPUCount and MemoryBytes are the VM sizing.
	CPUCount    int   `json:"cpuCount"`
	MemoryBytes int64 `json:"memoryBytes"`
	// MAC is the stable locally-administered MAC; a stable MAC gives a stable
	// DHCP lease, which is how the runner discovers the guest IP.
	MAC string `json:"mac"`

	// ControlSocket is the runner's Unix control socket path.
	ControlSocket string `json:"controlSocket"`
	// PlistPath is the generated launchd plist for this VM's runner.
	PlistPath string `json:"plistPath"`
	// Label is the launchd service label (io.klotho.capvz.<vmid>).
	Label string `json:"label"`

	// Notes is the ownership marker from the controller.
	Notes string `json:"notes,omitempty"`
	// DesiredRunning records whether the VM should be booted; the authoritative
	// live state always comes from the runner (via control) or launchd.
	DesiredRunning bool `json:"desiredRunning"`
}

// Store is a directory-backed set of Entry records, one JSON file per VM.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open returns a Store rooted at dir, creating it if necessary.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("registry: create %s: %w", dir, err)
	}
	return &Store{dir: dir}, nil
}

// fileName maps a VM name to a safe JSON filename.
func fileName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String() + ".json"
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, fileName(name)) }

// Put writes (or overwrites) an entry.
func (s *Store) Put(e *Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return fmt.Errorf("registry: marshal %q: %w", e.Name, err)
	}
	tmp := s.path(e.Name) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("registry: write %q: %w", e.Name, err)
	}
	if err := os.Rename(tmp, s.path(e.Name)); err != nil {
		return fmt.Errorf("registry: commit %q: %w", e.Name, err)
	}
	return nil
}

// Get returns the entry for name, or (nil, nil) when absent.
func (s *Store) Get(name string) (*Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked(s.path(name))
}

func (s *Store) readLocked(p string) (*Entry, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("registry: read %s: %w", p, err)
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, fmt.Errorf("registry: parse %s: %w", p, err)
	}
	return &e, nil
}

// List returns all entries, sorted by name.
func (s *Store) List() ([]*Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	matches, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("registry: list: %w", err)
	}
	var out []*Entry
	for _, m := range matches {
		e, err := s.readLocked(m)
		if err != nil {
			return nil, err
		}
		if e != nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Delete removes the entry for name. A missing entry is not an error.
func (s *Store) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path(name)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("registry: delete %q: %w", name, err)
	}
	return nil
}
