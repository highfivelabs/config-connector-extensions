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
	"reflect"
	"strings"
	"testing"
)

// TestCreateOnly: a secret under an immutable field is create-only even
// when no input-only field is, and the status says a change is not applied.
func TestCreateOnly(t *testing.T) {
	c := &Config{Immutable: []string{"properties"}, Secrets: []string{"properties.db.password", "token"}}
	fields, paths := c.createOnly()
	if !reflect.DeepEqual(fields, []string{"properties"}) || !reflect.DeepEqual(paths, []string{"properties.db.password"}) {
		t.Errorf("createOnly = %v, %v", fields, paths)
	}
	if n := c.createOnlyNote(); !strings.Contains(n, "properties.db.password") || strings.Contains(n, "token") {
		t.Errorf("note = %q", n)
	}
	if n := (&Config{Secrets: []string{"token"}}).createOnlyNote(); n != "" {
		t.Errorf("note without a create-only field = %q", n)
	}
}

// TestReadQueryRules: a field that finds the resource can be neither added
// nor removed, which its own immutability rule does not refuse.
func TestReadQueryRules(t *testing.T) {
	want := `rule="has(self.kind) == has(oldSelf.kind)"`
	if got := readQueryRules([]string{"kind"}); !strings.Contains(got, want) {
		t.Errorf("rules = %q, want %q", got, want)
	}
	if got := readQueryRules(nil); got != "" {
		t.Errorf("rules without a field = %q", got)
	}
}

// TestReadQueryCheck: the field must be immutable and a query parameter of
// both the get and the delete.
func TestReadQueryCheck(t *testing.T) {
	s := &Schema{Properties: map[string]*Schema{"kind": {Type: "string"}}}
	q := &Method{Parameters: map[string]*Param{"kind": {Location: "query"}}}
	ok := &Config{ReadQuery: []string{"kind"}, Immutable: []string{"kind"}}
	if err := checkReadQuery(ok, s, q, q); err != nil {
		t.Fatal(err)
	}
	if checkReadQuery(&Config{ReadQuery: []string{"kind"}}, s, q, q) == nil {
		t.Error("mutable: want an error")
	}
	if checkReadQuery(ok, s, q, &Method{}) == nil {
		t.Error("not a parameter of the delete: want an error")
	}
}
