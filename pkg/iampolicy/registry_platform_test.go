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

func init() {
	for kind, s := range platformSamples {
		samples[kind] = struct{ name, getURL string }{s[0], s[1]}
	}
}

// platformSamples is each row's resource name and policy URL, checked against the
// Discovery documents when the rows were written.
var platformSamples = map[string][2]string{
	"PubSubSchema":                        {"projects/p/schemas/x", "https://pubsub.googleapis.com/v1/projects/p/schemas/x:getIamPolicy"},
	"PubSubSnapshot":                      {"projects/p/snapshots/x", "https://pubsub.googleapis.com/v1/projects/p/snapshots/x:getIamPolicy"},
	"TasksQueue":                          {"projects/p/locations/us-central1/queues/x", "https://cloudtasks.googleapis.com/v2/projects/p/locations/us-central1/queues/x:getIamPolicy"},
	"EventarcTrigger":                     {"projects/p/locations/us-central1/triggers/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/triggers/x:getIamPolicy"},
	"EventarcChannel":                     {"projects/p/locations/us-central1/channels/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/channels/x:getIamPolicy"},
	"EventarcChannelConnection":           {"projects/p/locations/us-central1/channelConnections/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/channelConnections/x:getIamPolicy"},
	"EventarcPipeline":                    {"projects/p/locations/us-central1/pipelines/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/pipelines/x:getIamPolicy"},
	"EventarcMessageBus":                  {"projects/p/locations/us-central1/messageBuses/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/messageBuses/x:getIamPolicy"},
	"EventarcEnrollment":                  {"projects/p/locations/us-central1/enrollments/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/enrollments/x:getIamPolicy"},
	"EventarcGoogleAPISource":             {"projects/p/locations/us-central1/googleApiSources/x", "https://eventarc.googleapis.com/v1/projects/p/locations/us-central1/googleApiSources/x:getIamPolicy"},
	"GKEHubMembership":                    {"projects/p/locations/us-central1/memberships/x", "https://gkehub.googleapis.com/v1/projects/p/locations/us-central1/memberships/x:getIamPolicy"},
	"GKEHubScope":                         {"projects/p/locations/us-central1/scopes/x", "https://gkehub.googleapis.com/v1/projects/p/locations/us-central1/scopes/x:getIamPolicy"},
	"GKEHubFeature":                       {"projects/p/locations/us-central1/features/x", "https://gkehub.googleapis.com/v1/projects/p/locations/us-central1/features/x:getIamPolicy"},
	"GKEBackupBackupPlan":                 {"projects/p/locations/us-central1/backupPlans/x", "https://gkebackup.googleapis.com/v1/projects/p/locations/us-central1/backupPlans/x:getIamPolicy"},
	"GKEBackupRestorePlan":                {"projects/p/locations/us-central1/restorePlans/x", "https://gkebackup.googleapis.com/v1/projects/p/locations/us-central1/restorePlans/x:getIamPolicy"},
	"NetworkConnectivityHub":              {"projects/p/locations/global/hubs/x", "https://networkconnectivity.googleapis.com/v1/projects/p/locations/global/hubs/x:getIamPolicy"},
	"NetworkConnectivityGroup":            {"projects/p/locations/global/hubs/y/groups/x", "https://networkconnectivity.googleapis.com/v1/projects/p/locations/global/hubs/y/groups/x:getIamPolicy"},
	"NetworkConnectivitySpoke":            {"projects/p/locations/us-central1/spokes/x", "https://networkconnectivity.googleapis.com/v1/projects/p/locations/us-central1/spokes/x:getIamPolicy"},
	"NetworkConnectivityInternalRange":    {"projects/p/locations/us-central1/internalRanges/x", "https://networkconnectivity.googleapis.com/v1/projects/p/locations/us-central1/internalRanges/x:getIamPolicy"},
	"NetworkConnectivityPolicyBasedRoute": {"projects/p/locations/global/policyBasedRoutes/x", "https://networkconnectivity.googleapis.com/v1/projects/p/locations/global/policyBasedRoutes/x:getIamPolicy"},
	"NetworkManagementConnectivityTest":   {"projects/p/locations/global/connectivityTests/x", "https://networkmanagement.googleapis.com/v1/projects/p/locations/global/connectivityTests/x:getIamPolicy"},
	"NetworkSecurityAddressGroup":         {"projects/p/locations/us-central1/addressGroups/x", "https://networksecurity.googleapis.com/v1/projects/p/locations/us-central1/addressGroups/x:getIamPolicy"},
	"NetworkSecurityAuthorizationPolicy":  {"projects/p/locations/us-central1/authorizationPolicies/x", "https://networksecurity.googleapis.com/v1/projects/p/locations/us-central1/authorizationPolicies/x:getIamPolicy"},
	"NetworkSecurityAuthzPolicy":          {"projects/p/locations/us-central1/authzPolicies/x", "https://networksecurity.googleapis.com/v1/projects/p/locations/us-central1/authzPolicies/x:getIamPolicy"},
	"NetworkSecurityClientTLSPolicy":      {"projects/p/locations/us-central1/clientTlsPolicies/x", "https://networksecurity.googleapis.com/v1/projects/p/locations/us-central1/clientTlsPolicies/x:getIamPolicy"},
	"NetworkSecurityServerTLSPolicy":      {"projects/p/locations/us-central1/serverTlsPolicies/x", "https://networksecurity.googleapis.com/v1/projects/p/locations/us-central1/serverTlsPolicies/x:getIamPolicy"},
	"KMSEKMConnection":                    {"projects/p/locations/us-central1/ekmConnections/x", "https://cloudkms.googleapis.com/v1/projects/p/locations/us-central1/ekmConnections/x:getIamPolicy"},
	"KMSImportJob":                        {"projects/p/locations/us-central1/keyRings/y/importJobs/x", "https://cloudkms.googleapis.com/v1/projects/p/locations/us-central1/keyRings/y/importJobs/x:getIamPolicy"},
	"PrivateCACertificateTemplate":        {"projects/p/locations/us-central1/certificateTemplates/x", "https://privateca.googleapis.com/v1/projects/p/locations/us-central1/certificateTemplates/x:getIamPolicy"},
	"CloudDeployCustomTargetType":         {"projects/p/locations/us-central1/customTargetTypes/x", "https://clouddeploy.googleapis.com/v1/projects/p/locations/us-central1/customTargetTypes/x:getIamPolicy"},
	"CloudDeployDeployPolicy":             {"projects/p/locations/us-central1/deployPolicies/x", "https://clouddeploy.googleapis.com/v1/projects/p/locations/us-central1/deployPolicies/x:getIamPolicy"},
	"ContainerAnalysisNote":               {"projects/p/notes/x", "https://containeranalysis.googleapis.com/v1/projects/p/notes/x:getIamPolicy"},
	"SecurityCenterSource":                {"organizations/y/sources/x", "https://securitycenter.googleapis.com/v1/organizations/y/sources/x:getIamPolicy"},
	"ServiceDirectoryNamespace":           {"projects/p/locations/us-central1/namespaces/x", "https://servicedirectory.googleapis.com/v1/projects/p/locations/us-central1/namespaces/x:getIamPolicy"},
	"ServiceDirectoryService":             {"projects/p/locations/us-central1/namespaces/y/services/x", "https://servicedirectory.googleapis.com/v1/projects/p/locations/us-central1/namespaces/y/services/x:getIamPolicy"},
	"DNSManagedZone":                      {"projects/p/managedZones/x", "https://dns.googleapis.com/dns/v1/projects/p/managedZones/x:getIamPolicy"},
	"TagsTagKey":                          {"tagKeys/x", "https://cloudresourcemanager.googleapis.com/v3/tagKeys/x:getIamPolicy"},
	"TagsTagValue":                        {"tagValues/x", "https://cloudresourcemanager.googleapis.com/v3/tagValues/x:getIamPolicy"},
	"RunJob":                              {"projects/p/locations/us-central1/jobs/x", "https://run.googleapis.com/v1/projects/p/locations/us-central1/jobs/x:getIamPolicy"},
	"IAMWorkforcePool":                    {"locations/us-central1/workforcePools/x", "https://iam.googleapis.com/v1/locations/us-central1/workforcePools/x:getIamPolicy"},
	"IAMWorkloadIdentityPool":             {"projects/p/locations/us-central1/workloadIdentityPools/x", "https://iam.googleapis.com/v1/projects/p/locations/us-central1/workloadIdentityPools/x:getIamPolicy"},
}
