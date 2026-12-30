// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package v1beta1

import "testing"

func TestParseSecretExternal(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		valid       bool
	}{
		{"projects/p/secrets/s", "projects/p/secrets/s", true},
		{"https://secretmanager.googleapis.com/projects/p/secrets/s", "projects/p/secrets/s", true},
		{"//secretmanager.googleapis.com/projects/p/locations/us-central1/secrets/s", "projects/p/locations/us-central1/secrets/s", true},
		{"projects//secrets/s", "", false},
		{"projects/p/secrets/", "", false},
		{"projects/p/locations//secrets/s", "", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := ParseSecretExternal(tc.input)
			if (err == nil) != tc.valid {
				t.Fatalf("ParseSecretExternal(%q): %v", tc.input, err)
			}
			if tc.valid && got.String() != tc.want {
				t.Errorf("got %q, want %q", got.String(), tc.want)
			}
		})
	}
}
