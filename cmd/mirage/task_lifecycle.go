package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"time"
)

// Lifecycle records are create-only. All lifecycle mutations and the entire
// publication attempt use the same executor-owned ledger lock. No agent
// tool can access this operator interface through the task-only MCP server.
func runTaskLifecycle(mode string, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("task-publication "+mode, flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace", "", "trusted workspace")
	ledger := flags.String("ledger", "", "private executor ledger")
	planPath := flags.String("plan", "", "canonical prepared publication plan")
	policy := flags.String("policy", "", "trusted policy (required for begin)")
	requestPath := flags.String("request", "", "batch request (required for begin)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || *root == "" || *ledger == "" || *planPath == "" {
		return errors.New("explicit workspace, ledger and plan required")
	}
	fixed, err := resolveMCPWorkspace(*root)
	if err != nil {
		return err
	}
	planName, err := protectedBatchPath(fixed, *planPath, false)
	if err != nil {
		return err
	}
	data, err := readBoundedRegular(planName, mcpCommandOutputLimit)
	if err != nil {
		return err
	}
	plan, err := parseTaskPublication(data)
	if err != nil || plan.Batch.Workspace != fixed {
		return errors.New("invalid lifecycle plan or workspace mismatch")
	}
	dir, err := protectedBatchPath(fixed, *ledger, false)
	if err != nil {
		return err
	}
	unlock, err := lockTaskLedger(dir)
	if err != nil {
		return err
	}
	defer unlock()
	store, err := openTaskHistoryLedger(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	state, err := taskLifecycleState(store, plan)
	if err != nil {
		return err
	}
	prefix := "task-" + plan.Hash[7:]
	switch mode {
	case "begin":
		if state != "UNREGISTERED" || *policy == "" || *requestPath == "" {
			return errors.New("begin requires an unregistered task, trusted policy and request")
		}
		requestFile, err := protectedBatchPath(fixed, *requestPath, false)
		if err != nil {
			return err
		}
		raw, err := readBoundedRegular(requestFile, mcpCommandOutputLimit)
		if err != nil {
			return err
		}
		request, err := readBatchRequest(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		prepared, err := prepareTaskPublication(context.Background(), fixed, *policy, request, time.Unix(plan.CapturedAt, 0).UTC())
		if err != nil || prepared.plan.Hash != plan.Hash {
			return errors.New("registered plan differs from trusted reconstruction")
		}
		canonical, err := json.Marshal(prepared.plan)
		if err != nil {
			return err
		}
		if err := writeTaskEvent(dir, prefix+".prepared.json", canonical); err != nil {
			return err
		}
		state = "PREPARED"
	case "abort":
		if state != "PREPARED" && state != "EXPIRED" {
			return errors.New("only a prepared or expired unpublished task can be aborted")
		}
		if err := writeTaskEvent(dir, prefix+".aborted", []byte(plan.Hash+"\n")); err != nil {
			return err
		}
		state = "ABORTED"
	case "status":
	default:
		return errors.New("unknown task lifecycle action")
	}
	return json.NewEncoder(stdout).Encode(map[string]string{"publication_hash": plan.Hash, "recorded_state": state})
}

func requirePreparedTask(dir string, plan taskPublicationPlan) error {
	store, err := openTaskHistoryLedger(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	state, err := taskLifecycleState(store, plan)
	if err != nil {
		return err
	}
	if state != "PREPARED" {
		return errors.New("publication requires a registered, unexpired, non-aborted task with no prior intent")
	}
	return nil
}

func taskLifecycleState(store *os.Root, plan taskPublicationPlan) (string, error) {
	prefix := "task-" + plan.Hash[7:]
	canonical, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	read := func(suffix string, limit int64) ([]byte, bool, error) {
		data, err := readTaskHistoryFile(store, prefix+suffix, limit)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return data, err == nil, err
	}
	prepared, registered, err := read(".prepared.json", mcpCommandOutputLimit)
	if err != nil || (registered && !bytes.Equal(prepared, canonical)) {
		return "", errors.New("prepared task record is unreadable or differs from plan")
	}
	aborted, hasAbort, err := read(".aborted", 128)
	if err != nil || (hasAbort && string(aborted) != plan.Hash+"\n") {
		return "", errors.New("invalid abort record")
	}
	intent, hasIntent, err := read(".intent.json", mcpCommandOutputLimit)
	if err != nil || (hasIntent && !bytes.Equal(intent, canonical)) {
		return "", errors.New("invalid publication intent")
	}
	if hasAbort && (!registered || hasIntent) {
		return "", errors.New("conflicting task lifecycle records; manual inspection required")
	}
	if hasIntent {
		// Preserve inspection of older retained intents even when they predate
		// lifecycle registration. They cannot acquire new authority.
		return taskHistoryState(store, plan)
	}
	for _, suffix := range []string{".observed", ".validation.json"} {
		if _, err := store.Lstat(prefix + suffix); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("publication evidence exists without intent")
		}
	}
	if !registered {
		return "UNREGISTERED", nil
	}
	if hasAbort {
		return "ABORTED", nil
	}
	if time.Now().Unix() >= plan.ExpiresAt {
		return "EXPIRED", nil
	}
	return "PREPARED", nil
}
