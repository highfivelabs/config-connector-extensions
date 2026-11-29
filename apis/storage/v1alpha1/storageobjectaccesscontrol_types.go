// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	storagev1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/storage/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/common/v1alpha1"
)

var StorageObjectAccessControlGVK = GroupVersion.WithKind("StorageObjectAccessControl")

// StorageObjectAccessControlSpec is one entry of a Cloud Storage object's
// access control list: an entity and its role on the object.
// +kubebuilder:validation:XValidation:rule="has(self.object) != has(self.objectRef)",message="exactly one of object and objectRef is required"
type StorageObjectAccessControlSpec struct {
	// The bucket the object is in. Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="bucketRef is immutable"
	BucketRef *storagev1beta1.StorageBucketRef `json:"bucketRef"`

	// The object's name, which may contain "/" (for example
	// "config/app.yaml"). Immutable. Set object or objectRef, not both.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="object is immutable"
	Object *string `json:"object,omitempty"`

	// A StorageBucketObject (this repository's kind) in place of object:
	// external (projects/_/buckets/{bucket}/objects/{name}, or the object's
	// name), or the name (and namespace) of a StorageBucketObject object,
	// whose bucket must be bucketRef's. Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="objectRef is immutable"
	ObjectRef *commonv1alpha1.ResourceRef `json:"objectRef,omitempty"`

	// The entity the entry is for, and its ID: user-{email}, group-{email},
	// domain-{domain}, project-{team}-{projectNumber} (team owners, editors
	// or viewers), allUsers or allAuthenticatedUsers. Immutable.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="entity is immutable"
	Entity string `json:"entity"`

	// The entity's access to the object: OWNER or READER.
	// +required
	// +kubebuilder:validation:Enum=OWNER;READER
	Role string `json:"role"`
}

type StorageObjectAccessControlStatus struct {
	/* Conditions represent the latest available observations of the
	   object's current state. */
	Conditions []v1alpha1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the generation of the resource that was most recently observed by the Config Connector controller. If this is equal to metadata.generation, then that means that the current reported status reflects the most recent desired state of the resource.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`

	// The entry, as projects/_/buckets/{bucket}/objects/{name}/acl/{entity}.
	ExternalRef *string `json:"externalRef,omitempty"`

	// ObservedState is the state of the entry as most recently observed in GCP.
	ObservedState *StorageObjectAccessControlObservedState `json:"observedState,omitempty"`
}

type StorageObjectAccessControlObservedState struct {
	// The ID of the entity, if any.
	EntityID *string `json:"entityId,omitempty"`

	// The domain of a domain- entity.
	Domain *string `json:"domain,omitempty"`

	// The email of a user- or group- entity.
	Email *string `json:"email,omitempty"`

	// The project team of a project- entity.
	ProjectTeam *StorageObjectAccessControlProjectTeam `json:"projectTeam,omitempty"`

	// The entry's HTTP 1.1 entity tag.
	Etag *string `json:"etag,omitempty"`

	// The content generation of the object the entry applies to.
	Generation *int64 `json:"generation,omitempty"`
}

type StorageObjectAccessControlProjectTeam struct {
	// The project number.
	ProjectNumber *string `json:"projectNumber,omitempty"`

	// The team: owners, editors or viewers.
	Team *string `json:"team,omitempty"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:resource:categories=gcp;hfl,shortName=hflstorageobjectaccesscontrol;hflstorageobjectaccesscontrols
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels="gcp.hfl.dev/gap=true"
// +kubebuilder:printcolumn:name="Age",JSONPath=".metadata.creationTimestamp",type="date"
// +kubebuilder:printcolumn:name="Ready",JSONPath=".status.conditions[?(@.type=='Ready')].status",type="string",description="When 'True', the most recent reconcile of the resource succeeded"
// +kubebuilder:printcolumn:name="Status",JSONPath=".status.conditions[?(@.type=='Ready')].reason",type="string",description="The reason for the value in 'Ready'"
// +kubebuilder:printcolumn:name="Status Age",JSONPath=".status.conditions[?(@.type=='Ready')].lastTransitionTime",type="date",description="The last transition time for the value in 'Status'"

// StorageObjectAccessControl is one entry of a Cloud Storage object's ACL
// (google_storage_object_access_control). The bucket must not have uniform
// bucket-level access, under which the API refuses object ACLs.
type StorageObjectAccessControl struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   StorageObjectAccessControlSpec   `json:"spec,omitempty"`
	Status StorageObjectAccessControlStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// StorageObjectAccessControlList contains a list of StorageObjectAccessControl.
type StorageObjectAccessControlList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StorageObjectAccessControl `json:"items"`
}

func init() {
	SchemeBuilder.Register(&StorageObjectAccessControl{}, &StorageObjectAccessControlList{})
}
