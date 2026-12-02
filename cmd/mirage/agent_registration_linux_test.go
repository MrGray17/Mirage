//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentRegistrationCommandAndVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, fixture := range []struct {
		name string
		args string
		json string
	}{
		{"codex", "plugin list --marketplace mirage-marketplace --json", "{\"installed\":[{\"pluginId\":\"mirage@mirage-marketplace\",\"enabled\":true,\"version\":\"1.4.4\"}]}"},
		{"claude", "plugin list --json", "[{\"id\":\"mirage@mirage-marketplace\",\"enabled\":true,\"version\":\"1.4.4\"}]"},
		{"opencode", "plugin list", "mirage enabled github:MrGray17/Mirage#v1.4.4::path:integrations/opencode-plugin"},
	} {
		script := "#!/bin/sh\n[ \"$*\" = '" + fixture.args + "' ] || exit 2\nprintf '%s\\n' '" + fixture.json + "'\n"
		if err := os.WriteFile(filepath.Join(dir, fixture.name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	registrations, err := checkAgentRegistrations(context.Background(), "auto", "1.4.4")
	if err != nil || len(registrations) != 3 {
		t.Fatalf("auto registration = %+v, %v", registrations, err)
	}
	for _, registration := range registrations {
		if !registration.Registered || registration.Version != "1.4.4" {
			t.Fatalf("unexpected registration: %+v", registration)
		}
	}
	if _, err := checkAgentRegistrations(context.Background(), "codex", "1.4.5"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("version mismatch not rejected: %v", err)
	}
}
