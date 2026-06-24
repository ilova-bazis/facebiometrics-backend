package auth

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	SessionCookieName = "session"
	SessionDuration   = 24 * time.Hour
)

// Session represents an authenticated server-side session.
type Session struct {
	ID        uuid.UUID
	UserID    string
	CSRFToken string
	ExpiresAt time.Time
}

// Manager handles session creation, validation, and deletion.
type Manager struct {
	db *pgxpool.Pool
}

// NewManager creates a new session manager backed by the database.
func NewManager(db *pgxpool.Pool) *Manager {
	return &Manager{db: db}
}

// CreateSession creates a new session for a user and returns it.
func (m *Manager) CreateSession(ctx context.Context, userID string) (*Session, error) {
	sess := &Session{
		ID:        uuid.New(),
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(SessionDuration),
	}
	// Deterministic CSRF token derived from the session ID.
	sess.CSRFToken = deriveCSRFToken(sess.ID)

	_, err := m.db.Exec(ctx,
		`INSERT INTO sessions (id, user_id, expires_at) VALUES ($1, $2, $3)`,
		sess.ID, sess.UserID, sess.ExpiresAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	return sess, nil
}

// GetSession validates a session ID and returns the session if valid.
func (m *Manager) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return nil, fmt.Errorf("invalid session id: %w", err)
	}

	var sess Session
	err = m.db.QueryRow(ctx,
		`SELECT id, user_id, expires_at FROM sessions WHERE id = $1 AND expires_at > NOW()`,
		id,
	).Scan(&sess.ID, &sess.UserID, &sess.ExpiresAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("session not found or expired")
		}
		return nil, fmt.Errorf("failed to get session: %w", err)
	}

	// CSRF token is derived deterministically from session ID for simplicity.
	sess.CSRFToken = deriveCSRFToken(sess.ID)

	return &sess, nil
}

// DeleteSession removes a session from the database.
func (m *Manager) DeleteSession(ctx context.Context, sessionID string) error {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return fmt.Errorf("invalid session id: %w", err)
	}

	_, err = m.db.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to delete session: %w", err)
	}
	return nil
}

// CleanupExpiredSessions removes all expired sessions.
func (m *Manager) CleanupExpiredSessions(ctx context.Context) error {
	_, err := m.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= NOW()`)
	return err
}

func deriveCSRFToken(sessionID uuid.UUID) string {
	// Deterministic token derived from session ID. The UI needs this value,
	// but it does not need to be secret from the JavaScript context because
	// the attacker cannot read it cross-origin due to SameSite cookies.
	return hex.EncodeToString(sessionID[:])
}
