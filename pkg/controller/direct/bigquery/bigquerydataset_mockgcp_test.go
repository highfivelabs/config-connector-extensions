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

package bigquery_test

// BigQueryDataset (ours) end to end on the fake cloud (pkg/test/mockenv,
// patch 0073) or a real project (docs/live-runs.md). The case: a dataset
// with the fields Config Connector's BigQueryDataset lacks (a default
// rounding mode, external catalog dataset options, a conditional access
// entry and, in the fake cloud only, resource tags, which need a tag key
// in the organization), then one patch that changes some of them and keeps
// the rest; a federated dataset (externalDatasetReference) in the fake
// cloud only (it needs a connection to an external catalog). Dataset IDs
// are mockenv.Name(...) with dashes as underscores (a dataset ID takes
// none), which the sweeper matches; live only with E2E_BIGQUERY_ADMIN=true,
// as for the IAMMember test's dataset.

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	bigqueryv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/bigquery/v1beta1"
	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	api "google.golang.org/api/bigquery/v2"
	"google.golang.org/api/googleapi"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	krm "github.com/highfivelabs/config-connector-extensions/apis/bigquery/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

const namespace = "example"

var datasetGVK = krm.BigQueryDatasetGVK

func datasetID(name string) string {
	return strings.ReplaceAll(mockenv.Name(name), "-", "_")
}

// isNotFound is a 404 from the API.
func isNotFound(err error) bool {
	var e *googleapi.Error
	return errors.As(err, &e) && e.Code == 404
}

func newDataset(name string) *krm.BigQueryDataset {
	labels := map[string]string{"team": "analytics", "tier": "gold"}
	for k, v := range mockenv.Labels() {
		labels[k] = v
	}
	d := &krm.BigQueryDataset{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels},
		Spec: krm.BigQueryDatasetSpec{
			ResourceID:          mockenv.Ptr(datasetID(name)),
			ProjectRef:          &refsv1beta1.ProjectRef{External: mockenv.Project},
			Location:            mockenv.Ptr("US"),
			Description:         mockenv.Ptr("reporting"),
			DefaultRoundingMode: mockenv.Ptr("ROUND_HALF_EVEN"),
			ExternalCatalogDatasetOptions: &bigqueryv1beta1.ExternalCatalogDatasetOptions{
				DefaultStorageLocationUri: mockenv.Ptr("gs://example-lake/reporting"),
				Parameters:                map[string]string{"owner": "analytics"},
			},
			Access: []krm.Access{
				{Role: mockenv.Ptr("OWNER"), SpecialGroup: mockenv.Ptr("projectOwners")},
				{
					Role:         mockenv.Ptr("roles/bigquery.dataViewer"),
					SpecialGroup: mockenv.Ptr("projectReaders"),
					Condition: &krm.Expr{
						Title:      mockenv.Ptr("until 2030"),
						Expression: mockenv.Ptr(`request.time < timestamp("2030-01-01T00:00:00Z")`),
					},
				},
			},
		},
	}
	if !mockenv.Live() {
		d.Spec.ResourceTags = map[string]string{"123456789012/environment": "production"}
	}
	return d
}

func TestBigQueryDataset(t *testing.T) {
	if mockenv.Live() && os.Getenv("E2E_BIGQUERY_ADMIN") != "true" {
		t.Skip("live: the live-test account needs BigQuery (E2E_BIGQUERY_ADMIN=true)")
	}
	env := mockenv.New(t, namespace)
	cloud, err := api.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, name := range []string{"reporting", "kept", "federated"} {
			err := cloud.Datasets.Delete(mockenv.Project, datasetID(name)).DeleteContents(true).Context(env.Ctx).Do()
			if err != nil && !isNotFound(err) {
				t.Errorf("deleting dataset %s: %v", datasetID(name), err)
			}
		}
	})
	read := func(t *testing.T, name string) *api.Dataset {
		t.Helper()
		ds, err := cloud.Datasets.Get(mockenv.Project, datasetID(name)).AccessPolicyVersion(3).Context(env.Ctx).Do()
		if err != nil {
			t.Fatalf("reading the dataset from the cloud: %v", err)
		}
		return ds
	}
	getObj := func(t *testing.T, name string) *krm.BigQueryDataset {
		t.Helper()
		obj := &krm.BigQueryDataset{}
		if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	// patches counts the dataset's writes: datasets.patch, and
	// datasets.update when a label is removed.
	patches := func(name string) int {
		n := 0
		for _, r := range env.Requests() {
			verb, rest, _ := strings.Cut(r, " ")
			if verb != "PATCH" && verb != "PUT" {
				continue
			}
			if u, err := url.Parse(rest); err == nil && strings.HasSuffix(u.Path, "/projects/"+mockenv.Project+"/datasets/"+datasetID(name)) {
				n++
			}
		}
		return n
	}

	t.Run("the schema refuses a linked and external dataset", func(t *testing.T) {
		d := newDataset("refused")
		d.Spec.LinkedDatasetSource = &bigqueryv1beta1.LinkedDatasetSource{SourceDataset: &bigqueryv1beta1.DatasetReference{ProjectId: mockenv.Ptr("123"), DatasetId: mockenv.Ptr("src")}}
		d.Spec.ExternalDatasetReference = &bigqueryv1beta1.ExternalDatasetReference{ExternalSource: mockenv.Ptr("aws-glue://arn:aws:glue:us-east-1:123456789012:database/db"), Connection: mockenv.Ptr("projects/p/locations/aws-us-east-1/connections/c")}
		err := env.Kube.Create(env.Ctx, d)
		if err == nil || !strings.Contains(err.Error(), "not both") {
			t.Errorf("creating a linked and external dataset: err = %v, want one containing %q", err, "not both")
			if err == nil {
				_ = env.Kube.Delete(env.Ctx, d)
				env.WaitGone(d)
			}
		}
	})

	const name = "reporting"
	ds := newDataset(name)
	if err := env.Kube.Create(env.Ctx, ds); err != nil {
		t.Fatal(err)
	}

	t.Run("create makes the dataset with the fields Config Connector's lacks", func(t *testing.T) {
		u := env.WaitReady(datasetGVK, namespace, name)
		want := "projects/" + mockenv.Project + "/datasets/" + datasetID(name)
		if ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef"); ref != want {
			t.Errorf("status.externalRef = %q, want %q", ref, want)
		}
		got := read(t, name)
		if got.Labels["team"] != "analytics" || got.Labels["tier"] != "gold" {
			t.Errorf("cloud labels = %v, want team=analytics, tier=gold (from metadata.labels)", got.Labels)
		}
		if got.DefaultRoundingMode != "ROUND_HALF_EVEN" || got.Description != "reporting" {
			t.Errorf("cloud rounding mode / description = %q / %q", got.DefaultRoundingMode, got.Description)
		}
		if o := got.ExternalCatalogDatasetOptions; o == nil || o.DefaultStorageLocationUri != "gs://example-lake/reporting" || o.Parameters["owner"] != "analytics" {
			t.Errorf("cloud externalCatalogDatasetOptions = %+v", o)
		}
		if !mockenv.Live() && got.ResourceTags["123456789012/environment"] != "production" {
			t.Errorf("cloud resourceTags = %v", got.ResourceTags)
		}
		var cond *api.Expr
		for _, a := range got.Access {
			if a.SpecialGroup == "projectReaders" {
				cond = a.Condition
			}
		}
		if cond == nil || cond.Title != "until 2030" || !strings.Contains(cond.Expression, "2030-01-01") {
			t.Errorf("cloud access condition = %+v, want the until 2030 condition on projectReaders", cond)
		}
	})

	t.Run("a resync sends no patch", func(t *testing.T) {
		before := patches(name)
		o := getObj(t, name)
		o.Annotations = map[string]string{k8s.InternalForceReconcileAnnotation: "1"}
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		env.WaitReady(datasetGVK, namespace, name)
		if n := patches(name) - before; n != 0 {
			t.Errorf("%d patches after a resync with an unchanged spec, want none", n)
		}
	})

	t.Run("one patch changes some fields and keeps the rest", func(t *testing.T) {
		before := patches(name)
		o := getObj(t, name)
		o.Spec.DefaultRoundingMode = mockenv.Ptr("ROUND_HALF_AWAY_FROM_ZERO")
		o.Spec.ExternalCatalogDatasetOptions.Parameters = map[string]string{"owner": "finance"}
		o.Spec.Access[1].Condition.Expression = mockenv.Ptr(`request.time < timestamp("2031-01-01T00:00:00Z")`)
		delete(o.Labels, "tier")
		if err := env.Kube.Update(env.Ctx, o); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(mockenv.Timeout())
		for patches(name) == before {
			if time.Now().After(deadline) {
				t.Fatal("the controller did not patch the dataset")
			}
			time.Sleep(100 * time.Millisecond)
		}
		env.WaitReady(datasetGVK, namespace, name)
		got := read(t, name)
		if got.DefaultRoundingMode != "ROUND_HALF_AWAY_FROM_ZERO" {
			t.Errorf("cloud rounding mode = %q", got.DefaultRoundingMode)
		}
		if o := got.ExternalCatalogDatasetOptions; o == nil || o.Parameters["owner"] != "finance" || o.DefaultStorageLocationUri != "gs://example-lake/reporting" {
			t.Errorf("cloud externalCatalogDatasetOptions = %+v", o)
		}
		if _, ok := got.Labels["tier"]; ok || got.Labels["team"] != "analytics" {
			t.Errorf("cloud labels = %v, want tier removed and team kept", got.Labels)
		}
		if got.Description != "reporting" || (!mockenv.Live() && got.ResourceTags["123456789012/environment"] != "production") {
			t.Errorf("a patch lost a field it did not send: description %q, resourceTags %v", got.Description, got.ResourceTags)
		}
		found := false
		for _, a := range got.Access {
			if a.Condition != nil && strings.Contains(a.Condition.Expression, "2031-01-01") {
				found = true
			}
		}
		if !found {
			t.Errorf("cloud access = %+v, want the condition changed to 2031", got.Access)
		}
		if n := patches(name) - before; n != 1 {
			t.Errorf("patches = %d, want 1", n)
		}
	})

	t.Run("location is immutable", func(t *testing.T) {
		o := getObj(t, name)
		o.Spec.Location = mockenv.Ptr("EU")
		err := env.Kube.Update(env.Ctx, o)
		if err == nil || !strings.Contains(err.Error(), "location is immutable") {
			t.Errorf("changing the location: err = %v, want location is immutable", err)
		}
	})

	t.Run("an external source cannot be added after create, nor access emptied", func(t *testing.T) {
		o := getObj(t, name)
		o.Spec.ExternalDatasetReference = &bigqueryv1beta1.ExternalDatasetReference{ExternalSource: mockenv.Ptr("aws-glue://arn:aws:glue:us-east-1:123456789012:database/db"), Connection: mockenv.Ptr("projects/p/locations/aws-us-east-1/connections/c")}
		if err := env.Kube.Update(env.Ctx, o); err == nil || !strings.Contains(err.Error(), "cannot be added or removed after create") {
			t.Errorf("adding an external source: err = %v, want refused", err)
		}
		// access: [] as kubectl sends it (Go's omitempty would drop it).
		o = getObj(t, name)
		if err := env.Kube.Patch(env.Ctx, o, client.RawPatch(types.MergePatchType, []byte(`{"spec":{"access":[]}}`))); err == nil || !strings.Contains(err.Error(), "spec.access") {
			t.Errorf("emptying access: err = %v, want refused", err)
		}
	})

	if !mockenv.Live() {
		t.Run("a federated dataset keeps its external source", func(t *testing.T) {
			const fed = "federated"
			f := newDataset(fed)
			f.Spec.Access = nil
			f.Spec.ExternalCatalogDatasetOptions = nil
			f.Spec.ExternalDatasetReference = &bigqueryv1beta1.ExternalDatasetReference{
				ExternalSource: mockenv.Ptr("aws-glue://arn:aws:glue:us-east-1:123456789012:database/sales"),
				Connection:     mockenv.Ptr("projects/" + mockenv.Project + "/locations/aws-us-east-1/connections/glue"),
			}
			if err := env.Kube.Create(env.Ctx, f); err != nil {
				t.Fatal(err)
			}
			env.WaitReady(datasetGVK, namespace, fed)
			o := getObj(t, fed)
			o.Spec.Description = mockenv.Ptr("sales from Glue")
			if err := env.Kube.Update(env.Ctx, o); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(mockenv.Timeout())
			for read(t, fed).Description != "sales from Glue" {
				if time.Now().After(deadline) {
					t.Fatal("the description did not change")
				}
				time.Sleep(100 * time.Millisecond)
			}
			if r := read(t, fed).ExternalDatasetReference; r == nil || !strings.HasSuffix(r.ExternalSource, "database/sales") {
				t.Errorf("cloud externalDatasetReference after a patch = %+v", r)
			}
			o = getObj(t, fed)
			o.Spec.ExternalDatasetReference.ExternalSource = mockenv.Ptr("aws-glue://arn:aws:glue:us-east-1:123456789012:database/other")
			if err := env.Kube.Update(env.Ctx, o); err == nil || !strings.Contains(err.Error(), "externalDatasetReference is immutable") {
				t.Errorf("changing the external source: err = %v, want externalDatasetReference is immutable", err)
			}
			if err := env.Kube.Delete(env.Ctx, getObj(t, fed)); err != nil {
				t.Fatal(err)
			}
			env.WaitGone(&krm.BigQueryDataset{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: fed}})
		})
	}

	t.Run("delete removes the dataset", func(t *testing.T) {
		if err := env.Kube.Delete(env.Ctx, ds); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(&krm.BigQueryDataset{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}})
		_, err := cloud.Datasets.Get(mockenv.Project, datasetID(name)).Context(env.Ctx).Do()
		if !isNotFound(err) {
			t.Errorf("reading the deleted dataset: got %v, want 404", err)
		}
	})

	t.Run("abandon keeps the dataset", func(t *testing.T) {
		const kept = "kept"
		k := newDataset(kept)
		k.Annotations = map[string]string{"cnrm.cloud.google.com/deletion-policy": "abandon"}
		if err := env.Kube.Create(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitReady(datasetGVK, namespace, kept)
		if err := env.Kube.Delete(env.Ctx, k); err != nil {
			t.Fatal(err)
		}
		env.WaitGone(k)
		read(t, kept)
	})
}
