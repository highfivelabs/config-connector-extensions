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

package storage_test

// StorageBucketFields end to end on the fake cloud (pkg/test/mockenv, patch
// 0071) or a real project (docs/live-runs.md). The bucket is the run's own
// (mockenv.Name, with mockenv.Labels), dual-region (NAM4, so that it takes
// turbo replication), empty, and deleted at the end.

import (
	"os"
	"strings"
	"testing"
	"time"

	storagev1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/storage/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	api "google.golang.org/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"

	hflstoragev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

func TestStorageBucketFields(t *testing.T) {
	fgvk := hflstoragev1alpha1.StorageBucketFieldsGVK
	env := mockenv.New(t, namespace)
	gcs, err := api.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	name := mockenv.Name("fields-bucket")
	external := "projects/" + mockenv.Project + "/buckets/" + name
	// The bucket's default KMS key: never read by the fake. Live it must be
	// a key in the bucket's location (NAM4 is in "us") that the project's
	// Cloud Storage service agent may use: E2E_STORAGE_KMS_KEY, or the test
	// skips.
	kmsKey := "projects/" + mockenv.Project + "/locations/us/keyRings/ring/cryptoKeys/key"
	if mockenv.Live() {
		kmsKey = os.Getenv("E2E_STORAGE_KMS_KEY")
		if kmsKey == "" {
			t.Skip("E2E_STORAGE_KMS_KEY is not set: a live bucket with a default KMS key needs one (docs/kinds/StorageBucketFields.md)")
		}
	}
	if _, err := gcs.Buckets.Insert(mockenv.Project, &api.Bucket{Name: name, Location: "NAM4", Labels: mockenv.Labels(), Encryption: &api.BucketEncryption{DefaultKmsKeyName: kmsKey}}).Context(env.Ctx).Do(); err != nil {
		t.Fatalf("creating the bucket: %v", err)
	}
	t.Cleanup(func() {
		if err := gcs.Buckets.Delete(name).Context(env.Ctx).Do(); err != nil && !strings.Contains(err.Error(), "404") {
			t.Errorf("deleting the bucket: %v", err)
		}
	})
	get := func(t *testing.T) *api.Bucket {
		t.Helper()
		b, err := gcs.Buckets.Get(name).Context(env.Ctx).Do()
		if err != nil {
			t.Fatalf("reading the bucket: %v", err)
		}
		return b
	}
	patches := func() int {
		n := 0
		for _, req := range env.Requests() {
			if strings.HasPrefix(req, "PATCH ") && strings.Contains(req, "/b/"+name) {
				n++
			}
		}
		return n
	}
	gmek := func(b *api.Bucket) string {
		if b.Encryption == nil || b.Encryption.GoogleManagedEncryptionEnforcementConfig == nil {
			return ""
		}
		return b.Encryption.GoogleManagedEncryptionEnforcementConfig.RestrictionMode
	}
	csek := func(b *api.Bucket) string {
		if b.Encryption == nil || b.Encryption.CustomerSuppliedEncryptionEnforcementConfig == nil {
			return ""
		}
		return b.Encryption.CustomerSuppliedEncryptionEnforcementConfig.RestrictionMode
	}

	// Config Connector's StorageBucket for it (not reconciled here: read to
	// resolve resourceRef by name), with its default KMS key.
	cc := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"location": "NAM4", "resourceID": name,
		"encryption": map[string]any{"kmsKeyRef": map[string]any{"external": kmsKey}}}}}
	cc.SetGroupVersionKind(storagev1beta1.StorageBucketGVK)
	cc.SetNamespace(namespace)
	cc.SetName("bucket")
	cc.SetAnnotations(map[string]string{"cnrm.cloud.google.com/project-id": mockenv.Project})
	if err := env.Kube.Create(env.Ctx, cc); err != nil {
		t.Fatal(err)
	}

	getObj := func(t *testing.T, n string) *hflstoragev1alpha1.StorageBucketFields {
		t.Helper()
		o := &hflstoragev1alpha1.StorageBucketFields{}
		if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: n}, o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	update := func(t *testing.T, n string, change func(*hflstoragev1alpha1.StorageBucketFields)) {
		t.Helper()
		o := getObj(t, n)
		change(o)
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	resync := func(t *testing.T, n string) {
		t.Helper()
		update(t, n, func(o *hflstoragev1alpha1.StorageBucketFields) {
			o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: time.Now().String()}
		})
	}
	resyncWritesNothing := func(t *testing.T, n string) {
		t.Helper()
		before := patches()
		resync(t, n)
		time.Sleep(3 * time.Second)
		env.WaitReady(fgvk, namespace, n)
		if d := patches() - before; d != 0 {
			t.Errorf("a resync patched the bucket %d times", d)
		}
	}
	settle := func(t *testing.T, n string, ok func(*api.Bucket) bool) {
		t.Helper()
		deadline := time.Now().Add(mockenv.Timeout())
		for !ok(get(t)) {
			if time.Now().After(deadline) {
				t.Fatalf("the bucket did not change: rpo %q, encryption %+v", get(t).Rpo, get(t).Encryption)
			}
			time.Sleep(time.Second)
		}
		env.WaitReady(fgvk, namespace, n)
	}
	newFields := func(n string, ref *storagev1beta1.StorageBucketRef) *hflstoragev1alpha1.StorageBucketFields {
		return &hflstoragev1alpha1.StorageBucketFields{
			ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: n, Labels: mockenv.Labels()},
			Spec:       hflstoragev1alpha1.StorageBucketFieldsSpec{ResourceRef: ref, Rpo: mockenv.Ptr("ASYNC_TURBO")},
		}
	}

	obj := newFields("fields", &storagev1beta1.StorageBucketRef{Name: "bucket"})
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}

	t.Run("create turns turbo replication on, and nothing else", func(t *testing.T) {
		u := env.WaitReady(fgvk, namespace, "fields")
		if ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef"); ref != external {
			t.Errorf("status.externalRef = %q, want %q", ref, external)
		}
		if lt, _, _ := unstructured.NestedString(u.Object, "status", "locationType"); lt != "dual-region" {
			t.Errorf("status.locationType = %q, want dual-region", lt)
		}
		got := get(t)
		if got.Rpo != "ASYNC_TURBO" {
			t.Errorf("rpo = %q, want ASYNC_TURBO", got.Rpo)
		}
		if gmek(got) != "" || csek(got) != "" {
			t.Errorf("encryption = %+v, set though the spec leaves it out", got.Encryption)
		}
	})

	t.Run("a resync writes nothing", func(t *testing.T) {
		resyncWritesNothing(t, "fields")
	})

	t.Run("enforcement is set beside the bucket's own encryption", func(t *testing.T) {
		update(t, "fields", func(o *hflstoragev1alpha1.StorageBucketFields) {
			o.Spec.Encryption = &hflstoragev1alpha1.BucketEncryptionEnforcement{
				CustomerSuppliedEncryptionEnforcementConfig: &hflstoragev1alpha1.EncryptionEnforcementConfig{RestrictionMode: mockenv.Ptr("FullyRestricted")},
				GoogleManagedEncryptionEnforcementConfig:    &hflstoragev1alpha1.EncryptionEnforcementConfig{RestrictionMode: mockenv.Ptr("NotRestricted")},
			}
		})
		// NotRestricted is what a config the API leaves out means, so the
		// controller sends it only over another mode.
		settle(t, "fields", func(b *api.Bucket) bool {
			return csek(b) == "FullyRestricted" && (gmek(b) == "" || gmek(b) == "NotRestricted")
		})
		got := get(t)
		if got.Rpo != "ASYNC_TURBO" {
			t.Errorf("setting encryption changed rpo to %q", got.Rpo)
		}
		if got.Encryption.DefaultKmsKeyName != kmsKey {
			t.Errorf("setting enforcement changed the default KMS key to %q", got.Encryption.DefaultKmsKeyName)
		}
		resyncWritesNothing(t, "fields")
	})

	t.Run("Terraform's patch of other fields keeps them", func(t *testing.T) {
		// What Config Connector's StorageBucket (Terraform) sends when its
		// labels change: those fields, never rpo or encryption.
		labels := map[string]string{"changed-by": "config-connector"}
		for k, v := range mockenv.Labels() {
			labels[k] = v
		}
		if _, err := gcs.Buckets.Patch(name, &api.Bucket{Labels: labels}).Context(env.Ctx).Do(); err != nil {
			t.Fatal(err)
		}
		got := get(t)
		if got.Rpo != "ASYNC_TURBO" || csek(got) != "FullyRestricted" || got.Labels["changed-by"] != "config-connector" {
			t.Errorf("after Terraform's patch: rpo %q, encryption %+v, labels %v", got.Rpo, got.Encryption, got.Labels)
		}
	})

	t.Run("a change from outside is set again", func(t *testing.T) {
		if _, err := gcs.Buckets.Patch(name, &api.Bucket{Rpo: "DEFAULT", Encryption: &api.BucketEncryption{}}).Context(env.Ctx).Do(); err != nil {
			t.Fatal(err)
		}
		resync(t, "fields")
		settle(t, "fields", func(b *api.Bucket) bool { return b.Rpo == "ASYNC_TURBO" && csek(b) == "FullyRestricted" })
	})

	t.Run("the CRD refuses no field and an unknown mode", func(t *testing.T) {
		bad := newFields("bad", &storagev1beta1.StorageBucketRef{External: external})
		bad.Spec.Rpo = nil
		if err := env.Kube.Create(env.Ctx, bad); err == nil || !strings.Contains(err.Error(), "at least one of") {
			t.Errorf("creating no field: %v, want refused", err)
		}
		bad = newFields("bad", &storagev1beta1.StorageBucketRef{External: external})
		bad.Spec.Encryption = &hflstoragev1alpha1.BucketEncryptionEnforcement{
			GoogleManagedEncryptionEnforcementConfig: &hflstoragev1alpha1.EncryptionEnforcementConfig{RestrictionMode: mockenv.Ptr("Sometimes")},
		}
		if err := env.Kube.Create(env.Ctx, bad); err == nil || !strings.Contains(err.Error(), "Unsupported value") {
			t.Errorf("creating an unknown mode: %v, want refused", err)
		}
	})

	t.Run("encryption is refused on a StorageBucket with no KMS key", func(t *testing.T) {
		// Its Terraform update would clear the configs on every reconcile
		// (the controller's comment).
		nokey := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"location": "US", "resourceID": mockenv.Name("no-key")}}}
		nokey.SetGroupVersionKind(storagev1beta1.StorageBucketGVK)
		nokey.SetNamespace(namespace)
		nokey.SetName("no-key")
		nokey.SetAnnotations(map[string]string{"cnrm.cloud.google.com/project-id": mockenv.Project})
		if err := env.Kube.Create(env.Ctx, nokey); err != nil {
			t.Fatal(err)
		}
		n := newFields("no-key", &storagev1beta1.StorageBucketRef{Name: "no-key"})
		n.Spec.Rpo = nil
		n.Spec.Encryption = &hflstoragev1alpha1.BucketEncryptionEnforcement{
			CustomerSuppliedEncryptionEnforcementConfig: &hflstoragev1alpha1.EncryptionEnforcementConfig{RestrictionMode: mockenv.Ptr("FullyRestricted")},
		}
		if err := env.Kube.Create(env.Ctx, n); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(fgvk, namespace, "no-key"); !strings.Contains(msg, "sets no spec.encryption.kmsKeyRef") {
			t.Errorf("Ready message = %q, want encryption refused", msg)
		}
		if err := env.Kube.Delete(env.Ctx, n); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(n)
	})

	t.Run("a second object for the bucket is refused, in either reference form", func(t *testing.T) {
		gs := newFields("gs", &storagev1beta1.StorageBucketRef{External: "gs://" + name})
		if err := env.Kube.Create(env.Ctx, gs); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(fgvk, namespace, "gs"); !strings.Contains(msg, "already sets the fields of") {
			t.Errorf("Ready message = %q, want the gs:// object refused", msg)
		}
		if err := env.Kube.Delete(env.Ctx, gs); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(gs)

		dup := newFields("dup", &storagev1beta1.StorageBucketRef{External: external})
		if err := env.Kube.Create(env.Ctx, dup); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(fgvk, namespace, "dup"); !strings.Contains(msg, "already sets the fields of") {
			t.Errorf("Ready message = %q, want the second object refused", msg)
		}
		if err := env.Kube.Delete(env.Ctx, dup); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(dup)
	})

	t.Run("a missing bucket is waited for, never made", func(t *testing.T) {
		w := newFields("waits", &storagev1beta1.StorageBucketRef{External: "projects/" + mockenv.Project + "/buckets/" + mockenv.Name("never-made")})
		if err := env.Kube.Create(env.Ctx, w); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(fgvk, namespace, "waits"); !strings.Contains(msg, "does not exist yet") {
			t.Errorf("Ready message = %q, want the missing bucket waited for", msg)
		}
		if err := env.Kube.Delete(env.Ctx, w); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(w)
	})

	t.Run("delete turns turbo replication off and keeps enforcement and the bucket", func(t *testing.T) {
		if err := env.Kube.Delete(env.Ctx, obj); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(obj)
		got := get(t)
		if got.Rpo != "DEFAULT" {
			t.Errorf("after delete rpo = %q, want DEFAULT", got.Rpo)
		}
		if csek(got) != "FullyRestricted" {
			t.Errorf("delete changed the enforcement configs: %+v", got.Encryption)
		}
	})

	t.Run("abandon keeps the fields", func(t *testing.T) {
		k := newFields("kept", &storagev1beta1.StorageBucketRef{Name: "bucket"})
		k.Annotations = map[string]string{"cnrm.cloud.google.com/deletion-policy": "abandon"}
		if err := env.Kube.Create(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitReady(fgvk, namespace, "kept")
		if err := env.Kube.Delete(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(k)
		if got := get(t); got.Rpo != "ASYNC_TURBO" {
			t.Errorf("after an abandoning delete rpo = %q", got.Rpo)
		}
	})

	t.Run("a single-region bucket refuses turbo replication", func(t *testing.T) {
		if mockenv.Live() {
			t.Skip("the refusal is the API's; one bucket is enough live")
		}
		region := mockenv.Name("fields-region")
		if _, err := gcs.Buckets.Insert(mockenv.Project, &api.Bucket{Name: region, Location: "us-central1", Labels: mockenv.Labels()}).Context(env.Ctx).Do(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = gcs.Buckets.Delete(region).Context(env.Ctx).Do() })
		r := newFields("region", &storagev1beta1.StorageBucketRef{External: "projects/" + mockenv.Project + "/buckets/" + region})
		if err := env.Kube.Create(env.Ctx, r); err != nil {
			t.Fatal(err)
		}
		if msg := env.WaitNotReady(fgvk, namespace, "region"); !strings.Contains(msg, "RPO") {
			t.Errorf("Ready message = %q, want the API's refusal", msg)
		}
		if err := env.Kube.Delete(env.Ctx, r); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(r)
	})
}
