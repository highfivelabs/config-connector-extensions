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

// Data services' resources with an IAM policy. Written from each service's
// Discovery document (version, path and verb). Checked for names and URLs
// (registry_data_test.go); not yet run against the real API.

import "k8s.io/apimachinery/pkg/runtime/schema"

func init() { register(dataTypes()) }

func dataTypes() []*ResourceType {
	return []*ResourceType{
		pathType("BigQueryTable", "bigquery.googleapis.com", "bigquery/v2", true, true,
			"projects/{project}/datasets/{}/tables/{id}",
			[]schema.GroupVersionKind{cnrm("bigquery", "v1beta1", "BigQueryTable")}),
		pathType("BigQueryRoutine", "bigquery.googleapis.com", "bigquery/v2", true, false,
			"projects/{project}/datasets/{}/routines/{id}",
			[]schema.GroupVersionKind{cnrm("bigquery", "v1beta1", "BigQueryRoutine")}),
		pathType("BigQueryDataPolicyDataPolicy", "bigquerydatapolicy.googleapis.com", "v2", true, false,
			"projects/{project}/locations/{location}/dataPolicies/{id}",
			[]schema.GroupVersionKind{cnrm("bigquerydatapolicy", "v1alpha1", "BigQueryDataPolicyDataPolicy")}),
		pathType("BigQueryReservationReservation", "bigqueryreservation.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/reservations/{id}",
			[]schema.GroupVersionKind{cnrm("bigqueryreservation", "v1beta1", "BigQueryReservationReservation")}),
		pathType("BigtableInstance", "bigtableadmin.googleapis.com", "v2", true, true,
			"projects/{project}/instances/{id}",
			[]schema.GroupVersionKind{cnrm("bigtable", "v1beta1", "BigtableInstance")}),
		pathType("BigtableTable", "bigtableadmin.googleapis.com", "v2", true, true,
			"projects/{project}/instances/{}/tables/{id}",
			[]schema.GroupVersionKind{cnrm("bigtable", "v1beta1", "BigtableTable")}),
		pathType("BigtableAuthorizedView", "bigtableadmin.googleapis.com", "v2", true, false,
			"projects/{project}/instances/{}/tables/{}/authorizedViews/{id}",
			[]schema.GroupVersionKind{cnrm("bigtable", "v1alpha1", "BigtableAuthorizedView")}),
		pathType("SpannerInstance", "spanner.googleapis.com", "v1", true, true,
			"projects/{project}/instances/{id}",
			[]schema.GroupVersionKind{cnrm("spanner", "v1beta1", "SpannerInstance")}),
		pathType("SpannerDatabase", "spanner.googleapis.com", "v1", true, true,
			"projects/{project}/instances/{}/databases/{id}",
			[]schema.GroupVersionKind{cnrm("spanner", "v1beta1", "SpannerDatabase")}),
		pathType("DataprocCluster", "dataproc.googleapis.com", "v1", true, true,
			"projects/{project}/regions/{location}/clusters/{id}",
			[]schema.GroupVersionKind{cnrm("dataproc", "v1beta1", "DataprocCluster")}),
		pathType("DataprocJob", "dataproc.googleapis.com", "v1", true, false,
			"projects/{project}/regions/{location}/jobs/{id}",
			nil),
		pathType("DataprocAutoscalingPolicy", "dataproc.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/autoscalingPolicies/{id}",
			[]schema.GroupVersionKind{cnrm("dataproc", "v1beta1", "DataprocAutoscalingPolicy")}),
		pathType("DataprocWorkflowTemplate", "dataproc.googleapis.com", "v1", true, false,
			"projects/{project}/locations/{location}/workflowTemplates/{id}",
			[]schema.GroupVersionKind{cnrm("dataproc", "v1beta1", "DataprocWorkflowTemplate")}),
		pathType("DataplexAsset", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/lakes/{}/zones/{}/assets/{id}",
			[]schema.GroupVersionKind{gvk("dataplex.gcp.hfl.dev", "v1beta1", "DataplexAsset")}),
		pathType("DataplexTask", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/lakes/{}/tasks/{id}",
			nil),
		pathType("DataplexEntryGroup", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/entryGroups/{id}",
			[]schema.GroupVersionKind{cnrm("dataplex", "v1alpha1", "DataplexEntryGroup")}),
		pathType("DataplexEntryType", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/entryTypes/{id}",
			[]schema.GroupVersionKind{cnrm("dataplex", "v1alpha1", "DataplexEntryType")}),
		pathType("DataplexGlossary", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/glossaries/{id}",
			[]schema.GroupVersionKind{cnrm("dataplex", "v1alpha1", "DataplexGlossary")}),
		pathType("DataplexDataTaxonomy", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/dataTaxonomies/{id}",
			[]schema.GroupVersionKind{cnrm("dataplex", "v1alpha1", "DataplexDataTaxonomy")}),
		pathType("DataplexDataProduct", "dataplex.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/dataProducts/{id}",
			[]schema.GroupVersionKind{cnrm("dataplex", "v1alpha1", "DataplexDataProduct")}),
		pathType("DataCatalogTaxonomy", "datacatalog.googleapis.com", "v1", true, true,
			"projects/{project}/locations/{location}/taxonomies/{id}",
			[]schema.GroupVersionKind{cnrm("datacatalog", "v1beta1", "DataCatalogTaxonomy")}),
		pathType("DataCatalogPolicyTag", "datacatalog.googleapis.com", "v1", true, true,
			"projects/{project}/locations/{location}/taxonomies/{}/policyTags/{id}",
			nil),
		pathType("DataFusionInstance", "datafusion.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/instances/{id}",
			[]schema.GroupVersionKind{cnrm("datafusion", "v1beta1", "DataFusionInstance")}),
		pathType("MetastoreService", "metastore.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/services/{id}",
			[]schema.GroupVersionKind{cnrm("metastore", "v1alpha1", "MetastoreService")}),
		pathType("MetastoreFederation", "metastore.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/federations/{id}",
			[]schema.GroupVersionKind{cnrm("metastore", "v1alpha1", "MetastoreFederation")}),
		pathType("HealthcareDataset", "healthcare.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/datasets/{id}",
			[]schema.GroupVersionKind{cnrm("healthcare", "v1alpha1", "HealthcareDataset")}),
		pathType("HealthcareDICOMStore", "healthcare.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/datasets/{}/dicomStores/{id}",
			nil),
		pathType("HealthcareFHIRStore", "healthcare.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/datasets/{}/fhirStores/{id}",
			nil),
		pathType("HealthcareHL7V2Store", "healthcare.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/datasets/{}/hl7V2Stores/{id}",
			nil),
		pathType("HealthcareConsentStore", "healthcare.googleapis.com", "v1", false, false,
			"projects/{project}/locations/{location}/datasets/{}/consentStores/{id}",
			nil),
		pathType("BigLakeCatalog", "biglake.googleapis.com", "v1", false, false,
			"projects/{project}/catalogs/{id}",
			[]schema.GroupVersionKind{gvk("biglake.gcp.hfl.dev", "v1beta1", "BigLakeCatalog"), cnrm("bigquerybiglake", "v1alpha1", "BigLakeCatalog")}),
		pathType("BigLakeNamespace", "biglake.googleapis.com", "v1", false, false,
			"projects/{project}/catalogs/{}/namespaces/{id}",
			nil),
		pathType("BigLakeTable", "biglake.googleapis.com", "v1", false, false,
			"projects/{project}/catalogs/{}/namespaces/{}/tables/{id}",
			[]schema.GroupVersionKind{cnrm("bigquerybiglake", "v1beta1", "BigLakeTable"), gvk("biglake.gcp.hfl.dev", "v1beta1", "BigLakeTable")}),
	}
}
