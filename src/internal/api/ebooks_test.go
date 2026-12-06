package api

import (
	"archive/zip"
	"database/sql"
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

func TestEbookReaderAndPDFKeepProgressAndHighlightsAfterReopen(t *testing.T) {
	root := t.TempDir()
	writeAPIEPUB(t, filepath.Join(root, "study.epub"))
	databasePath := filepath.Join(t.TempDir(), "catalog.db")
	database, err := catalogdb.Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('study.epub','study.epub','.epub','ebook',100,1,'epub-test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,pages) VALUES('study.pdf','study.pdf','.pdf','pdf',100,1,'pdf-test',4)`); err != nil {
		t.Fatal(err)
	}
	handler := ebookTestHandler(t, root, database)
	response := ebookRequest(handler, http.MethodGet, "/api/ebooks/1", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Guia de Estudos") || !strings.Contains(response.Body.String(), "Capítulo inicial") {
		t.Fatalf("EPUB detail = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/ebooks/1/chapters/0", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Conteúdo pesquisável") {
		t.Fatalf("EPUB chapter = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/ebooks/1/search?q=pesquisável", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "pesquisável") {
		t.Fatalf("EPUB search = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodPut, "/api/ebooks/1/progress", `{"chapter":0,"cfi":"epubcfi(/6/2[chapter-one]!/4/2/4[block-1]:10)","percent":42.5,"fontSize":21,"lineHeight":1.9,"margin":68,"theme":"sepia"}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"percent":42.5`) {
		t.Fatalf("save EPUB progress = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodPost, "/api/ebooks/1/annotations", `{"chapter":0,"cfi":"epubcfi(/6/2[chapter-one]!/4/2/4[block-1]:10)","kind":"highlight","text":"trecho importante","color":"blue"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("save EPUB highlight = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodPut, "/api/pdf/2/progress", `{"page":3}`)
	if response.Code != http.StatusOK {
		t.Fatalf("save PDF progress = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodPost, "/api/pdf/2/annotations", `{"page":3,"kind":"highlight","text":"trecho do PDF","color":"yellow"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("save PDF highlight = %d %s", response.Code, response.Body.String())
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	database, err = catalogdb.Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	handler = ebookTestHandler(t, root, database)
	response = ebookRequest(handler, http.MethodGet, "/api/ebooks/1/progress", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"percent":42.5`) || !strings.Contains(response.Body.String(), `"theme":"sepia"`) {
		t.Fatalf("restored EPUB progress = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/ebooks/1/annotations", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "trecho importante") || !strings.Contains(response.Body.String(), `"color":"blue"`) {
		t.Fatalf("restored EPUB highlight = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/books", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"reading"`) || !strings.Contains(response.Body.String(), "Guia de Estudos") {
		t.Fatalf("ebook shelf = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/pdf/2/progress", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"page":3`) {
		t.Fatalf("restored PDF progress = %d %s", response.Code, response.Body.String())
	}
	response = ebookRequest(handler, http.MethodGet, "/api/pdf/2/annotations", "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "trecho do PDF") {
		t.Fatalf("restored PDF highlight = %d %s", response.Code, response.Body.String())
	}
}

func TestEbookProgressValidatesReaderPreferences(t *testing.T) {
	root := t.TempDir()
	writeAPIEPUB(t, filepath.Join(root, "study.epub"))
	database, err := catalogdb.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash) VALUES('study.epub','study.epub','.epub','ebook',100,1,'test')`); err != nil {
		t.Fatal(err)
	}
	handler := ebookTestHandler(t, root, database)
	response := ebookRequest(handler, http.MethodPut, "/api/ebooks/1/progress", `{"chapter":0,"cfi":"epubcfi(/6/2[chapter-one]!/4/2/2[block-0]:0)","percent":12,"fontSize":40,"theme":"sepia"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid font-size response = %d %s", response.Code, response.Body.String())
	}
}

func ebookTestHandler(t *testing.T, root string, database *sql.DB) http.Handler {
	t.Helper()
	return NewMediaCatalogHandler(fstest.MapFS{"index.html": {Data: []byte("home")}}, "token", database, scanner.Options{Root: root}, t.TempDir(), root)
}

func ebookRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.AddCookie(&http.Cookie{Name: "biblioteca_session", Value: "token"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func writeAPIEPUB(t *testing.T, filename string) {
	t.Helper()
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entries := map[string]string{
		"META-INF/container.xml":  `<container><rootfiles><rootfile full-path="EPUB/package.opf"/></rootfiles></container>`,
		"EPUB/package.opf":        `<package><metadata><dc:title xmlns:dc="x">Guia de Estudos</dc:title><dc:creator xmlns:dc="x">Ana Autora</dc:creator></metadata><manifest><item id="chapter-one" href="Text/chapter.xhtml" media-type="application/xhtml+xml"/><item id="toc" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest><spine toc="toc"><itemref idref="chapter-one"/></spine></package>`,
		"EPUB/Text/chapter.xhtml": `<html><body><h1>Prefácio</h1><p>Conteúdo pesquisável para leitura.</p><p>Outro parágrafo importante.</p></body></html>`,
		"EPUB/toc.ncx":            `<ncx><navMap><navPoint><navLabel><text>Capítulo inicial</text></navLabel><content src="Text/chapter.xhtml"/></navPoint></navMap></ncx>`,
	}
	for name, content := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
