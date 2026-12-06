// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/pipeline"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
	"github.com/aggrega-ai/aggrega-cli/pkg/yamlpos"
)

// These tests cover a connection an attachment drew when the attachment's own
// entry names no type: a Release entry for one component that configures the
// attachment of the same name the Aggregate declares, inheriting its type, and
// adds a dependency block to it. The connection is one a Feature drew, exactly
// as when the Aggregate's own entry carries the block, so the authoring helpers
// must answer for it as one.

// inheritedAttachmentAggregate is the connection-site Aggregate with the
// peering attachment declared on the gateway and carrying no dependency block
// of its own.
const inheritedAttachmentAggregate = `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: connection-site-app
  version: "1.0.0"
spec:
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
    model:
      type: conn/model
    sink:
      type: conn/sink
`

// inheritedAttachmentRelease configures the peering attachment on the gateway
// without naming its type, and draws the connection peer.p1 from its
// dependency block.
const inheritedAttachmentRelease = `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: connection-site-release
  environment: local
  version: "1.0.0"
spec:
  aggregate: ./aggregate.yaml
  manifest: ./manifest.yaml
  boundaries:
    cluster:
      directory: ./dist/cluster
      components:
        gateway:
          features:
            peering:
              uses:
                peer:
                  p1:
                    target: model
        model: {}
        sink: {}
`

// inheritedAttachmentWorkspace is the connection-site workspace with its two
// documents replaced by the inherited-type pair above.
func inheritedAttachmentWorkspace(t *testing.T) (ws, release string) {
	t.Helper()
	ws, release = connectionSiteWorkspace(t)
	for name, body := range map[string]string{
		"aggregate.yaml": inheritedAttachmentAggregate,
		release:          inheritedAttachmentRelease,
	} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return ws, release
}

// TestAConnectionAReleaseEntryDrawsIsAnsweredAsFeatureDrawn drives both
// connection helpers over a built graph whose connection peer.p1 is drawn by a
// Release entry that inherits its attachment's type: the candidacy answers that
// a Feature drew it, and the container request refuses it as Feature-drawn, in
// the Aggregate as in the Release.
func TestAConnectionAReleaseEntryDrawsIsAnsweredAsFeatureDrawn(t *testing.T) {
	ws, release := inheritedAttachmentWorkspace(t)
	peer := ConnectionCoordinate{Socket: "peer", Alias: "p1"}

	t.Run("candidacy", func(t *testing.T) {
		connection := peer
		got, body := decodeConnectionCandidacy(t, attachRequest(t, connectionSiteServer(t, ws), attachCandidatesParams{
			GraphNode: "gateway", Release: release, Connection: &connection,
		}))
		if got.NoSlotReason != NoSlotReasonFeatureCreatedConnection {
			t.Fatalf("noSlotReason = %q, want %q (%s)", got.NoSlotReason, NoSlotReasonFeatureCreatedConnection, body)
		}
	})
	for _, document := range []string{"aggregate", "release"} {
		t.Run("container in the "+document, func(t *testing.T) {
			connection := peer
			connection.Document = document
			resp := attachmentContainerRequest(t, connectionSiteServer(t, ws), attachmentContainerParams{
				GraphNode: "gateway", Release: release, Connection: &connection,
			})
			switch {
			case resp.Error == nil:
				t.Fatalf("a connection a Feature drew was given a container: %s", resp.Result)
			case resp.Error.Code != errEntityNotResolvable:
				t.Fatalf("refused with code %d, want %d: %s", resp.Error.Code, errEntityNotResolvable, resp.Error.Message)
			case !strings.Contains(resp.Error.Message, ConnectionRefusedFeatureCreated.Reason()):
				t.Fatalf("the refusal does not say a Feature drew the connection: want %q in %q",
					ConnectionRefusedFeatureCreated.Reason(), resp.Error.Message)
			}
		})
	}
}

// TestTheConnectionHelpersReadAttachmentOriginFromBothMarks holds the helpers
// to the one reading of attachment origin: an edge carrying the attachment's
// name is one an attachment drew, whether or not it carries a type. The graph is
// written by hand, because a build stamps every edge an attachment draws with
// the type that attachment carries once merged.
func TestTheConnectionHelpersReadAttachmentOriginFromBothMarks(t *testing.T) {
	componentDrawn := types.IREdge{
		Source: "gateway", Target: "model", Socket: "models", Alias: "gpt",
		SocketDeclaration: types.SocketDeclarationDeclared,
	}
	attachmentDrawn := types.IREdge{
		Source: "gateway", Target: "model", Socket: "models", Alias: "gpt",
		SocketDeclaration: types.SocketDeclarationAdHoc, OriginFeatureInstance: "peering",
	}
	graphOf := func(edges ...types.IREdge) *types.IRGraph {
		graph := &types.IRGraph{}
		graph.Spec.Nodes.Set("gateway", types.IRNode{Component: "conn/gateway", SourceFile: "aggregate.yaml"})
		graph.Spec.Edges = edges
		return graph
	}
	inAggregate := ConnectionCoordinate{Socket: "models", Alias: "gpt", Document: "aggregate"}

	t.Run("the container refuses the attachment's connection", func(t *testing.T) {
		_, refusal := ConnectionAttachmentContainer("/w", graphOf(attachmentDrawn), &types.Release{},
			"/w/release.yaml", "gateway", inAggregate)
		if refusal != ConnectionRefusedFeatureCreated {
			t.Fatalf("refusal = %q, want %q", refusal, ConnectionRefusedFeatureCreated)
		}
	})
	t.Run("the component's connection is answered for over the attachment's", func(t *testing.T) {
		_, edge, refusal := graphConnection(graphOf(attachmentDrawn, componentDrawn), "gateway",
			ConnectionCoordinate{Socket: "models", Alias: "gpt"})
		if refusal != ConnectionAnswered || edge.OriginFeatureInstance != "" {
			t.Fatalf("answered for %+v (%s), want the component's own connection", edge, refusal)
		}
	})
	t.Run("the Aggregate's connection entries leave the attachment's out", func(t *testing.T) {
		if entries := aggregateConnectionEntries(graphOf(attachmentDrawn), "aggregate.yaml"); len(entries) != 0 {
			t.Fatalf("entries = %+v, want none: an attachment's connection has no entry in the Aggregate", entries)
		}
	})
	// An edge carrying only the instance mark (a build stamps both, a hand-built
	// graph need not) is the attachment's all the same, at each serve site.
	instanceMarkOnly := types.IREdge{
		Source: "gateway", Target: "model", Socket: "peer", Alias: "p1",
		SocketDeclaration: types.SocketDeclarationDeclared, OriginFeatureInstance: "peering",
	}
	t.Run("the candidacy answers an instance-mark-only edge as Feature-drawn", func(t *testing.T) {
		ws, release := inheritedAttachmentWorkspace(t)
		srv := connectionSiteServer(t, ws)
		terms, envelope := srv.termsFor(release)
		if envelope != nil {
			t.Fatalf("the Release's terms: %+v", envelope)
		}
		got, refusal := attachCandidatesForConnectionIn(context.Background(), srv.workspaceRoot, srv.wsConfig,
			terms.lookup, terms.reach, nil, graphOf(instanceMarkOnly), "gateway",
			ConnectionCoordinate{Socket: "peer", Alias: "p1"})
		if refusal != ConnectionAnswered || got.NoSlotReason != NoSlotReasonFeatureCreatedConnection {
			t.Fatalf("refusal = %s, noSlotReason = %q, want %q", refusal, got.NoSlotReason,
				NoSlotReasonFeatureCreatedConnection)
		}
	})
	t.Run("the position lookup answers an instance-mark-only edge as Feature-created", func(t *testing.T) {
		// The Release's own entry for gateway/logs/p8, a connection an attachment drew.
		ws, release := positionReasonsWorkspace(t)
		content, err := os.ReadFile(filepath.Join(ws, release))
		if err != nil {
			t.Fatalf("read the Release: %v", err)
		}
		srv := connectionSiteServer(t, ws)
		preview, envelope := srv.previewRelease(context.Background(), release,
			pipeline.Options{IncludeTrace: false, SkipRender: true})
		if envelope != nil {
			t.Fatalf("the Release does not build: %+v", envelope)
		}
		logsEdge := instanceMarkOnly
		logsEdge.Socket, logsEdge.Alias = "logs", "p8"
		pos := positionOf(t, string(content), "p8: {}", "p8", 0)
		got, err := connectionAtPositionIn(srv.workspaceRoot, graphOf(logsEdge), preview.resolved.Release,
			preview.releasePath, release, pos, yamlpos.PositionEncodingUTF16, nil)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		if got.NoConnectionReason != NoConnectionReasonFeatureCreated {
			t.Fatalf("answer = %+v, want noConnectionReason %q", got, NoConnectionReasonFeatureCreated)
		}
	})
	t.Run("control: the component's connection alone is answered", func(t *testing.T) {
		_, refusal := ConnectionAttachmentContainer("/w", graphOf(componentDrawn), &types.Release{},
			"/w/release.yaml", "gateway", inAggregate)
		if refusal != ConnectionAnswered {
			t.Fatalf("the positive control was refused: %s", refusal.Reason())
		}
		if entries := aggregateConnectionEntries(graphOf(componentDrawn), "aggregate.yaml"); len(entries) != 1 {
			t.Fatalf("entries = %+v, want the component's one connection", entries)
		}
	})
}
