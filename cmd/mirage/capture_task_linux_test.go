//go:build linux

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/policy"
	runtimedocker "github.com/MrGray17/Mirage/internal/runtime/docker"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

type fixtureTaskLauncher struct {
	config     runtimedocker.AgentConfig
	denied     bool
	cleanupErr error
}

func (l *fixtureTaskLauncher) Prepare(context.Context) error { return nil }
func (l *fixtureTaskLauncher) Start(context.Context) error   { return nil }
func (l *fixtureTaskLauncher) Freeze(context.Context) error  { return nil }
func (l *fixtureTaskLauncher) Destroy(context.Context) error { return l.cleanupErr }
func (l *fixtureTaskLauncher) Wait(context.Context) error {
	if err := os.WriteFile(filepath.Join(l.config.Workspace, "a.txt"), []byte("new\n"), 0o666); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(l.config.Workspace, "b.txt")); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(l.config.Workspace, "c.txt"), []byte("added\n"), 0o644); err != nil {
		return err
	}
	if l.denied {
		return os.WriteFile(filepath.Join(l.config.Workspace, "denied.txt"), []byte("unexpected"), 0o644)
	}
	return nil
}

func TestCaptureTaskExportsOnlyExactBoundedChanges(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		denied     bool
		cleanupErr error
	}{
		{name: "pass"},
		{name: "denied", denied: true},
		{name: "unproven-cleanup", cleanupErr: errors.New("unproven")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("TMPDIR", t.TempDir())
			git := func(args ...string) {
				t.Helper()
				c := exec.Command("git", append([]string{"-C", root}, args...)...)
				if data, err := c.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %s %v", args, data, err)
				}
			}
			git("init", "-b", "main")
			for _, file := range []string{"a.txt", "b.txt"} {
				if err := os.WriteFile(filepath.Join(root, file), []byte("old\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			git("add", "-A")
			git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "base")
			p, err := policy.Parse([]byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/a.txt","/workspace/b.txt","/workspace/c.txt"],"write_deny":[],"max_authority_seconds":60}`))
			if err != nil {
				t.Fatal(err)
			}
			image := "fixture@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			request, err := captureTask(context.Background(), root, p, []string{"/workspace/a.txt", "/workspace/b.txt", "/workspace/c.txt"},
				image, image, []string{"/bin/true"}, time.Minute, func(config runtimedocker.AgentConfig) (taskCaptureLauncher, error) {
					if config.Workspace == root || config.BrokerDirectory != "" {
						t.Fatal("unsafe task launcher configuration")
					}
					return &fixtureTaskLauncher{config: config, denied: scenario.denied, cleanupErr: scenario.cleanupErr}, nil
				})
			if scenario.denied || scenario.cleanupErr != nil {
				if err == nil || len(request.Changes) != 0 {
					t.Fatalf("failed capture returned proposal: %#v %v", request, err)
				}
			} else {
				want := batchRequest{Changes: []batchChange{
					{Operation: tree.OperationModify, File: "a.txt", Content: batchContent("new\n")},
					{Operation: tree.OperationDelete, File: "b.txt"},
					{Operation: tree.OperationCreate, File: "c.txt", Content: batchContent("added\n")},
				}}
				if err != nil || !reflect.DeepEqual(request, want) {
					t.Fatalf("capture differs: %#v %v", request, err)
				}
			}
			for _, file := range []string{"a.txt", "b.txt"} {
				data, err := os.ReadFile(filepath.Join(root, file))
				if err != nil || string(data) != "old\n" {
					t.Fatalf("real file changed: %s %q %v", file, data, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(root, "c.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("capture created real file")
			}
		})
	}
}
