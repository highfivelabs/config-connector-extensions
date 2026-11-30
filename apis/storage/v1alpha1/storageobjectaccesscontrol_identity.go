// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"context"
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/k8s-config-connector/apis/common"
	"github.com/GoogleCloudPlatform/k8s-config-connector/apis/common/identity"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	storagev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1beta1"
)

var _ identity.Identity = &StorageObjectAccessControlIdentity{}

// StorageObjectAccessControlIdentity is one entity's entry in one object's
// ACL.
type StorageObjectAccessControlIdentity struct {
	Bucket, Object, Entity string
}

func (i *StorageObjectAccessControlIdentity) String() string {
	return "projects/_/buckets/" + i.Bucket + "/objects/" + i.Object + "/acl/" + i.Entity
}

// FromExternal parses projects/_/buckets/{bucket}/objects/{name}/acl/{entity};
// the object's name may hold slashes, an entity never does.
func (i *StorageObjectAccessControlIdentity) FromExternal(ref string) error {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(ref, "/"), "projects/_/buckets/")
	bucket, rest, ok2 := strings.Cut(rest, "/objects/")
	j := strings.LastIndex(rest, "/acl/")
	if !ok || !ok2 || j <= 0 || bucket == "" || j+len("/acl/") == len(rest) {
		return fmt.Errorf("format of StorageObjectAccessControl external=%q was not known (use projects/_/buckets/{{bucket}}/objects/{{name}}/acl/{{entity}})", ref)
	}
	*i = StorageObjectAccessControlIdentity{Bucket: bucket, Object: rest[:j], Entity: rest[j+len("/acl/"):]}
	return nil
}

// GetIdentity resolves the bucket and the object (spec.object, or
// spec.objectRef to a StorageBucketObject) and refuses a change of either
// once status.externalRef is set.
func (obj *StorageObjectAccessControl) GetIdentity(ctx context.Context, reader client.Reader) (identity.Identity, error) {
	ref := obj.Spec.BucketRef
	if ref == nil {
		return nil, fmt.Errorf("spec.bucketRef is required")
	}
	if err := ref.Normalize(ctx, reader, obj.GetNamespace()); err != nil {
		return nil, err
	}
	bucket := ref.External[strings.LastIndex(ref.External, "/")+1:]
	object, err := obj.objectName(ctx, reader, bucket)
	if err != nil {
		return nil, err
	}
	if obj.Spec.Entity == "" || strings.Contains(obj.Spec.Entity, "/") {
		return nil, fmt.Errorf("spec.entity %q is not an entity (user-EMAIL, group-EMAIL, domain-DOMAIN, project-TEAM-NUMBER, allUsers, allAuthenticatedUsers)", obj.Spec.Entity)
	}
	id := &StorageObjectAccessControlIdentity{Bucket: bucket, Object: object, Entity: obj.Spec.Entity}
	if externalRef := common.ValueOf(obj.Status.ExternalRef); externalRef != "" && externalRef != id.String() {
		return nil, fmt.Errorf("cannot change StorageObjectAccessControl identity (old=%q, new=%q)", externalRef, id.String())
	}
	return id, nil
}

func (obj *StorageObjectAccessControl) objectName(ctx context.Context, reader client.Reader, bucket string) (string, error) {
	s := obj.Spec
	switch {
	case s.Object != nil && s.ObjectRef != nil:
		return "", fmt.Errorf("set spec.object or spec.objectRef, not both")
	case s.Object != nil:
		if *s.Object == "" {
			return "", fmt.Errorf("spec.object is empty")
		}
		return *s.Object, nil
	case s.ObjectRef == nil:
		return "", fmt.Errorf("spec.object or spec.objectRef is required")
	}
	r := s.ObjectRef
	ext := r.External
	switch {
	case ext != "" && r.Name != "":
		return "", fmt.Errorf("spec.objectRef: set external or name, not both")
	case ext == "" && r.Name == "":
		return "", fmt.Errorf("spec.objectRef: set external, or name (and namespace)")
	case r.Name != "":
		ns := r.Namespace
		if ns == "" {
			ns = obj.GetNamespace()
		}
		u := &unstructured.Unstructured{}
		u.SetGroupVersionKind(storagev1beta1.StorageBucketObjectGVK)
		if err := reader.Get(ctx, types.NamespacedName{Namespace: ns, Name: r.Name}, u); err != nil {
			return "", fmt.Errorf("reading referenced StorageBucketObject %s/%s: %w", ns, r.Name, err)
		}
		ext, _, _ = unstructured.NestedString(u.Object, "status", "externalRef")
		if ext == "" {
			return "", fmt.Errorf("referenced StorageBucketObject %s/%s is not ready (no status.externalRef)", ns, r.Name)
		}
	}
	if !strings.HasPrefix(ext, "projects/_/buckets/") {
		// The object's name itself.
		return ext, nil
	}
	oid := &storagev1beta1.StorageBucketObjectIdentity{}
	if err := oid.FromExternal(ext); err != nil {
		return "", fmt.Errorf("spec.objectRef: %w", err)
	}
	if oid.Bucket != bucket {
		return "", fmt.Errorf("spec.objectRef: the object %s is in bucket %s, not bucketRef's %s", ext, oid.Bucket, bucket)
	}
	return oid.Object, nil
}
