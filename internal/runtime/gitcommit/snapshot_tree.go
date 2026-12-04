package gitcommit

import (
	"bytes"
	"errors"
	"path"
	"sort"
	"strings"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

type snapshotDirectoryNode struct {
	files []treeEntry
	dirs  map[string]*snapshotDirectoryNode
}

// SnapshotTreeOID converts a bounded trusted regular-file snapshot to the
// canonical Git SHA-1 tree identity. It never reads or writes Git storage.
// The executable bit is Git's only regular-file permission distinction.
// Reject extra empty directories: they cannot be represented in a Git tree.
func SnapshotTreeOID(snapshot *tree.Snapshot) (string, error) {
	if snapshot == nil || tree.ValidateBaseline(snapshot) != nil {
		return "", errors.New("unsupported validation snapshot")
	}
	root := &snapshotDirectoryNode{dirs: make(map[string]*snapshotDirectoryNode)}
	directories := map[string]*snapshotDirectoryNode{".": root}
	for _, entry := range snapshot.Entries() {
		name := strings.TrimPrefix(entry.Resource, "/workspace/")
		if name == entry.Resource || !validBatchTreePath(name) {
			return "", errors.New("unsupported Git snapshot resource")
		}
		parent := directories[path.Dir(name)]
		if parent == nil {
			return "", errors.New("snapshot parent directory missing")
		}
		base := path.Base(name)
		switch entry.Kind {
		case tree.KindDirectory:
			node := &snapshotDirectoryNode{dirs: make(map[string]*snapshotDirectoryNode)}
			parent.dirs[base] = node
			directories[name] = node
		case tree.KindFile:
			mode := "100644"
			if entry.Mode&0o111 != 0 {
				mode = "100755"
			}
			oid, _, err := canonicalObject("blob", entry.Content())
			if err != nil {
				return "", err
			}
			parent.files = append(parent.files, treeEntry{mode: []byte(mode), name: []byte(base), oid: oid})
		default:
			return "", errors.New("nonregular snapshot entry")
		}
	}
	return hashSnapshotDirectory(root, true)
}

func hashSnapshotDirectory(node *snapshotDirectoryNode, root bool) (string, error) {
	entries := append([]treeEntry(nil), node.files...)
	for name, child := range node.dirs {
		oid, err := hashSnapshotDirectory(child, false)
		if err != nil {
			return "", err
		}
		entries = append(entries, treeEntry{mode: []byte("40000"), name: []byte(name), oid: oid})
	}
	if len(entries) == 0 && !root {
		return "", errors.New("empty directory is outside exact Git validation scope")
	}
	sort.Slice(entries, func(i, j int) bool {
		return bytes.Compare(treeSortName(entries[i]), treeSortName(entries[j])) < 0
	})
	data, err := encodeTree(entries)
	if err != nil {
		return "", err
	}
	oid, _, err := canonicalObject("tree", data)
	return oid, err
}
