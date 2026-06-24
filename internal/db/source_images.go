package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// SourceImageStore handles persistence for source images.
type SourceImageStore struct {
	db *pgxpool.Pool
}

// NewSourceImageStore creates a new source image store.
func NewSourceImageStore(db *pgxpool.Pool) *SourceImageStore {
	return &SourceImageStore{db: db}
}

// Create inserts a new source image.
func (s *SourceImageStore) Create(ctx context.Context, img *domain.SourceImage) error {
	ingestSource := img.IngestSource
	if ingestSource == "" {
		ingestSource = "browser_upload"
	}
	originalAvailable := img.OriginalAvailable
	if ingestSource == "browser_upload" {
		originalAvailable = true
	}
	_, err := s.db.Exec(ctx,
		`INSERT INTO source_images (id, original_filename, stored_path, display_path, thumbnail_path, content_hash, ingest_source, original_available, width, height, captured_at, location, camera, processed_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, COALESCE(NULLIF($7, ''), 'browser_upload'), $8, $9, $10, $11, $12, $13, $14, NOW())`,
		img.ID, img.OriginalFilename, img.StoredPath, img.DisplayPath, img.ThumbnailPath, img.ContentHash, ingestSource, originalAvailable, img.Width, img.Height,
		img.CapturedAt, img.Location, img.Camera, img.ProcessedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create source image: %w", err)
	}
	return nil
}

// GetByID retrieves a source image by ID.
func (s *SourceImageStore) GetByID(ctx context.Context, id string) (*domain.SourceImage, error) {
	var img domain.SourceImage
	err := s.db.QueryRow(ctx,
		`SELECT id, original_filename, stored_path, display_path, thumbnail_path, content_hash, COALESCE(ingest_source, 'browser_upload'), COALESCE(original_available, TRUE), COALESCE(width, 0), COALESCE(height, 0), captured_at, COALESCE(location, ''), COALESCE(camera, ''), processed_at, created_at
		 FROM source_images WHERE id = $1`,
		id,
	).Scan(&img.ID, &img.OriginalFilename, &img.StoredPath, &img.DisplayPath, &img.ThumbnailPath, &img.ContentHash, &img.IngestSource, &img.OriginalAvailable, &img.Width, &img.Height,
		&img.CapturedAt, &img.Location, &img.Camera, &img.ProcessedAt, &img.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get source image: %w", err)
	}
	return &img, nil
}

// GetByOriginalFilename checks whether a source image with the given filename exists.
func (s *SourceImageStore) GetByOriginalFilename(ctx context.Context, filename string) (*domain.SourceImage, error) {
	var img domain.SourceImage
	err := s.db.QueryRow(ctx,
		`SELECT id, original_filename, stored_path, display_path, thumbnail_path, content_hash, COALESCE(ingest_source, 'browser_upload'), COALESCE(original_available, TRUE), COALESCE(width, 0), COALESCE(height, 0), captured_at, COALESCE(location, ''), COALESCE(camera, ''), processed_at, created_at
		 FROM source_images WHERE original_filename = $1`,
		filename,
	).Scan(&img.ID, &img.OriginalFilename, &img.StoredPath, &img.DisplayPath, &img.ThumbnailPath, &img.ContentHash, &img.IngestSource, &img.OriginalAvailable, &img.Width, &img.Height,
		&img.CapturedAt, &img.Location, &img.Camera, &img.ProcessedAt, &img.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get source image by filename: %w", err)
	}
	return &img, nil
}

// GetByContentHash retrieves a source image by original content hash.
func (s *SourceImageStore) GetByContentHash(ctx context.Context, hash string) (*domain.SourceImage, error) {
	var img domain.SourceImage
	err := s.db.QueryRow(ctx,
		`SELECT id, original_filename, stored_path, display_path, thumbnail_path, content_hash, COALESCE(ingest_source, 'browser_upload'), COALESCE(original_available, TRUE), COALESCE(width, 0), COALESCE(height, 0), captured_at, COALESCE(location, ''), COALESCE(camera, ''), processed_at, created_at
		 FROM source_images WHERE content_hash = $1`,
		hash,
	).Scan(&img.ID, &img.OriginalFilename, &img.StoredPath, &img.DisplayPath, &img.ThumbnailPath, &img.ContentHash, &img.IngestSource, &img.OriginalAvailable, &img.Width, &img.Height,
		&img.CapturedAt, &img.Location, &img.Camera, &img.ProcessedAt, &img.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get source image by content hash: %w", err)
	}
	return &img, nil
}

// MarkProcessed sets the processed_at timestamp.
func (s *SourceImageStore) MarkProcessed(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE source_images SET processed_at = $1 WHERE id = $2`,
		time.Now().UTC(), id,
	)
	if err != nil {
		return fmt.Errorf("failed to mark source image processed: %w", err)
	}
	return nil
}

// MarkProcessedWithDimensions stores extracted dimensions and processed timestamp.
func (s *SourceImageStore) MarkProcessedWithDimensions(ctx context.Context, tx pgx.Tx, id string, width, height int, displayPath, thumbnailPath *string) error {
	_, err := tx.Exec(ctx,
		`UPDATE source_images SET width = $1, height = $2, display_path = $3, thumbnail_path = $4, processed_at = $5 WHERE id = $6`,
		width, height, displayPath, thumbnailPath, time.Now().UTC(), id,
	)
	if err != nil {
		return fmt.Errorf("failed to mark source image processed: %w", err)
	}
	return nil
}
