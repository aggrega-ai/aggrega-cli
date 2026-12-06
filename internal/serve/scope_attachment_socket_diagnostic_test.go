// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// A subsystem attachment written with an empty type carries, on each component
// the subsystem holds, the type of the attachment of the same name that
// component declares, and the sockets its dependency block wires are judged
// against that Feature. A finding about one is the Aggregate's to correct, at
// the socket the subsystem's block wrote, and not on any component's block.

// emptyTypedScopeAggregate is the connection-site Aggregate with the gateway
// in a subsystem whose peering attachment writes an empty type and wires relay,
// a socket feature.conn/peering does not declare. The gateway declares peering
// itself, so the subsystem attachment carries feature.conn/peering on it.
const emptyTypedScopeAggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: connection-site-app
  version: "1.0.0"
spec:
  subsystems:
    edge:
      features:
        peering:
          type: ""
          uses:
            relay:
              p1:
                target: model
      components:
        gateway:
          type: conn/gateway
          features:
            peering:
              type: feature.conn/peering
          uses:
            models:
              gpt:
                target: model
                features:
                  credential:
                    type: feature.conn/token
                    values:
                      key: gpt-key
    backend:
      components:
        model:
          type: conn/model
        sink:
          type: conn/sink
`

// scopeAttachmentValidation validates file of the connection-site workspace
// with its Aggregate replaced by emptyTypedScopeAggregate, and returns what the
// daemon publishes on that document.
func scopeAttachmentValidation(t *testing.T, file string) []Diagnostic {
	t.Helper()
	ws, release := connectionSiteWorkspace(t)
	if err := os.WriteFile(filepath.Join(ws, "aggregate.yaml"), []byte(emptyTypedScopeAggregate), 0o644); err != nil {
		t.Fatalf("write the Aggregate: %v", err)
	}
	path := filepath.Join(ws, file)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	srv := connectionSiteServer(t, ws)
	var in, out bytes.Buffer
	in.Write(framedRequestIn(t, srv, 1, "aggrega/validate", validateParams{
		File: path, Content: string(content), Release: release,
	}))
	resp := runOneRequest(t, srv, &in, &out)
	if resp.Error != nil {
		t.Fatalf("validate %s errored: %+v", file, resp.Error)
	}
	var result validateResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("unmarshal the result: %v (body: %s)", err, resp.Result)
	}
	return result.Diagnostics
}

// TestAFindingAboutAnEmptyTypedSubsystemAttachmentsSocketIsPublishedAtTheSubsystem
// proves the daemon publishes the finding about a socket an empty-typed
// subsystem attachment wires that the Feature it carries does not declare on
// the Aggregate, at the socket in the subsystem's block, and not on the Release.
func TestAFindingAboutAnEmptyTypedSubsystemAttachmentsSocketIsPublishedAtTheSubsystem(t *testing.T) {
	onAggregate := scopeAttachmentValidation(t, "aggregate.yaml")
	found := withCode(onAggregate, resolver.ErrUnknownUsesSocket())
	if len(found) != 1 {
		t.Fatalf("the Aggregate carries %d unknown-socket diagnostic(s), want one: %+v", len(found), onAggregate)
	}
	if want := lineOf(t, emptyTypedScopeAggregate, "            relay:"); found[0].Line != want {
		t.Errorf("the diagnostic sits on line %d of the Aggregate, want line %d, the subsystem block's relay socket: %+v",
			found[0].Line, want, found[0])
	}
	onRelease := scopeAttachmentValidation(t, "release.yaml")
	if stray := withCode(onRelease, resolver.ErrUnknownUsesSocket()); len(stray) != 0 {
		t.Errorf("the Release, which writes no dependency block for the attachment, carries %+v", stray)
	}
}
