// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package storage

// StorageObjectAccessControl: one entity's entry in a Cloud Storage
// object's ACL (google_storage_object_access_control; HFL-909). Written
// here: Config Connector has StorageBucketAccessControl and
// StorageDefaultObjectAccessControl (Terraform-based) and nothing per
// object, on master or in an open pull request (read 2026-11-29). It uses
// the JSON API client, as StorageBucketObject does: objectAccessControls
// insert, get, patch (the role) and delete, the entity being the entry's
// ID.

import (
	"context"
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/common"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/registry"
	api "google.golang.org/api/storage/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	krm "github.com/highfivelabs/config-connector-extensions/apis/storage/v1alpha1"
)

func init() {
	registry.RegisterModel(krm.StorageObjectAccessControlGVK, NewStorageObjectAccessControlModel)
}

func NewStorageObjectAccessControlModel(ctx context.Context, config *config.ControllerConfig) (directbase.Model, error) {
	return &objectACLModel{config: *config}, nil
}

type objectACLModel struct {
	config config.ControllerConfig
}

var _ directbase.Model = &objectACLModel{}

func (m *objectACLModel) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	obj := &krm.StorageObjectAccessControl{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(op.GetUnstructured().Object, obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}
	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}
	svc, err := api.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building storage client: %w", err)
	}
	if ext := direct.ValueOf(obj.Status.ExternalRef); op.IsDeleting() && ext != "" {
		// Deleting an entry that was written: its name is in status, so
		// neither the bucket nor a StorageBucketObject is read (one already
		// gone, everything deleted at once, would hold the delete forever).
		id := &krm.StorageObjectAccessControlIdentity{}
		if err := id.FromExternal(ext); err != nil {
			return nil, err
		}
		return &objectACLAdapter{id: id, svc: svc, desired: obj, deleting: true}, nil
	}
	if err := common.NormalizeReferences(ctx, op.Reader, obj, nil); err != nil {
		return nil, fmt.Errorf("normalizing references: %w", err)
	}
	id, err := obj.GetIdentity(ctx, op.Reader)
	if err != nil {
		if op.IsDeleting() {
			// Never written (no status.externalRef) and its bucket or object
			// cannot be resolved: there is nothing of ours to delete.
			klog.FromContext(ctx).Info("deleting StorageObjectAccessControl without a call", "error", err.Error())
			return &objectACLAdapter{desired: obj}, nil
		}
		return nil, err
	}
	return &objectACLAdapter{id: id.(*krm.StorageObjectAccessControlIdentity), svc: svc, desired: obj}, nil
}

func (m *objectACLModel) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return nil, nil
}

type objectACLAdapter struct {
	id      *krm.StorageObjectAccessControlIdentity
	svc     *api.Service
	desired *krm.StorageObjectAccessControl
	actual  *api.ObjectAccessControl
	// deleting: the object is being deleted, from its status.externalRef.
	deleting bool
}

var _ directbase.Adapter = &objectACLAdapter{}

func (a *objectACLAdapter) Find(ctx context.Context) (bool, error) {
	if a.id == nil {
		return false, nil
	}
	actual, err := a.svc.ObjectAccessControls.Get(a.id.Bucket, a.id.Object, a.id.Entity).Context(ctx).Do()
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		if a.deleting && uniformRefusal(err) {
			// Uniform bucket-level access was turned on after the entry was
			// written: the API no longer reads or applies object ACLs, so
			// there is nothing to take back (HFL-909 review).
			klog.FromContext(ctx).Info("deleting StorageObjectAccessControl without a call: the bucket has uniform bucket-level access", "name", a.id)
			return false, nil
		}
		return false, fmt.Errorf("getting StorageObjectAccessControl %s: %w", a.id, err)
	}
	a.actual = actual
	return true, nil
}

func (a *objectACLAdapter) Create(ctx context.Context, op *directbase.CreateOperation) error {
	klog.FromContext(ctx).V(2).Info("creating StorageObjectAccessControl", "name", a.id)
	got, err := a.svc.ObjectAccessControls.Insert(a.id.Bucket, a.id.Object, &api.ObjectAccessControl{
		Entity: a.id.Entity,
		Role:   a.desired.Spec.Role,
	}).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("creating StorageObjectAccessControl %s: %w", a.id, err)
	}
	return a.updateStatus(ctx, op, got)
}

func (a *objectACLAdapter) Update(ctx context.Context, op *directbase.UpdateOperation) error {
	if a.actual.Role == a.desired.Spec.Role {
		return a.updateStatus(ctx, op, a.actual)
	}
	klog.FromContext(ctx).V(2).Info("updating StorageObjectAccessControl", "name", a.id, "role", a.desired.Spec.Role)
	got, err := a.svc.ObjectAccessControls.Patch(a.id.Bucket, a.id.Object, a.id.Entity, &api.ObjectAccessControl{
		Role: a.desired.Spec.Role,
	}).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("updating StorageObjectAccessControl %s: %w", a.id, err)
	}
	return a.updateStatus(ctx, op, got)
}

func (a *objectACLAdapter) Delete(ctx context.Context, op *directbase.DeleteOperation) (bool, error) {
	if a.id == nil {
		return true, nil
	}
	klog.FromContext(ctx).V(2).Info("deleting StorageObjectAccessControl", "name", a.id)
	if err := a.svc.ObjectAccessControls.Delete(a.id.Bucket, a.id.Object, a.id.Entity).Context(ctx).Do(); err != nil {
		if direct.IsNotFound(err) {
			// The entry, or the object or bucket with it, is gone.
			return true, nil
		}
		return false, fmt.Errorf("deleting StorageObjectAccessControl %s: %w", a.id, err)
	}
	return true, nil
}

func (a *objectACLAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, nil
}

func (a *objectACLAdapter) updateStatus(ctx context.Context, op directbase.Operation, o *api.ObjectAccessControl) error {
	st := &krm.StorageObjectAccessControlObservedState{
		EntityID: direct.LazyPtr(o.EntityId),
		Domain:   direct.LazyPtr(o.Domain),
		Email:    direct.LazyPtr(o.Email),
		Etag:     direct.LazyPtr(o.Etag),
	}
	if o.Generation != 0 {
		st.Generation = direct.LazyPtr(o.Generation)
	}
	if t := o.ProjectTeam; t != nil {
		st.ProjectTeam = &krm.StorageObjectAccessControlProjectTeam{ProjectNumber: direct.LazyPtr(t.ProjectNumber), Team: direct.LazyPtr(t.Team)}
	}
	return op.UpdateStatus(ctx, &krm.StorageObjectAccessControlStatus{
		ExternalRef:   direct.LazyPtr(a.id.String()),
		ObservedState: st,
	}, nil)
}

// uniformRefusal is the API's 400 for an ACL call on a bucket with uniform
// bucket-level access.
func uniformRefusal(err error) bool {
	return direct.HasHTTPCode(err, 400) && strings.Contains(err.Error(), "uniform bucket-level access")
}
