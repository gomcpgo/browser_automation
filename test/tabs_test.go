package test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	mcpHandler "github.com/gomcpgo/browser_automation/pkg/handler"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

type browserSession = browser.Session

type tabInfo struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Current bool   `json:"current"`
}

func listTabs(t *testing.T, h *mcpHandler.Handler) []tabInfo {
	t.Helper()
	var tabs []tabInfo
	text := call(t, h, "list_tabs", nil)
	if err := json.Unmarshal([]byte(text), &tabs); err != nil {
		t.Fatalf("expected a list of tabs, got %s", text)
	}
	return tabs
}

// waitTabs waits until the browser has n tabs: one opened by the page shows up
// a moment after the click.
func waitTabs(t *testing.T, h *mcpHandler.Handler, n int) []tabInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tabs := listTabs(t, h)
		if len(tabs) == n {
			return tabs
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %d tabs, got %v", n, tabs)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func currentID(t *testing.T, tabs []tabInfo) int {
	t.Helper()
	id := 0
	for _, tab := range tabs {
		if tab.Current {
			if id != 0 {
				t.Fatalf("more than one current tab: %v", tabs)
			}
			id = tab.ID
		}
	}
	return id
}

// TestTabsKeepTheirOwnState covers two windows on the same app: each tab keeps
// its page, its console and its requests.
func TestTabsKeepTheirOwnState(t *testing.T) {
	h, base := setup(t)
	if tabs := listTabs(t, h); len(tabs) != 1 || !tabs[0].Current || tabs[0].Title != "Browser Automation Fixture" {
		t.Fatalf("a session starts with one current tab: %v", tabs)
	}
	first := listTabs(t, h)[0].ID

	second := decode(t, call(t, h, "new_tab", map[string]interface{}{"url": base + "/controls.html"}))
	if second["title"] != "Controls Fixture" || second["current"] != true {
		t.Fatalf("new_tab should open the page and make it current: %v", second)
	}
	if got := evalJS(t, h, "document.title + ' ' + window.innerWidth"); got != "Controls Fixture 1200" {
		t.Fatalf("tools should act on the new tab, at the size of the session, got %q", got)
	}
	call(t, h, "select_option", map[string]interface{}{"selector": "#model", "value": "fast-1"})
	if out := call(t, h, "get_console", map[string]interface{}{"pattern": "status changed"}); !strings.Contains(out, "no console messages") {
		t.Fatalf("the new tab must not show the console of the first: %s", out)
	}

	call(t, h, "switch_tab", map[string]interface{}{"id": float64(first)})
	if got := evalJS(t, h, "document.title"); got != "Browser Automation Fixture" {
		t.Fatalf("after switching back, tools should act on the first tab, got %q", got)
	}
	call(t, h, "wait_for", map[string]interface{}{"condition": "console_matches", "pattern": "status changed"})

	call(t, h, "switch_tab", map[string]interface{}{"id": second["id"]})
	if got := evalJS(t, h, "document.getElementById('model').value"); got != "fast-1" {
		t.Fatalf("the second tab should have kept its state, got %q", got)
	}

	msg := callExpectingError(t, h, "switch_tab", map[string]interface{}{"id": float64(99)})
	if !strings.Contains(msg, "no tab 99") || !strings.Contains(msg, "Controls Fixture") {
		t.Fatalf("the error should list the tabs: %s", msg)
	}
}

// TestPopupBecomesATab covers links that open a new page: it shows up as a
// tab, is not entered by itself, leaves the opener usable, and is recorded.
func TestPopupBecomesATab(t *testing.T) {
	h, base := setup(t)
	call(t, h, "navigate", map[string]interface{}{"url": base + "/controls.html"})

	for i, opener := range []string{"#open-link", "#open-window"} {
		call(t, h, "click", map[string]interface{}{"selector": opener})
		tabs := waitTabs(t, h, i+2)
		popup := tabs[len(tabs)-1]
		if popup.Current || currentID(t, tabs) != tabs[0].ID {
			t.Fatalf("%s: the current tab changes only with switch_tab: %v", opener, tabs)
		}
		// The opener must still take clicks, though Chrome put the popup in front of it.
		call(t, h, "click", map[string]interface{}{"selector": "#pad-btn"})
		if got := evalJS(t, h, "document.title + ' ' + document.getElementById('pad-log').textContent.trim().split(' ').length"); got != fmt.Sprintf("Controls Fixture %d", i+1) {
			t.Fatalf("%s: tools should still act on the opener, got %q", opener, got)
		}

		call(t, h, "switch_tab", map[string]interface{}{"id": float64(popup.ID)})
		call(t, h, "wait_for", map[string]interface{}{"condition": "console_matches", "pattern": "popup settled"})
		call(t, h, "wait_for", map[string]interface{}{"condition": "network_idle", "idle_ms": float64(200)})
		if out := call(t, h, "get_requests", map[string]interface{}{"url_pattern": "/api/test"}); !strings.Contains(out, `"status": 200`) {
			t.Fatalf("%s: the requests of the popup should be recorded: %s", opener, out)
		}
		if got := evalJS(t, h, "window.innerWidth"); got != "1200" {
			t.Fatalf("%s: the popup should have the size of the session, got %s", opener, got)
		}

		// Loading it again gives the record from the first moment.
		call(t, h, "navigate", map[string]interface{}{"url": base + "/popup.html"})
		if out := call(t, h, "get_console", map[string]interface{}{"pattern": "popup loaded"}); !strings.Contains(out, `"at":"start"`) {
			t.Fatalf("%s: after navigate the console should have the first message: %s", opener, out)
		}
		call(t, h, "switch_tab", map[string]interface{}{"id": float64(tabs[0].ID)})
	}
}

func TestCloseTab(t *testing.T) {
	h, base := setup(t)
	first := listTabs(t, h)[0].ID
	second := int(decode(t, call(t, h, "new_tab", map[string]interface{}{"url": base + "/controls.html"}))["id"].(float64))
	third := int(decode(t, call(t, h, "new_tab", map[string]interface{}{"url": base + "/popup.html"}))["id"].(float64))

	// Closing the current tab goes back to the one used before it.
	call(t, h, "close_tab", nil)
	if tabs := listTabs(t, h); len(tabs) != 2 || currentID(t, tabs) != second {
		t.Fatalf("expected tab %d to be current after closing %d: %v", second, third, tabs)
	}
	// Closing another tab leaves the current one alone.
	call(t, h, "close_tab", map[string]interface{}{"id": float64(first)})
	if tabs := listTabs(t, h); len(tabs) != 1 || currentID(t, tabs) != second {
		t.Fatalf("expected only tab %d: %v", second, tabs)
	}
	if got := evalJS(t, h, "document.title"); got != "Controls Fixture" {
		t.Fatalf("tools should act on the remaining tab, got %q", got)
	}
	if msg := callExpectingError(t, h, "close_tab", nil); !strings.Contains(msg, "close_session") {
		t.Fatalf("the last tab is closed with close_session: %s", msg)
	}

	// A tab that closes itself while it is current.
	call(t, h, "click", map[string]interface{}{"selector": "#open-window"})
	tabs := waitTabs(t, h, 2)
	call(t, h, "switch_tab", map[string]interface{}{"id": float64(tabs[1].ID)})
	call(t, h, "click", map[string]interface{}{"selector": "#close-self"})
	waitTabs(t, h, 1)
	if msg := callExpectingError(t, h, "snapshot", nil); !strings.Contains(msg, "switch_tab") {
		t.Fatalf("with its tab gone a tool should say what to do: %s", msg)
	}
	call(t, h, "switch_tab", map[string]interface{}{"id": float64(second)})
	if got := evalJS(t, h, "document.title"); got != "Controls Fixture" {
		t.Fatalf("unexpected page after switching: %q", got)
	}
}

func TestTabsWhileRecording(t *testing.T) {
	requireFFmpeg(t)
	h, base := setup(t)
	other := decode(t, call(t, h, "new_tab", map[string]interface{}{"url": base + "/controls.html"}))["id"]
	record(t, h, nil)

	for tool, args := range map[string]map[string]interface{}{
		"new_tab":    {},
		"switch_tab": {"id": float64(1)},
		"close_tab":  nil,
	} {
		if msg := callExpectingError(t, h, tool, args); !strings.Contains(msg, "stop_recording") {
			t.Fatalf("%s should be refused while a recording runs: %s", tool, msg)
		}
	}
	call(t, h, "stop_recording", nil)
	call(t, h, "switch_tab", map[string]interface{}{"id": float64(1)})
	_ = other
}

type noSession struct{}

func (noSession) Current() (*browserSession, error) { return nil, nil }

// A handler that takes its session from a host leaves tabs to that host.
func TestTabToolsBelongToTheHost(t *testing.T) {
	h := mcpHandler.NewWithSource(noSession{})
	for _, tool := range []string{"list_tabs", "new_tab", "switch_tab", "close_tab"} {
		resp, err := h.CallTool(context.Background(), &protocol.CallToolRequest{Name: tool})
		if err != nil {
			t.Fatal(err)
		}
		if !resp.IsError || !strings.Contains(resp.Content[0].Text, "host server") {
			t.Fatalf("%s should be refused, got %+v", tool, resp)
		}
	}
}
