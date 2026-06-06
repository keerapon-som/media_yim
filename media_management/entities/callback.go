package entities

type TranscriptionCallback struct {
	Status         string                 `json:"status"`
	Description    string                 `json:"description"`
	Result         []TranscriptionSegment `json:"result"`
	Timestamp      int64                  `json:"timestamp"`
	IdempotencyKey string                 `json:"idempotency_key"`
}

type TranscriptionSegment struct {
	Text  string `json:"text"`
	Start int    `json:"start"` // milliseconds
	End   int    `json:"end"`   // milliseconds
}
