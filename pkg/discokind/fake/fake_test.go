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

package fake

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"

	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
)

type unreachable struct{}

func (unreachable) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("not for the fake")
}

func TestStandardCollection(t *testing.T) {
	ctx := context.Background()
	for _, lro := range []bool{false, true} {
		k := &discokind.Kind{
			BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/locations/{location}/widgets/{id}",
			Parents: []string{"project", "folder"}, IDParam: "widgetId", Updatable: true,
			CreateLRO: lro, UpdateLRO: lro, DeleteLRO: lro,
			Output:     []string{"createTime", "state", "updateTime"},
			SoftDelete: &discokind.FieldValue{Field: "state", Value: "DELETED"}, FakeDefaults: map[string]any{"state": "ACTIVE"},
		}
		api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
		name := "projects/p/locations/global/widgets/w1"
		op, err := api.Do(ctx, http.MethodPost, "projects/p/locations/global/widgets", map[string]string{"widgetId": "w1"}, map[string]any{"color": "red", "size": 3})
		if err != nil {
			t.Fatal(err)
		}
		if lro {
			if op, err = api.Wait(ctx, op); err != nil {
				t.Fatal(err)
			}
		}
		if op["name"] != name || op["state"] != "ACTIVE" || op["createTime"] == nil {
			t.Errorf("created %v", op)
		}
		if _, err := api.Do(ctx, http.MethodPost, "projects/p/locations/global/widgets", map[string]string{"widgetId": "w1"}, map[string]any{}); !direct.HasHTTPCode(err, 409) {
			t.Errorf("a second create: %v, want 409", err)
		}
		if _, err := api.Do(ctx, http.MethodPatch, name, map[string]string{"updateMask": "color,size"}, map[string]any{"color": "blue"}); err != nil {
			t.Fatal(err)
		}
		got, err := api.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if got["color"] != "blue" || got["size"] != nil {
			t.Errorf("after the patch: %v", got)
		}
		list, err := api.Get(ctx, "projects/p/locations/global/widgets")
		if err != nil {
			t.Fatal(err)
		}
		if items, _ := list["widgets"].([]any); len(items) != 1 {
			t.Errorf("list: %v", list)
		}
		if _, err := api.Get(ctx, "folders/f/locations/global/widgets/w1"); !direct.IsNotFound(err) {
			t.Errorf("another parent's widget: %v, want 404", err)
		}
		if _, err := api.Do(ctx, http.MethodDelete, name, nil, nil); err != nil {
			t.Fatal(err)
		}
		if got, _ := api.Get(ctx, name); got["state"] != "DELETED" {
			t.Errorf("a soft-deleted widget: %v", got)
		}
		if _, err := api.Do(ctx, http.MethodDelete, name, nil, nil); !direct.IsNotFound(err) {
			t.Errorf("deleting twice: %v, want 404", err)
		}
		if _, err := api.Get(ctx, "projects/p/other/x"); err == nil || direct.IsNotFound(err) {
			t.Errorf("a path the fake does not serve should reach the next round tripper: %v", err)
		}
	}
}

func TestComputeInsertStyle(t *testing.T) {
	ctx := context.Background()
	for _, put := range []bool{false, true} {
		k := &discokind.Kind{
			BaseURL: "https://compute.googleapis.com/compute/v1/", Name: "{parent}/regions/{region}/widgets/{id}",
			Parents: []string{"project"}, InsertStyle: true, UpdatePUT: put, Updatable: true,
			CreateLRO: true, UpdateLRO: true, DeleteLRO: true,
			Output: []string{"creationTimestamp", "fingerprint", "id", "selfLink"},
		}
		api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
		path := "projects/p/regions/r/widgets/w1"
		op, err := api.Do(ctx, http.MethodPost, "projects/p/regions/r/widgets", nil, map[string]any{"name": "w1", "color": "red", "size": 3})
		if err != nil {
			t.Fatal(err)
		}
		if op["kind"] != "compute#operation" {
			t.Fatalf("insert answered %v", op)
		}
		if _, err := api.Wait(ctx, op); err != nil {
			t.Fatal(err)
		}
		got, err := api.Get(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if got["name"] != "w1" || got["selfLink"] != k.BaseURL+path || got["fingerprint"] == nil {
			t.Errorf("inserted %v", got)
		}
		if _, err := api.Do(ctx, http.MethodPatch, path, nil, map[string]any{"name": "w1", "color": "blue", "fingerprint": "stale"}); !direct.HasHTTPCode(err, 412) && !put {
			t.Errorf("a stale fingerprint: %v, want 412", err)
		}
		method := http.MethodPatch
		if put {
			method = http.MethodPut
		}
		op, err = api.Do(ctx, method, path, nil, map[string]any{"name": "w1", "color": "blue", "fingerprint": got["fingerprint"]})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Wait(ctx, op); err != nil {
			t.Fatal(err)
		}
		got, _ = api.Get(ctx, path)
		if got["color"] != "blue" || (put && got["size"] != nil) || (!put && got["size"] == nil) {
			t.Errorf("after %s: %v", method, got)
		}
		list, _ := api.Get(ctx, "projects/p/regions/r/widgets")
		if items, _ := list["items"].([]any); len(items) != 1 {
			t.Errorf("list: %v", list)
		}
		op, err = api.Do(ctx, http.MethodDelete, path, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := api.Wait(ctx, op); err != nil {
			t.Fatal(err)
		}
		if _, err := api.Get(ctx, path); !direct.IsNotFound(err) {
			t.Errorf("after delete: %v", err)
		}
	}
}

// next records the requests the fake passes on.
type next struct{ paths []string }

func (n *next) RoundTrip(req *http.Request) (*http.Response, error) {
	n.paths = append(n.paths, req.Method+" "+req.URL.Path)
	return jsonResponse(req, http.StatusOK, map[string]any{"etag": "BwE="})
}

// A custom method on an object, such as :getIamPolicy, is not the
// collection's: it reaches the next round tripper (mockgcp, which serves
// the IAM verbs for every resource), not the fake's "not found". Before,
// a kind's name pattern took ".../widgets/w1:getIamPolicy" for an object
// called "w1:getIamPolicy".
func TestCustomMethodsReachNext(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/locations/{location}/widgets/{id}",
		Parents: []string{"project"}, IDParam: "widgetId", Updatable: true,
	}
	n := &next{}
	api := &discokind.API{HTTP: &http.Client{Transport: New(n, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	name := "projects/p/locations/global/widgets/w1"
	if _, err := api.Do(ctx, http.MethodPost, "projects/p/locations/global/widgets", map[string]string{"widgetId": "w1"}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, verb string }{
		{http.MethodGet, "getIamPolicy"}, {http.MethodPost, "getIamPolicy"},
		{http.MethodPost, "setIamPolicy"}, {http.MethodPost, "testIamPermissions"},
	} {
		if _, err := api.Do(ctx, c.method, name+":"+c.verb, nil, map[string]any{}); err != nil {
			t.Errorf("%s %s:%s: %v, want it passed to the next round tripper", c.method, name, c.verb, err)
		}
	}
	want := []string{
		"GET /v1/" + name + ":getIamPolicy", "POST /v1/" + name + ":getIamPolicy",
		"POST /v1/" + name + ":setIamPolicy", "POST /v1/" + name + ":testIamPermissions",
	}
	if len(n.paths) != len(want) {
		t.Fatalf("passed on %v, want %v", n.paths, want)
	}
	for i := range want {
		if n.paths[i] != want[i] {
			t.Errorf("passed on %q, want %q", n.paths[i], want[i])
		}
	}
	// The object itself is still the fake's.
	if got, err := api.Get(ctx, name); err != nil || got["name"] != name {
		t.Errorf("get %s: %v, %v", name, got, err)
	}
}

// A collection with no create (Discovery Engine's CMEK configs): patch to
// a missing name makes the resource, and a location other than global is
// served only at its own host, as the real API does.
func TestPatchCreatesAtLocationHost(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/locations/{location}/widgets/{id}",
		Parents: []string{"project"}, Updatable: true, PatchCreates: true, PatchNoMask: true, LocationHost: true,
		UpdateLRO: true, DeleteLRO: true,
		Output:       []string{"state"},
		FakeDefaults: map[string]any{"state": "ACTIVE"},
	}
	cloud := &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}
	api := &discokind.API{HTTP: cloud, BaseURL: k.BaseURL, LocationHost: true, PollInterval: time.Millisecond}
	name := "projects/p/locations/us/widgets/w1"
	if _, err := api.Get(ctx, name); !direct.IsNotFound(err) {
		t.Fatalf("before the patch: %v, want 404", err)
	}
	op, err := api.Do(ctx, http.MethodPatch, name, map[string]string{"setDefault": "true"}, map[string]any{"color": "red", "size": 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Wait(ctx, op); err != nil {
		t.Fatal(err)
	}
	got, err := api.Get(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != name || got["color"] != "red" || got["state"] != "ACTIVE" {
		t.Errorf("made by patch: %v", got)
	}
	// A second patch changes what its body sets.
	op, err = api.Do(ctx, http.MethodPatch, name, nil, map[string]any{"color": "blue"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Wait(ctx, op); err != nil {
		t.Fatal(err)
	}
	if got, _ = api.Get(ctx, name); got["color"] != "blue" || got["state"] != "ACTIVE" {
		t.Errorf("after the second patch: %v", got)
	}
	// A location whose name has a hyphen has its own host too.
	regional := "projects/p/locations/us-central1/widgets/w1"
	if op, err = api.Do(ctx, http.MethodPatch, regional, nil, map[string]any{"color": "green"}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Wait(ctx, op); err != nil {
		t.Fatal(err)
	}
	if got, err := api.Get(ctx, regional); err != nil || got["color"] != "green" {
		t.Errorf("at location us-central1's host: %v, %v", got, err)
	}
	// The global host does not serve location us.
	global := &discokind.API{HTTP: cloud, BaseURL: k.BaseURL}
	if _, err := global.Get(ctx, name); !direct.HasHTTPCode(err, 400) {
		t.Errorf("location us at the global host: %v, want 400", err)
	}
	// Nor another location's host.
	if _, err := global.Get(ctx, "https://eu-example.googleapis.com/v1/"+name); !direct.HasHTTPCode(err, 400) {
		t.Errorf("location us at the eu host: %v, want 400", err)
	}
	op, err = api.Do(ctx, http.MethodDelete, name, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Wait(ctx, op); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Get(ctx, name); !direct.IsNotFound(err) {
		t.Errorf("after delete: %v, want 404", err)
	}
	// A kind with a create method still answers 404 to a patch of a
	// missing name.
	std := &discokind.Kind{BaseURL: "https://other.googleapis.com/v1/", Name: "{parent}/widgets/{id}", Parents: []string{"project"}, IDParam: "widgetId", Updatable: true}
	sapi := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{std})}, BaseURL: std.BaseURL}
	if _, err := sapi.Do(ctx, http.MethodPatch, "projects/p/widgets/w", nil, map[string]any{"color": "red"}); !direct.IsNotFound(err) {
		t.Errorf("patching a missing widget of a kind with create: %v, want 404", err)
	}
}

// A kind whose API needs the full name in the create's body (Cloud
// Functions v2): the fake refuses a create without it, as the API did in
// the catalog's live run: an invalid, empty resource name.
func TestNameInBody(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v2/", Name: "{parent}/locations/{location}/functions/{id}",
		Parents: []string{"project"}, IDParam: "functionId", NameInBody: true,
	}
	api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	coll := "projects/p/locations/us-central1/functions"
	if _, err := api.Do(ctx, http.MethodPost, coll, map[string]string{"functionId": "f1"}, map[string]any{"description": "d"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a create without the name in the body: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPost, coll, map[string]string{"functionId": "f1"}, map[string]any{"name": coll + "/f1", "description": "d"}); err != nil {
		t.Errorf("a create with the name in the body: %v", err)
	}
}

// TestNameInBodyOnly: a create with no ID parameter takes the ID from the
// body's name (Access Context Manager's authorized orgs descriptions).
func TestNameInBodyOnly(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "accessPolicies/{accessPolicy}/authorizedOrgsDescs/{id}",
		NameInBody: true,
	}
	api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	coll := "accessPolicies/123/authorizedOrgsDescs"
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, map[string]any{"orgs": []any{"organizations/1"}}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a create without the name in the body: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, map[string]any{"name": "accessPolicies/9/authorizedOrgsDescs/d1"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a create with a name under another parent: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, map[string]any{"name": coll + "/d1", "orgs": []any{"organizations/1"}}); err != nil {
		t.Errorf("a create with the name in the body: %v", err)
	}
	got, err := api.Get(ctx, coll+"/d1")
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != coll+"/d1" {
		t.Errorf("name = %v, want %s/d1", got["name"], coll)
	}
}

// TestIDInBody: a create with no ID parameter takes the ID itself as the
// body's name, and the resource's name is that ID (Apigee's environment
// references).
func TestIDInBody(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "organizations/{organization}/environments/{environment}/references/{id}",
		IDInBody: true, Updatable: true, UpdatePUT: true,
	}
	api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	coll := "organizations/o/environments/e/references"
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, map[string]any{"refers": "x"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a create without the ID in the body: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, map[string]any{"name": "r1", "refers": "x"}); err != nil {
		t.Fatalf("a create with the ID in the body: %v", err)
	}
	got, err := api.Get(ctx, coll+"/r1")
	if err != nil {
		t.Fatal(err)
	}
	if got["name"] != "r1" {
		t.Errorf("name = %v, want r1", got["name"])
	}
	if _, err := api.Do(ctx, http.MethodPut, coll+"/r1", nil, map[string]any{"refers": "y"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("an update without the ID in the body: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPut, coll+"/r1", nil, map[string]any{"name": "r1", "refers": "y"}); err != nil {
		t.Errorf("an update with the ID in the body: %v", err)
	}

	// The resource and its ID inside a request message (Kind.CreateWrapper).
	k = &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v2/", Name: "organizations/{organization}/locations/{location}/configs/{id}",
		CreateWrapper: "config", CreateWrapperID: "configId", Updatable: true,
	}
	api = &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	coll = "organizations/o/locations/global/configs"
	for _, bad := range []map[string]any{{"status": "RUNNING"}, {"config": map[string]any{"status": "RUNNING"}}} {
		if _, err := api.Do(ctx, http.MethodPost, coll, nil, bad); !direct.HasHTTPCode(err, 400) {
			t.Errorf("a create with body %v: err = %v, want 400", bad, err)
		}
	}
	if _, err := api.Do(ctx, http.MethodPost, coll, nil, k.WrapCreate(map[string]any{"status": "RUNNING"}, "c1")); err != nil {
		t.Fatalf("a wrapped create: %v", err)
	}
	if got, err = api.Get(ctx, coll+"/c1"); err != nil || got["status"] != "RUNNING" || got["config"] != nil {
		t.Errorf("a resource made by a wrapped create: %v, %v", got, err)
	}

	// The ID in another field (an Apigee developer's email).
	k = &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "organizations/{organization}/developers/{id}",
		IDInBody: true, IDField: "email", Updatable: true, UpdatePUT: true,
	}
	api = &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	if _, err := api.Do(ctx, http.MethodPost, "organizations/o/developers", nil, map[string]any{"name": "d@example.com"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a create without the ID field: err = %v, want 400", err)
	}
	if _, err := api.Do(ctx, http.MethodPost, "organizations/o/developers", nil, map[string]any{"email": "d@example.com"}); err != nil {
		t.Fatalf("a create with the ID field: %v", err)
	}
	if got, err = api.Get(ctx, "organizations/o/developers/d@example.com"); err != nil || got["email"] != "d@example.com" || got["name"] != nil {
		t.Errorf("a resource with an ID field: %v, %v", got, err)
	}
	if _, err := api.Do(ctx, http.MethodPut, "organizations/o/developers/d@example.com", nil, map[string]any{"email": "d@example.com", "firstName": "D"}); err != nil {
		t.Errorf("an update with the ID field: %v", err)
	}
	if got, err = api.Get(ctx, "organizations/o/developers/d@example.com"); err != nil || got["email"] != "d@example.com" || got["firstName"] != "D" {
		t.Errorf("a replaced resource keeps its ID field: %v, %v", got, err)
	}
}

// TestServerAssignedID: a create with no ID gets one from the API, and a
// patch through a request message (Kind.PatchWrapper) changes the field
// its mask names.
func TestServerAssignedID(t *testing.T) {
	ctx := context.Background()
	rs := &discokind.Kind{BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/rulesets/{id}", Parents: []string{"project"}, ServerAssignedID: true}
	rel := &discokind.Kind{BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/releases/{id}", Parents: []string{"project"}, NameInBody: true, Updatable: true, PatchWrapper: "release"}
	api := &discokind.API{HTTP: &http.Client{Transport: New(unreachable{}, []*discokind.Kind{rs, rel})}, BaseURL: rs.BaseURL, PollInterval: time.Millisecond}
	got, err := api.Do(ctx, http.MethodPost, "projects/p/rulesets", nil, map[string]any{"source": "x"})
	if err != nil {
		t.Fatal(err)
	}
	name, _ := got["name"].(string)
	if !strings.HasPrefix(name, "projects/p/rulesets/") || len(name) <= len("projects/p/rulesets/") {
		t.Fatalf("name = %q, want one the fake made under projects/p/rulesets", name)
	}
	if _, err := api.Do(ctx, http.MethodPost, "projects/p/releases", nil, map[string]any{"name": "projects/p/releases/r1", "rulesetName": name}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Do(ctx, http.MethodPatch, "projects/p/releases/r1", nil, map[string]any{"rulesetName": "other"}); !direct.HasHTTPCode(err, 400) {
		t.Errorf("a patch without the request message: err = %v, want 400", err)
	}
	body := map[string]any{"release": map[string]any{"name": "projects/p/releases/r1", "rulesetName": "projects/p/rulesets/other"}, "updateMask": "rulesetName"}
	if _, err := api.Do(ctx, http.MethodPatch, "projects/p/releases/r1", nil, body); err != nil {
		t.Fatal(err)
	}
	if got, err = api.Get(ctx, "projects/p/releases/r1"); err != nil || got["rulesetName"] != "projects/p/rulesets/other" {
		t.Errorf("after the patch: %v, %v", got, err)
	}
}

// TestListReadAndDeleteVerb: a kind with no get is read through its list, one
// with no delete is deleted by its own method, and the fake refuses the get
// and the DELETE that the API does not have.
func TestListReadAndDeleteVerb(t *testing.T) {
	ctx := context.Background()
	base := "https://example.googleapis.com/v1/"
	key := &discokind.Kind{BaseURL: base, Name: "{parent}/keys/{id}", Parents: []string{"project"}, IDParam: "keyId", ListField: "keys"}
	app := &discokind.Kind{BaseURL: base, Name: "{parent}/apps/{id}", Parents: []string{"project"}, IDParam: "appId", DeleteVerb: "remove"}
	test := &discokind.Kind{BaseURL: base, Name: "{parent}/tests/{id}", Parents: []string{"project"}, IDParam: "testId", DeleteVerb: "batchDelete", DeleteBatch: true}
	transport := &http.Client{Transport: New(unreachable{}, []*discokind.Kind{key, app, test})}
	for _, c := range []struct {
		k           *discokind.Kind
		coll, param string
	}{{key, "projects/p/keys", "keyId"}, {app, "projects/p/apps", "appId"}, {test, "projects/p/tests", "testId"}} {
		api := &discokind.API{HTTP: transport, BaseURL: base, ListField: c.k.ListField, DeleteVerb: c.k.DeleteVerb, DeleteBatch: c.k.DeleteBatch}
		for _, id := range []string{"a", "b"} {
			if _, err := api.Do(ctx, http.MethodPost, c.coll, map[string]string{c.param: id}, map[string]any{"text": id}); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := api.Get(ctx, c.coll+"/b"); err != nil || got["text"] != "b" {
			t.Errorf("%s: read %v, %v", c.coll, got, err)
		}
		if _, err := api.Get(ctx, c.coll+"/c"); !direct.IsNotFound(err) {
			t.Errorf("%s: reading one that is not there: %v, want not found", c.coll, err)
		}
		if _, err := api.Do(ctx, http.MethodGet, c.coll+"/b", nil, nil); c.k.ListField != "" && !direct.HasHTTPCode(err, 405) {
			t.Errorf("%s: a get the API lacks: %v, want 405", c.coll, err)
		}
		if _, err := api.Do(ctx, http.MethodDelete, c.coll+"/b", nil, nil); c.k.DeleteVerb != "" && !direct.HasHTTPCode(err, 405) {
			t.Errorf("%s: a DELETE the API lacks: %v, want 405", c.coll, err)
		}
		if _, err := api.Delete(ctx, c.coll+"/a"); err != nil {
			t.Errorf("%s: %v", c.coll, err)
		}
		if _, err := api.Get(ctx, c.coll+"/a"); !direct.IsNotFound(err) {
			t.Errorf("%s: after the delete: %v, want not found", c.coll, err)
		}
		if c.k.DeleteVerb != "" {
			if _, err := api.Get(ctx, c.coll+"/b"); err != nil {
				t.Errorf("%s: the delete took another one too: %v", c.coll, err)
			}
		}
	}
}

// pages answers a collection's list one item to a page.
type pages []string

func (p pages) RoundTrip(req *http.Request) (*http.Response, error) {
	i := 0
	if t := req.URL.Query().Get("pageToken"); t != "" {
		fmt.Sscan(t, &i)
	}
	body := fmt.Sprintf(`{"keys": [{"name": %q}], "nextPageToken": "%d"}`, p[i], i+1)
	if i == len(p)-1 {
		body = fmt.Sprintf(`{"keys": [{"name": %q}]}`, p[i])
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// TestListReadPages: a read through the list follows its pages, and takes a
// name the API writes with the project's number, but not a name in another
// collection that ends the same way.
func TestListReadPages(t *testing.T) {
	p := pages{"projects/123/apps/x/keys/a", "projects/123/apps/y/keys/b", "projects/123/apps/x/keys/b"}
	api := &discokind.API{HTTP: &http.Client{Transport: p}, BaseURL: "https://example.googleapis.com/v1/", ListField: "keys"}
	if got, err := api.Get(context.Background(), "projects/p/apps/x/keys/b"); err != nil || got["name"] != p[2] {
		t.Errorf("read %v, %v, want %s", got, err, p[2])
	}
	if _, err := api.Get(context.Background(), "projects/p/apps/x/keys/c"); !direct.IsNotFound(err) {
		t.Errorf("err = %v, want not found", err)
	}
	// A list that says it is incomplete is no proof that the name is gone.
	api.HTTP = &http.Client{Transport: partial{}}
	if _, err := api.Get(context.Background(), "projects/p/apps/x/keys/c"); err == nil || direct.IsNotFound(err) {
		t.Errorf("a partial list: err = %v, want an error that is not \"not found\"", err)
	}
}

// partial answers an empty list that could not reach a location.
type partial struct{}

func (partial) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"unreachable": ["us-central1"]}`)), Request: req}, nil
}

// TestBigLakeCascade: deleting a BigLake catalog deletes its databases and
// tables (krm-packages repository run cat-11141549-4cb0); they, and a list
// under the gone catalog, then answer 403. SetDeny answers 403 for a name
// the fake holds.
func TestBigLakeCascade(t *testing.T) {
	ctx := context.Background()
	base := "https://biglake.googleapis.com/v1/"
	cat := &discokind.Kind{BaseURL: base, Name: "{parent}/locations/{location}/catalogs/{id}", Parents: []string{"project"}, IDParam: "catalogId", MissingIs403: true}
	db := &discokind.Kind{BaseURL: base, Name: "{parent}/locations/{location}/catalogs/{catalog}/databases/{id}", Parents: []string{"project"}, IDParam: "databaseId", MissingIs403: true}
	tbl := &discokind.Kind{BaseURL: base, Name: "{parent}/locations/{location}/catalogs/{catalog}/databases/{database}/tables/{id}", Parents: []string{"project"}, IDParam: "tableId", MissingIs403: true}
	fake := New(unreachable{}, []*discokind.Kind{cat, db, tbl})
	api := &discokind.API{HTTP: &http.Client{Transport: fake}, BaseURL: base}
	c, d, tb := "projects/p/locations/us/catalogs/c", "projects/p/locations/us/catalogs/c/databases/d", "projects/p/locations/us/catalogs/c/databases/d/tables/t"
	for _, m := range []struct{ coll, param, id string }{
		{"projects/p/locations/us/catalogs", "catalogId", "c"},
		{c + "/databases", "databaseId", "d"},
		{d + "/tables", "tableId", "t"},
	} {
		if _, err := api.Do(ctx, http.MethodPost, m.coll, map[string]string{m.param: m.id}, map[string]any{}); err != nil {
			t.Fatal(err)
		}
	}
	fake.SetDeny(tbl, tb, true)
	if _, err := api.Get(ctx, tb); !direct.HasHTTPCode(err, http.StatusForbidden) {
		t.Errorf("a denied table: %v, want 403", err)
	}
	if list, err := api.Get(ctx, d+"/tables"); err != nil {
		t.Errorf("listing a denied table's database: %v", err)
	} else if items, _ := list["tables"].([]any); len(items) != 1 {
		t.Errorf("listing a denied table's database: %v, want the table", list)
	}
	fake.SetDeny(tbl, tb, false)
	if _, err := api.Get(ctx, tb); err != nil {
		t.Errorf("the table, no longer denied: %v", err)
	}
	if _, err := api.Do(ctx, http.MethodDelete, c, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{c, d, tb, c + "/databases", d + "/tables"} {
		if _, err := api.Get(ctx, n); !direct.HasHTTPCode(err, http.StatusForbidden) {
			t.Errorf("%s after the catalog's delete: %v, want 403", n, err)
		}
	}
	if list, err := api.Get(ctx, "projects/p/locations/us/catalogs"); err != nil {
		t.Errorf("listing the catalogs: %v", err)
	} else if items, _ := list["catalogs"].([]any); len(items) != 0 {
		t.Errorf("listing the catalogs: %v, want none", list)
	}
}

// A kind with Mockgcp is not served by the fake: every request for its
// collection reaches the next round tripper (mockgcp), which serves it for
// other tests too (ComputeServiceAttachment, beside the field kind's).
func TestMockgcpKindsReachNext(t *testing.T) {
	ctx := context.Background()
	k := &discokind.Kind{
		BaseURL: "https://example.googleapis.com/v1/", Name: "{parent}/locations/{location}/widgets/{id}",
		Parents: []string{"project"}, IDParam: "widgetId", Updatable: true, Mockgcp: true,
	}
	n := &next{}
	api := &discokind.API{HTTP: &http.Client{Transport: New(n, []*discokind.Kind{k})}, BaseURL: k.BaseURL, PollInterval: time.Millisecond}
	name := "projects/p/locations/global/widgets/w1"
	if _, err := api.Do(ctx, http.MethodPost, "projects/p/locations/global/widgets", map[string]string{"widgetId": "w1"}, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Get(ctx, name); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /v1/projects/p/locations/global/widgets", "GET /v1/" + name}
	if len(n.paths) != len(want) || n.paths[0] != want[0] || n.paths[1] != want[1] {
		t.Errorf("passed on %v, want %v", n.paths, want)
	}
}
