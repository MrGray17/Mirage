package gitcommit

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestBatchTreeMatchesGitWithoutChangingRepository(t *testing.T) {
	fixture := newArtifactFixture(t, "README.md", []byte("unused\n"))
	repository := fixture.repository
	root := repository.Root()
	before := snapshotDirectory(t, root)
	modified, created := "modified\n", "created\n"
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	edits := []BatchTreeEdit{
		{Operation: tree.OperationModify, File: "README.md", Mode: 0o644, BeforeSHA256: digest("before\n"), Content: &modified},
		{Operation: tree.OperationCreate, File: "added.txt", Mode: 0o644, Content: &created},
		{Operation: tree.OperationDelete, File: "unchanged/other.txt", Mode: 0o644, BeforeSHA256: digest("other\n")},
	}
	got, err := PreviewBatchTree(repository, artifactManifest, edits)
	if err != nil {
		t.Fatal(err)
	}
	reversed := []BatchTreeEdit{edits[2], edits[0], edits[1]}
	again, err := PreviewBatchTree(repository, artifactManifest, reversed)
	if err != nil || got != again {
		t.Fatalf("nondeterministic tree: %s %s %v", got, again, err)
	}
	if !reflect.DeepEqual(before, snapshotDirectory(t, root)) {
		t.Fatal("preview modified real Git or workspace")
	}
	writeArtifactFile(t, root, "README.md", []byte(modified))
	writeArtifactFile(t, root, "added.txt", []byte(created))
	if err := os.Remove(filepath.Join(root, "unchanged", "other.txt")); err != nil {
		t.Fatal(err)
	}
	runArtifactGit(t, root, "add", "-A")
	want := runArtifactGit(t, root, "write-tree")
	if got != want {
		t.Fatalf("candidate %s differs from Git %s", got, want)
	}
	if _, err := PreviewBatchTree(repository, artifactManifest, edits); err == nil {
		t.Fatal("stale repository accepted")
	}
}

func TestBatchTreeRejectsInvalidEffects(t *testing.T) {
	fixture := newArtifactFixture(t, "README.md", []byte("unused\n"))
	content := "new\n"
	for _, file := range []string{"README.md", "missing/a.txt", ".git/config", "../outside", "readme.md"} {
		_, err := PreviewBatchTree(fixture.repository, artifactManifest, []BatchTreeEdit{
			{Operation: tree.OperationCreate, File: file, Mode: 0o644, Content: &content},
		})
		if err == nil {
			t.Fatalf("accepted create %q", file)
		}
	}
}
