// Command terminal-wnl runs a separate Linux desktop for computer-use agents and shows it in the
// terminal. The same binary is the guest helper inside the desktop container.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/term"

	terminalwnl "github.com/10x4hs/Terminal-mac-wnl"
	"github.com/10x4hs/Terminal-mac-wnl/internal/host"
	"github.com/10x4hs/Terminal-mac-wnl/internal/mcpserver"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/viewer"
)

// version is set at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

const usage = `terminal-wnl — a separate Linux desktop for computer-use agents, in your terminal

Usage:
  terminal-wnl                         start (or reconnect to) the default desktop and view it
  terminal-wnl up [NAME] [flags]       create or start a desktop, wait for it, then view it
      --width N --height N             screen size for a new desktop (default 1280×800)
      --share PATH                     mount a host folder read-only at ~/shared (new desktops)
      --cpus N --memory GB             container limits (new desktops)
      --image IMAGE                    desktop image (default: ` + "%s" + `)
      --no-view                        print status as JSON instead of opening the viewer
  terminal-wnl view [NAME] [--protocol kitty|iterm|sixel] [--read-only]
  terminal-wnl action NAME screenshot [--output FILE]
  terminal-wnl action NAME click X Y [--right|--middle] [--double|--triple]
  terminal-wnl action NAME move X Y | drag X Y TOX TOY | scroll X Y up|down|left|right [AMOUNT]
  terminal-wnl action NAME type TEXT | key KEY | status
  terminal-wnl exec NAME -- COMMAND... run a command inside the desktop
  terminal-wnl shell [NAME]            open bash inside the desktop
  terminal-wnl mcp [NAME]              MCP server over stdio for agents
  terminal-wnl mcp --config [NAME]     print an MCP client configuration
  terminal-wnl ls | status [NAME] | stop [NAME] | rm NAME [--volume]
  terminal-wnl image build [--context DIR] [--tag IMAGE]
  terminal-wnl skills get | skills install [--dir DIR]
  terminal-wnl doctor | version

Ctrl+] leaves the viewer; the desktop keeps running.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		var exit exitCode
		if errors.As(err, &exit) {
			os.Exit(int(exit))
		}
		fmt.Fprintln(os.Stderr, "terminal-wnl:", err)
		os.Exit(1)
	}
}

type exitCode int

func (e exitCode) Error() string { return "exit status " + strconv.Itoa(int(e)) }

func defaultImage() string {
	if image := os.Getenv("TERMINAL_WNL_IMAGE"); image != "" {
		return image
	}
	if version == "dev" {
		return "terminal-wnl:dev"
	}
	return "ghcr.io/10x4hs/terminal-mac-wnl:" + strings.TrimPrefix(version, "v")
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		if term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
			return cmdUp(ctx, nil)
		}
		fmt.Printf(usage, defaultImage())
		return nil
	}
	command, rest := args[0], args[1:]
	switch command {
	case "up":
		return cmdUp(ctx, rest)
	case "view":
		return cmdView(ctx, rest)
	case "action":
		return cmdAction(ctx, rest)
	case "exec":
		return cmdExec(rest)
	case "shell":
		return cmdShell(rest)
	case "mcp":
		return cmdMCP(ctx, rest)
	case "ls":
		return cmdList(ctx)
	case "status":
		return cmdStatus(ctx, rest)
	case "stop":
		return cmdStop(ctx, rest)
	case "rm":
		return cmdRemove(ctx, rest)
	case "image":
		return cmdImage(ctx, rest)
	case "skills":
		return cmdSkills(rest)
	case "doctor":
		return cmdDoctor(ctx)
	case "version", "--version", "-v":
		fmt.Println("terminal-wnl", version, runtime.GOOS+"/"+runtime.GOARCH)
		return nil
	case "guest":
		if len(rest) == 1 && rest[0] == "serve" {
			return runGuest(ctx)
		}
		return errors.New("usage: terminal-wnl guest serve (inside the container)")
	case "help", "-h", "--help":
		fmt.Printf(usage, defaultImage())
		return nil
	}
	return fmt.Errorf("unknown command %q; run terminal-wnl help", command)
}

// parse parses flags anywhere among the arguments and returns the positional ones.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		if args[0] == "--" {
			return append(positional, args[1:]...), nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func machineName(positional []string) (string, error) {
	name := "default"
	if len(positional) > 0 {
		name = positional[0]
	}
	if len(positional) > 1 {
		return "", fmt.Errorf("unexpected argument %q", positional[1])
	}
	return name, host.ValidateName(name)
}

func machine(name string) host.Machine { return host.Machine{Docker: host.Docker{}, Name: name} }

func printJSON(v any) {
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(data))
}

func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func cmdUp(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	width := fs.Int("width", 1280, "")
	height := fs.Int("height", 800, "")
	share := fs.String("share", "", "")
	cpus := fs.Float64("cpus", 0, "")
	memory := fs.Float64("memory", 0, "")
	image := fs.String("image", defaultImage(), "")
	noView := fs.Bool("no-view", false, "")
	proto := fs.String("protocol", "", "")
	positional, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := machineName(positional)
	if err != nil {
		return err
	}
	if *width < 640 || *height < 480 || *width > 7680 || *height > 4320 {
		return errors.New("screen size must be between 640×480 and 7680×4320")
	}
	if *share != "" {
		abs, err := filepath.Abs(*share)
		if err != nil {
			return err
		}
		if err := host.ValidateShare(abs); err != nil {
			return err
		}
		*share = abs
	}
	m := machine(name)
	if _, err := m.Docker.Ping(ctx); err != nil {
		return err
	}
	st, err := m.State(ctx)
	if err != nil {
		return err
	}
	if st.Exists && (*share != "" || *width != 1280 || *height != 800 || *cpus != 0 || *memory != 0) {
		fmt.Fprintf(os.Stderr, "Note: %q already exists; size, share and limits apply only to new desktops (terminal-wnl rm %s to recreate).\n", name, name)
	}
	created, err := m.Start(ctx, host.Options{Image: *image, Width: *width, Height: *height, Share: *share, CPUs: *cpus, MemoryGB: *memory}, os.Stderr)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(os.Stderr, "Created desktop %q.\n", name)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	session, info, err := m.WaitReady(waitCtx)
	if err != nil {
		return err
	}
	defer session.Close()
	if *noView || !interactive() {
		st, _ := m.State(ctx)
		printJSON(map[string]any{"ok": true, "desktop": st, "helper": info, "mcp": "terminal-wnl mcp " + name})
		return nil
	}
	return view(ctx, session, name, *proto, false)
}

func view(ctx context.Context, s *host.Session, name, proto string, readOnly bool) error {
	err := viewer.Run(ctx, s, viewer.Options{Name: name, Protocol: proto, ReadOnly: readOnly})
	if errors.Is(err, viewer.ErrUnsupported) {
		fmt.Fprintf(os.Stderr, "The desktop %q is running, but %v.\nAgents can still use it: terminal-wnl mcp %s, or terminal-wnl action %s screenshot.\n", name, err, name, name)
		return nil
	}
	return err
}

func cmdView(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	proto := fs.String("protocol", "", "")
	readOnly := fs.Bool("read-only", false, "")
	positional, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := machineName(positional)
	if err != nil {
		return err
	}
	switch *proto {
	case "", "kitty", "iterm", "sixel":
	default:
		return fmt.Errorf("unknown protocol %q (kitty, iterm, sixel)", *proto)
	}
	s, err := connect(ctx, name)
	if err != nil {
		return err
	}
	defer s.Close()
	return view(ctx, s, name, *proto, *readOnly)
}

// connect dials a running desktop's helper.
func connect(ctx context.Context, name string) (*host.Session, error) {
	m := machine(name)
	st, err := m.State(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Running {
		return nil, fmt.Errorf("the desktop %q is not running; start it with: terminal-wnl up %s", name, name)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s, _, err := m.WaitReady(waitCtx)
	return s, err
}

func atoi(s, what string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer, got %q", what, s)
	}
	return n, nil
}

func ints(args []string, names ...string) ([]int, error) {
	if len(args) < len(names) {
		return nil, fmt.Errorf("expected %s", strings.Join(names, " "))
	}
	out := make([]int, len(names))
	for i, name := range names {
		n, err := atoi(args[i], name)
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func cmdAction(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: terminal-wnl action NAME screenshot|click|move|drag|scroll|type|key|status ...")
	}
	name, verb, rest := args[0], args[1], args[2:]
	if err := host.ValidateName(name); err != nil {
		return err
	}
	result, err := action(ctx, name, verb, rest)
	if err != nil {
		printJSON(map[string]any{"ok": false, "error": err.Error()})
		return exitCode(1)
	}
	out := map[string]any{"ok": true}
	for k, v := range result {
		out[k] = v
	}
	printJSON(out)
	return nil
}

func action(ctx context.Context, name, verb string, rest []string) (map[string]any, error) {
	var call func(*host.Session) (map[string]any, error)
	simple := func(action string, args any) func(*host.Session) (map[string]any, error) {
		return func(s *host.Session) (map[string]any, error) {
			_, _, err := s.Call(ctx, action, args)
			return nil, err
		}
	}
	switch verb {
	case "screenshot":
		output := ""
		for i := 0; i < len(rest); i++ {
			if (rest[i] == "--output" || rest[i] == "-o") && i+1 < len(rest) {
				output = rest[i+1]
				i++
			} else {
				return nil, fmt.Errorf("unexpected argument %q", rest[i])
			}
		}
		call = func(s *host.Session) (map[string]any, error) {
			h, data, err := s.Call(ctx, "screenshot", protocol.ScreenshotArgs{Format: "png"})
			if err != nil {
				return nil, err
			}
			var info protocol.ScreenInfo
			_ = h.Decode(&info)
			path := output
			if path == "" {
				path = filepath.Join(os.TempDir(), fmt.Sprintf("terminal-wnl-%s-%d.png", name, time.Now().UnixMilli()))
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				return nil, err
			}
			abs, _ := filepath.Abs(path)
			return map[string]any{"path": abs, "width": info.Width, "height": info.Height}, nil
		}
	case "click":
		n, err := ints(rest, "X", "Y")
		if err != nil {
			return nil, err
		}
		args := protocol.PointArgs{X: n[0], Y: n[1], Clicks: 1}
		for _, flag := range rest[2:] {
			switch flag {
			case "--right":
				args.Button = "right"
			case "--middle":
				args.Button = "middle"
			case "--double":
				args.Clicks = 2
			case "--triple":
				args.Clicks = 3
			default:
				return nil, fmt.Errorf("unexpected argument %q", flag)
			}
		}
		call = simple("click", args)
	case "move":
		n, err := ints(rest, "X", "Y")
		if err != nil {
			return nil, err
		}
		call = simple("move", protocol.PointArgs{X: n[0], Y: n[1]})
	case "drag":
		n, err := ints(rest, "X", "Y", "TOX", "TOY")
		if err != nil {
			return nil, err
		}
		call = simple("drag", protocol.DragArgs{X: n[0], Y: n[1], ToX: n[2], ToY: n[3]})
	case "scroll":
		n, err := ints(rest, "X", "Y")
		if err != nil {
			return nil, err
		}
		if len(rest) < 3 {
			return nil, errors.New("expected X Y up|down|left|right [AMOUNT]")
		}
		args := protocol.ScrollArgs{X: n[0], Y: n[1], Direction: rest[2]}
		if len(rest) > 3 {
			if args.Amount, err = atoi(rest[3], "AMOUNT"); err != nil {
				return nil, err
			}
		}
		call = simple("scroll", args)
	case "type":
		text := strings.Join(rest, " ")
		if len(rest) > 0 && rest[0] == "--" {
			text = strings.Join(rest[1:], " ")
		}
		call = simple("type", protocol.TextArgs{Text: text})
	case "key":
		if len(rest) != 1 {
			return nil, errors.New("expected one KEY, such as ctrl+l or return")
		}
		call = simple("key", protocol.KeyArgs{Key: rest[0]})
	case "status":
		call = func(s *host.Session) (map[string]any, error) {
			h, _, err := s.Call(ctx, "status", nil)
			if err != nil {
				return nil, err
			}
			var info protocol.StatusInfo
			_ = h.Decode(&info)
			return map[string]any{"helper": info}, nil
		}
	default:
		return nil, fmt.Errorf("unknown action %q", verb)
	}
	s, err := connect(ctx, name)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return call(s)
}

func cmdExec(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: terminal-wnl exec NAME -- COMMAND...")
	}
	name, command := args[0], args[1:]
	if command[0] == "--" {
		command = command[1:]
	}
	if len(command) == 0 {
		return errors.New("no command given")
	}
	if err := host.ValidateName(name); err != nil {
		return err
	}
	return attach(machine(name).Interactive(interactive(), command...))
}

func cmdShell(args []string) error {
	name, err := machineName(args)
	if err != nil {
		return err
	}
	return attach(machine(name).Interactive(interactive(), "bash", "-l"))
}

func attach(cmd *exec.Cmd) error {
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitCode(exitErr.ExitCode())
	}
	return err
}

func cmdMCP(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	config := fs.Bool("config", false, "")
	positional, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := machineName(positional)
	if err != nil {
		return err
	}
	if *config {
		exe, err := os.Executable()
		if err != nil {
			exe = "terminal-wnl"
		}
		serverArgs := []string{"mcp"}
		if name != "default" {
			serverArgs = append(serverArgs, name)
		}
		printJSON(map[string]any{"mcpServers": map[string]any{"terminal-wnl": map[string]any{"command": exe, "args": serverArgs}}})
		return nil
	}
	remote := &host.Remote{Machine: machine(name)}
	defer remote.Close()
	return mcpserver.New(remote, name, version).Run(ctx, &mcp.StdioTransport{})
}

func cmdList(ctx context.Context) error {
	states, err := host.List(ctx, host.Docker{})
	if err != nil {
		return err
	}
	if states == nil {
		states = []host.State{}
	}
	printJSON(states)
	return nil
}

func cmdStatus(ctx context.Context, args []string) error {
	name, err := machineName(args)
	if err != nil {
		return err
	}
	m := machine(name)
	st, err := m.State(ctx)
	if err != nil {
		return err
	}
	report := map[string]any{"desktop": st}
	if st.Running {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if s, err := m.Dial(); err == nil {
			defer s.Close()
			h, _, err := s.Call(callCtx, "status", nil)
			if err == nil {
				var info protocol.StatusInfo
				_ = h.Decode(&info)
				report["helper"] = info
			} else {
				report["helperError"] = err.Error()
			}
		}
	}
	printJSON(report)
	return nil
}

func cmdStop(ctx context.Context, args []string) error {
	name, err := machineName(args)
	if err != nil {
		return err
	}
	return machine(name).Stop(ctx)
}

func cmdRemove(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rm", flag.ContinueOnError)
	volume := fs.Bool("volume", false, "")
	positional, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return errors.New("usage: terminal-wnl rm NAME [--volume]")
	}
	name, err := machineName(positional)
	if err != nil {
		return err
	}
	return machine(name).Remove(ctx, *volume)
}

func cmdImage(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] != "build" {
		return errors.New("usage: terminal-wnl image build [--context DIR] [--tag IMAGE]")
	}
	fs := flag.NewFlagSet("image build", flag.ContinueOnError)
	dir := fs.String("context", ".", "")
	tag := fs.String("tag", defaultImage(), "")
	if _, err := parse(fs, args[1:]); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(*dir, "Dockerfile")); err != nil {
		return fmt.Errorf("no Dockerfile in %s; run this from a terminal-wnl checkout or pass --context", *dir)
	}
	d := host.Docker{}
	if _, err := d.Ping(ctx); err != nil {
		return err
	}
	return d.Stream(ctx, os.Stderr, "build", "-t", *tag, "--build-arg", "VERSION="+version, *dir)
}

func skillPath(dir string) (string, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".claude", "skills")
	}
	return filepath.Join(dir, "terminal-wnl", "SKILL.md"), nil
}

func cmdSkills(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: terminal-wnl skills get | skills install [--dir DIR]")
	}
	switch args[0] {
	case "get":
		fmt.Print(terminalwnl.Skill)
		return nil
	case "install":
		fs := flag.NewFlagSet("skills install", flag.ContinueOnError)
		dir := fs.String("dir", "", "")
		if _, err := parse(fs, args[1:]); err != nil {
			return err
		}
		path, err := skillPath(*dir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(terminalwnl.Skill), 0o644); err != nil {
			return err
		}
		fmt.Println("Installed", path)
		return nil
	}
	return fmt.Errorf("unknown skills command %q", args[0])
}

func cmdDoctor(ctx context.Context) error {
	fmt.Printf("terminal-wnl %s on %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
	d := host.Docker{}
	server, err := d.Ping(ctx)
	if err != nil {
		fmt.Println("✗ docker:", err)
	} else {
		fmt.Println("✓ docker server", server)
		image := defaultImage()
		if _, err := d.Output(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
			fmt.Println("✓ image", image)
		} else {
			fmt.Println("· image", image, "is not local yet; `up` pulls it")
		}
		if states, err := host.List(ctx, d); err == nil {
			for _, st := range states {
				fmt.Printf("· desktop %s: %s\n", st.Name, st.Status)
			}
		}
	}
	if p := viewer.Detect(os.Getenv); p != "" {
		fmt.Println("✓ terminal graphics:", p)
	} else {
		fmt.Println("· terminal graphics: not detected from the environment; `view` asks the terminal for sixel support")
	}
	return nil
}
