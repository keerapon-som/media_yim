package entities

import "time"

type ProcessHistory struct {
	HistoryID          string     `json:"history_id" db:"history_id"`
	MediaID            string     `json:"media_id" db:"media_id"`
	IdempotencyKey     string     `json:"idempotency_key" db:"idempotency_key"`
	ProcessType        string     `json:"process_type" db:"process_type"`
	Status             string     `json:"status" db:"status"`
	ErrorMessage       *string    `json:"error_message,omitempty" db:"error_message"`
	RetryCount         int        `json:"retry_count" db:"retry_count"`
	StartedAt          *time.Time `json:"started_at,omitempty" db:"started_at"`
	CompletedAt        *time.Time `json:"completed_at,omitempty" db:"completed_at"`
	CallbackReceivedAt *time.Time `json:"callback_received_at,omitempty" db:"callback_received_at"`
	CreatedAt          time.Time  `json:"created_at" db:"created_at"`
}
