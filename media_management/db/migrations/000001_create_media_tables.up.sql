CREATE TABLE IF NOT EXISTS media (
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

CREATE INDEX IF NOT EXISTS idx_media_status ON media(status);
CREATE INDEX IF NOT EXISTS idx_media_created_at ON media(created_at DESC);

CREATE TABLE IF NOT EXISTS media_transcript (
    transcript_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    media_id UUID NOT NULL REFERENCES media(media_id) ON DELETE CASCADE,
    text TEXT NOT NULL,
    start_ms INTEGER NOT NULL,  -- milliseconds
    end_ms INTEGER NOT NULL,    -- milliseconds
    sequence_order INTEGER NOT NULL,  -- order of segment in transcript
    embedding REAL[],           -- Real array to support future vector embeddings
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_transcript_media_id ON media_transcript(media_id);
CREATE INDEX IF NOT EXISTS idx_transcript_sequence ON media_transcript(media_id, sequence_order);
CREATE INDEX IF NOT EXISTS idx_transcript_text_search ON media_transcript USING gin(to_tsvector('simple', text));

CREATE TABLE IF NOT EXISTS media_process_history (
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

CREATE INDEX IF NOT EXISTS idx_history_media_id ON media_process_history(media_id);
CREATE INDEX IF NOT EXISTS idx_history_idempotency ON media_process_history(idempotency_key);
CREATE INDEX IF NOT EXISTS idx_history_status ON media_process_history(status);
