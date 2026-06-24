package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// DecisionStore handles persistence for decisions.
type DecisionStore struct {
	db *pgxpool.Pool
}

// NewDecisionStore creates a new decision store.
func NewDecisionStore(db *pgxpool.Pool) *DecisionStore {
	return &DecisionStore{db: db}
}

// Create inserts a new decision.
func (s *DecisionStore) Create(ctx context.Context, decision *domain.Decision) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO decisions (id, face_id, actor_user_id, action, person_id, undo_decision_id, note, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())`,
		decision.ID, decision.FaceID, decision.ActorUserID, string(decision.Action),
		decision.PersonID, decision.UndoDecisionID, decision.Note,
	)
	if err != nil {
		return fmt.Errorf("failed to create decision: %w", err)
	}
	return nil
}

// ListByFace returns the audit history for a face.
func (s *DecisionStore) ListByFace(ctx context.Context, faceID string) ([]domain.Decision, error) {
	rows, err := s.db.Query(ctx,
		`SELECT d.id, d.actor_user_id, u.display_name, d.face_id, d.action,
		        d.person_id, p.display_name, d.undo_decision_id, d.note, d.created_at
		 FROM decisions d
		 JOIN users u ON u.id = d.actor_user_id
		 LEFT JOIN people p ON p.id = d.person_id
		 WHERE d.face_id = $1
		 ORDER BY d.created_at ASC`,
		faceID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list decisions: %w", err)
	}
	defer rows.Close()

	decisions := []domain.Decision{}
	for rows.Next() {
		var d domain.Decision
		if err := rows.Scan(&d.ID, &d.ActorUserID, &d.ActorDisplayName, &d.FaceID, &d.Action,
			&d.PersonID, &d.PersonName, &d.UndoDecisionID, &d.Note, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan decision: %w", err)
		}
		decisions = append(decisions, d)
	}

	return decisions, rows.Err()
}

// GetByID retrieves a decision by ID.
func (s *DecisionStore) GetByID(ctx context.Context, id string) (*domain.Decision, error) {
	var d domain.Decision
	err := s.db.QueryRow(ctx,
		`SELECT d.id, d.actor_user_id, u.display_name, d.face_id, d.action,
		        d.person_id, p.display_name, d.undo_decision_id, d.note, d.created_at
		 FROM decisions d
		 JOIN users u ON u.id = d.actor_user_id
		 LEFT JOIN people p ON p.id = d.person_id
		 WHERE d.id = $1`,
		id,
	).Scan(&d.ID, &d.ActorUserID, &d.ActorDisplayName, &d.FaceID, &d.Action,
		&d.PersonID, &d.PersonName, &d.UndoDecisionID, &d.Note, &d.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get decision: %w", err)
	}
	return &d, nil
}
