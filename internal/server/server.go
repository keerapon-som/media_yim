package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"media_yim/internal/database"
	"media_yim/internal/pipeline"
)

// Active SSE client connections
type SSEClient chan string

type Server struct {
	OllamaClient *pipeline.OllamaClient
	clients      map[SSEClient]bool
	clientsMu    sync.Mutex
	activeJobs   map[string]bool // workflow_id -> active
	jobsMu       sync.Mutex
}

func NewServer() *Server {
	return &Server{
		OllamaClient: pipeline.NewOllamaClient(),
		clients:      make(map[SSEClient]bool),
		activeJobs:   make(map[string]bool),
	}
}

// Handler functions
func (s *Server) SetupRoutes() http.Handler {
	mux := http.NewServeMux()

	// Ollama API
	mux.HandleFunc("/api/ollama/status", s.handleOllamaStatus)
	mux.HandleFunc("/api/ollama/pull", s.handleOllamaPull)

	// Media API
	mux.HandleFunc("/api/media/import", s.handleMediaImport)
	mux.HandleFunc("/api/media/list", s.handleMediaList)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/video", s.handleVideoServe)

	// Workflow / SSE
	mux.HandleFunc("/api/workflow/status", s.handleWorkflowStatus)
	mux.HandleFunc("/api/workflow/stream", s.handleSSEStream)

	// Shutdown
	mux.HandleFunc("/api/shutdown", s.handleShutdown)

	// CORS and logging middleware
	return s.corsMiddleware(mux)
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// 1. GET /api/ollama/status
func (s *Server) handleOllamaStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	running := s.OllamaClient.CheckRunning()
	modelExists := false
	if running {
		var err error
		modelExists, err = s.OllamaClient.CheckModelExists("nomic-embed-text")
		if err != nil {
			fmt.Printf("Error checking nomic model: %v\n", err)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"running":      running,
		"model_exists": modelExists,
	})
}

// 2. POST /api/ollama/pull
func (s *Server) handleOllamaPull(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !s.OllamaClient.CheckRunning() {
		http.Error(w, "Ollama is not running", http.StatusServiceUnavailable)
		return
	}

	// Pull in background and report via SSE
	go func() {
		progressChan := make(chan float64)
		go func() {
			s.broadcastEvent("ollama_pull_start", `{"status": "starting"}`)
			for pct := range progressChan {
				s.broadcastEvent("ollama_pull_progress", fmt.Sprintf(`{"progress": %.2f}`, pct))
			}
			s.broadcastEvent("ollama_pull_complete", `{"status": "completed"}`)
		}()

		err := s.OllamaClient.PullModel("nomic-embed-text", progressChan)
		close(progressChan)
		if err != nil {
			s.broadcastEvent("ollama_pull_error", fmt.Sprintf(`{"error": "%s"}`, err.Error()))
		}
	}()

	w.WriteHeader(http.StatusAccepted)
	w.Write([]byte(`{"status":"pulling"}`))
}

// 3. POST /api/media/import
type ImportRequest struct {
	FilePath string `json:"file_path"`
}

func (s *Server) handleMediaImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.FilePath == "" {
		http.Error(w, "file_path is required", http.StatusBadRequest)
		return
	}

	// Validate file existence
	info, err := os.Stat(req.FilePath)
	if os.IsNotExist(err) {
		http.Error(w, fmt.Sprintf("File not found: %s", req.FilePath), http.StatusBadRequest)
		return
	}

	// Generate stable media ID based on file path hash
	h := sha256.New()
	h.Write([]byte(req.FilePath))
	mediaID := fmt.Sprintf("%x", h.Sum(nil))[:16]

	fileName := filepath.Base(req.FilePath)
	fileSize := info.Size()

	// Get approximate duration using pipeline
	duration, err := pipeline.GetVideoDuration(req.FilePath)
	if err != nil {
		duration = 60.0 // fallback
	}

	workflowID := fmt.Sprintf("wf_%d", time.Now().UnixNano())

	// Save media to DB
	m := database.Media{
		MediaID:          mediaID,
		FilePath:         req.FilePath,
		FileName:         fileName,
		FileSize:         fileSize,
		Duration:         duration,
		LatestWorkflowID: workflowID,
		CreateTimestamp:  time.Now(),
		UpdateTimestamp:  time.Now(),
	}

	if err := database.SaveMedia(m); err != nil {
		http.Error(w, fmt.Sprintf("Failed to save media metadata: %v", err), http.StatusInternalServerError)
		return
	}

	// Save workflow status to DB
	wf := database.WorkflowStatus{
		WorkflowID:      workflowID,
		MediaID:         mediaID,
		Status:          "PENDING",
		Description:     "Job queued.",
		Progress:        0.0,
		CreateTimestamp: time.Now(),
		UpdateTimestamp: time.Now(),
	}

	if err := database.SaveWorkflowStatus(wf); err != nil {
		http.Error(w, fmt.Sprintf("Failed to initialize workflow: %v", err), http.StatusInternalServerError)
		return
	}

	// Start processing in the background
	go s.runImportPipeline(m, workflowID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"media_id":    mediaID,
		"workflow_id": workflowID,
	})
}

// Background processing pipeline orchestrator
func (s *Server) runImportPipeline(m database.Media, workflowID string) {
	s.jobsMu.Lock()
	s.activeJobs[workflowID] = true
	s.jobsMu.Unlock()

	defer func() {
		s.jobsMu.Lock()
		delete(s.activeJobs, workflowID)
		s.jobsMu.Unlock()
	}()

	updateStatus := func(status, desc string, progress float64) {
		wf := database.WorkflowStatus{
			WorkflowID:      workflowID,
			MediaID:         m.MediaID,
			Status:          status,
			Description:     desc,
			Progress:        progress,
			CreateTimestamp: time.Now(), // DB ON CONFLICT updates update_timestamp but let's keep consistent
			UpdateTimestamp: time.Now(),
		}
		_ = database.SaveWorkflowStatus(wf)
		
		// Broadcast to SSE clients
		payload, _ := json.Marshal(map[string]interface{}{
			"workflow_id": workflowID,
			"media_id":    m.MediaID,
			"file_name":   m.FileName,
			"status":      status,
			"description": desc,
			"progress":    progress,
		})
		s.broadcastEvent("workflow_progress", string(payload))
	}

	// 1. AUDIO EXTRACTION
	updateStatus("EXTRACTING_AUDIO", "Extracting audio from video file...", 10.0)
	tempWavPath := filepath.Join(os.TempDir(), fmt.Sprintf("audio_%s.wav", m.MediaID))
	defer os.Remove(tempWavPath)

	if err := pipeline.ExtractAudio(m.FilePath, tempWavPath); err != nil {
		updateStatus("FAILED", fmt.Sprintf("Audio extraction failed: %v", err), 0.0)
		return
	}

	// 2. SPEECH TO TEXT TRANSCRIPTION
	updateStatus("TRANSCRIBING", "Transcribing speech to text...", 35.0)
	segments, err := pipeline.TranscribeAudio(tempWavPath, "ggml-base.bin")
	if err != nil {
		updateStatus("FAILED", fmt.Sprintf("Transcription failed: %v", err), 0.0)
		return
	}

	if len(segments) == 0 {
		updateStatus("FAILED", "No audio segments transcribed.", 0.0)
		return
	}

	// 3. SEMANTIC CHUNKING
	updateStatus("EMBEDDING", "Chunking text for embeddings...", 60.0)
	chunks := pipeline.ChunkSegments(segments, 3, 1)

	// 4. VECTOR EMBEDDINGS & DB STORAGE
	totalChunks := len(chunks)
	for idx, chunk := range chunks {
		progress := 60.0 + (float64(idx)/float64(totalChunks))*35.0
		updateStatus("EMBEDDING", fmt.Sprintf("Generating vector embedding for chunk %d/%d...", idx+1, totalChunks), progress)

		// Get embedding from Ollama
		vector, err := s.OllamaClient.GetEmbedding("nomic-embed-text", chunk.Text)
		if err != nil {
			updateStatus("FAILED", fmt.Sprintf("Embedding failed at chunk %d: %v", idx+1, err), 0.0)
			return
		}

		// Save segment + embedding
		chunk.TranscriptID = fmt.Sprintf("%s_chunk_%d", m.MediaID, idx)
		chunk.MediaID = m.MediaID
		chunk.WorkflowID = workflowID
		chunk.Timestamp = time.Now()

		if err := database.SaveTranscriptAndEmbedding(chunk, vector); err != nil {
			updateStatus("FAILED", fmt.Sprintf("Failed to save chunk %d database records: %v", idx+1, err), 0.0)
			return
		}
	}

	// 5. SUCCESS COMPLETED
	updateStatus("COMPLETED", "Import pipeline completed successfully!", 100.0)
}

// 4. GET /api/media/list
func (s *Server) handleMediaList(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	mediaList, err := database.ListMedia()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to list media: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(mediaList)
}

// 5. GET /api/workflow/status
func (s *Server) handleWorkflowStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	workflowID := r.URL.Query().Get("id")
	if workflowID == "" {
		http.Error(w, "id query parameter is required", http.StatusBadRequest)
		return
	}

	wf, err := database.GetWorkflowStatus(workflowID)
	if err != nil {
		http.Error(w, fmt.Sprintf("Error getting workflow status: %v", err), http.StatusInternalServerError)
		return
	}

	if wf == nil {
		http.Error(w, "Workflow not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(wf)
}

// 6. GET /api/search
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	query := r.URL.Query().Get("q")
	mediaID := r.URL.Query().Get("media_id")

	if query == "" {
		http.Error(w, "q (query) parameter is required", http.StatusBadRequest)
		return
	}
	if mediaID == "" {
		http.Error(w, "media_id parameter is required", http.StatusBadRequest)
		return
	}

	// 1. Get embedding for search query text
	queryVector, err := s.OllamaClient.GetEmbedding("nomic-embed-text", query)
	if err != nil {
		http.Error(w, fmt.Sprintf("Embedding query failed: %v", err), http.StatusInternalServerError)
		return
	}

	// 2. Perform DB Vector Search
	results, err := database.SearchEmbeddings(queryVector, mediaID, 10)
	if err != nil {
		http.Error(w, fmt.Sprintf("Vector search query failed: %v", err), http.StatusInternalServerError)
		return
	}

	// If results is nil, return empty list [] rather than null
	if results == nil {
		results = []database.SearchResult{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

// 7. GET /api/workflow/stream (SSE Endpoint)
func (s *Server) handleSSEStream(w http.ResponseWriter, r *http.Request) {
	// Set headers for Server-Sent Events
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// Create and register a client channel
	clientChan := make(SSEClient)
	s.clientsMu.Lock()
	s.clients[clientChan] = true
	s.clientsMu.Unlock()

	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, clientChan)
		s.clientsMu.Unlock()
		close(clientChan)
	}()

	// Keep connection alive with simple heartbeat
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	// Notify newly connected client they are active
	fmt.Fprintf(w, "event: connected\ndata: {\"status\": \"active\"}\n\n")
	w.(http.Flusher).Flush()

	for {
		select {
		case msg := <-clientChan:
			fmt.Fprintf(w, "%s\n\n", msg)
			w.(http.Flusher).Flush()
		case <-heartbeat.C:
			fmt.Fprintf(w, "event: ping\ndata: {}\n\n")
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) broadcastEvent(event string, data string) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()

	formattedMsg := fmt.Sprintf("event: %s\ndata: %s", event, data)

	for client := range s.clients {
		select {
		case client <- formattedMsg:
		default:
			// Client's channel is full, drop message or skip
		}
	}
}

// GET /api/video
func (s *Server) handleVideoServe(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	videoPath := r.URL.Query().Get("path")
	if videoPath == "" {
		http.Error(w, "path query parameter is required", http.StatusBadRequest)
		return
	}
	// Verify file exists
	if _, err := os.Stat(videoPath); os.IsNotExist(err) {
		http.Error(w, "Video file not found", http.StatusNotFound)
		return
	}
	// Serve file with Range request support (handled automatically by http.ServeFile)
	http.ServeFile(w, r, videoPath)
}

// 8. POST /api/shutdown
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"shutting down"}`))

	fmt.Println("Graceful shutdown requested by Electron frontend. Exiting in 500ms...")
	go func() {
		time.Sleep(500 * time.Millisecond)
		database.CloseDB()
		os.Exit(0)
	}()
}
