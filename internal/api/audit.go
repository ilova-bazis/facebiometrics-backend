package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
)

type auditDecisionsResponse struct {
	Items      []domain.AuditDecision `json:"items"`
	NextCursor string                 `json:"nextCursor,omitempty"`
}

// registerAuditRoutes adds read-only audit routes for admins and curators.
func (s *Server) registerAuditRoutes(r chi.Router) {
	r.Group(func(ar chi.Router) {
		ar.Use(s.requireAuth)
		ar.Use(s.requireRole(domain.RoleAdmin, domain.RoleCurator))

		ar.Get("/audit/decisions", s.handleListAuditDecisions)
		ar.Get("/audit/summary", s.handleAuditSummary)
	})
}

func (s *Server) handleListAuditDecisions(w http.ResponseWriter, r *http.Request) {
	filters, ok := s.parseAuditFilters(w, r)
	if !ok {
		return
	}

	items, nextCursor, err := db.NewAuditStore(s.db).ListDecisions(r.Context(), filters)
	if err != nil {
		s.logger.Error("failed to list audit decisions", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to list audit decisions")
		return
	}

	s.respondJSON(w, http.StatusOK, auditDecisionsResponse{Items: items, NextCursor: nextCursor})
}

func (s *Server) handleAuditSummary(w http.ResponseWriter, r *http.Request) {
	filters, ok := s.parseAuditFilters(w, r)
	if !ok {
		return
	}

	summary, err := db.NewAuditStore(s.db).Summary(r.Context(), filters)
	if err != nil {
		s.logger.Error("failed to load audit summary", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to load audit summary")
		return
	}

	s.respondJSON(w, http.StatusOK, summary)
}

func (s *Server) parseAuditFilters(w http.ResponseWriter, r *http.Request) (db.AuditFilters, bool) {
	query := r.URL.Query()
	filters := db.AuditFilters{
		FaceID:        query.Get("faceId"),
		SourceImageID: query.Get("sourceImageId"),
		ActorUserID:   query.Get("actorUserId"),
		Action:        domain.DecisionAction(query.Get("action")),
		PersonID:      query.Get("personId"),
		Flag:          db.AuditFlag(query.Get("flag")),
		Cursor:        query.Get("cursor"),
	}

	if filters.Action != "" && !isValidDecisionAction(filters.Action) {
		s.respondError(w, http.StatusBadRequest, "invalid action")
		return filters, false
	}
	if filters.Flag != "" && !isValidAuditFlag(filters.Flag) {
		s.respondError(w, http.StatusBadRequest, "invalid flag")
		return filters, false
	}
	if value := query.Get("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil {
			s.respondError(w, http.StatusBadRequest, "invalid limit")
			return filters, false
		}
		filters.Limit = limit
	}
	if value := query.Get("from"); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			s.respondError(w, http.StatusBadRequest, "invalid from timestamp")
			return filters, false
		}
		filters.From = &parsed
	}
	if value := query.Get("to"); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			s.respondError(w, http.StatusBadRequest, "invalid to timestamp")
			return filters, false
		}
		filters.To = &parsed
	}

	return filters, true
}

func isValidDecisionAction(action domain.DecisionAction) bool {
	switch action {
	case domain.DecisionActionConfirm, domain.DecisionActionRejectSuggestion,
		domain.DecisionActionAssignPerson, domain.DecisionActionMarkUnsure,
		domain.DecisionActionMarkBadCrop, domain.DecisionActionMarkDuplicate,
		domain.DecisionActionUndo:
		return true
	default:
		return false
	}
}

func isValidAuditFlag(flag db.AuditFlag) bool {
	switch flag {
	case db.AuditFlagUndoEvents, db.AuditFlagUndone, db.AuditFlagMultipleDecisions, db.AuditFlagConfirmedWithoutReference:
		return true
	default:
		return false
	}
}
