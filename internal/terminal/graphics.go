package terminal

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
)

// Kitty encodes frames for the kitty graphics protocol, double-buffered between image IDs 2 and 3
// so the previous frame is deleted only after the new one is placed.
type Kitty struct{ current int }

// Frame transmits zlib-compressed RGBA pixels (o=z) and places them over the layout's cells.
// The image sits below cell backgrounds (z < -1073741824) so status text drawn on top stays visible.
func (k *Kitty) Frame(compressed []byte, width, height int, l Layout) string {
	next := 2
	if k.current == 2 {
		next = 3
	}
	header := fmt.Sprintf("a=T,f=32,o=z,s=%d,v=%d,i=%d,q=2,C=1,c=%d,r=%d,z=-1073741825,", width, height, next, l.Columns, l.Rows)
	out := chunk(header, compressed)
	if k.current != 0 {
		out += fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2;\x1b\\", k.current)
	}
	k.current = next
	return out
}

// Clear deletes both buffers. Send it before leaving the alternate screen.
func (k *Kitty) Clear() string {
	k.current = 0
	return "\x1b_Ga=d,d=I,i=2,q=2;\x1b\\\x1b_Ga=d,d=I,i=3,q=2;\x1b\\"
}

func chunk(header string, data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	var out strings.Builder
	out.Grow(len(encoded) + len(encoded)/4096*16 + 128)
	for offset := 0; offset < len(encoded) || offset == 0; {
		end := min(offset+4096, len(encoded))
		more := 0
		if end < len(encoded) {
			more = 1
		}
		out.WriteString("\x1b_G")
		if offset == 0 {
			out.WriteString(header)
		}
		out.WriteString("m=" + strconv.Itoa(more) + ";")
		out.WriteString(encoded[offset:end])
		out.WriteString("\x1b\\")
		if end == len(encoded) {
			break
		}
		offset = end
	}
	return out.String()
}

// ITerm encodes a PNG for iTerm2's inline image protocol, stretched over the layout's cells.
func ITerm(png []byte, l Layout) string {
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=0:%s\a",
		len(png), l.Columns, l.Rows, base64.StdEncoding.EncodeToString(png))
}

// DecodeRGBA inflates a zlib-compressed RGBA frame of the given size.
func DecodeRGBA(compressed []byte, width, height int) (*image.RGBA, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	want := width * height * 4
	pix := make([]byte, want)
	if _, err := io.ReadFull(zr, pix); err != nil {
		return nil, fmt.Errorf("frame is smaller than %dx%d: %w", width, height, err)
	}
	if n, _ := zr.Read(make([]byte, 1)); n != 0 {
		return nil, fmt.Errorf("frame is larger than %dx%d", width, height)
	}
	return &image.RGBA{Pix: pix, Stride: width * 4, Rect: image.Rect(0, 0, width, height)}, nil
}
