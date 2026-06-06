from faster_whisper import WhisperModel

model = WhisperModel(
    "large-v3",
    device="cuda",
    compute_type="float16"
)

segments, info = model.transcribe("./media/มีความสุขไหม？ (ไลฟ์ 257) [TXZPOVvdr6k].mp4")

for segment in segments:
    print(segment.text)

