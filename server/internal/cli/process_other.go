//go:build !linux

package cli

import "context"

// Bots run in Linux containers; elsewhere this program is only tried out.

func guard() error { return nil }

func reap(context.Context) {}
