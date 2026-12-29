package test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	mcpHandler "github.com/gomcpgo/browser_automation/pkg/handler"
)

// fetchJS reports what the page gets from the fixture API: "status body ms",
// or "failed" on a network error.
func fetchJS(method string) string {
	return `(async () => {
		const t0 = performance.now();
		try {
			const r = await fetch('/api/test', { method: '` + method + `' });
			return r.status + ' ' + (await r.text()) + ' ' + Math.round(performance.now() - t0);
		} catch (e) { return 'failed'; }
	})()`
}

// lastAPIRequest returns the newest /api/test entry of get_requests, once the
// browser has reported how the request ended.
func lastAPIRequest(t *testing.T, h *mcpHandler.Handler) map[string]interface{} {
	t.Helper()
	call(t, h, "wait_for", map[string]interface{}{"condition": "network_idle", "idle_ms": float64(100)})
	var list []map[string]interface{}
	text := call(t, h, "get_requests", map[string]interface{}{"url_pattern": "/api/test", "include_body": true})
	if err := json.Unmarshal([]byte(text), &list); err != nil || len(list) == 0 {
		t.Fatalf("expected requests, got %s", text)
	}
	return list[len(list)-1]
}

// TestInterceptRespondFailDelay covers testing what the UI does when the
// backend answers something unusual, fails, or is slow.
func TestInterceptRespondFailDelay(t *testing.T) {
	h, _ := setup(t)

	call(t, h, "intercept_requests", map[string]interface{}{
		"url_pattern": "/api/test$", "action": "respond", "status": float64(503), "body": `{"error":"down"}`,
	})
	if got := evalJS(t, h, fetchJS("GET")); !strings.HasPrefix(got, `503 {"error":"down"} `) {
		t.Fatalf("expected the canned answer, got %q", got)
	}
	if req := lastAPIRequest(t, h); req["intercepted"] != "respond" || req["status"] != float64(503) {
		t.Fatalf("get_requests should mark the request: %v", req)
	}
	// Everything else still loads while an intercept is active.
	call(t, h, "navigate", map[string]interface{}{"url": evalJS(t, h, "location.href")})

	call(t, h, "clear_intercepts", nil)
	call(t, h, "intercept_requests", map[string]interface{}{"url_pattern": "/api/", "action": "fail"})
	if got := evalJS(t, h, fetchJS("GET")); got != "failed" {
		t.Fatalf("expected a network error, got %q", got)
	}
	if req := lastAPIRequest(t, h); req["intercepted"] != "fail" || req["error"] == nil {
		t.Fatalf("get_requests should mark the failed request: %v", req)
	}

	call(t, h, "clear_intercepts", nil)
	call(t, h, "intercept_requests", map[string]interface{}{"url_pattern": "/api/", "action": "delay", "delay_ms": float64(700)})
	got := evalJS(t, h, fetchJS("GET"))
	parts := strings.Split(got, " ")
	ms, _ := strconv.Atoi(parts[len(parts)-1])
	if !strings.HasPrefix(got, `200 {"items"`) || ms < 700 {
		t.Fatalf("expected the real answer after at least 700 ms, got %q", got)
	}
	if req := lastAPIRequest(t, h); req["intercepted"] != "delay" || req["status"] != float64(200) {
		t.Fatalf("get_requests should mark the delayed request: %v", req)
	}

	res := call(t, h, "clear_intercepts", nil)
	if !strings.Contains(res, "1") {
		t.Fatalf("clear_intercepts should say how many it removed: %s", res)
	}
	if got := evalJS(t, h, fetchJS("GET")); !strings.HasPrefix(got, `200 {"items"`) {
		t.Fatalf("after clearing, the request should go through, got %q", got)
	}
	if req := lastAPIRequest(t, h); req["intercepted"] != nil {
		t.Fatalf("the request after clearing must not be marked: %v", req)
	}
}

func TestInterceptMethodAndOrder(t *testing.T) {
	h, _ := setup(t)

	call(t, h, "intercept_requests", map[string]interface{}{"url_pattern": "/api/", "method": "post", "action": "fail"})
	res := decode(t, call(t, h, "intercept_requests", map[string]interface{}{"url_pattern": "/api/", "action": "respond", "body": "second"}))
	if res["active"] != float64(2) {
		t.Fatalf("expected two active intercepts: %v", res)
	}

	// The first matching intercept wins.
	if got := evalJS(t, h, fetchJS("POST")); got != "failed" {
		t.Fatalf("POST should hit the first intercept, got %q", got)
	}
	if got := evalJS(t, h, fetchJS("GET")); !strings.HasPrefix(got, "200 second ") {
		t.Fatalf("GET should skip the POST intercept and get the default status 200, got %q", got)
	}
}

func TestInterceptErrors(t *testing.T) {
	h, _ := setup(t)

	for want, args := range map[string]map[string]interface{}{
		"url_pattern is required": {"action": "fail"},
		"action must be":          {"url_pattern": "/api/", "action": "hold"},
		"delay_ms":                {"url_pattern": "/api/", "action": "delay"},
		"invalid url_pattern":     {"url_pattern": "(", "action": "fail"},
		"status must be":          {"url_pattern": "/api/", "action": "respond", "status": float64(42)},
	} {
		if msg := callExpectingError(t, h, "intercept_requests", args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}
	if res := call(t, h, "clear_intercepts", nil); !strings.Contains(res, "0") {
		t.Fatalf("nothing should have been added: %s", res)
	}
}

// TestRequestsPauseOnlyWhileIntercepting pins that requests are routed through
// this server only while an intercept exists. rod turns the pausing on for any
// listener of its event, so a listener in the wrong place would slow down every
// request of every session without anything failing.
func TestRequestsPauseOnlyWhileIntercepting(t *testing.T) {
	if _, found := launcher.LookPath(); !found {
		t.Skip("Chrome not installed; skipping browser integration tests")
	}
	b, err := browser.Launch(browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	sess, err := b.Current()
	if err != nil {
		t.Fatal(err)
	}
	page := sess.Page()
	pausing := func() bool { return page.Browser().LoadState(page.SessionID, &proto.FetchEnable{}) }

	if pausing() {
		t.Fatal("requests must not pause before the first intercept")
	}
	if _, err := sess.AddIntercept(browser.Intercept{URLPattern: "/api/", Action: browser.InterceptFail}); err != nil {
		t.Fatal(err)
	}
	if !pausing() {
		t.Fatal("requests should pause while an intercept exists")
	}
	sess.ClearIntercepts()
	if pausing() {
		t.Fatal("requests must not pause after the intercepts are cleared")
	}
}
