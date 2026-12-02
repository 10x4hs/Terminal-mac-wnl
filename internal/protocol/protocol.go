// Package protocol defines the framed messages exchanged between the host and the guest helper
// over the stdin/stdout of `docker exec`.
//
// Each message is: uint32 header length | JSON header | uint32 payload length | payload, with
// lengths in big endian. Payloads carry screenshots and stream frames without base64 overhead.
package protocol

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	MaxHeader  = 1 << 20
	MaxPayload = 64 << 20
)

const (
	KindRequest = "request"
	KindReply   = "reply"
	KindFrame   = "frame"
)

// Header is the JSON part of every message.
type Header struct {
	ID     uint64          `json:"id"`
	Kind   string          `json:"kind"`
	Action string          `json:"action,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	OK     bool            `json:"ok,omitempty"`
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

// Decode unmarshals the header's result into v.
func (h Header) Decode(v any) error {
	if len(h.Result) == 0 {
		return errors.New("reply has no result")
	}
	return json.Unmarshal(h.Result, v)
}

// Reply builds a successful reply carrying result.
func Reply(id uint64, result any) (Header, error) {
	h := Header{ID: id, Kind: KindReply, OK: true}
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return h, err
		}
		h.Result = data
	}
	return h, nil
}

// Failure builds an error reply.
func Failure(id uint64, err error) Header {
	return Header{ID: id, Kind: KindReply, Error: err.Error()}
}

// Request arguments.
type (
	// PointArgs is used by click, move and the low-level mouse action.
	PointArgs struct {
		X      int    `json:"x"`
		Y      int    `json:"y"`
		Button string `json:"button,omitempty"` // left, right, middle
		Clicks int    `json:"clicks,omitempty"`
		State  string `json:"state,omitempty"` // mouse: down, up, move
	}
	DragArgs struct {
		X   int `json:"x"`
		Y   int `json:"y"`
		ToX int `json:"toX"`
		ToY int `json:"toY"`
	}
	ScrollArgs struct {
		X         int    `json:"x"`
		Y         int    `json:"y"`
		Direction string `json:"direction"` // up, down, left, right
		Amount    int    `json:"amount,omitempty"`
	}
	TextArgs struct {
		Text string `json:"text"`
	}
	KeyArgs struct {
		Key string `json:"key"`
	}
	ScreenshotArgs struct {
		Format  string `json:"format,omitempty"` // png (default) or jpeg
		Quality int    `json:"quality,omitempty"`
	}
	StreamArgs struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Format string `json:"format"` // rgba-zlib, rgba, png
		FPS    int    `json:"fps,omitempty"`
	}
)

// Results.
type (
	ScreenInfo struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	StatusInfo struct {
		Version string `json:"version"`
		Display string `json:"display"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
	}
	FrameInfo struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Format string `json:"format"`
	}
)

// ErrTooLarge is returned by Write for a message over MaxHeader or MaxPayload. Nothing is written.
var ErrTooLarge = errors.New("message exceeds the protocol size limit")

// Writer writes messages. It is safe for concurrent use.
type Writer struct {
	mu sync.Mutex
	w  *bufio.Writer
}

func NewWriter(w io.Writer) *Writer { return &Writer{w: bufio.NewWriterSize(w, 64<<10)} }

func (w *Writer) Write(h Header, payload []byte) error {
	header, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if len(header) > MaxHeader || len(payload) > MaxPayload {
		return ErrTooLarge
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(header)))
	if _, err := w.w.Write(size[:]); err != nil {
		return err
	}
	if _, err := w.w.Write(header); err != nil {
		return err
	}
	binary.BigEndian.PutUint32(size[:], uint32(len(payload)))
	if _, err := w.w.Write(size[:]); err != nil {
		return err
	}
	if _, err := w.w.Write(payload); err != nil {
		return err
	}
	return w.w.Flush()
}

// Reader reads messages. It is not safe for concurrent use.
type Reader struct{ r *bufio.Reader }

func NewReader(r io.Reader) *Reader { return &Reader{r: bufio.NewReaderSize(r, 64<<10)} }

// Read returns io.EOF at a clean end of stream and io.ErrUnexpectedEOF inside a message.
func (r *Reader) Read() (Header, []byte, error) {
	var h Header
	headerSize, err := r.length(MaxHeader, true)
	if err != nil {
		return h, nil, err
	}
	header := make([]byte, headerSize)
	if _, err := io.ReadFull(r.r, header); err != nil {
		return h, nil, unexpected(err)
	}
	if err := json.Unmarshal(header, &h); err != nil {
		return h, nil, fmt.Errorf("invalid message header: %w", err)
	}
	payloadSize, err := r.length(MaxPayload, false)
	if err != nil {
		return h, nil, err
	}
	var payload []byte
	if payloadSize > 0 {
		payload = make([]byte, payloadSize)
		if _, err := io.ReadFull(r.r, payload); err != nil {
			return h, nil, unexpected(err)
		}
	}
	return h, payload, nil
}

func (r *Reader) length(limit int, first bool) (int, error) {
	var size [4]byte
	if _, err := io.ReadFull(r.r, size[:]); err != nil {
		if first && errors.Is(err, io.EOF) {
			return 0, io.EOF
		}
		return 0, unexpected(err)
	}
	n := int(binary.BigEndian.Uint32(size[:]))
	if n > limit {
		return 0, fmt.Errorf("message part of %d bytes exceeds the %d byte limit", n, limit)
	}
	return n, nil
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
