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

package iampolicy

// AI, data application and other services' resources with an IAM policy.
// Written from each service's Discovery document (version, path and verb).
// Checked for names and URLs (registry_ai_test.go); not yet run against the
// real API.

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func init() {
	register(restrictLocations(numberedByAPI(aiTypes(), "VertexAIDataset", "AIPlatformReasoningEngine")))
}

// restrictLocations lets only a location's name into a row whose location
// becomes part of the host: anything else could send the manager's
// credentials to another host.
func restrictLocations(types []*ResourceType) []*ResourceType {
	for _, t := range types {
		if strings.Contains(t.Host, "{location}") {
			t.Name = regexp.MustCompile(strings.Replace(t.Name.String(),
				"(?P<location>[^/]+)", "(?P<location>[a-z][a-z0-9-]*)", 1))
		}
	}
	return types
}

// numberedByAPI marks the kinds whose ID the API assigns: an object's name
// is never it, so it resolves by name only once its ID is known.
func numberedByAPI(types []*ResourceType, kinds ...string) []*ResourceType {
	for _, t := range types {
		if !slices.Contains(kinds, t.Kind) {
			continue
		}
		from, kind := t.FromObject, t.Kind
		t.FromObject = func(o ObjectParts) (string, error) {
			if _, err := strconv.ParseUint(o.ID, 10, 64); err != nil {
				return "", fmt.Errorf("the %s has no ID yet", kind)
			}
			return from(o)
		}
	}
	return types
}

func aiTypes() []*ResourceType {
	return []*ResourceType{
		pathType("VertexAIDataset", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/datasets/{id}",
			[]schema.GroupVersionKind{cnrm("vertexai", "v1beta1", "VertexAIDataset")}),
		pathType("AIPlatformModel", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/models/{id}",
			[]schema.GroupVersionKind{cnrm("aiplatform", "v1alpha1", "AIPlatformModel")}),
		pathType("AIPlatformReasoningEngine", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/reasoningEngines/{id}",
			[]schema.GroupVersionKind{gvk("aiplatform.gcp.hfl.dev", "v1beta1", "AIPlatformReasoningEngine"), cnrm("aiplatform", "v1alpha1", "AIPlatformReasoningEngine")}),
		pathType("VertexAINotebookRuntimeTemplate", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/notebookRuntimeTemplates/{id}",
			nil),
		pathType("VertexAIFeatureGroup", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/featureGroups/{id}",
			[]schema.GroupVersionKind{cnrm("vertexai", "v1alpha1", "VertexAIFeatureGroup")}),
		pathType("VertexAIFeatureOnlineStore", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/featureOnlineStores/{id}",
			[]schema.GroupVersionKind{cnrm("aiplatform", "v1alpha1", "VertexAIFeatureOnlineStore")}),
		pathType("VertexAIFeatureView", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/featureOnlineStores/{}/featureViews/{id}",
			nil),
		pathType("VertexAIFeaturestore", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/featurestores/{id}",
			[]schema.GroupVersionKind{cnrm("vertexai", "v1alpha1", "VertexAIFeaturestore")}),
		pathType("VertexAIFeaturestoreEntityType", "{location}-aiplatform.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/featurestores/{}/entityTypes/{id}",
			nil),
		pathType("DiscoveryEngineDataStore", "{location}-discoveryengine.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/collections/{}/dataStores/{id}",
			[]schema.GroupVersionKind{cnrm("discoveryengine", "v1alpha1", "DiscoveryEngineDataStore")}),
		pathType("DiscoveryEngineEngine", "{location}-discoveryengine.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/collections/{}/engines/{id}",
			[]schema.GroupVersionKind{cnrm("discoveryengine", "v1alpha1", "DiscoveryEngineEngine")}),
		pathType("NotebookRuntime", "notebooks.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/runtimes/{id}",
			nil),
		pathType("VMwareEnginePrivateCloud", "vmwareengine.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/privateClouds/{id}",
			[]schema.GroupVersionKind{cnrm("vmwareengine", "v1alpha1", "VMwareEnginePrivateCloud")}),
		pathType("VMwareEngineCluster", "vmwareengine.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/privateClouds/{}/clusters/{id}",
			nil),
		pathType("BeyondCorpSecurityGateway", "beyondcorp.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/securityGateways/{id}",
			nil),
		pathType("BeyondCorpSecurityGatewayApplication", "beyondcorp.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/securityGateways/{}/applications/{id}",
			nil),
		pathType("BackupDRManagementServer", "backupdr.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/managementServers/{id}",
			[]schema.GroupVersionKind{gvk("backupdr.gcp.hfl.dev", "v1beta1", "BackupDRManagementServer"), cnrm("backupdr", "v1alpha1", "BackupDRManagementServer")}),
		pathType("ActiveDirectoryDomain", "managedidentities.googleapis.com", "v1", false, false,
			"projects/{project}/locations/global/domains/{id}",
			[]schema.GroupVersionKind{gvk("managedidentities.gcp.hfl.dev", "v1alpha1", "ActiveDirectoryDomain")}),
		pathType("AppHubApplication", "apphub.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/applications/{id}",
			[]schema.GroupVersionKind{cnrm("apphub", "v1beta1", "AppHubApplication")}),
		pathType("InfraManagerDeployment", "config.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/deployments/{id}",
			nil),
		pathType("ConnectorsConnection", "connectors.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/connections/{id}",
			[]schema.GroupVersionKind{cnrm("connectors", "v1alpha1", "ConnectorsConnection")}),
		pathType("DataformFolder", "dataform.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/folders/{id}",
			[]schema.GroupVersionKind{cnrm("dataform", "v1alpha1", "DataformFolder")}),
		pathType("DataformTeamFolder", "dataform.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/teamFolders/{id}",
			[]schema.GroupVersionKind{cnrm("dataform", "v1alpha1", "DataformTeamFolder")}),
		pathType("DataformRepositoryWorkspace", "dataform.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/repositories/{}/workspaces/{id}",
			nil),
		pathType("IdentityPlatformTenant", "identitytoolkit.googleapis.com", "v2", true, false,
			"projects/{project}/tenants/{id}",
			[]schema.GroupVersionKind{cnrm("identityplatform", "v1beta1", "IdentityPlatformTenant")}),
		pathType("BigQueryAnalyticsHubSubscription", "analyticshub.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/subscriptions/{id}",
			nil),
		pathType("ApigeeEnvironment", "apigee.googleapis.com", "v1", false, true,
			"organizations/{}/environments/{id}",
			[]schema.GroupVersionKind{cnrm("apigee", "v1beta1", "ApigeeEnvironment")}),
	}
}
