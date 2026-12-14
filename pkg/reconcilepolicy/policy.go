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

// Package reconcilepolicy is what the controller may do while an object
// exists (krm.hfl.dev/reconcile-policy) and what deleting it does
// (krm.hfl.dev/deletion-policy), for moving a resource between clusters
// with proof that nothing changed (HFL-1034).
//
// krm.hfl.dev/reconcile-policy:
//
//   - manage (or no annotation): as before.
//   - observe: the resource is read and compared with the spec by the
//     kind's own adapter, and nothing that writes is sent. Every Google
//     client the controllers build goes through Transport (HTTP) or
//     UnaryInterceptor (gRPC); during an observed reconcile they send
//     reads only and hold back anything else (ErrFenced). A write the
//     adapter tried means the spec differs from the live resource: Ready is
//     False with reason Drifted and a message naming the fields (the
//     adapter's diff when it reports one, else the write's update mask or
//     body). No write tried means zero diff: the adapter's own status,
//     Ready True. A resource that is not there is Ready False NotFound and
//     is never created. Deleting an observed object never deletes the
//     resource: without abandon the deletion waits (DeleteFailed).
//   - pause: a fence. Nothing is sent, not even a read: Ready False Paused.
//     Unlike Config Connector's actuation mode Paused, a paused object can
//     still be released: with abandon its finalizer goes, nothing sent;
//     without, its deletion waits.
//
// krm.hfl.dev/deletion-policy: abandon releases the object without a call,
// as cnrm.cloud.google.com/deletion-policy: abandon does (which is still
// honoured); delete is the default. The two annotations must not disagree.
//
// An unknown value is never guessed at: the object sends nothing, Ready is
// False with reason UnknownPolicy naming the value, and its deletion waits
// with the finalizer, abandon or not.
//
// krm.hfl.dev/adopt-id and krm.hfl.dev/adopt-state identify an existing
// resource and carry status that the API cannot reconstruct. Adoption
// fences writes until the destination can record the resource in status.
//
// Patch 0082 starts a reconcile when any of these annotations change.
// The policy wraps the Model and Adapter that directbase calls.
package reconcilepolicy

import (
	"context"
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/apis/k8s/v1alpha1"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/k8s"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/structuredreporting"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/highfivelabs/config-connector-extensions/pkg/deleting"
	"github.com/highfivelabs/config-connector-extensions/pkg/slotguard"
)

const (
	ReconcileAnnotation = "krm.hfl.dev/reconcile-policy"
	DeletionAnnotation  = "krm.hfl.dev/deletion-policy"

	Manage  = "manage"
	Observe = "observe"
	Pause   = "pause"

	Abandon = "abandon"
	Delete  = "delete"

	// Ready's reasons.
	ReasonDrifted       = "Drifted"
	ReasonNotFound      = "NotFound"
	ReasonPaused        = "Paused"
	ReasonUnknownPolicy = "UnknownPolicy"
)

// TriggerAnnotations start a reconcile when they change (patch 0082).
var TriggerAnnotations = []string{ReconcileAnnotation, DeletionAnnotation, AdoptIDAnnotation, AdoptStateAnnotation}

type policy struct {
	reconcile string // Manage, Observe or Pause
	deletion  string // Abandon, Delete or "" (not set)
	problem   string // set when a value is unknown: nothing is sent
}

func parse(ann map[string]string) policy {
	p := policy{reconcile: Manage}
	var problems []string
	if v, ok := ann[ReconcileAnnotation]; ok {
		switch v {
		case Manage, Observe, Pause:
			p.reconcile = v
		default:
			problems = append(problems, fmt.Sprintf("%s: %q is not manage, observe or pause", ReconcileAnnotation, v))
		}
	}
	if v, ok := ann[DeletionAnnotation]; ok {
		switch v {
		case Abandon, Delete:
			p.deletion = v
		default:
			problems = append(problems, fmt.Sprintf("%s: %q is not abandon or delete", DeletionAnnotation, v))
		}
	}
	if v, ok := ann[k8s.DeletionPolicyAnnotation]; ok && v == k8s.DeletionPolicyAbandon {
		if p.deletion == Delete {
			problems = append(problems, fmt.Sprintf("%s: delete and %s: abandon disagree", DeletionAnnotation, k8s.DeletionPolicyAnnotation))
		}
		if p.deletion == "" {
			p.deletion = Abandon
		}
	}
	if len(problems) > 0 {
		return policy{problem: strings.Join(problems, "; ")}
	}
	return p
}

// Wrap applies the policies to m's objects.
func Wrap(gvk schema.GroupVersionKind, m directbase.Model) (directbase.Model, error) {
	if _, ok := m.(directbase.SensitiveFieldModel); ok {
		return nil, fmt.Errorf("reconcile policy: %v's model watches Secrets (SensitiveFieldModel), which the wrapper does not pass on", gvk)
	}
	if _, ok := m.(directbase.IAMModel); ok {
		return nil, fmt.Errorf("reconcile policy: %v's model is an IAMModel, which the wrapper does not pass on", gvk)
	}
	return &model{inner: m, gvk: gvk}, nil
}

type model struct {
	inner directbase.Model
	gvk   schema.GroupVersionKind
}

func (m *model) AdapterForObject(ctx context.Context, op *directbase.AdapterForObjectOperation) (directbase.Adapter, error) {
	u := op.GetUnstructured()
	p := parse(u.GetAnnotations())
	deletingObj := !u.GetDeletionTimestamp().IsZero()
	switch {
	case p.problem != "":
		return &hold{reason: ReasonUnknownPolicy, msg: p.problem + "; nothing is sent and deletion waits until it names a known value", deleting: deletingObj, waitAlways: true}, nil
	case deletingObj && p.deletion == Abandon:
		// Released with no call; a read would only delay it.
		return deleting.Gone{}, nil
	case p.reconcile == Pause:
		return &hold{reason: ReasonPaused, msg: ReconcileAnnotation + " is pause: nothing is sent; deleting the object waits unless " + DeletionAnnotation + " is abandon", deleting: deletingObj}, nil
	}
	proposed := adoptionFor(m.gvk.GroupKind(), u)
	if proposed.problem != "" {
		return &hold{reason: ReasonUnknownPolicy, msg: proposed.problem, deleting: deletingObj, waitAlways: true}, nil
	}
	if proposed.status != nil && deletingObj {
		return &hold{reason: ReasonNotFound, msg: "adoption has not completed; set " + DeletionAnnotation + " to abandon to release the object", deleting: true}, nil
	}
	if p.reconcile == Observe || proposed.status != nil {
		if proposed.status != nil {
			op = proposed.operation(op)
		}
		fctx, _ := withFence(ctx, Observe)
		inner, err := m.inner.AdapterForObject(fctx, op)
		if err != nil {
			return nil, err
		}
		if proposed.status != nil {
			// Preserve labels set by the slot guard for the finalizer
			// update. The proposed status stays on the adapter's copy.
			u.SetLabels(op.GetUnstructured().GetLabels())
		}
		return &observe{inner: inner, kind: m.gvk.Kind, adopting: proposed.status != nil}, nil
	}
	inner, err := m.inner.AdapterForObject(ctx, op)
	if err != nil {
		return nil, err
	}
	ann := u.GetAnnotations()
	_, hasID := ann[AdoptIDAnnotation]
	_, hasState := ann[AdoptStateAnnotation]
	if !deletingObj && (hasID || hasState) {
		// An explicit adoption continues to require an existing resource.
		return &existingOnly{Adapter: inner, kind: m.gvk.Kind}, nil
	}
	return inner, nil
}

func (m *model) AdapterForURL(ctx context.Context, url string) (directbase.Adapter, error) {
	return m.inner.AdapterForURL(ctx, url)
}

// statusAsIs is the object's status, for UpdateStatus, which replaces it.
func statusAsIs(u *unstructured.Unstructured) *unstructured.Unstructured {
	status, _, _ := unstructured.NestedMap(u.Object, "status")
	if status == nil {
		status = map[string]any{}
	}
	return &unstructured.Unstructured{Object: runtime.DeepCopyJSON(status)}
}

func notReady(reason, msg string) *v1alpha1.Condition {
	return &v1alpha1.Condition{Type: v1alpha1.ReadyConditionType, Status: corev1.ConditionFalse, Reason: reason, Message: msg}
}

// hold is the adapter of a paused object, or of one with an unknown
// policy: it sends nothing at all.
type hold struct {
	reason, msg string
	deleting    bool
	// waitAlways keeps the finalizer even under abandon (an unknown value).
	waitAlways bool
}

func (h *hold) Find(ctx context.Context) (bool, error) {
	if h.deleting && h.waitAlways {
		return false, fmt.Errorf("%s: %s", h.reason, h.msg)
	}
	// "Found", so that directbase calls Update (status only) or, when
	// deleting without abandon, Delete (which waits). It never Creates.
	return true, nil
}

func (h *hold) Create(ctx context.Context, op *directbase.CreateOperation) error {
	return fmt.Errorf("%s: %s", h.reason, h.msg)
}

func (h *hold) Update(ctx context.Context, op *directbase.UpdateOperation) error {
	return op.UpdateStatus(ctx, statusAsIs(op.GetUnstructured()), notReady(h.reason, h.msg))
}

func (h *hold) Delete(ctx context.Context, op *directbase.DeleteOperation) (bool, error) {
	return false, fmt.Errorf("%s: %s", h.reason, h.msg)
}

func (h *hold) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	return nil, fmt.Errorf("%s: %s", h.reason, h.msg)
}

// observe is the adapter of an observed object: every call to the kind's
// adapter runs under an observe fence.
type observe struct {
	inner    directbase.Adapter
	kind     string
	adopting bool
}

func (o *observe) Find(ctx context.Context) (bool, error) {
	fctx, f := withFence(ctx, Observe)
	found, err := o.inner.Find(fctx)
	if held := f.blocked(); len(held) > 0 {
		return false, fmt.Errorf("observe: reading %s tried to write (%s %s); nothing was sent", o.kind, held[0].method, held[0].path)
	}
	return found, err
}

func (o *observe) Create(ctx context.Context, op *directbase.CreateOperation) error {
	if o.adopting {
		return missingAdoption(ctx, op, o.kind)
	}
	msg := fmt.Sprintf("%s is observe: the %s does not exist in the cloud and is not created", ReconcileAnnotation, o.kind)
	return op.UpdateStatus(ctx, statusAsIs(op.GetUnstructured()), notReady(ReasonNotFound, msg))
}

func (o *observe) Update(ctx context.Context, op *directbase.UpdateOperation) error {
	fctx, f := withFence(ctx, Observe)
	fctx = structuredreporting.ContextWithListener(fctx, &diffListener{f: f, next: listenerFrom(ctx)})
	err := o.inner.Update(fctx, op)
	held := f.blocked()
	if len(held) == 0 {
		// Nothing written was tried: zero diff. The adapter's own status
		// stands (directbase sets Ready True when the adapter did not).
		return err
	}
	fields := f.fields()
	what := "fields: " + strings.Join(fields, ", ")
	if len(fields) == 0 {
		what = "the resource"
	}
	var calls []string
	for _, c := range held {
		calls = append(calls, c.method+" "+c.path)
	}
	msg := fmt.Sprintf("spec differs from the live resource in %s; %s is observe, so nothing was sent (manage would send %s)",
		what, ReconcileAnnotation, strings.Join(calls, ", "))
	if o.adopting {
		if cloudSlot, thisSlot, differs := slotguard.CloudSlotDiff(o.inner); differs {
			msg = slotAdoptionDriftMessage(o.kind, cloudSlot, thisSlot, fields, calls)
		} else {
			msg = fmt.Sprintf("adoption of %s waits for zero drift in %s; no write was sent (would send %s)", o.kind, what, strings.Join(calls, ", "))
		}
	}
	return op.UpdateStatus(ctx, statusAsIs(op.GetUnstructured()), notReady(ReasonDrifted, msg))
}

func slotAdoptionDriftMessage(kind, cloudSlot, thisSlot string, fields, calls []string) string {
	actual := "unset"
	if cloudSlot != "" {
		actual = fmt.Sprintf("%q", cloudSlot)
	}
	var other []string
	for _, f := range fields {
		if f != "labels" {
			other = append(other, f)
		}
	}
	cause := fmt.Sprintf("adoption of %s cannot complete because cloud ownership label %s is %s, which differs from this slot %q",
		kind, slotguard.CloudLabel, actual, thisSlot)
	if len(other) > 0 {
		cause += fmt.Sprintf(" (and spec differs in fields: %s)", strings.Join(other, ", "))
	}
	return fmt.Sprintf("%s; no write was sent (would send %s)", cause, strings.Join(calls, ", "))
}

func (o *observe) Delete(ctx context.Context, op *directbase.DeleteOperation) (bool, error) {
	return false, fmt.Errorf("%s is observe: the %s is never deleted from here; set %s: abandon to release the object, or manage to delete the resource",
		ReconcileAnnotation, o.kind, DeletionAnnotation)
}

func (o *observe) Export(ctx context.Context) (*unstructured.Unstructured, error) {
	fctx, _ := withFence(ctx, Observe)
	return o.inner.Export(fctx)
}

// IsUnreadableButDeletable is false: an observed object never deletes.
func (o *observe) IsUnreadableButDeletable(error) bool { return false }

type existingOnly struct {
	directbase.Adapter
	kind string
}

func (a *existingOnly) Create(ctx context.Context, op *directbase.CreateOperation) error {
	return missingAdoption(ctx, op, a.kind)
}

func missingAdoption(ctx context.Context, op *directbase.CreateOperation, kind string) error {
	msg := fmt.Sprintf("cannot adopt %s: the resource does not exist in the cloud", kind)
	return op.UpdateStatus(ctx, statusAsIs(op.GetUnstructured()), notReady(ReasonNotFound, msg))
}

func listenerFrom(ctx context.Context) structuredreporting.Listener {
	l, _ := structuredreporting.GetListenerFromContext(ctx)
	return l
}

// diffListener keeps the fields the adapter's own diff reported, and
// passes every event on to the listener before it, if any.
type diffListener struct {
	f    *fence
	next structuredreporting.Listener
}

func (l *diffListener) OnError(ctx context.Context, err error, args ...any) {
	if l.next != nil {
		l.next.OnError(ctx, err, args...)
	}
}

func (l *diffListener) OnDiff(ctx context.Context, d *structuredreporting.Diff) {
	if d != nil && !d.IsNewObject {
		l.f.mu.Lock()
		l.f.diff = append(l.f.diff, d.FieldIDs()...)
		l.f.mu.Unlock()
	}
	if l.next != nil {
		l.next.OnDiff(ctx, d)
	}
}

func (l *diffListener) OnReconcileStart(ctx context.Context, u *unstructured.Unstructured, t k8s.ReconcilerType) {
	if l.next != nil {
		l.next.OnReconcileStart(ctx, u, t)
	}
}

func (l *diffListener) OnReconcileEnd(ctx context.Context, u *unstructured.Unstructured, result reconcile.Result, err error, t k8s.ReconcilerType) {
	if l.next != nil {
		l.next.OnReconcileEnd(ctx, u, result, err, t)
	}
}
