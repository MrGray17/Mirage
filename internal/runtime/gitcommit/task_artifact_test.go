package gitcommit

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestTaskArtifactDeterministicObjectsAndNoRealMutation(t *testing.T) {
	f := newArtifactFixture(t, "README.md", []byte("unused\n"))
	before := snapshotDirectory(t, f.repository.Root())
	modified, added := "changed\n", "changed\n"
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	edits := []BatchTreeEdit{
		{Operation: tree.OperationModify, File: "README.md", Mode: 0o644, BeforeSHA256: digest("before\n"), Content: &modified},
		{Operation: tree.OperationCreate, File: "new.txt", Mode: 0o644, Content: &added},
		{Operation: tree.OperationDelete, File: "unchanged/other.txt", Mode: 0o644, BeforeSHA256: digest("other\n")},
	}
	a, err := ConstructTaskArtifact(f.repository, artifactManifest, edits, f.repository.CapturedAt())
	if err != nil {
		t.Fatal(err)
	}
	b, err := ConstructTaskArtifact(f.repository, artifactManifest, []BatchTreeEdit{edits[2], edits[0], edits[1]}, f.repository.CapturedAt())
	if err != nil || a.CommitOID() != b.CommitOID() || a.TreeOID() != b.TreeOID() {
		t.Fatalf("artifact mismatch: %v", err)
	}
	objects := make(map[string]bool)
	err = a.VisitObjects(func(kind, oid string, data []byte) error {
		expected, _, err := canonicalObject(kind, data)
		if err != nil || expected != oid || objects[oid] {
			t.Fatal("invalid or repeated derived object")
		}
		objects[oid] = true
		if len(data) > 0 {
			data[0] ^= 1
		}
		return nil
	})
	if err != nil || !objects[a.CommitOID()] || !objects[a.TreeOID()] {
		t.Fatalf("incomplete artifact: %v", err)
	}
	if err := a.VisitObjects(func(kind, oid string, data []byte) error {
		expected, _, err := canonicalObject(kind, data)
		if err != nil || expected != oid {
			t.Fatal("visitor altered immutable artifact")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshotDirectory(t, f.repository.Root())) {
		t.Fatal("construction changed original repository")
	}
}
