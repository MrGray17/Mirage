package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ValidateGitRecipe checks the narrow trusted validation configuration used
// by the signer and executor. The Docker launcher independently enforces its
// own image, command and sandbox constraints.
func ValidateGitRecipe(recipe BatchValidationRecipe) error {
	tree, err := hex.DecodeString(recipe.ExpectedTree)
	if err != nil || len(tree) != 20 || hex.EncodeToString(tree) != recipe.ExpectedTree ||
		!validBatchDigest(recipe.PolicyHash) || recipe.Timeout < time.Second || recipe.Timeout > 5*time.Minute ||
		len(recipe.Command) == 0 || len(recipe.Command) > 128 || !strings.HasPrefix(recipe.Command[0], "/") {
		return errors.New("invalid Git validation recipe")
	}
	for _, image := range []string{recipe.Image, recipe.HelperImage} {
		name, digest, ok := strings.Cut(image, "@")
		if !ok || name == "" || strings.ContainsAny(name, " \t\r\n\x00") || !validBatchDigest(digest) {
			return errors.New("validation images must be digest-pinned")
		}
	}
	total := 0
	for _, arg := range recipe.Command {
		if arg == "" || strings.ContainsRune(arg, 0) || len(arg) > 64<<10-total {
			return errors.New("invalid validation argv")
		}
		total += len(arg)
	}
	return nil
}

// VerifyGitValidationEvidence proves scope and integrity only. Authenticity
// requires a signature under an independently trusted key.
func VerifyGitValidationEvidence(report BatchValidationReport, planHash string, recipe BatchValidationRecipe) error {
	if err := ValidateGitRecipe(recipe); err != nil {
		return err
	}
	data, err := json.Marshal(recipe)
	if err != nil {
		return err
	}
	recipeHash := fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.validation-recipe/v1\x00"), data...)))
	unsigned := report
	unsigned.ReportHash = ""
	data, err = json.Marshal(unsigned)
	if err != nil {
		return err
	}
	reportHash := fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte("mirage.batch-validation/v1\x00"), data...)))
	if !validBatchDigest(planHash) || report.Schema != "mirage.batch-validation/v1" || report.Outcome != "PASSED" ||
		report.ApplyAvailable || report.PlanHash != planHash || report.PolicyHash != recipe.PolicyHash ||
		report.CandidateTree != recipe.ExpectedTree || report.RecipeHash != recipeHash ||
		!validBatchDigest(report.SnapshotHash) || !validBatchDigest(report.SandboxIdentity) || report.ReportHash != reportHash {
		return errors.New("validation evidence differs from exact plan or trusted recipe")
	}
	return nil
}
