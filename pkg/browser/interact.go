package browser

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
)

// Target names an element by CSS selector. With Frame, itself the CSS selector
// of an iframe, the element is looked up in the page inside that frame.
type Target struct {
	Frame    string
	Selector string
}

// frameKindJS tells an iframe that can be entered from one that cannot.
const frameKindJS = `() => {
	if (this.tagName !== 'IFRAME' && this.tagName !== 'FRAME') return 'not a frame';
	try { if (this.contentDocument) return 'ok'; } catch (e) {}
	return 'foreign';
}`

// frameOf returns the page selectors and scripts run in: page itself, or the
// document inside the iframe that the frame selector matches. Only a frame
// with the origin of its parent can be entered.
func frameOf(page *rod.Page, frame string) (*rod.Page, error) {
	if frame == "" {
		return page, nil
	}
	els, err := page.Elements(frame)
	if err != nil {
		return nil, fmt.Errorf("invalid frame selector %q: %w", frame, err)
	}
	if len(els) == 0 {
		return nil, fmt.Errorf("no element matches frame %q; snapshot lists the iframes of the page", frame)
	}
	kind, err := els[0].Eval(frameKindJS)
	if err != nil {
		return nil, fmt.Errorf("cannot enter frame %q: %w", frame, err)
	}
	switch kind.Value.Str() {
	case "not a frame":
		return nil, fmt.Errorf("frame %q is not an iframe", frame)
	case "foreign":
		return nil, fmt.Errorf("frame %q shows a page from another origin, which cannot be entered; "+
			"only frames served from the address of the page itself work", frame)
	}
	inner, err := els[0].Frame()
	if err != nil {
		return nil, fmt.Errorf("cannot enter frame %q: %w", frame, err)
	}
	return inner, nil
}

// Scope returns the session page, or with a frame selector the page inside
// that iframe, bounded by the per-call timeout.
func (s *Session) Scope(frame string) (*rod.Page, error) {
	return frameOf(s.Page(), frame)
}

// element resolves a target, reporting how many nodes matched so an ambiguous
// selector is visible in the result rather than a hard error.
func (s *Session) element(t Target) (*rod.Element, int, error) {
	page, err := s.Scope(t.Frame)
	if err != nil {
		return nil, 0, err
	}
	els, err := page.Elements(t.Selector)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid selector %q: %w", t.Selector, err)
	}
	if len(els) == 0 {
		return nil, 0, fmt.Errorf("no element matches %q; try find with text or aria_label to get a selector", t.Selector)
	}
	return els[0], len(els), nil
}

// Place is where the mouse goes: the first element matching Selector (in Frame,
// if set), or else the point X, Y of the viewport in CSS pixels. With Relative,
// X and Y are an offset from where the mouse is, for the end of a drag.
type Place struct {
	Frame    string
	Selector string
	X, Y     float64
	Relative bool
}

func (p Place) String() string {
	if p.Selector != "" {
		return fmt.Sprintf("%q", p.Selector)
	}
	return fmt.Sprintf("%g,%g", p.X, p.Y)
}

// spot turns a place into a point of the viewport, bringing an element into
// view first. count is how many elements matched a selector.
func (s *Session) spot(p Place) (pt proto.Point, count int, err error) {
	switch {
	case p.Selector != "":
		el, n, err := s.element(Target{Frame: p.Frame, Selector: p.Selector})
		if err != nil {
			return pt, 0, err
		}
		pt, err = s.reach(el)
		return pt, n, err
	case p.Relative:
		return s.page.Mouse.Position().Add(proto.NewPoint(p.X, p.Y)), 0, nil
	}
	return proto.NewPoint(p.X, p.Y), 0, nil
}

// Click clicks a place count times: 2 is a double click. It returns how many
// elements matched a selector. While recording, the pointer first moves there
// visibly.
func (s *Session) Click(p Place, count int) (int, error) {
	pt := proto.NewPoint(p.X, p.Y)
	matches := 0
	if p.Selector != "" {
		el, n, err := s.element(Target{Frame: p.Frame, Selector: p.Selector})
		if err != nil {
			return 0, err
		}
		matches = n
		if pt, err = s.reach(el); err == nil {
			err = el.WaitEnabled()
		}
		if err != nil {
			return matches, fmt.Errorf("click failed on %s: %w", p, err)
		}
	}
	if err := s.mouseTo(pt, 1); err != nil {
		return matches, fmt.Errorf("click failed on %s: %w", p, err)
	}
	if a := s.activeRecording(); a != nil && a.cursor != nil {
		if err := a.cursor.ripple(); err != nil {
			return matches, err
		}
	}
	// A double click is two clicks, the second one counted as such.
	mouse := s.page.Mouse
	for i := 1; i <= count; i++ {
		err := mouse.Down(proto.InputMouseButtonLeft, i)
		if err == nil {
			err = mouse.Up(proto.InputMouseButtonLeft, i)
		}
		if err != nil {
			return matches, fmt.Errorf("click failed on %s: %w", p, err)
		}
	}
	return matches, nil
}

// dragSteps is how many moves a drag is made of, so that the page sees the
// mouse on its way and not only at the end.
const dragSteps = 12

// Drag presses the mouse at from, moves it to to and lets go, and returns both
// points. It moves things that follow the mouse, such as splitters and objects
// in an editor. HTML drag and drop (draggable elements) needs events that the
// mouse alone does not cause.
func (s *Session) Drag(from, to Place) (start, end proto.Point, err error) {
	if start, _, err = s.spot(from); err != nil {
		return start, end, err
	}
	if err = s.mouseTo(start, 1); err != nil {
		return start, end, fmt.Errorf("drag failed at %s: %w", from, err)
	}
	mouse := s.page.Mouse
	if err = mouse.Down(proto.InputMouseButtonLeft, 1); err != nil {
		return start, end, fmt.Errorf("drag failed at %s: %w", from, err)
	}
	// Whatever happens next, the button must not stay down.
	defer func() {
		if upErr := mouse.Up(proto.InputMouseButtonLeft, 1); err == nil && upErr != nil {
			err = fmt.Errorf("drag failed at %s: %w", to, upErr)
		}
	}()

	// Only now, so that an offset counts from the start, and so that the page
	// may scroll for the target with the button already down.
	if end, _, err = s.spot(to); err != nil {
		return start, end, err
	}
	if err = s.mouseTo(end, dragSteps); err != nil {
		return start, end, fmt.Errorf("drag failed at %s: %w", to, err)
	}
	return start, end, nil
}

// TypeText types into the first element matching the selector.
func (s *Session) TypeText(t Target, text string, clear bool) (int, error) {
	selector := t.Selector
	el, count, err := s.element(t)
	if err != nil {
		return 0, err
	}
	if clear {
		if err := clearText(el); err != nil {
			return count, fmt.Errorf("failed to clear %q: %w", selector, err)
		}
	}
	if err := el.Input(text); err != nil {
		return count, fmt.Errorf("failed to type into %q: %w", selector, err)
	}
	return count, nil
}

// TypeTextSlowly types one character at a time with a pause in between, so a
// recording looks like a person typing. Each character is committed as text,
// not as a key press, so any script arrives intact and fires one input event.
func (s *Session) TypeTextSlowly(ctx context.Context, t Target, text string, clear bool, delay time.Duration) (int, error) {
	selector := t.Selector
	el, count, err := s.element(t)
	if err != nil {
		return 0, err
	}
	if clear {
		if err := clearText(el); err != nil {
			return count, fmt.Errorf("failed to clear %q: %w", selector, err)
		}
	}
	for _, ready := range []func() error{el.Focus, el.WaitEnabled, el.WaitWritable} {
		if err := ready(); err != nil {
			return count, fmt.Errorf("failed to type into %q: %w", selector, err)
		}
	}
	for i, r := range []rune(text) {
		if i > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return count, fmt.Errorf("typing into %q was cancelled after %d characters", selector, i)
			}
		}
		// Page() bounds each character, not the whole text, which can take
		// longer than one call is allowed to.
		if err := (proto.InputInsertText{Text: string(r)}).Call(s.Page()); err != nil {
			return count, fmt.Errorf("failed to type into %q: %w", selector, err)
		}
	}
	return count, nil
}

func clearText(el *rod.Element) error {
	if err := el.SelectAllText(); err != nil {
		return err
	}
	return el.Input("")
}

// Hover moves the mouse over the first element matching the target.
func (s *Session) Hover(t Target) (int, error) {
	el, count, err := s.element(t)
	if err != nil {
		return 0, err
	}
	pt, err := s.reach(el)
	if err == nil {
		err = s.mouseTo(pt, 1)
	}
	if err != nil {
		return count, fmt.Errorf("hover failed on %q: %w", t.Selector, err)
	}
	return count, nil
}

// SelectResult is the option SelectOption chose.
type SelectResult struct {
	Selector   string `json:"selector"`
	MatchCount int    `json:"match_count"`
	Value      string `json:"value"`
	Label      string `json:"label"`
}

// selectOptionJS fires input and change like a user's choice does, so that
// framework bindings such as Vue's v-model follow.
const selectOptionJS = `(by, want) => {
	if (this.tagName !== 'SELECT') return { tag: this.tagName.toLowerCase() };
	const options = Array.from(this.options);
	const hit = options.find((o) => (by === 'label' ? o.label.trim() : o.value) === want);
	if (!hit) {
		return { options: options.map((o) => JSON.stringify(o.label.trim()) + ' (value ' + JSON.stringify(o.value) + ')') };
	}
	hit.selected = true;
	this.dispatchEvent(new Event('input', { bubbles: true }));
	this.dispatchEvent(new Event('change', { bubbles: true }));
	return { value: hit.value, label: hit.label.trim() };
}`

// SelectOption chooses the option of a native <select> whose value or label,
// as named by "by", equals want.
func (s *Session) SelectOption(t Target, by, want string) (*SelectResult, error) {
	selector := t.Selector
	el, count, err := s.element(t)
	if err != nil {
		return nil, err
	}
	obj, err := el.Eval(selectOptionJS, by, want)
	if err != nil {
		return nil, fmt.Errorf("failed to select in %q: %w", selector, err)
	}
	if tag := obj.Value.Get("tag"); !tag.Nil() {
		return nil, fmt.Errorf("%q is a <%s>, not a <select>; use click for custom dropdowns", selector, tag.Str())
	}
	if options := obj.Value.Get("options"); !options.Nil() {
		var list []string
		for _, o := range options.Arr() {
			list = append(list, o.Str())
		}
		return nil, fmt.Errorf("no option with %s %q in %q; options: %s", by, want, selector, strings.Join(list, ", "))
	}
	return &SelectResult{
		Selector:   selector,
		MatchCount: count,
		Value:      obj.Value.Get("value").Str(),
		Label:      obj.Value.Get("label").Str(),
	}, nil
}

// PressKey sends a key combination such as "Enter" or "Meta+Enter".
func (s *Session) PressKey(combo string) error {
	parts := strings.Split(combo, "+")
	keys := make([]input.Key, 0, len(parts))
	for _, p := range parts {
		k, err := parseKey(strings.TrimSpace(p))
		if err != nil {
			return err
		}
		keys = append(keys, k)
	}

	ka := s.Page().KeyActions()
	for _, k := range keys[:len(keys)-1] {
		ka = ka.Press(k)
	}
	ka = ka.Type(keys[len(keys)-1])
	if err := ka.Do(); err != nil {
		return fmt.Errorf("failed to press %q: %w", combo, err)
	}
	return nil
}

// ScrollToElement scrolls the first matching element into view.
func (s *Session) ScrollToElement(t Target) (int, error) {
	selector := t.Selector
	el, count, err := s.element(t)
	if err != nil {
		return 0, err
	}
	if s.Recording() {
		return count, smoothScrollTo(el)
	}
	if err := el.ScrollIntoView(); err != nil {
		return count, fmt.Errorf("scroll failed on %q: %w", selector, err)
	}
	return count, nil
}

// scrollSteps spreads a delta scroll over glideDuration while recording.
const scrollSteps = int(glideDuration / glideStep)

// ScrollBy scrolls the page by a pixel delta.
func (s *Session) ScrollBy(x, y float64) error {
	if s.Recording() {
		for i := 0; i < scrollSteps; i++ {
			if err := s.Page().Mouse.Scroll(x/float64(scrollSteps), y/float64(scrollSteps), 1); err != nil {
				return fmt.Errorf("scroll failed: %w", err)
			}
			time.Sleep(glideStep)
		}
		return nil
	}
	if err := s.Page().Mouse.Scroll(x, y, 1); err != nil {
		return fmt.Errorf("scroll failed: %w", err)
	}
	return nil
}

var namedKeys = map[string]input.Key{
	"enter":      input.Enter,
	"return":     input.Enter,
	"tab":        input.Tab,
	"escape":     input.Escape,
	"esc":        input.Escape,
	"backspace":  input.Backspace,
	"delete":     input.Delete,
	"space":      input.Space,
	"home":       input.Home,
	"end":        input.End,
	"pageup":     input.PageUp,
	"pagedown":   input.PageDown,
	"arrowup":    input.ArrowUp,
	"arrowdown":  input.ArrowDown,
	"arrowleft":  input.ArrowLeft,
	"arrowright": input.ArrowRight,
	"up":         input.ArrowUp,
	"down":       input.ArrowDown,
	"left":       input.ArrowLeft,
	"right":      input.ArrowRight,
	"meta":       input.MetaLeft,
	"cmd":        input.MetaLeft,
	"command":    input.MetaLeft,
	"control":    input.ControlLeft,
	"ctrl":       input.ControlLeft,
	"shift":      input.ShiftLeft,
	"alt":        input.AltLeft,
	"option":     input.AltLeft,
}

func parseKey(name string) (input.Key, error) {
	if k, ok := namedKeys[strings.ToLower(name)]; ok {
		return k, nil
	}
	r := []rune(name)
	if len(r) == 1 {
		k := input.Key(r[0])
		if known(k) {
			return k, nil
		}
	}
	return 0, fmt.Errorf("unknown key %q", name)
}

// known reports whether rod has a keymap entry for the key. Key.Info panics
// when it does not.
func known(k input.Key) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	_ = k.Info()
	return true
}
