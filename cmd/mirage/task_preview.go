package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"time"

	writepolicy "github.com/MrGray17/Mirage/internal/policy"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

type taskPreview struct {
	Schema         string       `json:"schema"`
	Outcome        string       `json:"outcome"`
	PolicyHash     string       `json:"policy_hash"`
	AuthorityLimit int64        `json:"authority_limit_seconds"`
	Repository     string       `json:"repository_binding"`
	BaseRef        string       `json:"base_ref"`
	BaseCommit     string       `json:"base_commit"`
	CandidateTree  string       `json:"candidate_tree_oid"`
	Batch          batchPreview `json:"batch"`
	TaskHash       string       `json:"task_hash"`
	ApplyAvailable bool         `json:"apply_available"`
}

func runTaskPreview(ctx context.Context, args []string, input io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("preview-task", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "explicit trusted Git workspace")
	policyPath := flags.String("policy", "", "trusted exact-path policy outside workspace")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *root == "" || *policyPath == "" {
		return errors.New("usage: mirage preview-task --workspace DIR --policy FILE < request.json")
	}
	if runtime.GOOS != "linux" {
		return errors.New("task preview requires Linux or a separate WSL terminal")
	}
	policy, err := loadWritePolicy(*root, *policyPath)
	if err != nil {
		return err
	}
	request, err := readBatchRequest(input)
	if err != nil {
		return err
	}
	return writeTaskPreview(ctx, *root, policy, request, stdout)
}

func writeTaskPreview(ctx context.Context, root string, policy *writepolicy.Policy, request batchRequest, stdout io.Writer) error {
	resources := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		if !validBatchPath(change.File) {
			return errors.New("invalid task path")
		}
		resources = append(resources, "/workspace/"+change.File)
	}
	_, duration, err := policy.RestrictTask(resources, 30*time.Minute)
	if err != nil {
		return err
	}
	var plan hostileruntime.BatchPlan
	preview, err := buildBatchPreview(ctx, root, request, &plan)
	if err != nil {
		return err
	}
	repository, err := gitbinding.Capture(plan.Workspace, plan.PlanHash, time.Now())
	if err != nil {
		return err
	}
	edits := make([]gitcommit.BatchTreeEdit, 0, len(plan.Effects))
	for _, effect := range plan.Effects {
		before := ""
		if effect.Before != nil {
			before = batchTextDigest(*effect.Before)
		}
		edits = append(edits, gitcommit.BatchTreeEdit{
			Operation: effect.Operation, File: effect.File, Mode: effect.Mode,
			BeforeSHA256: before, Content: effect.After,
		})
	}
	candidate, err := gitcommit.PreviewBatchTree(repository, plan.PlanHash, edits)
	if err != nil {
		return err
	}
	real, current, err := workspace.SnapshotForProposal(plan.Workspace)
	if err != nil {
		return err
	}
	if real != plan.Workspace || current.Identity() != plan.Baseline {
		return errors.New("task baseline changed during preview")
	}
	if err := repository.Revalidate(plan.PlanHash); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result := taskPreview{
		Schema: "mirage.task-preview/v1", Outcome: "PREVIEW", PolicyHash: policy.Identity(),
		AuthorityLimit: int64(duration / time.Second), Repository: repository.Identity(),
		BaseRef: repository.HeadRef(), BaseCommit: repository.HeadCommit(),
		CandidateTree: candidate, Batch: preview,
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	result.TaskHash = fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.task-preview/v1\x00"), data...)))
	return json.NewEncoder(stdout).Encode(result)
}
