package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"time"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func runTaskRevertRequest(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("task-publication revert-request", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "trusted project checked out at exact published task")
	policy := flags.String("policy", "", "trusted external exact-path policy")
	planPath := flags.String("plan", "", "original saved publication plan")
	ledger := flags.String("ledger", "", "private executor ledger")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *root == "" || *policy == "" || *planPath == "" || *ledger == "" {
		return errors.New("usage: mirage task-publication revert-request --workspace DIR --policy FILE --plan FILE --ledger DIR")
	}
	fixed, err := resolveMCPWorkspace(*root)
	if err != nil {
		return err
	}
	name, err := protectedBatchPath(fixed, *planPath, false)
	if err != nil {
		return err
	}
	data, err := readBoundedRegular(name, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	plan, err := parseTaskPublication(data)
	if err != nil || plan.Batch.Workspace != fixed {
		return errors.New("invalid original plan or workspace mismatch")
	}
	ledgerPath, err := protectedBatchPath(fixed, *ledger, false)
	if err != nil {
		return err
	}
	store, err := openTaskHistoryLedger(ledgerPath)
	if err != nil {
		return err
	}
	defer store.Close()
	intent, err := readTaskHistoryFile(store, "task-"+plan.Hash[7:]+".intent.json", mcpCommandOutputLimit)
	if err != nil || !bytes.Equal(bytes.TrimSpace(intent), bytes.TrimSpace(data)) {
		return errors.New("original durable task intent differs")
	}
	state, err := taskHistoryState(store, plan)
	if err != nil || state != "ACKNOWLEDGEMENT_RECORDED" {
		return errors.New("no recorded validated publication acknowledgement")
	}
	request, err := deriveTaskRevertRequest(context.Background(), fixed, *policy, plan)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(request)
}

// A revert request is a new proposal only. Require the exact original
// published HEAD; refuse any subsequent commits or dirty tracked state.
func deriveTaskRevertRequest(ctx context.Context, root, policy string, plan taskPublicationPlan) (batchRequest, error) {
	for _, item := range []struct {
		path string
		id   string
	}{{root, plan.WorkspaceIdentity}, {filepath.Join(root, ".git"), plan.GitIdentity}} {
		info, err := os.Lstat(item.path)
		if err != nil {
			return batchRequest{}, err
		}
		id, err := hostileruntime.BatchWorkspaceIdentity(item.path, info)
		if err != nil || id != item.id {
			return batchRequest{}, errors.New("physical repository differs from original task")
		}
	}
	repository, err := gitbinding.Capture(root, plan.Hash, time.Now().UTC())
	if err != nil {
		return batchRequest{}, err
	}
	if repository.HeadRef() != plan.TargetRef {
		return batchRequest{}, errors.New("checkout the exact original task branch first")
	}
	baseTree, err := gitcommit.ReadTaskBaseTree(repository, plan.Hash, plan.Commit, plan.BaseCommit, plan.Tree)
	if err != nil {
		return batchRequest{}, err
	}
	if len(plan.Batch.Effects) == 0 || len(plan.Batch.Effects) > maxBatchFiles {
		return batchRequest{}, errors.New("invalid original effects")
	}
	request := batchRequest{Changes: make([]batchChange, 0, len(plan.Batch.Effects))}
	for _, effect := range plan.Batch.Effects {
		if !validBatchPath(effect.File) {
			return batchRequest{}, errors.New("invalid original file path")
		}
		change := batchChange{File: effect.File}
		switch effect.Operation {
		case tree.OperationCreate, tree.OperationModify:
			if _, err := repository.BindTrackedBlob(plan.Hash, "/workspace/"+effect.File, effect.AfterSHA256, effect.AfterMode&0o111 != 0); err != nil {
				return batchRequest{}, err
			}
		case tree.OperationDelete:
		default:
			return batchRequest{}, errors.New("unsupported original effect")
		}
		switch effect.Operation {
		case tree.OperationCreate:
			change.Operation = tree.OperationDelete
		case tree.OperationModify, tree.OperationDelete:
			if effect.Operation == tree.OperationDelete && effect.BeforeMode != 0o644 {
				return batchRequest{}, errors.New("recreating executable or nonstandard mode is unsupported")
			}
			old, err := gitcommit.ReadTaskBaseFile(repository, plan.Hash, baseTree, effect.File, effect.BeforeSHA256, effect.BeforeMode)
			if err != nil {
				return batchRequest{}, err
			}
			text := string(old)
			change.Content = &text
			change.Operation = tree.OperationModify
			if effect.Operation == tree.OperationDelete {
				change.Operation = tree.OperationCreate
			}
		}
		request.Changes = append(request.Changes, change)
	}
	prepared, err := prepareTaskPublication(ctx, root, policy, request, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		return batchRequest{}, err
	}
	if prepared.plan.BaseCommit != plan.Commit || prepared.plan.Tree != baseTree {
		return batchRequest{}, errors.New("inverse candidate does not exactly restore original base tree")
	}
	return request, nil
}
