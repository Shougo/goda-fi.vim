package fi

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Shougo/goda.vim/sdk"
)

// redrawInterval is the least time between two redraws while items arrive.
var redrawInterval = 50 * time.Millisecond

// ackTimeout is how long a redraw waits for the acknowledgement of the one
// before (UIAcker) at most.
var ackTimeout = 2 * time.Second

// holdMax is how long a redraw waits for the volatile sources to answer for
// a new input at most.
var holdMax = 300 * time.Millisecond

// keptViews is how many of the last views ItemAt knows.
const keptViews = 8

// session runs the state of one session name in one goroutine: do and call
// queue functions that the goroutine runs in order. Nothing else touches the
// state.
type session struct {
	name string

	mu     sync.Mutex
	queue  []func(*state)
	wake   chan struct{}
	closed bool

	base   context.Context
	cancel context.CancelFunc
	st     *state
}

func newSession(e *engine, name string, h sdk.Host) *session {
	base, cancel := context.WithCancel(context.Background())
	s := &session{name: name, wake: make(chan struct{}, 1), base: base, cancel: cancel}
	s.st = &state{s: s, e: e, raw: h, name: name, selected: map[uint64]bool{}, views: map[int64][]Item{},
		expanded: map[treeKey]bool{}, nodes: map[treeKey]*treeNode{}}
	if h != nil {
		s.st.h = actorHost{h, s}
	}
	go s.run()
	return s
}

// do queues f; it never blocks (a queue without bound: sources must not
// wait for the UI).
func (s *session) do(f func(*state)) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.queue = append(s.queue, f)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// call runs f in the goroutine of the session and waits for it. It must not
// be called from that goroutine.
func (s *session) call(f func(*state) error) error {
	done := make(chan error, 1)
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return fmt.Errorf("goda-fi: %w: %q", errNoSession, s.name)
	}
	s.do(func(st *state) { done <- f(st) })
	select {
	case err := <-done:
		return err
	case <-s.base.Done():
		return fmt.Errorf("goda-fi: %w: %q", errNoSession, s.name)
	}
}

// close ends the session: its gathering and its goroutine.
func (s *session) close() {
	s.mu.Lock()
	s.closed = true
	s.queue = nil
	s.mu.Unlock()
	s.cancel()
}

func (s *session) run() {
	for {
		select {
		case <-s.wake:
		case <-s.base.Done():
			return
		}
		s.drain()
	}
}

// drain runs what is queued, in order, until nothing is.
func (s *session) drain() {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.mu.Unlock()
			return
		}
		f := s.queue[0]
		s.queue[0] = nil
		s.queue = s.queue[1:]
		s.mu.Unlock()
		s.safe(f)
	}
}

// actorHost is the host of the goroutine of a session. While it waits for
// Vim, the session runs what is queued: Vim, asked something, may ask the
// session something before it answers (an autocommand of a window closed
// by the UI sends a request, say), and the session must answer it then.
type actorHost struct {
	sdk.Host
	s *session
}

// wait waits for f (a call of Vim), running what the session is asked
// meanwhile.
func (h actorHost) wait(f func() (any, error)) (any, error) {
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := f()
		done <- result{v, err}
	}()
	for {
		select {
		case r := <-done:
			return r.v, r.err
		case <-h.s.wake:
			h.s.drain()
		case <-h.s.base.Done():
			r := <-done
			return r.v, r.err
		}
	}
}

func (h actorHost) Call(ctx context.Context, fn string, args ...any) (any, error) {
	return h.wait(func() (any, error) { return h.Host.Call(ctx, fn, args...) })
}

func (h actorHost) Eval(ctx context.Context, expr string) (any, error) {
	return h.wait(func() (any, error) { return h.Host.Eval(ctx, expr) })
}

func (h actorHost) Cmd(ctx context.Context, cmd string) error {
	_, err := h.wait(func() (any, error) { return nil, h.Host.Cmd(ctx, cmd) })
	return err
}

// safe runs f, reporting a panic instead of ending the program.
func (s *session) safe(f func(*state)) {
	defer func() {
		if p := recover(); p != nil {
			s.st.report(fmt.Errorf("panic: %v", p))
		}
	}()
	f(s.st)
}
