//go:build windows

package viewer

import (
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
	inCP, _ := windows.GetConsoleCP()
	outCP, _ := windows.GetConsoleOutputCP()
	_ = windows.SetConsoleCP(65001)
	_ = windows.SetConsoleOutputCP(65001)
	return func() {
		restoreMode()
		if inCP != 0 {
			_ = windows.SetConsoleCP(inCP)
		}
		if outCP != 0 {
			_ = windows.SetConsoleOutputCP(outCP)
		}
	}
}
