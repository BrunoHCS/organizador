// Package media contains offline image and PDF metadata helpers used by the catalog.
package media

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type PhotoMetadata struct {
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	TakenAt string `json:"takenAt,omitempty"`
	Camera  string `json:"camera,omitempty"`
	Make    string `json:"make,omitempty"`
	Model   string `json:"model,omitempty"`
}

func InspectPhoto(file string) (PhotoMetadata, error) {
	result := PhotoMetadata{}
	f, err := os.Open(file)
	if err != nil {
		return result, err
	}
	defer f.Close()
	config, _, configErr := image.DecodeConfig(f)
	if configErr == nil {
		result.Width, result.Height = config.Width, config.Height
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	data, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil {
		return result, err
	}
	if len(data) >= 4 && bytes.Equal(data[:2], []byte{0xff, 0xd8}) {
		parseEXIF(data, &result)
	}
	if result.Width == 0 && result.Height == 0 && configErr != nil {
		return result, configErr
	}
	return result, nil
}

func parseEXIF(data []byte, out *PhotoMetadata) {
	for pos := 2; pos+4 <= len(data) && data[pos] == 0xff; {
		marker := data[pos+1]
		pos += 2
		if marker == 0xda || marker == 0xd9 {
			break
		}
		if pos+2 > len(data) {
			break
		}
		n := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if n < 2 || pos+n > len(data) {
			break
		}
		segment := data[pos+2 : pos+n]
		if marker == 0xe1 && len(segment) > 6 && string(segment[:6]) == "Exif\x00\x00" {
			parseTIFF(segment[6:], out)
			return
		}
		pos += n
	}
}

func parseTIFF(data []byte, out *PhotoMetadata) {
	if len(data) < 8 {
		return
	}
	var order binary.ByteOrder = binary.LittleEndian
	if string(data[:2]) == "MM" {
		order = binary.BigEndian
	} else if string(data[:2]) != "II" {
		return
	}
	if order.Uint16(data[2:4]) != 42 {
		return
	}
	readIFD := func(offset uint32) map[uint16]string {
		values := map[uint16]string{}
		p := int(offset)
		if p+2 > len(data) {
			return values
		}
		count := int(order.Uint16(data[p : p+2]))
		p += 2
		for i := 0; i < count && p+12 <= len(data); i++ {
			tag := order.Uint16(data[p : p+2])
			typ := order.Uint16(data[p+2 : p+4])
			c := order.Uint32(data[p+4 : p+8])
			if typ == 2 && c > 0 && c < 4096 {
				start := p + 8
				if c > 4 {
					start = int(order.Uint32(data[p+8 : p+12]))
				}
				if start >= 0 && start+int(c) <= len(data) {
					values[tag] = strings.TrimRight(string(data[start:start+int(c)]), "\x00")
				}
			}
			p += 12
		}
		return values
	}
	ifd := readIFD(order.Uint32(data[4:8]))
	out.Make = ifd[0x010f]
	out.Model = ifd[0x0110]
	if offset, err := strconv.ParseUint(ifd[0x8769], 10, 32); err == nil {
		_ = offset
	}
	// EXIF IFD pointer is a LONG value; locate it directly in the first IFD.
	p := int(order.Uint32(data[4:8]))
	if p+2 <= len(data) {
		count := int(order.Uint16(data[p : p+2]))
		p += 2
		for i := 0; i < count && p+12 <= len(data); i++ {
			if order.Uint16(data[p:p+2]) == 0x8769 {
				exif := readIFD(order.Uint32(data[p+8 : p+12]))
				if taken := exif[0x9003]; taken != "" {
					if parsed, e := time.Parse("2006:01:02 15:04:05", taken); e == nil {
						out.TakenAt = parsed.Format(time.RFC3339)
					}
				}
				break
			}
			p += 12
		}
	}
}

func GenerateThumbnail(source, target string, size int, toolsDir string) error {
	if size != 320 && size != 1080 {
		return errors.New("thumbnail size must be 320 or 1080")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	img, _, decodeErr := image.Decode(input)
	_ = input.Close()
	if decodeErr != nil {
		if err := transcodeFrame(source, target, size, toolsDir); err != nil {
			return fmt.Errorf("decode image: %w", decodeErr)
		}
		return nil
	}
	img = fit(img, size)
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	defer out.Close()
	return jpeg.Encode(out, img, &jpeg.Options{Quality: 85})
}

func fit(src image.Image, max int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= max && h <= max {
		return src
	}
	scale := float64(max) / float64(w)
	if h > w {
		scale = float64(max) / float64(h)
	}
	nw, nh := int(float64(w)*scale), int(float64(h)*scale)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*w/nw
			sy := b.Min.Y + y*h/nh
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func transcodeFrame(source, target string, size int, toolsDir string) error {
	tool := filepath.Join(toolsDir, "ffmpeg.exe")
	if _, err := os.Stat(tool); err != nil {
		tool = "ffmpeg"
	}
	cmd := exec.Command(tool, "-v", "error", "-i", source, "-frames:v", "1", "-vf", fmt.Sprintf("scale='min(%d,iw)':-2", size), "-y", target)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg thumbnail: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

var pageMarker = regexp.MustCompile(`/Type\s*/Page\b`)
var pageTreeMarker = regexp.MustCompile(`/Type\s*/Pages\b[^>]*?/Count\s+(\d+)`)

func PDFPageCount(file string) (int, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return 0, errors.New("invalid PDF header")
	}
	if match := pageTreeMarker.FindSubmatch(data); len(match) == 2 {
		if n, e := strconv.Atoi(string(match[1])); e == nil && n > 0 {
			return n, nil
		}
	}
	count := len(pageMarker.FindAll(data, -1))
	if count == 0 {
		return 0, errors.New("PDF contains no page objects")
	}
	return count, nil
}

func GeneratePDFCover(source, target string, toolsDir string) error {
	tool := filepath.Join(toolsDir, "ffmpeg.exe")
	if _, err := os.Stat(tool); err != nil {
		tool = "ffmpeg"
	}
	cmd := exec.Command(tool, "-v", "error", "-i", source, "-frames:v", "1", "-vf", "scale='min(320,iw)':-2", "-y", target)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("PDF cover requires ffmpeg: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func EncodeMetadata(value PhotoMetadata) string { data, _ := json.Marshal(value); return string(data) }
func DecodeMetadata(value string) PhotoMetadata {
	var result PhotoMetadata
	_ = json.Unmarshal([]byte(value), &result)
	return result
}

// Keep the standard image formats linked into the binary for Decode calls.
var _, _, _ = jpeg.Decode, png.Decode, gif.Decode
