//go:build !linux

package main

import (
	"context"
	"errors"
)

func runGuest(context.Context) error {
	return errors.New("the guest helper runs only inside the Linux desktop container")
}
