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
	config       runtimedocker.AgentConfig
	denied       bool
	prepareErr   error
	startErr     error
	waitErr      error
	freezeErr    error
	cleanupErr   error
	afterWait    func() error
	afterWaitErr error
	deadline     bool
	frozen       bool
	destroyed    bool
}

func (l *fixtureTaskLauncher) Prepare(context.Context) error { return l.prepareErr }
func (l *fixtureTaskLauncher) Start(context.Context) error   { return l.startErr }
func (l *fixtureTaskLauncher) Freeze(context.Context) error {
	l.frozen = true
	return l.freezeErr
}
func (l *fixtureTaskLauncher) Destroy(context.Context) error {
	l.destroyed = true
	return l.cleanupErr
}
func (l *fixtureTaskLauncher) Wait(ctx context.Context) error {
	if l.deadline {
		<-ctx.Done()
		// A buggy launcher returning nil must not hide the expired deadline.
		return nil
	}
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
	if l.afterWait != nil {
		if err := l.afterWait(); err != nil {
			l.afterWaitErr = err
			return err
		}
	}
	return l.waitErr
}

func TestCaptureTaskExportsOnlyExactBoundedChanges(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		denied     bool
		prepareErr error
		startErr   error
		waitErr    error
		freezeErr  error
		cleanupErr error
	}{
		{name: "pass"},
		{name: "denied", denied: true},
		{name: "prepare-failed", prepareErr: errors.New("prepare failed")},
		{name: "start-failed", startErr: errors.New("start failed")},
		{name: "wait-failed", waitErr: errors.New("wait failed")},
		{name: "freeze-failed", freezeErr: errors.New("freeze failed")},
		{name: "unproven-cleanup", cleanupErr: errors.New("unproven")},
		{name: "deadline"},
		{name: "cancelled-after-exit"},
		{name: "stale-source"},
		{name: "replaced-source"},
		{name: "marker-tamper"},
		{name: "mode-change"},
		{name: "new-directory"},
		{name: "binary-content"},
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
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			duration := time.Minute
			if scenario.name == "deadline" {
				duration = 2 * time.Second
			}
			var launcher *fixtureTaskLauncher
			request, err := captureTask(ctx, root, p, []string{"/workspace/a.txt", "/workspace/b.txt", "/workspace/c.txt"},
				image, image, []string{"/bin/true"}, duration, func(config runtimedocker.AgentConfig) (taskCaptureLauncher, error) {
					if config.Workspace == root || config.BrokerDirectory != "" {
						t.Fatal("unsafe task launcher configuration")
					}
					launcher = &fixtureTaskLauncher{
						config: config, denied: scenario.denied, prepareErr: scenario.prepareErr,
						startErr: scenario.startErr, waitErr: scenario.waitErr,
						freezeErr: scenario.freezeErr, cleanupErr: scenario.cleanupErr,
						deadline: scenario.name == "deadline",
					}
					launcher.afterWait = func() error {
						switch scenario.name {
						case "cancelled-after-exit":
							cancel()
						case "stale-source":
							return os.WriteFile(filepath.Join(root, "a.txt"), []byte("developer work\n"), 0o644)
						case "replaced-source":
							backup := filepath.Join(t.TempDir(), "original")
							if err := os.Rename(root, backup); err != nil {
								return err
							}
							if err := os.Mkdir(root, 0o755); err != nil {
								return err
							}
							return os.CopyFS(root, os.DirFS(backup))
						case "marker-tamper":
							marker := filepath.Join(config.Workspace, runtimedocker.DisposableMarker)
							if err := os.Chmod(marker, 0o666); err != nil {
								return err
							}
							return os.WriteFile(marker, []byte("tampered"), 0o666)
						case "mode-change":
							return os.Chmod(filepath.Join(config.Workspace, "a.txt"), 0o644)
						case "new-directory":
							return os.Mkdir(filepath.Join(config.Workspace, "extra"), 0o755)
						case "binary-content":
							return os.WriteFile(filepath.Join(config.Workspace, "c.txt"), []byte{0, 1}, 0o644)
						}
						return nil
					}
					return launcher, nil
				})
			if launcher == nil || !launcher.destroyed {
				t.Fatalf("sandbox cleanup not attempted: %v", err)
			}
			if launcher.afterWaitErr != nil {
				t.Fatalf("fault injection failed: %v", launcher.afterWaitErr)
			}
			if scenario.prepareErr == nil && scenario.startErr == nil && !launcher.frozen {
				t.Fatal("task exit was not followed by freeze")
			}
			if scenario.name != "pass" {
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
			if scenario.name == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("deadline was not enforced: %v", err)
			}
			if scenario.name == "cancelled-after-exit" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation was not enforced: %v", err)
			}
			_, disposableErr := os.Lstat(launcher.config.Workspace)
			if scenario.cleanupErr != nil {
				if disposableErr != nil {
					t.Fatal("unproven sandbox workspace was not retained")
				}
			} else if !errors.Is(disposableErr, os.ErrNotExist) {
				t.Fatalf("disposable was not cleaned: %v", disposableErr)
			}
			for _, file := range []string{"a.txt", "b.txt"} {
				want := "old\n"
				if scenario.name == "stale-source" && file == "a.txt" {
					want = "developer work\n"
				}
				data, err := os.ReadFile(filepath.Join(root, file))
				if err != nil || string(data) != want {
					t.Fatalf("real file changed: %s %q %v", file, data, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(root, "c.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("capture created real file")
			}
		})
	}
}
