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

package v1alpha1

import (
	refs "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	kccrunv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/run/v1beta1"
	k8sv1alpha1 "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var RunDomainMappingGVK = GroupVersion.WithKind("RunDomainMapping")

// RunDomainMappingSpec is a Cloud Run domain mapping: a custom domain
// (the object's name, or resourceID) served by a Cloud Run service, on the
// Cloud Run Admin API v1 (domains.cloudrun.com/v1), as Terraform's
// google_cloud_run_domain_mapping makes it. The API cannot change a
// mapping, so every field is immutable.
// +kubebuilder:validation:XValidation:rule="has(self.routeName) != has(self.routeRef)",message="exactly one of routeName and routeRef is required"
type RunDomainMappingSpec struct {
	// The project the mapping belongs to (its Knative namespace). Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="projectRef is immutable"
	ProjectRef *refs.ProjectRef `json:"projectRef"`

	// The region of the mapping and its service, such as us-central1.
	// Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="location is immutable"
	// +kubebuilder:validation:Pattern=`^[a-z][a-z0-9-]*[0-9]$`
	Location string `json:"location"`

	// The domain to map, such as www.example.com: a domain (or a subdomain
	// of one) the project's owner has verified. If not given, metadata.name
	// is used. Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="resourceID is immutable"
	ResourceID *string `json:"resourceID,omitempty"`

	// The name of the Cloud Run service to serve the domain, in the same
	// project and region. Set routeName or routeRef. Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="routeName is immutable"
	RouteName *string `json:"routeName,omitempty"`

	// The Cloud Run service to serve the domain, in routeName's place:
	// external (projects/{project}/locations/{location}/services/{name}),
	// or the name (and namespace) of a Config Connector RunService object.
	// Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="routeRef is immutable"
	RouteRef *kccrunv1beta1.RunServiceRef `json:"routeRef,omitempty"`

	// How the HTTPS certificate is provisioned: AUTOMATIC (the default, by
	// Google's CA) or NONE. Immutable.
	// +optional
	// +kubebuilder:validation:Enum=NONE;AUTOMATIC
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="certificateMode is immutable"
	CertificateMode *string `json:"certificateMode,omitempty"`

	// Map the domain even if it is mapped already, to another service or
	// in another project. Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="forceOverride is immutable"
	ForceOverride *bool `json:"forceOverride,omitempty"`

	// Labels on the domain mapping (its metadata.labels). Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="labels is immutable"
	Labels map[string]string `json:"labels,omitempty"`

	// Annotations on the domain mapping (its metadata.annotations), such as
	// run.googleapis.com/launch-stage. Immutable.
	// +optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="annotations is immutable"
	Annotations map[string]string `json:"annotations,omitempty"`
}

// RunDomainMappingStatus defines the config connector machine state of RunDomainMapping
type RunDomainMappingStatus struct {
	/* Conditions represent the latest available observations of the
	   object's current state. */
	Conditions []k8sv1alpha1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the generation of the resource that was most recently observed by the Config Connector controller. If this is equal to metadata.generation, then that means that the current reported status reflects the most recent desired state of the resource.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`

	// The mapping's name,
	// projects/{project}/locations/{location}/domainmappings/{domain}.
	ExternalRef *string `json:"externalRef,omitempty"`

	// ObservedState is the state of the resource as most recently observed in GCP.
	ObservedState *RunDomainMappingObservedState `json:"observedState,omitempty"`
}

// RunDomainMappingObservedState is the mapping's status, as the API
// reports it.
type RunDomainMappingObservedState struct {
	// The service the domain is mapped to.
	MappedRouteName *string `json:"mappedRouteName,omitempty"`

	// The DNS records to add at the domain's registrar for the mapping to
	// serve.
	ResourceRecords []RunDomainMappingResourceRecord `json:"resourceRecords,omitempty"`

	// The API's conditions on the mapping: Ready, CertificateProvisioned,
	// DomainRoutable. A mapping is Ready only once its DNS records are in
	// place and its certificate is issued, which can take hours; this
	// object is Ready once the mapping exists.
	Conditions []RunDomainMappingCondition `json:"conditions,omitempty"`
}

// RunDomainMappingResourceRecord is a DNS record the mapping needs.
type RunDomainMappingResourceRecord struct {
	// The record's name relative to the domain (empty for the domain itself).
	Name *string `json:"name,omitempty"`
	// The record's data, such as ghs.googlehosted.com.
	Rrdata *string `json:"rrdata,omitempty"`
	// A, AAAA or CNAME.
	Type *string `json:"type,omitempty"`
}

// RunDomainMappingCondition is one of the API's conditions on the mapping.
type RunDomainMappingCondition struct {
	Type    *string `json:"type,omitempty"`
	Status  *string `json:"status,omitempty"`
	Reason  *string `json:"reason,omitempty"`
	Message *string `json:"message,omitempty"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:resource:categories=gcp;hfl,shortName=hflrundomainmapping;hflrundomainmappings
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels="gcp.hfl.dev/gap=true"
// +kubebuilder:printcolumn:name="Age",JSONPath=".metadata.creationTimestamp",type="date"
// +kubebuilder:printcolumn:name="Ready",JSONPath=".status.conditions[?(@.type=='Ready')].status",type="string",description="When 'True', the most recent reconcile of the resource succeeded"
// +kubebuilder:printcolumn:name="Status",JSONPath=".status.conditions[?(@.type=='Ready')].reason",type="string",description="The reason for the value in 'Ready'"
// +kubebuilder:printcolumn:name="Status Age",JSONPath=".status.conditions[?(@.type=='Ready')].lastTransitionTime",type="date",description="The last transition time for the value in 'Status'"

// RunDomainMapping is the Schema for the RunDomainMapping API
// +k8s:openapi-gen=true
type RunDomainMapping struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// The API cannot change a mapping: the whole spec is immutable, so a
	// field cannot be added or removed after creation either (the
	// per-field rules see only a field set before and after).
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="a domain mapping cannot change: the spec is immutable"
	Spec   RunDomainMappingSpec   `json:"spec,omitempty"`
	Status RunDomainMappingStatus `json:"status,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// RunDomainMappingList contains a list of RunDomainMapping
type RunDomainMappingList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RunDomainMapping `json:"items"`
}

func init() {
	SchemeBuilder.Register(&RunDomainMapping{}, &RunDomainMappingList{})
}
