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
	"path/filepath"
	"time"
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

// runIntegrationCheck exercises the real model-neutral preview path in a
// private scratch project. It never requests a commit or modifies a user's
// project, and does not require an agent, Docker or a local model.
func runIntegrationCheck(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: mirage check")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("locate user cache: %w", err)
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return fmt.Errorf("prepare user cache: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := checkIntegrationPreview(ctx, runMCPProposalContext, cache); err != nil {
		return fmt.Errorf("plugin preview check failed: %w; see docs/agent-harnesses.md", err)
	}
	_, err = fmt.Fprintln(stdout, "PLUGIN PREVIEW READY\nMirage verified a model-neutral preview without changing the scratch file.\nNo Docker, Ollama or model credentials required.\nRestart your agent and ask: Use Mirage to preview an edit to this file.\nAgent registration and apply are not tested by this check.")
	return err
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
