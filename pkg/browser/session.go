package browser

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/gomcpgo/browser_automation/pkg/monitor"
)

// Options configures a browser session.
type Options struct {
	Width      int
	Height     int
	Headed     bool
	Zoom       float64
	Scale      float64 // device pixels per CSS pixel
	ChromePath string
}

// Session is one persistent page with console and network listeners attached,
// so buffers hold history from the moment the session was created.
//
// A session is either a tab of a Browser this server launched (owned), or
// wraps a page of a browser someone else runs (Wrap). Close never closes the
// page: that is up to the Browser, or to the caller of Wrap.
type Session struct {
	mu         sync.Mutex
	page       *rod.Page
	mon        *monitor.Monitor
	opts       Options
	owned      bool
	stopEvents context.CancelFunc

	recMu   sync.Mutex
	active  *activeRecording
	recView RecordingView

	icMu          sync.Mutex
	intercepts    []Intercept
	stopIntercept context.CancelFunc
}

// WrapOptions configures a session built around an existing page.
type WrapOptions struct {
	// Zoom is the CSS zoom re-applied after navigation and used for
	// screenshots. Zero means 1, which leaves the page untouched.
	Zoom float64
}

// Wrap builds a session around a page owned by the caller, for example one tab
// of a browser that must outlive this process. It attaches the console,
// network and dialog listeners and applies no viewport override, except while
// recording with a RecordingView. Close detaches the listeners and never closes
// the page or its browser.
func Wrap(page *rod.Page, opts WrapOptions) (*Session, error) {
	if page == nil {
		return nil, fmt.Errorf("cannot wrap a nil page")
	}
	if opts.Zoom <= 0 {
		opts.Zoom = 1
	}

	s := &Session{
		page:  page,
		mon:   monitor.New(),
		opts:  Options{Headed: true, Zoom: opts.Zoom},
		owned: false,
	}
	if err := s.attachListeners(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Owned reports whether the page belongs to a browser this server launched
// (true), where the size of the page is the server's to set, or is a page
// owned elsewhere (false).
func (s *Session) Owned() bool { return s.owned }

// Close finishes a running recording, removes the intercepts and stops the
// event listeners. The page and its browser are left exactly as they are.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	if s.Recording() {
		_, err = s.StopRecording()
	}
	if s.page != nil {
		// A page that stays open must not keep pausing its requests.
		s.ClearIntercepts()
	}
	if s.stopEvents != nil {
		s.stopEvents()
		s.stopEvents = nil
	}
	s.page = nil
	return err
}

// opTimeout bounds a single tool call, and navTimeout a navigation. Without a
// bound, anything that blocks the page (a JS dialog, a runaway script) would
// hang the caller forever.
const (
	opTimeout  = 30 * time.Second
	navTimeout = 60 * time.Second

	// waitGrace lets the wait loop notice its own deadline before the page
	// context cuts the in-flight poll short.
	waitGrace = 500 * time.Millisecond
)

// Page exposes the live page, bounded by the per-call timeout, for the snapshot
// and capture packages.
func (s *Session) Page() *rod.Page { return s.page.Timeout(opTimeout) }

// Monitor exposes the event buffers.
func (s *Session) Monitor() *monitor.Monitor { return s.mon }

// Zoom returns the session zoom level.
func (s *Session) Zoom() float64 { return s.opts.Zoom }

// Info returns the session settings and the current page URL and title.
func (s *Session) Info() map[string]interface{} {
	info := map[string]interface{}{
		"headed": s.opts.Headed,
		"zoom":   s.opts.Zoom,
	}
	if s.opts.Width > 0 && s.opts.Height > 0 {
		info["width"] = s.opts.Width
		info["height"] = s.opts.Height
	}
	if s.opts.Scale > 0 {
		info["scale"] = s.opts.Scale
	}
	if pi, err := s.page.Info(); err == nil {
		info["url"] = pi.URL
		info["title"] = pi.Title
	}
	return info
}

// Navigate loads a URL, waits for the load event and re-applies session zoom.
func (s *Session) Navigate(url string) error {
	page := s.page.Timeout(navTimeout)

	if err := page.Navigate(url); err != nil {
		return fmt.Errorf("navigation failed: %w", err)
	}
	if err := page.WaitLoad(); err != nil {
		return fmt.Errorf("page load failed: %w", err)
	}
	return s.ApplyZoom(s.opts.Zoom)
}

// Resize changes the size of the page and keeps everything else, so a layout
// can be checked at several widths without losing the state of the page.
func (s *Session) Resize(width, height int) error {
	if !s.owned {
		return fmt.Errorf("resize is not available here: the window belongs to a browser this server did not start")
	}
	if s.Recording() {
		return fmt.Errorf("cannot resize while a recording runs, because a video has one size; call stop_recording first")
	}
	err := s.Page().SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             width,
		Height:            height,
		DeviceScaleFactor: s.opts.Scale,
	})
	if err != nil {
		return fmt.Errorf("failed to resize: %w", err)
	}
	s.opts.Width, s.opts.Height = width, height
	return nil
}

// ApplyZoom sets the page zoom, the documented sharpness lever. It is
// idempotent: a page that already carries the zoom is left alone, so the reflow
// pause is only paid when the zoom actually changes. Layout reflows, so callers
// must locate elements after zooming.
func (s *Session) ApplyZoom(zoom float64) error {
	if zoom <= 0 {
		zoom = 1
	}

	obj, err := s.Page().Eval(`(want) => {
		if (document.documentElement.style.zoom === want) return true;
		document.documentElement.style.zoom = want;
		return false;
	}`, fmt.Sprintf("%g", zoom))
	if err != nil {
		return fmt.Errorf("failed to apply zoom: %w", err)
	}
	if obj.Value.Bool() {
		return nil
	}

	// Give the browser a frame to reflow at the new zoom.
	time.Sleep(150 * time.Millisecond)
	return nil
}

// Eval runs a JS expression in the page and returns its JSON value.
func (s *Session) Eval(js string) (interface{}, error) {
	return s.EvalIn("", js)
}

// EvalIn is Eval inside the iframe that the frame selector matches.
func (s *Session) EvalIn(frame, js string) (interface{}, error) {
	page, err := s.Scope(frame)
	if err != nil {
		return nil, err
	}
	obj, err := page.Eval(fmt.Sprintf(`() => (%s)`, js))
	if err != nil {
		return nil, fmt.Errorf("evaluate failed: %w", err)
	}
	return obj.Value.Val(), nil
}

// WaitFor blocks until the condition is met or the timeout expires. The wait's
// own deadline is pushed down into the page, so a blocked page fails the wait on
// time instead of hanging past it.
func (s *Session) WaitFor(ctx context.Context, p monitor.WaitParams) (int, error) {
	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(p.TimeoutMs)*time.Millisecond+waitGrace)
	defer cancel()

	// The frame is looked up at every poll: it may not exist yet, and it gets
	// a new document when it navigates. Until it can be entered nothing in it
	// is visible, which is an answer and not an error.
	var frameErr error
	page := s.page.Context(waitCtx)
	eval := func(js string) (bool, error) {
		scope, err := frameOf(page, p.Frame)
		if frameErr = err; err != nil {
			return false, nil
		}
		obj, err := scope.Eval(js)
		if err != nil {
			return false, err
		}
		v, _ := obj.Value.Val().(bool)
		return v, nil
	}
	elapsed, err := monitor.Wait(ctx, s.mon, eval, p)
	if err != nil && frameErr != nil {
		err = fmt.Errorf("%w: %v", err, frameErr)
	}
	return elapsed, err
}
