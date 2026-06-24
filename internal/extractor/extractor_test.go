package extractor

import "testing"

func TestNormalizeImageRecord(t *testing.T) {
	embedding := make([]float32, 512)
	record := ImageRecord{
		Source:             "photo.jpg",
		Status:             "ok",
		ImageSize:          []int{1280, 720},
		Model:              "antelopev2",
		ModelPack:          "antelopev2",
		Detector:           "RetinaFace-R50",
		Embedder:           "glintr100",
		InsightfaceVersion: "1.0.1",
		Faces: []FaceRecord{
			{
				BBox:         []float64{10.2, 20.6, 110.8, 221.1},
				DetScore:     0.91,
				FaceSizePx:   201,
				Embedding:    embedding,
				EmbeddingDim: 512,
				Norm:         "l2",
			},
		},
	}

	result, err := NormalizeImageRecord(record, "fallback.jpg")
	if err != nil {
		t.Fatalf("normalize image record: %v", err)
	}

	if result.Filename != "photo.jpg" || result.ImageWidth != 1280 || result.ImageHeight != 720 {
		t.Fatalf("unexpected image metadata: %+v", result)
	}
	if result.Model != "antelopev2" || result.InsightfaceVersion != "1.0.1" {
		t.Fatalf("unexpected provenance: %+v", result)
	}

	face := result.Faces[0]
	if face.BoundingBox.X != 10 || face.BoundingBox.Y != 21 || face.BoundingBox.Width != 101 || face.BoundingBox.Height != 201 {
		t.Fatalf("unexpected bounding box: %+v", face.BoundingBox)
	}
	if face.Confidence != 0.91 || face.QualityScore != 201 || face.Pose != "unknown" || face.Norm != "l2" {
		t.Fatalf("unexpected face metadata: %+v", face)
	}
}

func TestNormalizeImageRecordRejectsWrongEmbeddingLength(t *testing.T) {
	record := ImageRecord{
		Source:    "photo.jpg",
		Status:    "ok",
		ImageSize: []int{1280, 720},
		Faces: []FaceRecord{
			{
				BBox:         []float64{0, 0, 10, 10},
				Embedding:    []float32{1},
				EmbeddingDim: 512,
			},
		},
	}

	if _, err := NormalizeImageRecord(record, "fallback.jpg"); err == nil {
		t.Fatal("expected error")
	}
}
