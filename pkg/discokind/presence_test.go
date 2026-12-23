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

package discokind

import (
	"reflect"
	"testing"
)

// TestPresence: setting a Presence field to {} on a resource that lacks it
// is a difference; for any other field it is not, and once the API returns
// the field there is none.
func TestPresence(t *testing.T) {
	k := &Kind{Presence: []string{"logging"}}
	empty := map[string]any{}
	for name, c := range map[string]struct {
		desired, actual map[string]any
		want            []string
	}{
		"set, absent in the cloud":      {map[string]any{"logging": empty}, map[string]any{}, []string{"logging"}},
		"set, there already":            {map[string]any{"logging": empty}, map[string]any{"logging": empty}, nil},
		"not set":                       {map[string]any{}, map[string]any{"logging": empty}, nil},
		"another empty field":           {map[string]any{"other": empty}, map[string]any{}, nil},
		"beside an ordinary difference": {map[string]any{"logging": empty, "a": "x"}, map[string]any{"a": "y"}, []string{"a", "logging"}},
	} {
		if got := k.Diff(c.desired, c.actual); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Diff = %v, want %v", name, got, c.want)
		}
	}

	// Inside a list's elements: a discovery target disabled with {}.
	k = &Kind{Presence: []string{"targets[].table.disabled", "cloudSql.iam"}}
	target := func(set ...string) map[string]any {
		table := map[string]any{"filter": "all"}
		for _, f := range set {
			table[f] = empty
		}
		return map[string]any{"table": table}
	}
	list := func(targets ...any) map[string]any { return map[string]any{"targets": targets} }
	for name, c := range map[string]struct {
		desired, actual map[string]any
		want            []string
	}{
		"disabled in the second target":   {list(target(), target("disabled")), list(target(), target()), []string{"targets"}},
		"disabled already":                {list(target("disabled")), list(target("disabled")), nil},
		"another empty field of a target": {list(target("other")), list(target()), nil},
		"no targets":                      {list(), list(), nil},
		"nested, no list": {map[string]any{"cloudSql": map[string]any{"iam": empty}},
			map[string]any{"cloudSql": map[string]any{"password": "p"}}, []string{"cloudSql"}},
	} {
		if got := k.Diff(c.desired, c.actual); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Diff = %v, want %v", name, got, c.want)
		}
	}
}

// TestWithNotCompared: a change of any field also sends the ones the API can
// answer with another value; alone, they are no reason to update.
func TestWithNotCompared(t *testing.T) {
	k := &Kind{InputOnly: []string{"state", "region"}, NotCompared: []string{"state", "region"}, CreateOnly: []string{"region"}}
	body := map[string]any{"state": "AVAILABLE", "region": "r", "cloudSql": map[string]any{"user": "new"}}
	actual := map[string]any{"state": "ERROR", "cloudSql": map[string]any{"user": "old"}}
	mask := k.WithNotCompared(k.Diff(k.Comparable(body), actual), body)
	if want := []string{"cloudSql", "state"}; !reflect.DeepEqual(mask, want) {
		t.Errorf("another field changed: mask %v, want %v", mask, want)
	}
	actual["cloudSql"] = body["cloudSql"]
	if mask := k.WithNotCompared(k.Diff(k.Comparable(body), actual), body); len(mask) != 0 {
		t.Errorf("nothing else changed: mask %v, want none", mask)
	}
	delete(body, "state")
	if mask := k.WithNotCompared([]string{"cloudSql"}, body); len(mask) != 1 {
		t.Errorf("the spec has no state: mask %v", mask)
	}
}
