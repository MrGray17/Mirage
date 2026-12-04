package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/MrGray17/Mirage/internal/approval"
	"github.com/MrGray17/Mirage/internal/attestation"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

type taskPublicationPlan struct {
	Schema            string       `json:"schema"`
	CapturedAt        int64        `json:"captured_at"`
	ExpiresAt         int64        `json:"expires_at"`
	PolicyHash        string       `json:"policy_hash"`
	WorkspaceIdentity string       `json:"workspace_identity"`
	GitIdentity       string       `json:"git_directory_identity"`
	Repository        string       `json:"repository_binding"`
	Batch             batchPreview `json:"batch"`
	BaseRef           string       `json:"base_ref"`
	BaseCommit        string       `json:"base_commit"`
	Tree              string       `json:"tree_oid"`
	Commit            string       `json:"commit_oid"`
	TargetRef         string       `json:"target_ref"`
	Hash              string       `json:"publication_hash"`
}

type preparedPublication struct {
	plan       taskPublicationPlan
	batch      hostileruntime.BatchPlan
	repository *gitbinding.Binding
	artifact   *gitcommit.TaskArtifact
}

func taskPublicationHash(plan taskPublicationPlan) (string, error) {
	plan.Hash = ""
	data, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.local-task-publication/v1\x00"), data...))), nil
}

func prepareTaskPublication(ctx context.Context, root, policyPath string, request batchRequest, captured time.Time) (preparedPublication, error) {
	var out preparedPublication
	policy, err := loadWritePolicy(root, policyPath)
	if err != nil {
		return out, err
	}
	resources := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		if !validBatchPath(change.File) {
			return out, errors.New("invalid task path")
		}
		resources = append(resources, "/workspace/"+change.File)
	}
	_, duration, err := policy.RestrictTask(resources, 30*time.Minute)
	if err != nil {
		return out, err
	}
	now := time.Now()
	expires := captured.Add(duration)
	if captured.Unix() < 1 || now.Before(captured) || !now.Before(expires) {
		return out, errors.New("task capture has expired or is in the future")
	}
	preview, err := buildBatchPreview(ctx, root, request, &out.batch)
	if err != nil {
		return out, err
	}
	repository, err := gitbinding.Capture(out.batch.Workspace, out.batch.PlanHash, captured)
	if err != nil {
		return out, err
	}
	gitInfo, err := os.Lstat(repository.GitDir())
	if err != nil {
		return out, err
	}
	gitID, err := hostileruntime.BatchWorkspaceIdentity(repository.GitDir(), gitInfo)
	if err != nil {
		return out, err
	}
	edits := make([]gitcommit.BatchTreeEdit, 0, len(out.batch.Effects))
	for _, effect := range out.batch.Effects {
		before := ""
		if effect.Before != nil {
			before = batchTextDigest(*effect.Before)
		}
		edits = append(edits, gitcommit.BatchTreeEdit{Operation: effect.Operation, File: effect.File, Mode: effect.Mode, BeforeSHA256: before, Content: effect.After})
	}
	artifact, err := gitcommit.ConstructTaskArtifact(repository, out.batch.PlanHash, edits, captured)
	if err != nil {
		return out, err
	}
	out.repository, out.artifact = repository, artifact
	out.plan = taskPublicationPlan{
		Schema: "mirage.local-task-publication/v1", CapturedAt: captured.Unix(), ExpiresAt: expires.Unix(),
		PolicyHash: policy.Identity(), WorkspaceIdentity: out.batch.WorkspaceIdentity, GitIdentity: gitID,
		Repository: repository.Identity(), Batch: preview, BaseRef: repository.HeadRef(), BaseCommit: repository.HeadCommit(),
		Tree: artifact.TreeOID(), Commit: artifact.CommitOID(),
	}
	preHash, err := taskPublicationHash(out.plan)
	if err != nil {
		return preparedPublication{}, err
	}
	out.plan.TargetRef = gitcommit.TaskTargetRef(preHash)
	out.plan.Hash, err = taskPublicationHash(out.plan)
	if err != nil {
		return preparedPublication{}, err
	}
	if err := out.fresh(ctx); err != nil {
		return preparedPublication{}, err
	}
	return out, nil
}

func (p preparedPublication) fresh(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if time.Now().Unix() >= p.plan.ExpiresAt {
		return errors.New("task publication plan expired")
	}
	root, snapshot, err := workspace.SnapshotForProposal(p.batch.Workspace)
	if err != nil {
		return err
	}
	if root != p.batch.Workspace || snapshot.Identity() != p.batch.Baseline {
		return errors.New("task workspace baseline changed")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	id, err := hostileruntime.BatchWorkspaceIdentity(root, info)
	if err != nil || id != p.plan.WorkspaceIdentity {
		return errors.New("task workspace identity changed")
	}
	return p.repository.Revalidate(p.batch.PlanHash)
}

func parseTaskPublication(data []byte) (taskPublicationPlan, error) {
	var plan taskPublicationPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return plan, err
	}
	canonical, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(bytes.TrimSpace(data), canonical) {
		return plan, errors.New("publication plan must be canonical JSON")
	}
	hash, err := taskPublicationHash(plan)
	if err != nil || plan.Schema != "mirage.local-task-publication/v1" || hash != plan.Hash {
		return plan, errors.New("invalid publication identity")
	}
	unsigned := plan
	unsigned.TargetRef = ""
	preHash, err := taskPublicationHash(unsigned)
	if err != nil || plan.TargetRef != gitcommit.TaskTargetRef(preHash) || plan.Batch.ApplyAvailable {
		return plan, errors.New("invalid publication destination")
	}
	return plan, nil
}

// Write create-only journal events in the already acquired private ledger.
// A failed or torn event is retained. No record is ever overwritten.
func writeTaskEvent(ledger, name string, data []byte) error {
	info, err := os.Lstat(ledger)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("task ledger must be a private directory")
	}
	root, err := os.OpenRoot(ledger)
	if err != nil {
		return err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("task ledger changed")
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, writeErr := file.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
		return err
	}
	current, err := os.Lstat(ledger)
	if err != nil || !os.SameFile(info, current) {
		return errors.New("task ledger changed during event")
	}
	return nil
}

func runTaskPublication(args []string, stdout, stderr io.Writer) error {
	const usage = "usage: mirage task-publication prepare|begin|status|abort|review|authorize|publish|inspect|history|revert-request [options]"
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(stdout, usage)
		return err
	}
	if runtime.GOOS != "linux" {
		return errors.New("experimental local task publication requires Linux")
	}
	mode := args[0]
	if mode == "begin" || mode == "status" || mode == "abort" {
		return runTaskLifecycle(mode, args[1:], stdout, stderr)
	}
	if mode == "review" {
		return runTaskReview(args[1:], stdout, stderr)
	}
	if mode == "history" {
		return runTaskHistory(args[1:], stdout, stderr)
	}
	if mode == "revert-request" {
		return runTaskRevertRequest(args[1:], stdout, stderr)
	}
	if mode != "prepare" && mode != "authorize" && mode != "publish" && mode != "inspect" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("task-publication "+mode, flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "explicit trusted local Git workspace")
	policy := flags.String("policy", "", "trusted external exact-path policy")
	requestPath := flags.String("request", "", "batch request JSON")
	planPath := flags.String("plan", "", "saved canonical publication plan")
	keyPath := flags.String("key", "", "signer private key or executor pinned public key")
	approvalPath := flags.String("approval", "", "new signed token (authorize) or input token (publish)")
	ledgerPath := flags.String("ledger", "", "private executor replay and event directory")
	image := flags.String("validation-image", "", "trusted digest-pinned validation image")
	helper := flags.String("validation-helper", "", "trusted digest-pinned helper image")
	timeout := flags.Duration("validation-timeout", time.Minute, "trusted validation deadline")
	var command []string
	flags.Func("validation-arg", "one trusted argv element; repeat in order", func(value string) error {
		if len(command) >= 128 {
			return errors.New("too many validation arguments")
		}
		command = append(command, value)
		return nil
	})
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *root == "" {
		return errors.New(usage)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	fixed, err := resolveMCPWorkspace(*root)
	if err != nil {
		return err
	}
	var saved taskPublicationPlan
	var savedBytes []byte
	captured := time.Now().UTC().Truncate(time.Second)
	if mode != "prepare" {
		name, err := protectedBatchPath(fixed, *planPath, false)
		if err != nil {
			return err
		}
		savedBytes, err = readBoundedRegular(name, mcpCommandOutputLimit)
		if err != nil {
			return err
		}
		saved, err = parseTaskPublication(savedBytes)
		if err != nil || saved.Batch.Workspace != fixed {
			return errors.New("invalid plan or workspace mismatch")
		}
		captured = time.Unix(saved.CapturedAt, 0).UTC()
	}
	if mode == "inspect" {
		ledger, err := protectedBatchPath(fixed, *ledgerPath, false)
		if err != nil {
			return err
		}
		return inspectTaskPublication(ctx, fixed, ledger, saved, savedBytes, stdout)
	}
	if *policy == "" || *requestPath == "" {
		return errors.New("explicit external policy and request required")
	}
	raw, err := readBoundedRegular(*requestPath, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	request, err := readBatchRequest(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	prepared, err := prepareTaskPublication(ctx, fixed, *policy, request, captured)
	if err != nil {
		return err
	}
	canonical, err := json.Marshal(prepared.plan)
	if err != nil {
		return err
	}
	if mode == "prepare" {
		return json.NewEncoder(stdout).Encode(prepared.plan)
	}
	if !bytes.Equal(bytes.TrimSpace(savedBytes), canonical) {
		return errors.New("saved task differs from current trusted reconstruction")
	}
	if *keyPath == "" || *approvalPath == "" {
		return errors.New("explicit key and approval path required")
	}
	recipe := hostileruntime.BatchValidationRecipe{
		Image: *image, HelperImage: *helper, Command: command, Timeout: *timeout,
		PolicyHash: saved.PolicyHash, ExpectedTree: saved.Tree,
	}
	if err := hostileruntime.ValidateGitRecipe(recipe); err != nil {
		return err
	}
	key, err := protectedBatchPath(fixed, *keyPath, false)
	if err != nil {
		return err
	}
	if mode == "authorize" {
		if err := requireBatchConsole(); err != nil {
			return err
		}
		out, err := protectedBatchPath(fixed, *approvalPath, true)
		if err != nil {
			return err
		}
		validationCtx, stopValidation := context.WithDeadline(ctx, time.Unix(saved.ExpiresAt, 0))
		report, err := hostileruntime.ValidateBatchCopy(validationCtx, prepared.batch, recipe)
		stopValidation()
		if err != nil {
			return fmt.Errorf("required candidate validation failed: %w", err)
		}
		boundHash, err := taskValidatedHash(saved, report, recipe)
		if err != nil {
			return err
		}
		var review strings.Builder
		fmt.Fprintf(&review, "EXPERIMENTAL VALIDATED LOCAL BRANCH\nWorkspace: %q\nPolicy: %s\nBase: %q %s\nCommit: %s\nTree: %s\nTarget: %s\nPublication: %s\n", fixed, saved.PolicyHash, saved.BaseRef, saved.BaseCommit, saved.Commit, saved.Tree, saved.TargetRef, saved.Hash)
		fmt.Fprintf(&review, "Validation: %s\nRecipe: %s\nImage: %q\nHelper: %q\nCommand: %q\nTimeout: %s\n", report.ReportHash, report.RecipeHash, recipe.Image, recipe.HelperImage, recipe.Command, recipe.Timeout)
		for _, effect := range saved.Batch.Effects {
			review.WriteString(effect.Diff)
		}
		review.WriteString("Type authorize and press Enter to sign only this local branch creation: ")
		if err := writeBatchReview(stderr, review.String()); err != nil {
			return err
		}
		if err := confirmBatch(os.Stdin, "authorize"); err != nil {
			return err
		}
		rechecked, err := prepareTaskPublication(ctx, fixed, *policy, request, captured)
		if err != nil || rechecked.plan.Hash != saved.Hash {
			return errors.New("task changed during approval")
		}
		keyBytes, err := readBatchPrivateKey(key)
		if err != nil {
			return err
		}
		defer clear(keyBytes)
		private, err := attestation.ParsePrivateKey(keyBytes)
		if err != nil {
			return err
		}
		defer clear(private)
		now := time.Now()
		ttl := min(approval.MaxTTL, time.Unix(saved.ExpiresAt, 0).Sub(now))
		token, err := approval.Sign(boundHash, private, now, ttl)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(taskValidationApproval{Report: report, Token: token})
		if err != nil {
			return err
		}
		return writeNewEvidence(out, encoded)
	}
	ledger, err := protectedBatchPath(fixed, *ledgerPath, false)
	if err != nil {
		return err
	}
	keyBytes, err := readBoundedRegular(key, attestation.MaxKeyBytes)
	if err != nil {
		return err
	}
	public, err := attestation.ParsePublicKey(keyBytes)
	if err != nil {
		return err
	}
	envelope, err := readBoundedRegular(*approvalPath, maxTaskValidationApprovalBytes)
	if err != nil {
		return err
	}
	validated, boundHash, err := parseTaskValidationApproval(envelope, saved, recipe)
	if err != nil {
		return err
	}
	token := validated.Token
	verified, err := approval.Verify(token, public, boundHash, time.Now())
	if err != nil {
		return err
	}
	deadline := minTaskDeadline(time.Unix(verified.ExpiresAt, 0), time.Unix(saved.ExpiresAt, 0))
	bounded, stop := context.WithDeadline(ctx, deadline)
	defer stop()
	unlock, err := lockTaskLedger(ledger)
	if err != nil {
		return err
	}
	defer unlock()
	if err := requirePreparedTask(ledger, saved); err != nil {
		return err
	}
	intentName := "task-" + saved.Hash[7:] + ".intent.json"
	publishErr := gitcommit.PublishLocalTask(bounded, prepared.repository, prepared.batch.PlanHash, prepared.artifact, saved.TargetRef, func() error {
		if err := prepared.fresh(bounded); err != nil {
			return err
		}
		if _, err := approval.Consume(bounded, token, public, boundHash, ledger, time.Now()); err != nil {
			return err
		}
		if err := writeTaskEvent(ledger, intentName, canonical); err != nil {
			return err
		}
		return writeTaskEvent(ledger, "task-"+saved.Hash[7:]+".validation.json", envelope)
	}, func() error {
		latest, err := loadWritePolicy(fixed, *policy)
		if err != nil || latest.Identity() != saved.PolicyHash {
			return errors.New("trusted policy changed")
		}
		if _, err := approval.Verify(token, public, boundHash, time.Now()); err != nil {
			return err
		}
		return prepared.fresh(bounded)
	})
	if publishErr != nil {
		return fmt.Errorf("publication did not return success; inspect any retained intent; never automatically retry: %w", publishErr)
	}
	if err := writeTaskEvent(ledger, "task-"+saved.Hash[7:]+".observed", []byte(saved.Commit+"\n")); err != nil {
		return errors.Join(gitcommit.ErrTaskPublicationUncertain, err)
	}
	return json.NewEncoder(stdout).Encode(map[string]string{"outcome": "PUBLISHED_OBSERVED", "target_ref": saved.TargetRef, "commit_oid": saved.Commit, "publication_hash": saved.Hash})
}

func minTaskDeadline(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func inspectTaskPublication(ctx context.Context, root, ledger string, plan taskPublicationPlan, canonical []byte, stdout io.Writer) error {
	for _, item := range []struct {
		path string
		id   string
	}{{root, plan.WorkspaceIdentity}, {filepath.Join(root, ".git"), plan.GitIdentity}} {
		info, err := os.Lstat(item.path)
		if err != nil {
			return err
		}
		id, err := hostileruntime.BatchWorkspaceIdentity(item.path, info)
		if err != nil || id != item.id {
			return errors.New("repository physical identity differs from intent")
		}
	}
	intent, err := readBoundedRegular(filepath.Join(ledger, "task-"+plan.Hash[7:]+".intent.json"), mcpCommandOutputLimit)
	if err != nil || !bytes.Equal(bytes.TrimSpace(intent), bytes.TrimSpace(canonical)) {
		return errors.New("durable task intent missing or differs")
	}
	observation, err := gitcommit.InspectLocalTaskRef(ctx, root, plan.TargetRef, plan.Commit)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]string{"observation": string(observation), "target_ref": plan.TargetRef, "expected_commit": plan.Commit, "publication_hash": plan.Hash})
}
