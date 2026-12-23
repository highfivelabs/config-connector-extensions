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

// TestPatterns: a pattern reaches the field's marker, and one that would
// not is refused.
func TestPatterns(t *testing.T) {
	str := &Schema{Type: "string"}
	s := &Schema{Properties: map[string]*Schema{
		"gateway": str,
		"count":   {Type: "integer"},
		"state":   {Type: "string", ReadOnly: true},
	}}
	good := &Config{Kind: "K", Patterns: map[string]string{"gateway": "^projects/[0-9]+$"}}
	if err := checkPatterns(good, s); err != nil {
		t.Fatal(err)
	}
	g := &typeGen{k: &built{c: good, d: &Discovery{}}, defs: map[string]string{}, inStack: map[string]bool{},
		secrets: map[string]bool{}, skipped: map[string]bool{}, refPaths: map[string][]string{}}
	want := "// +kubebuilder:validation:Pattern=`^projects/[0-9]+$`\n"
	if out := g.structDef("KSpec", s, true, ""); strings.Count(out, want) != 1 {
		t.Errorf("want one %q in:\n%s", want, out)
	}
	for name, c := range map[string]*Config{
		"no such field":     {Patterns: map[string]string{"gone": "^a$"}},
		"not a string":      {Patterns: map[string]string{"count": "^a$"}},
		"read-only":         {Patterns: map[string]string{"state": "^a$"}},
		"skipped":           {Patterns: map[string]string{"gateway": "^a$"}, Skip: map[string]string{"gateway": "x"}},
		"a secret":          {Patterns: map[string]string{"gateway": "^a$"}, Secrets: []string{"gateway"}},
		"not an expression": {Patterns: map[string]string{"gateway": "("}},
		"a backquote":       {Patterns: map[string]string{"gateway": "`"}},
	} {
		if checkPatterns(c, s) == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
