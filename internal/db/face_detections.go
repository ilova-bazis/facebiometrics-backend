package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// FaceDetectionStore handles persistence for face detections.
type FaceDetectionStore struct {
	db *pgxpool.Pool
}

// NewFaceDetectionStore creates a new face detection store.
func NewFaceDetectionStore(db *pgxpool.Pool) *FaceDetectionStore {
	return &FaceDetectionStore{db: db}
}

// Create inserts a new face detection.
func (s *FaceDetectionStore) Create(ctx context.Context, face *domain.FaceDetection) error {
	bb, err := json.Marshal(face.BoundingBox)
	if err != nil {
		return fmt.Errorf("failed to marshal bounding box: %w", err)
	}

	_, err = s.db.Exec(ctx,
		`INSERT INTO face_detections (
			id, source_image_id, bounding_box, image_width, image_height,
			confidence, quality_score, pose, status, crop_path,
			assigned_person_id, locked_by_user_id, locked_until, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, $10, $11, $12, NOW(), NOW())`,
		face.ID, face.SourceImageID, bb, face.ImageWidth, face.ImageHeight,
		face.Confidence, face.QualityScore, face.Pose, string(face.Status),
		face.AssignedPersonID, face.LockedByUserID, face.LockedUntil,
	)
	if err != nil {
		return fmt.Errorf("failed to create face detection: %w", err)
	}
	return nil
}

// GetByID retrieves a face detection by ID.
func (s *FaceDetectionStore) GetByID(ctx context.Context, id string) (*domain.FaceDetection, error) {
	var face domain.FaceDetection
	var bb []byte
	var capturedAt *time.Time

	err := s.db.QueryRow(ctx,
		`SELECT fd.id, fd.source_image_id, si.thumbnail_path, fd.crop_path, fd.bounding_box, fd.image_width, fd.image_height,
		        si.captured_at, si.location, si.camera, fd.quality_score, fd.pose,
		        fd.status, fd.assigned_person_id, p.display_name,
		        fd.locked_by_user_id, fd.locked_until, e.id
		 FROM face_detections fd
		 JOIN source_images si ON si.id = fd.source_image_id
		 LEFT JOIN people p ON p.id = fd.assigned_person_id
		 LEFT JOIN embeddings e ON e.face_id = fd.id
		 WHERE fd.id = $1`,
		id,
	).Scan(&face.ID, &face.SourceImageID, &face.SourceThumbnailPath, &face.FaceCropPath, &bb, &face.ImageWidth, &face.ImageHeight,
		&capturedAt, &face.Location, &face.Camera, &face.QualityScore, &face.Pose,
		&face.Status, &face.AssignedPersonID, &face.AssignedPersonName,
		&face.LockedByUserID, &face.LockedUntil, &face.EmbeddingID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get face detection: %w", err)
	}

	if err := json.Unmarshal(bb, &face.BoundingBox); err != nil {
		return nil, fmt.Errorf("failed to unmarshal bounding box: %w", err)
	}
	face.CapturedAt = capturedAt

	return &face, nil
}

// ListByStatus returns face detections filtered by status with pagination.
func (s *FaceDetectionStore) ListByStatus(ctx context.Context, status domain.FaceStatus, cursor string, limit int) ([]domain.FaceDetection, string, error) {
	if limit <= 0 {
		limit = 30
	}

	query := `
		SELECT fd.id, fd.source_image_id, si.thumbnail_path, fd.crop_path, fd.bounding_box, fd.image_width, fd.image_height,
		       si.captured_at, si.location, si.camera, fd.quality_score, fd.pose,
		       fd.status, fd.assigned_person_id, p.display_name,
		       fd.locked_by_user_id, fd.locked_until, e.id
		 FROM face_detections fd
		 JOIN source_images si ON si.id = fd.source_image_id
		 LEFT JOIN people p ON p.id = fd.assigned_person_id
		 LEFT JOIN embeddings e ON e.face_id = fd.id
		 WHERE fd.status = $1
		 ORDER BY fd.created_at ASC, fd.id ASC
		 LIMIT $2`
	args := []interface{}{string(status), limit + 1}

	if cursor != "" {
		query = `
			SELECT fd.id, fd.source_image_id, si.thumbnail_path, fd.crop_path, fd.bounding_box, fd.image_width, fd.image_height,
			       si.captured_at, si.location, si.camera, fd.quality_score, fd.pose,
			       fd.status, fd.assigned_person_id, p.display_name,
			       fd.locked_by_user_id, fd.locked_until, e.id
			 FROM face_detections fd
			 JOIN source_images si ON si.id = fd.source_image_id
			 LEFT JOIN people p ON p.id = fd.assigned_person_id
			 LEFT JOIN embeddings e ON e.face_id = fd.id
			 WHERE fd.status = $1 AND (fd.created_at, fd.id) > (
			   SELECT created_at, id FROM face_detections WHERE id = $3
			 )
			 ORDER BY fd.created_at ASC, fd.id ASC
			 LIMIT $2`
		args = append(args, cursor)
	}

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("failed to list face detections: %w", err)
	}
	defer rows.Close()

	return s.scanFaceRows(rows, limit)
}

// ClaimNext atomically locks and returns the next available unreviewed face.
func (s *FaceDetectionStore) ClaimNext(ctx context.Context, userID string, ttl time.Duration) (*domain.FaceDetection, error) {
	lockedUntil := time.Now().UTC().Add(ttl)

	var faceID string
	err := s.db.QueryRow(ctx,
		`UPDATE face_detections
		 SET locked_by_user_id = $1, locked_until = $2, updated_at = NOW()
		 WHERE id = (
		   SELECT id FROM face_detections
		   WHERE status = 'unreviewed' AND (locked_until IS NULL OR locked_until < NOW())
		   ORDER BY created_at ASC, id ASC
		   FOR UPDATE SKIP LOCKED
		   LIMIT 1
		 )
		 RETURNING id`,
		userID, lockedUntil,
	).Scan(&faceID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to claim next face: %w", err)
	}

	return s.GetByID(ctx, faceID)
}

// RenewLock extends the lock for the current user.
func (s *FaceDetectionStore) RenewLock(ctx context.Context, faceID, userID string, ttl time.Duration) error {
	lockedUntil := time.Now().UTC().Add(ttl)
	res, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET locked_until = $1, updated_at = NOW()
		 WHERE id = $2 AND locked_by_user_id = $3 AND locked_until > NOW()`,
		lockedUntil, faceID, userID,
	)
	if err != nil {
		return fmt.Errorf("failed to renew lock: %w", err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("face not locked by user")
	}
	return nil
}

// ReleaseLock removes the lock if held by the user.
func (s *FaceDetectionStore) ReleaseLock(ctx context.Context, faceID, userID string) error {
	res, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET locked_by_user_id = NULL, locked_until = NULL, updated_at = NOW()
		 WHERE id = $1 AND locked_by_user_id = $2`,
		faceID, userID,
	)
	if err != nil {
		return fmt.Errorf("failed to release lock: %w", err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("face not locked by user")
	}
	return nil
}

// Lock explicitly locks a face for the user.
func (s *FaceDetectionStore) Lock(ctx context.Context, faceID, userID string, ttl time.Duration) error {
	lockedUntil := time.Now().UTC().Add(ttl)
	res, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET locked_by_user_id = $1, locked_until = $2, updated_at = NOW()
		 WHERE id = $3 AND (locked_until IS NULL OR locked_until < NOW() OR locked_by_user_id = $1)`,
		userID, lockedUntil, faceID,
	)
	if err != nil {
		return fmt.Errorf("failed to lock face: %w", err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("face is locked by another user")
	}
	return nil
}

// UpdateStatus updates the status and assigned person of a face.
func (s *FaceDetectionStore) UpdateStatus(ctx context.Context, faceID string, status domain.FaceStatus, personID *string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET status = $1, assigned_person_id = $2, updated_at = NOW()
		 WHERE id = $3`,
		string(status), personID, faceID,
	)
	if err != nil {
		return fmt.Errorf("failed to update face status: %w", err)
	}
	return nil
}

// UpdateStatusIfLocked atomically updates status only if the face is locked by the given user.
func (s *FaceDetectionStore) UpdateStatusIfLocked(ctx context.Context, faceID, userID string, status domain.FaceStatus, personID *string) (bool, error) {
	res, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET status = $1, assigned_person_id = $2, updated_at = NOW()
		 WHERE id = $3 AND locked_by_user_id = $4 AND locked_until > NOW()`,
		string(status), personID, faceID, userID,
	)
	if err != nil {
		return false, fmt.Errorf("failed to update face status: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

// CountConfirmedByPerson returns the number of confirmed face detections for a person.
func (s *FaceDetectionStore) CountConfirmedByPerson(ctx context.Context, personID string) (int, error) {
	var count int
	err := s.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM face_detections WHERE assigned_person_id = $1 AND status = 'confirmed'`,
		personID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count confirmed faces: %w", err)
	}
	return count, nil
}

// ReleaseAllUserLocks releases all locks held by a user.
func (s *FaceDetectionStore) ReleaseAllUserLocks(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE face_detections
		 SET locked_by_user_id = NULL, locked_until = NULL, updated_at = NOW()
		 WHERE locked_by_user_id = $1`,
		userID,
	)
	return err
}

func (s *FaceDetectionStore) scanFaceRows(rows pgx.Rows, limit int) ([]domain.FaceDetection, string, error) {
	faces := []domain.FaceDetection{}
	var nextCursor string

	for rows.Next() {
		var face domain.FaceDetection
		var bb []byte
		var capturedAt *time.Time

		if err := rows.Scan(&face.ID, &face.SourceImageID, &face.SourceThumbnailPath, &face.FaceCropPath, &bb, &face.ImageWidth, &face.ImageHeight,
			&capturedAt, &face.Location, &face.Camera, &face.QualityScore, &face.Pose,
			&face.Status, &face.AssignedPersonID, &face.AssignedPersonName,
			&face.LockedByUserID, &face.LockedUntil, &face.EmbeddingID); err != nil {
			return nil, "", fmt.Errorf("failed to scan face row: %w", err)
		}

		if err := json.Unmarshal(bb, &face.BoundingBox); err != nil {
			return nil, "", fmt.Errorf("failed to unmarshal bounding box: %w", err)
		}
		face.CapturedAt = capturedAt

		if len(faces) < limit {
			faces = append(faces, face)
		} else {
			nextCursor = face.ID
		}
	}

	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	return faces, nextCursor, nil
}
