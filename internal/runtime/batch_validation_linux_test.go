//go:build linux

package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	runtimedocker "github.com/MrGray17/Mirage/internal/runtime/docker"
)

type testValidationLauncher struct {
	config     runtimedocker.AgentConfig
	mutate     bool
	waitErr    error
	destroyErr error
	destroyed  bool
	frozen     bool
}

func (l *testValidationLauncher) Identity() string              { return "fixture-sandbox" }
func (l *testValidationLauncher) Prepare(context.Context) error { return nil }
func (l *testValidationLauncher) Start(context.Context) error   { return nil }
func (l *testValidationLauncher) Wait(context.Context) error {
	if l.mutate {
		if err := os.WriteFile(filepath.Join(l.config.Workspace, "a.txt"), []byte("unreviewed"), 0o644); err != nil {
			return err
		}
	}
	return l.waitErr
}
func (l *testValidationLauncher) Freeze(context.Context) error {
	l.frozen = true
	return nil
}
func (l *testValidationLauncher) Destroy(context.Context) error {
	l.destroyed = true
	return l.destroyErr
}

func TestValidateBatchCopyStagesOnlyDisposableAndFailsClosed(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		mutate     bool
		waitErr    error
		destroyErr error
	}{
		{name: "pass"},
		{name: "mutation", mutate: true},
		{name: "failed-command", waitErr: errors.New("failed")},
		{name: "cleanup-uncertain", destroyErr: errors.New("unproven")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			plan := batchTestPlan(t)
			t.Setenv("TMPDIR", t.TempDir())
			var launcher *testValidationLauncher
			report, err := validateBatchCopy(context.Background(), plan, BatchValidationRecipe{
				Image: "fixture", HelperImage: "helper", Command: []string{"/bin/test"},
				Timeout: time.Minute, PolicyHash: "sha256:" + strings.Repeat("a", 64),
			}, func(config runtimedocker.AgentConfig) (validationLauncher, error) {
				if config.Workspace == plan.Workspace || config.RealWorkspace != plan.Workspace ||
					config.BrokerDirectory != "" || config.WorkspaceToken == "" {
					t.Fatal("unsafe validation configuration")
				}
				for file, want := range map[string]string{"a.txt": "after", "c.txt": "created"} {
					data, err := os.ReadFile(filepath.Join(config.Workspace, file))
					if err != nil || string(data) != want {
						t.Fatalf("staged %s = %q %v", file, data, err)
					}
				}
				if _, err := os.Lstat(filepath.Join(config.Workspace, "b.txt")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("deleted file still present")
				}
				launcher = &testValidationLauncher{config: config, mutate: scenario.mutate, waitErr: scenario.waitErr, destroyErr: scenario.destroyErr}
				return launcher, nil
			})
			if launcher == nil || !launcher.destroyed || !launcher.frozen {
				t.Fatalf("launcher not cleaned and frozen: %v", err)
			}
			if scenario.name == "pass" {
				if err != nil || report.Outcome != "PASSED" || report.PlanHash != plan.PlanHash ||
					report.ApplyAvailable || !validBatchDigest(report.ReportHash) {
					t.Fatalf("validation result = %#v %v", report, err)
				}
			} else if err == nil || report.Outcome != "" {
				t.Fatalf("failure produced passing evidence: %#v %v", report, err)
			}
			for _, file := range []string{"a.txt", "b.txt"} {
				data, err := os.ReadFile(filepath.Join(plan.Workspace, file))
				if err != nil || string(data) != "before" {
					t.Fatalf("real file changed: %s %q %v", file, data, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(plan.Workspace, "c.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("real workspace gained a file")
			}
		})
	}
}
