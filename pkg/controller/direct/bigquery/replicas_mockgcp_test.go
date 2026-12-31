// SPDX-License-Identifier: Apache-2.0

package bigquery_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	upstream "github.com/GoogleCloudPlatform/k8s-config-connector/apis/bigquery/v1beta1"
	krm "github.com/highfivelabs/config-connector-extensions/apis/bigquery/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
	api "google.golang.org/api/bigquery/v2"
	"k8s.io/apimachinery/pkg/types"
)

// cleanupReplicaDataset removes only the dataset created by this test. It
// detaches the reservation and secondaries before deleting the dataset.
func cleanupReplicaDataset(t *testing.T, env *mockenv.Env, cloud *api.Service, name string) {
	t.Helper()
	id := datasetID(name)
	deadline := time.Now().Add(4 * time.Minute)
	delay := 500 * time.Millisecond
	if mockenv.Live() {
		delay = 5 * time.Second
	}
	var lastErr error
	for {
		ds, err := cloud.Datasets.Get(mockenv.Project, id).DatasetView("BASIC_REPLICA_METADATA_VIEW").Context(env.Ctx).Do()
		if isNotFound(err) {
			return
		}
		if err != nil {
			lastErr = err
		} else if ds.FailoverReservationId != "" {
			_, lastErr = cloud.Datasets.Patch(mockenv.Project, id, &api.Dataset{FailoverReservationId: "", ForceSendFields: []string{"FailoverReservationId"}}).Context(env.Ctx).Do()
		} else if len(ds.Replicas) > 1 {
			var primary *api.Replica
			for _, replica := range ds.Replicas {
				if replica != nil && replica.ReplicaState == "PRIMARY" {
					primary = &api.Replica{Id: replica.Id, Location: replica.Location}
					break
				}
			}
			if primary == nil {
				lastErr = fmt.Errorf("cannot identify primary replica: %v", ds.Replicas)
			} else {
				_, lastErr = cloud.Datasets.Patch(mockenv.Project, id, &api.Dataset{Replicas: []*api.Replica{primary}}).Context(env.Ctx).Do()
			}
		} else {
			lastErr = cloud.Datasets.Delete(mockenv.Project, id).DeleteContents(true).Context(env.Ctx).Do()
			if lastErr == nil || isNotFound(lastErr) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Errorf("cleaning up dataset %s did not converge: %v", id, lastErr)
			return
		}
		time.Sleep(delay)
	}
}

func TestReplicaLabelRemoval(t *testing.T) {
	if mockenv.Live() && os.Getenv("E2E_BIGQUERY_REPLICATION") != "true" {
		t.Fatal("live replication requires E2E_BIGQUERY_REPLICATION=true and an approved test budget")
	}
	env := mockenv.New(t, namespace)
	cloud, err := api.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	name := "replica-labels"
	obj := newDataset(name)
	obj.Spec.ExternalCatalogDatasetOptions = nil
	obj.Spec.ResourceTags = nil
	obj.Spec.Access = nil
	obj.Spec.Replicas = []upstream.DatasetReplica{
		{Location: mockenv.Ptr("US")}, {Location: mockenv.Ptr("us-east4")},
	}
	t.Cleanup(func() { cleanupReplicaDataset(t, env, cloud, name) })
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}
	env.WaitReady(datasetGVK, namespace, name)
	got := &krm.BigQueryDataset{}
	if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, got); err != nil {
		t.Fatal(err)
	}
	delete(got.Labels, "tier")
	if err := env.Kube.Update(env.Ctx, got); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(mockenv.Timeout())
	for {
		ds, err := cloud.Datasets.Get(mockenv.Project, datasetID(name)).DatasetView("BASIC_REPLICA_METADATA_VIEW").Context(env.Ctx).Do()
		if err == nil {
			_, labelPresent := ds.Labels["tier"]
			if !labelPresent && len(ds.Replicas) == 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("label removal did not preserve replicas: dataset=%v err=%v", ds, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	env.WaitReady(datasetGVK, namespace, name)
	tableID := datasetID("replica-keep")
	table := &api.Table{TableReference: &api.TableReference{ProjectId: mockenv.Project, DatasetId: datasetID(name), TableId: tableID}, Labels: mockenv.Labels()}
	if _, err := cloud.Tables.Insert(mockenv.Project, datasetID(name), table).Context(env.Ctx).Do(); err != nil {
		t.Fatal(err)
	}
	if err := env.Kube.Delete(env.Ctx, got); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(mockenv.Timeout())
	for {
		seen := false
		for _, req := range env.Requests() {
			if strings.HasPrefix(req, "GET ") && strings.Contains(req, "/datasets/"+datasetID(name)+"/tables") {
				seen = true
				break
			}
		}
		if seen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("delete did not check for tables")
		}
		time.Sleep(200 * time.Millisecond)
	}
	ds, err := cloud.Datasets.Get(mockenv.Project, datasetID(name)).DatasetView("BASIC_REPLICA_METADATA_VIEW").Context(env.Ctx).Do()
	if err != nil || len(ds.Replicas) != 2 {
		t.Fatalf("nonempty delete changed replicas: dataset=%v err=%v", ds, err)
	}
	if err := cloud.Tables.Delete(mockenv.Project, datasetID(name), tableID).Context(env.Ctx).Do(); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(got)
}

func TestReplicaRemovalDetachesReservation(t *testing.T) {
	if mockenv.Live() && os.Getenv("E2E_BIGQUERY_REPLICATION") != "true" {
		t.Fatal("live replication requires E2E_BIGQUERY_REPLICATION=true and an approved test budget")
	}
	env := mockenv.New(t, namespace)
	cloud, err := api.NewService(env.Ctx, env.GCPOptions()...)
	if err != nil {
		t.Fatal(err)
	}
	name := "replica-detach"
	obj := newDataset(name)
	obj.Spec.ExternalCatalogDatasetOptions, obj.Spec.ResourceTags, obj.Spec.Access = nil, nil, nil
	obj.Spec.Replicas = []upstream.DatasetReplica{{Location: mockenv.Ptr("US")}, {Location: mockenv.Ptr("us-east4")}}
	t.Cleanup(func() { cleanupReplicaDataset(t, env, cloud, name) })
	if err := env.Kube.Create(env.Ctx, obj); err != nil {
		t.Fatal(err)
	}
	env.WaitReady(datasetGVK, namespace, name)
	reservation := "mock-project.reservation"
	if mockenv.Live() {
		reservation = os.Getenv("E2E_BIGQUERY_FAILOVER_RESERVATION")
		if reservation == "" {
			t.Fatal("live reservation test requires E2E_BIGQUERY_FAILOVER_RESERVATION")
		}
	}
	if _, err := cloud.Datasets.Patch(mockenv.Project, datasetID(name), &api.Dataset{FailoverReservationId: reservation}).Context(env.Ctx).Do(); err != nil {
		t.Fatal(err)
	}
	current := &krm.BigQueryDataset{}
	if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: namespace, Name: name}, current); err != nil {
		t.Fatal(err)
	}
	current.Spec.Replicas = current.Spec.Replicas[:1]
	delete(current.Labels, "tier")
	if err := env.Kube.Update(env.Ctx, current); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(mockenv.Timeout())
	for {
		ds, err := cloud.Datasets.Get(mockenv.Project, datasetID(name)).DatasetView("BASIC_REPLICA_METADATA_VIEW").Context(env.Ctx).Do()
		if err == nil {
			_, labelPresent := ds.Labels["tier"]
			if len(ds.Replicas) == 1 && ds.FailoverReservationId == "" && !labelPresent {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("reservation/replica removal did not converge: dataset=%v err=%v", ds, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	env.WaitReady(datasetGVK, namespace, name)
	if err := env.Kube.Delete(env.Ctx, current); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(current)
}
