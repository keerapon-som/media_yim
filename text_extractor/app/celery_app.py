import logging
from celery import Celery
from celery.signals import worker_process_init
from app.config import settings

logger = logging.getLogger(__name__)

# Initialize Celery with Redis as broker and backend
celery = Celery(
    "text_extractor",
    broker=settings.REDIS_URL,
    backend=settings.REDIS_URL,
    include=["app.tasks"]
)

# Apply Celery configuration
celery.conf.update(
    task_serializer="json",
    result_serializer="json",
    accept_content=["json"],
    timezone="UTC",
    enable_utc=True,
    # Configure concurrency limit from settings
    worker_concurrency=settings.CELERY_CONCURRENCY,
    # Keep task states and track started tasks
    task_track_started=True,
)

@worker_process_init.connect
def preload_whisper_model(*args, **kwargs):
    """
    Preload the WhisperModel into memory when the worker process initializes.
    This avoids loading overhead during the first transcription task.
    """
    logger.info("Worker process starting. Preloading WhisperModel...")
    try:
        from app.whisper_model import WhisperModelSingleton
        WhisperModelSingleton.get_instance()
        logger.info("WhisperModel preloaded successfully on worker startup.")
    except Exception as e:
        logger.error(f"Critical error preloading WhisperModel on startup: {e}")
