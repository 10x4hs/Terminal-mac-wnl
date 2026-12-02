#!/bin/sh
# Starts the virtual display and the Xfce session. The guest helper is started separately by the
# host with `docker exec ... terminal-wnl guest serve`.
set -eu

width="${TWNL_WIDTH:-1280}"
height="${TWNL_HEIGHT:-800}"
export DISPLAY=:1

# A stopped container keeps /tmp; remove the old server's lock so Xvfb can start again.
rm -f /tmp/.X1-lock /tmp/.X11-unix/X1

Xvfb :1 -screen 0 "${width}x${height}x24" -dpi 96 -nolisten tcp &
i=0
until xdpyinfo >/dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -gt 100 ]; then
        echo "Xvfb did not start" >&2
        exit 1
    fi
    sleep 0.1
done
xset s off -dpms s noblank 2>/dev/null || true

# Use the default panel layout without Xfce's first-run question.
conf="$HOME/.config/xfce4/xfconf/xfce-perchannel-xml"
mkdir -p "$conf"
if [ ! -f "$conf/xfce4-panel.xml" ] && [ -f /etc/xdg/xfce4/panel/default.xml ]; then
    cp /etc/xdg/xfce4/panel/default.xml "$conf/xfce4-panel.xml"
fi

exec dbus-launch --exit-with-session xfce4-session
