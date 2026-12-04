package main

import (
	"context"
	"testing"

	"github.com/MrGray17/Mirage/internal/policy"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTaskOnlyMCPExposesNoAlternativeApplyOrPreviewTools(t *testing.T) {
	p, err := policy.Parse([]byte(`{"version":"mirage.write-policy/v1","write_allow":["/workspace/a.txt"],"write_deny":["/workspace/b.txt"],"max_authority_seconds":60}`))
	if err != nil {
		t.Fatal(err)
	}
	session := connectMCPTestClient(t, newTaskPreviewServer(t.TempDir(), p))
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 2 || tools.Tools[0].Name != "mirage_preview_task" || tools.Tools[1].Name != "mirage_task_capabilities" {
		t.Fatalf("unexpected task tools: %#v", tools.Tools)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatal("task tool not marked read-only")
		}
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "mirage_preview_task", Arguments: map[string]any{
			"changes": []map[string]any{{"operation": "CREATE", "file": "b.txt", "content": "denied"}},
		},
	})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatal("denied task returned success")
	}
}
