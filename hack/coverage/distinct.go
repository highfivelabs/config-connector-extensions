// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"sort"
	"strings"
)

// Distinct counting (HFL-918). attributes.csv has one row per path, so a
// message type used in several places (GKE's NodeConfig is
// Cluster.nodeConfig, Cluster.nodePools[].config and NodePool.config) is in
// it once per place. The headline figures count each field once per
// service instead: by its identity (Attr.Ident), the schema that declares
// it and the field.
//
//   - A small schema, one with at most valueLeaves leaves wherever it is used
//     (Duration, Date, Money, a reference to another resource), is a value,
//     not a record: its fields count at each place it is used, under the
//     schema that uses it (BackendService's timeouts are different fields,
//     although each is a Duration).
//   - A schema its parent uses for more than one field is not one field
//     reached twice but two settings (a Disk's four *EncryptionKey fields,
//     a ServicePerimeter's spec and status, Dataproc's master and worker
//     configs): those uses count under the parent and the field, like a
//     value. The same schema under different parents still
//     counts once.
//   - An identity is covered when any of its paths in the service is: official
//     when an official kind covers one of them, else ours beyond official
//     when one of ours does, else uncovered.
//   - It is counted under one resource, its owner: the resource where it sits
//     at the fewest path segments, then the first by resource ID, then the
//     first in walk order.
//   - A path inside an embedded child collection, an array or map whose items
//     are the body of another resource of the service (Cluster.nodePools[]
//     is NodePool, the body of ClusterNodePool), never owns an identity: the
//     field counts under the child resource, not also the parent.
//
// The per-path counts are kept beside the distinct ones.

// distinctOwner is the counted occurrence of one identity.
type distinctOwner struct {
	rr       *resRow
	idx      int
	segs     int
	embedded bool
	off, our bool // covered by an official kind, by ours, at any path
}

// embeddedChild is the resource whose body is the first item schema on the
// path that belongs to another resource of the service, or "".
func embeddedChild(a Attr, self *APIResource, bodies map[string][]string) string {
	for _, it := range a.Items {
		for _, id := range bodies[it] {
			if id != self.ID() {
				return id
			}
		}
	}
	return ""
}

// valueLeaves: a schema with at most this many leaves is a value (above).
const valueLeaves = 3

// resolveIdents sets Attr.Ident on every attribute of the service's
// resources: the innermost schema on its path that anchors. A schema does not
// anchor where it is a value, or where its parent schema uses it for more
// than one field (siblings).
func resolveIdents(rows []*resRow) {
	type occ struct{ ref, base string }
	type use struct{ parent, ref string }
	leaves := map[string]int{}
	fields := map[use]map[string]bool{}
	for _, rr := range rows {
		n := map[occ]int{}
		for _, a := range rr.r.Attrs {
			for j, an := range a.Anchors {
				if len(a.Path) > len(an.base) {
					n[occ{an.ref, an.base}]++
				}
				if j > 0 {
					u := use{a.Anchors[j-1].ref, an.ref}
					if fields[u] == nil {
						fields[u] = map[string]bool{}
					}
					fields[u][strings.TrimPrefix(an.base[len(a.Anchors[j-1].base):], ".")] = true
				}
			}
		}
		for o, c := range n {
			if c > leaves[o.ref] {
				leaves[o.ref] = c
			}
		}
	}
	for _, rr := range rows {
		for i := range rr.r.Attrs {
			a := &rr.r.Attrs[i]
			var keep []identAnchor
			for j, an := range a.Anchors {
				if j == 0 || leaves[an.ref] > valueLeaves && len(fields[use{a.Anchors[j-1].ref, an.ref}]) < 2 {
					keep = append(keep, an)
				}
			}
			a.Ident = identOf(keep, a.Path)
		}
	}
}

func segments(p string) int { return strings.Count(p, ".") + 1 }

// countDistinct fills rr.counted, rr.distinctCov and rr.embedded for every
// resource of every service.
func countDistinct(m *model) {
	for _, h := range m.hosts {
		rows := append([]*resRow{}, m.byHost[h]...)
		sort.Slice(rows, func(i, j int) bool { return rows[i].r.ID() < rows[j].r.ID() })
		bodies := map[string][]string{}
		for _, rr := range rows {
			if rr.r.Body != "" {
				bodies[rr.r.Body] = append(bodies[rr.r.Body], rr.r.ID())
			}
		}
		resolveIdents(rows)
		owners := map[string]*distinctOwner{}
		var order []string
		for _, rr := range rows {
			rr.counted = map[int]string{}
			rr.embedded = map[int]string{}
			for i, a := range rr.r.Attrs {
				child := embeddedChild(a, rr.r, bodies)
				if child != "" {
					rr.embedded[i] = child
				}
				id := a.Ident
				if id == "" {
					id = rr.r.ID() + "#" + a.Path
				}
				_, o := rr.offPath[i]
				_, u := rr.ourPath[i]
				cand := &distinctOwner{rr: rr, idx: i, segs: segments(a.Path), embedded: child != ""}
				cur := owners[id]
				if cur == nil {
					cand.off, cand.our = o, u
					owners[id] = cand
					order = append(order, id)
					continue
				}
				cur.off = cur.off || o
				cur.our = cur.our || u
				if better(cand, cur) {
					cur.rr, cur.idx, cur.segs, cur.embedded = cand.rr, cand.idx, cand.segs, cand.embedded
				}
			}
		}
		for _, id := range order {
			ow := owners[id]
			by := "none"
			switch {
			case ow.off:
				by = "official"
			case ow.our:
				by = "ours"
			}
			ow.rr.counted[ow.idx] = by
		}
	}
}

// better says whether a should own an identity instead of b: not inside an
// embedded child collection, then fewer segments (rows arrive by resource
// ID, then path order, so the first seen wins a tie).
func better(a, b *distinctOwner) bool {
	if a.embedded != b.embedded {
		return !a.embedded
	}
	return a.segs < b.segs
}
