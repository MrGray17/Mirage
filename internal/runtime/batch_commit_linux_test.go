//go:build linux

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

func TestBatchFilesystemPolicy(t *testing.T) {
	for _, kind := range []int64{unix.V9FS_MAGIC, unix.CIFS_SUPER_MAGIC, unix.NFS_SUPER_MAGIC, unix.FUSE_SUPER_MAGIC, unix.TMPFS_MAGIC, 0} {
		if supportedBatchFilesystem(kind) {
			t.Fatalf("unsupported filesystem accepted: %#x", kind)
		}
	}
}

// Set MIRAGE_TEST_UNSUPPORTED_BATCH_ROOT to an actual DrvFS or network mount.
// This acceptance test proves rejection precedes both secrets and source writes.
func TestBatchUnsupportedFilesystemNoMutation(t *testing.T) {
	parent := os.Getenv("MIRAGE_TEST_UNSUPPORTED_BATCH_ROOT")
	if parent == "" {
		t.Skip("requires an unsupported filesystem fixture root")
	}
	t.Setenv("TMPDIR", parent)
	plan := batchTestPlan(t)
	err := CommitBatch(context.Background(), plan)
	if err == nil || !strings.Contains(err.Error(), "refuses filesystem") {
		t.Fatalf("expected filesystem rejection: %v", err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		data, err := os.ReadFile(filepath.Join(plan.Workspace, name))
		if err != nil || string(data) != "before" {
			t.Fatalf("source changed: %s: %q %v", name, data, err)
		}
	}
	entries, err := os.ReadDir(plan.Workspace)
	if err != nil || len(entries) != 2 {
		t.Fatalf("unexpected artifacts: %v %v", entries, err)
	}
}

func batchTestText(text string) *string { return &text }

func batchTestPlan(t *testing.T) BatchPlan {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("before"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	real, snapshot, err := workspace.SnapshotForProposal(root)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(real)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := BatchWorkspaceIdentity(real, info)
	if err != nil {
		t.Fatal(err)
	}
	plan := BatchPlan{
		Workspace:         real,
		WorkspaceIdentity: identity,
		Baseline:          snapshot.Identity(),
		Effects: []BatchEffect{
			{Operation: tree.OperationModify, File: "a.txt", Before: batchTestText("before"), After: batchTestText("after"), Mode: 0o644},
			{Operation: tree.OperationDelete, File: "b.txt", Before: batchTestText("before"), Mode: 0o644},
			{Operation: tree.OperationCreate, File: "c.txt", After: batchTestText("created"), Mode: 0o644},
		},
	}
	plan.PlanHash, err = BatchPlanIdentity(plan)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestBatchCommitCreatesModifiesDeletes(t *testing.T) {
	plan := batchTestPlan(t)
	if err := CommitBatch(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "after", "c.txt": "created"} {
		got, err := os.ReadFile(filepath.Join(plan.Workspace, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q %v", name, got, err)
		}
	}
	for _, name := range []string{"b.txt", BatchJournalName, stageName(plan, 0), stageName(plan, 2)} {
		if _, err := os.Lstat(filepath.Join(plan.Workspace, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected retained path %q: %v", name, err)
		}
	}
}

func TestBatchCommitFailureBoundariesRequireRecovery(t *testing.T) {
	for stop := 0; stop <= 3; stop++ {
		plan := batchTestPlan(t)
		err := commitBatch(context.Background(), plan, func(index int) error {
			if index == stop {
				return errors.New("injected interruption")
			}
			return nil
		})
		if !errors.Is(err, ErrBatchRecovery) {
			t.Fatalf("stop=%d: %v", stop, err)
		}
		report, err := InspectBatch(plan.Workspace)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Observations) != len(plan.Effects) {
			t.Fatalf("incomplete report: %+v", report)
		}
		for index, observation := range report.Observations {
			want := "BEFORE_OBSERVED"
			if index < stop {
				want = "AFTER_OBSERVED"
			}
			if observation.State != want || observation.File != plan.Effects[index].File {
				t.Fatalf("stop=%d index=%d observation=%+v want=%s", stop, index, observation, want)
			}
		}
		if _, _, err := workspace.SnapshotForProposal(plan.Workspace); err == nil {
			t.Fatal("pending batch did not block later snapshots")
		}
		if err := CommitBatch(context.Background(), plan); err == nil {
			t.Fatal("pending batch did not block retry")
		}
		second, err := InspectBatch(plan.Workspace)
		if err != nil || !reflect.DeepEqual(report, second) {
			t.Fatalf("inspection changed recovery state: %+v %v", second, err)
		}
	}
}

func TestBatchCommitRejectsStaleAndUnsafePlansBeforeIntent(t *testing.T) {
	for _, modify := range []func(*BatchPlan){
		func(plan *BatchPlan) { plan.Effects[0].Before = batchTestText("wrong") },
		func(plan *BatchPlan) { plan.Effects[0].File = "../escape" },
		func(plan *BatchPlan) { plan.Effects[2].File = "a.txt" },
		func(plan *BatchPlan) { plan.Baseline = "sha256:" + strings.Repeat("b", 64) },
	} {
		plan := batchTestPlan(t)
		modify(&plan)
		var err error
		plan.PlanHash, err = BatchPlanIdentity(plan)
		if err != nil {
			t.Fatal(err)
		}
		if err := CommitBatch(context.Background(), plan); err == nil {
			t.Fatal("accepted invalid plan")
		}
		if _, err := os.Stat(filepath.Join(plan.Workspace, BatchJournalName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("invalid plan left intent: %v", err)
		}
	}
}

func TestBatchCommitPreservesUnexpectedCreateTarget(t *testing.T) {
	plan := batchTestPlan(t)
	err := commitBatch(context.Background(), plan, func(index int) error {
		if index == 2 {
			return os.WriteFile(filepath.Join(plan.Workspace, "c.txt"), []byte("external"), 0o644)
		}
		return nil
	})
	if !errors.Is(err, ErrBatchRecovery) {
		t.Fatalf("unexpected outcome: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(plan.Workspace, "c.txt"))
	if err != nil || string(data) != "external" {
		t.Fatalf("overwrote external file: %q %v", data, err)
	}
	report, err := InspectBatch(plan.Workspace)
	if err != nil || report.Observations[2].State != "OTHER_OR_UNAVAILABLE" {
		t.Fatalf("unexpected recovery report: %+v %v", report, err)
	}
}

func TestBatchCommitProcessExitLeavesRecoveryEvidence(t *testing.T) {
	if os.Getenv("MIRAGE_BATCH_EXIT_HELPER") == "1" {
		var plan BatchPlan
		if err := json.Unmarshal([]byte(os.Getenv("MIRAGE_BATCH_TEST_PLAN")), &plan); err != nil {
			os.Exit(72)
		}
		_ = commitBatch(context.Background(), plan, func(index int) error {
			if index == 1 {
				os.Exit(71)
			}
			return nil
		})
		os.Exit(73)
	}
	plan := batchTestPlan(t)
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestBatchCommitProcessExitLeavesRecoveryEvidence$")
	command.Env = append(os.Environ(), "MIRAGE_BATCH_EXIT_HELPER=1", "MIRAGE_BATCH_TEST_PLAN="+string(data))
	err = command.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 71 {
		t.Fatalf("helper did not exit at intended boundary: %v", err)
	}
	report, err := InspectBatch(plan.Workspace)
	if err != nil || len(report.Observations) != 3 || report.Observations[0].State != "AFTER_OBSERVED" || report.Observations[1].State != "BEFORE_OBSERVED" || report.Observations[2].State != "BEFORE_OBSERVED" {
		t.Fatalf("unexpected recovery after process exit: %+v %v", report, err)
	}
}

func TestResolveBatchAcknowledgesOnlyMatchingEndpoints(t *testing.T) {
	for _, stop := range []int{0, 1, 3} {
		plan := batchTestPlan(t)
		err := commitBatch(context.Background(), plan, func(index int) error {
			if index == stop {
				return errors.New("injected interruption")
			}
			return nil
		})
		if !errors.Is(err, ErrBatchRecovery) {
			t.Fatalf("stop=%d: %v", stop, err)
		}
		state := "before"
		if stop == 3 {
			state = "after"
		}
		if err := ResolveBatch(plan.Workspace, "sha256:"+strings.Repeat("b", 64), state); err == nil {
			t.Fatal("accepted different recovery plan")
		}
		if stop == 1 {
			for _, wrong := range []string{"before", "after"} {
				if err := ResolveBatch(plan.Workspace, plan.PlanHash, wrong); err == nil {
					t.Fatal("acknowledged mixed state")
				}
			}
			if _, err := os.Stat(filepath.Join(plan.Workspace, BatchJournalName)); err != nil {
				t.Fatal("mixed-state recovery marker lost")
			}
			continue
		}
		if err := ResolveBatch(plan.Workspace, plan.PlanHash, state); err != nil {
			t.Fatal(err)
		}
		if _, _, err := workspace.SnapshotForProposal(plan.Workspace); err != nil {
			t.Fatalf("resolved workspace remained blocked: %v", err)
		}
	}
}

func TestResolveBatchRefusesStagingArtifacts(t *testing.T) {
	plan := batchTestPlan(t)
	err := commitBatch(context.Background(), plan, func(int) error { return errors.New("interrupted") })
	if !errors.Is(err, ErrBatchRecovery) {
		t.Fatal(err)
	}
	stage := filepath.Join(plan.Workspace, stageName(plan, 0))
	if err := os.WriteFile(stage, []byte("unexpected"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ResolveBatch(plan.Workspace, plan.PlanHash, "before"); err == nil {
		t.Fatal("resolved with a staging artifact")
	}
	if _, err := os.Stat(stage); err != nil {
		t.Fatal("resolution removed staging artifact")
	}
}

func TestBatchCommitRejectsReplacedWorkspaceIdentity(t *testing.T) {
	plan := batchTestPlan(t)
	old := plan.Workspace + "-old"
	if err := os.Rename(plan.Workspace, old); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(old)
	if err := os.Mkdir(plan.Workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(plan.Workspace, name), []byte("before"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := CommitBatch(context.Background(), plan); err == nil {
		t.Fatal("accepted replaced workspace inode")
	}
	if _, err := os.Stat(filepath.Join(plan.Workspace, BatchJournalName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replaced workspace was modified: %v", err)
	}
}

func TestBatchEndpointCleanupSyncFailure(t *testing.T) {
	for _, operation := range []string{"commit", "resolve-before", "resolve-after"} {
		for _, failAt := range []int{1, 2} {
			t.Run(operation+"/"+string(rune('0'+failAt)), func(t *testing.T) {
				plan := batchTestPlan(t)
				endpoint := "after"
				if operation != "commit" {
					stop := len(plan.Effects)
					if operation == "resolve-before" {
						stop, endpoint = 0, "before"
					}
					err := commitBatch(context.Background(), plan, func(index int) error {
						if index == stop {
							return errors.New("interrupted before cleanup")
						}
						return nil
					})
					if !errors.Is(err, ErrBatchRecovery) {
						t.Fatal(err)
					}
				}
				failure := errors.New("injected directory sync failure")
				calls := 0
				syncDir := func(root *os.Root, name string) error {
					calls++
					if calls == failAt {
						return failure
					}
					return syncBatchDir(root, name)
				}
				var err error
				if operation == "commit" {
					err = commitBatchWithCleanupSync(context.Background(), plan, nil, syncDir)
				} else {
					err = resolveBatchWithCleanupSync(plan.Workspace, plan.PlanHash, endpoint, syncDir)
				}
				if !errors.Is(err, failure) || calls != failAt {
					t.Fatalf("unexpected failure: %v; sync calls: %d", err, calls)
				}
				if failAt == 1 {
					if !errors.Is(err, ErrBatchRecovery) || errors.Is(err, ErrBatchCleanupUncertain) {
						t.Fatalf("expected retained-marker recovery: %v", err)
					}
					report, err := InspectBatch(plan.Workspace)
					if err != nil || report.PlanHash != plan.PlanHash {
						t.Fatalf("marker not inspectable: %+v %v", report, err)
					}
					if _, _, err := workspace.SnapshotForProposal(plan.Workspace); err == nil {
						t.Fatal("retained marker did not fence later snapshots")
					}
				} else {
					if !errors.Is(err, ErrBatchCleanupUncertain) || errors.Is(err, ErrBatchRecovery) ||
						!strings.Contains(err.Error(), plan.PlanHash) || !strings.Contains(err.Error(), endpoint+" endpoint") {
						t.Fatalf("expected distinct terminal cleanup error: %v", err)
					}
					if _, err := os.Lstat(filepath.Join(plan.Workspace, BatchJournalName)); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("expected unlinked marker: %v", err)
					}
					if _, err := InspectBatch(plan.Workspace); err == nil {
						t.Fatal("inspection falsely reported a journal")
					}
					if _, _, err := workspace.SnapshotForProposal(plan.Workspace); err != nil {
						t.Fatalf("absent marker unexpectedly fenced snapshot: %v", err)
					}
				}
				root, err := os.OpenRoot(plan.Workspace)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				for _, effect := range plan.Effects {
					expected := effect.After
					if endpoint == "before" {
						expected = effect.Before
					}
					if err := requireBatchState(root, effect.File, expected, effect.Mode); err != nil {
						t.Fatalf("endpoint changed: %s: %v", effect.File, err)
					}
				}
			})
		}
	}
}
