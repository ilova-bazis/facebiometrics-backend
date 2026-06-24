package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/api"
	"face-biometrics-backend/internal/auth"
	"face-biometrics-backend/internal/config"
	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel("info")}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}
	if cfg.WorkerToken == "" {
		logger.Error("WORKER_TOKEN is required")
		os.Exit(1)
	}

	logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))

	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL, "migrations")
	if err != nil {
		logger.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	configStore := db.NewConfigStore(pool)
	if err := configStore.InitializeDefaults(ctx); err != nil {
		logger.Error("failed to initialize config defaults", "error", err)
		os.Exit(1)
	}

	if err := seedAdminUser(ctx, cfg, pool); err != nil {
		logger.Error("failed to seed admin user", "error", err)
		os.Exit(1)
	}

	server := api.NewServer(cfg, pool, logger)
	authMgr := auth.NewManager(pool)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go startSessionCleanup(ctx, authMgr, logger)

	if err := server.Start(ctx); err != nil {
		logger.Error("server error", "error", err)
		os.Exit(1)
	}

	logger.Info("server stopped")
}

func startSessionCleanup(ctx context.Context, mgr *auth.Manager, logger *slog.Logger) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := mgr.CleanupExpiredSessions(ctx); err != nil {
				logger.Error("failed to cleanup expired sessions", "error", err)
			}
		}
	}
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func seedAdminUser(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) error {
	userStore := db.NewUserStore(pool)
	hasUsers, err := userStore.HasUsers(ctx)
	if err != nil {
		return err
	}
	if hasUsers {
		return nil
	}

	hash, err := auth.HashPassword(cfg.SeedAdminPassword)
	if err != nil {
		return err
	}

	admin := &domain.User{
		ID:           db.GenerateID(db.PrefixUser),
		Username:     cfg.SeedAdminUsername,
		PasswordHash: hash,
		DisplayName:  "Administrator",
		Role:         domain.RoleAdmin,
	}

	return userStore.CreateUser(ctx, admin)
}
