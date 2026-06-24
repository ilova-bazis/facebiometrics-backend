package media

import (
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxUploadSize = 50 << 20 // 50 MB

// Store handles filesystem operations for photos.
type Store struct {
	photosDir string
}

// NewStore creates a new media store.
func NewStore(photosDir string) *Store {
	return &Store{photosDir: photosDir}
}

// IncomingPath returns the directory where uploaded files are staged.
func (s *Store) IncomingPath() string {
	return filepath.Join(s.photosDir, "incoming")
}

// SourcePath returns the directory where processed source images are stored.
func (s *Store) SourcePath() string {
	now := time.Now().UTC()
	return filepath.Join(s.photosDir, "source",
		fmt.Sprintf("%04d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
	)
}

// PeoplePath returns the directory for a given person.
func (s *Store) PeoplePath(personID string) string {
	return filepath.Join(s.photosDir, "people", personID)
}

// CropsPath returns the date-sharded face crop directory.
func (s *Store) CropsPath() string {
	now := time.Now().UTC()
	return filepath.Join(s.photosDir, "crops",
		fmt.Sprintf("%04d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
	)
}

// SaveUpload writes an uploaded file to the incoming directory.
func (s *Store) SaveUpload(filename string, reader io.Reader) (string, error) {
	if err := os.MkdirAll(s.IncomingPath(), 0755); err != nil {
		return "", fmt.Errorf("failed to create incoming directory: %w", err)
	}

	destPath := filepath.Join(s.IncomingPath(), sanitizeFilename(filename))
	out, err := os.Create(destPath)
	if err != nil {
		return "", fmt.Errorf("failed to create upload file: %w", err)
	}
	defer out.Close()

	if _, err := io.Copy(out, reader); err != nil {
		return "", fmt.Errorf("failed to write upload file: %w", err)
	}

	return destPath, nil
}

// SaveSource writes an uploaded source image directly to the date-sharded source directory.
func (s *Store) SaveSource(sourceImageID, filename string, reader io.Reader) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" {
		ext = ".jpg"
	}

	destDir := s.SourcePath()
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create source directory: %w", err)
	}

	destPath := filepath.Join(destDir, sourceImageID+ext)
	out, err := os.Create(destPath)
	if err != nil {
		return "", fmt.Errorf("failed to create source file: %w", err)
	}
	defer out.Close()

	if _, err := io.Copy(out, reader); err != nil {
		return "", fmt.Errorf("failed to write source file: %w", err)
	}

	relPath, err := filepath.Rel(s.photosDir, destPath)
	if err != nil {
		return "", fmt.Errorf("failed to compute relative path: %w", err)
	}

	return relPath, nil
}

// SaveDerivative writes a derivative image under photosDir and returns its relative path.
func (s *Store) SaveDerivative(relativePath string, reader io.Reader) (string, error) {
	destPath := filepath.Join(s.photosDir, relativePath)
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return "", fmt.Errorf("failed to create derivative directory: %w", err)
	}

	out, err := os.Create(destPath)
	if err != nil {
		return "", fmt.Errorf("failed to create derivative file: %w", err)
	}
	defer out.Close()

	if _, err := io.Copy(out, reader); err != nil {
		return "", fmt.Errorf("failed to write derivative file: %w", err)
	}

	return relativePath, nil
}

// SourceDerivativePath returns a relative path next to a source image.
func SourceDerivativePath(sourcePath, suffix string) string {
	ext := filepath.Ext(sourcePath)
	base := strings.TrimSuffix(sourcePath, ext)
	return base + suffix + ".jpg"
}

// CropDerivativePath returns a relative path for a face crop.
func CropDerivativePath(faceID string) string {
	now := time.Now().UTC()
	return filepath.Join("crops",
		fmt.Sprintf("%04d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
		faceID+".jpg",
	)
}

// MoveToSource moves a file from incoming to the date-sharded source directory.
func (s *Store) MoveToSource(sourceImageID, incomingPath string) (string, error) {
	ext := strings.ToLower(filepath.Ext(incomingPath))
	if ext == "" {
		ext = ".jpg"
	}

	destDir := s.SourcePath()
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create source directory: %w", err)
	}

	destPath := filepath.Join(destDir, sourceImageID+ext)
	if err := os.Rename(incomingPath, destPath); err != nil {
		return "", fmt.Errorf("failed to move source image: %w", err)
	}

	relPath, err := filepath.Rel(s.photosDir, destPath)
	if err != nil {
		return "", fmt.Errorf("failed to compute relative path: %w", err)
	}

	return relPath, nil
}

// FilePath returns the absolute path for a stored relative path.
func (s *Store) FilePath(relativePath string) string {
	return filepath.Join(s.photosDir, relativePath)
}

// ContentType guesses the MIME type from a file extension.
func ContentType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	ct := mime.TypeByExtension(ext)
	if ct == "" {
		return "application/octet-stream"
	}
	return ct
}

func sanitizeFilename(name string) string {
	name = filepath.Base(name)
	name = strings.ReplaceAll(name, "..", "")
	name = strings.ReplaceAll(name, string(filepath.Separator), "")
	if name == "" {
		name = "upload"
	}
	return name
}
