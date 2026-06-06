import json
import logging
from typing import Optional, Tuple, Dict, Any
import redis
from app.config import settings

logger = logging.getLogger(__name__)

# States for Idempotency
STATE_PENDING = "PENDING"
STATE_PROCESSING = "PROCESSING"
STATE_SUCCESS = "SUCCESS"
STATE_FAILED = "FAILED"

class IdempotencyManager:
    def __init__(self):
        self.redis_client = redis.Redis.from_url(settings.REDIS_URL, decode_responses=True)
        self.ttl = settings.IDEMPOTENCY_TTL_SECONDS

    def _get_key(self, idempotency_key: str) -> str:
        return f"idempotency:{idempotency_key}"

    def get_status_and_result(self, idempotency_key: str) -> Tuple[Optional[str], Optional[Dict[str, Any]]]:
        """
        Retrieves the current state and optional result for an idempotency key.
        Returns Tuple[status, result] or Tuple[None, None] if key doesn't exist.
        """
        key = self._get_key(idempotency_key)
        try:
            data_str = self.redis_client.get(key)
            if not data_str:
                return None, None
            
            data = json.loads(data_str)
            return data.get("status"), data.get("result")
        except Exception as e:
            logger.error(f"Error reading idempotency key {idempotency_key} from Redis: {e}")
            return None, None

    def set_state(self, idempotency_key: str, status: str, result: Optional[Dict[str, Any]] = None) -> bool:
        """
        Sets the state and optional result for an idempotency key with a TTL.
        """
        key = self._get_key(idempotency_key)
        payload = {
            "status": status,
            "result": result
        }
        try:
            self.redis_client.set(
                key,
                json.dumps(payload),
                ex=self.ttl
            )
            return True
        except Exception as e:
            logger.error(f"Error setting idempotency key {idempotency_key} state in Redis: {e}")
            return False

    def acquire_lock(self, idempotency_key: str, timeout: int = 10) -> bool:
        """
        Acquire a temporary lock for an idempotency key to prevent race conditions
        when multiple identical requests arrive at the exact same millisecond.
        """
        lock_key = f"lock:{idempotency_key}"
        try:
            # nx=True sets only if the key doesn't exist
            return bool(self.redis_client.set(lock_key, "1", ex=timeout, nx=True))
        except Exception as e:
            logger.error(f"Error acquiring lock for {idempotency_key}: {e}")
            return False

    def release_lock(self, idempotency_key: str):
        """
        Release the temporary lock.
        """
        lock_key = f"lock:{idempotency_key}"
        try:
            self.redis_client.delete(lock_key)
        except Exception as e:
            logger.error(f"Error releasing lock for {idempotency_key}: {e}")
