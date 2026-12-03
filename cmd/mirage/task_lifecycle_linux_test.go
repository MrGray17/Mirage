//go:build linux

package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/runtime/gitcommit"
)

func TestTaskLifecycleRequiresRegistrationAndHonorsAbort(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockTaskLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if second, err := lockTaskLedger(dir); err == nil {
		second()
		t.Fatal("concurrent ledger lock accepted")
	}
	plan := taskPublicationPlan{Schema: "mirage.local-task-publication/v1", ExpiresAt: time.Now().Add(time.Minute).Unix()}
	pre, err := taskPublicationHash(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.TargetRef = gitcommit.TaskTargetRef(pre)
	plan.Hash, err = taskPublicationHash(plan)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := requirePreparedTask(dir, plan); err == nil {
		t.Fatal("unregistered task accepted")
	}
	prefix := "task-" + strings.TrimPrefix(plan.Hash, "sha256:")
	if err := writeTaskEvent(dir, prefix+".prepared.json", canonical); err != nil {
		t.Fatal(err)
	}
	if err := requirePreparedTask(dir, plan); err != nil {
		t.Fatal(err)
	}
	if err := writeTaskEvent(dir, prefix+".aborted", []byte(plan.Hash+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := requirePreparedTask(dir, plan); err == nil {
		t.Fatal("aborted task accepted")
	}
	if err := writeTaskEvent(dir, prefix+".intent.json", canonical); err != nil {
		t.Fatal(err)
	}
	store, err := openTaskHistoryLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := taskLifecycleState(store, plan); err == nil {
		t.Fatal("conflicting abort and intent accepted")
	}
}
