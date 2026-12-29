package handler

import (
	"context"
	"fmt"
	"time"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

// hasPoint reports whether m gives both coordinates under the two keys, and
// fails when it gives only one of them.
func hasPoint(m map[string]interface{}, xKey, yKey string) (bool, error) {
	_, hasX := m[xKey]
	_, hasY := m[yKey]
	if hasX != hasY {
		return false, fmt.Errorf("%s and %s go together", xKey, yKey)
	}
	return hasX, nil
}

func (h *Handler) handleClick(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	place := browser.Place{}
	if place.Selector, err = optString(args, "selector"); err != nil {
		return errorResponse(err)
	}
	if place.Frame, err = optString(args, "frame"); err != nil {
		return errorResponse(err)
	}
	atPoint, err := hasPoint(args, "x", "y")
	if err != nil {
		return errorResponse(err)
	}
	if atPoint == (place.Selector != "") {
		return errorResponse(fmt.Errorf("pass either selector or x and y, not both"))
	}
	if atPoint && place.Frame != "" {
		return errorResponse(fmt.Errorf("frame needs selector: x and y are a point of the whole viewport"))
	}
	if place.X, err = optFloat(args, "x", 0); err != nil {
		return errorResponse(err)
	}
	if place.Y, err = optFloat(args, "y", 0); err != nil {
		return errorResponse(err)
	}
	count, err := optInt(args, "count", 1)
	if err != nil {
		return errorResponse(err)
	}
	if count < 1 || count > 3 {
		return errorResponse(fmt.Errorf("count must be 1, 2 or 3"))
	}

	matches, err := sess.Click(place, count)
	if err != nil {
		return errorResponse(err)
	}
	if atPoint {
		return jsonResponse(map[string]interface{}{"clicked": map[string]float64{"x": place.X, "y": place.Y}})
	}
	return jsonResponse(map[string]interface{}{"clicked": place.Selector, "match_count": matches})
}

// reqPlace reads one end of a drag: {selector}, {x, y} or, where allowed,
// {dx, dy}.
func reqPlace(args map[string]interface{}, key, frame string, offsetAllowed bool) (browser.Place, error) {
	place := browser.Place{Frame: frame}
	kinds := "selector, or x and y"
	if offsetAllowed {
		kinds += ", or dx and dy"
	}
	if args[key] == nil {
		return place, fmt.Errorf("%s is required: an object with %s", key, kinds)
	}
	m, ok := args[key].(map[string]interface{})
	if !ok {
		return place, fmt.Errorf("%s must be an object with %s", key, kinds)
	}

	var err error
	if place.Selector, err = optString(m, "selector"); err != nil {
		return place, fmt.Errorf("%s.%w", key, err)
	}
	atPoint, err := hasPoint(m, "x", "y")
	if err != nil {
		return place, fmt.Errorf("%s: %w", key, err)
	}
	byOffset, err := hasPoint(m, "dx", "dy")
	if err != nil {
		return place, fmt.Errorf("%s: %w", key, err)
	}
	if byOffset && !offsetAllowed {
		return place, fmt.Errorf("%s must have %s", key, kinds)
	}
	given := 0
	for _, is := range []bool{place.Selector != "", atPoint, byOffset} {
		if is {
			given++
		}
	}
	if given == 0 {
		return place, fmt.Errorf("%s must have %s", key, kinds)
	}
	if given > 1 {
		return place, fmt.Errorf("%s: pass only one of %s", key, kinds)
	}

	xKey, yKey := "x", "y"
	if byOffset {
		xKey, yKey, place.Relative = "dx", "dy", true
	}
	if place.X, err = optFloat(m, xKey, 0); err != nil {
		return place, fmt.Errorf("%s.%w", key, err)
	}
	if place.Y, err = optFloat(m, yKey, 0); err != nil {
		return place, fmt.Errorf("%s.%w", key, err)
	}
	return place, nil
}

func (h *Handler) handleDrag(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	frame, err := optString(args, "frame")
	if err != nil {
		return errorResponse(err)
	}
	from, err := reqPlace(args, "from", frame, false)
	if err != nil {
		return errorResponse(err)
	}
	to, err := reqPlace(args, "to", frame, true)
	if err != nil {
		return errorResponse(err)
	}

	start, end, err := sess.Drag(from, to)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{
		"from": map[string]float64{"x": start.X, "y": start.Y},
		"to":   map[string]float64{"x": end.X, "y": end.Y},
	})
}

func (h *Handler) handleTypeText(ctx context.Context, args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	target, err := reqTarget(args)
	if err != nil {
		return errorResponse(err)
	}
	selector := target.Selector
	text, err := optString(args, "text")
	if err != nil {
		return errorResponse(err)
	}
	clear, err := optBool(args, "clear", false)
	if err != nil {
		return errorResponse(err)
	}
	delayMs, err := optInt(args, "delay_ms", 0)
	if err != nil {
		return errorResponse(err)
	}
	if delayMs < 0 {
		return errorResponse(fmt.Errorf("delay_ms must not be negative"))
	}

	var count int
	if delayMs > 0 {
		count, err = sess.TypeTextSlowly(ctx, target, text, clear, time.Duration(delayMs)*time.Millisecond)
	} else {
		count, err = sess.TypeText(target, text, clear)
	}
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"typed_into": selector, "match_count": count})
}

func (h *Handler) handleInsertText(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	target, err := reqTarget(args)
	if err != nil {
		return errorResponse(err)
	}
	text, err := optString(args, "text")
	if err != nil {
		return errorResponse(err)
	}
	newline, err := optString(args, "newline")
	if err != nil {
		return errorResponse(err)
	}
	clear, err := optBool(args, "clear", false)
	if err != nil {
		return errorResponse(err)
	}
	result, err := sess.InsertText(target, text, newline, clear)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(result)
}

func (h *Handler) handleSelectOption(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	target, err := reqTarget(args)
	if err != nil {
		return errorResponse(err)
	}
	// Presence decides, not content: the empty value is a real option.
	_, hasValue := args["value"]
	_, hasLabel := args["label"]
	if hasValue == hasLabel {
		return errorResponse(fmt.Errorf("pass either value or label, not both"))
	}
	by := "value"
	if hasLabel {
		by = "label"
	}
	want, err := optString(args, by)
	if err != nil {
		return errorResponse(err)
	}
	result, err := sess.SelectOption(target, by, want)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(result)
}

func (h *Handler) handlePressKey(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	key, err := reqString(args, "key")
	if err != nil {
		return errorResponse(err)
	}
	if err := sess.PressKey(key); err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"pressed": key})
}

func (h *Handler) handleHover(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	target, err := reqTarget(args)
	if err != nil {
		return errorResponse(err)
	}
	selector := target.Selector
	count, err := sess.Hover(target)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"hovered": selector, "match_count": count})
}

func (h *Handler) handleScroll(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	selector, err := optString(args, "selector")
	if err != nil {
		return errorResponse(err)
	}
	frame, err := optString(args, "frame")
	if err != nil {
		return errorResponse(err)
	}
	if frame != "" && selector == "" {
		return errorResponse(fmt.Errorf("frame needs selector: it names the frame the selector is looked up in"))
	}
	x, err := optFloat(args, "x", 0)
	if err != nil {
		return errorResponse(err)
	}
	y, err := optFloat(args, "y", 0)
	if err != nil {
		return errorResponse(err)
	}

	if selector != "" {
		count, err := sess.ScrollToElement(browser.Target{Frame: frame, Selector: selector})
		if err != nil {
			return errorResponse(err)
		}
		return jsonResponse(map[string]interface{}{"scrolled_to": selector, "match_count": count})
	}
	if x == 0 && y == 0 {
		return errorResponse(fmt.Errorf("pass a selector to scroll to, or a non-zero x/y delta"))
	}
	if err := sess.ScrollBy(x, y); err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"scrolled_by": map[string]float64{"x": x, "y": y}})
}
