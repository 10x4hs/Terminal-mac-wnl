# Design

`terminal-wnl` gives computer-use agents their own Linux desktop on Windows, Linux and macOS hosts.
It is the cross-platform sibling of [terminal-mac](https://github.com/govijr/terminal-mac), which runs
a virtual Mac on Apple silicon. A macOS guest cannot legally or technically run on Windows or Linux
hardware, so this project keeps terminal-mac's workflow and swaps the guest for a Linux desktop in a
Docker container.

## Pieces

```
host (Windows / Linux / macOS)                      container (Debian, Xvfb :1, Xfce)
┌───────────────────────────────┐   docker exec -i   ┌──────────────────────────────┐
│ terminal-wnl                  │ ─────────────────▶ │ terminal-wnl guest serve     │
│  up / stop / ls / status      │   framed JSON +    │  X11 capture (GetImage)      │
│  view   (kitty, iTerm2, sixel)│   binary payloads  │  pointer (XTEST)             │
│  action (JSON CLI)            │ ◀───────────────── │  keys, text (xdotool)        │
│  mcp    (stdio MCP server)    │                    │  frame stream (changed only) │
└───────────────────────────────┘                    └──────────────────────────────┘
```

* One Go binary. The host runs it as a CLI; the image runs the same program as the guest helper.
* Transport is the stdin/stdout of `docker exec`. No port is published and nothing listens on the
  network, mirroring terminal-mac's mailbox design.
* Wire format: `uint32 header length | JSON header | uint32 payload length | payload`, big endian.
  Headers carry `id`, `kind` (`request`, `reply`, `frame`), `action`, `args`, `ok`, `error` and
  `result`. Payloads carry PNG/JPEG screenshots and stream frames, without base64 overhead.
* The viewer asks for a stream sized to the terminal's pixels. The helper captures at up to the
  requested frame rate and sends a frame only when the screen changed: zlib-compressed RGBA for
  kitty (passed straight to the terminal with `o=z`), PNG for iTerm2, and RGBA for sixel, which
  the host quantizes and encodes.

## Container

* `debian:trixie-slim`, Xvfb at `TWNL_WIDTH`×`TWNL_HEIGHT` (default 1280×800, a size computer-use
  models handle well), Xfce, Chromium, xfce4-terminal, xdotool, Noto CJK and emoji fonts.
* Runs as the unprivileged user `agent` with passwordless `sudo` inside the container, so agents can
  install packages. `/home/agent` is a named volume and survives container re-creation.
* `host.docker.internal` resolves to the host on every platform (`--add-host host-gateway`), so the
  desktop's browser can open a dev server running on the host.
* Optional read-only bind mount of one host folder at `/home/agent/shared`.

## Isolation

The container is the boundary: no host home, Docker socket, clipboard, camera or microphone is
attached. Container networking is on by default. This is a convenience sandbox, not a hardened
environment for hostile code. Chromium runs with `--no-sandbox` because its own sandbox needs
privileges the container does not grant.

## Terminal support

| Terminal | Protocol |
|---|---|
| kitty, Ghostty, WezTerm (kitty) | kitty graphics, zlib RGBA |
| iTerm2, WezTerm | iTerm2 inline images (PNG) |
| Windows Terminal 1.22+, foot, xterm -ti vt340, mlterm | sixel |

Terminals without graphics still get the agent CLI and MCP server; agents never need the viewer.
