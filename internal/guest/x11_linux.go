//go:build linux

package guest

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os/exec"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// X11 drives an X display: GetImage for capture, XTEST for the pointer and xdotool for keys and
// text, because xdotool already handles keysym lookup and Unicode typing.
type X11 struct {
	conn      *xgb.Conn
	root      xproto.Window
	lsbFirst  bool
	bitsPerPx byte
}

// OpenX11 connects to display, for example ":1".
func OpenX11(display string) (*X11, error) {
	conn, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, fmt.Errorf("cannot connect to X display %s: %w", display, err)
	}
	if err := xtest.Init(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("X display %s has no XTEST extension: %w", display, err)
	}
	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)
	x := &X11{conn: conn, root: screen.Root, lsbFirst: setup.ImageByteOrder == xproto.ImageOrderLSBFirst}
	for _, f := range setup.PixmapFormats {
		if f.Depth == screen.RootDepth {
			x.bitsPerPx = f.BitsPerPixel
		}
	}
	if screen.RootDepth != 24 && screen.RootDepth != 32 || x.bitsPerPx != 32 {
		conn.Close()
		return nil, fmt.Errorf("unsupported X visual: depth %d, %d bits per pixel (want 24/32)", screen.RootDepth, x.bitsPerPx)
	}
	return x, nil
}

func (x *X11) Close() { x.conn.Close() }

func (x *X11) Size() (int, int, error) {
	g, err := xproto.GetGeometry(x.conn, xproto.Drawable(x.root)).Reply()
	if err != nil {
		return 0, 0, err
	}
	return int(g.Width), int(g.Height), nil
}

func (x *X11) Capture() (*image.RGBA, error) {
	w, h, err := x.Size()
	if err != nil {
		return nil, err
	}
	reply, err := xproto.GetImage(x.conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.root), 0, 0, uint16(w), uint16(h), 0xffffffff).Reply()
	if err != nil {
		return nil, err
	}
	if len(reply.Data) < w*h*4 {
		return nil, fmt.Errorf("short X image: %d bytes for %d×%d", len(reply.Data), w, h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	src, dst := reply.Data, img.Pix
	if x.lsbFirst { // B G R X
		for i := 0; i < w*h*4; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 255
		}
	} else { // X R G B
		for i := 0; i < w*h*4; i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+1], src[i+2], src[i+3], 255
		}
	}
	return img, nil
}

func (x *X11) Move(px, py int) error {
	return xtest.FakeInputChecked(x.conn, xproto.MotionNotify, 0, 0, x.root, int16(px), int16(py), 0).Check()
}

func (x *X11) Button(button int, down bool) error {
	kind := byte(xproto.ButtonRelease)
	if down {
		kind = xproto.ButtonPress
	}
	return xtest.FakeInputChecked(x.conn, kind, byte(button), 0, x.root, 0, 0, 0).Check()
}

func (x *X11) Key(spec string) error {
	if strings.HasPrefix(spec, "-") {
		return errors.New("invalid key")
	}
	return xdotool(nil, "key", "--clearmodifiers", "--delay", "12", spec)
}

func (x *X11) Type(text string) error {
	// Reading from stdin keeps text that starts with '-' from being parsed as an option.
	return xdotool(strings.NewReader(text), "type", "--clearmodifiers", "--delay", "6", "--file", "-")
}

func xdotool(stdin *strings.Reader, args ...string) error {
	cmd := exec.Command("xdotool", args...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	timer := time.AfterFunc(60*time.Second, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("xdotool %s: %v %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
