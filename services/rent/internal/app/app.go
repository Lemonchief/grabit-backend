package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	pb "github.com/GrabIt-org/grabit-backend/gen/rent"
	grpcserver "github.com/GrabIt-org/grabit-backend/services/rent/internal/app/grpc"
	minioclient "github.com/GrabIt-org/grabit-backend/services/rent/internal/client/minio"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/rent/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/rent/internal/transport/grpc"
	"github.com/GrabIt-org/grabit-backend/services/rent/migrations"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	googlegrpc "google.golang.org/grpc"
)

type App struct {
	GRPCSrv   *grpcserver.Server
	publisher *rabbitmq.Publisher
}

func New(ctx context.Context, log *slog.Logger, cfg *config.Config) *App {
	// ── 1. Postgres ──────────────────────────────────────────────────────────
	pool, err := pgxpool.New(ctx, cfg.Postgres.DSN)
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

	// ── 3. MinIO ─────────────────────────────────────────────────────────────
	minioClient, err := minioclient.New(
		cfg.Minio.Endpoint,
		cfg.Minio.AccessKey,
		cfg.Minio.SecretKey,
		cfg.Minio.Bucket,
		cfg.Minio.PublicEndpoint,
		cfg.Minio.UseSSL,
	)
	if err != nil {
		log.Error("failed to init minio", "error", err)
		panic(err)
	}
	if err = minioClient.EnsureBucket(ctx); err != nil {
		log.Error("failed to ensure minio bucket", "error", err)
		panic(err)
	}

	// ── 4. JWKS (Keycloak) ───────────────────────────────────────────────────
	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{cfg.Keycloak.JWKSUrl})
	if err != nil {
		log.Error("failed to init JWKS client", "error", err)
		panic(err)
	}

	// ── 5. RabbitMQ publisher ────────────────────────────────────────────────
	pub := rabbitmq.NewPublisher(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log)
	if err = pub.Connect(ctx); err != nil {
		// Non-fatal: publisher retries on each Publish call
		log.Warn("rabbitmq publisher initial connect failed, will retry on publish", "error", err)
	}

	// ── 6. Repository & Service ──────────────────────────────────────────────
	repo := postgres.New(pool)
	rentSvc := service.New(log, repo, minioClient, pub, cfg.Media)

	// ── 7. Auto-transition worker ─────────────────────────────────────────────
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rentSvc.RunAutoTransitions(ctx)
			}
		}
	}()

	// ── 8. gRPC handler + server ─────────────────────────────────────────────
	handler := transport.NewHandler(log, rentSvc)

	grpcSrv := grpcserver.NewServer(log, cfg.GRPC.Port,
		googlegrpc.ChainUnaryInterceptor(
			transport.AuthInterceptor(jwks),
		),
	)
	pb.RegisterRentServiceServer(grpcSrv.GRPCServer(), handler)

	return &App{GRPCSrv: grpcSrv, publisher: pub}
}

func (a *App) Shutdown() {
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
