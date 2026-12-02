package keys

import "testing"

func TestParse(t *testing.T) {
	cases := map[string]string{
		"return":          "Return",
		"ENTER":           "Return",
		"ctrl+c":          "ctrl+c",
		"cmd+space":       "super+space",
		"win+e":           "super+e",
		"Ctrl+Alt+Delete": "ctrl+alt+Delete",
		"alt+f4":          "alt+F4",
		"f12":             "F12",
		"pagedown":        "Next",
		"pageup":          "Prior",
		"shift+tab":       "shift+Tab",
		"-":               "minus",
		"ctrl+plus":       "ctrl+plus",
		"ctrl+=":          "ctrl+equal",
		"a":               "a",
		"ctrl+shift+T":    "ctrl+shift+T",
		"super":           "Super_L",
		"esc":             "Escape",
		"up":              "Up",
		" ctrl + l ":      "ctrl+l",
		"ctrl+right":      "ctrl+Right",
		"backspace":       "BackSpace",
		"7":               "7",
	}
	for input, want := range cases {
		got, err := Parse(input)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("Parse(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, input := range []string{"", "ctrl+", "+", "ctrl+foo", "--help", "ctrl+a+b", "a b", "ctrl+ctrl", "f25", "é"} {
		if got, err := Parse(input); err == nil {
			t.Errorf("Parse(%q) = %q, want error", input, got)
		}
	}
}
