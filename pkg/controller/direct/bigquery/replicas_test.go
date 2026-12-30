// SPDX-License-Identifier: Apache-2.0

package bigquery

import (
	"context"

	upstream "github.com/GoogleCloudPlatform/k8s-config-connector/apis/bigquery/v1beta1"
	k8sv1alpha1 "github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	krm "github.com/highfivelabs/config-connector-extensions/apis/bigquery/v1alpha1"
	api "google.golang.org/api/bigquery/v2"
	corev1 "k8s.io/api/core/v1"
	"testing"
)

func TestReplicaRules(t *testing.T) {
	desired := []*api.Replica{{Location: "US"}, {Id: "secondary", Location: "europe-west4"}}
	normalizeReplicaIDs(desired)
	if err := validateReplicasForCreate("US", desired); err != nil {
		t.Fatal(err)
	}
	actual := &api.Dataset{Location: "US", Replicas: []*api.Replica{{Id: "us", Location: "US", ReplicaState: "PRIMARY"}, {Id: "secondary", Location: "europe-west4", ReplicaState: "SECONDARY"}}}
	if !replicasEqual(desired, actual.Replicas) {
		t.Fatal("replica order/state changed equality")
	}
	if err := validateReplicasForUpdate(desired[1:], actual); err == nil {
		t.Fatal("accepted dropping the primary")
	}
	if got := sortReplicasForRequest(desired, "US"); len(got) != 2 || got[0].Id != "us" {
		t.Fatalf("unexpected primary ordering: %v", got)
	}
}

func TestOutOfBandFailover(t *testing.T) {
	actual := &api.Dataset{Location: "US", Replicas: []*api.Replica{
		{Id: "us", Location: "US", ReplicaState: "SECONDARY"},
		{Id: "eu", Location: "EU", ReplicaState: "PRIMARY"},
	}}
	desired := []*api.Replica{{Id: "us", Location: "US"}, {Id: "eu", Location: "EU"}}
	if !permitsOutOfBandFailover(true, "US", desired, actual) {
		t.Fatal("configured failover should preserve the live primary")
	}
	if permitsOutOfBandFailover(false, "US", desired, actual) {
		t.Fatal("failover was accepted without the opt-in")
	}
	if permitsOutOfBandFailover(true, "US", desired[:1], actual) {
		t.Fatal("failover was accepted without the live primary in desired replicas")
	}
}

type capturedOperation struct {
	directbase.Operation
	status   any
	ready    *k8sv1alpha1.Condition
	requeued bool
}

func (o *capturedOperation) UpdateStatus(_ context.Context, status any, ready *k8sv1alpha1.Condition) error {
	o.status, o.ready = status, ready
	return nil
}
func (o *capturedOperation) RequestRequeue() { o.requeued = true }

func TestBackfillingReplicaRequeues(t *testing.T) {
	adapter := &DatasetAdapter{id: &upstream.DatasetIdentity{Project: "example", Dataset: "data"}, actual: &api.Dataset{Replicas: []*api.Replica{
		{Id: "us", Location: "US", ReplicaState: "PRIMARY"},
		{Id: "eu", Location: "EU", ReplicaState: "BACKFILLING"},
	}}}
	op := &capturedOperation{}
	if err := adapter.updateStatus(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	status, ok := op.status.(*krm.BigQueryDatasetStatus)
	if !ok || status.ObservedState == nil || len(status.ObservedState.Replicas) != 2 {
		t.Fatalf("replica status = %#v", op.status)
	}
	if !op.requeued || op.ready == nil || op.ready.Status != corev1.ConditionFalse {
		t.Fatalf("requeue=%v ready=%#v", op.requeued, op.ready)
	}
}
