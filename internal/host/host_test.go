package host

import (
	"context"
	"errors"
	"image/color"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/10x4hs/Terminal-mac-wnl/internal/guest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/guest/guesttest"
	"github.com/10x4hs/Terminal-mac-wnl/internal/protocol"
	"github.com/10x4hs/Terminal-mac-wnl/internal/terminal"
)

// Pipe connects a Session to an in-process guest helper.
func Pipe(t *testing.T, d guest.Desktop) *Session {
	t.Helper()
	toGuestR, toGuestW := io.Pipe()
	fromGuestR, fromGuestW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = guest.Serve(ctx, toGuestR, fromGuestW, d, "test"); fromGuestW.Close() }()
	s := NewSession(fromGuestR, toGuestW, func() error { cancel(); return toGuestW.Close() })
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSessionCalls(t *testing.T) {
	fake := guesttest.New(80, 50)
	s := Pipe(t, fake)
	ctx := context.Background()
	if _, _, err := s.Call(ctx, "click", protocol.PointArgs{X: 4, Y: 5}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Take(); !slices.Equal(got, []string{"move 4 5", "down 1", "up 1"}) {
		t.Fatalf("events = %q", got)
	}
	_, _, err := s.Call(ctx, "click", protocol.PointArgs{X: 400, Y: 5})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("out-of-bounds error = %v", err)
	}
	var status protocol.StatusInfo
	h, _, err := s.Call(ctx, "status", nil)
	if err != nil || h.Decode(&status) != nil || status.Width != 80 {
		t.Fatalf("status = %+v %v", status, err)
	}
}

func TestConcurrentCallsAndStream(t *testing.T) {
	fake := guesttest.New(80, 50)
	s := Pipe(t, fake)
	ctx := context.Background()
	frames, err := s.Stream(ctx, protocol.StreamArgs{Width: 40, Height: 25, Format: "rgba-zlib", FPS: 60})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := s.Call(ctx, "move", protocol.PointArgs{X: i, Y: i}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(fake.Take()); n != 20 {
		t.Fatalf("%d moves recorded", n)
	}
	select {
	case f := <-frames:
		img, err := terminal.DecodeRGBA(f.Payload, f.Info.Width, f.Info.Height)
		if err != nil || img.RGBAAt(1, 1) != (color.RGBA{10, 20, 30, 255}) {
			t.Fatalf("frame = %v %v", f.Info, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no frame")
	}
}

func TestCallAfterGuestExit(t *testing.T) {
	r, w := io.Pipe()
	s := NewSession(r, io.Discard, func() error { return nil })
	_ = w.CloseWithError(errors.New("container stopped"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := s.Call(ctx, "status", nil); err == nil {
		t.Fatal("call on a closed session succeeded")
	}
}

func TestRunArgs(t *testing.T) {
	args := RunArgs("work", Options{Image: "img:1", Width: 1440, Height: 900, Share: "/src/app", CPUs: 2, MemoryGB: 4})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run -d", "--name terminal-wnl-work", "--hostname work", "--label dev.terminal-wnl.name=work",
		"--shm-size 1g", "--add-host host.docker.internal:host-gateway",
		"-e TWNL_WIDTH=1440", "-e TWNL_HEIGHT=900",
		"-v terminal-wnl-work-home:/home/agent",
		"--mount type=bind,source=/src/app,target=/home/agent/shared,readonly",
		"--cpus 2", "--memory 4g", "--init",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if args[len(args)-1] != "img:1" {
		t.Errorf("image is not last: %v", args)
	}
	plain := strings.Join(RunArgs("default", Options{Image: "i", Width: 1280, Height: 800}), " ")
	if strings.Contains(plain, "--mount") || strings.Contains(plain, "--cpus") || strings.Contains(plain, "--memory") {
		t.Errorf("unexpected optional flags: %s", plain)
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"default", "work-2", "a.b_c"} {
		if err := ValidateName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", "Work", "a/b", "a b", strings.Repeat("a", 41)} {
		if err := ValidateName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidateShare(t *testing.T) {
	dir := t.TempDir()
	if err := ValidateShare(dir); err != nil {
		t.Fatalf("temp dir rejected: %v", err)
	}
	if err := ValidateShare("relative/path"); err == nil {
		t.Fatal("relative path accepted")
	}
	if err := ValidateShare(dir + "/missing"); err == nil {
		t.Fatal("missing path accepted")
	}
	for _, name := range []string{"a,source=x", `b"c`} {
		// Rejected before touching the file system, so the folder need not exist (Windows cannot create the second).
		if err := ValidateShare(filepath.Join(dir, name)); err == nil || !strings.Contains(err.Error(), "comma or double quote") {
			t.Fatalf("%q: error = %v", name, err)
		}
	}
	if home, err := userHome(); err == nil {
		if err := ValidateShare(home); err == nil {
			t.Fatal("home folder accepted")
		}
	}
}
