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

// Package controller starts the config-connector-extensions kinds on Config Connector's
// direct-controller reconciler (pkg/controller/direct/directbase) and its
// deletion defender (pkg/controller/deletiondefender), both unchanged. The
// direct reconciler adds the deletion-defender finalizer and will not delete
// until the defender has removed it; the defender abandons the cloud
// resource instead when the kind's CRD itself is being deleted, so an
// uninstall never deletes cloud resources.
// Config Connector chooses its reconcilers from a generated table of its own
// kinds (pkg/controller/resourceconfig/static_config.go) and skips any other
// CRD, so our kinds are registered here instead, in our own manager.
package controller

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/deletiondefender"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/jitter"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	crcontroller "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/manager"

	accesscontextmanagerv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/accesscontextmanager/v1beta1"
	aiplatformv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/aiplatform/v1beta1"
	apigeev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/apigee/v1beta1"
	appenginev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/appengine/v1alpha1"
	artifactregistryv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/artifactregistry/v1beta1"
	assetv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/asset/v1beta1"
	bigqueryv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/bigquery/v1alpha1"
	chroniclev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/chronicle/v1alpha1"
	chroniclev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/chronicle/v1beta1"
	computev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/compute/v1alpha1"
	computev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/compute/v1beta1"
	containerv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/container/v1beta1"
	datacatalogv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/datacatalog/v1beta1"
	dnsv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/dns/v1alpha1"
	dnsv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/dns/v1beta1"
	firestorev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/firestore/v1beta1"
	iamv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/iam/v1alpha1"
	iamv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/iam/v1beta1"
	kmsv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/kms/v1alpha1"
	loggingv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/logging/v1alpha1"
	loggingv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/logging/v1beta1"
	monitoringv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/monitoring/v1alpha1"
	networksecurityv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/networksecurity/v1beta1"
	privatecav1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/privateca/v1alpha1"
	pubsubv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/pubsub/v1alpha1"
	resourcemanagerv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/resourcemanager/v1alpha1"
	runv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/run/v1alpha1"
	runv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/run/v1beta1"
	secretmanagerv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/secretmanager/v1beta1"
	securitycenterv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/securitycenter/v1beta1"
	servicemanagementv1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/servicemanagement/v1alpha1"
	serviceusagev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/serviceusage/v1beta1"
	spannerv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/spanner/v1beta1"
	sqlv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/sql/v1beta1"
	sqladminv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/sqladmin/v1beta1"
	storagev1alpha1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1alpha1"
	storagev1beta1 "github.com/highfivelabs/config-connector-extensions/apis/storage/v1beta1"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/accesscontextmanager"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/aiplatform"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/apigee"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/appengine"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/artifactregistry"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/asset"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/bigquery"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/chronicle"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/compute"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/container"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/datacatalog"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/dns"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/firestore"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/iam"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/kms"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/logging"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/monitoring"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/networksecurity"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/privateca"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/pubsub"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/resourcemanager"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/run"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/secretmanager"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/securitycenter"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/servicemanagement"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/serviceusage"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/spanner"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/sql"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/sqladmin"
	"github.com/highfivelabs/config-connector-extensions/pkg/controller/direct/storage"
	"github.com/highfivelabs/config-connector-extensions/pkg/deleting"
	"github.com/highfivelabs/config-connector-extensions/pkg/reconcilepolicy"
	"github.com/highfivelabs/config-connector-extensions/pkg/slotguard"
)

type kind struct {
	gvk     schema.GroupVersionKind
	crdName string
	model   func(context.Context, *config.ControllerConfig) (directbase.Model, error)
	// labels is where the cloud resource's labels come from, for the slot
	// guard (pkg/slotguard); unset, a CRD with spec.labels means
	// slotguard.Spec, any other none.
	labels slotguard.LabelSource
	// deletes are the kind's exceptions to pkg/deleting's rules.
	deletes deleting.Options
}

// Kinds is every kind config-connector-extensions reconciles.
var Kinds = []kind{
	{gvk: sqlv1beta1.SQLUserGVK, crdName: "sqlusers.sql.gcp.hfl.dev", model: sql.NewSQLUserModel},
	{gvk: sqladminv1beta1.SQLAdminBackupGVK, crdName: "sqladminbackups.sqladmin.gcp.hfl.dev", model: sqladmin.NewSQLAdminBackupModel},
	{gvk: secretmanagerv1beta1.SecretManagerSecretGVK, crdName: "secretmanagersecrets.secretmanager.gcp.hfl.dev", model: secretmanager.NewModel, labels: slotguard.Metadata},
	{gvk: secretmanagerv1beta1.SecretManagerSecretVersionGVK, crdName: "secretmanagersecretversions.secretmanager.gcp.hfl.dev", model: secretmanager.NewSecretVersionModel},
	{gvk: artifactregistryv1beta1.ArtifactRegistryRepositoryGVK, crdName: "artifactregistryrepositories.artifactregistry.gcp.hfl.dev", model: artifactregistry.NewArtifactRegistryRepositoryModel, labels: slotguard.Metadata},
	{gvk: artifactregistryv1beta1.ArtifactRegistryTagGVK, crdName: "artifactregistrytags.artifactregistry.gcp.hfl.dev", model: artifactregistry.NewArtifactRegistryTagModel},
	{gvk: iamv1beta1.IAMWorkloadIdentityPoolNamespaceGVK, crdName: "iamworkloadidentitypoolnamespaces.iam.gcp.hfl.dev", model: iam.NewWorkloadIdentityPoolNamespaceModel},
	{gvk: iamv1beta1.IAMWorkloadIdentityPoolManagedIdentityGVK, crdName: "iamworkloadidentitypoolmanagedidentities.iam.gcp.hfl.dev", model: iam.NewWorkloadIdentityPoolManagedIdentityModel},
	{gvk: iamv1beta1.IAMWorkloadIdentityPoolProviderKeyGVK, crdName: "iamworkloadidentitypoolproviderkeys.iam.gcp.hfl.dev", model: iam.NewWorkloadIdentityPoolProviderKeyModel},
	{gvk: iamv1beta1.IAMBindingGVK, crdName: "iambindings.iam.gcp.hfl.dev", model: iam.NewBindingModel},
	{gvk: iamv1beta1.IAMMemberGVK, crdName: "iammembers.iam.gcp.hfl.dev", model: iam.NewMemberModel},
	{gvk: runv1beta1.RunServiceGVK, crdName: "runservices.run.gcp.hfl.dev", model: run.NewRunServiceModel, labels: slotguard.Spec},
	{gvk: runv1beta1.RunWorkerPoolGVK, crdName: "runworkerpools.run.gcp.hfl.dev", model: run.NewWorkerPoolModel, labels: slotguard.Spec},
	{gvk: runv1alpha1.RunJobGVK, crdName: "runjobs.run.gcp.hfl.dev", model: run.NewRunJobModel, labels: slotguard.Metadata},
	{gvk: runv1alpha1.RunDomainMappingGVK, crdName: "rundomainmappings.run.gcp.hfl.dev", model: run.NewRunDomainMappingModel, labels: slotguard.Spec},
	{gvk: bigqueryv1alpha1.BigQueryDatasetGVK, crdName: "bigquerydatasets.bigquery.gcp.hfl.dev", model: bigquery.NewDatasetModel, labels: slotguard.Metadata},
	{gvk: computev1beta1.ComputeRegionNetworkEndpointGVK, crdName: "computeregionnetworkendpoints.compute.gcp.hfl.dev", model: compute.NewRegionNetworkEndpointModel},
	{gvk: computev1beta1.ComputeNetworkEndpointGVK, crdName: "computenetworkendpoints.compute.gcp.hfl.dev", model: compute.NewComputeNetworkEndpointModel},
	{gvk: computev1beta1.ComputeAutoscalerGVK, crdName: "computeautoscalers.compute.gcp.hfl.dev", model: compute.NewComputeAutoscalerModel},
	{gvk: computev1beta1.ComputeRegionAutoscalerGVK, crdName: "computeregionautoscalers.compute.gcp.hfl.dev", model: compute.NewComputeRegionAutoscalerModel},
	{gvk: computev1beta1.ComputeDiskResourcePolicyAttachmentGVK, crdName: "computediskresourcepolicyattachments.compute.gcp.hfl.dev", model: compute.NewComputeDiskResourcePolicyAttachmentModel},
	{gvk: computev1beta1.ComputeRegionDiskResourcePolicyAttachmentGVK, crdName: "computeregiondiskresourcepolicyattachments.compute.gcp.hfl.dev", model: compute.NewComputeRegionDiskResourcePolicyAttachmentModel},
	{gvk: computev1beta1.ComputeRegionPerInstanceConfigGVK, crdName: "computeregionperinstanceconfigs.compute.gcp.hfl.dev", model: compute.NewComputeRegionPerInstanceConfigModel},
	{gvk: computev1beta1.ComputePerInstanceConfigGVK, crdName: "computeperinstanceconfigs.compute.gcp.hfl.dev", model: compute.NewComputePerInstanceConfigModel},
	{gvk: computev1beta1.ComputeRouterRoutePolicyGVK, crdName: "computerouterroutepolicies.compute.gcp.hfl.dev", model: compute.NewRouterRoutePolicyModel},
	{gvk: computev1beta1.ComputeProjectMetadataItemGVK, crdName: "computeprojectmetadataitems.compute.gcp.hfl.dev", model: compute.NewProjectMetadataItemModel},
	{gvk: storagev1beta1.StorageBucketObjectGVK, crdName: "storagebucketobjects.storage.gcp.hfl.dev", model: storage.NewStorageBucketObjectModel},
	{gvk: storagev1alpha1.StorageObjectAccessControlGVK, crdName: "storageobjectaccesscontrols.storage.gcp.hfl.dev", model: storage.NewStorageObjectAccessControlModel},
	{gvk: computev1beta1.ComputeRegionNetworkFirewallPolicyGVK, crdName: "computeregionnetworkfirewallpolicies.compute.gcp.hfl.dev", model: compute.NewRegionNetworkFirewallPolicyModel},
	{gvk: computev1beta1.ComputeRegionNetworkFirewallPolicyRuleGVK, crdName: "computeregionnetworkfirewallpolicyrules.compute.gcp.hfl.dev", model: compute.NewRegionNetworkFirewallPolicyRuleModel},
	{gvk: computev1beta1.ComputeRegionNetworkFirewallPolicyAssociationGVK, crdName: "computeregionnetworkfirewallpolicyassociations.compute.gcp.hfl.dev", model: compute.NewRegionNetworkFirewallPolicyAssociationModel},
	{gvk: loggingv1beta1.LoggingSettingsGVK, crdName: "loggingsettings.logging.gcp.hfl.dev", model: logging.NewSettingsModel},
	{gvk: loggingv1beta1.LoggingLogSinkGVK, crdName: "logginglogsinks.logging.gcp.hfl.dev", model: logging.NewLogSinkModel},
	{gvk: loggingv1beta1.LoggingBillingAccountSinkGVK, crdName: "loggingbillingaccountsinks.logging.gcp.hfl.dev", model: logging.NewBillingAccountSinkModel},
	{gvk: serviceusagev1beta1.ServiceIdentityGVK, crdName: "serviceidentities.serviceusage.gcp.hfl.dev", model: serviceusage.NewServiceIdentityModel},
	{gvk: computev1alpha1.ComputeProjectDefaultNetworkTierGVK, crdName: "computeprojectdefaultnetworktiers.compute.gcp.hfl.dev", model: compute.NewProjectDefaultNetworkTierModel},
	{gvk: appenginev1alpha1.AppEngineApplicationURLDispatchRulesGVK, crdName: "appengineapplicationurldispatchrules.appengine.gcp.hfl.dev", model: appengine.NewURLDispatchRulesModel},
	{gvk: resourcemanagerv1alpha1.ProjectDefaultServiceAccountsGVK, crdName: "projectdefaultserviceaccounts.resourcemanager.gcp.hfl.dev", model: resourcemanager.NewProjectDefaultServiceAccountsModel},
	{gvk: networksecurityv1beta1.NetworkSecurityAddressGroupGVK, crdName: "networksecurityaddressgroups.networksecurity.gcp.hfl.dev", model: networksecurity.NewAddressGroupModel, labels: slotguard.Spec},
	{gvk: networksecurityv1beta1.NetworkSecuritySecurityProfileGVK, crdName: "networksecuritysecurityprofiles.networksecurity.gcp.hfl.dev", model: networksecurity.NewSecurityProfileModel, labels: slotguard.Spec},
	{gvk: networksecurityv1beta1.NetworkSecuritySecurityProfileGroupGVK, crdName: "networksecuritysecurityprofilegroups.networksecurity.gcp.hfl.dev", model: networksecurity.NewSecurityProfileGroupModel, labels: slotguard.Spec},
	{gvk: computev1beta1.ComputeRouterGVK, crdName: "computerouters.compute.gcp.hfl.dev", model: compute.NewRouterModel},
	{gvk: iamv1beta1.IAMDenyPolicyGVK, crdName: "iamdenypolicies.iam.gcp.hfl.dev", model: iam.NewDenyPolicyModel},
	{gvk: iamv1beta1.IAMPrincipalAccessBoundaryPolicyGVK, crdName: "iamprincipalaccessboundarypolicies.iam.gcp.hfl.dev", model: iam.NewPrincipalAccessBoundaryPolicyModel},
	// Field kinds: a few fields of a Config Connector kind's resource
	// (docs/design.md section 6.6, pattern 2; decision 37).
	{gvk: kmsv1alpha1.KMSCryptoKeyFieldsGVK, crdName: "kmscryptokeyfields.kms.gcp.hfl.dev", model: kms.NewCryptoKeyFieldsModel},
	{gvk: containerv1beta1.ContainerClusterFieldsGVK, crdName: "containerclusterfields.container.gcp.hfl.dev", model: container.NewClusterFieldsModel},
	{gvk: containerv1beta1.ContainerNodePoolFieldsGVK, crdName: "containernodepoolfields.container.gcp.hfl.dev", model: container.NewNodePoolFieldsModel},
	{gvk: computev1alpha1.ComputeServiceAttachmentFieldsGVK, crdName: "computeserviceattachmentfields.compute.gcp.hfl.dev", model: compute.NewServiceAttachmentFieldsModel},
	{gvk: computev1alpha1.ComputeNetworkFieldsGVK, crdName: "computenetworkfields.compute.gcp.hfl.dev", model: compute.NewNetworkFieldsModel},
	{gvk: computev1alpha1.ComputeSubnetworkFieldsGVK, crdName: "computesubnetworkfields.compute.gcp.hfl.dev", model: compute.NewSubnetworkFieldsModel},
	{gvk: dnsv1alpha1.DNSPolicyFieldsGVK, crdName: "dnspolicyfields.dns.gcp.hfl.dev", model: dns.NewPolicyFieldsModel},
	{gvk: loggingv1alpha1.LoggingLogBucketFieldsGVK, crdName: "logginglogbucketfields.logging.gcp.hfl.dev", model: logging.NewLogBucketFieldsModel},
	{gvk: computev1alpha1.ComputeSecurityPolicyFieldsGVK, crdName: "computesecuritypolicyfields.compute.gcp.hfl.dev", model: compute.NewSecurityPolicyFieldsModel},
	{gvk: privatecav1alpha1.PrivateCACAPoolFieldsGVK, crdName: "privatecacapoolfields.privateca.gcp.hfl.dev", model: privateca.NewCAPoolFieldsModel},
	{gvk: privatecav1alpha1.PrivateCACertificateTemplateFieldsGVK, crdName: "privatecacertificatetemplatefields.privateca.gcp.hfl.dev", model: privateca.NewCertificateTemplateFieldsModel},
	{gvk: privatecav1alpha1.PrivateCACertificateAuthorityGVK, crdName: "privatecacertificateauthorities.privateca.gcp.hfl.dev", model: privateca.NewCertificateAuthorityModel, labels: slotguard.Metadata},
	{gvk: iamv1alpha1.IAMPolicyBindingGVK, crdName: "iampolicybindings.iam.gcp.hfl.dev", model: iam.NewPolicyBindingModel},
	{gvk: iamv1beta1.IAMAccessPolicyGVK, crdName: "iamaccesspolicies.iam.gcp.hfl.dev", model: iam.NewAccessPolicyModel},
	{gvk: computev1beta1.ComputeOrganizationSecurityPolicyGVK, crdName: "computeorganizationsecuritypolicies.compute.gcp.hfl.dev", model: compute.NewComputeOrganizationSecurityPolicyModel},
	{gvk: computev1beta1.ComputeOrganizationSecurityPolicyAssociationGVK, crdName: "computeorganizationsecuritypolicyassociations.compute.gcp.hfl.dev", model: compute.NewComputeOrganizationSecurityPolicyAssociationModel},
	{gvk: computev1beta1.ComputeOrganizationSecurityPolicyRuleGVK, crdName: "computeorganizationsecuritypolicyrules.compute.gcp.hfl.dev", model: compute.NewOrganizationSecurityPolicyRuleModel},
	{gvk: computev1beta1.ComputeNetworkFirewallPolicyRuleGVK, crdName: "computenetworkfirewallpolicyrules.compute.gcp.hfl.dev", model: compute.NewNetworkFirewallPolicyRuleModel},
	{gvk: securitycenterv1beta1.SecurityCenterMuteConfigGVK, crdName: "securitycentermuteconfigs.securitycenter.gcp.hfl.dev", model: securitycenter.NewMuteConfigModel},
	{gvk: dnsv1beta1.DNSResponsePolicyGVK, crdName: "dnsresponsepolicies.dns.gcp.hfl.dev", model: dns.NewResponsePolicyModel, labels: slotguard.Metadata},
	{gvk: dnsv1beta1.DNSResponsePolicyRuleGVK, crdName: "dnsresponsepolicyrules.dns.gcp.hfl.dev", model: dns.NewResponsePolicyRuleModel},
	{gvk: computev1beta1.ComputeNetworkFirewallPolicyPacketMirroringRuleGVK, crdName: "computenetworkfirewallpolicypacketmirroringrules.compute.gcp.hfl.dev", model: compute.NewNetworkFirewallPolicyPacketMirroringRuleModel},
	{gvk: computev1alpha1.ComputeFirewallPolicyPacketMirroringRuleGVK, crdName: "computefirewallpolicypacketmirroringrules.compute.gcp.hfl.dev", model: compute.NewFirewallPolicyPacketMirroringRuleModel},
	{gvk: computev1alpha1.ComputeFirewallPolicyRuleGVK, crdName: "computefirewallpolicyrules.compute.gcp.hfl.dev", model: compute.NewFirewallPolicyRuleModel},
	{gvk: computev1alpha1.ComputeRegionSecurityPolicyRuleGVK, crdName: "computeregionsecuritypolicyrules.compute.gcp.hfl.dev", model: compute.NewRegionSecurityPolicyRuleModel},
	{gvk: pubsubv1alpha1.PubSubTopicFieldsGVK, crdName: "pubsubtopicfields.pubsub.gcp.hfl.dev", model: pubsub.NewTopicFieldsModel},
	{gvk: pubsubv1alpha1.PubSubSubscriptionFieldsGVK, crdName: "pubsubsubscriptionfields.pubsub.gcp.hfl.dev", model: pubsub.NewSubscriptionFieldsModel},
	{gvk: storagev1alpha1.StorageBucketFieldsGVK, crdName: "storagebucketfields.storage.gcp.hfl.dev", model: storage.NewStorageBucketFieldsModel},
	{gvk: monitoringv1alpha1.MonitoringUptimeCheckConfigFieldsGVK, crdName: "monitoringuptimecheckconfigfields.monitoring.gcp.hfl.dev", model: monitoring.NewUptimeCheckConfigFieldsModel},
	{gvk: monitoringv1alpha1.MonitoringAlertPolicyFieldsGVK, crdName: "monitoringalertpolicyfields.monitoring.gcp.hfl.dev", model: monitoring.NewAlertPolicyFieldsModel},
	{gvk: accesscontextmanagerv1beta1.AccessContextManagerGCPUserAccessBindingGVK, crdName: "accesscontextmanagergcpuseraccessbindings.accesscontextmanager.gcp.hfl.dev", model: accesscontextmanager.NewGCPUserAccessBindingModel},
	{gvk: computev1beta1.ComputeVPNTunnelGVK, crdName: "computevpntunnels.compute.gcp.hfl.dev", model: compute.NewVPNTunnelModel, labels: slotguard.Spec},
	{gvk: firestorev1beta1.FirestoreBackupScheduleGVK, crdName: "firestorebackupschedules.firestore.gcp.hfl.dev", model: firestore.NewFirestoreBackupScheduleModel},
	{gvk: apigeev1beta1.ApigeeNATAddressGVK, crdName: "apigeenataddresses.apigee.gcp.hfl.dev", model: apigee.NewApigeeNATAddressModel},
	{gvk: spannerv1beta1.SpannerInstanceConfigGVK, crdName: "spannerinstanceconfigs.spanner.gcp.hfl.dev", model: spanner.NewInstanceConfigModel, labels: slotguard.Spec},
	{gvk: datacatalogv1beta1.DataCatalogTagGVK, crdName: "datacatalogtags.datacatalog.gcp.hfl.dev", model: datacatalog.NewTagModel},
	{gvk: aiplatformv1beta1.AIPlatformReasoningEngineGVK, crdName: "aiplatformreasoningengines.aiplatform.gcp.hfl.dev", model: aiplatform.NewAIPlatformReasoningEngineModel, labels: slotguard.Spec},
	{gvk: servicemanagementv1alpha1.EndpointsServiceGVK, crdName: "endpointsservices.servicemanagement.gcp.hfl.dev", model: servicemanagement.NewEndpointsServiceModel},
	{gvk: chroniclev1alpha1.ChronicleRuleDeploymentGVK, crdName: "chronicleruledeployments.chronicle.gcp.hfl.dev", model: chronicle.NewRuleDeploymentModel},
	{gvk: chroniclev1beta1.ChronicleRuleGVK, crdName: "chroniclerules.chronicle.gcp.hfl.dev", model: chronicle.NewRuleModel},
	{gvk: chroniclev1beta1.ChronicleReferenceListGVK, crdName: "chroniclereferencelists.chronicle.gcp.hfl.dev", model: chronicle.NewReferenceListModel},
	{gvk: assetv1beta1.AssetFeedGVK, crdName: "assetfeeds.asset.gcp.hfl.dev", model: asset.NewFeedModel},
}

// AddToScheme adds every config-connector-extensions API group to a scheme.
func AddToScheme(scheme *runtime.Scheme) error {
	for _, add := range []func(*runtime.Scheme) error{
		sqlv1beta1.AddToScheme,
		appenginev1alpha1.AddToScheme,
		sqladminv1beta1.AddToScheme,
		secretmanagerv1beta1.AddToScheme,
		artifactregistryv1beta1.AddToScheme,
		iamv1alpha1.AddToScheme,
		iamv1beta1.AddToScheme,
		runv1alpha1.AddToScheme,
		runv1beta1.AddToScheme,
		computev1alpha1.AddToScheme,
		computev1beta1.AddToScheme,
		dnsv1beta1.AddToScheme,
		firestorev1beta1.AddToScheme,
		apigeev1beta1.AddToScheme,
		spannerv1beta1.AddToScheme,
		datacatalogv1beta1.AddToScheme,
		aiplatformv1beta1.AddToScheme,
		chroniclev1alpha1.AddToScheme,
		chroniclev1beta1.AddToScheme,
		storagev1beta1.AddToScheme,
		storagev1alpha1.AddToScheme,
		loggingv1alpha1.AddToScheme,
		privatecav1alpha1.AddToScheme,
		loggingv1beta1.AddToScheme,
		serviceusagev1beta1.AddToScheme,
		servicemanagementv1alpha1.AddToScheme,
		resourcemanagerv1alpha1.AddToScheme,
		networksecurityv1beta1.AddToScheme,
		securitycenterv1beta1.AddToScheme,
		assetv1beta1.AddToScheme,
		kmsv1alpha1.AddToScheme,
		containerv1beta1.AddToScheme,
		accesscontextmanagerv1beta1.AddToScheme,
		pubsubv1alpha1.AddToScheme,
		bigqueryv1alpha1.AddToScheme,
		storagev1alpha1.AddToScheme,
		monitoringv1alpha1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			return err
		}
	}
	// The discokind kinds' groups (zz_discokinds.go); adding a group twice
	// is harmless.
	for _, add := range discoSchemes {
		if err := add(scheme); err != nil {
			return err
		}
	}
	return nil
}

// Options are the manager's choices that change how every kind reconciles.
type Options struct {
	// Slot is the version slot this manager is (--slot, HFL_SLOT); empty
	// turns the slot guard off (pkg/slotguard).
	Slot string
	// QuotaBackoff is the first wait after the cloud refuses an object's
	// reconcile for quota (HTTP 429, RESOURCE_EXHAUSTED); each refusal in a
	// row doubles it, up to QuotaBackoffMax, with jitter (QuotaWait).
	// Zero means DefaultQuotaBackoff and DefaultQuotaBackoffMax.
	QuotaBackoff, QuotaBackoffMax time.Duration
}

// DefaultQuotaBackoff and DefaultQuotaBackoffMax bound the wait after a
// refusal for quota. The tightest quotas met so far are per minute
// (Dataplex: 10 requests a minute per user and region; IAM
// GetAccessPolicy: 5 a minute per project), so the first wait is a good
// part of a minute and the waits reach several minutes.
const (
	DefaultQuotaBackoff    = 15 * time.Second
	DefaultQuotaBackoffMax = 10 * time.Minute
)

// QuotaWait is the wait before the next try after refusals refusals for
// quota in a row (0 for the first): base doubled each time up to max, half
// of it fixed and half random (so objects refused together do not all try
// again together).
func QuotaWait(base, max time.Duration, refusals int) time.Duration {
	d := base
	for i := 0; i < refusals && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	half := d / 2
	return half + rand.N(d-half+1)
}

// AddToManager adds a direct controller and a deletion defender for every
// kind in Kinds. The kinds' CRDs must be installed.
func AddToManager(ctx context.Context, mgr manager.Manager, cfg *config.ControllerConfig, opts Options) error {
	crds, err := apiextensionsclient.NewForConfig(mgr.GetConfig())
	if err != nil {
		return fmt.Errorf("building apiextensions client: %w", err)
	}
	deps := directbase.Deps{
		// No Terraform service mappings or DCL metadata: the reconcile
		// interval is Config Connector's default, or the object's
		// cnrm.cloud.google.com/reconcile-interval-in-seconds annotation.
		JitterGenerator:    jitter.NewDefaultGenerator(nil, nil),
		SkipNameValidation: cfg.SkipNameValidation,
		// krm.hfl.dev/reconcile-policy and deletion-policy take effect at
		// once when changed (patch 0082).
		TriggerAnnotations: reconcilepolicy.TriggerAnnotations,
	}
	// Every Google client the models build goes through the reconcile
	// policy's fence: an observed object sends reads only, a paused one
	// nothing (pkg/reconcilepolicy).
	cfg, err = reconcilepolicy.Fenced(ctx, cfg)
	if err != nil {
		return err
	}
	quotaBase, quotaMax := opts.QuotaBackoff, opts.QuotaBackoffMax
	if quotaBase <= 0 {
		quotaBase = DefaultQuotaBackoff
	}
	if quotaMax <= 0 {
		quotaMax = DefaultQuotaBackoffMax
	}
	if quotaMax < quotaBase {
		quotaMax = quotaBase
	}
	// A refusal for quota requeues and never marks the object failed
	// (patch 0047).
	deps.QuotaBackoff = func(refusals int) time.Duration { return QuotaWait(quotaBase, quotaMax, refusals) }
	var guard *slotguard.Guard
	if opts.Slot != "" {
		if err := slotguard.Validate(opts.Slot); err != nil {
			return err
		}
		guard = &slotguard.Guard{Slot: opts.Slot, Recorder: mgr.GetEventRecorderFor("config-connector-extensions-slot-guard")}
	}
	for _, k := range Kinds {
		model, err := k.model(ctx, cfg)
		if err != nil {
			return fmt.Errorf("building model for %v: %w", k.gvk, err)
		}
		// Abandon, and a delete of an object never made, resolve nothing
		// (pkg/deleting).
		if model, err = deleting.Wrap(model, k.deletes); err != nil {
			return fmt.Errorf("%v: %w", k.gvk, err)
		}
		crd, err := crds.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, k.crdName, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("reading CRD %s: %w", k.crdName, err)
		}
		if guard != nil {
			if model, err = guard.Wrap(k.gvk, model, LabelSource(k, crd)); err != nil {
				return err
			}
		}
		// Outermost: a paused object sends nothing, not even the slot
		// guard's read; an observed one reads only.
		if model, err = reconcilepolicy.Wrap(k.gvk, model); err != nil {
			return err
		}
		if err := directbase.AddController(mgr, k.gvk, model, deps); err != nil {
			return fmt.Errorf("adding controller for %v: %w", k.gvk, err)
		}
		if err := deletiondefender.Add(mgr, crd, crcontroller.Options{SkipNameValidation: &cfg.SkipNameValidation}); err != nil {
			return fmt.Errorf("adding deletion defender for %v: %w", k.gvk, err)
		}
	}
	return nil
}

// LabelSource is where k's cloud labels come from: the kind's own choice,
// else spec.labels when its CRD (served version) has it, else none.
func LabelSource(k kind, crd *apiextensionsv1.CustomResourceDefinition) slotguard.LabelSource {
	if k.labels != slotguard.None {
		return k.labels
	}
	for _, v := range crd.Spec.Versions {
		if v.Name != k.gvk.Version || v.Schema == nil || v.Schema.OpenAPIV3Schema == nil {
			continue
		}
		// A map: a list of labels (a connection's end user sign-in) has no
		// place for the slot's key and value.
		if l := v.Schema.OpenAPIV3Schema.Properties["spec"].Properties["labels"]; l.AdditionalProperties != nil {
			return slotguard.Spec
		}
	}
	return slotguard.None
}
