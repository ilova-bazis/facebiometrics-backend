package db

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"

	"face-biometrics-backend/internal/domain"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "postgres://postgres:postgres@localhost:5432/face_biometrics_test"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Skipf("database unavailable: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unavailable: %v", err)
	}

	applyMigrations(t, dsn)

	t.Cleanup(func() {
		pool.Close()
	})

	return pool
}

func make512Vector() string {
	parts := make([]string, 512)
	for i := range parts {
		parts[i] = "0.0"
	}
	parts[0] = "1.0"
	return "[" + strings.Join(parts, ",") + "]"
}

func applyMigrations(t *testing.T, dsn string) {
	t.Helper()

	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to get current file path")
	}
	migrationsPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "migrations")
	migrationsPath, err := filepath.Abs(migrationsPath)
	if err != nil {
		t.Fatalf("resolve migrations path: %v", err)
	}

	migrateDSN := strings.Replace(dsn, "postgres://", "pgx5://", 1)

	m, err := migrate.New(
		"file://"+migrationsPath,
		migrateDSN,
	)
	if err != nil {
		t.Fatalf("create migrate: %v", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("migrate up: %v", err)
	}
}

func TestUserStore_CreateAndGet(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	// Ensure clean state.
	pool.Exec(ctx, "DELETE FROM sessions")
	pool.Exec(ctx, "DELETE FROM users")

	store := NewUserStore(pool)

	user := &domain.User{
		ID:           GenerateID(PrefixUser),
		Username:     "testuser",
		PasswordHash: "hash",
		DisplayName:  "Test User",
		Role:         domain.RoleCurator,
	}

	if err := store.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}

	got, err := store.GetUserByUsername(ctx, "testuser")
	if err != nil {
		t.Fatalf("get user: %v", err)
	}
	if got == nil {
		t.Fatal("expected user, got nil")
	}
	if got.ID != user.ID {
		t.Fatalf("expected id %s, got %s", user.ID, got.ID)
	}
}

func TestConfigStore_GetSet(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	pool.Exec(ctx, "DELETE FROM system_config")

	store := NewConfigStore(pool)
	if err := store.InitializeDefaults(ctx); err != nil {
		t.Fatalf("initialize defaults: %v", err)
	}

	if err := store.Set(ctx, ConfigAmbiguityGapThreshold, "0.15"); err != nil {
		t.Fatalf("set config: %v", err)
	}

	got, err := store.GetFloat(ctx, ConfigAmbiguityGapThreshold)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if got != 0.15 {
		t.Fatalf("expected 0.15, got %f", got)
	}
}

func TestConfigStore_GetFloatDefault(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	pool.Exec(ctx, "DELETE FROM system_config WHERE key = $1", ConfigAmbiguityGapThreshold)

	store := NewConfigStore(pool)
	if err := store.InitializeDefaults(ctx); err != nil {
		t.Fatalf("initialize defaults: %v", err)
	}

	got, err := store.GetFloat(ctx, ConfigAmbiguityGapThreshold)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if got != 0.10 {
		t.Fatalf("expected default 0.10, got %f", got)
	}
}

func TestPeopleStore_ProfileCreateSearchUpdate(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	store := NewPeopleStore(pool)
	middle := "Beta"
	externalID := "EXT-" + GenerateID(PrefixPerson)
	notes := "initial note"
	person := &domain.Person{
		ID:         GenerateID(PrefixPerson),
		FirstName:  "Alpha",
		MiddleName: &middle,
		LastName:   "Gamma",
		Aliases:    []string{"A. Gamma"},
		ExternalID: &externalID,
		Notes:      &notes,
	}

	if err := store.Create(ctx, person); err != nil {
		t.Fatalf("create person: %v", err)
	}

	got, err := store.GetByID(ctx, person.ID)
	if err != nil {
		t.Fatalf("get person: %v", err)
	}
	if got.DisplayName != "Alpha Beta Gamma" {
		t.Fatalf("expected display name, got %q", got.DisplayName)
	}
	if got.ExternalID == nil || *got.ExternalID != externalID {
		t.Fatalf("expected external id, got %+v", got.ExternalID)
	}

	results, err := store.Search(ctx, externalID, 10)
	if err != nil {
		t.Fatalf("search person: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected search result")
	}

	updatedFirst := "Delta"
	clearMiddle := ""
	updatedAliases := []string{"D. Gamma"}
	updated, err := store.Update(ctx, person.ID, PersonUpdate{
		FirstName:  &updatedFirst,
		MiddleName: &clearMiddle,
		Aliases:    &updatedAliases,
	})
	if err != nil {
		t.Fatalf("update person: %v", err)
	}
	if updated.DisplayName != "Delta Gamma" {
		t.Fatalf("expected updated display name, got %q", updated.DisplayName)
	}
	if updated.MiddleName != nil {
		t.Fatalf("expected middle name to be cleared, got %+v", updated.MiddleName)
	}

	duplicate := &domain.Person{
		ID:         GenerateID(PrefixPerson),
		FirstName:  "Duplicate",
		LastName:   "External",
		ExternalID: &externalID,
	}
	if err := store.Create(ctx, duplicate); !IsUniqueViolation(err) {
		t.Fatalf("expected unique violation, got %v", err)
	}
}

func TestExtractionJobStore_ClaimAndRetry(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	pool.Exec(ctx, "DELETE FROM extraction_jobs")
	pool.Exec(ctx, "DELETE FROM source_images")

	sourceID := GenerateID(PrefixSource)
	pool.Exec(ctx,
		`INSERT INTO source_images (id, original_filename, stored_path, width, height, created_at)
		 VALUES ($1, $2, $3, $4, $5, NOW())`,
		sourceID, "retry-test.jpg", "source/retry-test.jpg", 0, 0,
	)

	store := NewExtractionJobStore(pool)
	jobID := GenerateID(PrefixJob)
	if err := store.Create(ctx, &domain.ExtractionJob{ID: jobID, SourceImageID: sourceID}); err != nil {
		t.Fatalf("create extraction job: %v", err)
	}

	claimed, err := store.ClaimAvailable(ctx, 1, time.Minute)
	if err != nil {
		t.Fatalf("claim jobs: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != jobID || claimed[0].Attempts != 1 {
		t.Fatalf("unexpected claimed jobs: %+v", claimed)
	}

	claimedAgain, err := store.ClaimAvailable(ctx, 1, time.Minute)
	if err != nil {
		t.Fatalf("claim jobs again: %v", err)
	}
	if len(claimedAgain) != 0 {
		t.Fatalf("expected no claim while leased, got %+v", claimedAgain)
	}

	for attempt := 1; attempt < MaxExtractionAttempts; attempt++ {
		if err := store.MarkFailed(ctx, jobID, "temporary failure"); err != nil {
			t.Fatalf("mark failed attempt %d: %v", attempt, err)
		}
		claimed, err = store.ClaimAvailable(ctx, 1, time.Minute)
		if err != nil {
			t.Fatalf("reclaim attempt %d: %v", attempt, err)
		}
		if len(claimed) != 1 || claimed[0].Attempts != attempt+1 {
			t.Fatalf("unexpected reclaim attempt %d: %+v", attempt, claimed)
		}
	}

	if err := store.MarkFailed(ctx, jobID, "permanent failure"); err != nil {
		t.Fatalf("mark final failed: %v", err)
	}

	var status string
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT status, attempts FROM extraction_jobs WHERE id = $1`, jobID).Scan(&status, &attempts); err != nil {
		t.Fatalf("read final job: %v", err)
	}
	if status != "failed" || attempts != MaxExtractionAttempts {
		t.Fatalf("expected failed at max attempts, got status=%s attempts=%d", status, attempts)
	}
}

func TestFaceDetectionStore_ClaimNext(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	// Clean state.
	pool.Exec(ctx, "DELETE FROM face_detections")
	pool.Exec(ctx, "DELETE FROM source_images")
	pool.Exec(ctx, "DELETE FROM users")

	userID := GenerateID(PrefixUser)
	pool.Exec(ctx,
		`INSERT INTO users (id, username, password_hash, display_name, role, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, NOW(), NOW())`,
		userID, "claimer", "hash", "Claimer", "curator",
	)

	sourceID := GenerateID(PrefixSource)
	pool.Exec(ctx,
		`INSERT INTO source_images (id, original_filename, stored_path, width, height, processed_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, NOW(), NOW())`,
		sourceID, "test.jpg", "2024/01/test.jpg", 100, 100,
	)

	faceID := GenerateID(PrefixFace)
	pool.Exec(ctx,
		`INSERT INTO face_detections (id, source_image_id, bounding_box, image_width, image_height, pose, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())`,
		faceID, sourceID, `{"x":0,"y":0,"width":10,"height":10}`, 100, 100, "frontal", "unreviewed",
	)

	embID := GenerateID(PrefixEmbedding)
	vector := make512Vector()
	pool.Exec(ctx,
		`INSERT INTO embeddings (id, face_id, vector, created_at)
		 VALUES ($1, $2, $3, NOW())`,
		embID, faceID, vector,
	)

	store := NewFaceDetectionStore(pool)
	face, err := store.ClaimNext(ctx, userID, 30*time.Second)
	if err != nil {
		t.Fatalf("claim next: %v", err)
	}
	if face == nil {
		t.Fatal("expected face, got nil")
	}
	if face.ID != faceID {
		t.Fatalf("expected %s, got %s", faceID, face.ID)
	}
	if face.LockedByUserID == nil || *face.LockedByUserID != userID {
		t.Fatal("expected face to be locked by user")
	}

	// Second claim should return nil.
	face2, err := store.ClaimNext(ctx, userID, 30*time.Second)
	if err != nil {
		t.Fatalf("claim next second: %v", err)
	}
	if face2 != nil {
		t.Fatalf("expected nil, got %v", face2)
	}
}

func TestAuditStore_ListSummaryAndUndoFields(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	pool.Exec(ctx, "DELETE FROM decisions")
	pool.Exec(ctx, "DELETE FROM reference_faces")
	pool.Exec(ctx, "DELETE FROM embeddings")
	pool.Exec(ctx, "DELETE FROM face_detections")
	pool.Exec(ctx, "DELETE FROM extraction_jobs")
	pool.Exec(ctx, "DELETE FROM source_images")
	pool.Exec(ctx, "DELETE FROM people")
	pool.Exec(ctx, "DELETE FROM sessions")
	pool.Exec(ctx, "DELETE FROM users")

	actorID := GenerateID(PrefixUser)
	pool.Exec(ctx,
		`INSERT INTO users (id, username, password_hash, display_name, role, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, NOW(), NOW())`,
		actorID, "audit-curator", "hash", "Audit Curator", "curator",
	)

	personID := GenerateID(PrefixPerson)
	pool.Exec(ctx,
		`INSERT INTO people (id, display_name, first_name, last_name, aliases, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '{}', NOW(), NOW())`,
		personID, "Audit Person", "Audit", "Person",
	)

	sourceID := GenerateID(PrefixSource)
	pool.Exec(ctx,
		`INSERT INTO source_images (id, original_filename, stored_path, width, height, processed_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, NOW(), NOW())`,
		sourceID, "audit.jpg", "source/audit.jpg", 100, 100,
	)

	faceID := GenerateID(PrefixFace)
	pool.Exec(ctx,
		`INSERT INTO face_detections (id, source_image_id, bounding_box, image_width, image_height, pose, status, assigned_person_id, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW(), NOW())`,
		faceID, sourceID, `{"x":0,"y":0,"width":10,"height":10}`, 100, 100, "frontal", "confirmed", personID,
	)

	confirmID := GenerateID(PrefixDecision)
	undoID := GenerateID(PrefixDecision)
	pool.Exec(ctx,
		`INSERT INTO decisions (id, face_id, actor_user_id, action, person_id, note, created_at)
		 VALUES ($1, $2, $3, 'confirm', $4, $5, NOW() - INTERVAL '1 minute')`,
		confirmID, faceID, actorID, personID, "initial confirm",
	)
	pool.Exec(ctx,
		`INSERT INTO decisions (id, face_id, actor_user_id, action, undo_decision_id, note, created_at)
		 VALUES ($1, $2, $3, 'undo', $4, $5, NOW())`,
		undoID, faceID, actorID, confirmID, "audit undo",
	)

	faceAudit, err := NewDecisionStore(pool).ListByFace(ctx, faceID)
	if err != nil {
		t.Fatalf("list face audit: %v", err)
	}
	if len(faceAudit) != 2 {
		t.Fatalf("expected two face audit rows, got %d", len(faceAudit))
	}
	if faceAudit[1].UndoDecisionID == nil || *faceAudit[1].UndoDecisionID != confirmID {
		t.Fatalf("expected undoDecisionId %s, got %+v", confirmID, faceAudit[1].UndoDecisionID)
	}

	auditStore := NewAuditStore(pool)
	undone, _, err := auditStore.ListDecisions(ctx, AuditFilters{Flag: AuditFlagUndone})
	if err != nil {
		t.Fatalf("list undone audit: %v", err)
	}
	if len(undone) != 1 || undone[0].ID != confirmID || undone[0].SourceImageID != sourceID {
		t.Fatalf("unexpected undone audit rows: %+v", undone)
	}

	undoEvents, _, err := auditStore.ListDecisions(ctx, AuditFilters{Flag: AuditFlagUndoEvents})
	if err != nil {
		t.Fatalf("list undo events: %v", err)
	}
	if len(undoEvents) != 1 || undoEvents[0].UndoDecisionID == nil || *undoEvents[0].UndoDecisionID != confirmID {
		t.Fatalf("unexpected undo audit rows: %+v", undoEvents)
	}

	summary, err := auditStore.Summary(ctx, AuditFilters{ActorUserID: actorID})
	if err != nil {
		t.Fatalf("audit summary: %v", err)
	}
	if summary.TotalDecisions != 2 || summary.ConfirmCount != 1 || summary.UndoCount != 1 {
		t.Fatalf("unexpected audit summary: %+v", summary)
	}
	if len(summary.ByActor) != 1 || summary.ByActor[0].ActorUserID != actorID || summary.ByActor[0].DecisionCount != 2 {
		t.Fatalf("unexpected actor summary: %+v", summary.ByActor)
	}
}
