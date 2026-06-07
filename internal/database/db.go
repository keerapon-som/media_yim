package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Global database connection
var DB *sql.DB

// Media represents a video file
type Media struct {
	MediaID          string    `json:"media_id"`
	FilePath         string    `json:"file_path"`
	FileName         string    `json:"file_name"`
	FileSize         int64     `json:"file_size"`
	Duration         float64   `json:"duration"`
	LatestWorkflowID string    `json:"latest_workflow_id"`
	CreateTimestamp  time.Time `json:"create_timestamp"`
	UpdateTimestamp  time.Time `json:"update_timestamp"`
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

	var err error
	DB, err = sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("failed to open database: %v", err)
	}

	// Create base tables
	if err := createTables(); err != nil {
		return fmt.Errorf("failed to create tables: %v", err)
	}

	return nil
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

// SaveTranscript saves transcripts and their matching vector embeddings
func SaveTranscript(t MediaTranscript) error {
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

	return tx.Commit()
}

// CloseDB closes DB connection
func CloseDB() {
	if DB != nil {
		DB.Close()
	}
}
