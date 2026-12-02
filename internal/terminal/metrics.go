package terminal

import (
	"strconv"
	"strings"
)

// Queries asks for cell size (CSI 16 t), window size (CSI 14 t), iTerm2's cell size, the background
// colour (OSC 11) and the primary device attributes, whose "4" parameter advertises sixel.
const Queries = "\x1b[16t\x1b[14t\x1b]1337;ReportCellSize\a\x1b]11;?\a\x1b[c"

// MetricFilter strips terminal replies out of the input stream and records what they report.
type MetricFilter struct {
	CellWidth, CellHeight     float64
	CellScale                 float64 // iTerm2 reports points plus a Retina scale
	WindowWidth, WindowHeight float64
	Background                uint32
	HasBackground             bool
	Sixel                     bool
	DeviceAttributes          bool
	GraphicsReplies           map[int]string
	pending                   []byte
}

// Feed returns the bytes that are not terminal replies. Incomplete sequences are held back.
func (f *MetricFilter) Feed(input []byte) []byte {
	f.pending = append(f.pending, input...)
	var out []byte
	for len(f.pending) > 0 {
		if f.pending[0] != 0x1b {
			out = append(out, f.pending[0])
			f.pending = f.pending[1:]
			continue
		}
		if len(f.pending) == 1 {
			break
		}
		used, passthrough, complete := f.sequence()
		if !complete {
			if len(f.pending) > 4096 {
				f.pending = nil
			}
			break
		}
		if passthrough {
			out = append(out, f.pending[:used]...)
		}
		f.pending = f.pending[used:]
	}
	return out
}

// Flush returns held bytes, for example a lone ESC the user typed.
func (f *MetricFilter) Flush() []byte {
	out := f.pending
	f.pending = nil
	return out
}

func (f *MetricFilter) sequence() (used int, passthrough, complete bool) {
	buf := f.pending
	switch buf[1] {
	case '[':
		end := -1
		for i := 2; i < len(buf); i++ {
			if buf[i] >= 0x40 && buf[i] <= 0x7e {
				end = i
				break
			}
		}
		if end < 0 {
			return 0, false, false
		}
		params := string(buf[2:end])
		switch {
		case buf[end] == 't':
			v := numbers(params, ";")
			if len(v) == 3 && v[1] > 0 && v[2] > 0 {
				switch v[0] {
				case 6:
					f.CellHeight, f.CellWidth = v[1], v[2]
					return end + 1, false, true
				case 4:
					f.WindowHeight, f.WindowWidth = v[1], v[2]
					return end + 1, false, true
				}
			}
		case buf[end] == 'c' && strings.HasPrefix(params, "?"):
			f.DeviceAttributes = true
			for _, p := range strings.Split(params[1:], ";") {
				if p == "4" {
					f.Sixel = true
				}
			}
			return end + 1, false, true
		}
		return end + 1, true, true
	case ']':
		end := -1
		for i := 2; i < len(buf); i++ {
			if buf[i] == 0x07 || (buf[i] == '\\' && buf[i-1] == 0x1b) {
				end = i
				break
			}
		}
		if end < 0 {
			return 0, false, false
		}
		text := string(buf[2:end])
		text = strings.TrimSuffix(text, "\x1b")
		if rest, ok := strings.CutPrefix(text, "1337;ReportCellSize="); ok {
			v := numbers(rest, ";")
			if len(v) >= 2 && v[0] >= 1 && v[0] <= 512 && v[1] >= 1 && v[1] <= 512 {
				f.CellHeight, f.CellWidth = v[0], v[1]
			}
			if len(v) >= 3 && v[2] >= 1 && v[2] <= 4 {
				f.CellScale = v[2]
			}
			return end + 1, false, true
		}
		if rest, ok := strings.CutPrefix(text, "11;rgb:"); ok {
			channels := strings.Split(rest, "/")
			if len(channels) == 3 {
				var rgb uint32
				valid := true
				for _, c := range channels {
					if len(c) < 2 {
						valid = false
						break
					}
					n, err := strconv.ParseUint(c[:2], 16, 8)
					if err != nil {
						valid = false
						break
					}
					rgb = rgb<<8 | uint32(n)
				}
				if valid {
					f.Background, f.HasBackground = rgb, true
				}
			}
			return end + 1, false, true
		}
		return end + 1, true, true
	case '_':
		end := -1
		for i := 3; i < len(buf); i++ {
			if buf[i] == '\\' && buf[i-1] == 0x1b {
				end = i
				break
			}
		}
		if end < 0 {
			return 0, false, false
		}
		body := string(buf[2 : end-1])
		if strings.HasPrefix(body, "G") {
			control, message, _ := strings.Cut(body[1:], ";")
			for _, kv := range strings.Split(control, ",") {
				if v, ok := strings.CutPrefix(kv, "i="); ok {
					if id, err := strconv.Atoi(v); err == nil {
						if f.GraphicsReplies == nil {
							f.GraphicsReplies = map[int]string{}
						}
						f.GraphicsReplies[id] = message
					}
				}
			}
		}
		return end + 1, false, true
	}
	return 1, true, true
}

func numbers(s, sep string) []float64 {
	var out []float64
	for _, part := range strings.Split(s, sep) {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}
