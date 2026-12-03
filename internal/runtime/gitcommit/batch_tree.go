package gitcommit

import (
	"bytes"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

// BatchTreeEdit describes candidate content only. It carries no permission.
type BatchTreeEdit struct {
	Operation    tree.Operation
	File         string
	BeforeSHA256 string
	Mode         uint32
	Content      *string
}

type batchLeaf struct {
	operation tree.Operation
	oldOID    string
	newOID    string
	mode      string
}

type batchNode struct {
	children map[string]*batchNode
	leaf     *batchLeaf
}

// PreviewBatchTree derives the Git tree object ID in memory without writing
// objects, index, refs or working-tree files. The caller must separately
// establish policy, approval, final freshness and publication authority.
// Existing parent trees only; Git cannot represent empty directories.
func PreviewBatchTree(repository *gitbinding.Binding, manifest string, edits []BatchTreeEdit) (string, error) {
	return buildBatchTree(repository, manifest, edits, nil)
}

// The optional sink receives only derived canonical objects. It must not
// publish anything to the real repository during construction.
func buildBatchTree(repository *gitbinding.Binding, manifest string, edits []BatchTreeEdit, sink func(objectRecord) error) (string, error) {
	if repository == nil || len(edits) == 0 || len(edits) > 16 {
		return "", errors.New("invalid bounded Git batch")
	}
	if err := repository.Revalidate(manifest); err != nil {
		return "", err
	}
	root := &batchNode{children: make(map[string]*batchNode)}
	seen := make(map[string]bool)
	total := 0
	for _, edit := range edits {
		if !validBatchTreePath(edit.File) || seen[strings.ToLower(edit.File)] {
			return "", errors.New("invalid or duplicate Git batch path")
		}
		seen[strings.ToLower(edit.File)] = true
		leaf := &batchLeaf{operation: edit.Operation, mode: "100644"}
		if edit.Mode == 0o755 {
			leaf.mode = "100755"
		} else if edit.Mode != 0o644 {
			return "", errors.New("Git batch requires regular 0644 or 0755 mode")
		}
		switch edit.Operation {
		case tree.OperationCreate:
			if edit.BeforeSHA256 != "" || edit.Content == nil || edit.Mode != 0o644 {
				return "", errors.New("invalid Git create")
			}
		case tree.OperationModify, tree.OperationDelete:
			if (edit.Operation == tree.OperationModify) != (edit.Content != nil) {
				return "", errors.New("invalid Git modify or delete")
			}
			blob, err := repository.BindTrackedBlob(manifest, "/workspace/"+edit.File, edit.BeforeSHA256, edit.Mode == 0o755)
			if err != nil {
				return "", err
			}
			leaf.oldOID = blob.ObjectID()
		default:
			return "", errors.New("unsupported Git batch operation")
		}
		if edit.Content != nil {
			content := *edit.Content
			if len(content) > 256<<10-total || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
				return "", errors.New("Git batch exceeds text budget")
			}
			total += len(content)
			oid, _, err := canonicalObject("blob", []byte(content))
			if err != nil || oid == leaf.oldOID {
				return "", errors.New("invalid or unchanged Git blob")
			}
			if sink != nil {
				if err := sink(objectRecord{kind: "blob", oid: oid, data: []byte(content)}); err != nil {
					return "", err
				}
			}
			leaf.newOID = oid
		}
		node := root
		for _, part := range strings.Split(edit.File, "/") {
			if node.leaf != nil {
				return "", errors.New("overlapping Git batch paths")
			}
			for existing := range node.children {
				if existing != part && strings.EqualFold(existing, part) {
					return "", errors.New("case-ambiguous Git batch paths")
				}
			}
			if node.children[part] == nil {
				node.children[part] = &batchNode{children: make(map[string]*batchNode)}
			}
			node = node.children[part]
		}
		if node.leaf != nil || len(node.children) != 0 {
			return "", errors.New("overlapping Git batch paths")
		}
		node.leaf = leaf
	}
	budget := int64(maxTreeTraversal)
	oid, _, err := previewTreeNode(repository, manifest, repository.HeadTree(), root, &budget, sink)
	if err != nil {
		return "", err
	}
	if err := repository.Revalidate(manifest); err != nil {
		return "", err
	}
	return oid, nil
}

func validBatchTreePath(name string) bool {
	if !utf8.ValidString(name) || !fs.ValidPath(name) || name == "." || len(name) > 4085 ||
		strings.ContainsAny(name, ":\\") || strings.Count(name, "/") >= 32 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.EqualFold(part, ".git") || strings.TrimRight(part, " .") != part {
			return false
		}
	}
	for _, ch := range name {
		if unicode.IsControl(ch) {
			return false
		}
	}
	return true
}

func previewTreeNode(repository *gitbinding.Binding, manifest, oid string, node *batchNode, budget *int64, sink func(objectRecord) error) (string, bool, error) {
	if *budget <= 0 {
		return "", false, errors.New("Git tree traversal budget exhausted")
	}
	raw, err := repository.ReadObject(manifest, "tree", oid, *budget)
	if err != nil {
		return "", false, err
	}
	*budget -= int64(len(raw))
	entries, err := parseTree(raw)
	if err != nil {
		return "", false, err
	}
	byName := make(map[string]treeEntry, len(entries))
	for _, entry := range entries {
		name := string(entry.name)
		if _, exists := byName[name]; exists {
			return "", false, errors.New("duplicate base tree entry")
		}
		byName[name] = entry
	}
	names := make([]string, 0, len(node.children))
	for name := range node.children {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		child := node.children[name]
		entry, exists := byName[name]
		for existing := range byName {
			if existing != name && strings.EqualFold(existing, name) {
				return "", false, errors.New("case-ambiguous base tree entry")
			}
		}
		if child.leaf == nil {
			if !exists || string(entry.mode) != "40000" {
				return "", false, errors.New("Git batch parent must be an existing tree")
			}
			childOID, empty, err := previewTreeNode(repository, manifest, entry.oid, child, budget, sink)
			if err != nil {
				return "", false, err
			}
			if empty {
				delete(byName, name)
			} else {
				entry.oid = childOID
				byName[name] = entry
			}
			continue
		}
		leaf := child.leaf
		if leaf.operation == tree.OperationCreate {
			if exists {
				return "", false, errors.New("Git create target exists")
			}
		} else if !exists || string(entry.mode) != leaf.mode || entry.oid != leaf.oldOID {
			return "", false, errors.New("Git base leaf differs from reviewed input")
		}
		if leaf.operation == tree.OperationDelete {
			delete(byName, name)
		} else {
			byName[name] = treeEntry{mode: []byte(leaf.mode), name: []byte(name), oid: leaf.newOID}
		}
	}
	updated := make([]treeEntry, 0, len(byName))
	for _, entry := range byName {
		updated = append(updated, entry)
	}
	sort.Slice(updated, func(i, j int) bool {
		return bytes.Compare(treeSortName(updated[i]), treeSortName(updated[j])) < 0
	})
	encoded, err := encodeTree(updated)
	if err != nil {
		return "", false, err
	}
	next, _, err := canonicalObject("tree", encoded)
	if err == nil && sink != nil && (len(updated) != 0 || oid == repository.HeadTree()) {
		err = sink(objectRecord{kind: "tree", oid: next, data: encoded})
	}
	return next, len(updated) == 0, err
}

func treeSortName(entry treeEntry) []byte {
	if string(entry.mode) == "40000" {
		return append(append([]byte(nil), entry.name...), '/')
	}
	return entry.name
}
