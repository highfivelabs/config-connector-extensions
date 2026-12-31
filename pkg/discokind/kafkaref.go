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

	managedkafkav1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/managedkafka/v1beta1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// managedKafkaClusterRef makes Config Connector's ClusterRef, which only has
// NormalizedExternal at the pin, the refsv1beta1.Ref that refTargets takes.
type managedKafkaClusterRef struct {
	managedkafkav1beta1.ClusterRef `json:",inline"`
}

func (r *managedKafkaClusterRef) GetGVK() schema.GroupVersionKind {
	return managedkafkav1beta1.ManagedKafkaClusterGVK
}

func (r *managedKafkaClusterRef) GetNamespacedName() types.NamespacedName {
	return types.NamespacedName{Namespace: r.Namespace, Name: r.Name}
}

func (r *managedKafkaClusterRef) GetExternal() string { return r.External }

func (r *managedKafkaClusterRef) SetExternal(ref string) { r.External = ref }

func (r *managedKafkaClusterRef) ValidateExternal(ref string) error {
	_, _, err := managedkafkav1beta1.ParseClusterExternal(ref)
	return err
}

func (r *managedKafkaClusterRef) Normalize(ctx context.Context, reader client.Reader, otherNamespace string) error {
	_, err := r.NormalizedExternal(ctx, reader, otherNamespace)
	return err
}
