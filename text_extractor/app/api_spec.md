# Speech-to-Text API Specification

This document provides the technical specification for using the asynchronous Speech-to-Text service.

## 1. Submit a Transcription Job

To start a transcription job, send a `POST` request to the `/transcribe` endpoint. The service will accept the request and process it in the background.

- **Endpoint**: `/transcribe`
- **Method**: `POST`
- **Status Code**: `202 Accepted`

### Request Body

The request body must be a JSON object with the following fields:

| Field          | Type   | Required | Description                                                                                             |
|----------------|--------|----------|---------------------------------------------------------------------------------------------------------|
| `filepath`     | string | Yes      | Absolute path to the video/audio file on the host machine or a remote HTTP/HTTPS URL.                   |
| `idempotencyKey`| string | Yes      | A unique key to prevent duplicate processing. If a job with the same key is submitted, it will be rejected if still processing, or the cached result will be returned if completed. |
| `language`     | string | No       | ISO 639-3 language code (e.g., `tha` for Thai, `eng` for English). If omitted, the language will be auto-detected. |
| `callbackURL`  | string | Yes      | The URL where the service will send a `POST` request with the transcription result upon completion or failure. |

**Example Request Body:**

```json
{
  "filepath": "/path/to/your/media.mp4",
  "idempotencyKey": "unique-job-id-12345",
  "language": "tha",
  "callbackURL": "https://your-service.com/api/transcription-callback"
}
```

### Responses

- **On Success (`202 Accepted`)**: The job has been successfully queued. The response body will indicate the status.

  ```json
  {
    "status": "queued",
    "description": "Transcription job has been queued.",
    "idempotency_key": "unique-job-id-12345",
    "timestamp": 1672531200000
  }
  ```

- **On Duplicate Request (`429 Too Many Requests`)**: A job with the same `idempotencyKey` is currently being processed.

  ```json
  {
    "detail": "Duplicate request in progress. Please retry shortly."
  }
  ```

### `curl` Example

```bash
curl -X POST "http://localhost:8000/transcribe" \
-H "Content-Type: application/json" \
-d '{
  "filepath": "/app/media/example.mp4",
  "idempotencyKey": "a-very-unique-key-for-this-job",
  "language": "eng",
  "callbackURL": "http://host.docker.internal:8080/callback"
}'
```

---

## 2. Receiving the Callback

Once the transcription job is complete, the service will send a `POST` request to the `callbackURL` you provided. Your application should be prepared to handle this request.

### Successful Transcription Payload

If the transcription is successful, the callback payload will have a `status` of `success` and include the transcribed text segments.

**Example Success Payload:**

```json
{
  "status": "success",
  "description": "text to speech done",
  "result": [
    {
      "text": "This is the first segment of the transcribed text.",
      "start": 0,
      "end": 5230
    },
    {
      "text": "And this is the second segment.",
      "start": 5230,
      "end": 8910
    }
  ],
  "timestamp": 1672531230000,
  "idempotency_key": "a-very-unique-key-for-this-job"
}
```

### Failed Transcription Payload

If the transcription fails, the `status` will be `failed`, and the `description` will contain the error message.

**Example Failure Payload:**

```json
{
  "status": "failed",
  "description": "Transcription failed: File not found or access denied.",
  "result": [],
  "timestamp": 1672531230000,
  "idempotency_key": "a-very-unique-key-for-this-job"
}
```

### Example Callback Receiver (Python/FastAPI)

Here is an example of a simple FastAPI endpoint to receive and log the callback from the transcription service.

```python
from fastapi import FastAPI, Request
import logging

# Configure logging
logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

app = FastAPI()

@app.post("/callback")
async def transcription_callback(request: Request):
    """
    Receives the callback from the Speech-to-Text service.
    """
    payload = await request.json()
    idempotency_key = payload.get("idempotency_key")

    logger.info(f"Received callback for idempotency key: {idempotency_key}")

    if payload.get("status") == "success":
        logger.info("Transcription SUCCEEDED.")
        # Process the successful transcription result
        # For example, save payload.get('result') to a database
    else:
        logger.error(f"Transcription FAILED: {payload.get('description')}")
        # Handle the failure case

    return {"status": "callback received"}

# To run this example:
# 1. Save it as a Python file (e.g., `callback_server.py`).
# 2. Install FastAPI and Uvicorn: pip install fastapi uvicorn
# 3. Run the server: uvicorn callback_server:app --host 0.0.0.0 --port 8080
```
