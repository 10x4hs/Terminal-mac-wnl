package terminal

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image"
	"image/color"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func feed(p *Parser, s string, flush bool) []Event { return p.Feed([]byte(s), flush) }

func TestParserBasics(t *testing.T) {
	var p Parser
	got := feed(&p, "ab\r\t\x7f\x03\x1d", false)
	want := []Event{
		{Kind: Text, Text: "a"}, {Kind: Text, Text: "b"},
		{Kind: Key, Key: "return"}, {Kind: Key, Key: "tab"}, {Kind: Key, Key: "backspace"},
		{Kind: Key, Key: "ctrl+c"}, {Kind: Quit},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParserEscapes(t *testing.T) {
	var p Parser
	cases := map[string]Event{
		"\x1b[A":    {Kind: Key, Key: "up"},
		"\x1bOB":    {Kind: Key, Key: "down"},
		"\x1b[3~":   {Kind: Key, Key: "delete"},
		"\x1b[Z":    {Kind: Key, Key: "shift+tab"},
		"\x1b[1;5C": {Kind: Key, Key: "ctrl+right"},
		"\x1b[1;2D": {Kind: Key, Key: "shift+left"},
		"\x1b[15~":  {Kind: Key, Key: "f5"},
		"\x1bOP":    {Kind: Key, Key: "f1"},
		"\x1bx":     {Kind: Key, Key: "alt+x"},
		"\x1b+":     {Kind: Key, Key: "alt+plus"},
		"\x1b ":     {Kind: Key, Key: "alt+space"},
	}
	for input, want := range cases {
		got := feed(&p, input, false)
		if len(got) != 1 || got[0] != want {
			t.Errorf("%q => %+v, want %+v", input, got, want)
		}
	}
}

func TestParserFlushesUnfinishedCSI(t *testing.T) {
	var p Parser
	if got := feed(&p, "\x1b[", false); len(got) != 0 {
		t.Fatalf("unfinished CSI emitted %+v", got)
	}
	got := feed(&p, "", true)
	if len(got) != 1 || got[0].Key != "alt+[" {
		t.Fatalf("flushed alt+[ = %+v", got)
	}
	if got := feed(&p, "x", false); len(got) != 1 || got[0].Text != "x" {
		t.Fatalf("next key after alt+[ = %+v", got)
	}
}

func TestParserMouse(t *testing.T) {
	var p Parser
	got := feed(&p, "\x1b[<0;10;5M\x1b[<0;10;5m\x1b[<64;3;4M", false)
	want := []Event{
		{Kind: Mouse, Button: 0, Column: 10, Row: 5},
		{Kind: Mouse, Button: 0, Column: 10, Row: 5, Released: true},
		{Kind: Mouse, Button: 64, Column: 3, Row: 4},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestParserSplitInput(t *testing.T) {
	var p Parser
	if got := feed(&p, "\x1b", false); len(got) != 0 {
		t.Fatalf("lone escape emitted %+v", got)
	}
	if got := feed(&p, "", true); len(got) != 1 || got[0].Key != "escape" {
		t.Fatalf("flushed escape = %+v", got)
	}
	han := []byte("한")
	if got := p.Feed(han[:2], false); len(got) != 0 {
		t.Fatalf("partial rune emitted %+v", got)
	}
	if got := p.Feed(han[2:], false); len(got) != 1 || got[0].Text != "한" {
		t.Fatalf("rune = %+v", got)
	}
	if got := feed(&p, "\x1b[<0;1", false); len(got) != 0 {
		t.Fatalf("partial mouse emitted %+v", got)
	}
	if got := feed(&p, ";2M", false); len(got) != 1 || got[0].Kind != Mouse {
		t.Fatalf("mouse = %+v", got)
	}
}

func TestMetricFilter(t *testing.T) {
	var f MetricFilter
	out := f.Feed([]byte("a\x1b[6;20;10tb\x1b[?62;4;22c\x1b_Gi=31;OK\x1b\\\x1b[4;800;1000tc\x1b]11;rgb:1a1a/2b2b/3c3c\x07"))
	if string(out) != "abc" {
		t.Fatalf("passthrough = %q", out)
	}
	if f.CellWidth != 10 || f.CellHeight != 20 || f.WindowWidth != 1000 || f.WindowHeight != 800 {
		t.Fatalf("metrics = %+v", f)
	}
	if !f.Sixel || f.GraphicsReplies[31] != "OK" || f.Background != 0x1a2b3c || !f.HasBackground {
		t.Fatalf("capabilities = %+v", f)
	}
	f2 := MetricFilter{}
	if out := f2.Feed([]byte("\x1b[A")); string(out) != "\x1b[A" {
		t.Fatalf("arrow swallowed: %q", out)
	}
}

func TestLayout(t *testing.T) {
	// 1280x800 desktop in a 100x41 terminal with 10x20 cells: 40 rows for the image.
	// Height-limited would need 128 columns, more than the 100 available: width-limited instead.
	l := Fit(1280, 800, 100, 41, 10, 20)
	if l.Columns != 100 || l.PixelWidth != 1000 || l.PixelHeight != 625 || l.Rows != 32 {
		t.Fatalf("layout = %+v", l)
	}
	x, y, ok := l.Point(l.Column, l.Row)
	if !ok || x != 6 || y != 12 {
		t.Fatalf("top-left = %d,%d,%v", x, y, ok)
	}
	if _, _, ok := l.Point(l.Column+l.Columns, l.Row); ok {
		t.Fatal("point right of the image accepted")
	}
	// The last row is only partly covered (625 of 640 pixels); its centre lies below the image.
	if _, _, ok := l.Point(l.Column, l.Row+l.Rows-1); ok {
		t.Fatal("point below the image accepted")
	}
	if x, y, ok := l.Point(l.Column+l.Columns-1, l.Row+l.Rows-2); !ok || x >= 1280 || y >= 800 || x < 1260 {
		t.Fatalf("bottom-right = %d,%d,%v", x, y, ok)
	}
	tall := Fit(800, 1280, 200, 21, 10, 20)
	if tall.Rows != 20 || tall.Column <= 1 {
		t.Fatalf("height-limited layout = %+v", tall)
	}
}

func decodeChunks(t *testing.T, escape string) (map[string]string, []byte) {
	t.Helper()
	var first map[string]string
	var data strings.Builder
	parts := strings.Split(escape, "\x1b\\")
	for _, part := range parts {
		if part == "" {
			continue
		}
		if !strings.HasPrefix(part, "\x1b_G") {
			t.Fatalf("unexpected segment %q", part[:min(20, len(part))])
		}
		control, payload, _ := strings.Cut(strings.TrimPrefix(part, "\x1b_G"), ";")
		keys := map[string]string{}
		for _, kv := range strings.Split(control, ",") {
			k, v, _ := strings.Cut(kv, "=")
			keys[k] = v
		}
		if keys["a"] == "d" {
			continue
		}
		if first == nil {
			first = keys
		}
		if len(payload) > 4096 {
			t.Fatalf("chunk of %d bytes", len(payload))
		}
		data.WriteString(payload)
	}
	raw, err := base64.StdEncoding.DecodeString(data.String())
	if err != nil {
		t.Fatal(err)
	}
	return first, raw
}

func TestKittyEncoding(t *testing.T) {
	pixels := bytes.Repeat([]byte{1, 2, 3, 255}, 64*48)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(pixels)
	_ = zw.Close()
	var k Kitty
	first := k.Frame(compressed.Bytes(), 64, 48, Layout{Columns: 8, Rows: 3})
	keys, raw := decodeChunks(t, first)
	if keys["a"] != "T" || keys["f"] != "32" || keys["o"] != "z" || keys["s"] != "64" || keys["v"] != "48" || keys["c"] != "8" || keys["r"] != "3" {
		t.Fatalf("control keys = %v", keys)
	}
	if !bytes.Equal(raw, compressed.Bytes()) {
		t.Fatal("payload mismatch")
	}
	second := k.Frame(compressed.Bytes(), 64, 48, Layout{Columns: 8, Rows: 3})
	if !strings.Contains(second, "a=d,d=I,i="+keys["i"]) {
		t.Fatal("second frame does not delete the first image")
	}
	if !strings.Contains(k.Clear(), "a=d") {
		t.Fatal("clear does not delete images")
	}
}

func TestITermEncoding(t *testing.T) {
	escape := ITerm([]byte("PNGDATA"), Layout{Columns: 10, Rows: 4})
	if !strings.HasPrefix(escape, "\x1b]1337;File=inline=1;") || !strings.Contains(escape, "width=10;height=4") ||
		!strings.HasSuffix(escape, ":"+base64.StdEncoding.EncodeToString([]byte("PNGDATA"))+"\a") {
		t.Fatalf("escape = %q", escape)
	}
}

// decodeSixel is a minimal sixel decoder for the subset Sixel emits.
func decodeSixel(t *testing.T, s string) *image.RGBA {
	t.Helper()
	if !strings.HasPrefix(s, "\x1bP") || !strings.HasSuffix(s, "\x1b\\") {
		t.Fatalf("not a DCS sequence: %q", s[:min(10, len(s))])
	}
	body := s[strings.IndexByte(s, 'q')+1 : len(s)-2]
	if !strings.HasPrefix(body, "\"") {
		t.Fatal("missing raster attributes")
	}
	end := strings.IndexByte(body, '#')
	raster := strings.Split(body[1:end], ";")
	w, _ := strconv.Atoi(raster[2])
	h, _ := strconv.Atoi(raster[3])
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	palette := map[int]color.RGBA{}
	current, x, band := 0, 0, 0
	number := func(i int) (int, int) {
		j := i
		for j < len(body) && body[j] >= '0' && body[j] <= '9' {
			j++
		}
		n, _ := strconv.Atoi(body[i:j])
		return n, j
	}
	for i := end; i < len(body); {
		c := body[i]
		switch {
		case c == '#':
			n, j := number(i + 1)
			current = n
			if j < len(body) && body[j] == ';' {
				fields := []int{}
				k := j
				for len(fields) < 4 && k < len(body) && body[k] == ';' {
					v, next := number(k + 1)
					fields = append(fields, v)
					k = next
				}
				palette[n] = color.RGBA{uint8(math.Round(float64(fields[1]) * 255 / 100)), uint8(math.Round(float64(fields[2]) * 255 / 100)), uint8(math.Round(float64(fields[3]) * 255 / 100)), 255}
				j = k
			}
			i = j
		case c == '$':
			x = 0
			i++
		case c == '-':
			x = 0
			band++
			i++
		case c == '!':
			n, j := number(i + 1)
			for r := 0; r < n; r++ {
				paint(img, palette[current], x, band, body[j])
				x++
			}
			i = j + 1
		case c >= '?' && c <= '~':
			paint(img, palette[current], x, band, c)
			x++
			i++
		default:
			t.Fatalf("unexpected byte %q at %d", c, i)
		}
	}
	return img
}

func paint(img *image.RGBA, c color.RGBA, x, band int, sixel byte) {
	bits := sixel - '?'
	for b := 0; b < 6; b++ {
		if bits&(1<<b) != 0 {
			img.SetRGBA(x, band*6+b, c)
		}
	}
}

func TestSixelRoundTrip(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 9, 13))
	colors := []color.RGBA{{255, 0, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}, {0, 0, 0, 255}}
	for y := 0; y < 13; y++ {
		for x := 0; x < 9; x++ {
			src.SetRGBA(x, y, colors[(x/3+y/4)%len(colors)])
		}
	}
	out := decodeSixel(t, Sixel(src))
	if out.Bounds() != src.Bounds() {
		t.Fatalf("bounds %v", out.Bounds())
	}
	for y := 0; y < 13; y++ {
		for x := 0; x < 9; x++ {
			a, b := src.RGBAAt(x, y), out.RGBAAt(x, y)
			if diff(a.R, b.R) > 8 || diff(a.G, b.G) > 8 || diff(a.B, b.B) > 8 {
				t.Fatalf("pixel %d,%d: %v != %v", x, y, b, a)
			}
		}
	}
}

func TestSixelQuantizesPhotos(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 40; x++ {
			src.SetRGBA(x, y, color.RGBA{uint8(x * 6), uint8(y * 20), 128, 255})
		}
	}
	out := decodeSixel(t, Sixel(src))
	for y := 0; y < 12; y++ {
		for x := 0; x < 40; x++ {
			a, b := src.RGBAAt(x, y), out.RGBAAt(x, y)
			if diff(a.R, b.R) > 40 || diff(a.G, b.G) > 40 || diff(a.B, b.B) > 40 {
				t.Fatalf("pixel %d,%d: %v too far from %v", x, y, b, a)
			}
		}
	}
}

func diff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestDecodeFrame(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.SetRGBA(1, 1, color.RGBA{9, 8, 7, 255})
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write(src.Pix)
	_ = zw.Close()
	img, err := DecodeRGBA(compressed.Bytes(), 3, 2)
	if err != nil || img.RGBAAt(1, 1) != (color.RGBA{9, 8, 7, 255}) {
		t.Fatalf("decode = %v %v", img, err)
	}
	if _, err := DecodeRGBA(compressed.Bytes(), 4, 2); err == nil {
		t.Fatal("size mismatch accepted")
	}
}
