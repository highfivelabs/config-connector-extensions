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

package reconcilepolicy_test

// krm.hfl.dev/reconcile-policy and krm.hfl.dev/deletion-policy end to end
// on the fake cloud (pkg/test/mockenv), or a real project with
// E2E_GCP_TARGET=real (task test-live). The case is a move between
// clusters: the destination adopts a secret the source made, first in
// observe (read only, drift in status, Ready only at zero diff), then
// manage; the source is fenced with pause and released with abandon.
// Every check on the cloud is a check of the requests the controllers
// sent: observe and pause send nothing but reads, and pause not even those.

import (
	"strings"
	"testing"
	"time"

	gcp "cloud.google.com/go/secretmanager/apiv1"
	pb "cloud.google.com/go/secretmanager/apiv1/secretmanagerpb"
	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct"
	"google.golang.org/api/option"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	smv1beta1 "github.com/highfivelabs/config-connector-extensions/apis/secretmanager/v1beta1"
	"github.com/highfivelabs/config-connector-extensions/pkg/reconcilepolicy"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

const (
	ns     = "policy"
	region = "us-central1"
)

func secretClient(t *testing.T, env *mockenv.Env) *gcp.Client {
	t.Helper()
	opts := append(env.GCPOptions(), option.WithEndpoint("secretmanager."+region+".rep.googleapis.com:443"))
	c, err := gcp.NewRESTClient(env.Ctx, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// makeSecret makes the secret in the cloud, as the source cluster did.
func makeSecret(t *testing.T, env *mockenv.Env, c *gcp.Client, name string, labels map[string]string) string {
	t.Helper()
	parent := "projects/" + mockenv.Project + "/locations/" + region
	// Config Connector's controllers add managed-by-cnrm to the labels
	// they write (label.ComputeLabels), so the source's secret has it.
	withManaged := map[string]string{"managed-by-cnrm": "true"}
	for k, v := range labels {
		withManaged[k] = v
	}
	got, err := c.CreateSecret(env.Ctx, &pb.CreateSecretRequest{Parent: parent, SecretId: name, Secret: &pb.Secret{Labels: withManaged}})
	if err != nil {
		t.Fatalf("creating secret %s: %v", name, err)
	}
	t.Cleanup(func() {
		if err := c.DeleteSecret(env.Ctx, &pb.DeleteSecretRequest{Name: got.GetName()}); err != nil && !direct.IsNotFound(err) {
			t.Errorf("deleting %s: %v", got.GetName(), err)
		}
	})
	return got.GetName()
}

func object(name string, labels map[string]string, annotations map[string]string) *smv1beta1.SecretManagerSecret {
	a := map[string]string{"cnrm.cloud.google.com/project-id": mockenv.Project}
	for k, v := range annotations {
		a[k] = v
	}
	return &smv1beta1.SecretManagerSecret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Annotations: a, Labels: labels},
		Spec:       smv1beta1.SecretManagerSecretSpec{Location: mockenv.Ptr(region)},
	}
}

func cloudLabels(extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range mockenv.Labels() {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// sent is the requests about the secret sent since mark, as "METHOD URL".
func sent(env *mockenv.Env, mark int, name string) []string {
	var out []string
	for _, r := range env.Requests()[mark:] {
		if strings.Contains(r, "/secrets/"+name) || strings.Contains(r, "secretId="+name) {
			out = append(out, r)
		}
	}
	return out
}

func writes(reqs []string) []string {
	var out []string
	for _, r := range reqs {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func readyCondition(t *testing.T, env *mockenv.Env, name string) (status, reason, message string) {
	t.Helper()
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(smv1beta1.SecretManagerSecretGVK)
	if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: ns, Name: name}, u); err != nil {
		t.Fatal(err)
	}
	conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, c := range conditions {
		cm, _ := c.(map[string]any)
		if cm["type"] == "Ready" {
			s, _ := cm["status"].(string)
			r, _ := cm["reason"].(string)
			m, _ := cm["message"].(string)
			return s, r, m
		}
	}
	return "", "", ""
}

// waitReason waits for Ready to have reason, for the object's generation.
func waitReason(t *testing.T, env *mockenv.Env, name, reason string) string {
	t.Helper()
	deadline := time.Now().Add(mockenv.Timeout())
	var last string
	for time.Now().Before(deadline) {
		msg := env.WaitNotReady(smv1beta1.SecretManagerSecretGVK, ns, name)
		_, r, m := readyCondition(t, env, name)
		if r == reason {
			return m
		}
		last = r + ": " + msg
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("%s: Ready never had reason %s; last %s", name, reason, last)
	return ""
}

func update(t *testing.T, env *mockenv.Env, name string, change func(*smv1beta1.SecretManagerSecret)) {
	t.Helper()
	o := &smv1beta1.SecretManagerSecret{}
	if err := env.Kube.Get(env.Ctx, types.NamespacedName{Namespace: ns, Name: name}, o); err != nil {
		t.Fatal(err)
	}
	change(o)
	if err := env.Kube.Update(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
}

// Observe reports drift naming the fields, is Ready at zero diff, and
// sends nothing but reads; switching to manage then writes at once.
func TestObserveReportsDriftAndSendsNothing(t *testing.T) {
	env := mockenv.New(t, ns)
	c := secretClient(t, env)
	name := mockenv.Name("observe")
	id := makeSecret(t, env, c, name, cloudLabels(map[string]string{"app": "payments"}))
	mark := len(env.Requests())

	// The spec says billing; the cloud says payments.
	o := object(name, cloudLabels(map[string]string{"app": "billing"}), map[string]string{reconcilepolicy.ReconcileAnnotation: reconcilepolicy.Observe})
	if err := env.Kube.Create(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	msg := waitReason(t, env, name, reconcilepolicy.ReasonDrifted)
	if !strings.Contains(msg, "labels") {
		t.Errorf("Drifted message %q does not name the labels", msg)
	}
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("observe sent writes: %v", w)
	}
	if len(sent(env, mark, name)) == 0 {
		t.Fatalf("observe never read the secret")
	}

	// The spec now says what the cloud has: zero diff, Ready.
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) { o.Labels["app"] = "payments" })
	u := env.WaitReady(smv1beta1.SecretManagerSecretGVK, ns, name)
	if ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef"); ref != "" && ref != id {
		t.Errorf("status.externalRef = %q, want %q", ref, id)
	}
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("observe sent writes: %v", w)
	}

	// Drift again, then manage: the annotation's change alone starts the
	// reconcile that writes (patch 0082), long before the periodic one.
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) { o.Labels["app"] = "billing" })
	waitReason(t, env, name, reconcilepolicy.ReasonDrifted)
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("observe sent writes: %v", w)
	}
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) {
		o.Annotations[reconcilepolicy.ReconcileAnnotation] = reconcilepolicy.Manage
	})
	env.WaitReady(smv1beta1.SecretManagerSecretGVK, ns, name)
	got, err := c.GetSecret(env.Ctx, &pb.GetSecretRequest{Name: id})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetLabels()["app"] != "billing" {
		t.Errorf("after manage, cloud label app = %q, want billing", got.GetLabels()["app"])
	}
}

// Observe never creates: a missing resource is Ready False NotFound.
func TestObserveNeverCreates(t *testing.T) {
	env := mockenv.New(t, ns)
	name := mockenv.Name("observe-missing")
	mark := len(env.Requests())
	o := object(name, mockenv.Labels(), map[string]string{reconcilepolicy.ReconcileAnnotation: reconcilepolicy.Observe})
	if err := env.Kube.Create(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	waitReason(t, env, name, reconcilepolicy.ReasonNotFound)
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("observe sent writes: %v", w)
	}
	// Deleting it sends nothing either.
	if err := env.Kube.Delete(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(o)
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("observe sent writes: %v", w)
	}
}

// Pause sends nothing at all, not even a read; its deletion waits unless
// the deletion policy abandons, and abandon releases it with nothing sent.
func TestPauseFencesAndAbandonReleases(t *testing.T) {
	env := mockenv.New(t, ns)
	c := secretClient(t, env)
	name := mockenv.Name("pause")
	id := makeSecret(t, env, c, name, cloudLabels(map[string]string{"app": "payments"}))
	mark := len(env.Requests())

	o := object(name, cloudLabels(map[string]string{"app": "billing"}), map[string]string{reconcilepolicy.ReconcileAnnotation: reconcilepolicy.Pause})
	if err := env.Kube.Create(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	waitReason(t, env, name, reconcilepolicy.ReasonPaused)
	if s := sent(env, mark, name); len(s) > 0 {
		t.Fatalf("pause sent requests: %v", s)
	}

	// Deleting a paused object without abandon waits, with its finalizer.
	if err := env.Kube.Delete(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	held := &smv1beta1.SecretManagerSecret{}
	if err := env.Kube.Get(env.Ctx, client.ObjectKeyFromObject(o), held); err != nil {
		t.Fatalf("a paused object without abandon was released: %v", err)
	}
	if s := sent(env, mark, name); len(s) > 0 {
		t.Fatalf("pause sent requests: %v", s)
	}

	// Abandon releases it, still sending nothing.
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) {
		o.Annotations[reconcilepolicy.DeletionAnnotation] = reconcilepolicy.Abandon
	})
	env.WaitGone(o)
	if s := sent(env, mark, name); len(s) > 0 {
		t.Fatalf("pause or abandon sent requests: %v", s)
	}
	if _, err := c.GetSecret(env.Ctx, &pb.GetSecretRequest{Name: id}); err != nil {
		t.Fatalf("the abandoned secret is gone: %v", err)
	}
}

// An unknown value is never guessed at: nothing is sent, the condition
// names the value, and deletion waits even with abandon.
func TestUnknownPolicyHolds(t *testing.T) {
	env := mockenv.New(t, ns)
	c := secretClient(t, env)
	name := mockenv.Name("unknown")
	makeSecret(t, env, c, name, cloudLabels(nil))
	mark := len(env.Requests())

	o := object(name, cloudLabels(nil), map[string]string{reconcilepolicy.ReconcileAnnotation: "watch"})
	if err := env.Kube.Create(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	msg := waitReason(t, env, name, reconcilepolicy.ReasonUnknownPolicy)
	if !strings.Contains(msg, `"watch"`) {
		t.Errorf("message %q does not name the value", msg)
	}
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) {
		o.Annotations[reconcilepolicy.DeletionAnnotation] = reconcilepolicy.Abandon
	})
	if err := env.Kube.Delete(env.Ctx, o); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	held := &smv1beta1.SecretManagerSecret{}
	if err := env.Kube.Get(env.Ctx, client.ObjectKeyFromObject(o), held); err != nil {
		t.Fatalf("an object with an unknown policy was released: %v", err)
	}
	if s := sent(env, mark, name); len(s) > 0 {
		t.Fatalf("unknown policy sent requests: %v", s)
	}
	// Naming a known value lets the deletion go on (abandon: nothing sent).
	update(t, env, name, func(o *smv1beta1.SecretManagerSecret) {
		o.Annotations[reconcilepolicy.ReconcileAnnotation] = reconcilepolicy.Observe
	})
	env.WaitGone(o)
	if w := writes(sent(env, mark, name)); len(w) > 0 {
		t.Fatalf("sent writes: %v", w)
	}
}
