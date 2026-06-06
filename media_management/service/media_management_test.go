package service

import (
	"strings"
	"testing"
)

func TestGenerateTranscriptionKey(t *testing.T) {
	mediaID := "test-uuid"
	key := GenerateTranscriptionKey(mediaID)

	if !strings.HasPrefix(key, "media-"+mediaID+"-transcript-") {
		t.Errorf("expected key to start with 'media-%s-transcript-', got '%s'", mediaID, key)
	}
}
