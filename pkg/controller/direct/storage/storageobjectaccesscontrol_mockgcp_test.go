// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package storage_test

import (
	"strings"
	"testing"
	"time"

	storagev1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/storage/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	api "google.golang.org/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	commonv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/common/v1alpha1"
	hflstoragev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1alpha1"
	hflstoragev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1beta1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

var aclGVK = hflstoragev1alpha1.StorageObjectAccessControlGVK

// TestStorageObjectAccessControl: an entry of an object's ACL, the object
// named by a StorageBucketObject (with a "/" in its name), made, changed,
// left alone on a resync, deleted and abandoned; and the API's refusal on a
// bucket with uniform bucket-level access.
func TestStorageObjectAccessControl(t *testing.T) {
	env := mockenv.New(t, namespace)
	gcs, err := api.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	aclBucket := mockenv.Name("acl-bucket")
	uniformBucket := mockenv.Name("acl-uniform-bucket")
	for name, uniform := range map[string]bool{aclBucket: false, uniformBucket: true} {
		b := &api.Bucket{Name: name, Location: "US", Labels: mockenv.Labels(), IamConfiguration: &api.BucketIamConfiguration{
			UniformBucketLevelAccess: &api.BucketIamConfigurationUniformBucketLevelAccess{Enabled: uniform, ForceSendFields: []string{"Enabled"}},
		}}
		if _, err := gcs.Buckets.Insert(mockenv.Project, b).Context(env.Ctx).Do(); err != nil {
			t.Fatalf("creating bucket %s: %v", name, err)
		}
		t.Cleanup(func() {
			objs, err := gcs.Objects.List(name).Context(env.Ctx).Do()
			if err == nil {
				for _, o := range objs.Items {
					_ = gcs.Objects.Delete(name, o.Name).Context(env.Ctx).Do()
				}
			}
			if err := gcs.Buckets.Delete(name).Context(env.Ctx).Do(); err != nil && !strings.Contains(err.Error(), "404") {
				t.Errorf("deleting bucket %s: %v", name, err)
			}
		})
		u := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"location": "US"}}}
		u.SetGroupVersionKind(storagev1beta1.StorageBucketGVK)
		u.SetNamespace(namespace)
		u.SetName(name)
		u.SetAnnotations(map[string]string{"cnrm.cloud.google.com/project-id": mockenv.Project})
		if err := env.Kube.Create(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	// The object the entries are on, made by our StorageBucketObject.
	const objectName = "acl/report.txt"
	obj := &hflstoragev1beta1.StorageBucketObject{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "report", Labels: mockenv.Labels()},
		Spec: hflstoragev1beta1.StorageBucketObjectSpec{
			BucketRef:  &storagev1beta1.StorageBucketRef{Name: aclBucket},
			ResourceID: mockenv.Ptr(objectName),
			Content:    mockenv.Ptr("quarterly numbers\n"),
		},
	}
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}
	env.WaitReady(gvk, namespace, "report")

	const entity = "domain-example.com"
	acl := &hflstoragev1alpha1.StorageObjectAccessControl{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "report-readers", Labels: mockenv.Labels()},
		Spec: hflstoragev1alpha1.StorageObjectAccessControlSpec{
			BucketRef: &storagev1beta1.StorageBucketRef{Name: aclBucket},
			ObjectRef: &commonv1alpha1.ResourceRef{Name: "report"},
			Entity:    entity,
			Role:      "READER",
		},
	}
	if err := env.Kube.Create(env.Ctx, acl); err != nil {
		t.Fatal(err)
	}
	get := func(t *testing.T, name string) *hflstoragev1alpha1.StorageObjectAccessControl {
		t.Helper()
		o := &hflstoragev1alpha1.StorageObjectAccessControl{}
		if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	cloudRole := func(t *testing.T) string {
		t.Helper()
		got, err := gcs.ObjectAccessControls.Get(aclBucket, objectName, entity).Context(env.Ctx).Do()
		if err != nil {
			t.Fatalf("reading the entry: %v", err)
		}
		return got.Role
	}
	writes := func() int {
		n := 0
		for _, r := range env.Requests() {
			if (strings.HasPrefix(r, "POST ") || strings.HasPrefix(r, "PATCH ") || strings.HasPrefix(r, "PUT ")) && strings.Contains(r, "/acl") {
				n++
			}
		}
		return n
	}

	t.Run("create adds the entry", func(t *testing.T) {
		u := env.WaitReady(aclGVK, namespace, "report-readers")
		ext, _, _ := unstructured.NestedString(u.Object, "status", "externalRef")
		if want := "projects/_/buckets/" + aclBucket + "/objects/" + objectName + "/acl/" + entity; ext != want {
			t.Errorf("status.externalRef = %q, want %q", ext, want)
		}
		if dom, _, _ := unstructured.NestedString(u.Object, "status", "observedState", "domain"); dom != "example.com" {
			t.Errorf("status.observedState.domain = %q, want example.com", dom)
		}
		if r := cloudRole(t); r != "READER" {
			t.Errorf("role = %q, want READER", r)
		}
	})

	t.Run("a resync writes nothing", func(t *testing.T) {
		before := writes()
		o := get(t, "report-readers")
		o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: "1"}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Second)
		env.WaitReady(aclGVK, namespace, "report-readers")
		if n := writes() - before; n != 0 {
			t.Errorf("a resync wrote %d times", n)
		}
	})

	t.Run("a changed role reaches the cloud", func(t *testing.T) {
		o := get(t, "report-readers")
		o.Spec.Role = "OWNER"
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(mockenv.Timeout())
		for cloudRole(t) != "OWNER" {
			if time.Now().After(deadline) {
				t.Fatal("the role never became OWNER")
			}
			time.Sleep(time.Second)
		}
		env.WaitReady(aclGVK, namespace, "report-readers")
	})

	t.Run("delete removes the entry", func(t *testing.T) {
		if err := env.Kube.Delete(env.Ctx, get(t, "report-readers")); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(&hflstoragev1alpha1.StorageObjectAccessControl{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "report-readers"}})
		if _, err := gcs.ObjectAccessControls.Get(aclBucket, objectName, entity).Context(env.Ctx).Do(); err == nil || !strings.Contains(err.Error(), "404") {
			t.Errorf("after delete, reading the entry: err = %v, want 404", err)
		}
	})

	t.Run("abandon keeps the entry", func(t *testing.T) {
		k := &hflstoragev1alpha1.StorageObjectAccessControl{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "kept", Labels: mockenv.Labels(),
				Annotations: map[string]string{"cnrm.cloud.google.com/deletion-policy": "abandon"}},
			Spec: hflstoragev1alpha1.StorageObjectAccessControlSpec{
				BucketRef: &storagev1beta1.StorageBucketRef{Name: aclBucket},
				Object:    mockenv.Ptr(objectName),
				Entity:    entity,
				Role:      "READER",
			},
		}
		if err := env.Kube.Create(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitReady(aclGVK, namespace, "kept")
		if err := env.Kube.Delete(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(k)
		if r := cloudRole(t); r != "READER" {
			t.Errorf("abandoned entry's role = %q, want READER", r)
		}
	})

	t.Run("uniform access turned on later does not hold the delete", func(t *testing.T) {
		u := &hflstoragev1alpha1.StorageObjectAccessControl{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "later-uniform", Labels: mockenv.Labels()},
			Spec: hflstoragev1alpha1.StorageObjectAccessControlSpec{
				BucketRef: &storagev1beta1.StorageBucketRef{Name: aclBucket},
				Object:    mockenv.Ptr(objectName),
				Entity:    "allAuthenticatedUsers",
				Role:      "READER",
			},
		}
		if err := env.Kube.Create(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
		env.WaitReady(aclGVK, namespace, "later-uniform")
		on := &api.Bucket{IamConfiguration: &api.BucketIamConfiguration{
			UniformBucketLevelAccess: &api.BucketIamConfigurationUniformBucketLevelAccess{Enabled: true},
		}}
		if _, err := gcs.Buckets.Patch(aclBucket, on).Context(env.Ctx).Do(); err != nil {
			t.Fatal(err)
		}
		if err := env.Kube.Delete(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(u)
	})

	t.Run("a bucket with uniform bucket-level access refuses the entry", func(t *testing.T) {
		if _, err := gcs.Objects.Insert(uniformBucket, &api.Object{Name: "x.txt"}).Media(strings.NewReader("x")).Context(env.Ctx).Do(); err != nil {
			t.Fatal(err)
		}
		u := &hflstoragev1alpha1.StorageObjectAccessControl{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: "uniform", Labels: mockenv.Labels()},
			Spec: hflstoragev1alpha1.StorageObjectAccessControlSpec{
				BucketRef: &storagev1beta1.StorageBucketRef{Name: uniformBucket},
				Object:    mockenv.Ptr("x.txt"),
				Entity:    entity,
				Role:      "READER",
			},
		}
		if err := env.Kube.Create(env.Ctx, u); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(mockenv.Timeout())
		for {
			uu := &unstructured.Unstructured{}
			uu.SetGroupVersionKind(aclGVK)
			if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: "uniform"}, uu); err != nil {
				t.Fatal(err)
			}
			ready, msg := mockenv.Ready(uu)
			if !ready && strings.Contains(msg, "uniform bucket-level access") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("Ready = %v %q, want the API's refusal", ready, msg)
			}
			time.Sleep(time.Second)
		}
	})
}
