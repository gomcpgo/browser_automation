package test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpHandler "github.com/gomcpgo/browser_automation/pkg/handler"
)

const editorFrame = `[data-testid="document-editor-frame"]`

func inFrame(args map[string]interface{}) map[string]interface{} {
	args["frame"] = editorFrame
	return args
}

func frameJS(t *testing.T, h *mcpHandler.Handler, js string) string {
	t.Helper()
	return evalJSArgs(t, h, inFrame(map[string]interface{}{"js": js}))
}

func setupFrames(t *testing.T, zoom float64) *mcpHandler.Handler {
	t.Helper()
	h, base := setupZoom(t, zoom)
	call(t, h, "navigate", map[string]interface{}{"url": base + "/frames.html"})
	call(t, h, "wait_for", inFrame(map[string]interface{}{"condition": "selector_visible", "selector": "#frame-btn"}))
	return h
}

// TestFrameInspect covers reading inside an iframe, where the editors of the
// app under test live.
func TestFrameInspect(t *testing.T) {
	h := setupFrames(t, 1)

	if got := frameJS(t, h, "document.title + '/' + window.frameState.saves"); got != "Editor frame/0" {
		t.Fatalf("evaluate should run in the frame, got %q", got)
	}
	if got := evalJS(t, h, "document.title"); got != "Frames Fixture" {
		t.Fatalf("without frame, evaluate should run in the page, got %q", got)
	}

	outline := call(t, h, "snapshot", inFrame(map[string]interface{}{}))
	if !strings.Contains(outline, "#frame-btn") || strings.Contains(outline, "#add-frame") {
		t.Fatalf("snapshot should list the frame's elements only:\n%s", outline)
	}

	found := call(t, h, "find", inFrame(map[string]interface{}{"text": "Save", "role": "button"}))
	if !strings.Contains(found, "#frame-btn") {
		t.Fatalf("find should look inside the frame: %s", found)
	}

	el := decode(t, call(t, h, "get_element", inFrame(map[string]interface{}{"selector": "#frame-title"})))
	if el["text"] != "Editor" || el["visible"] != true {
		t.Fatalf("unexpected element: %v", el)
	}
}

// TestFrameInteract covers acting inside an iframe that is offset in the page.
func TestFrameInteract(t *testing.T) {
	h := setupFrames(t, 1)

	call(t, h, "click", inFrame(map[string]interface{}{"selector": "#frame-btn"}))
	call(t, h, "wait_for", inFrame(map[string]interface{}{"condition": "text_visible", "text": "saved 1"}))

	call(t, h, "hover", inFrame(map[string]interface{}{"selector": "#frame-title"}))
	call(t, h, "hover", inFrame(map[string]interface{}{"selector": "#frame-btn"}))
	call(t, h, "type_text", inFrame(map[string]interface{}{"selector": "#frame-input", "text": "Report"}))
	call(t, h, "insert_text", inFrame(map[string]interface{}{"selector": "#frame-editor", "text": "one\ntwo"}))
	call(t, h, "select_option", inFrame(map[string]interface{}{"selector": "#frame-select", "label": "Baskerville"}))

	got := frameJS(t, h, `[frameState.hovered, document.getElementById('frame-input').value,
		document.getElementById('frame-editor').innerText.trim().split(/\n+/).join('|'),
		document.getElementById('frame-select').value].join(',')`)
	if got != "true,Report,one|two,b" {
		t.Fatalf("unexpected state in the frame: %q", got)
	}

	call(t, h, "scroll", inFrame(map[string]interface{}{"selector": "#frame-below"}))
	if got := frameJS(t, h, "window.scrollY > 100"); got != "true" {
		t.Fatal("scroll should have moved the frame's own page")
	}
}

// TestFrameAtZoom covers a click and an element screenshot inside a frame when
// the page is zoomed, so the frame is neither where nor as large as its CSS says.
func TestFrameAtZoom(t *testing.T) {
	for _, zoom := range []float64{1, 2} {
		h := setupFrames(t, zoom)

		call(t, h, "click", inFrame(map[string]interface{}{"selector": "#frame-btn"}))
		if got := frameJS(t, h, "frameState.saves"); got != "1" {
			t.Fatalf("zoom %g: the click missed the button, saves = %s", zoom, got)
		}

		// Both the frame and the page have to scroll for this one.
		call(t, h, "click", inFrame(map[string]interface{}{"selector": "#frame-below-btn"}))
		if got := frameJS(t, h, "frameState.deep"); got != "true" {
			t.Fatalf("zoom %g: the click missed the button below the fold of the frame", zoom)
		}

		path := filepath.Join(t.TempDir(), "button.png")
		res := decode(t, call(t, h, "screenshot", inFrame(map[string]interface{}{"output_path": path, "selector": "#frame-btn"})))
		w, ht := res["width"].(float64), res["height"].(float64)
		if w < 118*zoom || w > 122*zoom || ht < 38*zoom || ht > 42*zoom {
			t.Fatalf("zoom %g: expected about %gx%g, got %gx%g", zoom, 120*zoom, 40*zoom, w, ht)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		for _, pt := range [][2]int{{b.Min.X + 3, b.Min.Y + 3}, {b.Dx() / 2, b.Dy() / 2}, {b.Max.X - 4, b.Max.Y - 4}} {
			r, g, bl, _ := img.At(pt[0], pt[1]).RGBA()
			if r>>8 < 240 || g>>8 > 15 || bl>>8 > 15 {
				t.Fatalf("zoom %g: pixel %v should be the red of the button, got %d,%d,%d", zoom, pt, r>>8, g>>8, bl>>8)
			}
		}
	}
}

// TestFrameWaitsForLateFrame covers a wait that starts before its frame exists.
func TestFrameWaitsForLateFrame(t *testing.T) {
	h := setupFrames(t, 1)

	call(t, h, "click", map[string]interface{}{"selector": "#add-frame"})
	call(t, h, "wait_for", map[string]interface{}{"condition": "selector_visible", "selector": "#frame-btn", "frame": "#late"})

	msg := callExpectingError(t, h, "wait_for", map[string]interface{}{
		"condition": "selector_visible", "selector": "#frame-btn", "frame": "#never", "timeout_ms": float64(300),
	})
	if !strings.Contains(msg, "timed out") || !strings.Contains(msg, `no element matches frame "#never"`) {
		t.Fatalf("the timeout should say that the frame is missing: %s", msg)
	}
}

func TestFrameErrors(t *testing.T) {
	h := setupFrames(t, 1)

	for want, args := range map[string]map[string]interface{}{
		"another origin":                  {"selector": "p", "frame": "#foreign"},
		"not an iframe":                   {"selector": "p", "frame": "#outer-text"},
		`no element matches frame "#x"`:   {"selector": "p", "frame": "#x"},
		`no element matches "#add-frame"`: {"selector": "#add-frame", "frame": editorFrame},
	} {
		if msg := callExpectingError(t, h, "get_element", args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}

	msg := callExpectingError(t, h, "screenshot", inFrame(map[string]interface{}{"output_path": filepath.Join(t.TempDir(), "x.png")}))
	if !strings.Contains(msg, "frame needs selector") {
		t.Fatalf("unexpected error: %s", msg)
	}
}

func TestFrameClickWhileRecording(t *testing.T) {
	requireFFmpeg(t)
	h := setupFrames(t, 1)
	record(t, h, nil)

	call(t, h, "click", inFrame(map[string]interface{}{"selector": "#frame-btn"}))
	if got := frameJS(t, h, "frameState.saves"); got != "1" {
		t.Fatalf("the click missed the button, saves = %s", got)
	}
	call(t, h, "stop_recording", nil)
}
