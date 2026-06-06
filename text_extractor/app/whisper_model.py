import logging
from faster_whisper import WhisperModel
from app.config import settings

logger = logging.getLogger(__name__)

class WhisperModelSingleton:
    _instance = None

    @classmethod
    def get_instance(cls) -> WhisperModel:
        if cls._instance is None:
            logger.info(
                f"Initializing WhisperModel (Model: {settings.WHISPER_MODEL_SIZE}, "
                f"Device: {settings.WHISPER_DEVICE}, Compute Type: {settings.WHISPER_COMPUTE_TYPE})..."
            )
            try:
                # Load the model using settings
                cls._instance = WhisperModel(
                    model_size_or_path=settings.WHISPER_MODEL_SIZE,
                    device=settings.WHISPER_DEVICE,
                    compute_type=settings.WHISPER_COMPUTE_TYPE
                )
                logger.info("WhisperModel successfully preloaded into memory.")
            except Exception as e:
                logger.error(f"Failed to load WhisperModel: {e}")
                raise e
        return cls._instance
