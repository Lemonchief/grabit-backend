package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/GrabIt-org/grabit-backend/services/rent/internal/app"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/logger"
)

func main() {
	cfg := config.MustLoad()

	log, logCloser := logger.New(cfg.ServiceName)
	defer logCloser.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	application := app.New(ctx, log, cfg)
	application.StartConsumer(ctx)

	errCh := make(chan error, 1)
	go func() {
		if err := application.GRPCSrv.Run(); err != nil {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-errCh:
		log.Error("server failed to start", "error", err)
	case <-stop:
		log.Info("shutdown signal received")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.GRPC.ShutdownTimeout)
	defer shutdownCancel()

	application.GRPCSrv.Stop(shutdownCtx)
	application.Shutdown()
	log.Info("gracefully stopped")
}
