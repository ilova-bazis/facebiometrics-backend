package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

const MaxExtractionAttempts = 5

// ClaimedExtractionJob is returned to remote workers after a claim.
type ClaimedExtractionJob struct {
	ID               string
	SourceImageID    string
	OriginalFilename string
	StoredPath       string
	Attempts         int
	LeaseUntil       time.Time
}

// ExtractionJobStore handles persistence for extraction jobs.
type ExtractionJobStore struct {
	db *pgxpool.Pool
}

// NewExtractionJobStore creates a new extraction job store.
func NewExtractionJobStore(db *pgxpool.Pool) *ExtractionJobStore {
	return &ExtractionJobStore{db: db}
}

// Create inserts a new pending extraction job.
func (s *ExtractionJobStore) Create(ctx context.Context, job *domain.ExtractionJob) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO extraction_jobs (id, source_image_id, status, attempts, created_at, updated_at)
		 VALUES ($1, $2, $3, 0, NOW(), NOW())`,
		job.ID, job.SourceImageID, string(domain.ExtractionJobPending),
	)
	if err != nil {
		return fmt.Errorf("failed to create extraction job: %w", err)
	}
	return nil
}

// ClaimAvailable atomically claims pending or expired jobs for remote workers.
func (s *ExtractionJobStore) ClaimAvailable(ctx context.Context, limit int, lease time.Duration) ([]ClaimedExtractionJob, error) {
	if limit <= 0 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	if lease <= 0 {
		lease = 15 * time.Minute
	}

	leaseSeconds := int(lease.Seconds())
	rows, err := s.db.Query(ctx,
		`WITH picked AS (
		   SELECT ej.id
		   FROM extraction_jobs ej
		   WHERE (ej.status = 'pending' OR (ej.status = 'processing' AND ej.lease_until < NOW()))
		     AND ej.attempts < $2
		   ORDER BY ej.created_at
		   LIMIT $1
		   FOR UPDATE SKIP LOCKED
		 ), updated AS (
		   UPDATE extraction_jobs ej
		   SET status = 'processing',
		       attempts = attempts + 1,
		       lease_until = NOW() + make_interval(secs => $3),
		       updated_at = NOW()
		   FROM picked
		   WHERE ej.id = picked.id
		   RETURNING ej.id, ej.source_image_id, ej.attempts, ej.lease_until
		 )
		 SELECT u.id, u.source_image_id, si.original_filename, si.stored_path, u.attempts, u.lease_until
		 FROM updated u
		 JOIN source_images si ON si.id = u.source_image_id
		 ORDER BY u.lease_until`,
		limit, MaxExtractionAttempts, leaseSeconds,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to claim extraction jobs: %w", err)
	}
	defer rows.Close()

	jobs := []ClaimedExtractionJob{}
	for rows.Next() {
		var job ClaimedExtractionJob
		if err := rows.Scan(&job.ID, &job.SourceImageID, &job.OriginalFilename, &job.StoredPath, &job.Attempts, &job.LeaseUntil); err != nil {
			return nil, fmt.Errorf("failed to scan claimed job: %w", err)
		}
		jobs = append(jobs, job)
	}

	return jobs, rows.Err()
}

// GetClaimedImage returns source image info for a processing job.
func (s *ExtractionJobStore) GetClaimedImage(ctx context.Context, jobID string) (*ClaimedExtractionJob, error) {
	var job ClaimedExtractionJob
	err := s.db.QueryRow(ctx,
		`SELECT ej.id, ej.source_image_id, si.original_filename, si.stored_path, ej.attempts, ej.lease_until
		 FROM extraction_jobs ej
		 JOIN source_images si ON si.id = ej.source_image_id
		 WHERE ej.id = $1 AND ej.status = 'processing' AND ej.lease_until > NOW()`,
		jobID,
	).Scan(&job.ID, &job.SourceImageID, &job.OriginalFilename, &job.StoredPath, &job.Attempts, &job.LeaseUntil)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get claimed extraction job: %w", err)
	}
	return &job, nil
}

// MarkProcessed marks a job as processed.
func (s *ExtractionJobStore) MarkProcessed(ctx context.Context, tx pgx.Tx, jobID string) error {
	_, err := tx.Exec(ctx,
		`UPDATE extraction_jobs
		 SET status = 'processed', lease_until = NULL, last_error = NULL, processed_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = 'processing'`,
		jobID,
	)
	if err != nil {
		return fmt.Errorf("failed to mark extraction job processed: %w", err)
	}
	return nil
}

// MarkFailed records a worker failure and either retries or permanently fails the job.
func (s *ExtractionJobStore) MarkFailed(ctx context.Context, jobID, message string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE extraction_jobs
		 SET status = CASE WHEN attempts >= $2 THEN 'failed' ELSE 'pending' END,
		     lease_until = NULL,
		     last_error = $3,
		     updated_at = NOW()
		 WHERE id = $1 AND status = 'processing'`,
		jobID, MaxExtractionAttempts, message,
	)
	if err != nil {
		return fmt.Errorf("failed to mark extraction job failed: %w", err)
	}
	return nil
}
