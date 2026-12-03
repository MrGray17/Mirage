package gitcommit

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
)

// TaskArtifact holds only canonical derived objects. The unexported state
// prevents callers from substituting a different commit after review. It is
// not an approval or a capability to mutate any repository.
type TaskArtifact struct {
	base     string
	tree     string
	commit   string
	binding  string
	manifest string
	records  []objectRecord
}

const maxTaskObjectBytes = 64 << 20

func ConstructTaskArtifact(repository *gitbinding.Binding, manifest string, edits []BatchTreeEdit, created time.Time) (*TaskArtifact, error) {
	if repository == nil || created.IsZero() || created.Unix() < 1 || !created.Equal(repository.CapturedAt()) {
		return nil, errors.New("task artifact requires the captured repository and exact capture time")
	}
	a := &TaskArtifact{base: repository.HeadCommit(), binding: repository.Identity(), manifest: manifest}
	seen := make(map[string]objectRecord)
	total := 0
	add := func(record objectRecord) error {
		if old, ok := seen[record.oid]; ok {
			if old.kind != record.kind || !bytes.Equal(old.data, record.data) {
				return ErrObject
			}
			return nil
		}
		if len(record.data) > maxTaskObjectBytes-total {
			return errors.New("task object budget exceeded")
		}
		total += len(record.data)
		record.data = bytes.Clone(record.data)
		seen[record.oid] = record
		a.records = append(a.records, record)
		return nil
	}
	candidate, err := buildBatchTree(repository, manifest, edits, add)
	if err != nil {
		return nil, err
	}
	a.tree = candidate
	// No agent-supplied commit metadata, hooks, filters, shell or Git index.
	at := created.Unix()
	contents := []byte(fmt.Sprintf("tree %s\nparent %s\nauthor MIRAGE <mirage@localhost> %d +0000\ncommitter MIRAGE <mirage@localhost> %d +0000\n\nMIRAGE reviewed task\n", a.tree, a.base, at, at))
	a.commit, _, err = canonicalObject("commit", contents)
	if err != nil {
		return nil, err
	}
	if err := add(objectRecord{kind: "commit", oid: a.commit, data: contents}); err != nil {
		return nil, err
	}
	if err := repository.Revalidate(manifest); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *TaskArtifact) CommitOID() string {
	if a == nil {
		return ""
	}
	return a.commit
}

func (a *TaskArtifact) TreeOID() string {
	if a == nil {
		return ""
	}
	return a.tree
}

// VisitObjects supplies independent copies of the derived object contents in
// child-before-parent order. A visitor never acquires publication authority.
func (a *TaskArtifact) VisitObjects(visitor func(kind, oid string, data []byte) error) error {
	if a == nil || visitor == nil || !validOID(a.commit) {
		return ErrInvalidArtifact
	}
	for _, record := range a.records {
		if err := visitor(record.kind, record.oid, bytes.Clone(record.data)); err != nil {
			return err
		}
	}
	return nil
}
