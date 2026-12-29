package recording

import (
	"bytes"
	"testing"
	"time"
)

func TestFrameAtFollowsDrawTimes(t *testing.T) {
	r := &Recorder{first: make(chan struct{})}
	t0 := time.Now()
	r.Frame([]byte("a"), t0)
	r.Frame([]byte("b"), t0.Add(100*time.Millisecond))
	r.Frame([]byte("c"), t0.Add(110*time.Millisecond))

	for _, tc := range []struct {
		ms   int
		want string
	}{{0, "a"}, {99, "a"}, {100, "b"}, {133, "c"}, {5000, "c"}} {
		if got := string(r.frameAt(t0.Add(time.Duration(tc.ms) * time.Millisecond))); got != tc.want {
			t.Errorf("at %d ms: got %s, want %s", tc.ms, got, tc.want)
		}
	}
}

func TestQueueIsBounded(t *testing.T) {
	r := &Recorder{first: make(chan struct{})}
	for i := 0; i < maxQueued*3; i++ {
		r.Frame([]byte{1}, time.Now())
	}
	if len(r.queue) > maxQueued {
		t.Fatalf("queue grew to %d", len(r.queue))
	}
}

func TestEvenSize(t *testing.T) {
	if w, h := evenSize(2561, 1639); w != 2560 || h != 1638 {
		t.Fatalf("got %dx%d", w, h)
	}
}

// A recording stopped before the encoder has taken its start time still gets
// its first frame, so ffmpeg never sees empty input.
func TestFeedWritesFirstFrameWhenEndedEarly(t *testing.T) {
	r := &Recorder{opts: Options{FPS: 30}, first: make(chan struct{}), ended: make(chan struct{})}
	r.Frame([]byte("a"), time.Now())
	r.End()

	var out bytes.Buffer
	if err := r.feed(&out, time.Now()); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a" {
		t.Fatalf("expected the first frame once, got %q", out.String())
	}
}
