// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// SPDX-License-Identifier: Apache-2.0

// Modified by High Five Labs for config-connector-extensions: copied from
// Config Connector apis/bigquery/v1beta1/bigquerydataset_types.go and
// types.generated.go (UPSTREAM.md), a whole-object kind of ours
// (docs/design.md section 6.6, pattern 3; application queue item 5).
// Changed: the group (bigquery.gcp.hfl.dev) and version (v1alpha1,
// decision 27); written here, with the API's names, the fields Config
// Connector's kind lacks: externalCatalogDatasetOptions,
// externalDatasetReference and linkedDatasetSource (taken from upstream's
// generated types, which no field there reaches), defaultRoundingMode,
// resourceTags and an access entry's condition; CEL for the immutable
// fields (decision 20); the status keeps upstream's fields.

package v1alpha1

import (
	bigqueryv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/bigquery/v1beta1"
	refs "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	k8sv1alpha1 "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var BigQueryDatasetGVK = GroupVersion.WithKind("BigQueryDataset")

// BigQueryDatasetSpec defines the desired state of BigQueryDataset. A
// field left unset is not owned: the dataset keeps what it has (or the
// API's default at create).
// +kcc:spec:proto=google.cloud.bigquery.v2.Dataset
// +kubebuilder:validation:XValidation:rule="!(has(self.linkedDatasetSource) && has(self.externalDatasetReference))",message="a dataset is linked (linkedDatasetSource) or external (externalDatasetReference), not both"
// +kubebuilder:validation:XValidation:rule="has(self.externalDatasetReference) == has(oldSelf.externalDatasetReference)",message="externalDatasetReference cannot be added or removed after create"
// +kubebuilder:validation:XValidation:rule="has(self.linkedDatasetSource) == has(oldSelf.linkedDatasetSource)",message="linkedDatasetSource cannot be added or removed after create"
type BigQueryDatasetSpec struct {
	// Optional. The replicas configured for cross-region replication. The list
	// includes the primary replica matching the dataset's location.
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.replicas
	Replicas []bigqueryv1beta1.DatasetReplica `json:"replicas,omitempty"`

	// Immutable. The BigQueryDataset name. If not given, the metadata.name
	// will be used.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="resourceID is immutable"
	ResourceID *string `json:"resourceID,omitempty"`

	// Immutable. The project that this resource belongs to.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="projectRef is immutable"
	ProjectRef *refs.ProjectRef `json:"projectRef"`

	// Immutable. The geographic location where the dataset should reside.
	// See https://cloud.google.com/bigquery/docs/locations for supported
	// locations. The API's default (US) when unset.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="location is immutable"
	Location *string `json:"location,omitempty"`

	// An array of objects that define dataset access for one or more
	// entities. The list is the whole set: an entry taken off it is
	// removed from the dataset. Leave it out to keep the dataset's own
	// entries; an empty list is refused.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MinItems=1
	Access []Access `json:"access,omitempty"`

	// Optional. Defines the default collation specification of future
	// tables created in the dataset ('und:ci' or '').
	DefaultCollation *string `json:"defaultCollation,omitempty"`

	// The default encryption key for all tables in the dataset.
	DefaultEncryptionConfiguration *bigqueryv1beta1.EncryptionConfiguration `json:"defaultEncryptionConfiguration,omitempty"`

	// The default partition expiration of new time-partitioned tables, in
	// milliseconds.
	DefaultPartitionExpirationMs *int64 `json:"defaultPartitionExpirationMs,omitempty"`

	// Optional. The default lifetime of new tables in the dataset, in
	// milliseconds (at least 3600000).
	DefaultTableExpirationMs *int64 `json:"defaultTableExpirationMs,omitempty"`

	// Optional. The default rounding mode of new tables' and columns'
	// decimal values: ROUND_HALF_AWAY_FROM_ZERO or ROUND_HALF_EVEN.
	// +kubebuilder:validation:Enum=ROUND_HALF_AWAY_FROM_ZERO;ROUND_HALF_EVEN
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.default_rounding_mode
	DefaultRoundingMode *string `json:"defaultRoundingMode,omitempty"`

	// Optional. A user-friendly description of the dataset.
	Description *string `json:"description,omitempty"`

	// Optional. Options for an open source dataset of an external catalog
	// (BigLake metastore): the parameters and the tables' default storage
	// location.
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.external_catalog_dataset_options
	ExternalCatalogDatasetOptions *bigqueryv1beta1.ExternalCatalogDatasetOptions `json:"externalCatalogDatasetOptions,omitempty"`

	// Immutable. Optional. The external source that backs this dataset
	// (a federated dataset) and the connection used to reach it. Taken
	// only at create.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="externalDatasetReference is immutable"
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.external_dataset_reference
	ExternalDatasetReference *bigqueryv1beta1.ExternalDatasetReference `json:"externalDatasetReference,omitempty"`

	// Optional. A descriptive name for the dataset.
	FriendlyName *string `json:"friendlyName,omitempty"`

	// Optional. TRUE if the dataset and its table names are
	// case-insensitive.
	IsCaseInsensitive *bool `json:"isCaseInsensitive,omitempty"`

	// Immutable. Optional. The source dataset of a linked dataset (an
	// Analytics Hub subscription's dataset), by its project number and
	// dataset ID. Taken only at create.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="linkedDatasetSource is immutable"
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.linked_dataset_source
	LinkedDatasetSource *bigqueryv1beta1.LinkedDatasetSource `json:"linkedDatasetSource,omitempty"`

	// Optional. The time travel window in hours, 48 to 168 (the API's
	// default).
	MaxTimeTravelHours *string `json:"maxTimeTravelHours,omitempty"`

	// Optional. The tags bound to the dataset: the namespaced tag key
	// ("{parent}/{key short name}", the parent an organization ID or a
	// project ID) to the tag value's short name.
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.resource_tags
	ResourceTags map[string]string `json:"resourceTags,omitempty"`

	// Optional. The storage billing model: LOGICAL or PHYSICAL.
	StorageBillingModel *string `json:"storageBillingModel,omitempty"`
}

// +kcc:proto=google.cloud.bigquery.v2.Access
type Access struct {
	// An IAM role ID that should be granted to the user, group, or domain
	// specified in this access entry. The API answers the legacy names
	// (OWNER, WRITER, READER) for the basic roles.
	Role *string `json:"role,omitempty"`

	// [Pick one] An email address of a user to grant access to.
	UserByEmail *string `json:"userByEmail,omitempty"`

	// [Pick one] An email address of a Google Group to grant access to.
	GroupByEmail *string `json:"groupByEmail,omitempty"`

	// [Pick one] A domain to grant access to.
	Domain *string `json:"domain,omitempty"`

	// [Pick one] A special group to grant access to: projectOwners,
	// projectReaders, projectWriters or allAuthenticatedUsers.
	SpecialGroup *string `json:"specialGroup,omitempty"`

	// [Pick one] Some other type of member that appears in the IAM Policy
	// but isn't a user, group, domain, or special group.
	IamMember *string `json:"iamMember,omitempty"`

	// [Pick one] A view from a different dataset to grant access to.
	View *bigqueryv1beta1.TableReference `json:"view,omitempty"`

	// [Pick one] A routine from a different dataset to grant access to.
	Routine *bigqueryv1beta1.RoutineReference `json:"routine,omitempty"`

	// [Pick one] A grant authorizing all resources of a particular type in
	// a particular dataset access to this dataset.
	Dataset *bigqueryv1beta1.DatasetAccessEntry `json:"dataset,omitempty"`

	// Optional. The condition of a conditional access binding (IAM
	// Conditions, CEL). Read and written with access policy version 3.
	// +kcc:proto:field=google.cloud.bigquery.v2.Access.condition
	Condition *Expr `json:"condition,omitempty"`
}

// +kcc:proto=google.type.Expr
type Expr struct {
	// Textual representation of an expression in Common Expression
	// Language syntax.
	// +required
	Expression *string `json:"expression"`

	// Optional. Title for the expression.
	Title *string `json:"title,omitempty"`

	// Optional. Description of the expression.
	Description *string `json:"description,omitempty"`

	// Optional. String indicating the location of the expression for error
	// reporting.
	Location *string `json:"location,omitempty"`
}

// BigQueryDatasetStatus defines the config connector machine state of BigQueryDataset
type BigQueryDatasetStatus struct {
	// Output only. The location of the active primary replica.
	PrimaryLocation *string `json:"primaryLocation,omitempty"`

	/* Conditions represent the latest available observations of the
	   object's current state. */
	Conditions []k8sv1alpha1.Condition `json:"conditions,omitempty"`

	// Output only. The time when this dataset was created, in milliseconds
	// since the epoch.
	CreationTime *int64 `json:"creationTime,omitempty"`

	// Output only. A hash of the resource.
	Etag *string `json:"etag,omitempty"`

	// A unique specifier for the BigQueryDataset resource in GCP.
	ExternalRef *string `json:"externalRef,omitempty"`

	// Output only. The date when this dataset was last modified, in
	// milliseconds since the epoch.
	LastModifiedTime *int64 `json:"lastModifiedTime,omitempty"`

	// ObservedGeneration is the generation of the resource that was most recently observed by the Config Connector controller. If this is equal to metadata.generation, then that means that the current reported status reflects the most recent desired state of the resource.
	// +optional
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`

	// Output only. A URL that can be used to access the resource again.
	SelfLink *string `json:"selfLink,omitempty"`

	// ObservedState is the state of the resource as most recently observed in GCP.
	ObservedState *BigQueryDatasetObservedState `json:"observedState,omitempty"`
}

// BigQueryDatasetObservedState is the dataset as most recently read.
type BigQueryDatasetObservedState struct {
	// Output only. The replication state of each configured replica.
	// +kcc:proto:field=google.cloud.bigquery.v2.Dataset.replicas
	Replicas []bigqueryv1beta1.DatasetReplicaObservedState `json:"replicas,omitempty"`

	// The location, the API's default when the spec sets none.
	Location *string `json:"location,omitempty"`

	// Output only. The dataset's type: DEFAULT, LINKED or EXTERNAL.
	Type *string `json:"type,omitempty"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:resource:categories=gcp;hfl,shortName=hflbigquerydataset;hflbigquerydatasets
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels="gcp.hfl.dev/gap=true"
// +kubebuilder:metadata:annotations="gcp.hfl.dev/upstream-kind=bigquery.cnrm.cloud.google.com/BigQueryDataset"
// +kubebuilder:printcolumn:name="Age",JSONPath=".metadata.creationTimestamp",type="date"
// +kubebuilder:printcolumn:name="Ready",JSONPath=".status.conditions[?(@.type=='Ready')].status",type="string",description="When 'True', the most recent reconcile of the resource succeeded"
// +kubebuilder:printcolumn:name="Status",JSONPath=".status.conditions[?(@.type=='Ready')].reason",type="string",description="The reason for the value in 'Ready'"
// +kubebuilder:printcolumn:name="Status Age",JSONPath=".status.conditions[?(@.type=='Ready')].lastTransitionTime",type="date",description="The last transition time for the value in 'Status'"

// BigQueryDataset is a BigQuery dataset this object owns whole: Config
// Connector's BigQueryDataset with the fields it lacks. The dataset's
// labels are metadata.labels, as upstream's.
// +k8s:openapi-gen=true
type BigQueryDataset struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   BigQueryDatasetSpec   `json:"spec,omitempty"`
	Status BigQueryDatasetStatus `json:"status,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// BigQueryDatasetList contains a list of BigQueryDataset
type BigQueryDatasetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []BigQueryDataset `json:"items"`
}

func init() {
	SchemeBuilder.Register(&BigQueryDataset{}, &BigQueryDatasetList{})
}
