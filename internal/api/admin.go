package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
	"face-biometrics-backend/internal/review"
)

// registerAdminRoutes adds admin-only routes.
func (s *Server) registerAdminRoutes(r chi.Router) {
	r.Group(func(ar chi.Router) {
		ar.Use(s.requireAuth)
		ar.Use(s.requireRole(domain.RoleAdmin))
		ar.Get("/admin/config", s.handleGetConfig)
	})

	r.Group(func(ar chi.Router) {
		ar.Use(s.requireAuth)
		ar.Use(s.requireRole(domain.RoleAdmin))
		ar.Use(s.csrfMiddleware)

		ar.Patch("/admin/config", s.handlePatchConfig)
		ar.Post("/admin/config/reset", s.handleResetConfig)
		ar.Post("/admin/references/recompute", s.handleRecomputeReferences)
	})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	configStore := db.NewConfigStore(s.db)
	entries, err := configStore.List(r.Context())
	if err != nil {
		s.logger.Error("failed to list config", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to list config")
		return
	}

	s.respondJSON(w, http.StatusOK, entries)
}

func (s *Server) handlePatchConfig(w http.ResponseWriter, r *http.Request) {
	var updates map[string]string
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	configStore := db.NewConfigStore(s.db)
	for key, value := range updates {
		if err := configStore.Set(r.Context(), key, value); err != nil {
			s.logger.Error("failed to set config", "key", key, "error", err)
			s.respondError(w, http.StatusInternalServerError, "failed to update config")
			return
		}
	}

	entries, err := configStore.List(r.Context())
	if err != nil {
		s.logger.Error("failed to list config after update", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to list config")
		return
	}

	s.respondJSON(w, http.StatusOK, entries)
}

func (s *Server) handleResetConfig(w http.ResponseWriter, r *http.Request) {
	configStore := db.NewConfigStore(s.db)
	if err := configStore.Reset(r.Context()); err != nil {
		s.logger.Error("failed to reset config", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to reset config")
		return
	}

	entries, err := configStore.List(r.Context())
	if err != nil {
		s.logger.Error("failed to list config after reset", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to list config")
		return
	}

	s.respondJSON(w, http.StatusOK, entries)
}

func (s *Server) handleRecomputeReferences(w http.ResponseWriter, r *http.Request) {
	svc := review.NewService(s.db)
	removed, err := svc.RecomputeReferences(r.Context())
	if err != nil {
		s.logger.Error("failed to recompute references", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to recompute references")
		return
	}

	s.respondJSON(w, http.StatusOK, map[string]interface{}{
		"message":        "re-evaluation complete",
		"removed":        removed,
	})
}
