// Package mcpserver exposes the desktop to agents as Model Context Protocol tools.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/10x4hs/Terminal-mac-wnl/internal/host"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

// Backend is what the tools drive: the guest helper, commands in the container and its state.
type Backend interface {
	Call(ctx context.Context, action string, args any) (protocol.Header, []byte, error)
	Exec(ctx context.Context, command string, background bool) (host.ExecResult, error)
	State(ctx context.Context) (host.State, error)
}

const instructions = `Controls a separate Linux desktop (Xfce, Chromium) in a Docker container, not the user's own desktop. ` +
	`Call screenshot first; every x/y is a pixel in that screenshot (top-left origin). ` +
	`Take another screenshot after actions to check the result. Shortcuts use ctrl (ctrl+l, ctrl+c), not cmd. ` +
	`Use run to start apps or shell commands inside the desktop, for example "chromium http://host.docker.internal:3000" with background: true ` +
	`to open a dev server running on the host.`

type empty struct{}

type pointInput struct {
	X          int    `json:"x" jsonschema:"x in screenshot pixels"`
	Y          int    `json:"y" jsonschema:"y in screenshot pixels"`
	Button     string `json:"button,omitempty" jsonschema:"left (default), right or middle"`
	Clicks     int    `json:"clicks,omitempty" jsonschema:"1 (default), 2 for a double click, 3 for a triple click"`
	Screenshot bool   `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type moveInput struct {
	X          int  `json:"x" jsonschema:"x in screenshot pixels"`
	Y          int  `json:"y" jsonschema:"y in screenshot pixels"`
	Screenshot bool `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type dragInput struct {
	X          int  `json:"x" jsonschema:"start x"`
	Y          int  `json:"y" jsonschema:"start y"`
	ToX        int  `json:"toX" jsonschema:"end x"`
	ToY        int  `json:"toY" jsonschema:"end y"`
	Screenshot bool `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type scrollInput struct {
	X          int    `json:"x" jsonschema:"x of the point to scroll at"`
	Y          int    `json:"y" jsonschema:"y of the point to scroll at"`
	Direction  string `json:"direction" jsonschema:"up, down, left or right"`
	Amount     int    `json:"amount,omitempty" jsonschema:"wheel notches, 1-50, default 3"`
	Screenshot bool   `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type typeInput struct {
	Text       string `json:"text" jsonschema:"literal text to type into the focused field; use key for return, tab and shortcuts"`
	Screenshot bool   `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type keyInput struct {
	Key        string `json:"key" jsonschema:"a key or chord: return, tab, escape, backspace, up, f5, ctrl+l, ctrl+shift+t, alt+f4, super. Modifiers: ctrl, alt, shift, super"`
	Screenshot bool   `json:"screenshot,omitempty" jsonschema:"also return a screenshot taken shortly after the action"`
}

type runInput struct {
	Command        string `json:"command" jsonschema:"bash command run as the desktop user with DISPLAY set"`
	Background     bool   `json:"background,omitempty" jsonschema:"start the command detached and return immediately, for GUI apps and servers"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty" jsonschema:"foreground timeout, 1-600 seconds, default 60"`
}

type tools struct {
	b Backend
}

// New builds the MCP server for one desktop.
func New(b Backend, name, version string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "terminal-wnl", Title: "terminal-wnl (" + name + ")", Version: version},
		&mcp.ServerOptions{Instructions: instructions})
	t := tools{b: b}
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(server, &mcp.Tool{Name: "screenshot", Description: "Capture the desktop. Coordinates for other tools are pixels in this image.", Annotations: readOnly}, t.screenshot)
	mcp.AddTool(server, &mcp.Tool{Name: "click", Description: "Click at a point. clicks: 2 double-clicks, 3 triple-clicks."}, t.click)
	mcp.AddTool(server, &mcp.Tool{Name: "move", Description: "Move the pointer, for example to reveal a hover menu or tooltip."}, t.move)
	mcp.AddTool(server, &mcp.Tool{Name: "drag", Description: "Press the left button at (x, y), drag to (toX, toY) and release. Selects text, moves windows and items."}, t.drag)
	mcp.AddTool(server, &mcp.Tool{Name: "scroll", Description: "Scroll the mouse wheel at a point."}, t.scroll)
	mcp.AddTool(server, &mcp.Tool{Name: "type", Description: "Type literal text into the focused field. Use key for return, tab and shortcuts."}, t.typeText)
	mcp.AddTool(server, &mcp.Tool{Name: "key", Description: "Press a key or chord such as return, ctrl+l or alt+f4."}, t.key)
	mcp.AddTool(server, &mcp.Tool{Name: "run", Description: "Run a shell command inside the desktop container (not on the host). Use background for GUI apps."}, t.run)
	mcp.AddTool(server, &mcp.Tool{Name: "status", Description: "Report whether the desktop container is running and its screen size.", Annotations: readOnly}, t.status)
	return server
}

func (t tools) capture(ctx context.Context) (*mcp.ImageContent, protocol.ScreenInfo, error) {
	h, data, err := t.b.Call(ctx, "screenshot", protocol.ScreenshotArgs{Format: "jpeg", Quality: 85})
	if err != nil {
		return nil, protocol.ScreenInfo{}, err
	}
	var info protocol.ScreenInfo
	_ = h.Decode(&info)
	return &mcp.ImageContent{Data: data, MIMEType: "image/jpeg"}, info, nil
}

func (t tools) screenshot(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	img, info, err := t.capture(ctx)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{
		img, &mcp.TextContent{Text: fmt.Sprintf("Screen %d×%d pixels.", info.Width, info.Height)},
	}}, nil, nil
}

// act runs an action and optionally appends a screenshot taken after the UI settles.
func (t tools) act(ctx context.Context, action string, args any, screenshot bool, done string) (*mcp.CallToolResult, any, error) {
	if _, _, err := t.b.Call(ctx, action, args); err != nil {
		return nil, nil, err
	}
	content := []mcp.Content{&mcp.TextContent{Text: done}}
	if screenshot {
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
		img, _, err := t.capture(ctx)
		if err != nil {
			return nil, nil, err
		}
		content = append(content, img)
	}
	return &mcp.CallToolResult{Content: content}, nil, nil
}

func (t tools) click(ctx context.Context, _ *mcp.CallToolRequest, in pointInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "click", protocol.PointArgs{X: in.X, Y: in.Y, Button: in.Button, Clicks: in.Clicks}, in.Screenshot,
		fmt.Sprintf("Clicked at (%d, %d).", in.X, in.Y))
}

func (t tools) move(ctx context.Context, _ *mcp.CallToolRequest, in moveInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "move", protocol.PointArgs{X: in.X, Y: in.Y}, in.Screenshot, fmt.Sprintf("Moved to (%d, %d).", in.X, in.Y))
}

func (t tools) drag(ctx context.Context, _ *mcp.CallToolRequest, in dragInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "drag", protocol.DragArgs{X: in.X, Y: in.Y, ToX: in.ToX, ToY: in.ToY}, in.Screenshot,
		fmt.Sprintf("Dragged from (%d, %d) to (%d, %d).", in.X, in.Y, in.ToX, in.ToY))
}

func (t tools) scroll(ctx context.Context, _ *mcp.CallToolRequest, in scrollInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "scroll", protocol.ScrollArgs{X: in.X, Y: in.Y, Direction: in.Direction, Amount: in.Amount}, in.Screenshot,
		fmt.Sprintf("Scrolled %s at (%d, %d).", in.Direction, in.X, in.Y))
}

func (t tools) typeText(ctx context.Context, _ *mcp.CallToolRequest, in typeInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "type", protocol.TextArgs{Text: in.Text}, in.Screenshot, fmt.Sprintf("Typed %d characters.", len([]rune(in.Text))))
}

func (t tools) key(ctx context.Context, _ *mcp.CallToolRequest, in keyInput) (*mcp.CallToolResult, any, error) {
	return t.act(ctx, "key", protocol.KeyArgs{Key: in.Key}, in.Screenshot, "Pressed "+in.Key+".")
}

func (t tools) run(ctx context.Context, _ *mcp.CallToolRequest, in runInput) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(in.Command) == "" {
		return nil, nil, fmt.Errorf("command is empty")
	}
	timeout := 60 * time.Second
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(min(in.TimeoutSeconds, 600)) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := t.b.Exec(ctx, in.Command, in.Background)
	if err != nil {
		return nil, nil, err
	}
	if in.Background {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Started in the background."}}}, nil, nil
	}
	var out strings.Builder
	fmt.Fprintf(&out, "exit code %d", res.ExitCode)
	if res.Stdout != "" {
		out.WriteString("\nstdout:\n" + res.Stdout)
	}
	if res.Stderr != "" {
		out.WriteString("\nstderr:\n" + res.Stderr)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out.String()}}}, nil, nil
}

func (t tools) status(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, any, error) {
	st, err := t.b.State(ctx)
	if err != nil {
		return nil, nil, err
	}
	report := map[string]any{"container": st}
	if st.Running {
		h, _, err := t.b.Call(ctx, "status", nil)
		if err != nil {
			report["helper"] = map[string]any{"ready": false, "error": err.Error()}
		} else {
			var info protocol.StatusInfo
			_ = h.Decode(&info)
			report["helper"] = map[string]any{"ready": true, "version": info.Version, "width": info.Width, "height": info.Height}
		}
	} else {
		report["hint"] = "Start the desktop with: terminal-wnl up " + st.Name
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}
