package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestReadID3v24TextFramesAndCover(t *testing.T) {
	frames := make([]byte, 0)
	for _, frame := range [][]byte{
		id3Frame("TIT2", append([]byte{3}, []byte("Música")...)),
		id3Frame("TPE1", append([]byte{3}, []byte("Ana")...)),
		id3Frame("TALB", append([]byte{3}, []byte("Álbum")...)),
		id3Frame("TRCK", []byte{3, '2', '/', '9'}),
		id3Frame("TDRC", []byte{3, '2', '0', '2', '4'}),
		id3Frame("APIC", []byte{0, 'i', 'm', 'a', 'g', 'e', '/', 'p', 'n', 'g', 0, 3, 0, 0x89, 'P', 'N', 'G'}),
	} {
		frames = append(frames, frame...)
	}
	header := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}
	copy(header[6:], id3SyncSafe(len(frames)))
	filename := filepath.Join(t.TempDir(), "song.mp3")
	if err := os.WriteFile(filename, append(header, frames...), 0600); err != nil {
		t.Fatal(err)
	}
	metadata, err := ReadID3(filename)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Title != "Música" || metadata.Artist != "Ana" || metadata.Album != "Álbum" || metadata.Track != 2 || metadata.Year != 2024 {
		t.Fatalf("ID3 metadata = %#v", metadata)
	}
	if metadata.CoverMIME != "image/png" || string(metadata.Cover) != string([]byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("embedded cover = %q %v", metadata.CoverMIME, metadata.Cover)
	}
}

func id3Frame(name string, content []byte) []byte {
	frame := make([]byte, 10, 10+len(content))
	copy(frame, name)
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(content)))
	return append(frame, content...)
}

func id3SyncSafe(value int) []byte {
	return []byte{byte(value >> 21 & 0x7f), byte(value >> 14 & 0x7f), byte(value >> 7 & 0x7f), byte(value & 0x7f)}
}
