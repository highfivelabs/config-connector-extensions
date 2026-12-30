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

// discokind generates kinds for standard Google Cloud resource collections
// from the APIs' Discovery documents (pkg/discokind, docs/throughput.md):
//
//	go run ./hack/discokind [-discovery DIR] [-check]
//
// It reads hack/discokind/kinds.yaml and, for each kind, the Discovery
// document named there (DIR/<api>.<version>.json; by default the coverage
// inputs in .cache/coverage/discovery, else fetched from the pinned
// discovery-artifact-manager commit in docs/coverage/sources.yaml), and
// writes:
//
//   - apis/<service>/<version>/<kind>_types.go: the CRD's Go types, the
//     spec from the create request's writable fields, observedState from
//     the read-only ones;
//   - pkg/controller/zz_discokinds.go: each kind's descriptor, its
//     controller and its scheme;
//   - pkg/controller/direct/<service>/discokindtest/zz_discokind_test.go:
//     each kind's end-to-end test (pkg/discokind/kindtest), which reads the
//     fixtures in testdata/discokind/<Kind>/ beside it. A package of its
//     own, so go test runs it beside the service's hand-written tests
//     rather than after them (docs/design.md decision 28);
//   - hack/live/discokinds.tsv: what the live sweeper lists;
//   - docs/kinds/<Kind>.md, when it is missing (docs/kinds/README.md).
//
// Then hack/generate.sh makes the CRDs and deepcopy code. -check fails if
// any output would change.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// Config is one kind in kinds.yaml.
type Config struct {
	Kind    string `json:"kind"`
	Group   string `json:"group"`   // logging.gcp.hfl.dev
	Version string `json:"version"` // v1alpha1
	// Discovery is the API and version, logging.v2.
	Discovery string `json:"discovery"`
	// Resource is the Discovery resource path of the collection under one
	// of its parents: projects.locations.savedQueries.
	Resource string `json:"resource"`
	// Parents the kind takes (project, folder, organization,
	// billingAccount); the same collection under each must exist.
	Parents []string `json:"parents,omitempty"`
	// Terraform is the Terraform resource the kind matches, for the docs.
	Terraform string `json:"terraform,omitempty"`
	// SoftDelete: a deleted resource still answers get with this field
	// (a dotted path inside objects) and value.
	SoftDelete *struct {
		Field string `json:"field"`
		Value string `json:"value"`
	} `json:"softDelete,omitempty"`
	// FakeDefaults are read-only values the fake cloud sets on create.
	FakeDefaults map[string]any `json:"fakeDefaults,omitempty"`
	// Immutable are top-level fields the API cannot patch beyond those
	// its descriptions call Immutable.
	Immutable []string `json:"immutable,omitempty"`
	// Skip are writable fields left out of the spec, with why: a top-level
	// field's name, or a nested field's dotted path with [] after a list
	// (properties.disks[].diskEncryptionKey.rawKey, as secretWaivers). A
	// nested path must name a writable field, and a struct the Discovery
	// document shares between paths must skip the same fields at each
	// (typeGen.checkSkips).
	Skip map[string]string `json:"skip,omitempty"`
	// Patterns are regular expressions the API server checks top-level string
	// fields against, name -> pattern: for a field the API takes in several
	// forms but returns in one, where any other form would differ from the
	// cloud on every read (checkPatterns).
	Patterns map[string]string `json:"patterns,omitempty"`
	// NotCompared are fields, by dotted path and with why, that the API can
	// answer with another value than it was sent (a launch stage it lowers):
	// sent with every change of the spec, and never compared with the cloud
	// (Kind.NotCompared).
	NotCompared map[string]string `json:"notCompared,omitempty"`
	// Presence are top-level object fields, or "*" for every object field at
	// any depth that can be {} (optionalObjects), whose being set at all means something, even as {} (a security gateway's logging turns logging on):
	// one the spec sets and the API does not return is a difference
	// (Kind.Presence).
	Presence []string `json:"presence,omitempty"`
	// Note is a sentence for the kind's doc comment.
	Note string `json:"note,omitempty"`
	// Deprecated is the API server's warning on the kind's version: set when
	// a Config Connector release has the kind (docs/design.md section 3.4).
	Deprecated string `json:"deprecated,omitempty"`
	// SweepLocation is the location the live sweeper lists the kind's
	// collection in, for a collection that has no global location
	// (default global); the kind's live fixtures use it.
	SweepLocation string `json:"sweepLocation,omitempty"`
	// LocationHost: the API serves a location other than global only at
	// https://<location>-<host>/ (Discovery Engine's us and eu), which
	// the Discovery document does not say.
	LocationHost bool `json:"locationHost,omitempty"`
	// Query are the patch method's query parameters that are spec fields
	// (a CMEK config's setDefault), sent with every write.
	Query []string `json:"query,omitempty"`
	// NameInBody: the API's create also needs the resource's full name in
	// the request body, beside the ID parameter (Cloud Functions v2
	// refuses one without it: "Invalid resource name ''"), or, where the
	// create has no ID parameter, instead of it (Access Context Manager's
	// authorized orgs descriptions).
	NameInBody bool `json:"nameInBody,omitempty"`
	// IDParam names the create's query parameter that carries the ID where
	// its name does not end in Id (Apigee's name, Managed Microsoft AD's
	// domainName); the generator checks that the create has it.
	IDParam string `json:"idParam,omitempty"`
	// IDInBody: the create takes the new resource's ID, not its full name,
	// as the body's name, and has no ID parameter (Apigee's environment
	// references); the API returns the ID as name too.
	IDInBody bool `json:"idInBody,omitempty"`
	// IDField is the body field the ID goes in with IDInBody, when it is not
	// name (an Apigee developer's email; Kind.IDField). The spec has only
	// resourceID for it.
	IDField string `json:"idField,omitempty"`
	// ProjectNumber: the API answers the resource's name with its project's
	// number, not the ID the request had; the fake then does too
	// (Kind.ProjectNumber).
	ProjectNumber bool `json:"projectNumber,omitempty"`
	// ServerAssignedID: the API makes the ID (a Firebase Rules ruleset's, a
	// Dialogflow CX version's); the create takes none, and the name the
	// create answers goes to status.externalRef. spec.resourceID acquires
	// an existing resource.
	ServerAssignedID bool `json:"serverAssignedID,omitempty"`
	// NameOmits is the parent collection the API leaves out of the names it
	// answers (Kind.NameOmits).
	NameOmits string `json:"nameOmits,omitempty"`
	// ListRead: the API has no get; a read lists the collection
	// (Kind.ListField).
	ListRead bool `json:"listRead,omitempty"`
	// DeleteMethod is the custom method that deletes the resource, for an
	// API with no delete (Kind.DeleteVerb).
	DeleteMethod string `json:"deleteMethod,omitempty"`
	// CreateWrapper: the create's body is a request message holding the
	// resource under this field (Data Loss Prevention's discoveryConfig),
	// and CreateWrapperID the field beside it for the ID; without that, set
	// serverAssignedID (Kind.CreateWrapper).
	CreateWrapper   string `json:"createWrapper,omitempty"`
	CreateWrapperID string `json:"createWrapperID,omitempty"`
	// PathNames renames a part of the resource's name in the spec, by the
	// name it would have, where a field has that name (the schema of a
	// Document AI schema's version).
	PathNames map[string]string `json:"pathNames,omitempty"`
	// PatchWrapper: the patch's body is a request message holding the
	// resource under this field, with the update mask beside it in the
	// body, not a query parameter (Firebase Rules' UpdateReleaseRequest).
	PatchWrapper string `json:"patchWrapper,omitempty"`
	// MissingIs403: the API answers a get of a resource that does not
	// exist 403 PERMISSION_DENIED rather than 404 (BigLake catalogs), which
	// the Discovery document does not say (Kind.MissingIs403).
	MissingIs403 bool `json:"missingIs403,omitempty"`
	// Mockgcp: the fake cloud leaves the collection to mockgcp, which
	// serves it already (Kind.Mockgcp): a parallel kind for a resource
	// Config Connector manages, whose other tests make it through mockgcp.
	// Such a kind is not in hack/live/discokinds.tsv: sweep.sh sweeps the
	// resource in its own section, before what it depends on.
	Mockgcp bool `json:"mockgcp,omitempty"`
	// GetQuery are query parameters every get of the resource sends
	// (Kind.GetQuery): API Gateway's view FULL, without which a config's
	// source files are left out.
	GetQuery map[string]string `json:"getQuery,omitempty"`
	// ReadQuery are top-level string fields of the body that the get and
	// the delete also take as query parameters (Kind.ReadQuery): Apigee
	// looks up a security profile by its ID and its risk assessment type.
	ReadQuery []string `json:"readQuery,omitempty"`
	// Secrets are dotted paths of string fields that take Config
	// Connector's secret.Legacy (value, or valueFrom.secretKeyRef) in
	// place of the string, so a secret need not be in the manifest (a
	// Looker instance's oauthConfig.clientSecret, decision 33). The API
	// never returns them (Kind.Secrets).
	Secrets []string `json:"secrets,omitempty"`
	// SecretWaivers are spec fields the secret guard holds secret (their
	// names, or Upjet's Sensitive and write-only Terraform fields) that
	// stay plain strings, path -> why (hack/discokind/secrets_test.go).
	// Only the guard reads them.
	SecretWaivers map[string]string `json:"secretWaivers,omitempty"`
	// InputOnly are dotted paths of fields the API takes but never
	// returns ("Input only." in their descriptions), so they are never a
	// difference (Kind.InputOnly).
	InputOnly []string `json:"inputOnly,omitempty"`
	// SecretOutputs are top-level read-only string fields that hold a
	// secret the API returns (an OAuth client credential's clientSecret).
	// They are left out of status; the controller writes them to a
	// Kubernetes Secret named by spec.secretOutput.name (decision 38,
	// Kind.SecretOutputs): the mirror of Secrets.
	SecretOutputs []string `json:"secretOutputs,omitempty"`
	// CreateOnlyOutputs are SecretOutputs the API returns only in the
	// create's answer (a SCIM token's securityToken; Kind.CreateOnlyOutputs).
	CreateOnlyOutputs []string `json:"createOnlyOutputs,omitempty"`
	// SkipOutputs are top-level read-only fields left out of status, with
	// why: one whose value can hold a secret deep inside (a copy of an app
	// with its tools' tokens), or that repeats what other kinds own. The
	// controller never writes them (they are not in Kind.Output).
	SkipOutputs map[string]string `json:"skipOutputs,omitempty"`
	// DisableBeforeDelete is a top-level writable boolean field the API
	// wants true before a delete (Kind.DisableBeforeDelete).
	DisableBeforeDelete string `json:"disableBeforeDelete,omitempty"`
	// CancelBeforeDelete is the method that takes back a resource the API
	// will not delete while its output field has one of the values
	// (Kind.CancelBeforeDelete).
	CancelBeforeDelete *struct {
		Method string   `json:"method"`
		Field  string   `json:"field"`
		Values []string `json:"values"`
	} `json:"cancelBeforeDelete,omitempty"`
	// DeleteQuery are query parameters every delete sends (Kind.DeleteQuery).
	DeleteQuery map[string]string `json:"deleteQuery,omitempty"`
	// MadeOnce: creating it does something once, so one that is gone is not
	// made again (Kind.MadeOnce).
	MadeOnce bool `json:"madeOnce,omitempty"`
	// CreateRuns: the create's operation ends when the resource's work does,
	// so it is not waited for (Kind.CreateRuns).
	CreateRuns bool `json:"createRuns,omitempty"`
	// UpdateMethod names a method that replaces the resource with a PUT to
	// its name, for an API with no patch whose update is not called
	// update (Binary Authorization's replacePlatformPolicy): the kind
	// is updatable, and an update sends the whole spec with no mask
	// (Kind.UpdatePUT outside Compute Engine's shape).
	UpdateMethod string `json:"updateMethod,omitempty"`
	// Refs are spec string fields (or lists of strings) the API fills from
	// another resource, dotted path ([] after a list of objects) ->
	// target: each gets a <field>Ref beside it (<singular>Refs for a
	// list), which the controller resolves (Kind.Refs, refs.go). Where
	// Upjet resolves the same field, its target must be served by the
	// kind named here.
	Refs map[string]RefConfig `json:"refs,omitempty"`
	// RefWaivers are fields Upjet resolves from a kind served here that
	// stay plain strings, path -> why (hack/discokind/refs_test.go). Only
	// the guard reads them.
	RefWaivers map[string]string `json:"refWaivers,omitempty"`
}

// Discovery is the part of a Discovery document used here.
type Discovery struct {
	RootURL     string             `json:"rootUrl"`
	ServicePath string             `json:"servicePath"`
	Resources   map[string]*DRes   `json:"resources"`
	Schemas     map[string]*Schema `json:"schemas"`
}

type DRes struct {
	Methods   map[string]*Method `json:"methods"`
	Resources map[string]*DRes   `json:"resources"`
}

type Method struct {
	HTTPMethod string            `json:"httpMethod"`
	Path       string            `json:"path"`
	FlatPath   string            `json:"flatPath"`
	Parameters map[string]*Param `json:"parameters"`
	Request    *Schema           `json:"request"`
	Response   *Schema           `json:"response"`
}

type Param struct {
	Location    string `json:"location"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

type Schema struct {
	ID                   string             `json:"id"`
	Ref                  string             `json:"$ref"`
	Type                 string             `json:"type"`
	Format               string             `json:"format"`
	Description          string             `json:"description"`
	ReadOnly             bool               `json:"readOnly"`
	Properties           map[string]*Schema `json:"properties"`
	Items                *Schema            `json:"items"`
	AdditionalProperties *Schema            `json:"additionalProperties"`
	Enum                 []string           `json:"enum"`
}

var parentCollections = map[string]string{
	"project":        "projects",
	"folder":         "folders",
	"organization":   "organizations",
	"billingAccount": "billingAccounts",
}

func main() {
	root, _ := os.Getwd()
	discoDir := flag.String("discovery", "", "directory of Discovery documents")
	check := flag.Bool("check", false, "fail if an output would change")
	flag.Parse()

	b, err := os.ReadFile(filepath.Join(root, "hack/discokind/kinds.yaml"))
	must(err)
	var cfgs []Config
	must(yaml.UnmarshalStrict(b, &cfgs))

	upjet, err := loadUpjetFacts(root)
	must(err)
	outputs := map[string][]byte{}
	var kinds []*built
	for i := range cfgs {
		c := &cfgs[i]
		d, err := loadDiscovery(root, *discoDir, c.Discovery)
		if err != nil {
			fatalf("%s: %v", c.Kind, err)
		}
		k, err := build(c, d, upjet)
		if err != nil {
			fatalf("%s: %v", c.Kind, err)
		}
		kinds = append(kinds, k)
		path := filepath.Join("apis", k.svc, c.Version, strings.ToLower(c.Kind)+"_types.go")
		outputs[path] = gofmt(path, k.typesFile())
		kd := filepath.Join("docs/kinds", c.Kind+".md")
		if _, err := os.Stat(filepath.Join(root, kd)); err != nil {
			outputs[kd] = kindDoc(k)
		}
		gv := filepath.Join("apis", k.svc, c.Version, "groupversion_info.go")
		if _, err := os.Stat(filepath.Join(root, gv)); err != nil {
			outputs[gv] = gofmt(gv, groupVersionFile(c))
		}
	}
	outputs["pkg/controller/zz_discokinds.go"] = gofmt("zz_discokinds.go", registryFile(kinds))
	bySvc := map[string][]*built{}
	for _, k := range kinds {
		bySvc[k.svc] = append(bySvc[k.svc], k)
	}
	var stale []string
	for svc, ks := range bySvc {
		p := filepath.Join("pkg/controller/direct", svc, testPkg, "zz_discokind_test.go")
		outputs[p] = gofmt(p, testFile(ks))
		// Before decision 28 the test sat in the service's own package; a
		// copy left there would run every kind twice.
		old := filepath.Join("pkg/controller/direct", svc, "zz_discokind_test.go")
		if _, err := os.Stat(filepath.Join(root, old)); err == nil {
			stale = append(stale, old)
		}
	}
	sort.Strings(stale)
	for _, p := range stale {
		fmt.Fprintf(os.Stderr, "discokind: %s is stale: the test is in %s/ now; delete it and move testdata/discokind/ there\n", p, testPkg)
	}
	outputs["hack/live/discokinds.tsv"] = sweepFile(kinds)

	var paths []string
	for p := range outputs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	changed := 0
	for _, p := range paths {
		full := filepath.Join(root, p)
		old, _ := os.ReadFile(full)
		if bytes.Equal(old, outputs[p]) {
			continue
		}
		changed++
		if *check {
			fmt.Fprintf(os.Stderr, "discokind: %s is not current\n", p)
			continue
		}
		must(os.MkdirAll(filepath.Dir(full), 0o755))
		must(os.WriteFile(full, outputs[p], 0o644))
		fmt.Printf("discokind: wrote %s\n", p)
	}
	if len(stale) > 0 {
		fatalf("%d stale file(s)", len(stale))
	}
	if *check && changed > 0 {
		fatalf("%d file(s) are not current; run go run ./hack/discokind", changed)
	}
}

// isIDParam: a create's query parameter named ...Id is the new resource's
// ID, but for requestId (an idempotency key some APIs take beside the ID)
// and clientOperationId (Cloud DNS's name for its operation, which every
// DNS method takes).
func isIDParam(name string) bool {
	return strings.HasSuffix(name, "Id") && name != "requestId" && name != "clientOperationId"
}

func loadDiscovery(root, dir, name string) (*Discovery, error) {
	var b []byte
	var err error
	candidates := []string{}
	if dir != "" {
		candidates = append(candidates, filepath.Join(dir, name+".json"))
	}
	candidates = append(candidates,
		filepath.Join(root, ".cache/coverage/discovery", name+".json"),
		filepath.Join(root, ".cache/discokind", name+".json"))
	for _, c := range candidates {
		if b, err = os.ReadFile(c); err == nil {
			break
		}
	}
	if b == nil {
		commit, cerr := discoveryCommit(root)
		if cerr != nil {
			return nil, cerr
		}
		url := "https://raw.githubusercontent.com/googleapis/discovery-artifact-manager/" + commit + "/discoveries/" + name + ".json"
		resp, herr := http.Get(url)
		if herr != nil {
			return nil, herr
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("fetching %s: %s", url, resp.Status)
		}
		if b, err = io.ReadAll(resp.Body); err != nil {
			return nil, err
		}
		cache := filepath.Join(root, ".cache/discokind", name+".json")
		_ = os.MkdirAll(filepath.Dir(cache), 0o755)
		_ = os.WriteFile(cache, b, 0o644)
	}
	d := &Discovery{}
	return d, json.Unmarshal(b, d)
}

// discoveryCommit is the pinned discovery-artifact-manager commit.
func discoveryCommit(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "docs/coverage/sources.yaml"))
	if err != nil {
		return "", err
	}
	var s struct {
		Discovery struct {
			Commit string `json:"commit"`
		} `json:"discovery"`
	}
	if err := yaml.Unmarshal(b, &s); err != nil {
		return "", err
	}
	if s.Discovery.Commit == "" {
		return "", fmt.Errorf("no discovery commit in docs/coverage/sources.yaml")
	}
	return s.Discovery.Commit, nil
}

// built is a kind, worked out from its config and Discovery document.
type built struct {
	c           *Config
	d           *Discovery
	svc         string // logging
	baseURL     string
	name        string // the name template
	pathParams  []string
	listField   string
	deleteBatch bool
	presence    []string
	idParam     string
	createLRO   bool
	updateLRO   bool
	deleteLRO   bool
	updatable   bool
	insertStyle bool
	updatePUT   bool
	// patchCreates: no create method; patch makes the resource
	// (discokind.Kind.PatchCreates), without an update mask when the
	// method takes none (patchNoMask).
	patchCreates bool
	patchNoMask  bool
	query        map[string]*Param // c.Query's parameters
	schema       *Schema
	output       []string
	sweep        string // the collection under a project, for the sweeper
	refs         []builtRef
}

func findRes(d *Discovery, path string) *DRes {
	parts := strings.Split(path, ".")
	res := d.Resources
	var r *DRes
	for _, p := range parts {
		if res == nil {
			return nil
		}
		r = res[p]
		if r == nil {
			return nil
		}
		res = r.Resources
	}
	return r
}

var flatParamRE = regexp.MustCompile(`^\{[A-Za-z0-9_]+\}$`)

func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies"):
		return strings.TrimSuffix(s, "ies") + "y"
	case strings.HasSuffix(s, "s"):
		return strings.TrimSuffix(s, "s")
	}
	return s
}

// optionalObjects are the writable fields of s, as dotted paths with [] after
// a list, whose message can be {}: it has no required field, or no writable
// one at all. Setting such a field to {} says something (a volume's emptyDir,
// a target's disabled). The elements of a list are left out, since a list's
// length is compared, and so is a free-form map, where {} is no entries.
func optionalObjects(c *Config, d *Discovery, s *Schema) []string {
	var out []string
	var walk func(s *Schema, path string, seen []string)
	walk = func(s *Schema, path string, seen []string) {
		for f, p := range s.Properties {
			at := path + f
			if isOutput(p) || c.Skip[at] != "" {
				continue
			}
			ref := p.Ref
			if p.Type == "array" && p.Items != nil {
				ref, at = p.Items.Ref, at+"[]"
			}
			m := d.Schemas[ref]
			if ref == "" || m == nil || contains(seen, ref) {
				continue
			}
			optional := m.AdditionalProperties == nil
			for _, q := range m.Properties {
				optional = optional && (isOutput(q) || !strings.HasPrefix(strings.TrimSpace(q.Description), "Required."))
			}
			if optional && p.Type != "array" {
				out = append(out, at)
			}
			walk(m, at+".", append(append([]string(nil), seen...), ref))
		}
	}
	walk(s, "", nil)
	sort.Strings(out)
	return out
}

// undeclaredInputOnly are the writable fields the API says it never returns
// ("Input only.") that the kind does not list: compared with a read, each
// would differ for good.
func undeclaredInputOnly(c *Config, d *Discovery, s *Schema) []string {
	var out []string
	var walk func(s *Schema, path string, seen []string)
	walk = func(s *Schema, path string, seen []string) {
		for f, p := range s.Properties {
			at := path + f
			if isOutput(p) || c.Skip[at] != "" || c.NotCompared[at] != "" || contains(c.Secrets, at) || contains(c.InputOnly, at) {
				continue
			}
			if inputOnlyText.MatchString(p.Description) {
				out = append(out, at)
				continue
			}
			ref := p.Ref
			if p.Type == "array" && p.Items != nil {
				ref, at = p.Items.Ref, at+"[]"
			}
			if m := d.Schemas[ref]; ref != "" && m != nil && !contains(seen, ref) {
				walk(m, at+".", append(append([]string(nil), seen...), ref))
			}
		}
	}
	walk(s, "", nil)
	sort.Strings(out)
	return out
}

// inputOnlyText is how Discovery marks one: a sentence of its own, not
// Compute Engine's "[Input Only]", which it also writes on fields it returns.
var inputOnlyText = regexp.MustCompile(`(^|\. )Input only\.`)

// knownInputOnly are the kinds that had such a field before this check, and
// the fields: an object that sets one never settles (HFL-1737). Nothing is
// added here; a kind leaves when its fields are declared.
var knownInputOnly = map[string][]string{
	"APIGatewayAPIConfig":                         {"grpcServices[].fileDescriptorSet"},
	"CertificateManagerCertificateIssuanceConfig": {"tags"},
	"ComputeInterconnectAttachment":               {"candidateSubnets", "edgeAvailabilityDomain", "params", "subnetLength"},
	"ComputeRegionBackendBucket":                  {"params"},
	"ComputeRegionInstanceTemplate":               {"properties.disks[].initializeParams.resourceManagerTags", "properties.resourceManagerTags"},
	"ComputeSubnetwork":                           {"params"},
}

// isLRO reports whether a method answers a long-running operation: the
// schema Operation or GoogleLongrunningOperation, or an API's own copy of
// google.longrunning.Operation under another name (API Gateway's
// ApigatewayOperation), known by its fields done, name, error, metadata
// and response. Missing one made API Gateway's deletes return before the
// operation ended: the catalog's live run deleted a gateway and its config
// together, the config's delete failed "in use" while the gateway was
// still going, and the config stayed in the cloud, FAILED.
func isLRO(d *Discovery, m *Method) bool {
	if m == nil || m.Response == nil {
		return false
	}
	ref := m.Response.Ref
	if ref == "Operation" || ref == "GoogleLongrunningOperation" {
		return true
	}
	s := d.Schemas[ref]
	if s == nil || !strings.HasSuffix(ref, "Operation") {
		return false
	}
	for _, f := range []string{"done", "name", "error", "metadata", "response"} {
		if s.Properties[f] == nil {
			return false
		}
	}
	return s.Properties["done"].Type == "boolean"
}

// checkReadQuery refuses a field (Config.ReadQuery) the controller could not
// find the resource by: it is an immutable top-level string of the body, and
// a query parameter of both the get and the delete.
func checkReadQuery(c *Config, s *Schema, get, del *Method) error {
	for _, f := range c.ReadQuery {
		p := s.Properties[f]
		if p == nil || isOutput(p) || p.Type != "string" || c.Skip[f] != "" || contains(c.Secrets, f) {
			return fmt.Errorf("readQuery: %s is not a writable top-level string field, or is a secret", f)
		}
		if !contains(c.Immutable, f) {
			return fmt.Errorf("readQuery: %s finds the resource, so it must be immutable", f)
		}
		for n, m := range map[string]*Method{"get": get, "delete": del} {
			if q := m.Parameters[f]; q == nil || q.Location != "query" {
				return fmt.Errorf("readQuery: %s is not a query parameter of the %s", f, n)
			}
		}
	}
	return nil
}

// checkPatterns refuses a pattern (Config.Patterns) that would be dropped
// or could not be written: each is a valid expression with no backquote (the
// marker's own quote), on a writable top-level string field in the spec.
func checkPatterns(c *Config, s *Schema) error {
	for f, pat := range c.Patterns {
		p := s.Properties[f]
		if p == nil || isOutput(p) || p.Type != "string" || p.Format != "" || f == "name" || c.Skip[f] != "" || contains(c.Secrets, f) {
			return fmt.Errorf("patterns: %s is not a writable top-level string field of the spec", f)
		}
		if _, err := regexp.Compile(pat); err != nil || strings.Contains(pat, "`") {
			return fmt.Errorf("patterns: %s: %q is not a valid expression, or holds a backquote", f, pat)
		}
	}
	return nil
}

func build(c *Config, d *Discovery, upjet *upjetFacts) (*built, error) {
	if !strings.HasSuffix(c.Group, ".gcp.hfl.dev") {
		return nil, fmt.Errorf("group %s is not <service>.gcp.hfl.dev", c.Group)
	}
	k := &built{c: c, d: d, svc: strings.TrimSuffix(c.Group, ".gcp.hfl.dev")}
	r := findRes(d, c.Resource)
	if r == nil {
		return nil, fmt.Errorf("no resource %s in %s", c.Resource, c.Discovery)
	}
	create, get, del := r.Methods["create"], r.Methods["get"], r.Methods["delete"]
	if c.DeleteMethod != "" {
		m := r.Methods[c.DeleteMethod]
		if del != nil || m == nil || m.HTTPMethod != "POST" || m.Request == nil {
			return nil, fmt.Errorf("deleteMethod %s: not a POST method of %s, or the collection has a delete", c.DeleteMethod, c.Resource)
		}
		del = m
		if req := d.Schemas[m.Request.Ref]; req != nil && req.Properties["names"] != nil {
			k.deleteBatch = true
		}
	}
	if c.ListRead {
		list := r.Methods["list"]
		if get != nil || list == nil || list.Response == nil || create == nil || create.Request == nil || del == nil || c.DeleteMethod != "" {
			return nil, fmt.Errorf("listRead: %s has a get, or no list, create or delete", c.Resource)
		}
		for f, s := range d.Schemas[list.Response.Ref].Properties {
			if s.Type == "array" && s.Items != nil && s.Items.Ref == create.Request.Ref {
				k.listField = f
			}
		}
		if k.listField == "" {
			return nil, fmt.Errorf("listRead: %s.list answers no list of %s", c.Resource, create.Request.Ref)
		}
		// The delete's path is the resource's name too.
		get = &Method{HTTPMethod: "GET", Path: del.Path, FlatPath: del.FlatPath}
	}
	if create == nil && r.Methods["insert"] != nil {
		// Compute Engine's shape: insert with the name in the body.
		create = r.Methods["insert"]
		k.insertStyle = true
	}
	patch := r.Methods["patch"]
	if create == nil && patch != nil {
		// No create: patch makes the resource (Discovery Engine's CMEK
		// configs), and takes the ID in the name.
		create = patch
		k.patchCreates = true
		k.patchNoMask = patch.Parameters["updateMask"] == nil
	}
	if create == nil || get == nil || del == nil {
		return nil, fmt.Errorf("%s lacks create (or insert, or a patch that makes it), get or delete", c.Resource)
	}
	k.query = map[string]*Param{}
	for _, q := range c.Query {
		p := (*Param)(nil)
		if patch != nil {
			p = patch.Parameters[q]
		}
		if p == nil || p.Location != "query" || (p.Type != "boolean" && p.Type != "string") {
			return nil, fmt.Errorf("query %s: not a boolean or string query parameter of %s.patch", q, c.Resource)
		}
		if create != patch && create.Parameters[q] == nil {
			return nil, fmt.Errorf("query %s: %s.create does not take it", q, c.Resource)
		}
		k.query[q] = p
	}
	if patch == nil && k.insertStyle && r.Methods["update"] != nil {
		patch = r.Methods["update"]
		k.updatePUT = true
	}
	if c.UpdateMethod != "" {
		m := r.Methods[c.UpdateMethod]
		if m == nil || m.HTTPMethod != "PUT" || patch != nil || k.insertStyle || k.patchCreates {
			return nil, fmt.Errorf("updateMethod %s: not a PUT method of %s, or the collection has a patch already", c.UpdateMethod, c.Resource)
		}
		patch = m
		k.updatePUT = true
	}
	k.updatable = patch != nil
	k.createLRO, k.updateLRO, k.deleteLRO = isLRO(d, create), isLRO(d, patch), isLRO(d, del)
	if !k.insertStyle && !k.patchCreates {
		// The ID parameter (isIDParam).
		// Sorted, so a run does not depend on map order.
		names := make([]string, 0, len(create.Parameters))
		for n := range create.Parameters {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if c.IDParam != "" {
				if p := create.Parameters[n]; p.Location == "query" && n == c.IDParam {
					k.idParam = n
				}
				continue
			}
			if p := create.Parameters[n]; p.Location == "query" && isIDParam(n) {
				if k.idParam != "" {
					return nil, fmt.Errorf("%s.create has two ID query parameters, %s and %s", c.Resource, k.idParam, n)
				}
				k.idParam = n
			}
		}
		if c.IDParam != "" && k.idParam == "" {
			return nil, fmt.Errorf("idParam %s: %s.create has no such query parameter", c.IDParam, c.Resource)
		}
		if c.IDInBody && (k.idParam != "" || c.NameInBody) {
			return nil, fmt.Errorf("idInBody: %s.create has an ID parameter or nameInBody is set", c.Resource)
		}
		if c.ServerAssignedID && (k.idParam != "" || c.NameInBody || c.IDInBody) {
			return nil, fmt.Errorf("serverAssignedID: %s.create takes an ID, or nameInBody or idInBody is set", c.Resource)
		}
		if c.CreateWrapperID != "" && (c.CreateWrapper == "" || k.idParam != "" || c.NameInBody || c.IDInBody || c.ServerAssignedID) {
			return nil, fmt.Errorf("createWrapperID: %s.create takes the ID another way, or createWrapper is not set", c.Resource)
		}
		if k.idParam == "" && !c.NameInBody && !c.IDInBody && !c.ServerAssignedID && c.CreateWrapperID == "" {
			return nil, fmt.Errorf("%s.create has no ID query parameter (nameInBody, if it takes the name in the body)", c.Resource)
		}
	}
	prefix, flat := "", get.FlatPath
	if k.insertStyle {
		// Compute's paths are already flat, relative to servicePath.
		flat = get.Path
	} else {
		// The version prefix: what is before {+name} in get's path.
		i := strings.Index(get.Path, "{+name}")
		if i < 0 {
			return nil, fmt.Errorf("%s.get path %s has no {+name}", c.Resource, get.Path)
		}
		prefix = get.Path[:i]
	}
	k.baseURL = d.RootURL + d.ServicePath + prefix
	segs := strings.Split(strings.TrimPrefix(flat, prefix), "/")
	var out []string
	for j := 0; j < len(segs); {
		coll := segs[j]
		if j+1 >= len(segs) || !flatParamRE.MatchString(segs[j+1]) {
			// A literal segment (compute's global).
			out = append(out, coll)
			j++
			continue
		}
		switch {
		case j == 0 && len(c.Parents) > 0:
			if parentCollections[c.Parents[0]] != coll {
				return nil, fmt.Errorf("%s's name starts with %s, not the first parent's %s", c.Resource, coll, parentCollections[c.Parents[0]])
			}
			out = append(out, "{parent}")
		case j == len(segs)-2:
			out = append(out, coll, "{id}")
		default:
			p := singular(coll)
			if n := c.PathNames[p]; n != "" {
				p = n
			}
			k.pathParams = append(k.pathParams, p)
			out = append(out, coll, "{"+p+"}")
		}
		j += 2
	}
	k.name = strings.Join(out, "/")
	// Every parent has the same collection.
	first := strings.Split(c.Resource, ".")[0]
	for _, p := range c.Parents[min(1, len(c.Parents)):] {
		alt := parentCollections[p] + strings.TrimPrefix(c.Resource, first)
		if findRes(d, alt) == nil {
			return nil, fmt.Errorf("parent %s: no resource %s", p, alt)
		}
	}
	if create.Request == nil || create.Request.Ref == "" {
		return nil, fmt.Errorf("%s.create has no request schema", c.Resource)
	}
	k.schema = d.Schemas[create.Request.Ref]
	if c.CreateWrapper != "" && k.schema != nil {
		wrapped, id := k.schema.Properties[c.CreateWrapper], k.schema.Properties[c.CreateWrapperID]
		if wrapped == nil || d.Schemas[wrapped.Ref] == nil || (c.CreateWrapperID != "" && (id == nil || id.Type != "string")) {
			return nil, fmt.Errorf("createWrapper: %s is not an object field of %s, or createWrapperID %s not a string", c.CreateWrapper, create.Request.Ref, c.CreateWrapperID)
		}
		k.schema = d.Schemas[wrapped.Ref]
	}
	if k.schema == nil {
		return nil, fmt.Errorf("no schema %s", create.Request.Ref)
	}
	for from, to := range c.PathNames {
		if !contains(k.pathParams, to) || contains(k.pathParams, from) || k.schema.Properties[to] != nil {
			return nil, fmt.Errorf("pathNames: %s is not a part of the name of %s, or a field is called %s too", from, c.Resource, to)
		}
	}
	for p, why := range c.NotCompared {
		if strings.TrimSpace(why) == "" || contains(c.InputOnly, p) || contains(c.Secrets, p) {
			return nil, fmt.Errorf("notCompared: %s gives no reason, or is in secrets or inputOnly", p)
		}
	}
	// The controller treats them as fields the API does not return.
	c.InputOnly = append(c.InputOnly, slices.Sorted(maps.Keys(c.NotCompared))...)
	for _, p := range append(append([]string(nil), c.Secrets...), c.InputOnly...) {
		f := fieldAt(d, k.schema, p)
		if f == nil || isOutput(f) {
			return nil, fmt.Errorf("secrets/inputOnly: %s is not a writable field of %s", p, create.Request.Ref)
		}
	}
	if err := checkPatterns(c, k.schema); err != nil {
		return nil, err
	}
	if err := checkReadQuery(c, k.schema, get, del); err != nil {
		return nil, err
	}
	k.presence = c.Presence
	if len(c.Presence) == 1 && c.Presence[0] == "*" {
		if k.presence = optionalObjects(c, d, k.schema); len(k.presence) == 0 {
			return nil, fmt.Errorf("presence: %s has no writable object field that can be {}", create.Request.Ref)
		}
	} else {
		for _, f := range c.Presence {
			if p := k.schema.Properties[f]; p == nil || isOutput(p) || p.Ref == "" || c.Skip[f] != "" {
				return nil, fmt.Errorf("presence: %s is not a writable top-level object field of %s", f, create.Request.Ref)
			}
		}
	}
	if len(c.SecretOutputs) > 0 && k.schema.Properties["secretOutput"] != nil {
		return nil, fmt.Errorf("secretOutputs: %s has a field secretOutput, which the spec's Secret name would hide", create.Request.Ref)
	}
	for _, p := range c.SecretOutputs {
		f := k.schema.Properties[p]
		if f == nil || !isOutput(f) || f.Type != "string" || f.Format != "" {
			return nil, fmt.Errorf("secretOutputs: %s is not a top-level read-only string field of %s", p, create.Request.Ref)
		}
	}
	for _, p := range c.CreateOnlyOutputs {
		if !contains(c.SecretOutputs, p) {
			return nil, fmt.Errorf("createOnlyOutputs: %s is not in secretOutputs", p)
		}
	}
	// A write-only field the API calls Immutable is sent on create only
	// (createOnly), as if kinds.yaml's immutable listed it: sending it again
	// when its Secret changes would fail every update after that.
	for _, p := range append(slices.Clone(c.InputOnly), c.Secrets...) {
		top, _, _ := strings.Cut(p, ".")
		if f := k.schema.Properties[top]; f != nil && strings.Contains(f.Description, "Immutable.") && !contains(c.Immutable, top) {
			c.Immutable = append(c.Immutable, top)
		}
	}
	if c.IDField != "" {
		if f := k.schema.Properties[c.IDField]; !c.IDInBody || f == nil || isOutput(f) || f.Type != "string" {
			return nil, fmt.Errorf("idField: %s is not a writable string field of %s, or idInBody is not set", c.IDField, create.Request.Ref)
		}
		if c.Skip == nil {
			c.Skip = map[string]string{}
		}
		c.Skip[c.IDField] = "the resource's ID (resourceID)"
	}
	for p, why := range c.SkipOutputs {
		if f := k.schema.Properties[p]; f == nil || !isOutput(f) || p == "name" || contains(c.SecretOutputs, p) {
			return nil, fmt.Errorf("skipOutputs: %s is not a top-level read-only field of %s that status would have", p, create.Request.Ref)
		}
		if strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("skipOutputs: %s gives no reason", p)
		}
	}
	if p := c.DisableBeforeDelete; p != "" {
		f := k.schema.Properties[p]
		if f == nil || isOutput(f) || f.Type != "boolean" || !k.updatable {
			return nil, fmt.Errorf("disableBeforeDelete: %s is not a top-level writable boolean field of %s that patch can set", p, create.Request.Ref)
		}
	}
	if fs := undeclaredInputOnly(c, d, k.schema); strings.Join(fs, " ") != strings.Join(knownInputOnly[c.Kind], " ") {
		return nil, fmt.Errorf("the API never returns [%s] (\"Input only.\"; knownInputOnly has [%s]): list each in inputOnly, secrets, notCompared or skip",
			strings.Join(fs, ", "), strings.Join(knownInputOnly[c.Kind], ", "))
	}
	if sd := c.SoftDelete; sd != nil {
		if f, _ := fieldAtPath(d, k.schema, sd.Field); f == nil || !contains(f.Enum, sd.Value) {
			return nil, fmt.Errorf("softDelete: %s is not a field of %s that can be %s", sd.Field, create.Request.Ref, sd.Value)
		}
	}
	if c.NameOmits != "" && (!c.ServerAssignedID || !contains(strings.Split(c.Resource, "."), c.NameOmits)) {
		return nil, fmt.Errorf("nameOmits: %s is not a parent collection of %s, or the kind is not serverAssignedID", c.NameOmits, c.Resource)
	}
	if c.CreateRuns && (create.Response.Ref != "Operation" || c.ServerAssignedID) {
		return nil, fmt.Errorf("createRuns: the create of %s answers no operation, or the API makes the ID", c.Resource)
	}
	for q := range c.DeleteQuery {
		if del.Parameters[q] == nil {
			return nil, fmt.Errorf("deleteQuery: the delete of %s takes no %s", c.Resource, q)
		}
	}
	if cb := c.CancelBeforeDelete; cb != nil {
		f := k.schema.Properties[cb.Field]
		if f == nil || !isOutput(f) || len(cb.Values) == 0 {
			return nil, fmt.Errorf("cancelBeforeDelete: %s is not a top-level read-only field of %s, or no value is given", cb.Field, create.Request.Ref)
		}
		for _, v := range cb.Values {
			if !contains(f.Enum, v) {
				return nil, fmt.Errorf("cancelBeforeDelete: %s is never %s", cb.Field, v)
			}
		}
		if r.Methods[cb.Method] == nil {
			return nil, fmt.Errorf("cancelBeforeDelete: %s has no %s", c.Resource, cb.Method)
		}
	}
	for f, s := range k.schema.Properties {
		if isOutput(s) || (k.insertStyle && f == "fingerprint") {
			// A compute fingerprint is read and sent back by the
			// controller, never set by the spec.
			if c.SkipOutputs[f] == "" {
				k.output = append(k.output, f)
			}
		} else if contains(k.pathParams, f) || (len(c.Parents) > 0 && f == c.Parents[0]) {
			// The name's parts are the spec's own fields, which are
			// strings; anything else is another field of the same name.
			if s.Type != "string" {
				return nil, fmt.Errorf("%s: field %s has the name of a part of the resource's name; give that part another with pathNames", c.Resource, f)
			}
			if c.Skip == nil {
				c.Skip = map[string]string{}
			}
			c.Skip[f] = "part of the name"
		}
	}
	sort.Strings(k.output)
	var err error
	if k.refs, err = buildRefs(c, d, k.schema, k.pathParams, upjet); err != nil {
		return nil, err
	}
	if contains(c.Parents, "project") {
		k.sweep = strings.Replace(collectionTemplate(k.name), "{parent}", "projects/{project}", 1)
	}
	return k, nil
}

// fieldAt is the schema of the field at a dotted path under s, through
// objects and $refs (not lists), or nil.
func fieldAt(d *Discovery, s *Schema, path string) *Schema {
	for _, part := range strings.Split(path, ".") {
		if s != nil && s.Ref != "" {
			s = d.Schemas[s.Ref]
		}
		if s == nil {
			return nil
		}
		s = s.Properties[part]
	}
	return s
}

func collectionTemplate(name string) string {
	return name[:strings.LastIndex(name, "/")]
}

func isOutput(s *Schema) bool {
	d := strings.TrimSpace(s.Description)
	return s.ReadOnly || strings.HasPrefix(d, "Output only") || strings.HasPrefix(d, "[Output Only]")
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

func must(err error) {
	if err != nil {
		fatalf("%v", err)
	}
}

func fatalf(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "discokind: "+f+"\n", a...)
	os.Exit(1)
}

func gofmt(path string, b []byte) []byte {
	out, err := format.Source(b)
	if err != nil {
		fatalf("formatting %s: %v\n%s", path, err, b)
	}
	return out
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// goName is a Go field name for a JSON field: initialisms as Go writes them,
// and no leading underscore (in-toto's _type), which would leave the field
// unexported and out of the CRD.
func goName(s string) string {
	n := upperFirst(strings.TrimLeft(s, "_"))
	for _, r := range []struct{ from, to string }{{"Id", "ID"}, {"Uri", "URI"}, {"Url", "URL"}, {"Ip", "IP"}} {
		if strings.HasSuffix(n, r.from) {
			n = strings.TrimSuffix(n, r.from) + r.to
		}
		n = strings.ReplaceAll(n, r.from+"s", r.to+"s")
	}
	return n
}
