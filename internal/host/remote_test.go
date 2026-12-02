package host

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"

	"github.com/10x4hs/Terminal-mac-wnl/internal/guest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/guest/guesttest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// droppingSession reads one request and then drops the connection, like a helper that dies
// after receiving an action.
func droppingSession(requests *atomic.Int32) *Session {
	toGuestR, toGuestW := io.Pipe()
	fromGuestR, fromGuestW := io.Pipe()
	go func() {
		r := protocol.NewReader(toGuestR)
		if _, _, err := r.Read(); err == nil {
			requests.Add(1)
		}
		_ = fromGuestW.CloseWithError(errors.New("helper killed"))
		_ = toGuestR.Close()
	}()
	return NewSession(fromGuestR, toGuestW, toGuestW.Close)
}

func liveSession(t *testing.T, fake *guesttest.Fake) *Session {
	toGuestR, toGuestW := io.Pipe()
	fromGuestR, fromGuestW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = guest.Serve(ctx, toGuestR, fromGuestW, fake, "test"); fromGuestW.Close() }()
	s := NewSession(fromGuestR, toGuestW, func() error { cancel(); return toGuestW.Close() })
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestRemoteDoesNotRepeatDeliveredActions(t *testing.T) {
	var requests atomic.Int32
	fake := guesttest.New(50, 50)
	dials := 0
	r := &Remote{dial: func() (*Session, error) {
		dials++
		if dials == 1 {
			return droppingSession(&requests), nil
		}
		return liveSession(t, fake), nil
	}}
	defer r.Close()
	if _, _, err := r.Call(context.Background(), "type", protocol.TextArgs{Text: "once"}); err == nil {
		t.Fatal("call on a dropped connection succeeded")
	}
	if got := fake.Take(); len(got) != 0 {
		t.Fatalf("action delivered twice: %q", got)
	}
	// The next call reconnects.
	if _, _, err := r.Call(context.Background(), "type", protocol.TextArgs{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Take(); len(got) != 1 || got[0] != "type again" {
		t.Fatalf("events after reconnect = %q", got)
	}
}

func TestRemoteRetriesWhenNothingWasSent(t *testing.T) {
	fake := guesttest.New(50, 50)
	dials := 0
	r := &Remote{dial: func() (*Session, error) {
		dials++
		if dials == 1 {
			dead := liveSession(t, guesttest.New(1, 1))
			_ = dead.Close()
			return dead, nil
		}
		return liveSession(t, fake), nil
	}}
	defer r.Close()
	if _, _, err := r.Call(context.Background(), "type", protocol.TextArgs{Text: "x"}); err != nil {
		t.Fatalf("retry on a new session failed: %v", err)
	}
	if got := fake.Take(); len(got) != 1 {
		t.Fatalf("events = %q", got)
	}
}
