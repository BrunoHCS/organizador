package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	catalogdb "biblioteca-ssd/internal/db"
	"biblioteca-ssd/internal/scanner"
	"biblioteca-ssd/internal/search"
)

func TestGlobalSearchFindsPDFContentAndGroupsByType(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,title,author) VALUES('documents/lesson.pdf','lesson.pdf','.pdf','pdf',200,1,'pdf-hash','Aula de química','Ana')`); err != nil {
		t.Fatal(err)
	}
	if err := search.Index(context.Background(), database, search.Document{ID: 1, Name: "lesson.pdf", Title: "Aula de química", Author: "Ana", Content: "O termo fotossíntese aparece dentro do documento PDF.", Status: "indexed", IndexedBytes: 55}); err != nil {
		t.Fatal(err)
	}
	response := phaseFiveRequest(handler, http.MethodGet, "/api/search?q=fotoss%C3%ADntese", "")
	if response.Code != http.StatusOK {
		t.Fatalf("global search = %d %s", response.Code, response.Body.String())
	}
	var result struct {
		Total  int `json:"total"`
		Groups []struct {
			Type  string `json:"type"`
			Items []struct {
				ID      int64  `json:"id"`
				Snippet string `json:"snippet"`
			} `json:"items"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Groups) != 1 || result.Groups[0].Type != "pdf" || result.Groups[0].Items[0].ID != 1 || !strings.Contains(result.Groups[0].Items[0].Snippet, "fotossíntese") {
		t.Fatalf("global search results = %#v", result)
	}
}

func TestTagsFavoritesAndManualCollectionsPersist(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,title,author) VALUES('notes/topic.md','topic.md','.md','other',20,1,'other-hash','Topic','')`); err != nil {
		t.Fatal(err)
	}
	response := phaseFiveRequest(handler, http.MethodPost, "/api/tags", `{"name":"revisar","itemId":1}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create item tag = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/search?q=revisar", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":1`) {
		t.Fatalf("search by tag = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodPost, "/api/favorites/1", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("add favorite = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/favorites", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"name":"topic.md"`) {
		t.Fatalf("list favorites = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodPost, "/api/collections", `{"name":"Para revisar"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create collection = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodPost, "/api/collections/1/items", `{"itemId":1}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("add collection item = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/collections/1", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"name":"topic.md"`) {
		t.Fatalf("read collection = %d %s", response.Code, response.Body.String())
	}
}

func TestMusicGroupsTracksAndPersistsPlaylistQueue(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	for index, title := range []string{"Abertura", "Estudo"} {
		name := title + ".mp3"
		if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,title) VALUES(?,?,'.mp3','audio',100,1,?,?)`, name, name, "hash-"+title, title); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`INSERT INTO audio_metadata(item_id,title,artist,album,track_number) VALUES(?,?,?,?,?)`, index+1, title, "Ana", "Álbum local", index+1); err != nil {
			t.Fatal(err)
		}
	}
	response := phaseFiveRequest(handler, http.MethodGet, "/api/music", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"album":"Álbum local"`) || !strings.Contains(response.Body.String(), `"name":"Ana"`) {
		t.Fatalf("music listing = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodPost, "/api/playlists", `{"name":"Sessão"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("create playlist = %d %s", response.Code, response.Body.String())
	}
	for id := 1; id <= 2; id++ {
		response = phaseFiveRequest(handler, http.MethodPost, "/api/playlists/1/items", `{"itemId":`+string(rune('0'+id))+`}`)
		if response.Code != http.StatusCreated {
			t.Fatalf("add playlist track = %d %s", response.Code, response.Body.String())
		}
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/playlists/1", "")
	if response.Code != http.StatusOK || strings.Count(response.Body.String(), `"artist":"Ana"`) != 2 {
		t.Fatalf("playlist tracks = %d %s", response.Code, response.Body.String())
	}
}

func TestMusicNormalizesAlbumAndArtistGroupsAndListsUntaggedAlbums(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	rows := []struct {
		name, artist, album string
	}{
		{"one.mp3", "Ana", "Disco Um"},
		{"two.mp3", " ana ", " Disco Um "},
		{"three.mp3", "ANA", ""},
	}
	for index, row := range rows {
		if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES(?,?,'.mp3','audio',100,1,?)`, row.name, row.name, "normalize-"+row.name); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`INSERT INTO audio_metadata(item_id,artist,album) VALUES(?,?,?)`, index+1, row.artist, row.album); err != nil {
			t.Fatal(err)
		}
	}
	response := phaseFiveRequest(handler, http.MethodGet, "/api/music", "")
	if response.Code != http.StatusOK {
		t.Fatalf("music grouping = %d %s", response.Code, response.Body.String())
	}
	var result struct {
		Artists  []GroupOptionTest `json:"artists"`
		Albums   []GroupOptionTest `json:"albums"`
		Untagged int               `json:"untaggedAlbumCount"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Artists) != 1 || !strings.EqualFold(result.Artists[0].Name, "Ana") || result.Artists[0].Count != 3 {
		t.Fatalf("normalized artists = %#v", result.Artists)
	}
	if len(result.Albums) != 1 || result.Albums[0].Name != "Disco Um" || result.Albums[0].Count != 2 || result.Untagged != 1 {
		t.Fatalf("normalized albums/untagged count = %#v, %d", result.Albums, result.Untagged)
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/music?album=__without_album__", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"total":1`) {
		t.Fatalf("untagged album filter = %d %s", response.Code, response.Body.String())
	}
}

func TestMusicCoverFallsBackToSiblingTrackInAlbum(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	for index, name := range []string{"without-cover.mp3", "with-cover.mp3"} {
		if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES(?,?,'.mp3','audio',100,1,?)`, name, name, "cover-"+name); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			_, err := database.Exec(`INSERT INTO audio_metadata(item_id,artist,album) VALUES(1,'Ana','Disco Um')`)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			_, err := database.Exec(`INSERT INTO audio_metadata(item_id,artist,album,cover_mime,cover_data) VALUES(2,'Ana','Disco Um','image/jpeg',?)`, []byte("embedded-cover"))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	response := phaseFiveRequest(handler, http.MethodGet, "/api/music/1/cover", "")
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/jpeg" || response.Body.String() != "embedded-cover" {
		t.Fatalf("sibling album cover = %d %q %s", response.Code, response.Header().Get("Content-Type"), response.Body.String())
	}
}

type GroupOptionTest struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func TestMusicPlayerQueueAndPositionPersistInCatalog(t *testing.T) {
	database, handler := phaseFiveTestSetup(t)
	for index, title := range []string{"Primeira", "Segunda"} {
		name := title + ".mp3"
		if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,title) VALUES(?,?,'.mp3','audio',100,1,?,?)`, name, name, "player-"+title, title); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(`INSERT INTO audio_metadata(item_id,title,artist) VALUES(?,?,?)`, index+1, title, "Ana"); err != nil {
			t.Fatal(err)
		}
	}
	response := phaseFiveRequest(handler, http.MethodPut, "/api/music/player-state", `{"itemIds":[1,2],"currentIndex":1,"position":73.5}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("save music player state = %d %s", response.Code, response.Body.String())
	}
	response = phaseFiveRequest(handler, http.MethodGet, "/api/music/player-state", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"currentIndex":1`) || !strings.Contains(response.Body.String(), `"position":73.5`) || !strings.Contains(response.Body.String(), `"title":"Segunda"`) {
		t.Fatalf("read music player state = %d %s", response.Code, response.Body.String())
	}
}

func phaseFiveTestSetup(t *testing.T) (*sql.DB, http.Handler) {
	t.Helper()
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	root := t.TempDir()
	handler := NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, t.TempDir(), root)
	return database, handler
}

func phaseFiveRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
