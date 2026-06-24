package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/auth"
	"face-biometrics-backend/internal/config"
	"face-biometrics-backend/internal/db"
)

// Server holds HTTP handlers and dependencies.
type Server struct {
	router      *chi.Mux
	logger      *slog.Logger
	cfg         *config.Config
	db          *pgxpool.Pool
	authMgr     *auth.Manager
	userStore   *db.UserStore
	configStore *db.ConfigStore
}

// NewServer creates a new API server.
func NewServer(cfg *config.Config, pool *pgxpool.Pool, logger *slog.Logger) *Server {
	s := &Server{
		router:      chi.NewRouter(),
		logger:      logger,
		cfg:         cfg,
		db:          pool,
		authMgr:     auth.NewManager(pool),
		userStore:   db.NewUserStore(pool),
		configStore: db.NewConfigStore(pool),
	}
	s.routes()
	return s
}

// Router returns the chi router for testing.
func (s *Server) Router() http.Handler {
	return s.router
}

func (s *Server) routes() {
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.RealIP)
	s.router.Use(middleware.Logger)
	s.router.Use(middleware.Recoverer)
	s.router.Use(middleware.Timeout(30 * time.Second))

	if s.cfg.CORSAllowedOrigin != "" {
		s.router.Use(corsMiddleware(s.cfg.CORSAllowedOrigin))
	}

	s.router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		s.respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	s.router.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			s.respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})

		r.Route("/auth", func(ar chi.Router) {
			ar.Post("/login", s.handleLogin)
		})

		r.Group(func(pr chi.Router) {
			pr.Use(s.requireAuth)
			pr.Get("/me", s.handleMe)
		})

		r.Group(func(pr chi.Router) {
			pr.Use(s.requireAuth)
			pr.Use(s.csrfMiddleware)
			pr.Post("/auth/logout", s.handleLogout)
		})

		s.registerMediaRoutes(r)
		s.registerPeopleRoutes(r)
		s.registerReviewRoutes(r)
		s.registerAuditRoutes(r)
		s.registerAdminRoutes(r)
		s.registerWorkerRoutes(r)
	})
}

// Start begins listening on the configured port.
func (s *Server) Start(ctx context.Context) error {
	srv := &http.Server{
		Addr:         ":" + s.cfg.ServerPort,
		Handler:      s.router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	s.logger.Info("starting http server", "port", s.cfg.ServerPort)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func (s *Server) respondJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		s.logger.Error("failed to encode json response", "error", err)
	}
}

func (s *Server) respondError(w http.ResponseWriter, status int, message string) {
	s.respondJSON(w, status, map[string]string{"message": message})
}
