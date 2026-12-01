package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MrGray17/Mirage/internal/approval"
	"github.com/MrGray17/Mirage/internal/attestation"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

// protectedBatchPath checks that an operator-owned file or ledger is outside
// the project. The deployment must separately protect all path ancestors.
func protectedBatchPath(workspace, name string, newFile bool) (string, error) {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	if newFile {
		parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
		if err != nil {
			return "", err
		}
		absolute = filepath.Join(parent, filepath.Base(absolute))
	} else {
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil || absolute != resolved {
			return "", errors.New("trusted authorization paths must be canonical and non-symlinked")
		}
	}
	relative, err := filepath.Rel(workspace, absolute)
	if err != nil || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
		return "", errors.New("authorization data must be outside the project workspace")
	}
	return absolute, nil
}

func runAuthorizeBatch(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("authorize-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "trusted project directory")
	request := flags.String("request", "", "batch request JSON")
	key := flags.String("key", "", "separate trusted Ed25519 private key")
	out := flags.String("out", "", "new authorization file outside the project")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" || *request == "" || *key == "" || *out == "" {
		return errors.New("usage: mirage authorize-batch --workspace DIR --request FILE --key PRIVATE.pem --out APPROVAL.json")
	}
	if runtime.GOOS != "linux" {
		return errors.New("batch authorization requires the Linux backend")
	}
	if err := requireBatchConsole(); err != nil {
		return err
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	keyPath, err := protectedBatchPath(fixed, *key, false)
	if err != nil {
		return err
	}
	outPath, err := protectedBatchPath(fixed, *out, true)
	if err != nil {
		return err
	}
	input, err := readBoundedRegular(*request, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	keyBytes, err := readBoundedRegular(keyPath, attestation.MaxKeyBytes)
	if err != nil {
		return err
	}
	defer clear(keyBytes)
	private, err := attestation.ParsePrivateKey(keyBytes)
	if err != nil {
		return err
	}
	defer clear(private)
	plan, err := reviewedBatchPlan(context.Background(), fixed, bytes.NewReader(input), os.Stdin, stderr, "Type authorize and press Enter to sign this exact plan (valid for five minutes): ", "authorize")
	if err != nil {
		return err
	}
	token, err := approval.Sign(plan.PlanHash, private, time.Now(), approval.MaxTTL)
	if err != nil {
		return err
	}
	if err := writeNewEvidence(outPath, token); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "AUTHORIZED plan=%s authorization=%q\n", plan.PlanHash, outPath)
	return err
}

func runApplyAuthorizedBatch(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("apply-authorized-batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	workspace := flags.String("workspace", "", "trusted executor project directory")
	request := flags.String("request", "", "batch request JSON")
	key := flags.String("trusted-key", "", "independently pinned Ed25519 public key")
	token := flags.String("approval", "", "signed authorization JSON")
	ledger := flags.String("ledger", "", "existing private executor-owned replay ledger")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *workspace == "" || *request == "" || *key == "" || *token == "" || *ledger == "" {
		return errors.New("usage: mirage apply-authorized-batch --workspace DIR --request FILE --trusted-key PUBLIC.pem --approval APPROVAL.json --ledger DIR")
	}
	if runtime.GOOS != "linux" {
		return errors.New("signed batch execution requires Linux")
	}
	fixed, err := resolveMCPWorkspace(*workspace)
	if err != nil {
		return err
	}
	keyPath, err := protectedBatchPath(fixed, *key, false)
	if err != nil {
		return err
	}
	ledgerPath, err := protectedBatchPath(fixed, *ledger, false)
	if err != nil {
		return err
	}
	keyBytes, err := readBoundedRegular(keyPath, attestation.MaxKeyBytes)
	if err != nil {
		return err
	}
	public, err := attestation.ParsePublicKey(keyBytes)
	if err != nil {
		return err
	}
	encoded, err := readBoundedRegular(*token, approval.MaxBytes)
	if err != nil {
		return err
	}
	input, err := readBoundedRegular(*request, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	plan, err := applyAuthorizedBatch(context.Background(), fixed, bytes.NewReader(input), encoded, public, ledgerPath)
	if err != nil {
		return err
	}
	return writeBatchCommitResult(stdout, plan)
}

// The executor rebuilds the plan from the real workspace, verifies a signature
// under its independently pinned key, and spends it before any mutation.
func applyAuthorizedBatch(ctx context.Context, workspace string, input io.Reader, token []byte, trusted ed25519.PublicKey, ledger string) (hostileruntime.BatchPlan, error) {
	request, err := readBatchRequest(input)
	if err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	var plan hostileruntime.BatchPlan
	if _, err := buildBatchPreview(ctx, workspace, request, &plan); err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	verified, err := approval.Consume(ctx, token, trusted, plan.PlanHash, ledger, time.Now())
	if err != nil {
		return hostileruntime.BatchPlan{}, err
	}
	bounded, cancel := context.WithDeadline(ctx, time.Unix(verified.ExpiresAt, 0))
	defer cancel()
	if err := hostileruntime.CommitBatch(bounded, plan); err != nil {
		return hostileruntime.BatchPlan{}, fmt.Errorf("authorization spent; inspect any pending batch and obtain a new approval before retry: %w", err)
	}
	return plan, nil
}
