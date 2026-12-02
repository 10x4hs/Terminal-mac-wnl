// Package host manages desktop containers and talks to the guest helper inside them.
package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// ErrNotSent wraps failures that happened before the request reached the guest, so retrying
// cannot repeat an action.
var ErrNotSent = errors.New("request not sent")

type notSent struct{ err error }

func (e notSent) Error() string        { return e.err.Error() }
func (e notSent) Is(target error) bool { return target == ErrNotSent }
func (e notSent) Unwrap() error        { return e.err }

// Frame is one stream frame from the guest.
type Frame struct {
	Info    protocol.FrameInfo
	Payload []byte
	Err     error
}

type reply struct {
	h       protocol.Header
	payload []byte
}

// Session is one connection to a guest helper. Calls may run concurrently.
type Session struct {
	w       *protocol.Writer
	closeFn func() error
	nextID  atomic.Uint64

	mu      sync.Mutex
	pending map[uint64]chan reply
	streams map[uint64]chan Frame
	err     error
	done    chan struct{}
	once    sync.Once
}

// NewSession reads guest messages from r and writes requests to w. closeFn ends the connection.
func NewSession(r io.Reader, w io.Writer, closeFn func() error) *Session {
	s := &Session{
		w:       protocol.NewWriter(w),
		closeFn: closeFn,
		pending: map[uint64]chan reply{},
		streams: map[uint64]chan Frame{},
		done:    make(chan struct{}),
	}
	go s.readLoop(protocol.NewReader(r))
	return s
}

func (s *Session) readLoop(r *protocol.Reader) {
	for {
		h, payload, err := r.Read()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = errors.New("the guest helper closed the connection")
			}
			s.fail(err)
			return
		}
		s.mu.Lock()
		switch h.Kind {
		case protocol.KindReply:
			if ch, ok := s.pending[h.ID]; ok {
				delete(s.pending, h.ID)
				ch <- reply{h, payload}
			}
		case protocol.KindFrame:
			if ch, ok := s.streams[h.ID]; ok {
				frame := Frame{Payload: payload}
				if h.Error != "" {
					frame.Err = errors.New(h.Error)
				} else if err := h.Decode(&frame.Info); err != nil {
					frame.Err = err
				}
				latest(ch, frame)
			}
		}
		s.mu.Unlock()
	}
}

// latest delivers f, replacing an undelivered older frame so slow readers never fall behind.
func latest(ch chan Frame, f Frame) {
	select {
	case ch <- f:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- f:
	default:
	}
}

func (s *Session) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
		close(s.done)
	}
	for id, ch := range s.pending {
		delete(s.pending, id)
		close(ch)
	}
	for id, ch := range s.streams {
		delete(s.streams, id)
		latest(ch, Frame{Err: err})
	}
}

// Done is closed when the connection ends.
func (s *Session) Done() <-chan struct{} { return s.done }

// Err reports why the connection ended.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Session) send(action string, args any) (uint64, chan reply, error) {
	var raw json.RawMessage
	if args != nil {
		data, err := json.Marshal(args)
		if err != nil {
			return 0, nil, err
		}
		raw = data
	}
	id := s.nextID.Add(1)
	ch := make(chan reply, 1)
	s.mu.Lock()
	if s.err != nil {
		err := s.err
		s.mu.Unlock()
		return 0, nil, notSent{err}
	}
	s.pending[id] = ch
	s.mu.Unlock()
	if err := s.w.Write(protocol.Header{ID: id, Kind: protocol.KindRequest, Action: action, Args: raw}, nil); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return 0, nil, notSent{fmt.Errorf("cannot reach the guest helper: %w", err)}
	}
	return id, ch, nil
}

func (s *Session) wait(ctx context.Context, id uint64, ch chan reply) (protocol.Header, []byte, error) {
	select {
	case r, ok := <-ch:
		if !ok {
			return protocol.Header{}, nil, s.Err()
		}
		if !r.h.OK {
			return r.h, nil, errors.New(r.h.Error)
		}
		return r.h, r.payload, nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return protocol.Header{}, nil, ctx.Err()
	}
}

// Call sends one request and waits for its reply. A failed action returns its error message.
func (s *Session) Call(ctx context.Context, action string, args any) (protocol.Header, []byte, error) {
	id, ch, err := s.send(action, args)
	if err != nil {
		return protocol.Header{}, nil, err
	}
	return s.wait(ctx, id, ch)
}

// Stream starts the frame stream. Only the newest undelivered frame is kept. Starting another
// stream replaces this one; the old channel then receives nothing more.
func (s *Session) Stream(ctx context.Context, args protocol.StreamArgs) (<-chan Frame, error) {
	frames := make(chan Frame, 1)
	id := s.nextID.Add(1)
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	ch := make(chan reply, 1)
	s.mu.Lock()
	if s.err != nil {
		err := s.err
		s.mu.Unlock()
		return nil, err
	}
	for old := range s.streams {
		delete(s.streams, old)
	}
	s.pending[id] = ch
	s.streams[id] = frames
	s.mu.Unlock()
	if err := s.w.Write(protocol.Header{ID: id, Kind: protocol.KindRequest, Action: "stream", Args: raw}, nil); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		delete(s.streams, id)
		s.mu.Unlock()
		return nil, err
	}
	if _, _, err := s.wait(ctx, id, ch); err != nil {
		s.mu.Lock()
		delete(s.streams, id)
		s.mu.Unlock()
		return nil, err
	}
	return frames, nil
}

// Close ends the connection.
func (s *Session) Close() error {
	var err error
	s.once.Do(func() {
		if s.closeFn != nil {
			err = s.closeFn()
		}
		s.fail(errors.New("session closed"))
	})
	return err
}
