package test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	mcpHandler "github.com/gomcpgo/browser_automation/pkg/handler"
)

// center returns the middle of an element of the page, in viewport pixels.
func center(t *testing.T, h *mcpHandler.Handler, selector string) (float64, float64) {
	t.Helper()
	b := decode(t, call(t, h, "get_element", map[string]interface{}{"selector": selector}))["bounds"].(map[string]interface{})
	return b["x"].(float64) + b["width"].(float64)/2, b["y"].(float64) + b["height"].(float64)/2
}

func num(t *testing.T, h *mcpHandler.Handler, args map[string]interface{}) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(evalJSArgs(t, h, args), 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1.5 }

// TestClickAtPosition covers clicking where there is no element of its own to
// name, and the double click.
func TestClickAtPosition(t *testing.T) {
	for _, zoom := range []float64{1, 2} {
		h, base := setupZoom(t, zoom)
		call(t, h, "navigate", map[string]interface{}{"url": base + "/controls.html"})
		log := func() string { return evalJS(t, h, "document.getElementById('pad-log').textContent.trim()") }

		x, y := center(t, h, "#pad-btn")
		call(t, h, "click", map[string]interface{}{"x": x, "y": y})
		if got := log(); got != "click1" {
			t.Fatalf("zoom %g: the click at %g,%g missed the button: %q", zoom, x, y, got)
		}
		call(t, h, "click", map[string]interface{}{"x": x, "y": y, "count": float64(2)})
		if got := log(); got != "click1 click1 click2 dblclick" {
			t.Fatalf("zoom %g: expected a double click, got %q", zoom, got)
		}
		call(t, h, "click", map[string]interface{}{"selector": "#pad-btn", "count": float64(2)})
		if got := log(); !strings.HasSuffix(got, "dblclick click1 click2 dblclick") {
			t.Fatalf("zoom %g: count should work with a selector too, got %q", zoom, got)
		}
	}

	h, _ := setup(t)
	for want, args := range map[string]map[string]interface{}{
		"either selector or x and y": {},
		"not both":                   {"selector": "#title", "x": float64(5), "y": float64(5)},
		"x and y":                    {"x": float64(5)},
		"count must be":              {"selector": "#title", "count": float64(0)},
		"frame needs selector":       {"x": float64(5), "y": float64(5), "frame": "#inner"},
	} {
		if msg := callExpectingError(t, h, "click", args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}
}

// TestDrag covers splitters and objects in an editor, which move with the mouse
// and have nothing to click.
func TestDrag(t *testing.T) {
	h, base := setup(t)
	call(t, h, "navigate", map[string]interface{}{"url": base + "/controls.html"})
	left := func() float64 {
		return num(t, h, map[string]interface{}{"js": "document.getElementById('box').offsetLeft"})
	}
	top := func() float64 {
		return num(t, h, map[string]interface{}{"js": "document.getElementById('box').offsetTop"})
	}

	// By an offset from where the drag starts.
	res := decode(t, call(t, h, "drag", map[string]interface{}{
		"from": map[string]interface{}{"selector": "#box"},
		"to":   map[string]interface{}{"dx": float64(120), "dy": float64(40)},
	}))
	if !near(left(), 140) || !near(top(), 60) {
		t.Fatalf("expected the box at 140,60, got %g,%g", left(), top())
	}
	if moves := num(t, h, map[string]interface{}{"js": "dragState.moves"}); moves < 3 {
		t.Fatalf("the page should see moves in between, got %g", moves)
	}
	from, to := res["from"].(map[string]interface{}), res["to"].(map[string]interface{})
	if !near(to["x"].(float64)-from["x"].(float64), 120) || !near(to["y"].(float64)-from["y"].(float64), 40) {
		t.Fatalf("the result should give both points: %v", res)
	}

	// Onto another element.
	call(t, h, "drag", map[string]interface{}{
		"from": map[string]interface{}{"selector": "#box"},
		"to":   map[string]interface{}{"selector": "#target"},
	})
	if !near(left(), 390) || !near(top(), 130) {
		t.Fatalf("expected the box in the middle of the target at 390,130, got %g,%g", left(), top())
	}

	// From a position to a position.
	x, y := center(t, h, "#box")
	call(t, h, "drag", map[string]interface{}{
		"from": map[string]interface{}{"x": x, "y": y},
		"to":   map[string]interface{}{"x": x - 300, "y": y - 100},
	})
	if !near(left(), 90) || !near(top(), 30) {
		t.Fatalf("expected the box at 90,30, got %g,%g", left(), top())
	}
	if drops := num(t, h, map[string]interface{}{"js": "dragState.drops"}); drops != 3 {
		t.Fatalf("every drag should end with the button released, got %g", drops)
	}

	for want, args := range map[string]map[string]interface{}{
		"from is required": {"to": map[string]interface{}{"dx": float64(5), "dy": float64(5)}},
		"to must have":     {"from": map[string]interface{}{"selector": "#box"}, "to": map[string]interface{}{}},
		"from must have":   {"from": map[string]interface{}{"dx": float64(5), "dy": float64(5)}, "to": map[string]interface{}{"selector": "#box"}},
		"only one of":      {"from": map[string]interface{}{"selector": "#box", "x": float64(1), "y": float64(1)}, "to": map[string]interface{}{"selector": "#target"}},
		"no element":       {"from": map[string]interface{}{"selector": "#nope"}, "to": map[string]interface{}{"selector": "#target"}},
	} {
		if msg := callExpectingError(t, h, "drag", args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}
}

// TestDragInFrame covers a drag inside an editor frame, also on a zoomed page,
// where a distance in the viewport is not the same distance in the frame.
func TestDragInFrame(t *testing.T) {
	for _, zoom := range []float64{1, 2} {
		h := setupFrames(t, zoom)
		call(t, h, "drag", inFrame(map[string]interface{}{
			"from": map[string]interface{}{"selector": "#frame-handle"},
			"to":   map[string]interface{}{"dx": float64(100), "dy": float64(0)},
		}))
		got := num(t, h, inFrame(map[string]interface{}{"js": "document.getElementById('frame-handle').offsetLeft"}))
		if want := 10 + 100/zoom; !near(got, want) {
			t.Fatalf("zoom %g: expected the handle at %g, got %g", zoom, want, got)
		}
	}
}

func TestDragWhileRecording(t *testing.T) {
	requireFFmpeg(t)
	h, base := setup(t)
	call(t, h, "navigate", map[string]interface{}{"url": base + "/controls.html"})
	record(t, h, nil)

	call(t, h, "drag", map[string]interface{}{
		"from": map[string]interface{}{"selector": "#box"},
		"to":   map[string]interface{}{"selector": "#target"},
	})
	x, y := center(t, h, "#pad-btn")
	call(t, h, "click", map[string]interface{}{"x": x, "y": y})
	call(t, h, "stop_recording", nil)

	if got := evalJS(t, h, "document.getElementById('box').offsetLeft + ',' + document.getElementById('pad-log').textContent.trim()"); got != "390,click1" {
		t.Fatalf("expected the box on the target and one click, got %q", got)
	}
}
