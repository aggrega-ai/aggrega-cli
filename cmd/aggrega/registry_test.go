// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/registryops"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestRegistryAddKeyless proves `registry add --identity` writes a keyless
// trust policy that loads back through the config resolver.
func TestRegistryAddKeyless(t *testing.T) {
	t.Parallel()
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	var out bytes.Buffer
	err := registryAddRun(t.Context(), registryAddConfig{
		Host: "keyless.example.com",
		Identities: []string{
			"dev@example.com=https://accounts.google.com",
		},
		RequireSignatures: true,
		RequireValue:      true,
		Workspace:         true,
		ws:                rw,
		Out:               &out,
	})
	if err != nil {
		t.Fatalf("registryAddRun: %v", err)
	}

	reloaded, err := workspaceconfig.Resolve(rw.Root(), "")
	if err != nil {
		t.Fatalf("re-resolve: %v", err)
	}
	pol, found := reloaded.Config().RegistryTrustPolicy("keyless.example.com")
	if !found {
		t.Fatal("registry should be found after add")
	}
	if !pol.Signing.Required {
		t.Error("signing.required should be set")
	}
	if len(pol.TrustedIdentities) != 1 || pol.TrustedIdentities[0].Identity != "dev@example.com" {
		t.Errorf("trusted identities = %v", pol.TrustedIdentities)
	}
}

// TestRegistryAddKeyed proves `registry add --key` writes a pinned public
// key read from disk.
func TestRegistryAddKeyed(t *testing.T) {
	t.Parallel()
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	keyPath := filepath.Join(t.TempDir(), "acme.pub")
	const pem = "-----BEGIN PUBLIC KEY-----\nMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE\n-----END PUBLIC KEY-----\n"
	if err := os.WriteFile(keyPath, []byte(pem), 0o644); err != nil {
		t.Fatalf("write key: %v", err)
	}
	var out bytes.Buffer
	if err := registryAddRun(t.Context(), registryAddConfig{
		Host:      "keyed.example.com",
		KeyPath:   keyPath,
		Workspace: true,
		ws:        rw,
		Out:       &out,
	}); err != nil {
		t.Fatalf("registryAddRun: %v", err)
	}
	reloaded, _ := workspaceconfig.Resolve(rw.Root(), "")
	pol, found := reloaded.Config().RegistryTrustPolicy("keyed.example.com")
	if !found {
		t.Fatal("registry should be found")
	}
	if pol.PublicKey != pem {
		t.Errorf("public key = %q, want %q", pol.PublicKey, pem)
	}
}

// TestRegistryAddHubBaseline proves adding the hub host with no policy
// flags pins the embedded baseline.
func TestRegistryAddHubBaseline(t *testing.T) {
	t.Parallel()
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	var out bytes.Buffer
	if err := registryAddRun(t.Context(), registryAddConfig{
		Host:      workspaceconfig.HubBaselineHost,
		Workspace: true,
		ws:        rw,
		Out:       &out,
	}); err != nil {
		t.Fatalf("registryAddRun: %v", err)
	}
	reloaded, _ := workspaceconfig.Resolve(rw.Root(), "")
	pol, found := reloaded.Config().RegistryTrustPolicy(workspaceconfig.HubBaselineHost)
	if !found {
		t.Fatal("hub should be found")
	}
	if !pol.Signing.Required || len(pol.TrustedIdentities) < 2 {
		t.Errorf("hub baseline not pinned: %+v", pol)
	}
}

// TestRegistryAddPreservesExisting proves a second add does not clobber the
// first registry's entry.
func TestRegistryAddPreservesExisting(t *testing.T) {
	t.Parallel()
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	var out bytes.Buffer
	add := func(host, identity string) {
		if err := registryAddRun(t.Context(), registryAddConfig{
			Host:       host,
			Identities: []string{identity + "=https://accounts.google.com"},
			Workspace:  true,
			ws:         rw,
			Out:        &out,
		}); err != nil {
			t.Fatalf("registryAddRun %s: %v", host, err)
		}
	}
	add("a.example.com", "a@example.com")
	add("b.example.com", "b@example.com")

	reloaded, _ := workspaceconfig.Resolve(rw.Root(), "")
	if _, found := reloaded.Config().RegistryTrustPolicy("a.example.com"); !found {
		t.Error("first registry should survive the second add")
	}
	if _, found := reloaded.Config().RegistryTrustPolicy("b.example.com"); !found {
		t.Error("second registry should be present")
	}
}

// TestRegistryAddRejectsMalformedIdentity proves an identity not in the
// identity=issuer form is rejected.
func TestRegistryAddRejectsMalformedIdentity(t *testing.T) {
	t.Parallel()
	rw := resolveTempWorkspace(t, tempWorkspaceOptions{})
	err := registryAddRun(t.Context(), registryAddConfig{
		Host:       "x.example.com",
		Identities: []string{"no-issuer-here"},
		ws:         rw,
	})
	if err == nil {
		t.Fatal("malformed --identity should be rejected")
	}
}

// trustFieldsTheSummaryIgnores returns the registryops.Trust fields whose change, made alone from a
// base posture, leaves the summary's text unchanged. A field the summary does not read shows up here.
// A field of a kind this helper does not mutate is reported too, so a new kind cannot pass silently.
func trustFieldsTheSummaryIgnores(summary func(registryops.Trust) string) []string {
	base := registryops.Trust{Anchor: "keyless", KeylessIdentities: 1}
	baseText := summary(base)
	typ := reflect.TypeOf(base)
	var ignored []string
	for i := 0; i < typ.NumField(); i++ {
		changed := base
		field := reflect.ValueOf(&changed).Elem().Field(i)
		switch field.Kind() {
		case reflect.Bool:
			field.SetBool(!field.Bool())
		case reflect.String:
			if field.String() == "keyed" {
				field.SetString("")
			} else {
				field.SetString("keyed")
			}
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		default:
			ignored = append(ignored, typ.Field(i).Name+" (kind "+field.Kind().String()+" not mutated)")
			continue
		}
		if summary(changed) == baseText {
			ignored = append(ignored, typ.Field(i).Name)
		}
	}
	return ignored
}

// TestRegistryTrustSummaryReadsEveryTrustField pins that the trust sentence reads every field of the
// shared posture. The checker is first proved on a summary that reads nothing, which must report every
// field, so an empty result for the real summary means the checker ran.
func TestRegistryTrustSummaryReadsEveryTrustField(t *testing.T) {
	t.Parallel()

	readsNothing := func(registryops.Trust) string { return "" }
	if got := trustFieldsTheSummaryIgnores(readsNothing); len(got) != reflect.TypeOf(registryops.Trust{}).NumField() {
		t.Fatalf("checker on a summary that reads nothing reported %v; want every field", got)
	}
	if got := trustFieldsTheSummaryIgnores(registryTrustSummary); len(got) > 0 {
		t.Errorf("registryTrustSummary does not read %v; the trust sentence must read every Trust field", got)
	}
}
