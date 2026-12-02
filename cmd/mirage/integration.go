package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MrGray17/Mirage/internal/buildinfo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// runIntegrationConfig prints configuration only. It never modifies an agent's
// configuration or starts a server.
func runIntegrationConfig(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("integration-config", flag.ContinueOnError)
	flags.SetOutput(stderr)
	client := flags.String("client", "mcp", "configuration format: mcp, codex, opencode")
	workspace := flags.String("workspace", "", "optional fixed project directory")
	previewOnly := flags.Bool("preview-only", false, "expose only preview tools; requires --workspace")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("integration-config accepts options only")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	return writeIntegrationConfig(stdout, *client, executable, fixed, *previewOnly)
}

func writeIntegrationConfig(out io.Writer, client, executable, workspace string, previewOnly bool) error {
	if !filepath.IsAbs(executable) {
		return errors.New("Mirage executable must have an absolute path")
	}
	if previewOnly && workspace == "" {
		return errors.New("--preview-only requires an explicit --workspace")
	}
	args := []string{"mcp"}
	if workspace != "" {
		args = append(args, "--workspace", workspace)
	}
	if previewOnly {
		args = append(args, "--preview-only")
	}
	var config any
	switch client {
	case "mcp":
		config = map[string]any{"mcpServers": map[string]any{
			"mirage": map[string]any{"type": "stdio", "command": executable, "args": args},
		}}
	case "codex":
		// JSON strings and arrays of strings also form TOML basic strings
		// and arrays. Marshal rather than interpolate unescaped paths.
		commandJSON, err := json.Marshal(executable)
		if err != nil {
			return err
		}
		argsJSON, err := json.Marshal(args)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "[mcp_servers.mirage]\ncommand = %s\nargs = %s\n", commandJSON, argsJSON)
		return err
	case "opencode":
		config = map[string]any{"mcp": map[string]any{"servers": map[string]any{
			"mirage": map[string]any{"type": "local", "command": append([]string{executable}, args...), "codemode": false},
		}}}
	default:
		return fmt.Errorf("unsupported integration client %q", client)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(config)
}

func runReviewProposal(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("review-proposal", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "explicit project directory to review")
	requestPath := flags.String("request", "", "regular JSON file containing file and complete content")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" || *requestPath == "" {
		return errors.New("usage: mirage review-proposal --workspace DIR --request FILE")
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	console, err := os.Stdin.Stat()
	if err != nil || console.Mode()&os.ModeCharDevice == 0 {
		return errors.New("review-proposal requires a separate interactive console; piped approval is not accepted")
	}
	initial, err := os.Lstat(*requestPath)
	if err != nil {
		return err
	}
	if !initial.Mode().IsRegular() || initial.Size() > mcpCommandOutputLimit {
		return errors.New("proposal request must be a regular file of at most 1 MiB")
	}
	file, err := os.Open(*requestPath)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(initial, opened) {
		return errors.New("proposal request file changed during acquisition")
	}
	return reviewProposal(context.Background(), runMCPProposalContext, fixed, file, os.Stdin, stdout, stderr)
}

// reviewProposal recomputes the review from the operator's selected workspace.
// The request is read once; approval cannot substitute a different request.
func reviewProposal(ctx context.Context, runner mcpProposalRunner, workspace string, input, confirmation io.Reader, stdout, stderr io.Writer) error {
	if workspace == "" {
		return errors.New("operator must select a workspace")
	}
	data, err := io.ReadAll(io.LimitReader(input, mcpCommandOutputLimit+1))
	if err != nil {
		return err
	}
	if len(data) > mcpCommandOutputLimit {
		return errors.New("proposal request exceeds 1 MiB")
	}
	var submitted struct {
		File    string  `json:"file"`
		Content *string `json:"content"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&submitted); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("trailing proposal request data")
	}
	if submitted.File == "" || submitted.Content == nil {
		return errors.New("proposal requires file and content")
	}
	request := proposalRequest{Mode: "preview", File: submitted.File, Content: *submitted.Content}
	preview, err := callProposalRunner(ctx, runner, workspace, request)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stderr, "Selected project: %q\nResolved backend project: %q\n%s\nType apply and press Enter to commit this exact change: ", workspace, preview.Preview.Workspace, preview.Preview.Diff); err != nil {
		return err
	}
	answer, err := bufio.NewReader(io.LimitReader(confirmation, 32)).ReadString('\n')
	if err != nil || (answer != "apply\n" && answer != "apply\r\n") {
		return errors.New("operator did not approve; no apply requested")
	}
	request.Mode = "apply"
	request.Approved = true
	request.BeforeSHA256 = preview.Preview.BeforeSHA256
	request.AfterSHA256 = preview.Preview.AfterSHA256
	request.PlanHash = preview.Preview.PlanHash
	result, err := callProposalRunner(ctx, runner, workspace, request)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(result)
}

// runIntegrationCheck verifies the real MCP stdio path against a private scratch
// project. It never requests a commit, touches the caller's project, or needs
// Docker, Ollama, model credentials, or an agent process.
func runIntegrationCheck(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	// Help is rendered explicitly below. Suppress flag's duplicate stderr
	// usage so installer feature detection does not look like a failed install.
	flags.SetOutput(io.Discard)
	agent := flags.String("agent", "", "also verify plugin registration: codex, claude, opencode, or auto")
	jsonOutput := flags.Bool("json", false, "emit the integration check report as JSON")
	expectedVersion := flags.String("plugin-version", "", "require this exact registered plugin version (requires --agent)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, "Usage: mirage check [--agent codex|claude|opencode|auto] [--plugin-version VERSION] [--json]")
			fmt.Fprintln(stdout, "\nChecks the real MCP stdio handshake, capabilities, and a no-write proposal preview in a private scratch project.")
			fmt.Fprintln(stdout, "Use --agent to also verify plugin registration in an installed coding-agent CLI.")
			fmt.Fprintln(stdout, "Does not require Docker, Ollama, a model API key, or changes to your project.")
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: mirage check [--agent codex|claude|opencode|auto] [--plugin-version VERSION] [--json]")
	}
	if *agent != "" && *agent != "auto" && *agent != "codex" && *agent != "claude" && *agent != "opencode" {
		return errors.New("--agent must be codex, claude, opencode, or auto")
	}

	if *expectedVersion != "" && *agent == "" {
		return errors.New("--plugin-version requires --agent")
	}

	report := integrationCheckReport{Schema: "mirage.integration-check/v1", Version: buildinfo.Version, Platform: runtime.GOOS + "/" + runtime.GOARCH}
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("locate user cache: %w", err)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return fmt.Errorf("prepare user cache: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := checkIntegrationMCP(ctx, cache); err != nil {
		report.Error = err.Error()
		_ = writeIntegrationCheckReport(stdout, *jsonOutput, report)
		return fmt.Errorf("MCP integration check failed: %w", err)
	}
	report.MCPStdioReady = true
	report.CapabilitiesReady = true
	report.ProposalPreviewReady = true
	report.ScratchWorkspaceUnchanged = true

	if *agent != "" {
		registrations, err := checkAgentRegistrations(ctx, *agent, *expectedVersion)
		report.AgentRegistrations = registrations
		if err != nil {
			report.Error = err.Error()
			_ = writeIntegrationCheckReport(stdout, *jsonOutput, report)
			return err
		}
	}
	return writeIntegrationCheckReport(stdout, *jsonOutput, report)
}

type integrationCheckReport struct {
	Schema                    string              `json:"schema"`
	Version                   string              `json:"version"`
	Platform                  string              `json:"platform"`
	MCPStdioReady             bool                `json:"mcp_stdio_ready"`
	CapabilitiesReady         bool                `json:"capabilities_ready"`
	ProposalPreviewReady      bool                `json:"proposal_preview_ready"`
	ScratchWorkspaceUnchanged bool                `json:"scratch_workspace_unchanged"`
	AgentRegistrations        []agentRegistration `json:"agent_registrations,omitempty"`
	Error                     string              `json:"error,omitempty"`
}

type agentRegistration struct {
	Agent      string `json:"agent"`
	Registered bool   `json:"registered"`
	Version    string `json:"version,omitempty"`
}

func writeIntegrationCheckReport(writer io.Writer, jsonOutput bool, report integrationCheckReport) error {
	if jsonOutput {
		encoder := json.NewEncoder(writer)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	fmt.Fprintf(writer, "MIRAGE INTEGRATION CHECK (%s · %s)\n", report.Version, report.Platform)
	fmt.Fprintf(writer, "  MCP stdio handshake          %s\n", passFail(report.MCPStdioReady))
	fmt.Fprintf(writer, "  Capabilities discovery       %s\n", passFail(report.CapabilitiesReady))
	fmt.Fprintf(writer, "  Model-neutral proposal       %s\n", passFail(report.ProposalPreviewReady))
	fmt.Fprintf(writer, "  Scratch project unchanged    %s\n", passFail(report.ScratchWorkspaceUnchanged))
	fmt.Fprintln(writer, "  Docker / Ollama              NOT REQUIRED")
	if report.Error != "" {
		fmt.Fprintf(writer, "\n  Error: %s\n", report.Error)
	}
	if len(report.AgentRegistrations) == 0 {
		fmt.Fprintln(writer, "  Agent plugin registration    NOT CHECKED")
	} else {
		for _, registration := range report.AgentRegistrations {
			fmt.Fprintf(writer, "  %-28s %s", strings.ToUpper(registration.Agent)+" plugin", passFail(registration.Registered))
			if registration.Version != "" {
				fmt.Fprintf(writer, " (version %q)", registration.Version)
			}
			fmt.Fprintln(writer)
		}
	}
	if report.MCPStdioReady && report.Error == "" {
		fmt.Fprintln(writer, "\nFIRST PREVIEW")
		fmt.Fprintln(writer, "  1. Restart the coding agent so it reloads its plugin configuration.")
		fmt.Fprintln(writer, "  2. Open the project you want to work in.")
		fmt.Fprintln(writer, "  3. Ask the agent:")
		fmt.Fprintln(writer, "     Use Mirage for this edit. Pick one small existing text file in this repository,")
		fmt.Fprintln(writer, "     propose one useful improvement through mirage_preview_proposal, show me the")
		fmt.Fprintln(writer, "     exact diff, and wait for my approval. Do not use native write tools for this edit.")
		fmt.Fprintln(writer, "  4. After approving, inspect the result with git diff -- path/to/file (use the actual file path).")
		fmt.Fprintln(writer, "\nSECURITY BOUNDARY")
		fmt.Fprintln(writer, "  This cooperative plugin controls edits routed through Mirage. It does not")
		fmt.Fprintln(writer, "  sandbox the agent or intercept its independent native write tools and shell.")
	}
	return nil
}

// checkIntegrationMCP launches the installed executable as a real stdio MCP
// server and verifies discovery, capabilities, and a preview against a scratch
// file. The preview is never applied.
func checkIntegrationMCP(ctx context.Context, scratchParent string) (returnErr error) {
	root, err := os.MkdirTemp(scratchParent, "mirage-check-")
	if err != nil {
		return err
	}
	defer func() {
		returnErr = errors.Join(returnErr, os.RemoveAll(root))
	}()
	workspace, executionTemp, err := prepareIntegrationCheckDirectories(root)
	if err != nil {
		return err
	}
	const before = "Mirage preview check: before\n"
	const after = "Mirage preview check: after\n"
	target := filepath.Join(workspace, "check.txt")
	if err := os.WriteFile(target, []byte(before), 0o600); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate Mirage executable: %w", err)
	}
	command := exec.CommandContext(ctx, executable, "mcp", "--workspace", workspace)
	configureIntegrationCheckEnvironment(command, executionTemp)
	client := mcp.NewClient(&mcp.Implementation{Name: "mirage-first-run-check", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: command}, nil)
	if err != nil {
		return fmt.Errorf("start MCP stdio server: %w", err)
	}
	defer func() {
		returnErr = errors.Join(returnErr, session.Close())
	}()
	return checkMCPPreview(ctx, session, workspace, before, after)
}

// Keep the real fixture and the backend disposable root as siblings, even
// when the user cache itself is under the system temporary directory.
func prepareIntegrationCheckDirectories(root string) (string, string, error) {
	workspace := filepath.Join(root, "workspace")
	executionTemp := filepath.Join(root, "execution")
	for _, directory := range []string{workspace, executionTemp} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			return "", "", err
		}
	}
	workspace, err := resolveMCPWorkspace(workspace)
	if err != nil {
		return "", "", err
	}
	executionTemp, err = resolveMCPWorkspace(executionTemp)
	if err != nil {
		return "", "", err
	}
	return workspace, executionTemp, nil
}

func configureIntegrationCheckEnvironment(command *exec.Cmd, executionTemp string) {
	// The native backend uses TMPDIR. Windows runs proposals in WSL with
	// its own Linux temporary root; do not pass a Windows path as TMPDIR.
	if runtime.GOOS != "windows" {
		command.Env = replaceCommandEnvironment(command.Environ(), "TMPDIR", executionTemp)
	}
}

func replaceCommandEnvironment(environment []string, name, value string) []string {
	prefix := name + "="
	replaced := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			replaced = append(replaced, entry)
		}
	}
	return append(replaced, prefix+value)
}

func checkMCPPreview(ctx context.Context, session *mcp.ClientSession, workspace, before, after string) error {
	initial, err := inspectIntegrationScratch(workspace, before)
	if err != nil {
		return err
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("list MCP tools: %w", err)
	}
	available := make(map[string]bool, len(tools.Tools))
	for _, tool := range tools.Tools {
		available[tool.Name] = true
	}
	for _, required := range []string{"mirage_capabilities", "mirage_preview_proposal", "mirage_apply_proposal"} {
		if !available[required] {
			return fmt.Errorf("MCP server does not expose required tool %q", required)
		}
	}

	capabilityResult, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "mirage_capabilities", Arguments: map[string]any{},
	})
	if err != nil {
		return fmt.Errorf("call mirage_capabilities: %w", err)
	}
	if capabilityResult.IsError {
		return fmt.Errorf("mirage_capabilities returned an error: %s", mcpResultText(capabilityResult))
	}
	capabilityJSON, err := json.Marshal(capabilityResult.StructuredContent)
	if err != nil {
		return fmt.Errorf("encode MCP capabilities: %w", err)
	}
	var capabilities integrationCapabilities
	if err := json.Unmarshal(capabilityJSON, &capabilities); err != nil {
		return fmt.Errorf("decode MCP capabilities: %w", err)
	}
	if capabilities.Schema != "mirage.integration-capabilities/v1" ||
		capabilities.Mode != "cooperative-proposal" ||
		!capabilities.MCPApplyAvailable ||
		capabilities.Workspace != workspace ||
		capabilities.MaxFiles != 1 ||
		capabilities.RequiresLocalModel ||
		capabilities.RequiresDocker ||
		capabilities.Interception ||
		capabilities.ExternalAgentSandboxed {
		return errors.New("MCP capabilities do not match the documented cooperative proposal mode")
	}

	previewResult, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mirage_preview_proposal",
		Arguments: map[string]any{"file": "check.txt", "content": after},
	})
	if err != nil {
		return fmt.Errorf("call mirage_preview_proposal: %w", err)
	}
	if previewResult.IsError {
		return fmt.Errorf("mirage_preview_proposal returned an error: %s", mcpResultText(previewResult))
	}
	previewJSON, err := json.Marshal(previewResult.StructuredContent)
	if err != nil {
		return fmt.Errorf("encode MCP preview: %w", err)
	}
	var proposal proposalResult
	if err := json.Unmarshal(previewJSON, &proposal); err != nil {
		return fmt.Errorf("decode MCP preview: %w", err)
	}
	wantBefore := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(before)))
	wantAfter := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(after)))
	if proposal.Schema != "mirage.external-proposal/v1" ||
		proposal.Outcome != "PREVIEW" ||
		proposal.Preview.Schema != "mirage.edit-preview/v1" ||
		proposal.Preview.Workspace != workspace ||
		proposal.Preview.File != "check.txt" ||
		proposal.Preview.BeforeSHA256 != wantBefore ||
		proposal.Preview.AfterSHA256 != wantAfter ||
		!validSHA256Digest(proposal.Preview.PlanHash) ||
		proposal.Preview.Diff == "" {
		return errors.New("MCP proposal preview returned unexpected workspace, outcome, diff, or content digests")
	}
	final, err := inspectIntegrationScratch(workspace, before)
	if err != nil {
		return fmt.Errorf("MCP proposal preview changed the scratch project: %w", err)
	}
	if !os.SameFile(initial, final) || initial.Mode() != final.Mode() || !initial.ModTime().Equal(final.ModTime()) {
		return errors.New("MCP proposal preview changed the scratch project metadata or file identity")
	}
	return nil
}

// The check owns a private fixture containing exactly one ordinary file.
// Refuse extra artifacts, replacements, and unexpected contents.
func inspectIntegrationScratch(workspace, expected string) (os.FileInfo, error) {
	entries, err := os.ReadDir(workspace)
	if err != nil {
		return nil, err
	}
	if len(entries) != 1 || entries[0].Name() != "check.txt" {
		return nil, errors.New("unexpected scratch project entries")
	}
	target := filepath.Join(workspace, "check.txt")
	info, err := os.Lstat(target)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
		return nil, errors.New("unexpected scratch file type or size")
	}
	actual, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if string(actual) != expected {
		return nil, errors.New("unexpected scratch file content")
	}
	return info, nil
}

func mcpResultText(result *mcp.CallToolResult) string {
	if result == nil || len(result.Content) == 0 {
		return "no error details"
	}
	if text, ok := result.Content[0].(*mcp.TextContent); ok {
		return text.Text
	}
	return "non-text error details"
}

func checkAgentRegistrations(ctx context.Context, requested, expectedVersion string) ([]agentRegistration, error) {
	names := []string{requested}
	if requested == "auto" {
		names = []string{"codex", "claude", "opencode"}
	}
	registrations := make([]agentRegistration, 0, len(names))
	var failures []string
	for _, name := range names {
		executable, err := exec.LookPath(name)
		if err != nil {
			if requested == "auto" {
				continue
			}
			return registrations, fmt.Errorf("%s CLI was not found in PATH; install it, then rerun 'mirage check --agent %s'", name, name)
		}
		var args []string
		switch name {
		case "codex":
			args = []string{"plugin", "list", "--marketplace", "mirage-marketplace", "--json"}
		case "claude":
			args = []string{"plugin", "list", "--json"}
		case "opencode":
			args = []string{"plugin", "list"}
		default:
			return registrations, fmt.Errorf("unsupported coding-agent CLI %q", name)
		}
		registered, version, err := inspectAgentRegistration(ctx, name, executable, args)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		registrations = append(registrations, agentRegistration{Agent: name, Registered: registered, Version: version})
		if !registered {
			failures = append(failures, fmt.Sprintf("MIRAGE plugin is missing or disabled in %s; install or enable it, then restart the app", name))
		} else if expectedVersion != "" && version != expectedVersion {
			failures = append(failures, fmt.Sprintf("%s plugin version does not match the requested release %q; refresh the plugin and rerun the check", name, expectedVersion))
		}
	}
	if len(registrations) == 0 && len(failures) == 0 {
		return registrations, errors.New("no supported coding-agent CLI was found; install Codex, Claude Code, or OpenCode, or configure another MCP client manually")
	}
	if len(failures) > 0 {
		return registrations, errors.New(strings.Join(failures, "\n"))
	}
	return registrations, nil
}

func inspectAgentRegistration(ctx context.Context, name, executable string, args []string) (bool, string, error) {
	for attempt := 0; ; attempt++ {
		command := newAgentCLICommand(ctx, executable, args...)
		var output, diagnostic mcpLimitedBuffer
		command.Stdout, command.Stderr = &output, &diagnostic
		command.WaitDelay = 2 * time.Second
		if err := command.Run(); err != nil {
			return false, "", fmt.Errorf("could not inspect %s plugin registration: %v; run the agent's plugin list command locally for details", name, err)
		}
		if output.truncated || diagnostic.truncated {
			return false, "", fmt.Errorf("%s plugin inventory exceeded the diagnostic output limit", name)
		}
		registered, version, err := parseAgentPluginRegistration(name, output.Bytes())
		if err != nil || registered || name != "opencode" || attempt >= 5 {
			return registered, version, err
		}
		// OpenCode's server can answer before its plugin inventory is loaded.
		// Retry read-only discovery only; mutations are never retried here.
		select {
		case <-ctx.Done():
			return false, "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// Inventory is a CLI-reported configuration check, not proof of loaded tools.
func parseAgentPluginRegistration(agent string, output []byte) (bool, string, error) {
	switch agent {
	case "codex", "claude":
		type pluginEntry struct {
			PluginID string `json:"pluginId"`
			ID       string `json:"id"`
			Version  string `json:"version"`
			Enabled  *bool  `json:"enabled"`
		}
		var entries []pluginEntry
		if agent == "codex" {
			var response struct {
				Installed []pluginEntry `json:"installed"`
			}
			if err := json.Unmarshal(output, &response); err != nil || response.Installed == nil {
				return false, "", errors.New("could not parse Codex installed-plugin inventory")
			}
			entries = response.Installed
		} else if err := json.Unmarshal(output, &entries); err != nil || entries == nil {
			return false, "", errors.New("could not parse Claude installed-plugin inventory")
		}
		var version string
		found := false
		for _, plugin := range entries {
			id := plugin.PluginID
			if agent == "claude" {
				id = plugin.ID
			}
			if id != "mirage@mirage-marketplace" {
				continue
			}
			if plugin.Enabled == nil {
				return false, "", errors.New("plugin inventory does not report whether Mirage is enabled")
			}
			if !*plugin.Enabled {
				continue
			}
			if plugin.Version == "" || plugin.Version == "unknown" {
				return false, "", errors.New("plugin inventory does not report the Mirage version")
			}
			if found && version != plugin.Version {
				return false, "", errors.New("multiple enabled Mirage versions are reported; resolve the conflicting installations")
			}
			found, version = true, plugin.Version
		}
		return found, version, nil
	case "opencode":
		const prefix = "github:MrGray17/Mirage#v"
		const suffix = "::path:integrations/opencode-plugin"
		var version string
		for _, line := range strings.Split(string(output), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 3 || fields[0] != "mirage" {
				continue
			}
			// OpenCode 2.4.3 reports ID VERSION SOURCE, with a Git revision
			// in VERSION for Git plugins. Older inventories reported enabled.
			// The requested release is taken from the pinned source tag;
			// this remains a registration check, not content attestation.
			revision := fields[1]
			validRevision := len(revision) >= 7 && len(revision) <= 40
			for _, ch := range revision {
				if !strings.ContainsRune("0123456789abcdef", ch) {
					validRevision = false
				}
			}
			if revision != "enabled" && !validRevision {
				continue
			}
			source := fields[2]
			if !strings.HasPrefix(source, prefix) || !strings.HasSuffix(source, suffix) {
				continue
			}
			current := strings.TrimSuffix(strings.TrimPrefix(source, prefix), suffix)
			if current == "" || (version != "" && current != version) {
				return false, "", errors.New("invalid or conflicting Mirage OpenCode version")
			}
			version = current
		}
		return version != "", version, nil
	default:
		return false, "", fmt.Errorf("unsupported coding-agent CLI %q", agent)
	}
}

func checkIntegrationPreview(ctx context.Context, runner mcpProposalRunner, scratchParent string) (returnErr error) {
	root, err := os.MkdirTemp(scratchParent, "mirage-check-")
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, os.RemoveAll(root)) }()
	const before = "Mirage preview check: before\n"
	const after = "Mirage preview check: after\n"
	target := filepath.Join(root, "check.txt")
	if err := os.WriteFile(target, []byte(before), 0o600); err != nil {
		return err
	}
	result, err := callProposalRunner(ctx, runner, root, proposalRequest{Mode: "preview", File: "check.txt", Content: after})
	if err != nil {
		return err
	}
	if result.Preview.File != "check.txt" || result.Preview.BeforeSHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(before))) ||
		result.Preview.AfterSHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(after))) {
		return errors.New("preview check returned unexpected file or content digests")
	}
	actual, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if string(actual) != before {
		return errors.New("preview changed the scratch file")
	}
	return nil
}
