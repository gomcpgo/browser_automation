package browser

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"math"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/gomcpgo/browser_automation/pkg/recording"
)

const (
	screencastQuality = 95
	firstFrameTimeout = 5 * time.Second
	viewSettleDelay   = 150 * time.Millisecond

	// cleanupTimeout bounds tidying up the page, which never answers again
	// after its renderer has crashed.
	cleanupTimeout = 3 * time.Second
)

// RecordOptions describes a recording of the session page.
type RecordOptions struct {
	OutputPath string
	FPS        int
	Cursor     bool
}

// RecordingView is how a wrapped page is recorded, whatever the size of its
// window. With Width and Height the page is laid out at that size meanwhile.
// Scale is the pixel density the video must have: a visible window is always
// filmed at the density of its display, so it can be checked but not changed.
// The zero value records the window as it is.
type RecordingView struct {
	Width  int
	Height int
	Scale  float64
}

func (v RecordingView) resizes() bool { return v.Scale > 0 && v.Width > 0 && v.Height > 0 }

// SetRecordingView applies to recordings started from now on.
func (s *Session) SetRecordingView(v RecordingView) {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	s.recView = v
}

// activeRecording is a recording in progress. cursor is nil when the synthetic
// cursor was not asked for.
type activeRecording struct {
	rec    *recording.Recorder
	cancel context.CancelFunc
	cursor *cursor
}

// StartRecording records the session page to an MP4 until StopRecording or
// Close. It returns once the first frame is in, so nothing that follows is
// missed.
func (s *Session) StartRecording(opts RecordOptions) error {
	s.recMu.Lock()
	defer s.recMu.Unlock()

	if s.active != nil {
		return fmt.Errorf("a recording is already running; call stop_recording first")
	}
	rec, err := recording.New(recording.Options{OutputPath: opts.OutputPath, FPS: opts.FPS})
	if err != nil {
		return err
	}

	// The recording outlives any single tool call, so it runs on its own
	// context instead of the per-call timeout of Page().
	ctx, cancel := context.WithCancel(context.Background())
	a := &activeRecording{rec: rec, cancel: cancel}
	if err := s.beginRecording(ctx, a, opts.Cursor); err != nil {
		s.endRecording(a)
		rec.Stop()
		return fmt.Errorf("failed to start recording: %w", err)
	}
	s.active = a
	return nil
}

func (s *Session) beginRecording(ctx context.Context, a *activeRecording, withCursor bool) error {
	if !s.owned {
		// Only the tab in front sends frames.
		if err := (proto.PageBringToFront{}).Call(s.Page()); err != nil {
			return err
		}
	}
	view := s.recView
	if view.resizes() {
		err := s.Page().SetViewport(&proto.EmulationSetDeviceMetricsOverride{
			Width:             view.Width,
			Height:            view.Height,
			DeviceScaleFactor: view.Scale,
		})
		if err != nil {
			return fmt.Errorf("failed to set the page size: %w", err)
		}
		// Let the page lay itself out at the new size before filming it.
		time.Sleep(viewSettleDelay)
	}
	// A page that reloaded itself has dropped the zoom.
	if err := s.ApplyZoom(s.opts.Zoom); err != nil {
		return err
	}
	if withCursor {
		c, err := s.newCursor()
		if err != nil {
			return err
		}
		a.cursor = c
	}

	// The first frame fixes the size of the video, so it has to be the right
	// one: after a resize Chrome can still send a frame at the old size.
	tooCoarse := make(chan float64, 1)
	accept := func(e *proto.PageScreencastFrame) bool {
		if view.resizes() && (math.Abs(e.Metadata.DeviceWidth-float64(view.Width)) > 1 ||
			math.Abs(e.Metadata.DeviceHeight-float64(view.Height)) > 1) {
			return false
		}
		if view.Scale > 0 {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(e.Data))
			if err != nil {
				return false
			}
			if density := float64(cfg.Width) / e.Metadata.DeviceWidth; density < view.Scale-0.05 {
				select {
				case tooCoarse <- density:
				default:
				}
				return false
			}
		}
		return true
	}

	s.pumpFrames(ctx, a.rec, accept)

	quality := screencastQuality
	err := proto.PageStartScreencast{
		Format:  proto.PageStartScreencastFormatJpeg,
		Quality: &quality,
	}.Call(s.Page())
	if err != nil {
		return err
	}
	select {
	case <-a.rec.FirstFrame():
		return nil
	case density := <-tooCoarse:
		return fmt.Errorf("scale %g is not possible here: a visible window is filmed at the pixel density of its display, which is %.2g; "+
			"move the window to a sharper display or use a lower scale", view.Scale, density)
	case <-time.After(firstFrameTimeout):
		return fmt.Errorf("the page sent no picture within %s; make sure its tab is in front and its window is not minimized", firstFrameTimeout)
	}
}

// pumpFrames forwards screencast events to the recorder until ctx is cancelled
// or the page goes away. Frames before the first accepted one are dropped.
func (s *Session) pumpFrames(ctx context.Context, rec *recording.Recorder, accept func(*proto.PageScreencastFrame) bool) {
	started := false
	page := s.page.Context(ctx)
	gone := func() {
		if ctx.Err() == nil && rec.End() {
			rec.Warn("the page or browser went away, so the video ends there")
		}
	}

	wait := page.EachEvent(
		func(e *proto.PageScreencastFrame) {
			if started = started || accept(e); started {
				rec.Frame(e.Data, e.Metadata.Timestamp.Time())
			}
			// Chrome stops sending frames that are not acknowledged, and a CDP
			// call from inside the event loop would block it.
			go proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(page)
		},
		func(e *proto.PageScreencastVisibilityChanged) {
			if !e.Visible {
				rec.Warn("the recorded tab went out of view, so the picture is frozen for that part of the video")
			}
		},
		func(e *proto.InspectorTargetCrashed) { gone() },
		func(e *proto.InspectorDetached) { gone() },
	)
	go func() {
		wait() // also returns when the connection to the browser is lost
		gone()
	}()
	// A closed tab is only reported to the browser, not to the tab itself.
	go page.Browser().Context(ctx).EachEvent(func(e *proto.TargetDetachedFromTarget) {
		if e.SessionID == page.SessionID {
			gone()
		}
	})()
}

// endRecording undoes everything beginRecording did to the page. It is
// best-effort: the page may already be gone.
func (s *Session) endRecording(a *activeRecording) {
	a.rec.End()
	a.cancel()
	page := s.page.Timeout(cleanupTimeout)
	_ = proto.PageStopScreencast{}.Call(page)
	if a.cursor != nil {
		a.cursor.remove(page)
	}
	if s.recView.resizes() {
		_ = page.SetViewport(nil)
	}
}

// StopRecording finishes the file and returns once it is complete.
func (s *Session) StopRecording() (*recording.Result, error) {
	s.recMu.Lock()
	defer s.recMu.Unlock()

	if s.active == nil {
		return nil, fmt.Errorf("no recording is running; call start_recording first")
	}
	a := s.active
	s.active = nil
	s.endRecording(a)
	return a.rec.Stop()
}

// Recording reports whether a recording is running. Hosts that manage tabs use
// it to keep the recorded one in front.
func (s *Session) Recording() bool { return s.activeRecording() != nil }

func (s *Session) activeRecording() *activeRecording {
	s.recMu.Lock()
	defer s.recMu.Unlock()
	return s.active
}
