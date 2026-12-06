package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"biblioteca-ssd/internal/media"
)

type mediaPaths struct{ root, data, app string }

func registerMediaRoutes(mux *http.ServeMux, catalog *sql.DB, paths mediaPaths) {
	mux.HandleFunc("GET /media/{id}", func(w http.ResponseWriter, r *http.Request) {
		file, _, err := lookupMediaFile(r, catalog, paths)
		if err != nil {
			http.Error(w, "mídia indisponível", http.StatusNotFound)
			return
		}
		defer file.Close()
		info, statErr := file.Stat()
		if statErr != nil {
			http.Error(w, "mídia indisponível", 404)
			return
		}
		http.ServeContent(w, r, filepath.Base(file.Name()), info.ModTime(), file)
	})
	mux.HandleFunc("GET /thumb/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var rel, kind string
		var duration float64
		if err = catalog.QueryRowContext(r.Context(), "SELECT path,type,duration FROM items WHERE id=? AND removed=0", id).Scan(&rel, &kind, &duration); err != nil {
			http.NotFound(w, r)
			return
		}
		source, err := resolveLibraryFile(paths.root, rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		size := queryInt(r, "size", 320)
		if size != 320 && size != 1080 {
			http.Error(w, "tamanho inválido", 400)
			return
		}
		cache := filepath.Join(paths.data, "thumbs", fmt.Sprintf("%d-%d.jpg", id, size))
		if _, err := os.Stat(cache); err != nil {
			if kind == "pdf" {
				err = media.GeneratePDFCover(source, cache, paths.app)
			} else if kind == "photo" {
				err = media.GenerateThumbnail(source, cache, size, paths.app)
			} else if kind == "video" {
				err = media.GenerateVideoThumbnail(source, cache, size, duration, paths.app)
			} else {
				err = errors.New("sem miniatura")
			}
			if err != nil {
				http.Error(w, "miniatura indisponível", http.StatusUnsupportedMediaType)
				return
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, cache)
	})
	mux.HandleFunc("GET /sprite/{id}/image", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		if _, err := videoID(r, catalog); err != nil {
			http.NotFound(w, r)
			return
		}
		sheet := queryInt(r, "sheet", 0)
		if sheet < 0 || sheet > 100 {
			http.Error(w, "folha inválida", 400)
			return
		}
		name := fmt.Sprintf("%d.jpg", id)
		if sheet > 0 {
			name = fmt.Sprintf("%d-%d.jpg", id, sheet)
		}
		cache := filepath.Join(paths.data, "sprites", name)
		if _, err := os.Stat(cache); err != nil {
			if err := ensureVideoSprite(id, catalog, paths); err != nil {
				http.Error(w, "preview indisponível", 404)
				return
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, cache)
	})
	mux.HandleFunc("GET /sprite/{id}/vtt", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		if _, err := videoID(r, catalog); err != nil {
			http.NotFound(w, r)
			return
		}
		cache := filepath.Join(paths.data, "sprites", fmt.Sprintf("%d.vtt", id))
		if _, err := os.Stat(cache); err != nil {
			if err := ensureVideoSprite(id, catalog, paths); err != nil {
				http.Error(w, "preview indisponível", 404)
				return
			}
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		data, err := os.ReadFile(cache)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		data = []byte(strings.ReplaceAll(string(data), "sprite.jpg", fmt.Sprintf("/sprite/%d/image", id)))
		data = regexp.MustCompile(`sprite-(\d+)\.jpg`).ReplaceAll(data, []byte(fmt.Sprintf("/sprite/%d/image?sheet=$1", id)))
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /thumb/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var kind string
		if err := catalog.QueryRowContext(r.Context(), "SELECT type FROM items WHERE id=? AND removed=0", id).Scan(&kind); err != nil || kind != "pdf" {
			http.NotFound(w, r)
			return
		}
		if queryInt(r, "size", 320) != 320 {
			http.Error(w, "tamanho inválido", 400)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			http.Error(w, "miniatura muito grande", 413)
			return
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "jpeg" || config.Width > 320 || config.Height > 320 {
			http.Error(w, "miniatura inválida", 400)
			return
		}
		cacheDir := filepath.Join(paths.data, "thumbs")
		if err := os.MkdirAll(cacheDir, 0755); err != nil {
			http.Error(w, "falha ao armazenar miniatura", 500)
			return
		}
		temporary, err := os.CreateTemp(cacheDir, fmt.Sprintf("%d-*.jpg", id))
		if err != nil {
			http.Error(w, "falha ao armazenar miniatura", 500)
			return
		}
		defer os.Remove(temporary.Name())
		if _, err = temporary.Write(data); err == nil {
			err = temporary.Sync()
		}
		if closeErr := temporary.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(temporary.Name(), filepath.Join(cacheDir, fmt.Sprintf("%d-320.jpg", id)))
		}
		if err != nil {
			http.Error(w, "falha ao armazenar miniatura", 500)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/pdf/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, err := pdfID(r, catalog)
		if err != nil {
			http.Error(w, "PDF não encontrado", 404)
			return
		}
		var page int
		err = catalog.QueryRowContext(r.Context(), "SELECT page FROM pdf_progress WHERE item_id=?", id).Scan(&page)
		if err == sql.ErrNoRows {
			page = 1
		} else if err != nil {
			http.Error(w, "falha ao ler progresso", 500)
			return
		}
		writeJSON(w, 200, map[string]int{"page": page})
	})
	mux.HandleFunc("PUT /api/pdf/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, err := pdfID(r, catalog)
		if err != nil {
			http.Error(w, "PDF não encontrado", 404)
			return
		}
		var body struct {
			Page int `json:"page"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.Page < 1 {
			http.Error(w, "página inválida", 400)
			return
		}
		var pages int
		_ = catalog.QueryRowContext(r.Context(), "SELECT pages FROM items WHERE id=?", id).Scan(&pages)
		if pages > 0 && body.Page > pages {
			http.Error(w, "página fora do documento", 400)
			return
		}
		_, err = catalog.ExecContext(r.Context(), `INSERT INTO pdf_progress(item_id,page,updated_at) VALUES(?,?,CURRENT_TIMESTAMP) ON CONFLICT(item_id) DO UPDATE SET page=excluded.page,updated_at=CURRENT_TIMESTAMP`, id, body.Page)
		if err != nil {
			http.Error(w, "falha ao salvar progresso", 500)
			return
		}
		writeJSON(w, 200, map[string]int{"page": body.Page})
	})
	mux.HandleFunc("GET /api/pdf/{id}/annotations", func(w http.ResponseWriter, r *http.Request) {
		id, err := pdfID(r, catalog)
		if err != nil {
			http.Error(w, "PDF não encontrado", 404)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), "SELECT id,page,kind,text,color,created_at FROM pdf_annotations WHERE item_id=? ORDER BY page,id", id)
		if err != nil {
			http.Error(w, "falha ao consultar anotações", 500)
			return
		}
		defer rows.Close()
		type annotation struct {
			ID        int64  `json:"id"`
			Page      int    `json:"page"`
			Kind      string `json:"kind"`
			Text      string `json:"text"`
			Color     string `json:"color"`
			CreatedAt string `json:"createdAt"`
		}
		items := []annotation{}
		for rows.Next() {
			var v annotation
			if rows.Scan(&v.ID, &v.Page, &v.Kind, &v.Text, &v.Color, &v.CreatedAt) == nil {
				items = append(items, v)
			}
		}
		writeJSON(w, 200, map[string]any{"annotations": items})
	})
	mux.HandleFunc("POST /api/pdf/{id}/annotations", func(w http.ResponseWriter, r *http.Request) {
		id, err := pdfID(r, catalog)
		if err != nil {
			http.Error(w, "PDF não encontrado", 404)
			return
		}
		var body struct {
			Page  int    `json:"page"`
			Kind  string `json:"kind"`
			Text  string `json:"text"`
			Color string `json:"color"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body) != nil || body.Page < 1 || !oneOf(body.Kind, "bookmark", "highlight", "note") || len(body.Text) > 8000 || len(body.Color) > 32 {
			http.Error(w, "anotação inválida", 400)
			return
		}
		var pages int
		_ = catalog.QueryRowContext(r.Context(), "SELECT pages FROM items WHERE id=?", id).Scan(&pages)
		if pages > 0 && body.Page > pages {
			http.Error(w, "página fora do documento", 400)
			return
		}
		res, err := catalog.ExecContext(r.Context(), "INSERT INTO pdf_annotations(item_id,page,kind,text,color) VALUES(?,?,?,?,?)", id, body.Page, body.Kind, body.Text, body.Color)
		if err != nil {
			http.Error(w, "falha ao salvar anotação", 500)
			return
		}
		newID, _ := res.LastInsertId()
		writeJSON(w, 201, map[string]int64{"id": newID})
	})
	mux.HandleFunc("DELETE /api/pdf/{id}/annotations/{annotationID}", func(w http.ResponseWriter, r *http.Request) {
		id, err := pdfID(r, catalog)
		if err != nil {
			http.Error(w, "PDF não encontrado", 404)
			return
		}
		noteID, e := strconv.ParseInt(r.PathValue("annotationID"), 10, 64)
		if e != nil || noteID < 1 {
			http.Error(w, "identificador inválido", 400)
			return
		}
		res, err := catalog.ExecContext(r.Context(), "DELETE FROM pdf_annotations WHERE id=? AND item_id=?", noteID, id)
		if err != nil {
			http.Error(w, "falha ao remover anotação", 500)
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func pdfID(r *http.Request, db *sql.DB) (int64, error) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id < 1 {
		return 0, e
	}
	var kind string
	e = db.QueryRowContext(r.Context(), "SELECT type FROM items WHERE id=? AND removed=0", id).Scan(&kind)
	if e != nil {
		return 0, e
	}
	if kind != "pdf" {
		return 0, sql.ErrNoRows
	}
	return id, nil
}
func positiveID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}
func oneOf(value string, values ...string) bool {
	for _, candidate := range values {
		if value == candidate {
			return true
		}
	}
	return false
}

func lookupMediaFile(r *http.Request, db *sql.DB, paths mediaPaths) (*os.File, string, error) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id < 1 {
		return nil, "", errors.New("invalid id")
	}
	var rel string
	e = db.QueryRowContext(r.Context(), "SELECT path FROM items WHERE id=? AND removed=0", id).Scan(&rel)
	if e != nil {
		return nil, "", e
	}
	resolved, e := resolveLibraryFile(paths.root, rel)
	if e != nil {
		return nil, "", e
	}
	file, e := os.Open(resolved)
	return file, resolved, e
}
func resolveLibraryFile(root, rel string) (string, error) {
	if filepath.IsAbs(rel) || strings.Contains(rel, "\\") || strings.HasPrefix(filepath.ToSlash(rel), "../") || filepath.ToSlash(rel) == ".." {
		return "", errors.New("invalid catalog path")
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return "", err
	}
	candidate, err := filepath.Abs(filepath.Join(base, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(base, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes library")
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	resolvedRel, err := filepath.Rel(base, resolved)
	if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
		return "", errors.New("symlink escapes library")
	}
	return resolved, nil
}
