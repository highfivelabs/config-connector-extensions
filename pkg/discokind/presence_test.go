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
}
