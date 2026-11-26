/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package agent

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
	vzfake "github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz/fake"
	pb "github.com/klotho-k8s/cluster-api-provider-vz/proto/vzagent/v1"
)

const testToken = "s3cr3t-token"

// startTestServer wires Server(fake) behind the token interceptor on an
// in-memory bufconn and returns a connected Client plus a cleanup.
func startTestServer(t *testing.T, backend vz.Client) (*Client, func()) {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer(grpc.UnaryInterceptor(TokenAuthInterceptor(testToken)))
	pb.RegisterVZAgentServer(srv, NewServer(backend))
	go func() { _ = srv.Serve(lis) }()

	dialer := grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() })
	conn, err := grpc.NewClient("passthrough:///bufnet",
		dialer,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		TokenCredentials(testToken, false),
	)
	require.NoError(t, err)

	client := NewClient(pb.NewVZAgentClient(conn))
	return client, func() {
		_ = conn.Close()
		srv.Stop()
	}
}

func TestRoundTrip_CreateGetDelete(t *testing.T) {
	backend := vzfake.New()
	client, cleanup := startTestServer(t, backend)
	defer cleanup()
	ctx := context.Background()

	vm, err := client.CreateVM(ctx, vz.CreateVMInput{Name: "node0", CPUCount: 2, MemoryBytes: 1 << 31, DiskImage: "/img.raw", Notes: "owned"})
	require.NoError(t, err)
	require.Equal(t, "node0", vm.Name)
	require.NotEmpty(t, vm.ID)

	got, err := client.GetVM(ctx, "node0")
	require.NoError(t, err)
	require.Equal(t, "node0", got.Name)
	require.Equal(t, 2, got.CPUCount)
	require.Equal(t, int64(1<<31), got.MemoryBytes)

	require.NoError(t, client.AttachCloudInit(ctx, "node0", []byte("#cloud-config")))
	require.Equal(t, []byte("#cloud-config"), backend.LastUserData)

	require.NoError(t, client.RemoveVM(ctx, "node0"))
	_, err = client.GetVM(ctx, "node0")
	require.ErrorIs(t, err, vz.ErrVMNotFound, "NotFound must survive the gRPC transport")
}

func TestAuth_RejectsBadToken(t *testing.T) {
	backend := vzfake.New()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer(grpc.UnaryInterceptor(TokenAuthInterceptor(testToken)))
	pb.RegisterVZAgentServer(srv, NewServer(backend))
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	dialer := grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() })
	conn, err := grpc.NewClient("passthrough:///bufnet",
		dialer,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		TokenCredentials("wrong-token", false),
	)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()

	_, err = NewClient(pb.NewVZAgentClient(conn)).Exists(context.Background(), "x")
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}
