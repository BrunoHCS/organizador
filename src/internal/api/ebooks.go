package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"biblioteca-ssd/internal/reader"
)

type ebookProgress struct {
	Chapter    int     `json:"chapter"`
	CFI        string  `json:"cfi"`
	Percent    float64 `json:"percent"`
	FontSize   int     `json:"fontSize"`
	LineHeight float64 `json:"lineHeight"`
	Margin     int     `json:"margin"`
	Theme      string  `json:"theme"`
}

type ebookAnnotation struct {
	ID        int64  `json:"id"`
	Chapter   int    `json:"chapter"`
	CFI       string `json:"cfi"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Color     string `json:"color"`
	CreatedAt string `json:"createdAt"`
}

func registerEbookRoutes(mux *http.ServeMux, catalog *sql.DB, paths mediaPaths) {
	mux.HandleFunc("GET /api/books", func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := queryInt(r, "page", 1), min(queryInt(r, "pageSize", 50), 100)
		var total int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE type='ebook' AND removed=0").Scan(&total); err != nil {
			http.Error(w, "falha ao contar livros", 500)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.path,i.name,i.size,p.chapter,p.cfi,p.percent FROM items i LEFT JOIN ebook_progress p ON p.item_id=i.id WHERE i.type='ebook' AND i.removed=0 ORDER BY COALESCE(p.updated_at,'') DESC,i.name COLLATE NOCASE LIMIT ? OFFSET ?`, pageSize, (page-1)*pageSize)
		if err != nil {
			http.Error(w, "falha ao listar livros", 500)
			return
		}
		defer rows.Close()
		books := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var rel, name string
			var size int64
			var chapter sql.NullInt64
			var cfi sql.NullString
			var percent sql.NullFloat64
			if err := rows.Scan(&id, &rel, &name, &size, &chapter, &cfi, &percent); err != nil {
				http.Error(w, "falha ao ler livros", 500)
				return
			}
			metadata := reader.Metadata{Title: strings.TrimSuffix(name, filepath.Ext(name))}
			supported := strings.EqualFold(filepath.Ext(rel), ".epub")
			if supported {
				if fullPath, pathErr := resolveLibraryFile(paths.root, rel); pathErr == nil {
					if details, metadataErr := reader.ReadMetadata(fullPath); metadataErr == nil {
						metadata = details
					}
				}
			}
			status := "unread"
			if percent.Float64 >= 100 {
				status = "read"
			} else if percent.Float64 > 0 {
				status = "reading"
			}
			books = append(books, map[string]any{"id": id, "name": name, "title": metadata.Title, "author": metadata.Author, "size": size, "chapter": chapter.Int64, "cfi": cfi.String, "percent": percent.Float64, "status": status, "supported": supported})
		}
		if rows.Err() != nil {
			http.Error(w, "falha ao listar livros", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"books": books, "total": total, "page": page, "pageSize": pageSize})
	})

	mux.HandleFunc("GET /api/ebooks/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		book, err := reader.Inspect(fullPath)
		if err != nil {
			http.Error(w, "EPUB inválido ou indisponível", 422)
			return
		}
		writeJSON(w, 200, book)
	})

	mux.HandleFunc("GET /api/ebooks/{id}/chapters/{index}", func(w http.ResponseWriter, r *http.Request) {
		_, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		index, err := strconv.Atoi(r.PathValue("index"))
		if err != nil || index < 0 {
			http.Error(w, "capítulo inválido", 400)
			return
		}
		blocks, err := reader.ChapterBlocks(fullPath, index)
		if err != nil {
			http.Error(w, "capítulo indisponível", 404)
			return
		}
		writeJSON(w, 200, map[string]any{"blocks": blocks})
	})

	mux.HandleFunc("GET /api/ebooks/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		_, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		data, contentType, err := reader.Cover(fullPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(data)
	})

	mux.HandleFunc("GET /api/ebooks/{id}/search", func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) < 2 || len(query) > 200 {
			http.Error(w, "termo de busca inválido", 400)
			return
		}
		_, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		results, err := reader.Search(fullPath, query)
		if err != nil {
			http.Error(w, "falha ao buscar no EPUB", 422)
			return
		}
		writeJSON(w, 200, map[string]any{"results": results})
	})

	mux.HandleFunc("GET /api/ebooks/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, _, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		progress, err := loadEbookProgress(r, catalog, id)
		if err != nil {
			http.Error(w, "falha ao ler progresso de leitura", 500)
			return
		}
		writeJSON(w, 200, progress)
	})

	mux.HandleFunc("PUT /api/ebooks/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Chapter    int      `json:"chapter"`
			CFI        string   `json:"cfi"`
			Percent    float64  `json:"percent"`
			FontSize   *int     `json:"fontSize"`
			LineHeight *float64 `json:"lineHeight"`
			Margin     *int     `json:"margin"`
			Theme      *string  `json:"theme"`
		}
		if decodeErr := decodeEbookBody(w, r, &body); decodeErr != nil || body.Chapter < 0 || body.Percent < 0 || body.Percent > 100 || len(body.CFI) > 1024 {
			http.Error(w, "progresso inválido", 400)
			return
		}
		chapterCount, err := reader.ChapterCount(fullPath)
		if err != nil || body.Chapter >= chapterCount {
			http.Error(w, "capítulo fora do EPUB", 400)
			return
		}
		current, err := loadEbookProgress(r, catalog, id)
		if err != nil {
			http.Error(w, "falha ao ler preferências", 500)
			return
		}
		if body.FontSize != nil {
			current.FontSize = *body.FontSize
		}
		if body.LineHeight != nil {
			current.LineHeight = *body.LineHeight
		}
		if body.Margin != nil {
			current.Margin = *body.Margin
		}
		if body.Theme != nil {
			current.Theme = *body.Theme
		}
		if current.FontSize < 12 || current.FontSize > 36 || current.LineHeight < 1 || current.LineHeight > 2.5 || current.Margin < 16 || current.Margin > 160 || !oneOf(current.Theme, "light", "dark", "sepia") {
			http.Error(w, "preferências de leitura inválidas", 400)
			return
		}
		current.Chapter, current.CFI, current.Percent = body.Chapter, body.CFI, body.Percent
		_, err = catalog.ExecContext(r.Context(), `INSERT INTO ebook_progress(item_id,chapter,cfi,percent,font_size,line_height,margin,theme,updated_at) VALUES(?,?,?,?,?,?,?,?,CURRENT_TIMESTAMP) ON CONFLICT(item_id) DO UPDATE SET chapter=excluded.chapter,cfi=excluded.cfi,percent=excluded.percent,font_size=excluded.font_size,line_height=excluded.line_height,margin=excluded.margin,theme=excluded.theme,updated_at=CURRENT_TIMESTAMP`, id, current.Chapter, current.CFI, current.Percent, current.FontSize, current.LineHeight, current.Margin, current.Theme)
		if err != nil {
			http.Error(w, "falha ao salvar progresso", 500)
			return
		}
		writeJSON(w, 200, current)
	})

	mux.HandleFunc("GET /api/ebooks/{id}/annotations", func(w http.ResponseWriter, r *http.Request) {
		id, _, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), "SELECT id,chapter,cfi,kind,text,color,created_at FROM ebook_annotations WHERE item_id=? ORDER BY chapter,id", id)
		if err != nil {
			http.Error(w, "falha ao consultar anotações", 500)
			return
		}
		defer rows.Close()
		annotations := make([]ebookAnnotation, 0)
		for rows.Next() {
			var annotation ebookAnnotation
			if err := rows.Scan(&annotation.ID, &annotation.Chapter, &annotation.CFI, &annotation.Kind, &annotation.Text, &annotation.Color, &annotation.CreatedAt); err != nil {
				http.Error(w, "falha ao ler anotações", 500)
				return
			}
			annotations = append(annotations, annotation)
		}
		if rows.Err() != nil {
			http.Error(w, "falha ao ler anotações", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"annotations": annotations})
	})

	mux.HandleFunc("POST /api/ebooks/{id}/annotations", func(w http.ResponseWriter, r *http.Request) {
		id, fullPath, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var body ebookAnnotation
		if decodeErr := decodeEbookBody(w, r, &body); decodeErr != nil || body.Chapter < 0 || len(body.CFI) == 0 || len(body.CFI) > 1024 || !strings.HasPrefix(body.CFI, "epubcfi(") || !strings.HasSuffix(body.CFI, ")") || !oneOf(body.Kind, "bookmark", "highlight", "note") || len(body.Text) > 8000 || !oneOf(body.Color, "yellow", "green", "blue", "pink", "purple", "") {
			http.Error(w, "anotação inválida", 400)
			return
		}
		chapterCount, err := reader.ChapterCount(fullPath)
		if err != nil || body.Chapter >= chapterCount || (body.Kind == "highlight" && strings.TrimSpace(body.Text) == "") {
			http.Error(w, "anotação fora do EPUB", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "INSERT INTO ebook_annotations(item_id,chapter,cfi,kind,text,color) VALUES(?,?,?,?,?,?)", id, body.Chapter, body.CFI, body.Kind, body.Text, body.Color)
		if err != nil {
			http.Error(w, "falha ao salvar anotação", 500)
			return
		}
		annotationID, _ := result.LastInsertId()
		writeJSON(w, 201, map[string]int64{"id": annotationID})
	})

	mux.HandleFunc("DELETE /api/ebooks/{id}/annotations/{annotationID}", func(w http.ResponseWriter, r *http.Request) {
		id, _, err := ebookPath(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		annotationID, parseErr := strconv.ParseInt(r.PathValue("annotationID"), 10, 64)
		if parseErr != nil || annotationID < 1 {
			http.Error(w, "identificador inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "DELETE FROM ebook_annotations WHERE id=? AND item_id=?", annotationID, id)
		if err != nil {
			http.Error(w, "falha ao remover anotação", 500)
			return
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func ebookPath(r *http.Request, catalog *sql.DB, paths mediaPaths) (int64, string, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, "", errors.New("invalid ebook id")
	}
	var rel string
	var kind string
	if err := catalog.QueryRowContext(r.Context(), "SELECT path,type FROM items WHERE id=? AND removed=0", id).Scan(&rel, &kind); err != nil || kind != "ebook" || !strings.EqualFold(filepath.Ext(rel), ".epub") {
		return 0, "", errors.New("EPUB not found")
	}
	fullPath, err := resolveLibraryFile(paths.root, rel)
	if err != nil {
		return 0, "", err
	}
	return id, fullPath, nil
}

func loadEbookProgress(r *http.Request, catalog *sql.DB, id int64) (ebookProgress, error) {
	progress := ebookProgress{FontSize: 18, LineHeight: 1.75, Margin: 76, Theme: "dark"}
	err := catalog.QueryRowContext(r.Context(), "SELECT chapter,cfi,percent,font_size,line_height,margin,theme FROM ebook_progress WHERE item_id=?", id).Scan(&progress.Chapter, &progress.CFI, &progress.Percent, &progress.FontSize, &progress.LineHeight, &progress.Margin, &progress.Theme)
	if err == sql.ErrNoRows {
		return progress, nil
	}
	return progress, err
}

func decodeEbookBody(w http.ResponseWriter, r *http.Request, target any) error {
	if r.Body == nil {
		return fmt.Errorf("missing request body")
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(target)
}
