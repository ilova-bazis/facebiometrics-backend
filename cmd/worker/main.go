package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"face-biometrics-backend/internal/derivatives"
	"face-biometrics-backend/internal/extractor"
)

type workerConfig struct {
	BackendURL     string
	WorkerToken    string
	ExtractorCmd   string
	PollInterval   time.Duration
	BatchSize      int
	LeaseSeconds   int
	TempDir        string
	LogLevel       string
	DisplayMaxDim  int
	ThumbMaxDim    int
	FaceCropMaxDim int
	JPEGQuality    int
}

type remoteWorker struct {
	cfg    workerConfig
	client *http.Client
	logger *slog.Logger
}

type claimRequest struct {
	Limit        int `json:"limit"`
	LeaseSeconds int `json:"leaseSeconds"`
}

type claimResponse struct {
	Jobs []workerJob `json:"jobs"`
}

type workerJob struct {
	ID            string `json:"id"`
	SourceImageID string `json:"sourceImageId"`
	Filename      string `json:"filename"`
	ImageURL      string `json:"imageUrl"`
	Attempts      int    `json:"attempts"`
	LeaseUntil    string `json:"leaseUntil"`
}

type submitResultsRequest struct {
	Results []jobResult `json:"results"`
}

type jobResult struct {
	JobID    string             `json:"jobId"`
	Manifest extractor.Manifest `json:"manifest"`
}

type submitFailuresRequest struct {
	Failures []jobFailure `json:"failures"`
}

type jobFailure struct {
	JobID string `json:"jobId"`
	Error string `json:"error"`
}

func main() {
	_ = godotenv.Load()
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))
	worker := &remoteWorker{
		cfg:    cfg,
		client: &http.Client{Timeout: 10 * time.Minute},
		logger: logger,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := worker.start(ctx); err != nil {
		logger.Error("worker stopped with error", "error", err)
		os.Exit(1)
	}
}

func (w *remoteWorker) start(ctx context.Context) error {
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()

	for {
		if err := w.runOnce(ctx); err != nil {
			w.logger.Error("worker cycle failed", "error", err)
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *remoteWorker) runOnce(ctx context.Context) error {
	jobs, err := w.claimJobs(ctx)
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		w.logger.Debug("no extraction jobs available")
		return nil
	}

	batchDir, err := os.MkdirTemp(w.cfg.TempDir, "face-worker-*")
	if err != nil {
		return fmt.Errorf("create batch temp dir: %w", err)
	}
	defer os.RemoveAll(batchDir)

	pathToJob := map[string]workerJob{}
	jobIDs := map[string]workerJob{}
	jobPaths := map[string]string{}
	for _, job := range jobs {
		path, err := w.downloadJobImage(ctx, batchDir, job)
		if err != nil {
			_ = w.submitFailures(ctx, []jobFailure{{JobID: job.ID, Error: err.Error()}})
			continue
		}
		pathToJob[filepath.Clean(path)] = job
		jobIDs[job.ID] = job
		jobPaths[job.ID] = path
	}
	if len(pathToJob) == 0 {
		return nil
	}

	manifest, err := extractor.Run(w.cfg.ExtractorCmd, batchDir)
	if err != nil {
		failures := make([]jobFailure, 0, len(pathToJob))
		for _, job := range pathToJob {
			failures = append(failures, jobFailure{JobID: job.ID, Error: err.Error()})
		}
		return w.submitFailures(ctx, failures)
	}

	failures := []jobFailure{}
	resultCount := 0
	seen := map[string]struct{}{}
	for _, image := range manifest.Images {
		jobID := strings.TrimSuffix(filepath.Base(image.Source), filepath.Ext(image.Source))
		job, ok := jobIDs[jobID]
		if !ok {
			w.logger.Warn("extractor returned unknown source", "source", image.Source)
			continue
		}
		seen[job.ID] = struct{}{}
		if image.Status == "failed" {
			failures = append(failures, jobFailure{JobID: job.ID, Error: image.Error})
			continue
		}

		derivativeFiles, err := derivatives.Generate(jobPaths[job.ID], image, filepath.Join(batchDir, "derivatives"), derivatives.Config{
			DisplayMaxDim:  w.cfg.DisplayMaxDim,
			ThumbMaxDim:    w.cfg.ThumbMaxDim,
			FaceCropMaxDim: w.cfg.FaceCropMaxDim,
			JPEGQuality:    w.cfg.JPEGQuality,
		})
		if err != nil {
			failures = append(failures, jobFailure{JobID: job.ID, Error: err.Error()})
			continue
		}

		oneImageManifest := extractor.Manifest{
			SchemaVersion: 1,
			ImageCount:    1,
			OKCount:       1,
			FailedCount:   0,
			TotalFaces:    image.FaceCount,
			Images:        []extractor.ImageRecord{image},
		}
		if err := w.submitJobResult(ctx, job.ID, oneImageManifest, derivativeFiles); err != nil {
			failures = append(failures, jobFailure{JobID: job.ID, Error: err.Error()})
			continue
		}
		resultCount++
	}
	for _, job := range jobIDs {
		if _, ok := seen[job.ID]; !ok {
			failures = append(failures, jobFailure{JobID: job.ID, Error: "extractor returned no result for job"})
		}
	}

	if len(failures) > 0 {
		if err := w.submitFailures(ctx, failures); err != nil {
			return err
		}
	}

	w.logger.Info("processed extraction batch", "claimed", len(jobs), "results", resultCount, "failures", len(failures))
	return nil
}

func (w *remoteWorker) claimJobs(ctx context.Context) ([]workerJob, error) {
	var response claimResponse
	err := w.doJSON(ctx, http.MethodPost, "/api/worker/jobs/claim", claimRequest{
		Limit:        w.cfg.BatchSize,
		LeaseSeconds: w.cfg.LeaseSeconds,
	}, &response)
	if err != nil {
		return nil, err
	}
	return response.Jobs, nil
}

func (w *remoteWorker) downloadJobImage(ctx context.Context, batchDir string, job workerJob) (string, error) {
	ext := strings.ToLower(filepath.Ext(job.Filename))
	if ext == "" {
		ext = ".jpg"
	}
	dest := filepath.Join(batchDir, job.ID+ext)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.url(job.ImageURL), nil)
	if err != nil {
		return "", err
	}
	w.authorize(req)

	resp, err := w.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("download image failed: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	out, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, resp.Body); err != nil {
		return "", err
	}
	return dest, nil
}

func (w *remoteWorker) submitResults(ctx context.Context, results []jobResult) error {
	return w.doJSON(ctx, http.MethodPost, "/api/worker/jobs/results", submitResultsRequest{Results: results}, nil)
}

func (w *remoteWorker) submitJobResult(ctx context.Context, jobID string, manifest extractor.Manifest, files derivatives.Files) error {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	manifestData, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := writer.WriteField("manifest", string(manifestData)); err != nil {
		return err
	}
	if err := addMultipartFile(writer, "displayImage", files.DisplayPath); err != nil {
		return err
	}
	if err := addMultipartFile(writer, "thumbnail", files.ThumbPath); err != nil {
		return err
	}
	for i, path := range files.CropPaths {
		if err := addMultipartFile(writer, "faceCrop_"+strconv.Itoa(i), path); err != nil {
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url("/api/worker/jobs/"+jobID+"/result"), &body)
	if err != nil {
		return err
	}
	w.authorize(req)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("submit job result failed: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	return nil
}

func (w *remoteWorker) submitFailures(ctx context.Context, failures []jobFailure) error {
	return w.doJSON(ctx, http.MethodPost, "/api/worker/jobs/failures", submitFailuresRequest{Failures: failures}, nil)
}

func (w *remoteWorker) doJSON(ctx context.Context, method, path string, payload interface{}, out interface{}) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, w.url(path), body)
	if err != nil {
		return err
	}
	w.authorize(req)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s %s failed: %s: %s", method, path, resp.Status, strings.TrimSpace(string(data)))
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return err
		}
	}
	return nil
}

func (w *remoteWorker) authorize(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+w.cfg.WorkerToken)
}

func (w *remoteWorker) url(path string) string {
	return strings.TrimRight(w.cfg.BackendURL, "/") + path
}

func loadConfig() (workerConfig, error) {
	pollInterval, err := parseDurationEnv("WORKER_POLL_INTERVAL", 30*time.Second)
	if err != nil {
		return workerConfig{}, err
	}
	cfg := workerConfig{
		BackendURL:     os.Getenv("BACKEND_URL"),
		WorkerToken:    os.Getenv("WORKER_TOKEN"),
		ExtractorCmd:   os.Getenv("FACE_EXTRACTOR_CMD"),
		PollInterval:   pollInterval,
		BatchSize:      parseIntEnv("WORKER_BATCH_SIZE", 16),
		LeaseSeconds:   parseIntEnv("WORKER_LEASE_SECONDS", 900),
		TempDir:        getenvDefault("WORKER_TEMP_DIR", os.TempDir()),
		LogLevel:       getenvDefault("LOG_LEVEL", "info"),
		DisplayMaxDim:  parseIntEnv("WORKER_DISPLAY_MAX_DIM", 1600),
		ThumbMaxDim:    parseIntEnv("WORKER_THUMB_MAX_DIM", 360),
		FaceCropMaxDim: parseIntEnv("WORKER_FACE_CROP_MAX_DIM", 480),
		JPEGQuality:    parseIntEnv("WORKER_JPEG_QUALITY", 82),
	}
	if cfg.BackendURL == "" {
		return cfg, fmt.Errorf("BACKEND_URL is required")
	}
	if cfg.WorkerToken == "" {
		return cfg, fmt.Errorf("WORKER_TOKEN is required")
	}
	if cfg.ExtractorCmd == "" {
		return cfg, fmt.Errorf("FACE_EXTRACTOR_CMD is required")
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 1
	}
	return cfg, nil
}

func addMultipartFile(writer *multipart.Writer, field, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	part, err := writer.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	_, err = io.Copy(part, file)
	return err
}

func getenvDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return duration, nil
}

func parseIntEnv(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
