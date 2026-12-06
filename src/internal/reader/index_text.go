package reader

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf16"
)

const maxPDFStreamSize = 32 << 20

// ExtractEPUBText reads searchable prose from the EPUB spine. The returned text
// is capped at maxBytes; exceeded reports that additional text was available.
func ExtractEPUBText(filename string, maxBytes int) (text string, exceeded bool, err error) {
	archive, err := openArchive(filename)
	if err != nil {
		return "", false, err
	}
	defer archive.Close()
	pkg, opfPath, err := readPackage(archive)
	if err != nil {
		return "", false, err
	}
	var result strings.Builder
	for _, item := range pkg.spine {
		data, readErr := readEntry(archive, archivePath(opfPath, item.href))
		if readErr != nil {
			return result.String(), false, readErr
		}
		blocks, parseErr := parseBlocks(data)
		if parseErr != nil {
			return result.String(), false, parseErr
		}
		for _, block := range blocks {
			if block.Text == "" {
				continue
			}
			appendIndexText(&result, block.Text, maxBytes, &exceeded)
			if exceeded {
				return result.String(), true, nil
			}
		}
	}
	return result.String(), false, nil
}

// ExtractPDFText extracts literal text-showing operands from common PDF content
// streams, including Flate-compressed streams. It intentionally avoids running
// external converters so the catalog remains usable offline.
func ExtractPDFText(filename string, maxBytes int) (text string, exceeded bool, err error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", false, err
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return "", false, errors.New("invalid PDF header")
	}
	var result strings.Builder
	for offset := 0; offset < len(data); {
		streamAt := bytes.Index(data[offset:], []byte("stream"))
		if streamAt < 0 {
			break
		}
		streamAt += offset
		start := streamAt + len("stream")
		if start < len(data) && data[start] == '\r' {
			start++
		}
		if start < len(data) && data[start] == '\n' {
			start++
		}
		endRel := bytes.Index(data[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		end := start + endRel
		stream := data[start:end]
		for len(stream) > 0 && (stream[len(stream)-1] == '\r' || stream[len(stream)-1] == '\n') {
			stream = stream[:len(stream)-1]
		}
		dictionaryStart := bytes.LastIndex(data[max(0, offset):streamAt], []byte("<<"))
		compressed := dictionaryStart >= 0 && bytes.Contains(data[max(0, offset)+dictionaryStart:streamAt], []byte("/FlateDecode"))
		if compressed {
			reader, zErr := zlib.NewReader(bytes.NewReader(stream))
			if zErr == nil {
				decoded, readErr := io.ReadAll(io.LimitReader(reader, maxPDFStreamSize+1))
				_ = reader.Close()
				if readErr == nil && len(decoded) <= maxPDFStreamSize {
					appendPDFStream(&result, decoded, maxBytes, &exceeded)
				}
			}
		} else if len(stream) <= maxPDFStreamSize {
			appendPDFStream(&result, stream, maxBytes, &exceeded)
		}
		if exceeded {
			return result.String(), true, nil
		}
		offset = end + len("endstream")
	}
	return result.String(), false, nil
}

// ReadPDFMetadata returns common /Title and /Author values from PDF Info objects.
func ReadPDFMetadata(filename string) (Metadata, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return Metadata{}, err
	}
	result := Metadata{}
	for _, field := range []struct {
		key    string
		target *string
	}{{"Title", &result.Title}, {"Author", &result.Author}} {
		pattern := regexp.MustCompile(`/` + field.key + `\s*\((?:\\.|[^\\)])*\)`)
		match := pattern.Find(data)
		if len(match) == 0 {
			continue
		}
		start := bytes.IndexByte(match, '(')
		if start >= 0 {
			if value, end, ok := pdfLiteral(match, start); ok && end == len(match) {
				*field.target = value
			}
		}
	}
	return result, nil
}

func appendIndexText(out *strings.Builder, value string, maxBytes int, exceeded *bool) {
	if out.Len() > 0 {
		value = " " + value
	}
	appendLimited(out, value, maxBytes, exceeded)
}

func appendLimited(out *strings.Builder, value string, maxBytes int, exceeded *bool) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	remaining := maxBytes - out.Len()
	if remaining <= 0 {
		if value != "" {
			*exceeded = true
		}
		return
	}
	if len(value) > remaining {
		end := remaining
		for end > 0 && !utf8RuneStart(value[end]) {
			end--
		}
		out.WriteString(value[:end])
		*exceeded = true
		return
	}
	out.WriteString(value)
}

func appendPDFStream(out *strings.Builder, data []byte, maxBytes int, exceeded *bool) {
	for offset := 0; offset < len(data); {
		if data[offset] == '(' {
			value, end, ok := pdfLiteral(data, offset)
			if !ok {
				offset++
				continue
			}
			after := end
			for after < len(data) && isPDFSpace(data[after]) {
				after++
			}
			if after < len(data) && (data[after] == 'T' || data[after] == '\'' || data[after] == '"') {
				if data[after] != 'T' || (after+1 < len(data) && data[after+1] == 'j') {
					appendIndexText(out, value, maxBytes, exceeded)
					if *exceeded {
						return
					}
				}
			}
			offset = end
			continue
		}
		if data[offset] == '[' {
			end := bytes.IndexByte(data[offset+1:], ']')
			if end >= 0 {
				end += offset + 1
				after := end + 1
				for after < len(data) && isPDFSpace(data[after]) {
					after++
				}
				if after+1 < len(data) && data[after] == 'T' && data[after+1] == 'J' {
					for pos := offset + 1; pos < end; {
						if data[pos] == '(' {
							value, next, ok := pdfLiteral(data, pos)
							if ok {
								appendIndexText(out, value, maxBytes, exceeded)
								pos = next
							} else {
								pos++
							}
						} else {
							pos++
						}
						if *exceeded {
							return
						}
					}
				}
				offset = end + 1
				continue
			}
		}
		offset++
	}
}

func pdfLiteral(data []byte, start int) (string, int, bool) {
	if start >= len(data) || data[start] != '(' {
		return "", start, false
	}
	depth := 1
	var value []byte
	for i := start + 1; i < len(data); i++ {
		c := data[i]
		if c == '\\' {
			i++
			if i >= len(data) {
				return "", i, false
			}
			switch data[i] {
			case 'n':
				value = append(value, '\n')
			case 'r':
				value = append(value, '\r')
			case 't':
				value = append(value, '\t')
			case 'b':
				value = append(value, '\b')
			case 'f':
				value = append(value, '\f')
			case '\r':
				if i+1 < len(data) && data[i+1] == '\n' {
					i++
				}
			case '\n':
			case '0', '1', '2', '3', '4', '5', '6', '7':
				n := int(data[i] - '0')
				for count := 1; count < 3 && i+1 < len(data) && data[i+1] >= '0' && data[i+1] <= '7'; count++ {
					i++
					n = n*8 + int(data[i]-'0')
				}
				value = append(value, byte(n))
			default:
				value = append(value, data[i])
			}
			continue
		}
		if c == '(' {
			depth++
			value = append(value, c)
			continue
		}
		if c == ')' {
			depth--
			if depth == 0 {
				return decodePDFString(value), i + 1, true
			}
			value = append(value, c)
			continue
		}
		value = append(value, c)
	}
	return "", len(data), false
}

func decodePDFString(data []byte) string {
	if len(data) >= 2 && data[0] == 0xfe && data[1] == 0xff && (len(data)-2)%2 == 0 {
		units := make([]uint16, (len(data)-2)/2)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(data[2+i*2 : 4+i*2])
		}
		return string(utf16.Decode(units))
	}
	return string(data)
}

func isPDFSpace(value byte) bool {
	return value == ' ' || value == '\t' || value == '\r' || value == '\n' || value == '\f'
}
func utf8RuneStart(value byte) bool { return value&0xc0 != 0x80 }
