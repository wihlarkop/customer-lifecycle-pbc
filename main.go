package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"

	"github.com/wihlarkop/customer-lifecycle-pbc/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, logger)
	stop()
	os.Exit(code)
}
