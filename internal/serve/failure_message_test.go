// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package serve

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
	"github.com/aggrega-ai/aggrega-cli/pkg/resolver"
)

// TestBuildFailureWithoutDiagnosticsCarriesTheCauseChain pins that a failure
// reaching the build answer through the pipeline arm, with no refusal findings
// beside it, states every link of its cause chain, not the outermost frame alone
// that names only the node being processed.
func TestBuildFailureWithoutDiagnosticsCarriesTheCauseChain(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, t.TempDir(), nil, nil)
	cause := errors.New("the specific fault beneath the frame")
	failure := cerrors.Wrap(cause, cerrors.OpsError, cerrors.SourceLocation{}, "instance api: could not process")

	envelope := srv.previewFailureEnvelope(nil, "", nil, failure)
	if envelope == nil {
		t.Fatal("no envelope for a failed run")
	}
	for link := error(failure); link != nil; link = errors.Unwrap(link) {
		if !strings.Contains(envelope.Message, link.Error()) {
			t.Errorf("answer %q does not carry the chain link %q", envelope.Message, link.Error())
		}
	}
	if want := cerrors.CauseChain(failure); !strings.Contains(envelope.Message, want) {
		t.Errorf("answer %q does not carry the chain as CauseChain renders it, %q", envelope.Message, want)
	}
}

// TestPullFailureMessageCarriesEachFindingsRemedy pins that a group of findings
// a dependency resolution fails with answers with every finding as its own
// composition states it, remedy included, not the group's header and count.
func TestPullFailureMessageCarriesEachFindingsRemedy(t *testing.T) {
	t.Parallel()
	group := &resolver.MultiResolverError{
		Entity:   "placement",
		Summary:  "2 placement violation(s)",
		Sentinel: errors.New("sentinel"),
		Violations: []*resolver.ResolverError{
			{Entity: "Aggregate a", Message: "first", Advice: "Do the first remedy."},
			{Entity: "Aggregate b", Message: "second", Advice: "Do the second remedy."},
		},
	}
	got := pullFailureMessage(group)
	for _, v := range group.Violations {
		if !strings.Contains(got, v.Error()) || !strings.Contains(got, v.Advice) {
			t.Errorf("answer %q lacks the finding %q with its remedy %q", got, v.Error(), v.Advice)
		}
	}
	if plain := errors.New("plain failure"); pullFailureMessage(plain) != plain.Error() {
		t.Errorf("a failure that is no group changed its text: %q", pullFailureMessage(plain))
	}
}

// TestDefinitionOfARenamedUnsavedBufferFindsTheNewNameOnly pins the traversal's
// rule that an open buffer shadows its disk copy: with a Component renamed in an
// editor and not yet saved, a definition lookup of the old name finds nothing
// and one of the new name finds the buffer.
func TestDefinitionOfARenamedUnsavedBufferFindsTheNewNameOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const head = "apiVersion: aggrega.ai/v1beta1\nkind: Component\nmetadata:\n  name: "
	path := writeFile(t, dir, "renamed.yaml", head+"core/old-name\n  version: 1.0.0\nspec: {}\n")
	srv := newTestServer(t, dir, nil, nil)
	srv.stderr = drainStderr()
	buffer := head + "core/new-name\n  version: 1.0.0\nspec: {}\n"
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(buffer), &doc); err != nil {
		t.Fatalf("parse buffer: %v", err)
	}
	srv.parseCache.Put(path, &doc, []byte(buffer))
	terms := srv.workspaceTerms()

	if loc, envelope := srv.findDefinitionByURI(context.Background(), "core/old-name", terms); loc != nil || envelope != nil {
		t.Errorf("definition of the old name = %v, %v; want nothing, the buffer shadows its disk copy", loc, envelope)
	}
	loc, envelope := srv.findDefinitionByURI(context.Background(), "core/new-name", terms)
	if envelope != nil || loc == nil || !samePath(loc.URI, path) {
		t.Errorf("definition of the new name = %v, %v; want the buffer at %s", loc, envelope, path)
	}
}
