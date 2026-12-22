// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind

import "testing"

func TestSameServiceAccount(t *testing.T) {
	const got = "projects/p/serviceAccounts/a@p.iam.gserviceaccount.com"
	for _, want := range []string{got, "a@p.iam.gserviceaccount.com", "projects/-/serviceAccounts/a@p.iam.gserviceaccount.com"} {
		if !Subset(want, got) {
			t.Errorf("%q differs from %q", want, got)
		}
	}
	for _, want := range []string{"b@p.iam.gserviceaccount.com", "projects/other/serviceAccounts/a@p.iam.gserviceaccount.com"} {
		if Subset(want, got) {
			t.Errorf("%q matches %q", want, got)
		}
	}
}
