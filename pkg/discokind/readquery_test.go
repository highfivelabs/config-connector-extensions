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
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestReadQuery: a resource the API finds by its ID and a field of its body
// (an Apigee security profile's riskAssessmentType) is found and deleted.
// The server answers 404 without the field, as Apigee does for the other
// type.
func TestReadQuery(t *testing.T) {
	deleted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if deleted || r.URL.Query().Get("riskAssessmentType") != "API_HUB" {
			http.Error(w, `{"error":{"code":404,"status":"NOT_FOUND"}}`, http.StatusNotFound)
			return
		}
		if r.Method == http.MethodDelete {
			deleted = true
		}
		_, _ = w.Write([]byte(`{"riskAssessmentType":"API_HUB"}`))
	}))
	defer srv.Close()
	k := &Kind{ReadQuery: []string{"riskAssessmentType"}, GetQuery: map[string]string{"view": "FULL"}}
	api := &API{HTTP: srv.Client(), BaseURL: srv.URL + "/"}
	api.GetQuery, api.DeleteQuery = k.ReadQueryOf(map[string]any{"riskAssessmentType": "API_HUB"})
	if api.GetQuery["view"] != "FULL" || len(k.GetQuery) != 1 {
		t.Errorf("GetQuery = %v, the kind's = %v", api.GetQuery, k.GetQuery)
	}
	a := &adapter{kind: k, api: api, name: "organizations/o/securityProfilesV2/p"}
	if found, err := a.Find(context.Background()); err != nil || !found {
		t.Fatalf("Find = %v, %v, want found", found, err)
	}
	if err := a.deleteOnce(context.Background()); err != nil || !deleted {
		t.Fatalf("deleteOnce: %v, deleted = %v", err, deleted)
	}

	if get, del := k.ReadQueryOf(map[string]any{}); get["riskAssessmentType"] != "" || del != nil {
		t.Errorf("unset field: get %v, delete %v", get, del)
	}
}
