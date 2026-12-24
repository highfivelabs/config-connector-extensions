// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

// TestResizeRequestIsCancelledAndMadeOnce: a request that still waits is
// cancelled before it is deleted (Kind.CancelBeforeDelete), and one that is
// gone behind the object's back is not made again, which would add its
// machines a second time (Kind.MadeOnce).
func TestResizeRequestIsCancelledAndMadeOnce(t *testing.T) {
	if mockenv.Live() {
		t.Skip("fake only")
	}
	const ns = "resizerequest"
	env := mockenv.New(t, ns)
	k := discokind.ByKind("ComputeRegionResizeRequest")
	api := discokind.NewAPI(env.HTTP, k)
	api.PollInterval = 200 * time.Millisecond
	apply := func(name string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(k.GVK)
		u.SetNamespace(ns)
		u.SetName(name)
		u.Object["spec"] = map[string]any{
			"projectRef":           map[string]any{"external": mockenv.Project},
			"region":               "us-central1",
			"instanceGroupManager": "training",
			"resizeBy":             int64(2),
		}
		if err := env.Kube.Create(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
		return env.WaitReady(k.GVK, ns, name)
	}
	// sent are the writes for one request, in order.
	sent := func(name string) []string {
		var out []string
		for _, r := range env.Requests() {
			method, url, _ := strings.Cut(r, " ")
			url, _, _ = strings.Cut(url, "?")
			if _, rest, ok := strings.Cut(url, "/resizeRequests"); ok && method != http.MethodGet && (rest == "" || strings.HasPrefix(rest, "/"+name)) {
				out = append(out, method+" "+strings.TrimPrefix(rest, "/"+name))
			}
		}
		return out
	}

	waiting := apply("waiting")
	if err := env.Kube.Delete(env.Ctx, waiting); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(waiting)
	if got := strings.Join(sent("waiting"), ", "); got != "POST , POST /cancel, DELETE " {
		t.Errorf("the writes for a request deleted while it waits: %q", got)
	}

	done := apply("done")
	name, _, _ := unstructured.NestedString(done.Object, "status", "externalRef")
	got, err := api.Get(env.Ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := api.Cancel(env.Ctx, k, name, got); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Delete(env.Ctx, name); err != nil {
		t.Fatal(err)
	}
	before := len(sent("done"))
	done.SetAnnotations(map[string]string{k8s.InternalForceReconcileAnnotation: time.Now().Format(time.RFC3339Nano)})
	if err := env.Kube.Update(env.Ctx, done); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(mockenv.Timeout())
	for {
		if err := env.Kube.Get(env.Ctx, client.ObjectKey{Namespace: ns, Name: "done"}, done); err != nil {
			t.Fatal(err)
		}
		conditions, _, _ := unstructured.NestedSlice(done.Object, "status", "conditions")
		message := ""
		for _, c := range conditions {
			m, _ := c.(map[string]any)
			message, _ = m["message"].(string)
		}
		if strings.Contains(message, "would repeat what it did") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the object does not say its request is gone: %v", conditions)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if after := len(sent("done")); after != before {
		t.Errorf("a request that was gone was written again: %q", sent("done")[before:])
	}
	if err := env.Kube.Delete(env.Ctx, done); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(done)
}
