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
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	pb "cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
)

type countingTransport struct{ n int }

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.n++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

func do(t *testing.T, rt http.RoundTripper, ctx context.Context, method, url, body string) error {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

func TestFenceOutsideObserveSendsEverything(t *testing.T) {
	inner := &countingTransport{}
	rt := Transport(inner)
	for _, m := range []string{"GET", "POST", "PATCH", "DELETE"} {
		if err := do(t, rt, context.Background(), m, "https://x.googleapis.com/v1/a", ""); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if inner.n != 4 {
		t.Fatalf("sent %d, want 4", inner.n)
	}
}

func TestFenceObserveSendsOnlyReads(t *testing.T) {
	inner := &countingTransport{}
	rt := Transport(inner)
	ctx, f := withFence(context.Background(), Observe)
	for _, u := range []string{
		"https://x.googleapis.com/v1/projects/p/secrets/s",
		"https://compute.googleapis.com/compute/v1/projects/p/global/operations/op",
	} {
		if err := do(t, rt, ctx, "GET", u, ""); err != nil {
			t.Fatalf("GET %s: %v", u, err)
		}
	}
	if err := do(t, rt, ctx, "POST", "https://x.googleapis.com/v1/projects/p/secrets/s:getIamPolicy", "{}"); err != nil {
		t.Fatalf("getIamPolicy: %v", err)
	}
	if inner.n != 3 {
		t.Fatalf("reads sent %d, want 3", inner.n)
	}
	cases := []struct{ method, url, body, field string }{
		{"PATCH", "https://x.googleapis.com/v1/projects/p/secrets/s?alt=json&updateMask=labels%2Cannotations", `{"labels":{}}`, "labels"},
		{"PATCH", "https://compute.googleapis.com/compute/v1/projects/p/regions/r/routers/x", `{"bgp":{},"name":"x"}`, "bgp"},
		{"POST", "https://x.googleapis.com/v1/projects/p/secrets?secretId=s", `{}`, ""},
		{"DELETE", "https://x.googleapis.com/v1/projects/p/secrets/s", "", ""},
		{"POST", "https://x.googleapis.com/v1/projects/p/secrets/s:setIamPolicy", `{"policy":{}}`, "policy"},
	}
	for _, c := range cases {
		err := do(t, rt, ctx, c.method, c.url, c.body)
		if !errors.Is(err, ErrFenced) {
			t.Errorf("%s %s: err %v, want ErrFenced", c.method, c.url, err)
		}
	}
	if inner.n != 3 {
		t.Fatalf("observe sent %d requests, want only the 3 reads", inner.n)
	}
	blocked := f.blocked()
	if len(blocked) != len(cases) {
		t.Fatalf("blocked %d, want %d: %v", len(blocked), len(cases), blocked)
	}
	for i, c := range cases {
		if c.field != "" && !strings.Contains(strings.Join(blocked[i].fields, ","), c.field) {
			t.Errorf("%s %s: fields %v, want %s", c.method, c.url, blocked[i].fields, c.field)
		}
	}
	if fs := f.fields(); !contains(fs, "labels") || !contains(fs, "annotations") || !contains(fs, "bgp") || contains(fs, "name") {
		t.Errorf("fields %v", fs)
	}
}

func TestFencePauseSendsNothing(t *testing.T) {
	inner := &countingTransport{}
	rt := Transport(inner)
	ctx, _ := withFence(context.Background(), Pause)
	if err := do(t, rt, ctx, "GET", "https://x.googleapis.com/v1/a", ""); !errors.Is(err, ErrFenced) {
		t.Fatalf("GET under pause: %v", err)
	}
	if inner.n != 0 {
		t.Fatalf("pause sent %d", inner.n)
	}
}

func TestFenceGRPC(t *testing.T) {
	ic := UnaryInterceptor()
	calls := 0
	invoker := func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
		calls++
		return nil
	}
	ctx, f := withFence(context.Background(), Observe)
	if err := ic(ctx, "/google.cloud.secretmanager.v1.SecretManagerService/GetSecret", &pb.GetSecretRequest{}, nil, nil, invoker); err != nil {
		t.Fatal(err)
	}
	if err := ic(ctx, "/google.cloud.secretmanager.v1.SecretManagerService/ListSecrets", &pb.ListSecretsRequest{}, nil, nil, invoker); err != nil {
		t.Fatal(err)
	}
	req := &pb.UpdateSecretRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"labels"}}}
	if err := ic(ctx, "/google.cloud.secretmanager.v1.SecretManagerService/UpdateSecret", req, nil, nil, invoker); !errors.Is(err, ErrFenced) {
		t.Fatalf("UpdateSecret: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls %d, want 2", calls)
	}
	if !contains(f.fields(), "labels") {
		t.Errorf("fields %v", f.fields())
	}
	// Outside a fence everything goes.
	if err := ic(context.Background(), "/google.cloud.secretmanager.v1.SecretManagerService/UpdateSecret", req, nil, nil, invoker); err != nil {
		t.Fatal(err)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestParse(t *testing.T) {
	cases := []struct {
		ann                  map[string]string
		policy, del, unknown string
	}{
		{nil, Manage, "", ""},
		{map[string]string{ReconcileAnnotation: "observe"}, Observe, "", ""},
		{map[string]string{ReconcileAnnotation: "pause", DeletionAnnotation: "abandon"}, Pause, Abandon, ""},
		{map[string]string{ReconcileAnnotation: "Observe"}, "", "", `krm.hfl.dev/reconcile-policy: "Observe"`},
		{map[string]string{DeletionAnnotation: "keep"}, Manage, "", `krm.hfl.dev/deletion-policy: "keep"`},
		{map[string]string{DeletionAnnotation: "delete", "cnrm.cloud.google.com/deletion-policy": "abandon"}, Manage, "", "disagree"},
		{map[string]string{"cnrm.cloud.google.com/deletion-policy": "abandon"}, Manage, Abandon, ""},
	}
	for _, c := range cases {
		p := parse(c.ann)
		if c.unknown != "" {
			if !strings.Contains(p.problem, c.unknown) {
				t.Errorf("%v: problem %q, want %q", c.ann, p.problem, c.unknown)
			}
			continue
		}
		if p.problem != "" || p.reconcile != c.policy || p.deletion != c.del {
			t.Errorf("%v: got %+v", c.ann, p)
		}
	}
}

func TestSlotAdoptionDriftMessage(t *testing.T) {
	calls := []string{"PATCH /v1/projects/p/locations/us-central1/reasoningEngines/1"}
	got := slotAdoptionDriftMessage("AIPlatformReasoningEngine", "blue", "green", []string{"labels"}, calls)
	for _, want := range []string{"hfl-dev-slot", `"blue"`, `"green"`, "differs from this slot", "no write was sent"} {
		if !strings.Contains(got, want) {
			t.Errorf("message %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "waits for zero drift") {
		t.Errorf("message %q used the generic adoption text", got)
	}
	unset := slotAdoptionDriftMessage("AIPlatformReasoningEngine", "", "green", []string{"description", "labels"}, calls)
	for _, want := range []string{"hfl-dev-slot is unset", `"green"`, "fields: description"} {
		if !strings.Contains(unset, want) {
			t.Errorf("unset message %q missing %q", unset, want)
		}
	}
}
