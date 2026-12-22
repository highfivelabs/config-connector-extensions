// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind

import "testing"

func TestCheckLocation(t *testing.T) {
	for _, ok := range []string{"global", "us", "us-central1", "europe-west4-a"} {
		if err := CheckLocation(ok); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{"", "a.example.com", "x?", "x#", "u@x", "x/y", "x:443"} {
		if CheckLocation(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
