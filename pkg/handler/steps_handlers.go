package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gomcpgo/mcp/pkg/protocol"
)

// step is one entry of run_steps. The pause pseudo-tool has only pause set.
type step struct {
	tool  string
	args  map[string]interface{}
	pause time.Duration
}

// extractSteps checks the whole list before anything runs, so a mistake in a
// late step does not waste a take.
func extractSteps(args map[string]interface{}) ([]step, error) {
	list, ok := args["steps"].([]interface{})
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("steps must be a non-empty array of {tool, arguments}")
	}
	steps := make([]step, 0, len(list))
	for i, item := range list {
		m, ok := item.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("step %d must be an object with tool and arguments", i+1)
		}
		tool, err := reqString(m, "tool")
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		stepArgs, ok := m["arguments"].(map[string]interface{})
		if !ok && m["arguments"] != nil {
			return nil, fmt.Errorf("step %d (%s): arguments must be an object", i+1, tool)
		}
		st := step{tool: tool, args: stepArgs}
		switch tool {
		case "run_steps":
			return nil, fmt.Errorf("step %d: run_steps cannot be used inside run_steps", i+1)
		case "pause":
			ms, err := optInt(stepArgs, "ms", 0)
			if err != nil {
				return nil, fmt.Errorf("step %d (pause): %w", i+1, err)
			}
			if ms <= 0 {
				return nil, fmt.Errorf("step %d (pause): ms must be a positive number of milliseconds", i+1)
			}
			st.pause = time.Duration(ms) * time.Millisecond
		}
		steps = append(steps, st)
	}
	return steps, nil
}

func (h *Handler) handleRunSteps(ctx context.Context, args map[string]interface{}) (*protocol.CallToolResponse, error) {
	steps, err := extractSteps(args)
	if err != nil {
		return errorResponse(err)
	}

	var out strings.Builder
	for i, st := range steps {
		start := time.Now()
		note, err := h.runStep(ctx, st)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			fmt.Fprintf(&out, "%d. %s FAILED after %d ms: %v\n", i+1, st.tool, elapsed, err)
			fmt.Fprintf(&out, "Stopped at step %d of %d.", i+1, len(steps))
			if sess, err := h.requireSession(); err == nil && sess.Recording() {
				out.WriteString(" A recording is still running; call stop_recording to finish it.")
			}
			return errorResponse(fmt.Errorf("%s", out.String()))
		}
		fmt.Fprintf(&out, "%d. %s ok %d ms%s\n", i+1, st.tool, elapsed, note)
	}
	return textResponse(strings.TrimSpace(out.String()))
}

// runStep runs one step. The note it returns is empty except for
// stop_recording, whose result the caller needs.
func (h *Handler) runStep(ctx context.Context, st step) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if st.pause > 0 {
		select {
		case <-time.After(st.pause):
			return "", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}

	resp, err := h.dispatch(ctx, &protocol.CallToolRequest{Name: st.tool, Arguments: st.args})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, c := range resp.Content {
		text.WriteString(c.Text)
	}
	if resp.IsError {
		return "", fmt.Errorf("%s", text.String())
	}
	if st.tool == "stop_recording" {
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(text.String())); err == nil {
			return " " + compact.String(), nil
		}
	}
	return "", nil
}
