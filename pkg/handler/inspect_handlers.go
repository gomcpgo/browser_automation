package handler

import (
	"github.com/go-rod/rod"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	"github.com/gomcpgo/browser_automation/pkg/snapshot"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

// scope returns the page a tool looks in: the session page, or the page inside
// the iframe named by the optional frame argument.
func (h *Handler) scope(sess *browser.Session, args map[string]interface{}) (*rod.Page, error) {
	frame, err := optString(args, "frame")
	if err != nil {
		return nil, err
	}
	return sess.Scope(frame)
}

func (h *Handler) handleSnapshot(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	selector, err := optString(args, "selector")
	if err != nil {
		return errorResponse(err)
	}
	maxDepth, err := optInt(args, "max_depth", 12)
	if err != nil {
		return errorResponse(err)
	}
	interactiveOnly, err := optBool(args, "interactive_only", false)
	if err != nil {
		return errorResponse(err)
	}

	page, err := h.scope(sess, args)
	if err != nil {
		return errorResponse(err)
	}
	nodes, err := snapshot.Outline(page, snapshot.Params{
		Selector:        selector,
		MaxDepth:        maxDepth,
		InteractiveOnly: interactiveOnly,
	})
	if err != nil {
		return errorResponse(err)
	}
	if len(nodes) == 0 {
		return textResponse("no visible elements matched")
	}
	return textResponse(snapshot.Format(nodes))
}

func (h *Handler) handleGetElement(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	selector, err := reqString(args, "selector")
	if err != nil {
		return errorResponse(err)
	}
	styles, err := optStringSlice(args, "include_styles")
	if err != nil {
		return errorResponse(err)
	}

	page, err := h.scope(sess, args)
	if err != nil {
		return errorResponse(err)
	}
	info, err := snapshot.Element(page, snapshot.ElementParams{
		Selector:      selector,
		IncludeStyles: styles,
	})
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(info)
}

// extractFindParams reads the find tool's arguments.
func extractFindParams(args map[string]interface{}) (snapshot.FindParams, error) {
	var p snapshot.FindParams
	var err error
	for key, dst := range map[string]*string{
		"text": &p.Text, "aria_label": &p.AriaLabel, "role": &p.Role,
		"title": &p.Title, "placeholder": &p.Placeholder, "within": &p.Within,
	} {
		if *dst, err = optString(args, key); err != nil {
			return p, err
		}
	}
	if p.VisibleOnly, err = optBool(args, "visible_only", true); err != nil {
		return p, err
	}
	if p.MaxResults, err = optInt(args, "max_results", 10); err != nil {
		return p, err
	}
	return p, p.Validate()
}

func (h *Handler) handleFind(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	params, err := extractFindParams(args)
	if err != nil {
		return errorResponse(err)
	}
	page, err := h.scope(sess, args)
	if err != nil {
		return errorResponse(err)
	}
	result, err := snapshot.Find(page, params)
	if err != nil {
		return errorResponse(err)
	}
	if result.Total == 0 {
		return textResponse("no elements matched; try a shorter text, a different role, or visible_only: false")
	}
	return jsonResponse(result)
}

func (h *Handler) handleEvaluate(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	js, err := reqString(args, "js")
	if err != nil {
		return errorResponse(err)
	}

	frame, err := optString(args, "frame")
	if err != nil {
		return errorResponse(err)
	}
	value, err := sess.EvalIn(frame, js)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"value": value})
}
