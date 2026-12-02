//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewAgentCLICommandRunsBatchWrapperWithSpaces(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "path with spaces")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(directory, "fake-agent.cmd")
	if err := os.WriteFile(script, []byte("@echo off\r\necho %1 %2\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := newAgentCLICommand(context.Background(), script, "plugin", "list").CombinedOutput()
	if err != nil {
		t.Fatalf("run batch wrapper: %v: %s", err, output)
	}
	if got := strings.TrimSpace(string(output)); got != "plugin list" {
		t.Fatalf("batch wrapper output = %q, want %q", got, "plugin list")
	}
}
