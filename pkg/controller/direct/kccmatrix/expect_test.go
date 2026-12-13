// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package kccmatrix

import (
	"fmt"
	"testing"
)

const (
	applied     = "applied"
	refused     = "refused at admission"
	silent      = "SILENT FALSE SUCCESS"
	failed      = "refused by controller or cloud (flapped through True)"
	leftBehind  = "new resource created, old one left behind"
	terraform   = "terraform"
	direct      = "direct"
	dclProvider = "dcl"
)

// expected is what the matrix measured against the fake cloud at the pin in
// UPSTREAM.md, keyed by kind, controller and field, in the order the cases
// run. It is a point-in-time measurement, run by hand: no task or CI job
// runs it, so it does not guard a pin move. A run that disagrees means
// docs/kcc-mutation-matrix.md needs another look.
var expected = map[string][]string{
	"ComputeNetwork/" + terraform:  {applied, refused, refused, refused},
	"ComputeNetwork/" + direct:     {applied, refused, refused, refused},
	"ComputeSubnetwork/terraform":  {applied, failed, failed, refused, refused, refused},
	"ComputeFirewall/" + terraform: {applied, refused, applied, refused},
	"ComputeFirewall/" + direct:    {applied, refused, applied, refused},
	"ComputeRouterNAT/terraform":   {applied, refused, refused, refused},
	"ComputeRouterNAT/direct":      {applied, refused, refused, refused},
	"StorageBucket/terraform":      {applied, silent, refused},
	"IAMServiceAccount/terraform":  {applied, refused, refused},
	"SQLInstance/direct":           {applied, silent, applied, applied, leftBehind},
	"ContainerCluster/terraform":   {applied, refused, refused, refused, refused},
	"LoggingLogBucket/dcl":         {applied, refused, refused},
	"PrivateCACAPool/dcl":          {applied, refused, refused},
}

// check compares the verdicts with expected. A kind may run alone
// (KCC_MATRIX_ONLY), so kinds that did not run are not checked unless all.
func check(t *testing.T, results []result, all bool) {
	t.Helper()
	got := map[string][]string{}
	for _, r := range results {
		key := r.Kind + "/" + r.Controller
		got[key] = append(got[key], r.Verdict)
	}
	for key, verdicts := range got {
		if fmt.Sprint(expected[key]) != fmt.Sprint(verdicts) {
			t.Errorf("%s: verdicts %q, expected %q", key, verdicts, expected[key])
		}
	}
	if !all {
		return
	}
	for key := range expected {
		if _, ok := got[key]; !ok {
			t.Errorf("%s: did not run", key)
		}
	}
}
