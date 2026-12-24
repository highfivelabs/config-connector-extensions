// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind

import "testing"

// TestSameCollection: an API may answer a create with the project's number
// for its ID, and with no other difference.
func TestSameCollection(t *testing.T) {
	const asked = "projects/my-project/apps/a/debugTokens"
	for answered, want := range map[string]bool{
		asked: true,
		"projects/123456789012/apps/a/debugTokens":  true,
		"projects/other-project/apps/a/debugTokens": false,
		"projects/123456789012/apps/b/debugTokens":  false,
		"projects/123456789012/debugTokens":         false,
		"folders/123456789012/apps/a/debugTokens":   false,
		"": false,
	} {
		if got := sameCollection(answered, asked); got != want {
			t.Errorf("sameCollection(%q) = %v, want %v", answered, got, want)
		}
	}
}
