package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type taskHistoryEntry struct {
	Publication string `json:"publication_hash"`
	Target      string `json:"target_ref"`
	Commit      string `json:"commit_oid"`
	CapturedAt  int64  `json:"captured_at"`
	State       string `json:"recorded_state"`
}

func openTaskHistoryLedger(dir string) (*os.Root, error) {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil, errors.New("explicit absolute private task ledger required")
	}
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil || physical != dir {
		return nil, errors.New("ledger must be canonical and non-symlinked")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, errors.New("ledger must be a private directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = root.Close()
		return nil, errors.New("ledger changed during acquisition")
	}
	return root, nil
}

func readTaskHistoryFile(root *os.Root, name string, limit int64) ([]byte, error) {
	if filepath.Base(name) != name || name == "." || name == ".." {
		return nil, errors.New("invalid ledger entry name")
	}
	initial, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !initial.Mode().IsRegular() || initial.Mode().Perm() != 0o600 || initial.Size() < 0 || initial.Size() > limit {
		return nil, errors.New("unsafe ledger event")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(initial, opened) {
		return nil, errors.New("ledger event changed during acquisition")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	named, statErr := root.Lstat(name)
	if err != nil || statErr != nil || int64(len(data)) != initial.Size() || !os.SameFile(initial, named) ||
		initial.Mode() != named.Mode() || !initial.ModTime().Equal(named.ModTime()) {
		return nil, errors.New("ledger event changed during read")
	}
	return data, nil
}

func taskHistoryState(root *os.Root, plan taskPublicationPlan) (string, error) {
	prefix := "task-" + plan.Hash[7:]
	validation, err := readTaskHistoryFile(root, prefix+".validation.json", maxTaskValidationApprovalBytes)
	if errors.Is(err, os.ErrNotExist) {
		return "INTENT_ONLY", nil
	}
	if err != nil {
		return "", err
	}
	var envelope taskValidationApproval
	if err := json.Unmarshal(validation, &envelope); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(envelope)
	if err != nil || !bytes.Equal(bytes.TrimSpace(validation), canonical) || len(envelope.Token) == 0 ||
		envelope.Report.Outcome != "PASSED" || envelope.Report.PlanHash != plan.Batch.PlanHash ||
		envelope.Report.CandidateTree != plan.Tree || envelope.Report.PolicyHash != plan.PolicyHash {
		return "", errors.New("ledger validation record differs from intent")
	}
	observed, err := readTaskHistoryFile(root, prefix+".observed", 128)
	if errors.Is(err, os.ErrNotExist) {
		return "VALIDATION_RECORDED_OUTCOME_UNCERTAIN", nil
	}
	if err != nil || string(observed) != plan.Commit+"\n" {
		return "", errors.New("invalid recorded publication observation")
	}
	// Recorded local acknowledgement, not a fresh ref observation or a
	// cryptographic proof of attribution. Inspect remains read-only.
	return "ACKNOWLEDGEMENT_RECORDED", nil
}

func runTaskHistory(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("task-publication history", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("ledger", "", "private executor ledger")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: mirage task-publication history --ledger DIR")
	}
	unlock, err := lockTaskLedger(*dir)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := openTaskHistoryLedger(*dir)
	if err != nil {
		return err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := directory.ReadDir(4097)
	closeErr := directory.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return readErr
	}
	if closeErr != nil || len(entries) > 4096 {
		return errors.New("ledger enumeration exceeded bound")
	}
	result := make([]taskHistoryEntry, 0)
	seen := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "task-") || (!strings.HasSuffix(name, ".intent.json") && !strings.HasSuffix(name, ".prepared.json")) {
			continue
		}
		data, err := readTaskHistoryFile(root, name, mcpCommandOutputLimit)
		if err != nil {
			return err
		}
		plan, err := parseTaskPublication(data)
		if err != nil || (name != "task-"+plan.Hash[7:]+".intent.json" && name != "task-"+plan.Hash[7:]+".prepared.json") {
			return errors.New("corrupt task record")
		}
		if seen[plan.Hash] {
			continue
		}
		seen[plan.Hash] = true
		state, err := taskLifecycleState(root, plan)
		if err != nil {
			return err
		}
		result = append(result, taskHistoryEntry{Publication: plan.Hash, Target: plan.TargetRef, Commit: plan.Commit, CapturedAt: plan.CapturedAt, State: state})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CapturedAt == result[j].CapturedAt {
			return result[i].Publication < result[j].Publication
		}
		return result[i].CapturedAt > result[j].CapturedAt
	})
	return json.NewEncoder(stdout).Encode(result)
}
