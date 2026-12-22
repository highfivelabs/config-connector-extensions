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
	for kind, s := range dataSamples {
		samples[kind] = struct{ name, getURL string }{s[0], s[1]}
	}
}

// dataSamples is each row's resource name and policy URL, checked against the
// Discovery documents when the rows were written.
var dataSamples = map[string][2]string{
	"BigQueryTable":                  {"projects/p/datasets/y/tables/x", "https://bigquery.googleapis.com/bigquery/v2/projects/p/datasets/y/tables/x:getIamPolicy"},
	"BigQueryRoutine":                {"projects/p/datasets/y/routines/x", "https://bigquery.googleapis.com/bigquery/v2/projects/p/datasets/y/routines/x:getIamPolicy"},
	"BigQueryDataPolicyDataPolicy":   {"projects/p/locations/us-central1/dataPolicies/x", "https://bigquerydatapolicy.googleapis.com/v2/projects/p/locations/us-central1/dataPolicies/x:getIamPolicy"},
	"BigQueryReservationReservation": {"projects/p/locations/us-central1/reservations/x", "https://bigqueryreservation.googleapis.com/v1/projects/p/locations/us-central1/reservations/x:getIamPolicy"},
	"BigtableInstance":               {"projects/p/instances/x", "https://bigtableadmin.googleapis.com/v2/projects/p/instances/x:getIamPolicy"},
	"BigtableTable":                  {"projects/p/instances/y/tables/x", "https://bigtableadmin.googleapis.com/v2/projects/p/instances/y/tables/x:getIamPolicy"},
	"BigtableAuthorizedView":         {"projects/p/instances/y/tables/y/authorizedViews/x", "https://bigtableadmin.googleapis.com/v2/projects/p/instances/y/tables/y/authorizedViews/x:getIamPolicy"},
	"SpannerInstance":                {"projects/p/instances/x", "https://spanner.googleapis.com/v1/projects/p/instances/x:getIamPolicy"},
	"SpannerDatabase":                {"projects/p/instances/y/databases/x", "https://spanner.googleapis.com/v1/projects/p/instances/y/databases/x:getIamPolicy"},
	"DataprocCluster":                {"projects/p/regions/us-central1/clusters/x", "https://dataproc.googleapis.com/v1/projects/p/regions/us-central1/clusters/x:getIamPolicy"},
	"DataprocJob":                    {"projects/p/regions/us-central1/jobs/x", "https://dataproc.googleapis.com/v1/projects/p/regions/us-central1/jobs/x:getIamPolicy"},
	"DataprocAutoscalingPolicy":      {"projects/p/locations/us-central1/autoscalingPolicies/x", "https://dataproc.googleapis.com/v1/projects/p/locations/us-central1/autoscalingPolicies/x:getIamPolicy"},
	"DataprocWorkflowTemplate":       {"projects/p/locations/us-central1/workflowTemplates/x", "https://dataproc.googleapis.com/v1/projects/p/locations/us-central1/workflowTemplates/x:getIamPolicy"},
	"DataplexAsset":                  {"projects/p/locations/us-central1/lakes/y/zones/y/assets/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/lakes/y/zones/y/assets/x:getIamPolicy"},
	"DataplexTask":                   {"projects/p/locations/us-central1/lakes/y/tasks/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/lakes/y/tasks/x:getIamPolicy"},
	"DataplexEntryGroup":             {"projects/p/locations/us-central1/entryGroups/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/entryGroups/x:getIamPolicy"},
	"DataplexEntryType":              {"projects/p/locations/us-central1/entryTypes/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/entryTypes/x:getIamPolicy"},
	"DataplexGlossary":               {"projects/p/locations/us-central1/glossaries/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/glossaries/x:getIamPolicy"},
	"DataplexDataTaxonomy":           {"projects/p/locations/us-central1/dataTaxonomies/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/dataTaxonomies/x:getIamPolicy"},
	"DataplexDataProduct":            {"projects/p/locations/us-central1/dataProducts/x", "https://dataplex.googleapis.com/v1/projects/p/locations/us-central1/dataProducts/x:getIamPolicy"},
	"DataCatalogTaxonomy":            {"projects/p/locations/us-central1/taxonomies/x", "https://datacatalog.googleapis.com/v1/projects/p/locations/us-central1/taxonomies/x:getIamPolicy"},
	"DataCatalogPolicyTag":           {"projects/p/locations/us-central1/taxonomies/y/policyTags/x", "https://datacatalog.googleapis.com/v1/projects/p/locations/us-central1/taxonomies/y/policyTags/x:getIamPolicy"},
	"DataFusionInstance":             {"projects/p/locations/us-central1/instances/x", "https://datafusion.googleapis.com/v1/projects/p/locations/us-central1/instances/x:getIamPolicy"},
	"MetastoreService":               {"projects/p/locations/us-central1/services/x", "https://metastore.googleapis.com/v1/projects/p/locations/us-central1/services/x:getIamPolicy"},
	"MetastoreFederation":            {"projects/p/locations/us-central1/federations/x", "https://metastore.googleapis.com/v1/projects/p/locations/us-central1/federations/x:getIamPolicy"},
	"HealthcareDataset":              {"projects/p/locations/us-central1/datasets/x", "https://healthcare.googleapis.com/v1/projects/p/locations/us-central1/datasets/x:getIamPolicy"},
	"HealthcareDICOMStore":           {"projects/p/locations/us-central1/datasets/y/dicomStores/x", "https://healthcare.googleapis.com/v1/projects/p/locations/us-central1/datasets/y/dicomStores/x:getIamPolicy"},
	"HealthcareFHIRStore":            {"projects/p/locations/us-central1/datasets/y/fhirStores/x", "https://healthcare.googleapis.com/v1/projects/p/locations/us-central1/datasets/y/fhirStores/x:getIamPolicy"},
	"HealthcareHL7V2Store":           {"projects/p/locations/us-central1/datasets/y/hl7V2Stores/x", "https://healthcare.googleapis.com/v1/projects/p/locations/us-central1/datasets/y/hl7V2Stores/x:getIamPolicy"},
	"HealthcareConsentStore":         {"projects/p/locations/us-central1/datasets/y/consentStores/x", "https://healthcare.googleapis.com/v1/projects/p/locations/us-central1/datasets/y/consentStores/x:getIamPolicy"},
	"BigLakeCatalog":                 {"projects/p/catalogs/x", "https://biglake.googleapis.com/v1/projects/p/catalogs/x:getIamPolicy"},
	"BigLakeNamespace":               {"projects/p/catalogs/y/namespaces/x", "https://biglake.googleapis.com/v1/projects/p/catalogs/y/namespaces/x:getIamPolicy"},
	"BigLakeTable":                   {"projects/p/catalogs/y/namespaces/y/tables/x", "https://biglake.googleapis.com/v1/projects/p/catalogs/y/namespaces/y/tables/x:getIamPolicy"},
}
