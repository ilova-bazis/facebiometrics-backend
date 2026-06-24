package derivatives

import (
	"image"
	"image/color"
	"testing"
)

func TestCropFacePreservesAspectRatio(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			img.Set(x, y, color.White)
		}
	}

	crop, err := cropFace(img, []float64{100, 80, 220, 320}, 0)
	if err != nil {
		t.Fatalf("crop face: %v", err)
	}

	bounds := crop.Bounds()
	if bounds.Dx() != 120 || bounds.Dy() != 240 {
		t.Fatalf("expected portrait crop 120x240, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestCropFaceClampsToImageBounds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	crop, err := cropFace(img, []float64{0, 0, 30, 50}, 0.5)
	if err != nil {
		t.Fatalf("crop face: %v", err)
	}

	bounds := crop.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 || bounds.Dx() > 100 || bounds.Dy() > 100 {
		t.Fatalf("crop should be clamped within image, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestResizeFitPreservesAspectRatio(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	resized := resizeFit(img, 100)
	bounds := resized.Bounds()
	if bounds.Dx() != 100 || bounds.Dy() != 50 {
		t.Fatalf("expected 100x50, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}
