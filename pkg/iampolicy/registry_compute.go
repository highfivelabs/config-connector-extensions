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

package iampolicy

// Compute Engine resources with an IAM policy (compute v1's getIamPolicy
// and setIamPolicy), beyond the backend services and machine images in
// registry_more.go. Written here from the compute v1 Discovery document.
// The rows IAMPolicyMember also takes are here for IAMBinding, which owns a
// role's whole member list. Checked for their names and URLs
// (registry_compute_test.go); not yet run against the real API.

import (
	"fmt"
	"regexp"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func init() { register(computeTypes()) }

// computeScope is where a Compute Engine collection lives.
type computeScope int

const (
	computeGlobal computeScope = 1 << iota
	computeRegional
	computeZonal
)

// computeType is a row for projects/{project}/{scope}/{collection}/{id}.
// An object's spec.location, spec.region or spec.zone picks the scope: none
// or "global" is global, a zone (us-central1-a) is zonal, else regional.
func computeType(kind, collection string, scope computeScope, inPolicyMember bool, gvks ...schema.GroupVersionKind) *ResourceType {
	var scopes []string
	if scope&computeGlobal != 0 {
		scopes = append(scopes, "global")
	}
	if scope&computeRegional != 0 {
		scopes = append(scopes, "regions/[^/]+")
	}
	if scope&computeZonal != 0 {
		scopes = append(scopes, "zones/[^/]+")
	}
	t := &ResourceType{
		Kind: kind, NotInIAMPolicyMember: !inPolicyMember, GVKs: gvks,
		Protocol: Compute, Host: "compute.googleapis.com", Version: "v1",
		Name: re(`projects/[^/]+/(?:` + strings.Join(scopes, "|") + `)/` + collection + `/[^/]+`),
	}
	if len(gvks) == 0 {
		return t
	}
	t.FromObject = func(o ObjectParts) (string, error) {
		where, need := "global", computeGlobal
		switch {
		case scope == computeGlobal:
		case o.Location == "" || o.Location == "global":
		case isZone(o.Location):
			where, need = "zones/"+o.Location, computeZonal
		default:
			where, need = "regions/"+o.Location, computeRegional
		}
		if o.Project == "" || scope&need == 0 {
			return "", fmt.Errorf("the object does not say where the %s is; use resourceRef.external", kind)
		}
		return "projects/" + o.Project + "/" + where + "/" + collection + "/" + o.ID, nil
	}
	return t
}

// isZone tells a zone (us-central1-a, us-central1-ai1a) from a region
// (us-central1).
func isZone(location string) bool { return zoneName.MatchString(location) }

var (
	zoneName           = regexp.MustCompile(`^[a-z]+-[a-z]+[0-9]+-[a-z0-9]+$`)
	firewallPolicyLink = regexp.MustCompile(`locations/global/firewallPolicies/[0-9]+$`)
	numericID          = regexp.MustCompile(`^[0-9]+$`)
)

// snapshotType takes a regional snapshot by external name only: an
// object is a global one, and its spec.zone is the source disk's.
func snapshotType(gvks ...schema.GroupVersionKind) *ResourceType {
	t := computeType("ComputeSnapshot", "snapshots", computeGlobal|computeRegional, true, gvks...)
	t.FromObject = func(o ObjectParts) (string, error) {
		if o.Project == "" {
			return "", fmt.Errorf("the object does not say where the ComputeSnapshot is; use resourceRef.external")
		}
		return "projects/" + o.Project + "/global/snapshots/" + o.ID, nil
	}
	return t
}

func computeTypes() []*ResourceType {
	kcc := func(kind string) schema.GroupVersionKind { return cnrm("compute", "v1beta1", kind) }
	alpha := func(kind string) schema.GroupVersionKind { return cnrm("compute", "v1alpha1", kind) }
	ours := func(version, kind string) schema.GroupVersionKind { return gvk("compute.gcp.hfl.dev", version, kind) }
	return []*ResourceType{
		computeType("ComputeBackendBucket", "backendBuckets", computeGlobal, true, kcc("ComputeBackendBucket")),
		computeType("ComputeRegionBackendBucket", "backendBuckets", computeRegional, false, ours("v1beta1", "ComputeRegionBackendBucket")),
		computeType("ComputeDisk", "disks", computeZonal|computeRegional, true, kcc("ComputeDisk")),
		computeType("ComputeImage", "images", computeGlobal, true, kcc("ComputeImage")),
		computeType("ComputeInstance", "instances", computeZonal, true, kcc("ComputeInstance")),
		computeType("ComputeInstanceTemplate", "instanceTemplates", computeGlobal, false, kcc("ComputeInstanceTemplate")),
		computeType("ComputeInstantSnapshot", "instantSnapshots", computeZonal|computeRegional, false, alpha("ComputeInstantSnapshot")),
		computeType("ComputeInterconnectAttachmentGroup", "interconnectAttachmentGroups", computeGlobal, false,
			ours("v1alpha1", "ComputeInterconnectAttachmentGroup"), alpha("ComputeInterconnectAttachmentGroup")),
		computeType("ComputeInterconnectGroup", "interconnectGroups", computeGlobal, false,
			ours("v1alpha1", "ComputeInterconnectGroup"), alpha("ComputeInterconnectGroup")),
		computeType("ComputeNetworkAttachment", "networkAttachments", computeRegional, false,
			ours("v1beta1", "ComputeNetworkAttachment"), alpha("ComputeNetworkAttachment")),
		computeType("ComputeNetworkFirewallPolicy", "firewallPolicies", computeGlobal, false, kcc("ComputeNetworkFirewallPolicy")),
		computeType("ComputeRegionNetworkFirewallPolicy", "firewallPolicies", computeRegional, false, ours("v1beta1", "ComputeRegionNetworkFirewallPolicy")),
		computeType("ComputeNodeGroup", "nodeGroups", computeZonal, false, kcc("ComputeNodeGroup")),
		computeType("ComputeNodeTemplate", "nodeTemplates", computeRegional, false, kcc("ComputeNodeTemplate")),
		computeType("ComputeReservation", "reservations", computeZonal, false, kcc("ComputeReservation")),
		computeType("ComputeResourcePolicy", "resourcePolicies", computeRegional, false, kcc("ComputeResourcePolicy")),
		computeType("ComputeServiceAttachment", "serviceAttachments", computeRegional, false,
			kcc("ComputeServiceAttachment"), ours("v1alpha1", "ComputeServiceAttachment")),
		snapshotType(kcc("ComputeSnapshot")),
		computeType("ComputeSSLPolicy", "sslPolicies", computeGlobal|computeRegional, false, kcc("ComputeSSLPolicy")),
		computeType("ComputeStoragePool", "storagePools", computeZonal, false, alpha("ComputeStoragePool")),
		computeType("ComputeSubnetwork", "subnetworks", computeRegional, true,
			kcc("ComputeSubnetwork"), ours("v1alpha1", "ComputeSubnetwork")),
		// A hierarchical firewall policy is an organization's or folder's.
		{
			Kind: "ComputeFirewallPolicy", NotInIAMPolicyMember: true,
			GVKs:     []schema.GroupVersionKind{kcc("ComputeFirewallPolicy")},
			Protocol: Compute, Host: "compute.googleapis.com", Version: "v1",
			Name: re(`locations/global/firewallPolicies/[^/]+`),
			// Google assigns the ID, so an object's name is never it.
			FromObject: func(o ObjectParts) (string, error) {
				selfLink, _ := o.Status["selfLink"].(string)
				if m := firewallPolicyLink.FindString(selfLink); m != "" {
					return m, nil
				}
				if numericID.MatchString(o.ID) {
					return "locations/global/firewallPolicies/" + o.ID, nil
				}
				return "", fmt.Errorf("the ComputeFirewallPolicy has no status.selfLink yet")
			},
		},
	}
}
