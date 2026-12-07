// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package egress_test

import (
	"errors"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/egress"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

func TestRoundTripperOnline(t *testing.T) {
	rt, err := egress.RoundTripper(workspaceconfig.Config{Offline: false})
	if err != nil {
		t.Fatalf("online RoundTripper: unexpected error %v", err)
	}
	if rt == nil {
		t.Fatal("online RoundTripper: nil transport")
	}
}

func TestRoundTripperOfflineRefuses(t *testing.T) {
	rt, err := egress.RoundTripper(workspaceconfig.Config{Offline: true})
	if !errors.Is(err, egress.ErrOfflineEgress()) {
		t.Fatalf("offline RoundTripper: err = %v; want ErrOfflineEgress", err)
	}
	if rt != nil {
		t.Fatalf("offline RoundTripper: transport = %v; want nil (refuse before dial)", rt)
	}
}

func TestHTTPClientOnline(t *testing.T) {
	c, err := egress.HTTPClient(workspaceconfig.Config{Offline: false})
	if err != nil {
		t.Fatalf("online HTTPClient: unexpected error %v", err)
	}
	if c == nil || c.Transport == nil {
		t.Fatal("online HTTPClient: nil client or transport")
	}
}

func TestHTTPClientOfflineRefuses(t *testing.T) {
	c, err := egress.HTTPClient(workspaceconfig.Config{Offline: true})
	if !errors.Is(err, egress.ErrOfflineEgress()) {
		t.Fatalf("offline HTTPClient: err = %v; want ErrOfflineEgress", err)
	}
	if c != nil {
		t.Fatalf("offline HTTPClient: client = %v; want nil", c)
	}
}

// The registered sentence states the condition and nothing else; the ways out are
// supplied where the refusal is raised, so a raise that names a different act
// does not inherit a remedy written for another.
func TestErrOfflineEgressStatesTheConditionAndTheRaiseCarriesTheRemedy(t *testing.T) {
	sentence := egress.ErrOfflineEgress().Error()
	if contains(sentence, "remediation") || contains(sentence, "--offline") {
		t.Errorf("the registered sentence carries a remedy: %q", sentence)
	}
	_, matched := egress.RoundTripper(workspaceconfig.Config{Offline: true})
	if !errors.Is(matched, egress.ErrOfflineEgress()) {
		t.Fatalf("offline RoundTripper: err = %v; want ErrOfflineEgress", matched)
	}
	_, refusal := egress.RoundTripper(workspaceconfig.Config{Offline: true})
	if !contains(refusal.Error(), egress.OfflineRemedy) {
		t.Errorf("the constructor refusal %q lacks the remedy", refusal.Error())
	}
}

// TestOfflineRemedyNamesTheKeyTheLoaderReads holds the remedy's spelling of the
// configuration key against the constant that names it, at a raise a reader
// reaches: the pre-flight refusal and the constructor refusal.
//
// It is owed because a remedy once named a key the loader does not read, and
// nothing failed: a reader following it was sent to write a key the schema
// refuses, and refuses for the wrong reason.
func TestOfflineRemedyNamesTheKeyTheLoaderReads(t *testing.T) {
	_, ctorErr := egress.RoundTripper(workspaceconfig.Config{Offline: true})
	root := t.TempDir()
	offline := true
	rw, err := workspaceconfig.ResolveWithFlags(root, root, workspaceconfig.FlagOverlay{Offline: &offline})
	if err != nil {
		t.Fatalf("resolve a workspace: %v", err)
	}
	for name, got := range map[string]string{
		"the constructor refusal": ctorErr.Error(),
		"the pre-flight refusal":  egress.RefuseIfOffline(rw, "publish").Error(),
	} {
		if !contains(got, "`"+workspaceconfig.OfflineSettingKey+"` key") {
			t.Errorf("%s does not name the offline key: %q", name, got)
		}
		// The posture is a top-level setting; the `workspace:` block is the root
		// marker and admits only the catalog directories, so a key written inside
		// it is refused.
		if contains(got, "workspace."+workspaceconfig.OfflineSettingKey) {
			t.Errorf("%s names the key beneath the root-marker block, where the schema does not admit it: %q", name, got)
		}
		// What a reader does for one run: the flag is the only answer available
		// to somebody who did not write the file.
		if !contains(got, "--"+workspaceconfig.OfflineSettingKey+"=false") {
			t.Errorf("%s does not say how to override the posture for one run: %q", name, got)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
