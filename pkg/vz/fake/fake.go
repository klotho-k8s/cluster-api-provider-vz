/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package fake provides an in-memory implementation of vz.Client for tests. It
// needs no macOS host, launchd, or Virtualization.framework.
package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
)

// Client is an in-memory vz.Client. It records the VMs it knows about and the
// addresses to report for them, and it counts the operations invoked so tests
// can assert on provider behavior (for example that an existing VM was adopted
// rather than re-created).
type Client struct {
	mu sync.Mutex

	// VMs is the set of known VMs keyed by name. Pre-populate it to simulate a
	// VM that an external tool created out of band (the adoption case).
	VMs map[string]*vz.VM
	// Addresses to report from GetIPAddresses, keyed by VM name.
	Addresses map[string][]string

	// Error injection: when set, the matching method returns this error.
	CreateErr error
	GetErr    error

	// Call counters for assertions.
	CreateCalls        int
	StartCalls         int
	StopCalls          int
	RemoveCalls        int
	AttachCloudInitCfg int
	// LastUserData records the cloud-init user-data from the most recent
	// AttachCloudInit call so tests can assert the bootstrap bytes crossed.
	LastUserData []byte
}

// New returns an empty fake client.
func New() *Client {
	return &Client{
		VMs:       map[string]*vz.VM{},
		Addresses: map[string][]string{},
	}
}

var _ vz.Client = (*Client)(nil)

// Exists reports whether a VM is known.
func (c *Client) Exists(_ context.Context, name string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.VMs[name]
	return ok, nil
}

// GetVM returns a copy of the named VM or vz.ErrVMNotFound.
func (c *Client) GetVM(_ context.Context, name string) (*vz.VM, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.GetErr != nil {
		return nil, c.GetErr
	}
	vm, ok := c.VMs[name]
	if !ok {
		return nil, vz.ErrVMNotFound
	}
	cp := *vm
	return &cp, nil
}

// CreateVM records a new VM in the Stopped state.
func (c *Client) CreateVM(_ context.Context, in vz.CreateVMInput) (*vz.VM, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.CreateErr != nil {
		return nil, c.CreateErr
	}
	if _, ok := c.VMs[in.Name]; ok {
		return nil, fmt.Errorf("fake: VM %q already exists", in.Name)
	}
	c.CreateCalls++
	vm := &vz.VM{
		Name:        in.Name,
		ID:          uuid.NewString(),
		State:       vz.StateStopped,
		Notes:       in.Notes,
		CPUCount:    in.CPUCount,
		MemoryBytes: in.MemoryBytes,
		DiskImage:   in.DiskImage,
	}
	c.VMs[in.Name] = vm
	cp := *vm
	return &cp, nil
}

// StartVM moves the VM to Running.
func (c *Client) StartVM(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	vm, ok := c.VMs[name]
	if !ok {
		return vz.ErrVMNotFound
	}
	c.StartCalls++
	vm.State = vz.StateRunning
	return nil
}

// StopVM moves the VM to Stopped.
func (c *Client) StopVM(_ context.Context, name string, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	vm, ok := c.VMs[name]
	if !ok {
		return vz.ErrVMNotFound
	}
	c.StopCalls++
	vm.State = vz.StateStopped
	return nil
}

// RemoveVM forgets the VM.
func (c *Client) RemoveVM(_ context.Context, name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.VMs[name]; !ok {
		return vz.ErrVMNotFound
	}
	c.RemoveCalls++
	delete(c.VMs, name)
	delete(c.Addresses, name)
	return nil
}

// AttachCloudInit records that cloud-init data was attached.
func (c *Client) AttachCloudInit(_ context.Context, name string, userData []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.VMs[name]; !ok {
		return vz.ErrVMNotFound
	}
	c.AttachCloudInitCfg++
	c.LastUserData = userData
	return nil
}

// GetIPAddresses returns the configured addresses for the VM.
func (c *Client) GetIPAddresses(_ context.Context, name string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Addresses[name], nil
}
