package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestIntegrationConfigUsesAbsoluteExecutableAndScopedArguments(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "Mirage binary")
	workspace := filepath.Join(t.TempDir(), "Project Folder")
	var output bytes.Buffer
	if err := writeIntegrationConfig(&output, "mcp", executable, workspace, true); err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(output.Bytes(), &config); err != nil {
		t.Fatal(err)
	}
	server := config.Servers["mirage"]
	want := []string{"mcp", "--workspace", workspace, "--preview-only"}
	if server.Type != "stdio" || server.Command != executable || !reflect.DeepEqual(server.Args, want) {
		t.Fatalf("wrong config: %+v", server)
	}
	output.Reset()
	if err := writeIntegrationConfig(&output, "codex", executable, workspace, true); err != nil || !strings.Contains(output.String(), "[mcp_servers.mirage]") || !strings.Contains(output.String(), "--preview-only") {
		t.Fatalf("Codex output: %q %v", output.String(), err)
	}
	output.Reset()
	if err := writeIntegrationConfig(&output, "opencode", executable, workspace, true); err != nil || !json.Valid(output.Bytes()) {
		t.Fatalf("OpenCode output: %q %v", output.String(), err)
	}
	for _, tc := range []struct {
		client    string
		exec      string
		workspace string
	}{
		{"unknown", executable, workspace},
		{"mcp", "mirage", workspace},
		{"mcp", executable, ""},
	} {
		if err := writeIntegrationConfig(io.Discard, tc.client, tc.exec, tc.workspace, true); err == nil {
			t.Fatalf("accepted invalid configuration: %+v", tc)
		}
	}
}

func TestOperatorReviewRequiresConfirmationAndReusesExactPreview(t *testing.T) {
	workspace := t.TempDir()
	digest := "sha256:" + strings.Repeat("a", 64)
	before := "sha256:" + strings.Repeat("b", 64)
	plan := "sha256:" + strings.Repeat("c", 64)
	for _, answer := range []string{"", "no\n", "apply", "apply\n", "apply\r\n"} {
		t.Run(answer, func(t *testing.T) {
			var calls []proposalRequest
			var diagnostic, output bytes.Buffer
			runner := func(_ context.Context, args []string, in io.Reader, out, _ io.Writer) error {
				if !reflect.DeepEqual(args, []string{"propose", "--workspace", workspace}) {
					return errors.New("unexpected workspace")
				}
				var request proposalRequest
				if err := json.NewDecoder(in).Decode(&request); err != nil {
					return err
				}
				calls = append(calls, request)
				outcome := "PREVIEW"
				if request.Mode == "apply" {
					if !strings.Contains(diagnostic.String(), "reviewed diff") || !request.Approved || request.BeforeSHA256 != before || request.AfterSHA256 != digest || request.PlanHash != plan {
						return errors.New("approval was not bound to displayed preview")
					}
					outcome = "COMMITTED"
				}
				return json.NewEncoder(out).Encode(proposalResult{
					Schema: "mirage.external-proposal/v1", Outcome: outcome, Source: "caller-supplied-content",
					Preview: editPreviewSummary{Schema: "mirage.edit-preview/v1", Workspace: workspace, File: "note.txt", BeforeSHA256: before, AfterSHA256: digest, PlanHash: plan, Diff: "reviewed diff"},
				})
			}
			err := reviewProposal(context.Background(), runner, workspace, strings.NewReader(`{"file":"note.txt","content":"new"}`), strings.NewReader(answer), &output, &diagnostic)
			approved := answer == "apply\n" || answer == "apply\r\n"
			if !approved {
				if err == nil || len(calls) != 1 || output.Len() != 0 {
					t.Fatalf("unapproved proposal reached apply: calls=%v err=%v", calls, err)
				}
				return
			}
			if err != nil || len(calls) != 2 || calls[0].Mode != "preview" || calls[1].Mode != "apply" || calls[1].File != calls[0].File || calls[1].Content != calls[0].Content {
				t.Fatalf("bad round trip: calls=%v err=%v", calls, err)
			}
		})
	}
}

func TestIntegrationCheckIsPreviewOnlyAndCleansScratch(t *testing.T) {
	for _, mutate := range []bool{false, true} {
		t.Run(fmt.Sprint(mutate), func(t *testing.T) {
			parent := t.TempDir()
			runner := func(_ context.Context, args []string, in io.Reader, out, _ io.Writer) error {
				if len(args) != 3 || args[0] != "propose" || args[1] != "--workspace" {
					return errors.New("unexpected invocation")
				}
				var request proposalRequest
				if err := json.NewDecoder(in).Decode(&request); err != nil {
					return err
				}
				if request.Mode != "preview" || request.Approved {
					return errors.New("readiness check attempted a commit")
				}
				target := filepath.Join(args[2], request.File)
				before, err := os.ReadFile(target)
				if err != nil {
					return err
				}
				if mutate {
					if err := os.WriteFile(target, []byte(request.Content), 0o600); err != nil {
						return err
					}
				}
				return json.NewEncoder(out).Encode(proposalResult{
					Schema: "mirage.external-proposal/v1", Outcome: "PREVIEW", Source: "caller-supplied-content",
					Preview: editPreviewSummary{Schema: "mirage.edit-preview/v1", Workspace: args[2], File: request.File, BeforeSHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(before)), AfterSHA256: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(request.Content))), PlanHash: "sha256:" + strings.Repeat("a", 64), Diff: "review"},
				})
			}
			err := checkIntegrationPreview(context.Background(), runner, parent)
			if (err != nil) != mutate {
				t.Fatalf("mutate=%t err=%v", mutate, err)
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatalf("scratch cleanup: %v %v", entries, err)
			}
		})
	}
}
