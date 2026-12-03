package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	hostileruntime "github.com/MrGray17/Mirage/internal/runtime"
)

const maxTaskValidationApprovalBytes = 16 << 10

type taskValidationApproval struct {
	Report hostileruntime.BatchValidationReport `json:"validation"`
	Token  []byte                               `json:"token"`
}

func taskValidatedHash(plan taskPublicationPlan, report hostileruntime.BatchValidationReport, recipe hostileruntime.BatchValidationRecipe) (string, error) {
	if recipe.PolicyHash != plan.PolicyHash || recipe.ExpectedTree != plan.Tree {
		return "", errors.New("validation scope differs from publication scope")
	}
	if err := hostileruntime.VerifyGitValidationEvidence(report, plan.Batch.PlanHash, recipe); err != nil {
		return "", err
	}
	data, err := json.Marshal(struct {
		Publication string `json:"publication_hash"`
		Validation  string `json:"validation_hash"`
	}{plan.Hash, report.ReportHash})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.validated-task-publication/v1\x00"), data...))), nil
}

func parseTaskValidationApproval(data []byte, plan taskPublicationPlan, recipe hostileruntime.BatchValidationRecipe) (taskValidationApproval, string, error) {
	var result taskValidationApproval
	if len(data) == 0 || len(data) > maxTaskValidationApprovalBytes {
		return result, "", errors.New("missing or oversized validated approval")
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, "", err
	}
	canonical, err := json.Marshal(result)
	if err != nil || !bytes.Equal(bytes.TrimSpace(data), canonical) || len(result.Token) == 0 {
		return result, "", errors.New("validated approval must be canonical JSON")
	}
	hash, err := taskValidatedHash(plan, result.Report, recipe)
	return result, hash, err
}
