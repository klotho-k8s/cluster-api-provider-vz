/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package agent

import (
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
	pb "github.com/klotho-k8s/cluster-api-provider-vz/proto/vzagent/v1"
)

// Client implements vz.Client by calling a remote capvz-daemon over gRPC. It is
// what the controller uses to drive Virtualization.framework through the daemon.
// It satisfies vz.Client.
type Client struct {
	rpc  pb.VZAgentClient
	conn *grpc.ClientConn
}

var _ vz.Client = (*Client)(nil)

// NewClient wraps an existing gRPC connection. The caller owns dialing (see
// Dial) so the connection, TLS, and token credentials are configured in one
// place.
func NewClient(rpc pb.VZAgentClient) *Client {
	return &Client{rpc: rpc}
}

// Close closes the underlying connection when Client owns it (created via Dial).
func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

// fromStatus maps gRPC NotFound back to vz.ErrVMNotFound so callers that use
// errors.Is keep working across the transport.
func fromStatus(err error) error {
	if err == nil {
		return nil
	}
	if status.Code(err) == codes.NotFound {
		return vz.ErrVMNotFound
	}
	return err
}

func (c *Client) Exists(ctx context.Context, name string) (bool, error) {
	resp, err := c.rpc.Exists(ctx, &pb.ExistsRequest{Name: name})
	if err != nil {
		return false, fromStatus(err)
	}
	return resp.GetExists(), nil
}

func (c *Client) GetVM(ctx context.Context, name string) (*vz.VM, error) {
	resp, err := c.rpc.GetVM(ctx, &pb.GetVMRequest{Name: name})
	if err != nil {
		return nil, fromStatus(err)
	}
	return vmFromProto(resp.GetVm()), nil
}

func (c *Client) CreateVM(ctx context.Context, in vz.CreateVMInput) (*vz.VM, error) {
	resp, err := c.rpc.CreateVM(ctx, createInputToProto(in))
	if err != nil {
		return nil, fromStatus(err)
	}
	return vmFromProto(resp.GetVm()), nil
}

func (c *Client) StartVM(ctx context.Context, name string) error {
	_, err := c.rpc.StartVM(ctx, &pb.NameRequest{Name: name})
	return fromStatus(err)
}

func (c *Client) StopVM(ctx context.Context, name string, force bool) error {
	_, err := c.rpc.StopVM(ctx, &pb.StopVMRequest{Name: name, Force: force})
	return fromStatus(err)
}

func (c *Client) RemoveVM(ctx context.Context, name string) error {
	_, err := c.rpc.RemoveVM(ctx, &pb.NameRequest{Name: name})
	return fromStatus(err)
}

func (c *Client) AttachCloudInit(ctx context.Context, name string, userData []byte) error {
	_, err := c.rpc.AttachCloudInit(ctx, &pb.AttachCloudInitRequest{Name: name, UserData: userData})
	return fromStatus(err)
}

func (c *Client) GetIPAddresses(ctx context.Context, name string) ([]string, error) {
	resp, err := c.rpc.GetIPAddresses(ctx, &pb.NameRequest{Name: name})
	if err != nil {
		return nil, fromStatus(err)
	}
	return resp.GetIpAddresses(), nil
}

// Dial connects to a capvz-daemon at endpoint using the given dial options (TLS
// + token credentials; see TokenCredentials and ClientTLS) and returns a Client
// that owns and will Close the connection.
func Dial(endpoint string, opts ...grpc.DialOption) (*Client, error) {
	conn, err := grpc.NewClient(endpoint, opts...)
	if err != nil {
		return nil, fmt.Errorf("agent: dial %s: %w", endpoint, err)
	}
	return &Client{rpc: pb.NewVZAgentClient(conn), conn: conn}, nil
}
