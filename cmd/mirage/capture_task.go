package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	writepolicy "github.com/MrGray17/Mirage/internal/policy"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
	runtimedocker "github.com/MrGray17/Mirage/internal/runtime/docker"
	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

type taskCaptureLauncher interface {
	Prepare(context.Context) error
	Start(context.Context) error
	Wait(context.Context) error
	Freeze(context.Context) error
	Destroy(context.Context) error
}

func runCaptureTask(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("capture-task", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "trusted clean local Git repository")
	policyPath := flags.String("policy", "", "trusted external exact-path policy")
	image := flags.String("image", "", "trusted digest-pinned offline agent image")
	helper := flags.String("helper-image", "", "trusted digest-pinned helper image")
	timeout := flags.Duration("timeout", time.Minute, "execution budget, at most five minutes")
	var paths []string
	flags.Func("allow-path", "one task-scoped relative file path; repeat as needed", func(value string) error {
		if len(paths) >= maxBatchFiles || !validBatchPath(value) {
			return errors.New("invalid or excessive task allow-path")
		}
		paths = append(paths, "/workspace/"+value)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if runtime.GOOS != "linux" || flags.NArg() == 0 || *root == "" || *policyPath == "" {
		return errors.New("capture-task requires Linux, an explicit workspace, policy, allow-paths and command")
	}
	fixed, err := resolveMCPWorkspace(*root)
	if err != nil {
		return err
	}
	policy, err := loadWritePolicy(fixed, *policyPath)
	if err != nil {
		return err
	}
	_, duration, err := policy.RestrictTask(paths, *timeout)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	request, err := captureTask(ctx, fixed, policy, paths, *image, *helper, flags.Args(), duration,
		func(config runtimedocker.AgentConfig) (taskCaptureLauncher, error) {
			return runtimedocker.NewAgent(config)
		})
	if err != nil {
		return err
	}
	// The original task runner has no signing or publishing capability.
	// Emit only the normal untrusted batch request, after proven cleanup.
	return json.NewEncoder(stdout).Encode(request)
}

func captureTask(ctx context.Context, root string, policy *writepolicy.Policy, paths []string, image, helper string, command []string, duration time.Duration, factory func(runtimedocker.AgentConfig) (taskCaptureLauncher, error)) (result batchRequest, returnErr error) {
	if len(paths) == 0 || len(paths) > maxBatchFiles || duration < time.Second || duration > 5*time.Minute {
		return result, errors.New("invalid capture scope or deadline")
	}
	allowed := make(map[string]bool, len(paths))
	for _, resource := range paths {
		file := strings.TrimPrefix(resource, "/workspace/")
		if file == resource || !validBatchPath(file) || allowed[resource] {
			return result, errors.New("invalid capture path")
		}
		allowed[resource] = true
	}
	_, duration, err := policy.RestrictTask(paths, duration)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	disposable, err := workspace.Prepare(root)
	if err != nil {
		return result, err
	}
	cleanupSafe := true
	defer func() {
		if cleanupSafe {
			returnErr = errors.Join(returnErr, disposable.Cleanup())
		}
		if returnErr != nil {
			result = batchRequest{}
		}
	}()
	binding, err := disposable.Binding()
	if err != nil {
		return result, err
	}
	manifest := binding.RealBaseline().Identity()
	repository, err := gitbinding.Capture(binding.RealWorkspace(), manifest, time.Now().UTC())
	if err != nil {
		return result, err
	}
	// Exact candidate scope excludes Git metadata and the runtime marker,
	// but must not silently omit any tracked files or include extra files.
	scanPortable := func() (*tree.Snapshot, error) {
		return tree.Scan(disposable.Path(), tree.ScanOptions{Exclude: func(resource string, _ tree.Kind) bool {
			return resource == "/workspace/"+runtimedocker.DisposableMarker
		}})
	}
	portable, err := scanPortable()
	if err != nil {
		return result, err
	}
	initialTree, err := gitcommit.SnapshotTreeOID(portable)
	if err != nil || initialTree != repository.HeadTree() {
		return result, errors.New("disposable source does not match complete Git HEAD tree")
	}
	recipe := hostileruntime.BatchValidationRecipe{
		Image: image, HelperImage: helper, Command: command, Timeout: duration,
		PolicyHash: policy.Identity(), ExpectedTree: initialTree,
	}
	if err := hostileruntime.ValidateGitRecipe(recipe); err != nil {
		return result, err
	}
	launcher, err := factory(runtimedocker.AgentConfig{
		AgentImage: image, HelperImage: helper, ContainerName: "mirage-task-"+disposable.Token()[:16],
		Workspace:     disposable.Path(), RealWorkspace: disposable.RealWorkspace(),
		WorkspaceToken: disposable.Token(), Command: append([]string(nil), command...),
	})
	if err != nil {
		return result, err
	}
	cleanupSafe = false
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 45*time.Second)
		defer stop()
		if err := launcher.Destroy(cleanupCtx); err != nil {
			returnErr = errors.Join(returnErr, errors.New("task sandbox cleanup unproven; disposable retained"), err)
			return
		}
		cleanupSafe = true
	}()
	if err := launcher.Prepare(ctx); err != nil {
		return result, err
	}
	if err := launcher.Start(ctx); err != nil {
		return result, err
	}
	waitErr := launcher.Wait(ctx)
	freezeCtx, stopFreeze := context.WithTimeout(context.Background(), 45*time.Second)
	freezeErr := launcher.Freeze(freezeCtx)
	stopFreeze()
	if err := errors.Join(waitErr, freezeErr, ctx.Err()); err != nil {
		return result, err
	}
	final, err := binding.ObserveDisposable()
	if err != nil {
		return result, err
	}
	delta, err := tree.Diff(binding.DisposableBaseline(), final)
	if err != nil {
		return result, err
	}
	request, err := capturedTaskRequest(delta, allowed)
	if err != nil {
		return result, err
	}
	real, err := binding.ObserveReal()
	if err != nil || real.Identity() != manifest {
		return result, errors.New("real source changed during task")
	}
	var plan hostileruntime.BatchPlan
	if _, err := buildBatchPreview(ctx, binding.RealWorkspace(), request, &plan); err != nil {
		return result, err
	}
	if plan.Baseline != manifest {
		return result, errors.New("task request baseline changed")
	}
	edits := make([]gitcommit.BatchTreeEdit, 0, len(plan.Effects))
	for _, effect := range plan.Effects {
		before := ""
		if effect.Before != nil {
			before = batchTextDigest(*effect.Before)
		}
		edits = append(edits, gitcommit.BatchTreeEdit{Operation: effect.Operation, File: effect.File, Mode: effect.Mode,
			BeforeSHA256: before, Content: effect.After})
	}
	candidate, err := gitcommit.PreviewBatchTree(repository, manifest, edits)
	if err != nil {
		return result, err
	}
	portable, err = scanPortable()
	if err != nil {
		return result, err
	}
	finalTree, err := gitcommit.SnapshotTreeOID(portable)
	if err != nil || finalTree != candidate {
		return result, errors.New("observed task tree differs from exact reconstructed batch")
	}
	if err := repository.Revalidate(manifest); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return request, nil
}

func capturedTaskRequest(delta *tree.Plan, allowed map[string]bool) (batchRequest, error) {
	if delta == nil {
		return batchRequest{}, errors.New("missing frozen task delta")
	}
	mutations := delta.Mutations()
	if len(mutations) == 0 || len(mutations) > maxBatchFiles {
		return batchRequest{}, errors.New("task must produce 1 to 16 supported mutations")
	}
	request := batchRequest{Changes: make([]batchChange, 0, len(mutations))}
	total := 0
	for _, mutation := range mutations {
		file := strings.TrimPrefix(mutation.Resource, "/workspace/")
		if file == mutation.Resource || !validBatchPath(file) || !allowed[mutation.Resource] {
			return batchRequest{}, fmt.Errorf("task mutation denied at %q", mutation.Resource)
		}
		switch mutation.Operation {
		case tree.OperationCreate:
			if mutation.AfterKind != tree.KindFile || (mutation.AfterMode != 0o644 && mutation.AfterMode != 0o666) {
				return batchRequest{}, errors.New("unsupported created file kind or mode")
			}
		case tree.OperationModify:
			if mutation.BeforeKind != tree.KindFile || mutation.AfterKind != tree.KindFile || mutation.BeforeMode != mutation.AfterMode {
				return batchRequest{}, errors.New("unsupported modified file kind or mode")
			}
		case tree.OperationDelete:
			if mutation.BeforeKind != tree.KindFile {
				return batchRequest{}, errors.New("unsupported deleted object")
			}
		default:
			return batchRequest{}, errors.New("unsupported task mutation")
		}
		change := batchChange{Operation: mutation.Operation, File: file}
		if mutation.Operation != tree.OperationDelete {
			value := string(mutation.Content())
			if !validBatchText(value) || len(value) > maxMCPProposalBytes-total || batchTextDigest(value) != mutation.AfterDigest {
				return batchRequest{}, errors.New("task mutation is not bounded reviewable text")
			}
			total += len(value)
			change.Content = &value
		}
		request.Changes = append(request.Changes, change)
	}
	return request, nil
}
