package browser

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/gomcpgo/browser_automation/pkg/monitor"
)

// tabInfoTimeout bounds reading the title and address of one tab, and
// bringing it to the front.
const tabInfoTimeout = 5 * time.Second

// Browser is a browser this server launched, and its tabs. Every tab is a
// Session with console and network buffers of its own. Tool calls act on the
// current tab, which changes only through NewTab, SwitchTab and CloseTab.
//
// A tab that a page opens is taken in as soon as the browser reports it, a few
// milliseconds after it opened. What it logged and requested before that is
// not in its buffers. Chrome can hold a new tab back until its listeners are
// in place, but for a tab from a link it then answers none of the commands
// that put them in place.
type Browser struct {
	mu         sync.Mutex
	launcher   *launcher.Launcher
	browser    *rod.Browser
	opts       Options
	tabs       []*tab // in the order they appeared
	current    *tab   // nil after the current tab closed itself
	previous   *tab   // current before the last change, to go back to
	lastID     int
	stopEvents context.CancelFunc
}

type tab struct {
	id      int
	target  proto.TargetTargetID
	session *Session
}

// Tab describes one tab to the caller.
type Tab struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Current bool   `json:"current"`
}

// ErrRecording refuses a change of tab while a recording runs: the recording
// stays on the tab where it started, and so do the tool calls.
var ErrRecording = fmt.Errorf("not while a recording runs, which stays on its tab; call stop_recording first")

// Launch starts Chrome with one blank tab.
func Launch(opts Options) (*Browser, error) {
	if opts.Width <= 0 {
		opts.Width = 1280
	}
	if opts.Height <= 0 {
		opts.Height = 800
	}
	if opts.Zoom <= 0 {
		opts.Zoom = 1
	}
	if opts.Scale <= 0 {
		opts.Scale = 1
	}

	go removeStaleProfiles(launcher.DefaultUserDataDirPrefix)

	l := launcher.New().Headless(!opts.Headed)
	if opts.Scale != 1 {
		// Headless screencast frames only get the extra pixels when the flag
		// and the emulated DeviceScaleFactor agree.
		l = l.Set("force-device-scale-factor", fmt.Sprintf("%g", opts.Scale))
	}
	if opts.ChromePath != "" {
		l = l.Bin(opts.ChromePath)
	} else if bin, exists := launcher.LookPath(); exists {
		l = l.Bin(bin)
	}
	controlURL, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("failed to launch chrome: %w", err)
	}

	br := rod.New().ControlURL(controlURL)
	if err := br.Connect(); err != nil {
		l.Cleanup()
		return nil, fmt.Errorf("failed to connect to chrome: %w", err)
	}

	b := &Browser{launcher: l, browser: br, opts: opts}

	// Tabs that a page opens, and tabs that go away, are only known from the
	// browser's events. The handlers take the lock, so they must not run
	// inside the event loop.
	ctx, cancel := context.WithCancel(context.Background())
	b.stopEvents = cancel
	go br.Context(ctx).EachEvent(
		func(e *proto.TargetTargetCreated) {
			if e.TargetInfo.Type == proto.TargetTargetInfoTypePage {
				go b.adopt(e.TargetInfo.TargetID)
			}
		},
		func(e *proto.TargetTargetDestroyed) {
			go b.forget(e.TargetID)
		},
	)()

	if _, err := b.NewTab(""); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// attach makes a tab of a page target: the size of the session and listeners
// from now on. The caller holds the lock.
func (b *Browser) attach(target proto.TargetTargetID) (*tab, error) {
	page, err := b.browser.PageFromTarget(target)
	if err != nil {
		return nil, fmt.Errorf("failed to open page: %w", err)
	}
	err = page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             b.opts.Width,
		Height:            b.opts.Height,
		DeviceScaleFactor: b.opts.Scale,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to set viewport: %w", err)
	}

	s := &Session{page: page, mon: monitor.New(), opts: b.opts, owned: true}
	if err := s.attachListeners(); err != nil {
		s.Close()
		return nil, err
	}
	b.lastID++
	t := &tab{id: b.lastID, target: target, session: s}
	b.tabs = append(b.tabs, t)
	return t, nil
}

// adopt takes in a tab that a page opened. It does not become current, and the
// current tab is put back in front of it: Chrome shows a new tab at once, and a
// page that is not shown stops drawing, which stalls clicks on it.
func (b *Browser) adopt(target proto.TargetTargetID) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.browser == nil {
		return
	}
	for _, t := range b.tabs {
		if t.target == target {
			return // one of ours, from NewTab
		}
	}
	// A failure here means the tab went away again already.
	if _, err := b.attach(target); err == nil {
		b.show(b.current)
	}
}

// show brings a tab to the front. The caller holds the lock.
func (b *Browser) show(t *tab) {
	if t != nil {
		_, _ = t.session.page.Timeout(tabInfoTimeout).Activate()
	}
}

// forget drops a tab that was closed, by the page or by CloseTab.
func (b *Browser) forget(target proto.TargetTargetID) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, t := range b.tabs {
		if t.target == target {
			b.remove(t)
			return
		}
	}
}

// remove takes a tab off the list, finishing its recording. The caller holds
// the lock.
func (b *Browser) remove(t *tab) {
	t.session.Close()
	for i, other := range b.tabs {
		if other == t {
			b.tabs = append(b.tabs[:i], b.tabs[i+1:]...)
		}
	}
	if b.previous == t {
		b.previous = nil
	}
	if b.current == t {
		b.current = nil
	}
}

func (b *Browser) setCurrent(t *tab) {
	if b.current != nil && b.current != t {
		b.previous = b.current
	}
	b.current = t
}

func (b *Browser) describe(t *tab) Tab {
	out := Tab{ID: t.id, Current: t == b.current}
	if info, err := t.session.page.Timeout(tabInfoTimeout).Info(); err == nil {
		out.Title, out.URL = info.Title, info.URL
	}
	return out
}

func (b *Browser) recording() bool {
	for _, t := range b.tabs {
		if t.session.Recording() {
			return true
		}
	}
	return false
}

// find returns the tab with the id, or an error that lists the tabs there are.
func (b *Browser) find(id int) (*tab, error) {
	var open []string
	for _, t := range b.tabs {
		if t.id == id {
			return t, nil
		}
		d := b.describe(t)
		open = append(open, fmt.Sprintf("%d %q %s", d.ID, d.Title, d.URL))
	}
	return nil, fmt.Errorf("no tab %d; open tabs: %s", id, strings.Join(open, "; "))
}

// Current returns the session of the current tab.
func (b *Browser) Current() (*Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.current == nil {
		return nil, fmt.Errorf("the current tab was closed; call list_tabs, then switch_tab")
	}
	return b.current.session, nil
}

// Recording reports whether any tab is being recorded.
func (b *Browser) Recording() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.recording()
}

// Tabs lists the open tabs in the order they appeared.
func (b *Browser) Tabs() []Tab {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]Tab, 0, len(b.tabs))
	for _, t := range b.tabs {
		out = append(out, b.describe(t))
	}
	return out
}

// NewTab opens a tab, makes it current and loads url in it, if one is given.
func (b *Browser) NewTab(url string) (*Tab, error) {
	b.mu.Lock()
	if b.recording() {
		b.mu.Unlock()
		return nil, ErrRecording
	}
	target, err := proto.TargetCreateTarget{URL: "about:blank"}.Call(b.browser)
	if err != nil {
		b.mu.Unlock()
		return nil, fmt.Errorf("failed to open a tab: %w", err)
	}
	t, err := b.attach(target.TargetID)
	if err != nil {
		b.mu.Unlock()
		return nil, err
	}
	b.setCurrent(t)
	b.mu.Unlock()

	// Not under the lock: a page can take a minute to load.
	if url != "" {
		if err := t.session.Navigate(url); err != nil {
			return nil, err
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	d := b.describe(t)
	return &d, nil
}

// SwitchTab makes the tab with the id current and brings it to the front.
func (b *Browser) SwitchTab(id int) (*Tab, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.recording() {
		return nil, ErrRecording
	}
	t, err := b.find(id)
	if err != nil {
		return nil, err
	}
	b.setCurrent(t)
	b.show(t)
	d := b.describe(t)
	return &d, nil
}

// CloseTab closes the tab with the id, or the current tab when id is 0, and
// returns the id it closed. After the current tab, the one used before it
// becomes current. The last tab is not closed: that is what Close is for.
func (b *Browser) CloseTab(id int) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	t := b.current
	if id != 0 {
		var err error
		if t, err = b.find(id); err != nil {
			return 0, err
		}
	}
	if t == nil {
		return 0, fmt.Errorf("the current tab is closed already; pass the id of a tab from list_tabs")
	}
	if len(b.tabs) == 1 {
		return 0, fmt.Errorf("this is the last tab; use close_session to end the session")
	}
	if t.session.Recording() {
		return 0, ErrRecording
	}

	wasCurrent, back := t == b.current, b.previous
	b.remove(t)
	if _, err := (proto.TargetCloseTarget{TargetID: t.target}).Call(b.browser); err != nil {
		return 0, fmt.Errorf("failed to close tab %d: %w", t.id, err)
	}
	if wasCurrent {
		if back == nil {
			back = b.tabs[len(b.tabs)-1]
		}
		b.current = back
		b.show(back)
	}
	return t.id, nil
}

// Close shuts the browser down. Running recordings are finished first.
func (b *Browser) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.stopEvents != nil {
		b.stopEvents()
		b.stopEvents = nil
	}
	var err error
	for _, t := range b.tabs {
		if closeErr := t.session.Close(); err == nil {
			err = closeErr
		}
	}
	b.tabs, b.current, b.previous = nil, nil, nil

	if b.browser != nil {
		if closeErr := b.browser.Close(); err == nil {
			err = closeErr
		}
		b.browser = nil
	}
	if b.launcher != nil {
		b.launcher.Cleanup()
		b.launcher = nil
	}
	return err
}
