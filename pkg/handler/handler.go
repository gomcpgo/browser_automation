package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

// SessionSource supplies the session that tool calls act on. It lets another
// server own the browser (for example persistent, attachable profiles) while
// reusing every page-level tool here. Current returns an error, mentioning
// what to call, when there is no session.
type SessionSource interface {
	Current() (*browser.Session, error)
}

// Handler implements the MCP protocol for browser automation. It either owns
// the one persistent browser, whose current tab every tool call acts on (New),
// or asks a SessionSource for the session (NewWithSource).
type Handler struct {
	mu         sync.Mutex
	browser    *browser.Browser
	chromePath string
	source     SessionSource
	dispatch   func(context.Context, *protocol.CallToolRequest) (*protocol.CallToolResponse, error)
}

// New creates a handler with no session started yet. An empty chromePath lets
// rod auto-detect the browser.
func New(chromePath string) *Handler {
	h := &Handler{chromePath: chromePath}
	h.dispatch = h.CallTool
	return h
}

// NewWithSource creates a handler whose session comes from src. start_session
// and close_session are then the host's job; calling them here fails.
func NewWithSource(src SessionSource) *Handler {
	h := &Handler{source: src}
	h.dispatch = h.CallTool
	return h
}

// SetStepDispatch makes run_steps call tools through the host server, so the
// host's own tools can be steps too.
func (h *Handler) SetStepDispatch(call func(context.Context, *protocol.CallToolRequest) (*protocol.CallToolResponse, error)) {
	h.dispatch = call
}

// ListTools returns the available tools.
func (h *Handler) ListTools(ctx context.Context) (*protocol.ListToolsResponse, error) {
	return &protocol.ListToolsResponse{Tools: h.GetTools()}, nil
}

// CallTool dispatches a tool call.
func (h *Handler) CallTool(ctx context.Context, req *protocol.CallToolRequest) (*protocol.CallToolResponse, error) {
	args := req.Arguments
	if args == nil {
		args = map[string]interface{}{}
	}

	switch req.Name {
	case "start_session":
		if h.source != nil {
			return errorResponse(fmt.Errorf("start_session is managed by the host server"))
		}
		return h.handleStartSession(args)
	case "close_session":
		if h.source != nil {
			return errorResponse(fmt.Errorf("close_session is managed by the host server"))
		}
		return h.handleCloseSession()
	case "list_tabs":
		return h.handleListTabs()
	case "new_tab":
		return h.handleNewTab(args)
	case "switch_tab":
		return h.handleSwitchTab(args)
	case "close_tab":
		return h.handleCloseTab(args)
	case "navigate":
		return h.handleNavigate(args)
	case "resize":
		return h.handleResize(args)
	case "snapshot":
		return h.handleSnapshot(args)
	case "get_element":
		return h.handleGetElement(args)
	case "click":
		return h.handleClick(args)
	case "drag":
		return h.handleDrag(args)
	case "type_text":
		return h.handleTypeText(ctx, args)
	case "insert_text":
		return h.handleInsertText(args)
	case "find":
		return h.handleFind(args)
	case "select_option":
		return h.handleSelectOption(args)
	case "press_key":
		return h.handlePressKey(args)
	case "hover":
		return h.handleHover(args)
	case "scroll":
		return h.handleScroll(args)
	case "wait_for":
		return h.handleWaitFor(ctx, args)
	case "get_console":
		return h.handleGetConsole(args)
	case "get_requests":
		return h.handleGetRequests(args)
	case "intercept_requests":
		return h.handleInterceptRequests(args)
	case "clear_intercepts":
		return h.handleClearIntercepts()
	case "evaluate":
		return h.handleEvaluate(args)
	case "screenshot":
		return h.handleScreenshot(args)
	case "start_recording":
		return h.handleStartRecording(args)
	case "stop_recording":
		return h.handleStopRecording()
	case "run_steps":
		return h.handleRunSteps(ctx, args)
	}

	return nil, fmt.Errorf("unknown tool: %s", req.Name)
}

// requireSession returns the active session or an explanatory error.
func (h *Handler) requireSession() (*browser.Session, error) {
	if h.source != nil {
		return h.source.Current()
	}

	b, err := h.requireBrowser()
	if err != nil {
		return nil, err
	}
	return b.Current()
}

// requireBrowser returns the browser of the session, whose tabs this handler
// manages. With a SessionSource the tabs are the host's.
func (h *Handler) requireBrowser() (*browser.Browser, error) {
	if h.source != nil {
		return nil, fmt.Errorf("tabs are managed by the host server")
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.browser == nil {
		return nil, fmt.Errorf("no browser session; call start_session first")
	}
	return h.browser, nil
}

// Shutdown closes the session if one is open.
func (h *Handler) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.browser != nil {
		h.browser.Close()
		h.browser = nil
	}
}

func jsonResponse(v interface{}) (*protocol.CallToolResponse, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return errorResponse(fmt.Errorf("failed to encode response: %w", err))
	}
	return textResponse(string(data))
}

func textResponse(text string) (*protocol.CallToolResponse, error) {
	return &protocol.CallToolResponse{
		Content: []protocol.ToolContent{{Type: "text", Text: text}},
	}, nil
}

func errorResponse(err error) (*protocol.CallToolResponse, error) {
	return &protocol.CallToolResponse{
		IsError: true,
		Content: []protocol.ToolContent{{Type: "text", Text: err.Error()}},
	}, nil
}
