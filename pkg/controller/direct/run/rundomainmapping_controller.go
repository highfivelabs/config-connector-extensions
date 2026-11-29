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

package run

// RunDomainMapping's direct controller (HFL-909): a Cloud Run domain
// mapping on the Cloud Run Admin API v1, a Knative-shaped object
// (domains.cloudrun.com/v1 DomainMapping) served per region at
// https://<region>-run.googleapis.com/. Config Connector has no code for
// it (UPSTREAM.md), so it is written here on Config Connector's direct
// reconciler, shaped after EndpointsService's, with the API's Go client
// (google.golang.org/api/run/v1). The API has create, get and delete and
// no update: every spec field is immutable, and a resync only reads.

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	refsv1beta1 "github.com/GoogleCloudPlatform/k8s-config-connector/apis/refs/v1beta1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/config"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"google.golang.org/api/option"
	gcp "google.golang.org/api/run/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	krm "github.com/highfivelabs/config-connector-extensions/apis/run/v1alpha1"
)

// NewRunDomainMappingModel is the direct reconciler's model.
func NewRunDomainMappingModel(ctx context.Context, cfg *config.ControllerConfig) (directbase.Model, error) {
	return &domainMappingModel{config: *cfg}, nil
}

type domainMappingModel struct {
	config config.ControllerConfig
}

var _ directbase.Model = &domainMappingModel{}

// domainMappingID is a mapping's name, as status.externalRef holds it:
// projects/{project}/locations/{location}/domainmappings/{domain}.
type domainMappingID struct {
	project, location, domain string
}

func (id domainMappingID) String() string {
	return "projects/" + id.project + "/locations/" + id.location + "/domainmappings/" + id.domain
}

func parseDomainMappingID(s string) (domainMappingID, error) {
	p := strings.Split(s, "/")
	if len(p) != 6 || p[0] != "projects" || p[2] != "locations" || p[4] != "domainmappings" || p[1] == "" || p[3] == "" || p[5] == "" {
		return domainMappingID{}, fmt.Errorf("%q is not projects/{project}/locations/{location}/domainmappings/{domain}", s)
	}
	return domainMappingID{p[1], p[3], p[5]}, nil
}

// regionRE is a Cloud Run region's name, such as us-central1.
var regionRE = regexp.MustCompile(`^[a-z][a-z0-9-]*[0-9]$`)

func (m *domainMappingModel) client(ctx context.Context, location string) (*gcp.APIService, error) {
	opts, err := m.config.RESTClientOptions()
	if err != nil {
		return nil, err
	}
	// Domain mappings are served only at the region's own host, so the
	// location becomes part of a host: only a region's name may (HFL-909
	// review; spec.location's CRD pattern, and status.externalRef's on
	// delete).
	if !regionRE.MatchString(location) {
		return nil, fmt.Errorf("location %q is not a region's name (%s)", location, regionRE)
	}
	opts = append(opts, option.WithEndpoint("https://"+location+"-run.googleapis.com/"))
	c, err := gcp.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("building run v1 client: %w", err)
	}
	return c, nil
}

func (m *domainMappingModel) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	u := op.GetUnstructured()
	obj := &krm.RunDomainMapping{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, obj); err != nil {
		return nil, fmt.Errorf("error converting to %T: %w", obj, err)
	}
	if ext := direct.ValueOf(obj.Status.ExternalRef); op.IsDeleting() && ext != "" {
		// Deleting a mapping that was made: its name is in status and
		// cannot change, so neither the project nor the route is resolved
		// (they may be gone already when everything is deleted at once).
		id, err := parseDomainMappingID(ext)
		if err != nil {
			return nil, err
		}
		c, err := m.client(ctx, id.location)
		if err != nil {
			return nil, err
		}
		return &domainMappingAdapter{client: c, id: id, desired: obj}, nil
	}
	project, err := refsv1beta1.ResolveProject(ctx, op.Reader, obj.GetNamespace(), obj.Spec.ProjectRef)
	if err != nil {
		return nil, err
	}
	id := domainMappingID{project: project.ProjectID, location: obj.Spec.Location, domain: obj.GetName()}
	if r := direct.ValueOf(obj.Spec.ResourceID); r != "" {
		id.domain = r
	}
	if ext := direct.ValueOf(obj.Status.ExternalRef); ext != "" && ext != id.String() {
		return nil, fmt.Errorf("cannot change RunDomainMapping identity (old=%q, new=%q)", ext, id.String())
	}
	route := direct.ValueOf(obj.Spec.RouteName)
	if r := obj.Spec.RouteRef; r != nil {
		if err := r.Normalize(ctx, op.Reader, obj.GetNamespace()); err != nil {
			return nil, err
		}
		// projects/{project}/locations/{location}/services/{name}
		p := strings.Split(r.External, "/")
		if len(p) != 6 || p[4] != "services" {
			return nil, fmt.Errorf("spec.routeRef: %q is not projects/{project}/locations/{location}/services/{name}", r.External)
		}
		if p[1] != id.project || p[3] != id.location {
			return nil, fmt.Errorf("spec.routeRef: service %s is not in the mapping's project %s and location %s", r.External, id.project, id.location)
		}
		route = p[5]
	}
	if route == "" {
		return nil, fmt.Errorf("spec.routeName or spec.routeRef is required")
	}
	c, err := m.client(ctx, id.location)
	if err != nil {
		return nil, err
	}
	return &domainMappingAdapter{client: c, id: id, route: route, desired: obj}, nil
}

func (m *domainMappingModel) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return nil, nil
}

type domainMappingAdapter struct {
	client  *gcp.APIService
	id      domainMappingID
	route   string
	desired *krm.RunDomainMapping
	actual  *gcp.DomainMapping
}

var _ directbase.Adapter = &domainMappingAdapter{}

// CloudLabels are the found mapping's labels, for the slot guard
// (pkg/slotguard), as RunService's are.
func (a *domainMappingAdapter) CloudLabels() map[string]string {
	if a.actual == nil || a.actual.Metadata == nil {
		return nil
	}
	return a.actual.Metadata.Labels
}

func (a *domainMappingAdapter) parent() string { return "namespaces/" + a.id.project }

func (a *domainMappingAdapter) name() string {
	return a.parent() + "/domainmappings/" + a.id.domain
}

func (a *domainMappingAdapter) Find(ctx context.Context) (bool, error) {
	got, err := a.client.Namespaces.Domainmappings.Get(a.name()).Context(ctx).Do()
	if err != nil {
		if direct.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("getting domain mapping %s: %w", a.id, err)
	}
	a.actual = got
	return true, nil
}

// body is the DomainMapping the spec asks for.
func (a *domainMappingAdapter) body() *gcp.DomainMapping {
	s := &a.desired.Spec
	dm := &gcp.DomainMapping{
		ApiVersion: "domains.cloudrun.com/v1",
		Kind:       "DomainMapping",
		Metadata: &gcp.ObjectMeta{
			Name:        a.id.domain,
			Namespace:   a.id.project,
			Labels:      s.Labels,
			Annotations: s.Annotations,
		},
		Spec: &gcp.DomainMappingSpec{
			RouteName:       a.route,
			CertificateMode: direct.ValueOf(s.CertificateMode),
			ForceOverride:   direct.ValueOf(s.ForceOverride),
		},
	}
	return dm
}

func (a *domainMappingAdapter) Create(ctx context.Context, op *directbase.CreateOperation) error {
	klog.FromContext(ctx).V(2).Info("creating", "domainMapping", a.id.String())
	created, err := a.client.Namespaces.Domainmappings.Create(a.parent(), a.body()).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("creating domain mapping %s: %w", a.id, err)
	}
	return op.UpdateStatus(ctx, a.status(created), nil)
}

// Update changes nothing: the API cannot change a mapping, and the CRD
// keeps the spec as it was made. It refuses a mapping whose route or
// certificate mode differs from the spec (one made out of band and
// acquired), and records the API's status. Labels and annotations are
// sent on create only and not compared: the API adds its own, and the
// slot guard's label (pkg/slotguard) cannot be added to a mapping it
// acquires.
func (a *domainMappingAdapter) Update(ctx context.Context, op *directbase.UpdateOperation) error {
	if diff := a.differs(); len(diff) > 0 {
		return fmt.Errorf("domain mapping %s differs from the spec in %s, and the API cannot change a mapping; delete it, or the object, and make it again", a.id, strings.Join(diff, ", "))
	}
	return op.UpdateStatus(ctx, a.status(a.actual), nil)
}

func (a *domainMappingAdapter) differs() []string {
	var out []string
	want := a.body().Spec
	got := a.actual.Spec
	if got == nil {
		got = &gcp.DomainMappingSpec{}
	}
	if got.RouteName != want.RouteName {
		out = append(out, "routeName")
	}
	if want.CertificateMode != "" && got.CertificateMode != want.CertificateMode {
		out = append(out, "certificateMode")
	}
	return out
}

func (a *domainMappingAdapter) status(dm *gcp.DomainMapping) *krm.RunDomainMappingStatus {
	ref := a.id.String()
	st := &krm.RunDomainMappingStatus{ExternalRef: &ref}
	if dm == nil || dm.Status == nil {
		return st
	}
	obs := &krm.RunDomainMappingObservedState{MappedRouteName: strPtr(dm.Status.MappedRouteName)}
	for _, r := range dm.Status.ResourceRecords {
		obs.ResourceRecords = append(obs.ResourceRecords, krm.RunDomainMappingResourceRecord{Name: strPtr(r.Name), Rrdata: strPtr(r.Rrdata), Type: strPtr(r.Type)})
	}
	for _, c := range dm.Status.Conditions {
		obs.Conditions = append(obs.Conditions, krm.RunDomainMappingCondition{Type: strPtr(c.Type), Status: strPtr(c.Status), Reason: strPtr(c.Reason), Message: strPtr(c.Message)})
	}
	st.ObservedState = obs
	return st
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (a *domainMappingAdapter) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, fmt.Errorf("RunDomainMapping does not support export")
}

func (a *domainMappingAdapter) Delete(ctx context.Context, op *directbase.DeleteOperation) (bool, error) {
	if _, err := a.client.Namespaces.Domainmappings.Delete(a.name()).Context(ctx).Do(); err != nil {
		if direct.IsNotFound(err) {
			return true, nil
		}
		return false, fmt.Errorf("deleting domain mapping %s: %w", a.id, err)
	}
	return true, nil
}
