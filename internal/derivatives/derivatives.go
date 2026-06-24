package derivatives

import (
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"

	"face-biometrics-backend/internal/extractor"
)

// Config controls generated web image derivatives.
type Config struct {
	DisplayMaxDim  int
	ThumbMaxDim    int
	FaceCropMaxDim int
	JPEGQuality    int
}

// Files contains derivative file paths generated for one source image.
type Files struct {
	DisplayPath string
	ThumbPath   string
	CropPaths   []string
}

// Generate creates display, thumbnail, and per-face crop JPEGs.
func Generate(sourcePath string, record extractor.ImageRecord, outputDir string, cfg Config) (Files, error) {
	img, err := decode(sourcePath)
	if err != nil {
		return Files{}, err
	}

	quality := cfg.JPEGQuality
	if quality <= 0 || quality > 100 {
		quality = 82
	}
	if cfg.DisplayMaxDim <= 0 {
		cfg.DisplayMaxDim = 1600
	}
	if cfg.ThumbMaxDim <= 0 {
		cfg.ThumbMaxDim = 360
	}
	if cfg.FaceCropMaxDim <= 0 {
		cfg.FaceCropMaxDim = 480
	}

	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return Files{}, fmt.Errorf("create derivative dir: %w", err)
	}

	base := filepath.Join(outputDir, trimExt(filepath.Base(sourcePath)))
	files := Files{
		DisplayPath: base + "_display.jpg",
		ThumbPath:   base + "_thumb.jpg",
		CropPaths:   make([]string, 0, len(record.Faces)),
	}

	if err := encodeJPEG(files.DisplayPath, resizeFit(img, cfg.DisplayMaxDim), quality); err != nil {
		return Files{}, err
	}
	if err := encodeJPEG(files.ThumbPath, resizeFit(img, cfg.ThumbMaxDim), min(quality, 78)); err != nil {
		return Files{}, err
	}

	for i, face := range record.Faces {
		crop, err := cropFace(img, face.BBox, 0.20)
		if err != nil {
			return Files{}, err
		}
		path := fmt.Sprintf("%s_crop_%d.jpg", base, i)
		if err := encodeJPEG(path, resizeFit(crop, cfg.FaceCropMaxDim), quality); err != nil {
			return Files{}, err
		}
		files.CropPaths = append(files.CropPaths, path)
	}

	return files, nil
}

func decode(path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	img, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	return img, nil
}

func resizeFit(src image.Image, maxDim int) image.Image {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if maxDim <= 0 || (w <= maxDim && h <= maxDim) {
		return src
	}

	scale := float64(maxDim) / float64(max(w, h))
	dw := max(1, int(math.Round(float64(w)*scale)))
	dh := max(1, int(math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))

	for y := 0; y < dh; y++ {
		sy := bounds.Min.Y + min(h-1, int(float64(y)/scale))
		for x := 0; x < dw; x++ {
			sx := bounds.Min.X + min(w-1, int(float64(x)/scale))
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func cropFace(src image.Image, bbox []float64, padding float64) (image.Image, error) {
	if len(bbox) != 4 {
		return nil, fmt.Errorf("invalid bbox length: %d", len(bbox))
	}
	bounds := src.Bounds()
	w := bbox[2] - bbox[0]
	h := bbox[3] - bbox[1]
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid bbox: %v", bbox)
	}

	padX := w * padding
	padY := h * padding
	x1 := clampInt(int(math.Floor(bbox[0]-padX)), bounds.Min.X, bounds.Max.X-1)
	y1 := clampInt(int(math.Floor(bbox[1]-padY)), bounds.Min.Y, bounds.Max.Y-1)
	x2 := clampInt(int(math.Ceil(bbox[2]+padX)), x1+1, bounds.Max.X)
	y2 := clampInt(int(math.Ceil(bbox[3]+padY)), y1+1, bounds.Max.Y)

	rect := image.Rect(0, 0, x2-x1, y2-y1)
	dst := image.NewRGBA(rect)
	draw.Draw(dst, rect, src, image.Point{X: x1, Y: y1}, draw.Src)
	return dst, nil
}

func encodeJPEG(path string, img image.Image, quality int) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return jpeg.Encode(file, img, &jpeg.Options{Quality: quality})
}

func trimExt(name string) string {
	ext := filepath.Ext(name)
	return name[:len(name)-len(ext)]
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
