package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// AuditFlag narrows global decision audit results to review-focused subsets.
type AuditFlag string

const (
	AuditFlagUndoEvents                AuditFlag = "undo_events"
	AuditFlagUndone                    AuditFlag = "undone"
	AuditFlagMultipleDecisions         AuditFlag = "multiple_decisions"
	AuditFlagConfirmedWithoutReference AuditFlag = "confirmed_without_reference"
)

// AuditFilters contains optional filters for global decision audit queries.
type AuditFilters struct {
	FaceID        string
	SourceImageID string
	ActorUserID   string
	Action        domain.DecisionAction
	PersonID      string
	From          *time.Time
	To            *time.Time
	Flag          AuditFlag
	Limit         int
	Cursor        string
}

// AuditStore handles decision audit queries.
type AuditStore struct {
	db *pgxpool.Pool
}

// NewAuditStore creates a new audit store.
func NewAuditStore(db *pgxpool.Pool) *AuditStore {
	return &AuditStore{db: db}
}

// ListDecisions returns paginated global decision audit rows ordered newest first.
func (s *AuditStore) ListDecisions(ctx context.Context, filters AuditFilters) ([]domain.AuditDecision, string, error) {
	limit := normalizeAuditLimit(filters.Limit)
	where, args := buildAuditWhere(filters)
	if filters.Cursor != "" {
		args = append(args, filters.Cursor)
		where = append(where, fmt.Sprintf(`(d.created_at, d.id) < (SELECT created_at, id FROM decisions WHERE id = $%d)`, len(args)))
	}

	args = append(args, limit+1)
	query := fmt.Sprintf(`SELECT d.id, d.face_id, fd.source_image_id, d.actor_user_id, u.display_name, d.action,
	       d.person_id, p.display_name, d.undo_decision_id, d.note, d.created_at
	 FROM decisions d
	 JOIN users u ON u.id = d.actor_user_id
	 JOIN face_detections fd ON fd.id = d.face_id
	 LEFT JOIN people p ON p.id = d.person_id
	 WHERE %s
	 ORDER BY d.created_at DESC, d.id DESC
	 LIMIT $%d`, strings.Join(where, " AND "), len(args))

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, "", fmt.Errorf("failed to list audit decisions: %w", err)
	}
	defer rows.Close()

	items := []domain.AuditDecision{}
	for rows.Next() {
		var item domain.AuditDecision
		if err := rows.Scan(&item.ID, &item.FaceID, &item.SourceImageID, &item.ActorUserID, &item.ActorDisplayName, &item.Action,
			&item.PersonID, &item.PersonName, &item.UndoDecisionID, &item.Note, &item.CreatedAt); err != nil {
			return nil, "", fmt.Errorf("failed to scan audit decision: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	nextCursor := ""
	if len(items) > limit {
		nextCursor = items[limit-1].ID
		items = items[:limit]
	}
	return items, nextCursor, nil
}

// Summary returns aggregate audit metrics for the selected filter window.
func (s *AuditStore) Summary(ctx context.Context, filters AuditFilters) (*domain.AuditSummary, error) {
	where, args := buildAuditWhere(filters)
	base := fmt.Sprintf(`FROM decisions d
	 JOIN users u ON u.id = d.actor_user_id
	 JOIN face_detections fd ON fd.id = d.face_id
	 LEFT JOIN people p ON p.id = d.person_id
	 WHERE %s`, strings.Join(where, " AND "))

	var summary domain.AuditSummary
	err := s.db.QueryRow(ctx, `SELECT COUNT(*),
	 COUNT(*) FILTER (WHERE d.action = 'confirm'),
	 COUNT(*) FILTER (WHERE d.action = 'assign_person'),
	 COUNT(*) FILTER (WHERE d.action = 'undo'),
	 COUNT(*) FILTER (WHERE d.action = 'mark_unsure'),
	 COUNT(*) FILTER (WHERE d.action = 'mark_bad_crop'),
	 COUNT(*) FILTER (WHERE d.action = 'mark_duplicate') `+base, args...).Scan(
		&summary.TotalDecisions, &summary.ConfirmCount, &summary.AssignPersonCount, &summary.UndoCount,
		&summary.UnsureCount, &summary.BadCropCount, &summary.DuplicateCount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load audit summary: %w", err)
	}

	rows, err := s.db.Query(ctx, `SELECT d.actor_user_id, u.display_name, COUNT(*),
	 COUNT(*) FILTER (WHERE d.action = 'undo'),
	 COUNT(*) FILTER (WHERE d.action IN ('confirm', 'assign_person')) `+base+`
	 GROUP BY d.actor_user_id, u.display_name
	 ORDER BY COUNT(*) DESC, u.display_name ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to load audit actor summary: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var actor domain.AuditActorSummary
		if err := rows.Scan(&actor.ActorUserID, &actor.ActorDisplayName, &actor.DecisionCount, &actor.UndoCount, &actor.ConfirmCount); err != nil {
			return nil, fmt.Errorf("failed to scan audit actor summary: %w", err)
		}
		summary.ByActor = append(summary.ByActor, actor)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &summary, nil
}

func buildAuditWhere(filters AuditFilters) ([]string, []interface{}) {
	where := []string{"TRUE"}
	args := []interface{}{}
	add := func(condition string, value interface{}) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}

	if filters.FaceID != "" {
		add("d.face_id = $%d", filters.FaceID)
	}
	if filters.SourceImageID != "" {
		add("fd.source_image_id = $%d", filters.SourceImageID)
	}
	if filters.ActorUserID != "" {
		add("d.actor_user_id = $%d", filters.ActorUserID)
	}
	if filters.Action != "" {
		add("d.action = $%d", string(filters.Action))
	}
	if filters.PersonID != "" {
		add("d.person_id = $%d", filters.PersonID)
	}
	if filters.From != nil {
		add("d.created_at >= $%d", *filters.From)
	}
	if filters.To != nil {
		add("d.created_at <= $%d", *filters.To)
	}

	switch filters.Flag {
	case AuditFlagUndoEvents:
		where = append(where, "d.action = 'undo'")
	case AuditFlagUndone:
		where = append(where, "EXISTS (SELECT 1 FROM decisions ud WHERE ud.undo_decision_id = d.id)")
	case AuditFlagMultipleDecisions:
		where = append(where, "EXISTS (SELECT 1 FROM decisions d2 WHERE d2.face_id = d.face_id AND d2.id != d.id)")
	case AuditFlagConfirmedWithoutReference:
		where = append(where, "fd.status = 'confirmed' AND d.action IN ('confirm', 'assign_person') AND NOT EXISTS (SELECT 1 FROM reference_faces rf WHERE rf.face_id = fd.id)")
	}

	return where, args
}

func normalizeAuditLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 200 {
		return 200
	}
	return limit
}
