// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package ir

import (
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/constraint"
	"github.com/aggrega-ai/aggrega-cli/pkg/types"
)

// writtenPlace is one place the cascade recorded, on the given surface and in the
// given scope, naming the attachment's type or not.
func writtenPlace(surface, scope string, namesType bool) attachmentPlace {
	document := constraint.AuthoringDocumentAggregate
	if surface == constraint.ContributionReleaseBoundary || surface == constraint.ContributionReleaseComponent {
		document = constraint.AuthoringDocumentRelease
	}
	site := constraint.AuthoredSite{ScopePath: scope}
	if surface == constraint.ContributionAggregateComponent || surface == constraint.ContributionReleaseComponent {
		site.Component = "app"
	}
	return attachmentPlace{
		contribution: constraint.AttachmentContribution{Surface: surface, ScopePath: scope, Component: site.Component},
		site:         constraint.AttachmentSiteInBlock(document, site, "metrics", document+".yaml"),
		namesType:    namesType,
	}
}

// annotationPlace is a place annotation-driven expansion produced, which names
// no block. Where recorded is set it names the annotation entry the expansion
// recorded, on a Release boundary; otherwise it names no site at all.
func annotationPlace(recorded bool) attachmentPlace {
	place := attachmentPlace{
		contribution: constraint.AttachmentContribution{
			Surface: constraint.ContributionAnnotation, AnnotationKey: "example.com/metrics",
		},
		namesType: true,
	}
	if recorded {
		place.site = constraint.AnnotationAttachmentSite(constraint.AuthoringDocumentRelease,
			constraint.AuthoredSite{ScopePath: "prod"}, "example.com/metrics", "release.yaml")
	}
	return place
}

// TestAnAttachmentWrittenInSeveralBlocksIsPositionedByOneRule proves which of the
// blocks that wrote an attachment positions it, as a whole and per pillar.
//
// As a whole: where its type was written; among those, the developer's before
// the operator's and on each side the component's own block before a scope's,
// the innermost of one scope chain. Per pillar: the pillar author's narrowest
// block, and where that author wrote none, the attachment's own position. A place
// annotation-driven expansion produced positions the attachment, as a whole or
// for a pillar, only where no block did and its annotation entry was recorded.
func TestAnAttachmentWrittenInSeveralBlocksIsPositionedByOneRule(t *testing.T) {
	t.Parallel()

	aggregateComponent := constraint.ContributionAggregateComponent
	subsystem := constraint.ContributionSubsystem
	releaseComponent := constraint.ContributionReleaseComponent
	releaseBoundary := constraint.ContributionReleaseBoundary

	type chosen struct {
		surface, scope string
		recorded       bool
	}
	for _, row := range []struct {
		name   string
		places []attachmentPlace
		whole  chosen
		values chosen
		infra  chosen
	}{
		{
			name: "the developer types it and the operator sizes it",
			places: []attachmentPlace{
				writtenPlace(aggregateComponent, "", true),
				writtenPlace(releaseComponent, "prod", false),
			},
			whole:  chosen{aggregateComponent, "", true},
			values: chosen{aggregateComponent, "", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
		{
			name: "both documents name the type",
			places: []attachmentPlace{
				writtenPlace(aggregateComponent, "", true),
				writtenPlace(releaseComponent, "prod", true),
			},
			whole:  chosen{aggregateComponent, "", true},
			values: chosen{aggregateComponent, "", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
		{
			name: "the Release alone, a boundary typing it and the component's entry sizing it",
			places: []attachmentPlace{
				writtenPlace(releaseBoundary, "prod", true),
				writtenPlace(releaseComponent, "prod", false),
			},
			whole:  chosen{releaseBoundary, "prod", true},
			values: chosen{releaseBoundary, "prod", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
		{
			name: "the Release alone, both its blocks naming the type",
			places: []attachmentPlace{
				writtenPlace(releaseBoundary, "prod", true),
				writtenPlace(releaseComponent, "prod", true),
			},
			whole:  chosen{releaseComponent, "prod", true},
			values: chosen{releaseComponent, "prod", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
		{
			name: "the component's own block and a subsystem both write it",
			places: []attachmentPlace{
				writtenPlace(aggregateComponent, "", true),
				writtenPlace(subsystem, "tier", true),
			},
			whole:  chosen{aggregateComponent, "", true},
			values: chosen{aggregateComponent, "", true},
			infra:  chosen{aggregateComponent, "", true},
		},
		{
			name: "two levels of one subsystem chain write it",
			places: []attachmentPlace{
				writtenPlace(subsystem, "outer", true),
				writtenPlace(subsystem, "outer.inner", true),
			},
			whole:  chosen{subsystem, "outer.inner", true},
			values: chosen{subsystem, "outer.inner", true},
			infra:  chosen{subsystem, "outer.inner", true},
		},
		{
			name: "an annotation produced it and the Release wrote it explicitly",
			places: []attachmentPlace{
				annotationPlace(true),
				writtenPlace(releaseComponent, "prod", true),
			},
			whole:  chosen{releaseComponent, "prod", true},
			values: chosen{releaseComponent, "prod", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
		{
			name:   "only an annotation produced it, and no entry was recorded for it",
			places: []attachmentPlace{annotationPlace(false)},
		},
		{
			name:   "only an annotation produced it, at the entry recorded for it",
			places: []attachmentPlace{annotationPlace(true)},
			whole:  chosen{constraint.ContributionAnnotation, "", true},
			values: chosen{constraint.ContributionAnnotation, "", true},
			infra:  chosen{constraint.ContributionAnnotation, "", true},
		},
		{
			name: "an annotation named its type and the Release's entry only sized it",
			places: []attachmentPlace{
				annotationPlace(true),
				writtenPlace(releaseComponent, "prod", false),
			},
			whole:  chosen{constraint.ContributionAnnotation, "", true},
			values: chosen{releaseComponent, "prod", true},
			infra:  chosen{releaseComponent, "prod", true},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			for _, pillar := range []struct {
				name string
				want chosen
			}{
				{name: "", want: row.whole},
				{name: types.PillarValues, want: row.values},
				{name: types.PillarInfra, want: row.infra},
			} {
				place, recorded := positionedPlace(row.places, pillar.name)
				got := chosen{place.contribution.Surface, place.contribution.ScopePath, recorded}
				if !recorded {
					got = chosen{}
				}
				if got != pillar.want {
					t.Errorf("pillar %q: positioned at %+v; want %+v", pillar.name, got, pillar.want)
				}
			}
		})
	}
}
