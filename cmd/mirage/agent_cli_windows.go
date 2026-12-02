//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// newAgentCLICommand supports native executables and Windows batch wrappers
// commonly installed by Node-based coding-agent CLIs. Arguments are fixed
// internal plugin-list commands, never user-provided shell input.
func newAgentCLICommand(ctx context.Context, executable string, args ...string) *exec.Cmd {
	extension := strings.ToLower(filepath.Ext(executable))
	if extension != ".cmd" && extension != ".bat" {
		return exec.CommandContext(ctx, executable, args...)
	}
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	commandLine := `"` + comspec + `" /d /s /c ""` + executable + `" ` + strings.Join(args, " ") + `"`
	command := exec.CommandContext(ctx, comspec)
	command.Args = nil
	command.SysProcAttr = &syscall.SysProcAttr{CmdLine: commandLine}
	return command
}
