package handler

import (
	"encoding/json"

	"github.com/gomcpgo/mcp/pkg/protocol"
)

// GetTools returns the tool definitions exposed over MCP.
func (h *Handler) GetTools() []protocol.Tool {
	return h.Tools()
}

// Tools returns the tool definitions minus the named ones, so a host server
// can replace start_session / close_session with its own.
func (h *Handler) Tools(exclude ...string) []protocol.Tool {
	skip := make(map[string]bool, len(exclude))
	for _, name := range exclude {
		skip[name] = true
	}
	out := make([]protocol.Tool, 0, len(allTools))
	for _, t := range allTools {
		if !skip[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// frameProp is the frame property shared by every tool that looks up an
// element or runs a script.
const frameProp = `"frame": {"type": "string", "description": "CSS selector of an iframe. The tool then works on the page inside that frame instead of the main page, and selectors it returns are for use with the same frame. The frame must come from the same address as the page. Bounds of elements in a frame are relative to the frame."},`

var allTools = []protocol.Tool{
	{
		Name: "start_session",
		Description: "Start a browser session. One browser stays open across all subsequent tool " +
			"calls, with one tab to begin with, and console/network capture begins immediately, " +
			"so get_console, get_requests and wait_for see the full history. Call this first. " +
			"Two ways to get sharper screenshots and recordings: scale adds pixels and leaves the " +
			"layout alone (1920x1080 at scale 2 is recorded in 4K), zoom enlarges the page itself " +
			"so text is bigger and the layout reflows. " +
			"JavaScript dialogs (alert/confirm/prompt) are dismissed automatically so they cannot " +
			"block the page; each one is reported in get_console at level warn.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"width": {"type": "integer", "description": "Viewport width in CSS pixels (default 1280)"},
					"height": {"type": "integer", "description": "Viewport height in CSS pixels (default 800)"},
					"headed": {"type": "boolean", "description": "Show a real browser window instead of running headless (default false). Use when a human must click something, e.g. an approval gate."},
					"zoom": {"type": "number", "description": "Page zoom applied to every page and re-applied after navigation (default 1). 2 makes everything twice as large."},
					"scale": {"type": "number", "description": "Device pixels per CSS pixel (default 1). 2 doubles the width and height of viewport screenshots and recordings without changing the layout."}
				}
			}`),
	},
	{
		Name:        "close_session",
		Description: "Close the browser session and discard its console and network buffers. A running recording is finished first.",
		InputSchema: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	{
		Name: "list_tabs",
		Description: "List the tabs of the session with id, title, URL and which one is current. " +
			"Every other tool acts on the current tab, and get_console and get_requests return " +
			"what that tab logged and requested. A tab that the page opens, from a link or " +
			"window.open, appears here and is recorded from its start, but does not become " +
			"current by itself.",
		InputSchema: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	{
		Name:        "new_tab",
		Description: "Open another tab, at the size of the session, and make it current. For tests with two windows on the same app. Refused while a recording runs.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"url": {"type": "string", "description": "Absolute URL to load in the new tab (default: a blank page)"}
				}
			}`),
	},
	{
		Name:        "switch_tab",
		Description: "Make another tab current, so that the other tools act on it. Each tab keeps its page, console and requests. Refused while a recording runs.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"id": {"type": "integer", "description": "Id of the tab, from list_tabs"}
				},
				"required": ["id"]
			}`),
	},
	{
		Name:        "close_tab",
		Description: "Close a tab. After the current tab is closed, the one used before it becomes current. The last tab cannot be closed: use close_session.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"id": {"type": "integer", "description": "Id of the tab, from list_tabs (default: the current tab)"}
				}
			}`),
	},
	{
		Name: "navigate",
		Description: "Navigate the session page to a URL and wait for the load event. Session " +
			"zoom is re-applied after the load.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"url": {"type": "string", "description": "Absolute URL, e.g. http://localhost:3000/chat"}
				},
				"required": ["url"]
			}`),
	},
	{
		Name: "resize",
		Description: "Change the size of the page during a session, keeping the page and its " +
			"state, to check a layout at several widths. Refused while a recording runs.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"width": {"type": "integer", "description": "Viewport width in CSS pixels"},
					"height": {"type": "integer", "description": "Viewport height in CSS pixels"}
				},
				"required": ["width", "height"]
			}`),
	},
	{
		Name: "snapshot",
		Description: "Compact outline of the visible page: one line per meaningful element with a " +
			"CSS selector that is verified unique where possible. Far smaller than an " +
			"accessibility dump. Feed the printed selectors straight into click, type_text, " +
			"get_element or screenshot.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "Scope the outline to this element's subtree (default: whole body)"},
					"max_depth": {"type": "integer", "description": "Maximum nesting levels to descend (default 12)"},
					"interactive_only": {"type": "boolean", "description": "List only links, buttons, inputs and other interactive elements (default false)"}
				}
			}`),
	},
	{
		Name: "get_element",
		Description: "Inspect one element: text, all attributes, bounds, whether it is actually " +
			"visible and what is hiding it (display:none, visibility, opacity, zero size or a " +
			"hidden ancestor), plus any computed styles you ask for. Use this when an element " +
			"is in the DOM but does not behave as expected.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector. If it matches several elements the first is used and match_count reports the total."},
					"include_styles": {"type": "array", "items": {"type": "string"}, "description": "Extra computed CSS properties to return, e.g. [\"z-index\", \"pointer-events\", \"overflow\"]. display, visibility and opacity are always included."}
				},
				"required": ["selector"]
			}`),
	},
	{
		Name: "click",
		Description: "Click the first element matching the selector, scrolling it into view first, " +
			"or click a point of the viewport given as x and y, for places that have no element " +
			"of their own. count 2 is a double click.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector of the element to click. Pass this or x and y."},
					"x": {"type": "number", "description": "Horizontal position in CSS pixels of the viewport, as in the rect of screenshot and in the bounds get_element and find report for elements of the main page"},
					"y": {"type": "number", "description": "Vertical position in CSS pixels of the viewport"},
					"count": {"type": "integer", "description": "Number of clicks (default 1); 2 for a double click"}
				}
			}`),
	},
	{
		Name: "drag",
		Description: "Press the mouse at one place, move it to another with moves in between, and " +
			"let go. For things that follow the mouse and cannot be clicked: splitters, resize " +
			"handles, objects on a canvas. Each end is an element or a point of the viewport, and " +
			"the end can also be an offset from the start, which is the easy way to move " +
			"something by a distance. Returns both points. It does not start HTML drag and drop " +
			"of draggable elements.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"from": {
						"type": "object",
						"description": "Where the mouse goes down: {\"selector\": \"...\"} for the middle of an element, or {\"x\": 300, \"y\": 120} in CSS pixels of the viewport",
						"properties": {
							"selector": {"type": "string"},
							"x": {"type": "number"},
							"y": {"type": "number"}
						}
					},
					"to": {
						"type": "object",
						"description": "Where the mouse is let go: {\"selector\": \"...\"}, {\"x\": 500, \"y\": 120}, or {\"dx\": 200, \"dy\": 0} as a distance from the start in CSS pixels of the viewport",
						"properties": {
							"selector": {"type": "string"},
							"x": {"type": "number"},
							"y": {"type": "number"},
							"dx": {"type": "number"},
							"dy": {"type": "number"}
						}
					},
					"frame": {"type": "string", "description": "CSS selector of an iframe in which the selectors of from and to are looked up. Points and distances are always those of the whole viewport."}
				},
				"required": ["from", "to"]
			}`),
	},
	{
		Name:        "type_text",
		Description: "Type text into the first element matching the selector.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector of the input, textarea or contenteditable element"},
					"text": {"type": "string", "description": "Text to type"},
					"clear": {"type": "boolean", "description": "Clear existing content before typing (default false)"},
					"delay_ms": {"type": "integer", "description": "Pause between characters, so a recording shows the text being typed (default 0: all at once). 40 to 60 looks natural."}
				},
				"required": ["selector", "text"]
			}`),
	},
	{
		Name: "insert_text",
		Description: "Insert text into an editor where Enter means submit (chat composers, " +
			"rich-text editors such as Lexical/ProseMirror/Slate) without sending it. Each line " +
			"is committed as a unit, so any Unicode script arrives intact, and line breaks are " +
			"sent as Shift+Enter by default. Never presses a trailing Enter: submit afterwards " +
			"with press_key Enter once you have checked the returned text. Prefer this over " +
			"type_text for multi-line messages.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector of the editor; it is focused first. Use find (role textbox, aria_label, placeholder) to get one."},
					"text": {"type": "string", "description": "Text to insert; may contain newlines"},
					"newline": {"type": "string", "enum": ["shift_enter", "enter", "none"], "description": "How to send each newline: shift_enter (default, a soft line break in most chat editors), enter (a key press that may submit), none (newlines become spaces)"},
					"clear": {"type": "boolean", "description": "Select all and delete existing content first (default false)"}
				},
				"required": ["selector", "text"]
			}`),
	},
	{
		Name: "find",
		Description: "Locate elements by what a user sees rather than by id or class: visible " +
			"text, aria-label, ARIA role (explicit or implicit), title or placeholder. Criteria " +
			"are ANDed and matched case-insensitively as substrings (role is exact). Only the " +
			"innermost matching elements are returned, each with a selector you can pass to " +
			"click, insert_text or screenshot. Use this on apps with generated class names.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"text": {"type": "string", "description": "Visible text substring, e.g. \"Daily Mantras\""},
					"aria_label": {"type": "string", "description": "aria-label substring, e.g. \"Updates\""},
					"role": {"type": "string", "description": "Exact ARIA role, explicit or implicit: button, link, textbox, listitem, heading, ..."},
					"title": {"type": "string", "description": "title attribute substring"},
					"placeholder": {"type": "string", "description": "placeholder attribute substring"},
					"within": {"type": "string", "description": "Only search inside this element (CSS selector)"},
					"visible_only": {"type": "boolean", "description": "Skip elements that are not rendered (default true)"},
					"max_results": {"type": "integer", "description": "Maximum matches to return (default 10); total reports how many there were"}
				}
			}`),
	},
	{
		Name: "select_option",
		Description: "Choose an option of a native <select>, which click cannot operate. Pass " +
			"either value or label. Fires input and change, so framework bindings follow. When " +
			"nothing matches, the error lists the options.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector of the <select>"},
					"value": {"type": "string", "description": "The option's value attribute, matched exactly"},
					"label": {"type": "string", "description": "The option's visible text, matched exactly"}
				},
				"required": ["selector"]
			}`),
	},
	{
		Name: "press_key",
		Description: "Press a key or key combination on the focused element, e.g. \"Enter\", " +
			"\"Escape\", \"Meta+Enter\", \"Control+a\".",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"key": {"type": "string", "description": "Key name, optionally with modifiers joined by '+': Meta, Control, Shift, Alt plus a key such as Enter, Tab, Escape, ArrowDown or a single character"}
				},
				"required": ["key"]
			}`),
	},
	{
		Name:        "hover",
		Description: "Move the mouse over the first element matching the selector, to trigger hover states.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "CSS selector of the element to hover"}
				},
				"required": ["selector"]
			}`),
	},
	{
		Name: "scroll",
		Description: "Scroll an element into view, or scroll the page by a pixel delta. Pass either " +
			"selector or x/y.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"selector": {"type": "string", "description": "Scroll this element into view"},
					"x": {"type": "number", "description": "Horizontal scroll delta in pixels"},
					"y": {"type": "number", "description": "Vertical scroll delta in pixels (positive scrolls down)"}
				}
			}`),
	},
	{
		Name: "wait_for",
		Description: "Wait until a real condition holds, then return the elapsed time. Use this " +
			"instead of sleeping. Conditions: text_visible / text_gone (needs text), " +
			"selector_visible / selector_hidden (needs selector), console_matches (needs pattern; " +
			"searches buffered history too), network_idle (no in-flight requests for idle_ms), " +
			"js_true (needs js). Set timeout_ms as generously as the operation really needs.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"condition": {"type": "string", "enum": ["text_visible", "text_gone", "selector_visible", "selector_hidden", "console_matches", "network_idle", "js_true"], "description": "Which condition to wait for"},
					"text": {"type": "string", "description": "For text_visible / text_gone: the text to look for in visible elements"},
					"selector": {"type": "string", "description": "For selector_visible / selector_hidden: the CSS selector"},
					"pattern": {"type": "string", "description": "For console_matches: a Go regular expression matched against rendered console messages"},
					"js": {"type": "string", "description": "For js_true: a JS expression evaluated in the page until it is truthy, e.g. \"document.querySelectorAll('.msg').length > 3\""},
					"idle_ms": {"type": "integer", "description": "For network_idle: quiet period required, in milliseconds (default 500)"},
					"since_ms": {"type": "integer", "description": "For console_matches: only consider messages from the last N milliseconds (default: whole session)"},
					"timeout_ms": {"type": "integer", "description": "Give up after this many milliseconds (default 10000). Long operations can use 60000+."}
				},
				"required": ["condition"]
			}`),
	},
	{
		Name: "get_console",
		Description: "Read buffered console output. Logged objects are captured fully serialized, " +
			"so nested payloads are readable instead of collapsing to \"Object\". Filter by " +
			"regex pattern, level and age to keep results small.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"pattern": {"type": "string", "description": "Go regular expression matched against the rendered message"},
					"levels": {"type": "array", "items": {"type": "string"}, "description": "Levels to include: log, info, warn, error, debug"},
					"since_ms": {"type": "integer", "description": "Only messages from the last N milliseconds"},
					"max_results": {"type": "integer", "description": "Most recent N matches (default 50)"},
					"expand_depth": {"type": "integer", "description": "How deep to print nested objects before collapsing (default 5)"}
				}
			}`),
	},
	{
		Name: "get_requests",
		Description: "Read buffered network requests with status, timing and, on request, the " +
			"response body (captured at response time, so it survives navigation). Filter by URL " +
			"regex, method, status and age instead of dumping everything.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"url_pattern": {"type": "string", "description": "Go regular expression matched against the request URL, e.g. \"/api/chat\""},
					"method": {"type": "string", "description": "HTTP method filter, e.g. POST"},
					"status": {"type": "array", "items": {"type": "integer"}, "description": "Only these response status codes"},
					"include_body": {"type": "boolean", "description": "Include captured response bodies (text responses up to 64KB)"},
					"since_ms": {"type": "integer", "description": "Only requests started in the last N milliseconds"},
					"max_results": {"type": "integer", "description": "Most recent N matches (default 20)"}
				}
			}`),
	},
	{
		Name: "intercept_requests",
		Description: "From now on, delay, fail or answer the requests of the page that match, to " +
			"test what the UI does when the backend is slow, fails or returns something unusual. " +
			"Stays active until clear_intercepts or the end of the session. When several " +
			"intercepts match a request, the one added first wins. Intercepted requests are " +
			"marked in get_requests.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"url_pattern": {"type": "string", "description": "Go regular expression matched against the request URL, e.g. \"/api/chat$\""},
					"method": {"type": "string", "description": "Only requests with this HTTP method, e.g. POST (default: any)"},
					"action": {"type": "string", "enum": ["delay", "fail", "respond"], "description": "delay: hold the request for delay_ms, then let it go on to the backend. fail: a network error, as when the server cannot be reached. respond: answer with status and body without reaching the backend."},
					"delay_ms": {"type": "integer", "description": "For delay: milliseconds to hold the request"},
					"status": {"type": "integer", "description": "For respond: HTTP status (default 200)"},
					"body": {"type": "string", "description": "For respond: the response body. Sent as application/json when it is valid JSON, else as text/plain."}
				},
				"required": ["url_pattern", "action"]
			}`),
	},
	{
		Name:        "clear_intercepts",
		Description: "Remove every intercept added with intercept_requests, so requests reach the backend again.",
		InputSchema: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	{
		Name: "evaluate",
		Description: "Evaluate a JavaScript expression in the page and return its JSON value. Use " +
			"it to read application state directly, e.g. app store contents, computed values or " +
			"element counts. It takes an expression, not a function and not statements: the server " +
			"runs it as () => (js). \"() => document.title\" returns {}, because the function is " +
			"never called. For statements wrap them in a function that is called at " +
			"once: \"(() => { const n = document.querySelectorAll('.message'); return n.length; })()\". " +
			"A promise is awaited, so \"(async () => { ... })()\" works too.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"js": {"type": "string", "description": "JS expression, e.g. \"document.querySelectorAll('.message').length\" or \"window.__store.state\""}
				},
				"required": ["js"]
			}`),
	},
	{
		Name: "screenshot",
		Description: "Write a PNG to an exact absolute path. Capture the viewport, one element " +
			"(selector) or an explicit rect. Pass zoom to re-render at a higher scale for a sharp " +
			"crop: zoom 2 on an element gives roughly twice its CSS pixel dimensions. Returns the " +
			"path written and the image dimensions.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					` + frameProp + `
					"output_path": {"type": "string", "description": "Absolute path of the PNG to write. Parent directories are created."},
					"selector": {"type": "string", "description": "Capture just this element's box. Mutually exclusive with rect."},
					"rect": {
						"type": "object",
						"description": "Capture this region of the viewport, in CSS pixels. Mutually exclusive with selector.",
						"properties": {
							"x": {"type": "number"},
							"y": {"type": "number"},
							"width": {"type": "number"},
							"height": {"type": "number"}
						}
					},
					"zoom": {"type": "number", "description": "Render at this zoom for this shot only, then restore the session zoom. Layout reflows, so the element box changes too."}
				},
				"required": ["output_path"]
			}`),
	},
	{
		Name: "start_recording",
		Description: "Start recording the page to an H.264 MP4 at a constant frame rate, without sound. " +
			"Returns once the first frame is in; finish with stop_recording. Every second between " +
			"tool calls ends up in the video, so put start_recording, the actions and " +
			"stop_recording into one run_steps call. The recording follows this one tab and " +
			"continues across navigate. While it runs, click, hover and scroll move smoothly. " +
			"Use scale on start_session for 4K. Needs ffmpeg on PATH.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"output_path": {"type": "string", "description": "Absolute path of the .mp4 to write. Parent directories are created. An existing file is never overwritten."},
					"fps": {"type": "integer", "enum": [30, 60], "description": "Frame rate of the video (default 30)"},
					"cursor": {"type": "boolean", "description": "Draw a mouse pointer with a ripple on each click (default true)"}
				},
				"required": ["output_path"]
			}`),
	},
	{
		Name: "stop_recording",
		Description: "Finish the running recording. The file is complete and playable when this " +
			"returns. Reports path, duration_ms, width, height, fps, bytes and a warning if " +
			"something went wrong with the picture.",
		InputSchema: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	{
		Name: "run_steps",
		Description: "Run several tools one after another in a single call, with no delay between " +
			"them. Use it for recordings, where time spent between separate calls would show up as " +
			"dead time in the video. Any other tool can be a step, plus pause with ms, which holds " +
			"the picture so viewers can read. Stops at the first failing step and names it; a " +
			"running recording is then left running. Returns one line per step, not the steps' " +
			"full output. When waiting for a streamed answer, first wait for its busy indicator to " +
			"appear and then for it to go away.",
		InputSchema: json.RawMessage(`{
				"type": "object",
				"properties": {
					"steps": {
						"type": "array",
						"description": "Steps in order, e.g. [{\"tool\": \"click\", \"arguments\": {\"selector\": \"#send\"}}, {\"tool\": \"pause\", \"arguments\": {\"ms\": 1500}}]",
						"items": {
							"type": "object",
							"properties": {
								"tool": {"type": "string", "description": "Tool name, or pause"},
								"arguments": {"type": "object", "description": "Arguments of that tool"}
							},
							"required": ["tool"]
						}
					}
				},
				"required": ["steps"]
			}`),
	},
}
