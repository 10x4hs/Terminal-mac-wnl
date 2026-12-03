# syntax=docker/dockerfile:1
# The terminal-wnl desktop: Debian, Xvfb, Xfce, Chromium and the guest helper.
# Works with BuildKit and with the legacy builder that some Linux docker packages still use.

FROM golang:1.27 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/terminal-wnl ./cmd/terminal-wnl

FROM debian:trixie-slim
ENV DEBIAN_FRONTEND=noninteractive LANG=C.UTF-8 LC_ALL=C.UTF-8
RUN apt-get update && apt-get install -y --no-install-recommends \
        xvfb x11-utils x11-xserver-utils xdotool dbus-x11 \
        xfce4-session xfwm4 xfce4-panel xfdesktop4 xfce4-settings xfconf thunar xfce4-terminal \
        adwaita-icon-theme elementary-xfce-icon-theme librsvg2-common \
        chromium fonts-noto-core fonts-noto-cjk fonts-noto-color-emoji \
        ca-certificates curl git less nano procps sudo \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --shell /bin/bash --uid 1000 agent \
    && echo 'agent ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/agent && chmod 0440 /etc/sudoers.d/agent \
    && mkdir -p /tmp/.X11-unix && chmod 1777 /tmp/.X11-unix
COPY image/chromium.conf /etc/chromium.d/terminal-wnl
COPY image/entrypoint.sh /usr/local/bin/terminal-wnl-entrypoint
COPY --from=build /out/terminal-wnl /usr/local/bin/terminal-wnl
RUN chmod 0755 /usr/local/bin/terminal-wnl-entrypoint /usr/local/bin/terminal-wnl
USER agent
WORKDIR /home/agent
# docker exec does not run a login, so set what a login would.
ENV DISPLAY=:1 USER=agent HOME=/home/agent
ENTRYPOINT ["/usr/local/bin/terminal-wnl-entrypoint"]
