package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
)

type createPersonRequest struct {
	FirstName  string   `json:"firstName"`
	MiddleName *string  `json:"middleName,omitempty"`
	LastName   string   `json:"lastName"`
	Aliases    []string `json:"aliases,omitempty"`
	ExternalID *string  `json:"externalId,omitempty"`
	Notes      *string  `json:"notes,omitempty"`
}

type updatePersonRequest struct {
	FirstName  *string   `json:"firstName,omitempty"`
	MiddleName *string   `json:"middleName,omitempty"`
	LastName   *string   `json:"lastName,omitempty"`
	Aliases    *[]string `json:"aliases,omitempty"`
	ExternalID *string   `json:"externalId,omitempty"`
	Notes      *string   `json:"notes,omitempty"`
}

type peopleSearchResponse struct {
	Items []personResponse `json:"items"`
}

type personResponse struct {
	ID               string   `json:"id"`
	FirstName        string   `json:"firstName"`
	MiddleName       *string  `json:"middleName,omitempty"`
	LastName         string   `json:"lastName"`
	DisplayName      string   `json:"displayName"`
	Aliases          []string `json:"aliases"`
	ExternalID       *string  `json:"externalId,omitempty"`
	Notes            *string  `json:"notes,omitempty"`
	PrimaryImageURL  *string  `json:"primaryImageUrl,omitempty"`
	ReferenceFaceIDs []string `json:"referenceFaceIds,omitempty"`
	CreatedAt        string   `json:"createdAt"`
	UpdatedAt        string   `json:"updatedAt"`
}

func toPersonResponse(p *domain.Person) personResponse {
	return personResponse{
		ID:               p.ID,
		FirstName:        p.FirstName,
		MiddleName:       p.MiddleName,
		LastName:         p.LastName,
		DisplayName:      p.DisplayName,
		Aliases:          p.Aliases,
		ExternalID:       p.ExternalID,
		Notes:            p.Notes,
		PrimaryImageURL:  p.PrimaryImageURL,
		ReferenceFaceIDs: p.ReferenceFaceIDs,
		CreatedAt:        p.CreatedAt.Format(time.RFC3339),
		UpdatedAt:        p.UpdatedAt.Format(time.RFC3339),
	}
}

func (s *Server) handleCreatePerson(w http.ResponseWriter, r *http.Request) {
	var req createPersonRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	firstName := strings.TrimSpace(req.FirstName)
	lastName := strings.TrimSpace(req.LastName)
	if firstName == "" {
		s.respondError(w, http.StatusBadRequest, "firstName is required")
		return
	}
	if lastName == "" {
		s.respondError(w, http.StatusBadRequest, "lastName is required")
		return
	}

	person := &domain.Person{
		ID:         db.GenerateID(db.PrefixPerson),
		FirstName:  firstName,
		MiddleName: optionalTrimmedString(req.MiddleName),
		LastName:   lastName,
		Aliases:    cleanAliases(req.Aliases),
		ExternalID: optionalTrimmedString(req.ExternalID),
		Notes:      optionalTrimmedString(req.Notes),
	}

	store := db.NewPeopleStore(s.db)
	if err := store.Create(r.Context(), person); err != nil {
		if db.IsUniqueViolation(err) {
			s.respondError(w, http.StatusConflict, "externalId already exists")
			return
		}
		s.logger.Error("failed to create person", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to create person")
		return
	}

	created, err := store.GetByID(r.Context(), person.ID)
	if err != nil {
		s.logger.Error("failed to reload person", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to create person")
		return
	}

	s.respondJSON(w, http.StatusCreated, toPersonResponse(created))
}

func (s *Server) handleUpdatePerson(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "personId")

	var req updatePersonRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.FirstName != nil && strings.TrimSpace(*req.FirstName) == "" {
		s.respondError(w, http.StatusBadRequest, "firstName cannot be empty")
		return
	}
	if req.LastName != nil && strings.TrimSpace(*req.LastName) == "" {
		s.respondError(w, http.StatusBadRequest, "lastName cannot be empty")
		return
	}

	update := db.PersonUpdate{
		FirstName:  trimStringPointer(req.FirstName),
		MiddleName: req.MiddleName,
		LastName:   trimStringPointer(req.LastName),
		ExternalID: req.ExternalID,
		Notes:      req.Notes,
	}
	if req.Aliases != nil {
		aliases := cleanAliases(*req.Aliases)
		update.Aliases = &aliases
	}

	updated, err := db.NewPeopleStore(s.db).Update(r.Context(), id, update)
	if err != nil {
		if db.IsUniqueViolation(err) {
			s.respondError(w, http.StatusConflict, "externalId already exists")
			return
		}
		s.logger.Error("failed to update person", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to update person")
		return
	}
	if updated == nil {
		s.respondError(w, http.StatusNotFound, "person not found")
		return
	}

	s.respondJSON(w, http.StatusOK, toPersonResponse(updated))
}

func (s *Server) handleGetPerson(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "personId")

	person, err := db.NewPeopleStore(s.db).GetByID(r.Context(), id)
	if err != nil {
		s.logger.Error("failed to get person", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get person")
		return
	}
	if person == nil {
		s.respondError(w, http.StatusNotFound, "person not found")
		return
	}

	s.respondJSON(w, http.StatusOK, toPersonResponse(person))
}

func (s *Server) handleSearchPeople(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	if query == "" {
		s.respondJSON(w, http.StatusOK, peopleSearchResponse{Items: []personResponse{}})
		return
	}

	people, err := db.NewPeopleStore(s.db).Search(r.Context(), query, 20)
	if err != nil {
		s.logger.Error("failed to search people", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to search people")
		return
	}

	items := make([]personResponse, len(people))
	for i := range people {
		items[i] = toPersonResponse(&people[i])
	}

	s.respondJSON(w, http.StatusOK, peopleSearchResponse{Items: items})
}

func (s *Server) registerPeopleRoutes(r chi.Router) {
	r.With(s.requireAuth).Get("/people", s.handleSearchPeople)
	r.With(s.requireAuth).Get("/people/{personId}", s.handleGetPerson)

	r.Group(func(pr chi.Router) {
		pr.Use(s.requireAuth)
		pr.Use(s.csrfMiddleware)
		pr.Post("/people", s.handleCreatePerson)
		pr.Patch("/people/{personId}", s.handleUpdatePerson)
	})
}

func optionalTrimmedString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func trimStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func cleanAliases(values []string) []string {
	seen := map[string]struct{}{}
	aliases := []string{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		aliases = append(aliases, trimmed)
	}
	return aliases
}
