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

// Package discokind reconciles kinds whose Google Cloud API is a standard
// resource collection (AIP-121 to AIP-135: create with an ID, get, patch
// with an update mask, delete), described by the API's Discovery document.
// One generic controller serves every such kind: the kind's spec, minus its
// parent reference and the fields that make up its name, is the request
// body as it is (the CRD's field names are the API's), and the API's
// read-only fields go to status.observedState. hack/discokind generates a
// kind's Go types and its Kind descriptor from the Discovery document;
// docs/throughput.md says why and docs/design.md section 2.4 what it covers.
package discokind

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// CancelBeforeDelete is Kind.CancelBeforeDelete: a POST to the resource's
// Method while its output Field has one of Values.
type CancelBeforeDelete struct {
	Method, Field string
	Values        []string
}

// Waiting reports whether got, a read's answer, must be cancelled before it
// is deleted; nothing must for a nil CancelBeforeDelete.
func (c *CancelBeforeDelete) Waiting(got map[string]any) bool {
	if c == nil {
		return false
	}
	v, _ := got[c.Field].(string)
	return slices.Contains(c.Values, v)
}

// Kind describes one kind and the API collection behind it.
type Kind struct {
	GVK     schema.GroupVersionKind
	CRDName string
	// BaseURL is the API's root with its version and a trailing slash,
	// https://logging.googleapis.com/v2/.
	BaseURL string
	// Name is the resource name template, for example
	// "{parent}/locations/{location}/savedQueries/{id}". {parent} is the
	// parent reference's name (projects/P, folders/F, organizations/O or
	// billingAccounts/B), {id} is spec.resourceID or metadata.name, and any
	// other {field} is the spec string field of that name.
	Name string
	// Parents are the parent kinds the spec may reference, each by its own
	// field: project (projectRef), folder (folderRef), organization
	// (organizationRef), billingAccount (billingAccountRef). Exactly one is
	// set. Empty when Name has no {parent}.
	Parents []string
	// IDParam is the create request's query parameter that carries the ID
	// (savedQueryId).
	IDParam string
	// CreateLRO, UpdateLRO and DeleteLRO say which methods answer a
	// long-running operation rather than the resource.
	CreateLRO, UpdateLRO, DeleteLRO bool
	// Updatable is whether the API has a patch (or, with UpdatePUT, an
	// update) method; without one every field is immutable.
	Updatable bool
	// InsertStyle is Compute Engine's shape: create (insert) takes the ID as
	// the body's name, not a query parameter; a patch is a merge of the
	// fields sent (no update mask) with the resource's fingerprint; and
	// operations are compute operations, polled at their selfLink.
	InsertStyle bool
	// UpdatePUT: the API changes a resource with update (PUT, the whole
	// resource) rather than patch. Outside Compute Engine's shape the PUT
	// may have another name (Binary Authorization's replacePlatformPolicy,
	// kinds.yaml updateMethod); it takes the whole spec with no mask.
	UpdatePUT bool
	// PatchCreates: the API has no create method; patch, sent to the
	// resource's name, makes the resource as well as changing it (Discovery
	// Engine's CMEK configs). Create and update both patch the spec's whole
	// body.
	PatchCreates bool
	// PatchNoMask: the API's patch takes no update mask; the body is every
	// field the spec sets.
	PatchNoMask bool
	// LocationHost: the API serves a location other than global at
	// https://<location>-<host>/ (Discovery Engine's us and eu); BaseURL's
	// own host serves global and names without a location
	// (LocationBaseURL).
	LocationHost bool
	// Query are spec fields that are the write methods' query parameters,
	// not body fields (a CMEK config's setDefault). The API never returns
	// them, so they are sent with every write and never compared.
	Query []string
	// NameInBody: create also sends the resource's full name as the body's
	// name, beside the ID parameter, as Terraform does for the kind; the
	// API refuses a create without it (Cloud Functions v2: "Invalid
	// resource name '' for pattern projects/*/locations/*/functions/*").
	// With no IDParam, the name in the body is the only place the ID goes
	// (Access Context Manager's authorized orgs descriptions, whose create
	// takes no ID parameter).
	NameInBody bool
	// IDInBody: create takes the resource's ID (not its full name) as the
	// body's name and has no ID parameter (Apigee's environment
	// references).
	IDInBody bool
	// IDField is the body field an IDInBody kind's ID goes in, when it is
	// not name (an Apigee developer's email).
	IDField string
	// ListField: the API has no get, so a read lists the collection and
	// finds the resource by its name in this field of the answer (Firebase's
	// SHA certificates).
	ListField string
	// DeleteVerb: the API deletes with this custom method, a POST to
	// name:verb (Firebase's remove), or with DeleteBatch a POST to
	// collection:verb with the name in the body (Dialogflow CX's
	// batchDelete), not with DELETE.
	DeleteVerb  string
	DeleteBatch bool
	// CreateWrapper: create's body is a request message holding the resource
	// under this field (Data Loss Prevention's {discoveryConfig: ...}), with
	// the ID, unless the API makes it, in the CreateWrapperID field beside it.
	CreateWrapper, CreateWrapperID string
	// ProjectNumber: the API names the resource under its project's number,
	// whatever the request had (Firebase App Check). Only the fake reads it,
	// to answer as the API does.
	ProjectNumber bool
	// ServerAssignedID: the API makes the resource's ID and the create
	// takes none (a Firebase Rules ruleset). The object's resource is the
	// one its create made, recorded in status.externalRef; spec.resourceID
	// acquires an existing one instead. A create whose answer is lost
	// before status records it leaves a resource the next create does not
	// know about, as Terraform's would.
	ServerAssignedID bool
	// NameOmits is the parent collection of a ServerAssignedID kind that the
	// API leaves out of the names it answers: a channel partner's customer
	// is made in accounts/A/channelPartnerLinks/P/customers and named
	// accounts/A/customers/C. It is still read at the longer name.
	NameOmits string
	// PatchWrapper: the patch's body is a request message holding the
	// resource under this field and the update mask beside it
	// (UpdateReleaseRequest's release and updateMask).
	PatchWrapper string
	// Output are the API's read-only top-level fields that go to
	// status.observedState (name goes to status.externalRef instead).
	Output []string
	// SoftDelete, when set, is a read-only field and the value it takes
	// when the resource is deleted but still answers a get (an OAuth
	// client's state DELETED); such a resource counts as gone.
	SoftDelete *FieldValue
	// MissingIs403: the API answers a get of a resource that does not
	// exist 403 PERMISSION_DENIED, not 404, even to an admin of it (BigLake
	// catalogs, found by the catalog's live runs). Before it has made or
	// acquired the resource (no status.externalRef), the controller reads
	// such a 403 as not found and creates it, as Terraform does (it never
	// reads before a create); a real denial then fails the create. Once the
	// object has a resource, a 403 is a denial, as for any kind, on update;
	// while deleting, a 403 on the read or the delete counts as gone only
	// when a listing proves the resource, or a parent of it, gone
	// (GoneAfter403): a catalog's delete takes its databases and tables
	// along, and they then answer 403 (krm-packages repository run
	// cat-11141549-4cb0).
	MissingIs403 bool
	// Mockgcp: the fake cloud (pkg/discokind/fake) leaves the collection to
	// mockgcp, which already serves it and which other tests' requests for
	// it rely on (a subnetwork, a service attachment): a parallel kind of
	// ours for a resource Config Connector also manages (decision 19).
	Mockgcp bool
	// GetQuery are query parameters every get of the resource sends: API
	// Gateway's view=FULL, without which a config's get leaves out its
	// source files (openapiDocuments), which the spec sets, so the spec
	// and the cloud would always differ.
	GetQuery map[string]string
	// ReadQuery are top-level spec fields the get and the delete also take
	// as query parameters: an Apigee security profile is looked up by its
	// ID and its riskAssessmentType, so without it one of API Hub's is
	// never found, and is left behind on delete.
	ReadQuery []string
	// FakeDefaults are values of read-only fields the fake cloud sets on
	// create (state: ACTIVE), where the real API sets them.
	FakeDefaults map[string]any
	// Secrets are the dotted paths of string fields the spec takes as
	// Config Connector's secret.Legacy, `value` or
	// `valueFrom.secretKeyRef` (a Looker instance's
	// oauthConfig.clientSecret): the controller reads the Secret and sends
	// the string. They are input-only too (InputOnly).
	Secrets []string
	// InputOnly are dotted paths of fields the API takes but never
	// returns (a Looker instance's oauthConfig.clientId). They are never
	// a difference. They are sent on create, with any patch of their
	// top-level field, and whenever their version changes: a digest of
	// their values and of each Secret's name, key and resourceVersion
	// (never a Secret's value), kept in status.inputVersion, as
	// ComputeRouter keeps md5AuthenticationKeysVersion.
	InputOnly []string
	// CreateOnly are top-level fields that hold input-only fields and that
	// the API cannot patch. They are sent on create only: never again when
	// status.inputVersion was not recorded (an adopted resource, or an
	// interrupted create).
	CreateOnly []string
	// SecretOutputs are top-level read-only string fields that hold a
	// secret the API returns (an OAuth client credential's clientSecret, a
	// SCIM token's securityToken). They never go to status: the controller
	// writes them to a Kubernetes Secret in the object's namespace, owned
	// by the object, named by spec.secretOutput.name (default the object's
	// name), each under the field's name (docs/design.md decision 38).
	SecretOutputs []string
	// CreateOnlyOutputs are SecretOutputs the API returns only in the
	// create's answer, never on a read (a SCIM token's securityToken): if
	// their Secret is lost, the value is gone, and the resource must be
	// deleted and made again.
	CreateOnlyOutputs []string
	// DisableBeforeDelete is a top-level boolean field the API wants true
	// before it deletes the resource (an OAuth client credential's
	// disabled: "Before deleting an OauthClientCredential, it should first
	// be disabled"); the controller patches it to true first.
	DisableBeforeDelete string
	// CancelBeforeDelete, when set, is the method that takes back a resource
	// the API will not delete while it waits (a queued Compute Engine resize
	// request). The controller calls it first when Field has one of Values.
	CancelBeforeDelete *CancelBeforeDelete
	// DeleteQuery are query parameters every delete sends (a batch job's
	// force, which deletes its record for each bucket with it).
	DeleteQuery map[string]string
	// MadeOnce: creating the resource does something once (a resize request
	// adds machines), so one this object made that is then gone is not made
	// again: the object says so instead.
	MadeOnce bool
	// CreateRuns: the operation a create answers ends when the resource's
	// work does (a batch job's), so the controller does not wait for it. It
	// records the resource at once; deleting the object can then stop the
	// work.
	CreateRuns bool
	// NotCompared are the InputOnly fields that the API does return, but can
	// answer with another value than it was sent (a Cloud Run launch stage it
	// lowers). An update of any other field sends them too, since what they
	// say can be a condition of that change.
	NotCompared []string
	// Presence are object fields, as dotted paths with [] after a list,
	// that mean something by being set at all, even as {} (a BeyondCorp
	// gateway's logging; a discovery target's disabled). Subset takes an
	// empty object for an absent one, so without this, setting one on a
	// resource that lacks it would change nothing and report Ready.
	Presence []string
	// Refs are the spec fields a reference beside them can fill
	// (kinds.yaml refs; refs.go): the controller resolves each reference
	// before it compares or writes.
	Refs []Ref
}

// SecretOutputSpec is the spec field that names the Secret a kind with
// SecretOutputs writes to.
const SecretOutputSpec = "secretOutput"

// ReadQueryOf are the query parameters of a get and of a delete of the
// resource spec describes (GetQuery, ReadQuery).
func (k *Kind) ReadQueryOf(spec map[string]any) (get, del map[string]string) {
	get, del = maps.Clone(k.GetQuery), maps.Clone(k.DeleteQuery)
	for _, f := range k.ReadQuery {
		v, _ := spec[f].(string)
		if v == "" {
			continue
		}
		if get == nil {
			get = map[string]string{}
		}
		if del == nil {
			del = map[string]string{}
		}
		get[f], del[f] = v, v
	}
	return get, del
}

// Resend are the top-level fields Update sends again because the spec's
// input-only fields may have changed: WriteOnlySet without CreateOnly.
func (k *Kind) Resend(body map[string]any) []string {
	var out []string
	for _, f := range k.WriteOnlySet(body) {
		if !slices.Contains(k.CreateOnly, f) {
			out = append(out, f)
		}
	}
	return out
}

// WithNotCompared is an update's mask with the NotCompared fields that body
// sets, but no mask at all when nothing else changes.
func (k *Kind) WithNotCompared(mask []string, body map[string]any) []string {
	if len(mask) == 0 {
		return mask
	}
	var also []string
	for _, p := range k.NotCompared {
		f, _, _ := strings.Cut(p, ".")
		if body[f] != nil && !slices.Contains(k.CreateOnly, f) {
			also = append(also, f)
		}
	}
	return union(mask, also)
}

// writeOnly are InputOnly and Secrets.
func (k *Kind) writeOnly() []string {
	return append(append([]string(nil), k.InputOnly...), k.Secrets...)
}

// Comparable is body without its input-only fields (InputOnly and
// Secrets), the part a read of the resource can show.
func (k *Kind) Comparable(body map[string]any) map[string]any {
	paths := k.writeOnly()
	if len(paths) == 0 {
		return body
	}
	out := runtime.DeepCopyJSON(body)
	for _, p := range paths {
		unstructured.RemoveNestedField(out, strings.Split(p, ".")...)
	}
	return out
}

// WriteOnlySet are the top-level fields of body that hold an input-only
// field (InputOnly or Secrets) it sets, sorted.
func (k *Kind) WriteOnlySet(body map[string]any) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range k.writeOnly() {
		parts := strings.Split(p, ".")
		if _, found, _ := unstructured.NestedFieldNoCopy(body, parts...); found && !seen[parts[0]] {
			seen[parts[0]] = true
			out = append(out, parts[0])
		}
	}
	sort.Strings(out)
	return out
}

// FieldValue is a field, a dotted path when it is inside objects
// (status.state), and a value of it.
type FieldValue struct {
	Field string
	Value string
}

// In reports whether obj's field has the value; a nil FieldValue has none.
func (f *FieldValue) In(obj map[string]any) bool {
	if f == nil {
		return false
	}
	v, _, _ := unstructured.NestedString(obj, strings.Split(f.Field, ".")...)
	return v == f.Value
}

// Set gives obj's field the value.
func (f *FieldValue) Set(obj map[string]any) {
	path := strings.Split(f.Field, ".")
	for _, p := range path[:len(path)-1] {
		m, ok := obj[p].(map[string]any)
		if !ok {
			m = map[string]any{}
			obj[p] = m
		}
		obj = m
	}
	obj[path[len(path)-1]] = f.Value
}

var paramRE = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// PathParams are the spec fields that make up the name: every {field} of
// Name but {parent} and {id}.
func (k *Kind) PathParams() []string {
	var out []string
	for _, m := range paramRE.FindAllStringSubmatch(k.Name, -1) {
		if m[1] != "parent" && m[1] != "id" {
			out = append(out, m[1])
		}
	}
	return out
}

// CollectionOf is the collection a resource name is in: the name without
// its last two segments' ID ("projects/p/locations/global/savedQueries").
func CollectionOf(name string) string {
	i := strings.LastIndex(name, "/")
	if i < 0 {
		return ""
	}
	return name[:i]
}

// ParentOf is the name of the collection's parent.
func ParentOf(name string) string {
	return CollectionOf(CollectionOf(name))
}

// LocationOf is the location segment of a resource or operation name
// (".../locations/us/..."), or "".
func LocationOf(name string) string {
	parts := strings.Split(name, "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "locations" {
			return parts[i+1]
		}
	}
	return ""
}

// LocationBaseURL is base with its host prefixed by the name's location
// ("https://discoveryengine.googleapis.com/v1/" for
// projects/p/locations/us/... is "https://us-discoveryengine.googleapis.com/v1/"),
// or base itself for global and for a name without a location.
func LocationBaseURL(base, name string) string {
	loc := LocationOf(name)
	if loc == "" || loc == "global" || !strings.HasPrefix(base, "https://") || !locationRE.MatchString(loc) {
		// A location that is not a location's name never becomes part of
		// a host (Render refuses one first; HFL-909 review).
		return base
	}
	return "https://" + loc + "-" + strings.TrimPrefix(base, "https://")
}

// QueryOf is the query parameters a spec sets (Query), as strings.
func (k *Kind) QueryOf(spec map[string]any) map[string]string {
	out := map[string]string{}
	for _, f := range k.Query {
		if v, ok := spec[f]; ok && v != nil {
			out[f] = fmt.Sprint(v)
		}
	}
	return out
}

// WrapCreate is the body a create of the resource with this ID sends: body
// itself, or the request message that holds it (CreateWrapper).
func (k *Kind) WrapCreate(body map[string]any, id string) map[string]any {
	if k.CreateWrapper == "" {
		return body
	}
	out := map[string]any{k.CreateWrapper: body}
	if k.CreateWrapperID != "" {
		out[k.CreateWrapperID] = id
	}
	return out
}

// BodyIDField is the body field the ID of an IDInBody kind goes in.
func (k *Kind) BodyIDField() string {
	if k.IDField != "" {
		return k.IDField
	}
	return "name"
}

// RefField is the spec field of a parent kind.
func RefField(parent string) string { return parent + "Ref" }

// parentPrefixes are the collections the parents' names start with.
var parentPrefixes = map[string]string{
	"project":        "projects",
	"folder":         "folders",
	"organization":   "organizations",
	"billingAccount": "billingAccounts",
}

// NameRegexp matches the names of this kind's resources (not a
// collection, not an operation).
func (k *Kind) NameRegexp() *regexp.Regexp {
	var alts []string
	for _, p := range k.Parents {
		alts = append(alts, parentPrefixes[p])
	}
	var segs []string
	for _, s := range strings.Split(k.Name, "/") {
		switch {
		case s == "{parent}":
			segs = append(segs, "(?:"+strings.Join(alts, "|")+")/[^/]+")
		case paramRE.MatchString(s):
			segs = append(segs, "[^/]+")
		default:
			segs = append(segs, regexp.QuoteMeta(s))
		}
	}
	return regexp.MustCompile("^" + strings.Join(segs, "/") + "$")
}

// Render fills Name's template.
func (k *Kind) Render(parent, id string, params map[string]string) (string, error) {
	var missing []string
	out := paramRE.ReplaceAllStringFunc(k.Name, func(s string) string {
		p := s[1 : len(s)-1]
		var v string
		switch p {
		case "parent":
			v = parent
		case "id":
			v = id
		default:
			v = params[p]
		}
		if v == "" {
			missing = append(missing, p)
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%s: no value for %s in the name %s", k.GVK.Kind, strings.Join(missing, ", "), k.Name)
	}
	// A part of the name goes into the request's path (and a location into
	// its host, LocationBaseURL): it may not end the path or name a host.
	for p, v := range params {
		if p == "location" && v != "" && !locationRE.MatchString(v) {
			return "", fmt.Errorf("%s: location %q is not a location's name (%s)", k.GVK.Kind, v, locationRE)
		}
		if strings.ContainsAny(v, "?#%\\ \t\r\n") {
			return "", fmt.Errorf("%s: %s %q may not hold ?, #, %%, a backslash or a space", k.GVK.Kind, p, v)
		}
	}
	if strings.ContainsAny(id, "?#%\\ \t\r\n") {
		return "", fmt.Errorf("%s: the ID %q may not hold ?, #, %%, a backslash or a space", k.GVK.Kind, id)
	}
	if strings.ContainsAny(parent, "?#%\\ \t\r\n") {
		return "", fmt.Errorf("%s: the parent %q may not hold ?, #, %%, a backslash or a space", k.GVK.Kind, parent)
	}
	return out, nil
}

// CheckLocation refuses a value that is not a location's name. A location
// becomes part of an API host, so anything else could send the manager's
// credentials to another host.
func CheckLocation(location string) error {
	if !locationRE.MatchString(location) {
		return fmt.Errorf("location %q is not a location's name (%s)", location, locationRE)
	}
	return nil
}

// locationRE is a location's name: us, us-central1, europe-west4-a.
var locationRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

var registered []*Kind

// Register adds a kind; the generated registry calls it.
func Register(k *Kind) { registered = append(registered, k) }

// Kinds are the registered kinds.
func Kinds() []*Kind { return registered }

// ByKind is the registered kind of that name, or nil.
func ByKind(kind string) *Kind {
	for _, k := range registered {
		if k.GVK.Kind == kind {
			return k
		}
	}
	return nil
}
