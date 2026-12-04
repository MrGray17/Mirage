//go:build linux

package gitcommit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Independent adversarial probe: mutate refs after the final freshness check,
// at the last caller-controlled point before Git's transaction starts.
func TestAuditLateRefSubstitution(t *testing.T) {
	for _, attack := range []string{"base-moved", "target-created", "target-symref"} {
		t.Run(attack, func(t *testing.T) {
			f, artifact, target := localTaskFixture(t)
			root := f.repository.Root()
			err := PublishLocalTask(context.Background(), f.repository, artifactManifest, artifact, target,
				func() error { return nil }, func() error {
					switch attack {
					case "base-moved":
						runArtifactGit(t, root, "update-ref", f.repository.HeadRef(), artifact.CommitOID())
					case "target-created":
						runArtifactGit(t, root, "update-ref", target, artifact.base)
					case "target-symref":
						runArtifactGit(t, root, "symbolic-ref", target, "refs/heads/audit-victim")
					}
					return nil
				})
			if attack != "target-symref" && err == nil {
				t.Fatal("late substitution accepted")
			}
			if attack == "base-moved" {
				if _, err := os.Stat(filepath.Join(root, ".git", target)); !os.IsNotExist(err) {
					t.Fatal("target created despite changed base")
				}
				if runArtifactGit(t, root, "rev-parse", f.repository.HeadRef()) != artifact.commit {
					t.Fatal("concurrent base update overwritten")
				}
			}
			if attack == "target-created" && runArtifactGit(t, root, "rev-parse", target) != artifact.base {
				t.Fatal("preexisting target overwritten")
			}
			if attack == "target-symref" {
				if _, victimErr := os.Lstat(filepath.Join(root, ".git/refs/heads/audit-victim")); !os.IsNotExist(victimErr) {
					t.Fatal("symref victim created")
				}
				victimErr := exec.Command("git", "-C", root, "show-ref", "--verify", "--quiet", "refs/heads/audit-victim").Run()
				exit, ok := victimErr.(*exec.ExitError)
				if !ok || exit.ExitCode() != 1 {
					t.Fatalf("victim must remain absent in all ref storage: %v", victimErr)
				}
				targetBytes, readErr := os.ReadFile(filepath.Join(root, ".git", target))
				if readErr != nil {
					t.Fatal(readErr)
				}
				// This race requires a writer in trusted .git, outside the supported
				// threat model. Git versions may refuse or replace a dangling symref.
				// Neither result may dereference it or introduce unauthorized bytes.
				if string(targetBytes) == artifact.commit+"\n" {
					t.Log("dangling target symref replaced with exact authorized direct ref; victim untouched")
				} else if err != nil && string(targetBytes) == "ref: refs/heads/audit-victim\n" {
					t.Log("dangling target symref refused; victim untouched")
				} else {
					t.Fatalf("unexpected target after dangling-symref race: %q; publication error: %v", targetBytes, err)
				}
			}
		})
	}
}
