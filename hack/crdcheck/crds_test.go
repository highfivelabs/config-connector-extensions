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

package crdcheck

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/validation"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/pruning"
	apiservervalidation "k8s.io/apiextensions-apiserver/pkg/apiserver/validation"
	"k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/validation/field"
	celconfig "k8s.io/apiserver/pkg/apis/cel"
	"sigs.k8s.io/yaml"
)

// TestCRDsAreValid: a Kubernetes API server would take every CRD. It runs
// the server's own validation, CEL rules and their cost included, without
// one: a CRD it refuses fails here in seconds, and not in every end-to-end
// test at once.
func TestCRDsAreValid(t *testing.T) {
	files, _ := filepath.Glob("../../config/crds/*.yaml")
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		v1 := &apiextensionsv1.CustomResourceDefinition{}
		if err := yaml.Unmarshal(b, v1); err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if v1.Kind != "CustomResourceDefinition" {
			continue // kustomization.yaml
		}
		n++
		t.Run(v1.Name, func(t *testing.T) {
			t.Parallel()
			apiextensionsv1.SetDefaults_CustomResourceDefinition(v1)
			apiextensionsv1.SetDefaults_CustomResourceDefinitionSpec(&v1.Spec)
			crd := &apiextensions.CustomResourceDefinition{}
			if err := apiextensionsv1.Convert_v1_CustomResourceDefinition_To_apiextensions_CustomResourceDefinition(v1, crd, nil); err != nil {
				t.Fatal(err)
			}
			// The server sets these when it stores the CRD.
			crd.Status.StoredVersions = nil
			for _, v := range crd.Spec.Versions {
				if v.Storage {
					crd.Status.StoredVersions = append(crd.Status.StoredVersions, v.Name)
				}
			}
			for _, err := range validation.ValidateCustomResourceDefinition(context.Background(), crd) {
				t.Error(err)
			}
		})
	}
	if n == 0 {
		t.Fatal("no CRDs found")
	}
}

// kindSchema checks one kind's objects as the API server does.
type kindSchema struct {
	structural *schema.Structural
	validator  apiservervalidation.SchemaValidator
	cel        *cel.Validator
}

// check returns what the server would say of obj, a create when old is nil,
// and the fields it would drop because the schema does not have them.
func (k *kindSchema) check(obj, old map[string]any) (field.ErrorList, []string) {
	unknown := pruning.PruneWithOptions(obj, k.structural, true, schema.UnknownFieldPathOptions{TrackUnknownFieldPaths: true})
	var errs field.ErrorList
	var oldObj any
	if old == nil {
		errs = apiservervalidation.ValidateCustomResource(nil, obj, k.validator)
	} else {
		oldObj = old
		errs = apiservervalidation.ValidateCustomResourceUpdate(nil, obj, old, k.validator)
	}
	if k.cel != nil {
		rules, _ := k.cel.Validate(context.Background(), nil, k.structural, obj, oldObj, celconfig.RuntimeCELCostBudget)
		errs = append(errs, rules...)
	}
	return errs, unknown
}

// kindSchemas reads config/crds, by "group/version, Kind".
func kindSchemas(t *testing.T) map[string]*kindSchema {
	t.Helper()
	files, _ := filepath.Glob("../../config/crds/*.yaml")
	out := map[string]*kindSchema{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		crd := &apiextensionsv1.CustomResourceDefinition{}
		if err := yaml.Unmarshal(b, crd); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, v := range crd.Spec.Versions {
			props := &apiextensions.JSONSchemaProps{}
			if err := apiextensionsv1.Convert_v1_JSONSchemaProps_To_apiextensions_JSONSchemaProps(v.Schema.OpenAPIV3Schema, props, nil); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			s, err := schema.NewStructural(props)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			val, _, err := apiservervalidation.NewSchemaValidator(props)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			out[crd.Spec.Group+"/"+v.Name+", "+crd.Spec.Names.Kind] = &kindSchema{
				structural: s, validator: val, cel: cel.NewValidator(s, true, celconfig.PerCallLimit),
			}
		}
	}
	return out
}

// updatableKinds are the generated kinds whose API can change a resource,
// read as text: this module does not import the main one.
func updatableKinds(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile("../../pkg/controller/zz_discokinds.go")
	if err != nil {
		t.Fatal(err)
	}
	kind := regexp.MustCompile(`\bGVK:\s+\w+\.(\w+)GVK,`)
	updatable := regexp.MustCompile(`\bUpdatable:\s+true`)
	out := map[string]bool{}
	last := ""
	for _, line := range strings.Split(string(b), "\n") {
		if m := kind.FindStringSubmatch(line); m != nil {
			last = m[1]
		}
		if updatable.MatchString(line) {
			out[last] = true
		}
	}
	if len(out) == 0 {
		t.Fatal("no updatable kinds found")
	}
	return out
}

// TestFixturesAreValid: the API server would take each kind's test objects:
// create.yaml as it is, and update.yaml as a change to it. An update that
// changes an immutable field, or a field the schema does not have, fails
// here in seconds and not in the kind's own test on an API server.
func TestFixturesAreValid(t *testing.T) {
	schemas := kindSchemas(t)
	updatable := updatableKinds(t)
	n := 0
	err := filepath.WalkDir("../../pkg/controller/direct", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != "create.yaml" || !strings.Contains(path, "/testdata/discokind/") {
			return err
		}
		n++
		dir := filepath.Dir(path)
		t.Run(dir[strings.Index(dir, "/testdata/discokind/")+len("/testdata/discokind/"):], func(t *testing.T) {
			create := fixture(t, path)
			kind, _ := create["kind"].(string)
			version, _ := create["apiVersion"].(string)
			s := schemas[version+", "+kind]
			if s == nil {
				t.Fatalf("no CRD for %s, %s", version, kind)
			}
			errs, unknown := s.check(create, nil)
			for _, err := range errs {
				t.Errorf("create.yaml: %v", err)
			}
			for _, f := range unknown {
				t.Errorf("create.yaml: the schema has no %s", f)
			}
			if _, err := os.Stat(filepath.Join(dir, "update.yaml")); err != nil {
				return
			}
			update := fixture(t, filepath.Join(dir, "update.yaml"))
			errs, unknown = s.check(update, create)
			for _, f := range unknown {
				t.Errorf("update.yaml: the schema has no %s", f)
			}
			if !updatable[kind] {
				// The kind's test expects the server to refuse the change.
				if len(errs) == 0 || !strings.Contains(errs.ToAggregate().Error(), "immutable") {
					t.Errorf("update.yaml: the API cannot change this kind, and nothing refuses the change: %v", errs)
				}
				return
			}
			for _, err := range errs {
				t.Errorf("update.yaml: %v", err)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no fixtures found")
	}
}

// fixture reads a test object with its variables filled in, near enough to
// kindtest's own values for a schema.
func fixture(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.NewReplacer(
		"${SHORT_ID}", "t0123456789a", "${PROJECT}", "mock-project", "${NAME}", "cce-test",
		"${ID}", "ccetest", "${RUN_ID}", "test", "${ORGANIZATION}", "123456789", "${KIND_NAME}", "cce-test",
	).Replace(string(b))
	j, err := yaml.YAMLToJSON([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	// The server's decoder: a whole number is an int64, not a float64.
	out := map[string]any{}
	if err := json.Unmarshal(j, &out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out
}
