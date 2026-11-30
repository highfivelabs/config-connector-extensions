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

package appengine_test

// AppEngineApplicationURLDispatchRules end to end on the fake cloud
// (pkg/test/mockenv, patch 0080). The case: a team routes a project's
// App Engine traffic by path, adds a rule later, someone edits the rules
// by hand in between, and the object goes. It does not run live: an App
// Engine application cannot be deleted once made, so a test may not make
// one, and the live-test project has none (docs/live-runs.md).

import (
	"strings"
	"testing"
	"time"

	gcp "cloud.google.com/go/appengine/apiv1"
	pb "cloud.google.com/go/appengine/apiv1/appenginepb"
	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	appenginev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/appengine/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

func TestAppEngineApplicationURLDispatchRules(t *testing.T) {
	if mockenv.Live() {
		t.Skip("an App Engine application cannot be deleted, so a live test may not make one, and the live-test project has none")
	}
	const namespace = "example"
	gvk := appenginev1alpha1.AppEngineApplicationURLDispatchRulesGVK
	env := mockenv.New(t, namespace)
	project := mockenv.Project
	apps, err := gcp.NewApplicationsRESTClient(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { apps.Close() })
	app := "apps/" + project

	rules := func(t *testing.T) []*pb.UrlDispatchRule {
		t.Helper()
		a, err := apps.GetApplication(env.Ctx, &pb.GetApplicationRequest{Name: app})
		if err != nil {
			t.Fatalf("reading the application: %v", err)
		}
		return a.GetDispatchRules()
	}
	paths := func(rs []*pb.UrlDispatchRule) string {
		var out []string
		for _, r := range rs {
			out = append(out, r.GetDomain()+r.GetPath()+"="+r.GetService())
		}
		return strings.Join(out, ",")
	}
	waitRules := func(t *testing.T, want string) {
		t.Helper()
		deadline := time.Now().Add(mockenv.Timeout())
		for got := paths(rules(t)); got != want; got = paths(rules(t)) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for the dispatch rules %q; they are %q", want, got)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	patches := func() int {
		n := 0
		for _, r := range env.Requests() {
			if strings.HasPrefix(r, "PATCH ") && strings.Contains(r, "/v1/"+app) {
				n++
			}
		}
		return n
	}
	getObj := func(t *testing.T, name string) *appenginev1alpha1.AppEngineApplicationURLDispatchRules {
		t.Helper()
		obj := &appenginev1alpha1.AppEngineApplicationURLDispatchRules{}
		if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}

	obj := &appenginev1alpha1.AppEngineApplicationURLDispatchRules{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "rules", Labels: mockenv.Labels()},
		Spec: appenginev1alpha1.AppEngineApplicationURLDispatchRulesSpec{
			ProjectRef: &refsv1beta1.ProjectRef{External: project},
			DispatchRules: []appenginev1alpha1.AppEngineURLDispatchRule{
				{Domain: "*", Path: "/api/*", Service: "api"},
				{Domain: "*", Path: "/*", Service: "default"},
			},
		},
	}
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}

	t.Run("waits for the application", func(t *testing.T) {
		msg := env.WaitNotReady(gvk, namespace, "rules")
		if !strings.Contains(msg, "does not exist yet") {
			t.Errorf("Ready message = %q, want it to say the application does not exist yet", msg)
		}
		if n := patches(); n != 0 {
			t.Errorf("patched the application %d times before it existed", n)
		}
	})

	op, err := apps.CreateApplication(env.Ctx, &pb.CreateApplicationRequest{Application: &pb.Application{Id: project, LocationId: "us-central"}})
	if err == nil {
		_, err = op.Wait(env.Ctx)
	}
	if err != nil {
		t.Fatalf("making the application: %v", err)
	}

	t.Run("sets the rules once the application exists", func(t *testing.T) {
		o := getObj(t, "rules")
		o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: "1"}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		u := env.WaitReady(gvk, namespace, "rules")
		waitRules(t, "*/api/*=api,*/*=default")
		if ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef"); ref != app+"/dispatchRules" {
			t.Errorf("status.externalRef = %q", ref)
		}
	})

	t.Run("a resync writes nothing", func(t *testing.T) {
		n := patches()
		o := getObj(t, "rules")
		o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: "2"}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		env.WaitReady(gvk, namespace, "rules")
		if d := patches() - n; d != 0 {
			t.Errorf("a resync patched the application %d times", d)
		}
	})

	t.Run("a changed rule list is set, in order", func(t *testing.T) {
		o := getObj(t, "rules")
		o.Spec.DispatchRules = []appenginev1alpha1.AppEngineURLDispatchRule{
			{Domain: "admin.example.com", Path: "/*", Service: "admin"},
			{Domain: "*", Path: "/api/*", Service: "api"},
			{Domain: "*", Path: "/*", Service: "default"},
		}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		waitRules(t, "admin.example.com/*=admin,*/api/*=api,*/*=default")
		env.WaitReady(gvk, namespace, "rules")
	})

	t.Run("rules changed by hand are put back", func(t *testing.T) {
		op, err := apps.UpdateApplication(env.Ctx, &pb.UpdateApplicationRequest{
			Name:        app,
			Application: &pb.Application{DispatchRules: []*pb.UrlDispatchRule{{Domain: "*", Path: "/*", Service: "other"}}},
			UpdateMask:  &fieldmaskpb.FieldMask{Paths: []string{"dispatch_rules"}},
		})
		if err == nil {
			_, err = op.Wait(env.Ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		o := getObj(t, "rules")
		o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: "3"}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		waitRules(t, "admin.example.com/*=admin,*/api/*=api,*/*=default")
	})

	t.Run("a second object for the same application is refused", func(t *testing.T) {
		o := &appenginev1alpha1.AppEngineApplicationURLDispatchRules{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "second", Labels: mockenv.Labels()},
			Spec: appenginev1alpha1.AppEngineApplicationURLDispatchRulesSpec{
				ProjectRef:    &refsv1beta1.ProjectRef{External: project},
				DispatchRules: []appenginev1alpha1.AppEngineURLDispatchRule{{Domain: "*", Path: "/*", Service: "second"}},
			},
		}
		if err := env.Kube.Create(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		env.WaitNotReady(gvk, namespace, "second")
		if err := env.Kube.Delete(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(o)
		waitRules(t, "admin.example.com/*=admin,*/api/*=api,*/*=default")
	})

	t.Run("more than 20 rules are refused", func(t *testing.T) {
		o := &appenginev1alpha1.AppEngineApplicationURLDispatchRules{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "many"},
			Spec:       appenginev1alpha1.AppEngineApplicationURLDispatchRulesSpec{ProjectRef: &refsv1beta1.ProjectRef{External: project}},
		}
		for i := 0; i < 21; i++ {
			o.Spec.DispatchRules = append(o.Spec.DispatchRules, appenginev1alpha1.AppEngineURLDispatchRule{Domain: "*", Path: "/*", Service: "default"})
		}
		if err := env.Kube.Create(env.Ctx, o); err == nil || !strings.Contains(err.Error(), "dispatchRules") {
			t.Errorf("creating with 21 rules: got %v, want the API server to refuse it", err)
		}
	})

	t.Run("delete takes the rules away and leaves the application", func(t *testing.T) {
		if err := env.Kube.Delete(env.Ctx, getObj(t, "rules")); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(&appenginev1alpha1.AppEngineApplicationURLDispatchRules{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "rules"}})
		if got := paths(rules(t)); got != "" {
			t.Errorf("the rules after delete are %q, want none", got)
		}
	})
}
