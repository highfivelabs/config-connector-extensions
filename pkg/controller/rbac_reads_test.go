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

package controller

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	refs "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
	"github.com/highfivelabs/config-connector-extensions/pkg/iampolicy"
)

const configConnectorSuffix = ".cnrm.cloud.google.com"

// refTypes is what is read for each reference type in a kind's spec that
// does not name its own target (apis/refs Ref.GetGVK). Only Config
// Connector's kinds are listed, each as "group/Kind": an empty list is a
// reference that reads none (the field is the API's own, names one of our
// kinds or a Secret, or has only an external form). A new type fails
// TestManagerRoleReadsEveryConfigConnectorTarget until it is listed here.
var refTypes = map[string][]string{
	// Config Connector's kinds, read by name.
	"compute/v1beta1.AutoscalerTargetRef":                  {"compute/ComputeInstanceGroupManager"},
	"compute/v1beta1.ComputeInstanceGroupManagerRef":       {"compute/ComputeInstanceGroupManager"},
	"compute/v1beta1.ComputeRegionInstanceGroupManagerRef": {"compute/ComputeInstanceGroupManager"},
	"compute/v1beta1.ComputeInterconnectAttachmentRef":     {"compute/ComputeInterconnectAttachment"},
	"compute/v1beta1.ComputeRegionNetworkEndpointGroupRef": {"compute/ComputeRegionNetworkEndpointGroup"},
	"compute/v1beta1.ComputeRouterRef":                     {"compute/ComputeRouter"},
	"refs/v1beta1.ComputeServiceAttachmentRef":             {"compute/ComputeServiceAttachment"},
	"refs/v1beta1.ComputeTargetVPNGatewayRef":              {"compute/ComputeTargetVPNGateway"},
	"compute/v1beta1.ComputeVPNTunnelRef":                  {"compute/ComputeVPNTunnel"},
	"datacatalog/v1alpha1.EntryRef":                        {"datacatalog/DataCatalogEntry"},
	"datacatalog/v1alpha1.TagTemplateRef":                  {"datacatalog/DataCatalogTagTemplate"},
	"spanner/v1alpha1.InstanceConfigRef":                   {"spanner/SpannerInstanceConfig"},
	"refs/v1beta1.IAMServiceAccountRef":                    {"iam/IAMServiceAccount"},
	"iam/v1beta1.IAMWorkloadIdentityPoolRef":               {"iam/IAMWorkloadIdentityPool"},
	"iam/v1beta1.IAMWorkloadIdentityPoolProviderRef":       {"iam/IAMWorkloadIdentityPoolProvider"},
	"iam/v1beta1.IAMLogSinkRef":                            {"logging/LoggingLogSink"},
	"refs/v1beta1.SecretManagerSecretRef":                  {"secretmanager/SecretManagerSecret"},
	"refs/v1beta1.SecretManagerSecretVersionRef":           {"secretmanager/SecretManagerSecretVersion"},
	"vpcaccess/v1beta1.VPCAccessConnectorRef":              {"vpcaccess/VPCAccessConnector"},
	// The kinds pkg/iampolicy's table holds, checked below.
	"iam/v1beta1.IAMResourceReference": nil,
	// Our kinds. The generated kinds' ResourceRefs are read through
	// discokind, below; a hand-written kind that points one at a Config
	// Connector kind needs its group and kind in a literal.
	"common/v1alpha1.ResourceRef":                           nil,
	"compute/v1alpha1.ComputeRegionSecurityPolicyRef":       nil,
	"compute/v1beta1.ComputeRegionNetworkFirewallPolicyRef": nil,
	"iam/v1alpha1.PolicyBindingPolicyRef":                   nil,
	// Secrets.
	"refs/v1beta1/secret.LegacyValueFromSecretKeyRef": nil,
	"storage/v1beta1.KeyRef":                          nil,
	// A wrapper: the reference inside it is walked.
	"aiplatform/v1alpha1.SecretRef":  nil,
	"secretmanager/v1beta1.TopicRef": nil,
	// An external form only: Config Connector has no Organization kind.
	"refs.OrganizationRef":                         nil,
	"accesscontextmanager/v1beta1.OrganizationRef": nil,
	// The API's own fields, which name no Kubernetes object.
	"bigquery/v1beta1.DatasetReference":                                                              nil,
	"bigquery/v1beta1.ExternalDatasetReference":                                                      nil,
	"bigquery/v1beta1.RoutineReference":                                                              nil,
	"bigquery/v1beta1.TableReference":                                                                nil,
	"dataplex/v1beta1.DataplexDataScanGoogleCloudDataplexV1DataQualityRuleTemplateReference":         nil,
	"dlp/v1alpha1.DLPOrganizationDiscoveryConfigGooglePrivacyDlpV2CloudStorageResourceReference":     nil,
	"dlp/v1alpha1.DLPOrganizationDiscoveryConfigGooglePrivacyDlpV2DatabaseResourceReference":         nil,
	"dlp/v1alpha1.DLPOrganizationDiscoveryConfigGooglePrivacyDlpV2OtherCloudSingleResourceReference": nil,
	"dlp/v1alpha1.DLPOrganizationDiscoveryConfigGooglePrivacyDlpV2TableReference":                    nil,
	"dlp/v1alpha1.DLPOrganizationDiscoveryConfigGooglePrivacyDlpV2VertexDatasetResourceReference":    nil,
}

// literalGVK is a Config Connector kind the code names in a literal.
var literalGVK = regexp.MustCompile(`Group:\s*"([a-z0-9]+)\.cnrm\.cloud\.google\.com",\s*Version:\s*"[a-z0-9]+",\s*Kind:\s*"([A-Za-z0-9]+)"`)

// configConnectorTargets is every Config Connector kind the manager may read
// for a reference, with one place that says why.
func configConnectorTargets(t *testing.T) map[schema.GroupKind]string {
	t.Helper()
	targets := map[schema.GroupKind]string{}
	add := func(gk schema.GroupKind, why string) {
		if strings.HasSuffix(gk.Group, configConnectorSuffix) {
			if _, ok := targets[gk]; !ok {
				targets[gk] = why
			}
		}
	}

	// References in the specs of the kinds with Go types.
	scheme := runtime.NewScheme()
	if err := AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	seen := map[reflect.Type]bool{}
	var walk func(ty reflect.Type, path string)
	walk = func(ty reflect.Type, path string) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice || ty.Kind() == reflect.Map {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || seen[ty] {
			return
		}
		seen[ty] = true
		if ref, ok := reflect.New(ty).Interface().(refs.Ref); ok {
			add(ref.GetGVK().GroupKind(), path)
			return
		}
		if strings.HasSuffix(ty.Name(), "Ref") || strings.HasSuffix(ty.Name(), "Reference") {
			pkg := ty.PkgPath()
			if i := strings.Index(pkg, "/apis/"); i >= 0 {
				pkg = pkg[i+len("/apis/"):]
			}
			name := pkg + "." + ty.Name()
			read, ok := refTypes[name]
			if !ok {
				t.Errorf("%s: reference type %s is not in refTypes: list what reading it reads", path, name)
			}
			for _, s := range read {
				group, kind, _ := strings.Cut(s, "/")
				add(schema.GroupKind{Group: group + configConnectorSuffix, Kind: kind}, path)
			}
		}
		for i := range ty.NumField() {
			walk(ty.Field(i).Type, path+"."+ty.Field(i).Name)
		}
	}
	for _, k := range Kinds {
		obj, err := scheme.New(k.gvk)
		if err != nil {
			t.Fatalf("%s: %v", k.gvk.Kind, err)
		}
		if spec, ok := reflect.TypeOf(obj).Elem().FieldByName("Spec"); ok {
			walk(spec.Type, k.gvk.Kind)
		}
	}

	// Generated kinds' references, and what IAMBinding and IAMMember name.
	for _, k := range discokind.Kinds() {
		for _, r := range k.Refs {
			for _, gvk := range discokind.RefTargetGVKs(r.Target) {
				add(gvk.GroupKind(), k.GVK.Kind+" "+r.Path)
			}
		}
	}
	for _, kind := range iampolicy.Kinds() {
		rt, _ := iampolicy.Lookup(kind)
		for _, gvk := range rt.GVKs {
			add(gvk.GroupKind(), "IAM resourceRef "+kind)
		}
	}

	// Kinds named in a literal.
	for _, dir := range []string{"../../apis", "../../pkg"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range literalGVK.FindAllStringSubmatch(string(src), -1) {
				add(schema.GroupKind{Group: m[1] + configConnectorSuffix, Kind: m[2]}, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return targets
}

// shippedClusterRoles is every ClusterRole in config/operator/rbac.yaml.
func shippedClusterRoles(t *testing.T) []rbacv1.ClusterRole {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "config", "operator", "rbac.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var roles []rbacv1.ClusterRole
	dec := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	for {
		var r rbacv1.ClusterRole
		err := dec.Decode(&r)
		if errors.Is(err, io.EOF) {
			return roles
		} else if err != nil {
			t.Fatal(err)
		}
		if r.Kind == "ClusterRole" {
			roles = append(roles, r)
		}
	}
}

// Every Config Connector kind the extensions may read as a reference's target
// can be read by the manager: envtest has no RBAC, so a missing grant is a
// 403 only a real install shows. get, list and watch together, as a client
// that caches the kind needs all three.
func TestManagerRoleReadsEveryConfigConnectorTarget(t *testing.T) {
	role := managerRole(t)
	var missing []string
	for gk, why := range configConnectorTargets(t) {
		plural, _ := meta.UnsafeGuessKindToResource(gk.WithVersion("v1beta1"))
		for _, verb := range []string{"get", "list", "watch"} {
			if !slices.ContainsFunc(role.Rules, func(r rbacv1.PolicyRule) bool {
				return len(r.ResourceNames) == 0 && slices.Contains(r.APIGroups, gk.Group) && slices.Contains(r.Verbs, verb) &&
					(slices.Contains(r.Resources, "*") || slices.Contains(r.Resources, plural.Resource))
			}) {
				missing = append(missing, fmt.Sprintf("%s.%s (%s)", plural.Resource, gk.Group, why))
				break
			}
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("ClusterRole config-connector-extensions-manager cannot read %s", m)
	}
}

// wholeGroups are the Config Connector groups the manager already read every
// kind of when this test was written. A new grant names its kinds.
var wholeGroups = []string{
	"accesscontextmanager", "aiplatform", "apigateway", "apigee", "apphub", "artifactregistry",
	"backupdr", "bigquery", "bigqueryanalyticshub", "bigqueryconnection", "bigquerydatapolicy",
	"bigqueryreservation", "bigtable", "binaryauthorization", "certificatemanager", "cloudbuild",
	"clouddeploy", "cloudfunctions", "cloudfunctions2", "cloudtasks", "compute", "connectors",
	"container", "containeranalysis", "datacatalog", "dataform", "datafusion", "dataplex", "dataproc",
	"discoveryengine", "dns", "eventarc", "gkebackup", "gkehub", "healthcare", "iam",
	"identityplatform", "kms", "logging", "metastore", "monitoring", "networkconnectivity",
	"networkmanagement", "networksecurity", "networkservices", "privateca", "pubsub",
	"resourcemanager", "run", "secretmanager", "securesourcemanager", "securitycenter",
	"servicedirectory", "spanner", "sql", "storage", "tags", "vertexai", "vmwareengine", "vpcaccess",
	"workstations",
}

// No role we ship writes anything of Config Connector's, and none reads more
// of it than it did: its kinds are only read.
func TestRolesNeverWriteConfigConnectorKinds(t *testing.T) {
	for _, role := range shippedClusterRoles(t) {
		for _, rule := range role.Rules {
			if !slices.ContainsFunc(rule.APIGroups, func(g string) bool {
				return g == "*" || strings.HasSuffix(g, configConnectorSuffix)
			}) {
				continue
			}
			if slices.Contains(rule.APIGroups, "*") {
				t.Errorf("ClusterRole %s names every group: %v %v", role.Name, rule.Resources, rule.Verbs)
			}
			if slices.Contains(rule.Resources, "*") && slices.ContainsFunc(rule.APIGroups, func(g string) bool {
				return !slices.Contains(wholeGroups, strings.TrimSuffix(g, configConnectorSuffix))
			}) {
				t.Errorf("ClusterRole %s reads every kind of %v: name the kinds", role.Name, rule.APIGroups)
			}
			for _, verb := range rule.Verbs {
				if verb != "get" && verb != "list" && verb != "watch" {
					t.Errorf("ClusterRole %s grants %s on %v %v: Config Connector's kinds are only read", role.Name, verb, rule.APIGroups, rule.Resources)
				}
			}
		}
	}
}
