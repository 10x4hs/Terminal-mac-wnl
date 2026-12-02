//go:build linux

package main

import (
	"context"
	"os"

	"github.com/10x4hs/Terminal-mac-wnl/internal/guest"
)

func runGuest(ctx context.Context) error {
	display := os.Getenv("DISPLAY")
	if display == "" {
		display = ":1"
	}
	x, err := guest.OpenX11(display)
	if err != nil {
		return err
	}
	defer x.Close()
	return guest.Serve(ctx, os.Stdin, os.Stdout, x, version)
}
