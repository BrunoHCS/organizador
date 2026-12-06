package scanner

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"biblioteca-ssd/internal/db"
	"biblioteca-ssd/internal/search"
)

func TestClassifyExtension(t *testing.T) {
	cases := map[string]string{".JPG": "photo", ".mkv": "video", ".MP3": "audio", ".pdf": "pdf", ".EPUB": "ebook", ".zip": "other"}
	for ext, want := range cases {
		if got := ClassifyExtension(ext); got != want {
			t.Errorf("ClassifyExtension(%q)=%q, want %q", ext, got, want)
		}
	}
}

// Run with BIBLIOTECA_PERF_TEST=1 to exercise the Phase 1 50k-file acceptance target.
func TestScan50KFilesAndReuseCatalog(t *testing.T) {
	if os.Getenv("BIBLIOTECA_PERF_TEST") != "1" {
		t.Skip("set BIBLIOTECA_PERF_TEST=1 to run the 50k-file acceptance check")
	}
	root := t.TempDir()
	for i := 0; i < 50000; i++ {
		p := filepath.Join(root, "item-"+strconv.Itoa(i)+".txt")
		if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := db.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	started := time.Now()
	first, err := Run(context.Background(), catalog, Options{Root: root, Workers: 8}, nil)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if first.Visited != 50000 || first.Indexed != 50000 || first.Errors != 0 {
		t.Fatalf("50k scan result = %+v", first)
	}
	if elapsed > 10*time.Minute {
		t.Fatalf("50k initial scan took %s, over the 10-minute acceptance limit", elapsed)
	}
	second, err := Run(context.Background(), catalog, Options{Root: root, Workers: 8}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Visited != 50000 || second.Indexed != 0 || second.Errors != 0 {
		t.Fatalf("unchanged rescan result = %+v", second)
	}
	t.Logf("50k files indexed in %s; unchanged reopen visited %d and reindexed %d", elapsed, second.Visited, second.Indexed)
}

func TestPartialHashUsesFileContentAndSize(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.bin")
	b := filepath.Join(dir, "b.bin")
	if err := os.WriteFile(a, []byte("same length A"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("same length B"), 0600); err != nil {
		t.Fatal(err)
	}
	ha, err := PartialHash(a, 13)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := PartialHash(b, 13)
	if err != nil {
		t.Fatal(err)
	}
	if ha == hb {
		t.Fatal("different file contents produced the same partial hash")
	}
}

func TestRunIncrementalExclusionsAndMissingFiles(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(t.TempDir(), "catalog.db")
	catalog, err := db.Open(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if err := os.MkdirAll(filepath.Join(root, "lesson"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "lesson", "Aula 01.MP4")
	if err := os.WriteFile(file, []byte("video bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	ignored := filepath.Join(root, "System Volume Information")
	if err := os.MkdirAll(ignored, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ignored, "hidden.pdf"), []byte("ignore"), 0600); err != nil {
		t.Fatal(err)
	}
	options := Options{Root: root, Workers: 2}
	first, err := Run(context.Background(), catalog, options, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Done || first.Indexed != 1 || first.Errors != 0 {
		t.Fatalf("first scan = %+v", first)
	}
	second, err := Run(context.Background(), catalog, options, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Visited != 1 || second.Indexed != 0 {
		t.Fatalf("unchanged rescan = %+v; expected no reprocessing", second)
	}
	items, total, err := List(catalog, "video", "lesson", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(items) != 1 || items[0].Type != "video" || items[0].Path != "lesson/Aula 01.MP4" {
		t.Fatalf("catalog listing = %#v, total %d", items, total)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), catalog, options, nil); err != nil {
		t.Fatal(err)
	}
	var removed int
	if err := catalog.QueryRow(`SELECT removed FROM items WHERE path='lesson/Aula 01.MP4'`).Scan(&removed); err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	var excluded int
	if err := catalog.QueryRow(`SELECT count(*) FROM items WHERE name='hidden.pdf'`).Scan(&excluded); err != nil {
		t.Fatal(err)
	}
	if excluded != 0 {
		t.Fatalf("system files indexed: %d", excluded)
	}
}

func TestRunEnrichesExistingPhotosAndGeneratesBothThumbnailSizes(t *testing.T) {
	root := t.TempDir()
	photoPath := filepath.Join(root, "legacy.jpg")
	file, err := os.Create(photoPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, image.NewRGBA(image.Rect(0, 0, 640, 320)), nil); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(photoPath)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := db.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	hash, err := PartialHash(photoPath, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('legacy.jpg','legacy.jpg','.jpg','photo',?,?,?)`, info.Size(), info.ModTime().UnixNano(), hash); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	result, err := Run(context.Background(), catalog, Options{Root: root, DataDir: dataDir, Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Indexed != 1 {
		t.Fatalf("legacy media enrichment count = %d, want 1", result.Indexed)
	}
	var width, height int
	if err := catalog.QueryRow(`SELECT width,height FROM items WHERE path='legacy.jpg'`).Scan(&width, &height); err != nil {
		t.Fatal(err)
	}
	if width != 640 || height != 320 {
		t.Fatalf("stored dimensions = %dx%d, want 640x320", width, height)
	}
	for _, size := range []int{320, 1080} {
		if _, err := os.Stat(filepath.Join(dataDir, "thumbs", "1-"+strconv.Itoa(size)+".jpg")); err != nil {
			t.Fatalf("%d px thumbnail was not generated: %v", size, err)
		}
	}
}

func TestListRejectsTraversal(t *testing.T) {
	catalog, err := db.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if _, _, err := List(catalog, "", "../outside", 1, 50); err == nil {
		t.Fatal("expected traversal folder to be rejected")
	}
}

func TestRunIndexesPDFTextAndReportsContentOverLimit(t *testing.T) {
	root := t.TempDir()
	content := filepath.Join(root, "content.pdf")
	if err := os.WriteFile(content, []byte("%PDF-1.4\n1 0 obj <</Type /Page>>\nstream\nBT (localiza-me dentro do pdf) Tj ET\nendstream\n%%EOF"), 0600); err != nil {
		t.Fatal(err)
	}
	oversizedText := "termoinicial " + strings.Repeat("x", search.ContentIndexLimit+64)
	oversizedPDF := append([]byte("%PDF-1.4\n1 0 obj <</Type /Page>>\nstream\nBT ("), []byte(oversizedText)...)
	oversizedPDF = append(oversizedPDF, []byte(") Tj ET\nendstream\n%%EOF")...)
	if err := os.WriteFile(filepath.Join(root, "oversized.pdf"), oversizedPDF, 0600); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := Run(context.Background(), database, Options{Root: root, Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	var indexedName string
	if err := database.QueryRow(`SELECT name FROM search_index WHERE search_index MATCH ?`, `"localiza"`).Scan(&indexedName); err != nil || indexedName != "content.pdf" {
		t.Fatalf("PDF full-text result = %q, error=%v", indexedName, err)
	}
	var status string
	var indexedBytes int
	if err := database.QueryRow(`SELECT s.status,s.indexed_bytes FROM content_index_status s JOIN items i ON i.id=s.item_id WHERE i.name='oversized.pdf'`).Scan(&status, &indexedBytes); err != nil {
		t.Fatal(err)
	}
	if status != "exceeds_limit" || indexedBytes > search.ContentIndexLimit {
		t.Fatalf("oversized document status = %q, %d bytes", status, indexedBytes)
	}
}
