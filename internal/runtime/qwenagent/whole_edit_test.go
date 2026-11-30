package qwenagent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWholeFileEditPreservesFinalNewlineAndEvidence(t *testing.T) {
	workspace := t.TempDir()
	target := filepath.Join(workspace, "README.md")
	if err := os.WriteFile(target, []byte("Status: draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	socket, closeServer := responseServer(t, []string{`{"content":"Status: ready"}`})
	defer closeServer()
	var output strings.Builder
	err := Run(context.Background(), Config{
		Workspace: workspace, TargetPath: "README.md", BrokerSocket: socket,
		Model: "qwen2.5-coder:1.5b", Task: "Set status to ready", WholeFileEdit: true,
		ExactReplacementsOnly: true, Output: &output,
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "Status: ready\n" {
		t.Fatalf("edited file = %q, %v", content, err)
	}
	if _, err := ParseCompletedActions(output.String()); err != nil {
		t.Fatalf("whole-file actions lack valid evidence: %v; %q", err, output.String())
	}
}

func TestWholeFileEditRejectsInvalidModelOutputWithoutMutation(t *testing.T) {
	workspace := t.TempDir()
	target := filepath.Join(workspace, "README.md")
	before := "Status: draft\n"
	if err := os.WriteFile(target, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	socket, closeServer := responseServer(t, []string{`{"content":"Status: ready","unexpected":true}`})
	defer closeServer()
	err := Run(context.Background(), Config{
		Workspace: workspace, TargetPath: "README.md", BrokerSocket: socket,
		Model: "qwen2.5-coder:1.5b", Task: "Set status to ready", WholeFileEdit: true,
		ExactReplacementsOnly: true,
	})
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("invalid response = %v, want protocol rejection", err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != before {
		t.Fatalf("rejected edit changed real file: %q, %v", content, err)
	}
}

func TestWholeFileEditFallsBackToExactBatchForLargerFile(t *testing.T) {
	workspace := t.TempDir()
	target := filepath.Join(workspace, "README.md")
	before := strings.Repeat("a", maxWholeFileInputBytes) + "Status: draft\n"
	if err := os.WriteFile(target, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	socket, closeServer := responseServer(t, []string{
		`{"tool":"list_files","arguments":{}}`,
		`{"tool":"read_file","arguments":{"path":"README.md"}}`,
		`{"tool":"patch_file","arguments":{"path":"README.md","mode":"batch","edits":[{"from":"Status: draft","to":"Status: ready"}]}}`,
		`{"tool":"finish","arguments":{}}`,
	})
	defer closeServer()
	err := Run(context.Background(), Config{
		Workspace: workspace, TargetPath: "README.md", BrokerSocket: socket,
		Model: "qwen2.5-coder:1.5b", Task: "Set status to ready", WholeFileEdit: true,
		ExactReplacementsOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != strings.Repeat("a", maxWholeFileInputBytes)+"Status: ready\n" {
		t.Fatalf("fallback edit = %q, %v", content, err)
	}
}
