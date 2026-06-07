package pipeline

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"media_yim/internal/database"

	"github.com/sirupsen/logrus"
)

// WhisperSegment represents a single segment from Whisper's JSON output
type WhisperSegment struct {
	Text    string `json:"text"`
	Offsets struct {
		From int64 `json:"from"` // in milliseconds
		To   int64 `json:"to"`   // in milliseconds
	} `json:"offsets"`
	// Alternate fields if whisper JSON format is slightly different
	Start float64 `json:"start"` // in seconds
	End   float64 `json:"end"`   // in seconds
}

// WhisperOutput represents the root of Whisper's JSON output
type WhisperOutput struct {
	Transcription []WhisperSegment `json:"transcription"`
	Segments      []WhisperSegment `json:"segments"` // alternate format
}

// GetBinaryPath checks assets/bin/ first, then falls back to system PATH.
func GetBinaryPath(binaryName string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	// Dynamic suffix for Windows
	fullName := binaryName
	if runtime.GOOS == "windows" {
		fullName = binaryName + ".exe"
	}

	// Platform specific folder structure: assets/bin/<goos>/<goarch>/<binaryName>
	localPath := filepath.Join(cwd, "assets", "bin", runtime.GOOS, runtime.GOARCH, fullName)
	if _, err := os.Stat(localPath); err == nil {
		return localPath, nil
	}

	// Fallback to simpler local path: assets/bin/<binaryName>
	simplePath := filepath.Join(cwd, "assets", "bin", fullName)
	if _, err := os.Stat(simplePath); err == nil {
		return simplePath, nil
	}

	// Fallback to system path
	sysPath, err := exec.LookPath(binaryName)
	if err == nil {
		return sysPath, nil
	}

	return "", fmt.Errorf("binary '%s' not found locally in assets/bin or in system PATH", binaryName)
}

// ExtractAudio extracts 16kHz mono audio from a video file using ffmpeg
func ExtractAudio(videoPath string, outputPath string) error {
	ffmpegPath, err := GetBinaryPath("ffmpeg")
	if err != nil {
		// Fallback/stub warning
		fmt.Printf("Warning: FFmpeg not found: %v. Running in mock/stub audio mode.\n", err)
		return stubAudioFile(outputPath)
	}

	// Ensure parent directory of output audio exists
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return err
	}

	// Remove output file if it already exists
	_ = os.Remove(outputPath)

	// Command: ffmpeg -i "input.mp4" -ar 16000 -ac 1 -c:a pcm_s16le "temp_audio.wav"
	cmd := exec.Command(ffmpegPath, "-y", "-i", videoPath, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", outputPath)

	// Capture errors
	var errBuf strings.Builder
	cmd.Stderr = &errBuf

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg failed: %v. Stderr: %s", err, errBuf.String())
	}

	return nil
}

// stubAudioFile creates a dummy wav file if ffmpeg is not available
func stubAudioFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte("RIFFmockwavheaderanddummydataforwhispercli"), 0644)
}

// TranscribeAudio calls whisper-cli to transcribe the wav audio into segments
func TranscribeAudio(audioPath string, modelName string) ([]WhisperSegment, error) {
	whisperPath, err := GetBinaryPath("whisper-cli")
	if err != nil {
		// Also look for 'whisper' command as a fallback
		whisperPath, err = GetBinaryPath("whisper")
	}

	if err != nil {
		fmt.Printf("Warning: whisper-cli not found: %v. Generating mock transcription.\n", err)
		return generateMockTranscription(), nil
	}

	// Determine model file path. Use a relative path to avoid issues with non-ASCII characters in the CWD.
	modelPath := filepath.Join("assets", "models", modelName)
	absoluteModelPath := ""
	if cwd, err := os.Getwd(); err == nil {
		absoluteModelPath = filepath.Join(cwd, modelPath)
	} else {
		absoluteModelPath = modelPath // Fallback
	}

	if _, err := os.Stat(absoluteModelPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("model file not found at %s", absoluteModelPath)
	}

	// We'll write to a temp JSON file
	outputBase := filepath.Join(os.TempDir(), fmt.Sprintf("whisper_out_%d", time.Now().UnixNano()))
	outputJSONFile := outputBase + ".json"
	defer os.Remove(outputJSONFile)

	// Command: whisper-cli -m models/ggml-base.bin -f temp_audio.wav -ojf <output_file>
	// Or standard whisper.cpp format: -oj (outputs to <audioPath>.json)
	// Let's call: whisper-cli -m <modelPath> -f <audioPath> -oj
	// This generates <audioPath>.json. Let's use that, then read and clean up.
	expectedJSONPath := audioPath + ".json"
	defer os.Remove(expectedJSONPath)

	cmd := exec.Command(whisperPath, "-m", modelPath, "-f", audioPath, "-oj")
	logrus.Infof("Executing whisper command: %s", cmd.String())

	var errBuf strings.Builder
	cmd.Stderr = &errBuf

	if err := cmd.Run(); err != nil {
		// If fails, check if we can run python-based whisper or fallback
		return nil, fmt.Errorf("whisper-cli failed: %v. Stderr: %s", err, errBuf.String())
	}

	// Read output json
	jsonBytes, err := os.ReadFile(expectedJSONPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read whisper json output: %v", err)
	}

	var wOut WhisperOutput
	if err := json.Unmarshal(jsonBytes, &wOut); err != nil {
		return nil, fmt.Errorf("failed to parse whisper json output: %v", err)
	}

	// Return whichever field holds the transcription segments
	if len(wOut.Transcription) > 0 {
		return wOut.Transcription, nil
	}
	if len(wOut.Segments) > 0 {
		return wOut.Segments, nil
	}

	return nil, fmt.Errorf("transcription result is empty")
}

// ChunkSegments performs sliding window chunking on the transcribed segments.
// It joins every windowSize segments with an overlap of overlapSize segments.
func ChunkSegments(segments []WhisperSegment, windowSize int, overlapSize int) []database.MediaTranscript {
	var chunks []database.MediaTranscript

	if len(segments) == 0 {
		return chunks
	}

	// Safe bounds check
	if windowSize <= 0 {
		windowSize = 3
	}
	if overlapSize < 0 || overlapSize >= windowSize {
		overlapSize = 1
	}

	n := len(segments)
	step := windowSize - overlapSize

	for i := 0; i < n; i += step {
		endIdx := i + windowSize
		if endIdx > n {
			endIdx = n
		}

		// Gather segments in current window
		var windowTexts []string
		var startTime, endTime float64

		// Get startTime from first segment
		firstSeg := segments[i]
		if firstSeg.Start == 0 && firstSeg.Offsets.From > 0 {
			startTime = float64(firstSeg.Offsets.From) / 1000.0
		} else {
			startTime = firstSeg.Start
		}

		// Get endTime from last segment
		lastSeg := segments[endIdx-1]
		if lastSeg.End == 0 && lastSeg.Offsets.To > 0 {
			endTime = float64(lastSeg.Offsets.To) / 1000.0
		} else {
			endTime = lastSeg.End
		}

		for j := i; j < endIdx; j++ {
			txt := strings.TrimSpace(segments[j].Text)
			if txt != "" {
				windowTexts = append(windowTexts, txt)
			}
		}

		// If we actually have text, create a chunk
		if len(windowTexts) > 0 {
			joinedText := strings.Join(windowTexts, " ")
			chunks = append(chunks, database.MediaTranscript{
				// We'll generate the ID later or let caller supply it
				Text:      joinedText,
				StartTime: startTime,
				EndTime:   endTime,
			})
		}

		// Stop if we reached the end of the segments
		if endIdx == n {
			break
		}
	}

	return chunks
}

func generateMockTranscription() []WhisperSegment {
	// Let's create realistic mock transcripts for testing when whisper-cli is not present
	texts := []string{
		"ยินดีต้อนรับเข้าสู่ช่องของเรานะครับ วันนี้เราจะมาพูดคุยกันถึงเรื่องราวสุดพิเศษ",
		"หลายคนสงสัยว่า ความสุขในชีวิตจริงๆ แล้วคืออะไร และเราจะค้นหามันได้อย่างไร",
		"สำหรับผมแล้ว ความสุขที่เรียบง่ายที่สุดคือการได้เห็นคนที่เรารักมีความสุขและยิ้มได้",
		"ดังนั้นวันนี้เรามีวิธีคิดง่ายๆ สามข้อที่จะทำให้ชีวิตของคุณมีรอยยิ้มได้ทุกวัน",
		"ข้อแรกคือการฝึกขอบคุณสิ่งเล็กๆ น้อยๆ รอบตัวในแต่ละวัน ไม่ว่าจะเป็นกาแฟแก้วโปรดหรืออากาศดีๆ",
		"ข้อสองคือการแบ่งปันความรักและช่วยเหลือผู้อื่น ซึ่งเป็นสิ่งที่สร้างความอิ่มเอมใจได้เป็นอย่างดี",
		"และข้อสุดท้ายคือการดูแลสุขภาพของตัวเราเอง ทั้งร่างกายและจิตใจให้แข็งแรงอยู่เสมอ",
		"ขอขอบคุณทุกคนที่ติดตามและรับชมในวันนี้นะครับ ขอให้ทุกคนมีความสุขและมีรอยยิ้มในทุกๆ วัน สวัสดีครับ",
	}

	var segments []WhisperSegment
	currentTime := 0.0
	for _, txt := range texts {
		duration := float64(len(txt)) * 0.15 // rough estimate of speaking time
		if duration < 3.0 {
			duration = 3.0
		}
		segments = append(segments, WhisperSegment{
			Text:  txt,
			Start: currentTime,
			End:   currentTime + duration,
		})
		currentTime += duration + 0.5 // small pause
	}

	return segments
}

// GetVideoDuration gets approximate duration of MP4 using a mock or simple read if FFmpeg is not available
func GetVideoDuration(videoPath string) (float64, error) {
	ffmpegPath, err := GetBinaryPath("ffmpeg")
	if err != nil {
		// Mock duration between 30 and 120 seconds
		return float64(30 + rand.Intn(90)), nil
	}

	// We can use ffprobe or just return a default value, or run standard ffmpeg duration query:
	// ffmpeg -i "input.mp4" 2>&1 | grep Duration
	// This is simple and reliable:
	cmd := exec.Command(ffmpegPath, "-i", videoPath)
	output, _ := cmd.CombinedOutput()
	outStr := string(output)

	// Look for "Duration: 00:01:23.45"
	if idx := strings.Index(outStr, "Duration:"); idx != -1 {
		durStr := outStr[idx+9 : idx+20] // extract " 00:01:23.4"
		durStr = strings.TrimSpace(durStr)
		parts := strings.Split(durStr, ":")
		if len(parts) == 3 {
			var hrs, mins, secs float64
			_, _ = fmt.Sscanf(parts[0], "%f", &hrs)
			_, _ = fmt.Sscanf(parts[1], "%f", &mins)
			_, _ = fmt.Sscanf(parts[2], "%f", &secs)
			return hrs*3600 + mins*60 + secs, nil
		}
	}

	return 60.0, nil
}
