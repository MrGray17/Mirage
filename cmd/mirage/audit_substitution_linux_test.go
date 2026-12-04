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

func TestAuditSelfHashedPlanSubstitution(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("before\n"), 0644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("-c", "user.name=Audit", "-c", "user.email=audit@example.invalid", "commit", "-m", "fixture")
	policy := filepath.Join(external, "policy.json")
	if err := os.WriteFile(policy, []byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/a.txt"],"write_deny":[],"max_authority_seconds":600}`), 0600); err != nil {
		t.Fatal(err)
	}
	text := "after\n"
	request := batchRequest{Changes: []batchChange{{Operation: tree.OperationModify, File: "a.txt", Content: &text}}}
	raw, _ := json.Marshal(request)
	requestPath := filepath.Join(external, "request.json")
	if err := os.WriteFile(requestPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	prepared, err := prepareTaskPublication(context.Background(), root, policy, request, time.Now().UTC().Truncate(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(*taskPublicationPlan){
		"policy":        func(p *taskPublicationPlan) { p.PolicyHash = "sha256:" + strings.Repeat("1", 64) },
		"expiry":        func(p *taskPublicationPlan) { p.ExpiresAt += 3600 },
		"workspace":     func(p *taskPublicationPlan) { p.WorkspaceIdentity += "x" },
		"git-directory": func(p *taskPublicationPlan) { p.GitIdentity += "x" },
		"repository":    func(p *taskPublicationPlan) { p.Repository += "x" },
		"tree":          func(p *taskPublicationPlan) { p.Tree = strings.Repeat("1", 40) },
		"commit":        func(p *taskPublicationPlan) { p.Commit = strings.Repeat("1", 40) },
		"base":          func(p *taskPublicationPlan) { p.BaseCommit = strings.Repeat("1", 40) },
		"base-ref":      func(p *taskPublicationPlan) { p.BaseRef = "refs/heads/other" },
		"batch-hash":    func(p *taskPublicationPlan) { p.Batch.PlanHash += "x" },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			forged := prepared.plan
			mutate(&forged)
			forged.TargetRef = ""
			pre, _ := taskPublicationHash(forged)
			forged.TargetRef = gitcommit.TaskTargetRef(pre)
			forged.Hash, _ = taskPublicationHash(forged)
			data, _ := json.Marshal(forged)
			if _, err := parseTaskPublication(data); err != nil {
				t.Fatal("self-hashed data should parse", err)
			}
			planPath := filepath.Join(external, "forged-"+name+".json")
			if err := os.WriteFile(planPath, data, 0600); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			err := runTaskPublication([]string{"publish", "--workspace", root, "--policy", policy, "--request", requestPath, "--plan", planPath}, &output, &output)
			if err == nil || !strings.Contains(err.Error(), "saved task differs from current trusted reconstruction") {
				t.Fatalf("forgery not rejected at reconstruction: %v", err)
			}
		})
	}
}
