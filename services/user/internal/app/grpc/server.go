package grpc

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"google.golang.org/grpc"
)

type Server struct {
	srv  *grpc.Server
	log  *slog.Logger
	port string
}

func NewServer(log *slog.Logger, port string, opts ...grpc.ServerOption) *Server {
	return &Server{
		srv:  grpc.NewServer(opts...),
		log:  log,
		port: port,
	}
}

// GRPCServer возвращает grpc.Server для регистрации хендлеров.
func (s *Server) GRPCServer() *grpc.Server {
	return s.srv
}

func (s *Server) Run() error {
	lis, err := net.Listen("tcp", ":"+s.port)
	if err != nil {
		return fmt.Errorf("net.Listen on port %s: %w", s.port, err)
	}
	s.log.Info("gRPC server listening", "port", s.port)
	return s.srv.Serve(lis)
}

func (s *Server) Stop(_ context.Context) {
	s.srv.GracefulStop()
	s.log.Info("gRPC server stopped")
}
