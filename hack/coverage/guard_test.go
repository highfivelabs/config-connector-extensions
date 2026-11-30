// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestClassifyGap(t *testing.T) {
	gap := gapEvidence{kind: "RenamedExtension", resource: "example.googleapis.com/Widget", upstream: []string{"DifferentUpstreamKind"}, missing: []string{"newField"}}
	duplicate := gap
	duplicate.missing = nil
	resource := gap
	resource.upstream = nil
	alpha := duplicate
	alpha.alphaOnly = true
	unmapped := gap
	unmapped.resource = ""
	field := &GapDeclaration{Classification: "field-gap", Fields: []string{"newField"}}
	whole := &GapDeclaration{Classification: "whole-object-replacement", Fields: []string{"newField"}, Justification: "create-only field requires ownership"}
	for _, tt := range []struct {
		name string
		e    gapEvidence
		d    *GapDeclaration
		want string
		fail bool
	}{
		{"resource", resource, nil, "resource-gap", false},
		{"field", gap, field, "field-gap", false},
		{"renamed duplicate", duplicate, nil, "duplicate", true},
		{"whole", gap, whole, "whole-object-replacement", false},
		{"undeclared", gap, nil, "undeclared", true},
		{"unmapped", unmapped, nil, "unmapped", true},
		{"closed field", duplicate, field, "retirement-candidate", true},
		{"stability", alpha, &GapDeclaration{Classification: "stability-gap"}, "stability-gap", false},
		{"closed stability", duplicate, &GapDeclaration{Classification: "stability-gap"}, "retirement-candidate", true},
		{"retiring", duplicate, &GapDeclaration{Classification: "retiring", Migration: "Move to upstream after migration"}, "retiring", false},
		{"closed resource", duplicate, &GapDeclaration{Classification: "resource-gap"}, "retirement-candidate", true},
		{"unjustified replacement", gap, &GapDeclaration{Classification: "whole-object-replacement", Fields: []string{"newField"}}, "invalid", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := classifyGap(tt.e, tt.d)
			if got != tt.want || (err != nil) != tt.fail {
				t.Fatalf("got %s, %v; want %s, error=%v", got, err, tt.want, tt.fail)
			}
		})
	}
}

func TestAuditRejectsStaleDeclaration(t *testing.T) {
	var report strings.Builder
	err := auditGaps(&report, nil, []GapDeclaration{{Kind: "Removed", Resource: "example/Widget", Classification: "resource-gap"}})
	if err == nil || !strings.Contains(err.Error(), "stale declaration") {
		t.Fatalf("got %v", err)
	}
}
