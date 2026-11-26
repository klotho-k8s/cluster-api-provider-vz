/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package agent

import (
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
	pb "github.com/klotho-k8s/cluster-api-provider-vz/proto/vzagent/v1"
)

// vmToProto converts a vz.VM to its protobuf form.
func vmToProto(v *vz.VM) *pb.VM {
	if v == nil {
		return nil
	}
	return &pb.VM{
		Name:        v.Name,
		Id:          v.ID,
		State:       v.State,
		CpuCount:    int32(v.CPUCount),
		MemoryBytes: v.MemoryBytes,
		DiskImage:   v.DiskImage,
		Notes:       v.Notes,
	}
}

// vmFromProto converts a protobuf VM to vz.VM.
func vmFromProto(v *pb.VM) *vz.VM {
	if v == nil {
		return nil
	}
	return &vz.VM{
		Name:        v.GetName(),
		ID:          v.GetId(),
		State:       v.GetState(),
		CPUCount:    int(v.GetCpuCount()),
		MemoryBytes: v.GetMemoryBytes(),
		DiskImage:   v.GetDiskImage(),
		Notes:       v.GetNotes(),
	}
}

// createInputToProto converts a vz.CreateVMInput to a CreateVMRequest.
func createInputToProto(in vz.CreateVMInput) *pb.CreateVMRequest {
	return &pb.CreateVMRequest{
		Name:        in.Name,
		MemoryBytes: in.MemoryBytes,
		CpuCount:    int32(in.CPUCount),
		DiskImage:   in.DiskImage,
		Notes:       in.Notes,
	}
}

// createInputFromProto converts a CreateVMRequest to vz.CreateVMInput.
func createInputFromProto(r *pb.CreateVMRequest) vz.CreateVMInput {
	return vz.CreateVMInput{
		Name:        r.GetName(),
		MemoryBytes: r.GetMemoryBytes(),
		CPUCount:    int(r.GetCpuCount()),
		DiskImage:   r.GetDiskImage(),
		Notes:       r.GetNotes(),
	}
}
