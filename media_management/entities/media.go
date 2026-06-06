package entities

import "time"

type Media struct {
	MediaID                string    `json:"media_id" db:"media_id"`
	Filepath               string    `json:"filepath" db:"filepath"`
	OriginalFilename       string    `json:"original_filename" db:"original_filename"`
	FileSize               *int64    `json:"file_size,omitempty" db:"file_size"`
	Duration               *int      `json:"duration,omitempty" db:"duration"`
	MediaType              *string   `json:"media_type,omitempty" db:"media_type"`
	Status                 string    `json:"status" db:"status"`
	LatestTranscriptionKey *string   `json:"latest_transcription_key,omitempty" db:"latest_transcription_key"`
	Language               *string   `json:"language,omitempty" db:"language"`
	CreatedAt              time.Time `json:"created_at" db:"created_at"`
	UpdatedAt              time.Time `json:"updated_at" db:"updated_at"`
}
