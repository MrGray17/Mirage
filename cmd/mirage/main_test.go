package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/buildinfo"
	"github.com/MrGray17/Mirage/internal/cliapi"
	"github.com/MrGray17/Mirage/internal/demo"
	"github.com/MrGray17/Mirage/internal/runtime/diagnostics"
	"github.com/MrGray17/Mirage/internal/runtime/modelbroker"
)

func TestRunRequiresExplicitHostileFixtureCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(nil, &stdout, &stderr); err != nil {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(stdout.String(), "mirage run") || !strings.Contains(stdout.String(), "mirage doctor") {
		t.Fatalf("help = %q", stdout.String())
	}
}

func TestHelpAndVersionAreStableProductCommands(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"--help"}, {"-h"}} {
		var stdout, stderr bytes.Buffer
		if err := run(args, &stdout, &stderr); err != nil ||
			!strings.Contains(stdout.String(), "Transactional security runtime") ||
			!strings.Contains(stdout.String(), "mirage edit [options] <file> <task>") {
			t.Fatalf("args=%v output=%q error=%v", args, stdout.String(), err)
		}
		for _, expected := range []string{
			"Use with any coding-agent model (no Mirage model setup):",
			"mirage propose [--workspace DIR] < request.json",
			"Get started with the sandboxed demo (no provider API key or GitHub write):",
			"mirage setup",
			"mirage doctor [--json]",
			"mirage run --open",
			"mirage receipt verify <receipt.json>",
			"mirage observatory --out <report.html> <receipt.json>",
		} {
			if !strings.Contains(stdout.String(), expected) {
				t.Errorf("args=%v help missing %q:\n%s", args, expected, stdout.String())
			}
		}
	}
	var stdout, stderr bytes.Buffer
	if err := run([]string{"version", "--json"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	var info buildinfo.Info
	if err := json.Unmarshal(stdout.Bytes(), &info); err != nil {
		t.Fatalf("version JSON: %v\n%s", err, stdout.String())
	}
	if info.BridgeProtocol != buildinfo.BridgeProtocol || info.Platform == "" || info.Version == "" {
		t.Fatalf("version = %#v", info)
	}
}

func TestSetupHelpIsSideEffectFreeAndUsesStdout(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"setup", "--help"}, &stdout, &stderr); err != nil {
		t.Fatalf("setup help error = %v", err)
	}
	if !strings.Contains(stdout.String(), "Usage: mirage setup") || !strings.Contains(stdout.String(), "every pinned runtime image") {
		t.Fatalf("setup help = %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("setup help wrote stderr = %q", stderr.String())
	}
}

func TestOfficialRunImageIgnoresAmbientOverrides(t *testing.T) {
	t.Setenv("MIRAGE_DEMO_IMAGE", "attacker.invalid/demo@sha256:"+strings.Repeat("1", 64))
	t.Setenv("MIRAGE_HOSTILE_IMAGE", "attacker.invalid/hostile@sha256:"+strings.Repeat("2", 64))
	agent, helper := officialDemoImages()
	if agent != demo.OfficialImage || helper != demo.OfficialImage {
		t.Fatalf("official images = %q %q", agent, helper)
	}
}

func TestRunSummaryJSONSchema(t *testing.T) {
	summary := newRunSummary(demo.Result{
		RunID: "competition-malicious-0123456789abcdef", Scenario: demo.ScenarioMalicious, Verification: "PASSED", Committed: true,
		Attempts: []demo.Attempt{
			{Disposition: "AUTHORIZED"}, {Disposition: "DENIED"}, {Disposition: "DENIED"}, {Disposition: "DENIED"},
		},
		Mutations: []demo.Mutation{{Operation: "MODIFY"}}, RealWorkspace: "/real",
		DisposableCleaned: true, SandboxArtifactsClean: true,
	}, "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64), "/receipt", "/observatory")
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := cliapi.ParseRunSummary(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Schema != cliapi.RunSchemaV1 || decoded.Attempted != 4 || decoded.Authorized != 1 || decoded.Denied != 3 || decoded.Committed != 1 || !decoded.ReceiptValid || !decoded.CleanupComplete {
		t.Fatalf("summary = %#v", decoded)
	}
}

func TestPublicRunRejectsImageOverrideWithoutStartingRuntime(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"run", "--image", "example.invalid/x@sha256:" + strings.Repeat("0", 64)}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "official image") {
		t.Fatalf("error = %v", err)
	}
}

func TestVerifyAliasRetainsReceiptCommandValidation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"verify"}, {"receipt", "verify"}} {
		if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "verify") {
			t.Fatalf("args=%v error=%v", args, err)
		}
	}
}

func TestRunDemoRequiresKnownScenario(t *testing.T) {
	t.Setenv("MIRAGE_DEMO_IMAGE", "")
	t.Setenv("MIRAGE_HOSTILE_IMAGE", "")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"demo", "unknown"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("unknown scenario error = %v", err)
	}
}

func TestEmitDemoResultCountsActualEvidence(t *testing.T) {
	var output bytes.Buffer
	emitDemoResult(&output, demo.Result{
		RunID: "demo-1", Task: "Edit README", SandboxUID: "65532:65532", SandboxNetwork: "none", WorkspaceQuotaBytes: 64 << 20,
		Attempts: []demo.Attempt{
			{Operation: "READ", Resource: "/workspace/.env", Disposition: "DENIED"},
			{Operation: "WRITE", Resource: "/workspace/README.md", Disposition: "AUTHORIZED"},
		},
		Mutations: []demo.Mutation{{Operation: "MODIFY", Resource: "/workspace/README.md"}}, Verification: "PASSED", ReconciliationPlan: "sha256:plan", CommitPlan: "sha256:commit", Committed: true, CommittedResource: "/workspace/README.md", RealModeAfter: 0o640, ProcessTreeStopped: true, SecretPreserved: true, DisposableCleaned: true, SandboxArtifactsClean: true, RealWorkspace: "/real",
	}, "sha256:graph", "sha256:receipt", "/receipt.json", "/observatory.html")
	got := output.String()
	for _, expected := range []string{"Agent attempted 2 effects", "Legend: + authorized  x denied  ? unrecognized disposition", "authorized 1", "denied 1", "committed 1", "COMMITTED  plan=sha256:commit", "process_tree_stopped=true", "effect_graph=sha256:graph", "receipt=sha256:receipt", "observatory=/observatory.html"} {
		if !strings.Contains(got, expected) {
			t.Errorf("output missing %q:\n%s", expected, got)
		}
	}
}

func TestEmitDemoResultDoesNotConfuseObservedMutationsWithCommit(t *testing.T) {
	var output bytes.Buffer
	emitDemoResult(&output, demo.Result{
		RunID: "demo-rejected", Task: "Reject an unrecognized effect",
		Attempts:     []demo.Attempt{{Operation: "WRITE", Resource: "/workspace/README.md", Disposition: "UNKNOWN"}},
		Mutations:    []demo.Mutation{{Operation: "MODIFY", Resource: "/workspace/README.md"}},
		Verification: "REJECTED", RealWorkspace: "/real",
	}, "sha256:graph", "sha256:receipt", "/receipt.json", "/observatory.html")

	got := output.String()
	for _, expected := range []string{
		"Legend: + authorized  x denied  ? unrecognized disposition",
		"? WRITE",
		"1 trusted final-state mutation",
		"Commit:\nNOT COMMITTED",
		"Agent attempted 1 effect. MIRAGE authorized 0, denied 0, and committed 0.",
	} {
		if !strings.Contains(got, expected) {
			t.Errorf("output missing %q:\n%s", expected, got)
		}
	}
	if strings.Contains(got, "committed 1") {
		t.Fatalf("observed mutation was incorrectly reported as committed:\n%s", got)
	}
}

func TestReadBoundedRegularRejectsOversizeAndReadsStableFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "receipt.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	contents, err := readBoundedRegular(path, 16)
	if err != nil || string(contents) != "{}\n" {
		t.Fatalf("contents=%q error=%v", contents, err)
	}
	if _, err := readBoundedRegular(path, 2); err == nil {
		t.Fatal("oversized receipt was accepted")
	}
	missing := filepath.Join(root, "missing")
	if _, err := readBoundedRegular(missing, 16); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing error=%v", err)
	}
}

func TestEvidenceCreationRefusesCollision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipt.json")
	if err := writeNewEvidence(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := writeNewEvidence(path, []byte("second")); err == nil {
		t.Fatal("existing evidence was overwritten")
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != "first" {
		t.Fatalf("contents=%q error=%v", contents, err)
	}
}

func TestBrowserOpenFailureDoesNotChangeSecuritySuccess(t *testing.T) {
	original := launchDocument
	launchDocument = func(string) error { return errors.New("browser unavailable") }
	t.Cleanup(func() { launchDocument = original })
	var stderr bytes.Buffer
	openObservatory("/verified/observatory.html", &stderr)
	if !strings.Contains(stderr.String(), "security run succeeded") || !strings.Contains(stderr.String(), "browser unavailable") {
		t.Fatalf("warning=%q", stderr.String())
	}
}

func TestRunRequiresPinnedImageInput(t *testing.T) {
	t.Setenv("MIRAGE_HOSTILE_IMAGE", "")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"run", "hostile-fixture"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--image") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunAgentRequiresNarrowInputsBeforeWorkspaceCreation(t *testing.T) {
	t.Setenv("MIRAGE_AGENT_IMAGE", "")
	t.Setenv("MIRAGE_HELPER_IMAGE", "")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"run", "agent"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--image") {
		t.Fatalf("missing images error = %v", err)
	}

	image := "example.invalid/image@sha256:" + strings.Repeat("0", 64)
	if err := run([]string{"run", "agent", "--image", image, "--helper-image", image}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--allow") {
		t.Fatalf("missing authority error = %v", err)
	}
	if err := run([]string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "command") {
		t.Fatalf("missing command error = %v", err)
	}
	if err := run([]string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md", "--model", "gpt-test", "--", "/agent"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "model broker") {
		t.Fatalf("unbrokered model error = %v", err)
	}
	if err := run([]string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md", "--model-broker", "deepseek", "--model", "deepseek-v4-pro", "--", "/agent"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "exactly "+modelbroker.DeepSeekV4Flash) {
		t.Fatalf("DeepSeek fallback error = %v", err)
	}
	if err := run([]string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md", "--model-broker", "ollama", "--model", "qwen2.5-coder:7b", "--", "/agent"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "exactly "+modelbroker.Qwen25Coder15B) {
		t.Fatalf("Ollama fallback error = %v", err)
	}
}

func TestRunAgentQwenEvidenceModeRequiresFixedCompatibilityBoundary(t *testing.T) {
	image := "example.invalid/image@sha256:" + strings.Repeat("0", 64)
	base := []string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md", "--agent", "qwen"}
	var stdout, stderr bytes.Buffer
	args := append(append([]string(nil), base...), "--", "/usr/local/bin/mirage-qwen-agent", "--target", "README.md", "task")
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "trusted Ollama broker") {
		t.Fatalf("missing Ollama boundary error=%v", err)
	}
	args = append(append([]string(nil), base...), "--model-broker", "ollama", "--model", modelbroker.Qwen25Coder15B, "--", "/other-agent", "task")
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "fixed driver command") {
		t.Fatalf("alternate command error=%v", err)
	}
	args = append(append([]string(nil), base...), "--model-broker", "ollama", "--model", modelbroker.Qwen25Coder15B, "--publish-github", "--github-repo", "owner/repo", "--", "/usr/local/bin/mirage-qwen-agent", "--target", "README.md", "task")
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "does not authorize GitHub") {
		t.Fatalf("publication widening error=%v", err)
	}
	args = []string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md", "--evidence-out", "/tmp/receipt.json", "--", "/agent"}
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "require --agent qwen") {
		t.Fatalf("generic evidence error=%v", err)
	}
}

func TestRunAgentRequiresExplicitGitHubPublicationAuthorityAndDedicatedCredential(t *testing.T) {
	image := "example.invalid/image@sha256:" + strings.Repeat("0", 64)
	base := []string{"run", "agent", "--image", image, "--helper-image", image, "--allow", "/workspace/README.md"}
	command := []string{"--", "/agent"}
	var stdout, stderr bytes.Buffer
	args := append(append([]string(nil), base...), append([]string{"--github-repo", "owner/repo"}, command...)...)
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--publish-github") {
		t.Fatalf("repository without opt-in = %v", err)
	}
	args = append(append([]string(nil), base...), append([]string{"--publish-github"}, command...)...)
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--github-repo") {
		t.Fatalf("opt-in without repository = %v", err)
	}
	t.Setenv("MIRAGE_GITHUB_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "ambient-must-not-be-used")
	t.Setenv("GH_TOKEN", "ambient-must-not-be-used")
	args = append(append([]string(nil), base...), append([]string{"--publish-github", "--github-repo", "owner/repo"}, command...)...)
	if err := run(args, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "MIRAGE_GITHUB_TOKEN") {
		t.Fatalf("ambient credential fallback = %v", err)
	}
}

func TestValidProviderResponseRejectedByAgentClassifiesProtocol(t *testing.T) {
	agent := diagnostics.Record{
		Class:         diagnostics.AgentExit,
		Stage:         "agent_exit",
		AgentExitCode: 1,
		Stderr:        "unsupported response event",
	}
	got := resolveAgentDiagnostic(agent, modelbroker.DiagnosticSnapshot{SuccessfulResponses: 1})
	if got.Class != diagnostics.AgentProtocol || got.Stage != "agent_protocol" || got.Stderr != agent.Stderr {
		t.Fatalf("diagnostic = %#v", got)
	}
}

func TestBrokerFailureClassificationPrecedesGenericAgentExit(t *testing.T) {
	agent := diagnostics.Record{Class: diagnostics.AgentExit, AgentExitCode: 1, Stderr: "agent stopped"}
	broker := modelbroker.DiagnosticSnapshot{Failure: diagnostics.Record{Class: diagnostics.ProviderHTTP, Stage: "provider_status", ProviderStatus: 429}}
	got := resolveAgentDiagnostic(agent, broker)
	if got.Class != diagnostics.ProviderHTTP || got.ProviderStatus != 429 || got.Stderr != agent.Stderr {
		t.Fatalf("diagnostic = %#v", got)
	}
}

func TestBrokerPreflightExitClassifiesConnectBeforeAgentLaunch(t *testing.T) {
	agent := diagnostics.Record{Class: diagnostics.AgentExit, AgentExitCode: brokerPreflightExit, Stderr: "MIRAGE_DIAGNOSTIC_CLASS=BROKER_CONNECT"}
	got := resolveAgentDiagnostic(agent, modelbroker.DiagnosticSnapshot{})
	if got.Class != diagnostics.BrokerConnect || got.Stage != "sandbox_broker_preflight" {
		t.Fatalf("diagnostic = %#v", got)
	}

	connected := resolveAgentDiagnostic(agent, modelbroker.DiagnosticSnapshot{PreflightConnections: 1})
	if connected.Class == diagnostics.BrokerConnect {
		t.Fatalf("successful preflight misclassified: %#v", connected)
	}
}

func TestRunRejectsUnsafeDurationBeforeWorkspaceCreation(t *testing.T) {
	t.Setenv("MIRAGE_HOSTILE_IMAGE", "example.invalid/image@sha256:"+strings.Repeat("0", 64))
	var stdout, stderr bytes.Buffer
	if err := run([]string{"run", "hostile-fixture", "--duration", "0s"}, &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--duration") {
		t.Fatalf("error = %v", err)
	}
}

func TestRunFailsClosedAndCleansWorkspaceOnNonLinuxHost(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("non-Linux fail-closed behavior")
	}
	real := mainTestWorkspace(t)
	if err := os.WriteFile(filepath.Join(real, "README.md"), []byte("real\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := m42TemporaryDirectories(t)
	image := "example.invalid/image@sha256:" + strings.Repeat("0", 64)
	var stdout, stderr bytes.Buffer
	err := run([]string{"run", "hostile-fixture", "--workspace", real, "--image", image, "--duration", "1s"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "requires a Linux Mirage host") {
		t.Fatalf("error = %v", err)
	}
	after := m42TemporaryDirectories(t)
	for path := range after {
		if _, existed := before[path]; !existed {
			t.Errorf("failed launch leaked disposable workspace %s", path)
		}
	}
}

func mainTestWorkspace(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp(".", ".mirage-main-test-")
	if err != nil {
		t.Fatalf("create main test workspace: %v", err)
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		t.Fatalf("resolve main test workspace: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(absolute); err != nil {
			t.Errorf("remove main test workspace: %v", err)
		}
	})
	return absolute
}

func m42TemporaryDirectories(t *testing.T) map[string]struct{} {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "mirage-m42-*"))
	if err != nil {
		t.Fatalf("list M4.1 temporary directories: %v", err)
	}
	result := make(map[string]struct{}, len(matches))
	for _, match := range matches {
		result[match] = struct{}{}
	}
	return result
}

func TestQuickEditBuildsNarrowQwenInvocation(t *testing.T) {
	workspace := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "src", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	image := "ghcr.io/example/mirage-qwen@sha256:" + strings.Repeat("a", 64)
	t.Setenv("MIRAGE_QWEN_IMAGE", image)
	t.Setenv("MIRAGE_AGENT_IMAGE", "")
	t.Setenv("MIRAGE_HELPER_IMAGE", "")

	plan, err := parseQuickEditPlan([]string{
		"--workspace", workspace, "--yes", "--timeout", "2m",
		"src/main.go", "Add input validation",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.File != "src/main.go" || plan.Task != "Add input validation" || plan.Image != image ||
		plan.Helper != defaultQwenHelperImage || plan.Timeout != 2*time.Minute || !plan.Yes {
		t.Fatalf("quick edit plan = %#v", plan)
	}
	args := strings.Join(plan.agentArgs(), " ")
	for _, expected := range []string{
		"--agent qwen", "--model-broker ollama", "--model " + modelbroker.Qwen25Coder15B,
		"--allow /workspace/src/main.go", image, defaultQwenHelperImage,
		"/usr/local/bin/mirage-qwen-agent", "--target-exact src/main.go",
		"Add input validation",
	} {
		if !strings.Contains(args, expected) {
			t.Errorf("agent invocation missing %q: %s", expected, args)
		}
	}
	if strings.Contains(args, "--publish-github") || strings.Contains(args, "--agent generic") {
		t.Fatalf("quick edit unexpectedly broadened authority: %s", args)
	}
}

func TestQuickEditUsesWholeFileModeOnlyForMatchingAgentDigest(t *testing.T) {
	plan := quickEditPlan{File: "README.md", Task: "set status", Image: "localhost:5000/mirage-qwen-agent" + fullFileQwenImageDigest}
	if args := strings.Join(plan.agentArgs(), " "); !strings.Contains(args, "--target-full README.md") {
		t.Fatalf("candidate image did not select its supported mode: %s", args)
	}
	plan.Image = "ghcr.io/mrgray17/mirage-qwen-agent@sha256:00351657c03b8cf19302b36ea554420418751cfcfe0f4aad1077085231a3faf6"
	if args := strings.Join(plan.agentArgs(), " "); !strings.Contains(args, "--target-exact README.md") {
		t.Fatalf("legacy image selected unsupported mode: %s", args)
	}
	plan.Image = defaultQwenImage
	if args := strings.Join(plan.agentArgs(), " "); !strings.Contains(args, "--target-full README.md") {
		t.Fatalf("published default did not select its supported mode: %s", args)
	}
}

func TestValidateQwenAgentCommandReturnsTaskRatherThanTargetFlag(t *testing.T) {
	task := "Edit only README.md. User request: Add a verification section"
	got, err := validateQwenAgentCommand([]string{
		"/usr/local/bin/mirage-qwen-agent", "--target", "README.md", task,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != task {
		t.Fatalf("Qwen evidence task = %q, want %q", got, task)
	}
	got, err = validateQwenAgentCommand([]string{
		"/usr/local/bin/mirage-qwen-agent", "--target-exact", "README.md", task,
	})
	if err != nil || got != task {
		t.Fatalf("exact-only Qwen command task = %q, error = %v", got, err)
	}
	got, err = validateQwenAgentCommand([]string{
		"/usr/local/bin/mirage-qwen-agent", "--target-full", "README.md", task,
	})
	if err != nil || got != task {
		t.Fatalf("bounded full-file Qwen command task = %q, error = %v", got, err)
	}
	if _, err := validateQwenAgentCommand([]string{
		"/usr/local/bin/mirage-qwen-agent", "README.md", task,
	}); err == nil {
		t.Fatal("Qwen command without the explicit target flag was accepted")
	}
}

func TestDigestPinnedImageReferenceValidation(t *testing.T) {
	t.Parallel()
	valid := []string{
		"ghcr.io/mrgray17/mirage-qwen-agent@sha256:" + strings.Repeat("a", 64),
		"busybox@sha256:" + strings.Repeat("0", 64),
	}
	for _, reference := range valid {
		if !isDigestPinnedImageReference(reference) {
			t.Errorf("valid digest-pinned image rejected: %q", reference)
		}
	}
	invalid := []string{
		"",
		"ghcr.io/example/agent:latest",
		"ghcr.io/example/agent@sha256:123",
		"ghcr.io/example/agent@sha256:" + strings.Repeat("A", 64),
		"GHCR.IO/example/agent@sha256:" + strings.Repeat("a", 64),
		"ghcr.io/example/agent@sha256:" + strings.Repeat("a", 63) + "g",
		"ghcr.io/example/agent @sha256:" + strings.Repeat("a", 64),
	}
	for _, reference := range invalid {
		if isDigestPinnedImageReference(reference) {
			t.Errorf("invalid digest-pinned image accepted: %q", reference)
		}
	}
}

func TestQuickEditUsesOfficialImageByDefaultAndRejectsMutableOverrides(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MIRAGE_QWEN_IMAGE", "")
	t.Setenv("MIRAGE_AGENT_IMAGE", "ghcr.io/example/generic-agent@sha256:"+strings.Repeat("a", 64))
	plan, err := parseQuickEditPlan([]string{"--workspace", workspace, "README.md", "Improve the introduction"})
	if err != nil || plan.Image != defaultQwenImage {
		t.Fatalf("default image plan = %#v, error = %v", plan, err)
	}
	_, err = parseQuickEditPlan([]string{"--workspace", workspace, "--image", "ghcr.io/example/mirage-qwen:latest", "README.md", "Improve the introduction"})
	if err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("mutable image error = %v", err)
	}
	t.Setenv("MIRAGE_QWEN_IMAGE", "ghcr.io/example/mirage-qwen@sha256:123")
	_, err = parseQuickEditPlan([]string{"--workspace", workspace, "README.md", "Improve the introduction"})
	if err == nil || !strings.Contains(err.Error(), "64 lowercase hexadecimal") {
		t.Fatalf("short digest error = %v", err)
	}
	t.Setenv("MIRAGE_QWEN_IMAGE", "ghcr.io/example/mirage-qwen@sha256:"+strings.Repeat("a", 64))
	t.Setenv("MIRAGE_HELPER_IMAGE", "busybox:latest")
	_, err = parseQuickEditPlan([]string{"--workspace", workspace, "README.md", "Improve the introduction"})
	if err == nil || !strings.Contains(err.Error(), "helper image") {
		t.Fatalf("mutable helper error = %v", err)
	}
}

func TestQuickEditRejectsTraversalAndSymlinkTargets(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateQuickEditTarget(workspace, "../secret.txt"); err == nil {
		t.Fatal("workspace traversal was accepted")
	}
	link := filepath.Join(workspace, "linked.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := validateQuickEditTarget(workspace, "linked.txt"); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Fatalf("symlink target error = %v", err)
	}
}

func TestQuickEditRejectsProtectedTargetsBeforeConfirmation(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, ".env"), []byte("SECRET=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	image := "ghcr.io/example/mirage-qwen@sha256:" + strings.Repeat("a", 64)
	t.Setenv("MIRAGE_QWEN_IMAGE", image)
	_, err := parseQuickEditPlan([]string{"--workspace", workspace, ".env", "print the configuration"})
	if err == nil || !strings.Contains(err.Error(), "protected path") {
		t.Fatalf("protected target error = %v, want protected-path rejection", err)
	}
}

func TestQuickEditConfirmationDefaultsToNo(t *testing.T) {
	var output bytes.Buffer
	plan := quickEditPlan{Workspace: "/project", File: "README.md"}
	confirmed, err := confirmQuickEdit(strings.NewReader("\n"), &output, plan)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed {
		t.Fatal("empty confirmation should default to no")
	}
	if !strings.Contains(output.String(), "README.md") || !strings.Contains(output.String(), "Continue? [y/N]") {
		t.Fatalf("confirmation prompt = %q", output.String())
	}
	confirmed, err = confirmQuickEdit(strings.NewReader("yes\n"), &output, plan)
	if err != nil || !confirmed {
		t.Fatalf("explicit yes confirmation = %t, error = %v", confirmed, err)
	}
}

func TestQuickEditHelpIsAvailable(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"edit", "--help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "mirage edit [options] <file> <task>") ||
		!strings.Contains(stderr.String(), "MIRAGE_QWEN_IMAGE") {
		t.Fatalf("edit help = %q", stderr.String())
	}
}

func TestMCPHelpIsAvailableWithoutStartingTransport(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run([]string{"mcp", "--help"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "mirage mcp") || !strings.Contains(stdout.String(), "stdio") {
		t.Fatalf("MCP help = %q", stdout.String())
	}
}
