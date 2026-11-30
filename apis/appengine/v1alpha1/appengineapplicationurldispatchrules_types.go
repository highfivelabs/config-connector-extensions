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

// Written here after the API (appengine v1 apps.patch, dispatchRules) and
// Terraform's google_app_engine_application_url_dispatch_rules (facts
// only): the URL dispatch rules of a project's App Engine application.
// Config Connector has no App Engine application kind; this one owns only
// the application's dispatch rules, on an application that exists, as
// Config Connector's AppEngineServiceSplitTraffic owns a service's split.

import (
	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var AppEngineApplicationURLDispatchRulesGVK = GroupVersion.WithKind("AppEngineApplicationURLDispatchRules")

type AppEngineApplicationURLDispatchRulesSpec struct {
	// Immutable. The project whose App Engine application the rules are
	// set on. The application must exist; this kind never creates it.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="projectRef is immutable"
	ProjectRef *refsv1beta1.ProjectRef `json:"projectRef"`

	// The application's URL dispatch rules, in order: the first rule whose
	// domain and path match a request routes it to its service. An empty
	// list removes every rule. At most 20.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	DispatchRules []AppEngineURLDispatchRule `json:"dispatchRules,omitempty"`
}

// AppEngineURLDispatchRule routes requests whose host and path match to a
// service.
type AppEngineURLDispatchRule struct {
	// The host name the rule matches, or "*" for any; a leading "*." matches
	// subdomains. The host name is not the port. At most 100 characters.
	// +kubebuilder:validation:MaxLength=100
	Domain string `json:"domain"`

	// The path the rule matches, starting with "/"; a trailing "*" matches
	// any suffix. At most 100 characters.
	// +kubebuilder:validation:MaxLength=100
	Path string `json:"path"`

	// The ID of the App Engine service that serves the matching requests,
	// such as default. The service must exist.
	Service string `json:"service"`
}

type AppEngineApplicationURLDispatchRulesStatus struct {
	/* Conditions represent the latest available observations of the
	   object's current state. */
	Conditions []v1alpha1.Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the generation of the resource that was most recently observed by the Config Connector controller. If this is equal to metadata.generation, then that means that the current reported status reflects the most recent desired state of the resource.
	ObservedGeneration *int64 `json:"observedGeneration,omitempty"`

	// The rules' application, as apps/{project}/dispatchRules. The API has
	// no resource name for the rules; this one is ours.
	ExternalRef *string `json:"externalRef,omitempty"`
}

// +genclient
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:resource:categories=gcp;hfl,shortName=hflappengineapplicationurldispatchrules
// +kubebuilder:subresource:status
// +kubebuilder:metadata:labels="gcp.hfl.dev/gap=true"
// +kubebuilder:printcolumn:name="Age",JSONPath=".metadata.creationTimestamp",type="date"
// +kubebuilder:printcolumn:name="Ready",JSONPath=".status.conditions[?(@.type=='Ready')].status",type="string",description="When 'True', the most recent reconcile of the resource succeeded"
// +kubebuilder:printcolumn:name="Status",JSONPath=".status.conditions[?(@.type=='Ready')].reason",type="string",description="The reason for the value in 'Ready'"
// +kubebuilder:printcolumn:name="Status Age",JSONPath=".status.conditions[?(@.type=='Ready')].lastTransitionTime",type="date",description="The last transition time for the value in 'Status'"

// AppEngineApplicationURLDispatchRules is the URL dispatch rules of a
// project's App Engine application.
// +k8s:openapi-gen=true
type AppEngineApplicationURLDispatchRules struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   AppEngineApplicationURLDispatchRulesSpec   `json:"spec,omitempty"`
	Status AppEngineApplicationURLDispatchRulesStatus `json:"status,omitempty"`
}

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// AppEngineApplicationURLDispatchRulesList contains a list of AppEngineApplicationURLDispatchRules.
type AppEngineApplicationURLDispatchRulesList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AppEngineApplicationURLDispatchRules `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AppEngineApplicationURLDispatchRules{}, &AppEngineApplicationURLDispatchRulesList{})
}
