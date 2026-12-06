package api

import (
	"database/sql"
	"net/http"

	"biblioteca-ssd/internal/courses"
)

func registerCourseRoutes(mux *http.ServeMux, catalog *sql.DB, paths mediaPaths) {
	mux.HandleFunc("GET /api/courses", func(w http.ResponseWriter, r *http.Request) {
		list, err := loadCourses(r, catalog, paths.root)
		if err != nil {
			http.Error(w, "falha ao detectar cursos", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"courses": list})
	})
	mux.HandleFunc("GET /api/courses/{id}", func(w http.ResponseWriter, r *http.Request) {
		list, err := loadCourses(r, catalog, paths.root)
		if err != nil {
			http.Error(w, "falha ao detectar cursos", 500)
			return
		}
		for _, course := range list {
			if course.ID == r.PathValue("id") {
				writeJSON(w, 200, course)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /api/home", func(w http.ResponseWriter, r *http.Request) {
		list, err := loadCourses(r, catalog, paths.root)
		if err != nil {
			http.Error(w, "falha ao detectar cursos", 500)
			return
		}
		if len(list) > 8 {
			list = list[:8]
		}
		rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.path,i.name,i.extension,i.type,i.size,i.mtime_ns,i.partial_hash,i.removed,i.width,i.height,i.taken_at,i.exif_json,i.pages,i.duration,i.video_codec,i.audio_codec,i.chapters_json,i.audio_tracks_json,i.subtitle_tracks_json,p.position FROM video_progress p JOIN items i ON i.id=p.item_id WHERE i.type='video' AND i.removed=0 AND p.position>0 ORDER BY p.updated_at DESC LIMIT 10`)
		if err != nil {
			http.Error(w, "falha ao carregar retomadas", 500)
			return
		}
		defer rows.Close()
		continueList := []map[string]any{}
		for rows.Next() {
			var item courses.Item
			var ns int64
			var removed int
			var partialHash, exif, videoCodec, audioCodec, chapters, audioTracks, subtitles, takenAt string
			var width, height, pages int
			var position float64
			if err := rows.Scan(&item.ID, &item.Path, &item.Name, &item.Extension, &item.Type, &item.Size, &ns, &partialHash, &removed, &width, &height, &takenAt, &exif, &pages, &item.Duration, &videoCodec, &audioCodec, &chapters, &audioTracks, &subtitles, &position); err != nil {
				http.Error(w, "falha ao ler retomadas", 500)
				return
			}
			continueList = append(continueList, map[string]any{"id": item.ID, "path": item.Path, "name": item.Name, "extension": item.Extension, "type": item.Type, "size": item.Size, "duration": item.Duration, "position": position, "videoCodec": videoCodec, "audioCodec": audioCodec, "chapters": chapters, "subtitleTracks": subtitles})
		}
		if rows.Err() != nil {
			http.Error(w, "falha ao ler retomadas", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"continue": continueList, "courses": list})
	})
}

func loadCourses(r *http.Request, catalog *sql.DB, root string) ([]courses.Course, error) {
	rows, err := catalog.QueryContext(r.Context(), `SELECT id,path,name,extension,type,size,duration,video_codec,audio_codec,chapters_json,subtitle_tracks_json FROM items WHERE removed=0 ORDER BY path COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []courses.Item{}
	for rows.Next() {
		var item courses.Item
		if err := rows.Scan(&item.ID, &item.Path, &item.Name, &item.Extension, &item.Type, &item.Size, &item.Duration, &item.VideoCodec, &item.AudioCodec, &item.Chapters, &item.SubtitleTracks); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return courses.Detect(root, items)
}
