import os
import time
import httpx
import tempfile
import logging
import urllib.parse
from celery.exceptions import MaxRetriesExceededError
from app.celery_app import celery
from app.whisper_model import WhisperModelSingleton
from app.idempotency import (
    IdempotencyManager,
    STATE_SUCCESS,
    STATE_FAILED,
    STATE_PROCESSING
)
from app.config import settings

logger = logging.getLogger(__name__)

def is_url(path: str) -> bool:
    """Check if the provided path is a web URL."""
    parsed = urllib.parse.urlparse(path)
    return bool(parsed.scheme and parsed.netloc)

def download_file(url: str) -> str:
    """Download a file from an HTTP/HTTPS URL to a temporary path."""
    logger.info(f"Downloading file from URL: {url}")
    # We specify delete=False because other processes/threads will open this file
    temp_file = tempfile.NamedTemporaryFile(delete=False, suffix=".mp4")
    temp_file_path = temp_file.name
    temp_file.close()
    
    try:
        with httpx.Client(timeout=60.0) as client:
            with client.stream("GET", url) as response:
                response.raise_for_status()
                with open(temp_file_path, "wb") as f:
                    for chunk in response.iter_bytes():
                        f.write(chunk)
        logger.info(f"Downloaded URL to local path: {temp_file_path}")
        return temp_file_path
    except Exception as e:
        if os.path.exists(temp_file_path):
            os.remove(temp_file_path)
        raise e

def resolve_filepath(filepath: str) -> str:
    """
    Tries to locate the local file based on standard and mount directory patterns.
    """
    # 1. Direct path check
    if os.path.exists(filepath):
        logger.info(f"File found at direct absolute path: {filepath}")
        return filepath
    
    # 2. Check directly under the media mount directory
    filename = os.path.basename(filepath)
    mounted_path = os.path.join(settings.MEDIA_MOUNT_DIR, filename)
    if os.path.exists(mounted_path):
        logger.info(f"Resolved file to mounted volume: {mounted_path}")
        return mounted_path

    # 3. Check relative to media mount directory (for subdirectories)
    mounted_relative_path = os.path.join(settings.MEDIA_MOUNT_DIR, filepath.lstrip("/"))
    if os.path.exists(mounted_relative_path):
        logger.info(f"Resolved file to mounted relative path: {mounted_relative_path}")
        return mounted_relative_path
        
    raise FileNotFoundError(
        f"File not found: {filepath}. "
        f"Attempted to check direct path and mapped directories under '{settings.MEDIA_MOUNT_DIR}'."
    )

def map_language_code(lang: str | None) -> str | None:
    """
    Map common 3-letter language codes to 2-letter codes required by faster-whisper.
    """
    if not lang:
        return None
    lang = lang.lower().strip()
    mapping = {
        "tha": "th",
        "eng": "en",
        "zho": "zh",
        "jpn": "ja",
        "kor": "ko",
        "deu": "de",
        "fra": "fr",
        "spa": "es",
        "rus": "ru",
        "vie": "vi",
        "ind": "id",
        "msa": "ms"
    }
    return mapping.get(lang, lang)

@celery.task(bind=True, max_retries=5)
def send_callback_task(self, callback_url: str, payload: dict):
    """
    Send the transcription results back to the requested callback URL with exponential retries.
    """
    logger.info(f"Sending callback to {callback_url} (Attempt {self.request.retries + 1})...")
    try:
        with httpx.Client(timeout=15.0) as client:
            response = client.post(callback_url, json=payload)
            response.raise_for_status()
            logger.info(f"Callback delivered successfully to {callback_url}. Status code: {response.status_code}")
    except httpx.HTTPError as exc:
        logger.warning(f"Callback request failed: {exc}. Retrying...")
        # Exponential backoff: 2^retries * 15 seconds (e.g. 15s, 30s, 60s, 120s, 240s)
        countdown = (2 ** self.request.retries) * 15
        try:
            self.retry(exc=exc, countdown=countdown)
        except MaxRetriesExceededError:
            logger.error(f"Failed to deliver callback to {callback_url} after maximum retries.")

@celery.task(bind=True)
def transcribe_task(self, filepath: str, idempotency_key: str, language: str | None, callback_url: str):
    """
    Executes Whisper transcribing process in background worker.
    """
    logger.info(f"Starting transcription task for key={idempotency_key}, file={filepath}")
    
    idempotency_mgr = IdempotencyManager()
    idempotency_mgr.set_state(idempotency_key, STATE_PROCESSING)
    
    local_path = None
    is_temp = False
    
    try:
        # Step 1: Fetch/Locate File
        if is_url(filepath):
            local_path = download_file(filepath)
            is_temp = True
        else:
            local_path = resolve_filepath(filepath)
        
        # Step 2: Initialize / retrieve preloaded Whisper Model
        model = WhisperModelSingleton.get_instance()
        
        # Map 3-letter language code to 2-letter if applicable
        mapped_lang = map_language_code(language)
        
        logger.info(f"Beginning faster-whisper transcription on {local_path} (Language: {mapped_lang or 'Auto-Detect'})")
        
        # Execute transcription
        # beam_size=5 is standard for a good balance of accuracy and speed
        segments, info = model.transcribe(
            local_path,
            language=mapped_lang,
            beam_size=5
        )
        
        # Format segments into the requested response schema
        result_segments = []
        for segment in segments:
            logger.info(f"Transcribed segment: [{segment.start:.2f}s - {segment.end:.2f}s] {segment.text.strip()}")
            result_segments.append({
                "text": segment.text.strip(),
                "start": int(segment.start * 1000),  # Convert float seconds to integer milliseconds
                "end": int(segment.end * 1000)      # Convert float seconds to integer milliseconds
            })
            
        # Step 3: Format the Successful Response
        response_payload = {
            "status": "success",
            "description": "text to speech done",
            "result": result_segments,
            "timestamp": int(time.time() * 1000),
            "idempotency_key": idempotency_key
        }
        
        logger.info(f"Transcription succeeded for {idempotency_key}. Transcribed {len(result_segments)} segments.")
        
        # Save state & results to Redis
        idempotency_mgr.set_state(idempotency_key, STATE_SUCCESS, response_payload)
        
        # Trigger callback dispatch
        send_callback_task.delay(callback_url, response_payload)
        
    except Exception as e:
        logger.error(f"Error during transcription task for key={idempotency_key}: {e}", exc_info=True)
        
        # Format failed response payload
        failure_payload = {
            "status": "failed",
            "description": f"Transcription failed: {str(e)}",
            "result": [],
            "timestamp": int(time.time() * 1000),
            "idempotency_key": idempotency_key
        }
        
        # Save failure state to Redis
        idempotency_mgr.set_state(idempotency_key, STATE_FAILED, failure_payload)
        
        # Notify callback URL of failure
        send_callback_task.delay(callback_url, failure_payload)
        
    finally:
        # Always clean up download file if it was a temporary remote file
        if is_temp and local_path and os.path.exists(local_path):
            try:
                os.remove(local_path)
                logger.info(f"Cleaned up temporary downloaded file: {local_path}")
            except Exception as e:
                logger.error(f"Failed to delete temp file {local_path}: {e}")
