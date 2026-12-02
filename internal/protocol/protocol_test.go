package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	args, _ := json.Marshal(PointArgs{X: 10, Y: 20, Button: "left", Clicks: 2})
	if err := w.Write(Header{ID: 7, Kind: KindRequest, Action: "click", Args: args}, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Write(Header{ID: 7, Kind: KindReply, OK: true}, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}

	r := NewReader(&buf)
	h, payload, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != 7 || h.Kind != KindRequest || h.Action != "click" || len(payload) != 0 {
		t.Fatalf("unexpected request %+v %v", h, payload)
	}
	var got PointArgs
	if err := json.Unmarshal(h.Args, &got); err != nil || got.X != 10 || got.Y != 20 || got.Clicks != 2 {
		t.Fatalf("args = %+v, %v", got, err)
	}
	h, payload, err = r.Read()
	if err != nil || !h.OK || !bytes.Equal(payload, []byte{1, 2, 3}) {
		t.Fatalf("reply = %+v %v %v", h, payload, err)
	}
	if _, _, err := r.Read(); !errors.Is(err, io.EOF) {
		t.Fatalf("want EOF, got %v", err)
	}
}

func TestRejectsOversizedHeader(t *testing.T) {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(MaxHeader+1))
	if _, _, err := NewReader(&buf).Read(); err == nil {
		t.Fatal("oversized header accepted")
	}
}

func TestRejectsOversizedPayload(t *testing.T) {
	var buf bytes.Buffer
	header := []byte(`{"id":1,"kind":"reply"}`)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(header)))
	buf.Write(header)
	_ = binary.Write(&buf, binary.BigEndian, uint32(MaxPayload+1))
	if _, _, err := NewReader(&buf).Read(); err == nil {
		t.Fatal("oversized payload accepted")
	}
}

func TestTruncatedMessage(t *testing.T) {
	var buf bytes.Buffer
	_ = NewWriter(&buf).Write(Header{ID: 1, Kind: KindReply}, []byte("payload"))
	data := buf.Bytes()[:buf.Len()-2]
	if _, _, err := NewReader(bytes.NewReader(data)).Read(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("want ErrUnexpectedEOF, got %v", err)
	}
}

func TestResultHelpers(t *testing.T) {
	h, err := Reply(3, ScreenInfo{Width: 1280, Height: 800})
	if err != nil {
		t.Fatal(err)
	}
	var info ScreenInfo
	if err := h.Decode(&info); err != nil || info.Width != 1280 || h.ID != 3 || !h.OK {
		t.Fatalf("decode = %+v %+v %v", h, info, err)
	}
	failure := Failure(4, errors.New("boom"))
	if failure.OK || failure.Error != "boom" || failure.Kind != KindReply {
		t.Fatalf("failure = %+v", failure)
	}
}
