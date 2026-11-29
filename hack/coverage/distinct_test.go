// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

// TestCountDistinct: a record reached three ways counts once; an embedded
// child collection never owns; siblings and values count per use.
func TestCountDistinct(t *testing.T) {
	a := func(path string, items []string, anchors ...identAnchor) Attr {
		return Attr{Path: path, Items: items, Anchors: anchors}
	}
	cl := identAnchor{"v1:Cluster", ""}
	np := identAnchor{"v1:NodePool", ""}
	nc := func(base string) identAnchor { return identAnchor{"v1:NodeConfig", base} }
	cluster := &APIResource{Service: "c", Name: "Cluster", Body: "v1:Cluster", Attrs: []Attr{
		a("nodeConfig.a", nil, cl, nc("nodeConfig")),
		a("nodeConfig.b", nil, cl, nc("nodeConfig")),
		a("nodeConfig.c", nil, cl, nc("nodeConfig")),
		a("nodeConfig.d", nil, cl, nc("nodeConfig")),
		a("nodePools[].name", []string{"v1:NodePool"}, cl, identAnchor{"v1:NodePool", "nodePools[]"}),
		a("nodePools[].config.a", []string{"v1:NodePool"}, cl, identAnchor{"v1:NodePool", "nodePools[]"}, nc("nodePools[].config")),
		// a Duration (2 leaves) used twice: a value
		a("t1.seconds", nil, cl, identAnchor{"v1:Duration", "t1"}),
		a("t1.nanos", nil, cl, identAnchor{"v1:Duration", "t1"}),
		a("t2.seconds", nil, cl, identAnchor{"v1:Duration", "t2"}),
		a("t2.nanos", nil, cl, identAnchor{"v1:Duration", "t2"}),
	}}
	sig := func(base string) identAnchor { return identAnchor{"v1:Sig", base} }
	pool := &APIResource{Service: "c", Name: "ClusterNodePool", Body: "v1:NodePool", Attrs: []Attr{
		a("name", nil, np),
		a("config.a", nil, np, nc("config")),
		// Sig (4 leaves) used for two fields of NodePool: siblings
		a("soft.w", nil, np, sig("soft")), a("soft.x", nil, np, sig("soft")), a("soft.y", nil, np, sig("soft")), a("soft.z", nil, np, sig("soft")),
		a("hard.w", nil, np, sig("hard")), a("hard.x", nil, np, sig("hard")), a("hard.y", nil, np, sig("hard")), a("hard.z", nil, np, sig("hard")),
	}}
	rc, rp := &resRow{r: cluster, offPath: map[int]string{1: "x"}, ourPath: map[int]string{}}, &resRow{r: pool, offPath: map[int]string{}, ourPath: map[int]string{}}
	m := &model{hosts: []string{"c"}, byHost: map[string][]*resRow{"c": {rc, rp}}}
	countDistinct(m)
	if got := cluster.Attrs[5].Ident; got != "v1:NodeConfig.a" {
		t.Errorf("nodePools[].config.a ident = %q", got)
	}
	if got := cluster.Attrs[6].Ident; got != "v1:Cluster.t1.seconds" {
		t.Errorf("value ident = %q", got)
	}
	if got := pool.Attrs[2].Ident; got != "v1:NodePool.soft.w" {
		t.Errorf("sibling ident = %q", got)
	}
	// Cluster: nodeConfig a-d (4) + t1, t2 (4) = 8; nodePools[] owns nothing.
	if n := len(rc.counted); n != 8 {
		t.Errorf("Cluster counts %d, want 8: %v", n, rc.counted)
	}
	if rc.counted[1] != "official" {
		t.Errorf("nodeConfig.b should be official")
	}
	if _, ok := rc.embedded[4]; !ok {
		t.Errorf("nodePools[].name should be embedded")
	}
	// ClusterNodePool: name + 8 sibling leaves = 9 (config.a counts under Cluster).
	if n := len(rp.counted); n != 9 {
		t.Errorf("ClusterNodePool counts %d, want 9: %v", n, rp.counted)
	}
}
