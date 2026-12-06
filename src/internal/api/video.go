package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"biblioteca-ssd/internal/media"
)

var transcodeLocks sync.Map

func registerVideoRoutes(mux *http.ServeMux, catalog *sql.DB, paths mediaPaths) {
	mux.HandleFunc("GET /api/videos/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, err := videoID(r, catalog)
		if err != nil {
			http.Error(w, "vídeo não encontrado", 404)
			return
		}
		var position, duration float64
		err = catalog.QueryRowContext(r.Context(), `SELECT COALESCE(p.position,0),i.duration FROM items i LEFT JOIN video_progress p ON p.item_id=i.id WHERE i.id=?`, id).Scan(&position, &duration)
		if err != nil {
			http.Error(w, "falha ao ler progresso", 500)
			return
		}
		writeJSON(w, 200, map[string]float64{"position": position, "duration": duration})
	})
	mux.HandleFunc("PUT /api/videos/{id}/progress", func(w http.ResponseWriter, r *http.Request) {
		id, err := videoID(r, catalog)
		if err != nil {
			http.Error(w, "vídeo não encontrado", 404)
			return
		}
		var body struct {
			Position float64 `json:"position"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || math.IsNaN(body.Position) || math.IsInf(body.Position, 0) || body.Position < 0 {
			http.Error(w, "posição inválida", 400)
			return
		}
		var duration float64
		if err := catalog.QueryRowContext(r.Context(), "SELECT duration FROM items WHERE id=?", id).Scan(&duration); err != nil {
			http.Error(w, "vídeo não encontrado", 404)
			return
		}
		if duration > 0 && body.Position > duration+0.5 {
			http.Error(w, "posição fora do vídeo", 400)
			return
		}
		if _, err := catalog.ExecContext(r.Context(), `INSERT INTO video_progress(item_id,position,updated_at) VALUES(?,?,CURRENT_TIMESTAMP) ON CONFLICT(item_id) DO UPDATE SET position=excluded.position,updated_at=CURRENT_TIMESTAMP`, id, body.Position); err != nil {
			http.Error(w, "falha ao salvar progresso", 500)
			return
		}
		writeJSON(w, 200, map[string]float64{"position": body.Position, "duration": duration})
	})
	mux.HandleFunc("GET /api/videos/{id}/subtitles/embedded/{stream}", func(w http.ResponseWriter, r *http.Request) {
		id, err := videoID(r, catalog)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		stream, err := strconv.Atoi(r.PathValue("stream"))
		if err != nil || stream < 0 {
			http.Error(w, "trilha inválida", 400)
			return
		}
		var rel, tracksJSON string
		if err := catalog.QueryRowContext(r.Context(), "SELECT path,subtitle_tracks_json FROM items WHERE id=?", id).Scan(&rel, &tracksJSON); err != nil {
			http.NotFound(w, r)
			return
		}
		var tracks []media.VideoTrack
		if json.Unmarshal([]byte(tracksJSON), &tracks) != nil {
			http.Error(w, "metadados de legenda inválidos", 500)
			return
		}
		allowed := false
		for _, track := range tracks {
			if track.Index == stream {
				allowed = true
				break
			}
		}
		if !allowed {
			http.NotFound(w, r)
			return
		}
		source, err := resolveLibraryFile(paths.root, rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		vtt, err := media.ConvertSubtitle(source, stream, paths.app)
		if err != nil || !media.ValidateWebVTT(vtt) {
			http.Error(w, "legenda indisponível", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		_, _ = w.Write(vtt)
	})
	mux.HandleFunc("GET /api/videos/{id}/subtitles/external/{subtitleID}", func(w http.ResponseWriter, r *http.Request) {
		id, err := videoID(r, catalog)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		subtitleID, err := positiveID(r.PathValue("subtitleID"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var videoPath, subtitlePath, subtitleExt string
		if err := catalog.QueryRowContext(r.Context(), "SELECT path FROM items WHERE id=?", id).Scan(&videoPath); err != nil {
			http.NotFound(w, r)
			return
		}
		if err := catalog.QueryRowContext(r.Context(), "SELECT path,extension FROM items WHERE id=? AND removed=0", subtitleID).Scan(&subtitlePath, &subtitleExt); err != nil || !subtitleExtension(subtitleExt) {
			http.NotFound(w, r)
			return
		}
		if filepath.ToSlash(filepath.Dir(filepath.FromSlash(videoPath))) != filepath.ToSlash(filepath.Dir(filepath.FromSlash(subtitlePath))) || !strings.EqualFold(strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath)), strings.TrimSuffix(filepath.Base(subtitlePath), filepath.Ext(subtitlePath))) {
			http.NotFound(w, r)
			return
		}
		source, err := resolveLibraryFile(paths.root, subtitlePath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var vtt []byte
		if strings.EqualFold(subtitleExt, ".vtt") {
			vtt, err = os.ReadFile(source)
		} else {
			vtt, err = media.ConvertExternalSubtitle(source, paths.app)
		}
		if err != nil || !media.ValidateWebVTT(vtt) {
			http.Error(w, "legenda indisponível", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		_, _ = w.Write(vtt)
	})
	mux.HandleFunc("GET /api/videos/{id}/transcoded", func(w http.ResponseWriter, r *http.Request) {
		id, err := videoID(r, catalog)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		file, source, err := lookupMediaFile(r, catalog, paths)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		cacheDir := filepath.Join(paths.data, "cache", "transcodes")
		cache := filepath.Join(cacheDir, fmt.Sprintf("%d-%s.mp4", id, media.TranscodeCacheKey(info.Size(), info.ModTime())))
		if _, err := os.Stat(cache); err != nil {
			if err := os.MkdirAll(cacheDir, 0755); err != nil {
				http.Error(w, "cache indisponível", 500)
				return
			}
			lockValue, _ := transcodeLocks.LoadOrStore(cache, &sync.Mutex{})
			lock := lockValue.(*sync.Mutex)
			lock.Lock()
			if _, err := os.Stat(cache); err != nil {
				temporary, createErr := os.CreateTemp(cacheDir, fmt.Sprintf("%d-*.mp4", id))
				if createErr != nil {
					lock.Unlock()
					http.Error(w, "cache indisponível", 500)
					return
				}
				temporaryPath := temporary.Name()
				_ = temporary.Close()
				_ = os.Remove(temporaryPath)
				if transcodeErr := media.TranscodeVideo(source, temporaryPath, paths.app); transcodeErr != nil {
					_ = os.Remove(temporaryPath)
					lock.Unlock()
					http.Error(w, "transcodificação indisponível; verifique ffmpeg", http.StatusUnsupportedMediaType)
					return
				}
				if renameErr := os.Rename(temporaryPath, cache); renameErr != nil {
					_ = os.Remove(temporaryPath)
					lock.Unlock()
					http.Error(w, "não foi possível armazenar o vídeo", 500)
					return
				}
				oldVersions, _ := filepath.Glob(filepath.Join(cacheDir, fmt.Sprintf("%d-*.mp4", id)))
				for _, oldVersion := range oldVersions {
					if oldVersion != cache {
						_ = os.Remove(oldVersion)
					}
				}
			}
			lock.Unlock()
		}
		transcoded, err := os.Open(cache)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer transcoded.Close()
		transcodedInfo, err := transcoded.Stat()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, filepath.Base(cache), transcodedInfo.ModTime(), transcoded)
	})
}

func videoID(r *http.Request, catalog *sql.DB) (int64, error) {
	id, err := positiveID(r.PathValue("id"))
	if err != nil {
		return 0, err
	}
	var kind string
	err = catalog.QueryRowContext(r.Context(), "SELECT type FROM items WHERE id=? AND removed=0", id).Scan(&kind)
	if err != nil {
		return 0, err
	}
	if kind != "video" {
		return 0, sql.ErrNoRows
	}
	return id, nil
}

func ensureVideoSprite(id int64, catalog *sql.DB, paths mediaPaths) error {
	var rel string
	var duration float64
	if err := catalog.QueryRow("SELECT path,duration FROM items WHERE id=? AND type='video' AND removed=0", id).Scan(&rel, &duration); err != nil {
		return err
	}
	source, err := resolveLibraryFile(paths.root, rel)
	if err != nil {
		return err
	}
	dir := filepath.Join(paths.data, "sprites")
	return media.GenerateVideoSprite(source, filepath.Join(dir, fmt.Sprintf("%d.jpg", id)), filepath.Join(dir, fmt.Sprintf("%d.vtt", id)), duration, paths.app)
}

func subtitleExtension(extension string) bool {
	switch strings.ToLower(extension) {
	case ".srt", ".vtt", ".ass", ".ssa", ".sub", ".smi":
		return true
	default:
		return false
	}
}
