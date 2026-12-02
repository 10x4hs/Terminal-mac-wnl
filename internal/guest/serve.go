// Package guest is the helper that runs inside the container. It answers framed requests on
// stdin/stdout and drives the X display: screenshots, pointer, keys, text and a frame stream.
package guest

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"github.com/10x4hs/Terminal-mac-wnl/internal/keys"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// Desktop is the display the helper controls. Buttons use X numbering: 1 left, 2 middle,
// 3 right, 4/5 wheel up/down, 6/7 wheel left/right.
type Desktop interface {
	Size() (width, height int, err error)
	Capture() (*image.RGBA, error)
	Move(x, y int) error
	Button(button int, down bool) error
	Key(spec string) error // xdotool syntax, already validated by keys.Parse
	Type(text string) error
}

var buttons = map[string]int{"": 1, "left": 1, "middle": 2, "right": 3}
var wheel = map[string]int{"up": 4, "down": 5, "left": 6, "right": 7}

type server struct {
	desktop Desktop
	version string
	out     *protocol.Writer

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// Serve handles requests until r ends or ctx is cancelled.
func Serve(ctx context.Context, r io.Reader, w io.Writer, d Desktop, version string) error {
	s := &server{desktop: d, version: version, out: protocol.NewWriter(w)}
	defer s.stopStream()
	reader := protocol.NewReader(r)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h, _, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Kind != protocol.KindRequest {
			continue
		}
		reply, payload := s.handle(ctx, h)
		err = s.out.Write(reply, payload)
		if errors.Is(err, protocol.ErrTooLarge) {
			err = s.out.Write(protocol.Failure(h.ID, fmt.Errorf("%s result is too large to send; use a smaller screen or JPEG", h.Action)), nil)
		}
		if err != nil {
			return err
		}
	}
}

func (s *server) handle(ctx context.Context, h protocol.Header) (protocol.Header, []byte) {
	result, payload, err := s.dispatch(ctx, h)
	if err != nil {
		return protocol.Failure(h.ID, err), nil
	}
	reply, err := protocol.Reply(h.ID, result)
	if err != nil {
		return protocol.Failure(h.ID, err), nil
	}
	return reply, payload
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("invalid arguments: %w", err)
	}
	return v, nil
}

func (s *server) dispatch(ctx context.Context, h protocol.Header) (any, []byte, error) {
	switch h.Action {
	case "status":
		w, hgt, err := s.desktop.Size()
		if err != nil {
			return nil, nil, err
		}
		return protocol.StatusInfo{Version: s.version, Display: display(), Width: w, Height: hgt}, nil, nil
	case "screenshot":
		args, err := decode[protocol.ScreenshotArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		img, err := s.desktop.Capture()
		if err != nil {
			return nil, nil, err
		}
		data, err := encodeImage(img, args.Format, args.Quality)
		if err != nil {
			return nil, nil, err
		}
		return protocol.ScreenInfo{Width: img.Rect.Dx(), Height: img.Rect.Dy()}, data, nil
	case "click":
		args, err := decode[protocol.PointArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.click(args)
	case "move":
		args, err := decode[protocol.PointArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		if err := s.inside(args.X, args.Y); err != nil {
			return nil, nil, err
		}
		return nil, nil, s.desktop.Move(args.X, args.Y)
	case "mouse":
		args, err := decode[protocol.PointArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.mouse(args)
	case "drag":
		args, err := decode[protocol.DragArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.drag(args)
	case "scroll":
		args, err := decode[protocol.ScrollArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.scroll(args)
	case "key":
		args, err := decode[protocol.KeyArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		spec, err := keys.Parse(args.Key)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.desktop.Key(spec)
	case "type":
		args, err := decode[protocol.TextArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		if args.Text == "" {
			return nil, nil, errors.New("text is empty")
		}
		return nil, nil, s.desktop.Type(args.Text)
	case "stream":
		args, err := decode[protocol.StreamArgs](h.Args)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, s.startStream(ctx, h.ID, args)
	case "stream-stop":
		s.stopStream()
		return nil, nil, nil
	}
	return nil, nil, fmt.Errorf("unknown action %q", h.Action)
}

func (s *server) inside(x, y int) error {
	w, h, err := s.desktop.Size()
	if err != nil {
		return err
	}
	if x < 0 || y < 0 || x >= w || y >= h {
		return fmt.Errorf("point (%d, %d) is outside the %d×%d screen", x, y, w, h)
	}
	return nil
}

func button(name string) (int, error) {
	b, ok := buttons[name]
	if !ok {
		return 0, fmt.Errorf("unknown button %q (left, right, middle)", name)
	}
	return b, nil
}

func (s *server) click(a protocol.PointArgs) error {
	if err := s.inside(a.X, a.Y); err != nil {
		return err
	}
	b, err := button(a.Button)
	if err != nil {
		return err
	}
	clicks := a.Clicks
	if clicks == 0 {
		clicks = 1
	}
	if clicks < 1 || clicks > 3 {
		return errors.New("clicks must be 1, 2 or 3")
	}
	if err := s.desktop.Move(a.X, a.Y); err != nil {
		return err
	}
	for range clicks {
		if err := s.desktop.Button(b, true); err != nil {
			return err
		}
		if err := s.desktop.Button(b, false); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) mouse(a protocol.PointArgs) error {
	if err := s.inside(a.X, a.Y); err != nil {
		return err
	}
	if err := s.desktop.Move(a.X, a.Y); err != nil {
		return err
	}
	switch a.State {
	case "move":
		return nil
	case "down", "up":
		b, err := button(a.Button)
		if err != nil {
			return err
		}
		return s.desktop.Button(b, a.State == "down")
	}
	return fmt.Errorf("unknown mouse state %q (down, up, move)", a.State)
}

func (s *server) drag(a protocol.DragArgs) error {
	if err := s.inside(a.X, a.Y); err != nil {
		return err
	}
	if err := s.inside(a.ToX, a.ToY); err != nil {
		return err
	}
	if err := s.desktop.Move(a.X, a.Y); err != nil {
		return err
	}
	if err := s.desktop.Button(1, true); err != nil {
		return err
	}
	// Intermediate motion lets toolkits recognise the drag before the release.
	const steps = 12
	for i := 1; i <= steps; i++ {
		x := a.X + (a.ToX-a.X)*i/steps
		y := a.Y + (a.ToY-a.Y)*i/steps
		if err := s.desktop.Move(x, y); err != nil {
			_ = s.desktop.Button(1, false)
			return err
		}
		time.Sleep(8 * time.Millisecond)
	}
	return s.desktop.Button(1, false)
}

func (s *server) scroll(a protocol.ScrollArgs) error {
	b, ok := wheel[a.Direction]
	if !ok {
		return fmt.Errorf("unknown scroll direction %q (up, down, left, right)", a.Direction)
	}
	amount := a.Amount
	if amount == 0 {
		amount = 3
	}
	if amount < 1 || amount > 50 {
		return errors.New("amount must be between 1 and 50")
	}
	if err := s.inside(a.X, a.Y); err != nil {
		return err
	}
	if err := s.desktop.Move(a.X, a.Y); err != nil {
		return err
	}
	for range amount {
		if err := s.desktop.Button(b, true); err != nil {
			return err
		}
		if err := s.desktop.Button(b, false); err != nil {
			return err
		}
	}
	return nil
}

func encodeImage(img *image.RGBA, format string, quality int) ([]byte, error) {
	var buf bytes.Buffer
	switch format {
	case "", "png":
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
			return nil, err
		}
	case "jpeg", "jpg":
		if quality <= 0 || quality > 100 {
			quality = 85
		}
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown image format %q (png, jpeg)", format)
	}
	return buf.Bytes(), nil
}

func (s *server) startStream(ctx context.Context, id uint64, a protocol.StreamArgs) error {
	if a.Width < 1 || a.Height < 1 || a.Width > 8192 || a.Height > 8192 {
		return fmt.Errorf("invalid stream size %d×%d", a.Width, a.Height)
	}
	switch a.Format {
	case "rgba-zlib", "rgba", "png":
	default:
		return fmt.Errorf("unknown stream format %q (rgba-zlib, rgba, png)", a.Format)
	}
	fps := a.FPS
	if fps <= 0 {
		fps = 30
	}
	fps = min(fps, 60)
	s.stopStream()
	streamCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.mu.Lock()
	s.cancel, s.done = cancel, done
	s.mu.Unlock()
	go func() {
		defer close(done)
		s.runStream(streamCtx, id, a, time.Second/time.Duration(fps))
	}()
	return nil
}

func (s *server) stopStream() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.cancel, s.done = nil, nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// runStream captures at most once per interval and sends a frame only when the screen changed.
func (s *server) runStream(ctx context.Context, id uint64, a protocol.StreamArgs, interval time.Duration) {
	var last uint32
	first := true
	var scaled *image.RGBA
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		img, err := s.desktop.Capture()
		if err != nil {
			_ = s.out.Write(protocol.Header{ID: id, Kind: protocol.KindFrame, Error: err.Error()}, nil)
			return
		}
		sum := crc32.ChecksumIEEE(img.Pix)
		if first || sum != last {
			first, last = false, sum
			frame := img
			if img.Rect.Dx() != a.Width || img.Rect.Dy() != a.Height {
				if scaled == nil {
					scaled = image.NewRGBA(image.Rect(0, 0, a.Width, a.Height))
				}
				draw.BiLinear.Scale(scaled, scaled.Rect, img, img.Rect, draw.Src, nil)
				frame = scaled
			}
			payload, err := encodeFrame(frame, a.Format)
			if err != nil {
				_ = s.out.Write(protocol.Header{ID: id, Kind: protocol.KindFrame, Error: err.Error()}, nil)
				return
			}
			info, _ := json.Marshal(protocol.FrameInfo{Width: a.Width, Height: a.Height, Format: a.Format})
			if ctx.Err() != nil {
				return
			}
			err = s.out.Write(protocol.Header{ID: id, Kind: protocol.KindFrame, OK: true, Result: info}, payload)
			if errors.Is(err, protocol.ErrTooLarge) {
				_ = s.out.Write(protocol.Header{ID: id, Kind: protocol.KindFrame, Error: "stream frame is too large; use a smaller window"}, nil)
				return
			}
			if err != nil {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func encodeFrame(img *image.RGBA, format string) ([]byte, error) {
	switch format {
	case "rgba":
		return bytes.Clone(img.Pix), nil
	case "png":
		return encodeImage(img, "png", 0)
	}
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(img.Pix); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
