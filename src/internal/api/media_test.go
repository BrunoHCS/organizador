package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	catalogdb "biblioteca-ssd/internal/db"
	"biblioteca-ssd/internal/scanner"
)

func TestPDFProgressAndAnnotationsPersist(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "study.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4\n/Type /Pages /Count 4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,pages) VALUES('study.pdf','study.pdf','.pdf','pdf',30,1,'test',4)`); err != nil {
		t.Fatal(err)
	}
	options := scanner.Options{Root: root}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, options, t.TempDir(), root)
	request := httptest.NewRequest(http.MethodPut, "/api/pdf/1/progress", strings.NewReader(`{"page":3}`))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("save progress status = %d: %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/api/pdf/1/annotations", strings.NewReader(`{"page":3,"kind":"bookmark","text":"Revisar"}`))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("add annotation status = %d: %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/pdf/1/annotations", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"page":3`) || !strings.Contains(response.Body.String(), "Revisar") {
		t.Fatalf("annotations response = %d %s", response.Code, response.Body.String())
	}
}

func TestMediaRouteSupportsRangeAndRejectsOutsidePath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "image.jpg"), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('image.jpg','image.jpg','.jpg','photo',10,1,'test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('../secret','secret','.jpg','photo',1,1,'test')`); err != nil {
		t.Fatal(err)
	}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, t.TempDir(), outside)
	request := httptest.NewRequest(http.MethodGet, "/media/1", nil)
	request.Header.Set("Range", "bytes=2-5")
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent || response.Body.String() != "2345" {
		t.Fatalf("range response = %d %q", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/media/2", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("outside path response = %d, want 404", response.Code)
	}
}

func TestVideoProgressPersistsAndRejectsInvalidPosition(t *testing.T) {
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,duration) VALUES('course/lesson.mp4','lesson.mp4','.mp4','video',10,1,'test',120)`); err != nil {
		t.Fatal(err)
	}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: t.TempDir()}, t.TempDir(), t.TempDir())
	request := httptest.NewRequest(http.MethodPut, "/api/videos/1/progress", strings.NewReader(`{"position":75.5}`))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"position":75.5`) {
		t.Fatalf("save response = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/videos/1/progress", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"position":75.5`) {
		t.Fatalf("read response = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPut, "/api/videos/1/progress", strings.NewReader(`{"position":123}`))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("out-of-range save = %d, want 400", response.Code)
	}
}

func TestVideoMediaRouteStreamsByteRanges(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "lesson.mp4"), []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,duration) VALUES('lesson.mp4','lesson.mp4','.mp4','video',10,1,'test',30)`); err != nil {
		t.Fatal(err)
	}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, t.TempDir(), root)
	request := httptest.NewRequest(http.MethodGet, "/media/1", nil)
	request.Header.Set("Range", "bytes=2-5")
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent || response.Body.String() != "2345" || !strings.HasPrefix(response.Header().Get("Content-Type"), "video/mp4") {
		t.Fatalf("video range = %d %q %q", response.Code, response.Body.String(), response.Header().Get("Content-Type"))
	}
}

func TestResolveLibraryFileCanonicalizesLibraryRoot(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "inside.bin"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	rootAlias := filepath.Join(parent, "library")
	if err := os.Symlink(target, rootAlias); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}
	resolved, err := resolveLibraryFile(rootAlias, "inside.bin")
	if err != nil {
		t.Fatalf("resolve through root alias: %v", err)
	}
	expected, err := filepath.EvalSymlinks(filepath.Join(target, "inside.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if resolved != expected {
		t.Fatalf("resolved path = %q, want %q", resolved, expected)
	}
}

func TestPDFCoverCanBeGeneratedOfflineAndCached(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := os.WriteFile(filepath.Join(root, "cover.pdf"), []byte("%PDF-1.4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('cover.pdf','cover.pdf','.pdf','pdf',1,1,'test')`); err != nil {
		t.Fatal(err)
	}
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 200, 280)), nil); err != nil {
		t.Fatal(err)
	}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, dataDir, root)
	request := httptest.NewRequest(http.MethodPost, "/thumb/1?size=320", bytes.NewReader(jpegData.Bytes()))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	request.Header.Set("Content-Type", "image/jpeg")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("cache cover status = %d: %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/thumb/1?size=320", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !bytes.HasPrefix(response.Body.Bytes(), []byte{0xff, 0xd8}) {
		t.Fatalf("get cover response = %d, image bytes = %d", response.Code, response.Body.Len())
	}
}
