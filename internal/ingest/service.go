package ingest

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
	"face-biometrics-backend/internal/extractor"
)

// Service persists remote worker extraction results.
type Service struct {
	db *pgxpool.Pool
}

// JobAssets contains derivative image paths saved for an extraction job.
type JobAssets struct {
	DisplayPath   *string
	ThumbnailPath *string
	CropPaths     []string
}

// DirectIngestInput contains a worker-local ingestion result.
type DirectIngestInput struct {
	SourceImageID    string
	OriginalFilename string
	StoredPath       string
	ContentHash      string
	Image            extractor.ImageRecord
	Assets           JobAssets
}

// NewService creates a new ingestion service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{db: pool}
}

// ProcessJob validates and persists a single job image record.
func (s *Service) ProcessJob(ctx context.Context, jobID string, image extractor.ImageRecord, assets JobAssets) error {
	job, err := db.NewExtractionJobStore(s.db).GetClaimedImage(ctx, jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("job is not currently claimed")
	}
	if image.Status == "failed" {
		return fmt.Errorf("extractor reported image failure: %s", image.Error)
	}

	result, err := extractor.NormalizeImageRecord(image, job.OriginalFilename)
	if err != nil {
		return err
	}
	if len(assets.CropPaths) > 0 && len(assets.CropPaths) != len(result.Faces) {
		return fmt.Errorf("crop asset count does not match detected face count")
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin ingestion transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := db.NewSourceImageStore(s.db).MarkProcessedWithDimensions(ctx, tx, job.SourceImageID, result.ImageWidth, result.ImageHeight, assets.DisplayPath, assets.ThumbnailPath); err != nil {
		return err
	}

	if err := s.insertFaces(ctx, tx, job.SourceImageID, result, assets); err != nil {
		return err
	}

	if err := db.NewExtractionJobStore(s.db).MarkProcessed(ctx, tx, jobID); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit ingestion transaction: %w", err)
	}
	return nil
}

// ProcessDirect validates and persists a worker-local ingestion result without an extraction job.
func (s *Service) ProcessDirect(ctx context.Context, input DirectIngestInput) error {
	if input.SourceImageID == "" {
		return fmt.Errorf("source image id is required")
	}
	if input.OriginalFilename == "" {
		return fmt.Errorf("original filename is required")
	}
	if input.ContentHash == "" {
		return fmt.Errorf("content hash is required")
	}
	if input.Assets.DisplayPath == nil || input.Assets.ThumbnailPath == nil {
		return fmt.Errorf("display and thumbnail assets are required")
	}
	if input.Image.Status == "failed" {
		return fmt.Errorf("extractor reported image failure: %s", input.Image.Error)
	}

	result, err := extractor.NormalizeImageRecord(input.Image, input.OriginalFilename)
	if err != nil {
		return err
	}
	if len(input.Assets.CropPaths) != len(result.Faces) {
		return fmt.Errorf("crop asset count does not match detected face count")
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin direct ingestion transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx,
		`INSERT INTO source_images (id, original_filename, stored_path, display_path, thumbnail_path, content_hash, ingest_source, original_available, width, height, processed_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, 'worker_local', FALSE, $7, $8, NOW(), NOW())`,
		input.SourceImageID, input.OriginalFilename, input.StoredPath, input.Assets.DisplayPath, input.Assets.ThumbnailPath, input.ContentHash, result.ImageWidth, result.ImageHeight,
	); err != nil {
		return fmt.Errorf("failed to create direct ingest source image: %w", err)
	}

	if err := s.insertFaces(ctx, tx, input.SourceImageID, result, input.Assets); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit direct ingestion transaction: %w", err)
	}
	return nil
}

func (s *Service) insertFaces(ctx context.Context, tx pgx.Tx, sourceImageID string, result *extractor.Result, assets JobAssets) error {
	for i, face := range result.Faces {
		faceID := db.GenerateID(db.PrefixFace)
		embID := db.GenerateID(db.PrefixEmbedding)
		var cropPath *string
		if i < len(assets.CropPaths) && assets.CropPaths[i] != "" {
			cropPath = &assets.CropPaths[i]
		}

		bb, err := json.Marshal(domain.BoundingBox{
			X:      face.BoundingBox.X,
			Y:      face.BoundingBox.Y,
			Width:  face.BoundingBox.Width,
			Height: face.BoundingBox.Height,
		})
		if err != nil {
			return fmt.Errorf("failed to marshal bounding box: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`INSERT INTO face_detections (id, source_image_id, bounding_box, image_width, image_height, confidence, quality_score, pose, status, crop_path, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), NOW())`,
			faceID, sourceImageID, bb, result.ImageWidth, result.ImageHeight, face.Confidence,
			face.QualityScore, face.Pose, string(domain.FaceStatusUnreviewed), cropPath,
		); err != nil {
			return fmt.Errorf("failed to insert face detection: %w", err)
		}

		vec := pgvector.NewVector(face.Embedding)
		if _, err := tx.Exec(ctx,
			`INSERT INTO embeddings (
			   id, face_id, vector, model, model_pack, detector, embedder, insightface_version, norm, created_at
			 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())`,
			embID, faceID, vec, optionalString(result.Model), optionalString(result.ModelPack), optionalString(result.Detector),
			optionalString(result.Embedder), optionalString(result.InsightfaceVersion), optionalString(face.Norm),
		); err != nil {
			return fmt.Errorf("failed to insert embedding: %w", err)
		}
	}
	return nil
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
