// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind_test

import (
	"net/http"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/highfivelabs/config-connector-extensions/pkg/discokind"
	"github.com/highfivelabs/config-connector-extensions/pkg/test/mockenv"
)

// TestBatchJobIsStoppedWhileItRuns: the operation a batch job's create
// answers ends only when the job does (Kind.CreateRuns; the fake's never
// does). The object records the job without waiting for that, and deleting
// the object cancels the job.
func TestBatchJobIsStoppedWhileItRuns(t *testing.T) {
	if mockenv.Live() {
		t.Skip("fake only")
	}
	const ns, name = "batchjob", "holds"
	env := mockenv.New(t, ns)
	k := discokind.ByKind("StorageBatchOperationsJob")
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(k.GVK)
	u.SetNamespace(ns)
	u.SetName(name)
	u.Object["spec"] = map[string]any{
		"projectRef": map[string]any{"external": mockenv.Project},
		"location":   "global",
		"bucketList": map[string]any{"buckets": []any{map[string]any{
			"bucketRef":  map[string]any{"external": "projects/" + mockenv.Project + "/buckets/audit"},
			"prefixList": map[string]any{"includedObjectPrefixes": []any{"audit/"}},
		}}},
		"putObjectHold": map[string]any{"temporaryHold": "SET", "eventBasedHold": "UNSET"},
	}
	if err := env.Kube.Create(env.Ctx, u); err != nil {
		t.Fatal(err)
	}
	got := env.WaitReady(k.GVK, ns, name)
	if ref, _, _ := unstructured.NestedString(got.Object, "status", "externalRef"); !strings.HasSuffix(ref, "/jobs/"+name) {
		t.Errorf("status.externalRef is %q while the job runs", ref)
	}
	if state, _, _ := unstructured.NestedString(got.Object, "status", "observedState", "state"); state != "RUNNING" {
		t.Errorf("status.observedState.state is %q, want RUNNING", state)
	}
	if err := env.Kube.Delete(env.Ctx, got); err != nil {
		t.Fatal(err)
	}
	env.WaitGone(got)
	var sent []string
	for _, r := range env.Requests() {
		method, url, _ := strings.Cut(r, " ")
		if _, rest, ok := strings.Cut(url, "/jobs"); ok && method != http.MethodGet {
			sent = append(sent, method+" "+rest)
		}
	}
	if got := strings.Join(sent, ", "); got != "POST ?jobId=holds, POST /holds:cancel, DELETE /holds?force=true" {
		t.Errorf("the writes for a job deleted while it runs: %q", got)
	}
}
