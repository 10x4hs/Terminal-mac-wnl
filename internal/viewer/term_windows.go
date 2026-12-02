//go:build windows

package viewer

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// The Windows console does not report its size in pixels.
func pixelSize(*os.File) (int, int) { return 0, 0 }

// enableVT turns on escape-sequence output and UTF-8 code pages, and returns a function that
// restores the previous settings. term.MakeRaw separately enables VT input.
func enableVT() func() {
	out := windows.Handle(os.Stdout.Fd())
	var mode uint32
	restoreMode := func() {}
	if windows.GetConsoleMode(out, &mode) == nil {
		_ = windows.SetConsoleMode(out, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
		restoreMode = func() { _ = windows.SetConsoleMode(out, mode) }
	}
	// Under conhost, Quick Edit turns clicks into text selection; switch it off and ask for mouse input.
	in := windows.Handle(os.Stdin.Fd())
	var inMode uint32
	restoreIn := func() {}
	if windows.GetConsoleMode(in, &inMode) == nil {
		_ = windows.SetConsoleMode(in, (inMode|windows.ENABLE_EXTENDED_FLAGS|windows.ENABLE_MOUSE_INPUT)&^windows.ENABLE_QUICK_EDIT_MODE)
		restoreIn = func() { _ = windows.SetConsoleMode(in, inMode) }
	}
	inCP, _ := windows.GetConsoleCP()
	outCP, _ := windows.GetConsoleOutputCP()
	_ = windows.SetConsoleCP(65001)
	_ = windows.SetConsoleOutputCP(65001)
	return func() {
		restoreMode()
		restoreIn()
		if inCP != 0 {
			_ = windows.SetConsoleCP(inCP)
		}
		if outCP != 0 {
			_ = windows.SetConsoleOutputCP(outCP)
		}
	}
}

// stdinReader reads the console with ReadFile. os.File.Read treats Ctrl+Z (0x1A) in console
// input as end of file and drops it, which would swallow Undo.
func stdinReader(f *os.File) io.Reader { return consoleReader{windows.Handle(f.Fd())} }

type consoleReader struct{ h windows.Handle }

func (c consoleReader) Read(p []byte) (int, error) {
	var n uint32
	if err := windows.ReadFile(c.h, p, &n, nil); err != nil {
		return int(n), err
	}
	return int(n), nil
}
