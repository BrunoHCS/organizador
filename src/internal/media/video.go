package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type VideoChapter struct {
	Title string  `json:"title"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type VideoTrack struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
}

type VideoMetadata struct {
	Duration       float64        `json:"duration"`
	VideoCodec     string         `json:"videoCodec"`
	AudioCodec     string         `json:"audioCodec"`
	Chapters       []VideoChapter `json:"chapters"`
	AudioTracks    []VideoTrack   `json:"audioTracks"`
	SubtitleTracks []VideoTrack   `json:"subtitleTracks"`
}

// InspectVideo reads container and stream metadata using the bundled ffprobe,
// falling back to ffprobe from PATH during development.
func InspectVideo(file, toolsDir string) (VideoMetadata, error) {
	tool, err := mediaTool("ffprobe", toolsDir)
	if err != nil {
		return VideoMetadata{}, err
	}
	cmd := exec.Command(tool, "-v", "error", "-show_format", "-show_streams", "-show_chapters", "-of", "json", file)
	output, err := cmd.Output()
	if err != nil {
		return VideoMetadata{}, fmt.Errorf("ffprobe: %w", err)
	}
	return decodeVideoProbe(output)
}

func decodeVideoProbe(output []byte) (VideoMetadata, error) {
	var data struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Index int               `json:"index"`
			Type  string            `json:"codec_type"`
			Codec string            `json:"codec_name"`
			Tags  map[string]string `json:"tags"`
		} `json:"streams"`
		Chapters []struct {
			Start string            `json:"start_time"`
			End   string            `json:"end_time"`
			Tags  map[string]string `json:"tags"`
		} `json:"chapters"`
	}
	if err := json.Unmarshal(output, &data); err != nil {
		return VideoMetadata{}, fmt.Errorf("decode ffprobe output: %w", err)
	}
	result := VideoMetadata{Chapters: []VideoChapter{}, AudioTracks: []VideoTrack{}, SubtitleTracks: []VideoTrack{}}
	_, _ = fmt.Sscan(data.Format.Duration, &result.Duration)
	for _, stream := range data.Streams {
		track := VideoTrack{Index: stream.Index, Codec: stream.Codec, Language: stream.Tags["language"], Title: stream.Tags["title"]}
		switch stream.Type {
		case "video":
			if result.VideoCodec == "" {
				result.VideoCodec = stream.Codec
			}
		case "audio":
			if result.AudioCodec == "" {
				result.AudioCodec = stream.Codec
			}
			result.AudioTracks = append(result.AudioTracks, track)
		case "subtitle":
			result.SubtitleTracks = append(result.SubtitleTracks, track)
		}
	}
	for _, chapter := range data.Chapters {
		var entry VideoChapter
		_, _ = fmt.Sscan(chapter.Start, &entry.Start)
		_, _ = fmt.Sscan(chapter.End, &entry.End)
		entry.Title = chapter.Tags["title"]
		if entry.Title == "" {
			entry.Title = fmt.Sprintf("Capítulo %d", len(result.Chapters)+1)
		}
		result.Chapters = append(result.Chapters, entry)
	}
	return result, nil
}

func GenerateVideoThumbnail(source, target string, size int, duration float64, toolsDir string) error {
	if size != 320 && size != 1080 {
		return errors.New("thumbnail size must be 320 or 1080")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	tool, err := mediaTool("ffmpeg", toolsDir)
	if err != nil {
		return err
	}
	seek := duration * 0.1
	if seek > 60 {
		seek = 60
	}
	args := []string{"-v", "error", "-ss", fmt.Sprintf("%.3f", seek), "-i", source, "-frames:v", "1", "-vf", fmt.Sprintf("scale='min(%d,iw)':-2", size), "-q:v", "3", "-y", target}
	if output, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg video thumbnail: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

const spriteCellWidth = 160
const spriteCellHeight = 90
const spriteInterval = 10
const spriteColumns = 5
const spriteRows = 5

func GenerateVideoSprite(source, imageTarget, vttTarget string, duration float64, toolsDir string) error {
	if duration <= 0 {
		return errors.New("video duration is unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(imageTarget), 0755); err != nil {
		return err
	}
	tool, err := mediaTool("ffmpeg", toolsDir)
	if err != nil {
		return err
	}
	count := int((duration + spriteInterval - 1) / spriteInterval)
	filter := fmt.Sprintf("fps=1/%d,scale=%d:%d,tile=%dx%d", spriteInterval, spriteCellWidth, spriteCellHeight, spriteColumns, spriteRows)
	for sheet := 0; sheet*spriteColumns*spriteRows < count; sheet++ {
		start := sheet * spriteInterval * spriteColumns * spriteRows
		imagePath := imageTarget
		if sheet > 0 {
			imagePath = filepath.Join(filepath.Dir(imageTarget), fmt.Sprintf("%s-%d%s", strings.TrimSuffix(filepath.Base(imageTarget), filepath.Ext(imageTarget)), sheet, filepath.Ext(imageTarget)))
		}
		args := []string{"-v", "error", "-ss", fmt.Sprintf("%d", start), "-i", source, "-t", fmt.Sprintf("%d", spriteInterval*spriteColumns*spriteRows), "-vf", filter, "-frames:v", "1", "-q:v", "4", "-y", imagePath}
		if output, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg video sprite: %w: %s", err, strings.TrimSpace(string(output)))
		}
	}
	return os.WriteFile(vttTarget, []byte(videoSpriteVTT(duration)), 0644)
}

func videoSpriteVTT(duration float64) string {
	var vtt strings.Builder
	vtt.WriteString("WEBVTT\n\n")
	count := int((duration + spriteInterval - 1) / spriteInterval)
	for i := 0; i < count; i++ {
		start := float64(i * spriteInterval)
		end := start + spriteInterval
		if end > duration {
			end = duration
		}
		sheet := i / (spriteColumns * spriteRows)
		imageName := "sprite.jpg"
		if sheet > 0 {
			imageName = fmt.Sprintf("sprite-%d.jpg", sheet)
		}
		localIndex := i % (spriteColumns * spriteRows)
		fmt.Fprintf(&vtt, "%s --> %s\n%s#xywh=%d,%d,%d,%d\n\n", vttTime(start), vttTime(end), imageName, (localIndex%spriteColumns)*spriteCellWidth, (localIndex/spriteColumns)*spriteCellHeight, spriteCellWidth, spriteCellHeight)
	}
	return vtt.String()
}

func vttTime(seconds float64) string {
	ms := int64(seconds * 1000)
	hours := ms / 3600000
	minutes := (ms % 3600000) / 60000
	secs := (ms % 60000) / 1000
	millis := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, secs, millis)
}

// ConvertSubtitle returns WebVTT for an embedded subtitle stream.
func ConvertSubtitle(source string, streamIndex int, toolsDir string) ([]byte, error) {
	tool, err := mediaTool("ffmpeg", toolsDir)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(tool, "-v", "error", "-i", source, "-map", fmt.Sprintf("0:%d", streamIndex), "-f", "webvtt", "pipe:1")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("convert subtitle: %w", err)
	}
	return output, nil
}

func ConvertExternalSubtitle(source string, toolsDir string) ([]byte, error) {
	tool, err := mediaTool("ffmpeg", toolsDir)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(tool, "-v", "error", "-i", source, "-f", "webvtt", "pipe:1")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("convert subtitle: %w", err)
	}
	return output, nil
}

func TranscodeVideo(source, target, toolsDir string) error {
	tool, err := mediaTool("ffmpeg", toolsDir)
	if err != nil {
		return err
	}
	args := []string{"-v", "error", "-i", source, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", "-y", target}
	if output, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg transcode: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func mediaTool(name, toolsDir string) (string, error) {
	for _, candidate := range []string{filepath.Join(toolsDir, name+".exe"), filepath.Join(toolsDir, name)} {
		if toolsDir == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	if tool, err := exec.LookPath(name); err == nil {
		return tool, nil
	}
	return "", fmt.Errorf("%s is unavailable", name)
}

// EnsureImage verifies that an ffmpeg generated cache entry is a readable image.
func EnsureImage(file string) error {
	input, err := os.Open(file)
	if err != nil {
		return err
	}
	defer input.Close()
	if _, _, err := image.DecodeConfig(io.LimitReader(input, 1<<20)); err != nil {
		return err
	}
	return nil
}

// TranscodeCacheKey includes the source's stable file facts to invalidate stale cache files.
func TranscodeCacheKey(size int64, modified time.Time) string {
	return fmt.Sprintf("%d-%d", size, modified.UnixNano())
}

// IsWebCompatible reports common codec/container combinations supported by current browsers.
func IsWebCompatible(extension, videoCodec, audioCodec string) bool {
	extension = strings.ToLower(extension)
	videoCodec = strings.ToLower(videoCodec)
	audioCodec = strings.ToLower(audioCodec)
	if extension == ".mp4" || extension == ".m4v" {
		return videoCodec == "h264" && (audioCodec == "aac" || audioCodec == "mp3" || audioCodec == "")
	}
	if extension == ".webm" {
		return (videoCodec == "vp8" || videoCodec == "vp9" || videoCodec == "av1") && (audioCodec == "opus" || audioCodec == "vorbis" || audioCodec == "")
	}
	return false
}

func ValidateWebVTT(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("WEBVTT"))
}
