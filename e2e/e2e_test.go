//go:build e2e

// End-to-end tests against a real desktop container. Build the image first, then:
//
//	TERMINAL_WNL_IMAGE=terminal-wnl:dev go test -tags e2e -v ./e2e
package e2e

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/10x4hs/Terminal-mac-wnl/internal/host"
	"github.com/10x4hs/Terminal-mac-wnl/internal/mcpserver"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/terminal"
)

func desktop(t *testing.T) (host.Machine, *host.Session) {
	t.Helper()
	image := os.Getenv("TERMINAL_WNL_IMAGE")
	if image == "" {
		t.Skip("set TERMINAL_WNL_IMAGE to run end-to-end tests")
	}
	ctx := context.Background()
	m := host.Machine{Name: fmt.Sprintf("e2e-%d", time.Now().UnixNano()%1_000_000)}
	t.Cleanup(func() { _ = m.Remove(context.Background(), true) })
	if _, err := m.Start(ctx, host.Options{Image: image, Width: 1024, Height: 768}, os.Stderr); err != nil {
		t.Fatal(err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s, info, err := m.WaitReady(waitCtx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if info.Width != 1024 || info.Height != 768 {
		t.Fatalf("screen %d×%d, want 1024×768", info.Width, info.Height)
	}
	return m, s
}

func exec(t *testing.T, m host.Machine, command string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := m.Exec(ctx, command, false)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("%s: %v exit %d %s", command, err, res.ExitCode, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout)
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestDesktop(t *testing.T) {
	m, s := desktop(t)
	ctx := context.Background()

	t.Run("screenshot shows the desktop", func(t *testing.T) {
		// The Xfce panel takes a moment to draw; wait for a non-uniform screen.
		eventually(t, "the desktop to draw", func() bool {
			_, data, err := s.Call(ctx, "screenshot", nil)
			if err != nil {
				return false
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Dx() != 1024 || img.Bounds().Dy() != 768 {
				return false
			}
			first := img.At(0, 0)
			for y := 0; y < 768; y += 16 {
				for x := 0; x < 1024; x += 16 {
					if img.At(x, y) != first {
						return true
					}
				}
			}
			return false
		})
	})

	t.Run("click moves the real pointer", func(t *testing.T) {
		if _, _, err := s.Call(ctx, "click", protocol.PointArgs{X: 600, Y: 400}); err != nil {
			t.Fatal(err)
		}
		if got := exec(t, m, "xdotool getmouselocation --shell | head -2 | tr '\\n' ' '"); got != "X=600 Y=400" {
			t.Fatalf("pointer at %q", got)
		}
	})

	t.Run("type and key reach the focused window", func(t *testing.T) {
		if _, err := m.Exec(ctx, `xfce4-terminal --disable-server --title=e2e-input -x bash -c 'read -r line; printf "%s" "$line" > /tmp/typed'`, true); err != nil {
			t.Fatal(err)
		}
		exec(t, m, "xdotool search --sync --name e2e-input windowactivate --sync >/dev/null 2>&1; sleep 0.5")
		text := "hello 한글 -x ünï"
		if _, _, err := s.Call(ctx, "type", protocol.TextArgs{Text: text}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Call(ctx, "key", protocol.KeyArgs{Key: "return"}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "typed text", func() bool {
			res, _ := m.Exec(ctx, "cat /tmp/typed", false)
			return res.Stdout == text
		})
	})

	t.Run("stream sends scaled frames", func(t *testing.T) {
		frames, err := s.Stream(ctx, protocol.StreamArgs{Width: 512, Height: 384, Format: "rgba-zlib", FPS: 30})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case f := <-frames:
			if f.Err != nil {
				t.Fatal(f.Err)
			}
			if _, err := terminal.DecodeRGBA(f.Payload, f.Info.Width, f.Info.Height); err != nil || f.Info.Width != 512 {
				t.Fatalf("frame %+v: %v", f.Info, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no frame")
		}
		if _, _, err := s.Call(ctx, "stream-stop", nil); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("mcp tools drive the container", func(t *testing.T) {
		remote := &host.Remote{Machine: m}
		defer remote.Close()
		server := mcpserver.New(remote, m.Name, "e2e")
		st, ct := mcp.NewInMemoryTransports()
		if _, err := server.Connect(ctx, st, nil); err != nil {
			t.Fatal(err)
		}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "screenshot"})
		if err != nil || res.IsError || len(res.Content) == 0 {
			t.Fatalf("screenshot: %v %+v", err, res)
		}
		if _, ok := res.Content[0].(*mcp.ImageContent); !ok {
			t.Fatalf("first content is %T", res.Content[0])
		}
		res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "run", Arguments: map[string]any{"command": "echo $DISPLAY $USER"}})
		if err != nil || res.IsError {
			t.Fatalf("run: %v %+v", err, res)
		}
		if text := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(text, ":1 agent") {
			t.Fatalf("run output %q", text)
		}
	})

	t.Run("a timed-out command is stopped and reported", func(t *testing.T) {
		short, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, err := m.Exec(short, "sleep 777", false)
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("error = %v", err)
		}
		eventually(t, "sleep 777 to be gone", func() bool {
			// Count exact matches; pgrep -f would also match the shell running the check.
			res, _ := m.Exec(ctx, "ps -eo args= | grep -cx 'sleep 777' || true", false)
			return strings.TrimSpace(res.Stdout) == "0"
		})
	})

	t.Run("background commands leave no zombies", func(t *testing.T) {
		for range 3 {
			if _, err := m.Exec(ctx, "sleep 0.2", true); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Second)
		if got := exec(t, m, "ps -eo stat= | grep -c '^Z' || true"); got != "0" {
			t.Fatalf("%s zombie processes", got)
		}
	})

	t.Run("helper reconnects after the container restarts", func(t *testing.T) {
		remote := &host.Remote{Machine: m}
		defer remote.Close()
		if _, _, err := remote.Call(ctx, "status", nil); err != nil {
			t.Fatal(err)
		}
		if err := m.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		if _, _, err := remote.Call(ctx, "status", nil); err == nil || !strings.Contains(err.Error(), "not running") {
			t.Fatalf("stopped desktop error = %v", err)
		}
		if _, err := m.Start(ctx, host.Options{}, os.Stderr); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the helper after restart", func() bool {
			_, _, err := remote.Call(ctx, "status", nil)
			return err == nil
		})
	})
}
