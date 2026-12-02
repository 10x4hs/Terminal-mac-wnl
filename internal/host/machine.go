package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
)

const (
	labelName   = "dev.terminal-wnl.name"
	labelWidth  = "dev.terminal-wnl.width"
	labelHeight = "dev.terminal-wnl.height"
	labelShare  = "dev.terminal-wnl.share"
	// GuestBinary is where the image installs the helper.
	GuestBinary = "/usr/local/bin/terminal-wnl"
	guestUser   = "agent"
	guestHome   = "/home/agent"
	display     = ":1"
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,39}$`)

// ValidateName accepts lowercase names usable in container and volume names.
func ValidateName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("invalid desktop name %q: use 1-40 lowercase letters, digits, '.', '_' or '-', starting with a letter or digit", name)
	}
	return nil
}

func ContainerName(name string) string { return "terminal-wnl-" + name }
func VolumeName(name string) string    { return "terminal-wnl-" + name + "-home" }

// Options configure a new desktop container.
type Options struct {
	Image         string
	Width, Height int
	Share         string // host folder mounted read-only at ~/shared
	CPUs          float64
	MemoryGB      float64
}

// RunArgs returns the `docker run` arguments for a new desktop. No ports are published: the host
// reaches the helper only through `docker exec`.
func RunArgs(name string, o Options) []string {
	args := []string{
		"run", "-d",
		"--name", ContainerName(name),
		"--hostname", name,
		"--label", labelName + "=" + name,
		"--label", labelWidth + "=" + strconv.Itoa(o.Width),
		"--label", labelHeight + "=" + strconv.Itoa(o.Height),
		"--init", // reaps orphans of background commands; xfce4-session does not
		"--shm-size", "1g",
		"--add-host", "host.docker.internal:host-gateway",
		"-e", "TWNL_WIDTH=" + strconv.Itoa(o.Width),
		"-e", "TWNL_HEIGHT=" + strconv.Itoa(o.Height),
		"-v", VolumeName(name) + ":" + guestHome,
	}
	if o.Share != "" {
		args = append(args, "--label", labelShare+"="+o.Share,
			"--mount", "type=bind,source="+o.Share+",target="+guestHome+"/shared,readonly")
	}
	if o.CPUs > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(o.CPUs, 'f', -1, 64))
	}
	if o.MemoryGB > 0 {
		args = append(args, "--memory", strconv.FormatFloat(o.MemoryGB, 'f', -1, 64)+"g")
	}
	return append(args, o.Image)
}

func userHome() (string, error) { return os.UserHomeDir() }

// ValidateShare requires an absolute path to an existing directory other than / or the home folder.
func ValidateShare(path string) error {
	if strings.ContainsAny(path, ",\"") {
		return fmt.Errorf("share path %q must not contain a comma or double quote", path)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("share path %q must be absolute", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("share path %q: %w", path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("share path %q is not a directory", path)
	}
	clean := filepath.Clean(resolved)
	if clean == filepath.VolumeName(clean)+string(filepath.Separator) {
		return errors.New("refusing to share the root of a drive")
	}
	if home, err := userHome(); err == nil {
		if h, err := filepath.EvalSymlinks(home); err == nil && filepath.Clean(h) == clean {
			return errors.New("refusing to share your whole home folder; choose a project folder")
		}
	}
	return nil
}

// Docker runs the docker CLI.
type Docker struct{ Bin string }

func (d Docker) bin() string {
	if d.Bin != "" {
		return d.Bin
	}
	if b := os.Getenv("TERMINAL_WNL_DOCKER"); b != "" {
		return b
	}
	return "docker"
}

// Output runs docker and returns stdout. Errors include docker's stderr.
func (d Docker) Output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, d.bin(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return stdout.Bytes(), errors.New(msg)
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("docker was not found. Install Docker Desktop (Windows, macOS) or Docker Engine (Linux), or set TERMINAL_WNL_DOCKER")
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// Stream runs docker with its output passed through to w, for long pulls and builds.
func (d Docker) Stream(ctx context.Context, w io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, d.bin(), args...)
	cmd.Stdout, cmd.Stderr = w, w
	return cmd.Run()
}

// Ping checks that the Docker daemon answers.
func (d Docker) Ping(ctx context.Context) (string, error) {
	out, err := d.Output(ctx, "version", "--format", "{{.Server.Version}} {{.Server.Os}}/{{.Server.Arch}}")
	if err != nil {
		return "", fmt.Errorf("Docker is not running: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// EnsureImage uses a local image or pulls it.
func (d Docker) EnsureImage(ctx context.Context, image string, progress io.Writer) error {
	if _, err := d.Output(ctx, "image", "inspect", "--format", "{{.Id}}", image); err == nil {
		return nil
	}
	fmt.Fprintf(progress, "Pulling %s…\n", image)
	if err := d.Stream(ctx, progress, "pull", image); err != nil {
		return fmt.Errorf("cannot get image %s. Build it from a checkout with `terminal-wnl image build`, or set TERMINAL_WNL_IMAGE", image)
	}
	return nil
}

// State describes a desktop container.
type State struct {
	Name    string `json:"name"`
	Exists  bool   `json:"exists"`
	Running bool   `json:"running"`
	Status  string `json:"status"`
	Image   string `json:"image,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Share   string `json:"share,omitempty"`
}

// Machine is one named desktop.
type Machine struct {
	Docker Docker
	Name   string
}

func (m Machine) container() string { return ContainerName(m.Name) }

func (m Machine) State(ctx context.Context) (State, error) {
	st := State{Name: m.Name, Status: "absent"}
	out, err := m.Docker.Output(ctx, "container", "inspect", "--format", "{{json .}}", m.container())
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such") {
			return st, nil
		}
		return st, err
	}
	var info struct {
		State struct {
			Status  string
			Running bool
		}
		Config struct {
			Image  string
			Labels map[string]string
		}
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return st, err
	}
	st.Exists, st.Running, st.Status, st.Image = true, info.State.Running, info.State.Status, info.Config.Image
	st.Width, _ = strconv.Atoi(info.Config.Labels[labelWidth])
	st.Height, _ = strconv.Atoi(info.Config.Labels[labelHeight])
	st.Share = info.Config.Labels[labelShare]
	return st, nil
}

// Start creates the container if needed, or starts a stopped one. It reports whether it created one.
func (m Machine) Start(ctx context.Context, o Options, progress io.Writer) (bool, error) {
	st, err := m.State(ctx)
	if err != nil {
		return false, err
	}
	if st.Running {
		return false, nil
	}
	if st.Exists {
		_, err := m.Docker.Output(ctx, "start", m.container())
		return false, err
	}
	if err := m.Docker.EnsureImage(ctx, o.Image, progress); err != nil {
		return false, err
	}
	_, err = m.Docker.Output(ctx, RunArgs(m.Name, o)...)
	return err == nil, err
}

func (m Machine) Stop(ctx context.Context) error {
	_, err := m.Docker.Output(ctx, "stop", "--time", "10", m.container())
	return err
}

// Remove deletes the container, and its home volume when volume is set.
func (m Machine) Remove(ctx context.Context, volume bool) error {
	if _, err := m.Docker.Output(ctx, "rm", "-f", m.container()); err != nil && !strings.Contains(strings.ToLower(err.Error()), "no such") {
		return err
	}
	if volume {
		if _, err := m.Docker.Output(ctx, "volume", "rm", VolumeName(m.Name)); err != nil && !strings.Contains(strings.ToLower(err.Error()), "no such") {
			return err
		}
	}
	return nil
}

// List returns every desktop container.
func List(ctx context.Context, d Docker) ([]State, error) {
	out, err := d.Output(ctx, "ps", "-a", "--filter", "label="+labelName, "--format", "{{.Label \""+labelName+"\"}}")
	if err != nil {
		return nil, err
	}
	var states []State
	for _, name := range strings.Fields(string(out)) {
		if ValidateName(name) != nil {
			continue
		}
		st, err := Machine{Docker: d, Name: name}.State(ctx)
		if err != nil {
			return nil, err
		}
		states = append(states, st)
	}
	return states, nil
}

func (m Machine) execArgs(interactive bool, command ...string) []string {
	args := []string{"exec"}
	if interactive {
		args = append(args, "-i")
	}
	args = append(args, "-u", guestUser, "-e", "DISPLAY="+display, "-w", guestHome, m.container())
	return append(args, command...)
}

// Dial starts the guest helper with `docker exec` and connects to it.
func (m Machine) Dial() (*Session, error) {
	cmd := exec.Command(m.Docker.bin(), m.execArgs(true, GuestBinary, "guest", "serve")...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &limitedBuffer{limit: 8192}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("docker was not found")
		}
		return nil, err
	}
	waited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(waited) }()
	closeFn := func() error {
		_ = stdin.Close()
		select {
		case <-waited:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-waited
		}
		return nil
	}
	return NewSession(&exitReader{r: stdout, waited: waited, stderr: stderr}, stdin, closeFn), nil
}

// exitReader replaces the end of the helper's output with docker's error message, such as
// "container is not running", when there is one.
type exitReader struct {
	r      io.Reader
	waited chan struct{}
	stderr *limitedBuffer
}

func (e *exitReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	// cmd.Wait may close the pipe before the last read returns EOF.
	if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
		select {
		case <-e.waited:
		case <-time.After(2 * time.Second):
		}
		if msg := strings.TrimSpace(e.stderr.String()); msg != "" {
			return n, errors.New(msg)
		}
	}
	return n, err
}

// WaitReady dials the helper until it reports the display, or ctx ends.
func (m Machine) WaitReady(ctx context.Context) (*Session, protocol.StatusInfo, error) {
	var lastErr error
	for {
		s, err := m.Dial()
		if err == nil {
			attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
			h, _, callErr := s.Call(attempt, "status", nil)
			cancel()
			if callErr == nil {
				var st protocol.StatusInfo
				if err := h.Decode(&st); err == nil {
					return s, st, nil
				}
			}
			lastErr = callErr
			_ = s.Close()
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			if lastErr == nil {
				lastErr = ctx.Err()
			}
			return nil, protocol.StatusInfo{}, fmt.Errorf("the desktop did not become ready: %w", lastErr)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ExecResult is the outcome of a command run inside the desktop.
type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
}

// Exec runs a shell command as the desktop user with DISPLAY set. Background commands are
// detached and return immediately. A foreground command is limited by ctx's deadline inside
// the container, because killing the docker CLI does not stop a process started by docker exec.
func (m Machine) Exec(ctx context.Context, command string, background bool) (ExecResult, error) {
	script := command
	limit := 0
	if background {
		script = "setsid -f bash -lc " + shellQuote(command) + " >/dev/null 2>&1 </dev/null"
	} else if deadline, ok := ctx.Deadline(); ok {
		limit = max(1, int(math.Ceil(time.Until(deadline).Seconds())))
		script = fmt.Sprintf("timeout -k 5 %d bash -lc %s", limit, shellQuote(command))
		// Give the in-container timeout time to fire and report before the CLI is killed.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), time.Duration(limit+15)*time.Second)
		defer cancel()
	}
	started := time.Now()
	cmd := exec.CommandContext(ctx, m.Docker.bin(), m.execArgs(false, "bash", "-lc", script)...)
	stdout, stderr := &limitedBuffer{limit: 64 << 10}, &limitedBuffer{limit: 16 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	res := ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if ctx.Err() != nil {
		return res, fmt.Errorf("command timed out: %w", ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		// timeout(1) exits 124, or 137 after -k, when the limit is reached.
		if limit > 0 && (res.ExitCode == 124 || res.ExitCode == 137) && time.Since(started) >= time.Duration(limit)*time.Second-500*time.Millisecond {
			return res, fmt.Errorf("command timed out after %ds and was stopped", limit)
		}
		return res, nil
	}
	return res, err
}

// Interactive returns a command that attaches the user's terminal to a process in the desktop.
func (m Machine) Interactive(tty bool, command ...string) *exec.Cmd {
	args := []string{"exec", "-i"}
	if tty {
		args = append(args, "-t")
	}
	args = append(args, "-u", guestUser, "-e", "DISPLAY="+display, "-w", guestHome, m.container())
	cmd := exec.Command(m.Docker.bin(), append(args, command...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// limitedBuffer keeps the first limit bytes and notes truncation.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	if b.buf.Len() >= b.limit && len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.truncated {
		return b.buf.String() + "\n[output truncated]"
	}
	return b.buf.String()
}
