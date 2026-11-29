// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

// upjetgaps.go writes docs/coverage/upjet-gaps.csv (HFL-909): the API
// resources Upjet has a resource for and nothing here serves, neither a
// Config Connector kind nor ours, ranked. The columns are ack-extensions'
// and aso-extensions' list's, less the Cloud Control ones only AWS has.
// A resource is a gap when the slice gives it no kind (its `ours` has no
// officialKinds and no oursKinds) and this repository's model maps no
// kind to it either, so a kind built here drops off the list on the next
// regeneration, before the factory refreshes the slice.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type upjetGap struct {
	service, resource, category, terraform, kind, tested, style, manual string
	elsewhere                                                           string // kinds serving the same Terraform resources through another API resource
	tier, refs, served, hand                                            int
	doubt                                                               bool
}

func upjetGaps(s *upjetSlice, m *model, prio *Priority) []upjetGap {
	served := map[string][]string{}
	for _, rows := range m.byHost {
		for _, rr := range rows {
			for _, mt := range append(append([]*Match{}, rr.off...), rr.ours...) {
				served[rr.r.ID()] = append(served[rr.r.ID()], mt.CRD.Kind)
			}
		}
	}
	// The kinds serving each Terraform resource through some API resource:
	// Upjet's join can put one Terraform resource on several API resources
	// (google_dataflow_job on projects.jobs and projects.locations.jobs),
	// of which a kind serves one.
	// The join slips too (google_storage_object_access_control on
	// StorageDefaultObjectAccessControl's resource), so a kind counts only
	// when the Terraform name ends with the kind's name less its service.
	kindSvc := map[string]string{}
	for _, c := range append(append([]*CRD{}, m.offCRDs...), m.oursCRDs...) {
		kindSvc[c.Kind] = c.Service
	}
	tfKinds := map[string][]string{}
	for i := range s.Entries {
		e := &s.Entries[i]
		tf := strings.ReplaceAll(strings.TrimPrefix(e.Facts.Terraform, "google_"), "_", "")
		for _, k := range append(append(append([]string{}, e.Ours.OfficialKinds...), e.Ours.OursKinds...), served[e.Ours.Resource]...) {
			if strings.HasSuffix(tf, strings.TrimPrefix(strings.ToLower(k), kindSvc[k])) {
				tfKinds[e.Facts.Terraform] = appendNew(tfKinds[e.Facts.Terraform], k)
			}
		}
	}
	byRes := map[string][]*upjetEntry{}
	var keys []string
	for i := range s.Entries {
		e := &s.Entries[i]
		k := e.Ours.Resource
		if len(e.Ours.OfficialKinds)+len(e.Ours.OursKinds)+len(served[k]) > 0 {
			continue
		}
		if byRes[k] == nil {
			keys = append(keys, k)
		}
		byRes[k] = append(byRes[k], e)
	}
	var gaps []upjetGap
	for _, k := range keys {
		es := byRes[k]
		// A Terraform resource a kind here serves is not part of the gap
		// when another of the row's is not: leave it out of the row, so it
		// neither names nor scores it (HFL-909 review). A row whose every
		// Terraform resource is served keeps them all, under
		// terraform_served_by.
		var open []*upjetEntry
		for _, e := range es {
			if len(tfKinds[e.Facts.Terraform]) == 0 {
				open = append(open, e)
			}
		}
		if len(open) > 0 {
			es = open
		}
		svc := es[0].Ours.Service
		g := upjetGap{service: svc, resource: k, tier: prio.TierOf(svc), category: prio.Category(svc, k), tested: "yes"}
		var tfs, kinds, elsewhere []string
		match, allElsewhere := false, true
		for _, e := range es {
			f := &e.Facts
			tfs = append(tfs, f.Terraform)
			if ks := tfKinds[f.Terraform]; len(ks) > 0 {
				for _, k := range ks {
					elsewhere = appendNew(elsewhere, k)
				}
			} else {
				allElsewhere = false
			}
			if f.Kind != "" {
				kinds = append(kinds, f.Group+"/"+f.Kind)
			}
			if !f.Tested {
				g.tested = "no"
			}
			if g.style == "" {
				g.style = f.ExternalName.Style
			}
			g.refs += len(f.References)
			for _, r := range f.References {
				if len(e.TargetsOurs[r.Target]) > 0 {
					g.served++
				}
			}
			for _, x := range f.Examples {
				if x.Origin == "hand" {
					g.hand++
					if g.manual == "" {
						g.manual = x.ManualIntervention
					}
				}
			}
			// A Terraform name that has neither the service's nor the
			// resource's name is likely a mapping slip: flagged, ranked after its tier.
			short := strings.TrimSuffix(svc, ".googleapis.com")
			// The resource's name less the scopes it lives under
			// (OrganizationLocationJobTrigger: jobtrigger).
			name := strings.ToLower(k[strings.LastIndex(k, "/")+1:])
			for _, sc := range []string{"organization", "folder", "project", "location"} {
				name = strings.TrimPrefix(name, sc)
			}
			tf := strings.ReplaceAll(strings.TrimPrefix(f.Terraform, "google_"), "_", "")
			match = match || strings.Contains(tf, short) || strings.Contains(tf, name) || strings.HasPrefix(f.Group, short+".")
		}
		g.terraform, g.kind = strings.Join(tfs, " "), strings.Join(kinds, " ")
		g.doubt = !match
		if allElsewhere {
			// Every Terraform resource of the row is served: not an Upjet gap.
			sort.Strings(elsewhere)
			g.elsewhere = strings.Join(elsewhere, " ")
		}
		gaps = append(gaps, g)
	}
	score := func(g upjetGap) int {
		s := (4 - g.tier) * 100
		if g.elsewhere != "" {
			s -= 1000
		}
		if g.doubt {
			s -= 90
		}
		if g.tested == "yes" {
			s += 20
		}
		if g.hand > 0 {
			s += 10
		}
		return s + g.served*2
	}
	sort.SliceStable(gaps, func(i, j int) bool {
		si, sj := score(gaps[i]), score(gaps[j])
		if si != sj {
			return si > sj
		}
		if gaps[i].resource != gaps[j].resource {
			return gaps[i].resource < gaps[j].resource
		}
		return gaps[i].terraform < gaps[j].terraform
	})
	return gaps
}

func upjetGapsCSV(gaps []upjetGap) []byte {
	rows := [][]string{{"rank", "service", "resource", "tier", "category", "terraform", "upjet_kind", "upjet_tested", "external_name", "references", "references_to_served", "hand_examples", "manual_intervention", "terraform_served_by", "check_mapping"}}
	for i, g := range gaps {
		rows = append(rows, []string{strconv.Itoa(i + 1), g.service, g.resource, strconv.Itoa(g.tier), g.category, g.terraform, g.kind, g.tested, g.style,
			strconv.Itoa(g.refs), strconv.Itoa(g.served), strconv.Itoa(g.hand), g.manual, g.elsewhere, fmt.Sprint(g.doubt)})
	}
	return csvBytes(rows)
}

func appendNew(l []string, s string) []string {
	for _, x := range l {
		if x == s {
			return l
		}
	}
	return append(l, s)
}

// upjetGapsMD is upjet.md's section on the list.
func upjetGapsMD(gaps []upjetGap) string {
	nElsewhere := 0
	for _, g := range gaps {
		if g.elsewhere != "" {
			nElsewhere++
		}
	}
	var b strings.Builder
	b.WriteString("\n## Gaps Upjet has a resource for (ranked)\n\n")
	fmt.Fprintf(&b, "API resources with an Upjet resource and no kind here, Config Connector's or ours: %d, of which %d are Upjet gaps: the other %d's Terraform resources are served here through another API resource (`terraform_served_by`; Upjet's join put the resource on a second path too, such as `projects.locations.jobs` beside `projects.jobs`), and they are ranked last. Ranked by tier, then Upjet's tested flag, a hand-written example, and references to kinds served here; a Terraform name that shares no word with the API resource is flagged (`check_mapping`) and ranked after its tier. All are in [`upjet-gaps.csv`](upjet-gaps.csv). A resource leaves the list when a kind here maps to it.\n\n", len(gaps), len(gaps)-nElsewhere, nElsewhere)
	b.WriteString("| Rank | Resource | Tier | Category | Terraform | Tested | References (to served) | Hand examples |\n| ---: | --- | ---: | --- | --- | --- | ---: | ---: |\n")
	for i, g := range gaps {
		tf := "`" + strings.ReplaceAll(g.terraform, " ", "`, `") + "`"
		if g.doubt {
			tf += " (**check the mapping**)"
		}
		if g.elsewhere != "" {
			tf += "; served by `" + strings.ReplaceAll(g.elsewhere, " ", "`, `") + "`"
		}
		fmt.Fprintf(&b, "| %d | `%s` | %d | %s | %s | %s | %d (%d) | %d |\n", i+1, g.resource, g.tier, g.category, tf, g.tested, g.refs, g.served, g.hand)
	}
	return b.String()
}
