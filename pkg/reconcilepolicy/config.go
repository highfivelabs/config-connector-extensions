// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package reconcilepolicy

import (
	"context"
	"fmt"
	"net/http"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"google.golang.org/api/option"
	htransport "google.golang.org/api/transport/http"
	"google.golang.org/grpc"
)

// Fenced is a copy of cfg whose Google clients all go through the fence:
// its HTTP client's transport is Transport, and UnaryInterceptor runs
// before any gRPC interceptor cfg had.
//
// With no HTTP client in cfg (production), it builds the one the client
// libraries would have: Application Default Credentials, or
// cfg.GCPTokenSource, with the cloud-platform scope. Config Connector's
// RESTClientOptions then sends cfg's quota project as a header, as it does
// for any HTTP client.
func Fenced(ctx context.Context, cfg *config.ControllerConfig) (*config.ControllerConfig, error) {
	out := *cfg
	base := cfg.HTTPClient
	if base == nil {
		opts := []option.ClientOption{option.WithScopes("https://www.googleapis.com/auth/cloud-platform")}
		if cfg.GCPTokenSource != nil {
			opts = append(opts, option.WithTokenSource(cfg.GCPTokenSource))
		}
		h, _, err := htransport.NewClient(ctx, opts...)
		if err != nil {
			return nil, fmt.Errorf("building the Google HTTP client: %w", err)
		}
		base = h
	}
	h := *base
	h.Transport = Transport(base.Transport)
	out.HTTPClient = &h
	out.GRPCUnaryClientInterceptor = UnaryInterceptor()
	if next := cfg.GRPCUnaryClientInterceptor; next != nil {
		fence := out.GRPCUnaryClientInterceptor
		out.GRPCUnaryClientInterceptor = func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			return fence(ctx, method, req, reply, cc, func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
				return next(ctx, method, req, reply, cc, invoker, opts...)
			}, opts...)
		}
	}
	return &out, nil
}

var _ http.RoundTripper = (*transport)(nil)
