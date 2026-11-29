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

// StorageBucketFields, a field kind (docs/design.md section 6.6, pattern 2;
// decision 37), written here. Its fields are the ones Config Connector pull
// requests #13713 (rpo) and #15145 (the encryption enforcement configs) add
// to Config Connector's StorageBucket, with the API's names and the values
// the pull requests allow (UPSTREAM.md).

package v1alpha1

import (
	storagev1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/storage/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var StorageBucketFieldsGVK = GroupVersion.WithKind("StorageBucketFields")

// StorageBucketFieldsSpec is the fields of a bucket this object owns. A
// field left unset is not owned: this object never sends it.
// +kubebuilder:validation:XValidation:rule="has(self.rpo) || has(self.encryption)",message="set at least one of rpo and encryption"
type StorageBucketFieldsSpec struct {
	// Immutable. The bucket: Config Connector's StorageBucket by name
	// (storage.cnrm.cloud.google.com), or any bucket by external, as
	// "projects/{{projectID}}/buckets/{{bucketName}}". The bucket must
	// exist; this object never creates or deletes it.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="resourceRef is immutable"
	ResourceRef *storagev1beta1.StorageBucketRef `json:"resourceRef"`

	// The bucket's recovery point objective: ASYNC_TURBO turns on turbo
	// replication, DEFAULT turns it off. Only a dual-region bucket takes
	// ASYNC_TURBO.
	// +optional
	// +kubebuilder:validation:Enum=DEFAULT;ASYNC_TURBO
	Rpo *string `json:"rpo,omitempty"`

	// Which kinds of encryption new objects in the bucket may use. The
	// bucket's default KMS key (Config Connector's encryption.kmsKeyRef)
	// is not owned here; a bucket named by a Config Connector StorageBucket
	// must set one. Deleting this object does not lift these restrictions.
	// +optional
	Encryption *BucketEncryptionEnforcement `json:"encryption,omitempty"`
}

// BucketEncryptionEnforcement is the encryption enforcement configs of a
// bucket.
// +kubebuilder:validation:XValidation:rule="has(self.googleManagedEncryptionEnforcementConfig) || has(self.customerManagedEncryptionEnforcementConfig) || has(self.customerSuppliedEncryptionEnforcementConfig)",message="set at least one enforcement config"
type BucketEncryptionEnforcement struct {
	// Whether new objects may be encrypted with Google-managed encryption
	// keys.
	// +optional
	GoogleManagedEncryptionEnforcementConfig *EncryptionEnforcementConfig `json:"googleManagedEncryptionEnforcementConfig,omitempty"`

	// Whether new objects may be encrypted with customer-managed
	// encryption keys (Cloud KMS).
	// +optional
	CustomerManagedEncryptionEnforcementConfig *EncryptionEnforcementConfig `json:"customerManagedEncryptionEnforcementConfig,omitempty"`

	// Whether new objects may be encrypted with customer-supplied
	// encryption keys.
	// +optional
	CustomerSuppliedEncryptionEnforcementConfig *EncryptionEnforcementConfig `json:"customerSuppliedEncryptionEnforcementConfig,omitempty"`
}

// EncryptionEnforcementConfig restricts one kind of encryption.
type EncryptionEnforcementConfig struct {
	// NotRestricted lets new objects use this kind of encryption;
	// FullyRestricted refuses it.
	// +required
	// +kubebuilder:validation:Enum=NotRestricted;FullyRestricted
	RestrictionMode *string `json:"restrictionMode"`
}

// StorageBucketFieldsStatus defines the observed state.
type StorageBucketFieldsStatus struct {
	/* Conditions represent the latest available observations of the
	   object's current state. */
	Conditions []v1alpha1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the generation of the resource that was most recently observed by the Config Connector controller. If this is equal to metadata.generation, then that means that the current reported status reflects the most recent desired state of the resource.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`

	// The bucket whose fields this object sets, as
	// projects/{project}/buckets/{bucket}.
	ExternalRef *string `json:"externalRef,omitempty"`

	// The bucket's location type as the API answers it (region,
	// dual-region or multi-region).
	LocationType *string `json:"locationType,omitempty"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:resource:categories=gcp;hfl,shortName=hflstoragebucketfields
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels="gcp.hfl.dev/gap=true"
// +kubebuilder:printcolumn:name="Age",JSONPath=".metadata.creationTimestamp",type="date"
// +kubebuilder:printcolumn:name="Ready",JSONPath=".status.conditions[?(@.type=='Ready')].status",type="string",description="When 'True', the most recent reconcile of the resource succeeded"
// +kubebuilder:printcolumn:name="Status",JSONPath=".status.conditions[?(@.type=='Ready')].reason",type="string",description="The reason for the value in 'Ready'"
// +kubebuilder:printcolumn:name="Status Age",JSONPath=".status.conditions[?(@.type=='Ready')].lastTransitionTime",type="date",description="The last transition time for the value in 'Status'"

// StorageBucketFields sets fields of a Cloud Storage bucket that Config
// Connector's StorageBucket has no field for (rpo and the encryption
// enforcement configs), and only those: it patches the bucket with them
// alone. Deleting it turns turbo replication off and leaves the
// enforcement configs (it does not lift a restriction).
// +k8s:openapi-gen=true
type StorageBucketFields struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   StorageBucketFieldsSpec   `json:"spec,omitempty"`
	Status StorageBucketFieldsStatus `json:"status,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// StorageBucketFieldsList contains a list of StorageBucketFields
type StorageBucketFieldsList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StorageBucketFields `json:"items"`
}

func init() {
	SchemeBuilder.Register(&StorageBucketFields{}, &StorageBucketFieldsList{})
}
