package entities

import "time"

type Transcript struct {
	TranscriptID  string    `json:"transcript_id" db:"transcript_id"`
	MediaID       string    `json:"media_id" db:"media_id"`
	Text          string    `json:"text" db:"text"`
	StartMs       int       `json:"start_ms" db:"start_ms"`
	EndMs         int       `json:"end_ms" db:"end_ms"`
	SequenceOrder int       `json:"sequence_order" db:"sequence_order"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
}
