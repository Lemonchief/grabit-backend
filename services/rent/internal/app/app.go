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
	userclient "github.com/GrabIt-org/grabit-backend/services/rent/internal/client/user"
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
	GRPCSrv    *grpcserver.Server
	publisher  *rabbitmq.Publisher
	consumer   *rabbitmq.Consumer
	userClient *userclient.Client
}

// userProfileAdapter adapts userclient.Client to service.UserClient.
type userProfileAdapter struct{ client *userclient.Client }

func (a *userProfileAdapter) GetUserProfileByID(ctx context.Context, userID string) (service.UserProfile, error) {
	resp, err := a.client.GetUserProfileByID(ctx, userID)
	if err != nil {
		return service.UserProfile{}, err
	}
	return service.UserProfile{IsPremium: resp.IsPremium}, nil
}

func (a *userProfileAdapter) GetUserPhone(ctx context.Context, userID string) (string, error) {
	return a.client.GetUserPhone(ctx, userID)
}

// subscriptionHandlerAdapter adapts RentService to rabbitmq.SubscriptionHandler.
type subscriptionHandlerAdapter struct{ svc *service.RentService }

func (a *subscriptionHandlerAdapter) HandleSubscriptionChanged(ctx context.Context, event rabbitmq.SubscriptionChangedEvent) error {
	return a.svc.HandleSubscriptionChanged(ctx, event)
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
		log.Warn("rabbitmq publisher initial connect failed, will retry on publish", "error", err)
	}

	// ── 6. User Service gRPC client ──────────────────────────────────────────
	userClient, err := userclient.New(cfg.UserService.Addr)
	if err != nil {
		log.Error("failed to connect to user service", "error", err)
		panic(err)
	}

	// ── 7. Repository & Service ──────────────────────────────────────────────
	repo := postgres.New(pool)
	rentSvc := service.New(log, repo, minioClient, pub, &userProfileAdapter{client: userClient}, cfg.Media)

	// ── 8. RabbitMQ consumer (subscription.changed) ──────────────────────────
	consumer := rabbitmq.NewConsumer(cfg.RabbitMQ.URL, cfg.RabbitMQ.ReconnectWait, log, &subscriptionHandlerAdapter{svc: rentSvc})

	// ── 9. Auto-transition worker ─────────────────────────────────────────────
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

	// ── 10. gRPC handler + server ─────────────────────────────────────────────
	handler := transport.NewHandler(log, rentSvc)

	grpcSrv := grpcserver.NewServer(log, cfg.GRPC.Port,
		googlegrpc.ChainUnaryInterceptor(
			transport.AuthInterceptor(jwks),
		),
	)
	pb.RegisterRentServiceServer(grpcSrv.GRPCServer(), handler)

	return &App{GRPCSrv: grpcSrv, publisher: pub, consumer: consumer, userClient: userClient}
}

func (a *App) StartConsumer(ctx context.Context) {
	go a.consumer.Run(ctx)
}

func (a *App) Shutdown() {
	a.publisher.Close()
	a.userClient.Close()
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
