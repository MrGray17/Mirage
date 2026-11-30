package main

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/MrGray17/Mirage/internal/runtime/tree"
)

type editReview struct {
	input               *bufio.Reader
	resource            string
	expectedAfterDigest string
}

func validSHA256Digest(value string) bool {
	if len(value) != len("sha256:")+64 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, character := range value[len("sha256:"):] {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

// confirmVerifiedEdit displays only the frozen, reconciled mutation. Quoting
// every line prevents model-controlled terminal escapes from reaching the UI.
func confirmVerifiedEdit(review *editReview, writer io.Writer, baseline *tree.Snapshot, plan *tree.Plan) (bool, error) {
	if review == nil || review.input == nil || baseline == nil || plan == nil {
		return false, errors.New("verified edit review is unavailable")
	}
	mutations := plan.Mutations()
	if len(mutations) != 1 || mutations[0].Operation != tree.OperationModify || mutations[0].Resource != review.resource ||
		mutations[0].BeforeKind != tree.KindFile || mutations[0].AfterKind != tree.KindFile || mutations[0].BeforeMode != mutations[0].AfterMode {
		return false, errors.New("verified edit review requires one regular-file content change")
	}
	mutation := mutations[0]
	var before []byte
	found := false
	for _, entry := range baseline.Entries() {
		if entry.Resource == review.resource {
			if entry.Kind != tree.KindFile || entry.Mode != mutation.BeforeMode || entry.Digest != mutation.BeforeDigest {
				return false, errors.New("verified edit baseline does not match the proposed change")
			}
			before = entry.Content()
			found = true
			break
		}
	}
	if !found {
		return false, errors.New("verified edit baseline file is missing")
	}
	after := mutation.Content()
	beforeHash := sha256.Sum256(before)
	afterHash := sha256.Sum256(after)
	if mutation.BeforeDigest != fmt.Sprintf("sha256:%x", beforeHash) || mutation.AfterDigest != fmt.Sprintf("sha256:%x", afterHash) {
		return false, errors.New("verified edit content digest mismatch")
	}
	oldLines, newLines := splitReviewLines(before), splitReviewLines(after)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix && oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}
	var preview strings.Builder
	fmt.Fprintf(&preview, "\nVerified change for %s (plan %s):\n", strconv.Quote(review.resource), plan.Hash())
	fmt.Fprintf(&preview, "Before: %s\nAfter:  %s\n", mutation.BeforeDigest, mutation.AfterDigest)
	fmt.Fprintf(&preview, "Unchanged lines before: %d\n", prefix)
	for _, line := range oldLines[prefix : len(oldLines)-suffix] {
		fmt.Fprintf(&preview, "- %s\n", strconv.Quote(line))
	}
	for _, line := range newLines[prefix : len(newLines)-suffix] {
		fmt.Fprintf(&preview, "+ %s\n", strconv.Quote(line))
	}
	fmt.Fprintf(&preview, "Unchanged lines after: %d\nApply this verified change? [y/N] ", suffix)
	shown, writeErr := io.WriteString(writer, preview.String())
	if writeErr != nil {
		return false, fmt.Errorf("display verified edit: %w", writeErr)
	}
	if shown != preview.Len() {
		return false, errors.New("display verified edit: incomplete output")
	}
	answer, err := review.input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("read verified edit confirmation: %w", err)
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func splitReviewLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(content), "\n")
	if lines[len(lines)-1] == "" {
		return lines[:len(lines)-1]
	}
	return lines
}
