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

package sql_test

// SQLUser end to end on the fake cloud (pkg/test/mockenv): a real
// kube-apiserver (envtest), Config Connector's unchanged direct reconciler,
// our SQLUser adapter, and Config Connector's mockgcp (with our
// database_roles patch) as Cloud SQL; or a real project's Cloud SQL with
// E2E_GCP_TARGET=real (task test-live).
//
// Needs KUBEBUILDER_ASSETS (task test sets it).

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1/secret"
	"google.golang.org/api/googleapi"
	sqladmin "google.golang.org/api/sqladmin/v1beta4"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"

	sqlv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/sql/v1beta1"
	"github.com/highfivelabs/config-connector-extensions/pkg/reconcilepolicy"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

const namespace = "example"

type harness struct {
	t        *testing.T
	env      *mockenv.Env
	sql      *sqladmin.Service
	instance string
	userName string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	env := mockenv.New(t, namespace)
	sqlService, err := sqladmin.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	// An IAM database user is named by its service account's email without
	// ".gserviceaccount.com".
	userName := strings.TrimSuffix(mockenv.ServiceAccount(t), ".gserviceaccount.com")
	return &harness{t: t, env: env, sql: sqlService, instance: env.SQLInstance(), userName: userName}
}

func (h *harness) cloudUser() (*sqladmin.User, error) {
	return h.sql.Users.Get(mockenv.Project, h.instance, h.userName).Context(h.env.Ctx).Do()
}

func (h *harness) cloudRoles() []string {
	h.t.Helper()
	u, err := h.cloudUser()
	if err != nil {
		h.t.Fatalf("reading the user from the cloud: %v", err)
	}
	roles := slices.Clone(u.DatabaseRoles)
	slices.Sort(roles)
	return roles
}

func (h *harness) setRoles(name string, roles []string) {
	h.t.Helper()
	obj := &sqlv1beta1.SQLUser{}
	if err := h.env.Kube.Get(h.env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, obj); err != nil {
		h.t.Fatal(err)
	}
	obj.Spec.DatabaseRoles = roles
	if err := h.env.Kube.Update(h.env.Ctx, obj); err != nil {
		h.t.Fatal(err)
	}
}

func TestSQLUserAdoptsPassword(t *testing.T) {
	if mockenv.Live() {
		t.Skip("the password relocation test uses a fake-only credential")
	}
	h := newHarness(t)
	gvk := sqlv1beta1.SQLUserGVK
	source := &sqlv1beta1.SQLUser{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "source", Annotations: map[string]string{
			reconcilepolicy.DeletionAnnotation: reconcilepolicy.Abandon,
		}},
		Spec: sqlv1beta1.SQLUserSpec{
			ResourceID:  mockenv.Ptr("relocation-user"),
			Type:        mockenv.Ptr("BUILT_IN"),
			InstanceRef: refsv1beta1.SQLInstanceRef{External: fmt.Sprintf("projects/%s/instances/%s", mockenv.Project, h.instance)},
			Password:    &secret.Legacy{Value: mockenv.Ptr("fake-cloud-only")},
		},
	}
	if err := h.env.Kube.Create(h.env.Ctx, source); err != nil {
		t.Fatal(err)
	}
	u := h.env.WaitReady(gvk, namespace, source.Name)
	ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef")
	observed, _, _ := unstructured.NestedInt64(u.Object, "status", "observedGeneration")
	stateFor := func(generation int64) string {
		t.Helper()
		state, err := json.Marshal(map[string]any{"externalRef": ref, "generation": generation, "observedGeneration": observed})
		if err != nil {
			t.Fatal(err)
		}
		return string(state)
	}
	if err := h.env.Kube.Delete(h.env.Ctx, source); err != nil {
		t.Fatal(err)
	}
	h.env.WaitGone(source)
	newDestination := func(state string) *sqlv1beta1.SQLUser {
		return &sqlv1beta1.SQLUser{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "destination", Annotations: map[string]string{
				reconcilepolicy.AdoptStateAnnotation: state,
				reconcilepolicy.DeletionAnnotation:   reconcilepolicy.Abandon,
			}},
			Spec: *source.Spec.DeepCopy(),
		}
	}
	destination := newDestination(stateFor(u.GetGeneration() + 1))
	mark := len(h.env.Requests())
	if err := h.env.Kube.Create(h.env.Ctx, destination); err != nil {
		t.Fatal(err)
	}
	if msg := h.env.WaitNotReady(gvk, namespace, destination.Name); !strings.Contains(msg, "matching source generation") {
		t.Fatalf("adoption of stale password state reported %q", msg)
	}
	key := types.NamespacedName{Namespace: namespace, Name: destination.Name}
	if err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := h.env.Kube.Get(h.env.Ctx, key, destination); err != nil {
			return err
		}
		destination.Annotations[reconcilepolicy.AdoptStateAnnotation] = stateFor(u.GetGeneration())
		destination.Spec.Password.Value = mockenv.Ptr("fake-cloud-pending-edit")
		return h.env.Kube.Update(h.env.Ctx, destination)
	}); err != nil {
		t.Fatal(err)
	}
	if msg := h.env.WaitNotReady(gvk, namespace, destination.Name); !strings.Contains(msg, "waits for zero drift") {
		t.Fatalf("a password edited before adoption completed reported %q", msg)
	}
	if err := h.env.Kube.Delete(h.env.Ctx, destination); err != nil {
		t.Fatal(err)
	}
	h.env.WaitGone(destination)
	destination = newDestination(stateFor(u.GetGeneration()))
	if err := h.env.Kube.Create(h.env.Ctx, destination); err != nil {
		t.Fatal(err)
	}
	h.env.WaitReady(gvk, namespace, destination.Name)
	for _, req := range h.env.Requests()[mark:] {
		if strings.Contains(req, "/users") && !strings.HasPrefix(req, "GET ") {
			t.Errorf("adopting a password sent %s", req)
		}
	}
	if err := h.env.Kube.Get(h.env.Ctx, types.NamespacedName{Namespace: namespace, Name: destination.Name}, destination); err != nil {
		t.Fatal(err)
	}
	destination.Spec.Password.Value = mockenv.Ptr("fake-cloud-rotation")
	mark = len(h.env.Requests())
	if err := h.env.Kube.Update(h.env.Ctx, destination); err != nil {
		t.Fatal(err)
	}
	h.env.WaitReady(gvk, namespace, destination.Name)
	updated := slices.ContainsFunc(h.env.Requests()[mark:], func(req string) bool {
		return strings.HasPrefix(req, "PUT ") && strings.Contains(req, "/users")
	})
	if !updated {
		t.Error("changing the password after adoption did not send users.update")
	}
	if err := h.env.Kube.Delete(h.env.Ctx, destination); err != nil {
		t.Fatal(err)
	}
	h.env.WaitGone(destination)
}

// The case: an application's Google service account as an IAM database
// user, granted its roles declaratively.
func TestSQLUserDatabaseRoles(t *testing.T) {
	h := newHarness(t)
	const name = "app-runtime"
	gvk := sqlv1beta1.SQLUserGVK

	user := &sqlv1beta1.SQLUser{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: mockenv.Labels()},
		Spec: sqlv1beta1.SQLUserSpec{
			ResourceID:    mockenv.Ptr(h.userName),
			Type:          mockenv.Ptr("CLOUD_IAM_SERVICE_ACCOUNT"),
			InstanceRef:   refsv1beta1.SQLInstanceRef{External: fmt.Sprintf("projects/%s/instances/%s", mockenv.Project, h.instance)},
			DatabaseRoles: []string{"cloudsqlsuperuser"},
		},
	}
	if err := h.env.Kube.Create(h.env.Ctx, user); err != nil {
		t.Fatal(err)
	}

	t.Run("create grants the roles", func(t *testing.T) {
		u := h.env.WaitReady(gvk, namespace, name)
		if got := h.cloudRoles(); !slices.Equal(got, []string{"cloudsqlsuperuser"}) {
			t.Errorf("cloud roles after create = %v, want [cloudsqlsuperuser]", got)
		}
		cu, _ := h.cloudUser()
		if cu.Type != "CLOUD_IAM_SERVICE_ACCOUNT" {
			t.Errorf("cloud user type = %q, want CLOUD_IAM_SERVICE_ACCOUNT", cu.Type)
		}
		applied, _, _ := unstructured.NestedStringSlice(u.Object, "status", "appliedDatabaseRoles")
		if !slices.Equal(applied, []string{"cloudsqlsuperuser"}) {
			t.Errorf("status.appliedDatabaseRoles = %v, want [cloudsqlsuperuser]", applied)
		}
		if ext, _, _ := unstructured.NestedString(u.Object, "status", "externalRef"); ext == "" {
			t.Errorf("status.externalRef is empty")
		}
	})

	t.Run("adopting applied roles sends no update", func(t *testing.T) {
		u := h.env.WaitReady(gvk, namespace, name)
		ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef")
		roles, _, _ := unstructured.NestedStringSlice(u.Object, "status", "appliedDatabaseRoles")
		observed, _, _ := unstructured.NestedInt64(u.Object, "status", "observedGeneration")
		state, err := json.Marshal(map[string]any{
			"externalRef": ref, "generation": u.GetGeneration(), "observedGeneration": observed, "appliedDatabaseRoles": roles,
		})
		if err != nil {
			t.Fatal(err)
		}
		adopted := &sqlv1beta1.SQLUser{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "adopted", Annotations: map[string]string{
				reconcilepolicy.AdoptStateAnnotation: string(state),
				reconcilepolicy.DeletionAnnotation:   reconcilepolicy.Abandon,
			}},
			Spec: *user.Spec.DeepCopy(),
		}
		mark := len(h.env.Requests())
		if err := h.env.Kube.Create(h.env.Ctx, adopted); err != nil {
			t.Fatal(err)
		}
		got := h.env.WaitReady(gvk, namespace, adopted.Name)
		applied, _, _ := unstructured.NestedStringSlice(got.Object, "status", "appliedDatabaseRoles")
		if !slices.Equal(applied, roles) {
			t.Errorf("adopted roles = %v, want %v", applied, roles)
		}
		if err := h.env.Kube.Delete(h.env.Ctx, adopted); err != nil {
			t.Fatal(err)
		}
		h.env.WaitGone(adopted)
		for _, req := range h.env.Requests()[mark:] {
			if strings.Contains(req, "/users") && !strings.HasPrefix(req, "GET ") {
				t.Errorf("adoption sent %s", req)
			}
		}
	})

	t.Run("adding a role grants it", func(t *testing.T) {
		h.setRoles(name, []string{"cloudsqlsuperuser", "pg_read_all_data"})
		h.env.WaitReady(gvk, namespace, name)
		if got := h.cloudRoles(); !slices.Equal(got, []string{"cloudsqlsuperuser", "pg_read_all_data"}) {
			t.Errorf("cloud roles = %v, want [cloudsqlsuperuser pg_read_all_data]", got)
		}
	})

	t.Run("an additive API update preserves existing roles and ignores body roles", func(t *testing.T) {
		op, err := h.sql.Users.Update(mockenv.Project, h.instance, &sqladmin.User{DatabaseRoles: []string{"ignored_body_role"}}).Name(h.userName).
			DatabaseRoles("pg_monitor").RevokeExistingRoles(false).Context(h.env.Ctx).Do()
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(mockenv.Timeout())
		for op.Status != "DONE" {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for SQL operation %s", op.Name)
			}
			time.Sleep(time.Second)
			op, err = h.sql.Operations.Get(mockenv.Project, op.Name).Context(h.env.Ctx).Do()
			if err != nil {
				t.Fatal(err)
			}
		}
		if op.Error != nil && len(op.Error.Errors) > 0 {
			t.Fatalf("SQL operation failed: %v", op.Error.Errors)
		}
		if got := h.cloudRoles(); !slices.Equal(got, []string{"cloudsqlsuperuser", "pg_monitor", "pg_read_all_data"}) {
			t.Errorf("cloud roles after additive update = %v, want existing roles plus pg_monitor", got)
		}
	})

	t.Run("removing a role revokes it", func(t *testing.T) {
		h.setRoles(name, []string{"pg_read_all_data"})
		h.env.WaitReady(gvk, namespace, name)
		if got := h.cloudRoles(); !slices.Equal(got, []string{"pg_read_all_data"}) {
			t.Errorf("cloud roles = %v, want [pg_read_all_data]", got)
		}
	})

	t.Run("delete removes the user", func(t *testing.T) {
		if err := h.env.Kube.Delete(h.env.Ctx, user); err != nil {
			t.Fatal(err)
		}
		h.env.WaitGone(&sqlv1beta1.SQLUser{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}})
		_, err := h.cloudUser()
		var gerr *googleapi.Error
		if err == nil {
			t.Errorf("user still exists in the cloud after delete")
		} else if !errors.As(err, &gerr) || gerr.Code != http.StatusNotFound {
			t.Errorf("reading deleted user: got %v, want 404", err)
		}
	})

	t.Run("delete when instance object is gone", func(t *testing.T) {
		if mockenv.Live() {
			t.Skip("fake only: creates a SQLInstance object without its controller")
		}
		instGVK := schema.GroupVersionKind{Group: "sql.cnrm.cloud.google.com", Version: "v1beta1", Kind: "SQLInstance"}
		inst := &unstructured.Unstructured{Object: map[string]any{
			"spec": map[string]any{
				"databaseVersion": "POSTGRES_15",
				"settings":        map[string]any{"tier": "db-f1-micro"},
			},
			"status": map[string]any{
				"externalRef": fmt.Sprintf("projects/%s/instances/%s", mockenv.Project, h.instance),
			},
		}}
		inst.SetGroupVersionKind(instGVK)
		inst.SetNamespace(namespace)
		inst.SetName("gone-instance")
		inst.SetAnnotations(map[string]string{"cnrm.cloud.google.com/project-id": mockenv.Project})
		if err := h.env.Kube.Create(h.env.Ctx, inst); err != nil {
			t.Fatal(err)
		}
		if err := h.env.Kube.Status().Update(h.env.Ctx, inst); err != nil {
			t.Fatal(err)
		}

		u2 := &sqlv1beta1.SQLUser{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "app-runtime-gone-ref", Labels: mockenv.Labels()},
			Spec: sqlv1beta1.SQLUserSpec{
				ResourceID:  mockenv.Ptr(h.userName),
				Type:        mockenv.Ptr("CLOUD_IAM_SERVICE_ACCOUNT"),
				InstanceRef: refsv1beta1.SQLInstanceRef{Name: "gone-instance"},
			},
		}
		if err := h.env.Kube.Create(h.env.Ctx, u2); err != nil {
			t.Fatal(err)
		}
		h.env.WaitReady(gvk, namespace, u2.Name)

		if err := h.env.Kube.Delete(h.env.Ctx, inst); err != nil {
			t.Fatal(err)
		}
		h.env.WaitGone(inst)

		if err := h.env.Kube.Delete(h.env.Ctx, u2); err != nil {
			t.Fatal(err)
		}
		h.env.WaitGone(&sqlv1beta1.SQLUser{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: u2.Name}})
	})
}
