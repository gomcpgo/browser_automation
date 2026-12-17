package recording

import (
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
