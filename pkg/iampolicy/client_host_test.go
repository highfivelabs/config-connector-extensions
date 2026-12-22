// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package iampolicy

import "testing"

// A name must never choose the host the manager's credentials are sent to.
func TestURLRefusesCraftedNames(t *testing.T) {
	rt, ok := Lookup("SecretManagerSecret")
	if !ok {
		t.Fatal("no SecretManagerSecret row")
	}
	c := &Client{}
	for _, name := range []string{
		"projects/p/locations/example.com?/secrets/s",
		"projects/p/locations/example.com#/secrets/s",
		"projects/p/locations/a.example.com/secrets/s",
		"projects/p/locations/user@example.com/secrets/s",
		"projects/p/secrets/s?x=1",
	} {
		if u, err := c.url(rt, name, "getIamPolicy"); err == nil {
			t.Errorf("%q: got %q, want an error", name, u)
		}
	}
	if _, err := c.url(rt, "projects/p/locations/us-central1/secrets/s", "getIamPolicy"); err != nil {
		t.Errorf("a real name is refused: %v", err)
	}
}
