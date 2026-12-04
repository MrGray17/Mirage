package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/approval"
	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

func testValidationDigest(domain string, value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte(domain+"\x00"), data...)))
}

func TestValidatedApprovalRejectsLegacyAndTamperedEvidence(t *testing.T) {
	hash := "sha256:" + strings.Repeat("a", 64)
	tree := strings.Repeat("b", 40)
	plan := taskPublicationPlan{Hash: hash, PolicyHash: hash, Tree: tree, Batch: batchPreview{PlanHash: hash}}
	recipe := hostileruntime.BatchValidationRecipe{
		Image: "test@" + hash, HelperImage: "helper@" + hash, Command: []string{"/bin/true"},
		Timeout: time.Minute, PolicyHash: hash, ExpectedTree: tree,
	}
	report := hostileruntime.BatchValidationReport{
		Schema: "mirage.batch-validation/v1", Outcome: "PASSED", PlanHash: hash, PolicyHash: hash,
		SnapshotHash: hash, CandidateTree: tree, SandboxIdentity: hash,
		RecipeHash: testValidationDigest("mirage.validation-recipe/v1", recipe),
	}
	report.ReportHash = testValidationDigest("mirage.batch-validation/v1", report)
	bound, err := taskValidatedHash(plan, report, recipe)
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token, err := approval.Sign(bound, private, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(taskValidationApproval{Report: report, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	got, expected, err := parseTaskValidationApproval(encoded, plan, recipe)
	if err != nil || expected != bound {
		t.Fatalf("valid envelope rejected: %v", err)
	}
	if _, err := approval.Verify(got.Token, public, expected, now); err != nil {
		t.Fatal(err)
	}
	legacy, err := approval.Sign(plan.Hash, private, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseTaskValidationApproval(legacy, plan, recipe); err == nil {
		t.Fatal("legacy unvalidated approval accepted")
	}
	changedRecipe := recipe
	changedRecipe.Command = []string{"/bin/false"}
	if _, _, err := parseTaskValidationApproval(encoded, plan, changedRecipe); err == nil {
		t.Fatal("different trusted command accepted")
	}
	changedPlan := plan
	changedPlan.Tree = strings.Repeat("c", 40)
	if _, _, err := parseTaskValidationApproval(encoded, changedPlan, recipe); err == nil {
		t.Fatal("different tree accepted")
	}
	// A self-hash is not authentication: recomputing a tampered report must
	// not preserve the original trusted approval.
	report.SnapshotHash = "sha256:" + strings.Repeat("d", 64)
	report.ReportHash = ""
	report.ReportHash = testValidationDigest("mirage.batch-validation/v1", report)
	encoded, err = json.Marshal(taskValidationApproval{Report: report, Token: token})
	if err != nil {
		t.Fatal(err)
	}
	got, expected, err = parseTaskValidationApproval(encoded, plan, recipe)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := approval.Verify(got.Token, public, expected, now); err == nil {
		t.Fatal("tampered report retained approval")
	}
}
