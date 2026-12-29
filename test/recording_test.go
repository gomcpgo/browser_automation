package test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mcpHandler "github.com/gomcpgo/browser_automation/pkg/handler"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

type probe struct {
	Codec    string `json:"codec_name"`
	PixFmt   string `json:"pix_fmt"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Rate     string `json:"r_frame_rate"`
	AvgRate  string `json:"avg_frame_rate"`
	Range    string `json:"color_range"`
	Space    string `json:"color_space"`
	Duration string `json:"duration"`
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not installed; skipping recording tests", bin)
		}
	}
}

// probeVideo reads the stream properties and decodes the whole file, so a
// truncated or damaged one fails.
func probeVideo(t *testing.T, path string) (probe, float64) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		t.Fatalf("ffprobe failed on %s: %v", path, err)
	}
	var parsed struct {
		Streams []probe `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) != 1 {
		t.Fatalf("unexpected ffprobe output: %s", out)
	}
	if msg, err := exec.Command("ffmpeg", "-v", "error", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(msg) > 0 {
		t.Fatalf("%s does not decode cleanly: %v %s", path, err, msg)
	}
	seconds, _ := strconv.ParseFloat(parsed.Streams[0].Duration, 64)
	return parsed.Streams[0], seconds
}

func record(t *testing.T, h *mcpHandler.Handler, args map[string]interface{}) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "new", "take.mp4")
	full := map[string]interface{}{"output_path": path}
	for k, v := range args {
		full[k] = v
	}
	call(t, h, "start_recording", full)
	return path
}

// evalJS returns the value of a JS expression, formatted as text.
func evalJS(t *testing.T, h *mcpHandler.Handler, js string) string {
	t.Helper()
	return evalJSArgs(t, h, map[string]interface{}{"js": js})
}

func evalJSArgs(t *testing.T, h *mcpHandler.Handler, args map[string]interface{}) string {
	t.Helper()
	return fmt.Sprint(decode(t, call(t, h, "evaluate", args))["value"])
}

const cursorShown = `!!document.querySelector('[data-ba-cursor]:popover-open')`

func TestRecordingFormatAndStaticStretch(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)

	// Stop the spinner, so Chrome sends no frames for the whole take.
	evalJS(t, h, `document.getElementById('spinner').style.animation = 'none'`)
	call(t, h, "wait_for", map[string]interface{}{"condition": "text_visible", "text": "Ready"})

	path := record(t, h, nil)
	start := time.Now()
	time.Sleep(3 * time.Second)
	elapsed := time.Since(start).Seconds()
	res := decode(t, call(t, h, "stop_recording", nil))

	v, seconds := probeVideo(t, path)
	if v.Codec != "h264" || v.PixFmt != "yuv420p" || v.Rate != "30/1" || v.AvgRate != "30/1" {
		t.Fatalf("unexpected format: %+v", v)
	}
	if v.Range != "tv" || v.Space != "bt709" {
		t.Fatalf("unexpected colour tags: %+v", v)
	}
	if math.Abs(seconds-elapsed) > 0.1 {
		t.Fatalf("video is %.2fs, real time was %.2fs", seconds, elapsed)
	}
	if v.Width != 1200 || v.Height != 800 || res["width"] != float64(1200) || res["height"] != float64(800) {
		t.Fatalf("unexpected size: %+v, reported %v", v, res)
	}
	info, _ := os.Stat(path)
	if res["path"] != path || res["bytes"] != float64(info.Size()) || res["warning"] != nil {
		t.Fatalf("unexpected result: %v", res)
	}
}

func TestRecordingAtScaleTwo(t *testing.T) {
	requireFFmpeg(t)
	h, url := setup(t)
	call(t, h, "start_session", map[string]interface{}{"width": float64(1280), "height": float64(800), "scale": float64(2)})
	call(t, h, "navigate", map[string]interface{}{"url": url})

	path := record(t, h, map[string]interface{}{"fps": float64(60)})
	time.Sleep(time.Second)
	call(t, h, "stop_recording", nil)

	v, _ := probeVideo(t, path)
	if v.Width != 2560 || v.Height != 1600 || v.Rate != "60/1" {
		t.Fatalf("unexpected video: %+v", v)
	}
	if got := evalJS(t, h, `window.innerWidth + '/' + window.devicePixelRatio`); !strings.Contains(got, "1280/2") {
		t.Fatalf("layout changed: %s", got)
	}
}

// TestRecordingOddSizeAndColours uses a window size the encoder cannot take as it
// is, and checks that colours arrive within a few levels of the page's.
func TestRecordingOddSizeAndColours(t *testing.T) {
	requireFFmpeg(t)
	h, url := setup(t)
	call(t, h, "start_session", map[string]interface{}{"width": float64(1001), "height": float64(701)})
	call(t, h, "navigate", map[string]interface{}{"url": url})
	evalJS(t, h, `(document.body.innerHTML = '', document.documentElement.style.background = '#dc2626', 1)`)

	path := record(t, h, map[string]interface{}{"cursor": false})
	time.Sleep(500 * time.Millisecond)
	call(t, h, "stop_recording", nil)

	if v, _ := probeVideo(t, path); v.Width != 1000 || v.Height != 700 {
		t.Fatalf("unexpected size: %+v", v)
	}
	rgb, err := exec.Command("ffmpeg", "-v", "error", "-sseof", "-0.2", "-i", path, "-frames:v", "1",
		"-vf", "scale=in_color_matrix=bt709:in_range=limited:flags=accurate_rnd+full_chroma_int,crop=2:2:500:350", "-f", "rawvideo", "-pix_fmt", "rgb24", "-").Output()
	if err != nil || len(rgb) < 3 {
		t.Fatalf("cannot read a pixel: %v", err)
	}
	for i, want := range []int{0xdc, 0x26, 0x26} {
		if diff := int(rgb[i]) - want; diff < -3 || diff > 3 {
			t.Fatalf("expected dc2626, got %x", rgb[:3])
		}
	}
}

// TestRecordingOutlivesCallTimeout catches a recorder bound to the 30s limit of
// a single tool call.
func TestRecordingOutlivesCallTimeout(t *testing.T) {
	requireFFmpeg(t)
	if testing.Short() {
		t.Skip("takes over 30 seconds")
	}
	h, _ := setup(t)

	path := record(t, h, nil)
	time.Sleep(33 * time.Second)
	call(t, h, "stop_recording", nil)

	if _, seconds := probeVideo(t, path); seconds < 32.9 {
		t.Fatalf("recording stopped early at %.1fs", seconds)
	}
	// The spinner moves all the time, so the last second must not be frozen.
	if frozen := frozenAtEnd(t, path); frozen {
		t.Fatal("the picture froze before the end")
	}
}

// frozenAtEnd compares two frames from the last second of a video.
func frozenAtEnd(t *testing.T, path string) bool {
	t.Helper()
	frame := func(fromEnd string) string {
		out, err := exec.Command("ffmpeg", "-v", "error", "-sseof", fromEnd, "-i", path, "-frames:v", "1", "-f", "md5", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	return frame("-0.8") == frame("-0.3")
}

func TestRecordingAcrossNavigation(t *testing.T) {
	requireFFmpeg(t)
	h, url := setup(t)

	path := record(t, h, nil)
	if got := evalJS(t, h, cursorShown); got != "true" {
		t.Fatalf("no cursor after start_recording: %s", got)
	}
	call(t, h, "hover", map[string]interface{}{"selector": "#toggle-dropdown"})

	// A different host is a different site, so Chrome swaps the renderer.
	call(t, h, "navigate", map[string]interface{}{"url": strings.Replace(url, "127.0.0.1", "localhost", 1)})
	if got := evalJS(t, h, cursorShown); got != "true" {
		t.Fatalf("cursor lost after navigate: %s", got)
	}
	call(t, h, "click", map[string]interface{}{"selector": "#reload-btn"})
	time.Sleep(time.Second)
	if got := evalJS(t, h, cursorShown); got != "true" {
		t.Fatalf("cursor lost after a reload by the page: %s", got)
	}

	for _, tool := range []string{"snapshot", "find"} {
		out := call(t, h, tool, map[string]interface{}{"text": "e", "max_results": float64(100)})
		if strings.Contains(out, "ba-cursor") {
			t.Fatalf("%s shows the overlay: %s", tool, out)
		}
	}

	res := decode(t, call(t, h, "stop_recording", nil))
	if res["warning"] != nil {
		t.Fatalf("unexpected warning: %v", res)
	}
	if got := evalJS(t, h, `!!document.querySelector('[data-ba-cursor]') || '__baCursor' in window`); got != "false" {
		t.Fatalf("overlay left behind: %s", got)
	}
	call(t, h, "navigate", map[string]interface{}{"url": url})
	if got := evalJS(t, h, `'__baCursor' in window`); got != "false" {
		t.Fatal("overlay is still installed for new pages")
	}
	probeVideo(t, path)
	if frozenAtEnd(t, path) {
		t.Fatal("the picture froze after navigation")
	}
}

// TestCursorOnStrictPage covers sites such as Gmail that forbid innerHTML and
// inline styles, and keeps the cursor above a modal dialog.
func TestCursorOnStrictPage(t *testing.T) {
	requireFFmpeg(t)
	h, url := setup(t)
	call(t, h, "navigate", map[string]interface{}{"url": url + "/strict.html"})

	record(t, h, nil)
	call(t, h, "click", map[string]interface{}{"selector": "#strict-btn"})
	call(t, h, "click", map[string]interface{}{"selector": "#dlg-btn"})
	call(t, h, "wait_for", map[string]interface{}{"condition": "text_visible", "text": "Dialog closed"})
	if got := evalJS(t, h, `(() => { const r = document.querySelector('[data-ba-cursor]'); const c = getComputedStyle(r);
		return [c.position, c.pointerEvents, r.offsetWidth === innerWidth].join(); })()`); !strings.Contains(got, "fixed,none,true") {
		t.Fatalf("overlay is not styled: %s", got)
	}
	call(t, h, "stop_recording", nil)
}

func TestCursorCanBeTurnedOff(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	record(t, h, map[string]interface{}{"cursor": false})
	if got := evalJS(t, h, cursorShown); got != "false" {
		t.Fatal("cursor shown although it was turned off")
	}
	call(t, h, "stop_recording", nil)
}

func TestSmoothScrollWhileRecording(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	record(t, h, nil)

	call(t, h, "scroll", map[string]interface{}{"y": float64(300)})
	call(t, h, "wait_for", map[string]interface{}{"condition": "js_true", "js": "Math.abs(window.scrollY - 300) < 2"})

	call(t, h, "scroll", map[string]interface{}{"selector": "#tall-heading"})
	if got := evalJS(t, h, `(() => { const r = document.getElementById('tall-heading').getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight; })()`); got != "true" {
		t.Fatal("element not in view")
	}
	// Clicking something off-screen scrolls back to it.
	call(t, h, "click", map[string]interface{}{"selector": "#toggle-dropdown"})
	call(t, h, "wait_for", map[string]interface{}{"condition": "selector_visible", "selector": "#dropdown"})
	call(t, h, "stop_recording", nil)
}

func TestTypeTextSlowly(t *testing.T) {
	h, _ := setup(t)
	evalJS(t, h, `(() => { window.inputs = 0; document.getElementById('name-input').addEventListener('input', () => window.inputs++); return 1; })()`)

	text := "Hi, नमस्ते മലയാളം 👍"
	start := time.Now()
	call(t, h, "type_text", map[string]interface{}{"selector": "#name-input", "text": text, "delay_ms": float64(20)})
	count := len([]rune(text))
	if min := time.Duration(count-1) * 20 * time.Millisecond; time.Since(start) < min {
		t.Fatalf("typed too fast: %s", time.Since(start))
	}

	got := evalJS(t, h, `document.getElementById('name-input').value`)
	if !strings.Contains(got, text) {
		t.Fatalf("text changed: %s", got)
	}
	if got := evalJS(t, h, `window.inputs`); got != strconv.Itoa(count) {
		t.Fatalf("expected %d input events, got %s", count, got)
	}
}

func TestRunStepsRecordsAScenario(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	path := filepath.Join(t.TempDir(), "demo.mp4")

	out := call(t, h, "run_steps", map[string]interface{}{"steps": []interface{}{
		map[string]interface{}{"tool": "start_recording", "arguments": map[string]interface{}{"output_path": path}},
		map[string]interface{}{"tool": "type_text", "arguments": map[string]interface{}{"selector": "#name-input", "text": "hello", "delay_ms": float64(40)}},
		map[string]interface{}{"tool": "click", "arguments": map[string]interface{}{"selector": "#toggle-dropdown"}},
		map[string]interface{}{"tool": "pause", "arguments": map[string]interface{}{"ms": float64(700)}},
		map[string]interface{}{"tool": "stop_recording"},
	}})
	if lines := strings.Split(out, "\n"); len(lines) != 5 || !strings.Contains(lines[4], `"duration_ms"`) {
		t.Fatalf("unexpected report: %s", out)
	}
	probeVideo(t, path)
}

func TestRunStepsStopsAtFirstFailure(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	path := filepath.Join(t.TempDir(), "demo.mp4")

	msg := callExpectingError(t, h, "run_steps", map[string]interface{}{"steps": []interface{}{
		map[string]interface{}{"tool": "start_recording", "arguments": map[string]interface{}{"output_path": path}},
		map[string]interface{}{"tool": "click", "arguments": map[string]interface{}{"selector": "#nope"}},
		map[string]interface{}{"tool": "click", "arguments": map[string]interface{}{"selector": "#toggle-dropdown"}},
	}})
	for _, want := range []string{"2. click FAILED", "#nope", "step 2 of 3", "stop_recording"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in: %s", want, msg)
		}
	}
	if got := evalJS(t, h, `getComputedStyle(document.getElementById('dropdown')).display`); !strings.Contains(got, "none") {
		t.Fatal("a step ran after the failure")
	}
	call(t, h, "stop_recording", nil)
}

func TestCloseSessionFinishesRecording(t *testing.T) {
	requireFFmpeg(t)
	for _, tool := range []string{"close_session", "start_session"} {
		h, _ := setup(t)
		path := record(t, h, nil)
		time.Sleep(time.Second)
		call(t, h, tool, nil)
		if _, seconds := probeVideo(t, path); seconds < 0.9 {
			t.Fatalf("%s lost part of the recording: %.2fs", tool, seconds)
		}
	}
}

func TestRecordingSurvivesBrowserCrash(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	path := record(t, h, nil)
	time.Sleep(time.Second)

	// chrome://crash kills the renderer. The navigation never completes, so it is
	// not waited for.
	go h.CallTool(context.Background(), &protocol.CallToolRequest{
		Name: "navigate", Arguments: map[string]interface{}{"url": "chrome://crash"},
	})
	time.Sleep(2 * time.Second)

	res := decode(t, call(t, h, "stop_recording", nil))
	if warning, _ := res["warning"].(string); !strings.Contains(warning, "went away") {
		t.Fatalf("expected a warning, got %v", res)
	}
	probeVideo(t, path)
}

func TestRecordingErrors(t *testing.T) {
	requireFFmpeg(t)
	h, _ := setup(t)
	dir := t.TempDir()
	existing := filepath.Join(dir, "take1.mp4")
	if err := os.WriteFile(existing, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	ok := filepath.Join(dir, "ok.mp4")

	expect := func(tool, want string, args map[string]interface{}) {
		t.Helper()
		if msg := callExpectingError(t, h, tool, args); !strings.Contains(msg, want) {
			t.Fatalf("expected %q, got: %s", want, msg)
		}
	}
	expect("stop_recording", "no recording is running", nil)
	expect("start_recording", "must be absolute", map[string]interface{}{"output_path": "take.mp4"})
	expect("start_recording", ".mp4", map[string]interface{}{"output_path": filepath.Join(dir, "take.mov")})
	expect("start_recording", "already exists", map[string]interface{}{"output_path": existing})
	expect("start_recording", "fps must be", map[string]interface{}{"output_path": ok, "fps": float64(25)})

	path := os.Getenv("PATH")
	t.Setenv("PATH", dir)
	expect("start_recording", "ffmpeg not found", map[string]interface{}{"output_path": ok})
	t.Setenv("PATH", path)

	call(t, h, "start_recording", map[string]interface{}{"output_path": ok})
	expect("start_recording", "already running", map[string]interface{}{"output_path": filepath.Join(dir, "other.mp4")})
	call(t, h, "stop_recording", nil)

	if data, _ := os.ReadFile(existing); string(data) != "keep me" {
		t.Fatal("an existing file was overwritten")
	}
	call(t, h, "close_session", nil)
	expect("start_recording", "start_session", map[string]interface{}{"output_path": filepath.Join(dir, "x.mp4")})
}
