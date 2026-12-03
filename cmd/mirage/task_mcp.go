package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/MrGray17/Mirage/internal/buildinfo"
	"github.com/MrGray17/Mirage/internal/policy"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type taskCapabilities struct {
	Schema         string `json:"schema"`
	FixedWorkspace string `json:"fixed_workspace"`
	PolicyHash     string `json:"policy_hash"`
	ApplyAvailable bool   `json:"apply_available"`
}

type taskMCPInput struct {
	Changes []batchChange `json:"changes" jsonschema:"exact bounded create, modify or delete effects"`
}

// This distinct server intentionally does not register the existing generic
// proposal tools. Neither the workspace nor policy is selectable by a client.
func newTaskPreviewServer(workspace string, operatorPolicy *policy.Policy) *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{Name: "mirage-task-preview", Version: buildinfo.Version},
		&mcp.ServerOptions{Instructions: "Experimental cooperative task preview only. Read capabilities, submit exact changes, show the complete preview to the operator, then stop. No tool grants approval or applies effects. This server does not sandbox the surrounding agent."},
	)
	closed := false
	mcp.AddTool(server, &mcp.Tool{
		Name: "mirage_task_capabilities", Description: "Discover the fixed workspace and immutable startup policy identity.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed},
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ mcpDoctorInput) (*mcp.CallToolResult, taskCapabilities, error) {
		return nil, taskCapabilities{Schema: "mirage.task-capabilities/v1", FixedWorkspace: workspace, PolicyHash: operatorPolicy.Identity()}, nil
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "mirage_preview_task", Description: "Preview a policy-bound multi-file Git candidate. No objects, refs or source files are written.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: false, OpenWorldHint: &closed},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input taskMCPInput) (*mcp.CallToolResult, taskPreview, error) {
		var output mcpLimitedBuffer
		if err := writeTaskPreview(ctx, workspace, operatorPolicy, batchRequest{Changes: input.Changes}, &output); err != nil {
			return nil, taskPreview{}, err
		}
		if output.truncated {
			return nil, taskPreview{}, errMCPOutputOverflow
		}
		var result taskPreview
		decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&result); err != nil {
			return nil, taskPreview{}, err
		}
		if result.Schema != "mirage.task-preview/v1" || result.ApplyAvailable || result.Batch.ApplyAvailable ||
			result.PolicyHash != operatorPolicy.Identity() || result.Batch.Workspace != workspace {
			return nil, taskPreview{}, errors.New("invalid fixed-scope task preview")
		}
		return nil, result, nil
	})
	return server
}
