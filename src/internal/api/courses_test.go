package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	catalogdb "biblioteca-ssd/internal/db"
	"biblioteca-ssd/internal/scanner"
)

func TestCourseListingDetailAndHomeFeed(t *testing.T) {
	root := t.TempDir()
	courseDir := filepath.Join(root, "Cursos", "Biologia")
	moduleDir := filepath.Join(courseDir, "Módulo 1")
	if err := os.MkdirAll(moduleDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(courseDir, "curso.json"), []byte(`{"title":"Biologia celular"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "Aula 1.mp4"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,duration,video_codec,audio_codec) VALUES('Cursos/Biologia/Módulo 1/Aula 1.mp4','Aula 1.mp4','.mp4','video',5,1,'test',90,'h264','aac')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO video_progress(item_id,position) VALUES(1,32)`); err != nil {
		t.Fatal(err)
	}
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, t.TempDir(), root)
	request := httptest.NewRequest(http.MethodGet, "/api/courses", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var listing struct {
		Courses []struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			LessonCount int    `json:"lessonCount"`
		} `json:"courses"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &listing) != nil || len(listing.Courses) != 1 {
		t.Fatalf("course listing = %d %s", response.Code, response.Body.String())
	}
	course := listing.Courses[0]
	if course.Title != "Biologia celular" || course.LessonCount != 1 {
		t.Fatalf("detected course = %#v", course)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/courses/"+url.PathEscape(course.ID), nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"path":"Cursos/Biologia"`) || !strings.Contains(response.Body.String(), "Aula 1.mp4") {
		t.Fatalf("course detail = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/home", nil)
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"position":32`) || !strings.Contains(response.Body.String(), "Biologia celular") {
		t.Fatalf("home feed = %d %s", response.Code, response.Body.String())
	}
}
