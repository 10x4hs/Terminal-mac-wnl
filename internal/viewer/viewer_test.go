package viewer

import (
	"testing"

	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/terminal"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, "iterm"},
		{map[string]string{"TERM_PROGRAM": "WezTerm"}, "iterm"},
		{map[string]string{"TERM": "xterm-kitty"}, "kitty"},
		{map[string]string{"TERM": "xterm-ghostty"}, "kitty"},
		{map[string]string{"WT_SESSION": "abc"}, "sixel"},
		{map[string]string{"TERM": "xterm-256color"}, ""},
	}
	for _, c := range cases {
		if got := Detect(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("Detect(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestMouseMapping(t *testing.T) {
	v := &viewer{actions: make(chan action, 16)}
	v.layout = terminal.Fit(1280, 800, 128, 41, 10, 20) // 1:1 pixels, image at column 1, row 1
	v.handle([]terminal.Event{
		{Kind: terminal.Mouse, Button: 0, Column: 11, Row: 6},                 // press left
		{Kind: terminal.Mouse, Button: 32, Column: 21, Row: 6},                // drag
		{Kind: terminal.Mouse, Button: 0, Column: 21, Row: 6, Released: true}, // release
		{Kind: terminal.Mouse, Button: 65, Column: 2, Row: 2},                 // wheel down
		{Kind: terminal.Mouse, Button: 32, Column: 30, Row: 6},                // hover: ignored
		{Kind: terminal.Text, Text: "a"}, {Kind: terminal.Text, Text: "한"},
		{Kind: terminal.Key, Key: "return"},
	})
	want := []action{
		{"mouse", protocol.PointArgs{X: 105, Y: 110, State: "down", Button: "left"}},
		{"mouse", protocol.PointArgs{X: 205, Y: 110, State: "move"}},
		{"mouse", protocol.PointArgs{X: 205, Y: 110, State: "up", Button: "left"}},
		{"scroll", protocol.ScrollArgs{X: 15, Y: 30, Direction: "down", Amount: 1}},
		{"type", protocol.TextArgs{Text: "a한"}},
		{"key", protocol.KeyArgs{Key: "return"}},
	}
	if len(v.actions) != len(want) {
		t.Fatalf("%d actions, want %d", len(v.actions), len(want))
	}
	for i, w := range want {
		if got := <-v.actions; got != w {
			t.Errorf("action %d = %+v, want %+v", i, got, w)
		}
	}
}

func TestChordAndExtraButtons(t *testing.T) {
	v := &viewer{actions: make(chan action, 16)}
	v.layout = terminal.Fit(1280, 800, 128, 41, 10, 20)
	v.handle([]terminal.Event{
		{Kind: terminal.Mouse, Button: 128, Column: 2, Row: 2},                 // back button: ignored
		{Kind: terminal.Mouse, Button: 128, Column: 2, Row: 2, Released: true}, // ignored
		{Kind: terminal.Mouse, Button: 0, Column: 2, Row: 2},                   // left down
		{Kind: terminal.Mouse, Button: 2, Column: 2, Row: 2},                   // right down
		{Kind: terminal.Mouse, Button: 2, Column: 2, Row: 2, Released: true},   // right up
		{Kind: terminal.Mouse, Button: 0, Column: 2, Row: 2, Released: true},   // left up
		{Kind: terminal.Mouse, Button: 1, Column: 2, Row: 2},                   // middle down, never released
	})
	var got []string
	for len(v.actions) > 0 {
		a := <-v.actions
		p := a.args.(protocol.PointArgs)
		got = append(got, p.State+" "+p.Button)
	}
	want := []string{"down left", "down right", "up right", "up left", "down middle"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	release := v.releaseAll()
	if len(release) != 1 || release[0].args.(protocol.PointArgs).Button != "middle" || release[0].args.(protocol.PointArgs).State != "up" {
		t.Fatalf("releaseAll = %+v", release)
	}
	if len(v.releaseAll()) != 0 {
		t.Fatal("buttons still held after releaseAll")
	}
}

func TestReadOnlyDropsInput(t *testing.T) {
	v := &viewer{actions: make(chan action, 16), opts: Options{ReadOnly: true}}
	v.layout = terminal.Fit(1280, 800, 128, 41, 10, 20)
	if quit := v.handle([]terminal.Event{{Kind: terminal.Text, Text: "x"}, {Kind: terminal.Mouse, Column: 3, Row: 3}}); quit {
		t.Fatal("quit")
	}
	if len(v.actions) != 0 {
		t.Fatalf("read-only viewer queued %d actions", len(v.actions))
	}
	if !v.handle([]terminal.Event{{Kind: terminal.Quit}}) {
		t.Fatal("Ctrl+] did not quit")
	}
}
