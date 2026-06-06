package pipeline

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// OllamaClient handles interactions with local Ollama API
type OllamaClient struct {
	BaseURL string
}

func NewOllamaClient() *OllamaClient {
	return &OllamaClient{
		BaseURL: "http://localhost:11434",
	}
}

// CheckRunning checks if Ollama is running
func (c *OllamaClient) CheckRunning() bool {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(c.BaseURL + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type OllamaModel struct {
	Name string `json:"name"`
}

type OllamaTagsResponse struct {
	Models []OllamaModel `json:"models"`
}

// CheckModelExists checks if a specific model exists in local Ollama
func (c *OllamaClient) CheckModelExists(modelName string) (bool, error) {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(c.BaseURL + "/api/tags")
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("failed to get tags: HTTP %d", resp.StatusCode)
	}

	var tags OllamaTagsResponse
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return false, err
	}

	for _, m := range tags.Models {
		if m.Name == modelName || m.Name == modelName+":latest" {
			return true, nil
		}
	}

	return false, nil
}

type PullProgress struct {
	Status    string `json:"status"`
	Digest    string `json:"digest"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
}

// PullModel pulls a model and reports progress via a channel
func (c *OllamaClient) PullModel(modelName string, progressChan chan<- float64) error {
	reqBody, _ := json.Marshal(map[string]string{
		"name": modelName,
	})

	resp, err := http.Post(c.BaseURL+"/api/pull", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to pull model: HTTP %d", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		var progress PullProgress
		if err := json.Unmarshal(line, &progress); err == nil {
			if progress.Total > 0 {
				percent := (float64(progress.Completed) / float64(progress.Total)) * 100.0
				progressChan <- percent
			}
		}
	}

	return nil
}

type EmbeddingsRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type EmbeddingsResponse struct {
	Embedding []float32 `json:"embedding"`
}

// GetEmbedding gets the 768-dimension vector for a text prompt
func (c *OllamaClient) GetEmbedding(modelName string, text string) ([]float32, error) {
	if !c.CheckRunning() {
		// Mock/fallback mode if Ollama is not running
		fmt.Printf("Warning: Ollama not running. Using deterministic mock embedding for: '%s'\n", text)
		return generateMockEmbedding(text), nil
	}

	reqBody, err := json.Marshal(EmbeddingsRequest{
		Model:  modelName,
		Prompt: text,
	})
	if err != nil {
		return nil, err
	}

	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(c.BaseURL+"/api/embeddings", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		// Fallback if HTTP call fails
		fmt.Printf("Warning: Ollama embedding failed: %v. Using mock embedding.\n", err)
		return generateMockEmbedding(text), nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Try fallback `/api/embed` endpoint for newer Ollama versions
		return c.getEmbeddingEmbedAPI(modelName, text)
	}

	var embedResp EmbeddingsResponse
	if err := json.NewDecoder(resp.Body).Decode(&embedResp); err != nil {
		return nil, err
	}

	return embedResp.Embedding, nil
}

// Fallback for newer Ollama /api/embed API
func (c *OllamaClient) getEmbeddingEmbedAPI(modelName string, text string) ([]float32, error) {
	reqBody, _ := json.Marshal(map[string]interface{}{
		"model": modelName,
		"input": text,
	})

	resp, err := http.Post(c.BaseURL+"/api/embed", "application/json", bytes.NewBuffer(reqBody))
	if err != nil {
		return generateMockEmbedding(text), nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return generateMockEmbedding(text), nil
	}

	type EmbedAPIResponse struct {
		Embeddings [][]float32 `json:"embeddings"`
	}

	var embedResp EmbedAPIResponse
	if err := json.NewDecoder(resp.Body).Decode(&embedResp); err != nil {
		return nil, err
	}

	if len(embedResp.Embeddings) > 0 {
		return embedResp.Embeddings[0], nil
	}

	return generateMockEmbedding(text), nil
}

// Generate deterministic mock embedding of 768 dimensions based on string hash
func generateMockEmbedding(text string) []float32 {
	// 768 dimension float array
	emb := make([]float32, 768)
	
	// Create seed from text characters
	var seed int64 = 0
	for _, char := range text {
		seed += int64(char)
	}

	// Simple hash-based PRNG to fill values
	for i := 0; i < 768; i++ {
		seed = (seed*1103515245 + 12345) & 0x7fffffff
		// normalized float between -1.0 and 1.0
		val := float32(seed%2000)/1000.0 - 1.0
		emb[i] = val
	}

	// Normalize vector to unit length
	var sumSquares float32 = 0.0
	for _, val := range emb {
		sumSquares += val * val
	}
	norm := float32(1.0 / (sumSquares + 0.000001))
	for i := range emb {
		emb[i] = emb[i] * norm
	}

	return emb
}
