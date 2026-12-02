package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
	"github.com/MrGray17/Mirage/internal/runtime/workspace"
)

const (
	BatchJournalName = workspace.CommitStagingPrefix + "batch.json"
	batchMaxFiles    = 16
	batchMaxBytes    = 256 << 10
	batchRecordLimit = 4 << 20
)

var ErrBatchRecovery = errors.New("batch outcome requires inspection; do not retry or remove the recovery journal")

// ErrBatchCleanupUncertain means the selected endpoint was verified and synced,
// but the removal of its recovery marker could not be confirmed durable.
// The marker may be absent. This is not a successful return or a retry signal.
var ErrBatchCleanupUncertain = errors.New("batch endpoint synced, recovery marker cleanup durability uncertain; do not retry")

type BatchEffect struct {
	Operation tree.Operation `json:"operation"`
	File      string         `json:"file"`
	Before    *string        `json:"before,omitempty"`
	After     *string        `json:"after,omitempty"`
	Mode      uint32         `json:"mode"`
}

type BatchPlan struct {
	Workspace         string        `json:"workspace"`
	WorkspaceIdentity string        `json:"workspace_identity"`
	Baseline          string        `json:"baseline"`
	PlanHash          string        `json:"plan_hash"`
	Effects           []BatchEffect `json:"effects"`
}

type BatchObservation struct {
	File  string `json:"file"`
	State string `json:"state"`
	Stage string `json:"stage,omitempty"`
}

type BatchRecoveryReport struct {
	PlanHash     string             `json:"plan_hash"`
	Workspace    string             `json:"workspace"`
	Observations []BatchObservation `json:"observations"`
}

type batchJournal struct {
	Schema   string    `json:"schema"`
	Identity string    `json:"workspace_identity"`
	Plan     BatchPlan `json:"plan"`
	Checksum string    `json:"checksum"`
}

func batchDigest(value []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(value))
}

func validBatchDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, ch := range value[7:] {
		if !strings.ContainsRune("0123456789abcdef", ch) {
			return false
		}
	}
	return true
}

// BatchPlanIdentity binds the execution input, not merely the displayed diff.
// This digest is not an approval signature.
func BatchPlanIdentity(plan BatchPlan) (string, error) {
	plan.PlanHash = ""
	data, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	return batchDigest(append([]byte("mirage.batch-execution/v1\x00"), data...)), nil
}

func validateBatchPlan(plan BatchPlan) error {
	if plan.Workspace == "" || plan.WorkspaceIdentity == "" || !validBatchDigest(plan.Baseline) || !validBatchDigest(plan.PlanHash) ||
		len(plan.Effects) == 0 || len(plan.Effects) > batchMaxFiles {
		return errors.New("invalid batch plan identity or effect count")
	}
	identity, err := BatchPlanIdentity(plan)
	if err != nil || identity != plan.PlanHash {
		return errors.New("batch plan hash does not match exact execution input")
	}
	total := 0
	seen := make(map[string]bool)
	for index, effect := range plan.Effects {
		if !utf8.ValidString(effect.File) || len(effect.File) > 4085 || strings.ContainsAny(effect.File, ":\\") ||
			strings.Count(effect.File, "/")+1 > 32 || !workspace.ProposalPathAllowed(effect.File) || effect.Mode > 0o777 {
			return errors.New("invalid batch effect path or mode")
		}
		for _, ch := range effect.File {
			if unicode.IsControl(ch) {
				return errors.New("batch path contains controls")
			}
		}
		for _, component := range strings.Split(effect.File, "/") {
			if strings.TrimRight(component, " .") != component {
				return errors.New("nonportable batch path")
			}
		}
		if index > 0 && plan.Effects[index-1].File >= effect.File || seen[strings.ToLower(effect.File)] {
			return errors.New("batch effects must be unique and sorted")
		}
		seen[strings.ToLower(effect.File)] = true
		switch effect.Operation {
		case tree.OperationCreate:
			if effect.Before != nil || effect.After == nil || effect.Mode != 0o644 {
				return errors.New("invalid create effect")
			}
		case tree.OperationModify:
			if effect.Before == nil || effect.After == nil || *effect.Before == *effect.After {
				return errors.New("invalid modify effect")
			}
		case tree.OperationDelete:
			if effect.Before == nil || effect.After != nil {
				return errors.New("invalid delete effect")
			}
		default:
			return errors.New("unsupported batch effect")
		}
		for _, content := range []*string{effect.Before, effect.After} {
			if content == nil {
				continue
			}
			if !utf8.ValidString(*content) || strings.ContainsRune(*content, 0) || len(*content) > batchMaxBytes {
				return errors.New("invalid batch text")
			}
			total += len(*content)
			if total > 2*batchMaxBytes {
				return errors.New("batch content budget exceeded")
			}
		}
	}
	for _, effect := range plan.Effects {
		for parent := path.Dir(effect.File); parent != "."; parent = path.Dir(parent) {
			if seen[strings.ToLower(parent)] {
				return errors.New("overlapping batch effects")
			}
		}
	}
	return nil
}

func batchJournalChecksum(record batchJournal) (string, error) {
	record.Checksum = ""
	data, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	return batchDigest(data), nil
}

func stageName(plan BatchPlan, index int) string {
	return path.Join(path.Dir(plan.Effects[index].File), fmt.Sprintf("%s%s-%02d.tmp", workspace.CommitStagingPrefix, plan.PlanHash[7:31], index))
}

func writeBatchIntent(root *os.Root, record batchJournal) error {
	checksum, err := batchJournalChecksum(record)
	if err != nil {
		return err
	}
	record.Checksum = checksum
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(data) > batchRecordLimit {
		return errors.New("batch journal exceeds limit")
	}
	file, err := root.OpenFile(BatchJournalName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	info, statErr := file.Stat()
	if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || batchSingleLink(info) != nil {
		_ = file.Close()
		return errors.New("batch journal cannot provide private regular-file storage; no recovery content written")
	}
	// A torn record must remain visible and block later Mirage writes.
	n, writeErr := file.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return syncBatchDir(root, ".")
}

func syncBatchDir(root *os.Root, name string) error {
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// CommitBatch is an experimental recoverable working-tree commit, not an
// atomic-visibility transaction. It uses the same cooperative workspace lock
// as the single-file runtime. That lock does not stop non-cooperating host
// writers, so callers must ensure exclusive workspace writes during the commit.
// A durable reserved journal blocks subsequent Mirage snapshots until success
// or explicit recovery.
func CommitBatch(ctx context.Context, plan BatchPlan) error {
	return commitBatch(ctx, plan, nil)
}

func commitBatch(ctx context.Context, plan BatchPlan, checkpoint func(int) error) error {
	return commitBatchWithCleanupSync(ctx, plan, checkpoint, syncBatchDir)
}

func commitBatchWithCleanupSync(ctx context.Context, plan BatchPlan, checkpoint func(int) error, cleanupSync func(*os.Root, string) error) error {
	if err := validateBatchPlan(plan); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lock, err := acquireWorkspaceCommitLock(plan.Workspace)
	if err != nil {
		return err
	}
	defer lock.Close()
	real, snapshot, err := workspace.SnapshotForProposal(plan.Workspace)
	if err != nil {
		return err
	}
	if real != plan.Workspace || snapshot.Identity() != plan.Baseline {
		return errors.New("batch workspace changed since review")
	}
	root, err := os.OpenRoot(real)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := requireBatchFilesystem(root, "."); err != nil {
		return err
	}
	for _, effect := range plan.Effects {
		for parent := path.Dir(effect.File); parent != "."; parent = path.Dir(parent) {
			if err := requireBatchFilesystem(root, parent); err != nil {
				return err
			}
		}
	}
	locked, err := lock.Stat()
	if err != nil {
		return err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(locked, opened) {
		return errors.New("workspace no longer matches lock")
	}
	identity, err := batchWorkspaceIdentity(opened)
	if err != nil || identity != plan.WorkspaceIdentity {
		return errors.New("batch workspace identity differs from reviewed workspace")
	}
	entries := make(map[string]tree.Entry)
	folded := make(map[string]bool)
	for _, entry := range snapshot.Entries() {
		name := strings.TrimPrefix(entry.Resource, "/workspace/")
		entries[name] = entry
		folded[strings.ToLower(name)] = true
	}
	for _, effect := range plan.Effects {
		entry, exists := entries[effect.File]
		parent := path.Dir(effect.File)
		if parent != "." && entries[parent].Kind != tree.KindDirectory {
			return errors.New("batch parent is not an existing visible directory")
		}
		if effect.Before == nil {
			if exists || folded[strings.ToLower(effect.File)] {
				return errors.New("batch create target already exists")
			}
		} else if !exists || entry.Kind != tree.KindFile || entry.Mode != effect.Mode || string(entry.Content()) != *effect.Before {
			return errors.New("batch before-state differs from snapshot")
		}
		if err := requireBatchState(root, effect.File, effect.Before, effect.Mode); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := requireBatchWorkspace(root, real, identity); err != nil {
		return err
	}
	record := batchJournal{Schema: "mirage.batch-intent/v1", Identity: identity, Plan: plan}
	if err := writeBatchIntent(root, record); err != nil {
		return errors.Join(ErrBatchRecovery, err)
	}
	fail := func(err error) error { return errors.Join(ErrBatchRecovery, err) }
	for index, effect := range plan.Effects {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if checkpoint != nil {
			if err := checkpoint(index); err != nil {
				return fail(err)
			}
		}
		if err := requireBatchWorkspace(root, real, identity); err != nil {
			return fail(err)
		}
		if err := applyBatchEffect(ctx, root, effect, stageName(plan, index)); err != nil {
			return fail(err)
		}
	}
	for _, effect := range plan.Effects {
		if err := requireBatchState(root, effect.File, effect.After, effect.Mode); err != nil {
			return fail(err)
		}
	}
	if checkpoint != nil {
		if err := checkpoint(len(plan.Effects)); err != nil {
			return fail(err)
		}
	}
	if err := requireBatchWorkspace(root, real, identity); err != nil {
		return fail(err)
	}
	return finishBatchEndpoint(root, plan.PlanHash, "after", cleanupSync)
}

// The endpoint has already been verified and synced. First sync the marker's
// directory while the marker still exists. If unlink succeeds but the final
// sync fails, the marker may already be absent: distinguish that terminal
// cleanup uncertainty from an interrupted sequence of effects.
func finishBatchEndpoint(root *os.Root, planHash, state string, syncDir func(*os.Root, string) error) error {
	if err := syncDir(root, "."); err != nil {
		return errors.Join(ErrBatchRecovery, err)
	}
	if err := root.Remove(BatchJournalName); err != nil {
		return errors.Join(ErrBatchRecovery, err)
	}
	if err := syncDir(root, "."); err != nil {
		return errors.Join(ErrBatchCleanupUncertain, fmt.Errorf("plan %s: %s endpoint verified and synced; marker may be absent or reappear after a crash; inspect if present, otherwise verify the workspace against the original reviewed plan and retain this error: %w", planHash, state, err))
	}
	return nil
}

// BatchWorkspaceIdentity binds a snapshot to the originally observed root.
func BatchWorkspaceIdentity(name string, initial os.FileInfo) (string, error) {
	current, err := os.Lstat(name)
	if err != nil || initial == nil || !current.IsDir() || !os.SameFile(initial, current) {
		return "", errors.New("workspace identity changed during preview")
	}
	return batchWorkspaceIdentity(current)
}

func requireBatchWorkspace(root *os.Root, name, identity string) error {
	opened, err := root.Stat(".")
	if err != nil {
		return err
	}
	named, err := os.Lstat(name)
	if err != nil || !named.IsDir() || !os.SameFile(opened, named) {
		return errors.New("batch workspace name changed")
	}
	actual, err := batchWorkspaceIdentity(opened)
	if err != nil || actual != identity {
		return errors.New("batch workspace identity changed")
	}
	return nil
}

func requireBatchParent(root *os.Root, name string) error {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return errors.New("batch parent is missing or not a real directory")
		}
	}
	return nil
}

func requireBatchState(root *os.Root, name string, expected *string, mode uint32) error {
	if err := requireBatchParent(root, name); err != nil {
		return err
	}
	info, err := root.Lstat(name)
	if expected == nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return errors.New("batch target must be absent")
	}
	if err != nil || !info.Mode().IsRegular() || uint32(info.Mode().Perm()) != mode || info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 || info.Size() != int64(len(*expected)) {
		return errors.New("batch target type, mode or size changed")
	}
	if err := batchSingleLink(info); err != nil {
		return err
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("batch target changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(file, batchMaxBytes+1))
	if err != nil || string(data) != *expected {
		return errors.New("batch target content changed")
	}
	after, err := file.Stat()
	named, namedErr := root.Lstat(name)
	if err != nil || namedErr != nil || !os.SameFile(opened, after) || !os.SameFile(after, named) ||
		opened.Mode() != after.Mode() || after.Mode() != named.Mode() || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return errors.New("batch target changed during read")
	}
	return batchSingleLink(named)
}

func applyBatchEffect(ctx context.Context, root *os.Root, effect BatchEffect, stage string) error {
	if err := requireBatchState(root, effect.File, effect.Before, effect.Mode); err != nil {
		return err
	}
	if effect.After != nil {
		file, err := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		n, writeErr := io.WriteString(file, *effect.After)
		if writeErr == nil && n != len(*effect.After) {
			writeErr = io.ErrShortWrite
		}
		modeErr := file.Chmod(os.FileMode(effect.Mode))
		syncErr := file.Sync()
		closeErr := file.Close()
		if err := errors.Join(writeErr, modeErr, syncErr, closeErr); err != nil {
			return err
		}
		if err := requireBatchState(root, stage, effect.After, effect.Mode); err != nil {
			return err
		}
		if err := syncBatchDir(root, path.Dir(stage)); err != nil {
			return err
		}
	}
	if err := requireBatchState(root, effect.File, effect.Before, effect.Mode); err != nil {
		return err
	}
	if effect.After != nil {
		if err := requireBatchState(root, stage, effect.After, effect.Mode); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	switch effect.Operation {
	case tree.OperationCreate:
		// Link publishes without replacing an unexpected existing target.
		if err := root.Link(stage, effect.File); err != nil {
			return err
		}
		if err := root.Remove(stage); err != nil {
			return err
		}
	case tree.OperationModify:
		if err := root.Rename(stage, effect.File); err != nil {
			return err
		}
	case tree.OperationDelete:
		if err := root.Remove(effect.File); err != nil {
			return err
		}
	}
	if err := syncBatchDir(root, path.Dir(effect.File)); err != nil {
		return err
	}
	return requireBatchState(root, effect.File, effect.After, effect.Mode)
}

// InspectBatch never replays or repairs a transaction. Before/after
// observations are not proof of attribution to Mirage.
func InspectBatch(workspacePath string) (BatchRecoveryReport, error) {
	lock, err := acquireWorkspaceCommitLock(workspacePath)
	if err != nil {
		return BatchRecoveryReport{}, err
	}
	defer lock.Close()
	root, err := os.OpenRoot(workspacePath)
	if err != nil {
		return BatchRecoveryReport{}, err
	}
	defer root.Close()
	if err := requireBatchLock(root, lock); err != nil {
		return BatchRecoveryReport{}, err
	}
	record, err := readBatchJournal(root)
	if err != nil {
		return BatchRecoveryReport{}, err
	}
	return observeBatch(root, record), nil
}

func requireBatchLock(root *os.Root, lock *os.File) error {
	locked, err := lock.Stat()
	if err != nil {
		return err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(locked, opened) {
		return errors.New("workspace no longer matches recovery lock")
	}
	return nil
}

func readBatchJournal(root *os.Root) (batchJournal, error) {
	info, err := root.Lstat(BatchJournalName)
	if err != nil || !info.Mode().IsRegular() || info.Size() > batchRecordLimit || info.Mode().Perm() != 0o600 {
		return batchJournal{}, errors.New("batch journal missing, torn or unsupported")
	}
	if err := batchSingleLink(info); err != nil {
		return batchJournal{}, err
	}
	file, err := root.Open(BatchJournalName)
	if err != nil {
		return batchJournal{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return batchJournal{}, errors.New("batch journal changed")
	}
	var record batchJournal
	decoder := json.NewDecoder(io.LimitReader(file, batchRecordLimit+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return batchJournal{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return batchJournal{}, errors.New("trailing batch journal data")
	}
	checksum, err := batchJournalChecksum(record)
	if err != nil || record.Schema != "mirage.batch-intent/v1" || record.Checksum != checksum || validateBatchPlan(record.Plan) != nil {
		return batchJournal{}, errors.New("invalid batch journal")
	}
	current, err := root.Lstat(BatchJournalName)
	if err != nil || !os.SameFile(opened, current) || current.Mode() != opened.Mode() || current.Size() != opened.Size() || !current.ModTime().Equal(opened.ModTime()) || batchSingleLink(current) != nil {
		return batchJournal{}, errors.New("batch journal changed during read")
	}
	if record.Identity != record.Plan.WorkspaceIdentity {
		return batchJournal{}, errors.New("batch journal workspace identity mismatch")
	}
	if err := requireBatchWorkspace(root, record.Plan.Workspace, record.Identity); err != nil {
		return batchJournal{}, err
	}
	return record, nil
}

func observeBatch(root *os.Root, record batchJournal) BatchRecoveryReport {
	report := BatchRecoveryReport{PlanHash: record.Plan.PlanHash, Workspace: record.Plan.Workspace}
	for index, effect := range record.Plan.Effects {
		state := "OTHER_OR_UNAVAILABLE"
		if requireBatchState(root, effect.File, effect.Before, effect.Mode) == nil {
			state = "BEFORE_OBSERVED"
		} else if requireBatchState(root, effect.File, effect.After, effect.Mode) == nil {
			state = "AFTER_OBSERVED"
		}
		observation := BatchObservation{File: effect.File, State: state}
		stage := stageName(record.Plan, index)
		if _, err := root.Lstat(stage); !errors.Is(err, os.ErrNotExist) {
			observation.Stage = stage
		}
		report.Observations = append(report.Observations, observation)
	}
	return report
}

// ResolveBatch acknowledges a consistent observed endpoint. It never replays
// an effect, deletes staging files, or repairs an inconsistent workspace.
// The operator must explicitly select before or after and the observed plan.
func ResolveBatch(workspacePath, expectedPlan, state string) error {
	return resolveBatchWithCleanupSync(workspacePath, expectedPlan, state, syncBatchDir)
}

func resolveBatchWithCleanupSync(workspacePath, expectedPlan, state string, cleanupSync func(*os.Root, string) error) error {
	if !validBatchDigest(expectedPlan) || (state != "before" && state != "after") {
		return errors.New("resolution requires an exact plan hash and before or after state")
	}
	lock, err := acquireWorkspaceCommitLock(workspacePath)
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := os.OpenRoot(workspacePath)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := requireBatchLock(root, lock); err != nil {
		return err
	}
	record, err := readBatchJournal(root)
	if err != nil {
		return err
	}
	if record.Plan.PlanHash != expectedPlan {
		return errors.New("recovery plan changed since inspection")
	}
	want := strings.ToUpper(state) + "_OBSERVED"
	for _, observation := range observeBatch(root, record).Observations {
		if observation.State != want || observation.Stage != "" {
			return errors.New("batch state is mixed, unknown, or contains staging artifacts; preserve journal and reconcile manually")
		}
	}
	for _, effect := range record.Plan.Effects {
		expected := effect.Before
		if state == "after" {
			expected = effect.After
		}
		if expected != nil {
			file, err := root.Open(effect.File)
			if err != nil {
				return err
			}
			if err := errors.Join(file.Sync(), file.Close()); err != nil {
				return err
			}
		}
		if err := syncBatchDir(root, path.Dir(effect.File)); err != nil {
			return err
		}
	}
	current, err := readBatchJournal(root)
	if err != nil || current.Checksum != record.Checksum {
		return errors.New("recovery journal changed during resolution")
	}
	for _, observation := range observeBatch(root, current).Observations {
		if observation.State != want || observation.Stage != "" {
			return errors.New("batch state changed during resolution")
		}
	}
	return finishBatchEndpoint(root, record.Plan.PlanHash, state, cleanupSync)
}
