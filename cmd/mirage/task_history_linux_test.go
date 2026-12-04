//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

func TestTaskInverseRestoresExactTreeAndRefusesStaleHEAD(t *testing.T) {
	root := t.TempDir()
	policy := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policy, []byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/a.txt","/workspace/b.txt","/workspace/c.txt"],"write_deny":[],"max_authority_seconds":600}`), 0o600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		command := exec.Command("git", append([]string{"--no-optional-locks", "-C", root}, args...)...)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	git("init", "-b", "main")
	for name, value := range map[string]string{"a.txt": "old\n", "b.txt": "removed\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "base")
	baseTree := git("rev-parse", "HEAD^{tree}")
	ctx := context.Background()
	prepared, err := prepareTaskPublication(ctx, root, policy, batchRequest{Changes: []batchChange{
		{Operation: tree.OperationModify, File: "a.txt", Content: batchContent("new\n")},
		{Operation: tree.OperationDelete, File: "b.txt"},
		{Operation: tree.OperationCreate, File: "c.txt", Content: batchContent("created\n")},
	}}, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the low-level create-only executor with synthetic authority.
	if err := gitcommit.PublishLocalTask(ctx, prepared.repository, prepared.batch.PlanHash, prepared.artifact, prepared.plan.TargetRef,
		func() error { return nil }, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := deriveTaskRevertRequest(ctx, root, policy, prepared.plan); err == nil {
		t.Fatal("inverse accepted on wrong branch")
	}
	git("checkout", strings.TrimPrefix(prepared.plan.TargetRef, "refs/heads/"))
	inverse, err := deriveTaskRevertRequest(ctx, root, policy, prepared.plan)
	if err != nil {
		t.Fatal(err)
	}
	reverse, err := prepareTaskPublication(ctx, root, policy, inverse, time.Now().UTC().Truncate(time.Second))
	if err != nil || reverse.plan.Tree != baseTree {
		t.Fatalf("inverse tree mismatch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("developer work"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := deriveTaskRevertRequest(ctx, root, policy, prepared.plan); err == nil {
		t.Fatal("dirty inverse accepted")
	}
}

func TestTaskHistoryDistinguishesIntentAndRecordedObservation(t *testing.T) {
	ledger := t.TempDir()
	if err := os.Chmod(ledger, 0o700); err != nil {
		t.Fatal(err)
	}
	hash := "sha256:" + strings.Repeat("a", 64)
	plan := taskPublicationPlan{Schema: "mirage.local-task-publication/v1", Tree: strings.Repeat("b", 40), Commit: strings.Repeat("c", 40), PolicyHash: hash, Batch: batchPreview{PlanHash: hash}}
	pre, err := taskPublicationHash(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.TargetRef = gitcommit.TaskTargetRef(pre)
	plan.Hash, err = taskPublicationHash(plan)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "task-" + plan.Hash[7:]
	if err := writeTaskEvent(ledger, prefix+".intent.json", data); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runTaskHistory([]string{"--ledger", ledger}, &out, &out); err != nil || !strings.Contains(out.String(), "INTENT_ONLY") {
		t.Fatalf("history: %s %v", out.String(), err)
	}
	if err := writeTaskEvent(ledger, prefix+".validation.json", []byte("torn")); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := runTaskHistory([]string{"--ledger", ledger}, &out, &out); err == nil {
		t.Fatal("corrupt validation record accepted")
	}
}
