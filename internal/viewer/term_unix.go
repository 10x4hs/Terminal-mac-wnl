//go:build !windows

package viewer

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// pixelSize returns the terminal's size in pixels, or zeros when it does not report one.
func pixelSize(f *os.File) (int, int) {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0
	}
	return int(ws.Xpixel), int(ws.Ypixel)
}

func enableVT() func() { return func() {} }

func stdinReader(f *os.File) io.Reader { return f }
