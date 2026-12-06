package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"

	"biblioteca-ssd/internal/search"
)

const audioPageSize = 50
const untaggedAlbumValue = "__without_album__"

type musicTrack struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist"`
	Album       string  `json:"album"`
	AlbumArtist string  `json:"albumArtist"`
	Genre       string  `json:"genre"`
	Year        int     `json:"year"`
	Track       int     `json:"track"`
	Disc        int     `json:"disc"`
	Path        string  `json:"path"`
	Size        int64   `json:"size"`
	Duration    float64 `json:"duration"`
}

type searchHit struct {
	ID        int64   `json:"id"`
	Type      string  `json:"type"`
	Name      string  `json:"name"`
	Title     string  `json:"title"`
	Author    string  `json:"author"`
	Path      string  `json:"path"`
	Snippet   string  `json:"snippet"`
	Relevance float64 `json:"relevance"`
}

func registerPhaseFiveRoutes(mux *http.ServeMux, catalog *sql.DB) {
	mux.HandleFunc("GET /api/music", func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := queryInt(r, "page", 1), min(queryInt(r, "pageSize", audioPageSize), 100)
		where := `i.type='audio' AND i.removed=0`
		args := make([]any, 0, 3)
		if artist := strings.TrimSpace(r.URL.Query().Get("artist")); artist != "" {
			where += ` AND (lower(trim(a.artist))=lower(trim(?)) OR lower(trim(a.album_artist))=lower(trim(?)))`
			args = append(args, artist, artist)
		}
		if album := strings.TrimSpace(r.URL.Query().Get("album")); album != "" {
			if album == untaggedAlbumValue {
				where += ` AND trim(COALESCE(a.album,''))=''`
			} else {
				where += ` AND lower(trim(a.album))=lower(trim(?))`
				args = append(args, album)
			}
		}
		if query := strings.TrimSpace(r.URL.Query().Get("q")); query != "" {
			where += ` AND (a.title LIKE ? ESCAPE '\' OR a.artist LIKE ? ESCAPE '\' OR a.album LIKE ? ESCAPE '\' OR i.name LIKE ? ESCAPE '\')`
			like := "%" + escapeLikePattern(query) + "%"
			args = append(args, like, like, like, like)
		}
		var total int
		if err := catalog.QueryRowContext(r.Context(), `SELECT count(*) FROM items i LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE `+where, args...).Scan(&total); err != nil {
			http.Error(w, "falha ao contar músicas", 500)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.name,i.path,i.size,i.duration,COALESCE(NULLIF(a.title,''),i.title,i.name),COALESCE(a.artist,''),COALESCE(a.album,''),COALESCE(a.album_artist,''),COALESCE(a.genre,''),COALESCE(a.year,0),COALESCE(a.track_number,0),COALESCE(a.disc_number,0) FROM items i LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE `+where+` ORDER BY a.album COLLATE NOCASE,a.disc_number,a.track_number,a.title COLLATE NOCASE,i.name COLLATE NOCASE LIMIT ? OFFSET ?`, append(args, pageSize, (page-1)*pageSize)...)
		if err != nil {
			http.Error(w, "falha ao listar músicas", 500)
			return
		}
		tracks, scanErr := readMusicTracks(rows)
		if scanErr != nil {
			http.Error(w, "falha ao ler músicas", 500)
			return
		}
		artists := queryNameCounts(r, catalog, `SELECT MIN(COALESCE(NULLIF(trim(a.artist),''),trim(a.album_artist)) COLLATE NOCASE) name,count(*) count FROM items i JOIN audio_metadata a ON a.item_id=i.id WHERE i.type='audio' AND i.removed=0 AND COALESCE(NULLIF(trim(a.artist),''),trim(a.album_artist),'')<>'' GROUP BY lower(trim(COALESCE(NULLIF(trim(a.artist),''),trim(a.album_artist)))) ORDER BY name COLLATE NOCASE`)
		albumQuery := `SELECT MIN(trim(a.album)) name,count(*) count FROM items i JOIN audio_metadata a ON a.item_id=i.id WHERE i.type='audio' AND i.removed=0 AND trim(a.album)<>''`
		albumArgs := make([]any, 0, 1)
		if artist := strings.TrimSpace(r.URL.Query().Get("artist")); artist != "" {
			albumQuery += ` AND (lower(trim(a.artist))=lower(trim(?)) OR lower(trim(a.album_artist))=lower(trim(?)))`
			albumArgs = append(albumArgs, artist, artist)
		}
		albumQuery += ` GROUP BY lower(trim(a.album)) ORDER BY name COLLATE NOCASE`
		albums := queryNameCounts(r, catalog, albumQuery, albumArgs...)
		var untaggedAlbumCount int
		untaggedQuery := `SELECT count(*) FROM items i LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE i.type='audio' AND i.removed=0 AND trim(COALESCE(a.album,''))=''`
		untaggedArgs := make([]any, 0, 1)
		if artist := strings.TrimSpace(r.URL.Query().Get("artist")); artist != "" {
			untaggedQuery += ` AND (lower(trim(a.artist))=lower(trim(?)) OR lower(trim(a.album_artist))=lower(trim(?)))`
			untaggedArgs = append(untaggedArgs, artist, artist)
		}
		_ = catalog.QueryRowContext(r.Context(), untaggedQuery, untaggedArgs...).Scan(&untaggedAlbumCount)
		writeJSON(w, 200, map[string]any{"tracks": tracks, "artists": artists, "albums": albums, "untaggedAlbumCount": untaggedAlbumCount, "total": total, "page": page, "pageSize": pageSize})
	})
	mux.HandleFunc("GET /api/music/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.name,i.path,i.size,i.duration,COALESCE(NULLIF(a.title,''),i.title,i.name),COALESCE(a.artist,''),COALESCE(a.album,''),COALESCE(a.album_artist,''),COALESCE(a.genre,''),COALESCE(a.year,0),COALESCE(a.track_number,0),COALESCE(a.disc_number,0) FROM items i LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE i.id=? AND i.type='audio' AND i.removed=0`, id)
		if err != nil {
			http.Error(w, "falha ao consultar música", 500)
			return
		}
		tracks, scanErr := readMusicTracks(rows)
		if scanErr != nil || len(tracks) == 0 {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, 200, tracks[0])
	})
	mux.HandleFunc("GET /api/music/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var mime string
		var data []byte
		err = catalog.QueryRowContext(r.Context(), `SELECT a.cover_mime,a.cover_data FROM audio_metadata a JOIN items i ON i.id=a.item_id WHERE a.item_id=? AND i.type='audio' AND i.removed=0 AND length(a.cover_data)>0`, id).Scan(&mime, &data)
		if err != nil {
			err = catalog.QueryRowContext(r.Context(), `SELECT sibling.cover_mime,sibling.cover_data FROM audio_metadata current JOIN audio_metadata sibling ON lower(trim(sibling.album))=lower(trim(current.album)) AND lower(trim(COALESCE(NULLIF(trim(sibling.album_artist),''),trim(sibling.artist))))=lower(trim(COALESCE(NULLIF(trim(current.album_artist),''),trim(current.artist)))) JOIN items i ON i.id=sibling.item_id WHERE current.item_id=? AND trim(current.album)<>'' AND i.type='audio' AND i.removed=0 AND length(sibling.cover_data)>0 ORDER BY sibling.item_id LIMIT 1`, id).Scan(&mime, &data)
		}
		if err != nil || len(data) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("GET /api/music/player-state", func(w http.ResponseWriter, r *http.Request) {
		var encodedQueue string
		var currentIndex int
		var position float64
		err := catalog.QueryRowContext(r.Context(), "SELECT queue_json,current_index,position_seconds FROM audio_player_state WHERE id=1").Scan(&encodedQueue, &currentIndex, &position)
		if err == sql.ErrNoRows {
			writeJSON(w, 200, map[string]any{"tracks": []musicTrack{}, "currentIndex": 0, "position": 0})
			return
		}
		if err != nil {
			http.Error(w, "falha ao ler estado do player", 500)
			return
		}
		var ids []int64
		if err := json.Unmarshal([]byte(encodedQueue), &ids); err != nil {
			http.Error(w, "estado do player inválido", 500)
			return
		}
		tracks := make([]musicTrack, 0, len(ids))
		for _, id := range ids {
			if track, trackErr := loadMusicTrack(r, catalog, id); trackErr == nil {
				tracks = append(tracks, track)
			}
		}
		if len(tracks) == 0 {
			currentIndex, position = 0, 0
		} else {
			currentIndex = max(0, min(currentIndex, len(tracks)-1))
		}
		writeJSON(w, 200, map[string]any{"tracks": tracks, "currentIndex": currentIndex, "position": position})
	})
	mux.HandleFunc("PUT /api/music/player-state", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ItemIDs      []int64 `json:"itemIds"`
			CurrentIndex int     `json:"currentIndex"`
			Position     float64 `json:"position"`
		}
		if decodeSmallJSON(w, r, &body) != nil || len(body.ItemIDs) > 1000 || body.CurrentIndex < 0 || body.CurrentIndex >= max(1, len(body.ItemIDs)) || math.IsNaN(body.Position) || math.IsInf(body.Position, 0) || body.Position < 0 || body.Position > 86400 {
			http.Error(w, "estado do player inválido", 400)
			return
		}
		for _, id := range body.ItemIDs {
			var exists int
			if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND type='audio' AND removed=0", id).Scan(&exists); id < 1 || err != nil || exists == 0 {
				http.Error(w, "a fila contém uma faixa indisponível", 400)
				return
			}
		}
		encoded, _ := json.Marshal(body.ItemIDs)
		_, err := catalog.ExecContext(r.Context(), `INSERT INTO audio_player_state(id,queue_json,current_index,position_seconds,updated_at) VALUES(1,?,?,?,CURRENT_TIMESTAMP) ON CONFLICT(id) DO UPDATE SET queue_json=excluded.queue_json,current_index=excluded.current_index,position_seconds=excluded.position_seconds,updated_at=CURRENT_TIMESTAMP`, string(encoded), body.CurrentIndex, body.Position)
		if err != nil {
			http.Error(w, "falha ao salvar estado do player", 500)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /api/playlists", func(w http.ResponseWriter, r *http.Request) {
		rows, err := catalog.QueryContext(r.Context(), `SELECT p.id,p.name,p.created_at,count(pi.item_id) FROM playlists p LEFT JOIN playlist_items pi ON pi.playlist_id=p.id GROUP BY p.id ORDER BY p.name COLLATE NOCASE`)
		if err != nil {
			http.Error(w, "falha ao listar playlists", 500)
			return
		}
		defer rows.Close()
		playlists := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name, created string
			var count int
			if err := rows.Scan(&id, &name, &created, &count); err != nil {
				http.Error(w, "falha ao ler playlists", 500)
				return
			}
			playlists = append(playlists, map[string]any{"id": id, "name": name, "createdAt": created, "count": count})
		}
		if rows.Err() != nil {
			http.Error(w, "falha ao ler playlists", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"playlists": playlists})
	})
	mux.HandleFunc("POST /api/playlists", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if decodeSmallJSON(w, r, &body) != nil || !validLabel(body.Name, 80) {
			http.Error(w, "nome de playlist inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "INSERT INTO playlists(name) VALUES(?)", strings.TrimSpace(body.Name))
		if err != nil {
			http.Error(w, "playlist já existe ou não pôde ser criada", 409)
			return
		}
		id, _ := result.LastInsertId()
		writeJSON(w, 201, map[string]any{"id": id, "name": strings.TrimSpace(body.Name)})
	})
	mux.HandleFunc("GET /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var name, created string
		if err := catalog.QueryRowContext(r.Context(), "SELECT name,created_at FROM playlists WHERE id=?", id).Scan(&name, &created); err != nil {
			http.NotFound(w, r)
			return
		}
		tracks, err := playlistTracks(r, catalog, id)
		if err != nil {
			http.Error(w, "falha ao ler playlist", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "name": name, "createdAt": created, "tracks": tracks})
	})
	mux.HandleFunc("DELETE /api/playlists/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		tx, err := catalog.BeginTx(r.Context(), nil)
		if err != nil {
			http.Error(w, "falha ao remover playlist", 500)
			return
		}
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM playlist_items WHERE playlist_id=?", id); err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao remover faixas", 500)
			return
		}
		result, err := tx.ExecContext(r.Context(), "DELETE FROM playlists WHERE id=?", id)
		if err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao remover playlist", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			_ = tx.Rollback()
			http.NotFound(w, r)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, "falha ao confirmar remoção", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/playlists/{id}/items", func(w http.ResponseWriter, r *http.Request) {
		playlistID, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var body struct {
			ItemID int64 `json:"itemId"`
		}
		if decodeSmallJSON(w, r, &body) != nil || body.ItemID < 1 {
			http.Error(w, "música inválida", 400)
			return
		}
		var isAudio int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND type='audio' AND removed=0", body.ItemID).Scan(&isAudio); err != nil || isAudio == 0 {
			http.Error(w, "música não encontrada", 404)
			return
		}
		var next int
		var playlistExists int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM playlists WHERE id=?", playlistID).Scan(&playlistExists); err != nil || playlistExists == 0 {
			http.Error(w, "playlist não encontrada", 404)
			return
		}
		if err := catalog.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(position),-1)+1 FROM playlist_items WHERE playlist_id=?", playlistID).Scan(&next); err != nil {
			http.Error(w, "falha ao ordenar playlist", 500)
			return
		}
		if _, err := catalog.ExecContext(r.Context(), "INSERT INTO playlist_items(playlist_id,item_id,position) VALUES(?,?,?)", playlistID, body.ItemID, next); err != nil {
			http.Error(w, "música já está na playlist", 409)
			return
		}
		w.WriteHeader(201)
	})
	mux.HandleFunc("DELETE /api/playlists/{id}/items/{itemId}", func(w http.ResponseWriter, r *http.Request) {
		playlistID, e1 := positiveID(r.PathValue("id"))
		itemID, e2 := positiveID(r.PathValue("itemId"))
		if e1 != nil || e2 != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "DELETE FROM playlist_items WHERE playlist_id=? AND item_id=?", playlistID, itemID)
		if err != nil {
			http.Error(w, "falha ao remover música", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	})

	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		fts := search.FTSQuery(query)
		if len(query) < 2 || len(query) > 200 || fts == "" {
			http.Error(w, "termo de busca inválido", 400)
			return
		}
		page, pageSize := queryInt(r, "page", 1), min(queryInt(r, "pageSize", 30), 100)
		where := `search_index MATCH ? AND i.removed=0`
		args := []any{fts}
		if kind := strings.TrimSpace(r.URL.Query().Get("type")); kind != "" && kind != "all" {
			where += ` AND i.type=?`
			args = append(args, kind)
		}
		if tag := strings.TrimSpace(r.URL.Query().Get("tag")); tag != "" {
			where += ` AND EXISTS(SELECT 1 FROM item_tags it JOIN tags t ON t.id=it.tag_id WHERE it.item_id=i.id AND t.name=? COLLATE NOCASE)`
			args = append(args, tag)
		}
		countRows, err := catalog.QueryContext(r.Context(), `SELECT i.type,count(DISTINCT i.id) FROM search_index JOIN items i ON search_index.rowid=i.id WHERE `+where+` GROUP BY i.type`, args...)
		if err != nil {
			http.Error(w, "falha na busca", 500)
			return
		}
		totals := map[string]int{}
		total := 0
		for countRows.Next() {
			var kind string
			var count int
			if countRows.Scan(&kind, &count) == nil {
				totals[kind] = count
				total += count
			}
		}
		if countRows.Err() != nil {
			countRows.Close()
			http.Error(w, "falha ao contar resultados", 500)
			return
		}
		countRows.Close()
		querySQL := `SELECT i.id,i.type,i.name,COALESCE(NULLIF(search_index.title,''),i.title,i.name),COALESCE(NULLIF(search_index.author,''),i.author,''),i.path,snippet(search_index,6,'<mark>','</mark>','…',18),bm25(search_index,0.0,5.0,10.0,7.0,3.0,2.0,1.0) FROM search_index JOIN items i ON search_index.rowid=i.id WHERE ` + where + ` ORDER BY bm25(search_index,0.0,5.0,10.0,7.0,3.0,2.0,1.0),i.name COLLATE NOCASE LIMIT ? OFFSET ?`
		queryArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
		rows, err := catalog.QueryContext(r.Context(), querySQL, queryArgs...)
		if err != nil {
			http.Error(w, "falha na busca", 500)
			return
		}
		defer rows.Close()
		groups := map[string][]searchHit{}
		for rows.Next() {
			var hit searchHit
			if err := rows.Scan(&hit.ID, &hit.Type, &hit.Name, &hit.Title, &hit.Author, &hit.Path, &hit.Snippet, &hit.Relevance); err != nil {
				http.Error(w, "falha ao ler resultados", 500)
				return
			}
			groups[hit.Type] = append(groups[hit.Type], hit)
		}
		if rows.Err() != nil {
			http.Error(w, "falha ao ler resultados", 500)
			return
		}
		keys := make([]string, 0, len(groups))
		for kind := range groups {
			keys = append(keys, kind)
		}
		sort.Strings(keys)
		out := make([]map[string]any, 0, len(keys))
		for _, kind := range keys {
			out = append(out, map[string]any{"type": kind, "total": totals[kind], "items": groups[kind]})
		}
		writeJSON(w, 200, map[string]any{"groups": out, "total": total, "page": page, "pageSize": pageSize})
	})
	mux.HandleFunc("GET /api/search/index-status", func(w http.ResponseWriter, r *http.Request) {
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		where := `i.removed=0`
		args := []any{}
		if status != "" {
			where += ` AND s.status=?`
			args = append(args, status)
		}
		var total int
		if err := catalog.QueryRowContext(r.Context(), `SELECT count(*) FROM content_index_status s JOIN items i ON i.id=s.item_id WHERE `+where, args...).Scan(&total); err != nil {
			http.Error(w, "falha ao contar estado da indexação", 500)
			return
		}
		page, pageSize := queryInt(r, "page", 1), min(queryInt(r, "pageSize", 100), 200)
		query := `SELECT i.id,i.name,i.path,i.size,s.status,s.indexed_bytes FROM content_index_status s JOIN items i ON i.id=s.item_id WHERE ` + where + ` ORDER BY CASE s.status WHEN 'exceeds_limit' THEN 0 ELSE 1 END,i.name COLLATE NOCASE LIMIT ? OFFSET ?`
		rows, err := catalog.QueryContext(r.Context(), query, append(args, pageSize, (page-1)*pageSize)...)
		if err != nil {
			http.Error(w, "falha ao consultar estado da indexação", 500)
			return
		}
		defer rows.Close()
		files := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name, path, status string
			var size int64
			var indexed int
			if err := rows.Scan(&id, &name, &path, &size, &status, &indexed); err != nil {
				http.Error(w, "falha ao ler estado da indexação", 500)
				return
			}
			files = append(files, map[string]any{"id": id, "name": name, "path": path, "size": size, "status": status, "indexedBytes": indexed})
		}
		writeJSON(w, 200, map[string]any{"limitBytes": search.ContentIndexLimit, "files": files, "total": total, "page": page, "pageSize": pageSize})
	})

	registerOrganizationRoutes(mux, catalog)
}

func registerOrganizationRoutes(mux *http.ServeMux, catalog *sql.DB) {
	mux.HandleFunc("GET /api/favorites", func(w http.ResponseWriter, r *http.Request) {
		rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.name,i.path,i.type,i.title,i.author,COALESCE(a.artist,''),COALESCE(a.album,''),f.created_at FROM favorites f JOIN items i ON i.id=f.item_id LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE i.removed=0 ORDER BY f.created_at DESC,i.name COLLATE NOCASE`)
		if err != nil {
			http.Error(w, "falha ao listar favoritos", 500)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name, path, kind, title, author, artist, album, created string
			if err := rows.Scan(&id, &name, &path, &kind, &title, &author, &artist, &album, &created); err != nil {
				http.Error(w, "falha ao ler favoritos", 500)
				return
			}
			items = append(items, map[string]any{"id": id, "name": name, "path": path, "type": kind, "title": title, "author": author, "artist": artist, "album": album, "createdAt": created})
		}
		writeJSON(w, 200, map[string]any{"items": items})
	})
	mux.HandleFunc("POST /api/favorites/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var exists int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND removed=0", id).Scan(&exists); err != nil || exists == 0 {
			http.NotFound(w, r)
			return
		}
		if _, err := catalog.ExecContext(r.Context(), "INSERT OR IGNORE INTO favorites(item_id) VALUES(?)", id); err != nil {
			http.Error(w, "falha ao favoritar", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/favorites/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "DELETE FROM favorites WHERE item_id=?", id)
		if err != nil {
			http.Error(w, "falha ao remover favorito", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/tags", func(w http.ResponseWriter, r *http.Request) {
		rows, err := catalog.QueryContext(r.Context(), `SELECT t.id,t.name,count(it.item_id) FROM tags t LEFT JOIN item_tags it ON it.tag_id=t.id GROUP BY t.id ORDER BY t.name COLLATE NOCASE`)
		if err != nil {
			http.Error(w, "falha ao listar tags", 500)
			return
		}
		defer rows.Close()
		tags := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name string
			var count int
			if err := rows.Scan(&id, &name, &count); err != nil {
				http.Error(w, "falha ao ler tags", 500)
				return
			}
			tags = append(tags, map[string]any{"id": id, "name": name, "count": count})
		}
		writeJSON(w, 200, map[string]any{"tags": tags})
	})
	mux.HandleFunc("POST /api/tags", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name   string `json:"name"`
			ItemID int64  `json:"itemId"`
		}
		if decodeSmallJSON(w, r, &body) != nil || !validLabel(body.Name, 48) {
			http.Error(w, "tag inválida", 400)
			return
		}
		name := strings.TrimSpace(body.Name)
		if body.ItemID > 0 {
			var exists int
			if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND removed=0", body.ItemID).Scan(&exists); err != nil || exists == 0 {
				http.NotFound(w, r)
				return
			}
		}
		_, err := catalog.ExecContext(r.Context(), "INSERT OR IGNORE INTO tags(name) VALUES(?)", name)
		if err != nil {
			http.Error(w, "falha ao criar tag", 500)
			return
		}
		var id int64
		if err := catalog.QueryRowContext(r.Context(), "SELECT id FROM tags WHERE name=? COLLATE NOCASE", name).Scan(&id); err != nil {
			http.Error(w, "falha ao consultar tag", 500)
			return
		}
		if body.ItemID > 0 {
			if _, err := catalog.ExecContext(r.Context(), "INSERT OR IGNORE INTO item_tags(item_id,tag_id) VALUES(?,?)", body.ItemID, id); err != nil {
				http.Error(w, "falha ao associar tag", 500)
				return
			}
			refreshSearchTags(r, catalog, body.ItemID)
		}
		writeJSON(w, 201, map[string]any{"id": id, "name": name})
	})
	mux.HandleFunc("DELETE /api/tags/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		tx, err := catalog.BeginTx(r.Context(), nil)
		if err != nil {
			http.Error(w, "falha ao remover tag", 500)
			return
		}
		rows, err := tx.QueryContext(r.Context(), "SELECT item_id FROM item_tags WHERE tag_id=?", id)
		if err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao atualizar busca", 500)
			return
		}
		itemIDs := []int64{}
		for rows.Next() {
			var itemID int64
			if rows.Scan(&itemID) == nil {
				itemIDs = append(itemIDs, itemID)
			}
		}
		_ = rows.Close()
		if _, err = tx.ExecContext(r.Context(), "DELETE FROM item_tags WHERE tag_id=?", id); err == nil {
			_, err = tx.ExecContext(r.Context(), "DELETE FROM tags WHERE id=?", id)
		}
		if err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao remover tag", 500)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "falha ao confirmar remoção", 500)
			return
		}
		for _, itemID := range itemIDs {
			refreshSearchTags(r, catalog, itemID)
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/items/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		rows, err := catalog.QueryContext(r.Context(), "SELECT t.id,t.name FROM item_tags it JOIN tags t ON t.id=it.tag_id WHERE it.item_id=? ORDER BY t.name COLLATE NOCASE", id)
		if err != nil {
			http.Error(w, "falha ao listar tags", 500)
			return
		}
		defer rows.Close()
		tags := make([]map[string]any, 0)
		for rows.Next() {
			var tagID int64
			var name string
			if rows.Scan(&tagID, &name) == nil {
				tags = append(tags, map[string]any{"id": tagID, "name": name})
			}
		}
		writeJSON(w, 200, map[string]any{"tags": tags})
	})
	mux.HandleFunc("POST /api/items/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		itemID, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var body struct {
			TagID int64 `json:"tagId"`
		}
		if decodeSmallJSON(w, r, &body) != nil || body.TagID < 1 {
			http.Error(w, "tag inválida", 400)
			return
		}
		var exists int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND removed=0", itemID).Scan(&exists); err != nil || exists == 0 {
			http.NotFound(w, r)
			return
		}
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM tags WHERE id=?", body.TagID).Scan(&exists); err != nil || exists == 0 {
			http.Error(w, "tag não encontrada", 404)
			return
		}
		if _, err := catalog.ExecContext(r.Context(), "INSERT OR IGNORE INTO item_tags(item_id,tag_id) VALUES(?,?)", itemID, body.TagID); err != nil {
			http.Error(w, "falha ao associar tag", 500)
			return
		}
		refreshSearchTags(r, catalog, itemID)
		w.WriteHeader(201)
	})
	mux.HandleFunc("DELETE /api/items/{id}/tags/{tagId}", func(w http.ResponseWriter, r *http.Request) {
		itemID, e1 := positiveID(r.PathValue("id"))
		tagID, e2 := positiveID(r.PathValue("tagId"))
		if e1 != nil || e2 != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "DELETE FROM item_tags WHERE item_id=? AND tag_id=?", itemID, tagID)
		if err != nil {
			http.Error(w, "falha ao remover tag", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		refreshSearchTags(r, catalog, itemID)
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/items/{id}/tags/available", func(w http.ResponseWriter, r *http.Request) {
		rows, err := catalog.QueryContext(r.Context(), "SELECT id,name FROM tags ORDER BY name COLLATE NOCASE")
		if err != nil {
			http.Error(w, "falha ao consultar tags", 500)
			return
		}
		defer rows.Close()
		tags := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name string
			if rows.Scan(&id, &name) == nil {
				tags = append(tags, map[string]any{"id": id, "name": name})
			}
		}
		writeJSON(w, 200, map[string]any{"tags": tags})
	})
	mux.HandleFunc("GET /api/collections", func(w http.ResponseWriter, r *http.Request) {
		rows, err := catalog.QueryContext(r.Context(), `SELECT c.id,c.name,c.description,c.created_at,count(ci.item_id) FROM collections c LEFT JOIN collection_items ci ON ci.collection_id=c.id GROUP BY c.id ORDER BY c.name COLLATE NOCASE`)
		if err != nil {
			http.Error(w, "falha ao listar coleções", 500)
			return
		}
		defer rows.Close()
		collections := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var name, description, created string
			var count int
			if rows.Scan(&id, &name, &description, &created, &count) == nil {
				collections = append(collections, map[string]any{"id": id, "name": name, "description": description, "createdAt": created, "count": count})
			}
		}
		writeJSON(w, 200, map[string]any{"collections": collections})
	})
	mux.HandleFunc("POST /api/collections", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if decodeSmallJSON(w, r, &body) != nil || !validLabel(body.Name, 80) || len(body.Description) > 500 {
			http.Error(w, "coleção inválida", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "INSERT INTO collections(name,description) VALUES(?,?)", strings.TrimSpace(body.Name), strings.TrimSpace(body.Description))
		if err != nil {
			http.Error(w, "coleção já existe ou não pôde ser criada", 409)
			return
		}
		id, _ := result.LastInsertId()
		writeJSON(w, 201, map[string]any{"id": id, "name": strings.TrimSpace(body.Name), "description": strings.TrimSpace(body.Description)})
	})
	mux.HandleFunc("GET /api/collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var name, description string
		if err := catalog.QueryRowContext(r.Context(), "SELECT name,description FROM collections WHERE id=?", id).Scan(&name, &description); err != nil {
			http.NotFound(w, r)
			return
		}
		items, err := collectionItems(r, catalog, id)
		if err != nil {
			http.Error(w, "falha ao consultar coleção", 500)
			return
		}
		writeJSON(w, 200, map[string]any{"id": id, "name": name, "description": description, "items": items})
	})
	mux.HandleFunc("DELETE /api/collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		tx, err := catalog.BeginTx(r.Context(), nil)
		if err != nil {
			http.Error(w, "falha ao remover coleção", 500)
			return
		}
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM collection_items WHERE collection_id=?", id); err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao remover itens da coleção", 500)
			return
		}
		result, err := tx.ExecContext(r.Context(), "DELETE FROM collections WHERE id=?", id)
		if err != nil {
			_ = tx.Rollback()
			http.Error(w, "falha ao remover coleção", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			_ = tx.Rollback()
			http.NotFound(w, r)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, "falha ao confirmar remoção", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/collections/{id}/items", func(w http.ResponseWriter, r *http.Request) {
		collectionID, err := positiveID(r.PathValue("id"))
		if err != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		var body struct {
			ItemID int64 `json:"itemId"`
		}
		if decodeSmallJSON(w, r, &body) != nil || body.ItemID < 1 {
			http.Error(w, "arquivo inválido", 400)
			return
		}
		var exists int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM items WHERE id=? AND removed=0", body.ItemID).Scan(&exists); err != nil || exists == 0 {
			http.NotFound(w, r)
			return
		}
		var position int
		var collectionExists int
		if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM collections WHERE id=?", collectionID).Scan(&collectionExists); err != nil || collectionExists == 0 {
			http.NotFound(w, r)
			return
		}
		if err := catalog.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(position),-1)+1 FROM collection_items WHERE collection_id=?", collectionID).Scan(&position); err != nil {
			http.Error(w, "falha ao ordenar coleção", 500)
			return
		}
		if _, err := catalog.ExecContext(r.Context(), "INSERT INTO collection_items(collection_id,item_id,position) VALUES(?,?,?)", collectionID, body.ItemID, position); err != nil {
			http.Error(w, "arquivo já está na coleção", 409)
			return
		}
		w.WriteHeader(201)
	})
	mux.HandleFunc("DELETE /api/collections/{id}/items/{itemId}", func(w http.ResponseWriter, r *http.Request) {
		collectionID, e1 := positiveID(r.PathValue("id"))
		itemID, e2 := positiveID(r.PathValue("itemId"))
		if e1 != nil || e2 != nil {
			http.Error(w, "identificador inválido", 400)
			return
		}
		result, err := catalog.ExecContext(r.Context(), "DELETE FROM collection_items WHERE collection_id=? AND item_id=?", collectionID, itemID)
		if err != nil {
			http.Error(w, "falha ao remover arquivo", 500)
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	})
}

func readMusicTracks(rows *sql.Rows) ([]musicTrack, error) {
	defer rows.Close()
	tracks := make([]musicTrack, 0)
	for rows.Next() {
		var t musicTrack
		if err := rows.Scan(&t.ID, &t.Name, &t.Path, &t.Size, &t.Duration, &t.Title, &t.Artist, &t.Album, &t.AlbumArtist, &t.Genre, &t.Year, &t.Track, &t.Disc); err != nil {
			return nil, err
		}
		tracks = append(tracks, t)
	}
	return tracks, rows.Err()
}

func loadMusicTrack(r *http.Request, catalog *sql.DB, id int64) (musicTrack, error) {
	var track musicTrack
	err := catalog.QueryRowContext(r.Context(), `SELECT i.id,i.name,i.path,i.size,i.duration,COALESCE(NULLIF(a.title,''),i.title,i.name),COALESCE(a.artist,''),COALESCE(a.album,''),COALESCE(a.album_artist,''),COALESCE(a.genre,''),COALESCE(a.year,0),COALESCE(a.track_number,0),COALESCE(a.disc_number,0) FROM items i LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE i.id=? AND i.type='audio' AND i.removed=0`, id).Scan(&track.ID, &track.Name, &track.Path, &track.Size, &track.Duration, &track.Title, &track.Artist, &track.Album, &track.AlbumArtist, &track.Genre, &track.Year, &track.Track, &track.Disc)
	return track, err
}

func playlistTracks(r *http.Request, catalog *sql.DB, playlistID int64) ([]musicTrack, error) {
	rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.name,i.path,i.size,i.duration,COALESCE(NULLIF(a.title,''),i.title,i.name),COALESCE(a.artist,''),COALESCE(a.album,''),COALESCE(a.album_artist,''),COALESCE(a.genre,''),COALESCE(a.year,0),COALESCE(a.track_number,0),COALESCE(a.disc_number,0) FROM playlist_items pi JOIN items i ON i.id=pi.item_id LEFT JOIN audio_metadata a ON a.item_id=i.id WHERE pi.playlist_id=? AND i.removed=0 ORDER BY pi.position,pi.id`, playlistID)
	if err != nil {
		return nil, err
	}
	return readMusicTracks(rows)
}

func collectionItems(r *http.Request, catalog *sql.DB, collectionID int64) ([]map[string]any, error) {
	rows, err := catalog.QueryContext(r.Context(), `SELECT i.id,i.name,i.path,i.type,i.title,i.author FROM collection_items ci JOIN items i ON i.id=ci.item_id WHERE ci.collection_id=? AND i.removed=0 ORDER BY ci.position,ci.added_at`, collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id int64
		var name, path, kind, title, author string
		if err := rows.Scan(&id, &name, &path, &kind, &title, &author); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "name": name, "path": path, "type": kind, "title": title, "author": author})
	}
	return items, rows.Err()
}

func queryNameCounts(r *http.Request, catalog *sql.DB, query string, args ...any) []map[string]any {
	rows, err := catalog.QueryContext(r.Context(), query, args...)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var name string
		var count int
		if rows.Scan(&name, &count) == nil {
			items = append(items, map[string]any{"name": name, "count": count})
		}
	}
	return items
}

func refreshSearchTags(r *http.Request, catalog *sql.DB, itemID int64) {
	var tags string
	if err := catalog.QueryRowContext(r.Context(), `SELECT COALESCE(group_concat(t.name,' '),'') FROM item_tags it JOIN tags t ON t.id=it.tag_id WHERE it.item_id=?`, itemID).Scan(&tags); err != nil {
		return
	}
	var exists int
	if err := catalog.QueryRowContext(r.Context(), "SELECT count(*) FROM search_index WHERE rowid=?", itemID).Scan(&exists); err != nil {
		return
	}
	if exists > 0 {
		_, _ = catalog.ExecContext(r.Context(), "UPDATE search_index SET tags=? WHERE rowid=?", tags, itemID)
		return
	}
	var name, title, author string
	if err := catalog.QueryRowContext(r.Context(), "SELECT name,title,author FROM items WHERE id=? AND removed=0", itemID).Scan(&name, &title, &author); err != nil {
		return
	}
	_, _ = catalog.ExecContext(r.Context(), "INSERT INTO search_index(rowid,item_id,name,title,author,tags,metadata,content) VALUES(?,?,?,?,?,?,?,'')", itemID, itemID, name, title, author, tags, "")
}

func decodeSmallJSON(w http.ResponseWriter, r *http.Request, target any) error {
	if r.Body == nil {
		return fmt.Errorf("missing request body")
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(target)
}
func validLabel(value string, maxLength int) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > maxLength {
		return false
	}
	for _, r := range value {
		if r < 32 {
			return false
		}
	}
	return true
}

func escapeLikePattern(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}
