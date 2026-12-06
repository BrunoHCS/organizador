// Package audio extracts portable ID3 metadata without external tools.
package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf16"
)

const maxTagSize = 32 << 20

type Metadata struct {
	Title, Artist, Album, AlbumArtist, Genre string
	Year, Track, Disc                        int
	CoverMIME                                string
	Cover                                    []byte
}

// ReadID3 reads ID3v2.2, v2.3 and v2.4 text frames and an optional APIC/PIC image.
func ReadID3(filename string) (Metadata, error) {
	file, err := os.Open(filename)
	if err != nil {
		return Metadata{}, err
	}
	defer file.Close()
	header := make([]byte, 10)
	if _, err := io.ReadFull(file, header); err != nil {
		return Metadata{}, err
	}
	if string(header[:3]) != "ID3" {
		return readID3v1(file)
	}
	size := syncSafe(header[6:10])
	if size < 0 || size > maxTagSize {
		return Metadata{}, errors.New("ID3 tag exceeds size limit")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(file, data); err != nil {
		return Metadata{}, err
	}
	version := header[3]
	if version < 2 || version > 4 {
		return Metadata{}, errors.New("unsupported ID3 version")
	}
	if header[5]&0x40 != 0 && version == 3 {
		if len(data) < 4 {
			return Metadata{}, errors.New("invalid ID3 extended header")
		}
		offset := int(binary.BigEndian.Uint32(data[:4])) + 4
		if offset > len(data) {
			return Metadata{}, errors.New("invalid ID3 extended header")
		}
		data = data[offset:]
	}
	result := Metadata{}
	for offset := 0; offset < len(data); {
		var frameID string
		var frameSize, headerSize int
		if version == 2 {
			if offset+6 > len(data) || data[offset] == 0 {
				break
			}
			frameID = string(data[offset : offset+3])
			frameSize = int(data[offset+3])<<16 | int(data[offset+4])<<8 | int(data[offset+5])
			headerSize = 6
		} else {
			if offset+10 > len(data) || data[offset] == 0 {
				break
			}
			frameID = string(data[offset : offset+4])
			if version == 4 {
				frameSize = syncSafe(data[offset+4 : offset+8])
			} else {
				frameSize = int(binary.BigEndian.Uint32(data[offset+4 : offset+8]))
			}
			headerSize = 10
		}
		if frameSize < 0 || frameSize > len(data)-offset-headerSize {
			break
		}
		frame := data[offset+headerSize : offset+headerSize+frameSize]
		offset += headerSize + frameSize
		if len(frame) == 0 {
			continue
		}
		if frameID == "APIC" || frameID == "PIC" {
			result.CoverMIME, result.Cover = parsePicture(frame, frameID == "PIC")
			continue
		}
		if frameID == "TXXX" || frameID == "TXX" {
			continue
		}
		value := decodeText(frame)
		switch frameID {
		case "TIT2", "TT2":
			result.Title = value
		case "TPE1", "TP1":
			result.Artist = value
		case "TALB", "TAL":
			result.Album = value
		case "TPE2", "TP2":
			result.AlbumArtist = value
		case "TCON", "TCO":
			result.Genre = strings.Trim(value, "()")
		case "TYER", "TDRC", "TYE":
			result.Year = firstNumber(value)
		case "TRCK", "TRK":
			result.Track = firstNumber(value)
		case "TPOS", "TPA":
			result.Disc = firstNumber(value)
		}
	}
	if legacy, legacyErr := readID3v1(file); legacyErr == nil {
		fillEmpty(&result.Title, legacy.Title)
		fillEmpty(&result.Artist, legacy.Artist)
		fillEmpty(&result.Album, legacy.Album)
		fillEmpty(&result.Genre, legacy.Genre)
		if result.Year == 0 {
			result.Year = legacy.Year
		}
		if result.Track == 0 {
			result.Track = legacy.Track
		}
	}
	return result, nil
}

func syncSafe(value []byte) int {
	if len(value) != 4 || value[0]&0x80 != 0 || value[1]&0x80 != 0 || value[2]&0x80 != 0 || value[3]&0x80 != 0 {
		return -1
	}
	return int(value[0])<<21 | int(value[1])<<14 | int(value[2])<<7 | int(value[3])
}

func decodeText(frame []byte) string {
	if len(frame) < 2 {
		return ""
	}
	encoding := frame[0]
	data := frame[1:]
	switch encoding {
	case 1, 2:
		var order binary.ByteOrder = binary.BigEndian
		if encoding == 1 && len(data) >= 2 && bytes.Equal(data[:2], []byte{0xff, 0xfe}) {
			order, data = binary.LittleEndian, data[2:]
		} else if encoding == 1 && len(data) >= 2 && bytes.Equal(data[:2], []byte{0xfe, 0xff}) {
			data = data[2:]
		}
		if len(data)%2 != 0 {
			data = data[:len(data)-1]
		}
		units := make([]uint16, len(data)/2)
		for index := range units {
			units[index] = order.Uint16(data[index*2 : index*2+2])
		}
		return strings.TrimSpace(string(utf16.Decode(units)))
	case 3:
		return strings.TrimSpace(string(data))
	default:
		var latin strings.Builder
		for _, value := range data {
			latin.WriteRune(rune(value))
		}
		return strings.TrimSpace(latin.String())
	}
}

func parsePicture(frame []byte, v22 bool) (string, []byte) {
	if len(frame) < 5 {
		return "", nil
	}
	pos := 1
	mime := ""
	if v22 {
		if len(frame) < 5 {
			return "", nil
		}
		switch string(frame[pos : pos+3]) {
		case "PNG":
			mime = "image/png"
		case "JPG":
			mime = "image/jpeg"
		default:
			return "", nil
		}
		pos += 3
	} else {
		end := bytes.IndexByte(frame[pos:], 0)
		if end < 0 {
			return "", nil
		}
		mime = strings.ToLower(string(frame[pos : pos+end]))
		pos += end + 1
	}
	if pos >= len(frame) {
		return "", nil
	}
	pos++ // picture type
	encoding := frame[0]
	if encoding == 0 || encoding == 3 {
		end := bytes.IndexByte(frame[pos:], 0)
		if end < 0 {
			return "", nil
		}
		pos += end + 1
	} else {
		end := -1
		for i := pos; i+1 < len(frame); i += 2 {
			if frame[i] == 0 && frame[i+1] == 0 {
				end = i
				break
			}
		}
		if end < 0 {
			return "", nil
		}
		pos = end + 2
	}
	if (mime != "image/jpeg" && mime != "image/png" && mime != "image/gif" && mime != "image/webp") || len(frame)-pos > 10<<20 {
		return "", nil
	}
	return mime, append([]byte(nil), frame[pos:]...)
}

func readID3v1(file *os.File) (Metadata, error) {
	info, err := file.Stat()
	if err != nil {
		return Metadata{}, err
	}
	if info.Size() < 128 {
		return Metadata{}, errors.New("ID3 tag not found")
	}
	if _, err := file.Seek(-128, io.SeekEnd); err != nil {
		return Metadata{}, err
	}
	data := make([]byte, 128)
	if _, err := io.ReadFull(file, data); err != nil {
		return Metadata{}, err
	}
	if string(data[:3]) != "TAG" {
		return Metadata{}, errors.New("ID3 tag not found")
	}
	result := Metadata{Title: decodeLatin1(data[3:33]), Artist: decodeLatin1(data[33:63]), Album: decodeLatin1(data[63:93]), Year: firstNumber(decodeLatin1(data[93:97]))}
	if data[125] == 0 {
		result.Track = int(data[126])
	}
	if data[127] != 255 {
		result.Genre = strconv.Itoa(int(data[127]))
	}
	return result, nil
}

func decodeLatin1(value []byte) string {
	var output strings.Builder
	for _, char := range value {
		if char == 0 {
			break
		}
		output.WriteRune(rune(char))
	}
	return strings.TrimSpace(output.String())
}

func fillEmpty(target *string, value string) {
	if *target == "" {
		*target = value
	}
}

func firstNumber(value string) int {
	part, _, _ := strings.Cut(value, "/")
	var number int
	for _, char := range part {
		if char < '0' || char > '9' {
			break
		}
		number = number*10 + int(char-'0')
	}
	return number
}
