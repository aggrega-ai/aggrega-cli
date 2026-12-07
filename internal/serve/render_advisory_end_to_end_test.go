// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// advisoryBearingLabel is the component label the fixture's Recipe promotes and
// its Component never declares. The fixture is advisory-bearing on purpose: the
// render raises an advisory that carries no condition code, and the test follows
// it to the consumer.
const advisoryBearingLabel = "example.test/never-declared"

// TestAnUncodedRenderAdvisoryReachesTheConsumer drives a real render, not a
// hand-built diagnostic, from the compiler's advisory about a promoted label the
// Component does not declare to the diagnostics a client is sent.
//
// The arrival half (a published advisory is stored and pushed) and the display
// half (the advisory's bytes) are proven separately elsewhere; this joins them.
// The advisory has a message and no condition code, so the test fails if the
// forwarding drops it or if the publication gives it a code.
//
// The workspace is the render-dial one with a Recipe that promotes a label its
// Component does not carry, so the render completes and warns.
func TestAnUncodedRenderAdvisoryReachesTheConsumer(t *testing.T) {
	t.Parallel()
	ws, releaseRel := renderDialWorkspace(t)
	writeFixtureFile(t, filepath.Join(ws, "catalog", "recipes", "server.yaml"), `apiVersion: aggrega.ai/v1beta1
kind: Recipe
metadata:
  name: demo-server-synthesized
  version: "1.0.0"
spec:
  capability: helm
  implements: demo/svc
  outputComponentLabels:
    - `+advisoryBearingLabel+`
  provides:
    host: "{{ .context.instance_id }}"
  workload: |
    apiVersion: aggrega.ai/v1beta1
    kind: Workload
    replicas: 1
    containers:
      main:
        image: demo-server:latest
`)

	var in, out bytes.Buffer
	srv := newPinIsolationServer(t, ws, &in, &out, 1)
	srv.buildOnInspect = true
	in.Write(framedRequest(1, "aggrega/irGraph", irGraphParams{Release: releaseRel}))
	srv.in = bufio.NewReader(&in)
	srv.out = &out
	body, err := readMessage(srv.in)
	if err != nil {
		t.Fatalf("readMessage: %v", err)
	}
	var req jsonRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	driveHandle(t, srv, &req, &out)

	pushed := out.String()
	if !strings.Contains(pushed, advisoryBearingLabel) {
		t.Fatalf("the render's advisory was not pushed to the client.\npushed:\n%s", pushed)
	}

	var found []Diagnostic
	for _, d := range srv.snapshotDiagnostics(filepath.Join(ws, "app-agg.yaml")) {
		if strings.Contains(d.Message, advisoryBearingLabel) {
			found = append(found, d)
		}
	}
	if len(found) != 1 {
		t.Fatalf("the consumer holds %d diagnostics naming the label; want 1", len(found))
	}
	if found[0].Code != "" || found[0].ShortCode != "" {
		t.Errorf("the advisory acquired a condition code (%q, %q); it is raised uncoded", found[0].Code, found[0].ShortCode)
	}
	if found[0].Severity != editorSeverityWarning {
		t.Errorf("severity = %q; an advisory is published at the warning tier", found[0].Severity)
	}
}
