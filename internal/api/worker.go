package api

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/extractor"
	"face-biometrics-backend/internal/ingest"
	"face-biometrics-backend/internal/media"
)

type claimJobsRequest struct {
	Limit        int `json:"limit"`
	LeaseSeconds int `json:"leaseSeconds"`
}

type claimJobsResponse struct {
	Jobs []workerJobResponse `json:"jobs"`
}

type workerJobResponse struct {
	ID            string `json:"id"`
	SourceImageID string `json:"sourceImageId"`
	Filename      string `json:"filename"`
	ImageURL      string `json:"imageUrl"`
	Attempts      int    `json:"attempts"`
	LeaseUntil    string `json:"leaseUntil"`
}

type submitResultsRequest struct {
	Results []jobResultRequest `json:"results"`
}

type jobResultRequest struct {
	JobID    string             `json:"jobId"`
	Manifest extractor.Manifest `json:"manifest"`
}

type submitFailuresRequest struct {
	Failures []jobFailureRequest `json:"failures"`
}

type jobFailureRequest struct {
	JobID string `json:"jobId"`
	Error string `json:"error"`
}

type batchItemResponse struct {
	JobID   string `json:"jobId"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type batchResponse struct {
	Results []batchItemResponse `json:"results"`
}

type workerIngestResponse struct {
	Success       bool   `json:"success"`
	SourceImageID string `json:"sourceImageId"`
	FaceCount     int    `json:"faceCount"`
	Duplicate     bool   `json:"duplicate"`
}

func (s *Server) registerWorkerRoutes(r chi.Router) {
	r.Group(func(wr chi.Router) {
		wr.Use(s.requireWorkerAuth)
		wr.Post("/worker/jobs/claim", s.handleClaimWorkerJobs)
		wr.Get("/worker/jobs/{jobId}/image", s.handleWorkerJobImage)
		wr.Post("/worker/jobs/{jobId}/result", s.handleSubmitWorkerJobResult)
		wr.Post("/worker/jobs/results", s.handleSubmitWorkerResults)
		wr.Post("/worker/jobs/failures", s.handleSubmitWorkerFailures)
		wr.Post("/worker/ingest/result", s.handleSubmitWorkerIngestResult)
	})
}

func (s *Server) handleSubmitWorkerIngestResult(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(100 << 20); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	contentHash := strings.TrimSpace(r.FormValue("contentHash"))
	if contentHash == "" {
		s.respondError(w, http.StatusBadRequest, "missing contentHash")
		return
	}
	filename := strings.TrimSpace(r.FormValue("originalFilename"))
	if filename == "" {
		s.respondError(w, http.StatusBadRequest, "missing originalFilename")
		return
	}

	sourceStore := db.NewSourceImageStore(s.db)
	existing, err := sourceStore.GetByContentHash(r.Context(), contentHash)
	if err != nil {
		s.logger.Error("failed to check content hash", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to check content hash")
		return
	}
	if existing != nil {
		s.respondJSON(w, http.StatusOK, workerIngestResponse{Success: true, SourceImageID: existing.ID, Duplicate: true})
		return
	}

	manifestJSON := r.FormValue("manifest")
	if manifestJSON == "" {
		s.respondError(w, http.StatusBadRequest, "missing manifest")
		return
	}
	manifest, err := extractor.ParseManifest([]byte(manifestJSON))
	if err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(manifest.Images) != 1 {
		s.respondError(w, http.StatusBadRequest, "manifest must contain exactly one image")
		return
	}
	if err := validateWorkerResultUpload(r, manifest.Images[0]); err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	sourceID := db.GenerateID(db.PrefixSource)
	assets, err := s.saveWorkerIngestAssets(r, sourceID)
	if err != nil {
		s.logger.Error("failed to save worker ingest assets", "error", err)
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	storedPath := ""
	if assets.DisplayPath != nil {
		storedPath = *assets.DisplayPath
	}

	err = ingest.NewService(s.db).ProcessDirect(r.Context(), ingest.DirectIngestInput{
		SourceImageID:    sourceID,
		OriginalFilename: filename,
		StoredPath:       storedPath,
		ContentHash:      contentHash,
		Image:            manifest.Images[0],
		Assets:           assets,
	})
	if err != nil {
		s.respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	s.respondJSON(w, http.StatusOK, workerIngestResponse{Success: true, SourceImageID: sourceID, FaceCount: manifest.Images[0].FaceCount})
}

func (s *Server) handleSubmitWorkerJobResult(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	if err := r.ParseMultipartForm(100 << 20); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	manifestJSON := r.FormValue("manifest")
	if manifestJSON == "" {
		s.respondError(w, http.StatusBadRequest, "missing manifest")
		return
	}
	manifest, err := extractor.ParseManifest([]byte(manifestJSON))
	if err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(manifest.Images) != 1 {
		s.respondError(w, http.StatusBadRequest, "manifest must contain exactly one image")
		return
	}
	if err := validateWorkerResultUpload(r, manifest.Images[0]); err != nil {
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	job, err := db.NewExtractionJobStore(s.db).GetClaimedImage(r.Context(), jobID)
	if err != nil {
		s.logger.Error("failed to load claimed job", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to load job")
		return
	}
	if job == nil {
		s.respondError(w, http.StatusNotFound, "job not found")
		return
	}

	assets, err := s.saveWorkerAssets(r, job)
	if err != nil {
		s.logger.Error("failed to save worker assets", "error", err)
		s.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := ingest.NewService(s.db).ProcessJob(r.Context(), jobID, manifest.Images[0], assets); err != nil {
		s.respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	s.respondJSON(w, http.StatusOK, batchItemResponse{JobID: jobID, Success: true})
}

func validateWorkerResultUpload(r *http.Request, image extractor.ImageRecord) error {
	if image.Status != "ok" {
		return fmt.Errorf("manifest image status must be ok")
	}
	if image.FaceCount != len(image.Faces) {
		return fmt.Errorf("manifest face_count does not match faces length")
	}
	if err := requireMultipartFileCount(r, "displayImage", 1); err != nil {
		return err
	}
	if err := requireMultipartFileCount(r, "thumbnail", 1); err != nil {
		return err
	}
	for i := range image.Faces {
		if err := requireMultipartFileCount(r, "faceCrop_"+strconv.Itoa(i), 1); err != nil {
			return err
		}
	}
	for field := range r.MultipartForm.File {
		if !strings.HasPrefix(field, "faceCrop_") {
			continue
		}
		index, err := strconv.Atoi(strings.TrimPrefix(field, "faceCrop_"))
		if err != nil || index < 0 || index >= len(image.Faces) {
			return fmt.Errorf("unexpected face crop field: %s", field)
		}
	}
	return nil
}

func requireMultipartFileCount(r *http.Request, field string, count int) error {
	if r.MultipartForm == nil {
		return fmt.Errorf("missing multipart form")
	}
	files := r.MultipartForm.File[field]
	if len(files) != count {
		return fmt.Errorf("%s must contain exactly %d file(s)", field, count)
	}
	return nil
}

func (s *Server) saveWorkerAssets(r *http.Request, job *db.ClaimedExtractionJob) (ingest.JobAssets, error) {
	store := media.NewStore(s.cfg.PhotosDir)
	assets := ingest.JobAssets{}

	if path, err := saveMultipartDerivative(r, store, "displayImage", media.SourceDerivativePath(job.StoredPath, "_display")); err != nil {
		return assets, err
	} else {
		assets.DisplayPath = path
	}
	if path, err := saveMultipartDerivative(r, store, "thumbnail", media.SourceDerivativePath(job.StoredPath, "_thumb")); err != nil {
		return assets, err
	} else {
		assets.ThumbnailPath = path
	}

	for i := 0; ; i++ {
		field := "faceCrop_" + strconv.Itoa(i)
		path, err := saveMultipartDerivative(r, store, field, media.CropDerivativePath(fmt.Sprintf("%s_%d", job.ID, i)))
		if err == errMissingMultipartFile {
			break
		}
		if err != nil {
			return assets, err
		}
		if path != nil {
			assets.CropPaths = append(assets.CropPaths, *path)
		}
	}

	return assets, nil
}

func (s *Server) saveWorkerIngestAssets(r *http.Request, sourceID string) (ingest.JobAssets, error) {
	store := media.NewStore(s.cfg.PhotosDir)
	assets := ingest.JobAssets{}
	basePath := media.SourceDerivativePath("source/worker-local/"+sourceID+".jpg", "")

	if path, err := saveMultipartDerivative(r, store, "displayImage", media.SourceDerivativePath(basePath, "_display")); err != nil {
		return assets, err
	} else {
		assets.DisplayPath = path
	}
	if path, err := saveMultipartDerivative(r, store, "thumbnail", media.SourceDerivativePath(basePath, "_thumb")); err != nil {
		return assets, err
	} else {
		assets.ThumbnailPath = path
	}

	for i := 0; ; i++ {
		field := "faceCrop_" + strconv.Itoa(i)
		path, err := saveMultipartDerivative(r, store, field, media.CropDerivativePath(fmt.Sprintf("%s_%d", sourceID, i)))
		if err == errMissingMultipartFile {
			break
		}
		if err != nil {
			return assets, err
		}
		if path != nil {
			assets.CropPaths = append(assets.CropPaths, *path)
		}
	}

	return assets, nil
}

func (s *Server) requireWorkerAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.WorkerToken)) != 1 {
			s.respondError(w, http.StatusUnauthorized, "unauthorized worker")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleClaimWorkerJobs(w http.ResponseWriter, r *http.Request) {
	var req claimJobsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	lease := time.Duration(req.LeaseSeconds) * time.Second
	jobs, err := db.NewExtractionJobStore(s.db).ClaimAvailable(r.Context(), req.Limit, lease)
	if err != nil {
		s.logger.Error("failed to claim worker jobs", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to claim jobs")
		return
	}

	items := make([]workerJobResponse, len(jobs))
	for i, job := range jobs {
		items[i] = workerJobResponse{
			ID:            job.ID,
			SourceImageID: job.SourceImageID,
			Filename:      job.OriginalFilename,
			ImageURL:      fmt.Sprintf("/api/worker/jobs/%s/image", job.ID),
			Attempts:      job.Attempts,
			LeaseUntil:    job.LeaseUntil.Format(time.RFC3339),
		}
	}

	s.respondJSON(w, http.StatusOK, claimJobsResponse{Jobs: items})
}

func (s *Server) handleWorkerJobImage(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	job, err := db.NewExtractionJobStore(s.db).GetClaimedImage(r.Context(), jobID)
	if err != nil {
		s.logger.Error("failed to get worker job image", "error", err)
		s.respondError(w, http.StatusInternalServerError, "failed to get job image")
		return
	}
	if job == nil {
		s.respondError(w, http.StatusNotFound, "job not found")
		return
	}

	store := media.NewStore(s.cfg.PhotosDir)
	s.serveImageFile(w, r, store.FilePath(job.StoredPath))
}

func (s *Server) handleSubmitWorkerResults(w http.ResponseWriter, r *http.Request) {
	var req submitResultsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	service := ingest.NewService(s.db)
	items := []batchItemResponse{}
	for _, result := range req.Results {
		item := batchItemResponse{JobID: result.JobID, Success: true}
		if len(result.Manifest.Images) != 1 {
			item.Success = false
			item.Error = "manifest must contain exactly one image"
			_ = db.NewExtractionJobStore(s.db).MarkFailed(r.Context(), result.JobID, item.Error)
		} else if result.Manifest.SchemaVersion != 1 {
			item.Success = false
			item.Error = "unsupported manifest schema_version"
			_ = db.NewExtractionJobStore(s.db).MarkFailed(r.Context(), result.JobID, item.Error)
		} else if err := service.ProcessJob(r.Context(), result.JobID, result.Manifest.Images[0], ingest.JobAssets{}); err != nil {
			item.Success = false
			item.Error = err.Error()
			_ = db.NewExtractionJobStore(s.db).MarkFailed(r.Context(), result.JobID, item.Error)
		}
		items = append(items, item)
	}

	s.respondJSON(w, http.StatusOK, batchResponse{Results: items})
}

var errMissingMultipartFile = fmt.Errorf("missing multipart file")

func saveMultipartDerivative(r *http.Request, store *media.Store, field, relativePath string) (*string, error) {
	file, _, err := r.FormFile(field)
	if err != nil {
		if err == http.ErrMissingFile {
			return nil, errMissingMultipartFile
		}
		return nil, fmt.Errorf("failed to read %s: %w", field, err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", field, err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%s is empty", field)
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("%s must be a valid JPEG image: %w", field, err)
	}

	saved, err := store.SaveDerivative(relativePath, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return &saved, nil
}

func (s *Server) handleSubmitWorkerFailures(w http.ResponseWriter, r *http.Request) {
	var req submitFailuresRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	store := db.NewExtractionJobStore(s.db)
	items := []batchItemResponse{}
	for _, failure := range req.Failures {
		item := batchItemResponse{JobID: failure.JobID, Success: true}
		if err := store.MarkFailed(r.Context(), failure.JobID, failure.Error); err != nil {
			item.Success = false
			item.Error = err.Error()
		}
		items = append(items, item)
	}

	s.respondJSON(w, http.StatusOK, batchResponse{Results: items})
}
