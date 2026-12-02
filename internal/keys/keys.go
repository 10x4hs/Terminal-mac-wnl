// Package keys turns agent key specs such as "ctrl+shift+t" or "cmd+space" into xdotool
// keystroke names. Output never starts with '-', so it cannot be mistaken for an xdotool option.
package keys

import (
	"fmt"
	"strconv"
	"strings"
)

var modifiers = map[string]string{
	"ctrl": "ctrl", "control": "ctrl",
	"alt": "alt", "option": "alt", "opt": "alt",
	"shift": "shift",
	"super": "super", "cmd": "super", "command": "super", "meta": "super", "win": "super", "windows": "super",
}

// A modifier pressed on its own.
var loneModifiers = map[string]string{"ctrl": "Control_L", "alt": "Alt_L", "shift": "Shift_L", "super": "Super_L"}

var named = map[string]string{
	"return": "Return", "enter": "Return", "tab": "Tab", "escape": "Escape", "esc": "Escape",
	"backspace": "BackSpace", "delete": "Delete", "del": "Delete", "insert": "Insert",
	"up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pageup": "Prior", "pagedown": "Next",
	"space": "space", "menu": "Menu", "printscreen": "Print", "print": "Print",
	"capslock": "Caps_Lock", "numlock": "Num_Lock", "scrolllock": "Scroll_Lock", "pause": "Pause",
	"plus": "plus", "minus": "minus", "equal": "equal", "comma": "comma", "period": "period",
	"slash": "slash", "backslash": "backslash", "semicolon": "semicolon", "apostrophe": "apostrophe",
	"grave": "grave", "bracketleft": "bracketleft", "bracketright": "bracketright",
}

var punctuation = map[string]string{
	"-": "minus", "=": "equal", ",": "comma", ".": "period", "/": "slash", "\\": "backslash",
	";": "semicolon", "'": "apostrophe", "`": "grave", "[": "bracketleft", "]": "bracketright",
}

// Parse validates spec and returns the xdotool form, for example "ctrl+alt+Delete".
func Parse(spec string) (string, error) {
	parts := strings.Split(spec, "+")
	if strings.TrimSpace(spec) == "" {
		return "", fmt.Errorf("empty key")
	}
	var out []string
	seen := map[string]bool{}
	for i, raw := range parts {
		part := strings.TrimSpace(raw)
		last := i == len(parts)-1
		if part == "" {
			return "", fmt.Errorf("invalid key %q: empty part", spec)
		}
		lower := strings.ToLower(part)
		if mod, ok := modifiers[lower]; ok && !last {
			if seen[mod] {
				return "", fmt.Errorf("invalid key %q: %s repeated", spec, mod)
			}
			seen[mod] = true
			out = append(out, mod)
			continue
		}
		if !last {
			return "", fmt.Errorf("invalid key %q: %q is not a modifier (ctrl, alt, shift, super)", spec, part)
		}
		key, err := keyName(part, lower)
		if err != nil {
			return "", fmt.Errorf("invalid key %q: %w", spec, err)
		}
		if mod, ok := modifiers[lower]; ok && seen[mod] {
			return "", fmt.Errorf("invalid key %q: %s repeated", spec, mod)
		}
		out = append(out, key)
	}
	return strings.Join(out, "+"), nil
}

func keyName(part, lower string) (string, error) {
	if mod, ok := modifiers[lower]; ok {
		return loneModifiers[mod], nil
	}
	if name, ok := named[lower]; ok {
		return name, nil
	}
	if name, ok := punctuation[part]; ok {
		return name, nil
	}
	if len(part) == 1 && (part[0] >= 'a' && part[0] <= 'z' || part[0] >= 'A' && part[0] <= 'Z' || part[0] >= '0' && part[0] <= '9') {
		return part, nil
	}
	if len(lower) >= 2 && lower[0] == 'f' {
		if n, err := strconv.Atoi(lower[1:]); err == nil && n >= 1 && n <= 24 {
			return "F" + lower[1:], nil
		}
	}
	return "", fmt.Errorf("unknown key %q", part)
}
