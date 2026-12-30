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

// Replica helpers adapted from Config Connector pkg/controller/direct/bigquerydataset/utils.go.

package bigquery

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	bigqueryv2 "google.golang.org/api/bigquery/v2"
	"google.golang.org/api/googleapi"
)

func normalizeReplicaIDs(replicas []*bigqueryv2.Replica) {
	for _, r := range replicas {
		if r != nil && r.Id == "" && r.Location != "" {
			r.Id = strings.ToLower(r.Location)
		}
	}
}

// findPrimaryReplica returns the currently active primary replica from a dataset.
// It checks PRIMARY first, then ASSIGNED_PRIMARY (during an in-progress failover),
// then falls back to matching the dataset's top-level location case-insensitively.
func findPrimaryReplica(ds *bigqueryv2.Dataset) *bigqueryv2.Replica {
	if ds == nil {
		return nil
	}
	for _, r := range ds.Replicas {
		if r != nil && r.ReplicaState == "PRIMARY" {
			return r
		}
	}
	for _, r := range ds.Replicas {
		if r != nil && r.ReplicaState == "ASSIGNED_PRIMARY" {
			return r
		}
	}
	for _, r := range ds.Replicas {
		if r != nil && strings.EqualFold(r.Location, ds.Location) {
			return r
		}
	}
	return nil
}

// findPrimaryLocation returns the geographic location of the active primary replica,
// falling back to ds.Location for non-replicated datasets.
func findPrimaryLocation(ds *bigqueryv2.Dataset) string {
	if ds == nil {
		return ""
	}
	if primary := findPrimaryReplica(ds); primary != nil && primary.Location != "" {
		return primary.Location
	}
	return ds.Location
}

func hasReplicaAtLocation(replicas []*bigqueryv2.Replica, loc string) bool {
	if loc == "" {
		return false
	}
	for _, r := range replicas {
		if r != nil && strings.EqualFold(r.Location, loc) {
			return true
		}
	}
	return false
}

// findReplicaDefaultKMSKeyName returns the default KMS key configured in
// replicaOptions for the replica matching loc (case-insensitively), or "".
func findReplicaDefaultKMSKeyName(replicas []*bigqueryv2.Replica, loc string) string {
	if loc == "" {
		return ""
	}
	for _, r := range replicas {
		if r != nil && strings.EqualFold(r.Location, loc) && r.ReplicaOptions != nil {
			return r.ReplicaOptions.DefaultKmsKeyName
		}
	}
	return ""
}

func hasBackfillingReplica(replicas []*bigqueryv2.Replica) bool {
	for _, r := range replicas {
		if r != nil && r.ReplicaState == "BACKFILLING" {
			return true
		}
	}
	return false
}

func hasAnyFailoverReservationURI(replicas []*bigqueryv2.Replica) bool {
	for _, r := range replicas {
		if r != nil && r.FailoverReservationUri != "" {
			return true
		}
	}
	return false
}

func isBackfillInProgressError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code == http.StatusBadRequest &&
			strings.Contains(strings.ToLower(apiErr.Message), "has not finished backfill")
	}
	return false
}

func replicaIdentityKey(r *bigqueryv2.Replica) string {
	if r == nil {
		return ""
	}
	return r.Id + "|" + strings.ToLower(r.Location)
}

// replicasEqual compares desired and actual replica slices as sets keyed by
// (id, strings.ToLower(location)), ignoring output-only fields and write-only
// replicaOptions.defaultKmsKeyName.
func replicasEqual(desired, actual []*bigqueryv2.Replica) bool {
	if len(desired) != len(actual) {
		return false
	}
	counts := make(map[string]int, len(desired))
	for _, r := range desired {
		counts[replicaIdentityKey(r)]++
	}
	for _, r := range actual {
		k := replicaIdentityKey(r)
		if counts[k] == 0 {
			return false
		}
		counts[k]--
	}
	return true
}

func isDroppingReplica(desired, actual []*bigqueryv2.Replica) bool {
	desiredKeys := make(map[string]bool, len(desired))
	for _, r := range desired {
		desiredKeys[replicaIdentityKey(r)] = true
	}
	for _, r := range actual {
		if !desiredKeys[replicaIdentityKey(r)] {
			return true
		}
	}
	return false
}

// sortReplicasForRequest builds a clean, deterministically ordered slice of replicas
// for Insert/Patch requests, stripping all output-only fields.
func sortReplicasForRequest(replicas []*bigqueryv2.Replica, primaryLocation string) []*bigqueryv2.Replica {
	if len(replicas) == 0 {
		return nil
	}
	out := make([]*bigqueryv2.Replica, 0, len(replicas))
	for _, r := range replicas {
		if r == nil {
			continue
		}
		reqReplica := &bigqueryv2.Replica{
			Id:       r.Id,
			Location: r.Location,
		}
		if r.ReplicaOptions != nil && r.ReplicaOptions.DefaultKmsKeyName != "" {
			reqReplica.ReplicaOptions = &bigqueryv2.ReplicaOptions{
				DefaultKmsKeyName: r.ReplicaOptions.DefaultKmsKeyName,
			}
		}
		out = append(out, reqReplica)
	}
	sort.SliceStable(out, func(i, j int) bool {
		iPrimary := primaryLocation != "" && strings.EqualFold(out[i].Location, primaryLocation)
		jPrimary := primaryLocation != "" && strings.EqualFold(out[j].Location, primaryLocation)
		if iPrimary != jPrimary {
			return iPrimary
		}
		if out[i].Id != out[j].Id {
			return out[i].Id < out[j].Id
		}
		return strings.ToLower(out[i].Location) < strings.ToLower(out[j].Location)
	})
	return out
}

func validateReplicasCommon(replicas []*bigqueryv2.Replica) error {
	seenIDs := make(map[string]bool, len(replicas))
	seenLocs := make(map[string]bool, len(replicas))
	for _, r := range replicas {
		if r == nil {
			return fmt.Errorf("replica entry cannot be nil")
		}
		if r.Location == "" {
			return fmt.Errorf("replica location is required")
		}
		if r.Id == "" {
			return fmt.Errorf("replica id is required for location %q", r.Location)
		}
		if seenIDs[r.Id] {
			return fmt.Errorf("duplicate replica id %q", r.Id)
		}
		seenIDs[r.Id] = true

		lowerLoc := strings.ToLower(r.Location)
		if seenLocs[lowerLoc] {
			return fmt.Errorf("duplicate replica location %q", r.Location)
		}
		seenLocs[lowerLoc] = true
	}
	return nil
}

func validateReplicasForCreate(datasetLocation string, replicas []*bigqueryv2.Replica) error {
	if len(replicas) == 0 {
		return nil
	}
	if err := validateReplicasCommon(replicas); err != nil {
		return err
	}
	effectiveLoc := datasetLocation
	if effectiveLoc == "" {
		effectiveLoc = "US"
	}
	if !hasReplicaAtLocation(replicas, effectiveLoc) {
		return fmt.Errorf("spec.replicas must include the primary replica matching dataset location %q", effectiveLoc)
	}
	return nil
}

func validateReplicasForUpdate(desiredReplicas []*bigqueryv2.Replica, actual *bigqueryv2.Dataset) error {
	if len(desiredReplicas) == 0 {
		return nil
	}
	if err := validateReplicasCommon(desiredReplicas); err != nil {
		return err
	}
	livePrimary := findPrimaryReplica(actual)
	if livePrimary != nil {
		for _, r := range desiredReplicas {
			if strings.EqualFold(r.Location, livePrimary.Location) {
				if r.Id != livePrimary.Id {
					return fmt.Errorf("cannot change active primary replica id from %q to %q", livePrimary.Id, r.Id)
				}
				return nil
			}
		}
		return fmt.Errorf("cannot drop active primary replica %q in location %q", livePrimary.Id, livePrimary.Location)
	}
	effectiveLoc := actual.Location
	if effectiveLoc == "" {
		effectiveLoc = "US"
	}
	if !hasReplicaAtLocation(desiredReplicas, effectiveLoc) {
		return fmt.Errorf("spec.replicas must include the primary replica matching dataset location %q", effectiveLoc)
	}
	return nil
}

// permitsOutOfBandFailover preserves the live primary only when both the
// configured and live replica sets support the failover.
func permitsOutOfBandFailover(enabled bool, wantedLocation string, desired []*bigqueryv2.Replica, actual *bigqueryv2.Dataset) bool {
	return enabled && actual != nil && len(actual.Replicas) > 1 &&
		hasReplicaAtLocation(desired, findPrimaryLocation(actual)) && hasReplicaAtLocation(actual.Replicas, wantedLocation)
}
