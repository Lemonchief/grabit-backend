package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/GrabIt-org/grabit-backend/gen/chat"
	grpcserver "github.com/GrabIt-org/grabit-backend/services/chat/internal/app/grpc"
	chatrabbitmq "github.com/GrabIt-org/grabit-backend/services/chat/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/chat/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/chat/internal/transport/grpc"
	"github.com/GrabIt-org/grabit-backend/services/chat/migrations"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	googlegrpc "google.golang.org/grpc"
)

type App struct {
	GRPCSrv   *grpcserver.Server
	cancel    context.CancelFunc
	log       *slog.Logger
	publisher *chatrabbitmq.Publisher
}

func New(ctx context.Context, log *slog.Logger, cfg *config.Config) *App {
	// ── 1. Postgres ──────────────────────────────────────────────────────────
	poolCfg, err := pgxpool.ParseConfig(cfg.Postgres.DSN)
	if err != nil {
		log.Error("failed to parse postgres DSN", "error", err)
		panic(err)
	}
	poolCfg.MaxConns = cfg.Postgres.MaxConns

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		log.Error("failed to connect to postgres", "error", err)
		panic(err)
	}
	if err = pool.Ping(ctx); err != nil {
		log.Error("postgres ping failed", "error", err)
		panic(err)
	}

	// ── 2. Migrations ────────────────────────────────────────────────────────
	if err = runMigrations(cfg.Postgres.DSN, log); err != nil {
		log.Error("migrations failed", "error", err)
		panic(err)
	}

	// ── 3. JWKS (Keycloak) ───────────────────────────────────────────────────
	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.Keycloak.JWKSUrl})
	if err != nil {
		log.Error("failed to init JWKS client", "error", err)
		panic(err)
	}

	// ── 4. Repository & Service ──────────────────────────────────────────────
	repo := postgres.New(pool, cfg.Postgres.DSN)
	publisher := chatrabbitmq.NewPublisher(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log)
	if err = publisher.Connect(ctx); err != nil {
		log.Error("failed to connect rabbitmq publisher", "error", err)
		panic(err)
	}
	svc := service.New(log, repo, publisher)

	// ── 5. gRPC handler + server ─────────────────────────────────────────────
	handler := transport.NewHandler(log, svc)
	grpcSrv := grpcserver.NewServer(log, cfg.GRPC.Port,
		googlegrpc.ChainUnaryInterceptor(
			transport.AuthInterceptor(jwks),
		),
		googlegrpc.ChainStreamInterceptor(
			transport.AuthStreamInterceptor(jwks),
		),
	)
	pb.RegisterChatServiceServer(grpcSrv.GRPCServer(), handler)

	// ── 6. RabbitMQ consumer ─────────────────────────────────────────────────
	consumerCtx, cancel := context.WithCancel(ctx)
	consumer := chatrabbitmq.NewConsumer(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log, svc)
	go consumer.Run(consumerCtx)

	return &App{GRPCSrv: grpcSrv, cancel: cancel, log: log, publisher: publisher}
}

func (a *App) Shutdown() {
	a.cancel()
	a.publisher.Close()
}

func runMigrations(dsn string, log *slog.Logger) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("iofs.New: %w", err)
	}

	migrDSN := "pgx5://" + strings.TrimPrefix(strings.TrimPrefix(dsn, "postgresql://"), "postgres://")

	m, err := migrate.NewWithSourceInstance("iofs", src, migrDSN)
	if err != nil {
		return fmt.Errorf("migrate.New: %w", err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if srcErr != nil {
			log.Warn("migrate source close error", "error", srcErr)
		}
		if dbErr != nil {
			log.Warn("migrate db close error", "error", dbErr)
		}
	}()

	if err = m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("m.Up: %w", err)
	}

	log.Info("migrations applied")
	return nil
}
