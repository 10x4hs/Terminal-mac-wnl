---
name: terminal-wnl
description: Use a separate Linux desktop (Xfce, Chromium) in Docker for computer use - see the screen, click, type, press keys, scroll and drag - without touching the user's own desktop. Use when a task needs a GUI or a real browser, to check a web app visually, or when the user mentions terminal-wnl.
---

# terminal-wnl

terminal-wnl runs a Linux desktop in a Docker container. Its MCP tools and CLI drive that desktop only, never the user's own screen. It works the same on Windows, Linux and macOS hosts.

## Before you start

- The MCP tools are `screenshot`, `click`, `move`, `drag`, `scroll`, `type`, `key`, `run` and `status`.
- Call `status` first. If the container is not running, ask the user to run `terminal-wnl up` (or run it yourself with `--no-view` when you have a shell).
- Without MCP, use the CLI: `terminal-wnl action NAME screenshot`, `click X Y`, `type TEXT`, `key KEY`, `scroll X Y down 3`, `drag X Y TOX TOY`. Each prints JSON.

## The loop: observe → act → verify

1. `screenshot`. Coordinates are pixels in that image, origin at the top-left.
2. Act on what you see: click the centre of a control, then type or press keys.
3. Verify with another screenshot, or pass `screenshot: true` to the action to get one back after it.

Never guess coordinates from memory: the layout changes when windows move. Take a screenshot after anything that opens, closes or scrolls a view.

## Keys

- Shortcuts use `ctrl`, as on Linux: `ctrl+l` (address bar), `ctrl+t`, `ctrl+c`, `ctrl+v`, `ctrl+shift+t`. `cmd` and `win` map to `super`.
- Named keys: `return`, `tab`, `escape`, `backspace`, `delete`, `up`, `down`, `left`, `right`, `home`, `end`, `pageup`, `pagedown`, `f1`–`f24`, `space`.
- `type` sends literal text, including Unicode. Use `key` for `return` after typing a URL.

## Running things inside the desktop

`run` executes bash inside the container as the user `agent` with `DISPLAY` set:

- Open a browser: `run` with `command: "chromium https://example.com"` and `background: true`.
- Reach a dev server on the host: `http://host.docker.internal:PORT`.
- Install tools: `sudo apt-get install -y PACKAGE` (passwordless sudo inside the container only).
- A read-only host folder may be mounted at `~/shared` when the user started the desktop with `--share`.

`run` cannot reach the host's files or processes; it only affects the container.

## When something blocks you

- A login, payment or credential prompt: stop and ask the user. Do not enter secrets you were not given.
- An action fails with "outside the W×H screen": take a fresh screenshot and use its coordinates.
- `status` reports the helper not ready: the container is still starting; wait a few seconds and retry.
