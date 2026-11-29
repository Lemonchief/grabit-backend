package httpserver

import (
	"github.com/GrabIt-org/grabit-backend/services/bff/internal/config"

	"context"
	"log/slog"
	"net/http"
)

type Server struct {
	httpServer *http.Server
	log        *slog.Logger
}

func NewServer(log *slog.Logger, cfg config.HTTPConfig, handler http.Handler) *Server {
	return &Server{
		httpServer: &http.Server{
			Addr:         cfg.Host + ":" + cfg.Port,
			Handler:      handler,
			ReadTimeout:  cfg.ReadTimeout,
			WriteTimeout: cfg.WriteTimeout,
			IdleTimeout:  cfg.IdleTimeout,
		},
		log: log,
	}
}

func (s *Server) MustRun() {
	s.log.Info("HTTP server starting", "addr", s.httpServer.Addr)

	if err := s.Run(); err != nil {
		panic(err)
	}
}

func (s *Server) Run() error {
	return s.httpServer.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("HTTP server stopping")
	return s.httpServer.Shutdown(ctx)
}
