package terminal

import (
	"image"
	"strconv"
	"strings"
)

// The sixel palette: a 6×6×6 colour cube (indices 0–215) plus 24 greys (216–239), like xterm's
// 256-colour palette. Desktop UIs are mostly flat colours and greys, so this keeps text and
// controls clean without per-frame palette work.
var (
	cubeLevels = [6]int{0, 51, 102, 153, 204, 255}
	greyLevels [24]int
	paletteRGB [240][3]int
	paletteDef string
)

func init() {
	var def strings.Builder
	for i := range 24 {
		greyLevels[i] = 8 + i*10
	}
	for i := range 240 {
		var r, g, b int
		if i < 216 {
			r, g, b = cubeLevels[i/36], cubeLevels[i/6%6], cubeLevels[i%6]
		} else {
			r = greyLevels[i-216]
			g, b = r, r
		}
		paletteRGB[i] = [3]int{r, g, b}
		def.WriteString("#" + strconv.Itoa(i) + ";2;" + strconv.Itoa(percent(r)) + ";" + strconv.Itoa(percent(g)) + ";" + strconv.Itoa(percent(b)))
	}
	paletteDef = def.String()
}

func percent(v int) int { return (v*100 + 127) / 255 }

func cubeIndex(v int) int { return (v + 25) / 51 }

// nearest maps a colour to the closer of its cube and grey candidates.
func nearest(r, g, b int) int {
	ri, gi, bi := cubeIndex(r), cubeIndex(g), cubeIndex(b)
	cube := ri*36 + gi*6 + bi
	cubeErr := sq(r-cubeLevels[ri]) + sq(g-cubeLevels[gi]) + sq(b-cubeLevels[bi])
	avg := (r + g + b) / 3
	gi2 := max(0, min(23, (avg-3)/10))
	gl := greyLevels[gi2]
	greyErr := sq(r-gl) + sq(g-gl) + sq(b-gl)
	if greyErr < cubeErr {
		return 216 + gi2
	}
	return cube
}

func sq(v int) int { return v * v }

// Sixel encodes img as a sixel DCS sequence with 1:1 pixel aspect ratio.
func Sixel(img *image.RGBA) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	indices := make([]uint8, w*h)
	for y := range h {
		row := img.Pix[(y+b.Min.Y-img.Rect.Min.Y)*img.Stride+(b.Min.X-img.Rect.Min.X)*4:]
		for x := range w {
			p := row[x*4 : x*4+3]
			indices[y*w+x] = uint8(nearest(int(p[0]), int(p[1]), int(p[2])))
		}
	}
	var out strings.Builder
	out.Grow(w * h / 2)
	out.WriteString("\x1bP0;1;0q\"1;1;" + strconv.Itoa(w) + ";" + strconv.Itoa(h))
	out.WriteString(paletteDef)
	bits := make([]byte, w)
	var used [240]bool
	for band := 0; band < h; band += 6 {
		rows := min(6, h-band)
		used = [240]bool{}
		for y := band; y < band+rows; y++ {
			for _, c := range indices[y*w : y*w+w] {
				used[c] = true
			}
		}
		first := true
		for c := range 240 {
			if !used[c] {
				continue
			}
			for x := range w {
				var v byte
				for dy := range rows {
					if indices[(band+dy)*w+x] == uint8(c) {
						v |= 1 << dy
					}
				}
				bits[x] = v
			}
			if !first {
				out.WriteByte('$')
			}
			first = false
			out.WriteString("#" + strconv.Itoa(c))
			writeRuns(&out, bits)
		}
		if band+6 < h {
			out.WriteByte('-')
		}
	}
	out.WriteString("\x1b\\")
	return out.String()
}

// writeRuns emits sixel characters with run-length encoding, trimming trailing empty columns.
func writeRuns(out *strings.Builder, bits []byte) {
	end := len(bits)
	for end > 0 && bits[end-1] == 0 {
		end--
	}
	for i := 0; i < end; {
		j := i + 1
		for j < end && bits[j] == bits[i] {
			j++
		}
		ch := byte('?' + bits[i])
		if n := j - i; n > 3 {
			out.WriteString("!" + strconv.Itoa(n))
			out.WriteByte(ch)
		} else {
			for range n {
				out.WriteByte(ch)
			}
		}
		i = j
	}
}
