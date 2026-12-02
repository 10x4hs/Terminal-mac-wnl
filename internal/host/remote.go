package host

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// Remote is a long-lived handle to a desktop for the MCP server. It dials the helper on first
// use and once more if the connection dropped, for example after the container restarted.
type Remote struct {
	Machine Machine
	dial    func() (*Session, error) // for tests; defaults to Machine.Dial
	mu      sync.Mutex
	s       *Session
}

func (r *Remote) session() (*Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.s != nil {
		select {
		case <-r.s.Done():
			_ = r.s.Close() // ends the docker exec process and releases its pipes
			r.s = nil
		default:
			return r.s, nil
		}
	}
	dial := r.dial
	if dial == nil {
		dial = r.Machine.Dial
	}
	s, err := dial()
	if err != nil {
		return nil, err
	}
	r.s = s
	return s, nil
}

func (r *Remote) Call(ctx context.Context, action string, args any) (protocol.Header, []byte, error) {
	var lastErr error
	for range 2 {
		s, err := r.session()
		if err != nil {
			return protocol.Header{}, nil, r.explain(ctx, err)
		}
		h, payload, err := s.Call(ctx, action, args)
		if err == nil || !errors.Is(err, ErrNotSent) {
			// Success, the action failed, or the connection dropped after the request was
			// written: retrying could type or click twice.
			return h, payload, r.connectionHint(ctx, s, err)
		}
		lastErr = err
	}
	return protocol.Header{}, nil, r.explain(ctx, lastErr)
}

func (r *Remote) connectionHint(ctx context.Context, s *Session, err error) error {
	if err != nil && s.Err() != nil {
		return r.explain(ctx, err)
	}
	return err
}

// explain turns connection failures into a hint when the container is not running.
func (r *Remote) explain(ctx context.Context, err error) error {
	st, stateErr := r.Machine.State(ctx)
	if stateErr == nil && !st.Running {
		return fmt.Errorf("the desktop %q is not running; start it with: terminal-wnl up %s", r.Machine.Name, r.Machine.Name)
	}
	return err
}

func (r *Remote) Exec(ctx context.Context, command string, background bool) (ExecResult, error) {
	return r.Machine.Exec(ctx, command, background)
}

func (r *Remote) State(ctx context.Context) (State, error) { return r.Machine.State(ctx) }

func (r *Remote) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.s != nil {
		_ = r.s.Close()
		r.s = nil
	}
}
