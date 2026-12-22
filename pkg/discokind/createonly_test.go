// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package discokind

import (
	"reflect"
	"testing"
)

// A field the API cannot patch is never sent again.
func TestResendLeavesCreateOnlyFieldsOut(t *testing.T) {
	k := &Kind{InputOnly: []string{"cluster", "token.value"}, CreateOnly: []string{"cluster"}}
	body := map[string]any{"cluster": map[string]any{}, "token": map[string]any{"value": "v"}}
	if got, want := k.Resend(body), []string{"token"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Resend = %v, want %v", got, want)
	}
}
