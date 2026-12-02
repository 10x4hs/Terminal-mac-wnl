# Terminal-mac-wnl

A separate Linux desktop for computer-use agents on **Windows, Linux and macOS**, viewed and controlled from a terminal.

`terminal-wnl` is the cross-platform sibling of [terminal-mac](https://github.com/govijr/terminal-mac). terminal-mac runs a virtual Mac with Apple Virtualization, which only works on Apple silicon. This project keeps the same workflow (`up`, `view`, `action`, `mcp`) and runs the desktop as a Debian/Xfce/Chromium container in Docker instead, so it works wherever Docker does.

- **Agents get their own screen.** MCP tools (`screenshot`, `click`, `move`, `drag`, `scroll`, `type`, `key`, `run`, `status`) drive the container, never your own desktop, pointer or clipboard.
- **Watch it in your terminal.** The viewer streams the desktop with kitty graphics, iTerm2 inline images or sixel (Windows Terminal 1.22+), and forwards your keyboard and mouse.
- **One binary, no listener.** The host reaches the helper inside the container through `docker exec`. No port is published.

## Requirements

- Docker: Docker Desktop on Windows (WSL 2 backend) or macOS, Docker Engine on Linux. colima works too.
- About 2 GB for the desktop image.
- For the viewer: kitty, Ghostty, WezTerm, iTerm2, Windows Terminal 1.22+, or another sixel terminal. Agents do not need the viewer.

## Install

Download the binary for your platform from [Releases](https://github.com/10x4hs/Terminal-mac-wnl/releases) and put it on your `PATH`, or build it:

```sh
go install github.com/10x4hs/Terminal-mac-wnl/cmd/terminal-wnl@latest
```

Release builds pull the matching image from `ghcr.io/10x4hs/terminal-mac-wnl`. A development build uses a local image; build it from a checkout:

```sh
terminal-wnl image build          # tags terminal-wnl:dev
```

## Run

```sh
terminal-wnl                       # create/start the default desktop and view it
terminal-wnl up work --width 1440 --height 900 --share ./my-app
terminal-wnl up --no-view          # start and print status as JSON
terminal-wnl view                  # reconnect; Ctrl+] leaves, the desktop keeps running
terminal-wnl ls
terminal-wnl stop                  # stop; `terminal-wnl rm NAME --volume` deletes it and its home
```

`--share PATH` mounts one host folder read-only at `~/shared` in the desktop. Inside the desktop, `http://host.docker.internal:PORT` reaches a dev server on the host on every platform.

## Use with agents

**Claude Code:**

```sh
claude mcp add terminal-wnl -- terminal-wnl mcp
terminal-wnl skills install        # → ~/.claude/skills/terminal-wnl/SKILL.md
```

**Other MCP clients** (Cursor, VS Code, Codex, Windsurf…): paste the output of `terminal-wnl mcp --config` into the client's MCP settings. Use `terminal-wnl mcp NAME` for a desktop other than `default`.

**Without MCP**, every action is a CLI command that prints JSON:

```sh
terminal-wnl action default screenshot --output shot.png
terminal-wnl action default click 640 400 --double
terminal-wnl action default type 'Hello from the agent'
terminal-wnl action default key ctrl+l
terminal-wnl action default scroll 640 400 down 5
terminal-wnl exec default -- chromium http://host.docker.internal:3000
```

Coordinates are pixels in the screenshot, top-left origin. Shortcuts use `ctrl` as on Linux; `cmd` and `win` map to `super`.

## Isolation

The container is the boundary. No host home folder, Docker socket, clipboard, camera or microphone is attached; the optional share is read-only. The desktop user `agent` has passwordless `sudo` inside the container so agents can install packages. Networking is on, and Chromium runs with `--no-sandbox` because the container does not grant what its own sandbox needs. Treat this as a convenience sandbox, not a hardened environment for hostile code.

## Development

```sh
go test -race ./...                                      # unit and in-process integration tests
terminal-wnl image build                                 # or: docker build -t terminal-wnl:dev .
TERMINAL_WNL_IMAGE=terminal-wnl:dev go test -tags e2e ./e2e   # real container: capture, input, Unicode typing, stream, MCP, restart
```

[docs/DESIGN.md](docs/DESIGN.md) describes the protocol and the pieces.

---

## 한국어 요약

Windows·Linux·macOS 어디서든 에이전트 전용 Linux 데스크톱을 Docker로 띄우고, 터미널에서 보면서 조작하는 도구예요. terminal-mac의 가상 Mac은 Apple silicon에서만 돌아가서, 같은 사용법을 유지한 채 데스크톱만 Docker 속 Linux(Xfce, Chromium)로 바꿨어요.

1. Docker Desktop(Windows/macOS) 또는 Docker Engine(Linux)을 설치해요.
2. `terminal-wnl`을 실행하면 데스크톱이 만들어지고 터미널에 화면이 떠요. Ctrl+]로 나와도 데스크톱은 계속 돌아가요.
3. Claude Code에는 `claude mcp add terminal-wnl -- terminal-wnl mcp`로 연결해요.

데스크톱 안 브라우저에서는 `http://host.docker.internal:포트`로 내 PC의 개발 서버를 열 수 있어요.

## License

MIT. The terminal input parser and image layout are adapted from terminal-mac (MIT).
