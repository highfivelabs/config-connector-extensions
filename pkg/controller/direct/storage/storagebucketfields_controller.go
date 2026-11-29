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

package storage

// Written here: StorageBucketFields, a field kind (docs/design.md section
// 6.6, pattern 2; decision 37). Config Connector pull requests #13713 (rpo)
// and #15145 (encryption enforcement) add these fields to Config Connector's
// StorageBucket and are not merged; decision 39 builds them now. The
// bucket is read with buckets.get and written with buckets.patch, which
// changes only the fields a request sends (no update mask).
//
// Config Connector's StorageBucket runs Terraform, whose
// google_storage_bucket update (read at the pin's fork) sends only the
// fields that changed: never rpo (its schema has none at the pin), and
// encryption only when its own default KMS key changes, then as
// {defaultKmsKeyName} alone. So rpo is safe beside it, and encryption is
// the partial case (a node pool's kubeletConfig): ours sends encryption as
// read with only its enforcement configs set, and Config Connector's change
// of its KMS key can reset them until our next reconcile. To be confirmed
// live.
//
// One case is not partial but a fight (found in review): Terraform's
// encryption field is not computed, and it records an encryption with an
// empty key whenever the API answers an encryption object. A StorageBucket
// with no encryption.kmsKeyRef then differs from its spec on every
// reconcile, and Terraform's update sends encryption as null, clearing our
// configs. So encryption is refused for a bucket named by a Config
// Connector StorageBucket that sets no kmsKeyRef (fightsTerraform).

import (
	"context"
	"fmt"
	"strings"

	storagev1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/storage/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	api "google.golang.org/api/storage/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	krm "github.com/highfivelabs/config-connector-extensions/apis/storage/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/fieldkind"
)

// NewStorageBucketFieldsModel is the StorageBucketFields model.
func NewStorageBucketFieldsModel(ctx context.Context, config *config.ControllerConfig) (directbase.Model, error) {
	return &bucketFieldsModel{config: *config}, nil
}

type bucketFieldsModel struct {
	config config.ControllerConfig
}

var _ directbase.Model = &bucketFieldsModel{}

func (m *bucketFieldsModel) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	obj := &krm.StorageBucketFields{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(op.GetUnstructured().Object, obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}
	ref := obj.Spec.ResourceRef
	if ref == nil || (ref.External == "" && ref.Name == "") {
		return nil, fmt.Errorf("spec.resourceRef needs external or name")
	}
	prev := direct.ValueOf(obj.Status.ExternalRef)
	if fieldkind.Deleting(obj, prev) {
		return fieldkind.Gone{}, nil
	}
	if obj.GetDeletionTimestamp() != nil && prev != "" {
		// Deleting: the bucket is in status; Config Connector's
		// StorageBucket may be gone already.
		ref = &storagev1beta1.StorageBucketRef{External: prev}
	} else {
		r := *ref
		if err := r.Normalize(ctx, op.Reader, obj.GetNamespace()); err != nil {
			return nil, err
		}
		ref = &r
	}
	id := &storagev1beta1.StorageBucketIdentity{}
	if err := id.FromExternal(ref.External); err != nil {
		return nil, err
	}
	if id.Project == "" {
		// gs://{bucket}: bucket names are global, so the project is only
		// for the record.
		id.Project = "_"
	}
	if prev != "" && bucketOf(prev) != id.Bucket {
		return nil, fmt.Errorf("cannot change the bucket of StorageBucketFields (old=%q, new=%q)", prev, id.String())
	}
	if err := fieldkind.CheckSoleOwnerBy(ctx, op.Reader, krm.StorageBucketFieldsGVK, obj, id.String(), sameBucket); err != nil {
		return nil, err
	}
	if obj.Spec.Encryption != nil && obj.GetDeletionTimestamp() == nil && obj.Spec.ResourceRef.Name != "" {
		if err := fightsTerraform(ctx, op.Reader, obj); err != nil {
			return nil, err
		}
	}
	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}
	c, err := api.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building storage client: %w", err)
	}
	return &bucketFieldsAdapter{id: id, gcpClient: c, desired: &obj.Spec}, nil
}

func (m *bucketFieldsModel) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return nil, nil
}

// bucketOf is the bucket name of an externalRef
// (projects/{project}/buckets/{bucket} or gs://{bucket}).
func bucketOf(external string) string {
	if b, ok := strings.CutPrefix(external, "gs://"); ok {
		return b
	}
	_, b, _ := strings.Cut(external, "/buckets/")
	return b
}

// sameBucket: bucket names are global, so two references name the same
// bucket when their names agree, whatever project or form they give.
func sameBucket(a, b string) bool {
	return bucketOf(a) != "" && bucketOf(a) == bucketOf(b)
}

// fightsTerraform refuses encryption enforcement on a bucket whose Config
// Connector StorageBucket sets no encryption.kmsKeyRef: its Terraform update
// would clear the configs on every reconcile (the file's comment).
func fightsTerraform(ctx context.Context, reader client.Reader, obj *krm.StorageBucketFields) error {
	ref := obj.Spec.ResourceRef
	ns := ref.Namespace
	if ns == "" {
		ns = obj.GetNamespace()
	}
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(storagev1beta1.StorageBucketGVK)
	if err := reader.Get(ctx, types.NamespacedName{Namespace: ns, Name: ref.Name}, u); err != nil {
		return fmt.Errorf("reading StorageBucket %s/%s: %w", ns, ref.Name, err)
	}
	if _, found, _ := unstructured.NestedMap(u.Object, "spec", "encryption", "kmsKeyRef"); found {
		return nil
	}
	return fmt.Errorf("StorageBucket %s/%s sets no spec.encryption.kmsKeyRef: its Terraform update would clear encryption enforcement on every reconcile, so StorageBucketFields sets encryption only on a bucket with a default KMS key (docs/kinds/StorageBucketFields.md)", ns, ref.Name)
}

type bucketFieldsAdapter struct {
	id        *storagev1beta1.StorageBucketIdentity
	gcpClient *api.Service
	desired   *krm.StorageBucketFieldsSpec
	actual    *api.Bucket
}

var _ directbase.Adapter = &bucketFieldsAdapter{}

// Find reports whether the bucket exists. A missing one is "not found" so
// that a delete finishes when it is gone; a create then waits (Create).
func (a *bucketFieldsAdapter) Find(ctx context.Context) (bool, error) {
	b, err := a.gcpClient.Buckets.Get(a.id.Bucket).Context(ctx).Do()
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("getting Cloud Storage bucket %s: %w", a.id.Bucket, err)
	}
	a.actual = b
	return true, nil
}

// Create is called only while the bucket does not exist: this kind never
// makes it, so it waits for it.
func (a *bucketFieldsAdapter) Create(ctx context.Context, createOp *directbase.CreateOperation) error {
	return fieldkind.NotFoundError("StorageBucket", a.id.String())
}

// enforcement is one enforcement config of a bucket's encryption: how to
// read the spec's and the API's, and set the API's.
type enforcement struct {
	name string
	spec func(*krm.BucketEncryptionEnforcement) *krm.EncryptionEnforcementConfig
	get  func(*api.BucketEncryption) string
	set  func(*api.BucketEncryption, string)
}

var enforcements = []enforcement{
	{
		name: "googleManagedEncryptionEnforcementConfig",
		spec: func(e *krm.BucketEncryptionEnforcement) *krm.EncryptionEnforcementConfig {
			return e.GoogleManagedEncryptionEnforcementConfig
		},
		get: func(e *api.BucketEncryption) string {
			if e == nil || e.GoogleManagedEncryptionEnforcementConfig == nil {
				return ""
			}
			return e.GoogleManagedEncryptionEnforcementConfig.RestrictionMode
		},
		set: func(e *api.BucketEncryption, mode string) {
			e.GoogleManagedEncryptionEnforcementConfig = &api.BucketEncryptionGoogleManagedEncryptionEnforcementConfig{RestrictionMode: mode}
		},
	},
	{
		name: "customerManagedEncryptionEnforcementConfig",
		spec: func(e *krm.BucketEncryptionEnforcement) *krm.EncryptionEnforcementConfig {
			return e.CustomerManagedEncryptionEnforcementConfig
		},
		get: func(e *api.BucketEncryption) string {
			if e == nil || e.CustomerManagedEncryptionEnforcementConfig == nil {
				return ""
			}
			return e.CustomerManagedEncryptionEnforcementConfig.RestrictionMode
		},
		set: func(e *api.BucketEncryption, mode string) {
			e.CustomerManagedEncryptionEnforcementConfig = &api.BucketEncryptionCustomerManagedEncryptionEnforcementConfig{RestrictionMode: mode}
		},
	},
	{
		name: "customerSuppliedEncryptionEnforcementConfig",
		spec: func(e *krm.BucketEncryptionEnforcement) *krm.EncryptionEnforcementConfig {
			return e.CustomerSuppliedEncryptionEnforcementConfig
		},
		get: func(e *api.BucketEncryption) string {
			if e == nil || e.CustomerSuppliedEncryptionEnforcementConfig == nil {
				return ""
			}
			return e.CustomerSuppliedEncryptionEnforcementConfig.RestrictionMode
		},
		set: func(e *api.BucketEncryption, mode string) {
			e.CustomerSuppliedEncryptionEnforcementConfig = &api.BucketEncryptionCustomerSuppliedEncryptionEnforcementConfig{RestrictionMode: mode}
		},
	},
}

// encryptionAsRead is the bucket's encryption as the API answered it,
// without its output-only times, to send back with ours changed.
func encryptionAsRead(e *api.BucketEncryption) *api.BucketEncryption {
	out := &api.BucketEncryption{}
	if e == nil {
		return out
	}
	out.DefaultKmsKeyName = e.DefaultKmsKeyName
	for _, f := range enforcements {
		if mode := f.get(e); mode != "" {
			f.set(out, mode)
		}
	}
	return out
}

// diff is the changes the spec asks for: the patch body and the names of
// the fields it changes (for the log). An empty list is no change.
func (a *bucketFieldsAdapter) diff() (*api.Bucket, []string) {
	body := &api.Bucket{}
	var changed []string
	if want := direct.ValueOf(a.desired.Rpo); a.desired.Rpo != nil && !sameRpo(want, a.actual.Rpo) {
		body.Rpo = want
		changed = append(changed, "rpo")
	}
	if e := a.desired.Encryption; e != nil {
		enc := encryptionAsRead(a.actual.Encryption)
		encChanged := false
		for _, f := range enforcements {
			c := f.spec(e)
			if c == nil || c.RestrictionMode == nil {
				continue
			}
			if want := *c.RestrictionMode; !sameMode(want, f.get(a.actual.Encryption)) {
				f.set(enc, want)
				encChanged = true
				changed = append(changed, "encryption."+f.name)
			}
		}
		if encChanged {
			body.Encryption = enc
		}
	}
	return body, changed
}

// sameMode: a config the API leaves out restricts nothing.
func sameMode(want, have string) bool {
	if have == "" {
		have = "NotRestricted"
	}
	return want == have
}

// sameRpo: a bucket with no rpo (one region) answers none, which is
// DEFAULT's meaning.
func sameRpo(want, have string) bool {
	if have == "" {
		have = "DEFAULT"
	}
	return want == have
}

func (a *bucketFieldsAdapter) Update(ctx context.Context, updateOp *directbase.UpdateOperation) error {
	body, changed := a.diff()
	if len(changed) > 0 {
		klog.FromContext(ctx).V(2).Info("setting fields of a Cloud Storage bucket", "name", a.id.Bucket, "fields", changed)
		if err := a.patch(ctx, body, changed); err != nil {
			return err
		}
	}
	return a.updateStatus(ctx, updateOp)
}

// patch sends body, which holds only the fields this object changes, on
// the bucket as read: encryption goes back with the default KMS key read,
// so a key Config Connector changed in between must not be written over (a
// 412 retries on the next reconcile, from a new read).
func (a *bucketFieldsAdapter) patch(ctx context.Context, body *api.Bucket, changed []string) error {
	call := a.gcpClient.Buckets.Patch(a.id.Bucket, body)
	if a.actual != nil && a.actual.Metageneration != 0 {
		call = call.IfMetagenerationMatch(a.actual.Metageneration)
	}
	b, err := call.Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("setting %s of Cloud Storage bucket %s: %w", strings.Join(changed, ", "), a.id.Bucket, err)
	}
	a.actual = b
	return nil
}

// Delete turns turbo replication off where this object owns rpo, and
// leaves the encryption enforcement configs: taking a restriction away
// when an object is deleted would widen what the bucket accepts unasked
// (docs/kinds/StorageBucketFields.md). It never deletes the bucket. A
// bucket that is gone is not reached: Find said not found.
func (a *bucketFieldsAdapter) Delete(ctx context.Context, deleteOp *directbase.DeleteOperation) (bool, error) {
	if a.desired.Rpo == nil || sameRpo("DEFAULT", a.actual.Rpo) {
		return true, nil
	}
	klog.FromContext(ctx).V(2).Info("turning turbo replication off for a Cloud Storage bucket", "name", a.id.Bucket)
	if err := a.patch(ctx, &api.Bucket{Rpo: "DEFAULT"}, []string{"rpo"}); err != nil {
		return false, err
	}
	return true, nil
}

func (a *bucketFieldsAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, nil
}

func (a *bucketFieldsAdapter) updateStatus(ctx context.Context, op directbase.Operation) error {
	status := &krm.StorageBucketFieldsStatus{ExternalRef: direct.LazyPtr(a.id.String())}
	if a.actual != nil {
		status.LocationType = direct.LazyPtr(a.actual.LocationType)
	}
	return op.UpdateStatus(ctx, status, nil)
}
