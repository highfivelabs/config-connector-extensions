// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The v1 inventory wire format is owned by krm-ci. This adapter only extracts
// the coverage model; it does not classify gaps or decide whether CI passes.
type inventoryResource struct {
	Kind      string   `json:"kind"`
	Identity  string   `json:"resource"`
	Stability string   `json:"stability,omitempty"`
	Fields    []string `json:"fields"`
}
type inventory struct {
	Version   string              `json:"version"`
	Revision  string              `json:"revision"`
	Extractor string              `json:"extractor"`
	Resources []inventoryResource `json:"resources"`
}

func normalizedResources(m *model, upstream bool) []inventoryResource {
	var out []inventoryResource
	for _, rows := range m.byHost {
		for _, row := range rows {
			matches := row.ours
			if upstream {
				matches = row.off
			}
			for _, mm := range matches {
				r := inventoryResource{Kind: mm.CRD.Kind, Identity: row.r.ID(), Fields: []string{}}
				if upstream {
					r.Stability = "stable"
					if mm.CRD.Alpha {
						r.Stability = "alpha"
					}
				}
				for i := range mm.Covered {
					r.Fields = append(r.Fields, row.r.Attrs[i].Path)
				}
				sort.Strings(r.Fields)
				out = append(out, r)
			}
		}
	}
	if !upstream {
		for _, u := range m.oursUnmap {
			out = append(out, inventoryResource{Kind: u.crd.Kind, Fields: []string{}})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Identity < out[j].Identity
	})
	return out
}

func revision(dir string) (string, error) {
	b, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	return strings.TrimSpace(string(b)), err
}

func exportInventory(repo, kcc, disc, proto string) error {
	for _, dir := range []string{kcc, disc, proto} {
		if dir == "" {
			return fmt.Errorf("inventory requires explicit input directories")
		}
		if _, err := os.Stat(dir); err != nil {
			return err
		}
	}
	upRev, err := revision(kcc)
	if err != nil {
		return err
	}
	extRev, err := revision(repo)
	if err != nil {
		return err
	}
	m, _, err := buildModel(repo, kcc, disc, proto)
	if err != nil {
		return err
	}
	// The shared v1 validator requires mapped upstream identities. During audit
	// onboarding report omitted upstream kinds explicitly; enforcement must not
	// be enabled until those mappings have been resolved.
	for _, u := range m.offUnmap {
		fmt.Fprintf(os.Stderr, "unmapped upstream: %s: %s\n", u.crd.Kind, u.reason)
	}
	for _, item := range []struct {
		name, rev string
		upstream  bool
	}{{"upstream.json", upRev, true}, {"extension.json", extRev, false}} {
		resources := normalizedResources(m, item.upstream)
		if len(resources) == 0 {
			return fmt.Errorf("empty %s inventory", item.name)
		}
		b, err := json.MarshalIndent(inventory{"v1", item.rev, "cce-coverage/v1", resources}, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(repo, item.name), append(b, '\n'), 0644); err != nil {
			return err
		}
	}
	b, err := os.ReadFile(filepath.Join(repo, "hack/coverage/gaps.yaml"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(repo, "gaps.yaml"), b, 0644)
}
