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

import "testing"

func init() {
	for kind, name := range computeSamples {
		samples[kind] = struct{ name, getURL string }{name, "https://compute.googleapis.com/compute/v1/" + name + "/getIamPolicy?optionsRequestedPolicyVersion=3"}
	}
}

// computeSamples is a resource name of each row in registry_compute.go.
var computeSamples = map[string]string{
	"ComputeBackendBucket":               "projects/p/global/backendBuckets/x",
	"ComputeRegionBackendBucket":         "projects/p/regions/us-east1/backendBuckets/x",
	"ComputeDisk":                        "projects/p/zones/us-east1-b/disks/x",
	"ComputeImage":                       "projects/p/global/images/x",
	"ComputeInstance":                    "projects/p/zones/us-east1-b/instances/x",
	"ComputeInstanceTemplate":            "projects/p/global/instanceTemplates/x",
	"ComputeInstantSnapshot":             "projects/p/zones/us-east1-b/instantSnapshots/x",
	"ComputeInterconnectAttachmentGroup": "projects/p/global/interconnectAttachmentGroups/x",
	"ComputeInterconnectGroup":           "projects/p/global/interconnectGroups/x",
	"ComputeNetworkAttachment":           "projects/p/regions/us-east1/networkAttachments/x",
	"ComputeNetworkFirewallPolicy":       "projects/p/global/firewallPolicies/x",
	"ComputeRegionNetworkFirewallPolicy": "projects/p/regions/us-east1/firewallPolicies/x",
	"ComputeNodeGroup":                   "projects/p/zones/us-east1-b/nodeGroups/x",
	"ComputeNodeTemplate":                "projects/p/regions/us-east1/nodeTemplates/x",
	"ComputeReservation":                 "projects/p/zones/us-east1-b/reservations/x",
	"ComputeResourcePolicy":              "projects/p/regions/us-east1/resourcePolicies/x",
	"ComputeServiceAttachment":           "projects/p/regions/us-east1/serviceAttachments/x",
	"ComputeSnapshot":                    "projects/p/global/snapshots/x",
	"ComputeSSLPolicy":                   "projects/p/global/sslPolicies/x",
	"ComputeStoragePool":                 "projects/p/zones/us-east1-b/storagePools/x",
	"ComputeSubnetwork":                  "projects/p/regions/us-east1/subnetworks/x",
	"ComputeFirewallPolicy":              "locations/global/firewallPolicies/123",
}

// An object's spec.location, spec.region or spec.zone picks the scope.
func TestComputeScopeFromObject(t *testing.T) {
	for _, c := range []struct {
		kind, location, want string
	}{
		{"ComputeDisk", "us-east1-b", "projects/p/zones/us-east1-b/disks/d"},
		{"ComputeDisk", "us-east1", "projects/p/regions/us-east1/disks/d"},
		{"ComputeInstance", "northamerica-northeast1-a", "projects/p/zones/northamerica-northeast1-a/instances/d"},
		{"ComputeInstanceTemplate", "", "projects/p/global/instanceTemplates/d"},
		{"ComputeInstanceTemplate", "us-east1", "projects/p/regions/us-east1/instanceTemplates/d"},
		{"ComputeImage", "us-east1", "projects/p/global/images/d"},
		{"ComputeInstance", "", ""},
		{"ComputeInstance", "us-east1", ""},
		{"ComputeSubnetwork", "", ""},
	} {
		rt, _ := Lookup(c.kind)
		got, err := rt.ResolveObject(ObjectParts{Project: "p", Location: c.location, ID: "d"})
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s in %q = %q, %v; want %q", c.kind, c.location, got, err, c.want)
		}
	}
}
