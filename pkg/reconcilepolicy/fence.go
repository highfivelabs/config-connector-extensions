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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// ErrFenced is the error a fenced request gets instead of an answer: the
// request was never sent.
var ErrFenced = errors.New("not sent: the object's krm.hfl.dev/reconcile-policy allows no such call")

type fenceKey struct{}

// fence is one reconcile's limit on what reaches the cloud, carried in the
// context every Google client passes to its transport.
type fence struct {
	mode string // Observe: reads only; anything else: nothing.
	mu   sync.Mutex
	held []call
	diff []string // fields the adapter's own diff reported (structuredreporting)
}

// call is a request the fence held back.
type call struct {
	method, path string
	fields       []string
}

func withFence(ctx context.Context, mode string) (context.Context, *fence) {
	f := &fence{mode: mode}
	return context.WithValue(ctx, fenceKey{}, f), f
}

func fenceFrom(ctx context.Context) *fence {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(fenceKey{}).(*fence)
	return f
}

func (f *fence) hold(c call) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = append(f.held, c)
}

func (f *fence) blocked() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.held)
}

// fields is what differs: the fields the adapter's diff reported, else the
// fields of the writes it tried (an update mask, else the body's
// top-level fields), sorted, without duplicates.
func (f *fence) fields() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" {
			seen[s] = true
		}
	}
	for _, d := range f.diff {
		add(d)
	}
	if len(seen) == 0 {
		for _, c := range f.held {
			for _, x := range c.fields {
				add(x)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Transport fences inner: a request whose context carries an observe fence
// is sent only when it reads, and one with any other fence is never sent.
// A request without a fence (krm.hfl.dev/reconcile-policy: manage, or no
// annotation) is sent as before.
func Transport(inner http.RoundTripper) http.RoundTripper {
	if inner == nil {
		inner = http.DefaultTransport
	}
	return &transport{inner: inner}
}

type transport struct{ inner http.RoundTripper }

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	f := fenceFrom(req.Context())
	if f == nil || (f.mode == Observe && readsHTTP(req)) {
		return t.inner.RoundTrip(req)
	}
	c := call{method: req.Method, path: req.URL.Path}
	for _, key := range []string{"updateMask", "update_mask", "fieldMask"} {
		for _, v := range req.URL.Query()[key] {
			c.fields = append(c.fields, strings.Split(v, ",")...)
		}
	}
	if req.Body != nil {
		body, _ := io.ReadAll(io.LimitReader(req.Body, 1<<20))
		_ = req.Body.Close() // never sent; nothing to report
		if len(c.fields) == 0 {
			c.fields = bodyFields(body)
		}
	}
	f.hold(c)
	return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, ErrFenced)
}

// readsHTTP: GET, HEAD and OPTIONS, and the two IAM reads Google serves as
// POST. Any other POST, even one that only reads, is held back: the fence
// errs on the side of sending nothing, and the drift report names it.
func readsHTTP(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	case http.MethodPost:
		return strings.HasSuffix(req.URL.Path, ":getIamPolicy") || strings.HasSuffix(req.URL.Path, ":testIamPermissions")
	}
	return false
}

// bodyFields are a JSON body's top-level fields, less those that name the
// resource or guard the write rather than change it.
func bodyFields(body []byte) []string {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return nil
	}
	var out []string
	for k := range m {
		switch k {
		case "name", "etag", "fingerprint", "kind", "id", "selfLink", "requestId":
			continue
		}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// UnaryInterceptor is Transport for gRPC clients: under an observe fence
// only Get*, List* and BatchGet* methods and TestIamPermissions are sent.
func UnaryInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		f := fenceFrom(ctx)
		if f == nil || (f.mode == Observe && readsGRPC(method)) {
			return invoker(ctx, method, req, reply, cc, opts...)
		}
		c := call{method: "gRPC", path: method}
		if m, ok := req.(proto.Message); ok {
			c.fields = updateMask(m)
		}
		f.hold(c)
		// FailedPrecondition is not retried by the client libraries.
		return fmt.Errorf("%s: %w", method, errors.Join(ErrFenced, status.Error(codes.FailedPrecondition, ErrFenced.Error())))
	}
}

func readsGRPC(method string) bool {
	name := method[strings.LastIndex(method, "/")+1:]
	for _, p := range []string{"Get", "List", "BatchGet", "TestIamPermissions"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func updateMask(m proto.Message) []string {
	r := m.ProtoReflect()
	fd := r.Descriptor().Fields().ByName(protoreflect.Name("update_mask"))
	if fd == nil || fd.Kind() != protoreflect.MessageKind || !r.Has(fd) {
		return nil
	}
	mask, ok := r.Get(fd).Message().Interface().(*fieldmaskpb.FieldMask)
	if !ok {
		return nil
	}
	return mask.GetPaths()
}
