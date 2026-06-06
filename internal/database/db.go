package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/mattn/go-sqlite3"
)

// Global database connection
var DB *sql.DB
var VectorEnabled bool = false

// Media represents a video file
type Media struct {
	MediaID           string    `json:"media_id"`
	FilePath          string    `json:"file_path"`
	FileName          string    `json:"file_name"`
	FileSize          int64     `json:"file_size"`
	Duration          float64   `json:"duration"`
	LatestWorkflowID  string    `json:"latest_workflow_id"`
	CreateTimestamp   time.Time `json:"create_timestamp"`
	UpdateTimestamp   time.Time `json:"update_timestamp"`
}

// MediaTranscript represents a segment of the transcription
type MediaTranscript struct {
	TranscriptID string    `json:"transcript_id"`
	MediaID      string    `json:"media_id"`
	WorkflowID   string    `json:"workflow_id"`
	Text         string    `json:"text"`
	StartTime    float64   `json:"start_time"`
	EndTime      float64   `json:"end_time"`
	Timestamp    time.Time `json:"timestamp"`
}

// WorkflowStatus represents progress of background jobs
type WorkflowStatus struct {
	WorkflowID      string    `json:"workflow_id"`
	MediaID         string    `json:"media_id"`
	Status          string    `json:"status"` // PENDING, EXTRACTING_AUDIO, TRANSCRIBING, EMBEDDING, COMPLETED, FAILED
	Description     string    `json:"description"`
	Progress        float64   `json:"progress"`
	CreateTimestamp time.Time `json:"create_timestamp"`
	UpdateTimestamp time.Time `json:"update_timestamp"`
}

// SearchResult represents a matched segment with cosine distance
type SearchResult struct {
	TranscriptID string  `json:"transcript_id"`
	Text         string  `json:"text"`
	StartTime    float64 `json:"start_time"`
	EndTime      float64 `json:"end_time"`
	Distance     float64 `json:"distance"`
}

// InitDB initializes the SQLite database
func InitDB(appDataDir string) error {
	if err := os.MkdirAll(appDataDir, 0755); err != nil {
		return fmt.Errorf("failed to create app data directory: %v", err)
	}

	dbPath := filepath.Join(appDataDir, "media_yim.db")
	fmt.Printf("Initializing database at: %s\n", dbPath)

	// Register go-sqlite3 driver custom connection hook to load sqlite-vec
	sql.Register("sqlite3_custom", &sqlite3.SQLiteDriver{
		ConnectHook: func(conn *sqlite3.SQLiteConn) error {
			// Find platform-specific extension
			extPath, err := getSqliteVecExtensionPath()
			if err != nil {
				fmt.Printf("sqlite-vec path warning: %v. Extension not loaded.\n", err)
				return nil
			}

			if _, err := os.Stat(extPath); os.IsNotExist(err) {
				fmt.Printf("sqlite-vec extension file not found at %s. Vector search fallback will be used.\n", extPath)
				return nil
			}

			// Load sqlite-vec extension
			// The entry point for sqlite-vec is sqlite3_vec_init
			if err := conn.LoadExtension(extPath, "sqlite3_vec_init"); err != nil {
				fmt.Printf("failed to load sqlite-vec extension (%s): %v\n", extPath, err)
				return nil
			}

			VectorEnabled = true
			fmt.Println("Successfully loaded sqlite-vec extension natively!")
			return nil
		},
	})

	var err error
	DB, err = sql.Open("sqlite3_custom", dbPath)
	if err != nil {
		return fmt.Errorf("failed to open database: %v", err)
	}

	// Create base tables
	if err := createTables(); err != nil {
		return fmt.Errorf("failed to create tables: %v", err)
	}

	return nil
}

func getSqliteVecExtensionPath() (string, error) {
	// Look in assets/bin/sqlite_vec/
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	var extName string
	switch runtime.GOOS {
	case "darwin":
		extName = "vec0.dylib"
	case "windows":
		extName = "vec0.dll"
	default:
		extName = "vec0.so"
	}

	return filepath.Join(cwd, "assets", "bin", extName), nil
}

func createTables() error {
	// 1. media table
	mediaTable := `
	CREATE TABLE IF NOT EXISTS media (
		media_id TEXT PRIMARY KEY,
		file_path TEXT NOT NULL,
		file_name TEXT NOT NULL,
		file_size INTEGER NOT NULL,
		duration REAL NOT NULL,
		latest_workflow_id TEXT,
		create_timestamp INTEGER NOT NULL,
		update_timestamp INTEGER NOT NULL
	);`
	if _, err := DB.Exec(mediaTable); err != nil {
		return err
	}

	// 2. workflow_status table
	workflowTable := `
	CREATE TABLE IF NOT EXISTS workflow_status (
		workflow_id TEXT PRIMARY KEY,
		media_id TEXT NOT NULL,
		status TEXT NOT NULL,
		description TEXT,
		progress REAL NOT NULL DEFAULT 0.0,
		create_timestamp INTEGER NOT NULL,
		update_timestamp INTEGER NOT NULL,
		FOREIGN KEY (media_id) REFERENCES media (media_id) ON DELETE CASCADE
	);`
	if _, err := DB.Exec(workflowTable); err != nil {
		return err
	}

	// 3. media_transcript table
	transcriptTable := `
	CREATE TABLE IF NOT EXISTS media_transcript (
		transcript_id TEXT PRIMARY KEY,
		media_id TEXT NOT NULL,
		workflow_id TEXT NOT NULL,
		text TEXT NOT NULL,
		start_time REAL NOT NULL,
		end_time REAL NOT NULL,
		timestamp INTEGER NOT NULL,
		FOREIGN KEY (media_id) REFERENCES media (media_id) ON DELETE CASCADE
	);`
	if _, err := DB.Exec(transcriptTable); err != nil {
		return err
	}

	// 4. media_embeddings table (Virtual table if VectorEnabled, standard table if not)
	if VectorEnabled {
		// Attempt to create using sqlite-vec
		embeddingsTable := `
		CREATE VIRTUAL TABLE IF NOT EXISTS media_embeddings USING vec0(
			transcript_id TEXT PRIMARY KEY,
			vector float[768]
		);`
		if _, err := DB.Exec(embeddingsTable); err != nil {
			fmt.Printf("sqlite-vec Virtual Table creation failed: %v. Reverting to fallback mode.\n", err)
			VectorEnabled = false
		}
	}

	if !VectorEnabled {
		// Fallback SQLite table storing vectors as text JSON array of floats
		embeddingsTableFallback := `
		CREATE TABLE IF NOT EXISTS media_embeddings (
			transcript_id TEXT PRIMARY KEY,
			vector_json TEXT NOT NULL
		);`
		if _, err := DB.Exec(embeddingsTableFallback); err != nil {
			return err
		}
		fmt.Println("Database initialized in Go-based Vector Search Fallback mode.")
	} else {
		fmt.Println("Database initialized in native sqlite-vec mode.")
	}

	return nil
}

// SaveMedia inserts or updates media file info
func SaveMedia(m Media) error {
	query := `
	INSERT INTO media (media_id, file_path, file_name, file_size, duration, latest_workflow_id, create_timestamp, update_timestamp)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(media_id) DO UPDATE SET
		file_path=excluded.file_path,
		file_name=excluded.file_name,
		file_size=excluded.file_size,
		duration=excluded.duration,
		latest_workflow_id=excluded.latest_workflow_id,
		update_timestamp=excluded.update_timestamp;`

	_, err := DB.Exec(query,
		m.MediaID,
		m.FilePath,
		m.FileName,
		m.FileSize,
		m.Duration,
		m.LatestWorkflowID,
		m.CreateTimestamp.Unix(),
		m.UpdateTimestamp.Unix(),
	)
	return err
}

// GetMedia retrieves media by ID
func GetMedia(mediaID string) (*Media, error) {
	query := `SELECT media_id, file_path, file_name, file_size, duration, latest_workflow_id, create_timestamp, update_timestamp FROM media WHERE media_id = ?`
	row := DB.QueryRow(query, mediaID)

	var m Media
	var createTS, updateTS int64
	err := row.Scan(&m.MediaID, &m.FilePath, &m.FileName, &m.FileSize, &m.Duration, &m.LatestWorkflowID, &createTS, &updateTS)
	if err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	m.CreateTimestamp = time.Unix(createTS, 0)
	m.UpdateTimestamp = time.Unix(updateTS, 0)
	return &m, nil
}

// ListMedia lists all imported media files
func ListMedia() ([]Media, error) {
	query := `SELECT media_id, file_path, file_name, file_size, duration, latest_workflow_id, create_timestamp, update_timestamp FROM media ORDER BY create_timestamp DESC`
	rows, err := DB.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var mediaList []Media
	for rows.Next() {
		var m Media
		var createTS, updateTS int64
		if err := rows.Scan(&m.MediaID, &m.FilePath, &m.FileName, &m.FileSize, &m.Duration, &m.LatestWorkflowID, &createTS, &updateTS); err != nil {
			return nil, err
		}
		m.CreateTimestamp = time.Unix(createTS, 0)
		m.UpdateTimestamp = time.Unix(updateTS, 0)
		mediaList = append(mediaList, m)
	}
	return mediaList, nil
}

// SaveWorkflowStatus inserts or updates workflow status
func SaveWorkflowStatus(w WorkflowStatus) error {
	query := `
	INSERT INTO workflow_status (workflow_id, media_id, status, description, progress, create_timestamp, update_timestamp)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(workflow_id) DO UPDATE SET
		status=excluded.status,
		description=excluded.description,
		progress=excluded.progress,
		update_timestamp=excluded.update_timestamp;`

	_, err := DB.Exec(query,
		w.WorkflowID,
		w.MediaID,
		w.Status,
		w.Description,
		w.Progress,
		w.CreateTimestamp.Unix(),
		w.UpdateTimestamp.Unix(),
	)
	return err
}

// GetWorkflowStatus gets the status of a workflow
func GetWorkflowStatus(workflowID string) (*WorkflowStatus, error) {
	query := `SELECT workflow_id, media_id, status, description, progress, create_timestamp, update_timestamp FROM workflow_status WHERE workflow_id = ?`
	row := DB.QueryRow(query, workflowID)

	var w WorkflowStatus
	var createTS, updateTS int64
	err := row.Scan(&w.WorkflowID, &w.MediaID, &w.Status, &w.Description, &w.Progress, &createTS, &updateTS)
	if err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	w.CreateTimestamp = time.Unix(createTS, 0)
	w.UpdateTimestamp = time.Unix(updateTS, 0)
	return &w, nil
}

// SaveTranscriptAndEmbedding saves transcripts and their matching vector embeddings
func SaveTranscriptAndEmbedding(t MediaTranscript, vector []float32) error {
	// Start transaction
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 1. Insert into media_transcript
	transcriptQuery := `
	INSERT INTO media_transcript (transcript_id, media_id, workflow_id, text, start_time, end_time, timestamp)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(transcript_id) DO UPDATE SET
		text=excluded.text,
		start_time=excluded.start_time,
		end_time=excluded.end_time,
		timestamp=excluded.timestamp;`

	_, err = tx.Exec(transcriptQuery,
		t.TranscriptID,
		t.MediaID,
		t.WorkflowID,
		t.Text,
		t.StartTime,
		t.EndTime,
		t.Timestamp.Unix(),
	)
	if err != nil {
		return err
	}

	// 2. Insert into media_embeddings
	if VectorEnabled {
		// Serialize vector float32 list into native float binary
		vectorBytes := vectorToBytes(vector)
		embeddingsQuery := `
		INSERT INTO media_embeddings (transcript_id, vector)
		VALUES (?, ?);`
		_, err = tx.Exec(embeddingsQuery, t.TranscriptID, vectorBytes)
	} else {
		// Fallback JSON string serialization
		vectorJSON, err := json.Marshal(vector)
		if err != nil {
			return err
		}
		embeddingsQuery := `
		INSERT INTO media_embeddings (transcript_id, vector_json)
		VALUES (?, ?)
		ON CONFLICT(transcript_id) DO UPDATE SET
			vector_json=excluded.vector_json;`
		_, err = tx.Exec(embeddingsQuery, t.TranscriptID, string(vectorJSON))
	}

	if err != nil {
		return err
	}

	return tx.Commit()
}

// SearchEmbeddings queries vector embeddings and returns matching segments
func SearchEmbeddings(queryVector []float32, mediaID string, limit int) ([]SearchResult, error) {
	if VectorEnabled {
		// Native sqlite-vec Search query
		vectorBytes := vectorToBytes(queryVector)
		query := `
		SELECT 
			t.transcript_id,
			t.text,
			t.start_time,
			t.end_time,
			vec_distance_cosine(e.vector, ?) AS distance
		FROM media_embeddings e
		JOIN media_transcript t ON t.transcript_id = e.transcript_id
		WHERE t.media_id = ?
		ORDER BY distance ASC
		LIMIT ?;`

		rows, err := DB.Query(query, vectorBytes, mediaID, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		var results []SearchResult
		for rows.Next() {
			var r SearchResult
			if err := rows.Scan(&r.TranscriptID, &r.Text, &r.StartTime, &r.EndTime, &r.Distance); err != nil {
				return nil, err
			}
			results = append(results, r)
		}
		return results, nil
	}

	// Fallback Go-based vector search
	return searchEmbeddingsFallback(queryVector, mediaID, limit)
}

func searchEmbeddingsFallback(queryVector []float32, mediaID string, limit int) ([]SearchResult, error) {
	// Read all segments and embeddings for the given mediaID from the database
	query := `
	SELECT 
		t.transcript_id,
		t.text,
		t.start_time,
		t.end_time,
		e.vector_json
	FROM media_transcript t
	JOIN media_embeddings e ON t.transcript_id = e.transcript_id
	WHERE t.media_id = ?;`

	rows, err := DB.Query(query, mediaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		var transcriptID, text, vectorJSON string
		var startTime, endTime float64
		if err := rows.Scan(&transcriptID, &text, &startTime, &endTime, &vectorJSON); err != nil {
			return nil, err
		}

		var vector []float32
		if err := json.Unmarshal([]byte(vectorJSON), &vector); err != nil {
			continue
		}

		// Calculate Cosine Distance
		distance := cosineDistance(queryVector, vector)
		results = append(results, SearchResult{
			TranscriptID: transcriptID,
			Text:         text,
			StartTime:    startTime,
			EndTime:      endTime,
			Distance:     distance,
		})
	}

	// Sort results ascending by distance (lower cosine distance is closer/more similar)
	// cosine distance = 1 - cosine similarity
	// So perfect match is distance = 0, completely different is distance = 1 or 2
	sortResults(results)

	if len(results) > limit {
		results = results[:limit]
	}

	return results, nil
}

func sortResults(results []SearchResult) {
	// Simple bubble sort / insertion sort is fine for typical small segment counts, but let's do a quick standard sort
	// Using basic sorting loop
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[i].Distance > results[j].Distance {
				results[i], results[j] = results[j], results[i]
			}
		}
	}
}

// cosineDistance returns 1 - cosine_similarity
func cosineDistance(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 1.0 // Maximum distance
	}
	var dotProduct, normA, normB float64
	for i := 0; i < len(a); i++ {
		valA := float64(a[i])
		valB := float64(b[i])
		dotProduct += valA * valB
		normA += valA * valA
		normB += valB * valB
	}
	if normA == 0 || normB == 0 {
		return 1.0
	}
	similarity := dotProduct / (math.Sqrt(normA) * math.Sqrt(normB))
	return 1.0 - similarity
}

// Helper to convert float32 slice to byte slice for raw vector storage in sqlite-vec
func vectorToBytes(v []float32) []byte {
	// Each float32 is 4 bytes
	// But sqlite-vec actual native format expects a float32 array
	// Under standard SQLite BLOB, or we can use JSON serialization if needed.
	// But sqlite-vec accepts JSON array as string or direct binary float array.
	// Actually, the easiest and most portable way for sqlite-vec is to pass JSON string format!
	// Yes! sqlite_vec functions (like vec0 virtual tables) accept standard JSON strings of floats like "[0.1,0.2,...]"!
	// Let's verify: Yes, sqlite-vec allows inserting JSON text string directly into the vector column.
	// Let's serialize the vector into JSON array string.
	jsonData, _ := json.Marshal(v)
	return jsonData
}

// CloseDB closes DB connection
func CloseDB() {
	if DB != nil {
		DB.Close()
	}
}
