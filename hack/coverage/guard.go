// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/csv"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GapDeclaration is keyed by extension kind and canonical API resource ID.
// Fields are canonical cloud attribute paths, not Kubernetes spec paths.
type GapDeclaration struct {
	Kind           string   `yaml:"kind"`
	Resource       string   `yaml:"resource"`
	Classification string   `yaml:"classification"`
	Fields         []string `yaml:"fields,omitempty"`
	Justification  string   `yaml:"justification,omitempty"`
	Migration      string   `yaml:"migration,omitempty"`
}

type gapEvidence struct {
	kind, resource string
	upstream       []string
	missing        []string
	alphaOnly      bool
}

func collectGaps(m *model) []gapEvidence {
	var out []gapEvidence
	for _, rows := range m.byHost {
		for _, row := range rows {
			for _, ext := range row.ours {
				e := gapEvidence{kind: ext.CRD.Kind, resource: row.r.ID(), alphaOnly: len(row.off) > 0}
				covered := map[int]bool{}
				for _, up := range row.off {
					e.upstream = append(e.upstream, up.CRD.Kind)
					e.alphaOnly = e.alphaOnly && up.CRD.Alpha
					for i := range up.Covered {
						covered[i] = true
					}
				}
				for i := range ext.Covered {
					if !covered[i] {
						e.missing = append(e.missing, row.r.Attrs[i].Path)
					}
				}
				sort.Strings(e.upstream)
				sort.Strings(e.missing)
				out = append(out, e)
			}
		}
	}
	for _, u := range m.oursUnmap {
		out = append(out, gapEvidence{kind: u.crd.Kind})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].kind != out[j].kind {
			return out[i].kind < out[j].kind
		}
		return out[i].resource < out[j].resource
	})
	return out
}

func classifyGap(e gapEvidence, d *GapDeclaration) (string, error) {
	fail := func(class, why string) (string, error) {
		return class, fmt.Errorf("%s (%s): %s", e.kind, e.resource, why)
	}
	if e.resource == "" {
		return fail("unmapped", "canonical resource mapping required")
	}
	if d == nil {
		if len(e.upstream) == 0 {
			return "resource-gap", nil
		}
		if len(e.missing) == 0 && !e.alphaOnly {
			return fail("duplicate", "upstream already covers mapped fields")
		}
		return fail("undeclared", "overlap requires a gap declaration")
	}
	switch d.Classification {
	case "resource-gap":
		if len(e.upstream) == 0 {
			return "resource-gap", nil
		}
	case "field-gap", "whole-object-replacement":
		if len(e.upstream) == 0 {
			return fail("invalid", "declared overlap has no upstream resource")
		}
		if d.Classification == "whole-object-replacement" && strings.TrimSpace(d.Justification) == "" {
			return fail("invalid", "ownership justification required")
		}
		if len(d.Fields) == 0 {
			return fail("invalid", "missing field declarations")
		}
		for _, f := range d.Fields {
			i := sort.SearchStrings(e.missing, f)
			if i == len(e.missing) || e.missing[i] != f {
				return fail("retirement-candidate", "declared field is no longer a verified gap: "+f)
			}
		}
		return d.Classification, nil
	case "stability-gap":
		if e.alphaOnly {
			return "stability-gap", nil
		}
	case "retiring":
		if len(e.upstream) > 0 && strings.TrimSpace(d.Migration) != "" {
			return "retiring", nil
		}
		return fail("invalid", "retirement requires upstream support and migration documentation")
	default:
		return fail("invalid", "unknown classification "+d.Classification)
	}
	return fail("retirement-candidate", "upstream has closed the declared gap; review migration")
}

// auditGaps reports every mapping, including failures, before returning an error.
func auditGaps(w io.Writer, evidence []gapEvidence, declarations []GapDeclaration) error {
	type key struct{ kind, resource string }
	ds := map[key]*GapDeclaration{}
	for i := range declarations {
		d := &declarations[i]
		k := key{d.Kind, d.Resource}
		if ds[k] != nil {
			return fmt.Errorf("duplicate declaration: %v", k)
		}
		ds[k] = d
	}
	c := csv.NewWriter(w)
	_ = c.Write([]string{"kind", "resource", "upstream", "classification", "missing_fields", "finding"})
	var failures []string
	for _, e := range evidence {
		k := key{e.kind, e.resource}
		class, err := classifyGap(e, ds[k])
		delete(ds, k)
		finding := ""
		if err != nil {
			finding = err.Error()
			failures = append(failures, finding)
		}
		_ = c.Write([]string{e.kind, e.resource, strings.Join(e.upstream, ";"), class, strings.Join(e.missing, ";"), finding})
	}
	for k := range ds {
		failures = append(failures, fmt.Sprintf("stale declaration: %s (%s)", k.kind, k.resource))
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return err
	}
	sort.Strings(failures)
	if len(failures) > 0 {
		return fmt.Errorf("upstream duplication guard: %d findings\n%s", len(failures), strings.Join(failures, "\n"))
	}
	return nil
}

func runGuard(repo, kcc, disc, proto, declarations string) error {
	for _, dir := range []string{kcc, disc, proto} {
		if dir == "" {
			return fmt.Errorf("guard requires explicit upstream, discovery and googleapis paths")
		}
		if _, err := os.Stat(dir); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(declarations)
	if err != nil {
		return err
	}
	var ds []GapDeclaration
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&ds); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(kcc, "config/crds/resources")); err != nil {
		return err
	}
	m, _, err := buildModel(repo, kcc, disc, proto)
	if err != nil {
		return err
	}
	if len(m.offCRDs) == 0 || len(m.oursCRDs) == 0 {
		return fmt.Errorf("guard requires nonempty CRD inventories")
	}
	return auditGaps(os.Stdout, collectGaps(m), ds)
}
