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
