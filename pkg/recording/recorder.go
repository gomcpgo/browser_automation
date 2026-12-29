package recording

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// encodeLag is how far encoding runs behind real time. Frames arrive with a
	// varying delay; waiting a little lets each one be placed by the moment
	// Chrome drew it, which keeps motion even.
	encodeLag = 150 * time.Millisecond

	// maxQueued bounds memory if ffmpeg cannot keep up.
	maxQueued = 120
)

type frame struct {
	jpg []byte
	at  time.Time
}

// Recorder encodes frames at a fixed rate. Chrome only sends a frame when the
// page changes, so each one is repeated until the next is due; that keeps
// pauses in the video at their real length.
type Recorder struct {
	opts  Options
	first chan struct{} // closed when the first frame arrives
	ended chan struct{} // closed when no more time should be recorded
	done  chan struct{} // closed when the file is finished

	mu       sync.Mutex
	queue    []frame // the frame on screen first, then the ones still to come
	isEnded  bool
	endedAt  time.Time
	warnings []string

	// Written by run, read after done is closed.
	width  int
	height int
	frames int
	err    error
}

// New validates the options, creates the parent directory and waits for frames.
// The clock starts at the first frame.
func New(opts Options) (*Recorder, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(opts.OutputPath), 0755); err != nil {
		return nil, fmt.Errorf("failed to create output directory: %w", err)
	}
	r := &Recorder{
		opts:  opts,
		first: make(chan struct{}),
		ended: make(chan struct{}),
		done:  make(chan struct{}),
	}
	go r.run()
	return r, nil
}

// Frame hands over a JPEG and the time it was drawn. It never blocks on the
// encoder.
func (r *Recorder) Frame(jpg []byte, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.queue == nil {
		close(r.first)
	}
	if len(r.queue) == maxQueued {
		r.queue = r.queue[1:]
		r.warn("ffmpeg could not keep up, so motion may stutter; close other programs, or use fps 30 or a lower scale")
	}
	r.queue = append(r.queue, frame{jpg: jpg, at: at})
}

// FirstFrame is closed once a frame has arrived.
func (r *Recorder) FirstFrame() <-chan struct{} { return r.first }

// Warn adds a note to the result. Repeats are ignored.
func (r *Recorder) Warn(msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warn(msg)
}

func (r *Recorder) warn(msg string) {
	for _, w := range r.warnings {
		if w == msg {
			return
		}
	}
	r.warnings = append(r.warnings, msg)
}

// End fixes the end of the video at the current moment and lets the file be
// finished in the background. It reports whether this call was the one that
// ended the recording.
func (r *Recorder) End() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.isEnded {
		return false
	}
	r.isEnded = true
	r.endedAt = time.Now()
	close(r.ended)
	return true
}

// Stop ends the recording and returns once the file is complete.
func (r *Recorder) Stop() (*Result, error) {
	r.End()
	<-r.done
	if r.err != nil {
		return nil, r.err
	}
	info, err := os.Stat(r.opts.OutputPath)
	if err != nil {
		return nil, fmt.Errorf("recording was not written: %w", err)
	}
	r.mu.Lock()
	warning := strings.Join(r.warnings, "; ")
	r.mu.Unlock()
	return &Result{
		Path:       r.opts.OutputPath,
		DurationMs: r.frames * 1000 / r.opts.FPS,
		Width:      r.width,
		Height:     r.height,
		FPS:        r.opts.FPS,
		Bytes:      info.Size(),
		Warning:    warning,
	}, nil
}

func (r *Recorder) run() {
	defer close(r.done)

	select {
	case <-r.first:
	case <-r.ended:
		r.err = fmt.Errorf("nothing was recorded: the page sent no frames")
		return
	}
	start := time.Now()

	cfg, err := jpeg.DecodeConfig(bytes.NewReader(r.frameAt(start)))
	if err != nil {
		r.err = fmt.Errorf("cannot read the first frame: %w", err)
		return
	}
	r.width, r.height = evenSize(cfg.Width, cfg.Height)

	cmd := exec.Command("ffmpeg", ffmpegArgs(r.opts, cfg.Width, cfg.Height)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		r.err = fmt.Errorf("failed to start ffmpeg: %w", err)
		return
	}
	if err := cmd.Start(); err != nil {
		r.err = fmt.Errorf("failed to start ffmpeg: %w", err)
		return
	}

	writeErr := r.feed(stdin, start)
	stdin.Close()
	waitErr := cmd.Wait()
	if waitErr == nil {
		waitErr = writeErr
	}
	if waitErr != nil {
		r.err = fmt.Errorf("ffmpeg failed: %w\n%s", waitErr, lastLines(stderr.String(), 6))
	}
}

// feed writes one frame per tick of the output frame rate until the recording
// ends. Ticks are computed from the start time, so delays do not accumulate and
// a late writer catches up. The first frame is always written: a recording
// stopped before start was taken would otherwise give ffmpeg empty input.
func (r *Recorder) feed(w io.Writer, start time.Time) error {
	for {
		due := start.Add(time.Duration(r.frames) * time.Second / time.Duration(r.opts.FPS))
		select {
		case <-time.After(time.Until(due.Add(encodeLag))):
		case <-r.ended:
		}
		if r.frames > 0 && r.over(due) {
			return nil
		}
		if _, err := w.Write(r.frameAt(due)); err != nil {
			return err
		}
		r.frames++
	}
}

// frameAt returns the frame that was on screen at t and forgets older ones.
func (r *Recorder) frameAt(t time.Time) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.queue) > 1 && !r.queue[1].at.After(t) {
		r.queue = r.queue[1:]
	}
	return r.queue[0].jpg
}

// over reports whether the recording ended at or before t.
func (r *Recorder) over(t time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.isEnded && !t.Before(r.endedAt)
}

// ffmpegArgs builds the encode of a JPEG stream on stdin. JPEG is full range
// BT.601, so it is converted to the BT.709 limited range players expect from HD
// video and tagged as such. The colorspace filter is used for this because the
// scale filter is either a few levels off or much slower. The size is pinned to
// the first frame because the encoder cannot change it later, for example when a
// window is resized.
func ffmpegArgs(opts Options, width, height int) []string {
	evenW, evenH := evenSize(width, height)
	filter := fmt.Sprintf("scale=%d:%d,crop=%d:%d:0:0,"+
		"colorspace=ispace=smpte170m:irange=pc:iprimaries=bt709:itrc=bt709:"+
		"space=bt709:range=tv:primaries=bt709:trc=bt709:format=yuv420p", width, height, evenW, evenH)

	return []string{
		"-hide_banner", "-loglevel", "error", "-n",
		"-f", "image2pipe", "-c:v", "mjpeg", "-framerate", strconv.Itoa(opts.FPS), "-i", "pipe:0",
		"-vf", filter,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "16",
		"-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-movflags", "+faststart",
		opts.OutputPath,
	}
}

// evenSize rounds down to the even dimensions yuv420p needs.
func evenSize(width, height int) (int, int) {
	return width &^ 1, height &^ 1
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
