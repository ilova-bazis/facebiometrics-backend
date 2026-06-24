package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

// PeopleStore handles persistence for people.
type PeopleStore struct {
	db *pgxpool.Pool
}

// PersonUpdate carries partial profile updates for a person.
type PersonUpdate struct {
	FirstName  *string
	MiddleName *string
	LastName   *string
	Aliases    *[]string
	ExternalID *string
	Notes      *string
}

// NewPeopleStore creates a new people store.
func NewPeopleStore(db *pgxpool.Pool) *PeopleStore {
	return &PeopleStore{db: db}
}

// Create inserts a new person.
func (s *PeopleStore) Create(ctx context.Context, person *domain.Person) error {
	aliases := person.Aliases
	if aliases == nil {
		aliases = []string{}
	}

	person.DisplayName = DisplayName(person.FirstName, person.MiddleName, person.LastName)

	_, err := s.db.Exec(ctx,
		`INSERT INTO people (
		   id, first_name, middle_name, last_name, display_name, aliases, external_id, notes, primary_image_url, created_at, updated_at
		 ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW(), NOW())`,
		person.ID, person.FirstName, person.MiddleName, person.LastName, person.DisplayName, aliases,
		person.ExternalID, person.Notes, person.PrimaryImageURL,
	)
	if err != nil {
		return fmt.Errorf("failed to create person: %w", err)
	}
	return nil
}

// GetByID retrieves a person by ID.
func (s *PeopleStore) GetByID(ctx context.Context, id string) (*domain.Person, error) {
	var person domain.Person
	err := s.db.QueryRow(ctx,
		`SELECT id, first_name, middle_name, last_name, display_name, aliases, external_id, notes, primary_image_url, created_at, updated_at
		 FROM people WHERE id = $1`,
		id,
	).Scan(&person.ID, &person.FirstName, &person.MiddleName, &person.LastName, &person.DisplayName, &person.Aliases,
		&person.ExternalID, &person.Notes, &person.PrimaryImageURL, &person.CreatedAt, &person.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get person: %w", err)
	}

	person.ReferenceFaceIDs, err = s.getReferenceFaceIDs(ctx, id)
	if err != nil {
		return nil, err
	}

	return &person, nil
}

// Search finds people by display name or aliases.
func (s *PeopleStore) Search(ctx context.Context, query string, limit int) ([]domain.Person, error) {
	if limit <= 0 {
		limit = 20
	}

	pattern := "%" + strings.ToLower(query) + "%"
	rows, err := s.db.Query(ctx,
		`SELECT id, first_name, middle_name, last_name, display_name, aliases, external_id, notes, primary_image_url, created_at, updated_at
		 FROM people
		 WHERE LOWER(display_name) LIKE $1
		   OR LOWER(first_name) LIKE $1
		   OR LOWER(COALESCE(middle_name, '')) LIKE $1
		   OR LOWER(last_name) LIKE $1
		   OR LOWER(COALESCE(external_id, '')) LIKE $1
		   OR EXISTS (
		   SELECT 1 FROM unnest(aliases) AS alias WHERE LOWER(alias) LIKE $1
		 )
		 ORDER BY display_name
		 LIMIT $2`,
		pattern, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to search people: %w", err)
	}
	defer rows.Close()

	people := []domain.Person{}
	for rows.Next() {
		var person domain.Person
		if err := rows.Scan(&person.ID, &person.FirstName, &person.MiddleName, &person.LastName, &person.DisplayName, &person.Aliases,
			&person.ExternalID, &person.Notes, &person.PrimaryImageURL, &person.CreatedAt, &person.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan person: %w", err)
		}
		people = append(people, person)
	}

	return people, rows.Err()
}

// Update applies a partial profile update to a person.
func (s *PeopleStore) Update(ctx context.Context, id string, update PersonUpdate) (*domain.Person, error) {
	person, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if person == nil {
		return nil, nil
	}

	if update.FirstName != nil {
		person.FirstName = strings.TrimSpace(*update.FirstName)
	}
	if update.MiddleName != nil {
		person.MiddleName = optionalTrimmedString(*update.MiddleName)
	}
	if update.LastName != nil {
		person.LastName = strings.TrimSpace(*update.LastName)
	}
	if update.Aliases != nil {
		person.Aliases = *update.Aliases
	}
	if update.ExternalID != nil {
		person.ExternalID = optionalTrimmedString(*update.ExternalID)
	}
	if update.Notes != nil {
		person.Notes = optionalTrimmedString(*update.Notes)
	}
	person.DisplayName = DisplayName(person.FirstName, person.MiddleName, person.LastName)

	_, err = s.db.Exec(ctx,
		`UPDATE people
		 SET first_name = $1,
		     middle_name = $2,
		     last_name = $3,
		     display_name = $4,
		     aliases = $5,
		     external_id = $6,
		     notes = $7,
		     updated_at = NOW()
		 WHERE id = $8`,
		person.FirstName, person.MiddleName, person.LastName, person.DisplayName, person.Aliases,
		person.ExternalID, person.Notes, id,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to update person: %w", err)
	}

	return s.GetByID(ctx, id)
}

// DisplayName returns the UI-facing name from structured name fields.
func DisplayName(firstName string, middleName *string, lastName string) string {
	parts := []string{}
	if first := strings.TrimSpace(firstName); first != "" {
		parts = append(parts, first)
	}
	if middleName != nil && strings.TrimSpace(*middleName) != "" {
		parts = append(parts, strings.TrimSpace(*middleName))
	}
	if last := strings.TrimSpace(lastName); last != "" {
		parts = append(parts, last)
	}
	return strings.Join(parts, " ")
}

// IsUniqueViolation reports whether err wraps a PostgreSQL unique constraint error.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return err != nil && errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation
}

func optionalTrimmedString(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// UpdatePrimaryImage updates the cached primary image URL for a person.
func (s *PeopleStore) UpdatePrimaryImage(ctx context.Context, personID string, url *string) error {
	_, err := s.db.Exec(ctx,
		`UPDATE people SET primary_image_url = $1, updated_at = NOW() WHERE id = $2`,
		url, personID,
	)
	if err != nil {
		return fmt.Errorf("failed to update primary image: %w", err)
	}
	return nil
}

func (s *PeopleStore) getReferenceFaceIDs(ctx context.Context, personID string) ([]string, error) {
	rows, err := s.db.Query(ctx,
		`SELECT rf.id
		 FROM reference_faces rf
		 JOIN face_detections fd ON fd.id = rf.face_id
		 WHERE rf.person_id = $1
		 ORDER BY rf.is_primary DESC, fd.quality_score DESC NULLS LAST, rf.created_at DESC`,
		personID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get reference face ids: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}
