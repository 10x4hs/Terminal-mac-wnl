// Package viewer shows the desktop inside the terminal and forwards keyboard and mouse input.
package viewer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/10x4hs/Terminal-mac-wnl/internal/host"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/terminal"
)

// ErrUnsupported means the terminal cannot show images.
var ErrUnsupported = errors.New("this terminal cannot show images; use kitty, Ghostty, WezTerm, iTerm2, Windows Terminal 1.22+ or another sixel terminal, or pass --protocol")

type Options struct {
	Name     string
	Protocol string // kitty, iterm, sixel, or "" to detect
	ReadOnly bool
}

// Detect picks a graphics protocol from the environment. "" means ask the terminal.
func Detect(env func(string) string) string {
	program, termName := env("TERM_PROGRAM"), env("TERM")
	switch {
	case program == "iTerm.app" || program == "WezTerm":
		return "iterm"
	case env("KITTY_WINDOW_ID") != "" || strings.Contains(termName, "kitty") || program == "ghostty" || strings.Contains(termName, "ghostty"):
		return "kitty"
	case env("WT_SESSION") != "":
		return "sixel"
	}
	return ""
}

type viewer struct {
	opts      Options
	session   *host.Session
	out       *os.File
	protocol  string
	screenW   int
	screenH   int
	filter    terminal.MetricFilter
	parser    terminal.Parser
	layout    terminal.Layout
	cols      int
	rows      int
	kitty     terminal.Kitty
	last      *host.Frame
	status    string
	statusErr string
	pressed   uint8 // bit per held button: 1 left, 2 middle, 4 right
	lastX     int   // last pointer position sent to the guest
	lastY     int
	actions   chan action
	errs      chan error
	frames    <-chan host.Frame
}

type action struct {
	name string
	args any
}

// Run shows the desktop until the user presses Ctrl+] or the connection ends.
func Run(ctx context.Context, s *host.Session, opts Options) error {
	in, out := os.Stdin, os.Stdout
	if !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return errors.New("view needs an interactive terminal")
	}
	if os.Getenv("TMUX") != "" {
		return errors.New("run view outside tmux: graphics passthrough is not implemented")
	}
	h, _, err := s.Call(ctx, "status", nil)
	if err != nil {
		return err
	}
	var info protocol.StatusInfo
	if err := h.Decode(&info); err != nil {
		return err
	}
	restoreConsole := enableVT()
	defer restoreConsole()
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return fmt.Errorf("cannot switch the terminal to raw mode: %w", err)
	}
	defer func() { _ = term.Restore(int(in.Fd()), state) }()

	v := &viewer{opts: opts, session: s, out: out, screenW: info.Width, screenH: info.Height,
		actions: make(chan action, 256), errs: make(chan error, 8), protocol: opts.Protocol}
	if v.protocol == "" {
		v.protocol = Detect(os.Getenv)
	}
	input := make(chan []byte, 64)
	go readInput(stdinReader(in), input)

	v.write("\x1b[?1049h\x1b[?25l\x1b[2J" + terminal.Queries)
	defer func() {
		cleanup := "\x1b[0m\x1b[2J\x1b[?1002l\x1b[?1000l\x1b[?1006l\x1b[?25h\x1b[?1049l"
		if v.protocol == "kitty" {
			cleanup = v.kitty.Clear() + cleanup
		}
		v.write(cleanup)
	}()

	// Collect terminal replies (cell size, sixel support) before choosing the layout.
	deadline := time.After(350 * time.Millisecond)
collect:
	for {
		select {
		case chunk := <-input:
			v.filter.Feed(chunk)
			if v.filter.DeviceAttributes && (v.filter.CellWidth > 0 || v.protocol != "sixel" && v.protocol != "") {
				break collect
			}
		case <-deadline:
			break collect
		}
	}
	if v.protocol == "" && v.filter.Sixel {
		v.protocol = "sixel"
	}
	if v.protocol != "kitty" && v.protocol != "iterm" && v.protocol != "sixel" {
		return ErrUnsupported
	}
	if !opts.ReadOnly {
		v.write("\x1b[?1002h\x1b[?1006h")
	}

	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	go v.runActions(actx)
	defer func() {
		// Leaving mid-drag must not leave a button held in the desktop.
		for _, a := range v.releaseAll() {
			v.send(context.Background(), a)
		}
	}()
	if err := v.relayout(ctx); err != nil {
		return err
	}

	resize := time.NewTicker(300 * time.Millisecond)
	defer resize.Stop()
	escapeTimer := time.NewTimer(time.Hour)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.Done():
			return fmt.Errorf("connection to the desktop ended: %w", s.Err())
		case f := <-v.frames:
			if f.Err != nil {
				return f.Err
			}
			v.last = &f
			v.draw()
		case err := <-v.errs:
			v.statusErr = err.Error()
			v.drawStatus()
		case chunk, ok := <-input:
			if !ok {
				return nil
			}
			if v.handle(v.parser.Feed(v.filter.Feed(chunk), false)) {
				return nil
			}
			escapeTimer.Reset(60 * time.Millisecond)
		case <-escapeTimer.C:
			if v.handle(v.parser.Feed(v.filter.Flush(), true)) {
				return nil
			}
		case <-resize.C:
			cols, rows, err := term.GetSize(int(out.Fd()))
			if err == nil && (cols != v.cols || rows != v.rows) {
				v.write("\x1b[2J")
				if err := v.relayout(ctx); err != nil {
					return err
				}
			}
		}
	}
}

func readInput(in io.Reader, out chan<- []byte) {
	buf := make([]byte, 4096)
	for {
		n, err := in.Read(buf)
		if n > 0 {
			out <- append([]byte(nil), buf[:n]...)
		}
		if err != nil {
			close(out)
			return
		}
	}
}

func (v *viewer) write(s string) { _, _ = io.WriteString(v.out, s) }

// relayout fits the desktop into the current terminal and restarts the stream at that size.
func (v *viewer) relayout(ctx context.Context) error {
	cols, rows, err := term.GetSize(int(v.out.Fd()))
	if err != nil {
		return err
	}
	v.cols, v.rows = cols, rows
	cw, ch := v.filter.CellWidth, v.filter.CellHeight
	if cw <= 0 || ch <= 0 {
		pw, ph := pixelSize(v.out)
		if pw > 0 && ph > 0 {
			cw, ch = float64(pw)/float64(cols), float64(ph)/float64(rows)
		} else if v.protocol == "sixel" {
			cw, ch = 10, 20 // the VT340 cell size Windows Terminal maps sixel pixels to
		} else {
			cw, ch = 8, 16
		}
	}
	v.layout = terminal.Fit(v.screenW, v.screenH, cols, rows, cw, ch)
	scale := 1.0
	if v.protocol == "iterm" && v.filter.CellScale > 0 {
		scale = v.filter.CellScale
	}
	width := int(math.Round(v.layout.PixelWidth * scale))
	height := int(math.Round(v.layout.PixelHeight * scale))
	if v.protocol != "sixel" && (width > v.screenW || height > v.screenH) {
		width, height = v.screenW, v.screenH // the terminal scales up; send no more than the desktop has
	}
	format := "rgba-zlib"
	if v.protocol == "iterm" {
		format = "png"
	}
	v.last = nil
	frames, err := v.session.Stream(ctx, protocol.StreamArgs{Width: max(1, width), Height: max(1, height), Format: format, FPS: 30})
	if err != nil {
		return err
	}
	v.frames = frames
	v.drawStatus()
	return nil
}

func (v *viewer) draw() {
	f := v.last
	if f == nil {
		return
	}
	var escape string
	switch v.protocol {
	case "kitty":
		escape = v.kitty.Frame(f.Payload, f.Info.Width, f.Info.Height, v.layout)
	case "iterm":
		escape = terminal.ITerm(f.Payload, v.layout)
	case "sixel":
		img, err := terminal.DecodeRGBA(f.Payload, f.Info.Width, f.Info.Height)
		if err != nil {
			v.statusErr = err.Error()
			v.drawStatus()
			return
		}
		escape = terminal.Sixel(img)
	}
	v.write(fmt.Sprintf("\x1b[%d;%dH", v.layout.Row, v.layout.Column) + escape)
	v.drawStatus()
}

func (v *viewer) drawStatus() {
	text := fmt.Sprintf(" terminal-wnl · %s · %d×%d · %s · Ctrl+] exit", v.opts.Name, v.screenW, v.screenH, v.protocol)
	if v.opts.ReadOnly {
		text += " · read-only"
	}
	if v.statusErr != "" {
		text += " · " + v.statusErr
	}
	runes := []rune(text)
	if len(runes) > v.cols {
		runes = runes[:max(0, v.cols)]
	}
	v.write(fmt.Sprintf("\x1b[%d;1H\x1b[0m\x1b[2K\x1b[7m%s\x1b[0m", v.rows, string(runes)))
}

// runActions sends input to the guest in order, without blocking drawing.
func (v *viewer) runActions(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-v.actions:
			// Coalesce queued pointer motion: only the newest position matters.
			for a.name == "mouse" && isMove(a) && len(v.actions) > 0 {
				next := <-v.actions
				if !(next.name == "mouse" && isMove(next)) {
					v.send(ctx, a)
					a = next
					break
				}
				a = next
			}
			v.send(ctx, a)
		}
	}
}

func isMove(a action) bool {
	p, ok := a.args.(protocol.PointArgs)
	return ok && p.State == "move"
}

func (v *viewer) send(ctx context.Context, a action) {
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, _, err := v.session.Call(callCtx, a.name, a.args); err != nil && ctx.Err() == nil {
		select {
		case v.errs <- err:
		default:
		}
	}
}

func (v *viewer) queue(name string, args any) {
	if p, ok := args.(protocol.PointArgs); ok {
		v.lastX, v.lastY = p.X, p.Y
	}
	select {
	case v.actions <- action{name, args}:
	default: // drop input rather than block the terminal if the guest stalls
	}
}

// handle forwards events and reports whether the user asked to quit.
func (v *viewer) handle(events []terminal.Event) bool {
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			v.queue("type", protocol.TextArgs{Text: text.String()})
			text.Reset()
		}
	}
	for _, e := range events {
		switch e.Kind {
		case terminal.Quit:
			return true
		case terminal.Text:
			if !v.opts.ReadOnly {
				text.WriteString(e.Text)
			}
		case terminal.Key:
			flush()
			if !v.opts.ReadOnly {
				v.queue("key", protocol.KeyArgs{Key: e.Key})
			}
		case terminal.Mouse:
			flush()
			if !v.opts.ReadOnly {
				v.mouse(e)
			}
		}
	}
	flush()
	return false
}

var sgrButtons = map[int]string{0: "left", 1: "middle", 2: "right"}
var wheelDirections = map[int]string{64: "up", 65: "down", 66: "left", 67: "right"}

func (v *viewer) mouse(e terminal.Event) {
	code := e.Button &^ (4 | 8 | 16) // drop shift/alt/ctrl bits
	if code&128 != 0 {
		return // buttons 8-11 (back, forward): not forwarded
	}
	if dir, ok := wheelDirections[code]; ok {
		if x, y, inside := v.layout.Point(e.Column, e.Row); inside {
			v.queue("scroll", protocol.ScrollArgs{X: x, Y: y, Direction: dir, Amount: 1})
		}
		return
	}
	if code&32 != 0 { // motion with a button held
		if v.pressed != 0 {
			x, y := v.layout.Clamp(e.Column, e.Row)
			v.queue("mouse", protocol.PointArgs{X: x, Y: y, State: "move"})
		}
		return
	}
	name, ok := sgrButtons[code&3]
	if !ok {
		return
	}
	bit := uint8(1) << (code & 3)
	if e.Released {
		if v.pressed&bit != 0 {
			x, y := v.layout.Clamp(e.Column, e.Row)
			v.queue("mouse", protocol.PointArgs{X: x, Y: y, State: "up", Button: name})
			v.pressed &^= bit
		}
		return
	}
	x, y, inside := v.layout.Point(e.Column, e.Row)
	if !inside {
		return
	}
	v.pressed |= bit
	v.queue("mouse", protocol.PointArgs{X: x, Y: y, State: "down", Button: name})
}

// releaseAll returns "up" actions for buttons still held, for example when the user leaves the
// viewer in the middle of a drag, and forgets them.
func (v *viewer) releaseAll() []action {
	var out []action
	for code, name := range []string{"left", "middle", "right"} {
		if v.pressed&(1<<code) != 0 {
			out = append(out, action{"mouse", protocol.PointArgs{X: v.lastX, Y: v.lastY, State: "up", Button: name}})
		}
	}
	v.pressed = 0
	return out
}
