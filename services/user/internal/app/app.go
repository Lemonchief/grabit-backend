package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	pb "github.com/GrabIt-org/grabit-backend/gen/user"
	grpcserver "github.com/GrabIt-org/grabit-backend/services/user/internal/app/grpc"
	minioclient "github.com/GrabIt-org/grabit-backend/services/user/internal/client/minio"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/client/rabbitmq"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/config"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/repository/postgres"
	"github.com/GrabIt-org/grabit-backend/services/user/internal/service"
	transport "github.com/GrabIt-org/grabit-backend/services/user/internal/transport/grpc"
	"github.com/GrabIt-org/grabit-backend/services/user/migrations"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	googlegrpc "google.golang.org/grpc"
)

type App struct {
	GRPCSrv   *grpcserver.Server
	userSvc   *service.UserService
	consumer  *rabbitmq.Consumer
	publisher *rabbitmq.Publisher
	cfg       *config.Config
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

	// ── 5. Repository, Publisher & Service ──────────────────────────────────
	repo := postgres.NewUserRepository(pool)
	publisher := rabbitmq.NewPublisher(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log)
	if err = publisher.Connect(ctx); err != nil {
		log.Warn("rabbitmq publisher connect failed, will retry on first publish", "error", err)
	}
	userSvc := service.NewUserService(log, repo, minioClient, publisher)

	// ── 6. RabbitMQ consumer ─────────────────────────────────────────────────
	consumer := rabbitmq.NewConsumer(
		cfg.RabbitMQ.URL,
		cfg.RabbitMQ.ReconnectWait,
		log,
		userSvc,
	)

	// ── 7. gRPC handler + server ─────────────────────────────────────────────
	handler := transport.NewUserHandler(log, userSvc)

	grpcSrv := grpcserver.NewServer(log, cfg.GRPC.Port,
		googlegrpc.ChainUnaryInterceptor(
			transport.AuthInterceptor(jwks),
		),
	)
	pb.RegisterUserServiceServer(grpcSrv.GRPCServer(), handler)

	return &App{
		GRPCSrv:   grpcSrv,
		userSvc:   userSvc,
		consumer:  consumer,
		publisher: publisher,
		cfg:       cfg,
	}
}

// StartConsumer запускает RabbitMQ consumer в переданной горутине.
func (a *App) StartConsumer(ctx context.Context) {
	go a.consumer.Run(ctx)
}

// StartCleanup запускает фоновую очистку незавершённых регистраций.
func (a *App) StartCleanup(ctx context.Context) {
	go a.userSvc.RunCleanup(ctx, a.cfg.Cleanup.IncompleteDays, a.cfg.Cleanup.Interval)
}

// ─── migrations ───────────────────────────────────────────────────────────────

func runMigrations(dsn string, log *slog.Logger) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("iofs.New: %w", err)
	}

	// golang-migrate pgx/v5 driver ожидает "pgx5://" вместо "postgresql://"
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

	if err = m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("m.Up: %w", err)
	}

	log.Info("migrations applied")
	return nil
}
