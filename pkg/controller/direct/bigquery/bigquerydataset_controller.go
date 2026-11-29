// Copyright 2024 Google LLC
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

// SPDX-License-Identifier: Apache-2.0

// Modified by High Five Labs for config-connector-extensions: copied from
// Config Connector pkg/controller/direct/bigquerydataset/
// bigquerydataset_controller.go (UPSTREAM.md), the opt-in direct
// controller, for bigquery.gcp.hfl.dev BigQueryDataset (ours; application
// queue item 5). Kept: the model and adapter, references resolved by
// common.NormalizeReferences, the identity, labels from metadata.labels,
// location refused as a change, an update of only the fields that differ
// (upstream's update mask) and the delete-contents-on-destroy annotation.
// Changed: the client is the REST client (google.golang.org/api/bigquery/v2)
// instead of cloud.google.com/go/bigquery, whose DatasetMetadata has no
// field for externalCatalogDatasetOptions, linkedDatasetSource,
// defaultRoundingMode or resourceTags; so the mapper is written here, on
// the API's own JSON names. A field the spec leaves unset is not compared
// or sent (upstream's rule), and a patch (datasets.patch) leaves it as it
// is. Access entries are compared as a set, with the basic roles' legacy
// names, and read and written with access policy version 3 so that an
// entry's condition round-trips. resourceID is not written back to the
// spec. CloudLabels for the slot guard (pkg/slotguard) is written here.

package bigquery

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"strconv"

	bigqueryv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/bigquery/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/common"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/label"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/structuredreporting"
	api "google.golang.org/api/bigquery/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	krm "github.com/highfivelabs/config-connector-extensions/apis/bigquery/v1alpha1"
)

// accessPolicyVersion 3 returns and takes an access entry's condition.
const accessPolicyVersion = 3

// NewDatasetModel is the BigQueryDataset model.
func NewDatasetModel(ctx context.Context, config *config.ControllerConfig) (directbase.Model, error) {
	return &datasetModel{config: *config}, nil
}

var _ directbase.Model = &datasetModel{}

type datasetModel struct {
	config config.ControllerConfig
}

func (m *datasetModel) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	u := op.GetUnstructured()
	reader := op.Reader
	obj := &krm.BigQueryDataset{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}

	// Always call common.NormalizeReferences to resolve references
	if err := common.NormalizeReferences(ctx, reader, obj, nil); err != nil {
		return nil, fmt.Errorf("normalizing references: %w", err)
	}

	identity, err := obj.GetIdentity(ctx, reader)
	if err != nil {
		return nil, err
	}
	id := identity.(*bigqueryv1beta1.DatasetIdentity)
	if id.Project == "" {
		return nil, fmt.Errorf("cannot resolve project ID")
	}

	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}
	c, err := api.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building BigQuery client: %w", err)
	}
	return &DatasetAdapter{
		id:      id,
		client:  c,
		desired: obj,
		labels:  label.GCPLabels(u),
	}, nil
}

func (m *datasetModel) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return nil, nil
}

// DatasetAdapter is one BigQueryDataset's adapter.
type DatasetAdapter struct {
	id      *bigqueryv1beta1.DatasetIdentity
	client  *api.Service
	desired *krm.BigQueryDataset
	labels  map[string]string
	actual  *api.Dataset
}

var _ directbase.Adapter = &DatasetAdapter{}

func (a *DatasetAdapter) Find(ctx context.Context) (bool, error) {
	log := klog.FromContext(ctx)
	log.V(2).Info("getting BigQueryDataset", "name", a.id.String())

	ds, err := a.client.Datasets.Get(a.id.Project, a.id.Dataset).AccessPolicyVersion(accessPolicyVersion).Context(ctx).Do()
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("getting BigQueryDataset %q: %w", a.id.String(), err)
	}
	a.actual = ds
	return true, nil
}

func (a *DatasetAdapter) Create(ctx context.Context, createOp *directbase.CreateOperation) error {
	log := klog.FromContext(ctx)
	log.V(2).Info("creating Dataset", "name", a.id.String())

	desired, err := specToDataset(&a.desired.Spec)
	if err != nil {
		return err
	}
	desired.Labels = a.labels
	desired.DatasetReference = &api.DatasetReference{ProjectId: a.id.Project, DatasetId: a.id.Dataset}

	created, err := a.client.Datasets.Insert(a.id.Project, desired).AccessPolicyVersion(accessPolicyVersion).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("creating Dataset %s: %w", a.id.String(), err)
	}
	log.V(2).Info("successfully created Dataset", "name", a.id.String())
	a.actual = created
	return a.updateStatus(ctx, createOp)
}

func (a *DatasetAdapter) Update(ctx context.Context, updateOp *directbase.UpdateOperation) error {
	u := updateOp.GetUnstructured()
	log := klog.FromContext(ctx)
	log.V(2).Info("updating Dataset", "name", a.id.String())

	spec := &a.desired.Spec
	desired, err := specToDataset(spec)
	if err != nil {
		return err
	}
	actual := a.actual

	// Check for immutable fields
	// A federated or linked dataset is made so; one the spec names as such
	// but the dataset is not (an existing dataset acquired) is refused, as
	// a location change is (review C1).
	if spec.ExternalDatasetReference != nil && actual.ExternalDatasetReference == nil {
		return fmt.Errorf("BigQueryDataset %s/%s sets externalDatasetReference, but dataset %s is not external; it can only be made so", u.GetNamespace(), u.GetName(), actual.Id)
	}
	if spec.LinkedDatasetSource != nil && actual.LinkedDatasetSource == nil {
		return fmt.Errorf("BigQueryDataset %s/%s sets linkedDatasetSource, but dataset %s is not linked; it can only be made so", u.GetNamespace(), u.GetName(), actual.Id)
	}
	if spec.Location != nil && !sameLocation(desired.Location, actual.Location) {
		return fmt.Errorf("BigQueryDataset %s/%s location cannot be changed, actual: %s, desired: %s", u.GetNamespace(), u.GetName(), actual.Location, desired.Location)
	}

	report := &structuredreporting.Diff{Object: u}
	patch := &api.Dataset{}
	changed := false
	diff := func(field string, want, have any, set func()) {
		if !reflect.DeepEqual(want, have) {
			report.AddField(field, have, want)
			set()
			changed = true
		}
	}
	if spec.Description != nil {
		diff("description", desired.Description, actual.Description, func() {
			patch.Description = desired.Description
			patch.ForceSendFields = append(patch.ForceSendFields, "Description")
		})
	}
	if spec.FriendlyName != nil {
		diff("friendlyName", desired.FriendlyName, actual.FriendlyName, func() {
			patch.FriendlyName = desired.FriendlyName
			patch.ForceSendFields = append(patch.ForceSendFields, "FriendlyName")
		})
	}
	if spec.DefaultCollation != nil {
		diff("defaultCollation", desired.DefaultCollation, actual.DefaultCollation, func() {
			patch.DefaultCollation = desired.DefaultCollation
			patch.ForceSendFields = append(patch.ForceSendFields, "DefaultCollation")
		})
	}
	if spec.DefaultPartitionExpirationMs != nil {
		diff("defaultPartitionExpirationMs", desired.DefaultPartitionExpirationMs, actual.DefaultPartitionExpirationMs, func() {
			patch.DefaultPartitionExpirationMs = desired.DefaultPartitionExpirationMs
			patch.ForceSendFields = append(patch.ForceSendFields, "DefaultPartitionExpirationMs")
		})
	}
	if spec.DefaultTableExpirationMs != nil {
		diff("defaultTableExpirationMs", desired.DefaultTableExpirationMs, actual.DefaultTableExpirationMs, func() {
			patch.DefaultTableExpirationMs = desired.DefaultTableExpirationMs
			patch.ForceSendFields = append(patch.ForceSendFields, "DefaultTableExpirationMs")
		})
	}
	if spec.DefaultRoundingMode != nil {
		diff("defaultRoundingMode", desired.DefaultRoundingMode, actual.DefaultRoundingMode, func() {
			patch.DefaultRoundingMode = desired.DefaultRoundingMode
		})
	}
	// An encryption configuration with no key owns nothing: clearing the
	// dataset's key is not something the spec can ask for (review C2).
	if spec.DefaultEncryptionConfiguration != nil && kmsKeyName(desired) != "" {
		diff("defaultEncryptionConfiguration", kmsKeyName(desired), kmsKeyName(actual), func() {
			patch.DefaultEncryptionConfiguration = desired.DefaultEncryptionConfiguration
		})
	}
	if spec.IsCaseInsensitive != nil {
		diff("isCaseInsensitive", desired.IsCaseInsensitive, actual.IsCaseInsensitive, func() {
			patch.IsCaseInsensitive = desired.IsCaseInsensitive
			patch.ForceSendFields = append(patch.ForceSendFields, "IsCaseInsensitive")
		})
	}
	if spec.MaxTimeTravelHours != nil {
		diff("maxTimeTravelHours", desired.MaxTimeTravelHours, actual.MaxTimeTravelHours, func() {
			patch.MaxTimeTravelHours = desired.MaxTimeTravelHours
		})
	}
	if spec.StorageBillingModel != nil {
		diff("storageBillingModel", desired.StorageBillingModel, actual.StorageBillingModel, func() {
			patch.StorageBillingModel = desired.StorageBillingModel
		})
	}
	if spec.ExternalCatalogDatasetOptions != nil {
		want, err := jsonValue(desired.ExternalCatalogDatasetOptions)
		if err != nil {
			return err
		}
		have, err := jsonValue(actual.ExternalCatalogDatasetOptions)
		if err != nil {
			return err
		}
		diff("externalCatalogDatasetOptions", want, have, func() {
			patch.ExternalCatalogDatasetOptions = desired.ExternalCatalogDatasetOptions
		})
	}
	if spec.ResourceTags != nil && (len(desired.ResourceTags) != 0 || len(actual.ResourceTags) != 0) {
		diff("resourceTags", desired.ResourceTags, actual.ResourceTags, func() {
			// The API replaces the map; an emptied one is sent as {}.
			patch.ResourceTags = desired.ResourceTags
			patch.ForceSendFields = append(patch.ForceSendFields, "ResourceTags")
		})
	}
	if spec.Access != nil {
		want, err := accessSet(desired.Access)
		if err != nil {
			return err
		}
		have, err := accessSet(actual.Access)
		if err != nil {
			return err
		}
		diff("access", want, have, func() {
			patch.Access = desired.Access
		})
	}
	labelRemoved := false
	if (len(a.labels) != 0 || len(actual.Labels) != 0) && !maps.Equal(a.labels, actual.Labels) {
		report.AddField("labels", actual.Labels, a.labels)
		changed = true
		patch.Labels = maps.Clone(a.labels)
		for k := range actual.Labels {
			if _, ok := a.labels[k]; !ok {
				labelRemoved = true
			}
		}
	}

	if changed {
		structuredreporting.ReportDiff(ctx, report)
		var updated *api.Dataset
		if labelRemoved {
			// datasets.patch merges labels, and removes one only when it is
			// sent as null (upstream's DeleteLabel); so a removal is a
			// datasets.update of the whole dataset as read, with the changes.
			full, err := overlay(actual, patch)
			if err != nil {
				return err
			}
			full.Labels = a.labels
			updated, err = a.client.Datasets.Update(a.id.Project, a.id.Dataset, full).AccessPolicyVersion(accessPolicyVersion).Context(ctx).Do()
			if err != nil {
				return fmt.Errorf("updating Dataset %s: %w", a.id.String(), err)
			}
		} else {
			updated, err = a.client.Datasets.Patch(a.id.Project, a.id.Dataset, patch).AccessPolicyVersion(accessPolicyVersion).Context(ctx).Do()
			if err != nil {
				return fmt.Errorf("updating Dataset %s: %w", a.id.String(), err)
			}
		}
		log.V(2).Info("successfully updated Dataset", "name", a.id.String())
		a.actual = updated
	} else {
		log.V(2).Info("no diff found, skipping update call", "name", a.id.String())
	}
	return a.updateStatus(ctx, updateOp)
}

func (a *DatasetAdapter) updateStatus(ctx context.Context, op directbase.Operation) error {
	ds := a.actual
	status := &krm.BigQueryDatasetStatus{
		ExternalRef:      direct.LazyPtr(a.id.String()),
		Etag:             direct.LazyPtr(ds.Etag),
		SelfLink:         direct.LazyPtr(ds.SelfLink),
		CreationTime:     direct.LazyPtr(ds.CreationTime),
		LastModifiedTime: direct.LazyPtr(ds.LastModifiedTime),
		ObservedState: &krm.BigQueryDatasetObservedState{
			Location: direct.LazyPtr(ds.Location),
			Type:     direct.LazyPtr(ds.Type),
		},
	}
	return op.UpdateStatus(ctx, status, nil)
}

func (a *DatasetAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, nil
}

// Delete implements the Adapter interface.
func (a *DatasetAdapter) Delete(ctx context.Context, deleteOp *directbase.DeleteOperation) (bool, error) {
	log := klog.FromContext(ctx)
	log.V(2).Info("deleting Dataset", "name", a.id.String())

	call := a.client.Datasets.Delete(a.id.Project, a.id.Dataset).Context(ctx)
	// Support the existing annotation on delete.
	if deleteOp.GetUnstructured().GetAnnotations()["cnrm.cloud.google.com/delete-contents-on-destroy"] == "true" {
		call = call.DeleteContents(true)
	}
	if err := call.Do(); err != nil {
		if direct.IsNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("deleting Dataset %s: %w", a.id.String(), err)
	}
	log.V(2).Info("successfully deleted Dataset", "name", a.id.String())
	return true, nil
}

// CloudLabels are the found dataset's labels, for the slot guard
// (pkg/slotguard). Written here.
func (a *DatasetAdapter) CloudLabels() map[string]string {
	if a.actual == nil {
		return nil
	}
	return a.actual.Labels
}

// specToDataset is the spec as the API's dataset. The JSON names of the
// nested types are the API's, so they convert as JSON.
func specToDataset(spec *krm.BigQueryDatasetSpec) (*api.Dataset, error) {
	out := &api.Dataset{
		Description:         direct.ValueOf(spec.Description),
		FriendlyName:        direct.ValueOf(spec.FriendlyName),
		DefaultCollation:    direct.ValueOf(spec.DefaultCollation),
		DefaultRoundingMode: direct.ValueOf(spec.DefaultRoundingMode),
		IsCaseInsensitive:   direct.ValueOf(spec.IsCaseInsensitive),
		Location:            direct.ValueOf(spec.Location),
		StorageBillingModel: direct.ValueOf(spec.StorageBillingModel),
		ResourceTags:        spec.ResourceTags,

		DefaultPartitionExpirationMs: direct.ValueOf(spec.DefaultPartitionExpirationMs),
		DefaultTableExpirationMs:     direct.ValueOf(spec.DefaultTableExpirationMs),
	}
	if spec.MaxTimeTravelHours != nil {
		h, err := strconv.ParseInt(*spec.MaxTimeTravelHours, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("spec.maxTimeTravelHours %q is not a number of hours: %w", *spec.MaxTimeTravelHours, err)
		}
		out.MaxTimeTravelHours = h
	}
	if c := spec.DefaultEncryptionConfiguration; c != nil && c.KmsKeyRef != nil {
		out.DefaultEncryptionConfiguration = &api.EncryptionConfiguration{KmsKeyName: c.KmsKeyRef.External}
	}
	if spec.Access != nil {
		out.Access = []*api.DatasetAccess{}
		if err := convertJSON(spec.Access, &out.Access); err != nil {
			return nil, fmt.Errorf("mapping spec.access: %w", err)
		}
	}
	if spec.ExternalCatalogDatasetOptions != nil {
		out.ExternalCatalogDatasetOptions = &api.ExternalCatalogDatasetOptions{}
		if err := convertJSON(spec.ExternalCatalogDatasetOptions, out.ExternalCatalogDatasetOptions); err != nil {
			return nil, fmt.Errorf("mapping spec.externalCatalogDatasetOptions: %w", err)
		}
	}
	if spec.ExternalDatasetReference != nil {
		out.ExternalDatasetReference = &api.ExternalDatasetReference{}
		if err := convertJSON(spec.ExternalDatasetReference, out.ExternalDatasetReference); err != nil {
			return nil, fmt.Errorf("mapping spec.externalDatasetReference: %w", err)
		}
	}
	if spec.LinkedDatasetSource != nil {
		out.LinkedDatasetSource = &api.LinkedDatasetSource{}
		if err := convertJSON(spec.LinkedDatasetSource, out.LinkedDatasetSource); err != nil {
			return nil, fmt.Errorf("mapping spec.linkedDatasetSource: %w", err)
		}
	}
	return out, nil
}

// overlay is the dataset as read with patch's fields set over it.
func overlay(actual, patch *api.Dataset) (*api.Dataset, error) {
	var base, top map[string]any
	for _, c := range []struct {
		v   any
		out *map[string]any
	}{{actual, &base}, {patch, &top}} {
		b, err := json.Marshal(c.v)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, c.out); err != nil {
			return nil, err
		}
	}
	maps.Copy(base, top)
	out := &api.Dataset{}
	if err := convertJSON(base, out); err != nil {
		return nil, err
	}
	return out, nil
}

func convertJSON(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// jsonValue is v as generic JSON, nil for an empty value.
func jsonValue(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if m, ok := out.(map[string]any); ok && len(m) == 0 {
		return nil, nil
	}
	return out, nil
}

func kmsKeyName(ds *api.Dataset) string {
	if ds.DefaultEncryptionConfiguration == nil {
		return ""
	}
	return ds.DefaultEncryptionConfiguration.KmsKeyName
}

// sameLocation compares locations as the API does: "US" and "us" are one.
func sameLocation(a, b string) bool {
	return a == b || (len(a) == len(b) && equalFold(a, b))
}

func equalFold(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// legacyRoles are the basic roles' names as the API answers them.
var legacyRoles = map[string]string{
	"roles/bigquery.dataOwner":  "OWNER",
	"roles/bigquery.dataEditor": "WRITER",
	"roles/bigquery.dataViewer": "READER",
}

// accessSet is the access entries as sorted JSON strings, the basic roles
// by their legacy names, so that order and role spelling do not differ.
func accessSet(entries []*api.DatasetAccess) ([]string, error) {
	out := []string{}
	for _, e := range entries {
		c := *e
		if r, ok := legacyRoles[c.Role]; ok {
			c.Role = r
		}
		b, err := json.Marshal(&c)
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	sort.Strings(out)
	return out, nil
}
