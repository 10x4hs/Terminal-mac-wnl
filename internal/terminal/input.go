// Package terminal parses terminal input and encodes images for kitty, iTerm2 and sixel terminals.
// The input parser and layout follow terminal-mac (MIT, Copyright (c) 2026 Govijr).
package terminal

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type EventKind int

const (
	Text EventKind = iota + 1
	Key
	Mouse
	Quit
)

// Event is one decoded keystroke, text fragment or SGR mouse report.
type Event struct {
	Kind     EventKind
	Text     string
	Key      string // in keys.Parse syntax, e.g. "ctrl+right"
	Button   int    // raw SGR button code
	Column   int    // 1-based
	Row      int    // 1-based
	Released bool
}

// Parser decodes raw terminal input. Ctrl+] (0x1d) is reserved for quitting the viewer.
type Parser struct{ pending []byte }

var csiKeys = map[string]string{
	"A": "up", "B": "down", "C": "right", "D": "left", "H": "home", "F": "end", "Z": "shift+tab",
	"P": "f1", "Q": "f2", "R": "f3", "S": "f4",
}

var tildeKeys = map[int]string{
	1: "home", 2: "insert", 3: "delete", 4: "end", 5: "pageup", 6: "pagedown", 7: "home", 8: "end",
	11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5", 17: "f6", 18: "f7", 19: "f8", 20: "f9", 21: "f10", 23: "f11", 24: "f12",
}

// Feed consumes input and returns complete events. A lone ESC is held until more input arrives,
// or emitted as "escape" when flushEscape is set (typically after a short timeout).
func (p *Parser) Feed(input []byte, flushEscape bool) []Event {
	p.pending = append(p.pending, input...)
	var events []Event
	for len(p.pending) > 0 {
		b := p.pending[0]
		switch {
		case b == 0x1d:
			p.pending = p.pending[1:]
			events = append(events, Event{Kind: Quit})
		case b == 0x1b:
			event, used, complete := p.escape(flushEscape)
			if !complete {
				return events
			}
			p.pending = p.pending[used:]
			if event.Kind != 0 {
				events = append(events, event)
			}
		case b < 0x20 || b == 0x7f:
			p.pending = p.pending[1:]
			switch {
			case b == '\r' || b == '\n':
				events = append(events, Event{Kind: Key, Key: "return"})
			case b == '\t':
				events = append(events, Event{Kind: Key, Key: "tab"})
			case b == 0x7f || b == 0x08:
				events = append(events, Event{Kind: Key, Key: "backspace"})
			case b >= 1 && b <= 26:
				events = append(events, Event{Kind: Key, Key: "ctrl+" + string(rune('a'+b-1))})
			}
		default:
			if !utf8.FullRune(p.pending) {
				return events
			}
			r, size := utf8.DecodeRune(p.pending)
			p.pending = p.pending[size:]
			if r != utf8.RuneError {
				events = append(events, Event{Kind: Text, Text: string(r)})
			}
		}
	}
	return events
}

// escape decodes the sequence at the start of pending. complete is false when more bytes are needed.
func (p *Parser) escape(flush bool) (Event, int, bool) {
	buf := p.pending
	if len(buf) == 1 {
		if flush {
			return Event{Kind: Key, Key: "escape"}, 1, true
		}
		return Event{}, 0, false
	}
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
			if flush && len(buf) == 2 {
				return Event{Kind: Key, Key: "alt+["}, 2, true // the user typed Alt+[
			}
			if len(buf) > 128 {
				return Event{}, len(buf), true
			}
			return Event{}, 0, false
		}
		return csi(string(buf[2:end]), buf[end]), end + 1, true
	case 'O':
		if len(buf) < 3 {
			return Event{}, 0, false
		}
		if key, ok := csiKeys[string(buf[2])]; ok {
			return Event{Kind: Key, Key: key}, 3, true
		}
		return Event{}, 3, true
	case 0x1b:
		return Event{Kind: Key, Key: "escape"}, 1, true
	}
	r, size := utf8.DecodeRune(buf[1:])
	if r >= 0x20 && r < 0x7f {
		key := string(r)
		switch r {
		case '+':
			key = "plus" // "+" separates parts in key specs
		case ' ':
			key = "space"
		}
		return Event{Kind: Key, Key: "alt+" + key}, 1 + size, true
	}
	return Event{Kind: Key, Key: "escape"}, 1, true
}

func csi(params string, final byte) Event {
	if strings.HasPrefix(params, "<") && (final == 'M' || final == 'm') {
		fields := strings.Split(params[1:], ";")
		if len(fields) == 3 {
			b, e1 := strconv.Atoi(fields[0])
			c, e2 := strconv.Atoi(fields[1])
			r, e3 := strconv.Atoi(fields[2])
			if e1 == nil && e2 == nil && e3 == nil && c > 0 && r > 0 {
				return Event{Kind: Mouse, Button: b, Column: c, Row: r, Released: final == 'm'}
			}
		}
		return Event{}
	}
	fields := strings.Split(params, ";")
	modifier := ""
	if len(fields) == 2 {
		if m, err := strconv.Atoi(fields[1]); err == nil && m >= 2 && m <= 16 {
			modifier = modifierPrefix(m - 1)
		}
	}
	if final == '~' {
		n, err := strconv.Atoi(fields[0])
		if key, ok := tildeKeys[n]; ok && err == nil {
			return Event{Kind: Key, Key: modifier + key}
		}
		return Event{}
	}
	if key, ok := csiKeys[string(final)]; ok {
		if key == "shift+tab" {
			return Event{Kind: Key, Key: key}
		}
		return Event{Kind: Key, Key: modifier + key}
	}
	return Event{}
}

// modifierPrefix decodes the xterm modifier bitmask (1 shift, 2 alt, 4 ctrl, 8 meta).
func modifierPrefix(mask int) string {
	var prefix strings.Builder
	if mask&4 != 0 {
		prefix.WriteString("ctrl+")
	}
	if mask&2 != 0 {
		prefix.WriteString("alt+")
	}
	if mask&1 != 0 {
		prefix.WriteString("shift+")
	}
	if mask&8 != 0 {
		prefix.WriteString("super+")
	}
	return prefix.String()
}
