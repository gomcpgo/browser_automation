# Replacing Playwright MCP in Rolltop development: required features and updates

**Date:** 2026-12-29. **Status:** in progress on branch `playwright_replacement`, see "Decisions and progress" at the end.

## Goal

The Claude sessions that develop and review Rolltop use this server instead of `@playwright/mcp`, on the Mac and on a headless Ubuntu server. This file lists what is missing for that. The parameters below are proposals, to be settled when each feature is built.

The list comes from the transcripts of past Rolltop sessions: 337 calls of Playwright's `browser_run_code_unsafe`, searched by pattern for the Playwright features they use. So the counts are approximate, and one call can count in several rows. The searches for request interception (34) and for new tabs (30) are the narrower of two that were made.

| # | Feature | Calls | Sessions |
|---|---|---|---|
| 1 | Work inside iframes | 31 | 5 |
| 2 | Choose from a dropdown | 71 | 10 |
| 3 | Delay, fail or answer a request | 34 | 11 |
| 4 | Second tab and popups | 30 | 7 |
| 5 | Mouse at a position, and drag | 9 | 5 |
| 6 | Resize during a session | 13 | not counted |

## Features

### 1. Work inside iframes

Why: Rolltop's document editor and presentation editor are pages in an iframe (`[data-testid="document-editor-frame"]` and `[data-testid="slide-editor-frame"]`). HTML artifacts, image posts and presentations are shown in iframes too. Today selectors stop at the frame element.

- An optional `frame` parameter: the CSS selector of the iframe in which `selector` or `js` is looked up.
- On `snapshot`, `find`, `get_element`, `click`, `type_text`, `insert_text`, `hover`, `scroll`, `evaluate`, `wait_for` and `screenshot`.
- Same-origin frames only. The editors are served from the app's own address. A cross-origin frame gives a clear error.
- Clicks and element screenshots must land right when the frame is offset in the page and when zoom is not 1.
- `TestIframeBehaviour` pins today's behaviour and changes with this.

### 2. Choose from a dropdown

Why: picking the model in the chat is part of nearly every test of a conversation. A native `<select>` cannot be operated with `click`.

- New tool `select_option`: `selector`, and either `value` or `label`.
- Fires `input` and `change`, so that Vue's `v-model` follows.
- When no option matches, the error lists the options that are there.

### 3. Delay, fail or answer a request

Why: reviewers test what the UI does when the backend is slow, fails or returns something unusual.

- New tool `intercept_requests`: `url_pattern`, optional `method`, and `action`:
  - `delay` with `delay_ms`, then the request goes on.
  - `fail`, as a network error.
  - `respond` with `status` and `body`, without reaching the backend.
- New tool `clear_intercepts`: removes all of them. Closing the session does so too.
- Intercepted requests still appear in `get_requests`, marked as intercepted.
- Some past scripts held a request until a later step released it. `delay` covers most of that. A separate hold and release is left out until a test needs it.

### 4. Second tab and popups

Why: tests with two windows on the same project, and links that open a new page, such as the upgrade page.

- New tools `list_tabs`, `open_tab` (`url`), `switch_tab` and `close_tab`.
- A popup opened by the page shows up in `list_tabs`. The current tab changes only with `switch_tab`.
- The other tools work on the current tab. Console and network are recorded for every tab from its start, and `get_console` and `get_requests` return those of the current tab.
- This replaces "one page" in the session model, so it touches `pkg/browser/session.go` and `listeners.go` the most. Recording stays on the tab where it started.

### 5. Mouse at a position, and drag

Why: splitters, and moving or selecting objects in the slide editor, have no element of their own to click.

- `click` takes `x` and `y` instead of `selector`, and `count` (2 for a double click).
- New tool `drag`: from a selector or a position, to a selector or a position, with moves in between so that the page sees a real drag.
- Positions are CSS pixels of the viewport, as `rect` in `screenshot`.

### 6. Resize during a session

Why: layout checks at several widths. Today the size is fixed at `start_session`, and a new session loses the state of the page.

- New tool `resize`: `width` and `height`. Refused while a recording runs, because a video has one size.

## Fixes

### Recording that is stopped right after its start

On Linux, `stop_recording` called right after `start_recording` can fail with `ffmpeg failed: exit status 234 ... Output file does not contain any stream`. `TestRecordingErrors` failed in 4 of 6 runs in a Linux container (Debian 13, arm64, Chromium 156, ffmpeg 7.1.6) and passed in 5 of 5 runs on the Mac.

Likely cause, from reading `pkg/recording/recorder.go`: `run()` takes its start time only when its goroutine wakes after the first frame. When `End()` comes before that, `feed()` finds the recording over at its first tick and writes no frame, and ffmpeg gets empty input. The repair: once a first frame has arrived, always write at least that one. First a unit test that calls `End()` right after the first frame and fails every time on the old code.

### Profile folders left after a forced kill

After SIGTERM nothing is left. After SIGKILL Chrome ends, but its profile folder stays in `$TMPDIR/rod/user-data`. The Mac had 61 of them, 373 MB, on 2026-12-29. Remove folders that no running browser uses when a session starts. `url_fetcher` had a similar problem, fixed in its commit `d690854`.

### Description of `evaluate`

It takes an expression, and statements need an IIFE. Playwright's `browser_evaluate` takes a function, so sessions that are used to it will get this wrong. Say it in the tool's description, with an example.

## Linux

- `go build` for linux/amd64 works without changes. The tests passed in the container above except `TestRecordingErrors`. It ran with `-short`, so the 30 second recording test was not run, and nothing was run on x86 or Ubuntu yet.
- Chrome runs with its sandbox on, so the server must not run as root. On Ubuntu, install Google Chrome from Google's package.
- `ffmpeg` is needed for recordings only.

## Not needed

- File upload: no past session used it. Rolltop's web mode takes a pasted path instead.
- Running Playwright scripts. `run_steps` covers fixed sequences, and logic goes into `evaluate`.

## Order

1. The recording fix, `select_option`, `resize` and the description of `evaluate`: small and independent.
2. Iframes.
3. `intercept_requests`.
4. Mouse position and `drag`.
5. Tabs, last, because they change the session model.

Each feature gets an integration test against `test/fixtures/`, written first, and the README's tool tables are updated with it.

## Updates outside this repository

- Rolltop `.mcp.json`: `browser_automation` in place of `playwright`, with the path in the form `${GOMCPGO:-<the Mac's path>}/browser_automation/bin/browser_automation`. Remove `supabase` and `supabase_admin`, since Rolltop no longer uses Supabase.
- Rolltop `CLAUDE.md` and the guides `webservice-debugging-workflow.md`, `playwright-webservice-testing.md` and `webservice-mode-limitations.md`: describe this server instead of Playwright MCP. The three tests in `e2e/` use Playwright as a library and stay.
- On the server: `filesys`, `url_fetcher`, `perplexity`, `gitlab` and this server are built there. All five compile for linux/amd64. `gitlab` needs the `mcp` repository beside it (`replace` in its `go.mod`).
- A trial on the Mac, one real task with its review, before Playwright is removed for good.

## Decisions and progress

Decided on 2026-12-29, after reading the code:

- One branch, `playwright_replacement`, for all five steps. `screen_recording` was merged into `main` first.
- Tabs are built as in `brave_automation`: one `browser.Session` per tab and a current tab. The session model itself stays. The tool is `new_tab`, not `open_tab`, so both servers use the same names.
- `switch_tab` and `new_tab` are refused while a recording runs, as in `brave_automation`.
- Rolltop's API has the same origin as the page, so `respond` adds no CORS headers.
- Whether the slide editor drags with pointer events or with HTML5 drag and drop is checked in the trial, before `drag` is built. Mouse events over CDP do not start an HTML5 drag.
- `brave_automation` and `linkedin` build against this repository and list its tools. They hide `resize`, `intercept_requests`, `clear_intercepts` and the tab tools of this server. Build and test both after every step.
- The trial on the Mac comes early, after `intercept_requests`, not after tabs.
- Stale profile folders are found through the process list, not through lock files: other rod programs keep their profiles under the same folder.

Progress:

- Step 5, tabs, is built: `list_tabs`, `new_tab`, `switch_tab`, `close_tab`. `browser.Browser` (`pkg/browser/tabs.go`) launches Chrome and owns the tabs, and `browser.Start` is gone. Tab ids are small numbers in the order the tabs appeared.
- One requirement is not met in full: a tab opened by the page is recorded from a few milliseconds after it opens, not from its start. Chrome can hold a new tab back until the listeners are in place (`Target.setAutoAttach` with `waitForDebuggerOnStart`), and that was tried. But for a tab from a `target="_blank"` link Chrome then answers none of the setup commands until the tab is let go, and rod can only send a command by waiting for its answer. `navigate` in the new tab gives a full record. A tab from `new_tab` is recorded in full.
- When the page opens a tab, Chrome puts it in front, and the opener stops drawing, which stalls clicks on it. So the current tab is brought back to the front (`adopt` in `tabs.go`).
- A bug of step 3 was found and fixed here: rod turns on the pausing of requests for every listener of `Fetch.requestPaused`, so with that listener among the session's permanent ones every request of every session went through this server, also in `brave_automation` and `linkedin`. The listener now runs only while an intercept exists, and `TestRequestsPauseOnlyWhileIntercepting` pins that.
- Step 4 is built: `click` with `x`, `y` and `count`, and `drag`. The slide editor drags with `mousedown` and the splitters come from the `splitpanes` package, so neither needs HTML drag and drop. This was read from the source, the trial has not been run yet. `drag` takes `from` and `to` as `{selector}` or `{x, y}`, and `to` also as `{dx, dy}`, a distance from the start: bounds inside a frame are relative to the frame, so a distance is the practical way to move something there. `Session.Click` now takes a `browser.Place` and a count.
- Step 3, `intercept_requests` and `clear_intercepts`, is built on the CDP Fetch domain (`pkg/browser/intercept.go`). `url_pattern` is a regular expression as in `get_requests`, `status` defaults to 200, and the first intercept that matches wins.
- Step 2, iframes, is built. `select_option` takes `frame` too. Chrome reports the position of an element in a frame as if the page around the frame were not zoomed, so clicks and element screenshots in a frame correct for the zoom themselves (`locate` in `pkg/browser/cursor.go`, `elementShot` in `pkg/capture/capture.go`). Element screenshots at `scale: 2` cropped the wrong region before, also outside frames, and are fixed with it. `Session.Click`, `Hover`, `TypeText`, `InsertText` and `ScrollToElement` now take a `browser.Target`.
- Step 1 is built: the recording fix, the removal of stale profile folders, `select_option`, `resize` and the description of `evaluate`. In the Debian 13 container the old code failed `TestRecordingErrors` in 2 of 6 runs and the new code passed 10 of 10, and the whole suite passed there with `-short`.
