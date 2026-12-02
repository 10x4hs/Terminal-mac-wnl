package mcpserver

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/10x4hs/Terminal-mac-wnl/internal/guest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/guest/guesttest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/host"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// backend runs the real guest helper in-process over pipes.
type backend struct {
	s        *host.Session
	commands []string
}

func (b *backend) Call(ctx context.Context, action string, args any) (protocol.Header, []byte, error) {
	return b.s.Call(ctx, action, args)
}

func (b *backend) Exec(_ context.Context, command string, background bool) (host.ExecResult, error) {
	b.commands = append(b.commands, command)
	if background {
		return host.ExecResult{}, nil
	}
	return host.ExecResult{Stdout: "hello\n", ExitCode: 3}, nil
}

func (b *backend) State(context.Context) (host.State, error) {
	return host.State{Name: "default", Exists: true, Running: true, Status: "running"}, nil
}

func connect(t *testing.T) (*mcp.ClientSession, *guesttest.Fake, *backend) {
	t.Helper()
	fake := guesttest.New(120, 80)
	toGuestR, toGuestW := io.Pipe()
	fromGuestR, fromGuestW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = guest.Serve(ctx, toGuestR, fromGuestW, fake, "test"); fromGuestW.Close() }()
	b := &backend{s: host.NewSession(fromGuestR, toGuestW, toGuestW.Close)}

	server := New(b, "default", "test")
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close(); _ = b.s.Close(); cancel() })
	return cs, fake, b
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func images(t *testing.T, res *mcp.CallToolResult) int {
	t.Helper()
	n := 0
	for _, c := range res.Content {
		if ic, ok := c.(*mcp.ImageContent); ok {
			if ic.MIMEType != "image/jpeg" {
				t.Fatalf("mime type %q", ic.MIMEType)
			}
			img, err := jpeg.Decode(bytes.NewReader(ic.Data))
			if err != nil || img.Bounds().Dx() != 120 {
				t.Fatalf("image = %v %v", img, err)
			}
			n++
		}
	}
	return n
}

func TestTools(t *testing.T) {
	cs, _, _ := connect(t)
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	for _, want := range []string{"screenshot", "click", "move", "drag", "scroll", "type", "key", "run", "status"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing tool %s in %v", want, names)
		}
	}
}

func TestScreenshotAndActions(t *testing.T) {
	cs, fake, _ := connect(t)
	res := call(t, cs, "screenshot", nil)
	if res.IsError || images(t, res) != 1 || !strings.Contains(text(res), "120×80") {
		t.Fatalf("screenshot = %+v %q", res, text(res))
	}

	res = call(t, cs, "click", map[string]any{"x": 5, "y": 6, "button": "right"})
	if res.IsError {
		t.Fatalf("click failed: %s", text(res))
	}
	if got := fake.Take(); !slices.Equal(got, []string{"move 5 6", "down 3", "up 3"}) {
		t.Fatalf("events = %q", got)
	}

	res = call(t, cs, "key", map[string]any{"key": "ctrl+l", "screenshot": true})
	if res.IsError || images(t, res) != 1 {
		t.Fatalf("key with screenshot = %+v", res)
	}
	call(t, cs, "type", map[string]any{"text": "https://example.com"})
	call(t, cs, "scroll", map[string]any{"x": 1, "y": 1, "direction": "up"})
	call(t, cs, "drag", map[string]any{"x": 1, "y": 1, "toX": 10, "toY": 10})
	call(t, cs, "move", map[string]any{"x": 2, "y": 2})
	got := fake.Take()
	for _, want := range []string{"key ctrl+l", "type https://example.com", "down 4", "move 10 10", "move 2 2"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

func TestErrorsAreToolErrors(t *testing.T) {
	cs, _, _ := connect(t)
	res := call(t, cs, "click", map[string]any{"x": 500, "y": 6})
	if !res.IsError || !strings.Contains(text(res), "outside the 120×80 screen") {
		t.Fatalf("out of bounds = %+v %q", res, text(res))
	}
	res = call(t, cs, "key", map[string]any{"key": "ctrl+nope"})
	if !res.IsError {
		t.Fatal("bad key accepted")
	}
	res = call(t, cs, "click", map[string]any{"y": 6})
	if !res.IsError {
		t.Fatal("missing x accepted")
	}
}

func TestRunAndStatus(t *testing.T) {
	cs, _, b := connect(t)
	res := call(t, cs, "run", map[string]any{"command": "echo hello"})
	if res.IsError || !strings.Contains(text(res), "hello") || !strings.Contains(text(res), "exit code 3") {
		t.Fatalf("run = %q", text(res))
	}
	res = call(t, cs, "run", map[string]any{"command": "chromium http://host.docker.internal:3000", "background": true})
	if res.IsError || !strings.Contains(text(res), "background") {
		t.Fatalf("background run = %q", text(res))
	}
	if !slices.Equal(b.commands, []string{"echo hello", "chromium http://host.docker.internal:3000"}) {
		t.Fatalf("commands = %q", b.commands)
	}
	res = call(t, cs, "status", nil)
	if res.IsError || !strings.Contains(text(res), `"running": true`) || !strings.Contains(text(res), `"width": 120`) {
		t.Fatalf("status = %q", text(res))
	}
}
