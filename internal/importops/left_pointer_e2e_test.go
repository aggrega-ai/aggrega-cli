// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package importops

// End-to-end proofs, through the real Import and the core importer the binary
// carries for each cloud format, that a pointer an import leaves empty in the
// drafted Release — the existing resource a catalog Recipe takes by its literal
// identifier, under an infra key no schema names — is asked for in the answers
// file, and that its answer reaches the Release through a sync as any other owed
// value's does; that an empty string the source itself writes there is a value,
// not asked for; and that a pointer the Recipe takes as a list is named above the
// entry, not asked for as text. Each case imports a source committed under
// testdata/<format>/left-pointer over a workspace whose catalog folder holds the
// standard catalog.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/authoredcontent"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// leftPointerLead opens the comment every cloud importer writes above a pointer
// it leaves for the operator under infra.overrides.
var leftPointerLead = leftHeading() + " infra.overrides."

// assertLeftPointerAsked imports the directory source into a fresh directory of
// the workspace at wsDir and holds the import to the one pointer the source
// leaves empty, at key in the drafted Release:
//
//   - it is the one value owed, described by the comment the draft writes above
//     it, which names the resource it points at;
//   - the answers file written beside the source lists exactly it, unanswered,
//     beneath that comment;
//   - once the answers file answers it, a sync of the drafts owes nothing, and
//     the drafted Release holds the answer in place of the empty value, every
//     other byte as the import drafted it.
//
// It returns the Release the import drafted, for a case to read what else it
// holds.
func assertLeftPointerAsked(t *testing.T, rw *workspaceconfig.ResolvedWorkspace, wsDir, source, key,
	answer string) string {
	t.Helper()
	outputDir := filepath.Join(wsDir, "drafts")
	res, err := armImport(t, rw, source, "", outputDir, false, authoredcontent.DeliveryWrite)
	if err != nil || res.Halted() {
		t.Fatalf("the import: %v %+v", err, res.Diagnostics)
	}
	if got, want := owedKeys(res.Owed), []string{"release.yaml " + key}; !slices.Equal(got, want) {
		t.Fatalf("the drafts owe %v; want %v", got, want)
	}
	question := res.Owed[0].Question()
	if res.Owed[0].Sensitive || !strings.HasPrefix(question, leftPointerLead) ||
		!strings.Contains(question, "the pointer to the resource") {
		t.Errorf("the pointer is asked for as %q (sensitive %v); want the comment the draft writes above it",
			question, res.Owed[0].Sensitive)
	}
	if refusal := res.OwedRefusal(); refusal == nil ||
		!strings.HasPrefix(refusal.Error(), "1 value the drafts leave empty is still owed") {
		t.Errorf("the import's refusal reads %v; want one value owed", refusal)
	}

	answers := filepath.Join(source, AnswersFileName)
	listed, _, err := readAnswers(answers)
	if err != nil {
		t.Fatalf("read the answers file the import wrote: %v", err)
	}
	if len(listed) != 1 || len(listed["release.yaml"]) != 1 {
		t.Fatalf("the answers file lists %v; want %s alone", listed, key)
	}
	if v, ok := listed["release.yaml"][key]; !ok || v != "" {
		t.Fatalf("the answers file lists %v; want %s, unanswered", listed, key)
	}
	if body, _ := os.ReadFile(answers); !strings.Contains(string(body), "# "+leftHeading()) {
		t.Errorf("the answers file does not describe the pointer above its key:\n%s", body)
	}

	drafted, err := os.ReadFile(filepath.Join(outputDir, "release.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(answers, []byte("release.yaml:\n  "+key+": \""+answer+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	synced, err := armImport(t, rw, source, "", outputDir, true, authoredcontent.DeliveryWrite)
	if err != nil || synced.Halted() {
		t.Fatalf("the answered sync: %v %+v", err, synced.Diagnostics)
	}
	if len(synced.Owed) != 0 || synced.OwedRefusal() != nil {
		t.Errorf("the answered sync still owes %v", owedKeys(synced.Owed))
	}
	leaf := key[strings.LastIndex(key, ".")+1:]
	want := strings.Replace(string(drafted), leaf+`: ""`, leaf+`: "`+answer+`"`, 1)
	if got, err := os.ReadFile(filepath.Join(outputDir, "release.yaml")); err != nil || string(got) != want {
		t.Errorf("the synced Release is (%v)\n%s\nwant the answer in place of the empty pointer and nothing else moved\n%s",
			err, got, want)
	}
	return string(drafted)
}

// TestAnArmImportAsksForThePointerItLeavesEmpty imports a container app placed
// in a managed environment the template names by a resourceId expression, which
// the catalog Recipe takes as the environment's literal resource ID, and pulling
// from a registry server a template parameter names, whose literal default is
// the empty string: the environment is asked for, and the registry server,
// written empty beneath the comment naming the parameter, is not.
func TestAnArmImportAsksForThePointerItLeavesEmpty(t *testing.T) {
	rw, wsDir := armWorkspace(t, nil)
	release := assertLeftPointerAsked(t, rw, wsDir, armSource(t, "left-pointer"),
		"spec.components.web.infra.overrides.container_app_environment_id",
		"/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-apps/providers/"+
			"Microsoft.App/managedEnvironments/cae-shared")
	if !strings.Contains(release, "          # From the template parameter registryServer, its literal default.\n"+
		"          registry_server: \"\"\n") {
		t.Errorf("the Release does not write the registry server the source writes empty:\n%s", release)
	}
}

// TestACloudFormationImportAsksForThePointerItLeavesEmpty imports an ECS service
// in a cluster the template declares, which the catalog Recipe takes by its
// literal identifier.
func TestACloudFormationImportAsksForThePointerItLeavesEmpty(t *testing.T) {
	rw, wsDir := cfnWorkspace(t, nil)
	assertLeftPointerAsked(t, rw, wsDir, cfnSource(t, "left-pointer"), "spec.components.api.infra.overrides.Cluster",
		"arn:aws:ecs:us-east-1:123456789012:cluster/orders")
}

// TestATerraformImportAsksForThePointerItLeavesEmpty imports an ECS service in a
// cluster the configuration declares, which the catalog Recipe takes by its
// literal identifier, and in the subnets a data source looks up, which the
// Recipe takes as a list: the cluster is asked for, and the subnets are named in
// the comment above the entry and written as no key, since the answers file
// writes an answer as text.
func TestATerraformImportAsksForThePointerItLeavesEmpty(t *testing.T) {
	rw, wsDir := terraformWorkspace(t, nil)
	release := assertLeftPointerAsked(t, rw, wsDir, terraformSource(t, "left-pointer"),
		"spec.components.ecs-service-api.infra.overrides.cluster", "arn:aws:ecs:eu-west-1:123456789012:cluster/orders")
	if !strings.Contains(release, "    #   - infra.overrides.subnet_ids, the pointer to the resource "+
		"data.aws_subnets.private (aws_subnets)") || strings.Contains(release, "subnet_ids:") {
		t.Errorf("the Release does not name the subnets above the entry, or writes them as a key:\n%s", release)
	}
}
