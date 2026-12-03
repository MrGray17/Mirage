package gitcommit

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
)

// ReadTaskBaseTree binds an original task's single parent and tree to the
// currently captured candidate commit. No Git mutation is performed.
func ReadTaskBaseTree(repository *gitbinding.Binding, manifest, originalCommit, originalParent, candidateTree string) (string, error) {
	if repository == nil || repository.HeadCommit() != originalCommit || repository.HeadTree() != candidateTree ||
		!validOID(originalParent) {
		return "", errors.New("current HEAD is not the exact published task")
	}
	data, err := repository.ReadObject(manifest, "commit", originalCommit, maxBaseCommitBytes)
	if err != nil {
		return "", err
	}
	prefix := []byte("tree " + candidateTree + "\nparent " + originalParent + "\n")
	if !bytes.HasPrefix(data, prefix) || bytes.HasPrefix(data[len(prefix):], []byte("parent ")) {
		return "", errors.New("published task commit parent differs")
	}
	parent, err := repository.ReadObject(manifest, "commit", originalParent, maxBaseCommitBytes)
	if err != nil {
		return "", err
	}
	first, _, ok := strings.Cut(string(parent), "\n")
	base, found := strings.CutPrefix(first, "tree ")
	if !ok || !found || !validOID(base) {
		return "", errors.New("invalid original base tree")
	}
	return base, nil
}

// ReadTaskBaseFile returns the exact historical bytes only if the path,
// regular Git mode and SHA-256 match the reviewed original effect.
func ReadTaskBaseFile(repository *gitbinding.Binding, manifest, treeOID, file, digest string, mode uint32) ([]byte, error) {
	if repository == nil || !validOID(treeOID) || !validBatchTreePath(file) || path.Clean(file) != file {
		return nil, errors.New("invalid historical task file")
	}
	parts := strings.Split(file, "/")
	for index, part := range parts {
		raw, err := repository.ReadObject(manifest, "tree", treeOID, maxTreeTraversal)
		if err != nil {
			return nil, err
		}
		entries, err := parseTree(raw)
		if err != nil {
			return nil, err
		}
		var found *treeEntry
		for _, entry := range entries {
			if string(entry.name) == part {
				if found != nil {
					return nil, errors.New("ambiguous historical Git tree")
				}
				copy := entry
				found = &copy
			}
		}
		if found == nil {
			return nil, errors.New("historical task path missing")
		}
		if index < len(parts)-1 {
			if string(found.mode) != "40000" {
				return nil, errors.New("historical path parent is not a tree")
			}
			treeOID = found.oid
			continue
		}
		want := "100644"
		if mode == 0o755 {
			want = "100755"
		} else if mode != 0o644 {
			return nil, errors.New("unsupported historical regular-file mode")
		}
		if string(found.mode) != want {
			return nil, errors.New("historical Git file mode differs")
		}
		content, err := repository.ReadObject(manifest, "blob", found.oid, 4<<20)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("sha256:%x", sha256.Sum256(content)) != digest {
			return nil, errors.New("historical bytes differ from reviewed digest")
		}
		return content, nil
	}
	return nil, errors.New("empty historical path")
}
