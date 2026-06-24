package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// ReferenceFaceStore handles persistence for reference faces.
type ReferenceFaceStore struct {
	db *pgxpool.Pool
}

// NewReferenceFaceStore creates a new reference face store.
func NewReferenceFaceStore(db *pgxpool.Pool) *ReferenceFaceStore {
	return &ReferenceFaceStore{db: db}
}

// Create adds a face as a reference for a person and recomputes primary.
func (s *ReferenceFaceStore) Create(ctx context.Context, ref *domain.ReferenceFace) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx,
		`INSERT INTO reference_faces (id, face_id, person_id, is_primary, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, NOW(), NOW())`,
		ref.ID, ref.FaceID, ref.PersonID, ref.IsPrimary,
	)
	if err != nil {
		return fmt.Errorf("failed to create reference face: %w", err)
	}

	if err := RecomputePrimaryTx(ctx, tx, ref.PersonID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// Delete removes a reference face and recomputes primary.
func (s *ReferenceFaceStore) Delete(ctx context.Context, faceID string) error {
	var personID string
	err := s.db.QueryRow(ctx,
		`DELETE FROM reference_faces WHERE face_id = $1 RETURNING person_id`,
		faceID,
	).Scan(&personID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return fmt.Errorf("failed to delete reference face: %w", err)
	}

	return s.RecomputePrimary(ctx, personID)
}

// RecomputePrimary sets the highest-quality confirmed face as primary for a person.
func (s *ReferenceFaceStore) RecomputePrimary(ctx context.Context, personID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := RecomputePrimaryTx(ctx, tx, personID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func RecomputePrimaryTx(ctx context.Context, tx pgx.Tx, personID string) error {
	if _, err := tx.Exec(ctx,
		`UPDATE reference_faces SET is_primary = FALSE, updated_at = NOW() WHERE person_id = $1`,
		personID,
	); err != nil {
		return fmt.Errorf("failed to clear primary reference: %w", err)
	}

	var newPrimaryID string
	err := tx.QueryRow(ctx,
		`UPDATE reference_faces
		 SET is_primary = TRUE, updated_at = NOW()
		 WHERE id = (
		   SELECT rf.id
		   FROM reference_faces rf
		   JOIN face_detections fd ON fd.id = rf.face_id
		   WHERE rf.person_id = $1
		   ORDER BY fd.quality_score DESC NULLS LAST, rf.created_at DESC
		   LIMIT 1
		 )
		 RETURNING id`,
		personID,
	).Scan(&newPrimaryID)
	if err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("failed to set primary reference: %w", err)
	}

	var primaryURL *string
	if newPrimaryID != "" {
		url := fmt.Sprintf("/api/media/people/%s/reference/%s", personID, newPrimaryID)
		primaryURL = &url
	}

	if _, err := tx.Exec(ctx,
		`UPDATE people SET primary_image_url = $1, updated_at = NOW() WHERE id = $2`,
		primaryURL, personID,
	); err != nil {
		return fmt.Errorf("failed to update people primary image: %w", err)
	}

	return nil
}

// GetPrimaryForPerson returns the primary reference face for a person.
func (s *ReferenceFaceStore) GetPrimaryForPerson(ctx context.Context, personID string) (*domain.ReferenceFace, error) {
	var ref domain.ReferenceFace
	err := s.db.QueryRow(ctx,
		`SELECT id, face_id, person_id, is_primary, created_at, updated_at
		 FROM reference_faces
		 WHERE person_id = $1 AND is_primary = TRUE`,
		personID,
	).Scan(&ref.ID, &ref.FaceID, &ref.PersonID, &ref.IsPrimary, &ref.CreatedAt, &ref.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get primary reference: %w", err)
	}
	return &ref, nil
}

// ListByPerson returns reference faces for a person.
func (s *ReferenceFaceStore) ListByPerson(ctx context.Context, personID string, limit int) ([]domain.ReferenceFace, error) {
	rows, err := s.db.Query(ctx,
		`SELECT rf.id, rf.face_id, rf.person_id, rf.is_primary, rf.created_at, rf.updated_at
		 FROM reference_faces rf
		 JOIN face_detections fd ON fd.id = rf.face_id
		 WHERE rf.person_id = $1
		 ORDER BY rf.is_primary DESC, fd.quality_score DESC NULLS LAST, rf.created_at DESC
		 LIMIT $2`,
		personID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list reference faces: %w", err)
	}
	defer rows.Close()

	refs := []domain.ReferenceFace{}
	for rows.Next() {
		var ref domain.ReferenceFace
		if err := rows.Scan(&ref.ID, &ref.FaceID, &ref.PersonID, &ref.IsPrimary, &ref.CreatedAt, &ref.UpdatedAt); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}

	return refs, rows.Err()
}

// CountByPerson returns the number of reference faces for a person.
func (s *ReferenceFaceStore) CountByPerson(ctx context.Context, personID string) (int, error) {
	var count int
	err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM reference_faces WHERE person_id = $1`,
		personID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count reference faces: %w", err)
	}
	return count, nil
}
