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

// Package kccmatrix measures what Config Connector does when a field of a
// live object changes: in place, create-only, or the cloud name
// (spec.resourceID). It runs Config Connector's full manager (all three
// controller families) with its admission webhooks against mockgcp, or a real
// project under `task test-live` (E2E_GCP_TARGET=real), on the cluster in
// KUBECONFIG (kind) or a fresh envtest one. It runs only with KCC_MATRIX=1.
// See README.md in this directory.
package kccmatrix

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/k8s-config-connector/mockgcp"
	"github.com/GoogleCloudPlatform/k8s-config-connector/mockgcp/pkg/storage"
	kcccontroller "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller"
	_ "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/register"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/kccmanager"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/registration"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/krmtotf"
	testenvironment "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/test/environment"
	kccwebhook "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/webhook"
	transport_tpg "github.com/hashicorp/terraform-provider-google-beta/google-beta/transport"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	cloudresourcemanagerv1 "google.golang.org/api/cloudresourcemanager/v1"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	crwebhook "sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

const ns = "matrix"

var (
	project = mockenv.Project
	// A short resync, so every verdict has outlived at least one periodic
	// reconcile after the one the edit triggers.
	resyncSeconds = map[bool]string{false: "5", true: "30"}[mockenv.Live()]
	// window is how long a settled object is watched.
	window = map[bool]time.Duration{false: 14 * time.Second, true: 75 * time.Second}[mockenv.Live()]
)

type cloud struct {
	http *http.Client
	mu   sync.Mutex
	log  []string // "METHOD URL -> code"
}

func (c *cloud) RoundTrip(inner http.RoundTripper) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := inner.RoundTrip(req)
		if req.Method != http.MethodGet {
			code := 0
			if resp != nil {
				code = resp.StatusCode
			}
			c.mu.Lock()
			c.log = append(c.log, fmt.Sprintf("%s %s -> %d", req.Method, req.URL.Path, code))
			c.mu.Unlock()
		}
		return resp, err
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// writes is every mutating request so far, oldest first.
func (c *cloud) writes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.log)
}

// about keeps the writes that name one of the cloud resources, or create
// one in the collection: kinds run in parallel and share the log.
func about(writes []string, collection string, names ...string) []string {
	var out []string
	for _, w := range writes {
		method, rest, _ := strings.Cut(w, " ")
		path, _, _ := strings.Cut(rest, " ")
		segments := strings.Split(path, "/")
		named := slices.ContainsFunc(segments, func(s string) bool {
			s, _, _ = strings.Cut(s, "@")
			return slices.Contains(names, s)
		})
		if named || (method == http.MethodPost && segments[len(segments)-1] == collection) {
			out = append(out, w)
		}
	}
	return out
}

func (c *cloud) get(url string) (int, map[string]any) {
	resp, err := c.http.Get(url)
	if err != nil {
		return 0, map[string]any{"error": err.Error()}
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return resp.StatusCode, m
}

type env struct {
	kube  client.Client
	cloud *cloud
}

func start(t *testing.T) (context.Context, *env) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ctrl.SetLogger(klog.NewKlogr())

	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
	kccRoot := filepath.Join(root, "third_party", "k8s-config-connector")
	crds := []string{filepath.Join(kccRoot, "operator", "config", "crd", "bases")}
	for _, c := range []string{
		"computenetworks.compute", "computesubnetworks.compute", "computefirewalls.compute",
		"computerouters.compute", "computerouternats.compute", "storagebuckets.storage",
		"iamserviceaccounts.iam", "sqlinstances.sql", "containerclusters.container",
		"logginglogbuckets.logging", "privatecacapools.privateca",
	} {
		crds = append(crds, filepath.Join(kccRoot, "config", "crds", "resources",
			"apiextensions.k8s.io_v1_customresourcedefinition_"+c+".cnrm.cloud.google.com.yaml"))
	}

	whCfgs, err := kccwebhook.GetCommonWebhookConfigs()
	if err != nil {
		t.Fatal(err)
	}
	testEnv := &envtest.Environment{}
	testenvironment.ConfigureWebhookInstallOptions(testEnv, whCfgs)
	testEnv.CRDDirectoryPaths = crds
	testEnv.ErrorIfCRDPathMissing = true
	if os.Getenv("KUBECONFIG") != "" {
		existing := true
		testEnv.UseExistingCluster = &existing
		testEnv.Config = ctrl.GetConfigOrDie()
		host := os.Getenv("KCC_WEBHOOK_HOST")
		if net.ParseIP(host) == nil {
			t.Fatal("KCC_WEBHOOK_HOST must be an IP the cluster reaches this host on (run.sh)")
		}
		testEnv.WebhookInstallOptions.LocalServingHost = host
	}
	restConfig, err := testEnv.Start()
	if err != nil {
		t.Fatalf("starting the cluster: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = testEnv.Stop()
	})

	kube, err := client.New(restConfig, client.Options{})
	if err != nil {
		t.Fatal(err)
	}

	rec := &cloud{}
	var toMock grpc.UnaryClientInterceptor
	var httpClient *http.Client
	if mockenv.Live() {
		adc, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
		if err != nil {
			t.Fatal(err)
		}
		httpClient = &http.Client{Transport: rec.RoundTrip(adc.Transport)}
		record := func(_ context.Context, c *http.Client) *http.Client {
			inner := c.Transport
			if inner == nil {
				inner = http.DefaultTransport
			}
			return &http.Client{Transport: rec.RoundTrip(inner), Timeout: c.Timeout}
		}
		transport_tpg.DefaultHTTPClientTransformer = record
		transport_tpg.OAuth2HTTPClientTransformer = record
	} else {
		mock, err := mockgcp.NewMockRoundTripper(ctx, kube, storage.NewInMemoryStorage())
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = mock.Run(ctx) }()
		mockConn := mock.NewGRPCConnection(ctx)
		httpClient = &http.Client{Transport: rec.RoundTrip(mock)}
		ctx = context.WithValue(ctx, oauth2.HTTPClient, httpClient)
		transport_tpg.DefaultHTTPClientTransformer = func(context.Context, *http.Client) *http.Client { return httpClient }
		transport_tpg.OAuth2HTTPClientTransformer = func(context.Context, *http.Client) *http.Client { return httpClient }
		toMock = func(ctx context.Context, method string, req, reply any, _ *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			return invoker(ctx, method, req, reply, mockConn, opts...)
		}
		transport_tpg.GRPCUnaryClientInterceptor = toMock
		createProject(ctx, t, httpClient)
	}
	rec.http = httpClient
	krmtotf.SetUserAgentForTerraformProvider()

	// The manager is the identity the immutable-fields webhook exempts, as in
	// a real install; the test's own edits are a person's.
	mgrConfig := rest.CopyConfig(restConfig)
	mgrConfig.Impersonate = rest.ImpersonationConfig{
		UserName: "system:serviceaccount:cnrm-system:cnrm-controller-manager",
		Groups:   []string{"system:masters", "system:serviceaccounts", "system:authenticated"},
	}
	opts := kccmanager.Config{HTTPClient: httpClient}
	if !mockenv.Live() {
		opts.GRPCUnaryClientInterceptor, opts.GCPAccessToken = toMock, "dummytoken"
	}
	o := testEnv.WebhookInstallOptions
	opts.ManagerOptions.WebhookServer = crwebhook.NewServer(crwebhook.Options{Host: o.LocalServingHost, Port: o.LocalServingPort, CertDir: o.LocalServingCertDir})
	mgr, err := kccmanager.New(ctx, mgrConfig, opts)
	if err != nil {
		t.Fatalf("building Config Connector's manager: %v", err)
	}
	if err := registration.AddDeletionDefender(mgr, &kcccontroller.Deps{}); err != nil {
		t.Fatal(err)
	}
	for _, wh := range whCfgs {
		mgr.GetWebhookServer().Register(wh.Path, &admission.Webhook{Handler: wh.HandlerFunc(mgr)})
	}
	go func() {
		if err := mgr.Start(ctx); err != nil {
			klog.Errorf("manager: %v", err)
		}
	}()

	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns, Annotations: map[string]string{"cnrm.cloud.google.com/project-id": project}}}
	if err := kube.Create(ctx, namespace); err != nil && !apierrors.IsAlreadyExists(err) {
		t.Fatal(err)
	}
	return ctx, &env{kube: kube, cloud: rec}
}

func createProject(ctx context.Context, t *testing.T, c *http.Client) {
	t.Helper()
	crm, err := cloudresourcemanagerv1.NewService(ctx, option.WithHTTPClient(c))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{project, "other-project"} {
		op, err := crm.Projects.Create(&cloudresourcemanagerv1.Project{ProjectId: p}).Do()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 100 && !op.Done; i++ {
			time.Sleep(100 * time.Millisecond)
			if op, err = crm.Operations.Get(op.Name).Do(); err != nil {
				t.Fatal(err)
			}
		}
		if !op.Done {
			t.Fatalf("creating project %s did not finish", p)
		}
	}
}

// ---- cases ----

type change struct {
	class string // in-place, create-only, name
	field string // dotted path in the object, e.g. spec.routingMode
	value any
	// cloudPath is the field of the cloud's resource that shows it, and
	// want the value it has if the change was applied. For a name change the
	// check is whether a resource with the new name exists.
	cloudPath string
	want      string
}

type kind struct {
	name   string // test name, and the object's name
	gvk    schema.GroupVersionKind
	direct bool // opt into the direct controller by annotation
	spec   map[string]any
	// url is the cloud resource with the given cloud name; nat picks one of
	// a router's NATs.
	url     func(name string) string
	nat     bool
	changes []change
}

func gvk(group, kindName string) schema.GroupVersionKind {
	return schema.GroupVersionKind{Group: group + ".cnrm.cloud.google.com", Version: "v1beta1", Kind: kindName}
}

const region = "us-central1"

var compute = "https://compute.googleapis.com/compute/v1/projects/" + project

func ref(name string) map[string]any { return map[string]any{"name": name} }

func networkKind(name string, direct bool) kind {
	return kind{
		name: name, gvk: gvk("compute", "ComputeNetwork"), direct: direct,
		spec: map[string]any{"autoCreateSubnetworks": false, "routingMode": "REGIONAL", "mtu": int64(1460), "description": "one"},
		url:  func(n string) string { return compute + "/global/networks/" + n },
		changes: []change{
			{"in-place", "spec.routingMode", "GLOBAL", "routingConfig.routingMode", "GLOBAL"},
			{"create-only", "spec.autoCreateSubnetworks", true, "autoCreateSubnetworks", "true"},
			{"create-only (Terraform), patchable by the API", "spec.description", "two", "description", "two"},
			{"name", "spec.resourceID", name + "-r", "name", name + "-r"},
		},
	}
}

func firewallKind(name string, direct bool) kind {
	return kind{
		name: name, gvk: gvk("compute", "ComputeFirewall"), direct: direct,
		spec: map[string]any{"networkRef": ref(n("base-net")), "priority": int64(1000), "direction": "INGRESS", "sourceRanges": []any{"10.0.0.0/8"}, "allow": []any{map[string]any{"protocol": "tcp", "ports": []any{"22"}}}},
		url:  func(n string) string { return compute + "/global/firewalls/" + n },
		changes: []change{
			{"in-place", "spec.priority", int64(900), "priority", "900"},
			{"create-only", "spec.direction", "EGRESS", "direction", "EGRESS"},
			{"create-only (API), not ForceNew", "spec.networkRef", ref(n("other-net")), "network", n("other-net")},
			{"name", "spec.resourceID", name + "-r", "name", name + "-r"},
		},
	}
}

func natKind(name string, direct bool) kind {
	return kind{
		name: name, gvk: gvk("compute", "ComputeRouterNAT"), direct: direct, nat: true,
		spec: map[string]any{"region": region, "routerRef": ref(n("base-rt")), "natIpAllocateOption": "AUTO_ONLY", "sourceSubnetworkIpRangesToNat": "ALL_SUBNETWORKS_ALL_IP_RANGES", "minPortsPerVm": int64(64)},
		url:  func(string) string { return compute + "/regions/" + region + "/routers/" + n("base-rt") },
		changes: []change{
			{"in-place", "spec.minPortsPerVm", int64(128), "minPortsPerVm", "128"},
			{"create-only", "spec.type", "PRIVATE", "type", "PRIVATE"},
			{"create-only", "spec.region", "us-east1", "", ""},
			{"name", "spec.resourceID", name + "-r", "name", name + "-r"},
		},
	}
}

func n(base string) string { return mockenv.Name(base) }

func kinds() []kind {
	subnet := kind{
		name: n("sub"), gvk: gvk("compute", "ComputeSubnetwork"),
		spec: map[string]any{"networkRef": ref(n("base-net")), "region": region, "ipCidrRange": "10.1.0.0/24", "privateIpGoogleAccess": false, "description": "one"},
		url:  func(n string) string { return compute + "/regions/" + region + "/subnetworks/" + n },
		changes: []change{
			{"in-place", "spec.privateIpGoogleAccess", true, "privateIpGoogleAccess", "true"},
			{"in-place (range grows)", "spec.ipCidrRange", "10.1.0.0/20", "ipCidrRange", "10.1.0.0/20"},
			{"create-only (range moves)", "spec.ipCidrRange", "10.9.0.0/24", "ipCidrRange", "10.9.0.0/24"},
			{"create-only", "spec.region", "us-east1", "", ""},
			{"create-only", "spec.networkRef", ref(n("other-net")), "network", n("other-net")},
			{"name", "spec.resourceID", n("sub-r"), "name", n("sub-r")},
		},
	}
	bucket := kind{
		name: n("bkt-bnd502"), gvk: gvk("storage", "StorageBucket"),
		// Uniform access: a project under
		// constraints/storage.uniformBucketLevelAccess refuses any other.
		spec: map[string]any{"location": "US", "storageClass": "STANDARD", "uniformBucketLevelAccess": true, "versioning": map[string]any{"enabled": false}},
		url:  func(n string) string { return "https://storage.googleapis.com/storage/v1/b/" + n },
		changes: []change{
			{"in-place", "spec.versioning.enabled", true, "versioning.enabled", "true"},
			{"create-only", "spec.location", "EU", "location", "EU"},
			{"name", "spec.resourceID", n("bkt-bnd502-r"), "name", n("bkt-bnd502-r")},
		},
	}
	sa := kind{
		name: n("bnd-sa"), gvk: gvk("iam", "IAMServiceAccount"),
		spec: map[string]any{"displayName": "one"},
		url: func(n string) string {
			return "https://iam.googleapis.com/v1/projects/" + project + "/serviceAccounts/" + n + "@" + project + ".iam.gserviceaccount.com"
		},
		changes: []change{
			{"in-place", "spec.displayName", "two", "displayName", "two"},
			{"create-only (project)", "metadata.annotations.cnrm.cloud.google.com/project-id", "other-project", "projectId", "other-project"},
			{"name", "spec.resourceID", n("bnd-sa-r"), "email", n("bnd-sa-r") + "@" + project + ".iam.gserviceaccount.com"},
		},
	}
	sql := kind{
		name: n("sql"), gvk: gvk("sql", "SQLInstance"), direct: false,
		// Private Service Connect only: a project under
		// constraints/sql.restrictPublicIp refuses a public IP, and this
		// needs no network of its own.
		spec: map[string]any{"databaseVersion": "POSTGRES_15", "region": region, "settings": map[string]any{"tier": "db-custom-1-3840", "diskType": "PD_SSD",
			"ipConfiguration": map[string]any{"ipv4Enabled": false, "pscConfig": []any{map[string]any{"pscEnabled": true, "allowedConsumerProjects": []any{project}}}}}},
		url: func(n string) string {
			return "https://sqladmin.googleapis.com/sql/v1beta4/projects/" + project + "/instances/" + n
		},
		changes: []change{
			{"in-place", "spec.settings.tier", "db-custom-2-7680", "settings.tier", "db-custom-2-7680"},
			{"create-only", "spec.region", "us-east1", "region", "us-east1"},
			{"create-only", "spec.settings.diskType", "PD_HDD", "settings.dataDiskType", "PD_HDD"},
			{"create-only (engine)", "spec.databaseVersion", "MYSQL_8_0", "databaseVersion", "MYSQL_8_0"},
			{"name", "spec.resourceID", n("sql-r"), "name", n("sql-r")},
		},
	}
	cluster := kind{
		name: n("gke"), gvk: gvk("container", "ContainerCluster"),
		spec: map[string]any{"location": "us-central1-a", "initialNodeCount": int64(1), "networkRef": ref(n("base-net")), "subnetworkRef": ref(n("base-sub")), "loggingService": "logging.googleapis.com/kubernetes", "networkingMode": "VPC_NATIVE", "ipAllocationPolicy": map[string]any{"clusterIpv4CidrBlock": "/16", "servicesIpv4CidrBlock": "/22"}, "defaultMaxPodsPerNode": int64(110)},
		url: func(n string) string {
			return "https://container.googleapis.com/v1/projects/" + project + "/locations/us-central1-a/clusters/" + n
		},
		changes: []change{
			{"in-place", "spec.loggingService", "none", "loggingService", "none"},
			{"create-only", "spec.defaultMaxPodsPerNode", int64(64), "defaultMaxPodsConstraint.maxPodsPerNode", "64"},
			{"create-only", "spec.networkingMode", "ROUTES", "ipAllocationPolicy.useIpAliases", "false"},
			{"create-only", "spec.location", "us-central1-b", "location", "us-central1-b"},
			{"name", "spec.resourceID", n("gke-r"), "name", n("gke-r")},
		},
	}
	logBucket := kind{
		name: n("log"), gvk: gvk("logging", "LoggingLogBucket"),
		spec: map[string]any{"projectRef": map[string]any{"external": "projects/" + project}, "location": "global", "description": "one", "retentionDays": int64(30)},
		url: func(n string) string {
			return "https://logging.googleapis.com/v2/projects/" + project + "/locations/global/buckets/" + n
		},
		changes: []change{
			{"in-place", "spec.description", "two", "description", "two"},
			{"create-only", "spec.location", "us-central1", "", ""},
			{"name", "spec.resourceID", n("log-r"), "name", "projects/" + project + "/locations/global/buckets/" + n("log-r")},
		},
	}
	caPool := kind{
		name: n("ca"), gvk: gvk("privateca", "PrivateCACAPool"),
		spec: map[string]any{"projectRef": map[string]any{"external": "projects/" + project}, "location": region, "tier": "ENTERPRISE", "publishingOptions": map[string]any{"publishCaCert": true, "publishCrl": true}},
		url: func(n string) string {
			return "https://privateca.googleapis.com/v1/projects/" + project + "/locations/" + region + "/caPools/" + n
		},
		changes: []change{
			{"in-place", "spec.publishingOptions.publishCrl", false, "publishingOptions.publishCrl", "false"},
			{"create-only", "spec.tier", "DEVOPS", "tier", "DEVOPS"},
			{"name", "spec.resourceID", n("ca-r"), "name", "projects/" + project + "/locations/" + region + "/caPools/" + n("ca-r")},
		},
	}
	return []kind{
		networkKind(n("net"), false), networkKind(n("net-d"), true),
		subnet,
		firewallKind(n("fw"), false), firewallKind(n("fw-d"), true),
		natKind(n("nat"), false), natKind(n("nat-d"), true),
		bucket, sa, sql, cluster, logBucket, caPool,
	}
}

// ---- running ----

// collection is the last segment of the URL a create of the kind posts to.
func (k kind) collection() string {
	u := k.url("x")
	return path.Base(path.Dir(u))
}

type result struct {
	Kind, Controller, Class, Field, Value string
	Admission                             string
	Conditions                            string // distinct Ready states seen in the window
	Final                                 string
	Cloud                                 string
	Writes                                []string
	Revert                                string
	Verdict                               string
}

func readyState(u *unstructured.Unstructured) (status, reason, message string) {
	conds, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, c := range conds {
		m, _ := c.(map[string]any)
		if m["type"] == "Ready" {
			s, _ := m["status"].(string)
			r, _ := m["reason"].(string)
			msg, _ := m["message"].(string)
			return s, r, msg
		}
	}
	return "", "", ""
}

func (e *env) obj(ctx context.Context, t *testing.T, k kind) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(k.gvk)
	if err := e.kube.Get(ctx, types.NamespacedName{Namespace: ns, Name: k.name}, u); err != nil {
		t.Errorf("get %s: %v", k.name, err)
	}
	return u
}

// settle samples the object for the window after a change and returns every
// distinct Ready state, the last one, and whether the controller saw the
// generation.
func (e *env) settle(ctx context.Context, t *testing.T, k kind) (seen []string, status, reason, message string, observed bool) {
	hard := time.Now().Add(mockenv.Timeout())
	var deadline time.Time
	for {
		u := e.obj(ctx, t, k)
		status, reason, message = readyState(u)
		og, _, _ := unstructured.NestedInt64(u.Object, "status", "observedGeneration")
		observed = og == u.GetGeneration()
		s := status + "/" + reason
		if len(seen) == 0 || seen[len(seen)-1] != s {
			seen = append(seen, s)
		}
		// The window starts once the controller has finished with this generation.
		if deadline.IsZero() && observed && reason != "" && reason != "Updating" {
			deadline = time.Now().Add(window)
		}
		if (!deadline.IsZero() && time.Now().After(deadline)) || time.Now().After(hard) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (e *env) waitReady(ctx context.Context, t *testing.T, k kind, d time.Duration) (bool, string) {
	deadline := time.Now().Add(d)
	var s, r, m string
	for time.Now().Before(deadline) {
		u := e.obj(ctx, t, k)
		s, r, m = readyState(u)
		og, _, _ := unstructured.NestedInt64(u.Object, "status", "observedGeneration")
		if s == "True" && og == u.GetGeneration() {
			return true, ""
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false, s + "/" + r + ": " + m
}

func lookup(m map[string]any, path string) string {
	var v any = m
	for _, p := range strings.Split(path, ".") {
		mm, ok := v.(map[string]any)
		if !ok {
			return "<absent>"
		}
		if v, ok = mm[p]; !ok {
			return "<absent>"
		}
	}
	switch x := v.(type) {
	case float64:
		return fmt.Sprintf("%v", int64(x))
	default:
		return fmt.Sprint(x)
	}
}

// cloudState reads the resource the case is about: its field, or whether it exists.
func (e *env) cloudState(k kind, name, path string) string {
	code, m := e.cloud.get(k.url(name))
	if k.nat {
		nats, _ := m["nats"].([]any)
		var found map[string]any
		var names []string
		for _, n := range nats {
			nm, _ := n.(map[string]any)
			names = append(names, fmt.Sprint(nm["name"]))
			if nm["name"] == name {
				found = nm
			}
		}
		if found == nil {
			return fmt.Sprintf("<no NAT %s; router has %v>", name, names)
		}
		m, code = found, 200
	}
	if code != 200 {
		return fmt.Sprintf("<GET %d>", code)
	}
	if path == "" {
		return "exists"
	}
	v := lookup(m, path)
	if path == "network" {
		v = v[strings.LastIndex(v, "/")+1:]
	}
	if path == "location" || path == "region" {
		v = v[strings.LastIndex(v, "/")+1:]
	}
	return v
}

func nestedPath(field string) []string {
	const ann = "metadata.annotations."
	if rest, ok := strings.CutPrefix(field, ann); ok {
		return []string{"metadata", "annotations", rest}
	}
	return strings.Split(field, ".")
}

func mergePatch(fields []string, v any) []byte {
	for i := len(fields) - 1; i >= 0; i-- {
		v = map[string]any{fields[i]: v}
	}
	b, _ := json.Marshal(v)
	return b
}

func (e *env) create(ctx context.Context, t *testing.T, k kind) *unstructured.Unstructured {
	t.Helper()
	u := &unstructured.Unstructured{Object: map[string]any{}}
	u.SetGroupVersionKind(k.gvk)
	u.SetNamespace(ns)
	u.SetName(k.name)
	ann := map[string]string{"cnrm.cloud.google.com/reconcile-interval-in-seconds": resyncSeconds}
	if k.direct {
		ann["alpha.cnrm.cloud.google.com/reconciler"] = "direct"
	}
	if k.gvk.Kind == "ContainerCluster" {
		ann["cnrm.cloud.google.com/remove-default-node-pool"] = "false"
	}
	u.SetAnnotations(ann)
	u.SetLabels(mockenv.Labels())
	spec := map[string]any{}
	b, _ := json.Marshal(k.spec)
	_ = json.Unmarshal(b, &spec)
	for key, v := range k.spec {
		spec[key] = v
	}
	// The cloud name, set at creation so a name change is one field edit.
	spec["resourceID"] = k.name
	u.Object["spec"] = spec
	var err error
	for i := 0; i < 60; i++ {
		if err = e.kube.Create(ctx, u); err == nil || !strings.Contains(err.Error(), "failed calling webhook") {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatalf("create %s: %v", k.name, err)
	}
	return u
}

func (e *env) run(ctx context.Context, t *testing.T, k kind, c change) result {
	u := e.obj(ctx, t, k)
	controller := "terraform"
	switch {
	case k.direct || k.gvk.Kind == "SQLInstance":
		controller = "direct"
	case k.gvk.Kind == "LoggingLogBucket" || k.gvk.Kind == "PrivateCACAPool":
		controller = "dcl"
	}
	res := result{Kind: k.gvk.Kind, Controller: controller, Class: c.class, Field: c.field, Value: fmt.Sprint(c.value)}

	old, found, _ := unstructured.NestedFieldCopy(u.Object, nestedPath(c.field)...)
	if !found {
		old = nil
	}
	target := k.name
	if c.field == "spec.resourceID" {
		target = c.value.(string)
	}
	before := e.cloudState(k, k.name, c.cloudPath)
	nWrites := len(e.cloud.writes())

	patch := client.RawPatch(types.MergePatchType, mergePatch(nestedPath(c.field), c.value))
	if err := e.kube.Patch(ctx, u, patch); err != nil {
		res.Admission = "refused: " + err.Error()
		res.Cloud = fmt.Sprintf("%s (was %s)", e.cloudState(k, k.name, c.cloudPath), before)
		res.Verdict = "refused at admission"
		return res
	}
	res.Admission = "accepted"
	seen, status, reason, message, observed := e.settle(ctx, t, k)
	res.Conditions = strings.Join(seen, " > ")
	res.Final = fmt.Sprintf("%s/%s observed=%v %s", status, reason, observed, message)
	names := []string{k.name, target}
	if k.nat {
		names = []string{n("base-rt")}
	}
	all := about(e.cloud.writes()[nWrites:], k.collection(), names...)
	res.Writes = all[:min(len(all), 8)]
	if len(all) > 8 {
		res.Writes = append(res.Writes, fmt.Sprintf("... %d writes in all", len(all)))
	}
	now := e.cloudState(k, target, c.cloudPath)
	res.Cloud = now
	// Proto JSON omits a false value.
	applied := now == c.want || (c.want == "false" && now == "<absent>")
	if c.cloudPath == "" {
		// Where the resource would be under the new value is not at url.
		applied = false
		res.Cloud = "old resource " + e.cloudState(k, k.name, "")
	}
	if c.field == "spec.resourceID" {
		res.Cloud = fmt.Sprintf("new %s; old %s", e.cloudState(k, target, ""), e.cloudState(k, k.name, ""))
		applied = e.cloudState(k, target, "") == "exists"
	}
	switch {
	case status == "True" && !applied:
		res.Verdict = "SILENT FALSE SUCCESS"
	case status == "True" && c.field == "spec.resourceID" && e.cloudState(k, k.name, "") == "exists":
		res.Verdict = "new resource created, old one left behind"
	case status == "True":
		res.Verdict = "applied"
	case applied:
		res.Verdict = "applied but not Ready"
	default:
		res.Verdict = "refused by controller or cloud"
	}
	if slices.ContainsFunc(seen, func(s string) bool { return strings.HasPrefix(s, "True/") }) && status != "True" {
		res.Verdict += " (flapped through True)"
	}

	var oldValue any
	if old != nil {
		oldValue = old
	}
	u = e.obj(ctx, t, k)
	revert := client.RawPatch(types.MergePatchType, mergePatch(nestedPath(c.field), oldValue))
	if err := e.kube.Patch(ctx, u, revert); err != nil {
		res.Revert = "refused: " + err.Error()
		return res
	}
	ok, why := e.waitReady(ctx, t, k, mockenv.Timeout())
	after := e.cloudState(k, k.name, c.cloudPath)
	res.Revert = fmt.Sprintf("ready=%v %s; cloud %s (was %s)", ok, why, after, before)
	return res
}

// remove deletes the object and waits for the controller to be done with it.
func (e *env) remove(ctx context.Context, t *testing.T, k kind) {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(k.gvk)
	u.SetNamespace(ns)
	u.SetName(k.name)
	if err := e.kube.Delete(ctx, u); err != nil {
		t.Logf("delete %s: %v", k.name, err)
		return
	}
	for deadline := time.Now().Add(mockenv.Timeout()); time.Now().Before(deadline); time.Sleep(time.Second) {
		if apierrors.IsNotFound(e.kube.Get(ctx, types.NamespacedName{Namespace: ns, Name: k.name}, u)) {
			return
		}
	}
	t.Logf("delete %s: still there after %s", k.name, mockenv.Timeout())
}

// removeRenamed deletes what a name change left in the cloud. A NAT goes
// with its router.
func (e *env) removeRenamed(k kind) {
	if k.nat {
		return
	}
	for _, c := range k.changes {
		if c.field != "spec.resourceID" {
			continue
		}
		url := k.url(c.value.(string))
		if code, _ := e.cloud.get(url); code != 200 {
			continue
		}
		req, err := http.NewRequest(http.MethodDelete, url, nil)
		if err != nil {
			continue
		}
		if resp, err := e.cloud.http.Do(req); err == nil {
			resp.Body.Close()
		}
	}
}

func TestMatrix(t *testing.T) {
	if os.Getenv("KCC_MATRIX") == "" {
		t.Skip("set KCC_MATRIX=1 to run the mutation matrix (README.md)")
	}
	if mockenv.Live() && (project == "" || mockenv.RunID == "") {
		t.Fatal("E2E_GCP_TARGET=real needs GCP_PROJECT_ID and E2E_RUN_ID; run `task test-live`")
	}
	ctx, e := start(t)

	// The objects the cases refer to.
	base := []kind{
		{name: n("base-net"), gvk: gvk("compute", "ComputeNetwork"), spec: map[string]any{"autoCreateSubnetworks": false}},
		{name: n("other-net"), gvk: gvk("compute", "ComputeNetwork"), spec: map[string]any{"autoCreateSubnetworks": false}},
		{name: n("base-sub"), gvk: gvk("compute", "ComputeSubnetwork"), spec: map[string]any{"region": region, "networkRef": ref(n("base-net")), "ipCidrRange": "10.200.0.0/20"}},
		{name: n("base-rt"), gvk: gvk("compute", "ComputeRouter"), spec: map[string]any{"region": region, "networkRef": ref(n("base-net"))}},
	}
	for _, k := range base {
		e.create(ctx, t, k)
		if ok, why := e.waitReady(ctx, t, k, mockenv.Timeout()); !ok {
			t.Fatalf("%s never Ready: %s", k.name, why)
		}
	}

	t.Cleanup(func() {
		for i := len(base) - 1; i >= 0; i-- {
			e.remove(ctx, t, base[i])
		}
	})

	only := os.Getenv("KCC_MATRIX_ONLY")
	var mu sync.Mutex
	var results []result
	t.Run("kinds", func(t *testing.T) {
		for _, k := range kinds() {
			if only != "" && !strings.Contains(k.name, only) {
				continue
			}
			t.Run(k.name, func(t *testing.T) {
				// NATs share a router, and a project has few networks: one
				// of each at a time.
				if !k.nat && k.gvk.Kind != "ComputeNetwork" {
					t.Parallel()
				}
				if mockenv.Live() {
					// Kinds that need a role or a variable the live-test
					// account does not always have (docs/live-runs.md).
					need := map[string]string{
						"ContainerCluster": "E2E_GKE", "PrivateCACAPool": "E2E_PRIVATECA",
						"IAMServiceAccount": "E2E_SERVICE_ACCOUNT_ADMIN", "LoggingLogBucket": "E2E_LOG_BUCKETS",
					}[k.gvk.Kind]
					if need != "" && os.Getenv(need) != "true" {
						t.Skipf("live only with %s=true", need)
					}
				}
				defer func() {
					e.remove(ctx, t, k)
					e.removeRenamed(k)
				}()
				e.create(ctx, t, k)
				if ok, why := e.waitReady(ctx, t, k, mockenv.Timeout()); !ok {
					t.Errorf("%s never Ready: %s", k.name, why)
					mu.Lock()
					results = append(results, result{Kind: k.gvk.Kind, Field: "create", Verdict: "never Ready", Final: why})
					mu.Unlock()
					return
				}
				for _, c := range k.changes {
					// A live run never writes outside its own project.
					if mockenv.Live() && strings.HasSuffix(c.field, "project-id") {
						continue
					}
					r := e.run(ctx, t, k, c)
					t.Logf("%s %s %s=%s: %s | %s | %s | cloud %s | writes %q | revert %s", r.Kind, r.Controller, r.Class, r.Field, r.Verdict, r.Admission, r.Final, r.Cloud, r.Writes, r.Revert)
					mu.Lock()
					results = append(results, r)
					mu.Unlock()
				}
			})
		}
	})

	if out := os.Getenv("KCC_MATRIX_OUT"); out != "" {
		b, _ := json.MarshalIndent(results, "", " ")
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !mockenv.Live() {
		// The expectations are the fake cloud's; a live run measures.
		check(t, results, only == "")
	}
}
