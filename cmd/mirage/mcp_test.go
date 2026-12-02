package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/cliapi"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPStdioProcessHandshake(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestMCPStdioHelper$")
	command.Env = append(os.Environ(), "MIRAGE_MCP_TEST_HELPER=1")
	client := mcp.NewClient(&mcp.Implementation{Name: "mirage-stdio-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tools) != 8 || result.Tools[0].Name != "mirage_apply_proposal" || result.Tools[1].Name != "mirage_capabilities" || result.Tools[2].Name != "mirage_doctor" || result.Tools[3].Name != "mirage_edit_file" || result.Tools[4].Name != "mirage_preview_batch" || result.Tools[5].Name != "mirage_preview_edit" || result.Tools[6].Name != "mirage_preview_proposal" || result.Tools[7].Name != "mirage_verify_receipt" {
		t.Fatalf("stdio tools = %#v", result.Tools)
	}
}

func TestMCPStdioHelper(t *testing.T) {
	if os.Getenv("MIRAGE_MCP_TEST_HELPER") != "1" {
		return
	}
	if err := runMCP(nil, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestHarnessIntegrationManifestsAreValidAndLaunchMirageMCP(t *testing.T) {
	root := filepath.Join("..", "..", "integrations")
	jsonFiles := []string{
		"claude-code.mcp.json",
		"cursor.mcp.json",
		"opencode.jsonc",
		filepath.Join("agent-plugin", "plugin.json"),
		filepath.Join("agent-plugin", "mcp.json"),
		filepath.Join("claude-plugin", ".claude-plugin", "plugin.json"),
		filepath.Join("claude-plugin", ".mcp.json"),
	}
	for _, relative := range jsonFiles {
		encoded, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatalf("read %s: %v", relative, err)
		}
		var manifest any
		if err := json.Unmarshal(encoded, &manifest); err != nil {
			t.Fatalf("decode %s: %v", relative, err)
		}
	}
	for _, relative := range []string{
		"claude-code.mcp.json",
		"cursor.mcp.json",
		filepath.Join("agent-plugin", "mcp.json"),
		filepath.Join("claude-plugin", ".mcp.json"),
	} {
		encoded, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(encoded, []byte(`"command": "mirage"`)) || !bytes.Contains(encoded, []byte(`"args": ["mcp"]`)) {
			t.Fatalf("%s does not launch 'mirage mcp'", relative)
		}
	}
	cursor, err := os.ReadFile(filepath.Join(root, "cursor.mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(cursor, []byte(`"type": "stdio"`)) {
		t.Fatal("Cursor configuration must declare the stdio transport")
	}
	codex, err := os.ReadFile(filepath.Join(root, "codex.config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(codex, []byte(`command = "mirage"`)) || !bytes.Contains(codex, []byte(`args = ["mcp"]`)) {
		t.Fatal("Codex configuration does not launch 'mirage mcp'")
	}
}

func TestMCPClientDiscoversNarrowAnnotatedTools(t *testing.T) {
	session := connectMCPTestClient(t, newMirageMCPServer(func([]string, io.Writer, io.Writer) error {
		return errors.New("runner should not be called while listing tools")
	}))
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"mirage_apply_proposal", "mirage_capabilities", "mirage_doctor", "mirage_edit_file", "mirage_preview_batch", "mirage_preview_edit", "mirage_preview_proposal", "mirage_verify_receipt"}
	gotNames := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		gotNames = append(gotNames, tool.Name)
		if tool.Annotations == nil || tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Fatalf("tool %q is missing its closed-world annotation: %#v", tool.Name, tool.Annotations)
		}
		switch tool.Name {
		case "mirage_edit_file", "mirage_apply_proposal":
			if tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
				t.Fatalf("edit annotations do not describe a write: %#v", tool.Annotations)
			}
		default:
			if !tool.Annotations.ReadOnlyHint {
				t.Fatalf("read-only tool %q is not marked read-only", tool.Name)
			}
		}
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("tools = %#v, want %#v", gotNames, wantNames)
	}
}

func TestMCPEditCallsMachineInterfaceAndReturnsValidatedEvidence(t *testing.T) {
	workspace := t.TempDir()
	outputDir := filepath.Join(t.TempDir(), "evidence")
	expectedDigest := "sha256:" + strings.Repeat("a", 64)
	beforeDigest := "sha256:" + strings.Repeat("b", 64)
	receiptPath := filepath.Join(outputDir, "receipt.json")
	observatoryPath := filepath.Join(outputDir, "receipt.observatory.html")
	summary := validMCPAgentSummary(workspace, receiptPath, observatoryPath)
	var called bool
	runner := func(args []string, stdout, stderr io.Writer) error {
		called = true
		want := []string{
			"edit", "--yes", "--format", "json", "--expect-before-sha256", beforeDigest, "--expect-after-sha256", expectedDigest,
			"--workspace", workspace,
			"--output-dir", outputDir,
			"--", "README.md", "Improve the introduction",
		}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("MCP edit args = %#v, want %#v", args, want)
		}
		return json.NewEncoder(stdout).Encode(summary)
	}
	session := connectMCPTestClient(t, newMirageMCPServer(runner))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "mirage_edit_file",
		Arguments: map[string]any{
			"file": "README.md", "task": "Improve the introduction", "workspace": workspace,
			"output_dir": outputDir, "approved": true, "expected_before_sha256": beforeDigest, "expected_after_sha256": expectedDigest,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !called {
		t.Fatalf("edit result error=%t called=%t content=%#v", result.IsError, called, result.Content)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	got, err := cliapi.ParseAgentRunSummary(encoded)
	if err != nil {
		t.Fatalf("structured result is not a valid agent summary: %v\n%s", err, encoded)
	}
	if !reflect.DeepEqual(got, summary) {
		t.Fatalf("summary = %#v, want %#v", got, summary)
	}
}

func TestMCPPreviewReturnsValidatedProposal(t *testing.T) {
	workspace := t.TempDir()
	digest := "sha256:" + strings.Repeat("a", 64)
	proposal := editPreviewSummary{Schema: "mirage.edit-preview/v1", Workspace: workspace, File: "README.md", BeforeSHA256: digest, AfterSHA256: digest, PlanHash: digest, Diff: "verified change\n"}
	session := connectMCPTestClient(t, newMirageMCPServer(func(args []string, stdout, stderr io.Writer) error {
		want := []string{"edit", "--preview", "--format", "json", "--workspace", workspace, "--", "README.md", "Improve the introduction"}
		if !reflect.DeepEqual(args, want) {
			t.Fatalf("preview args = %#v, want %#v", args, want)
		}
		return json.NewEncoder(stdout).Encode(proposal)
	}))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_preview_edit", Arguments: map[string]any{"file": "README.md", "task": "Improve the introduction", "workspace": workspace}})
	if err != nil || result.IsError {
		t.Fatalf("preview result=%#v err=%v", result, err)
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var got editPreviewSummary
	if err := json.Unmarshal(encoded, &got); err != nil || got != proposal {
		t.Fatalf("preview=%#v err=%v", got, err)
	}
}

func TestMCPEditRequiresExplicitApprovalBeforeRunner(t *testing.T) {
	called := false
	session := connectMCPTestClient(t, newMirageMCPServer(func([]string, io.Writer, io.Writer) error {
		called = true
		return nil
	}))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "mirage_edit_file",
		Arguments: map[string]any{"file": "README.md", "task": "Change it", "approved": false, "expected_before_sha256": "sha256:" + strings.Repeat("b", 64), "expected_after_sha256": "sha256:" + strings.Repeat("a", 64)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || called || !strings.Contains(mcpText(t, result), "edit not authorized") {
		t.Fatalf("unauthorized edit result error=%t called=%t content=%q", result.IsError, called, mcpText(t, result))
	}
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "mirage_edit_file",
		Arguments: map[string]any{"file": "README.md", "task": "Change it", "approved": true},
	})
	if err != nil || !result.IsError || called {
		t.Fatalf("edit without expected digest reached runner: result=%#v err=%v called=%t", result, err, called)
	}
}

func TestMCPDoctorAndReceiptVerificationUseExistingCLIContracts(t *testing.T) {
	report := doctorReport{Ready: true, EditReady: true, ImageAvailable: true, QwenImageAvailable: true, HelperImageAvailable: true}
	var mu sync.Mutex
	var calls [][]string
	runner := func(args []string, stdout, stderr io.Writer) error {
		mu.Lock()
		calls = append(calls, append([]string(nil), args...))
		mu.Unlock()
		switch args[0] {
		case "doctor":
			return json.NewEncoder(stdout).Encode(report)
		case "verify":
			_, err := io.WriteString(stdout, "VALID receipt=sha256:"+strings.Repeat("a", 64)+" run=test graph=sha256:"+strings.Repeat("b", 64)+" committed=1\n")
			return err
		default:
			return errors.New("unexpected command")
		}
	}
	session := connectMCPTestClient(t, newMirageMCPServer(runner))
	doctor, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_doctor", Arguments: map[string]any{}})
	if err != nil || doctor.IsError {
		t.Fatalf("doctor error=%v result=%#v", err, doctor)
	}
	verify, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_verify_receipt", Arguments: map[string]any{"receipt": "/tmp/receipt.json"}})
	if err != nil || verify.IsError || !strings.Contains(mcpText(t, verify), `"valid":true`) {
		t.Fatalf("verify error=%v result=%#v text=%q", err, verify, mcpText(t, verify))
	}
	mu.Lock()
	defer mu.Unlock()
	wantCalls := [][]string{{"doctor", "--json"}, {"verify", "/tmp/receipt.json"}}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls = %#v, want %#v", calls, wantCalls)
	}
}

func TestMCPRejectsInvalidBackendJSONAndBoundsOutput(t *testing.T) {
	for name, runner := range map[string]mcpCommandRunner{
		"unknown JSON field": func(_ []string, stdout, _ io.Writer) error {
			_, _ = io.WriteString(stdout, `{"ready":true,"unknown":true}`)
			return nil
		},
		"oversized output": func(_ []string, stdout, _ io.Writer) error {
			_, _ = io.WriteString(stdout, strings.Repeat("x", mcpCommandOutputLimit+1))
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			session := connectMCPTestClient(t, newMirageMCPServer(runner))
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_doctor", Arguments: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError {
				t.Fatalf("invalid backend output was accepted: %#v", result)
			}
		})
	}
}

func connectMCPTestClient(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "mirage-test", Version: "1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		_ = serverSession.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = clientSession.Close()
		_ = serverSession.Close()
	})
	return clientSession
}

func validMCPAgentSummary(workspace, receiptPath, observatoryPath string) cliapi.AgentRunSummary {
	return cliapi.AgentRunSummary{
		Schema: cliapi.AgentRunSchemaV2, RunID: "coding-agent-test", Agent: "structured-qwen-agent",
		Outcome: "COMMITTED", Attempted: 1, Authorized: 1, Denied: 0, Observed: 1, Committed: 1,
		Verification: "PASSED", ReceiptValid: true,
		GraphHash: "sha256:" + strings.Repeat("a", 64), ReceiptHash: "sha256:" + strings.Repeat("b", 64),
		ReceiptPath: receiptPath, ObservatoryPath: observatoryPath, WorkspacePath: workspace, CleanupComplete: true,
	}
}

func mcpText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if len(result.Content) == 0 {
		return ""
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("first MCP content is %T, want text", result.Content[0])
	}
	return text.Text
}

func TestMCPEditPreservesRejectedSummaryOnNonzeroExit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rejected bool
		overflow bool
		wantErr  bool
	}{
		{name: "verified rejection", rejected: true},
		{name: "failed commit claim", wantErr: true},
		{name: "truncated rejection", rejected: true, overflow: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			summary := validMCPAgentSummary(dir, filepath.Join(dir, "receipt.json"), filepath.Join(dir, "receipt.html"))
			if tc.rejected {
				summary.Outcome, summary.Verification = "REJECTED", "REJECTED"
				summary.Authorized, summary.Denied, summary.Observed, summary.Committed = 0, 1, 2, 0
			}
			session := connectMCPTestClient(t, newMirageMCPServer(func(_ []string, stdout, stderr io.Writer) error {
				if err := json.NewEncoder(stdout).Encode(summary); err != nil {
					return err
				}
				if tc.overflow {
					_, _ = io.WriteString(stderr, strings.Repeat("x", mcpCommandOutputLimit+1))
				}
				return errors.New("nonzero edit exit")
			}))
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      "mirage_edit_file",
				Arguments: map[string]any{"file": "README.md", "task": "Change it", "approved": true, "expected_before_sha256": "sha256:" + strings.Repeat("b", 64), "expected_after_sha256": "sha256:" + strings.Repeat("a", 64)},
			})
			if err != nil || result.IsError != tc.wantErr {
				t.Fatalf("result=%#v err=%v", result, err)
			}
			if !tc.wantErr {
				encoded, err := json.Marshal(result.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				got, err := cliapi.ParseAgentRunSummary(encoded)
				if err != nil || got != summary {
					t.Fatalf("summary=%#v err=%v", got, err)
				}
			}
		})
	}
}

func TestMCPCapabilitiesAndWorkspaceScope(t *testing.T) {
	fixed, err := resolveMCPWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	// Simulate a WSL backend returning a different path representation.
	backend := "/mnt/c/mirage-project"
	var calls, localCalls atomic.Int32
	proposalRunner := func(_ context.Context, args []string, stdin io.Reader, stdout, _ io.Writer) error {
		calls.Add(1)
		if !reflect.DeepEqual(args, []string{"propose", "--workspace", fixed}) {
			t.Fatalf("proposal args = %v", args)
		}
		var request proposalRequest
		if err := json.NewDecoder(stdin).Decode(&request); err != nil {
			return err
		}
		digest := "sha256:" + strings.Repeat("a", 64)
		outcome := "PREVIEW"
		if request.Mode == "apply" {
			if !request.Approved || request.BeforeSHA256 != digest || request.AfterSHA256 != digest || request.PlanHash != digest {
				return errors.New("apply lost approval or hashes")
			}
			outcome = "COMMITTED"
		}
		return json.NewEncoder(stdout).Encode(proposalResult{
			Schema: "mirage.external-proposal/v1", Outcome: outcome, Source: "caller-supplied-content",
			Preview: editPreviewSummary{Schema: "mirage.edit-preview/v1", Workspace: backend, File: "note.txt", BeforeSHA256: digest, AfterSHA256: digest, PlanHash: digest, Diff: "review"},
		})
	}
	session := connectMCPTestClient(t, newScopedMirageMCPServer(func(context.Context, []string, io.Writer, io.Writer) error {
		localCalls.Add(1)
		return errors.New("unexpected local model runner")
	}, proposalRunner, fixed))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_capabilities", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("capabilities: %v %v", result, err)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var capabilities integrationCapabilities
	if err := json.Unmarshal(data, &capabilities); err != nil {
		t.Fatal(err)
	}
	if capabilities.Schema != "mirage.integration-capabilities/v1" || capabilities.Workspace != fixed || capabilities.MaxFiles != 1 || capabilities.RequiresLocalModel || capabilities.RequiresDocker || capabilities.Interception || capabilities.ExternalAgentSandboxed || capabilities.PlatformReadinessVerified {
		t.Fatalf("incorrect capabilities: %+v", capabilities)
	}
	for _, name := range []string{"mirage_preview_proposal", "mirage_apply_proposal", "mirage_preview_edit", "mirage_edit_file"} {
		digest := "sha256:" + strings.Repeat("a", 64)
		args := map[string]any{"file": "note.txt", "workspace": other}
		switch name {
		case "mirage_preview_proposal", "mirage_apply_proposal":
			args["content"] = "new"
			if name == "mirage_apply_proposal" {
				args["approved"] = true
				args["before_sha256"] = digest
				args["after_sha256"] = digest
				args["plan_hash"] = digest
			}
		default:
			args["task"] = "change"
			if name == "mirage_edit_file" {
				args["approved"] = true
				args["expected_before_sha256"] = digest
				args["expected_after_sha256"] = digest
			}
		}
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || !result.IsError {
			t.Fatalf("%s accepted workspace override: %v %v", name, result, err)
		}
	}
	if calls.Load() != 0 || localCalls.Load() != 0 {
		t.Fatal("rejected override reached an execution runner")
	}
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_preview_proposal", Arguments: map[string]any{"file": "note.txt", "content": "new"}})
	if err != nil || result.IsError || calls.Load() != 1 {
		t.Fatalf("configured workspace was not used: %v %v calls=%d", result, err, calls.Load())
	}
	data, err = json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var preview proposalResult
	if err := json.Unmarshal(data, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Preview.Workspace != fixed || preview.Preview.BackendWorkspace != backend || preview.Preview.Diff != "review" {
		t.Fatalf("preview lost workspace selector or backend evidence: %+v", preview)
	}
	apply := map[string]any{
		"file": "note.txt", "content": "new", "approved": true,
		"before_sha256": preview.Preview.BeforeSHA256, "after_sha256": preview.Preview.AfterSHA256, "plan_hash": preview.Preview.PlanHash,
	}
	apply["workspace"] = backend
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: apply})
	if err != nil || !result.IsError || calls.Load() != 1 {
		t.Fatalf("backend path was accepted as selector: %v %v calls=%d", result, err, calls.Load())
	}
	apply["workspace"] = preview.Preview.Workspace
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: apply})
	if err != nil || result.IsError || calls.Load() != 2 {
		t.Fatalf("preview workspace did not round trip: %v %v calls=%d", result, err, calls.Load())
	}
	delete(apply, "workspace")
	result, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: apply})
	if err != nil || result.IsError || calls.Load() != 3 {
		t.Fatalf("omitted workspace did not round trip: %v %v calls=%d", result, err, calls.Load())
	}
}

func TestMCPPreviewOnlyExposesNoApplyOrLocalEditTools(t *testing.T) {
	fixed, err := resolveMCPWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	session := connectMCPTestClient(t, newMirageMCPServerForMode(func(context.Context, []string, io.Writer, io.Writer) error {
		calls.Add(1)
		return errors.New("unexpected local runner")
	}, func(context.Context, []string, io.Reader, io.Writer, io.Writer) error {
		calls.Add(1)
		return errors.New("unexpected proposal runner")
	}, fixed, true))
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"mirage_capabilities", "mirage_preview_batch", "mirage_preview_proposal"}) {
		t.Fatalf("preview-only tools = %v", names)
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "mirage_capabilities", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("capabilities = %v, %v", result, err)
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var capabilities integrationCapabilities
	if err := json.Unmarshal(data, &capabilities); err != nil {
		t.Fatal(err)
	}
	if capabilities.MCPApplyAvailable || capabilities.Mode != "preview-only" || capabilities.Workspace != fixed {
		t.Fatalf("unexpected capabilities: %+v", capabilities)
	}
	for _, name := range []string{"mirage_apply_proposal", "mirage_edit_file", "mirage_preview_edit"} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{"file": "note.txt", "content": "changed", "approved": true}})
		if err == nil && (result == nil || !result.IsError) {
			t.Fatalf("unregistered tool %s was callable", name)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("a removed tool reached an execution runner")
	}
}

func TestMCPPreviewOnlyRequiresWorkspace(t *testing.T) {
	var output bytes.Buffer
	if err := runMCP([]string{"--preview-only"}, &output, &output); err == nil {
		t.Fatal("preview-only server started without explicit scope")
	}
}

func TestMCPStdioProposalHelper(t *testing.T) {
	if os.Getenv("MIRAGE_MCP_PROPOSAL_HELPER") != "1" {
		return
	}
	workspace := os.Getenv("MIRAGE_MCP_PROPOSAL_WORKSPACE")
	if workspace == "" {
		fmt.Fprintln(os.Stderr, "missing proposal helper workspace")
		os.Exit(1)
	}
	if err := runMCP([]string{"--workspace", workspace}, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestMCPStdioProcessPreviewAndApprovedApply(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows frontend needs an installed WSL backend for proposal execution")
	}
	parent := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	// Reproduce a cache/workspace nested inside the inherited temporary root.
	t.Setenv("TMPDIR", parent)
	workspace, executionTemp, err := prepareIntegrationCheckDirectories(parent)
	if err != nil {
		t.Fatal(err)
	}
	const before = "before\n"
	const after = "after\n"
	if err := os.WriteFile(filepath.Join(workspace, "check.txt"), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPStdioProposalHelper$")
	command.Env = append(os.Environ(),
		"MIRAGE_MCP_PROPOSAL_HELPER=1",
		"MIRAGE_MCP_PROPOSAL_WORKSPACE="+workspace,
	)
	configureIntegrationCheckEnvironment(command, executionTemp)
	client := mcp.NewClient(&mcp.Implementation{Name: "mirage-stdio-proposal-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	if err := checkMCPPreview(ctx, session, workspace, before, after); err != nil {
		_ = session.Close()
		t.Fatal(err)
	}
	// Exercise a separate mutating acceptance path only in this disposable test.
	preview, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "mirage_preview_proposal", Arguments: map[string]any{"file": "check.txt", "content": after}})
	if err != nil || preview == nil || preview.IsError {
		t.Fatalf("preview: %v %v", preview, err)
	}
	encoded, err := json.Marshal(preview.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var proposal proposalResult
	if err := json.Unmarshal(encoded, &proposal); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{
		"file": "check.txt", "content": after, "approved": false,
		"before_sha256": proposal.Preview.BeforeSHA256, "after_sha256": proposal.Preview.AfterSHA256, "plan_hash": proposal.Preview.PlanHash,
	}
	for _, rejected := range []string{"unapproved", "changed-content"} {
		if rejected == "changed-content" {
			args["approved"], args["content"] = true, "different"
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: args})
		if err != nil || result == nil || !result.IsError {
			t.Fatalf("%s apply was not rejected: %v %v", rejected, result, err)
		}
		if _, err := inspectIntegrationScratch(workspace, before); err != nil {
			t.Fatal(err)
		}
	}
	args["approved"], args["content"] = true, after
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: args})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("approved apply: %v %v", result, err)
	}
	encoded, err = json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var applied proposalResult
	if err := json.Unmarshal(encoded, &applied); err != nil || applied.Outcome != "COMMITTED" || applied.Preview.PlanHash != proposal.Preview.PlanHash {
		t.Fatalf("unexpected apply result: %+v %v", applied, err)
	}
	if _, err := inspectIntegrationScratch(workspace, after); err != nil {
		t.Fatal(err)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "mirage_apply_proposal", Arguments: args})
	if err != nil || result == nil || !result.IsError {
		t.Fatalf("stale preview replay accepted: %v %v", result, err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(executionTemp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("disposable execution directory not cleaned: %v %v", entries, err)
	}
	if os.Getenv("TMPDIR") != parent {
		t.Fatal("check changed the parent process environment")
	}
	actual, err := os.ReadFile(filepath.Join(workspace, "check.txt"))
	if err != nil || string(actual) != after {
		t.Fatalf("stdio approved apply produced unexpected bytes: %q %v", actual, err)
	}
}
