package host

import (
	"context"
	"fmt"
	"sync"

	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// Remote is a long-lived handle to a desktop for the MCP server. It dials the helper on first
// use and once more if the connection dropped, for example after the container restarted.
type Remote struct {
	Machine Machine
	mu      sync.Mutex
	s       *Session
}

func (r *Remote) session() (*Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.s != nil {
		select {
		case <-r.s.Done():
			r.s = nil
		default:
			return r.s, nil
		}
	}
	s, err := r.Machine.Dial()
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
		if err == nil || s.Err() == nil {
			return h, payload, err // success, or the action itself failed
		}
		lastErr = err
	}
	return protocol.Header{}, nil, r.explain(ctx, lastErr)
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
