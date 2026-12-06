package media

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateThumbnailFitsWithinRequestedSize(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.jpg")
	target := filepath.Join(root, "thumb.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 640, 320))
	img.Set(20, 20, color.RGBA{R: 255, A: 255})
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := GenerateThumbnail(source, target, 320, root); err != nil {
		t.Fatal(err)
	}
	thumb, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer thumb.Close()
	config, _, err := image.DecodeConfig(thumb)
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 320 || config.Height != 160 {
		t.Fatalf("thumbnail = %dx%d, want 320x160", config.Width, config.Height)
	}
}

func TestPDFPageCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4\n1 0 obj << /Type /Pages /Count 12 >> endobj\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := PDFPageCount(path)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 12 {
		t.Fatalf("page count = %d, want 12", pages)
	}
}

func TestDecodeVideoProbeExtractsStreamsAndChapters(t *testing.T) {
	input := []byte(`{"format":{"duration":"125.5"},"streams":[{"index":0,"codec_type":"video","codec_name":"h264"},{"index":1,"codec_type":"audio","codec_name":"aac","tags":{"language":"pt","title":"Português"}},{"index":2,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"en"}}],"chapters":[{"start_time":"0.0","end_time":"30.0","tags":{"title":"Introdução"}}]}`)
	result, err := decodeVideoProbe(input)
	if err != nil {
		t.Fatal(err)
	}
	if result.Duration != 125.5 || result.VideoCodec != "h264" || result.AudioCodec != "aac" {
		t.Fatalf("video metadata = %#v", result)
	}
	if len(result.Chapters) != 1 || result.Chapters[0].Title != "Introdução" || result.Chapters[0].End != 30 {
		t.Fatalf("chapters = %#v", result.Chapters)
	}
	if len(result.AudioTracks) != 1 || result.AudioTracks[0].Language != "pt" || len(result.SubtitleTracks) != 1 || result.SubtitleTracks[0].Index != 2 {
		t.Fatalf("tracks = audio %#v, subtitles %#v", result.AudioTracks, result.SubtitleTracks)
	}
}

func TestVideoCompatibilityAndWebVTT(t *testing.T) {
	if !IsWebCompatible(".mp4", "h264", "aac") || !IsWebCompatible(".webm", "vp9", "opus") {
		t.Fatal("expected common web formats to be compatible")
	}
	if IsWebCompatible(".mkv", "hevc", "aac") {
		t.Fatal("mkv/hevc should use the transcode path")
	}
	if !ValidateWebVTT([]byte("WEBVTT\n\n00:00.000 --> 00:01.000\nHi")) || ValidateWebVTT([]byte("not subtitles")) {
		t.Fatal("unexpected WebVTT validation result")
	}
}

func TestVideoSpriteVTTUsesMultipleSheetsForLongVideos(t *testing.T) {
	vtt := videoSpriteVTT(260)
	if !strings.Contains(vtt, "sprite.jpg#xywh=0,0,160,90") || !strings.Contains(vtt, "sprite-1.jpg#xywh=0,0,160,90") || !strings.Contains(vtt, "00:04:10.000 --> 00:04:20.000") {
		t.Fatalf("multi-sheet preview cues missing or malformed:\n%s", vtt)
	}
}
