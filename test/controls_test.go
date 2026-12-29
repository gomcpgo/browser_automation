package test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectOption covers picking from a native <select>, which click cannot
// operate: by value and by label, with the events a framework binding needs.
func TestSelectOption(t *testing.T) {
	h, base := setup(t)
	call(t, h, "navigate", map[string]interface{}{"url": base + "/controls.html"})

	res := decode(t, call(t, h, "select_option", map[string]interface{}{"selector": "#model", "value": "fast-1"}))
	if res["value"] != "fast-1" || res["label"] != "Fast" {
		t.Fatalf("unexpected result: %v", res)
	}
	res = decode(t, call(t, h, "select_option", map[string]interface{}{"selector": "#model", "label": "Smart and slow"}))
	if res["value"] != "smart-2" {
		t.Fatalf("unexpected result: %v", res)
	}
	if got := evalJS(t, h, "document.getElementById('model-events').textContent.trim()"); got != "input:fast-1 change:fast-1 input:smart-2 change:smart-2" {
		t.Fatalf("input and change must fire for each choice, got %q", got)
	}

	// The empty value is a real option.
	call(t, h, "select_option", map[string]interface{}{"selector": "#model", "value": ""})
	if got := evalJS(t, h, "document.getElementById('model').selectedIndex"); got != "0" {
		t.Fatalf("expected the first option, got index %s", got)
	}

	msg := callExpectingError(t, h, "select_option", map[string]interface{}{"selector": "#model", "label": "Turbo"})
	for _, want := range []string{"Turbo", "Fast", "smart-2"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("the error should list the options, missing %q: %s", want, msg)
		}
	}
	for want, args := range map[string]map[string]interface{}{
		"either value or label": {"selector": "#model"},
		"not both":              {"selector": "#model", "value": "fast-1", "label": "Fast"},
		"not a <select>":        {"selector": "#not-a-select", "value": "x"},
		"no element matches":    {"selector": "#nope", "value": "x"},
	} {
		if msg := callExpectingError(t, h, "select_option", args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}
}

// TestResize covers layout checks at several widths without a new session,
// which would lose the state of the page.
func TestResize(t *testing.T) {
	h, _ := setup(t)
	call(t, h, "type_text", map[string]interface{}{"selector": "#name-input", "text": "kept"})

	res := decode(t, call(t, h, "resize", map[string]interface{}{"width": float64(600), "height": float64(500)}))
	if res["width"] != float64(600) || res["height"] != float64(500) {
		t.Fatalf("unexpected result: %v", res)
	}
	if got := evalJS(t, h, "window.innerWidth + 'x' + window.innerHeight + ' ' + document.getElementById('name-input').value"); got != "600x500 kept" {
		t.Fatalf("the page should be 600x500 and keep its state, got %q", got)
	}
	shot := decode(t, call(t, h, "screenshot", map[string]interface{}{"output_path": filepath.Join(t.TempDir(), "narrow.png")}))
	if shot["width"] != float64(600) || shot["height"] != float64(500) {
		t.Fatalf("the screenshot should have the new size: %v", shot)
	}

	for _, args := range []map[string]interface{}{
		{"width": float64(600)},
		{"width": float64(0), "height": float64(500)},
	} {
		if msg := callExpectingError(t, h, "resize", args); !strings.Contains(msg, "width and height") {
			t.Fatalf("unexpected error: %s", msg)
		}
	}
}

func TestResizeRefusedWhileRecording(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	record(t, h, nil)

	msg := callExpectingError(t, h, "resize", map[string]interface{}{"width": float64(600), "height": float64(500)})
	if !strings.Contains(msg, "stop_recording") {
		t.Fatalf("unexpected error: %s", msg)
	}
	call(t, h, "stop_recording", nil)
	call(t, h, "resize", map[string]interface{}{"width": float64(600), "height": float64(500)})
}

// TestEvaluateForms pins what the description of evaluate promises to sessions
// that are used to passing a function.
func TestEvaluateForms(t *testing.T) {
	h, _ := setup(t)

	if got := evalJS(t, h, "(() => { const t = document.title; return t.length; })()"); got != "26" {
		t.Fatalf("an IIFE should return its value, got %q", got)
	}
	if got := evalJS(t, h, "(async () => { await new Promise((r) => setTimeout(r, 20)); return 'late'; })()"); got != "late" {
		t.Fatalf("a promise should be awaited, got %q", got)
	}
	if got := evalJS(t, h, "() => document.title"); got != "map[]" {
		t.Fatalf("a function that is not called should give an empty object, got %q", got)
	}
}
