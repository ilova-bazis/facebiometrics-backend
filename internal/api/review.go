package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/domain"
	"face-biometrics-backend/internal/review"
)

// registerReviewRoutes adds review and face routes.
func (s *Server) registerReviewRoutes(r chi.Router) {
	r.Group(func(pr chi.Router) {
		pr.Use(s.requireAuth)

		pr.Get("/review/faces", s.handleListReviewFaces)
		pr.Get("/review/faces/next", s.handleNextFace)

		pr.Get("/faces/{faceId}", s.handleGetFace)
		pr.Get("/faces/{faceId}/candidates", s.handleGetCandidates)
		pr.Get("/faces/{faceId}/audit", s.handleGetAudit)
	})

	r.Group(func(pr chi.Router) {
		pr.Use(s.requireAuth)
		pr.Use(s.csrfMiddleware)

		pr.Post("/review/faces/{faceId}/lock", s.handleLockFace)
		pr.Post("/review/faces/{faceId}/renew-lock", s.handleRenewLock)
		pr.Post("/review/faces/{faceId}/release", s.handleReleaseLock)
		pr.Post("/faces/{faceId}/decisions", s.handleSubmitDecision)
	})
}

type queueResponse struct {
	Items      []faceDetectionResponse `json:"items"`
	NextCursor string                  `json:"nextCursor,omitempty"`
}

type faceDetectionResponse struct {
	ID                   string             `json:"id"`
	SourceImageID        string             `json:"sourceImageId"`
	SourceImageURL       string             `json:"sourceImageUrl"`
	SourceThumbnailURL   *string            `json:"sourceThumbnailUrl,omitempty"`
	FaceCropURL          *string            `json:"faceCropUrl,omitempty"`
	BoundingBox          domain.BoundingBox `json:"boundingBox"`
	ImageWidth           int                `json:"imageWidth"`
	ImageHeight          int                `json:"imageHeight"`
	CapturedAt           *time.Time         `json:"capturedAt,omitempty"`
	Location             *string            `json:"location,omitempty"`
	Camera               *string            `json:"camera,omitempty"`
	Confidence           *float64           `json:"confidence,omitempty"`
	QualityScore         *float64           `json:"qualityScore,omitempty"`
	Pose                 domain.Pose        `json:"pose,omitempty"`
	EmbeddingID          *string            `json:"embeddingId,omitempty"`
	Status               domain.FaceStatus  `json:"status"`
	AssignedPersonID     *string            `json:"assignedPersonId,omitempty"`
	AssignedPersonName   *string            `json:"assignedPersonName,omitempty"`
	SuggestedPersonID    *string            `json:"suggestedPersonId,omitempty"`
	SuggestedPersonName  *string            `json:"suggestedPersonName,omitempty"`
	SuggestionConfidence *float64           `json:"suggestionConfidence,omitempty"`
	LockedByUserID       *string            `json:"lockedByUserId,omitempty"`
	LockedUntil          *time.Time         `json:"lockedUntil,omitempty"`
}

func toFaceDetectionResponse(f *domain.FaceDetection) faceDetectionResponse {
	return faceDetectionResponse{
		ID:                   f.ID,
		SourceImageID:        f.SourceImageID,
		SourceImageURL:       f.SourceImageURL,
		SourceThumbnailURL:   f.SourceThumbnailURL,
		FaceCropURL:          f.FaceCropURL,
		BoundingBox:          f.BoundingBox,
		ImageWidth:           f.ImageWidth,
		ImageHeight:          f.ImageHeight,
		CapturedAt:           f.CapturedAt,
		Location:             f.Location,
		Camera:               f.Camera,
		Confidence:           f.Confidence,
		QualityScore:         f.QualityScore,
		Pose:                 f.Pose,
		EmbeddingID:          f.EmbeddingID,
		Status:               f.Status,
		AssignedPersonID:     f.AssignedPersonID,
		AssignedPersonName:   f.AssignedPersonName,
		SuggestedPersonID:    f.SuggestedPersonID,
		SuggestedPersonName:  f.SuggestedPersonName,
		SuggestionConfidence: f.SuggestionConfidence,
		LockedByUserID:       f.LockedByUserID,
		LockedUntil:          f.LockedUntil,
	}
}

func (s *Server) handleListReviewFaces(w http.ResponseWriter, r *http.Request) {
	status := domain.FaceStatus(r.URL.Query().Get("status"))
	if status == "" {
		status = domain.FaceStatusUnreviewed
	}

	switch status {
	case domain.FaceStatusUnreviewed, domain.FaceStatusConfirmed, domain.FaceStatusRejected,
		domain.FaceStatusUnsure, domain.FaceStatusBadCrop, domain.FaceStatusDuplicate:
		// ok
	default:
		s.respondError(w, http.StatusBadRequest, "invalid status")
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	cursor := r.URL.Query().Get("cursor")

	svc := review.NewService(s.db)
	faces, nextCursor, err := svc.ListFaces(r.Context(), status, cursor, limit)
	if err != nil {
		s.logger.Error("failed to list faces", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to list faces")
		return
	}

	items := make([]faceDetectionResponse, len(faces))
	for i := range faces {
		items[i] = toFaceDetectionResponse(&faces[i])
	}

	s.respondJSON(w, http.StatusOK, queueResponse{
		Items:      items,
		NextCursor: nextCursor,
	})
}

func (s *Server) handleNextFace(w http.ResponseWriter, r *http.Request) {
	user := r.Context().Value(userContextKey).(*domain.User)

	svc := review.NewService(s.db)
	face, err := svc.ClaimNext(r.Context(), user.ID)
	if err != nil {
		s.logger.Error("failed to claim next face", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to claim next face")
		return
	}
	if face == nil {
		s.respondError(w, http.StatusNotFound, "No review items available")
		return
	}

	s.respondJSON(w, http.StatusOK, toFaceDetectionResponse(face))
}

func (s *Server) handleLockFace(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")
	user := r.Context().Value(userContextKey).(*domain.User)

	svc := review.NewService(s.db)
	if err := svc.Lock(r.Context(), faceID, user.ID); err != nil {
		s.respondError(w, http.StatusLocked, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRenewLock(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")
	user := r.Context().Value(userContextKey).(*domain.User)

	svc := review.NewService(s.db)
	if err := svc.RenewLock(r.Context(), faceID, user.ID); err != nil {
		s.respondError(w, http.StatusConflict, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReleaseLock(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")
	user := r.Context().Value(userContextKey).(*domain.User)

	svc := review.NewService(s.db)
	if err := svc.ReleaseLock(r.Context(), faceID, user.ID); err != nil {
		s.respondError(w, http.StatusConflict, err.Error())
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetFace(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")

	svc := review.NewService(s.db)
	face, err := svc.GetFace(r.Context(), faceID)
	if err != nil {
		s.logger.Error("failed to get face", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get face")
		return
	}
	if face == nil {
		s.respondError(w, http.StatusNotFound, "face not found")
		return
	}

	s.respondJSON(w, http.StatusOK, toFaceDetectionResponse(face))
}

func (s *Server) handleGetCandidates(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")

	svc := review.NewService(s.db)
	candidates, err := svc.GetCandidates(r.Context(), faceID)
	if err != nil {
		s.logger.Error("failed to get candidates", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get candidates")
		return
	}

	s.respondJSON(w, http.StatusOK, candidates)
}

func (s *Server) handleGetAudit(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")

	svc := review.NewService(s.db)
	decisions, err := svc.GetAudit(r.Context(), faceID)
	if err != nil {
		s.logger.Error("failed to get audit", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get audit")
		return
	}

	s.respondJSON(w, http.StatusOK, decisions)
}

type decisionRequest struct {
	Action         string  `json:"action"`
	PersonID       *string `json:"personId,omitempty"`
	UndoDecisionID *string `json:"undoDecisionId,omitempty"`
	Note           *string `json:"note,omitempty"`
}

func (s *Server) handleSubmitDecision(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")
	user := r.Context().Value(userContextKey).(*domain.User)

	var req decisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	action := domain.DecisionAction(req.Action)
	switch action {
	case domain.DecisionActionConfirm, domain.DecisionActionRejectSuggestion,
		domain.DecisionActionAssignPerson, domain.DecisionActionMarkUnsure,
		domain.DecisionActionMarkBadCrop, domain.DecisionActionMarkDuplicate,
		domain.DecisionActionUndo:
		// ok
	default:
		s.respondError(w, http.StatusBadRequest, "invalid action")
		return
	}

	svc := review.NewService(s.db)
	result, err := svc.SubmitDecision(r.Context(), faceID, user.ID, action, req.PersonID, req.UndoDecisionID, req.Note)
	if err != nil {
		switch {
		case errors.Is(err, review.ErrFaceNotFound):
			s.respondError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, review.ErrFaceNotLockedByUser):
			s.respondError(w, http.StatusLocked, err.Error())
		case errors.Is(err, review.ErrInvalidTransition):
			s.respondError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, review.ErrPersonIDRequired), errors.Is(err, review.ErrUndoDecisionIDRequired):
			s.respondError(w, http.StatusBadRequest, err.Error())
		default:
			s.logger.Error("failed to submit decision", "error", err)
			s.respondError(w, http.StatusInternalServerError, "failed to submit decision")
		}
		return
	}

	s.respondJSON(w, http.StatusOK, result)
}
