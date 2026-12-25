// Command balance plays levels with the bot over many seeds and reports score
// distributions; -check is the acceptance gate CI runs (spec 0004). The logic lives in
// internal/balance.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/vschetko/ship-it/server/internal/balance"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := balance.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
