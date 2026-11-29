// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind_test

import (
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

// TestLocationCannotNameAHost: a locationHost kind builds its request's
// host from spec.location, so a crafted location ("attacker.example?")
// would send the manager's credentials to another host. The object is
// refused before any request, and no request leaves for that host
// (HFL-909).
func TestLocationCannotNameAHost(t *testing.T) {
	if mockenv.Live() {
		t.Skip("fake only")
	}
	const ns = "locationhost"
	env := mockenv.New(t, ns)
	k := discokind.ByKind("DiscoveryEngineCmekConfig")
	for _, loc := range []string{"attacker.example?", "attacker.example#", "attacker.example/x"} {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(k.GVK)
		u.SetNamespace(ns)
		u.SetGenerateName("crafted-")
		u.Object["spec"] = map[string]any{
			"projectRef": map[string]any{"external": mockenv.Project},
			"location":   loc,
			"kmsKey":     "projects/" + mockenv.Project + "/locations/us/keyRings/r/cryptoKeys/k",
		}
		if err := env.Kube.Create(env.Ctx, u); err != nil {
			// Refused on admission is refused too.
			continue
		}
		deadline := time.Now().Add(mockenv.Timeout())
		for {
			got := &unstructured.Unstructured{}
			got.SetGroupVersionKind(k.GVK)
			if err := env.Kube.Get(env.Ctx, client.ObjectKeyFromObject(u), got); err != nil {
				t.Fatal(err)
			}
			if ready, msg := mockenv.Ready(got); !ready && strings.Contains(msg, "not a location's name") {
				break
			}
			if time.Now().After(deadline) {
				_, msg := mockenv.Ready(got)
				t.Fatalf("location %q: the object's Ready says %q, want a refusal of the location", loc, msg)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if err := env.Kube.Delete(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range env.Requests() {
		if strings.Contains(r, "attacker.example") {
			t.Errorf("a request left for the crafted host: %s", r)
		}
	}
}
