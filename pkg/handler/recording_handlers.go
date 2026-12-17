package handler

import (
	"github.com/gomcpgo/browser_automation/pkg/browser"
	"github.com/gomcpgo/browser_automation/pkg/recording"
	"github.com/gomcpgo/mcp/pkg/protocol"
)

func (h *Handler) handleStartRecording(args map[string]interface{}) (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	outputPath, err := reqString(args, "output_path")
	if err != nil {
		return errorResponse(err)
	}
	fps, err := optInt(args, "fps", recording.DefaultFPS)
	if err != nil {
		return errorResponse(err)
	}
	cursor, err := optBool(args, "cursor", true)
	if err != nil {
		return errorResponse(err)
	}

	err = sess.StartRecording(browser.RecordOptions{OutputPath: outputPath, FPS: fps, Cursor: cursor})
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(map[string]interface{}{"recording": outputPath, "fps": fps})
}

func (h *Handler) handleStopRecording() (*protocol.CallToolResponse, error) {
	sess, err := h.requireSession()
	if err != nil {
		return errorResponse(err)
	}
	result, err := sess.StopRecording()
	if err != nil {
		return errorResponse(err)
	}
	return jsonResponse(result)
}
