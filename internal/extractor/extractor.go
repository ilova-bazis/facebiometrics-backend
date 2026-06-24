package extractor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strings"
)

// Face is a normalized face extracted from a faceextract manifest.
type Face struct {
	BoundingBox struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	} `json:"boundingBox"`
	Confidence   float64   `json:"confidence"`
	QualityScore float64   `json:"qualityScore"`
	Pose         string    `json:"pose"`
	Embedding    []float32 `json:"embedding"`
	EmbeddingDim int       `json:"embeddingDim"`
	Norm         string    `json:"norm"`
}

// Result is a normalized single-image extraction result.
type Result struct {
	Filename           string `json:"filename"`
	Status             string `json:"status"`
	Error              string `json:"error,omitempty"`
	ImageWidth         int    `json:"imageWidth"`
	ImageHeight        int    `json:"imageHeight"`
	Model              string `json:"model"`
	ModelPack          string `json:"modelPack"`
	Detector           string `json:"detector"`
	Embedder           string `json:"embedder"`
	InsightfaceVersion string `json:"insightfaceVersion"`
	Faces              []Face `json:"faces"`
}

// Manifest is the schema-versioned faceextract output envelope.
type Manifest struct {
	SchemaVersion int           `json:"schema_version"`
	ImageCount    int           `json:"image_count"`
	OKCount       int           `json:"ok_count"`
	FailedCount   int           `json:"failed_count"`
	TotalFaces    int           `json:"total_faces"`
	Images        []ImageRecord `json:"images"`
}

// ImageRecord is one per-image faceextract output record.
type ImageRecord struct {
	Source             string       `json:"source"`
	Status             string       `json:"status"`
	ImageSize          []int        `json:"image_size"`
	Model              string       `json:"model"`
	ModelPack          string       `json:"model_pack"`
	Detector           string       `json:"detector"`
	Embedder           string       `json:"embedder"`
	EmbeddingDim       int          `json:"embedding_dim"`
	InsightfaceVersion string       `json:"insightface_version"`
	FaceCount          int          `json:"face_count"`
	Faces              []FaceRecord `json:"faces"`
	Error              string       `json:"error"`
}

// FaceRecord is one per-face faceextract output record.
type FaceRecord struct {
	BBox         []float64   `json:"bbox"`
	DetScore     float64     `json:"det_score"`
	Landmarks    [][]float64 `json:"landmarks"`
	FaceSizePx   int         `json:"face_size_px"`
	Embedding    []float32   `json:"embedding"`
	EmbeddingDim int         `json:"embedding_dim"`
	Norm         string      `json:"norm"`
}

// Run invokes faceextract for input and parses its manifest output.
func Run(command, input string) (*Manifest, error) {
	cmd := exec.Command(command, input, "--manifest", "-", "--format", "json", "--quiet")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() != 1 {
				return nil, fmt.Errorf("extractor failed: %s: %w", strings.TrimSpace(stderr.String()), err)
			}
		} else {
			return nil, fmt.Errorf("failed to run extractor: %w", err)
		}
	}

	if stdout.Len() == 0 {
		return nil, fmt.Errorf("extractor produced no output: %s", strings.TrimSpace(stderr.String()))
	}

	return ParseManifest(stdout.Bytes())
}

// ParseManifest parses and validates a faceextract manifest envelope.
func ParseManifest(data []byte) (*Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("failed to parse extractor output: %w", err)
	}
	if manifest.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported extractor schema_version: %d", manifest.SchemaVersion)
	}
	return &manifest, nil
}

// NormalizeImageRecord validates and normalizes a single image record.
func NormalizeImageRecord(image ImageRecord, fallbackFilename string) (*Result, error) {
	result := &Result{
		Filename:           image.Source,
		Status:             image.Status,
		Error:              image.Error,
		Model:              image.Model,
		ModelPack:          image.ModelPack,
		Detector:           image.Detector,
		Embedder:           image.Embedder,
		InsightfaceVersion: image.InsightfaceVersion,
		Faces:              make([]Face, 0, len(image.Faces)),
	}

	if result.Filename == "" {
		result.Filename = fallbackFilename
	}
	if len(image.ImageSize) == 2 {
		result.ImageWidth = image.ImageSize[0]
		result.ImageHeight = image.ImageSize[1]
	}

	for _, face := range image.Faces {
		if len(face.BBox) != 4 {
			return nil, fmt.Errorf("invalid face bbox length: %d", len(face.BBox))
		}
		if face.EmbeddingDim != 512 {
			return nil, fmt.Errorf("unsupported embedding_dim: %d", face.EmbeddingDim)
		}
		if len(face.Embedding) != 512 {
			return nil, fmt.Errorf("unexpected embedding length: %d", len(face.Embedding))
		}

		normalized := Face{
			Confidence:   face.DetScore,
			QualityScore: float64(face.FaceSizePx),
			Pose:         "unknown",
			Embedding:    face.Embedding,
			EmbeddingDim: face.EmbeddingDim,
			Norm:         face.Norm,
		}
		normalized.BoundingBox.X = int(math.Round(face.BBox[0]))
		normalized.BoundingBox.Y = int(math.Round(face.BBox[1]))
		normalized.BoundingBox.Width = int(math.Round(face.BBox[2] - face.BBox[0]))
		normalized.BoundingBox.Height = int(math.Round(face.BBox[3] - face.BBox[1]))
		if normalized.BoundingBox.Width < 0 || normalized.BoundingBox.Height < 0 {
			return nil, fmt.Errorf("invalid face bbox coordinates: %v", face.BBox)
		}

		result.Faces = append(result.Faces, normalized)
	}

	return result, nil
}
