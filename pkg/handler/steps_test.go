package handler

import (
	"context"
	"strings"
	"testing"

	"github.com/gomcpgo/mcp/pkg/protocol"
)

func TestExtractStepsRejectsBadLists(t *testing.T) {
	one := func(tool string, args interface{}) map[string]interface{} {
		return map[string]interface{}{"steps": []interface{}{map[string]interface{}{"tool": tool, "arguments": args}}}
	}
	for name, tc := range map[string]struct {
		args map[string]interface{}
		want string
	}{
		"missing":    {map[string]interface{}{}, "non-empty array"},
		"nested":     {one("run_steps", nil), "cannot be used inside"},
		"no tool":    {one("", nil), "step 1"},
		"pause zero": {one("pause", map[string]interface{}{}), "positive number"},
		"bad args":   {one("click", "#x"), "must be an object"},
	} {
		if _, err := extractSteps(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected %q, got %v", name, tc.want, err)
		}
	}
}

func TestRunStepsUsesTheHostDispatch(t *testing.T) {
	h := New("")
	var called []string
	h.SetStepDispatch(func(ctx context.Context, req *protocol.CallToolRequest) (*protocol.CallToolResponse, error) {
		called = append(called, req.Name)
		return textResponse("done")
	})
	resp, err := h.CallTool(context.Background(), &protocol.CallToolRequest{Name: "run_steps", Arguments: map[string]interface{}{
		"steps": []interface{}{map[string]interface{}{"tool": "switch_tab"}, map[string]interface{}{"tool": "click"}},
	}})
	if err != nil || resp.IsError {
		t.Fatalf("run_steps failed: %v %+v", err, resp)
	}
	if strings.Join(called, ",") != "switch_tab,click" {
		t.Fatalf("host got %v", called)
	}
}

func TestRunStepsStopsWhenCancelled(t *testing.T) {
	h := New("")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, _ := h.CallTool(ctx, &protocol.CallToolRequest{Name: "run_steps", Arguments: map[string]interface{}{
		"steps": []interface{}{map[string]interface{}{"tool": "pause", "arguments": map[string]interface{}{"ms": float64(60000)}}},
	}})
	if !resp.IsError {
		t.Fatal("expected the cancelled call to fail")
	}
}
