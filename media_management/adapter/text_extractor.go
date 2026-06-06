package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"media_management/entities"
)

type TextExtractor struct {
	baseURL    string
	httpClient *http.Client
}

func NewTextExtractor(baseURL string) *TextExtractor {
	return &TextExtractor{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type TranscribeRequest struct {
	Filepath       string  `json:"filepath"`
	IdempotencyKey string  `json:"idempotencyKey"`
	Language       *string `json:"language,omitempty"`
	CallbackURL    string  `json:"callbackURL"`
}

type SubmitJobResponse struct {
	Status         string `json:"status"`
	Description    string `json:"description"`
	IdempotencyKey string `json:"idempotency_key"`
	Timestamp      int64  `json:"timestamp"`
}

type CheckStatusResponse struct {
	Status         string                        `json:"status"`
	Description    string                        `json:"description"`
	Result         []entities.TranscriptionSegment `json:"result,omitempty"`
	Timestamp      int64                         `json:"timestamp"`
	IdempotencyKey string                        `json:"idempotency_key"`
}

func (c *TextExtractor) SubmitTranscriptionJob(ctx context.Context, filepath string, idempotencyKey string, language *string, callbackURL string) (*SubmitJobResponse, error) {
	url := fmt.Sprintf("%s/transcribe", c.baseURL)

	reqBody := TranscribeRequest{
		Filepath:       filepath,
		IdempotencyKey: idempotencyKey,
		Language:       language,
		CallbackURL:    callbackURL,
	}

	jsonBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("text extractor rate limited (429): duplicate request in progress")
	}

	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var submitResp SubmitJobResponse
	if err := json.NewDecoder(resp.Body).Decode(&submitResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &submitResp, nil
}

func (c *TextExtractor) CheckTranscriptionStatus(ctx context.Context, idempotencyKey string) (*CheckStatusResponse, error) {
	url := fmt.Sprintf("%s/status/%s", c.baseURL, idempotencyKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // Not found is clean, can represent no job exists
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var statusResp CheckStatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&statusResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &statusResp, nil
}
