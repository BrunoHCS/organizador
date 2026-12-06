// Package scanner indexes a local library without following links or leaving its root.
package scanner

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"biblioteca-ssd/internal/audio"
	"biblioteca-ssd/internal/media"
	"biblioteca-ssd/internal/reader"
	"biblioteca-ssd/internal/search"
)

type Item struct {
	ID          int64     `json:"id"`
	Path        string    `json:"path"`
	Name        string    `json:"name"`
	Extension   string    `json:"extension"`
	Type        string    `json:"type"`
	Size        int64     `json:"size"`
	ModifiedAt  time.Time `json:"modifiedAt"`
	PartialHash string    `json:"partialHash"`
	Removed     bool      `json:"removed"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	TakenAt     string    `json:"takenAt,omitempty"`
	Exif        string    `json:"exif,omitempty"`
	Pages       int       `json:"pages,omitempty"`
	Duration    float64   `json:"duration,omitempty"`
	VideoCodec  string    `json:"videoCodec,omitempty"`
	AudioCodec  string    `json:"audioCodec,omitempty"`
	Chapters    string    `json:"chapters,omitempty"`
	AudioTracks string    `json:"audioTracks,omitempty"`
	Subtitles   string    `json:"subtitleTracks,omitempty"`
}

type Progress struct {
	Visited int    `json:"visited"`
	Indexed int    `json:"indexed"`
	Errors  int    `json:"errors"`
	Done    bool   `json:"done"`
	Message string `json:"message,omitempty"`
}
type Options struct {
	Root, AppDir, DataDir string
	Excluded              []string
	Workers               int
}

var extensions = map[string]string{
	".jpg": "photo", ".jpeg": "photo", ".png": "photo", ".gif": "photo", ".webp": "photo", ".bmp": "photo", ".tif": "photo", ".tiff": "photo", ".heic": "photo", ".heif": "photo",
	".mp4": "video", ".mkv": "video", ".mov": "video", ".avi": "video", ".webm": "video", ".m4v": "video", ".wmv": "video", ".mpeg": "video", ".mpg": "video",
	".mp3": "audio", ".wav": "audio", ".flac": "audio", ".aac": "audio", ".m4a": "audio", ".ogg": "audio", ".opus": "audio", ".wma": "audio",
	".pdf": "pdf", ".epub": "ebook", ".mobi": "ebook", ".azw": "ebook", ".azw3": "ebook", ".fb2": "ebook",
}

func ClassifyExtension(extension string) string {
	if value, ok := extensions[strings.ToLower(extension)]; ok {
		return value
	}
	return "other"
}

// PartialHash hashes file size, its first 64 KiB and its last 64 KiB.
func PartialHash(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	var sizeBytes [8]byte
	for i := uint(0); i < 8; i++ {
		sizeBytes[i] = byte(uint64(size) >> (i * 8))
	}
	_, _ = h.Write(sizeBytes[:])
	const sample = 64 * 1024
	first := make([]byte, sample)
	n, err := io.ReadFull(f, first)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	_, _ = h.Write(first[:n])
	if size > sample {
		offset := size - sample
		if offset < int64(n) {
			offset = int64(n)
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return "", err
		}
		last := make([]byte, sample)
		n, err = io.ReadFull(f, last)
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return "", err
		}
		_, _ = h.Write(last[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Run scans recursively with bounded workers. Missing rows are marked removed only
// after traversal and processing finish without errors or cancellation.
func Run(ctx context.Context, database *sql.DB, opts Options, report func(Progress)) (Progress, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return Progress{}, err
	}
	root = filepath.Clean(root)
	if opts.Workers <= 0 {
		opts.Workers = runtime.NumCPU()
		if opts.Workers > 8 {
			opts.Workers = 8
		}
	}
	ignored := make([]string, 0, len(opts.Excluded)+3)
	for _, p := range append(append([]string{}, opts.Excluded...), "$RECYCLE.BIN", "System Volume Information") {
		if p != "" {
			if filepath.IsAbs(p) {
				ignored = append(ignored, filepath.Clean(p))
			} else {
				ignored = append(ignored, filepath.Clean(filepath.Join(root, p)))
			}
		}
	}
	if opts.AppDir != "" {
		app, e := filepath.Abs(opts.AppDir)
		if e == nil && !samePath(app, root) {
			ignored = append(ignored, filepath.Clean(app))
		}
	}
	contains := func(candidate string) bool {
		candidate = filepath.Clean(candidate)
		for _, p := range ignored {
			rel, e := filepath.Rel(p, candidate)
			if e == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
				return true
			}
		}
		return false
	}
	var runID int64
	if err := database.QueryRowContext(ctx, "INSERT INTO scan_runs DEFAULT VALUES RETURNING id").Scan(&runID); err != nil {
		return Progress{}, fmt.Errorf("start scan: %w", err)
	}
	if _, err := database.ExecContext(ctx, `DELETE FROM scan_seen WHERE run_id < ?`, runID); err != nil {
		return Progress{}, fmt.Errorf("clean previous scan state: %w", err)
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return Progress{}, fmt.Errorf("begin catalog update: %w", err)
	}
	type file struct {
		path, rel string
		info      os.FileInfo
	}
	jobs := make(chan file, opts.Workers*2)
	var wg sync.WaitGroup
	var mu sync.Mutex
	state := Progress{}
	update := func(delta Progress) {
		mu.Lock()
		state.Visited += delta.Visited
		state.Indexed += delta.Indexed
		state.Errors += delta.Errors
		snapshot := state
		mu.Unlock()
		if report != nil {
			report(snapshot)
		}
	}
	for i := 0; i < opts.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					update(Progress{Errors: 1})
					continue
				}
				_, e := tx.ExecContext(ctx, `INSERT OR IGNORE INTO scan_seen(run_id,path) VALUES(?,?)`, runID, f.rel)
				var oldSize, oldMtime, oldID int64
				var oldHash string
				var oldRemoved int
				var oldWidth, oldHeight, oldPages int
				var oldExif, oldTakenAt, oldVideoCodec, oldAudioCodec, oldChapters, oldAudioTracks, oldSubtitles string
				var oldTitle, oldAuthor string
				var oldTags string
				var oldDuration float64
				lookupErr := tx.QueryRowContext(ctx, `SELECT id,size,mtime_ns,removed,partial_hash,width,height,exif_json,taken_at,pages,duration,video_codec,audio_codec,chapters_json,audio_tracks_json,subtitle_tracks_json,title,author FROM items WHERE path=?`, f.rel).Scan(&oldID, &oldSize, &oldMtime, &oldRemoved, &oldHash, &oldWidth, &oldHeight, &oldExif, &oldTakenAt, &oldPages, &oldDuration, &oldVideoCodec, &oldAudioCodec, &oldChapters, &oldAudioTracks, &oldSubtitles, &oldTitle, &oldAuthor)
				unchanged := lookupErr == nil && oldSize == f.info.Size() && oldMtime == f.info.ModTime().UnixNano() && oldRemoved == 0
				kind := ClassifyExtension(filepath.Ext(f.path))
				var indexedCount int
				if lookupErr == nil {
					_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM search_index WHERE rowid=?`, oldID).Scan(&indexedCount)
				}
				needsIndex := !unchanged || indexedCount == 0
				var audioRows int
				if kind == "audio" && lookupErr == nil {
					_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM audio_metadata WHERE item_id=?`, oldID).Scan(&audioRows)
					needsIndex = needsIndex || audioRows == 0
				}
				if (kind == "pdf" || kind == "ebook") && lookupErr == nil {
					var contentStatusRows int
					_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM content_index_status WHERE item_id=?`, oldID).Scan(&contentStatusRows)
					needsIndex = needsIndex || contentStatusRows == 0
				}
				if needsIndex && lookupErr == nil {
					_ = tx.QueryRowContext(ctx, `SELECT COALESCE(group_concat(t.name,' '),'') FROM item_tags it JOIN tags t ON t.id=it.tag_id WHERE it.item_id=?`, oldID).Scan(&oldTags)
				}
				needsVideoMedia := opts.DataDir != "" && (oldDuration <= 0 || missingThumbnail(opts.DataDir, oldID, 320) || (oldDuration >= 10 && missingSprite(opts.DataDir, oldID)))
				needsMedia := unchanged && ((kind == "photo" && (oldExif == "{}" || (oldWidth > 0 && (missingThumbnail(opts.DataDir, oldID, 320) || missingThumbnail(opts.DataDir, oldID, 1080))))) || (kind == "pdf" && oldPages == 0) || (kind == "video" && needsVideoMedia))
				var hash string
				if e == nil && !unchanged {
					hash, e = PartialHash(f.path, f.info.Size())
				} else if unchanged {
					hash = oldHash
				}
				var width, height, pages int
				var takenAt, exifJSON string
				var videoCodec, audioCodec, chaptersJSON, audioTracksJSON, subtitlesJSON string
				var duration float64
				title := strings.TrimSuffix(filepath.Base(f.path), filepath.Ext(f.path))
				author := ""
				var audioMeta audio.Metadata
				if unchanged {
					width, height, pages = oldWidth, oldHeight, oldPages
					takenAt, exifJSON = oldTakenAt, oldExif
					duration, videoCodec, audioCodec = oldDuration, oldVideoCodec, oldAudioCodec
					chaptersJSON, audioTracksJSON, subtitlesJSON = oldChapters, oldAudioTracks, oldSubtitles
					if oldTitle != "" {
						title = oldTitle
					}
					if oldAuthor != "" {
						author = oldAuthor
					}
				}
				if e == nil && (!unchanged || needsMedia || needsIndex) {
					switch kind {
					case "photo":
						if !unchanged || needsMedia {
							photo, inspectErr := media.InspectPhoto(f.path)
							if inspectErr == nil {
								width, height, takenAt = photo.Width, photo.Height, photo.TakenAt
								exifJSON = media.EncodeMetadata(photo)
							} else {
								exifJSON = "null"
							}
						}
					case "pdf":
						if !unchanged || needsMedia {
							pages, _ = media.PDFPageCount(f.path)
						}
						if !unchanged || needsIndex {
							if metadata, metadataErr := reader.ReadPDFMetadata(f.path); metadataErr == nil {
								if metadata.Title != "" {
									title = metadata.Title
								}
								author = metadata.Author
							}
						}
					case "video":
						if !unchanged || needsMedia {
							if metadata, inspectErr := media.InspectVideo(f.path, opts.AppDir); inspectErr == nil {
								duration, videoCodec, audioCodec = metadata.Duration, metadata.VideoCodec, metadata.AudioCodec
								chapters, _ := json.Marshal(metadata.Chapters)
								audioTracks, _ := json.Marshal(metadata.AudioTracks)
								subtitles, _ := json.Marshal(metadata.SubtitleTracks)
								chaptersJSON, audioTracksJSON, subtitlesJSON = string(chapters), string(audioTracks), string(subtitles)
							}
						}
					case "ebook":
						if (!unchanged || needsIndex) && strings.EqualFold(filepath.Ext(f.path), ".epub") {
							if metadata, metadataErr := reader.ReadMetadata(f.path); metadataErr == nil {
								if metadata.Title != "" {
									title = metadata.Title
								}
								author = metadata.Author
							}
						}
					case "audio":
						if metadata, metadataErr := audio.ReadID3(f.path); metadataErr == nil {
							audioMeta = metadata
							if metadata.Title != "" {
								title = metadata.Title
							}
							author = metadata.Artist
						}
					}
				}
				if e == nil && (!unchanged || needsMedia || needsIndex) {
					ext := strings.ToLower(filepath.Ext(f.path))
					if unchanged && !(kind == "audio" && audioRows == 0) {
						if oldTitle != "" {
							title = oldTitle
						}
						if oldAuthor != "" {
							author = oldAuthor
						}
					}
					_, e = tx.ExecContext(ctx, `INSERT INTO items(path,name,extension,type,size,mtime_ns,partial_hash,removed,indexed_at,width,height,taken_at,exif_json,pages,duration,video_codec,audio_codec,chapters_json,audio_tracks_json,subtitle_tracks_json,title,author) VALUES(?,?,?,?,?,?,?,0,CURRENT_TIMESTAMP,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(path) DO UPDATE SET name=excluded.name,extension=excluded.extension,type=excluded.type,size=excluded.size,mtime_ns=excluded.mtime_ns,partial_hash=excluded.partial_hash,removed=0,indexed_at=CURRENT_TIMESTAMP,width=excluded.width,height=excluded.height,taken_at=excluded.taken_at,exif_json=excluded.exif_json,pages=excluded.pages,duration=excluded.duration,video_codec=excluded.video_codec,audio_codec=excluded.audio_codec,chapters_json=excluded.chapters_json,audio_tracks_json=excluded.audio_tracks_json,subtitle_tracks_json=excluded.subtitle_tracks_json,title=excluded.title,author=excluded.author`, f.rel, filepath.Base(f.path), ext, ClassifyExtension(ext), f.info.Size(), f.info.ModTime().UnixNano(), hash, width, height, takenAt, exifJSON, pages, duration, videoCodec, audioCodec, jsonOrEmptyArray(chaptersJSON), jsonOrEmptyArray(audioTracksJSON), jsonOrEmptyArray(subtitlesJSON), title, author)
					var itemID int64
					if e == nil {
						e = tx.QueryRowContext(ctx, "SELECT id FROM items WHERE path=?", f.rel).Scan(&itemID)
					}
					if e == nil && kind == "audio" {
						if !unchanged || audioRows == 0 {
							if audioMeta.Title == "" {
								audioMeta.Title = title
							}
							if audioMeta.Artist == "" {
								audioMeta.Artist = author
							}
							_, e = tx.ExecContext(ctx, `INSERT INTO audio_metadata(item_id,title,artist,album,album_artist,genre,year,track_number,disc_number,cover_mime,cover_data) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(item_id) DO UPDATE SET title=excluded.title,artist=excluded.artist,album=excluded.album,album_artist=excluded.album_artist,genre=excluded.genre,year=excluded.year,track_number=excluded.track_number,disc_number=excluded.disc_number,cover_mime=excluded.cover_mime,cover_data=excluded.cover_data`, itemID, audioMeta.Title, audioMeta.Artist, audioMeta.Album, audioMeta.AlbumArtist, audioMeta.Genre, audioMeta.Year, audioMeta.Track, audioMeta.Disc, audioMeta.CoverMIME, audioMeta.Cover)
						}
					}
					if e == nil && needsIndex {
						content, status := "", search.ContentStatus(kind)
						var exceeded bool
						var contentErr error
						if kind == "pdf" {
							content, exceeded, contentErr = reader.ExtractPDFText(f.path, search.ContentIndexLimit)
							if contentErr != nil {
								status = "extraction_failed"
							} else if exceeded {
								status = "exceeds_limit"
							}
						} else if kind == "ebook" && strings.EqualFold(filepath.Ext(f.path), ".epub") {
							content, exceeded, contentErr = reader.ExtractEPUBText(f.path, search.ContentIndexLimit)
							if contentErr != nil {
								status = "extraction_failed"
							} else if exceeded {
								status = "exceeds_limit"
							}
						} else if kind == "ebook" {
							status = "unsupported_format"
						}
						content, wasTruncated, indexedBytes := search.TruncateContent(content)
						if wasTruncated {
							status = "exceeds_limit"
						}
						metadata := strings.TrimSpace(strings.Join([]string{audioMeta.Artist, audioMeta.AlbumArtist, audioMeta.Album, audioMeta.Genre}, " "))
						e = search.Index(ctx, tx, search.Document{ID: itemID, Name: filepath.Base(f.path), Title: title, Author: author, Tags: oldTags, Metadata: metadata, Content: content, Status: status, IndexedBytes: indexedBytes})
					}
					if e == nil && opts.DataDir != "" {
						if itemID > 0 {
							cacheDir := filepath.Join(opts.DataDir, "thumbs")
							if kind == "photo" {
								for _, size := range []int{320, 1080} {
									thumb := filepath.Join(cacheDir, fmt.Sprintf("%d-%d.jpg", itemID, size))
									if !unchanged || missingThumbnail(opts.DataDir, itemID, size) {
										_ = media.GenerateThumbnail(f.path, thumb, size, opts.AppDir)
									}
								}
							} else if kind == "pdf" && (!unchanged || missingThumbnail(opts.DataDir, itemID, 320)) {
								_ = media.GeneratePDFCover(f.path, filepath.Join(cacheDir, fmt.Sprintf("%d-320.jpg", itemID)), opts.AppDir)
							} else if kind == "video" {
								for _, size := range []int{320, 1080} {
									if !unchanged || missingThumbnail(opts.DataDir, itemID, size) {
										_ = media.GenerateVideoThumbnail(f.path, filepath.Join(cacheDir, fmt.Sprintf("%d-%d.jpg", itemID, size)), size, duration, opts.AppDir)
									}
								}
								if duration >= 10 {
									spriteDir := filepath.Join(opts.DataDir, "sprites")
									if !unchanged || missingSprite(opts.DataDir, itemID) {
										_ = media.GenerateVideoSprite(f.path, filepath.Join(spriteDir, fmt.Sprintf("%d.jpg", itemID)), filepath.Join(spriteDir, fmt.Sprintf("%d.vtt", itemID)), duration, opts.AppDir)
									}
								}
							}
						}
					}
				}
				if e != nil {
					update(Progress{Visited: 1, Errors: 1})
					continue
				}
				indexed := 0
				if !unchanged || needsMedia || needsIndex {
					indexed = 1
				}
				update(Progress{Visited: 1, Indexed: indexed})
			}
		}()
	}
	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			update(Progress{Errors: 1})
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if path != root && contains(path) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, e := d.Info()
		if e != nil {
			update(Progress{Errors: 1})
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			update(Progress{Errors: 1})
			return nil
		}
		select {
		case jobs <- file{path, filepath.ToSlash(rel), info}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	close(jobs)
	wg.Wait()
	commitErr := tx.Commit()
	mu.Lock()
	final := state
	mu.Unlock()
	complete := walkErr == nil && ctx.Err() == nil && final.Errors == 0 && commitErr == nil
	if commitErr != nil {
		final.Errors++
	}
	if complete {
		if _, err := database.ExecContext(ctx, `UPDATE items SET removed=1 WHERE removed=0 AND NOT EXISTS (SELECT 1 FROM scan_seen s WHERE s.run_id=? AND s.path=items.path)`, runID); err != nil {
			complete = false
			final.Errors++
		}
	}
	_, finishErr := database.ExecContext(context.Background(), `UPDATE scan_runs SET finished_at=CURRENT_TIMESTAMP,visited=?,indexed=?,errors=?,complete=? WHERE id=?`, final.Visited, final.Indexed, final.Errors, boolInt(complete), runID)
	final.Done = true
	final.Message = "Varredura concluída"
	if !complete {
		final.Message = "Varredura incompleta; itens ausentes foram preservados"
	}
	if report != nil {
		report(final)
	}
	if finishErr != nil {
		return final, finishErr
	}
	if commitErr != nil {
		return final, commitErr
	}
	if walkErr != nil && !errors.Is(walkErr, context.Canceled) {
		return final, walkErr
	}
	if ctx.Err() != nil {
		return final, ctx.Err()
	}
	return final, nil
}

func missingThumbnail(dataDir string, itemID int64, size int) bool {
	if dataDir == "" || itemID < 1 {
		return false
	}
	_, err := os.Stat(filepath.Join(dataDir, "thumbs", fmt.Sprintf("%d-%d.jpg", itemID, size)))
	return err != nil
}
func missingSprite(dataDir string, itemID int64) bool {
	if dataDir == "" || itemID < 1 {
		return false
	}
	_, imageErr := os.Stat(filepath.Join(dataDir, "sprites", fmt.Sprintf("%d.jpg", itemID)))
	_, vttErr := os.Stat(filepath.Join(dataDir, "sprites", fmt.Sprintf("%d.vtt", itemID)))
	return imageErr != nil || vttErr != nil
}
func jsonOrEmptyArray(value string) string {
	if value == "" {
		return "[]"
	}
	return value
}
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func List(database *sql.DB, kind, folder string, page, pageSize int) ([]Item, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	where := `removed=0`
	args := []any{}
	if kind != "" && kind != "all" {
		where += ` AND type=?`
		args = append(args, kind)
	}
	if folder != "" {
		clean := filepath.ToSlash(filepath.Clean(folder))
		if clean == "." {
			clean = ""
		}
		if filepath.IsAbs(folder) || strings.HasPrefix(clean, "../") || clean == ".." {
			return nil, 0, fmt.Errorf("invalid folder")
		}
		if clean != "" {
			where += ` AND (path LIKE ? ESCAPE '\')`
			args = append(args, escapeLike(clean)+`/%`)
		}
	}
	var total int
	if err := database.QueryRow(`SELECT count(*) FROM items WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := database.Query(`SELECT id,path,name,extension,type,size,mtime_ns,partial_hash,removed,width,height,taken_at,exif_json,pages,duration,video_codec,audio_codec,chapters_json,audio_tracks_json,subtitle_tracks_json FROM items WHERE `+where+` ORDER BY CASE WHEN type='photo' AND taken_at<>'' THEN taken_at ELSE '' END DESC, path COLLATE NOCASE LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []Item{}
	for rows.Next() {
		var v Item
		var ns int64
		var removed int
		if err := rows.Scan(&v.ID, &v.Path, &v.Name, &v.Extension, &v.Type, &v.Size, &ns, &v.PartialHash, &removed, &v.Width, &v.Height, &v.TakenAt, &v.Exif, &v.Pages, &v.Duration, &v.VideoCodec, &v.AudioCodec, &v.Chapters, &v.AudioTracks, &v.Subtitles); err != nil {
			return nil, 0, err
		}
		v.ModifiedAt = time.Unix(0, ns)
		v.Removed = removed != 0
		items = append(items, v)
	}
	return items, total, rows.Err()
}
func escapeLike(v string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
}
