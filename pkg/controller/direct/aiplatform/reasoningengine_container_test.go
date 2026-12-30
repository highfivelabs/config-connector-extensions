// SPDX-License-Identifier: Apache-2.0

package aiplatform

import (
	"testing"

	upstream "github.com/GoogleCloudPlatform/k8s-config-connector/apis/aiplatform/v1alpha1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	krm "github.com/highfivelabs/config-connector-extensions/apis/aiplatform/v1beta1"
)

func TestReasoningEngineContainerSpecRoundTrip(t *testing.T) {
	image := "us-central1-docker.pkg.dev/example/images/agent:v1"
	input := &krm.ReasoningEngineSpec{ContainerSpec: &upstream.ReasoningEngineSpec_ContainerSpec{ImageURI: &image}}
	ctx := &direct.MapContext{}
	wire := ReasoningEngineSpec_ToProto(ctx, input)
	if got := wire.GetContainerSpec().GetImageUri(); got != image {
		t.Fatalf("container image sent = %q, want %q", got, image)
	}
	got := ReasoningEngineSpec_FromProto(ctx, wire)
	if got.ContainerSpec == nil || direct.ValueOf(got.ContainerSpec.ImageURI) != image {
		t.Fatalf("container image read = %#v, want %q", got.ContainerSpec, image)
	}
	if err := ctx.Err(); err != nil {
		t.Fatal(err)
	}
}
