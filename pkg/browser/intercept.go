package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/go-rod/rod/lib/proto"
)

// Actions of an Intercept.
const (
	InterceptDelay   = "delay"
	InterceptFail    = "fail"
	InterceptRespond = "respond"
)

// Intercept says what happens to the requests that match it, for testing a
// page against a backend that is slow, fails or answers something unusual.
type Intercept struct {
	URLPattern string // regular expression matched against the request URL
	Method     string // empty matches every method
	Action     string
	DelayMs    int    // for delay: how long the request is held before it goes on
	Status     int    // for respond
	Body       string // for respond

	url *regexp.Regexp
}

func (ic *Intercept) validate() error {
	if ic.URLPattern == "" {
		return fmt.Errorf("url_pattern is required")
	}
	re, err := regexp.Compile(ic.URLPattern)
	if err != nil {
		return fmt.Errorf("invalid url_pattern: %w", err)
	}
	ic.url = re

	switch ic.Action {
	case InterceptFail:
	case InterceptDelay:
		if ic.DelayMs <= 0 {
			return fmt.Errorf("action delay needs a positive delay_ms")
		}
	case InterceptRespond:
		if ic.Status < 100 || ic.Status > 599 {
			return fmt.Errorf("status must be an HTTP status from 100 to 599, got %d", ic.Status)
		}
	default:
		return fmt.Errorf("action must be %s, %s or %s, got %q", InterceptDelay, InterceptFail, InterceptRespond, ic.Action)
	}
	return nil
}

// AddIntercept starts applying ic to the requests of the page and returns how
// many intercepts are active. When several match a request, the oldest wins.
func (s *Session) AddIntercept(ic Intercept) (int, error) {
	if err := ic.validate(); err != nil {
		return 0, err
	}

	s.icMu.Lock()
	defer s.icMu.Unlock()

	if len(s.intercepts) == 0 {
		// From here on every request pauses until onRequestPaused has decided
		// about it. The listener is not part of the one that runs for the
		// whole session: rod turns pausing on by itself for any listener of
		// this event, and then every request of every session would pause.
		// Turned on here first, rod leaves it alone.
		if err := (proto.FetchEnable{}).Call(s.Page()); err != nil {
			return 0, fmt.Errorf("failed to start intercepting: %w", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.stopIntercept = cancel
		go s.page.Context(ctx).EachEvent(func(e *proto.FetchRequestPaused) {
			go s.onRequestPaused(e)
		})()
	}
	s.intercepts = append(s.intercepts, ic)
	return len(s.intercepts), nil
}

// ClearIntercepts removes every intercept and returns how many there were.
// Requests go straight to the network again.
func (s *Session) ClearIntercepts() int {
	s.icMu.Lock()
	defer s.icMu.Unlock()

	n := len(s.intercepts)
	if n == 0 {
		return 0
	}
	s.intercepts = nil
	s.stopIntercept()
	// Requests that are paused right now go on, and none pauses any more.
	_ = proto.FetchDisable{}.Call(s.Page())
	return n
}

func (s *Session) matchIntercept(url, method string) *Intercept {
	s.icMu.Lock()
	defer s.icMu.Unlock()

	for i := range s.intercepts {
		ic := &s.intercepts[i]
		if (ic.Method == "" || strings.EqualFold(ic.Method, method)) && ic.url.MatchString(url) {
			return ic
		}
	}
	return nil
}

// onRequestPaused decides about one paused request. It runs in a goroutine of
// its own, because a delay must not hold up the other events.
func (s *Session) onRequestPaused(e *proto.FetchRequestPaused) {
	ic := s.matchIntercept(e.Request.URL, e.Request.Method)
	if ic == nil {
		_ = proto.FetchContinueRequest{RequestID: e.RequestID}.Call(s.Page())
		return
	}
	s.mon.MarkIntercepted(string(e.NetworkID), ic.Action)

	switch ic.Action {
	case InterceptDelay:
		time.Sleep(time.Duration(ic.DelayMs) * time.Millisecond)
		_ = proto.FetchContinueRequest{RequestID: e.RequestID}.Call(s.Page())
	case InterceptFail:
		_ = proto.FetchFailRequest{RequestID: e.RequestID, ErrorReason: proto.NetworkErrorReasonFailed}.Call(s.Page())
	case InterceptRespond:
		contentType := "text/plain; charset=utf-8"
		if json.Valid([]byte(ic.Body)) {
			contentType = "application/json"
		}
		_ = proto.FetchFulfillRequest{
			RequestID:       e.RequestID,
			ResponseCode:    ic.Status,
			ResponseHeaders: []*proto.FetchHeaderEntry{{Name: "Content-Type", Value: contentType}},
			Body:            []byte(ic.Body),
		}.Call(s.Page())
	}
}
