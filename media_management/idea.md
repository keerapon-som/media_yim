# Media Management Service

## Overview
Service สำหรับจัดการไฟล์ media (video/audio) และ transcript โดยทำงานร่วมกับ **text_extractor** service (speech-to-text)

## Architecture

### Folder Structure
```
media_management/
├── adapter/
│   ├── media_library.go      # Database operations (PostgreSQL)
│   └── text_extractor.go     # Call text_extractor API
├── entities/
│   └── (all structs)
├── service/
│   └── media_management.go   # Business logic layer
├── restapi/
│   └── (HTTP handlers)
├── repository/
│   └── media_docs_repo.go
└── util/
```

---

## Database Schema

### 1. `media` Table
```sql
CREATE TABLE media (
    media_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    filepath TEXT NOT NULL,
    original_filename TEXT NOT NULL,
    file_size BIGINT,
    duration INTEGER,  -- milliseconds
    media_type VARCHAR(20),  -- 'video' or 'audio'
    status VARCHAR(20) NOT NULL DEFAULT 'pending',  -- pending, transcribing, completed, failed
    latest_transcription_key VARCHAR(255),
    language VARCHAR(10),  -- ISO 639-3 code (tha, eng, etc.)
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_media_status ON media(status);
CREATE INDEX idx_media_created_at ON media(created_at DESC);
```

### 2. `media_transcript` Table
```sql
CREATE TABLE media_transcript (
    transcript_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_id UUID NOT NULL REFERENCES media(media_id) ON DELETE CASCADE,
    text TEXT NOT NULL,
    start_ms INTEGER NOT NULL,  -- milliseconds
    end_ms INTEGER NOT NULL,    -- milliseconds
    sequence_order INTEGER NOT NULL,  -- order of segment in transcript
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_transcript_media_id ON media_transcript(media_id);
CREATE INDEX idx_transcript_sequence ON media_transcript(media_id, sequence_order);
CREATE INDEX idx_transcript_text_search ON media_transcript USING gin(to_tsvector('simple', text));
```

### 3. `media_process_history` Table
```sql
CREATE TABLE media_process_history (
    history_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_id UUID NOT NULL REFERENCES media(media_id) ON DELETE CASCADE,
    idempotency_key VARCHAR(255) NOT NULL,
    process_type VARCHAR(50) NOT NULL DEFAULT 'transcription',
    status VARCHAR(20) NOT NULL,  -- queued, processing, completed, failed
    error_message TEXT,
    retry_count INTEGER DEFAULT 0,
    started_at TIMESTAMP,
    completed_at TIMESTAMP,
    callback_received_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_history_media_id ON media_process_history(media_id);
CREATE INDEX idx_history_idempotency ON media_process_history(idempotency_key);
CREATE INDEX idx_history_status ON media_process_history(status);
```

---

## API Endpoints

### Public Endpoints

#### 1. Submit Media for Processing
```
POST /api/v1/media/submit
```
**Request Body:**
```json
{
  "filepath": "/path/to/video.mp4",
  "original_filename": "video.mp4",
  "language": "tha"  // optional
}
```
**Response:**
```json
{
  "media_id": "uuid",
  "status": "pending",
  "created_at": "2026-06-06T10:00:00Z"
}
```

#### 2. Get Media Details
```
GET /api/v1/media/:media_id
```
**Response:**
```json
{
  "media_id": "uuid",
  "filepath": "/path/to/video.mp4",
  "status": "completed",
  "duration": 120000,
  "transcript_count": 45,
  "created_at": "2026-06-06T10:00:00Z"
}
```

#### 3. Get Transcript
```
GET /api/v1/media/:media_id/transcript
```
**Response:**
```json
{
  "media_id": "uuid",
  "segments": [
    {
      "text": "สวัสดีครับ",
      "start_ms": 0,
      "end_ms": 2500
    },
    {
      "text": "วันนี้เราจะมาพูดถึง",
      "start_ms": 2500,
      "end_ms": 5000
    }
  ]
}
```

#### 4. Search by Text (Vector Search)
```
POST /api/v1/meTranscript by Text
```
GET /api/v1/media/search?q=keyword&page=1&limit=10
```
**Response:**
```json
{
  "results": [
    {
      "media_id": "uuid",
      "transcript_id": "uuid",
      "original_filename": "video.mp4",
      "text": "เราจะมาพูดถึงการเมืองไทย...",
      "start_ms": 10000,
      "end_ms": 15000
    }
  ],
  "total": 25,
  "page": 1,
  "limit": 10
}
```

#### 5. List Media
```
GET /api/v1/media?page=1&limit=20&status=completed
```
**Response:**
```json
{
  "results": [
    {
      "media_id": "uuid",
      "original_filename": "video1.mp4",
      "status": "completed",
      "duration": 120000,
      "created_at": "2026-06-06T10:00:00Z"
    }
  ],
  "total": 100,
  "page": 1,
  "limit": 20
}
```

#### 6. Delete Media
```
DELETE /api/v1/media/:media_id
```
**Response:**
```json
{
  "message": "Media deleted successfully"
}
### Callback Endpoints (Internal)

#### 7. Receive Transcription Callback
```


#### 8. Receive Embedding Callback
```
POST /api/v1/callback/embedding
```
**Request Body:** (from vector_embedding)
```json
{
  "status": "success",
  "description": "embedding generation done",
  "result": {
    "vector": [0.123, -0.456, ...],
    "dimension": 768,
    "model": "nomic-embed-text"
  },
  "timestamp": 1672531230000,
  "idempotency_key": "unique-embed-key"
}
```

---

## Processing Flow

### Complete Flow:
```
1. User submits media
   └─> Save to `media` table (status: pending)
   └─> Generate idempotency_key (e.g., "media-{media_id}-transcript")
   └─> Log to `media_process_history` (status: queued)

2. Call text_extractor API
   └─> POST to http://text_extractor:8000/transcribe
   └─> Body: { filepath, idempotencyKey, language, callbackURL }
   └─> Update `media` status to "transcribing"
   └─> Update history (status: processing, started_at)

3. Wait for transcription callback
   └─> Receive at /api/v1/callback/transcription
   └─> Save segments to `media_transcript` (without vector yet)
   └─> Update history (status: completed, completed_at, callback_received_at)
Transcription Flow (Phase 1):
```
1. User submits media via POST /api/v1/media/submit
   ├─> Validate filepath
   ├─> Save to `media` table (status: pending)
   ├─> Generate idempotency_key: "media-{media_id}-transcript-{timestamp}"
   └─> Return media_id to user immediately

2. Service triggers transcription job
   ├─> Create record in `media_process_history` (status: queued, process_type: transcription)
   ├─> POST to text_extractor: http://text_extractor:8000/transcribe
   │   Body: {
   │     "filepath": "/path/to/video.mp4",
   │     "idempotencyKey": "media-{uuid}-transcript-{timestamp}",
   │     "language": "tha",  // optional
   │     "callbackURL": "http://media_management:8080/api/v1/callback/transcription"
   │   }
   ├─> Update `media` status to "transcribing"
   └─> Update `media_process_history` (status: processing, started_at: NOW())

3. text_extractor processes (asynchronous)
   ├─> Downloads/locates file
   ├─> Runs Whisper model
   └─> Sends callback when done

4. Receive callback at POST /api/v1/callback/transcription
   ├─> Validate idempotency_key matches a pending job
   ├─> Check status in callback payload
   │

# Callback URLs (our own endpoints)
CALLBACK_BASE_URL=http://localhost:8080

# Server
PORT=8080
LOG_LEVEL=info  - end_ms
   │   │   - sequence_order (index)
   │   ├─> Update `media` status to "completed"
   │   ├─> Update `media` latest_transcription_key
   │   └─> Update `media_process_history`:
   │       - status: completed
   │       - completed_at: NOW()
   │       - callback_received_at: NOW()
   │
   └─> If status = "failed":
       ├─> Update `media` status to "failed"
       └─> Update `media_process_history`:
           - status: failed
           - error_message: from callback description
           - completed_at: NOW()
           - callback_received_at: NOW()

# Server
PORT=8080
```

---

## Key Implementation Notes

### 1. Idempotency Key Generation
```go
import (
    "fmt"
    "time"
)

// Generate unique key for transcription job
func GenerateTranscriptionKey(mediaID string) string {
    timestamp := time.Now().Unix()
    return fmt.Sprintf("media-%s-transcript-%d", mediaID, timestamp)
}
```

### 2. Text Search (PostgreSQL Full-Text Search)
```sql
-- Search transcript by keyword
SELECT 
    mt.transcript_id,
    mt.media_id,
    m.original_filename,
    mt.text,
    mt.start_ms,
    mt.end_ms,
    ts_rank(to_tsvector('simple', mt.text), query) AS rank
FROM media_transcript mt
JOIN media m ON m.media_id = mt.media_id
CROSS JOIN plainto_tsquery('simple', $1) AS query
WHERE to_tsvector('simple', mt.text) @@ query
ORDER BY rank DESC
LIMIT 10;
```

### 3. Error Handling & Retry
- Store error_message in `media_process_history`
- Track retry_count (max 3 attempts)
- Exponential backoff: 30s, 60s, 120s
- Update media.status to "failed" if all retries exhausted
- Failed jobs can be manually retried via API

### 4. Callback Security (Simple)
- **API Spec**: `../text_extractor/app/api_spec.md`
- **Submit Job**: `POST /transcribe`
- **Check Status**: `GET /status/{idempotency_key}`
- **Docker Network**: `media_network` (if using docker-compose)
- **Callback**: Must be able to reach media_management service

---

## Go Entities (Structs)

```go
// entities/media.go
type Media struct {
    MediaID                 string    `json:"media_id" db:"media_id"`
    Filepath                string    `json:"filepath" db:"filepath"`
    OriginalFilename        string    `json:"original_filename" db:"original_filename"`
    FileSize                *int64    `json:"file_size,omitempty" db:"file_size"`
    Duration                *int      `json:"duration,omitempty" db:"duration"`
    MediaType               *string   `json:"media_type,omitempty" db:"media_type"`
    Status                  string    `json:"status" db:"status"`
    LatestTranscriptionKey  *string   `json:"latest_transcription_key,omitempty" db:"latest_transcription_key"`
    Language                *string   `json:"language,omitempty" db:"language"`
    CreatedAt               time.Time `json:"created_at" db:"created_at"`
    UpdatedAt               time.Time `json:"updated_at" db:"updated_at"`
}

// entities/transcript.go
type Transcript struct {
    TranscriptID   string    `json:"transcript_id" db:"transcript_id"`
    MediaID        string    `json:"media_id" db:"media_id"`
    Text           string    `json:"text" db:"text"`
    StartMs        int       `json:"start_ms" db:"start_ms"`
    EndMs          int       `json:"end_ms" db:"end_ms"`
    SequenceOrder  int       `json:"sequence_order" db:"sequence_order"`
    CreatedAt      time.Time `json:"created_at" db:"created_at"`
}

// entities/process_history.go
type ProcessHistory struct {
    HistoryID           string     `json:"history_id" db:"history_id"`
    MediaID             string     `json:"media_id" db:"media_id"`
    IdempotencyKey      string     `json:"idempotency_key" db:"idempotency_key"`
    ProcessType         string     `json:"process_type" db:"process_type"`
    Status              string     `json:"status" db:"status"`
    ErrorMessage        *string    `json:"error_message,omitempty" db:"error_message"`
    RetryCount          int        `json:"retry_count" db:"retry_count"`
    StartedAt           *time.Time `json:"started_at,omitempty" db:"started_at"`
    CompletedAt         *time.Time `json:"completed_at,omitempty" db:"completed_at"`
    CallbackReceivedAt  *time.Time `json:"callback_received_at,omitempty" db:"callback_received_at"`
    CreatedAt           time.Time  `json:"created_at" db:"created_at"`
}

// entities/callback.go
type TranscriptionCallback struct {
    Status          string                     `json:"status"`
    Description     string                     `json:"description"`
    Result          []TranscriptionSegment     `json:"result"`
    Timestamp       int64                      `json:"timestamp"`
    IdempotencyKey  string                     `json:"idempotency_key"`
}

type TranscriptionSegment struct {
    Text  string `json:"text"`
    Start int    `json:"start"`  // milliseconds
    End   int    `json:"end"`    // milliseconds
}
```

---

## Implementation Checklist

### Phase 1: Basic Setup
- [ ] Setup Go project structure
- [ ] Setup PostgreSQL database
- [ ] Create database migration files
- [ ] Setup environment variables
- [ ] Create all entity structs

### Phase 2: Database Layer (adapter/media_library.go)
- [ ] CreateMedia()
- [ ] GetMediaByID()
- [ ] UpdateMediaStatus()
- [ ] InsertTranscripts() - bulk insert
- [ ] GetTranscriptsByMediaID()
- [ ] SearchTranscripts() - full-text search
- [ ] ListMedia() - with pagination
- [ ] DeleteMedia()
- [ ] CreateProcessHistory()
- [ ] UpdateProcessHistory()
- [ ] GetProcessHistoryByIdempotencyKey()

### Phase 3: External API Layer (adapter/text_extractor.go)
- [ ] SubmitTranscriptionJob() - POST to text_extractor
- [ ] CheckTranscriptionStatus() - GET status

### Phase 4: Business Logic (service/media_management.go)
- [ ] SubmitMediaForTranscription()
  - Save media to DB
  - Generate idempotency key
  - Call text_extractor API
  - Log to process history
- [ ] HandleTranscriptionCallback()
  - Validate callback
  - Save transcripts
  - Update media status
  - Update process history
- [ ] GetMediaDetails()
- [ ] GetMediaTranscript()
- [ ] SearchMediaByText()
- [ ] ListAllMedia()
- [ ] DeleteMediaAndTranscripts()

### Phase 5: REST API (restapi/)
- [ ] POST /api/v1/media/submit
- [ ] GET /api/v1/media/:media_id
- [ ] GET /api/v1/media/:media_id/transcript
- [ ] GET /api/v1/media/search
- [ ] GET /api/v1/media
- [ ] DELETE /api/v1/media/:media_id
- [ ] POST /api/v1/callback/transcription
- [ ] Health check endpoint

### Phase 6: Error Handling & Edge Cases
- [ ] Handle duplicate submissions (idempotency)
- [ ] Handle callback timeouts
- [ ] Implement retry logic for failed jobs
- [ ] Validate file paths before sending to text_extractor
- [ ] Handle malformed callback payloads

---

## Future Enhancements (Phase 2+)
- [ ] Vector embedding integration for semantic search
- [ ] Support multiple languages per media
- [ ] Speaker diarization
- [ ] Export transcript to SRT/VTT format
- [ ] Media thumbnail generation
- [ ] Audio waveform visualization
- [ ] WebSocket for real-time status updates
- [ ] Background worker for retry failed jobs
- [ ] Admin dashboard for monitoring
## Service Integration

### text_extractor (Port 8000)
- API Spec: `./text_extractor/app/api_spec.md`
- Submit: `POST /transcribe`
- Check: `GET /status/{idempotency_key}`

### vector_embedding (Port 8001)
- API Spec: `./vector_embedding/app/api_spec.md`
- Submit: `POST /embed`
- Check: `GET /status/{idempotency_key}`

---

## Future Enhancements (Not in MVP)
- [ ] Batch embedding generation
- [ ] Support multiple languages per media
- [ ] Speaker diarization
- [ ] Export transcript to SRT/VTT format
- [ ] Media thumbnail generation
- [ ] Audio waveform visualization
- [ ] Pagination for large transcripts
- [ ] WebSocket for real-time status updates