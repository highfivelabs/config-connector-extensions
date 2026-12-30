// SPDX-License-Identifier: Apache-2.0

package v1beta1

import (
	"context"
	"testing"

	firestore "github.com/GoogleCloudPlatform/k8s-config-connector/apis/firestore/v1beta1"
)

func TestBackupScheduleAcquisitionIdentity(t *testing.T) {
	id := "schedule-1"
	obj := &FirestoreBackupSchedule{Spec: FirestoreBackupScheduleSpec{
		DatabaseRef: firestore.FirestoreDatabaseRef{External: "projects/example/databases/orders"},
		ResourceID:  &id,
	}}
	got, err := obj.GetIdentity(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "projects/example/databases/orders/backupSchedules/schedule-1"
	if got.String() != want {
		t.Fatalf("identity = %q, want %q", got.String(), want)
	}
	old := "projects/example/databases/orders/backupSchedules/other"
	obj.Status.ExternalRef = &old
	if _, err := obj.GetIdentity(context.Background(), nil); err == nil {
		t.Fatal("a resource ID that disagrees with the recorded identity was accepted")
	}
}
