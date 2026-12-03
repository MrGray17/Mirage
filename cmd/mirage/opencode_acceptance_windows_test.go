//go:build windows

package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt in only with an installed OpenCode client and an isolated configuration.
// This exercises the real CLI inventory, not a synthetic inventory fixture.
func TestInstalledOpenCodeRegistration(t *testing.T) {
	version := os.Getenv("MIRAGE_TEST_OPENCODE_PLUGIN_VERSION")
	if version == "" {
		t.Skip("requires an installed isolated OpenCode plugin")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	registrations, err := checkAgentRegistrations(ctx, "opencode", version)
	if err != nil || len(registrations) != 1 || !registrations[0].Registered || registrations[0].Version != version {
		t.Fatalf("actual OpenCode inventory: %+v %v", registrations, err)
	}
}
