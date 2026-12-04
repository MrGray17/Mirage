//go:build linux

package gitcommit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func localTaskFixture(t *testing.T) (artifactFixture, *TaskArtifact, string) {
	t.Helper()
	f := newArtifactFixture(t, "README.md", []byte("unused\n"))
	modified, added := "changed\n", "new\n"
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	artifact, err := ConstructTaskArtifact(f.repository, artifactManifest, []BatchTreeEdit{
		{Operation: tree.OperationModify, File: "README.md", Mode: 0o644, BeforeSHA256: digest("before\n"), Content: &modified},
		{Operation: tree.OperationCreate, File: "new.txt", Mode: 0o644, Content: &added},
		{Operation: tree.OperationDelete, File: "unchanged/other.txt", Mode: 0o644, BeforeSHA256: digest("other\n")},
	}, f.repository.CapturedAt())
	if err != nil {
		t.Fatal(err)
	}
	return f, artifact, TaskTargetRef("sha256:" + strings.Repeat("a", 64))
}

func TestPublishLocalTaskCreatesExactBranchWithoutCheckout(t *testing.T) {
	f, artifact, target := localTaskFixture(t)
	root := f.repository.Root()
	before := snapshotDirectory(t, root)
	allowed := 0
	authorize := func() error {
		allowed++
		if !reflect.DeepEqual(before, snapshotDirectory(t, root)) {
			t.Fatal("objects or refs written before authorization")
		}
		return nil
	}
	if err := PublishLocalTask(context.Background(), f.repository, artifactManifest, artifact, target, authorize, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if allowed != 1 || runArtifactGit(t, root, "rev-parse", target) != artifact.CommitOID() ||
		runArtifactGit(t, root, "rev-parse", target+"^{tree}") != artifact.TreeOID() ||
		runArtifactGit(t, root, "rev-parse", target+"^") != f.repository.HeadCommit() ||
		runArtifactGit(t, root, "rev-parse", "HEAD") != f.repository.HeadCommit() ||
		runArtifactGit(t, root, "status", "--porcelain") != "" {
		t.Fatal("unexpected publication or real worktree mutation")
	}
	after := snapshotDirectory(t, root)
	for name, state := range before {
		if name == ".git/index" || name == ".git/HEAD" || !strings.HasPrefix(name, ".git/") && name != ".git" {
			if !reflect.DeepEqual(state, after[name]) {
				t.Fatalf("original entry changed: %s", name)
			}
		}
	}
	if got := runArtifactGit(t, root, "diff-tree", "--no-commit-id", "--name-status", "-r", f.repository.HeadCommit(), target); got != "M\tREADME.md\nA\tnew.txt\nD\tunchanged/other.txt" {
		t.Fatalf("unexpected branch delta %q", got)
	}
	observation, err := InspectLocalTaskRef(context.Background(), root, target, artifact.CommitOID())
	if err != nil || observation != TaskRefExact {
		t.Fatalf("observation = %s %v", observation, err)
	}
	if err := PublishLocalTask(context.Background(), f.repository, artifactManifest, artifact, target, authorize, func() error { return nil }); err == nil || allowed != 1 {
		t.Fatal("existing destination accepted")
	}
}

func TestPublishLocalTaskDenialAndStaleFinalAuthority(t *testing.T) {
	for _, name := range []string{"denied", "final-denied", "stale", "dangling-symbolic-ref"} {
		t.Run(name, func(t *testing.T) {
			f, artifact, target := localTaskFixture(t)
			root := f.repository.Root()
			if name == "stale" {
				if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("developer work\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if name == "dangling-symbolic-ref" {
				runArtifactGit(t, root, "symbolic-ref", target, "refs/heads/not-present")
			}
			before := snapshotDirectory(t, root)
			called := false
			err := PublishLocalTask(context.Background(), f.repository, artifactManifest, artifact, target, func() error {
				called = true
				if name == "denied" {
					return errors.New("denied")
				}
				return nil
			}, func() error { return errors.New("final authorization refused") })
			if err == nil {
				t.Fatal("publication accepted")
			}
			if name != "final-denied" {
				if called != (name == "denied") || !reflect.DeepEqual(before, snapshotDirectory(t, root)) {
					t.Fatal("publication mutated before authorization")
				}
			}
			observation, err := InspectLocalTaskRef(context.Background(), root, target, artifact.CommitOID())
			want := TaskRefAbsent
			if name == "dangling-symbolic-ref" {
				want = TaskRefOther
			}
			if err != nil || observation != want {
				t.Fatalf("ref = %s %v, want %s", observation, err, want)
			}
		})
	}
}
