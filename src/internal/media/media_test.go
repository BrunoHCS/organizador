package media

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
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
