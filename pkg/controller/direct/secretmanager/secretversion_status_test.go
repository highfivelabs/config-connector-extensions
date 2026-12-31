// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package secretmanager

import (
	"testing"

	pb "cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"

	krm "github.com/highfivelabs/config-connector-extensions/apis/secretmanager/v1beta1"
)

func TestUpdateLegacyFieldsRequiresName(t *testing.T) {
	status := &krm.SecretManagerSecretVersionStatus{ObservedState: &krm.SecretManagerSecretVersionObservedState{}}
	if err := updateLegacyFields(status); err == nil {
		t.Fatal("missing observed name must return an error")
	}
}

func TestSecretSpecExportAliasesAndTopics(t *testing.T) {
	ctx := &direct.MapContext{}
	got := secretSpecFromProto(ctx, &pb.Secret{
		VersionAliases: map[string]int64{"current": 42},
		Labels:         map[string]string{"team": "ops"},
		Topics:         []*pb.Topic{{Name: "projects/p/topics/t"}},
	})
	if err := ctx.Err(); err != nil {
		t.Fatal(err)
	}
	if got.VersionAliases["current"] != "42" || got.Labels["team"] != "ops" || len(got.TopicRefs) != 1 || got.TopicRefs[0].PubSubTopicRef.External != "projects/p/topics/t" {
		t.Fatalf("export lost fields: %#v", got)
	}
}
