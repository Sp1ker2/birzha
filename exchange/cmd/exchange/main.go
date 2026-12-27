package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"birzha/exchange/internal/server"
	"birzha/exchange/internal/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	desk := server.NewDesk()
	failed := make(chan error, 1)
	deskCtx, stopDesk := context.WithCancel(context.Background())
	defer stopDesk()
	go func() {
		failed <- desk.Run(deskCtx, os.Getenv("DATA_DIR"))
		stop()
	}()
	err := web.Serve(ctx, ":8000", server.Handler(desk, os.Getenv("INTERNAL_KEY")))
	stopDesk() // after the last request is answered
	if e := <-failed; e != nil {
		err = e
	}
	if err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}
