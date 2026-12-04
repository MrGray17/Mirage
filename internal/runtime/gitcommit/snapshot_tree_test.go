package gitcommit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestSnapshotTreeOIDMatchesCompleteGitTree(t *testing.T) {
	f := newArtifactFixture(t, "src/a.txt", []byte("unused\n"))
	root := f.repository.Root()
	snapshot := func() *tree.Snapshot {
		t.Helper()
		s, err := tree.Scan(root, tree.ScanOptions{Exclude: func(resource string, _ tree.Kind) bool {
			return resource == "/workspace/.git"
		}})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	oid, err := SnapshotTreeOID(snapshot())
	if err != nil || oid != f.repository.HeadTree() {
		t.Fatalf("snapshot tree = %s %v, want %s", oid, err, f.repository.HeadTree())
	}
	writeArtifactFile(t, root, "extra.txt", []byte("untracked\n"))
	oid, err = SnapshotTreeOID(snapshot())
	if err != nil || oid == f.repository.HeadTree() {
		t.Fatal("untracked content did not change tree identity")
	}
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SnapshotTreeOID(snapshot()); err == nil {
		t.Fatal("unrepresentable empty directory accepted")
	}
}
