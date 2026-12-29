# Browser Automation MCP Server

A Go MCP server that gives an LLM direct browser control, built on [go-rod](https://github.com/go-rod/rod)
(CDP, no Node.js). It replaces the Playwright MCP server for two uses:

1. **UI testing** — interact with a running web app, inspect console/network/DOM, wait on real
   conditions instead of timers.
2. **Demo capture** — sharp, region-scoped screenshots written to absolute paths.

See `docs/implementation-plan.md` for the design and `docs/*.md` for the pain points it addresses.

## What is different

- **One persistent browser** across tool calls, with one tab or several. Console and network
  listeners attach when a tab starts and buffer everything, so `get_console`, `get_requests` and
  `wait_for` see history, not just what happens after they are called.
- **`wait_for` on real conditions** with your own timeout — no fixed ceiling, no `sleep`.
- **Console objects arrive fully serialized.** `console.log('event', {data: {balance: 488}})` reads
  as `{"data":{"balance":488}}`, not `{data: Object}`.
- **Server-side filtering everywhere** so results stay small.
- **Screenshots go exactly where you say**, with element and rect capture, and page zoom as the
  sharpness lever.

## Setup

Requires Chrome or Chromium installed locally (rod finds it; it downloads one if absent).

A server that is killed outright cannot delete the profile folder of its browser. `start_session`
removes such folders from `$TMPDIR/rod/user-data` when they are older than 10 minutes and no running
process uses them.

```bash
./run.sh build      # builds bin/browser_automation
./run.sh test       # unit + integration tests (integration skips without Chrome)
```

MCP client configuration:

```json
{
  "mcpServers": {
    "browser_automation": {
      "command": "/absolute/path/to/browser_automation/bin/browser_automation",
      "env": {
        "BROWSER_AUTOMATION_CHROME_PATH": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
      }
    }
  }
}
```

## Configuration

| Variable | Required | Purpose |
|---|---|---|
| `BROWSER_AUTOMATION_CHROME_PATH` | no | Browser binary to launch. Unset means auto-detect, which downloads Chromium if nothing is installed. Set it to pin a specific browser (Chrome, Brave, Edge, Canary) or to avoid that download. |

Point it at the executable, not the macOS `.app` bundle — the path must end in
`Contents/MacOS/Google Chrome`. A missing path or a directory fails at startup with the reason, not
later on the first `start_session`.

Everything else is a per-call tool parameter: viewport size, `headed`, and `zoom` belong to
`start_session`, and waits take their own `timeout_ms`.

## Tools

### Session

| Tool | Params |
|---|---|
| `start_session` | `width`, `height`, `headed`, `zoom`, `scale` |
| `close_session` | — |
| `navigate` | `url` |
| `resize` | `width`, `height` |

There are two ways to get sharp captures, and they work together:

- `scale` adds pixels and leaves the layout alone. `width: 1920, height: 1080, scale: 2` lays the
  page out at 1920x1080 and gives 3840x2160 viewport screenshots and recordings.
- `zoom` makes the page itself larger, so text is easier to read in a video. The layout reflows. It
  is re-applied after every navigation.

`resize` changes the size of the page and keeps the page and its state, for layout checks at several
widths. It is refused while a recording runs, because a video has one size.

### Tabs

| Tool | Params |
|---|---|
| `list_tabs` | — |
| `new_tab` | `url` |
| `switch_tab` | `id` |
| `close_tab` | `id` (default: the current tab) |

A session starts with one tab. Every other tool acts on the current tab, and each tab keeps its own
page, console and requests: `get_console` and `get_requests` return those of the current tab.
`new_tab` opens a tab at the size of the session and makes it current, for tests with two windows
on the same app.

A tab that the page opens, from a link or `window.open`, appears in `list_tabs` but does not become
current: only `new_tab`, `switch_tab` and `close_tab` change the current tab. Such a tab is recorded
from a few milliseconds after it opens, so its very first console messages and requests can be
missing. `navigate` in that tab loads the page again with everything recorded.

After `close_tab` on the current tab, the tab used before it is current again. When the current tab
closes itself, the next tool call says so and `switch_tab` picks another. `new_tab`, `switch_tab`
and closing the recorded tab are refused while a recording runs: the recording stays on its tab.

### Inspect

| Tool | Params |
|---|---|
| `snapshot` | `selector`, `max_depth`, `interactive_only` |
| `get_element` | `selector`, `include_styles[]` |
| `evaluate` | `js` |

`snapshot` prints one line per meaningful element with a working CSS selector:

```
h1 "Fixture Page"  → #title
input [text]  → #name-input
button "Toggle dropdown"  → #toggle-dropdown
p "This section starts far below the initial viewport."  → #tall > p
```

`get_element` reports whether an element is really visible and what is hiding it (`display: none`,
`visibility: hidden`, `opacity: 0`, zero size, hidden ancestor), plus any computed styles you ask
for. `evaluate` covers app-state inspection generically — no framework-specific tools.

`evaluate` takes an expression, not a function: the server runs it as `() => (js)`. Statements go
into a function that is called at once, `(() => { const n = ...; return n; })()`, and a promise is
awaited. `() => document.title` returns `{}`, because the function is never called.

### Interact

| Tool | Params |
|---|---|
| `click` | `selector`, or `x` and `y`; `count` (2 for a double click) |
| `drag` | `from` and `to`: `{selector}` or `{x, y}`; `to` can also be `{dx, dy}` |
| `type_text` | `selector`, `text`, `clear`, `delay_ms` (pause between characters) |
| `select_option` | `selector`, and `value` or `label` |
| `press_key` | `key`, e.g. `"Meta+Enter"` |
| `hover` | `selector` |
| `scroll` | `selector` (scroll into view) or `x`/`y` delta |

Selectors are plain CSS. When one matches several elements the first is used and `match_count`
reports the total, so ambiguity is visible instead of fatal.

`click` with `x` and `y` and `drag` are for places that have no element of their own, such as
splitters, resize handles and objects on a canvas. Positions are CSS pixels of the viewport, the
same as `rect` in `screenshot` and as the bounds that `get_element` and `find` report for elements
of the main page. `drag` presses the mouse, moves it with steps in between and lets go, and returns
both points. `{dx, dy}` ends the drag at a distance from its start, which is the simple way to move
something inside a frame, where bounds are relative to the frame. It does not start HTML drag and
drop of `draggable` elements, which needs events that the mouse alone does not cause.

`select_option` chooses from a native `<select>`, which `click` cannot operate. It fires `input` and
`change`, so bindings such as Vue's `v-model` follow. When no option matches, the error lists the
options that are there.

### Frames

`snapshot`, `find`, `get_element`, `evaluate`, `click`, `drag`, `type_text`, `insert_text`,
`select_option`, `hover`, `scroll`, `wait_for` and `screenshot` take an optional `frame`: the CSS selector of an
iframe. The `selector` or `js` is then looked up in the page inside that frame.

```json
{"selector": "button.save", "frame": "[data-testid=\"document-editor-frame\"]"}
```

- Only a frame that comes from the same address as the page can be entered. Any other gives an error
  that says so.
- Selectors that `snapshot` and `find` return for a frame are for use with the same `frame`.
- Bounds reported for an element in a frame are relative to the frame, not to the page.
- `wait_for` may start before the frame exists. A frame that is not there counts as showing nothing,
  so `selector_hidden` and `text_gone` are met at once, and a timeout names the missing frame.
- Clicks and element screenshots land right when the frame is offset in the page and when the page
  is zoomed.

### Wait

| Tool | Params |
|---|---|
| `wait_for` | `condition`, `timeout_ms`, plus condition-specific params |

Conditions: `text_visible`, `text_gone` (`text`), `selector_visible`, `selector_hidden`
(`selector`), `console_matches` (`pattern`, optional `since_ms`), `network_idle` (`idle_ms`),
`js_true` (`js`). Returns `elapsed_ms`; a timeout is an error that also reports elapsed time.

### Observe

| Tool | Params |
|---|---|
| `get_console` | `pattern`, `levels[]`, `since_ms`, `max_results`, `expand_depth` |
| `get_requests` | `url_pattern`, `method`, `status[]`, `include_body`, `since_ms`, `max_results` |

Response bodies are captured when the response arrives (text responses up to 64KB), so they survive
a later navigation. Buffers hold the last 1000 console entries and 500 requests.

### Intercept requests

| Tool | Params |
|---|---|
| `intercept_requests` | `url_pattern`, `method`, `action` (`delay`, `fail`, `respond`), `delay_ms`, `status`, `body` |
| `clear_intercepts` | — |

For testing what the UI does when the backend is slow, fails or returns something unusual:

- `delay` holds a matching request for `delay_ms` and then lets it go on to the backend.
- `fail` ends it with a network error, as when the server cannot be reached.
- `respond` answers with `status` (default 200) and `body` without reaching the backend. The body is
  sent as `application/json` when it is valid JSON, else as `text/plain`.

`url_pattern` is a regular expression, as in `get_requests`. An intercept stays active until
`clear_intercepts` or the end of the session, and when several match a request the one added first
wins. Intercepted requests appear in `get_requests` with `intercepted` set to the action. No CORS
headers are added, so `respond` is meant for requests to the page's own origin.

### Capture

| Tool | Params |
|---|---|
| `screenshot` | `output_path` (absolute, required), `selector` **or** `rect {x,y,width,height}`, `zoom` |

Returns the exact path written plus the image dimensions. `zoom` here applies to that shot only and
the session zoom is restored afterwards. With `scale: 2` an element capture has twice the element's
CSS size, like a viewport capture.

### Record video

| Tool | Params |
|---|---|
| `start_recording` | `output_path` (absolute `.mp4`, required), `fps` (30 or 60), `cursor` (default true) |
| `stop_recording` | none |
| `run_steps` | `steps[]` of `{tool, arguments}` |

Records the page to H.264 at a constant frame rate, without sound. It needs
[ffmpeg](https://ffmpeg.org) on `PATH` (`brew install ffmpeg`). An existing file is never
overwritten. `stop_recording` returns when the file is playable and reports `path`, `duration_ms`,
`width`, `height`, `fps`, `bytes`, and a `warning` if the picture has a problem.

While a recording runs, a mouse pointer is drawn into the page, `click` and `hover` move it
smoothly, clicks show a ripple, and scrolling is animated. The pointer is not part of `snapshot` or
`find` results and is removed afterwards. The recording continues across `navigate`.

Time between separate tool calls ends up in the video, so put a whole scenario into one `run_steps`
call. Any other tool can be a step, plus `pause` with `ms`:

```json
{"steps": [
  {"tool": "start_recording", "arguments": {"output_path": "/Users/me/videos/demo.mp4"}},
  {"tool": "pause", "arguments": {"ms": 1500}},
  {"tool": "type_text", "arguments": {"selector": "#chat-input", "text": "Give me three tips.", "delay_ms": 45}},
  {"tool": "click", "arguments": {"selector": "#send"}},
  {"tool": "wait_for", "arguments": {"condition": "selector_visible", "selector": "#stop"}},
  {"tool": "wait_for", "arguments": {"condition": "selector_hidden", "selector": "#stop", "timeout_ms": 90000}},
  {"tool": "pause", "arguments": {"ms": 3000}},
  {"tool": "stop_recording"}
]}
```

It stops at the first failing step and names it. A running recording is left running, so call
`stop_recording` to keep what was filmed. `close_session`, a new `start_session` and quitting the
server all finish a running recording first.

With `headed: true` on a high resolution display, a recording has the display's pixel density even at
`scale: 1`.

## Terminal mode

Every tool is drivable from the shell against the bundled fixture page, using the same handler layer
as MCP mode:

```bash
./run.sh serve-fixture              # serve the test page on :8899
./run.sh demo                       # scripted end-to-end run against it

go run ./cmd -navigate URL -snapshot
go run ./cmd -navigate URL -shot /abs/path.png -selector ".card" -zoom 2
go run ./cmd -navigate URL -wait "text_visible:Ready" -timeout 45000
go run ./cmd -navigate URL -console -pattern "credit"
go run ./cmd -navigate URL -record /abs/demo.mp4 -width 1920 -height 1080 -scale 2 -click "#send" -wait-after "text_visible:Done"
go run ./cmd -navigate URL -click "#send" -wait-after "text_visible:Done" -requests -url-pattern "/api/" -body
```

`-wait` runs before interactions, `-wait-after` runs after them. `go run ./cmd -h` lists all flags.

## Testing

- `go test ./pkg/...` — pure Go: parameter extraction, buffer filtering, wait engine, capture
  validation.
- `go test ./test/` — real headless Chrome against `test/fixtures/testpage.html`, served by
  `httptest`. Each test pins one pain point: early wait return, console object expansion, filtered
  requests with body, compact snapshot whose selectors all resolve, hidden-element diagnosis,
  absolute-path capture, off-screen element capture, and the 2× zoom check. These skip cleanly when
  Chrome is not installed, and the recording tests when ffmpeg is missing. `-short` skips the one
  that records for over 30 seconds.

## Not implemented (later phases)

Persistent injected CSS/JS across navigations, full-page scroll-and-stitch, viewport presets,
fused capture-on-condition, burst capture.
Frames inside frames and frames from another origin cannot be entered.

**Known issues are listed in `docs/implementation-plan.md` under "Caveats and known issues."** JS
dialogs are dismissed automatically and reported in `get_console`, and tool calls are bounded (30s,
60s for `navigate`, `wait_for` by its own `timeout_ms`) — except `click`, `hover` and delta `scroll`,
which rod's mouse leaves unbounded.
