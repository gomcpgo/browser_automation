package handler

import (
	"fmt"

	"github.com/gomcpgo/browser_automation/pkg/browser"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

func (h *Handler) handleStartSession(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	width, err := optInt(args, "width", 1280)
	if err != nil {
		return errorResponse(err)
	}
	height, err := optInt(args, "height", 800)
	if err != nil {
		return errorResponse(err)
	}
	headed, err := optBool(args, "headed", false)
	if err != nil {
		return errorResponse(err)
	}
	zoom, err := optFloat(args, "zoom", 1)
	if err != nil {
		return errorResponse(err)
	}
	scale, err := optFloat(args, "scale", 1)
	if err != nil {
		return errorResponse(err)
	}

	h.mu.Lock()
	if h.browser != nil {
		h.browser.Close()
		h.browser = nil
	}
	h.mu.Unlock()

	b, err := browser.Launch(browser.Options{
		Width:      width,
		Height:     height,
		Headed:     headed,
		Zoom:       zoom,
		Scale:      scale,
		ChromePath: h.chromePath,
	})
	if err != nil {
		return errorResponse(err)
	}

	h.mu.Lock()
	h.browser = b
	h.mu.Unlock()

	sess, err := b.Current()
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(sess.Info())
}

func (h *Handler) handleCloseSession() (*protocol.CallToolResponse, error) {
	h.mu.Lock()
	b := h.browser
	h.browser = nil
	h.mu.Unlock()

	if b == nil {
		return textResponse("no session was open")
	}
	recording := b.Recording()
	if err := b.Close(); err != nil {
		return errorResponse(err)
	}
	if recording {
		return textResponse("session closed; the running recording was finished and saved")
	}
	return textResponse("session closed")
}

func (h *Handler) handleNavigate(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	url, err := reqString(args, "url")
	if err != nil {
		return errorResponse(err)
	}
	if err := sess.Navigate(url); err != nil {
		return errorResponse(err)
	}
	return jsonResponse(sess.Info())
}

func (h *Handler) handleResize(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	width, err := optInt(args, "width", 0)
	if err != nil {
		return errorResponse(err)
	}
	height, err := optInt(args, "height", 0)
	if err != nil {
		return errorResponse(err)
	}
	if width <= 0 || height <= 0 {
		return errorResponse(fmt.Errorf("width and height are required and must be positive"))
	}
	if err := sess.Resize(width, height); err != nil {
		return errorResponse(err)
	}
	return jsonResponse(sess.Info())
}
