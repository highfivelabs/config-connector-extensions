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

package run_test

// RunDomainMapping end to end on the fake cloud (pkg/test/mockenv, with
// pkg/controller/direct/run/domainmappingfake) or a real project
// (docs/live-runs.md). The case: a mapping of a subdomain to a service by
// name, its DNS records read back into status, a resync that writes
// nothing, a changed spec refused by the CRD, a mapping made out of band
// with another route refused on acquire, one mapping abandoned and one
// deleted. Live it needs a domain the live-test service account has
// verified (E2E_RUN_DOMAIN), which the live-test project does not have.

import (
	"os"
	"strings"
	"testing"
	"time"

	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	"google.golang.org/api/option"
	gcpv1 "google.golang.org/api/run/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	runv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/run/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

func TestRunDomainMapping(t *testing.T) {
	domain := "example.com"
	if mockenv.Live() {
		domain = os.Getenv("E2E_RUN_DOMAIN")
		if domain == "" {
			t.Skip("a live domain mapping needs a domain the live-test service account has verified (Search Console); set E2E_RUN_DOMAIN to it where one exists (docs/live-runs.md)")
		}
	}
	env := mockenv.New(t, namespace)
	opts := append(env.GCPOptions(), option.WithEndpoint("https://"+region+"-run.googleapis.com/"))
	client, err := gcpv1.NewService(env.Ctx, opts...)
	if err != nil {
		t.Fatal(err)
	}
	gvk := runv1alpha1.RunDomainMappingGVK
	host := func(base string) string { return mockenv.Name(base) + "." + domain }
	cloudName := func(h string) string { return "namespaces/" + mockenv.Project + "/domainmappings/" + h }
	cleanup := func(h string) {
		t.Cleanup(func() {
			if _, err := client.Namespaces.Domainmappings.Delete(cloudName(h)).Context(env.Ctx).Do(); err != nil && !direct.IsNotFound(err) {
				t.Errorf("deleting domain mapping %s: %v", h, err)
			}
		})
	}
	object := func(name, h, route string) *unstructured.Unstructured {
		dm := &runv1alpha1.RunDomainMapping{
			TypeMeta:   metav1.TypeMeta{APIVersion: gvk.GroupVersion().String(), Kind: gvk.Kind},
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: runv1alpha1.RunDomainMappingSpec{
				ProjectRef:      &refsv1beta1.ProjectRef{External: mockenv.Project},
				Location:        region,
				ResourceID:      &h,
				RouteName:       &route,
				CertificateMode: mockenv.Ptr("AUTOMATIC"),
				Labels:          map[string]string{"made-by": "config-connector-extensions-test"},
			},
		}
		m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(dm)
		if err != nil {
			t.Fatal(err)
		}
		return &unstructured.Unstructured{Object: m}
	}
	get := func(name string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(gvk)
		if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	writes := func(h string) int {
		n := 0
		for _, r := range env.Requests() {
			if !strings.HasPrefix(r, "GET ") && strings.Contains(r, "/domainmappings") && strings.Contains(r, h) {
				n++
			}
		}
		return n
	}

	h := host("dm")
	cleanup(h)
	obj := object(mockenv.Name("dm"), h, "frontend")
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}

	t.Run("create maps the domain", func(t *testing.T) {
		u := env.WaitReady(gvk, namespace, obj.GetName())
		ext, _, _ := unstructured.NestedString(u.Object, "status", "externalRef")
		if want := "projects/" + mockenv.Project + "/locations/" + region + "/domainmappings/" + h; ext != want {
			t.Errorf("status.externalRef = %q, want %q", ext, want)
		}
		got, err := client.Namespaces.Domainmappings.Get(cloudName(h)).Context(env.Ctx).Do()
		if err != nil {
			t.Fatal(err)
		}
		if got.Spec.RouteName != "frontend" || got.Spec.CertificateMode != "AUTOMATIC" || got.Metadata.Labels["made-by"] != "config-connector-extensions-test" {
			t.Errorf("the cloud's mapping = %+v %+v, want the spec's route, certificate mode and labels", got.Spec, got.Metadata.Labels)
		}
		records, _, _ := unstructured.NestedSlice(u.Object, "status", "observedState", "resourceRecords")
		if len(records) == 0 {
			t.Errorf("status.observedState.resourceRecords is empty, want the DNS records the API asks for")
		}
	})

	t.Run("a resync writes nothing", func(t *testing.T) {
		before := writes(h)
		u := get(obj.GetName())
		u.SetAnnotations(map[string]string{k8s.InternalForceReconcileAnnotation: time.Now().Format(time.RFC3339Nano)})
		if err := env.Kube.Update(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		env.WaitReady(gvk, namespace, obj.GetName())
		if n := writes(h) - before; n != 0 {
			t.Errorf("a resync wrote %d times", n)
		}
	})

	t.Run("the spec cannot change", func(t *testing.T) {
		u := get(obj.GetName())
		if err := unstructured.SetNestedField(u.Object, "backend", "spec", "routeName"); err != nil {
			t.Fatal(err)
		}
		if err := env.Kube.Update(env.Ctx, u); err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Errorf("changing routeName: err = %v, want immutable", err)
		}
	})

	t.Run("a field cannot be added after creation", func(t *testing.T) {
		u := get(obj.GetName())
		if err := unstructured.SetNestedField(u.Object, true, "spec", "forceOverride"); err != nil {
			t.Fatal(err)
		}
		if err := env.Kube.Update(env.Ctx, u); err == nil || !strings.Contains(err.Error(), "immutable") {
			t.Errorf("adding forceOverride: err = %v, want immutable", err)
		}
	})

	t.Run("a location that is not a region's name is refused", func(t *testing.T) {
		bad := object("bad-location", host("bad"), "frontend")
		if err := unstructured.SetNestedField(bad.Object, "attacker.example#", "spec", "location"); err != nil {
			t.Fatal(err)
		}
		if err := env.Kube.Create(env.Ctx, bad); err == nil || !strings.Contains(err.Error(), "spec.location") {
			t.Errorf("creating with location attacker.example#: err = %v, want the CRD's pattern to refuse it", err)
		}
	})

	t.Run("acquiring a mapping with another route is refused", func(t *testing.T) {
		other := host("dm-other")
		cleanup(other)
		_, err := client.Namespaces.Domainmappings.Create("namespaces/"+mockenv.Project, &gcpv1.DomainMapping{
			ApiVersion: "domains.cloudrun.com/v1", Kind: "DomainMapping",
			Metadata: &gcpv1.ObjectMeta{Name: other, Namespace: mockenv.Project},
			Spec:     &gcpv1.DomainMappingSpec{RouteName: "backend"},
		}).Context(env.Ctx).Do()
		if err != nil {
			t.Fatal(err)
		}
		o := object(mockenv.Name("dm-other"), other, "frontend")
		if err := env.Kube.Create(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(gvk, namespace, o.GetName()); !strings.Contains(msg, "routeName") {
			t.Errorf("Ready message = %q, want the routeName difference", msg)
		}
		if err := env.Kube.Delete(env.Ctx, get(o.GetName())); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(o)
	})

	t.Run("delete removes the mapping", func(t *testing.T) {
		if err := env.Kube.Delete(env.Ctx, get(obj.GetName())); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(obj)
		if _, err := client.Namespaces.Domainmappings.Get(cloudName(h)).Context(env.Ctx).Do(); !direct.IsNotFound(err) {
			t.Errorf("after delete: err = %v, want not found", err)
		}
	})

	t.Run("abandon keeps the mapping", func(t *testing.T) {
		kept := host("dm-kept")
		cleanup(kept)
		o := object(mockenv.Name("dm-kept"), kept, "frontend")
		o.SetAnnotations(map[string]string{k8s.DeletionPolicyAnnotation: k8s.DeletionPolicyAbandon})
		if err := env.Kube.Create(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		env.WaitReady(gvk, namespace, o.GetName())
		if err := env.Kube.Delete(env.Ctx, get(o.GetName())); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(o)
		if _, err := client.Namespaces.Domainmappings.Get(cloudName(kept)).Context(env.Ctx).Do(); err != nil {
			t.Errorf("the abandoned mapping is gone: %v", err)
		}
	})
}
