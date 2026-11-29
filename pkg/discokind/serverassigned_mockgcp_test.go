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

// TestServerAssignedGoneIsMadeOnce: a ruleset whose resource is deleted
// behind the object's back is made again once, and the new name replaces
// status.externalRef; the controller never posts to the collection
// without recording what it made (HFL-909 review).
func TestServerAssignedGoneIsMadeOnce(t *testing.T) {
	if mockenv.Live() {
		t.Skip("fake only")
	}
	const ns = "serverassigned"
	env := mockenv.New(t, ns)
	k := discokind.ByKind("FirebaseRulesRuleset")
	api := &discokind.API{HTTP: env.HTTP, BaseURL: k.BaseURL, PollInterval: 200 * time.Millisecond}
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(k.GVK)
	u.SetNamespace(ns)
	u.SetName("rules")
	u.Object["spec"] = map[string]any{
		"projectRef": map[string]any{"external": mockenv.Project},
		"source":     map[string]any{"files": []any{map[string]any{"name": "firestore.rules", "content": "rules_version = '2';"}}},
	}
	if err := env.Kube.Create(env.Ctx, u); err != nil {
		t.Fatal(err)
	}
	ready := env.WaitReady(k.GVK, ns, "rules")
	first, _, _ := unstructured.NestedString(ready.Object, "status", "externalRef")
	if first == "" {
		t.Fatal("no status.externalRef")
	}
	if _, err := api.Do(env.Ctx, http.MethodDelete, first, nil, nil); err != nil {
		t.Fatal(err)
	}
	posts := func() int {
		n := 0
		for _, r := range env.Requests() {
			method, url, _ := strings.Cut(r, " ")
			url, _, _ = strings.Cut(url, "?")
			if method == http.MethodPost && strings.HasSuffix(url, "/projects/"+mockenv.Project+"/rulesets") {
				n++
			}
		}
		return n
	}
	before := posts()
	got := &unstructured.Unstructured{}
	got.SetGroupVersionKind(k.GVK)
	if err := env.Kube.Get(env.Ctx, client.ObjectKey{Namespace: ns, Name: "rules"}, got); err != nil {
		t.Fatal(err)
	}
	got.SetAnnotations(map[string]string{k8s.InternalForceReconcileAnnotation: time.Now().Format(time.RFC3339Nano)})
	if err := env.Kube.Update(env.Ctx, got); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(mockenv.Timeout())
	for {
		if err := env.Kube.Get(env.Ctx, client.ObjectKey{Namespace: ns, Name: "rules"}, got); err != nil {
			t.Fatal(err)
		}
		if ext, _, _ := unstructured.NestedString(got.Object, "status", "externalRef"); ext != "" && ext != first {
			if _, err := api.Get(env.Ctx, ext); err != nil {
				t.Fatalf("the new ruleset %s: %v", ext, err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status.externalRef is still %s after the ruleset was deleted", first)
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(2 * time.Second)
	if n := posts() - before; n != 1 {
		t.Errorf("the gone ruleset was made %d times, want 1", n)
	}
	if err := env.Kube.Delete(env.Ctx, got); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(got)
}
