package service

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"media_management/adapter"
	"media_management/entities"
	"media_management/repository"
	"media_management/util"
)

type MediaManagementService struct {
	mediaLib      *adapter.MediaLibrary
	textExtractor *adapter.TextExtractor
	cfg           *util.Config
}

func NewMediaManagementService(mediaLib *adapter.MediaLibrary, textExtractor *adapter.TextExtractor, cfg *util.Config) *MediaManagementService {
	return &MediaManagementService{
		mediaLib:      mediaLib,
		textExtractor: textExtractor,
		cfg:           cfg,
	}
}

// Generate unique key for transcription job
func GenerateTranscriptionKey(mediaID string) string {
	timestamp := time.Now().Unix()
	return fmt.Sprintf("media-%s-transcript-%d", mediaID, timestamp)
}

func (s *MediaManagementService) SubmitMediaForTranscription(ctx context.Context, reqFilepath string, originalFilename string, language *string) (*entities.Media, error) {
	if reqFilepath == "" {
		return nil, fmt.Errorf("filepath is required")
	}

	if originalFilename == "" {
		originalFilename = filepath.Base(reqFilepath)
	}

	// 1. Create Media record in pending status (CreateMedia returns media_id)
	media := &entities.Media{
		Filepath:         reqFilepath,
		OriginalFilename: originalFilename,
		Status:           "pending",
		Language:         language,
	}

	err := s.mediaLib.CreateMedia(ctx, media)
	if err != nil {
		return nil, fmt.Errorf("failed to create media record: %w", err)
	}

	// 2. Generate idempotency key
	idempotencyKey := GenerateTranscriptionKey(media.MediaID)

	// 3. Create process history in queued status
	history := &entities.ProcessHistory{
		MediaID:        media.MediaID,
		IdempotencyKey: idempotencyKey,
		ProcessType:    "transcription",
		Status:         "queued",
	}

	err = s.mediaLib.CreateProcessHistory(ctx, history)
	if err != nil {
		// Log but do not block returning. If history fail, we still have media.
		log.Printf("Warning: failed to create process history for media %s: %v", media.MediaID, err)
	}

	// 4. Trigger transcription job asynchronously in a background goroutine
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Pass media_id as a query parameter in the callback URL
		callbackURL := fmt.Sprintf("%s/api/v1/callback/transcription?media_id=%s", s.cfg.CallbackBaseURL, media.MediaID)
		log.Printf("Triggering text_extractor job for media %s with callback %s", media.MediaID, callbackURL)

		// Update status to processing/transcribing
		now := time.Now()
		_ = s.mediaLib.UpdateMediaStatus(bgCtx, media.MediaID, "transcribing", &idempotencyKey)
		_ = s.mediaLib.UpdateProcessHistory(bgCtx, idempotencyKey, "processing", nil, &now, nil, nil, nil)

		_, err := s.textExtractor.SubmitTranscriptionJob(bgCtx, reqFilepath, idempotencyKey, language, callbackURL)
		if err != nil {
			log.Printf("Failed to submit transcription job for media %s: %v", media.MediaID, err)

			// Update status to failed
			errMsg := err.Error()
			_ = s.mediaLib.UpdateMediaStatus(bgCtx, media.MediaID, "failed", nil)
			_ = s.mediaLib.UpdateProcessHistory(bgCtx, idempotencyKey, "failed", &errMsg, nil, &now, nil, nil)
			return
		}

		log.Printf("Successfully triggered transcription job for media %s (key: %s)", media.MediaID, idempotencyKey)
	}()

	return media, nil
}

func (s *MediaManagementService) HandleTranscriptionCallback(ctx context.Context, mediaID string, callback *entities.TranscriptionCallback) error {
	log.Printf("Received callback for media_id: %s, idempotency key: %s (status: %s)", mediaID, callback.IdempotencyKey, callback.Status)

	// 1. Get and validate process history
	history, err := s.mediaLib.GetProcessHistoryByIdempotencyKey(ctx, callback.IdempotencyKey)
	if err != nil {
		return fmt.Errorf("failed to retrieve process history: %w", err)
	}
	if history == nil {
		return fmt.Errorf("no process history found for idempotency key: %s", callback.IdempotencyKey)
	}

	// Verify that the media_id in the query param matches the media_id in the process history record
	if history.MediaID != mediaID {
		return fmt.Errorf("callback media_id mismatch: expected %s, got %s", history.MediaID, mediaID)
	}

	now := time.Now()

	// 2. Handle based on status
	if callback.Status == "success" {
		// Calculate duration as end_ms of the last segment
		duration := 0
		transcripts := make([]entities.Transcript, 0, len(callback.Result))
		for i, segment := range callback.Result {
			transcripts = append(transcripts, entities.Transcript{
				MediaID:       mediaID,
				Text:          segment.Text,
				StartMs:       segment.Start,
				EndMs:         segment.End,
				SequenceOrder: i,
			})
			if segment.End > duration {
				duration = segment.End
			}
		}

		// Save transcripts
		err = s.mediaLib.InsertTranscripts(ctx, transcripts)
		if err != nil {
			return fmt.Errorf("failed to save transcripts: %w", err)
		}

		// Update media status and duration
		err = s.mediaLib.UpdateMediaStatus(ctx, mediaID, "completed", &callback.IdempotencyKey)
		if err != nil {
			log.Printf("Warning: failed to update media status: %v", err)
		}

		// Update media details
		err = s.mediaLib.UpdateMediaDetails(ctx, mediaID, duration, 0, "audio")
		if err != nil {
			log.Printf("Warning: failed to update media details: %v", err)
		}

		// Update process history
		err = s.mediaLib.UpdateProcessHistory(ctx, callback.IdempotencyKey, "completed", nil, nil, &now, &now, nil)
		if err != nil {
			log.Printf("Warning: failed to update process history to completed: %v", err)
		}

	} else {
		// Failed status
		errMsg := callback.Description
		if errMsg == "" {
			errMsg = "Transcription failed with no details"
		}

		// Update media status
		err = s.mediaLib.UpdateMediaStatus(ctx, mediaID, "failed", nil)
		if err != nil {
			log.Printf("Warning: failed to update media status: %v", err)
		}

		// Update process history
		err = s.mediaLib.UpdateProcessHistory(ctx, callback.IdempotencyKey, "failed", &errMsg, nil, &now, &now, nil)
		if err != nil {
			log.Printf("Warning: failed to update process history to failed: %v", err)
		}
	}

	return nil
}

func (s *MediaManagementService) GetMediaDetails(ctx context.Context, mediaID string) (*entities.Media, error) {
	media, err := s.mediaLib.GetMediaByID(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if media == nil {
		return nil, fmt.Errorf("media not found")
	}
	return media, nil
}

func (s *MediaManagementService) GetMediaTranscript(ctx context.Context, mediaID string) ([]entities.Transcript, error) {
	// Verify media exists
	media, err := s.mediaLib.GetMediaByID(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if media == nil {
		return nil, fmt.Errorf("media not found")
	}

	return s.mediaLib.GetTranscriptsByMediaID(ctx, mediaID)
}

func (s *MediaManagementService) SearchMediaByText(ctx context.Context, q string, page, limit int) ([]repository.SearchResult, int, error) {
	if q == "" {
		return []repository.SearchResult{}, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	}
	offset := (page - 1) * limit

	return s.mediaLib.SearchTranscripts(ctx, q, limit, offset)
}

func (s *MediaManagementService) ListAllMedia(ctx context.Context, status *string, page, limit int) ([]entities.Media, int, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	offset := (page - 1) * limit

	return s.mediaLib.ListMedia(ctx, status, limit, offset)
}

func (s *MediaManagementService) DeleteMediaAndTranscripts(ctx context.Context, mediaID string) error {
	return s.mediaLib.DeleteMedia(ctx, mediaID)
}
