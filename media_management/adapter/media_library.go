package adapter

import (
	"context"
	"time"

	"media_management/entities"
	"media_management/repository"
)

type MediaLibrary struct {
	repo *repository.MediaDocsRepo
}

func NewMediaLibrary(repo *repository.MediaDocsRepo) *MediaLibrary {
	return &MediaLibrary{repo: repo}
}

func (m *MediaLibrary) CreateMedia(ctx context.Context, media *entities.Media) error {
	return m.repo.CreateMedia(ctx, media)
}

func (m *MediaLibrary) GetMediaByID(ctx context.Context, mediaID string) (*entities.Media, error) {
	return m.repo.GetMediaByID(ctx, mediaID)
}

func (m *MediaLibrary) UpdateMediaStatus(ctx context.Context, mediaID string, status string, latestTranscriptionKey *string) error {
	return m.repo.UpdateMediaStatus(ctx, mediaID, status, latestTranscriptionKey)
}

func (m *MediaLibrary) UpdateMediaDetails(ctx context.Context, mediaID string, duration int, fileSize int64, mediaType string) error {
	return m.repo.UpdateMediaDetails(ctx, mediaID, duration, fileSize, mediaType)
}

func (m *MediaLibrary) InsertTranscripts(ctx context.Context, transcripts []entities.Transcript) error {
	return m.repo.InsertTranscripts(ctx, transcripts)
}

func (m *MediaLibrary) GetTranscriptsByMediaID(ctx context.Context, mediaID string) ([]entities.Transcript, error) {
	return m.repo.GetTranscriptsByMediaID(ctx, mediaID)
}

func (m *MediaLibrary) SearchTranscripts(ctx context.Context, q string, limit, offset int) ([]repository.SearchResult, int, error) {
	return m.repo.SearchTranscripts(ctx, q, limit, offset)
}

func (m *MediaLibrary) ListMedia(ctx context.Context, status *string, limit, offset int) ([]entities.Media, int, error) {
	return m.repo.ListMedia(ctx, status, limit, offset)
}

func (m *MediaLibrary) DeleteMedia(ctx context.Context, mediaID string) error {
	return m.repo.DeleteMedia(ctx, mediaID)
}

func (m *MediaLibrary) CreateProcessHistory(ctx context.Context, history *entities.ProcessHistory) error {
	return m.repo.CreateProcessHistory(ctx, history)
}

func (m *MediaLibrary) UpdateProcessHistory(ctx context.Context, key string, status string, errMsg *string, startedAt *time.Time, completedAt *time.Time, callbackReceivedAt *time.Time, retryCount *int) error {
	return m.repo.UpdateProcessHistory(ctx, key, status, errMsg, startedAt, completedAt, callbackReceivedAt, retryCount)
}

func (m *MediaLibrary) GetProcessHistoryByIdempotencyKey(ctx context.Context, key string) (*entities.ProcessHistory, error) {
	return m.repo.GetProcessHistoryByIdempotencyKey(ctx, key)
}
