// Package guesttest provides an in-memory desktop for tests.
package guesttest

import (
	"fmt"
	"image"
	"image/color"
	"sync"
)

// Fake records input and returns a solid-colour screen.
type Fake struct {
	mu     sync.Mutex
	w, h   int
	fill   color.RGBA
	events []string
}

func New(width, height int) *Fake {
	return &Fake{w: width, h: height, fill: color.RGBA{10, 20, 30, 255}}
}

func (f *Fake) SetFill(c color.RGBA) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fill = c
}

// Take returns and clears the recorded events.
func (f *Fake) Take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	events := f.events
	f.events = nil
	return events
}

func (f *Fake) record(format string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fmt.Sprintf(format, args...))
	return nil
}

func (f *Fake) Size() (int, int, error) { return f.w, f.h, nil }

func (f *Fake) Capture() (*image.RGBA, error) {
	f.mu.Lock()
	fill := f.fill
	f.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, f.w, f.h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = fill.R, fill.G, fill.B, 255
	}
	return img, nil
}

func (f *Fake) Move(x, y int) error { return f.record("move %d %d", x, y) }

func (f *Fake) Button(button int, down bool) error {
	if down {
		return f.record("down %d", button)
	}
	return f.record("up %d", button)
}

func (f *Fake) Key(spec string) error  { return f.record("key %s", spec) }
func (f *Fake) Type(text string) error { return f.record("type %s", text) }
