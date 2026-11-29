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

package appengine

// Written here: the URL dispatch rules of a project's App Engine
// application, after the API (apps.get, apps.patch with the update mask
// dispatch_rules) and Terraform's
// google_app_engine_application_url_dispatch_rules (facts only, not
// copied). The application must exist: this kind never creates it, and
// waits while it does not (fieldkind.NotFoundError). Create and update
// set the rules; delete sets none, and leaves the application.

import (
	"context"
	"errors"
	"fmt"

	gcp "cloud.google.com/go/appengine/apiv1"
	pb "cloud.google.com/go/appengine/apiv1/appenginepb"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	krm "github.com/highfivelabs/config-connector-extensions/apis/appengine/v1alpha1"
	"github.com/highfivelabs/config-connector-extensions/pkg/fieldkind"
)

func NewURLDispatchRulesModel(ctx context.Context, config *config.ControllerConfig) (directbase.Model, error) {
	return &dispatchRulesModel{config: *config}, nil
}

type dispatchRulesModel struct {
	config config.ControllerConfig
}

var _ directbase.Model = &dispatchRulesModel{}

func (m *dispatchRulesModel) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	obj := &krm.AppEngineApplicationURLDispatchRules{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(op.GetUnstructured().Object, obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}
	prev := direct.ValueOf(obj.Status.ExternalRef)
	if fieldkind.Deleting(obj, prev) {
		// Never set any rules: nothing to take back.
		return fieldkind.Gone{}, nil
	}
	id := &krm.AppEngineApplicationURLDispatchRulesIdentity{}
	if obj.GetDeletionTimestamp() != nil {
		// Deleting: the application is in status; the Project object may
		// be gone already.
		if err := id.FromExternal(prev); err != nil {
			return nil, err
		}
		// An object refused as a second owner may still hold an
		// externalRef (two made before the application existed): its
		// delete leaves the owner's rules alone.
		var notOwner *fieldkind.NotSoleOwnerError
		if err := fieldkind.CheckSoleOwner(ctx, op.Reader, krm.AppEngineApplicationURLDispatchRulesGVK, obj, prev); errors.As(err, &notOwner) {
			return fieldkind.Gone{}, nil
		} else if err != nil {
			return nil, err
		}
	} else {
		got, err := obj.GetIdentity(ctx, op.Reader)
		if err != nil {
			return nil, err
		}
		id = got.(*krm.AppEngineApplicationURLDispatchRulesIdentity)
		// One object owns an application's rules: a second would set its
		// own in turn.
		if err := fieldkind.CheckSoleOwner(ctx, op.Reader, krm.AppEngineApplicationURLDispatchRulesGVK, obj, id.String()); err != nil {
			return nil, err
		}
	}
	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}
	c, err := gcp.NewApplicationsRESTClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building App Engine applications client: %w", err)
	}
	return &dispatchRulesAdapter{id: id, gcpClient: c, desired: rulesOf(obj.Spec.DispatchRules)}, nil
}

func (m *dispatchRulesModel) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return nil, nil
}

func rulesOf(in []krm.AppEngineURLDispatchRule) []*pb.UrlDispatchRule {
	out := make([]*pb.UrlDispatchRule, 0, len(in))
	for _, r := range in {
		out = append(out, &pb.UrlDispatchRule{Domain: r.Domain, Path: r.Path, Service: r.Service})
	}
	return out
}

type dispatchRulesAdapter struct {
	id        *krm.AppEngineApplicationURLDispatchRulesIdentity
	gcpClient *gcp.ApplicationsClient
	desired   []*pb.UrlDispatchRule
	actual    []*pb.UrlDispatchRule
}

var _ directbase.Adapter = &dispatchRulesAdapter{}

// Find reports whether the application exists. A missing one is "not
// found", so a delete finishes without a call and a create waits (Create).
func (a *dispatchRulesAdapter) Find(ctx context.Context) (bool, error) {
	app, err := a.gcpClient.GetApplication(ctx, &pb.GetApplicationRequest{Name: a.id.Application()})
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("getting App Engine application %s: %w", a.id.Application(), err)
	}
	a.actual = app.GetDispatchRules()
	return true, nil
}

// Create is called only while the application does not exist: this kind
// never makes it, so it waits for it.
func (a *dispatchRulesAdapter) Create(ctx context.Context, op *directbase.CreateOperation) error {
	return fieldkind.NotFoundError("App Engine application", a.id.Application())
}

func (a *dispatchRulesAdapter) Update(ctx context.Context, op *directbase.UpdateOperation) error {
	if !sameRules(a.desired, a.actual) {
		if err := a.set(ctx, a.desired); err != nil {
			return err
		}
	}
	return op.UpdateStatus(ctx, &krm.AppEngineApplicationURLDispatchRulesStatus{ExternalRef: direct.LazyPtr(a.id.String())}, nil)
}

// Delete takes the rules away (sets none) and leaves the application, as
// Terraform does.
func (a *dispatchRulesAdapter) Delete(ctx context.Context, op *directbase.DeleteOperation) (bool, error) {
	if len(a.actual) == 0 {
		return true, nil
	}
	if err := a.set(ctx, nil); err != nil {
		return false, err
	}
	return true, nil
}

func (a *dispatchRulesAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, nil
}

func (a *dispatchRulesAdapter) set(ctx context.Context, rules []*pb.UrlDispatchRule) error {
	klog.FromContext(ctx).V(2).Info("setting App Engine dispatch rules", "application", a.id.Application(), "rules", len(rules))
	op, err := a.gcpClient.UpdateApplication(ctx, &pb.UpdateApplicationRequest{
		Name:        a.id.Application(),
		Application: &pb.Application{DispatchRules: rules},
		UpdateMask:  &fieldmaskpb.FieldMask{Paths: []string{"dispatch_rules"}},
	})
	if err == nil {
		_, err = op.Wait(ctx)
	}
	if err != nil {
		return fmt.Errorf("setting the dispatch rules of %s: %w", a.id.Application(), err)
	}
	a.actual = rules
	return nil
}

// sameRules compares in order: the first matching rule wins, so order is
// part of the rules.
func sameRules(a, b []*pb.UrlDispatchRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].GetDomain() != b[i].GetDomain() || a[i].GetPath() != b[i].GetPath() || a[i].GetService() != b[i].GetService() {
			return false
		}
	}
	return true
}
