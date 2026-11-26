/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

// Package agent provides the gRPC transport between the Cluster API vz
// controller and capvz-daemon. Server wraps a vz.Client (the launchd-backed
// implementation, on the macOS host) and exposes it over gRPC; Client implements
// vz.Client by calling a remote daemon, so the controller can drive
// Virtualization.framework without ever linking it.
package agent

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
	pb "github.com/klotho-k8s/cluster-api-provider-vz/proto/vzagent/v1"
)

// Server implements pb.VZAgentServer by delegating to a vz.Client. It runs
// inside capvz-daemon, where the client is the launchd-backed host backend.
type Server struct {
	pb.UnimplementedVZAgentServer
	client vz.Client
}

// NewServer returns a Server backed by the given vz client.
func NewServer(client vz.Client) *Server {
	return &Server{client: client}
}

// toStatus maps vz errors to gRPC status codes so the client can reconstruct
// them (ErrVMNotFound -> NotFound).
func toStatus(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, vz.ErrVMNotFound):
		return status.Error(codes.NotFound, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

func (s *Server) Exists(ctx context.Context, r *pb.ExistsRequest) (*pb.ExistsResponse, error) {
	ok, err := s.client.Exists(ctx, r.GetName())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.ExistsResponse{Exists: ok}, nil
}

func (s *Server) GetVM(ctx context.Context, r *pb.GetVMRequest) (*pb.VMResponse, error) {
	vm, err := s.client.GetVM(ctx, r.GetName())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.VMResponse{Vm: vmToProto(vm)}, nil
}

func (s *Server) CreateVM(ctx context.Context, r *pb.CreateVMRequest) (*pb.VMResponse, error) {
	vm, err := s.client.CreateVM(ctx, createInputFromProto(r))
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.VMResponse{Vm: vmToProto(vm)}, nil
}

func (s *Server) StartVM(ctx context.Context, r *pb.NameRequest) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.client.StartVM(ctx, r.GetName()))
}

func (s *Server) StopVM(ctx context.Context, r *pb.StopVMRequest) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.client.StopVM(ctx, r.GetName(), r.GetForce()))
}

func (s *Server) RemoveVM(ctx context.Context, r *pb.NameRequest) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.client.RemoveVM(ctx, r.GetName()))
}

func (s *Server) AttachCloudInit(ctx context.Context, r *pb.AttachCloudInitRequest) (*pb.Empty, error) {
	return &pb.Empty{}, toStatus(s.client.AttachCloudInit(ctx, r.GetName(), r.GetUserData()))
}

func (s *Server) GetIPAddresses(ctx context.Context, r *pb.NameRequest) (*pb.IPAddressesResponse, error) {
	ips, err := s.client.GetIPAddresses(ctx, r.GetName())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.IPAddressesResponse{IpAddresses: ips}, nil
}

// ListVMs is best-effort: it is not part of vz.Client, so it currently returns
// Unimplemented. It exists in the contract for discovery/debugging and can be
// backed once the client grows a List method.
func (s *Server) ListVMs(context.Context, *pb.Empty) (*pb.ListVMsResponse, error) {
	return nil, status.Error(codes.Unimplemented, "ListVMs is not implemented")
}
