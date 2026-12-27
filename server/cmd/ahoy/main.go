// Command ahoy is what a person installs on their machine to use Ahoy from
// their agents.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ahoy-network/ahoy/server/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code := cli.New(os.Stdout, os.Stderr).Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
