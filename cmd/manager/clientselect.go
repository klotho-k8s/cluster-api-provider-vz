/*
Copyright 2026 Luther Monson.

Licensed under the MIT License. See LICENSE in the project root for details.
*/

package main

import (
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/agent"
	"github.com/klotho-k8s/cluster-api-provider-vz/pkg/vz"
)

// newVZClient dials capvz-daemon over gRPC and returns a vz.Client. Unlike the
// Hyper-V provider there is no local fallback: the controller runs on Linux and
// cannot link Virtualization.framework, so a daemon endpoint is required. TLS
// trusts caFile (system roots if empty); token is the bearer token shared with
// the daemon. insecureTLS disables transport security for local development only.
func newVZClient(endpoint, caFile, token string, insecureTLS bool) (vz.Client, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("a capvz-daemon endpoint is required; set --vz-daemon-endpoint or VZ_DAEMON_ENDPOINT")
	}
	if token == "" {
		return nil, fmt.Errorf("a daemon endpoint (%s) is set but no token was provided; set VZ_DAEMON_TOKEN", endpoint)
	}
	var transport grpc.DialOption
	if insecureTLS {
		transport = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		var err error
		if transport, err = agent.ClientTLS(caFile, ""); err != nil {
			return nil, err
		}
	}
	return agent.Dial(endpoint, transport, agent.TokenCredentials(token, !insecureTLS))
}
