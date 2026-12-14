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

package reconcilepolicy

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/GoogleCloudPlatform/k8s-config-connector/pkg/controller/direct/directbase"
)

const (
	AdoptIDAnnotation    = "krm.hfl.dev/adopt-id"
	AdoptStateAnnotation = "krm.hfl.dev/adopt-state"
)

// adoption is a proposed previous status. The adapters already check a
// status.externalRef against their spec and resolve its parent normally.
// Give them a private copy so an unsuccessful adoption cannot publish the
// proposed status or make the destination look like it owns the resource.
type adoption struct {
	status  map[string]any
	problem string
}

func adoptionFor(gk schema.GroupKind, u *unstructured.Unstructured) adoption {
	ann := u.GetAnnotations()
	ref, hasID := ann[AdoptIDAnnotation]
	raw, hasState := ann[AdoptStateAnnotation]
	if (!hasID && !hasState) || hasRecordedIdentity(gk, u) {
		return adoption{}
	}

	badID := func(msg string) adoption {
		return adoption{problem: AdoptIDAnnotation + " " + msg}
	}
	badState := func(msg string) adoption {
		return adoption{problem: AdoptStateAnnotation + " " + msg}
	}
	status := map[string]any{}
	switch gk {
	case schema.GroupKind{Group: "compute.gcp.hfl.dev", Kind: "ComputeOrganizationSecurityPolicy"},
		schema.GroupKind{Group: "sqladmin.gcp.hfl.dev", Kind: "SQLAdminBackup"},
		schema.GroupKind{Group: "secretmanager.gcp.hfl.dev", Kind: "SecretManagerSecretVersion"},
		schema.GroupKind{Group: "chronicle.gcp.hfl.dev", Kind: "ChronicleRule"},
		schema.GroupKind{Group: "datacatalog.gcp.hfl.dev", Kind: "DataCatalogTag"},
		schema.GroupKind{Group: "aiplatform.gcp.hfl.dev", Kind: "AIPlatformReasoningEngine"},
		schema.GroupKind{Group: "firestore.gcp.hfl.dev", Kind: "FirestoreBackupSchedule"}:
		if hasState {
			return badState("is not supported on this kind")
		}
		if ref == "" || strings.TrimSpace(ref) != ref {
			return badID("must contain the source status.externalRef")
		}

	case schema.GroupKind{Group: "sql.gcp.hfl.dev", Kind: "SQLUser"}:
		if hasID {
			return badID("is not supported on this kind")
		}
		var state struct {
			ExternalRef          string   `json:"externalRef"`
			Generation           int64    `json:"generation"`
			ObservedGeneration   int64    `json:"observedGeneration"`
			Host                 string   `json:"host"`
			AppliedDatabaseRoles []string `json:"appliedDatabaseRoles"`
		}
		if !decodeAdoptionState(raw, &state) || state.ExternalRef == "" {
			return badState("must contain the source externalRef, generation and observedGeneration, and appliedDatabaseRoles when present")
		}
		if state.Generation <= 0 || state.ObservedGeneration != state.Generation {
			return badState("requires matching source generation and observedGeneration")
		}
		host, _, _ := unstructured.NestedString(u.Object, "spec", "host")
		if host != state.Host {
			return badState("host must match spec.host")
		}
		ref = state.ExternalRef
		if err := unstructured.SetNestedStringSlice(status, state.AppliedDatabaseRoles, "appliedDatabaseRoles"); err != nil {
			return adoption{problem: err.Error()}
		}
		// The attestation applies to the spec copied at destination
		// creation. A later password edit must be detected as drift
		// while acquisition is still observing.
		status["observedGeneration"] = int64(1)

	case schema.GroupKind{Group: "servicemanagement.gcp.hfl.dev", Kind: "EndpointsService"}:
		if hasID {
			return badID("is not supported on this kind")
		}
		var state struct {
			ExternalRef  string `json:"externalRef"`
			ConfigDigest string `json:"configDigest"`
			ConfigID     string `json:"configID"`
		}
		valid := decodeAdoptionState(raw, &state)
		digest, err := hex.DecodeString(state.ConfigDigest)
		if !valid || state.ExternalRef == "" || len(digest) != 32 || err != nil || state.ConfigID == "" {
			return badState("must contain the source externalRef, configDigest and active configID")
		}
		ref = state.ExternalRef
		status["configDigest"] = state.ConfigDigest
		status["observedState"] = map[string]any{"configID": state.ConfigID}

	case schema.GroupKind{Group: "resourcemanager.gcp.hfl.dev", Kind: "ProjectDefaultServiceAccounts"}:
		if hasID {
			return badID("is not supported on this kind")
		}
		var state struct {
			ExternalRef string `json:"externalRef"`
		}
		if !decodeAdoptionState(raw, &state) || state.ExternalRef == "" {
			return badState("must contain only the source externalRef. Transfer the restore list through the status subresource")
		}
		// Restoring an account uses the controller's IAM permissions. Only
		// an actor authorized to write the status subresource can seed the
		// IDs, including accounts that no longer appear in API reads.
		accounts, found, err := unstructured.NestedStringMap(u.Object, "status", "serviceAccounts")
		if err != nil || !found {
			return badState("requires status.serviceAccounts transferred through the status subresource")
		}
		for id, email := range accounts {
			if id == "" || strings.Trim(id, "0123456789") != "" || email == "" {
				return badState("requires status.serviceAccounts to map numeric account IDs to email addresses")
			}
		}
		ref = state.ExternalRef
		if err := unstructured.SetNestedStringMap(status, accounts, "serviceAccounts"); err != nil {
			return adoption{problem: err.Error()}
		}
	default:
		return adoption{problem: fmt.Sprintf("relocation annotations are not supported on %s", gk.Kind)}
	}
	status["externalRef"] = ref
	return adoption{status: status}
}

func hasRecordedIdentity(gk schema.GroupKind, u *unstructured.Unstructured) bool {
	ref, _, _ := unstructured.NestedString(u.Object, "status", "externalRef")
	if ref != "" {
		return true
	}
	// Older objects may already own a resource without its canonical ref.
	switch gk {
	case schema.GroupKind{Group: "compute.gcp.hfl.dev", Kind: "ComputeOrganizationSecurityPolicy"}:
		ref, _, _ = unstructured.NestedString(u.Object, "status", "policyId")
	case schema.GroupKind{Group: "firestore.gcp.hfl.dev", Kind: "FirestoreBackupSchedule"}:
		ref, _, _ = unstructured.NestedString(u.Object, "status", "observedState", "name")
	}
	return ref != ""
}

func decodeAdoptionState(raw string, state any) bool {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(state); err != nil {
		return false
	}
	var extra json.RawMessage
	return decoder.Decode(&extra) == io.EOF
}

func (a adoption) operation(op *directbase.AdapterForObjectOperation) *directbase.AdapterForObjectOperation {
	copy := *op
	copy.Object = op.GetUnstructured().DeepCopy()
	copy.Object.Object["status"] = a.status
	return &copy
}
