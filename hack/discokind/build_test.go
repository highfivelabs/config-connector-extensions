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

package main

import (
	"strings"
	"testing"
)

// devDiscovery is an API whose create takes the ID in the body's email.
func devDiscovery() *Discovery {
	flat := "v1/organizations/{organizationsId}/developers/{developersId}"
	return &Discovery{
		RootURL: "https://x.googleapis.com/",
		Resources: map[string]*DRes{"organizations": {Resources: map[string]*DRes{"developers": {Methods: map[string]*Method{
			"create": {HTTPMethod: "POST", Request: &Schema{Ref: "Developer"}},
			"get":    {HTTPMethod: "GET", Path: "v1/{+name}", FlatPath: flat},
			"update": {HTTPMethod: "PUT"},
			"delete": {HTTPMethod: "DELETE"},
		}}}}},
		Schemas: map[string]*Schema{"Developer": {Properties: map[string]*Schema{
			"email":     {Type: "string"},
			"count":     {Type: "integer"},
			"createdAt": {Type: "string", ReadOnly: true},
		}}},
	}
}

func devConfig() *Config {
	return &Config{Kind: "XDeveloper", Group: "x.gcp.hfl.dev", Version: "v1alpha1", Discovery: "x.v1",
		Resource: "organizations.developers", IDInBody: true, IDField: "email", UpdateMethod: "update"}
}

// TestIDField: the field that holds the ID leaves the spec, which has
// resourceID for it, and a field that cannot hold one is refused.
func TestIDField(t *testing.T) {
	c := devConfig()
	if _, err := build(c, devDiscovery(), nil); err != nil {
		t.Fatal(err)
	}
	if c.Skip["email"] == "" {
		t.Error("email is still a field of the spec")
	}
	for name, change := range map[string]func(*Config){
		"no such field":   func(c *Config) { c.IDField = "mail" },
		"an integer":      func(c *Config) { c.IDField = "count" },
		"an output":       func(c *Config) { c.IDField = "createdAt" },
		"no ID in a body": func(c *Config) { c.IDInBody, c.ServerAssignedID = false, true },
	} {
		c := devConfig()
		change(c)
		if _, err := build(c, devDiscovery(), nil); err == nil || !strings.Contains(err.Error(), "idField") {
			t.Errorf("%s: err = %v, want one about idField", name, err)
		}
	}
}

// wrapDiscovery is an API whose create takes a request message that holds
// the resource, whose name has a part called what a field is.
func wrapDiscovery() *Discovery {
	flat := "v1/organizations/{organizationsId}/schemas/{schemasId}/versions/{versionsId}"
	return &Discovery{
		RootURL: "https://x.googleapis.com/",
		Resources: map[string]*DRes{"organizations": {Resources: map[string]*DRes{"schemas": {Resources: map[string]*DRes{"versions": {Methods: map[string]*Method{
			"create": {HTTPMethod: "POST", Request: &Schema{Ref: "CreateVersionRequest"}},
			"get":    {HTTPMethod: "GET", Path: "v1/{+name}", FlatPath: flat},
			"delete": {HTTPMethod: "DELETE"},
		}}}}}}},
		Schemas: map[string]*Schema{
			"CreateVersionRequest": {Properties: map[string]*Schema{"version": {Ref: "Version"}, "versionId": {Type: "string"}, "count": {Type: "integer"}}},
			"Version":              {Properties: map[string]*Schema{"schema": {Ref: "Fields"}, "displayName": {Type: "string"}}},
			"Fields":               {Properties: map[string]*Schema{"names": {Type: "string"}}},
		},
	}
}

func wrapConfig() *Config {
	return &Config{Kind: "XVersion", Group: "x.gcp.hfl.dev", Version: "v1alpha1", Discovery: "x.v1",
		Resource: "organizations.schemas.versions", Parents: []string{"organization"},
		CreateWrapper: "version", CreateWrapperID: "versionId", PathNames: map[string]string{"schema": "parentSchema"}}
}

// TestCreateWrapperAndPathNames: the spec has the wrapped resource's
// fields, and a part of the name that shares a field's name must take
// another.
func TestCreateWrapperAndPathNames(t *testing.T) {
	c := wrapConfig()
	k, err := build(c, wrapDiscovery(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if k.schema.Properties["displayName"] == nil || c.Skip["schema"] != "" {
		t.Errorf("the spec lacks a field of the wrapped resource: skip = %v", c.Skip)
	}
	if want := "{parent}/schemas/{parentSchema}/versions/{id}"; k.name != want {
		t.Errorf("name = %q, want %q", k.name, want)
	}
	for name, tc := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"no such wrapper":        {func(c *Config) { c.CreateWrapper = "thing" }, "createWrapper"},
		"a wrapper of no object": {func(c *Config) { c.CreateWrapper = "versionId" }, "createWrapper"},
		"an ID that is a number": {func(c *Config) { c.CreateWrapperID = "count" }, "createWrapper"},
		"an ID with no wrapper":  {func(c *Config) { c.CreateWrapper = "" }, "createWrapperID"},
		"two ways to give an ID": {func(c *Config) { c.ServerAssignedID = true }, "createWrapperID"},
		"a shared name":          {func(c *Config) { c.PathNames = nil }, "pathNames"},
		"a rename to a field":    {func(c *Config) { c.PathNames["schema"] = "displayName" }, "pathNames"},
		"a rename of no part":    {func(c *Config) { c.PathNames["thing"] = "other" }, "pathNames"},
	} {
		c := wrapConfig()
		tc.change(c)
		if _, err := build(c, wrapDiscovery(), nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one about %s", name, err, tc.want)
		}
	}
}

// TestPresenceEverywhere: "*" finds each object field that can be {}, at any
// depth, and none with a required field, no list and no free-form map.
func TestPresenceEverywhere(t *testing.T) {
	d := &Discovery{Schemas: map[string]*Schema{
		"Empty":  {},
		"Output": {Properties: map[string]*Schema{"at": {Type: "string", ReadOnly: true}}},
		"Target": {Properties: map[string]*Schema{
			"disabled": {Ref: "Empty"}, "skipped": {Ref: "Empty"}, "filter": {Type: "string"}, "again": {Ref: "Target"},
			"dir": {Ref: "Dir"}, "bucket": {Ref: "Bucket"}, "labels": {Ref: "Labels"}}},
		"Dir":    {Properties: map[string]*Schema{"medium": {Type: "string"}}},
		"Bucket": {Properties: map[string]*Schema{"name": {Type: "string", Description: "Required. Its name."}}},
		"Labels": {AdditionalProperties: &Schema{Type: "string"}},
	}}
	s := &Schema{Properties: map[string]*Schema{
		"targets": {Type: "array", Items: &Schema{Ref: "Target"}},
		"marks":   {Type: "array", Items: &Schema{Ref: "Empty"}},
		"scope":   {Ref: "Output"},
		"done":    {Ref: "Empty", ReadOnly: true},
	}}
	c := &Config{Skip: map[string]string{"targets[].skipped": "x"}}
	if got, want := strings.Join(optionalObjects(c, d, s), " "), "scope targets[].dir targets[].disabled"; got != want {
		t.Errorf("optionalObjects = %q, want %q", got, want)
	}
}

// TestNotCompared: the controller holds such a field as input-only, and it
// needs a reason and to be writable.
func TestNotCompared(t *testing.T) {
	c := wrapConfig()
	c.NotCompared = map[string]string{"displayName": "the API trims it"}
	if _, err := build(c, wrapDiscovery(), nil); err != nil || !contains(c.InputOnly, "displayName") {
		t.Errorf("err = %v, inputOnly = %v", err, c.InputOnly)
	}
	for name, nc := range map[string]map[string]string{
		"no reason":     {"displayName": ""},
		"no such field": {"gone": "x"},
	} {
		c := wrapConfig()
		c.NotCompared = nc
		if _, err := build(c, wrapDiscovery(), nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// TestGoName: every JSON field becomes an exported Go field.
func TestGoName(t *testing.T) {
	for in, want := range map[string]string{"_type": "Type", "noteName": "NoteName", "gcsUri": "GcsURI", "apiKeyId": "ApiKeyID"} {
		if got := goName(in); got != want {
			t.Errorf("goName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestListReadAndDeleteMethod: an API with no get is read through its list,
// and one with no delete is deleted with the method the kind names; neither
// option is taken where the API has the usual method.
func TestListReadAndDeleteMethod(t *testing.T) {
	methods := func(d *Discovery) map[string]*Method {
		return d.Resources["organizations"].Resources["schemas"].Resources["versions"].Methods
	}
	disco := func() *Discovery {
		d := wrapDiscovery()
		d.Schemas["ListVersionsResponse"] = &Schema{Properties: map[string]*Schema{
			"items":         {Type: "array", Items: &Schema{Ref: "Version"}},
			"unreachable":   {Type: "array", Items: &Schema{Type: "string"}},
			"nextPageToken": {Type: "string"},
		}}
		d.Schemas["DeleteRequest"] = &Schema{Properties: map[string]*Schema{"names": {Type: "array", Items: &Schema{Type: "string"}}}}
		m := methods(d)
		m["create"].Request = &Schema{Ref: "Version"}
		m["list"] = &Method{HTTPMethod: "GET", Response: &Schema{Ref: "ListVersionsResponse"}}
		m["batchDelete"] = &Method{HTTPMethod: "POST", Request: &Schema{Ref: "DeleteRequest"}}
		m["purge"] = &Method{HTTPMethod: "POST", Request: &Schema{Ref: "Version"}}
		return d
	}
	config := func() *Config {
		c := wrapConfig()
		c.CreateWrapper, c.CreateWrapperID, c.ServerAssignedID = "", "", true
		return c
	}

	d, c := disco(), config()
	del, get := methods(d)["delete"], methods(d)["get"]
	del.Path, del.FlatPath = get.Path, get.FlatPath
	delete(methods(d), "get")
	if _, err := build(c, d, nil); err == nil {
		t.Error("no get and no listRead: want an error")
	}
	c = config()
	c.ListRead = true
	if k, err := build(c, d, nil); err != nil || k.listField != "items" || k.name != "{parent}/schemas/{parentSchema}/versions/{id}" {
		t.Errorf("listRead: %+v, %v", k, err)
	}
	if _, err := build(c, disco(), nil); err == nil {
		t.Error("listRead where the API has a get: want an error")
	}

	for verb, batch := range map[string]bool{"batchDelete": true, "purge": false} {
		d, c := disco(), config()
		c.DeleteMethod = verb
		if _, err := build(c, d, nil); err == nil {
			t.Errorf("deleteMethod %s where the API has a delete: want an error", verb)
		}
		delete(methods(d), "delete")
		if k, err := build(c, d, nil); err != nil || k.deleteBatch != batch {
			t.Errorf("deleteMethod %s: %+v, %v", verb, k, err)
		}
		c.DeleteMethod = "gone"
		if _, err := build(c, d, nil); err == nil {
			t.Error("deleteMethod names no method: want an error")
		}
	}
}
