//go:build linux

package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func batchFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, contents := range map[string]string{"a.txt": "old\n", "b.txt": "delete\n", ".env": "secret\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func batchContent(value string) *string { return &value }

func TestBatchPreviewExactEffectsAndDeterminism(t *testing.T) {
	root := batchFixture(t)
	changes := []batchChange{
		{Operation: tree.OperationModify, File: "a.txt", Content: batchContent("new\n")},
		{Operation: tree.OperationDelete, File: "b.txt"},
		{Operation: tree.OperationCreate, File: "c.txt", Content: batchContent("")},
	}
	first, err := previewBatch(context.Background(), root, batchRequest{Changes: changes})
	if err != nil {
		t.Fatal(err)
	}
	changes[0], changes[2] = changes[2], changes[0]
	second, err := previewBatch(context.Background(), root, batchRequest{Changes: changes})
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("non-deterministic preview: %+v %+v %v", first, second, err)
	}
	if first.ApplyAvailable || first.Outcome != "PREVIEW" || len(first.Effects) != 3 ||
		first.Effects[0].BeforeSHA256 != batchTextDigest("old\n") || first.Effects[0].AfterSHA256 != batchTextDigest("new\n") ||
		first.Effects[1].AfterSHA256 != "" || first.Effects[2].BeforeSHA256 != "" || first.Effects[2].AfterSHA256 != batchTextDigest("") {
		t.Fatalf("incorrect effects: %+v", first)
	}
	for name, expected := range map[string]string{"a.txt": "old\n", "b.txt": "delete\n", ".env": "secret\n"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != expected {
			t.Fatalf("preview changed %s: %q %v", name, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "c.txt")); !os.IsNotExist(err) {
		t.Fatal("preview created a file")
	}
	other, err := previewBatch(context.Background(), batchFixture(t), batchRequest{Changes: changes})
	if err != nil || other.PlanHash == first.PlanHash {
		t.Fatal("plan not bound to workspace")
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale, err := previewBatch(context.Background(), root, batchRequest{Changes: changes})
	if err != nil || stale.PlanHash == first.PlanHash {
		t.Fatal("plan not bound to source baseline")
	}
}

func TestBatchPreviewRejectsUnsafeEffects(t *testing.T) {
	root := batchFixture(t)
	create := func(file string) batchChange {
		return batchChange{Operation: tree.OperationCreate, File: file, Content: batchContent("text")}
	}
	for _, changes := range [][]batchChange{
		nil,
		{create("../escape")},
		{create(".git/config")},
		{create(".env.local")},
		{create(".mirage-commit-stage")},
		{create("a.txt")},
		{create("A.TXT")},
		{create("missing/child")},
		{create("new"), create("new/child")},
		{create("new"), create("NEW")},
		{{Operation: tree.OperationDelete, File: "b.txt", Content: batchContent("")}},
		{{Operation: tree.OperationModify, File: "a.txt", Content: batchContent("old\n")}},
		{{Operation: tree.OperationModify, File: "a.txt"}},
		{{Operation: tree.OperationModify, File: ".env", Content: batchContent("changed")}},
		{{Operation: tree.OperationCreate, File: "big", Content: batchContent(strings.Repeat("x", maxMCPProposalBytes+1))}},
		{{Operation: tree.OperationCreate, File: "review", Content: batchContent(strings.Repeat("x", maxProposalReviewBytes))}},
	} {
		if _, err := previewBatch(context.Background(), root, batchRequest{Changes: changes}); err == nil {
			t.Fatalf("accepted unsafe changes: %+v", changes)
		}
	}
	if err := os.Symlink("a.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := previewBatch(context.Background(), root, batchRequest{Changes: []batchChange{create("new")}}); err == nil {
		t.Fatal("accepted unsafe baseline")
	}
}

func TestBatchPreviewMCPRealScopedRoundTrip(t *testing.T) {
	root := batchFixture(t)
	session := connectMCPTestClient(t, newMirageMCPServerForMode(func(context.Context, []string, io.Writer, io.Writer) error {
		t.Error("unexpected local model runner")
		return context.Canceled
	}, runMCPProposalContext, root, true))
	args := map[string]any{"changes": []map[string]any{{"operation": "CREATE", "file": "new.txt", "content": "text"}}}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_preview_batch", Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("preview: %v %v", result, err)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var preview batchPreview
	if err := json.Unmarshal(data, &preview); err != nil || preview.ApplyAvailable || len(preview.Effects) != 1 {
		t.Fatalf("invalid preview: %+v %v", preview, err)
	}
	args["workspace"] = t.TempDir()
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_preview_batch", Arguments: args})
	if err != nil || !result.IsError {
		t.Fatalf("scope override not rejected: %v %v", result, err)
	}
}
