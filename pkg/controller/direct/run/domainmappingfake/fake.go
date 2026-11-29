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
// limitations under the License.

// Package domainmappingfake is the fake cloud for Cloud Run's v1 domain
// mappings (domains.cloudrun.com/v1 at <region>-run.googleapis.com), which
// mockgcp does not serve: an in-memory store in front of the next fake, as
// the Service Management fake is, serving create, get, list and delete of
// namespaces/{project}/domainmappings at a regional host.
//
// What it cannot show (docs/fake-cloud.md): that the domain is verified
// for the caller (the API refuses a mapping of a domain the caller has not
// verified), that the route names a service in the region, the DNS
// records the API really asks for (it always answers a CNAME to
// ghs.googlehosted.com), and the certificate's provisioning: its Ready
// condition stays Unknown, where the real one turns True once DNS is in
// place.
package domainmappingfake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	regionalHost = regexp.MustCompile(`^([a-z0-9-]+)-run\.googleapis\.com$`)
	collPath     = regexp.MustCompile(`^/apis/domains\.cloudrun\.com/v1/namespaces/([^/]+)/domainmappings(?:/([^/]+))?$`)
)

// Cloud is the fake. It answers domain mapping requests and passes every
// other request to Next.
type Cloud struct {
	Next http.RoundTripper

	mu       sync.Mutex
	mappings map[string]map[string]any // by region/namespace/name
}

// New is the fake in front of next.
func New(next http.RoundTripper) *Cloud {
	return &Cloud{Next: next, mappings: map[string]map[string]any{}}
}

func (c *Cloud) RoundTrip(req *http.Request) (*http.Response, error) {
	h := regionalHost.FindStringSubmatch(req.URL.Host)
	m := collPath.FindStringSubmatch(req.URL.Path)
	if h == nil || m == nil {
		return c.Next.RoundTrip(req)
	}
	region, ns, name := h[1], m[1], m[2]
	c.mu.Lock()
	defer c.mu.Unlock()
	key := region + "/" + ns + "/" + name
	switch {
	case name == "" && req.Method == http.MethodPost:
		return c.create(req, region, ns)
	case name == "" && req.Method == http.MethodGet:
		items := []any{}
		for k, v := range c.mappings {
			if strings.HasPrefix(k, region+"/"+ns+"/") {
				items = append(items, v)
			}
		}
		return jsonResponse(req, http.StatusOK, map[string]any{"apiVersion": "domains.cloudrun.com/v1", "kind": "DomainMappingList", "items": items})
	case req.Method == http.MethodGet:
		dm, ok := c.mappings[key]
		if !ok {
			return notFound(req, name)
		}
		return jsonResponse(req, http.StatusOK, dm)
	case req.Method == http.MethodDelete:
		if _, ok := c.mappings[key]; !ok {
			return notFound(req, name)
		}
		delete(c.mappings, key)
		return jsonResponse(req, http.StatusOK, map[string]any{"status": "Success", "details": map[string]any{"name": name, "kind": "domainmappings"}})
	}
	return errorResponse(req, http.StatusMethodNotAllowed, "UNIMPLEMENTED", req.Method+" is not served for domain mappings")
}

func (c *Cloud) create(req *http.Request, region, ns string) (*http.Response, error) {
	var body map[string]any
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &body); err != nil {
			return errorResponse(req, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
		}
	}
	if body["apiVersion"] != "domains.cloudrun.com/v1" || body["kind"] != "DomainMapping" {
		return errorResponse(req, http.StatusBadRequest, "INVALID_ARGUMENT", "apiVersion must be domains.cloudrun.com/v1 and kind DomainMapping")
	}
	meta, _ := body["metadata"].(map[string]any)
	spec, _ := body["spec"].(map[string]any)
	name, _ := meta["name"].(string)
	route, _ := spec["routeName"].(string)
	if name == "" || route == "" {
		return errorResponse(req, http.StatusBadRequest, "INVALID_ARGUMENT", "metadata.name and spec.routeName are required")
	}
	if got, _ := meta["namespace"].(string); got != "" && got != ns {
		return errorResponse(req, http.StatusBadRequest, "INVALID_ARGUMENT", fmt.Sprintf("metadata.namespace %q is not the request's namespace %q", got, ns))
	}
	key := region + "/" + ns + "/" + name
	if _, ok := c.mappings[key]; ok {
		return errorResponse(req, http.StatusConflict, "ALREADY_EXISTS", fmt.Sprintf("Resource '%s' already exists.", name))
	}
	meta["namespace"] = ns
	meta["uid"] = uuid.NewString()
	meta["generation"] = 1
	meta["resourceVersion"] = "1"
	meta["creationTimestamp"] = time.Now().UTC().Format(time.RFC3339)
	meta["selfLink"] = "/apis/domains.cloudrun.com/v1/namespaces/" + ns + "/domainmappings/" + name
	if _, ok := spec["certificateMode"]; !ok {
		spec["certificateMode"] = "AUTOMATIC"
	}
	sub := ""
	if parts := strings.Split(name, "."); len(parts) > 2 {
		sub = strings.Join(parts[:len(parts)-2], ".")
	}
	body["status"] = map[string]any{
		"observedGeneration": 1,
		"mappedRouteName":    route,
		"resourceRecords":    []any{map[string]any{"type": "CNAME", "rrdata": "ghs.googlehosted.com.", "name": sub}},
		"conditions": []any{
			map[string]any{"type": "Ready", "status": "Unknown", "reason": "CertificatePending", "message": "Waiting for certificate provisioning. You must configure your DNS records for certificate issuance to begin."},
			map[string]any{"type": "CertificateProvisioned", "status": "Unknown", "reason": "CertificatePending"},
			map[string]any{"type": "DomainRoutable", "status": "True"},
		},
	}
	c.mappings[key] = body
	return jsonResponse(req, http.StatusOK, body)
}

func jsonResponse(req *http.Request, code int, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: code,
		Status:     fmt.Sprintf("%d %s", code, http.StatusText(code)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(b)),
		Request:    req,
	}, nil
}

func notFound(req *http.Request, name string) (*http.Response, error) {
	return errorResponse(req, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Resource '%s' of kind 'DOMAIN_MAPPING' does not exist.", name))
}

func errorResponse(req *http.Request, code int, status, msg string) (*http.Response, error) {
	return jsonResponse(req, code, map[string]any{"error": map[string]any{"code": code, "status": status, "message": msg}})
}
