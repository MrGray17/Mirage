package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	runtimedocker "github.com/MrGray17/Mirage/internal/runtime/docker"
	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

// BatchValidationReport is local evidence about a disposable copy, never
// publication authority. It binds the full snapshot, not just a Git tree.
type BatchValidationReport struct {
	Schema          string `json:"schema"`
	Outcome         string `json:"outcome"`
	PlanHash        string `json:"plan_hash"`
	PolicyHash      string `json:"policy_hash"`
	SnapshotHash    string `json:"snapshot_hash"`
	CandidateTree   string `json:"candidate_tree_oid,omitempty"`
	SandboxIdentity string `json:"sandbox_identity"`
	RecipeHash      string `json:"recipe_hash"`
	ReportHash      string `json:"report_hash"`
	ApplyAvailable  bool   `json:"apply_available"`
}

type BatchValidationRecipe struct {
	Image        string
	HelperImage  string
	Command      []string
	Timeout      time.Duration
	PolicyHash   string
	ExpectedTree string
}

type validationLauncher interface {
	Identity() string
	Prepare(context.Context) error
	Start(context.Context) error
	Wait(context.Context) error
	Freeze(context.Context) error
	Destroy(context.Context) error
}

// ValidateBatchCopy uses the existing rootless launcher with no broker,
// credential or real-workspace mount. It never commits to the real workspace.
// A successful exit alone is insufficient; freeze, unchanged proposed state,
// freshness and proven cleanup must all succeed.
func ValidateBatchCopy(ctx context.Context, plan BatchPlan, recipe BatchValidationRecipe) (BatchValidationReport, error) {
	return validateBatchCopy(ctx, plan, recipe, func(config runtimedocker.AgentConfig) (validationLauncher, error) {
		return runtimedocker.NewAgent(config)
	})
}

func validateBatchCopy(ctx context.Context, plan BatchPlan, recipe BatchValidationRecipe, factory func(runtimedocker.AgentConfig) (validationLauncher, error)) (report BatchValidationReport, returnErr error) {
	if err := validateBatchPlan(plan); err != nil {
		return report, err
	}
	if !validBatchDigest(recipe.PolicyHash) || recipe.Timeout < time.Second || recipe.Timeout > 5*time.Minute {
		return report, errors.New("invalid validation policy identity or deadline")
	}
	ctx, cancel := context.WithTimeout(ctx, recipe.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return report, err
	}
	original, err := os.Lstat(plan.Workspace)
	if err != nil {
		return report, err
	}
	identity, err := BatchWorkspaceIdentity(plan.Workspace, original)
	if err != nil || identity != plan.WorkspaceIdentity {
		return report, errors.New("validation workspace identity differs")
	}
	disposable, err := workspace.Prepare(plan.Workspace)
	if err != nil {
		return report, err
	}
	cleanupSafe := true
	defer func() {
		if cleanupSafe {
			returnErr = errors.Join(returnErr, disposable.Cleanup())
		}
		if returnErr != nil {
			report = BatchValidationReport{}
		}
	}()
	binding, err := disposable.Binding()
	if err != nil {
		return report, err
	}
	if binding.RealWorkspace() != plan.Workspace || binding.RealBaseline().Identity() != plan.Baseline {
		return report, errors.New("validation baseline changed")
	}
	if err := stageValidationCopy(ctx, disposable.Path(), plan); err != nil {
		return report, err
	}
	proposed, err := binding.ObserveDisposable()
	if err != nil {
		return report, err
	}
	// Include the exact marker in the comparison; exclude only the marker
	// from the portable snapshot identity, never from mutation detection.
	portable, err := tree.Scan(disposable.Path(), tree.ScanOptions{Exclude: func(resource string, _ tree.Kind) bool {
		return resource == "/workspace/"+runtimedocker.DisposableMarker
	}})
	if err != nil {
		return report, err
	}
	if recipe.ExpectedTree != "" {
		oid, err := gitcommit.SnapshotTreeOID(portable)
		if err != nil || oid != recipe.ExpectedTree {
			return report, errors.New("disposable source tree does not match exact candidate Git tree")
		}
	}
	recipe.Command = append([]string(nil), recipe.Command...)
	encoded, err := json.Marshal(recipe)
	if err != nil {
		return report, err
	}
	launcher, err := factory(runtimedocker.AgentConfig{
		AgentImage: recipe.Image, HelperImage: recipe.HelperImage,
		ContainerName: "mirage-validation-" + disposable.Token()[:16],
		Workspace:     disposable.Path(), RealWorkspace: disposable.RealWorkspace(),
		WorkspaceToken: disposable.Token(), Command: recipe.Command,
	})
	if err != nil {
		return report, err
	}
	cleanupSafe = false
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := launcher.Destroy(cleanupCtx); err != nil {
			returnErr = errors.Join(returnErr, errors.New("validation sandbox cleanup unproven; disposable retained"), err)
			return
		}
		cleanupSafe = true
	}()
	if err := launcher.Prepare(ctx); err != nil {
		return report, err
	}
	if err := launcher.Start(ctx); err != nil {
		return report, err
	}
	waitErr := launcher.Wait(ctx)
	freezeCtx, cancelFreeze := context.WithTimeout(context.Background(), 45*time.Second)
	freezeErr := launcher.Freeze(freezeCtx)
	cancelFreeze()
	if err := errors.Join(waitErr, freezeErr, ctx.Err()); err != nil {
		return report, err
	}
	final, err := binding.ObserveDisposable()
	if err != nil {
		return report, err
	}
	if proposed.Identity() != final.Identity() {
		return report, errors.New("validation changed proposed workspace; no passing evidence emitted")
	}
	real, err := binding.ObserveReal()
	if err != nil {
		return report, err
	}
	identity, err = BatchWorkspaceIdentity(plan.Workspace, original)
	if err != nil || identity != plan.WorkspaceIdentity || real.Identity() != plan.Baseline {
		return report, errors.New("real workspace changed during validation")
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	report = BatchValidationReport{
		Schema: "mirage.batch-validation/v1", Outcome: "PASSED", PlanHash: plan.PlanHash,
		PolicyHash: recipe.PolicyHash, SnapshotHash: portable.Identity(), SandboxIdentity: launcher.Identity(),
		CandidateTree: recipe.ExpectedTree,
		RecipeHash:    fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.validation-recipe/v1\x00"), encoded...))),
	}
	data, err := json.Marshal(report)
	if err != nil {
		return BatchValidationReport{}, err
	}
	report.ReportHash = fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.batch-validation/v1\x00"), data...)))
	return report, nil
}

// Stage only the bounded plan into a freshly prepared, private copy.
func stageValidationCopy(ctx context.Context, disposable string, plan BatchPlan) error {
	root, err := os.OpenRoot(disposable)
	if err != nil {
		return err
	}
	defer root.Close()
	for i, effect := range plan.Effects {
		// The existing disposable materializer deliberately makes regular
		// files writable by the numeric sandbox UID, preserving only the
		// executable bit. Match that representation in the private copy;
		// never change the original plan or real-workspace mode.
		if effect.Mode&0o111 != 0 {
			effect.Mode = 0o777
		} else {
			effect.Mode = 0o666
		}
		if err := applyBatchEffect(ctx, root, effect, stageName(plan, i)); err != nil {
			return err
		}
	}
	return nil
}
