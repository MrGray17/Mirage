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

func TestMCPFirstRunCheckExercisesCapabilitiesAndPreviewWithoutMutation(t *testing.T) {
	workspace := t.TempDir()
	const before = "before\n"
	const after = "after\n"
	if err := os.WriteFile(filepath.Join(workspace, "check.txt"), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(before)))
	afterDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(after)))
	proposalRunner := func(_ context.Context, args []string, input io.Reader, output, _ io.Writer) error {
		if !reflect.DeepEqual(args, []string{"propose", "--workspace", workspace}) {
			t.Fatalf("proposal args = %#v", args)
		}
		var request proposalRequest
		if err := json.NewDecoder(input).Decode(&request); err != nil {
			return err
		}
		if request.Mode != "preview" || request.Approved || request.File != "check.txt" || request.Content != after {
			t.Fatalf("first-run check sent unsafe request: %#v", request)
		}
		return json.NewEncoder(output).Encode(proposalResult{
			Schema: "mirage.external-proposal/v1", Outcome: "PREVIEW", Source: "caller-supplied-content",
			Preview: editPreviewSummary{
				Schema: "mirage.edit-preview/v1", Workspace: workspace, File: "check.txt",
				BeforeSHA256: beforeDigest, AfterSHA256: afterDigest,
				PlanHash: "sha256:" + strings.Repeat("a", 64), Diff: "verified diff",
			},
		})
	}
	server := newMirageMCPServerForMode(
		func(context.Context, []string, io.Writer, io.Writer) error { return nil },
		proposalRunner, workspace, false,
	)
	session := connectMCPTestClient(t, server)
	if err := checkMCPPreview(context.Background(), session, workspace, before, after); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(filepath.Join(workspace, "check.txt"))
	if err != nil || string(actual) != before {
		t.Fatalf("scratch file changed: %q %v", actual, err)
	}
}

func TestMCPFirstRunCheckRejectsMutationDuringPreview(t *testing.T) {
	workspace := t.TempDir()
	const before = "before\n"
	const after = "after\n"
	target := filepath.Join(workspace, "check.txt")
	if err := os.WriteFile(target, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(before)))
	afterDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(after)))
	proposalRunner := func(_ context.Context, _ []string, input io.Reader, output, _ io.Writer) error {
		var request proposalRequest
		if err := json.NewDecoder(input).Decode(&request); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(after), 0o600); err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(proposalResult{
			Schema: "mirage.external-proposal/v1", Outcome: "PREVIEW", Source: "caller-supplied-content",
			Preview: editPreviewSummary{
				Schema: "mirage.edit-preview/v1", Workspace: workspace, File: "check.txt",
				BeforeSHA256: beforeDigest, AfterSHA256: afterDigest,
				PlanHash: "sha256:" + strings.Repeat("a", 64), Diff: "verified diff",
			},
		})
	}
	server := newMirageMCPServerForMode(
		func(context.Context, []string, io.Writer, io.Writer) error { return nil },
		proposalRunner, workspace, false,
	)
	session := connectMCPTestClient(t, server)
	if err := checkMCPPreview(context.Background(), session, workspace, before, after); err == nil || !strings.Contains(err.Error(), "changed the scratch project") {
		t.Fatalf("check accepted a mutating preview: %v", err)
	}
}

func TestParseAgentPluginRegistration(t *testing.T) {
	tests := []struct {
		name       string
		agent      string
		output     string
		registered bool
		version    string
		wantErr    bool
	}{
		{name: "codex installed", agent: "codex", output: "{\"installed\":[{\"pluginId\":\"mirage@mirage-marketplace\",\"version\":\"1.4.4\",\"enabled\":true}]}", registered: true, version: "1.4.4"},
		{name: "codex disabled", agent: "codex", output: "{\"installed\":[{\"pluginId\":\"mirage@mirage-marketplace\",\"version\":\"1.4.4\",\"enabled\":false}]}"},
		{name: "codex unknown state", agent: "codex", output: "{\"installed\":[{\"pluginId\":\"mirage@mirage-marketplace\",\"version\":\"1.4.4\"}]}", wantErr: true},
		{name: "codex missing", agent: "codex", output: "{\"installed\":[]}"},
		{name: "claude installed", agent: "claude", output: "[{\"id\":\"mirage@mirage-marketplace\",\"enabled\":true,\"version\":\"1.4.4\",\"scope\":\"user\"}]", registered: true, version: "1.4.4"},
		{name: "claude disabled", agent: "claude", output: "[{\"id\":\"mirage@mirage-marketplace\",\"enabled\":false,\"version\":\"1.4.4\"}]"},
		{name: "claude conflicting", agent: "claude", output: "[{\"id\":\"mirage@mirage-marketplace\",\"enabled\":true,\"version\":\"1.4.4\"},{\"id\":\"mirage@mirage-marketplace\",\"enabled\":true,\"version\":\"1.4.5\"}]", wantErr: true},
		{name: "claude missing", agent: "claude", output: "[]"},
		{name: "opencode installed", agent: "opencode", output: "mirage enabled github:MrGray17/Mirage#v1.4.4::path:integrations/opencode-plugin", registered: true, version: "1.4.4"},
		{name: "opencode 2.4.3 real inventory", agent: "opencode", output: "ID VERSION SOURCE\nmirage 5ee0faa github:MrGray17/Mirage#v1.5.0-beta.1::path:integrations/opencode-plugin\n", registered: true, version: "1.5.0-beta.1"},
		{name: "opencode invalid revision", agent: "opencode", output: "mirage unknown github:MrGray17/Mirage#v1.5.0-beta.1::path:integrations/opencode-plugin"},
		{name: "opencode disabled", agent: "opencode", output: "mirage disabled github:MrGray17/Mirage#v1.4.4::path:integrations/opencode-plugin"},
		{name: "opencode unrelated", agent: "opencode", output: "mirage enabled github:other/MrGray17/Mirage#v1.4.4::path:integrations/opencode-plugin"},
		{name: "bad codex json", agent: "codex", output: "not json", wantErr: true},
		{name: "unknown", agent: "cursor", output: "mirage", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			registered, version, err := parseAgentPluginRegistration(test.agent, []byte(test.output))
			if (err != nil) != test.wantErr || registered != test.registered || version != test.version {
				t.Fatalf("registered=%t version=%q err=%v", registered, version, err)
			}
		})
	}
}

func TestIntegrationCheckHelpAndAgentValidation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := runIntegrationCheck([]string{"--help"}, &stdout, &stderr); err != nil ||
		stderr.Len() != 0 ||
		!strings.Contains(stdout.String(), "--agent codex|claude|opencode|auto") ||
		!strings.Contains(stdout.String(), "real MCP stdio handshake") {
		t.Fatalf("check help = %q err=%v", stdout.String(), err)
	}
	stdout.Reset()
	if err := runIntegrationCheck([]string{"--agent", "cursor"}, &stdout, &stderr); err == nil {
		t.Fatal("unknown agent was accepted")
	}
	if err := runIntegrationCheck([]string{"--plugin-version", "1.4.4"}, &stdout, &stderr); err == nil {
		t.Fatal("version check without agent was accepted")
	}
}

func TestIntegrationScratchRejectsUnexpectedEntriesAndReplacements(t *testing.T) {
	for _, change := range []string{"extra", "directory", "different-content"} {
		t.Run(change, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, "check.txt")
			if err := os.WriteFile(target, []byte("before"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := inspectIntegrationScratch(root, "before"); err != nil {
				t.Fatal(err)
			}
			switch change {
			case "extra":
				if err := os.WriteFile(filepath.Join(root, "unexpected"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
			case "different-content":
				if err := os.WriteFile(target, []byte("altered"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := inspectIntegrationScratch(root, "before"); err == nil {
				t.Fatal("accepted altered scratch project")
			}
		})
	}
}

func TestReplaceCommandEnvironmentReplacesDuplicates(t *testing.T) {
	environment := []string{"PATH=/bin", "TMPDIR=/tmp", "HOME=/home/test", "TMPDIR=/old"}
	got := replaceCommandEnvironment(environment, "TMPDIR", "/private/execution")
	values := 0
	for _, entry := range got {
		if strings.HasPrefix(entry, "TMPDIR=") {
			values++
			if entry != "TMPDIR=/private/execution" {
				t.Fatalf("unexpected TMPDIR entry %q", entry)
			}
		}
	}
	if values != 1 {
		t.Fatalf("got %d TMPDIR entries, want exactly one: %#v", values, got)
	}
	if len(environment) != 4 || environment[1] != "TMPDIR=/tmp" {
		t.Fatalf("helper mutated its input: %#v", environment)
	}
}
