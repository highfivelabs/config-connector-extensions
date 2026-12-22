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

func TestCheckURL(t *testing.T) {
	const base = "https://compute.googleapis.com/compute/v1/"
	for _, ok := range []string{base + "x", "https://www.googleapis.com/compute/v1/x"} {
		if err := checkURL(ok, base); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{"https://example.com/x", "http://compute.googleapis.com:80/x", "https://u@a.googleapis.com/x", "https://googleapis.com.example.com/x"} {
		if checkURL(bad, base) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
