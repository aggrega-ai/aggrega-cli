// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// adviceMarkers are the imperative-remedy openings that mark a clause as advice
// rather than a statement of the condition. A registered sentence says what
// happened; a remedy that fits one raise site is wrong at the next, so it
// belongs to the raise path (see ComposeMessage in pkg/errors).
//
// A marker matches only where a clause begins — at the start of the sentence or
// after a clause separator — so a verb inside a statement ("the key was set
// twice") is not read as an instruction. The guard is a heuristic: it can miss
// advice phrased as a statement and can flag a statement that opens with one of
// these words, which is what adviceAllowed is for.
var adviceMarkers = []string{
	"add", "remove", "change", "set", "run", "rerun", "re-run", "use", "declare",
	"rename", "delete", "fix", "correct", "replace", "pass", "supply", "ensure",
	"check", "try", "retry", "move", "write", "specify", "provide", "define",
	"create", "install", "update", "make sure", "consider",
	"attach", "name", "route", "reconcile", "reference", "register", "pin", "place",
}

// adviceAllowed holds the sentences that open a clause with a marker and are
// nonetheless statements, and the sentences registered with advice that has not
// yet moved to its raise path. The guard fails on the entry that stops matching, so
// the list can only shrink. Each entry is keyed by the registered handle and
// carries the reason the sentence states a condition and not a remedy; an entry
// with no reason fails the guard.
var adviceAllowed = map[string]string{
	"internal/compiler/analyzer.ErrUnusableComponentIdentity":           "the sentence still carries its remedy (rename the component); the remedy moves to the raise path and the entry goes",
	"internal/compiler/renderer.ErrComponentIdentityTargetRefuses":      "the sentence still carries its remedy (rename the component); the remedy moves to the raise path and the entry goes",
	"internal/compiler/renderer.ErrUnmappedCustomMechanism":             "the sentence still carries its remedy (add the mechanism's key to the Recipe injectMapping); the remedy moves to the raise path and the entry goes",
	"internal/compiler/topology.ErrSubAggregateNameCollision":           "the sentence still carries its remedy (rename one of the colliding instances); the remedy moves to the raise path and the entry goes",
	"internal/compiler/topology.ErrSubsystemComponentIdentityCollision": "the sentence still carries its remedy (rename one of the colliding components); the remedy moves to the raise path and the entry goes",
	"internal/compiler/topology.ErrUnresolvedBoundaryComponent":         "the sentence still carries its remedy (correct the name or remove the entry); the remedy moves to the raise path and the entry goes",
	"pkg/catalog.ErrAmbiguousProviderPlugin":                            "the sentence still carries its remedy (add a plugins.providers entry); the remedy moves to the raise path and the entry goes",
	"pkg/catalog.ErrNoRecipeResolved":                                   "the sentence still carries its remedy (add an explicit Manifest mapping); the remedy moves to the raise path and the entry goes",
	"pkg/egress.ErrOfflineEgress":                                       "the sentence still carries its remedy (pass --offline=false or clear the offline key); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrDuplicateBoundaryComponent":                        "the sentence still carries its remedy (declare each component in one boundary); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrInvalidParameterRef":                               "the sentence still carries its remedy (check the parameter expression); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrReleaseChainComposesBothRoutingKeys":               "the sentence still carries its remedy (declare one routing shape); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrSchemaContractCompileFailure":                      "the sentence still carries its remedy (correct or remove the contract); the remedy moves to the raise path and the entry goes",
	"pkg/validator/envelope.ErrImportKeyWhereNothingImports":            "the sentence still carries its remedy (write the field's entries in place); the remedy moves to the raise path and the entry goes",
	"internal/compiler/libraryimport.ErrHostInLibraryImport":            "the sentence still carries its remedy (reference the library by bare-name identity); the remedy moves to the raise path and the entry goes",
	"internal/compiler/topology.ErrUnplacedComponent":                   "the sentence still carries its remedy (name it under a boundary's components or place its sub-module under aggregates); the remedy moves to the raise path and the entry goes",
	"internal/compiler/topology.ErrUnplacedSubModule":                   "the sentence still carries its remedy (route it into a boundary or name its components there); the remedy moves to the raise path and the entry goes",
	"pkg/compactform.ErrHostInLibraryRef":                               "the sentence still carries its remedy (reference the library by identity); the remedy moves to the raise path and the entry goes",
	"pkg/registrytrust.ErrOfflineRegistrationWithoutTrustPolicy":        "the sentence still carries its remedy (register it once while online or pin its trust by hand); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrFeatureMergeConflict":                              "the sentence still carries its remedy (reconcile the Aggregate and Release declarations); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrMissingRequiredFeature":                            "the sentence still carries its remedy (attach a Feature of the required type); the remedy moves to the raise path and the entry goes",
	"pkg/resolver.ErrUnknownUsesSocket":                                 "the sentence still carries its remedy (name a socket the entity declares); the remedy moves to the raise path and the entry goes",
	"internal/compiler/rendercore.ErrReferenceFormRequiresEndpoint":     "a statement, not a remedy",
	"pkg/types.ErrMalformedVersionPin":                                  "a statement, not a remedy",
}

// adviceClause matches a marker where a clause begins.
var adviceClause = func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[.;:,—]\s+|\(\s*|\s(?:and|or|then|so)\s+)(` + strings.Join(adviceMarkers, "|") + `)\s`)
}()

// adviceIn returns the marker a sentence carries as advice, and whether it does.
func adviceIn(sentence string) (string, bool) {
	m := adviceClause.FindStringSubmatch(sentence)
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
}

// adviceFindings walks scanned identities and returns one finding per
// registered sentence that carries advice and is not allow-listed, with the
// count of declarations read. A re-export is not read twice.
func adviceFindings(ids []Identity) ([]string, int) {
	var out []string
	read := 0
	for _, id := range ids {
		if id.AliasOf != "" {
			continue
		}
		read++
		if _, allowed := adviceAllowed[id.Handle()]; allowed {
			continue
		}
		if marker, ok := adviceIn(id.Message); ok {
			out = append(out, fmt.Sprintf("%s (%s) registers a sentence carrying advice (%q): %q\n\tstate the condition in the sentence and supply the remedy at the raise site through ComposeMessage",
				id.Handle(), id.ShortCode, marker, id.Message))
		}
	}
	return out, read
}

// TestRegisteredMessagesCarryNoAdvice fails on a registered condition whose
// sentence carries a remedy. The identities are read in the order the scan
// reports them, one per declaration (a re-export forwards to a declaration and
// is not read twice).
func TestRegisteredMessagesCarryNoAdvice(t *testing.T) {
	t.Parallel()
	modulePath, err := modulePathOf("../../..")
	if err != nil {
		t.Fatalf("module path: %v", err)
	}
	ids, err := scan("../../..", modulePath)
	if err != nil {
		t.Fatalf("scan module: %v", err)
	}

	problems, read := adviceFindings(ids)
	for _, p := range problems {
		t.Error(p)
	}
	// Calibration: a walk over an empty set reads as "no advice anywhere".
	if read == 0 {
		t.Fatal("the scan read no registered condition; the guard checked nothing")
	}

	// Every allow-list entry names a real, advice-shaped sentence and says why.
	for handle, reason := range adviceAllowed {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("allow-list entry %s carries no reason", handle)
		}
		found := false
		for _, id := range ids {
			if id.Handle() == handle && id.AliasOf == "" {
				found = true
				if _, ok := adviceIn(id.Message); !ok {
					t.Errorf("allow-list entry %s no longer matches a marker; remove it", handle)
				}
			}
		}
		if !found {
			t.Errorf("allow-list entry %s names no registered condition", handle)
		}
	}
}

// TestAdviceIn_RejectsAPlantedRemedyAndPassesStatements proves the guard can
// fail: a sentence telling the author to remove a key is rejected, and sentences
// that merely contain a marker word inside a statement pass.
func TestAdviceIn_RejectsAPlantedRemedyAndPassesStatements(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"the key is declared twice, remove the key",
		"Remove the key",
		"the document could not be read; run the build again",
		"the value is wrong. Change it",
	} {
		if _, ok := adviceIn(s); !ok {
			t.Errorf("advice not detected in %q", s)
		}
	}
	for _, s := range []string{
		"the key was set twice",
		"a file that yielded nothing could not be read",
		"the declared budget was exceeded",
		"no value was supplied for the required parameter",
	} {
		if marker, ok := adviceIn(s); ok {
			t.Errorf("statement %q read as advice (%q)", s, marker)
		}
	}
}

// TestAdviceFindings_RejectsAPlantedRegistrationThroughTheScan registers a
// remedy in a fixture module and reads it back through scan, the path the real
// guard takes: the remedy is reported and the statement beside it is not.
func TestAdviceFindings_RejectsAPlantedRegistrationThroughTheScan(t *testing.T) {
	t.Parallel()
	ids, err := scan("testdata/adviceplant", "example.test/adviceplant")
	if err != nil {
		t.Fatalf("scan fixture: %v", err)
	}
	problems, read := adviceFindings(ids)
	if read != 2 {
		t.Fatalf("read %d declarations from the fixture, want 2", read)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "thing/planted-remedy") && !strings.Contains(problems[0], "ErrPlantedRemedy") {
		t.Fatalf("findings = %q, want exactly the planted remedy", problems)
	}
}
