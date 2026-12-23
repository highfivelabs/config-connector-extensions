// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind

import "testing"

// TestNameWithout: only the named parent goes, and only as a parent.
func TestNameWithout(t *testing.T) {
	for _, c := range [][3]string{
		{"accounts/A/channelPartnerLinks/P/customers", "channelPartnerLinks", "accounts/A/customers"},
		{"accounts/A/channelPartnerLinks/P/customers/C", "channelPartnerLinks", "accounts/A/customers/C"},
		{"accounts/A/channelPartnerLinks/P/customers", "", "accounts/A/channelPartnerLinks/P/customers"},
		{"accounts/channelPartnerLinks/customers", "channelPartnerLinks", "accounts/channelPartnerLinks/customers"},
		{"accounts/A/customers", "customers", "accounts/A/customers"},
	} {
		if got := NameWithout(c[0], c[1]); got != c[2] {
			t.Errorf("NameWithout(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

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
