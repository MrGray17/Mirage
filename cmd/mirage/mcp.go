package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/MrGray17/Mirage/internal/buildinfo"
	"github.com/MrGray17/Mirage/internal/cliapi"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcpCommandOutputLimit = 1 << 20

var errMCPOutputOverflow = errors.New("Mirage command output exceeded the 1 MiB MCP safety limit")

type mcpCommandRunner func(args []string, stdout, stderr io.Writer) error

type mcpContextCommandRunner func(context.Context, []string, io.Writer, io.Writer) error
type mcpProposalRunner func(context.Context, []string, io.Reader, io.Writer, io.Writer) error

type mcpDoctorInput struct{}

type mcpPreviewInput struct {
	File      string `json:"file" jsonschema:"relative path to one existing regular file"`
	Task      string `json:"task" jsonschema:"specific edit to preview; limited to 16 KiB"`
	Workspace string `json:"workspace,omitempty" jsonschema:"project directory; omit for a configured fixed workspace"`
	OutputDir string `json:"output_dir,omitempty" jsonschema:"optional evidence directory outside the project workspace"`
}

type mcpEditInput struct {
	File                 string `json:"file" jsonschema:"relative path to the one existing regular file that the user authorizes Mirage to modify"`
	Task                 string `json:"task" jsonschema:"specific edit requested by the user; limited to 16 KiB"`
	ExpectedBeforeSHA256 string `json:"expected_before_sha256" jsonschema:"source file digest from mirage_preview_edit"`
	ExpectedAfterSHA256  string `json:"expected_after_sha256" jsonschema:"proposed file digest from mirage_preview_edit"`
	Workspace            string `json:"workspace,omitempty" jsonschema:"project directory; omit for a configured fixed workspace"`
	OutputDir            string `json:"output_dir,omitempty" jsonschema:"optional evidence directory outside the project workspace"`
	Approved             bool   `json:"approved" jsonschema:"must be true only after the user has explicitly authorized this exact file edit"`
}

type mcpVerifyInput struct {
	Receipt string `json:"receipt" jsonschema:"path to one Mirage receipt JSON file"`
}

type mcpProposalInput struct {
	File         string `json:"file" jsonschema:"canonical relative path to one existing regular file"`
	Content      string `json:"content" jsonschema:"complete UTF-8 file text proposed by the model running in this harness; maximum 256 KiB"`
	Workspace    string `json:"workspace,omitempty" jsonschema:"project directory; omit for a configured fixed workspace"`
	BeforeSHA256 string `json:"before_sha256,omitempty" jsonschema:"source digest from the approved proposal preview"`
	AfterSHA256  string `json:"after_sha256,omitempty" jsonschema:"proposed digest from the approved proposal preview"`
	PlanHash     string `json:"plan_hash,omitempty" jsonschema:"plan identity from the approved proposal preview"`
	Approved     bool   `json:"approved,omitempty" jsonschema:"true only after user approval of the exact diff"`
}

type mcpBatchInput struct {
	Workspace string        `json:"workspace,omitempty" jsonschema:"project directory; omit for a configured fixed workspace"`
	Changes   []batchChange `json:"changes" jsonschema:"one to sixteen exact file effects; preview only"`
}

type mcpVerifyOutput struct {
	Valid    bool   `json:"valid"`
	Evidence string `json:"evidence"`
}

func runMCP(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	workspaceArg := flags.String("workspace", "", "optional fixed project directory for editing tools")
	previewOnly := flags.Bool("preview-only", false, "expose only model-neutral preview and capability tools; requires --workspace")
	taskPolicy := flags.String("task-policy", "", "operator-owned policy for task-only preview mode; requires --preview-only and --workspace")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, "Usage: mirage mcp [--workspace DIR] [--preview-only]")
			fmt.Fprintln(stdout, "       mirage mcp --workspace DIR --preview-only --task-policy FILE")
			fmt.Fprintln(stdout, "\nRuns the local Mirage MCP server over stdio for any compatible coding agent.")
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: mirage mcp [--workspace DIR] [--preview-only]")
	}
	fixedWorkspace, err := resolveMCPWorkspace(*workspaceArg)
	if err != nil {
		return err
	}
	if *previewOnly && fixedWorkspace == "" {
		return errors.New("--preview-only requires an explicit --workspace")
	}
	var server *mcp.Server
	if *taskPolicy != "" {
		if runtime.GOOS != "linux" || !*previewOnly || fixedWorkspace == "" {
			return errors.New("task-only MCP requires Linux, --preview-only and an explicit --workspace")
		}
		policy, err := loadWritePolicy(fixedWorkspace, *taskPolicy)
		if err != nil {
			return err
		}
		server = newTaskPreviewServer(fixedWorkspace, policy)
	} else {
		server = newMirageMCPServerForMode(runAutomationEntrypointContext, runMCPProposalContext, fixedWorkspace, *previewOnly)
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{MaxLineLength: 1 << 20}); err != nil {
		return fmt.Errorf("serve MCP over stdio: %w", err)
	}
	_ = stderr
	return nil
}

func newMirageMCPServer(runner mcpCommandRunner) *mcp.Server {
	return newMirageMCPServerWithContext(func(_ context.Context, args []string, stdout, stderr io.Writer) error {
		return runner(args, stdout, stderr)
	})
}

func newMirageMCPServerWithContext(runner mcpContextCommandRunner) *mcp.Server {
	return newMirageMCPServerWithProposal(runner, runMCPProposalContext)
}

func newMirageMCPServerWithProposal(runner mcpContextCommandRunner, proposalRunner mcpProposalRunner) *mcp.Server {
	return newScopedMirageMCPServer(runner, proposalRunner, "")
}

// A fixed workspace limits the edit API, not the surrounding agent process.
func newScopedMirageMCPServer(runner mcpContextCommandRunner, proposalRunner mcpProposalRunner, fixedWorkspace string) *mcp.Server {
	return newMirageMCPServerForMode(runner, proposalRunner, fixedWorkspace, false)
}

func newMirageMCPServerForMode(runner mcpContextCommandRunner, proposalRunner mcpProposalRunner, fixedWorkspace string, previewOnly bool) *mcp.Server {
	instructions := "Call mirage_capabilities first. For one existing-file edit, use mirage_preview_proposal, read the resolved workspace and any backend workspace, show the exact escaped diff, and wait for explicit approval of that exact change before calling mirage_apply_proposal with the same file, content and hashes and approved=true. For multiple files, creation or deletion, use mirage_preview_batch and provide the exact changes JSON to a trusted operator for separate review; no batch apply MCP tool exists. Do not run operator approval or execution commands yourself, emulate batch apply with repeated single-file applies, or bypass preview through native writes or shell. This cooperative integration controls only effects routed through Mirage; it does not sandbox the agent. For fixed workspace omit workspace or repeat the exact fixed_workspace selector; never pass backend_workspace as an argument. The optional local Qwen tools are separate."
	if previewOnly {
		instructions = "This server is preview-only. Use mirage_capabilities, then mirage_preview_proposal for one existing-file edit or mirage_preview_batch for multiple files, creation or deletion. Show the resolved project and exact escaped diff; provide the complete proposed JSON request to the operator for separate trusted terminal review. Omit workspace or use the exact fixed_workspace selector; never pass backend_workspace as an argument. Stop there. Do not run operator commands, invoke apply, or bypass this configuration through native writes or shell. This integration does not sandbox the agent."
	}
	server := mcp.NewServer(
		&mcp.Implementation{Name: "mirage", Version: buildinfo.Version},
		&mcp.ServerOptions{Instructions: instructions},
	)
	closed := false
	mcp.AddTool(server, &mcp.Tool{Name: "mirage_capabilities", Title: "Discover Mirage integration capabilities", Description: "Read the supported transaction scope, approval model and security boundary. Does not probe Docker or run a model.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}}, func(_ context.Context, _ *mcp.CallToolRequest, _ mcpDoctorInput) (*mcp.CallToolResult, integrationCapabilities, error) {
		return nil, integrationCapabilitiesForMode(fixedWorkspace, previewOnly), nil
	})
	proposalCall := func(ctx context.Context, input mcpProposalInput, mode string) (proposalResult, error) {
		selectedWorkspace, err := selectMCPWorkspace(fixedWorkspace, input.Workspace)
		if err != nil {
			return proposalResult{}, err
		}
		input.Workspace = selectedWorkspace
		request := proposalRequest{Mode: mode, File: input.File, Content: input.Content, BeforeSHA256: input.BeforeSHA256, AfterSHA256: input.AfterSHA256, PlanHash: input.PlanHash, Approved: input.Approved}
		result, err := callProposalRunner(ctx, proposalRunner, selectedWorkspace, request)
		if err != nil {
			return proposalResult{}, err
		}
		result.Preview = scopedMCPPreview(fixedWorkspace, result.Preview)
		return result, nil
	}
	mcp.AddTool(server, &mcp.Tool{Name: "mirage_preview_proposal", Title: "Preview a model-neutral file proposal", Description: "Preview exact complete file text supplied by this harness's current model. No local model or project mutation.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: false, OpenWorldHint: &closed}}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpProposalInput) (*mcp.CallToolResult, proposalResult, error) {
		result, err := proposalCall(ctx, input, "preview")
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "mirage_preview_batch", Title: "Preview a multi-file plan", Description: "Read-only plan for create, modify and delete effects. Batch execution is operator-only via the separate Linux review-batch command, never through MCP.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpBatchInput) (*mcp.CallToolResult, batchPreview, error) {
		selected, err := selectMCPWorkspace(fixedWorkspace, input.Workspace)
		if err != nil {
			return nil, batchPreview{}, err
		}
		result, err := callBatchPreviewRunner(ctx, proposalRunner, selected, batchRequest{Changes: input.Changes})
		if err == nil && fixedWorkspace != "" && result.Workspace != fixedWorkspace {
			result.BackendWorkspace = result.Workspace
			result.Workspace = fixedWorkspace
		}
		return nil, result, err
	})
	if previewOnly {
		return server
	}
	destructive := true
	mcp.AddTool(server, &mcp.Tool{Name: "mirage_apply_proposal", Title: "Apply an approved model-neutral file proposal", Description: "Commit the same complete file text after user approval and exact preview hash checks. No model is called by Mirage.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &destructive, IdempotentHint: false, OpenWorldHint: &closed}}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpProposalInput) (*mcp.CallToolResult, proposalResult, error) {
		result, err := proposalCall(ctx, input, "apply")
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{
		Name:        "mirage_doctor",
		Title:       "Check Mirage readiness",
		Description: "Check whether Mirage's security runtime and local editing agent are ready. This is read-only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ mcpDoctorInput) (*mcp.CallToolResult, doctorReport, error) {
		stdout, stderr, err := executeMCPCommandContext(ctx, runner, []string{"doctor", "--json"})
		if err != nil {
			return nil, doctorReport{}, commandToolError("Mirage readiness check failed", err, stderr)
		}
		report, err := parseDoctorReport(stdout)
		if err != nil {
			return nil, doctorReport{}, fmt.Errorf("Mirage returned an invalid doctor report: %w", err)
		}
		return nil, report, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "mirage_preview_edit", Title: "Preview a Mirage file edit",
		Description: "Run local Qwen in a disposable sandbox and return a verified escaped diff and source/proposed SHA-256 digests without changing the project file. Show the diff to the user before requesting approval.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: false, OpenWorldHint: &closed},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpPreviewInput) (*mcp.CallToolResult, editPreviewSummary, error) {
		selectedWorkspace, err := selectMCPWorkspace(fixedWorkspace, input.Workspace)
		if err != nil {
			return nil, editPreviewSummary{}, err
		}
		input.Workspace = selectedWorkspace
		args := []string{"edit", "--preview", "--format", "json"}
		if strings.TrimSpace(input.Workspace) != "" {
			args = append(args, "--workspace", input.Workspace)
		}
		if strings.TrimSpace(input.OutputDir) != "" {
			args = append(args, "--output-dir", input.OutputDir)
		}
		args = append(args, "--", input.File, input.Task)
		stdout, stderr, commandErr := executeMCPCommandContext(ctx, runner, args)
		if commandErr != nil {
			return nil, editPreviewSummary{}, commandToolError("Mirage preview failed", commandErr, stderr)
		}
		var preview editPreviewSummary
		decoder := json.NewDecoder(bytes.NewReader(stdout))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&preview); err != nil {
			return nil, editPreviewSummary{}, fmt.Errorf("Mirage returned an invalid preview: %w", err)
		}
		var trailing any
		if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
			return nil, editPreviewSummary{}, errors.New("Mirage returned trailing preview data")
		}
		if err := preview.validate(); err != nil {
			return nil, editPreviewSummary{}, err
		}
		return nil, scopedMCPPreview(fixedWorkspace, preview), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mirage_edit_file",
		Title:       "Safely edit one file with Mirage",
		Description: "After approval of mirage_preview_edit, transactionally edit its exact file and task. Requires both preview digests; refuses changed source or different proposed bytes. Returns a verified receipt and Observatory path.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: &destructive, IdempotentHint: false, OpenWorldHint: &closed},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpEditInput) (*mcp.CallToolResult, cliapi.AgentRunSummary, error) {
		if !input.Approved {
			return nil, cliapi.AgentRunSummary{}, errors.New("edit not authorized: approved must be true after the user explicitly authorizes this exact file and task")
		}
		if !validSHA256Digest(input.ExpectedAfterSHA256) {
			return nil, cliapi.AgentRunSummary{}, errors.New("expected_after_sha256 must be the SHA-256 digest of the exact desired complete file bytes")
		}
		if !validSHA256Digest(input.ExpectedBeforeSHA256) {
			return nil, cliapi.AgentRunSummary{}, errors.New("expected_before_sha256 must be the source SHA-256 digest from the approved preview")
		}
		selectedWorkspace, err := selectMCPWorkspace(fixedWorkspace, input.Workspace)
		if err != nil {
			return nil, cliapi.AgentRunSummary{}, err
		}
		input.Workspace = selectedWorkspace
		args := []string{"edit", "--yes", "--format", "json", "--expect-before-sha256", input.ExpectedBeforeSHA256, "--expect-after-sha256", input.ExpectedAfterSHA256}
		if strings.TrimSpace(input.Workspace) != "" {
			args = append(args, "--workspace", input.Workspace)
		}
		if strings.TrimSpace(input.OutputDir) != "" {
			args = append(args, "--output-dir", input.OutputDir)
		}
		args = append(args, "--", input.File, input.Task)
		stdout, stderr, commandErr := executeMCPCommandContext(ctx, runner, args)
		summary, parseErr := cliapi.ParseAgentRunSummary(stdout)
		// A verified policy rejection is an intentional nonzero CLI exit,
		// not a transport failure. Never accept truncated output or a failed
		// command claiming a successful commit.
		if commandErr != nil {
			if errors.Is(commandErr, errMCPOutputOverflow) {
				return nil, cliapi.AgentRunSummary{}, commandErr
			}
			if parseErr == nil && summary.Outcome == "REJECTED" {
				return nil, summary, nil
			}
			return nil, cliapi.AgentRunSummary{}, commandToolError("Mirage edit failed", commandErr, stderr)
		}
		if parseErr != nil {
			return nil, cliapi.AgentRunSummary{}, fmt.Errorf("Mirage returned an invalid agent summary: %w", parseErr)
		}
		return nil, summary, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mirage_verify_receipt",
		Title:       "Verify a Mirage receipt",
		Description: "Independently parse and verify one Mirage execution receipt. This is read-only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input mcpVerifyInput) (*mcp.CallToolResult, mcpVerifyOutput, error) {
		stdout, stderr, err := executeMCPCommandContext(ctx, runner, []string{"verify", input.Receipt})
		if err != nil {
			return nil, mcpVerifyOutput{}, commandToolError("Mirage receipt verification failed", err, stderr)
		}
		evidence := strings.TrimSpace(string(stdout))
		if !strings.HasPrefix(evidence, "VALID receipt=sha256:") {
			return nil, mcpVerifyOutput{}, errors.New("Mirage returned an invalid receipt-verification result")
		}
		return nil, mcpVerifyOutput{Valid: true, Evidence: evidence}, nil
	})
	return server
}

// callProposalRunner is shared by MCP and the separate operator review command.
func callProposalRunner(ctx context.Context, runner mcpProposalRunner, workspace string, request proposalRequest) (proposalResult, error) {
	if err := ctx.Err(); err != nil {
		return proposalResult{}, err
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return proposalResult{}, err
	}
	args := []string{"propose"}
	if strings.TrimSpace(workspace) != "" {
		args = append(args, "--workspace", workspace)
	}
	var stdout, stderr mcpLimitedBuffer
	err = runner(ctx, args, bytes.NewReader(encoded), &stdout, &stderr)
	if stdout.truncated || stderr.truncated {
		return proposalResult{}, errMCPOutputOverflow
	}
	if err != nil {
		return proposalResult{}, commandToolError("Mirage proposal failed", err, stderr.Bytes())
	}
	var result proposalResult
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return proposalResult{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return proposalResult{}, errors.New("trailing proposal result")
	}
	if result.Schema != "mirage.external-proposal/v1" || result.Source != "caller-supplied-content" || result.Preview.validate() != nil {
		return proposalResult{}, errors.New("invalid proposal result")
	}
	if request.Mode == "apply" && result.Outcome != "COMMITTED" {
		return proposalResult{}, errors.New("proposal was not committed")
	}
	if request.Mode == "preview" && result.Outcome != "PREVIEW" {
		return proposalResult{}, errors.New("proposal preview failed")
	}
	return result, nil
}

func callBatchPreviewRunner(ctx context.Context, runner mcpProposalRunner, workspace string, request batchRequest) (batchPreview, error) {
	if err := ctx.Err(); err != nil {
		return batchPreview{}, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return batchPreview{}, err
	}
	args := []string{"preview-batch"}
	if workspace != "" {
		args = append(args, "--workspace", workspace)
	}
	var stdout, stderr mcpLimitedBuffer
	if err := runner(ctx, args, bytes.NewReader(data), &stdout, &stderr); err != nil {
		return batchPreview{}, commandToolError("Mirage batch preview failed", err, stderr.Bytes())
	}
	if stdout.truncated || stderr.truncated {
		return batchPreview{}, errMCPOutputOverflow
	}
	var result batchPreview
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return batchPreview{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return batchPreview{}, errors.New("trailing batch preview result")
	}
	if result.Schema != "mirage.batch-preview/v1" || result.Outcome != "PREVIEW" || result.ApplyAvailable ||
		result.Workspace == "" || !validSHA256Digest(result.Baseline) || !validSHA256Digest(result.PlanHash) ||
		len(result.Effects) != len(request.Changes) || len(result.Effects) == 0 || len(result.Effects) > maxBatchFiles {
		return batchPreview{}, errors.New("invalid batch preview result")
	}
	return result, nil
}

func executeMCPCommandContext(ctx context.Context, runner mcpContextCommandRunner, args []string) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var stdout, stderr mcpLimitedBuffer
	err := runner(ctx, args, &stdout, &stderr)
	if stdout.truncated || stderr.truncated {
		overflow := errMCPOutputOverflow
		if err == nil {
			err = overflow
		} else {
			err = errors.Join(err, overflow)
		}
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

func commandToolError(prefix string, commandErr error, diagnostic []byte) error {
	message := strings.TrimSpace(string(diagnostic))
	if message == "" {
		return fmt.Errorf("%s: %w", prefix, commandErr)
	}
	return fmt.Errorf("%s: %w: %s", prefix, commandErr, message)
}

func parseDoctorReport(encoded []byte) (doctorReport, error) {
	var report doctorReport
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return doctorReport{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return doctorReport{}, err
	}
	return report, nil
}

type mcpLimitedBuffer struct {
	buffer    bytes.Buffer
	truncated bool
}

func (b *mcpLimitedBuffer) Bytes() []byte { return b.buffer.Bytes() }

func (b *mcpLimitedBuffer) Write(value []byte) (int, error) {
	original := len(value)
	remaining := mcpCommandOutputLimit - b.buffer.Len()
	if remaining > 0 {
		if remaining > len(value) {
			remaining = len(value)
		}
		_, _ = b.buffer.Write(value[:remaining])
	}
	if remaining < len(value) {
		b.truncated = true
	}
	return original, nil
}

// resolveMCPWorkspace interprets only operator startup configuration. The
// client cannot replace a configured workspace with a tool argument.
func resolveMCPWorkspace(configured string) (string, error) {
	if configured == "" {
		return "", nil
	}
	absolute, err := filepath.Abs(configured)
	if err != nil {
		return "", fmt.Errorf("resolve MCP workspace: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve MCP workspace: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("inspect MCP workspace: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("MCP workspace must be a directory")
	}
	return resolved, nil
}

// scopedMCPPreview keeps the backend's exact review and hashes intact while
// returning the operator-selected frontend path as a reusable MCP selector.
// Never use backend_workspace as an editing tool argument.
func scopedMCPPreview(fixed string, preview editPreviewSummary) editPreviewSummary {
	if fixed != "" && preview.Workspace != fixed {
		preview.BackendWorkspace = preview.Workspace
		preview.Workspace = fixed
	}
	return preview
}

func selectMCPWorkspace(fixed, requested string) (string, error) {
	if fixed == "" {
		return requested, nil
	}
	if requested != "" && requested != fixed {
		return "", errors.New("MCP editing tools are restricted to the configured workspace; omit workspace or use the exact fixed_workspace from mirage_capabilities")
	}
	return fixed, nil
}

type integrationCapabilities struct {
	Schema                    string   `json:"schema"`
	Version                   string   `json:"version"`
	Mode                      string   `json:"mode"`
	MCPApplyAvailable         bool     `json:"mcp_apply_available"`
	BatchPreviewMaxFiles      int      `json:"batch_preview_max_files"`
	BatchApplyAvailable       bool     `json:"batch_apply_available"`
	Workspace                 string   `json:"fixed_workspace,omitempty"`
	WorkspaceScope            string   `json:"workspace_scope"`
	ProposalOperations        []string `json:"proposal_operations"`
	MaxFiles                  int      `json:"max_files"`
	MaxContentBytes           int      `json:"max_content_bytes"`
	MaxReviewBytes            int      `json:"max_review_bytes"`
	RequiresLocalModel        bool     `json:"requires_local_model"`
	RequiresDocker            bool     `json:"requires_docker"`
	ApprovalModel             string   `json:"approval_model"`
	Interception              bool     `json:"intercepts_native_agent_tools"`
	ExternalAgentSandboxed    bool     `json:"external_agent_sandboxed"`
	ProposalReceipt           bool     `json:"proposal_receipt"`
	PlatformReadinessVerified bool     `json:"platform_readiness_verified"`
}

func currentIntegrationCapabilities(fixedWorkspace string) integrationCapabilities {
	return integrationCapabilitiesForMode(fixedWorkspace, false)
}

func integrationCapabilitiesForMode(fixedWorkspace string, previewOnly bool) integrationCapabilities {
	scope := "caller-selected"
	if fixedWorkspace != "" {
		scope = "operator-configured-edit-path"
	}
	mode, approval := "cooperative-proposal", "caller-asserted-exact-preview"
	if previewOnly {
		mode, approval = "preview-only", "separate-operator-review"
	}
	return integrationCapabilities{
		Schema:               "mirage.integration-capabilities/v1",
		Version:              buildinfo.Version,
		Mode:                 mode,
		MCPApplyAvailable:    !previewOnly,
		BatchPreviewMaxFiles: maxBatchFiles,
		Workspace:            fixedWorkspace,
		WorkspaceScope:       scope,
		ProposalOperations:   []string{"modify-existing-regular-file"},
		MaxFiles:             1,
		MaxContentBytes:      maxMCPProposalBytes,
		MaxReviewBytes:       maxProposalReviewBytes,
		ApprovalModel:        approval,
	}
}
