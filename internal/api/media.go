package api

import (
	"fmt"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
	"face-biometrics-backend/internal/media"
)

type uploadResponse struct {
	Success       bool   `json:"success"`
	Filename      string `json:"filename"`
	SourceImageID string `json:"sourceImageId"`
	JobID         string `json:"jobId"`
	Status        string `json:"status"`
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(media.MaxUploadSize); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		s.respondError(w, http.StatusBadRequest, "missing file field")
		return
	}
	defer file.Close()

	sourceID := db.GenerateID(db.PrefixSource)
	jobID := db.GenerateID(db.PrefixJob)
	store := media.NewStore(s.cfg.PhotosDir)
	storedPath, err := store.SaveSource(sourceID, header.Filename, file)
	if err != nil {
		s.logger.Error("failed to save upload", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to save upload")
		return
	}

	source := &domain.SourceImage{
		ID:                sourceID,
		OriginalFilename:  header.Filename,
		StoredPath:        storedPath,
		IngestSource:      "browser_upload",
		OriginalAvailable: true,
		Width:             0,
		Height:            0,
	}
	if err := db.NewSourceImageStore(s.db).Create(r.Context(), source); err != nil {
		s.logger.Error("failed to create source image", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to create source image")
		return
	}

	job := &domain.ExtractionJob{ID: jobID, SourceImageID: sourceID}
	if err := db.NewExtractionJobStore(s.db).Create(r.Context(), job); err != nil {
		s.logger.Error("failed to create extraction job", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to create extraction job")
		return
	}

	s.respondJSON(w, http.StatusOK, uploadResponse{
		Success:       true,
		Filename:      header.Filename,
		SourceImageID: sourceID,
		JobID:         jobID,
		Status:        string(domain.ExtractionJobPending),
	})
}

func (s *Server) handleServeSourceImage(w http.ResponseWriter, r *http.Request) {
	s.serveSourceImageVariant(w, r, "display")
}

func (s *Server) handleServeOriginalSourceImage(w http.ResponseWriter, r *http.Request) {
	s.serveSourceImageVariant(w, r, "original")
}

func (s *Server) handleServeSourceThumbnail(w http.ResponseWriter, r *http.Request) {
	s.serveSourceImageVariant(w, r, "thumbnail")
}

func (s *Server) serveSourceImageVariant(w http.ResponseWriter, r *http.Request, variant string) {
	id := chi.URLParam(r, "sourceImageId")

	img, err := db.NewSourceImageStore(s.db).GetByID(r.Context(), id)
	if err != nil {
		s.logger.Error("failed to get source image", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get source image")
		return
	}
	if img == nil {
		s.respondError(w, http.StatusNotFound, "source image not found")
		return
	}

	store := media.NewStore(s.cfg.PhotosDir)
	relPath := img.StoredPath
	switch variant {
	case "display":
		if img.DisplayPath != nil {
			relPath = *img.DisplayPath
		}
	case "original":
		if !img.OriginalAvailable {
			s.respondError(w, http.StatusNotFound, "original image not available")
			return
		}
	case "thumbnail":
		if img.ThumbnailPath == nil {
			s.respondError(w, http.StatusNotFound, "source thumbnail not found")
			return
		}
		relPath = *img.ThumbnailPath
	}
	path := store.FilePath(relPath)

	s.serveImageFile(w, r, path)
}

func (s *Server) handleServeReferenceImage(w http.ResponseWriter, r *http.Request) {
	personID := chi.URLParam(r, "personId")
	referenceID := chi.URLParam(r, "referenceId")

	var sourcePath string
	var cropPath *string
	err := s.db.QueryRow(r.Context(),
		`SELECT si.stored_path, fd.crop_path
		 FROM reference_faces rf
		 JOIN face_detections fd ON fd.id = rf.face_id
		 JOIN source_images si ON si.id = fd.source_image_id
		 WHERE rf.id = $1 AND rf.person_id = $2`,
		referenceID, personID,
	).Scan(&sourcePath, &cropPath)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "reference not found")
		return
	}

	store := media.NewStore(s.cfg.PhotosDir)
	if cropPath != nil {
		s.serveImageFile(w, r, store.FilePath(*cropPath))
		return
	}
	s.serveImageFile(w, r, store.FilePath(sourcePath))
}

func (s *Server) handleServeFaceCrop(w http.ResponseWriter, r *http.Request) {
	faceID := chi.URLParam(r, "faceId")

	var cropPath string
	err := s.db.QueryRow(r.Context(),
		`SELECT crop_path FROM face_detections WHERE id = $1 AND crop_path IS NOT NULL`,
		faceID,
	).Scan(&cropPath)
	if err != nil {
		s.respondError(w, http.StatusNotFound, "face crop not found")
		return
	}

	store := media.NewStore(s.cfg.PhotosDir)
	s.serveImageFile(w, r, store.FilePath(cropPath))
}

func (s *Server) serveImageFile(w http.ResponseWriter, r *http.Request, path string) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			s.respondError(w, http.StatusNotFound, "image not found")
			return
		}
		s.respondError(w, http.StatusInternalServerError, "failed to read image")
		return
	}

	// Conservative caching for sensitive biometric content.
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Type", media.ContentType(path))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))

	http.ServeFile(w, r, path)
}

// registerMediaRoutes adds media routes. It is called from routes() in server.go.
func (s *Server) registerMediaRoutes(r chi.Router) {
	r.With(s.requireAuth).Get("/media/source-images/{sourceImageId}", s.handleServeSourceImage)
	r.With(s.requireAuth).Get("/media/source-images/{sourceImageId}/original", s.handleServeOriginalSourceImage)
	r.With(s.requireAuth).Get("/media/source-images/{sourceImageId}/thumbnail", s.handleServeSourceThumbnail)
	r.With(s.requireAuth).Get("/media/faces/{faceId}/crop", s.handleServeFaceCrop)
	r.With(s.requireAuth).Get("/media/people/{personId}/reference/{referenceId}", s.handleServeReferenceImage)

	r.Group(func(pr chi.Router) {
		pr.Use(s.requireAuth)
		pr.Use(s.csrfMiddleware)
		pr.Post("/media/upload", s.handleUpload)
	})
}

// sourceImageURL returns the API URL for a source image.
func sourceImageURL(id string) string {
	return fmt.Sprintf("/api/media/source-images/%s", id)
}

// referenceImageURL returns the API URL for a reference image.
func referenceImageURL(personID, referenceID string) string {
	return fmt.Sprintf("/api/media/people/%s/reference/%s", personID, referenceID)
}
