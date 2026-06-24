package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"face-biometrics-backend/internal/domain"
)

// EmbeddingStore handles persistence for embeddings.
type EmbeddingStore struct {
	db *pgxpool.Pool
}

// NewEmbeddingStore creates a new embedding store.
func NewEmbeddingStore(db *pgxpool.Pool) *EmbeddingStore {
	return &EmbeddingStore{db: db}
}

// Create inserts a new embedding.
func (s *EmbeddingStore) Create(ctx context.Context, emb *domain.Embedding) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO embeddings (
		   id, face_id, vector, model, model_pack, detector, embedder, insightface_version, norm, created_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())`,
		emb.ID, emb.FaceID, emb.Vector, emb.Model, emb.ModelPack, emb.Detector, emb.Embedder, emb.InsightfaceVersion, emb.Norm,
	)
	if err != nil {
		return fmt.Errorf("failed to create embedding: %w", err)
	}
	return nil
}

// GetByFaceID retrieves an embedding by face ID.
func (s *EmbeddingStore) GetByFaceID(ctx context.Context, faceID string) (*domain.Embedding, error) {
	var emb domain.Embedding
	var vec pgvector.Vector
	err := s.db.QueryRow(ctx,
		`SELECT id, face_id, vector, model, model_pack, detector, embedder, insightface_version, norm, created_at
		 FROM embeddings WHERE face_id = $1`,
		faceID,
	).Scan(&emb.ID, &emb.FaceID, &vec, &emb.Model, &emb.ModelPack, &emb.Detector, &emb.Embedder, &emb.InsightfaceVersion, &emb.Norm, &emb.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get embedding: %w", err)
	}
	emb.Vector = &vec
	return &emb, nil
}

// FindCandidates returns the closest confirmed embeddings grouped by person.
func (s *EmbeddingStore) FindCandidates(ctx context.Context, currentFaceID string, currentVector *pgvector.Vector, limit int) ([]domain.Candidate, error) {
	rows, err := s.db.Query(ctx,
		`SELECT
		   fd.assigned_person_id,
		   MIN(e.vector <=> $1) AS distance,
		   COUNT(*) AS indexed_photo_count
		 FROM face_detections fd
		 JOIN embeddings e ON e.face_id = fd.id
		 WHERE fd.status = 'confirmed'
		   AND fd.id != $2
		 GROUP BY fd.assigned_person_id
		 ORDER BY distance
		 LIMIT $3`,
		currentVector, currentFaceID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to find candidates: %w", err)
	}
	defer rows.Close()

	results := []domain.Candidate{}
	for rows.Next() {
		var personID string
		var distance float64
		var count int64
		if err := rows.Scan(&personID, &distance, &count); err != nil {
			return nil, fmt.Errorf("failed to scan candidate row: %w", err)
		}
		results = append(results, domain.Candidate{
			PersonID:          personID,
			Confidence:        DistanceToConfidence(distance),
			IndexedPhotoCount: int(count),
		})
	}

	return results, rows.Err()
}

// DistanceToConfidence converts cosine distance to a 0-1 confidence score.
func DistanceToConfidence(distance float64) float64 {
	// Cosine distance ranges from 0 (identical) to 2 (opposite).
	confidence := 1.0 - (distance / 2.0)
	if confidence < 0 {
		confidence = 0
	}
	if confidence > 1 {
		confidence = 1
	}
	return confidence
}
