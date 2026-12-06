// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package topology

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// The four routes an attachment can draw a connection by: a component's own
// attachment, a subsystem-wide attachment, a Release attachment on one boundary
// component, and a Release attachment on a whole boundary. Each fixture is
// written twice by its route function, once naming the attachment's Feature and
// once with the type left empty, and the two must be judged alike: a connection
// an attachment draws is never one the component authored, whatever the
// attachment's type field holds.
//
// In every fixture the required socket is wired by the attachment alone, so the
// required-socket rule is the observable: it reports the socket exactly when the
// connection set the composition produced does not count the attachment's edge
// as the component's own.

// attachedLinkType is the Feature the typed twin of each fixture names.
const attachedLinkType = "app/link:1.0.0"

// componentOwnAttachment writes the attachment on the consuming component's own
// block.
func componentOwnAttachment(featureType string) (agg, rel string) {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: demo
spec:
  components:
    api:
      type: app/svc:1.0.0
      features:
        link:
          type: "` + featureType + `"
          uses:
            databases:
              main:
                target: db
    db:
      type: app/db:1.0.0
`, ""
}

// subsystemWideAttachment writes the attachment on the subsystem holding the
// consuming component, so it draws its connection from every component there.
// The target sits in a sibling subsystem, so the only component the attachment
// reaches is the one declaring the requirement.
func subsystemWideAttachment(featureType string) (agg, rel string) {
	return `apiVersion: aggrega.ai/v1beta1
kind: Aggregate
metadata:
  name: demo
spec:
  subsystems:
    data:
      features:
        link:
          type: "` + featureType + `"
          uses:
            databases:
              main:
                target: db
      components:
        worker:
          type: app/svc:1.0.0
    store:
      components:
        db:
          type: app/db:1.0.0
`, ""
}

// releaseComponentAttachment writes the attachment in the Release, on the
// boundary entry of the consuming component.
func releaseComponentAttachment(featureType string) (agg, rel string) {
	return requiredSocketUnbound, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: demo-prod
spec:
  boundaries:
    prod:
      directory: ./out
      components:
        api:
          features:
            link:
              type: "` + featureType + `"
              uses:
                databases:
                  main:
                    target: db
        db: {}
`
}

// releaseBoundaryAttachment writes the attachment in the Release, on a boundary
// holding the consuming component alone; the target is placed in a sibling
// boundary.
func releaseBoundaryAttachment(featureType string) (agg, rel string) {
	return requiredSocketUnbound, `apiVersion: aggrega.ai/v1beta1
kind: Release
metadata:
  name: demo-prod
spec:
  boundaries:
    prod:
      directory: ./out
      boundaries:
        front:
          directory: ./out/front
          features:
            link:
              type: "` + featureType + `"
              uses:
                databases:
                  main:
                    target: db
          components:
            api: {}
        data:
          directory: ./out/data
          components:
            db: {}
`
}

// componentBindsItsOwnSocket adds the connection the component itself writes
// on the required socket to an Aggregate whose components block declares api,
// so a control fixture differs from its negative twin by that connection alone.
func componentBindsItsOwnSocket(agg string) string {
	return strings.Replace(agg, "    api:\n      type: app/svc:1.0.0\n",
		"    api:\n      type: app/svc:1.0.0\n      uses:\n        databases:\n          own:\n            target: db\n", 1)
}

// TestEmptyAttachmentTypeNeverReadsAsComponentAuthored proves, on each of the
// four routes, that a connection an attachment draws is excluded from the
// connection set the component authored when the attachment's type is empty,
// exactly as it is when the attachment names its Feature. The typed twin is the
// control that the rule reports the socket at all; the satisfied twin is the
// control that the same attachment beside the component's own connection
// passes, so the finding is about the socket and not about the attachment.
//
// 🔴 PLANTED DEFECT: in newTopologyView (topology_view.go), exclude an edge from
// the counted set on its origin type alone (`e.OriginFeature != ""`): every
// "empty type" row reports no finding, because the edge an untyped attachment
// draws is counted as one the component wrote.
func TestEmptyAttachmentTypeNeverReadsAsComponentAuthored(t *testing.T) {
	t.Parallel()

	routes := []struct {
		name    string
		fixture func(featureType string) (agg, rel string)
		locator string
	}{
		{"a component's own attachment", componentOwnAttachment, ".spec.components.api.uses.databases"},
		{"a subsystem-wide attachment", subsystemWideAttachment, ".spec.subsystems.data.components.worker.uses.databases"},
		{"a Release attachment on a boundary component", releaseComponentAttachment, ".spec.components.api.uses.databases"},
		{"a Release attachment on a whole boundary", releaseBoundaryAttachment, ".spec.components.api.uses.databases"},
	}

	for _, route := range routes {
		route := route
		for _, twin := range []struct {
			name        string
			featureType string
		}{
			{"empty type", ""},
			{"typed", attachedLinkType},
		} {
			twin := twin
			t.Run(route.name+"/"+twin.name, func(t *testing.T) {
				t.Parallel()
				agg, rel := route.fixture(twin.featureType)
				findings := askRequiredSocket(t, agg, rel, "")
				if got, want := locatorsOfFindings(findings), []string{route.locator}; !sameLocators(got, want) {
					t.Fatalf("the socket the attachment alone wires must be reported unpopulated; findings positioned at %v, want %v", got, want)
				}
				if !errors.Is(findings[0], resolver.ErrMissingRequiredSocket()) {
					t.Fatalf("the finding must carry the required-socket identity; got %v", findings[0].Err)
				}
			})
		}
	}

	// The satisfied control: the component's own connection populates the
	// socket, and the attachment beside it changes nothing. Asked on the routes
	// whose Aggregate declares the consumer at the root, where one edit adds the
	// connection; the subsystem route's consumer is covered by the typed twin.
	for _, route := range routes {
		route := route
		if route.locator != ".spec.components.api.uses.databases" {
			continue
		}
		t.Run(route.name+"/the component populates the socket itself", func(t *testing.T) {
			t.Parallel()
			agg, rel := route.fixture(attachedLinkType)
			bound := componentBindsItsOwnSocket(agg)
			if bound == agg {
				t.Fatal("the control's edit changed nothing; it would be the negative fixture again")
			}
			if findings := askRequiredSocket(t, bound, rel, ""); len(findings) != 0 {
				t.Fatalf("a socket the component populates itself must pass beside the attachment; got findings at %v", locatorsOfFindings(findings))
			}
		})
	}
}
