package review

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
)

var (
	ErrFaceNotFound           = errors.New("face not found")
	ErrFaceNotLockedByUser    = errors.New("face is not locked by current user")
	ErrInvalidTransition      = errors.New("invalid transition")
	ErrPersonIDRequired       = errors.New("personId is required")
	ErrUndoDecisionIDRequired = errors.New("undoDecisionId is required")
)

const (
	LockTTL     = 60 * time.Second
	RenewWindow = 20 * time.Second
)

// Service encapsulates review and curation business logic.
type Service struct {
	db             *pgxpool.Pool
	faceStore      *db.FaceDetectionStore
	embeddingStore *db.EmbeddingStore
	peopleStore    *db.PeopleStore
	referenceStore *db.ReferenceFaceStore
	decisionStore  *db.DecisionStore
	configStore    *db.ConfigStore
}

// NewService creates a new review service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		db:             pool,
		faceStore:      db.NewFaceDetectionStore(pool),
		embeddingStore: db.NewEmbeddingStore(pool),
		peopleStore:    db.NewPeopleStore(pool),
		referenceStore: db.NewReferenceFaceStore(pool),
		decisionStore:  db.NewDecisionStore(pool),
		configStore:    db.NewConfigStore(pool),
	}
}

// GetFace returns a face detection with enriched fields.
func (s *Service) GetFace(ctx context.Context, faceID string) (*domain.FaceDetection, error) {
	face, err := s.faceStore.GetByID(ctx, faceID)
	if err != nil {
		return nil, err
	}
	if face == nil {
		return nil, nil
	}

	face.SourceImageURL = sourceImageURL(face.SourceImageID)
	setDerivativeURLs(face)

	if face.Status == domain.FaceStatusUnreviewed {
		if err := s.enrichSuggestion(ctx, face); err != nil {
			return nil, err
		}
	}

	return face, nil
}

// ListFaces returns a paginated list of face detections.
func (s *Service) ListFaces(ctx context.Context, status domain.FaceStatus, cursor string, limit int) ([]domain.FaceDetection, string, error) {
	faces, nextCursor, err := s.faceStore.ListByStatus(ctx, status, cursor, limit)
	if err != nil {
		return nil, "", err
	}

	for i := range faces {
		faces[i].SourceImageURL = sourceImageURL(faces[i].SourceImageID)
		setDerivativeURLs(&faces[i])
		if faces[i].Status == domain.FaceStatusUnreviewed {
			if err := s.enrichSuggestion(ctx, &faces[i]); err != nil {
				return nil, "", err
			}
		}
	}

	return faces, nextCursor, nil
}

// ClaimNext atomically claims the next available face.
func (s *Service) ClaimNext(ctx context.Context, userID string) (*domain.FaceDetection, error) {
	face, err := s.faceStore.ClaimNext(ctx, userID, LockTTL)
	if err != nil {
		return nil, err
	}
	if face == nil {
		return nil, nil
	}

	face.SourceImageURL = sourceImageURL(face.SourceImageID)
	setDerivativeURLs(face)
	if err := s.enrichSuggestion(ctx, face); err != nil {
		return nil, err
	}

	return face, nil
}

// RenewLock renews a lock held by the user.
func (s *Service) RenewLock(ctx context.Context, faceID, userID string) error {
	return s.faceStore.RenewLock(ctx, faceID, userID, LockTTL)
}

// ReleaseLock releases a lock held by the user.
func (s *Service) ReleaseLock(ctx context.Context, faceID, userID string) error {
	return s.faceStore.ReleaseLock(ctx, faceID, userID)
}

// Lock explicitly locks a face.
func (s *Service) Lock(ctx context.Context, faceID, userID string) error {
	return s.faceStore.Lock(ctx, faceID, userID, LockTTL)
}

// GetCandidates returns candidate people for a face.
func (s *Service) GetCandidates(ctx context.Context, faceID string) ([]domain.Candidate, error) {
	candidates := []domain.Candidate{}

	emb, err := s.embeddingStore.GetByFaceID(ctx, faceID)
	if err != nil {
		return candidates, err
	}
	if emb == nil {
		return candidates, nil
	}

	candidates, err = s.embeddingStore.FindCandidates(ctx, faceID, emb.Vector, 10)
	if err != nil {
		return candidates, err
	}

	for i := range candidates {
		if err := s.enrichCandidate(ctx, &candidates[i]); err != nil {
			return candidates, err
		}
	}

	return candidates, nil
}

// GetAudit returns the decision audit trail for a face.
func (s *Service) GetAudit(ctx context.Context, faceID string) ([]domain.Decision, error) {
	return s.decisionStore.ListByFace(ctx, faceID)
}

// RecomputeReferences re-evaluates all reference faces and removes ambiguous ones.
func (s *Service) RecomputeReferences(ctx context.Context) (int, error) {
	threshold, err := s.configStore.GetFloat(ctx, db.ConfigAmbiguityGapThreshold)
	if err != nil {
		return 0, err
	}

	rows, err := s.db.Query(ctx,
		`SELECT rf.id, rf.face_id, rf.person_id
		 FROM reference_faces rf
		 ORDER BY rf.person_id, rf.created_at`,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to list reference faces: %w", err)
	}
	defer rows.Close()

	removed := 0
	for rows.Next() {
		var refID, faceID, personID string
		if err := rows.Scan(&refID, &faceID, &personID); err != nil {
			return removed, fmt.Errorf("failed to scan reference face: %w", err)
		}

		gap, err := s.computeAmbiguityGap(ctx, faceID, personID)
		if err != nil {
			return removed, err
		}

		if gap < threshold {
			if err := s.referenceStore.Delete(ctx, faceID); err != nil {
				return removed, err
			}
			removed++
		}
	}

	return removed, rows.Err()
}

// SubmitDecision processes a curation decision atomically.
func (s *Service) SubmitDecision(ctx context.Context, faceID, userID string, action domain.DecisionAction, personID *string, undoDecisionID *string, note *string) (*domain.DecisionResult, error) {
	// Validate transition and required fields up front.
	if action == domain.DecisionActionConfirm || action == domain.DecisionActionAssignPerson {
		if personID == nil {
			return nil, fmt.Errorf("%w for %s", ErrPersonIDRequired, action)
		}
	}
	if action == domain.DecisionActionUndo && undoDecisionID == nil {
		return nil, ErrUndoDecisionIDRequired
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Lock the face row and verify current state.
	var currentStatus domain.FaceStatus
	var lockedBy *string
	var lockedUntil *time.Time
	err = tx.QueryRow(ctx,
		`SELECT status, locked_by_user_id, locked_until
		 FROM face_detections
		 WHERE id = $1
		 FOR UPDATE`,
		faceID,
	).Scan(&currentStatus, &lockedBy, &lockedUntil)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrFaceNotFound
		}
		return nil, fmt.Errorf("failed to lock face: %w", err)
	}

	if lockedBy == nil || *lockedBy != userID || (lockedUntil != nil && lockedUntil.Before(time.Now().UTC())) {
		return nil, ErrFaceNotLockedByUser
	}

	if !isValidTransition(currentStatus, action) {
		return nil, fmt.Errorf("%w from %s via %s", ErrInvalidTransition, currentStatus, action)
	}

	var newStatus domain.FaceStatus
	var assignedPersonID *string
	var addedAsReference bool

	switch action {
	case domain.DecisionActionConfirm, domain.DecisionActionAssignPerson:
		newStatus = domain.FaceStatusConfirmed
		assignedPersonID = personID

		gap, err := s.computeAmbiguityGapTx(ctx, tx, faceID, *personID)
		if err != nil {
			return nil, err
		}

		threshold, err := s.configStore.GetFloat(ctx, db.ConfigAmbiguityGapThreshold)
		if err != nil {
			return nil, err
		}

		if gap >= threshold {
			if err := createReferenceTx(ctx, tx, faceID, *personID); err != nil {
				return nil, err
			}
			addedAsReference = true
		}

	case domain.DecisionActionRejectSuggestion:
		newStatus = domain.FaceStatusRejected
	case domain.DecisionActionMarkUnsure:
		newStatus = domain.FaceStatusUnsure
	case domain.DecisionActionMarkBadCrop:
		newStatus = domain.FaceStatusBadCrop
	case domain.DecisionActionMarkDuplicate:
		newStatus = domain.FaceStatusDuplicate
	case domain.DecisionActionUndo:
		newStatus = domain.FaceStatusUnreviewed
		if err := deleteReferenceTx(ctx, tx, faceID); err != nil {
			return nil, err
		}
	}

	// Atomically update status and release lock.
	res, err := tx.Exec(ctx,
		`UPDATE face_detections
		 SET status = $1, assigned_person_id = $2, locked_by_user_id = NULL, locked_until = NULL, updated_at = NOW()
		 WHERE id = $3 AND locked_by_user_id = $4 AND locked_until > NOW()`,
		string(newStatus), assignedPersonID, faceID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update face status: %w", err)
	}
	if res.RowsAffected() == 0 {
		return nil, ErrFaceNotLockedByUser
	}

	// Record decision.
	decisionID := db.GenerateID(db.PrefixDecision)
	_, err = tx.Exec(ctx,
		`INSERT INTO decisions (id, face_id, actor_user_id, action, person_id, undo_decision_id, note, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())`,
		decisionID, faceID, userID, string(action), assignedPersonID, undoDecisionID, note,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to record decision: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("failed to commit decision: %w", err)
	}

	return &domain.DecisionResult{
		DecisionID:       decisionID,
		FaceID:           faceID,
		Status:           newStatus,
		AssignedPersonID: assignedPersonID,
		AddedAsReference: addedAsReference,
	}, nil
}

func (s *Service) enrichSuggestion(ctx context.Context, face *domain.FaceDetection) error {
	candidates, err := s.GetCandidates(ctx, face.ID)
	if err != nil {
		return err
	}
	if len(candidates) > 0 && candidates[0].Confidence > 0 {
		face.SuggestedPersonID = &candidates[0].PersonID
		face.SuggestedPersonName = &candidates[0].DisplayName
		face.SuggestionConfidence = &candidates[0].Confidence
	}
	return nil
}

func (s *Service) enrichCandidate(ctx context.Context, c *domain.Candidate) error {
	person, err := s.peopleStore.GetByID(ctx, c.PersonID)
	if err != nil {
		return err
	}
	if person == nil {
		return fmt.Errorf("candidate person %s not found", c.PersonID)
	}

	c.DisplayName = person.DisplayName

	refs, err := s.referenceStore.ListByPerson(ctx, c.PersonID, 5)
	if err != nil {
		return err
	}

	for _, ref := range refs {
		c.ReferenceImageURLs = append(c.ReferenceImageURLs, referenceImageURL(c.PersonID, ref.ID))
	}

	c.IndexedPhotoCount, err = s.faceStore.CountConfirmedByPerson(ctx, c.PersonID)
	if err != nil {
		return err
	}

	// lastSeenAt: most recent captured_at of confirmed faces for this person.
	var lastSeen *time.Time
	err = s.db.QueryRow(ctx,
		`SELECT MAX(si.captured_at)
		 FROM face_detections fd
		 JOIN source_images si ON si.id = fd.source_image_id
		 WHERE fd.assigned_person_id = $1 AND fd.status = 'confirmed'`,
		c.PersonID,
	).Scan(&lastSeen)
	if err == nil && lastSeen != nil {
		c.LastSeenAt = lastSeen
	}

	return nil
}

func (s *Service) computeAmbiguityGap(ctx context.Context, faceID string, chosenPersonID string) (float64, error) {
	// This helper is used when re-evaluating an existing reference. If it is the
	// only reference for the person it is unambiguously the primary, so keep it.
	existingRefs, err := s.referenceStore.CountByPerson(ctx, chosenPersonID)
	if err != nil {
		return 0, err
	}
	if existingRefs <= 1 {
		return 1.0, nil
	}

	candidates, err := s.GetCandidates(ctx, faceID)
	if err != nil {
		return 0, err
	}

	var chosenConfidence float64
	var bestOtherConfidence float64

	for _, c := range candidates {
		if c.PersonID == chosenPersonID {
			chosenConfidence = c.Confidence
		} else if c.Confidence > bestOtherConfidence {
			bestOtherConfidence = c.Confidence
		}
	}

	return chosenConfidence - bestOtherConfidence, nil
}

func isValidTransition(status domain.FaceStatus, action domain.DecisionAction) bool {
	if action == domain.DecisionActionUndo {
		return status != domain.FaceStatusUnreviewed
	}
	return status == domain.FaceStatusUnreviewed
}

// computeAmbiguityGapTx computes the confidence gap inside an existing transaction.
func (s *Service) computeAmbiguityGapTx(ctx context.Context, tx pgx.Tx, faceID string, chosenPersonID string) (float64, error) {
	var existingRefs int
	err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM reference_faces WHERE person_id = $1`,
		chosenPersonID,
	).Scan(&existingRefs)
	if err != nil {
		return 0, fmt.Errorf("failed to count references: %w", err)
	}
	if existingRefs == 0 {
		return 1.0, nil
	}

	var currentVector pgvector.Vector
	err = tx.QueryRow(ctx,
		`SELECT vector FROM embeddings WHERE face_id = $1`,
		faceID,
	).Scan(&currentVector)
	if err != nil {
		return 0, fmt.Errorf("failed to get embedding: %w", err)
	}

	rows, err := tx.Query(ctx,
		`SELECT fd.assigned_person_id, MIN(e.vector <=> $1) AS distance
		 FROM face_detections fd
		 JOIN embeddings e ON e.face_id = fd.id
		 WHERE fd.status = 'confirmed' AND fd.id != $2
		 GROUP BY fd.assigned_person_id
		 ORDER BY distance`,
		currentVector, faceID,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to find candidates: %w", err)
	}
	defer rows.Close()

	var chosenConfidence float64
	var bestOtherConfidence float64
	for rows.Next() {
		var personID string
		var distance float64
		if err := rows.Scan(&personID, &distance); err != nil {
			return 0, err
		}
		confidence := db.DistanceToConfidence(distance)
		if personID == chosenPersonID {
			chosenConfidence = confidence
		} else if confidence > bestOtherConfidence {
			bestOtherConfidence = confidence
		}
	}

	return chosenConfidence - bestOtherConfidence, rows.Err()
}

func createReferenceTx(ctx context.Context, tx pgx.Tx, faceID, personID string) error {
	refID := db.GenerateID(db.PrefixReference)

	_, err := tx.Exec(ctx,
		`INSERT INTO reference_faces (id, face_id, person_id, is_primary, created_at, updated_at)
		 VALUES ($1, $2, $3, FALSE, NOW(), NOW())`,
		refID, faceID, personID,
	)
	if err != nil {
		return fmt.Errorf("failed to create reference: %w", err)
	}

	return db.RecomputePrimaryTx(ctx, tx, personID)
}

func deleteReferenceTx(ctx context.Context, tx pgx.Tx, faceID string) error {
	var personID *string
	err := tx.QueryRow(ctx,
		`DELETE FROM reference_faces WHERE face_id = $1 RETURNING person_id`,
		faceID,
	).Scan(&personID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return fmt.Errorf("failed to delete reference: %w", err)
	}
	if personID == nil {
		return nil
	}
	return db.RecomputePrimaryTx(ctx, tx, *personID)
}

func sourceImageURL(id string) string {
	return fmt.Sprintf("/api/media/source-images/%s", id)
}

func sourceThumbnailURL(id string) string {
	return fmt.Sprintf("/api/media/source-images/%s/thumbnail", id)
}

func faceCropURL(id string) string {
	return fmt.Sprintf("/api/media/faces/%s/crop", id)
}

func setDerivativeURLs(face *domain.FaceDetection) {
	if face.SourceThumbnailPath != nil {
		url := sourceThumbnailURL(face.SourceImageID)
		face.SourceThumbnailURL = &url
	}
	if face.FaceCropPath != nil {
		url := faceCropURL(face.ID)
		face.FaceCropURL = &url
	}
}

func referenceImageURL(personID, referenceID string) string {
	return fmt.Sprintf("/api/media/people/%s/reference/%s", personID, referenceID)
}
