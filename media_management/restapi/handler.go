package restapi

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"media_management/entities"
	"media_management/service"

	"github.com/gofiber/fiber/v2"
)

type Handler struct {
	svc *service.MediaManagementService
}

func NewHandler(svc *service.MediaManagementService) *Handler {
	return &Handler{svc: svc}
}

func RegisterRoutes(app *fiber.App, h *Handler) {
	api := app.Group("/api/v1")

	// Public endpoints
	api.Post("/media/submit", h.SubmitMedia)
	api.Get("/media/search", h.SearchMedia)
	api.Get("/media/:media_id", h.GetMediaDetails)
	api.Get("/media/:media_id/transcript", h.GetMediaTranscript)
	api.Get("/media", h.ListMedia)
	api.Delete("/media/:media_id", h.DeleteMedia)

	// Callback endpoints
	api.Post("/callback/transcription", h.TranscriptionCallback)

	// Health check
	app.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status": "healthy",
			"time":   time.Now(),
		})
	})
	app.Get("/", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"service": "media_management",
			"status":  "running",
		})
	})
}

// Request and Response Structs

type SubmitRequest struct {
	Filepath         string  `json:"filepath"`
	OriginalFilename string  `json:"original_filename"`
	Language         *string `json:"language"`
}

type SubmitResponse struct {
	MediaID   string    `json:"media_id"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type MediaDetailsResponse struct {
	MediaID          string    `json:"media_id"`
	Filepath         string    `json:"filepath"`
	OriginalFilename string    `json:"original_filename"`
	Status           string    `json:"status"`
	Duration         *int      `json:"duration,omitempty"`
	FileSize         *int64    `json:"file_size,omitempty"`
	MediaType        *string   `json:"media_type,omitempty"`
	TranscriptCount  int       `json:"transcript_count"`
	CreatedAt        time.Time `json:"created_at"`
}

type TranscriptSegmentResponse struct {
	Text    string `json:"text"`
	StartMs int    `json:"start_ms"`
	EndMs   int    `json:"end_ms"`
}

type TranscriptResponse struct {
	MediaID  string                      `json:"media_id"`
	Segments []TranscriptSegmentResponse `json:"segments"`
}

// Handler implementations

func (h *Handler) SubmitMedia(c *fiber.Ctx) error {
	var req SubmitRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid request body"})
	}

	media, err := h.svc.SubmitMediaForTranscription(c.Context(), req.Filepath, req.OriginalFilename, req.Language)
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.Status(http.StatusAccepted).JSON(SubmitResponse{
		MediaID:   media.MediaID,
		Status:    media.Status,
		CreatedAt: media.CreatedAt,
	})
}

func (h *Handler) GetMediaDetails(c *fiber.Ctx) error {
	mediaID := c.Params("media_id")
	if mediaID == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "media_id is required"})
	}

	media, err := h.svc.GetMediaDetails(c.Context(), mediaID)
	if err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
	}

	// Fetch transcript count
	transcripts, err := h.svc.GetMediaTranscript(c.Context(), mediaID)
	transcriptCount := 0
	if err == nil {
		transcriptCount = len(transcripts)
	}

	return c.JSON(MediaDetailsResponse{
		MediaID:          media.MediaID,
		Filepath:         media.Filepath,
		OriginalFilename: media.OriginalFilename,
		Status:           media.Status,
		Duration:         media.Duration,
		FileSize:         media.FileSize,
		MediaType:        media.MediaType,
		TranscriptCount:  transcriptCount,
		CreatedAt:        media.CreatedAt,
	})
}

func (h *Handler) GetMediaTranscript(c *fiber.Ctx) error {
	mediaID := c.Params("media_id")
	if mediaID == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "media_id is required"})
	}

	transcripts, err := h.svc.GetMediaTranscript(c.Context(), mediaID)
	if err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
	}

	segments := make([]TranscriptSegmentResponse, len(transcripts))
	for i, t := range transcripts {
		segments[i] = TranscriptSegmentResponse{
			Text:    t.Text,
			StartMs: t.StartMs,
			EndMs:   t.EndMs,
		}
	}

	return c.JSON(TranscriptResponse{
		MediaID:  mediaID,
		Segments: segments,
	})
}

func (h *Handler) SearchMedia(c *fiber.Ctx) error {
	q := c.Query("q")
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "10"))

	results, total, err := h.svc.SearchMediaByText(c.Context(), q, page, limit)
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	type SearchItem struct {
		MediaID          string  `json:"media_id"`
		TranscriptID     string  `json:"transcript_id"`
		OriginalFilename string  `json:"original_filename"`
		Text             string  `json:"text"`
		StartMs          int     `json:"start_ms"`
		EndMs            int     `json:"end_ms"`
		Rank             float64 `json:"rank,omitempty"`
	}

	items := make([]SearchItem, len(results))
	for i, r := range results {
		items[i] = SearchItem{
			MediaID:          r.MediaID,
			TranscriptID:     r.TranscriptID,
			OriginalFilename: r.OriginalFilename,
			Text:             r.Text,
			StartMs:          r.StartMs,
			EndMs:            r.EndMs,
			Rank:             r.Rank,
		}
	}

	return c.JSON(fiber.Map{
		"results": items,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (h *Handler) ListMedia(c *fiber.Ctx) error {
	var status *string
	statusParam := c.Query("status")
	if statusParam != "" {
		status = &statusParam
	}

	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "20"))

	results, total, err := h.svc.ListAllMedia(c.Context(), status, page, limit)
	if err != nil {
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	type ListItem struct {
		MediaID          string    `json:"media_id"`
		OriginalFilename string    `json:"original_filename"`
		Status           string    `json:"status"`
		Duration         *int      `json:"duration,omitempty"`
		CreatedAt        time.Time `json:"created_at"`
	}

	items := make([]ListItem, len(results))
	for i, r := range results {
		items[i] = ListItem{
			MediaID:          r.MediaID,
			OriginalFilename: r.OriginalFilename,
			Status:           r.Status,
			Duration:         r.Duration,
			CreatedAt:        r.CreatedAt,
		}
	}

	return c.JSON(fiber.Map{
		"results": items,
		"total":   total,
		"page":    page,
		"limit":   limit,
	})
}

func (h *Handler) DeleteMedia(c *fiber.Ctx) error {
	mediaID := c.Params("media_id")
	if mediaID == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "media_id is required"})
	}

	err := h.svc.DeleteMediaAndTranscripts(c.Context(), mediaID)
	if err != nil {
		return c.Status(http.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
	}

	return c.JSON(fiber.Map{
		"message": "Media deleted successfully",
	})
}

func (h *Handler) TranscriptionCallback(c *fiber.Ctx) error {
	mediaID := c.Query("media_id")
	if mediaID == "" {
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "media_id query parameter is required"})
	}

	var callback entities.TranscriptionCallback
	if err := c.BodyParser(&callback); err != nil {
		log.Printf("Error decoding callback payload: %v", err)
		return c.Status(http.StatusBadRequest).JSON(fiber.Map{"error": "Invalid callback payload"})
	}

	err := h.svc.HandleTranscriptionCallback(c.Context(), mediaID, &callback)
	if err != nil {
		log.Printf("Error handling callback: %v", err)
		return c.Status(http.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	return c.JSON(fiber.Map{
		"status": "callback received",
	})
}
