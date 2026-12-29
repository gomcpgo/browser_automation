package handler

import (
	"github.com/gomcpgo/mcp/pkg/protocol"
)

func (h *Handler) handleListTabs() (*protocol.CallToolResponse, error) {
	b, err := h.requireBrowser()
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(b.Tabs())
}

func (h *Handler) handleNewTab(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	b, err := h.requireBrowser()
	if err != nil {
		return errorResponse(err)
	}
	url, err := optString(args, "url")
	if err != nil {
		return errorResponse(err)
	}
	tab, err := b.NewTab(url)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(tab)
}

func (h *Handler) handleSwitchTab(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	b, err := h.requireBrowser()
	if err != nil {
		return errorResponse(err)
	}
	id, err := optInt(args, "id", 0)
	if err != nil {
		return errorResponse(err)
	}
	tab, err := b.SwitchTab(id)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(tab)
}

func (h *Handler) handleCloseTab(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	b, err := h.requireBrowser()
	if err != nil {
		return errorResponse(err)
	}
	id, err := optInt(args, "id", 0)
	if err != nil {
		return errorResponse(err)
	}
	closed, err := b.CloseTab(id)
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"closed": closed, "tabs": b.Tabs()})
}
