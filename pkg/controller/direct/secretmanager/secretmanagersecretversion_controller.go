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

// Modified by High Five Labs for config-connector-extensions. Copied from Config Connector
// pkg/controller/direct/secretmanager/secretmanagersecretversion_controller.go (UPSTREAM.md) with the regional-secret change from upstream pull
// request #6651 (head 9aab204d): a regional
// secret's versions are reached through its regional endpoint. The KRM
// types are this project's. Also: an unset spec.enabled means true (upstream
// dereferences it unchecked)

package secretmanager

import (
	"context"
	"fmt"

	"encoding/base64"

	gcp "cloud.google.com/go/secretmanager/apiv1"
	pb "cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/registry"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/structuredreporting"
	krm "github.com/highfivelabs/config-connector-extensions/apis/secretmanager/v1beta1"
	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
	"google.golang.org/api/option"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func init() {
	registry.RegisterModel(krm.SecretManagerSecretVersionGVK, NewSecretVersionModel)
}

func NewSecretVersionModel(ctx context.Context, config *config.ControllerConfig) (directbase.Model, error) {
	return &modelSecretVersion{config: *config}, nil
}

var _ directbase.Model = &modelSecretVersion{}

type modelSecretVersion struct {
	config config.ControllerConfig
}

func (m *modelSecretVersion) client(ctx context.Context, location string) (*gcp.Client, error) {
	var opts []option.ClientOption
	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}

	// Add regional endpoint if location is specified
	if location != "" && location != "global" {
		if err := discokind.CheckLocation(location); err != nil {
			return nil, err
		}
		endpoint := fmt.Sprintf("secretmanager.%s.rep.googleapis.com:443", location)
		opts = append(opts, option.WithEndpoint(endpoint))
	}
	gcpClient, err := gcp.NewRESTClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building SecretVersion client: %w", err)
	}
	return gcpClient, err
}

func (m *modelSecretVersion) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	u := op.GetUnstructured()
	reader := op.Reader
	obj := &krm.SecretManagerSecretVersion{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}
	// config-connector-extensions: spec.enabled defaults to true, as the API does. Upstream
	// dereferences it unchecked; there the direct controller is opt-in (the
	// default is Terraform's, which defaults the field), here it is the only one.
	if obj.Spec.Enabled == nil {
		obj.Spec.Enabled = direct.PtrTo(true)
	}

	if ext := direct.ValueOf(obj.Status.ExternalRef); op.IsDeleting() && ext != "" {
		// Deleting a version that was made or acquired: its name, and its
		// secret's, are in status, so the secretRef is not resolved. A
		// secret object already gone (everything deleted at once) would
		// otherwise hold the delete forever. With the secret given as
		// external, NewSecretVersionIdentity reads nothing.
		prev, err := krm.ParseSecretVersionExternal(ext)
		if err != nil {
			return nil, err
		}
		obj.Spec.SecretRef = &krm.SecretManagerSecretRef{External: prev.Parent().String()}
	}

	id, err := krm.NewSecretVersionIdentity(ctx, reader, obj, u)
	if err != nil {
		return nil, err
	}

	// Get secretmanager GCP client
	gcpClient, err := m.client(ctx, id.Parent().Location())
	if err != nil {
		return nil, err
	}
	return &SecretVersionAdapter{
		id:        id,
		gcpClient: gcpClient,
		desired:   obj,
		reader:    reader,
	}, nil
}

func (m *modelSecretVersion) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	// TODO: Support URLs
	return nil, nil
}

type SecretVersionAdapter struct {
	id        *krm.SecretVersionIdentity
	gcpClient *gcp.Client
	desired   *krm.SecretManagerSecretVersion
	actual    *pb.SecretVersion
	reader    client.Reader
}

var _ directbase.Adapter = &SecretVersionAdapter{}

func (a *SecretVersionAdapter) Find(ctx context.Context) (bool, error) {
	log := klog.FromContext(ctx)
	log.V(2).Info("getting SecretManagerSecretVersion", "name", a.id)

	if !a.id.HasKnownID() {
		return false, nil
	}

	req := &pb.GetSecretVersionRequest{Name: a.id.String()}
	secretVersion, err := a.gcpClient.GetSecretVersion(ctx, req)
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("getting SecretManagerSecretVersion %q: %w", a.id, err)
	}
	a.actual = secretVersion
	return true, nil
}

func (a *SecretVersionAdapter) readSecretValue(ctx context.Context) ([]byte, error) {
	if a.desired.Spec.SecretData == nil {
		return nil, fmt.Errorf("SecretManagerSecretVersion is service generated object."+
			" Creating a new SecretVersion requires `spec.secretData` "+
			"Acquiring an existing SecretVersion requires `spec.resourceID`: %s", a.desired.GetName())
	}

	if value := a.desired.Spec.SecretData.Value; value != nil {
		data := base64.StdEncoding.EncodeToString([]byte(*value))
		return []byte(data), nil
	}
	if valueFrom := a.desired.Spec.SecretData.ValueFrom; valueFrom != nil {
		return valueFrom.SecretKeyRef.ReadSecretValue(ctx, a.reader, a.desired.Namespace)
	}

	return nil, fmt.Errorf("either spec.secretData.Value or spec.secretData.ValueFrom is required")
}

func (a *SecretVersionAdapter) Create(ctx context.Context, createOp *directbase.CreateOperation) error {
	log := klog.FromContext(ctx)
	log.V(2).Info("creating SecretVersion", "name", a.id)
	mapCtx := &direct.MapContext{}

	data, err := a.readSecretValue(ctx)
	if err != nil {
		return err
	}
	secretPayload := &pb.SecretPayload{
		Data: data,
		// TODO: safer option to pass in the checksum.
		// DataCrc32C:  *int64,
	}
	req := &pb.AddSecretVersionRequest{
		Parent:  a.id.Parent().String(),
		Payload: secretPayload,
	}
	created, err := a.gcpClient.AddSecretVersion(ctx, req)
	if err != nil {
		return fmt.Errorf("creating SecretVersion %s: %w", a.id, err)
	}
	log.V(2).Info("successfully created SecretVersion", "name", a.id)

	// The default status for newly created resource is "enabled".
	// This saves the waiting time for the next reconciliation.
	if !*a.desired.Spec.Enabled {
		log.V(2).Info("disabling the secret version", "name", a.id)
		req := &pb.DisableSecretVersionRequest{
			Name: created.Name,
			Etag: created.Etag,
		}
		created, err = a.gcpClient.DisableSecretVersion(ctx, req)
		if err != nil {
			return fmt.Errorf("disable SecretVersion %s: %w", a.id, err)
		}
	}
	status := &krm.SecretManagerSecretVersionStatus{}
	status.ObservedState = SecretManagerSecretVersionObservedState_FromProto(mapCtx, created)
	if mapCtx.Err() != nil {
		return mapCtx.Err()
	}
	if err := updateLegacyFields(status); err != nil {
		return nil
	}
	status.ExternalRef = direct.LazyPtr(a.id.Parent().String() + "/versions/" + *status.Version)
	return createOp.UpdateStatus(ctx, status, nil)
}

func (a *SecretVersionAdapter) Update(ctx context.Context, updateOp *directbase.UpdateOperation) error {
	log := klog.FromContext(ctx)
	log.V(2).Info("updating SecretVersion", "name", a.id)

	report := &structuredreporting.Diff{Object: updateOp.GetUnstructured()}

	updated := a.actual
	var err error

	switch a.actual.State {
	case pb.SecretVersion_ENABLED:
		if !*a.desired.Spec.Enabled {
			report.AddField("enabled", true, false)
			structuredreporting.ReportDiff(ctx, report)

			log.V(2).Info("disabling the secret version", "name", a.id)
			req := &pb.DisableSecretVersionRequest{
				Name: a.id.String(),
				Etag: a.actual.Etag,
			}
			updated, err = a.gcpClient.DisableSecretVersion(ctx, req)
			if err != nil {
				return fmt.Errorf("disable SecretVersion %s: %w", a.id, err)
			}
		} else {
			log.V(2).Info("already disabled", "name", a.id)
		}
	case pb.SecretVersion_DISABLED:
		if *a.desired.Spec.Enabled {
			report.AddField("enabled", false, true)
			structuredreporting.ReportDiff(ctx, report)

			log.V(2).Info("enabling the secret version", "name", a.id)
			req := &pb.EnableSecretVersionRequest{
				Name: a.id.String(),
				Etag: a.actual.Etag,
			}
			updated, err = a.gcpClient.EnableSecretVersion(ctx, req)
			if err != nil {
				return fmt.Errorf("enable SecretVersion %s: %w", a.id, err)
			}
		} else {
			log.V(2).Info("already enabled", "name", a.id)
		}

	case pb.SecretVersion_DESTROYED:
		// If a version is destroyed, it cannot be re-enabled or re-disabled.
		return fmt.Errorf("already destroyed %s", a.id)
	case pb.SecretVersion_STATE_UNSPECIFIED:
		return fmt.Errorf("version unspecified %s", a.id)
	}

	mapCtx := &direct.MapContext{}
	status := &krm.SecretManagerSecretVersionStatus{
		ExternalRef:   direct.LazyPtr(a.id.String()),
		ObservedState: SecretManagerSecretVersionObservedState_FromProto(mapCtx, updated),
	}
	if mapCtx.Err() != nil {
		return mapCtx.Err()
	}
	if err := updateLegacyFields(status); err != nil {
		return err
	}
	return updateOp.UpdateStatus(ctx, status, nil)
}

func (a *SecretVersionAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	if a.actual == nil {
		return nil, fmt.Errorf("Find() not called")
	}
	u := &unstructured.Unstructured{}

	obj := &krm.SecretManagerSecretVersion{}
	mapCtx := &direct.MapContext{}
	obj.Spec = direct.ValueOf(SecretManagerSecretVersionSpec_FromProto(mapCtx, a.actual))
	if mapCtx.Err() != nil {
		return nil, mapCtx.Err()
	}
	uObj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	id, err := krm.ParseSecretVersionExternal(a.actual.Name)
	if err != nil {
		return nil, err
	}
	u.SetName(id.ID())
	u.SetGroupVersionKind(krm.SecretManagerSecretVersionGVK)

	u.Object = uObj
	return u, nil
}

// Delete implements the Adapter interface.
func (a *SecretVersionAdapter) Delete(ctx context.Context, deleteOp *directbase.DeleteOperation) (bool, error) {
	log := klog.FromContext(ctx)

	// If the secret version is already in DESTROYED state, no need to call DestroySecretVersion.
	if a.actual != nil && a.actual.State == pb.SecretVersion_DESTROYED {
		log.Info("SecretVersion already in DESTROYED state", "name", a.id)
		return true, nil
	}

	log.Info("destroying SecretVersion", "name", a.id)
	req := &pb.DestroySecretVersionRequest{
		Name: a.id.String(), Etag: a.actual.Etag}
	_, err := a.gcpClient.DestroySecretVersion(ctx, req)
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("deleting SecretVersion %s: %w", a.id, err)
	}
	log.Info("destroyed SecretVersion", "name", a.id)
	return true, nil
}

func updateLegacyFields(status *krm.SecretManagerSecretVersionStatus) error {
	if status.ObservedState == nil {
		return nil
	}
	status.CreateTime = status.ObservedState.CreateTime
	status.DestroyTime = status.ObservedState.DestroyTime
	status.Name = status.ObservedState.Name

	id, err := krm.ParseSecretVersionExternal(*status.ObservedState.Name)
	if err != nil {
		return err
	}
	version := id.ID()
	status.Version = &version
	return nil
}
