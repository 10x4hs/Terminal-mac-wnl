package guest

import (
	"bytes"
	"context"
	"encoding/json"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/10x4hs/Terminal-mac-wnl/internal/guest/guesttest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/terminal"
)

type client struct {
	t      *testing.T
	w      *protocol.Writer
	msgs   chan message
	nextID uint64
}

type message struct {
	h       protocol.Header
	payload []byte
}

func start(t *testing.T, d Desktop) *client {
	t.Helper()
	toGuestR, toGuestW := io.Pipe()
	fromGuestR, fromGuestW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, toGuestR, fromGuestW, d, "test"); fromGuestW.Close() }()
	c := &client{t: t, w: protocol.NewWriter(toGuestW), msgs: make(chan message, 64)}
	go func() {
		r := protocol.NewReader(fromGuestR)
		for {
			h, p, err := r.Read()
			if err != nil {
				close(c.msgs)
				return
			}
			c.msgs <- message{h, p}
		}
	}()
	t.Cleanup(func() {
		toGuestW.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Serve did not return after stdin closed")
		}
	})
	return c
}

func (c *client) send(action string, args any) uint64 {
	c.t.Helper()
	c.nextID++
	var raw json.RawMessage
	if args != nil {
		raw, _ = json.Marshal(args)
	}
	if err := c.w.Write(protocol.Header{ID: c.nextID, Kind: protocol.KindRequest, Action: action, Args: raw}, nil); err != nil {
		c.t.Fatal(err)
	}
	return c.nextID
}

// next returns the next message of the given kind, skipping others.
func (c *client) next(kind string) message {
	c.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				c.t.Fatal("guest closed the stream")
			}
			if m.h.Kind == kind {
				return m
			}
		case <-timeout:
			c.t.Fatalf("timed out waiting for %s", kind)
		}
	}
}

func (c *client) call(action string, args any) message {
	c.t.Helper()
	id := c.send(action, args)
	m := c.next(protocol.KindReply)
	if m.h.ID != id {
		c.t.Fatalf("reply id %d, want %d", m.h.ID, id)
	}
	return m
}

func (c *client) ok(action string, args any) message {
	c.t.Helper()
	m := c.call(action, args)
	if !m.h.OK {
		c.t.Fatalf("%s failed: %s", action, m.h.Error)
	}
	return m
}

func TestClickAndKeys(t *testing.T) {
	fake := guesttest.New(64, 40)
	c := start(t, fake)
	c.ok("click", protocol.PointArgs{X: 10, Y: 20, Button: "right", Clicks: 2})
	c.ok("key", protocol.KeyArgs{Key: "cmd+space"})
	c.ok("type", protocol.TextArgs{Text: "héllo -x"})
	c.ok("scroll", protocol.ScrollArgs{X: 5, Y: 6, Direction: "down", Amount: 2})
	c.ok("mouse", protocol.PointArgs{X: 1, Y: 2, State: "down", Button: "left"})
	c.ok("mouse", protocol.PointArgs{X: 3, Y: 4, State: "move"})
	c.ok("mouse", protocol.PointArgs{X: 3, Y: 4, State: "up", Button: "left"})
	want := []string{
		"move 10 20", "down 3", "up 3", "down 3", "up 3",
		"key super+space",
		"type héllo -x",
		"move 5 6", "down 5", "up 5", "down 5", "up 5",
		"move 1 2", "down 1", "move 3 4", "move 3 4", "up 1",
	}
	if got := fake.Take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("events:\n%q\nwant\n%q", got, want)
	}
}

func TestDrag(t *testing.T) {
	fake := guesttest.New(64, 40)
	c := start(t, fake)
	c.ok("drag", protocol.DragArgs{X: 1, Y: 1, ToX: 50, ToY: 30})
	got := fake.Take()
	if got[0] != "move 1 1" || got[1] != "down 1" || got[len(got)-2] != "move 50 30" || got[len(got)-1] != "up 1" || len(got) < 6 {
		t.Fatalf("drag events = %q", got)
	}
}

func TestRejectsBadInput(t *testing.T) {
	c := start(t, guesttest.New(64, 40))
	for action, args := range map[string]any{
		"click":  protocol.PointArgs{X: 64, Y: 0},
		"move":   protocol.PointArgs{X: -1, Y: 0},
		"key":    protocol.KeyArgs{Key: "ctrl+bogus"},
		"scroll": protocol.ScrollArgs{X: 1, Y: 1, Direction: "sideways"},
		"nope":   nil,
	} {
		if m := c.call(action, args); m.h.OK || m.h.Error == "" {
			t.Errorf("%s accepted: %+v", action, m.h)
		}
	}
	if m := c.call("click", protocol.PointArgs{X: 64, Y: 0}); !strings.Contains(m.h.Error, "64×40") {
		t.Errorf("bounds error does not name the screen size: %q", m.h.Error)
	}
}

func TestScreenshotAndStatus(t *testing.T) {
	fake := guesttest.New(64, 40)
	c := start(t, fake)
	m := c.ok("screenshot", nil)
	img, err := png.Decode(bytes.NewReader(m.payload))
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 40 {
		t.Fatalf("png = %v %v", img, err)
	}
	if r, g, b, _ := img.At(3, 3).RGBA(); r>>8 != 10 || g>>8 != 20 || b>>8 != 30 {
		t.Fatalf("pixel = %d %d %d", r>>8, g>>8, b>>8)
	}
	m = c.ok("screenshot", protocol.ScreenshotArgs{Format: "jpeg"})
	if _, err := jpeg.Decode(bytes.NewReader(m.payload)); err != nil {
		t.Fatal(err)
	}
	var info protocol.ScreenInfo
	if err := m.h.Decode(&info); err != nil || info.Width != 64 {
		t.Fatalf("screenshot info = %+v %v", info, err)
	}
	var status protocol.StatusInfo
	if err := c.ok("status", nil).h.Decode(&status); err != nil || status.Version != "test" || status.Width != 64 || status.Height != 40 {
		t.Fatalf("status = %+v %v", status, err)
	}
}

func TestStreamSendsChangedFrames(t *testing.T) {
	fake := guesttest.New(64, 40)
	c := start(t, fake)
	id := c.ok("stream", protocol.StreamArgs{Width: 32, Height: 20, Format: "rgba-zlib", FPS: 60}).h.ID
	frame := c.next(protocol.KindFrame)
	var info protocol.FrameInfo
	if err := frame.h.Decode(&info); err != nil || frame.h.ID != id || info.Width != 32 || info.Height != 20 || info.Format != "rgba-zlib" {
		t.Fatalf("frame = %+v %+v %v", frame.h, info, err)
	}
	img, err := terminal.DecodeRGBA(frame.payload, 32, 20)
	if err != nil || img.RGBAAt(5, 5) != (color.RGBA{10, 20, 30, 255}) {
		t.Fatalf("first frame = %v %v", img.RGBAAt(5, 5), err)
	}

	// An unchanged screen sends nothing.
	select {
	case m := <-c.msgs:
		t.Fatalf("unexpected message for an unchanged screen: %+v", m.h)
	case <-time.After(150 * time.Millisecond):
	}

	fake.SetFill(color.RGBA{200, 100, 50, 255})
	frame = c.next(protocol.KindFrame)
	img, err = terminal.DecodeRGBA(frame.payload, 32, 20)
	if err != nil || img.RGBAAt(5, 5) != (color.RGBA{200, 100, 50, 255}) {
		t.Fatalf("changed frame = %v %v", img.RGBAAt(5, 5), err)
	}

	c.ok("stream-stop", nil)
	fake.SetFill(color.RGBA{1, 1, 1, 255})
	select {
	case m := <-c.msgs:
		t.Fatalf("frame after stream-stop: %+v", m.h)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestStreamPNGAndValidation(t *testing.T) {
	c := start(t, guesttest.New(64, 40))
	if m := c.call("stream", protocol.StreamArgs{Width: 0, Height: 20, Format: "png"}); m.h.OK {
		t.Fatal("zero width accepted")
	}
	if m := c.call("stream", protocol.StreamArgs{Width: 10, Height: 20, Format: "gif"}); m.h.OK {
		t.Fatal("unknown format accepted")
	}
	c.ok("stream", protocol.StreamArgs{Width: 16, Height: 10, Format: "png"})
	frame := c.next(protocol.KindFrame)
	img, err := png.Decode(bytes.NewReader(frame.payload))
	if err != nil || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 10 {
		t.Fatalf("png frame = %v %v", img, err)
	}
}
