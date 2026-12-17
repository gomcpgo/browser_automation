// Package recording turns a stream of browser screencast frames into a
// constant frame rate H.264 MP4. It knows nothing about the browser: frames are
// pushed in as they arrive and ffmpeg encodes them live.
package recording

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// DefaultFPS is the frame rate used when the caller does not choose one.
const DefaultFPS = 30

// Options describes one recording.
type Options struct {
	OutputPath string
	FPS        int
}

// Result reports what was written.
type Result struct {
	Path       string `json:"path"`
	DurationMs int    `json:"duration_ms"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	FPS        int    `json:"fps"`
	Bytes      int64  `json:"bytes"`
	Warning    string `json:"warning,omitempty"`
}

// Validate checks everything that can be checked before the browser is touched.
func (o Options) Validate() error {
	if !filepath.IsAbs(o.OutputPath) {
		return fmt.Errorf("output_path must be absolute, got %q", o.OutputPath)
	}
	if !strings.EqualFold(filepath.Ext(o.OutputPath), ".mp4") {
		return fmt.Errorf("output_path must end in .mp4, got %q", o.OutputPath)
	}
	if o.FPS != 30 && o.FPS != 60 {
		return fmt.Errorf("fps must be 30 or 60, got %d", o.FPS)
	}
	if _, err := os.Stat(o.OutputPath); err == nil {
		return fmt.Errorf("output_path %q already exists; choose another name or delete it first", o.OutputPath)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot use output_path %q: %w", o.OutputPath, err)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return fmt.Errorf("ffmpeg not found on PATH. Install ffmpeg (e.g. 'brew install ffmpeg') and restart")
	}
	return nil
}
