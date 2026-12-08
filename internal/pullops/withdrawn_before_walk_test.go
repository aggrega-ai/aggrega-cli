package pullops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/pkg/lockfile"
	"github.com/aggrega-ai/aggrega-cli/pkg/workspaceconfig"
)

// TestAResolutionWithdrawnBeforeTheCatalogWalkStopsWithTheStopSentence proves a
// withdrawal met inside the catalog walk is reported by the run's one stop
// sentence with the cause wrapped, as a withdrawal met between steps is.
func TestAResolutionWithdrawnBeforeTheCatalogWalkStopsWithTheStopSentence(t *testing.T) {
	_, err, releasePath := runWithdrawn(t)
	if err == nil {
		t.Fatal("a withdrawn run answered as a completed resolution")
	}
	if !strings.Contains(err.Error(), "stopped before the lockfile was written") {
		t.Errorf("the withdrawn run refused without the stop sentence: %v", err)
	}
	if _, serr := os.Stat(lockfile.PathFor(releasePath)); serr == nil {
		t.Errorf("the withdrawn run wrote a lockfile")
	}
}

// TestAResolutionWithdrawnBeforeTheCatalogWalkWrapsTheWithdrawalCause proves the
// stop sentence carries the caller's cause for errors.Is.
func TestAResolutionWithdrawnBeforeTheCatalogWalkWrapsTheWithdrawalCause(t *testing.T) {
	_, err, _ := runWithdrawn(t)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the refusal does not wrap the withdrawal's cause: %v", err)
	}
}

func runWithdrawn(t *testing.T) (Result, error, string) {
	t.Helper()
	src := filepath.Join("..", "compiler", "testdata", "fullstack-app")
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(src)); err != nil {
		t.Fatalf("copy fixture workspace: %v", err)
	}
	cfgDoc := "workspace: {}\noffline: true\n"
	if err := os.WriteFile(filepath.Join(root, workspaceconfig.ConfigFilename), []byte(cfgDoc), 0o644); err != nil {
		t.Fatalf("write workspace config: %v", err)
	}
	rw, err := workspaceconfig.Resolve(root, "", func(string) string { return "" })
	if err != nil {
		t.Fatalf("resolve workspace: %v", err)
	}
	releasePath := filepath.Join(root, "release.yaml")
	cfg := Config{
		Workspace:   rw,
		ReleasePath: releasePath,
		CatalogDirs: []string{filepath.Join(root, "catalog")},
		Toolchain:   &lockfile.ToolchainStamp{CompilerVersion: "0.0.0-probe"},
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	res, err := Run(ctx, cfg)
	return res, err, releasePath
}
