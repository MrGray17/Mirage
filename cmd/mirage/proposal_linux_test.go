//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestExternalProposalPreviewApprovalAndConflict(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	target := filepath.Join(root, "note.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := proposalRequest{Mode: "preview", File: "note.txt", Content: "after\n"}
	preview, err := processProposal(context.Background(), root, request)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Outcome != "PREVIEW" || !strings.Contains(preview.Preview.Diff, "+ \"after\\n\"") {
		t.Fatalf("preview = %#v", preview)
	}
	unchanged, err := os.ReadFile(target)
	if err != nil || string(unchanged) != "before\n" {
		t.Fatalf("preview changed file: %q %v", unchanged, err)
	}
	request.Mode = "apply"
	request.BeforeSHA256 = preview.Preview.BeforeSHA256
	request.AfterSHA256 = preview.Preview.AfterSHA256
	request.PlanHash = preview.Preview.PlanHash
	if _, err := processProposal(context.Background(), root, request); err == nil {
		t.Fatal("missing approval accepted")
	}
	request.Approved = true
	request.Content = "other\n"
	if _, err := processProposal(context.Background(), root, request); err == nil {
		t.Fatal("different content accepted")
	}
	request.Content = "after\n"
	if err := os.WriteFile(target, []byte("someone else\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := processProposal(context.Background(), root, request); err == nil {
		t.Fatal("stale source accepted")
	}
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	committed, err := processProposal(context.Background(), root, request)
	if err != nil {
		t.Fatal(err)
	}
	if committed.Outcome != "COMMITTED" {
		t.Fatalf("outcome = %s", committed.Outcome)
	}
	actual, err := os.ReadFile(target)
	if err != nil || string(actual) != "after\n" {
		t.Fatalf("commit = %q %v", actual, err)
	}
}

func TestMCPExternalProposalRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	session := connectMCPTestClient(t, newMirageMCPServer(func([]string, io.Writer, io.Writer) error { return errors.New("unexpected legacy runner") }))
	arguments := map[string]any{"file": "note.txt", "content": "two\n", "workspace": root}
	response, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_preview_proposal", Arguments: arguments})
	if err != nil || response.IsError {
		t.Fatalf("preview: %#v %v", response, err)
	}
	encoded, err := json.Marshal(response.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var preview proposalResult
	if err := json.Unmarshal(encoded, &preview); err != nil {
		t.Fatal(err)
	}
	arguments["approved"] = true
	arguments["before_sha256"] = preview.Preview.BeforeSHA256
	arguments["after_sha256"] = preview.Preview.AfterSHA256
	arguments["plan_hash"] = preview.Preview.PlanHash
	response, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: arguments})
	if err != nil || response.IsError {
		t.Fatalf("apply: %#v %v", response, err)
	}
	encoded, err = json.Marshal(response.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var applied proposalResult
	if err := json.Unmarshal(encoded, &applied); err != nil || applied.Outcome != "COMMITTED" {
		t.Fatalf("apply result: %#v %v", applied, err)
	}
}

func TestExternalProposalRejectsUnsafeTarget(t *testing.T) {
	root := t.TempDir()
	for _, file := range []string{"../elsewhere", "/tmp/elsewhere", "a/../b", "a\\b"} {
		_, err := processProposal(context.Background(), root, proposalRequest{Mode: "preview", File: file, Content: "x"})
		if err == nil {
			t.Fatalf("accepted %q", file)
		}
	}
}

func TestExternalProposalApprovalCannotCrossWorkspaces(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, root := range []string{first, second} {
		if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("before\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	request := proposalRequest{Mode: "preview", File: "note.txt", Content: "after\n"}
	a, err := processProposal(context.Background(), first, request)
	if err != nil {
		t.Fatal(err)
	}
	b, err := processProposal(context.Background(), second, request)
	if err != nil {
		t.Fatal(err)
	}
	if a.Preview.PlanHash == b.Preview.PlanHash {
		t.Fatal("identical files in separate workspaces shared approval identity")
	}
	if !strings.Contains(a.Preview.Diff, a.Preview.Workspace) {
		t.Fatal("workspace absent from displayed diff")
	}
	request.Mode = "apply"
	request.Approved = true
	request.BeforeSHA256 = a.Preview.BeforeSHA256
	request.AfterSHA256 = a.Preview.AfterSHA256
	request.PlanHash = a.Preview.PlanHash
	if _, err := processProposal(context.Background(), second, request); err == nil {
		t.Fatal("approval for first workspace was accepted in second")
	}
	for _, root := range []string{first, second} {
		data, err := os.ReadFile(filepath.Join(root, "note.txt"))
		if err != nil || string(data) != "before\n" {
			t.Fatalf("unexpected mutation in %s: %q %v", root, data, err)
		}
	}
	if _, err := processProposal(context.Background(), first, request); err != nil {
		t.Fatalf("original approval failed in original workspace: %v", err)
	}
}

func TestOperatorReviewRealProposalRoundTrip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	target := filepath.Join(root, "note.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	request := `{"file":"note.txt","content":"after\n"}`
	if err := reviewProposal(context.Background(), runMCPProposalContext, root, strings.NewReader(request), strings.NewReader("no\n"), io.Discard, io.Discard); err == nil {
		t.Fatal("declined review succeeded")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "before\n" {
		t.Fatalf("declined proposal changed target: %q %v", data, err)
	}
	if err := reviewProposal(context.Background(), runMCPProposalContext, root, strings.NewReader(request), strings.NewReader("apply\n"), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(target)
	if err != nil || string(data) != "after\n" {
		t.Fatalf("approved proposal did not commit: %q %v", data, err)
	}
}

func TestIntegrationCheckRealPreview(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	if err := checkIntegrationPreview(context.Background(), runMCPProposalContext, parent); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("scratch cleanup: %v %v", entries, err)
	}
}
