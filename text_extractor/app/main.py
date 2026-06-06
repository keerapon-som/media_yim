import time
import logging
from typing import Optional, Dict, Any
from fastapi import FastAPI, HTTPException, status
from pydantic import BaseModel, Field
from app.idempotency import (
    IdempotencyManager,
    STATE_PENDING,
    STATE_PROCESSING,
    STATE_SUCCESS,
    STATE_FAILED
)
from app.tasks import transcribe_task

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s - %(name)s - %(levelname)s - %(message)s"
)
logger = logging.getLogger(__name__)

app = FastAPI(
    title="Speech-to-Text Text Extractor",
    description="High-performance asynchronous Speech-to-Text service utilizing faster-whisper and Celery/Redis.",
    version="1.0.0"
)

class TranscribeRequest(BaseModel):
    filepath: str = Field(..., description="Path to video/audio file on host or remote HTTP/HTTPS URL")
    idempotencyKey: str = Field(..., description="Unique idempotency key to prevent double processing")
    language: Optional[str] = Field(None, description="ISO language code, e.g. 'tha' (Thai), 'eng' (English)")
    callbackURL: str = Field(..., description="URL to send the POST callback notification upon completion or failure")

    model_config = {
        "json_schema_extra": {
            "example": {
                "filepath": "/abc/xxx/example.mp4",
                "idempotencyKey": "xxxasbbfbfsfxx",
                "language": "tha",
                "callbackURL": "http://abcddxxx/receive?workflowid=dfkskdovdpog"
            }
        }
    }

@app.get("/")
def read_root():
    """Health check endpoint."""
    return {
        "service": "Speech-to-Text Text Extractor",
        "status": "healthy",
        "timestamp": int(time.time() * 1000)
    }

@app.post("/transcribe", status_code=status.HTTP_202_ACCEPTED)
def transcribe(payload: TranscribeRequest):
    """
    Submit a Speech-to-Text transcription task asynchronously.
    Supports idempotency to prevent duplicate workloads.
    """
    idempotency_mgr = IdempotencyManager()
    idempotency_key = payload.idempotencyKey

    # Acquire lock to handle extremely rapid concurrent duplicates
    if not idempotency_mgr.acquire_lock(idempotency_key):
        raise HTTPException(
            status_code=status.HTTP_429_TOO_MANY_REQUESTS,
            detail="Duplicate request in progress. Please retry shortly."
        )

    try:
        # Check if the task already exists under this idempotency key
        state, cached_result = idempotency_mgr.get_status_and_result(idempotency_key)

        if state is not None:
            # Case 1: Job completed successfully -> Return the cached result immediately
            if state == STATE_SUCCESS and cached_result:
                logger.info(f"Idempotency hit (SUCCESS) for key: {idempotency_key}. Returning cached result.")
                return cached_result

            # Case 2: Job failed -> Allow retry by starting a new transcription task, or return cached failure
            # In our case, let's allow re-submitting failed tasks to let them retry.
            if state == STATE_FAILED:
                logger.info(f"Idempotency key {idempotency_key} was in FAILED state. Restarting transcription.")

            # Case 3: Job is pending or processing -> Notify client it is already running
            elif state in (STATE_PENDING, STATE_PROCESSING):
                logger.info(f"Idempotency hit (PROCESSING) for key: {idempotency_key}.")
                return {
                    "status": "processing",
                    "description": "Transcription job is currently in progress.",
                    "idempotency_key": idempotency_key,
                    "timestamp": int(time.time() * 1000)
                }

        # Initialize the state to PENDING so other requests know it's queued
        idempotency_mgr.set_state(idempotency_key, STATE_PENDING)

        # Dispatch Celery background task
        transcribe_task.delay(
            filepath=payload.filepath,
            idempotency_key=idempotency_key,
            language=payload.language,
            callback_url=payload.callbackURL
        )

        logger.info(f"Successfully queued transcription task for key: {idempotency_key}")

        return {
            "status": "queued",
            "description": "Transcription job has been queued.",
            "idempotency_key": idempotency_key,
            "timestamp": int(time.time() * 1000)
        }

    finally:
        # Always release the rate-limiting lock
        idempotency_mgr.release_lock(idempotency_key)

@app.get("/status/{idempotency_key}")
def get_status(idempotency_key: str):
    """
    Get the status and result of a transcription job by its idempotency key.
    Useful for polling status.
    """
    idempotency_mgr = IdempotencyManager()
    state, result = idempotency_mgr.get_status_and_result(idempotency_key)

    if state is None:
        raise HTTPException(
            status_code=status.HTTP_404_NOT_FOUND,
            detail=f"No transcription job found for idempotency key: {idempotency_key}"
        )

    # If the job succeeded, return the final result
    if state == STATE_SUCCESS and result:
        return result

    # If the job failed, return the cached failure payload
    if state == STATE_FAILED and result:
        return result

    # Otherwise return the active processing state
    return {
        "status": state.lower(),
        "description": f"Transcription job is currently {state.lower()}.",
        "idempotency_key": idempotency_key,
        "timestamp": int(time.time() * 1000)
    }
