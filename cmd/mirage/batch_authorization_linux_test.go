//go:build linux

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MrGray17/Mirage/internal/approval"
)

func TestAuthorizedBatchAppliesOnlyExactPlanAndConsumesApproval(t *testing.T) {
	root := batchFixture(t)
	ledger := t.TempDir()
	if err := os.Chmod(ledger, 0o700); err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	request, err := readBatchRequest(strings.NewReader(batchReviewFixture))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := previewBatch(context.Background(), root, request)
	if err != nil {
		t.Fatal(err)
	}
	token, err := approval.Sign(preview.PlanHash, private, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(batchReviewFixture, "created", "unapproved", 1)
	if _, err := applyAuthorizedBatch(context.Background(), root, strings.NewReader(changed), token, public, ledger); err == nil {
		t.Fatal("accepted changed proposal")
	}
	if _, err := applyAuthorizedBatch(context.Background(), root, strings.NewReader(batchReviewFixture), token, public, ledger); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"a.txt": "old\n", "b.txt": "delete\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(root, "c.txt")); err != nil {
		t.Fatal(err)
	}
	restored, err := previewBatch(context.Background(), root, request)
	if err != nil || restored.PlanHash != preview.PlanHash {
		t.Fatalf("fixture did not restore the same baseline: %v %v", restored, err)
	}
	if _, err := applyAuthorizedBatch(context.Background(), root, strings.NewReader(batchReviewFixture), token, public, ledger); err == nil {
		t.Fatal("replayed approval")
	}
	if _, err := os.Stat(filepath.Join(root, "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("replay modified workspace")
	}
}
