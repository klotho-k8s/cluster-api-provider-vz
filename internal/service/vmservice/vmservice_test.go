/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package vmservice

import (
	"context"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"

	infrav1 "github.com/klotho-k8s/cluster-api-provider-vz/api/v1alpha1"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
	vzfake "github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz/fake"
)

func newScope(client vz.Client) *Scope {
	return &Scope{
		Client:    client,
		Cluster:   &clusterv1.Cluster{ObjectMeta: metav1.ObjectMeta{Name: "c1"}},
		VZCluster: &infrav1.VZCluster{Spec: infrav1.VZClusterSpec{Host: "mac1"}},
		Machine:   &clusterv1.Machine{ObjectMeta: metav1.ObjectMeta{Name: "node0"}},
		VZMachine: &infrav1.VZMachine{
			ObjectMeta: metav1.ObjectMeta{Name: "node0"},
			Spec:       infrav1.VZMachineSpec{Image: "/images/ubuntu-arm64.img", CPUCount: 2, MemoryMiB: 2048},
		},
		BootstrapData: []byte("#cloud-config\n"),
		Logger:        logr.Discard(),
	}
}

func TestReconcileVM_CreatesWhenAbsent(t *testing.T) {
	client := vzfake.New()
	s := newScope(client)

	vm, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 1, client.CreateCalls, "should have created a VM")
	require.Equal(t, 1, client.StartCalls, "should have started the VM")
	require.Equal(t, 1, client.AttachCloudInitCfg, "should have attached cloud-init")
	require.Equal(t, []byte("#cloud-config\n"), client.LastUserData)
	require.NotNil(t, s.VZMachine.Status.Adopted)
	require.False(t, *s.VZMachine.Status.Adopted, "freshly created VM is not adopted")
	require.Equal(t, "vz://mac1/"+vm.ID, s.VZMachine.Spec.ProviderID)
}

func TestReconcileVM_AdoptsExisting(t *testing.T) {
	client := vzfake.New()
	client.VMs["node0"] = &vz.VM{Name: "node0", ID: "abc-123", State: vz.StateRunning}
	client.Addresses["node0"] = []string{"192.168.64.5"}
	s := newScope(client)

	_, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 0, client.CreateCalls, "existing VM must be adopted, not re-created")
	require.Equal(t, 0, client.AttachCloudInitCfg, "adopted VM must not be re-provisioned")
	require.NotNil(t, s.VZMachine.Status.Adopted)
	require.True(t, *s.VZMachine.Status.Adopted)
	require.Equal(t, "vz://mac1/abc-123", s.VZMachine.Spec.ProviderID)
	require.Equal(t, infrav1.VirtualMachineStateReady, s.VZMachine.Status.VMState)
}

func TestReconcileVM_UsesVMNameOverride(t *testing.T) {
	client := vzfake.New()
	client.VMs["pinned"] = &vz.VM{Name: "pinned", ID: "id9", State: vz.StateRunning}
	s := newScope(client)
	s.VZMachine.Spec.VMName = "pinned"

	_, err := ReconcileVM(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, 0, client.CreateCalls)
	require.True(t, *s.VZMachine.Status.Adopted)
}

func TestDeleteVM_StopsThenRemoves(t *testing.T) {
	client := vzfake.New()
	client.VMs["node0"] = &vz.VM{Name: "node0", ID: "id", State: vz.StateRunning}
	s := newScope(client)

	// Running -> stop, not done.
	done, err := DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.False(t, done)
	require.Equal(t, 1, client.StopCalls)

	// Stopped -> remove, not done.
	done, err = DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.False(t, done)
	require.Equal(t, 1, client.RemoveCalls)

	// Absent -> done.
	done, err = DeleteVM(context.Background(), s)
	require.NoError(t, err)
	require.True(t, done)
}
