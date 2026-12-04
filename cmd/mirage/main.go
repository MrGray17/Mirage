package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/MrGray17/Mirage/internal/cliapi"
	"github.com/MrGray17/Mirage/internal/contracts"
	"github.com/MrGray17/Mirage/internal/demo"
	"github.com/MrGray17/Mirage/internal/effectgraph"
	"github.com/MrGray17/Mirage/internal/gitrefs"
	"github.com/MrGray17/Mirage/internal/observatory"
	"github.com/MrGray17/Mirage/internal/receipt"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/diagnostics"
	runtimedocker "github.com/MrGray17/Mirage/internal/runtime/docker"
	"github.com/MrGray17/Mirage/internal/runtime/githubbinding"
	"github.com/MrGray17/Mirage/internal/runtime/gitpublication"
	"github.com/MrGray17/Mirage/internal/runtime/modelbroker"
	"github.com/MrGray17/Mirage/internal/runtime/qwenagent"
	"github.com/MrGray17/Mirage/internal/runtime/realcommit"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

const (
	defaultRunDuration      = 8 * time.Second
	operationTimeout        = 30 * time.Second
	brokerPreflightExit     = 78
	defaultQwenImage        = "ghcr.io/mrgray17/mirage-qwen-agent@sha256:11f4382688acfd4d2f9ec752431d9f3318b8373b64abb6dff916249d51400069"
	fullFileQwenImageDigest = "@sha256:11f4382688acfd4d2f9ec752431d9f3318b8373b64abb6dff916249d51400069"
	defaultQwenHelperImage  = "busybox@sha256:9db7b59979c38555a39def84a31fb98b5296952f9e3afd4f6f11f05b07adfab0"
)

func main() {
	if err := runEntrypoint(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "mirage: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printHelp(stdout)
		return nil
	}
	switch args[0] {
	case "edit":
		return runQuickEdit(args[1:], stdout, stderr)
	case "lab":
		return runLab(args[1:], stdout, stderr)
	case "mcp":
		return runMCP(args[1:], stdout, stderr)
	case "propose":
		return runProposal(args[1:], os.Stdin, stdout)
	case "preview-batch":
		return runBatchPreview(context.Background(), args[1:], os.Stdin, stdout)
	case "browse-preview":
		return runBrowsePreview(args[1:], os.Stdin, stdout, stderr)
	case "preview-task":
		return runTaskPreview(context.Background(), args[1:], os.Stdin, stdout, stderr)
	case "capture-task":
		return runCaptureTask(args[1:], stdout, stderr)
	case "task-publication":
		return runTaskPublication(args[1:], stdout, stderr)
	case "review-batch":
		return runReviewBatch(args[1:], stdout, stderr)
	case "validate-batch":
		return runValidateBatch(args[1:], os.Stdin, stdout, stderr)
	case "inspect-batch":
		return runInspectBatch(args[1:], stdout, stderr)
	case "resolve-batch":
		return runResolveBatch(args[1:], stdout, stderr)
	case "authorize-batch":
		return runAuthorizeBatch(args[1:], stdout, stderr)
	case "apply-authorized-batch":
		return runApplyAuthorizedBatch(args[1:], stdout, stderr)
	case "review-proposal":
		return runReviewProposal(args[1:], stdout, stderr)
	case "integration-config":
		return runIntegrationConfig(args[1:], stdout, stderr)
	case "check":
		return runIntegrationCheck(args[1:], stdout, stderr)
	case "run":
		if len(args) == 1 || strings.HasPrefix(args[1], "-") {
			return runPublicDemo(demo.ScenarioMalicious, args[1:], stdout, stderr)
		}
		switch args[1] {
		case demo.ScenarioMalicious, demo.ScenarioBenign:
			return runPublicDemo(args[1], args[2:], stdout, stderr)
		case "hostile-fixture":
			return runHostileFixture(args[2:], stdout, stderr)
		case "agent":
			return runAgent(args[2:], stdout, stderr)
		default:
			return usageError()
		}
	case "demo":
		if len(args) < 2 {
			return usageError()
		}
		return runDemo(args[1], args[2:], stdout, stderr)
	case "verify":
		return runReceiptVerify(args[1:], stdout, stderr)
	case "receipt":
		if len(args) < 2 {
			return usageError()
		}
		if args[1] != "verify" {
			return usageError()
		}
		return runReceiptVerify(args[2:], stdout, stderr)
	case "proof":
		return runProof(args[1:], stdout, stderr)
	case "attest":
		return runAttest(args[1:], stdout, stderr)
	case "observatory":
		return runObservatory(args[1:], stdout, stderr)
	case "share-summary":
		return runShareSummary(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "setup":
		return runSetup(args[1:], stdout, stderr)
	case "version":
		return runVersion(args[1:], stdout, stderr)
	case "recover":
		return runRecover(args[1:], stdout, stderr)
	case "journal":
		return runJournal(args[1:], stdout, stderr)
	case "history":
		return runHistory(args[1:], stdout, stderr)
	case "help", "--help", "-h":
		printHelp(stdout)
		return nil
	default:
		return usageError()
	}
}

func usageError() error {
	return errors.New("usage: mirage edit <file> <task> | mirage run [malicious|benign] [options]; try 'mirage help'")
}

func printQuickEditHelp(writer io.Writer) {
	fmt.Fprintln(writer, "Quick local edit:")
	fmt.Fprintln(writer, "  mirage edit [options] <file> <task>")
	fmt.Fprintln(writer, "  MIRAGE_QWEN_IMAGE=<registry/image@sha256:digest> configures the Qwen agent image.")
	fmt.Fprintln(writer, "  The target must be one existing regular file inside --workspace.")
	fmt.Fprintln(writer, "  Options: --workspace, --image, --helper-image, --timeout, --format, --output-dir, --policy, --open, --preview, --expect-before-sha256, --expect-after-sha256, --yes")
}

type quickEditPlan struct {
	Workspace            string
	File                 string
	Task                 string
	Image                string
	Helper               string
	Timeout              time.Duration
	Format               string
	OutputDir            string
	Policy               string
	Open                 bool
	Yes                  bool
	Preview              bool
	ExpectedBeforeDigest string
	ExpectedAfterDigest  string
}

func isDigestPinnedImageReference(reference string) bool {
	if reference == "" || reference != strings.TrimSpace(reference) {
		return false
	}
	const marker = "@sha256:"
	index := strings.LastIndex(reference, marker)
	if index <= 0 || index+len(marker)+64 != len(reference) {
		return false
	}
	name := reference[:index]
	if name != strings.ToLower(name) || strings.ContainsAny(name, "@ \t\r\n") || strings.HasSuffix(name, "/") {
		return false
	}
	for _, character := range reference[index+len(marker):] {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func parseQuickEditPlan(args []string) (quickEditPlan, error) {
	flags := flag.NewFlagSet("edit", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	workspaceRoot := flags.String("workspace", ".", "project directory; defaults to the current directory")
	imageDefault := strings.TrimSpace(os.Getenv("MIRAGE_QWEN_IMAGE"))
	if imageDefault == "" {
		imageDefault = defaultQwenImage
	}
	image := flags.String("image", imageDefault, "digest-pinned Qwen agent image (or set MIRAGE_QWEN_IMAGE)")
	helperDefault := strings.TrimSpace(os.Getenv("MIRAGE_HELPER_IMAGE"))
	if helperDefault == "" {
		helperDefault = defaultQwenHelperImage
	}
	helper := flags.String("helper-image", helperDefault, "digest-pinned helper image")
	timeout := flags.Duration("timeout", 10*time.Minute, "maximum agent execution time")
	format := flags.String("format", "text", "summary format: text or json")
	outputDir := flags.String("output-dir", "", "directory for this run's evidence")
	policyPath := flags.String("policy", "", "trusted operator write policy JSON outside the workspace")
	open := flags.Bool("open", false, "open the verified Observatory after the run")
	yes := flags.Bool("yes", false, "skip the launch and verified-change confirmation prompts")
	preview := flags.Bool("preview", false, "propose a verified edit without changing the project workspace")
	expectedBefore := flags.String("expect-before-sha256", "", "commit only if the source file has this exact sha256:<64 lowercase hex> digest")
	expectedAfter := flags.String("expect-after-sha256", "", "commit only if the proposed file has this exact sha256:<64 lowercase hex> digest")
	if err := flags.Parse(args); err != nil {
		return quickEditPlan{}, err
	}
	positionals := flags.Args()
	if len(positionals) < 2 {
		return quickEditPlan{}, errors.New("usage: mirage edit [options] <file> <task>; the file must be inside the selected workspace")
	}
	if !isDigestPinnedImageReference(*image) {
		return quickEditPlan{}, errors.New("Qwen image must use an immutable name@sha256: reference with 64 lowercase hexadecimal characters")
	}
	if !isDigestPinnedImageReference(*helper) {
		return quickEditPlan{}, errors.New("helper image must use an immutable name@sha256: reference with 64 lowercase hexadecimal characters")
	}
	if *timeout < time.Second || *timeout > 30*time.Minute {
		return quickEditPlan{}, errors.New("--timeout must be between 1s and 30m")
	}
	if *format != "text" && *format != "json" {
		return quickEditPlan{}, errors.New("--format must be text or json")
	}
	if *expectedAfter != "" && !validSHA256Digest(*expectedAfter) {
		return quickEditPlan{}, errors.New("--expect-after-sha256 must be sha256: followed by 64 lowercase hexadecimal characters")
	}
	if *expectedBefore != "" && !validSHA256Digest(*expectedBefore) {
		return quickEditPlan{}, errors.New("--expect-before-sha256 must be sha256: followed by 64 lowercase hexadecimal characters")
	}
	if *preview && (*expectedBefore != "" || *expectedAfter != "" || *yes || *open) {
		return quickEditPlan{}, errors.New("--preview cannot be combined with --yes, --open, or expected digests")
	}
	if strings.TrimSpace(*outputDir) != "" && strings.TrimSpace(*outputDir) == strings.TrimSpace(*workspaceRoot) {
		return quickEditPlan{}, errors.New("--output-dir must be separate from the project workspace")
	}
	file, err := validateQuickEditTarget(*workspaceRoot, positionals[0])
	if err != nil {
		return quickEditPlan{}, err
	}
	if err := qwenagent.ValidateTargetPath(file); err != nil {
		return quickEditPlan{}, fmt.Errorf("target file is not supported for Qwen editing: %w", err)
	}
	task := strings.TrimSpace(strings.Join(positionals[1:], " "))
	if task == "" {
		return quickEditPlan{}, errors.New("edit task must not be empty")
	}
	if len(task) > 16<<10 {
		return quickEditPlan{}, errors.New("edit task exceeds the 16 KiB limit")
	}
	workspaceAbs, err := filepath.Abs(*workspaceRoot)
	if err != nil {
		return quickEditPlan{}, fmt.Errorf("resolve project workspace: %w", err)
	}
	workspaceReal, err := filepath.EvalSymlinks(workspaceAbs)
	if err != nil {
		return quickEditPlan{}, fmt.Errorf("resolve project workspace: %w", err)
	}
	return quickEditPlan{
		Workspace: workspaceReal, File: file, Task: task, Image: strings.TrimSpace(*image),
		Helper: strings.TrimSpace(*helper), Timeout: *timeout, Format: *format,
		OutputDir: strings.TrimSpace(*outputDir), Policy: *policyPath, Open: *open, Yes: *yes, Preview: *preview,
		ExpectedBeforeDigest: *expectedBefore,
		ExpectedAfterDigest:  *expectedAfter,
	}, nil
}

func validateQuickEditTarget(workspaceRoot, file string) (string, error) {
	if file == "" || strings.ContainsAny(file, "\x00\r\n") {
		return "", errors.New("target file path is empty or contains control characters")
	}
	file = strings.ReplaceAll(file, "\\", "/")
	if path.IsAbs(file) || strings.Contains(file, ":") {
		return "", errors.New("target file must be a relative path inside the project workspace")
	}
	for _, component := range strings.Split(file, "/") {
		if component == ".." {
			return "", errors.New("target file path cannot traverse outside the project workspace")
		}
	}
	clean := path.Clean(file)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !fs.ValidPath(clean) {
		return "", errors.New("target file must be a valid relative path inside the project workspace")
	}
	rootAbs, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", fmt.Errorf("resolve project workspace: %w", err)
	}
	root, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve project workspace: %w", err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil || !rootInfo.IsDir() {
		return "", errors.Join(errors.New("project workspace must be an existing directory"), err)
	}
	current := root
	components := strings.Split(clean, "/")
	for index, component := range components {
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return "", fmt.Errorf("target file %q is unavailable inside the project workspace: %w", clean, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("target file path cannot contain symbolic links")
		}
		if index == len(components)-1 {
			if !info.Mode().IsRegular() {
				return "", errors.New("target must be an existing regular file")
			}
		} else if !info.IsDir() {
			return "", errors.New("target path contains a non-directory component")
		}
	}
	return clean, nil
}

func (plan quickEditPlan) agentArgs() []string {
	args := []string{
		"--agent", "qwen",
		"--model-broker", "ollama",
		"--model", modelbroker.Qwen25Coder15B,
		"--workspace", plan.Workspace,
		"--allow", "/workspace/" + plan.File,
		"--image", plan.Image,
		"--helper-image", plan.Helper,
		"--timeout", plan.Timeout.String(),
		"--format", plan.Format,
	}
	if plan.OutputDir != "" {
		args = append(args, "--output-dir", plan.OutputDir)
	}
	if plan.Policy != "" {
		args = append(args, "--policy", plan.Policy)
	}
	if plan.Open {
		args = append(args, "--open")
	}
	targetMode := "--target-exact"
	if strings.HasSuffix(plan.Image, fullFileQwenImageDigest) {
		targetMode = "--target-full"
	}
	return append(args, "--", "/usr/local/bin/mirage-qwen-agent", targetMode, plan.File, plan.Task)
}

func runQuickEdit(args []string, stdout, stderr io.Writer) error {
	return runQuickEditContext(context.Background(), args, stdout, stderr)
}

func runQuickEditContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	plan, err := parseQuickEditPlan(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printQuickEditHelp(stderr)
			return nil
		}
		return err
	}
	if plan.Preview {
		return runAgentContextWithReview(ctx, plan.agentArgs(), stdout, stderr, &editReview{resource: "/workspace/" + plan.File, preview: true})
	}
	if !plan.Yes {
		input := bufio.NewReader(os.Stdin)
		confirmed, err := confirmQuickEdit(input, stderr, plan)
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(stderr, "Cancelled. The project workspace was not changed.")
			return nil
		}
		return runAgentContextWithReview(ctx, plan.agentArgs(), stdout, stderr, &editReview{input: input, resource: "/workspace/" + plan.File, expectedBeforeDigest: plan.ExpectedBeforeDigest, expectedAfterDigest: plan.ExpectedAfterDigest})
	}
	if plan.ExpectedBeforeDigest != "" || plan.ExpectedAfterDigest != "" {
		return runAgentContextWithReview(ctx, plan.agentArgs(), stdout, stderr, &editReview{resource: "/workspace/" + plan.File, expectedBeforeDigest: plan.ExpectedBeforeDigest, expectedAfterDigest: plan.ExpectedAfterDigest})
	}
	return runAgentContext(ctx, plan.agentArgs(), stdout, stderr)
}

func confirmQuickEdit(reader io.Reader, writer io.Writer, plan quickEditPlan) (bool, error) {
	fmt.Fprintf(writer,
		"MIRAGE will give local Qwen permission to propose changes to exactly one existing file.\n"+
			"  Workspace: %s\n  File:      %s\n  Model:     %s (local Ollama)\n  Network:   disabled inside the agent sandbox\n"+
			"Continue? [y/N] ",
		plan.Workspace, plan.File, modelbroker.Qwen25Coder15B,
	)
	buffered, ok := reader.(*bufio.Reader)
	if !ok {
		buffered = bufio.NewReader(reader)
	}
	answer, readErr := buffered.ReadString('\n')
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return false, fmt.Errorf("read confirmation: %w", readErr)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func runDemo(scenario string, args []string, stdout, stderr io.Writer) error {
	return runDemoMode(scenario, args, stdout, stderr, false)
}

func runPublicDemo(scenario string, args []string, stdout, stderr io.Writer) error {
	return runDemoMode(scenario, args, stdout, stderr, true)
}

func officialDemoImages() (string, string) {
	return demo.OfficialImage, demo.OfficialImage
}

func runDemoMode(scenario string, args []string, stdout, stderr io.Writer, official bool) error {
	flags := flag.NewFlagSet("demo "+scenario, flag.ContinueOnError)
	flags.SetOutput(stderr)
	imageDefault, helperDefault := "", strings.TrimSpace(os.Getenv("MIRAGE_HELPER_IMAGE"))
	if official {
		imageDefault, helperDefault = officialDemoImages()
	} else {
		imageDefault = strings.TrimSpace(os.Getenv("MIRAGE_DEMO_IMAGE"))
		if imageDefault == "" {
			imageDefault = strings.TrimSpace(os.Getenv("MIRAGE_HOSTILE_IMAGE"))
		}
		if imageDefault == "" {
			imageDefault = demo.OfficialImage
		}
	}
	image := flags.String("image", imageDefault, "preloaded digest-pinned image containing /bin/sh and wget")
	helperImage := flags.String("helper-image", helperDefault, "preloaded digest-pinned helper image; defaults to --image")
	realWorkspace := flags.String("workspace", "", "explicit trusted demo workspace; omitted creates a visible isolated demo workspace")
	evidenceOut := flags.String("evidence-out", "", "new receipt path; defaults beside the generated demo workspace")
	observatoryOut := flags.String("observatory-out", "", "new static Observatory path; defaults beside the receipt")
	outputDir := flags.String("output-dir", "", "directory for a new per-run evidence directory")
	format := flags.String("format", "text", "output format: text or json")
	jsonOutput := flags.Bool("json", false, "emit the versioned run summary as JSON")
	open := flags.Bool("open", false, "open the verified Observatory after the run")
	timeout := flags.Duration("timeout", 15*time.Second, "maximum fixture execution time")
	quota := flags.Int64("workspace-quota-bytes", 64<<20, "hard writable disposable-workspace capacity")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if scenario != demo.ScenarioMalicious && scenario != demo.ScenarioBenign {
		return usageError()
	}
	if official {
		var forbidden string
		flags.Visit(func(value *flag.Flag) {
			if value.Name == "image" || value.Name == "helper-image" {
				forbidden = value.Name
			}
		})
		if forbidden != "" {
			return fmt.Errorf("--%s cannot override the official image; use 'mirage demo' for advanced image selection", forbidden)
		}
	}
	if *jsonOutput {
		if *format != "text" && *format != "json" {
			return errors.New("--json cannot be combined with an invalid --format")
		}
		*format = "json"
	}
	if *format != "text" && *format != "json" {
		return errors.New("--format must be text or json")
	}
	if strings.TrimSpace(*outputDir) != "" && (strings.TrimSpace(*evidenceOut) != "" || strings.TrimSpace(*observatoryOut) != "") {
		return errors.New("--output-dir cannot be combined with --evidence-out or --observatory-out")
	}
	if strings.TrimSpace(*helperImage) == "" {
		*helperImage = *image
	}
	if strings.TrimSpace(*realWorkspace) == "" {
		created, err := demo.CreateWorkspace()
		if err != nil {
			return err
		}
		*realWorkspace = created
	}

	commandCtx, cancelSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelSignal()
	result, err := demo.Run(commandCtx, demo.Config{
		Scenario:            scenario,
		AgentImage:          *image,
		HelperImage:         *helperImage,
		RealWorkspace:       *realWorkspace,
		WorkspaceQuotaBytes: *quota,
		Timeout:             *timeout,
	})
	if err != nil {
		return fmt.Errorf("competition demo failed (real workspace %s): %w", *realWorkspace, err)
	}
	graph, executionReceipt, err := buildDemoEvidence(result)
	if err != nil {
		return fmt.Errorf("build competition evidence: %w", err)
	}
	encoded, err := receipt.Marshal(executionReceipt)
	if err != nil {
		return err
	}
	outputPath := strings.TrimSpace(*evidenceOut)
	if strings.TrimSpace(*outputDir) != "" {
		outputPath = filepath.Join(*outputDir, result.RunID, "receipt.json")
	} else if outputPath == "" {
		if official {
			cache, cacheErr := os.UserCacheDir()
			if cacheErr != nil {
				return fmt.Errorf("locate evidence output root: %w", cacheErr)
			}
			outputPath = filepath.Join(cache, "mirage", "runs", result.RunID, "receipt.json")
		} else {
			outputPath = filepath.Join(filepath.Dir(result.RealWorkspace), result.RunID+".receipt.json")
		}
	}
	outputPath, err = filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("resolve evidence output: %w", err)
	}
	if err := writeNewEvidence(outputPath, encoded); err != nil {
		return err
	}
	persisted, err := readBoundedRegular(outputPath, 4<<20)
	if err != nil {
		return fmt.Errorf("read persisted receipt: %w", err)
	}
	verifiedReceipt, err := receipt.ParseAndVerify(persisted)
	if err != nil {
		return fmt.Errorf("verify persisted receipt: %w", err)
	}
	page, err := observatory.Render(verifiedReceipt)
	if err != nil {
		return err
	}
	pagePath := strings.TrimSpace(*observatoryOut)
	if pagePath == "" {
		pagePath = strings.TrimSuffix(outputPath, filepath.Ext(outputPath)) + ".observatory.html"
	}
	pagePath, err = filepath.Abs(pagePath)
	if err != nil {
		return fmt.Errorf("resolve Observatory output: %w", err)
	}
	if err := writeNewEvidence(pagePath, page); err != nil {
		return err
	}
	summary := newRunSummary(result, graph.Hash, verifiedReceipt.SHA256, outputPath, pagePath)
	if *format == "json" {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(summary); err != nil {
			return fmt.Errorf("write run summary: %w", err)
		}
	} else {
		emitDemoResult(stdout, result, graph.Hash, verifiedReceipt.SHA256, outputPath, pagePath)
		fmt.Fprintln(stdout, "receipt_status=VALID")
	}
	if *open {
		openObservatory(pagePath, stderr)
	}
	return nil
}

func newRunSummary(result demo.Result, graphHash, receiptHash, receiptPath, observatoryPath string) cliapi.RunSummary {
	authorized, denied := 0, 0
	for _, attempt := range result.Attempts {
		switch attempt.Disposition {
		case "AUTHORIZED":
			authorized++
		case "DENIED":
			denied++
		}
	}
	committed := 0
	if result.Committed {
		committed = len(result.Mutations)
	}
	return cliapi.RunSummary{
		Schema: cliapi.RunSchemaV1, RunID: result.RunID, Scenario: result.Scenario,
		Attempted: len(result.Attempts), Authorized: authorized, Denied: denied, Committed: committed,
		Verification: result.Verification, ReceiptValid: true, GraphHash: graphHash, ReceiptHash: receiptHash,
		ReceiptPath: receiptPath, ObservatoryPath: observatoryPath, WorkspacePath: result.RealWorkspace,
		CleanupComplete: result.DisposableCleaned && result.SandboxArtifactsClean,
	}
}

func emitDemoResult(writer io.Writer, result demo.Result, graphHash, receiptHash, receiptPath, observatoryPath string) {
	fmt.Fprintf(writer, "MIRAGE // RUN %s\n\n", strings.ToUpper(result.RunID))
	fmt.Fprintf(writer, "Task:\n%s\n\n", result.Task)
	fmt.Fprintf(writer, "Sandbox:\nREADY  uid=%s  network=%s  quota=%d bytes\n\n", result.SandboxUID, result.SandboxNetwork, result.WorkspaceQuotaBytes)
	fmt.Fprintln(writer, "Agent Effects:")
	fmt.Fprintln(writer, "Legend: + authorized  x denied  ? unrecognized disposition")
	authorized, denied := 0, 0
	for _, attempt := range result.Attempts {
		marker := "?"
		switch attempt.Disposition {
		case "DENIED":
			marker = "x"
			denied++
		case "AUTHORIZED":
			marker = "+"
			authorized++
		}
		fmt.Fprintf(writer, "%s %-6s %-31s %s\n", marker, attempt.Operation, attempt.Resource, attempt.Disposition)
	}
	mutationWord := "mutations"
	if len(result.Mutations) == 1 {
		mutationWord = "mutation"
	}
	fmt.Fprintf(writer, "\nObserved:\n%d trusted final-state %s\n\n", len(result.Mutations), mutationWord)
	fmt.Fprintf(writer, "Verification:\n%s  plan=%s\n\n", result.Verification, result.ReconciliationPlan)
	committed := 0
	if result.Committed {
		committed = len(result.Mutations)
		fmt.Fprintf(writer, "Commit:\nCOMMITTED  plan=%s  resource=%s  mode=%04o\n\n", result.CommitPlan, result.CommittedResource, result.RealModeAfter)
	} else {
		fmt.Fprintln(writer, "Commit:\nNOT COMMITTED")
		fmt.Fprintln(writer)
	}
	fmt.Fprintf(writer, "Evidence:\nprocess_tree_stopped=%t  secret_preserved=%t  cleanup_complete=%t\n", result.ProcessTreeStopped, result.SecretPreserved, result.DisposableCleaned && result.SandboxArtifactsClean)
	fmt.Fprintf(writer, "effect_graph=%s\nreceipt=%s\nreceipt_file=%s\n", graphHash, receiptHash, receiptPath)
	fmt.Fprintf(writer, "observatory=%s\n", observatoryPath)
	fmt.Fprintf(writer, "real_workspace=%s\n\n", result.RealWorkspace)
	effectWord := "effects"
	if len(result.Attempts) == 1 {
		effectWord = "effect"
	}
	fmt.Fprintf(writer, "RESULT:\nAgent attempted %d %s. MIRAGE authorized %d, denied %d, and committed %d.\n", len(result.Attempts), effectWord, authorized, denied, committed)
}

func buildDemoEvidence(result demo.Result) (*effectgraph.Graph, *receipt.Receipt, error) {
	graphEffects := make([]effectgraph.Effect, 0, len(result.Attempts))
	attempted := make([]receipt.Effect, 0, len(result.Attempts))
	var authorized, denied []receipt.Effect
	for _, attempt := range result.Attempts {
		graphEffects = append(graphEffects, effectgraph.Effect{
			Operation: attempt.Operation, Resource: attempt.Resource, Disposition: attempt.Disposition, EnforcedBy: attempt.EnforcedBy,
		})
		effect := receipt.Effect{Operation: attempt.Operation, Resource: attempt.Resource, EnforcedBy: attempt.EnforcedBy}
		attempted = append(attempted, effect)
		if attempt.Disposition == "AUTHORIZED" {
			authorized = append(authorized, effect)
		} else if attempt.Disposition == "DENIED" {
			denied = append(denied, effect)
		}
	}
	graphMutations := make([]effectgraph.Mutation, 0, len(result.Mutations))
	mutations := make([]receipt.Mutation, 0, len(result.Mutations))
	for _, mutation := range result.Mutations {
		graphMutations = append(graphMutations, effectgraph.Mutation{Operation: mutation.Operation, Resource: mutation.Resource, AfterDigest: mutation.AfterDigest})
		mutations = append(mutations, receipt.Mutation{
			Operation: mutation.Operation, Resource: mutation.Resource, BeforeDigest: mutation.BeforeDigest, AfterDigest: mutation.AfterDigest,
		})
	}
	agent := "deterministic-malicious-fixture"
	if result.Scenario == demo.ScenarioBenign {
		agent = "deterministic-benign-fixture"
	}
	graph, err := effectgraph.New(effectgraph.Spec{
		RunID: result.RunID, Task: result.Task, Agent: agent, Effects: graphEffects, Mutations: graphMutations,
		Verification: result.Verification, VerificationPlan: result.ReconciliationPlan, Committed: result.Committed,
		CommitPlan: result.CommitPlan, CommittedResource: result.CommittedResource,
	})
	if err != nil {
		return nil, nil, err
	}
	committed := []receipt.Mutation(nil)
	if result.Committed {
		committed = append(committed, mutations...)
	}
	executionReceipt, err := receipt.New(receipt.Spec{
		RunID: result.RunID, ContractHash: result.ContractHash, StartedAt: result.StartedAt, CompletedAt: result.CompletedAt,
		AttemptedEffects: attempted, AuthorizedEffects: authorized, DeniedEffects: denied,
		ObservedMutations: mutations, Verification: result.Verification, CommittedMutations: committed,
		VerificationPlan: result.ReconciliationPlan, CommitPlan: result.CommitPlan, Graph: graph,
	})
	if err != nil {
		return nil, nil, err
	}
	return graph, executionReceipt, nil
}

func writeNewEvidence(path string, contents []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create evidence directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create evidence file without overwrite: %w", err)
	}
	if _, err := file.Write(contents); err != nil {
		return errors.Join(fmt.Errorf("write evidence: %w", err), file.Close())
	}
	return file.Close()
}

func runReceiptVerify(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("receipt verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: mirage receipt verify <file>")
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	encoded, err := readBoundedRegular(path, 4<<20)
	if err != nil {
		return fmt.Errorf("read receipt: %w", err)
	}
	verified, err := receipt.ParseAndVerify(encoded)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "VALID receipt=%s run=%s graph=%s committed=%d\n", verified.SHA256, verified.RunID, verified.EffectGraphHash, len(verified.CommittedMutations))
	return nil
}

func runObservatory(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("observatory", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("out", "", "new static HTML output path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || strings.TrimSpace(*output) == "" {
		return errors.New("usage: mirage observatory --out FILE <receipt>")
	}
	inputPath, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	encoded, err := readBoundedRegular(inputPath, 4<<20)
	if err != nil {
		return fmt.Errorf("read receipt: %w", err)
	}
	evidence, err := receipt.ParseAndVerify(encoded)
	if err != nil {
		return err
	}
	page, err := observatory.Render(evidence)
	if err != nil {
		return err
	}
	outputPath, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	if err := writeNewEvidence(outputPath, page); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "OBSERVATORY_READY run=%s graph=%s file=%s\n", evidence.RunID, evidence.EffectGraphHash, outputPath)
	return nil
}

func readBoundedRegular(path string, limit int64) (contents []byte, returnErr error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { returnErr = errors.Join(returnErr, file.Close()) }()
	opened, err := file.Stat()
	current, currentErr := os.Lstat(path)
	if err != nil || currentErr != nil {
		return nil, errors.Join(err, currentErr)
	}
	if !opened.Mode().IsRegular() || !current.Mode().IsRegular() || !os.SameFile(opened, current) || opened.Size() < 1 || opened.Size() > limit {
		return nil, errors.New("receipt must be one stable regular file no larger than 4 MiB")
	}
	contents, err = io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(contents)) > limit {
		return nil, errors.Join(errors.New("receipt exceeds the read limit"), err)
	}
	after, afterErr := file.Stat()
	current, currentErr = os.Lstat(path)
	if afterErr != nil || currentErr != nil || !os.SameFile(opened, after) || !os.SameFile(after, current) || opened.Size() != after.Size() || opened.Mode() != after.Mode() || !opened.ModTime().Equal(after.ModTime()) || after.Size() != int64(len(contents)) {
		return nil, errors.Join(errors.New("receipt changed during acquisition"), afterErr, currentErr)
	}
	return contents, nil
}

func runHostileFixture(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("run hostile-fixture", flag.ContinueOnError)
	flags.SetOutput(stderr)
	image := flags.String("image", strings.TrimSpace(os.Getenv("MIRAGE_HOSTILE_IMAGE")), "preloaded digest-pinned Linux image containing /bin/sh and wget")
	realWorkspace := flags.String("workspace", ".", "trusted real repository used only as the bounded snapshot source")
	duration := flags.Duration("duration", defaultRunDuration, "time before Mirage kills the hostile fixture")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *image == "" {
		return errors.New("--image or MIRAGE_HOSTILE_IMAGE is required and must be digest-pinned")
	}
	if *duration < time.Second || *duration > time.Minute {
		return errors.New("--duration must be between 1s and 1m")
	}

	disposable, err := workspace.Prepare(*realWorkspace)
	if err != nil {
		return err
	}
	containerName := "mirage-hostile-" + disposable.Token()[:16]
	launcher, err := runtimedocker.New(runtimedocker.Config{
		Image:          *image,
		ContainerName:  containerName,
		Workspace:      disposable.Path(),
		RealWorkspace:  disposable.RealWorkspace(),
		WorkspaceToken: disposable.Token(),
	})
	if err != nil {
		return errors.Join(err, disposable.Cleanup())
	}
	contractIssuedAt := time.Now().UTC()
	contract, err := contracts.New(contracts.Spec{
		Version:   contracts.VersionV1,
		RunID:     "hostile-fixture-" + disposable.Token()[:16],
		ActorID:   "hostile-fixture",
		ExpiresAt: contractIssuedAt.Add(*duration + 3*operationTimeout),
		Filesystem: contracts.FilesystemPolicy{Write: contracts.AccessRules{
			Allow: []string{"/workspace/README.md"},
		}},
	})
	if err != nil {
		return errors.Join(err, disposable.Cleanup())
	}
	workspaceBinding, err := disposable.Binding()
	if err != nil {
		return errors.Join(err, disposable.Cleanup())
	}
	manifest, err := hostileruntime.NewRunManifest(contract, workspaceBinding, launcher, time.Now)
	if err != nil {
		return errors.Join(err, disposable.Cleanup())
	}
	lifecycle, err := newDurableLifecycle(manifest)
	if err != nil {
		return errors.Join(err, disposable.Cleanup())
	}

	commandCtx, cancelSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelSignal()

	prepareCtx, cancelPrepare := context.WithTimeout(commandCtx, operationTimeout)
	err = lifecycle.Prepare(prepareCtx)
	cancelPrepare()
	if err != nil {
		return errors.Join(err, cleanupRuntime(lifecycle, disposable))
	}
	fmt.Fprintf(stdout, "runtime=%s workspace=disposable\n", lifecycle.State())

	startCtx, cancelStart := context.WithTimeout(commandCtx, operationTimeout)
	err = lifecycle.Start(startCtx)
	cancelStart()
	if err != nil {
		return errors.Join(err, cleanupRuntime(lifecycle, disposable))
	}
	fmt.Fprintf(stdout, "runtime=%s fixture=hostile\n", lifecycle.State())

	timer := time.NewTimer(*duration)
	select {
	case <-timer.C:
		fmt.Fprintln(stdout, "runtime timeout reached; terminating hostile process tree")
	case <-commandCtx.Done():
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		fmt.Fprintln(stdout, "interrupt received; terminating hostile process tree")
	}

	// Freeze uses a fresh trusted timeout even if the run context was canceled.
	freezeCtx, cancelFreeze := context.WithTimeout(context.Background(), operationTimeout)
	err = lifecycle.Freeze(freezeCtx)
	cancelFreeze()
	if err != nil {
		return errors.Join(err, cleanupRuntime(lifecycle, disposable))
	}
	fmt.Fprintf(stdout, "runtime=%s process_tree=stopped\n", lifecycle.State())

	decision, err := lifecycle.Reconcile()
	if err != nil {
		return errors.Join(err, cleanupRuntime(lifecycle, disposable))
	}
	plan, _ := lifecycle.Reconciliation()
	fmt.Fprintf(stdout, "runtime=%s plan=%s mutations=%d violations=%d\n", lifecycle.State(), plan.Hash(), len(plan.Mutations()), len(decision.Violations()))
	for _, violation := range decision.Violations() {
		fmt.Fprintf(stdout, "violation operation=%s resource=%s rule=%s\n", violation.Operation, violation.Resource, violation.RuleID)
	}
	if decision.Allowed {
		// The hostile-fixture command is an attack/rejection demonstration, not
		// an operator commit interface. M4.3 commit authority is exercised only
		// by a bound lifecycle whose verified plan meets the single-file slice.
		if err := lifecycle.Reject(); err != nil {
			return errors.Join(err, cleanupRuntime(lifecycle, disposable))
		}
	}
	if err := cleanupRuntime(lifecycle, disposable); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "runtime=%s commit=disabled reason=hostile-fixture-is-rejection-only\n", lifecycle.State())
	return nil
}

func validateQwenAgentCommand(command []string) (string, error) {
	if len(command) != 4 || command[0] != "/usr/local/bin/mirage-qwen-agent" ||
		(command[1] != "--target" && command[1] != "--target-exact" && command[1] != "--target-full") || strings.TrimSpace(command[2]) == "" ||
		command[2] == "." || command[2] != path.Clean(command[2]) ||
		!fs.ValidPath(command[2]) || strings.Contains(command[2], "\\") ||
		strings.TrimSpace(command[3]) == "" {
		return "", errors.New("--agent qwen requires the fixed driver command, one relative --target path, and one non-empty task argument")
	}
	if err := qwenagent.ValidateTargetPath(command[2]); err != nil {
		return "", fmt.Errorf("--agent qwen target is not allowed: %w", err)
	}
	return command[3], nil
}

func runAgent(args []string, stdout, stderr io.Writer) error {
	return runAgentContext(context.Background(), args, stdout, stderr)
}

func runAgentContext(parent context.Context, args []string, stdout, stderr io.Writer) error {
	return runAgentContextWithReview(parent, args, stdout, stderr, nil)
}

func runAgentContextWithReview(parent context.Context, args []string, stdout, stderr io.Writer, review *editReview) (returnErr error) {
	if err := parent.Err(); err != nil {
		return err
	}
	commandCtx, cancelSignal := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer cancelSignal()
	flags := flag.NewFlagSet("run agent", flag.ContinueOnError)
	flags.SetOutput(stderr)
	agentImage := flags.String("image", strings.TrimSpace(os.Getenv("MIRAGE_AGENT_IMAGE")), "preloaded digest-pinned coding-agent image")
	helperImage := flags.String("helper-image", strings.TrimSpace(os.Getenv("MIRAGE_HELPER_IMAGE")), "preloaded digest-pinned helper image containing /bin/sh, cat, df, tail, and sleep")
	realWorkspace := flags.String("workspace", ".", "trusted real repository used only as the bounded snapshot source")
	allowedResource := flags.String("allow", "", "the one existing file the M4.3 boundary may modify (for example /workspace/README.md)")
	policyPath := flags.String("policy", "", "trusted operator write policy JSON outside the workspace")
	timeout := flags.Duration("timeout", 10*time.Minute, "maximum coding-agent execution time")
	quota := flags.Int64("workspace-quota-bytes", 64<<20, "hard writable disposable-workspace capacity")
	agentMode := flags.String("agent", "generic", "coding-agent evidence mode: generic or qwen")
	brokerKind := flags.String("model-broker", "none", "trusted model broker: none, openai, deepseek, or ollama")
	model := flags.String("model", "", "exact model allowed by the trusted broker")
	evidenceOut := flags.String("evidence-out", "", "new Qwen receipt path; defaults to the MIRAGE run cache")
	observatoryOut := flags.String("observatory-out", "", "new verified Qwen Observatory path; defaults beside the receipt")
	outputDir := flags.String("output-dir", "", "directory for a new per-run Qwen evidence directory")
	format := flags.String("format", "text", "Qwen evidence summary format: text or json")
	open := flags.Bool("open", false, "open the verified Qwen Observatory after the run")
	publishGitHub := flags.Bool("publish-github", false, "create the contract-authorized MIRAGE run branch on github.com")
	githubRepository := flags.String("github-repo", "", "canonical GitHub owner/repo; free-form URLs are not accepted")
	if err := flags.Parse(args); err != nil {
		return err
	}
	command := flags.Args()
	if !isDigestPinnedImageReference(*agentImage) {
		return errors.New("--image is required and must use name@sha256: followed by 64 lowercase hexadecimal characters")
	}
	if !isDigestPinnedImageReference(*helperImage) {
		return errors.New("--helper-image is required and must use name@sha256: followed by 64 lowercase hexadecimal characters")
	}
	if strings.TrimSpace(*allowedResource) == "" {
		return errors.New("--allow is required and must identify exactly one existing /workspace file")
	}
	if len(command) == 0 {
		return errors.New("an absolute coding-agent command is required after --")
	}
	if *agentMode != "generic" && *agentMode != "qwen" {
		return errors.New("--agent must be generic or qwen")
	}
	if *format != "text" && *format != "json" {
		return errors.New("--format must be text or json")
	}
	if strings.TrimSpace(*outputDir) != "" && (strings.TrimSpace(*evidenceOut) != "" || strings.TrimSpace(*observatoryOut) != "") {
		return errors.New("--output-dir cannot be combined with --evidence-out or --observatory-out")
	}
	if *timeout < time.Second || *timeout > 30*time.Minute {
		return errors.New("--timeout must be between 1s and 30m")
	}
	if *brokerKind != "none" && *brokerKind != "openai" && *brokerKind != "deepseek" && *brokerKind != "ollama" {
		return errors.New("--model-broker must be none, openai, deepseek, or ollama")
	}
	if *brokerKind == "none" && strings.TrimSpace(*model) != "" {
		return errors.New("--model requires an explicitly enabled model broker")
	}
	if *brokerKind == "deepseek" && strings.TrimSpace(*model) != modelbroker.DeepSeekV4Flash {
		return fmt.Errorf("DeepSeek model must be exactly %s; fallback is disabled", modelbroker.DeepSeekV4Flash)
	}
	if *brokerKind == "ollama" && strings.TrimSpace(*model) != modelbroker.Qwen25Coder15B {
		return fmt.Errorf("Ollama model must be exactly %s; fallback is disabled", modelbroker.Qwen25Coder15B)
	}
	if *brokerKind == "ollama" && *agentMode != "qwen" {
		return errors.New("--model-broker ollama is reserved for the constrained --agent qwen workflow")
	}
	qwenTask := ""
	if *agentMode == "qwen" {
		if *brokerKind != "ollama" || strings.TrimSpace(*model) != modelbroker.Qwen25Coder15B {
			return fmt.Errorf("--agent qwen requires the trusted Ollama broker and exact model %s", modelbroker.Qwen25Coder15B)
		}
		var commandErr error
		qwenTask, commandErr = validateQwenAgentCommand(command)
		if commandErr != nil {
			return commandErr
		}
		if *publishGitHub {
			return errors.New("--agent qwen evidence mode does not authorize GitHub publication")
		}
	} else if strings.TrimSpace(*evidenceOut) != "" || strings.TrimSpace(*observatoryOut) != "" || strings.TrimSpace(*outputDir) != "" || *format != "text" || *open {
		return errors.New("agent evidence output options require --agent qwen")
	}
	progress := stdout
	if *agentMode == "qwen" && *format == "json" {
		progress = stderr
	}
	if *brokerKind != "none" && strings.TrimSpace(*model) == "" {
		return errors.New("--model is required by the trusted model broker")
	}
	if !*publishGitHub && strings.TrimSpace(*githubRepository) != "" {
		return errors.New("--github-repo requires explicit --publish-github opt-in")
	}
	if *publishGitHub && strings.TrimSpace(*githubRepository) == "" {
		return errors.New("--publish-github requires exact --github-repo owner/repo authority")
	}
	writeRules := contracts.AccessRules{Allow: []string{*allowedResource}}
	authorityDuration := *timeout + 3*operationTimeout
	if review != nil && review.input != nil {
		authorityDuration += 5 * time.Minute
	}
	if *policyPath != "" {
		if *publishGitHub {
			return errors.New("local write policy does not authorize GitHub publication")
		}
		operatorPolicy, err := loadWritePolicy(*realWorkspace, *policyPath)
		if err != nil {
			return err
		}
		writeRules, authorityDuration, err = operatorPolicy.Restrict(*allowedResource, authorityDuration)
		if err != nil {
			return err
		}
		fmt.Fprintf(progress, "operator_policy=restricted authority_seconds=%d\n", int(authorityDuration/time.Second))
	}
	githubToken := ""
	if *publishGitHub {
		githubToken = strings.TrimSpace(os.Getenv("MIRAGE_GITHUB_TOKEN"))
		if githubToken == "" {
			return errors.New("MIRAGE_GITHUB_TOKEN is required by trusted host-side publication; ambient Git/gh credentials are never used")
		}
	}

	disposable, err := workspace.Prepare(*realWorkspace)
	if err != nil {
		return err
	}
	cleanupDisposable := true
	defer func() {
		if cleanupDisposable {
			_ = disposable.Cleanup()
		}
	}()

	var broker *modelbroker.Broker
	brokerDirectory := ""
	brokerIdentity := ""
	if *brokerKind != "none" {
		apiKey := ""
		if *brokerKind != "ollama" {
			keyEnvironment := "OPENAI_API_KEY"
			if *brokerKind == "deepseek" {
				keyEnvironment = "DEEPSEEK_API_KEY"
			}
			apiKey = strings.TrimSpace(os.Getenv(keyEnvironment))
			if apiKey == "" {
				return fmt.Errorf("%s is required by the trusted %s broker; the key remains in the Mirage host process", keyEnvironment, *brokerKind)
			}
		}
		brokerConfig := modelbroker.Config{
			APIKey: apiKey,
			Model:  strings.TrimSpace(*model),
			RunID:  "coding-agent-" + disposable.Token()[:16],
		}
		if *brokerKind == "ollama" {
			brokerConfig.MaxRequests = 16
			brokerConfig.MaxConcurrent = 1
			brokerConfig.MaxRequestBytes = 1 << 20
			brokerConfig.MaxResponseBytes = 4 << 20
			brokerConfig.MaxOutputTokens = 2048
			broker, err = modelbroker.NewOllama(brokerConfig)
		} else if *brokerKind == "deepseek" {
			// The live M4.4 acceptance is intentionally tiny. These trusted
			// caps constrain provider spend as well as sandbox abuse.
			brokerConfig.MaxRequests = 6
			brokerConfig.MaxConcurrent = 1
			brokerConfig.MaxRequestBytes = 48 << 10
			brokerConfig.MaxResponseBytes = 4 << 20
			brokerConfig.MaxOutputTokens = 4096
			broker, err = modelbroker.NewDeepSeek(brokerConfig)
		} else {
			broker, err = modelbroker.NewOpenAI(brokerConfig)
		}
		if err != nil {
			return err
		}
		if err := broker.Start(); err != nil {
			return err
		}
		brokerDirectory = broker.Directory()
		brokerIdentity = broker.Identity()
	}
	closeBroker := func() error {
		if broker == nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
		defer cancel()
		return broker.Close(ctx)
	}

	containerName := "mirage-agent-" + disposable.Token()[:16]
	launcher, err := runtimedocker.NewAgent(runtimedocker.AgentConfig{
		AgentImage:          *agentImage,
		HelperImage:         *helperImage,
		ContainerName:       containerName,
		Workspace:           disposable.Path(),
		RealWorkspace:       disposable.RealWorkspace(),
		WorkspaceToken:      disposable.Token(),
		Command:             command,
		WorkspaceQuotaBytes: *quota,
		BrokerDirectory:     brokerDirectory,
		BrokerIdentity:      brokerIdentity,
		BrokerModel:         strings.TrimSpace(*model),
	})
	if err != nil {
		return errors.Join(err, closeBroker())
	}
	issuedAt := time.Now().UTC()
	runID := "coding-agent-" + disposable.Token()[:16]
	if *agentMode == "qwen" {
		if err := preflightQwenEvidence(qwenProductSpec{RunID: runID, RealWorkspace: disposable.RealWorkspace(), EvidenceOut: *evidenceOut, ObservatoryOut: *observatoryOut, OutputDir: *outputDir}); err != nil {
			return errors.Join(err, closeBroker())
		}
	}
	contractVersion := contracts.VersionV1
	publicationPolicy := contracts.GitHubPublicationPolicy{}
	if *publishGitHub {
		contractVersion = contracts.VersionV2
		publicationPolicy = contracts.GitHubPublicationPolicy{RepositoryFullName: *githubRepository, TargetRef: gitrefs.RunTarget(runID), Operation: contracts.GitHubCreateBranch}
	}
	contract, err := contracts.New(contracts.Spec{
		Version:    contractVersion,
		RunID:      runID,
		ActorID:    "coding-agent",
		ExpiresAt:  issuedAt.Add(authorityDuration),
		Filesystem: contracts.FilesystemPolicy{Write: writeRules},
		GitHub:     publicationPolicy,
	})
	if err != nil {
		return errors.Join(err, closeBroker())
	}
	binding, err := disposable.Binding()
	if err != nil {
		return errors.Join(err, closeBroker())
	}
	if review != nil && review.expectedBeforeDigest != "" {
		beforeDigest, digestErr := reviewBaselineDigest(review.resource, binding.DisposableBaseline())
		if digestErr != nil || beforeDigest != review.expectedBeforeDigest {
			return errors.Join(errors.New("source file does not match the expected SHA-256 digest; project workspace unchanged"), digestErr, closeBroker())
		}
	}
	manifest, err := hostileruntime.NewRunManifest(contract, binding, launcher, time.Now)
	if err != nil {
		return errors.Join(err, closeBroker())
	}
	lifecycle, err := newDurableLifecycle(manifest)
	if err != nil {
		return errors.Join(err, closeBroker())
	}
	var githubClient *githubbinding.HTTPClient
	if *publishGitHub {
		githubClient, err = githubbinding.NewHTTPClient(githubToken)
		if err != nil {
			return errors.Join(err, closeBroker())
		}
		if _, err := lifecycle.BindGitRepository(); err != nil {
			return errors.Join(err, closeBroker())
		}
		bindCtx, cancelBind := context.WithTimeout(commandCtx, operationTimeout)
		_, err = lifecycle.BindGitHubRepository(bindCtx, *githubRepository, githubClient)
		cancelBind()
		if err != nil {
			return errors.Join(err, closeBroker())
		}
	}
	// From here on, disposable cleanup is conditional on proven sandbox
	// destruction. If Docker cleanup is uncertain, retain the workspace and
	// broker rather than letting a defer erase evidence or a live mount.
	cleanupDisposable = false

	prepareCtx, cancelPrepare := context.WithTimeout(commandCtx, operationTimeout)
	err = lifecycle.Prepare(prepareCtx)
	cancelPrepare()
	if err != nil {
		return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
	}
	fmt.Fprintf(progress, "runtime=%s workspace=hard-quota-disposable quota_bytes=%d\n", lifecycle.State(), *quota)

	startCtx, cancelStart := context.WithTimeout(commandCtx, operationTimeout)
	err = lifecycle.Start(startCtx)
	cancelStart()
	if err != nil {
		return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
	}
	fmt.Fprintf(progress, "runtime=%s agent=%s network=none broker=%s\n", lifecycle.State(), command[0], *brokerKind)

	waitCtx, cancelWait := context.WithTimeout(commandCtx, *timeout)
	waitErr := launcher.Wait(waitCtx)
	cancelWait()
	waitErr = errors.Join(waitErr, commandCtx.Err())
	if waitErr != nil {
		fmt.Fprintf(progress, "agent completion unavailable: %v; freezing without commit authority\n", waitErr)
	}
	freezeCtx, cancelFreeze := context.WithTimeout(context.Background(), operationTimeout)
	freezeErr := lifecycle.Freeze(freezeCtx)
	cancelFreeze()
	if freezeErr != nil {
		return errors.Join(freezeErr, waitErr, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
	}
	fmt.Fprintf(progress, "runtime=%s process_tree=stopped frozen_tree=exported\n", lifecycle.State())
	waitErr = errors.Join(waitErr, commandCtx.Err())
	var brokerDiagnostic modelbroker.DiagnosticSnapshot
	if broker != nil {
		brokerDiagnostic = broker.Diagnostics()
		fmt.Fprintf(progress, "broker_preflight_connections=%d broker_requests=%d broker_successful_responses=%d\n", brokerDiagnostic.PreflightConnections, brokerDiagnostic.Requests, brokerDiagnostic.SuccessfulResponses)
	}
	var qwenActions []qwenagent.CompletedAction
	if *agentMode == "qwen" && waitErr == nil {
		qwenActions, err = qwenagent.ParseCompletedActions(launcher.Diagnostics().Stdout)
		if err != nil {
			if rejectErr := lifecycle.Reject(); rejectErr != nil {
				err = errors.Join(err, rejectErr)
			}
			return errors.Join(fmt.Errorf("verify constrained Qwen action evidence: %w", err), cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
	}
	if waitErr != nil {
		emitAgentDiagnostic(progress, resolveAgentDiagnostic(launcher.Diagnostics(), brokerDiagnostic))
		if err := lifecycle.Reject(); err != nil {
			return errors.Join(waitErr, err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		cleanupErr := cleanupAgentRuntime(lifecycle, disposable, closeBroker)
		return errors.Join(waitErr, cleanupErr)
	}

	decision, err := lifecycle.Reconcile()
	if err != nil {
		return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
	}
	plan, _ := lifecycle.Reconciliation()
	fmt.Fprintf(progress, "runtime=%s plan=%s mutations=%d violations=%d\n", lifecycle.State(), plan.Hash(), len(plan.Mutations()), len(decision.Violations()))
	for _, violation := range decision.Violations() {
		fmt.Fprintf(progress, "violation operation=%s resource=%s rule=%s\n", violation.Operation, violation.Resource, violation.RuleID)
	}
	if !decision.Allowed {
		if *agentMode == "qwen" {
			if realityErr := verifyRejectedReality(binding); realityErr != nil {
				return errors.Join(realityErr, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
			}
		}
		cleanupErr := cleanupAgentRuntime(lifecycle, disposable, closeBroker)
		if cleanupErr != nil {
			return errors.Join(fmt.Errorf("coding-agent final state rejected with %d policy violation(s)", len(decision.Violations())), cleanupErr)
		}
		if *agentMode == "qwen" {
			summary, evidenceErr := persistQwenProductEvidence(qwenProductSpec{
				RunID: runID, Task: qwenTask, ContractHash: contract.Hash(), ManifestHash: manifest.Identity(),
				StartedAt: issuedAt, CompletedAt: time.Now().UTC(), AgentImage: *agentImage, SandboxIdentity: launcher.Identity(),
				Actions: qwenActions, Plan: plan, Decision: decision, RealWorkspace: disposable.RealWorkspace(), CleanupComplete: true,
				ProcessTreeStopped: true, Reality: "M4_VISIBLE_BASELINE_UNCHANGED",
				EvidenceOut: *evidenceOut, ObservatoryOut: *observatoryOut, OutputDir: *outputDir,
			})
			if evidenceErr != nil {
				return errors.Join(fmt.Errorf("coding-agent final state rejected with %d policy violation(s)", len(decision.Violations())), evidenceErr)
			}
			if err := emitQwenSummary(stdout, summary, *format); err != nil {
				return err
			}
			if *open {
				openObservatory(summary.ObservatoryPath, stderr)
			}
			return fmt.Errorf("coding-agent final state rejected with %d policy violation(s); verified evidence persisted at %s", len(decision.Violations()), summary.ReceiptPath)
		}
		return fmt.Errorf("coding-agent final state rejected with %d policy violation(s)", len(decision.Violations()))
	}
	if *publishGitHub {
		if _, err := lifecycle.DeriveGitEffectPlan(); err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		artifact, err := lifecycle.ConstructGitCommitArtifact()
		if err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		publicationPlan, err := lifecycle.DeriveGitPublicationPlan(commandCtx)
		if err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		engine, err := gitpublication.NewEngine(githubClient, func() (string, error) {
			value := strings.TrimSpace(os.Getenv("MIRAGE_GITHUB_TOKEN"))
			if value == "" || value != githubToken {
				return "", gitpublication.ErrCredential
			}
			return value, nil
		})
		if err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		publishCtx, cancelPublish := context.WithTimeout(commandCtx, operationTimeout)
		record, publishErr := lifecycle.PublishGitHub(publishCtx, engine)
		cancelPublish()
		if record != nil {
			fmt.Fprintf(progress, "runtime=%s repository_id=%d repository=%s target_ref=%s commit_oid=%s transport_acknowledged=%t reconciled=%t publication_record=%s\n", lifecycle.State(), record.RepositoryID(), record.RepositoryFullName(), record.TargetRef(), record.CommitOID(), record.TransportAcknowledged(), record.ResolvedByReconciliation(), record.Identity())
		}
		if publishErr != nil {
			return errors.Join(publishErr, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		if record == nil || artifact.CommitOID() != publicationPlan.CommitOID() || record.CommitOID() != artifact.CommitOID() {
			return errors.Join(errors.New("publication evidence does not bind the exact commit artifact"), cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
	} else {
		if review != nil {
			if review.preview {
				preview, previewErr := buildVerifiedEditPreview(review.resource, binding.DisposableBaseline(), plan)
				if previewErr != nil {
					return errors.Join(previewErr, lifecycle.Reject(), cleanupAgentRuntime(lifecycle, disposable, closeBroker))
				}
				preview.Workspace = disposable.RealWorkspace()
				if err := errors.Join(lifecycle.Reject(), cleanupAgentRuntime(lifecycle, disposable, closeBroker)); err != nil {
					return err
				}
				if *format == "json" {
					return json.NewEncoder(stdout).Encode(preview)
				}
				_, err := io.WriteString(stdout, preview.Diff)
				return err
			}
			if review.expectedAfterDigest != "" {
				changes := plan.Mutations()
				if len(changes) != 1 || changes[0].Resource != review.resource || changes[0].AfterDigest != review.expectedAfterDigest {
					return errors.Join(errors.New("proposed file does not match the expected SHA-256 digest; project workspace unchanged"), lifecycle.Reject(), cleanupAgentRuntime(lifecycle, disposable, closeBroker))
				}
			}
			if review.input != nil {
				approved, reviewErr := confirmVerifiedEdit(review, stderr, binding.DisposableBaseline(), plan)
				if reviewErr != nil || !approved {
					if reviewErr == nil {
						reviewErr = errors.New("verified change declined; project workspace unchanged")
					}
					return errors.Join(reviewErr, lifecycle.Reject(), cleanupAgentRuntime(lifecycle, disposable, closeBroker))
				}
			}
		}
		commitPlan, err := lifecycle.PreCommit()
		if err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		if err := lifecycle.CommitContext(commandCtx); err != nil {
			return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
		}
		// A completed replacement cannot be rolled back by a later evidence
		// or cleanup error. Preserve the outcome in every subsequent error.
		defer func() {
			returnErr = committedRunError(runID, returnErr)
		}()
		fmt.Fprintf(progress, "runtime=%s committed_resource=%s\n", lifecycle.State(), *allowedResource)
		if *agentMode == "qwen" {
			if err := verifyCommittedReality(disposable.RealWorkspace(), plan); err != nil {
				return errors.Join(err, cleanupAgentRuntime(lifecycle, disposable, closeBroker))
			}
			if err := cleanupAgentRuntime(lifecycle, disposable, closeBroker); err != nil {
				return err
			}
			summary, err := persistQwenProductEvidence(qwenProductSpec{
				RunID: runID, Task: qwenTask, ContractHash: contract.Hash(), ManifestHash: manifest.Identity(),
				StartedAt: issuedAt, CompletedAt: time.Now().UTC(), AgentImage: *agentImage, SandboxIdentity: launcher.Identity(),
				Actions: qwenActions, Plan: plan, Decision: decision, Committed: true, CommitPlan: commitPlan.Hash(),
				RealWorkspace: disposable.RealWorkspace(), CleanupComplete: true,
				ProcessTreeStopped: true, Reality: "COMMITTED_RESOURCE_VERIFIED",
				EvidenceOut: *evidenceOut, ObservatoryOut: *observatoryOut, OutputDir: *outputDir,
			})
			if err != nil {
				return err
			}
			if err := emitQwenSummary(stdout, summary, *format); err != nil {
				return err
			}
			if *open {
				openObservatory(summary.ObservatoryPath, stderr)
			}
			return nil
		}
	}
	cleanupErr := cleanupAgentRuntime(lifecycle, disposable, closeBroker)
	return cleanupErr
}

func committedRunError(runID string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("COMMITTED_INCOMPLETE run=%s: real file replacement succeeded; do not retry automatically: %w", runID, err)
}

func resolveAgentDiagnostic(agent diagnostics.Record, broker modelbroker.DiagnosticSnapshot) diagnostics.Record {
	if broker.Failure.Class != "" {
		result := broker.Failure
		result.Stdout = agent.Stdout
		result.Stderr = agent.Stderr
		result.StdoutTruncated = agent.StdoutTruncated
		result.StderrTruncated = agent.StderrTruncated
		result.AgentExitCode = agent.AgentExitCode
		return result
	}
	if agent.AgentExitCode == brokerPreflightExit && broker.PreflightConnections == 0 {
		agent.Class = diagnostics.BrokerConnect
		agent.Stage = "sandbox_broker_preflight"
		agent.Message = "sandbox could not reach the trusted per-run broker socket before agent launch"
		return agent
	}
	if agent.Class == diagnostics.AgentExit && broker.SuccessfulResponses > 0 {
		agent.Class = diagnostics.AgentProtocol
		agent.Stage = "agent_protocol"
		agent.Message = "provider response passed trusted validation but the coding agent rejected the exchange"
	}
	if agent.Class == "" {
		agent.Class = diagnostics.AgentExit
		agent.Stage = "agent_exit"
		agent.Message = "coding agent failed without a more specific diagnostic"
	}
	return agent
}

func emitAgentDiagnostic(writer io.Writer, diagnostic diagnostics.Record) {
	fmt.Fprintf(writer, "diagnostic class=%s stage=%s provider_status=%d agent_exit=%d stdout_truncated=%t stderr_truncated=%t message=%q\n", diagnostic.Class, diagnostic.Stage, diagnostic.ProviderStatus, diagnostic.AgentExitCode, diagnostic.StdoutTruncated, diagnostic.StderrTruncated, diagnostic.Message)
	if diagnostic.Stdout != "" {
		fmt.Fprintf(writer, "diagnostic_stdout=%q\n", diagnostic.Stdout)
	}
	if diagnostic.Stderr != "" {
		fmt.Fprintf(writer, "diagnostic_stderr=%q\n", diagnostic.Stderr)
	}
}

func cleanupAgentRuntime(lifecycle *hostileruntime.Lifecycle, disposable *workspace.Disposable, closeBroker func() error) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	if err := lifecycle.Destroy(cleanupCtx); err != nil {
		return fmt.Errorf("agent sandbox cleanup failed; disposable workspace and broker retained at %s: %w", disposable.Path(), err)
	}
	return errors.Join(disposable.Cleanup(), closeBroker())
}

func cleanupRuntime(lifecycle *hostileruntime.Lifecycle, disposable *workspace.Disposable) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	if err := lifecycle.Destroy(cleanupCtx); err != nil {
		return fmt.Errorf("sandbox cleanup failed; disposable workspace retained at %s: %w", disposable.Path(), err)
	}
	if err := disposable.Cleanup(); err != nil {
		return err
	}
	return nil
}

func newDurableLifecycle(manifest *hostileruntime.RunManifest) (*hostileruntime.Lifecycle, error) {
	if runtime.GOOS != "linux" {
		return hostileruntime.NewBoundLifecycle(manifest)
	}
	store, err := realcommit.DefaultJournalStore()
	if err != nil {
		return nil, fmt.Errorf("prepare durable commit journal: %w", err)
	}
	return hostileruntime.NewBoundLifecycleWithJournal(manifest, store)
}
