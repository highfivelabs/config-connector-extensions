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

import "testing"

func init() {
	for kind, s := range aiSamples {
		samples[kind] = struct{ name, getURL string }{s[0], s[1]}
	}
}

// aiSamples is each row's resource name and policy URL, checked against the
// Discovery documents when the rows were written.
var aiSamples = map[string][2]string{
	"VertexAIDataset":                      {"projects/p/locations/us-central1/datasets/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/datasets/x:getIamPolicy"},
	"AIPlatformModel":                      {"projects/p/locations/us-central1/models/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/models/x:getIamPolicy"},
	"AIPlatformReasoningEngine":            {"projects/p/locations/us-central1/reasoningEngines/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/reasoningEngines/x:getIamPolicy"},
	"VertexAINotebookRuntimeTemplate":      {"projects/p/locations/us-central1/notebookRuntimeTemplates/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/notebookRuntimeTemplates/x:getIamPolicy"},
	"VertexAIFeatureGroup":                 {"projects/p/locations/us-central1/featureGroups/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/featureGroups/x:getIamPolicy"},
	"VertexAIFeatureOnlineStore":           {"projects/p/locations/us-central1/featureOnlineStores/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/featureOnlineStores/x:getIamPolicy"},
	"VertexAIFeatureView":                  {"projects/p/locations/us-central1/featureOnlineStores/y/featureViews/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/featureOnlineStores/y/featureViews/x:getIamPolicy"},
	"VertexAIFeaturestore":                 {"projects/p/locations/us-central1/featurestores/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/featurestores/x:getIamPolicy"},
	"VertexAIFeaturestoreEntityType":       {"projects/p/locations/us-central1/featurestores/y/entityTypes/x", "https://us-central1-aiplatform.googleapis.com/v1/projects/p/locations/us-central1/featurestores/y/entityTypes/x:getIamPolicy"},
	"DiscoveryEngineDataStore":             {"projects/p/locations/us-central1/collections/y/dataStores/x", "https://us-central1-discoveryengine.googleapis.com/v1/projects/p/locations/us-central1/collections/y/dataStores/x:getIamPolicy"},
	"DiscoveryEngineEngine":                {"projects/p/locations/us-central1/collections/y/engines/x", "https://us-central1-discoveryengine.googleapis.com/v1/projects/p/locations/us-central1/collections/y/engines/x:getIamPolicy"},
	"NotebookRuntime":                      {"projects/p/locations/us-central1/runtimes/x", "https://notebooks.googleapis.com/v1/projects/p/locations/us-central1/runtimes/x:getIamPolicy"},
	"VMwareEnginePrivateCloud":             {"projects/p/locations/us-central1/privateClouds/x", "https://vmwareengine.googleapis.com/v1/projects/p/locations/us-central1/privateClouds/x:getIamPolicy"},
	"VMwareEngineCluster":                  {"projects/p/locations/us-central1/privateClouds/y/clusters/x", "https://vmwareengine.googleapis.com/v1/projects/p/locations/us-central1/privateClouds/y/clusters/x:getIamPolicy"},
	"BeyondCorpSecurityGateway":            {"projects/p/locations/us-central1/securityGateways/x", "https://beyondcorp.googleapis.com/v1/projects/p/locations/us-central1/securityGateways/x:getIamPolicy"},
	"BeyondCorpSecurityGatewayApplication": {"projects/p/locations/us-central1/securityGateways/y/applications/x", "https://beyondcorp.googleapis.com/v1/projects/p/locations/us-central1/securityGateways/y/applications/x:getIamPolicy"},
	"BackupDRManagementServer":             {"projects/p/locations/us-central1/managementServers/x", "https://backupdr.googleapis.com/v1/projects/p/locations/us-central1/managementServers/x:getIamPolicy"},
	"ActiveDirectoryDomain":                {"projects/p/locations/global/domains/x", "https://managedidentities.googleapis.com/v1/projects/p/locations/global/domains/x:getIamPolicy"},
	"AppHubApplication":                    {"projects/p/locations/us-central1/applications/x", "https://apphub.googleapis.com/v1/projects/p/locations/us-central1/applications/x:getIamPolicy"},
	"InfraManagerDeployment":               {"projects/p/locations/us-central1/deployments/x", "https://config.googleapis.com/v1/projects/p/locations/us-central1/deployments/x:getIamPolicy"},
	"ConnectorsConnection":                 {"projects/p/locations/us-central1/connections/x", "https://connectors.googleapis.com/v1/projects/p/locations/us-central1/connections/x:getIamPolicy"},
	"DataformFolder":                       {"projects/p/locations/us-central1/folders/x", "https://dataform.googleapis.com/v1/projects/p/locations/us-central1/folders/x:getIamPolicy"},
	"DataformTeamFolder":                   {"projects/p/locations/us-central1/teamFolders/x", "https://dataform.googleapis.com/v1/projects/p/locations/us-central1/teamFolders/x:getIamPolicy"},
	"DataformRepositoryWorkspace":          {"projects/p/locations/us-central1/repositories/y/workspaces/x", "https://dataform.googleapis.com/v1/projects/p/locations/us-central1/repositories/y/workspaces/x:getIamPolicy"},
	"IdentityPlatformTenant":               {"projects/p/tenants/x", "https://identitytoolkit.googleapis.com/v2/projects/p/tenants/x:getIamPolicy"},
	"BigQueryAnalyticsHubSubscription":     {"projects/p/locations/us-central1/subscriptions/x", "https://analyticshub.googleapis.com/v1/projects/p/locations/us-central1/subscriptions/x:getIamPolicy"},
	"ApigeeEnvironment":                    {"organizations/y/environments/x", "https://apigee.googleapis.com/v1/organizations/y/environments/x:getIamPolicy"},
}

// A regional resource is served from its location's host, a global one from
// the plain host.
func TestLocationPrefixedEndpoint(t *testing.T) {
	rt, _ := Lookup("DiscoveryEngineDataStore")
	for name, want := range map[string]string{
		"projects/p/locations/global/collections/c/dataStores/d": "discoveryengine.googleapis.com",
		"projects/p/locations/eu/collections/c/dataStores/d":     "eu-discoveryengine.googleapis.com",
	} {
		if got := rt.Endpoint(name); got != want {
			t.Errorf("Endpoint(%q) = %q, want %q", name, got, want)
		}
	}
}

// A location in an external name must never choose the API's host.
func TestAILocationCannotNameAHost(t *testing.T) {
	rt, _ := Lookup("VertexAIDataset")
	for _, loc := range []string{"example.com?", "example.com#", "a.example.com", "u@x"} {
		name := "projects/p/locations/" + loc + "/datasets/1"
		if got, err := rt.ResolveExternal(name); err == nil {
			t.Errorf("%q was accepted as %q", name, got)
		}
	}
}

func TestAINumberedByAPI(t *testing.T) {
	rt, _ := Lookup("AIPlatformReasoningEngine")
	o := ObjectParts{Project: "p", Location: "us-central1", ID: "support-agent"}
	if got, err := rt.FromObject(o); err == nil {
		t.Errorf("an engine with no ID gave %q", got)
	}
	o.ID = "123"
	want := "projects/p/locations/us-central1/reasoningEngines/123"
	if got, err := rt.FromObject(o); err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}
