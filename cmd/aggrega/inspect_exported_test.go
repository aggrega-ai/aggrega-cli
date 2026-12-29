// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const inspectExportedComponent = `apiVersion: aggrega.ai/v1beta1
kind: Component
metadata:
  name: acme/suite
  version: 1.0.0
  labels:
    component.aggrega.ai/type: server
spec:
  exportedComponents:
    console: {}
    api:
      description: The API an application calls.
      provides: [port, host]
    worker:
      provides: []
  schema:
    provides:
      port: { type: string }
      host: { type: string }
`

func inspectText(t *testing.T, root, path string, catalogDirs []string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := dispatchInspect(context.Background(), resolveTempWorkspace(t, tempWorkspaceOptions{Root: root}),
		path, catalogDirs, testInspectOptions(&buf)); err != nil {
		t.Fatalf("dispatchInspect(%q): %v", path, err)
	}
	return buf.String()
}

const inspectExportedBlock = `Exported components:
  console
    provides: every key the Component declares (host, port)
  api: The API an application calls.
    provides: port, host
  worker
    provides: none
`

func TestInspectComponentExported(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "catalog", "component", "acme", "suite", "1.0.0", "component.yaml")
	writeFixture(t, path, inspectExportedComponent)
	for name, subject := range map[string]string{"by file": path, "by name": "acme/suite:1.0.0"} {
		t.Run(name, func(t *testing.T) {
			out := inspectText(t, root, subject, []string{filepath.Join(root, "catalog")})
			if !strings.Contains(out, inspectExportedBlock) {
				t.Errorf("output lacks\n%s\ngot\n%s", inspectExportedBlock, out)
			}
		})
	}
}

// A file that extends a base is inspected as written, so its keys are not all
// there to list.
func TestInspectComponentExportedAsAuthoredUnderExtends(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "child.yaml")
	writeFixture(t, path, strings.Replace(inspectExportedComponent, "spec:\n", "spec:\n  extends: acme/base:1.0.0\n", 1))
	out := inspectText(t, root, path, nil)
	if want := "  console\n    provides: every key the Component declares\n"; !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
}

func TestInspectExportedConnections(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	catalogDir, releasePath := exportWorkspace(t, root, "      uses:\n        databases:\n          main:\n            target: suite.api\n", "")
	writeFixture(t, filepath.Join(catalogDir, "component/acme/db/1.0.0/component.yaml"),
		strings.Replace(inspectExportedComponent, "acme/suite", "acme/db", 1))
	aggregatePath := filepath.Join(root, "aggregate.yaml")
	aggregate, err := os.ReadFile(aggregatePath)
	if err != nil {
		t.Fatalf("read the Aggregate: %v", err)
	}
	writeFixture(t, aggregatePath, strings.Replace(string(aggregate), "  components:\n",
		"  components:\n    suite:\n      type: acme/db:1.0.0\n", 1))
	releaseEntry, err := os.ReadFile(releasePath)
	if err != nil {
		t.Fatalf("read the Release: %v", err)
	}
	writeFixture(t, releasePath, strings.Replace(string(releaseEntry), "        billing-api: {}\n",
		"        billing-api: {}\n        suite: {}\n", 1))

	release := inspectText(t, root, releasePath, []string{catalogDir})
	if want := "main → suite.api\n"; !strings.Contains(release, want) {
		t.Errorf("the Release view lacks %q:\n%s", want, release)
	}
	authored := inspectText(t, root, aggregatePath, []string{catalogDir})
	for _, want := range []string{"main → suite.api\n", "  suite.api\n    ↑ billing-api\n"} {
		if !strings.Contains(authored, want) {
			t.Errorf("the Aggregate view lacks %q:\n%s", want, authored)
		}
	}
}

const inspectExportedLibrary = `apiVersion: aggrega.ai/v1beta1
kind: SchemaLibrary
metadata:
  name: AcmeEndpoints
  version: 1.0.0
spec:
  schemas:
    Endpoint:
      type: object
      properties:
        port: { type: string }
        host: { type: string }
`

// Keys a SchemaLibrary declares are named like any other.
func TestInspectComponentExportedKeysFromALibrary(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "catalog", "component", "acme", "suite", "1.0.0", "component.yaml")
	component, _, _ := strings.Cut(inspectExportedComponent, "    provides:\n      port:")
	writeFixture(t, path, component+"    provides:\n      $ref: \"AcmeEndpoints#/schemas/Endpoint\"\n")
	writeFixture(t, filepath.Join(root, "catalog", "schemalibrary", "acme-endpoints", "1.0.0", "library.yaml"),
		inspectExportedLibrary)
	for name, subject := range map[string]string{"by file": path, "by name": "acme/suite:1.0.0"} {
		t.Run(name, func(t *testing.T) {
			out := inspectText(t, root, subject, []string{filepath.Join(root, "catalog")})
			if want := "  console\n    provides: every key the Component declares (host, port)\n"; !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		})
	}
}
