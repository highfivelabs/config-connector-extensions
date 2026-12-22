// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and

package iampolicy

import (
	"fmt"
	"regexp"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Rows written as a path template: {project}, {location}, {id} and {} (a
// parent's ID). A template whose only variables are the first three can be
// named by a Kubernetes object's name; one with a parent's ID takes an
// external name, or the object's status.externalRef.

// pathType is a row of the google.iam.v1 shape, built from a path template.
func pathType(kind, host, version string, post, inPolicyMember bool, template string, gvks []schema.GroupVersionKind) *ResourceType {
	pattern := regexp.QuoteMeta(template)
	pattern = strings.Replace(pattern, `\{location\}`, `(?P<location>[^/]+)`, 1)
	for _, v := range []string{`\{project\}`, `\{location\}`, `\{id\}`, `\{\}`} {
		pattern = strings.ReplaceAll(pattern, v, `[^/]+`)
	}
	t := &ResourceType{
		Kind: kind, NotInIAMPolicyMember: !inPolicyMember, GVKs: gvks,
		Host: host, Version: version, GetWithPost: post, Name: re(pattern),
	}
	if len(gvks) == 0 || strings.Contains(template, "{}") {
		return t
	}
	t.FromObject = func(o ObjectParts) (string, error) {
		for _, p := range []struct{ variable, value, what string }{
			{"{project}", o.Project, "project"},
			{"{location}", o.Location, "spec.location or spec.region"},
		} {
			if p.value == "" && strings.Contains(template, p.variable) {
				return "", fmt.Errorf("the %s has no %s; use resourceRef.external", kind, p.what)
			}
		}
		return strings.NewReplacer("{project}", o.Project, "{location}", o.Location, "{id}", o.ID).Replace(template), nil
	}
	return t
}
