package browser

import (
	"fmt"
	"math"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

const (
	glideDuration = 400 * time.Millisecond
	glideStep     = 16 * time.Millisecond
)

// cursor draws a mouse pointer into the page, because a screencast does not
// contain one. It lives outside <body>, where snapshot and find never look.
type cursor struct {
	s        *Session
	pos      proto.Point
	scriptID proto.PageScriptIdentifier
}

// newCursor shows the cursor at the current mouse position, or in the middle of
// the page when the mouse has not been used yet.
func (s *Session) newCursor() (*cursor, error) {
	c := &cursor{s: s, pos: s.page.Mouse.Position()}
	if c.pos.X == 0 && c.pos.Y == 0 {
		size, err := s.Page().Eval(`() => [window.innerWidth / 2, window.innerHeight / 2]`)
		if err != nil {
			return nil, fmt.Errorf("failed to place the cursor: %w", err)
		}
		c.pos = proto.NewPoint(size.Value.Get("0").Num(), size.Value.Get("1").Num())
	}
	if err := c.persist(); err != nil {
		return nil, err
	}
	if err := c.eval(c.installJS()); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *cursor) installJS() string {
	return fmt.Sprintf("(%s)(%g, %g)", cursorJS, c.pos.X, c.pos.Y)
}

// persist makes every new document start with the cursor where it is now, so it
// survives navigation and reloads the page does by itself.
func (c *cursor) persist() error {
	page := c.s.Page()
	old := c.scriptID
	res, err := proto.PageAddScriptToEvaluateOnNewDocument{Source: c.installJS()}.Call(page)
	if err != nil {
		return fmt.Errorf("failed to install the cursor: %w", err)
	}
	c.scriptID = res.Identifier
	if old != "" {
		_ = proto.PageRemoveScriptToEvaluateOnNewDocument{Identifier: old}.Call(page)
	}
	return nil
}

func (c *cursor) eval(js string) error {
	res, err := proto.RuntimeEvaluate{Expression: js}.Call(c.s.Page())
	if err != nil {
		return fmt.Errorf("failed to draw the cursor: %w", err)
	}
	if res.ExceptionDetails != nil {
		return fmt.Errorf("failed to draw the cursor: %s", exceptionText(&proto.RuntimeExceptionThrown{ExceptionDetails: res.ExceptionDetails}))
	}
	return nil
}

// glide moves the drawn cursor and the real mouse together. The page animates
// the drawing; the mouse follows the same curve so hover effects on the way
// match what the viewer sees.
func (c *cursor) glide(to proto.Point) error {
	from := c.pos
	if from == to {
		return nil
	}
	c.pos = to
	if err := c.persist(); err != nil {
		return err
	}
	if err := c.eval(fmt.Sprintf("window.__baCursor && window.__baCursor.glide(%g, %g, %d)", to.X, to.Y, glideDuration.Milliseconds())); err != nil {
		return err
	}

	mouse := c.s.page.Mouse
	start := time.Now()
	for {
		t := float64(time.Since(start)) / float64(glideDuration)
		if t >= 1 {
			return mouse.MoveTo(to)
		}
		eased := (1 - math.Cos(math.Pi*t)) / 2
		if err := mouse.MoveTo(from.Add(to.Minus(from).Scale(eased))); err != nil {
			return err
		}
		time.Sleep(glideStep)
	}
}

func (c *cursor) ripple() error { return c.eval("window.__baCursor && window.__baCursor.ripple()") }

func (c *cursor) remove(page *rod.Page) {
	_ = proto.PageRemoveScriptToEvaluateOnNewDocument{Identifier: c.scriptID}.Call(page)
	_, _ = proto.RuntimeEvaluate{Expression: "window.__baCursor && window.__baCursor.remove()"}.Call(page)
}

// frameZoomJS is how much larger than its own CSS pixels the page of a frame
// is drawn. It is 1 outside frames and on a page that is not zoomed.
const frameZoomJS = `() => window.devicePixelRatio / window.top.devicePixelRatio`

// locate scrolls an element into view and returns a point on it, in viewport
// pixels, once it can be clicked.
func locate(el *rod.Element) (*proto.Point, error) {
	zoom, err := el.Eval(frameZoomJS)
	if err != nil {
		return nil, err
	}
	if zoom.Value.Num() == 1 {
		return el.WaitInteractable()
	}
	// Chrome reports the position of an element in a frame as if the page
	// around the frame were not zoomed. rod's check that nothing covers the
	// element would look at the wrong spot, so it is left out here.
	if err := el.ScrollIntoView(); err != nil {
		return nil, err
	}
	shape, err := el.Shape()
	if err != nil {
		return nil, err
	}
	pt := shape.OnePointInside()
	if pt == nil {
		return nil, fmt.Errorf("the element has no visible area")
	}
	scaled := pt.Scale(zoom.Value.Num())
	return &scaled, nil
}

// reach brings an element into view, smoothly while recording, and returns a
// point on it.
func (s *Session) reach(el *rod.Element) (proto.Point, error) {
	if s.Recording() {
		if err := smoothScrollTo(el); err != nil {
			return proto.Point{}, err
		}
	}
	pt, err := locate(el)
	if err != nil {
		return proto.Point{}, err
	}
	return *pt, nil
}

// mouseTo moves the mouse to a point of the viewport in the given number of
// steps. While recording with a cursor, the drawn pointer glides there instead
// and the mouse follows it, at a pace a viewer can follow.
func (s *Session) mouseTo(pt proto.Point, steps int) error {
	if a := s.activeRecording(); a != nil && a.cursor != nil {
		if err := a.cursor.glide(pt); err != nil {
			return err
		}
		return s.page.Mouse.MoveTo(pt)
	}
	return s.page.Mouse.MoveLinear(pt, steps)
}

// smoothScrollTo animates an element to the middle of the view, unless it is
// already fully visible, and waits until it has stopped moving.
func smoothScrollTo(el *rod.Element) error {
	if _, err := el.Eval(smoothScrollJS); err != nil {
		return fmt.Errorf("smooth scroll failed: %w", err)
	}
	return nil
}

const smoothScrollJS = `async () => {
	const ratio = await new Promise((resolve) => {
		const io = new IntersectionObserver((entries) => { io.disconnect(); resolve(entries[0].intersectionRatio); });
		io.observe(this);
		setTimeout(() => { io.disconnect(); resolve(1); }, 1000);
	});
	if (ratio >= 0.99) return;
	this.scrollIntoView({ behavior: 'smooth', block: 'center', inline: 'nearest' });
	const deadline = performance.now() + 3000;
	let last = null, still = 0;
	while (still < 6 && performance.now() < deadline) {
		await new Promise((resolve) => setTimeout(resolve, 16));
		const r = this.getBoundingClientRect();
		const now = r.top + ',' + r.left;
		still = now === last ? still + 1 : 0;
		last = now;
	}
}`

// cursorJS installs the overlay. Sites such as Gmail forbid innerHTML and
// inline style text (Trusted Types, CSP), so everything is built through DOM
// and CSSOM calls. The host is a popover because only the top layer is drawn
// above a page's own modal dialogs. Positions are in viewport pixels and have
// to be divided by the CSS zoom of the root element.
const cursorJS = `(x, y) => {
	if (window !== window.top) return;
	if (window.__baCursor) window.__baCursor.remove();

	const css = (el, props) => { for (const k in props) el.style.setProperty(k, props[k], 'important'); };
	const svg = (name, attrs) => {
		const el = document.createElementNS('http://www.w3.org/2000/svg', name);
		for (const k in attrs) el.setAttribute(k, attrs[k]);
		return el;
	};

	const host = document.createElement('div');
	host.setAttribute('data-ba-cursor', '');
	host.setAttribute('aria-hidden', 'true');
	host.setAttribute('popover', 'manual');
	css(host, {
		all: 'initial', display: 'block', position: 'fixed', inset: '0', width: '100%', height: '100%',
		overflow: 'hidden', 'pointer-events': 'none', 'z-index': '2147483647',
	});
	const root = host.attachShadow({ mode: 'closed' });

	const arrow = svg('svg', { width: 26, height: 26, viewBox: '0 0 24 24' });
	arrow.appendChild(svg('path', {
		d: 'M3 2 L3 19 L7.6 14.9 L10.7 21.8 L13.7 20.5 L10.7 13.8 L17 13.8 Z',
		fill: '#111', stroke: '#fff', 'stroke-width': 1.5, 'stroke-linejoin': 'round',
	}));
	css(arrow, { position: 'absolute', left: '-3px', top: '-2px', filter: 'drop-shadow(0 1px 2px rgba(0,0,0,.4))' });
	const pointer = document.createElement('div');
	css(pointer, { position: 'absolute', left: '0', top: '0' });
	pointer.appendChild(arrow);
	root.appendChild(pointer);

	const at = (px, py) => {
		const zoom = parseFloat(getComputedStyle(document.documentElement).zoom) || 1;
		return 'translate(' + px / zoom + 'px,' + py / zoom + 'px)';
	};
	// Put the overlay back if the page dropped it, and above any dialog that
	// was opened since.
	const raise = () => {
		if (!document.documentElement) return;
		if (!host.isConnected) document.documentElement.appendChild(host);
		if (host.matches(':popover-open')) host.hidePopover();
		host.showPopover();
	};

	window.__baCursor = {
		glide(nx, ny, ms) {
			raise();
			const from = at(x, y), to = at(nx, ny);
			x = nx; y = ny;
			pointer.style.transform = to;
			pointer.animate([{ transform: from }, { transform: to }], { duration: ms, easing: 'cubic-bezier(.37,0,.63,1)' });
		},
		ripple() {
			raise();
			const ring = document.createElement('div');
			css(ring, {
				position: 'absolute', left: '-28px', top: '-28px', width: '56px', height: '56px',
				'box-sizing': 'border-box', 'border-radius': '50%',
				border: '3px solid rgba(37,99,235,.9)', background: 'rgba(37,99,235,.25)',
			});
			const spot = at(x, y);
			root.insertBefore(ring, pointer);
			ring.animate(
				[
					{ transform: spot + ' scale(.2)', opacity: 1 },
					{ transform: spot + ' scale(.8)', opacity: 1, offset: 0.6 },
					{ transform: spot + ' scale(1)', opacity: 0 },
				],
				{ duration: 500, easing: 'ease-out', fill: 'forwards' },
			).onfinish = () => ring.remove();
		},
		remove() {
			observer.disconnect();
			host.remove();
			delete window.__baCursor;
		},
	};

	const observer = new MutationObserver(() => { if (document.documentElement) { observer.disconnect(); show(); } });
	const show = () => { pointer.style.transform = at(x, y); raise(); };
	if (document.documentElement) show(); else observer.observe(document, { childList: true });
}`
