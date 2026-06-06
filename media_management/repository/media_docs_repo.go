package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"media_management/entities"

	"github.com/jmoiron/sqlx"
)

type MediaDocsRepo struct {
	db *sqlx.DB
}

func NewMediaDocsRepo(db *sqlx.DB) *MediaDocsRepo {
	return &MediaDocsRepo{db: db}
}

// Media Table Queries

func (r *MediaDocsRepo) CreateMedia(ctx context.Context, media *entities.Media) error {
	query := `
		INSERT INTO media (
			filepath, original_filename, file_size, duration, media_type, status, latest_transcription_key, language, created_at, updated_at
		) VALUES (
			:filepath, :original_filename, :file_size, :duration, :media_type, :status, :latest_transcription_key, :language, NOW(), NOW()
		) RETURNING media_id, created_at, updated_at
	`
	stmt, err := r.db.PrepareNamedContext(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer stmt.Close()

	err = stmt.GetContext(ctx, media, media)
	if err != nil {
		return fmt.Errorf("failed to insert media: %w", err)
	}
	return nil
}

func (r *MediaDocsRepo) GetMediaByID(ctx context.Context, mediaID string) (*entities.Media, error) {
	query := `SELECT * FROM media WHERE media_id = $1`
	var media entities.Media
	err := r.db.GetContext(ctx, &media, query, mediaID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get media by ID: %w", err)
	}
	return &media, nil
}

func (r *MediaDocsRepo) UpdateMediaStatus(ctx context.Context, mediaID string, status string, latestTranscriptionKey *string) error {
	query := `
		UPDATE media 
		SET status = $1, latest_transcription_key = COALESCE($2, latest_transcription_key), updated_at = NOW() 
		WHERE media_id = $3
	`
	_, err := r.db.ExecContext(ctx, query, status, latestTranscriptionKey, mediaID)
	if err != nil {
		return fmt.Errorf("failed to update media status: %w", err)
	}
	return nil
}

func (r *MediaDocsRepo) UpdateMediaDetails(ctx context.Context, mediaID string, duration int, fileSize int64, mediaType string) error {
	query := `
		UPDATE media 
		SET duration = $1, file_size = $2, media_type = $3, updated_at = NOW() 
		WHERE media_id = $4
	`
	_, err := r.db.ExecContext(ctx, query, duration, fileSize, mediaType, mediaID)
	if err != nil {
		return fmt.Errorf("failed to update media details: %w", err)
	}
	return nil
}

// Transcript Table Queries

func (r *MediaDocsRepo) InsertTranscripts(ctx context.Context, transcripts []entities.Transcript) error {
	if len(transcripts) == 0 {
		return nil
	}

	valueStrings := make([]string, 0, len(transcripts))
	valueArgs := make([]interface{}, 0, len(transcripts)*6)

	for i, t := range transcripts {
		n := i * 6
		valueStrings = append(valueStrings, fmt.Sprintf("($%d::uuid, $%d, $%d, $%d, $%d, NOW())", n+1, n+2, n+3, n+4, n+5))
		valueArgs = append(valueArgs, t.MediaID, t.Text, t.StartMs, t.EndMs, t.SequenceOrder)
	}

	query := fmt.Sprintf(`
		INSERT INTO media_transcript (media_id, text, start_ms, end_ms, sequence_order, created_at)
		VALUES %s
	`, strings.Join(valueStrings, ","))

	_, err := r.db.ExecContext(ctx, query, valueArgs...)
	if err != nil {
		return fmt.Errorf("failed to bulk insert transcripts: %w", err)
	}
	return nil
}

func (r *MediaDocsRepo) GetTranscriptsByMediaID(ctx context.Context, mediaID string) ([]entities.Transcript, error) {
	query := `SELECT * FROM media_transcript WHERE media_id = $1 ORDER BY sequence_order ASC`
	var transcripts []entities.Transcript
	err := r.db.SelectContext(ctx, &transcripts, query, mediaID)
	if err != nil {
		return nil, fmt.Errorf("failed to select transcripts: %w", err)
	}
	return transcripts, nil
}

type SearchResult struct {
	MediaID          string  `json:"media_id" db:"media_id"`
	TranscriptID     string  `json:"transcript_id" db:"transcript_id"`
	OriginalFilename string  `json:"original_filename" db:"original_filename"`
	Text             string  `json:"text" db:"text"`
	StartMs          int     `json:"start_ms" db:"start_ms"`
	EndMs            int     `json:"end_ms" db:"end_ms"`
	Rank             float64 `json:"rank" db:"rank"`
}

func (r *MediaDocsRepo) SearchTranscripts(ctx context.Context, q string, limit, offset int) ([]SearchResult, int, error) {
	countQuery := `
		SELECT count(*)
		FROM media_transcript mt
		CROSS JOIN plainto_tsquery('simple', $1) AS query
		WHERE to_tsvector('simple', mt.text) @@ query
	`
	var total int
	err := r.db.GetContext(ctx, &total, countQuery, q)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count search results: %w", err)
	}

	if total == 0 {
		return []SearchResult{}, 0, nil
	}

	query := `
		SELECT 
			mt.transcript_id,
			mt.media_id,
			m.original_filename,
			mt.text,
			mt.start_ms,
			mt.end_ms,
			ts_rank(to_tsvector('simple', mt.text), query) AS rank
		FROM media_transcript mt
		JOIN media m ON m.media_id = mt.media_id
		CROSS JOIN plainto_tsquery('simple', $1) AS query
		WHERE to_tsvector('simple', mt.text) @@ query
		ORDER BY rank DESC
		LIMIT $2 OFFSET $3
	`
	var results []SearchResult
	err = r.db.SelectContext(ctx, &results, query, q, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query search results: %w", err)
	}

	return results, total, nil
}

func (r *MediaDocsRepo) ListMedia(ctx context.Context, status *string, limit, offset int) ([]entities.Media, int, error) {
	var countQuery string
	var query string
	var args []interface{}
	var countArgs []interface{}

	if status != nil && *status != "" {
		countQuery = `SELECT count(*) FROM media WHERE status = $1`
		query = `SELECT * FROM media WHERE status = $1 ORDER BY created_at DESC LIMIT $2 OFFSET $3`
		countArgs = append(countArgs, *status)
		args = append(args, *status, limit, offset)
	} else {
		countQuery = `SELECT count(*) FROM media`
		query = `SELECT * FROM media ORDER BY created_at DESC LIMIT $1 OFFSET $2`
		args = append(args, limit, offset)
	}

	var total int
	err := r.db.GetContext(ctx, &total, countQuery, countArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to count media list: %w", err)
	}

	if total == 0 {
		return []entities.Media{}, 0, nil
	}

	var list []entities.Media
	err = r.db.SelectContext(ctx, &list, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to select media list: %w", err)
	}

	return list, total, nil
}

func (r *MediaDocsRepo) DeleteMedia(ctx context.Context, mediaID string) error {
	query := `DELETE FROM media WHERE media_id = $1`
	res, err := r.db.ExecContext(ctx, query, mediaID)
	if err != nil {
		return fmt.Errorf("failed to delete media: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Process History Table Queries

func (r *MediaDocsRepo) CreateProcessHistory(ctx context.Context, history *entities.ProcessHistory) error {
	query := `
		INSERT INTO media_process_history (
			media_id, idempotency_key, process_type, status, error_message, retry_count, started_at, created_at
		) VALUES (
			:media_id, :idempotency_key, :process_type, :status, :error_message, :retry_count, :started_at, NOW()
		) RETURNING history_id, created_at
	`
	stmt, err := r.db.PrepareNamedContext(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to prepare process history statement: %w", err)
	}
	defer stmt.Close()

	err = stmt.GetContext(ctx, history, history)
	if err != nil {
		return fmt.Errorf("failed to insert process history: %w", err)
	}
	return nil
}

func (r *MediaDocsRepo) UpdateProcessHistory(ctx context.Context, key string, status string, errMsg *string, startedAt *time.Time, completedAt *time.Time, callbackReceivedAt *time.Time, retryCount *int) error {
	sets := []string{"status = $1"}
	args := []interface{}{status}
	placeholderIndex := 2

	if errMsg != nil {
		sets = append(sets, fmt.Sprintf("error_message = $%d", placeholderIndex))
		args = append(args, *errMsg)
		placeholderIndex++
	}
	if startedAt != nil {
		sets = append(sets, fmt.Sprintf("started_at = $%d", placeholderIndex))
		args = append(args, *startedAt)
		placeholderIndex++
	}
	if completedAt != nil {
		sets = append(sets, fmt.Sprintf("completed_at = $%d", placeholderIndex))
		args = append(args, *completedAt)
		placeholderIndex++
	}
	if callbackReceivedAt != nil {
		sets = append(sets, fmt.Sprintf("callback_received_at = $%d", placeholderIndex))
		args = append(args, *callbackReceivedAt)
		placeholderIndex++
	}
	if retryCount != nil {
		sets = append(sets, fmt.Sprintf("retry_count = $%d", placeholderIndex))
		args = append(args, *retryCount)
		placeholderIndex++
	}

	query := fmt.Sprintf(`
		UPDATE media_process_history 
		SET %s 
		WHERE idempotency_key = $%d
	`, strings.Join(sets, ", "), placeholderIndex)

	args = append(args, key)

	_, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("failed to update process history: %w", err)
	}
	return nil
}

func (r *MediaDocsRepo) GetProcessHistoryByIdempotencyKey(ctx context.Context, key string) (*entities.ProcessHistory, error) {
	query := `SELECT * FROM media_process_history WHERE idempotency_key = $1`
	var hist entities.ProcessHistory
	err := r.db.GetContext(ctx, &hist, query, key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get process history by key: %w", err)
	}
	return &hist, nil
}
