package domain

import (
	"time"

	"github.com/pgvector/pgvector-go"
)

// Role represents a user role.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleCurator  Role = "curator"
	RoleReviewer Role = "reviewer"
)

// User represents an authenticated user.
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	DisplayName  string    `json:"displayName"`
	Role         Role      `json:"role"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// BoundingBox represents a face bounding box in source-image pixel coordinates.
type BoundingBox struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// FaceStatus represents the review status of a face detection.
type FaceStatus string

const (
	FaceStatusUnreviewed FaceStatus = "unreviewed"
	FaceStatusConfirmed  FaceStatus = "confirmed"
	FaceStatusRejected   FaceStatus = "rejected"
	FaceStatusUnsure     FaceStatus = "unsure"
	FaceStatusBadCrop    FaceStatus = "bad_crop"
	FaceStatusDuplicate  FaceStatus = "duplicate"
)

// Pose represents the detected face pose.
type Pose string

const (
	PoseFrontal Pose = "frontal"
	PoseProfile Pose = "profile"
	PosePartial Pose = "partial"
	PoseUnknown Pose = "unknown"
)

// FaceDetection is the core contract shape returned by the API.
type FaceDetection struct {
	ID                   string      `json:"id"`
	SourceImageID        string      `json:"sourceImageId"`
	SourceImageURL       string      `json:"sourceImageUrl"`
	SourceThumbnailPath  *string     `json:"-"`
	SourceThumbnailURL   *string     `json:"sourceThumbnailUrl,omitempty"`
	FaceCropPath         *string     `json:"-"`
	FaceCropURL          *string     `json:"faceCropUrl,omitempty"`
	BoundingBox          BoundingBox `json:"boundingBox"`
	ImageWidth           int         `json:"imageWidth"`
	ImageHeight          int         `json:"imageHeight"`
	CapturedAt           *time.Time  `json:"capturedAt,omitempty"`
	Location             *string     `json:"location,omitempty"`
	Camera               *string     `json:"camera,omitempty"`
	Confidence           *float64    `json:"confidence,omitempty"`
	QualityScore         *float64    `json:"qualityScore,omitempty"`
	Pose                 Pose        `json:"pose,omitempty"`
	EmbeddingID          *string     `json:"embeddingId,omitempty"`
	Status               FaceStatus  `json:"status"`
	AssignedPersonID     *string     `json:"assignedPersonId,omitempty"`
	AssignedPersonName   *string     `json:"assignedPersonName,omitempty"`
	SuggestedPersonID    *string     `json:"suggestedPersonId,omitempty"`
	SuggestedPersonName  *string     `json:"suggestedPersonName,omitempty"`
	SuggestionConfidence *float64    `json:"suggestionConfidence,omitempty"`
	LockedByUserID       *string     `json:"lockedByUserId,omitempty"`
	LockedUntil          *time.Time  `json:"lockedUntil,omitempty"`
}

// SourceImage represents an uploaded/processed source photo.
type SourceImage struct {
	ID                string     `json:"id"`
	OriginalFilename  string     `json:"originalFilename"`
	StoredPath        string     `json:"storedPath"`
	DisplayPath       *string    `json:"displayPath,omitempty"`
	ThumbnailPath     *string    `json:"thumbnailPath,omitempty"`
	ContentHash       *string    `json:"contentHash,omitempty"`
	IngestSource      string     `json:"ingestSource"`
	OriginalAvailable bool       `json:"originalAvailable"`
	Width             int        `json:"width"`
	Height            int        `json:"height"`
	CapturedAt        *time.Time `json:"capturedAt,omitempty"`
	Location          string     `json:"location,omitempty"`
	Camera            string     `json:"camera,omitempty"`
	ProcessedAt       *time.Time `json:"processedAt,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
}

// Embedding represents a face embedding vector.
type Embedding struct {
	ID                 string           `json:"id"`
	FaceID             string           `json:"faceId"`
	Vector             *pgvector.Vector `json:"-"`
	Model              *string          `json:"model,omitempty"`
	ModelPack          *string          `json:"modelPack,omitempty"`
	Detector           *string          `json:"detector,omitempty"`
	Embedder           *string          `json:"embedder,omitempty"`
	InsightfaceVersion *string          `json:"insightfaceVersion,omitempty"`
	Norm               *string          `json:"norm,omitempty"`
	CreatedAt          time.Time        `json:"createdAt"`
}

// Person represents a curated person.
type Person struct {
	ID               string    `json:"id"`
	FirstName        string    `json:"firstName"`
	MiddleName       *string   `json:"middleName,omitempty"`
	LastName         string    `json:"lastName"`
	DisplayName      string    `json:"displayName"`
	Aliases          []string  `json:"aliases"`
	ExternalID       *string   `json:"externalId,omitempty"`
	Notes            *string   `json:"notes,omitempty"`
	PrimaryImageURL  *string   `json:"primaryImageUrl,omitempty"`
	ReferenceFaceIDs []string  `json:"referenceFaceIds,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// Candidate represents a person candidate for a face.
type Candidate struct {
	PersonID           string     `json:"personId"`
	DisplayName        string     `json:"displayName"`
	Confidence         float64    `json:"confidence"`
	ReferenceImageURLs []string   `json:"referenceImageUrls"`
	IndexedPhotoCount  int        `json:"indexedPhotoCount"`
	LastSeenAt         *time.Time `json:"lastSeenAt,omitempty"`
}

// DecisionAction represents the type of curation decision.
type DecisionAction string

const (
	DecisionActionConfirm          DecisionAction = "confirm"
	DecisionActionRejectSuggestion DecisionAction = "reject_suggestion"
	DecisionActionAssignPerson     DecisionAction = "assign_person"
	DecisionActionMarkUnsure       DecisionAction = "mark_unsure"
	DecisionActionMarkBadCrop      DecisionAction = "mark_bad_crop"
	DecisionActionMarkDuplicate    DecisionAction = "mark_duplicate"
	DecisionActionUndo             DecisionAction = "undo"
)

// Decision represents an append-only audit event.
type Decision struct {
	ID               string         `json:"id"`
	ActorUserID      string         `json:"actorUserId"`
	ActorDisplayName string         `json:"actorDisplayName"`
	FaceID           string         `json:"faceId"`
	Action           DecisionAction `json:"action"`
	PersonID         *string        `json:"personId,omitempty"`
	PersonName       *string        `json:"personName,omitempty"`
	UndoDecisionID   *string        `json:"undoDecisionId,omitempty"`
	Note             *string        `json:"note,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
}

// AuditDecision is a globally queryable decision audit row.
type AuditDecision struct {
	ID               string         `json:"id"`
	FaceID           string         `json:"faceId"`
	SourceImageID    string         `json:"sourceImageId"`
	ActorUserID      string         `json:"actorUserId"`
	ActorDisplayName string         `json:"actorDisplayName"`
	Action           DecisionAction `json:"action"`
	PersonID         *string        `json:"personId,omitempty"`
	PersonName       *string        `json:"personName,omitempty"`
	UndoDecisionID   *string        `json:"undoDecisionId,omitempty"`
	Note             *string        `json:"note,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
}

// AuditActorSummary aggregates decision activity for one actor.
type AuditActorSummary struct {
	ActorUserID      string `json:"actorUserId"`
	ActorDisplayName string `json:"actorDisplayName"`
	DecisionCount    int    `json:"decisionCount"`
	UndoCount        int    `json:"undoCount"`
	ConfirmCount     int    `json:"confirmCount"`
}

// AuditSummary aggregates decision activity for an audit window.
type AuditSummary struct {
	TotalDecisions    int                 `json:"totalDecisions"`
	ConfirmCount      int                 `json:"confirmCount"`
	AssignPersonCount int                 `json:"assignPersonCount"`
	UndoCount         int                 `json:"undoCount"`
	UnsureCount       int                 `json:"unsureCount"`
	BadCropCount      int                 `json:"badCropCount"`
	DuplicateCount    int                 `json:"duplicateCount"`
	ByActor           []AuditActorSummary `json:"byActor"`
}

// DecisionResult is returned after submitting a decision.
type DecisionResult struct {
	DecisionID       string     `json:"decisionId"`
	FaceID           string     `json:"faceId"`
	Status           FaceStatus `json:"status"`
	AssignedPersonID *string    `json:"assignedPersonId,omitempty"`
	AddedAsReference bool       `json:"addedAsReference"`
	NextFaceID       *string    `json:"nextFaceId,omitempty"`
}

// ReferenceFace links a confirmed face to a person as a reference.
type ReferenceFace struct {
	ID        string    `json:"id"`
	FaceID    string    `json:"faceId"`
	PersonID  string    `json:"personId"`
	IsPrimary bool      `json:"isPrimary"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ConfigEntry represents a runtime system configuration value.
type ConfigEntry struct {
	Key          string    `json:"key"`
	Value        string    `json:"value"`
	DefaultValue string    `json:"defaultValue"`
	Description  string    `json:"description"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// ExtractionJobStatus represents the processing state of a remote extraction job.
type ExtractionJobStatus string

const (
	ExtractionJobPending    ExtractionJobStatus = "pending"
	ExtractionJobProcessing ExtractionJobStatus = "processing"
	ExtractionJobProcessed  ExtractionJobStatus = "processed"
	ExtractionJobFailed     ExtractionJobStatus = "failed"
)

// ExtractionJob tracks worker extraction work for a source image.
type ExtractionJob struct {
	ID            string              `json:"id"`
	SourceImageID string              `json:"sourceImageId"`
	Status        ExtractionJobStatus `json:"status"`
	Attempts      int                 `json:"attempts"`
	LeaseUntil    *time.Time          `json:"leaseUntil,omitempty"`
	LastError     *string             `json:"lastError,omitempty"`
	CreatedAt     time.Time           `json:"createdAt"`
	UpdatedAt     time.Time           `json:"updatedAt"`
	ProcessedAt   *time.Time          `json:"processedAt,omitempty"`
}

// LockInfo represents a resource lock.
type LockInfo struct {
	ResourceType string    `json:"resourceType"`
	ResourceID   string    `json:"resourceId"`
	UserID       string    `json:"userId"`
	LockedAt     time.Time `json:"lockedAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}
