package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

var initialMigration = []string{
	`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE IF NOT EXISTS app_meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
}

var catalogMigration = []string{
	`CREATE TABLE IF NOT EXISTS items (
		id INTEGER PRIMARY KEY,
		path TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		extension TEXT NOT NULL,
		type TEXT NOT NULL,
		size INTEGER NOT NULL,
		mtime_ns INTEGER NOT NULL,
		partial_hash TEXT NOT NULL,
		removed INTEGER NOT NULL DEFAULT 0,
		indexed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE INDEX IF NOT EXISTS idx_items_type_path ON items(type, path)`,
	`CREATE INDEX IF NOT EXISTS idx_items_removed ON items(removed)`,
	`CREATE TABLE IF NOT EXISTS scan_runs (
		id INTEGER PRIMARY KEY,
		started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		finished_at TEXT,
		visited INTEGER NOT NULL DEFAULT 0,
		indexed INTEGER NOT NULL DEFAULT 0,
		errors INTEGER NOT NULL DEFAULT 0,
		complete INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS scan_seen (run_id INTEGER NOT NULL, path TEXT NOT NULL, PRIMARY KEY(run_id,path))`,
}

// Open creates the on-disk database, applies initial migrations, and enables
// durable rollback-journal settings required for a removable drive.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	database.SetMaxOpenConns(1)
	if err := migrate(database); err != nil {
		_ = database.Close()
		return nil, err
	}
	return database, nil
}

func migrate(database *sql.DB) error {
	for _, statement := range []string{"PRAGMA journal_mode=DELETE", "PRAGMA synchronous=FULL"} {
		if _, err := database.Exec(statement); err != nil {
			return fmt.Errorf("apply %q: %w", statement, err)
		}
	}
	var exists int
	err := database.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'").Scan(&exists)
	if err != nil {
		return fmt.Errorf("check migration table: %w", err)
	}
	if exists > 0 {
		var applied int
		if err := database.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=1").Scan(&applied); err != nil {
			return fmt.Errorf("read migration state: %w", err)
		}
		if applied > 0 {
			return migrateCatalog(database)
		}
	}
	tx, err := database.Begin()
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	for _, statement := range initialMigration {
		if _, err := tx.Exec(statement); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply initial migration: %w", err)
		}
	}
	if _, err := tx.Exec("INSERT INTO schema_migrations(version, name) VALUES (1, 'initial')"); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("record initial migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit initial migration: %w", err)
	}
	return migrateCatalog(database)
}

func migrateCatalog(database *sql.DB) error {
	var applied int
	if err := database.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=2").Scan(&applied); err != nil {
		return fmt.Errorf("read catalog migration state: %w", err)
	}
	if applied == 0 {
		tx, err := database.Begin()
		if err != nil {
			return fmt.Errorf("begin catalog migration: %w", err)
		}
		for _, statement := range catalogMigration {
			if _, err := tx.Exec(statement); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply catalog migration: %w", err)
			}
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations(version, name) VALUES (2, 'catalog')"); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record catalog migration: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit catalog migration: %w", err)
		}
	}
	return migrateMedia(database)
}

func migrateMedia(database *sql.DB) error {
	var applied int
	if err := database.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=3").Scan(&applied); err != nil {
		return fmt.Errorf("read media migration state: %w", err)
	}
	if applied == 0 {
		tx, err := database.Begin()
		if err != nil {
			return fmt.Errorf("begin media migration: %w", err)
		}
		statements := []string{
			`ALTER TABLE items ADD COLUMN width INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE items ADD COLUMN height INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE items ADD COLUMN taken_at TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE items ADD COLUMN exif_json TEXT NOT NULL DEFAULT '{}'`,
			`ALTER TABLE items ADD COLUMN pages INTEGER NOT NULL DEFAULT 0`,
			`CREATE TABLE IF NOT EXISTS pdf_progress (item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE, page INTEGER NOT NULL DEFAULT 1, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
			`CREATE TABLE IF NOT EXISTS pdf_annotations (id INTEGER PRIMARY KEY, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, page INTEGER NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('bookmark','highlight','note')), text TEXT NOT NULL DEFAULT '', color TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
			`CREATE INDEX IF NOT EXISTS idx_pdf_annotations_item_page ON pdf_annotations(item_id,page)`,
		}
		for _, statement := range statements {
			if _, err := tx.Exec(statement); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply media migration: %w", err)
			}
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations(version,name) VALUES (3,'media')"); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit media migration: %w", err)
		}
	}
	return migrateVideo(database)
}

func migrateVideo(database *sql.DB) error {
	var applied int
	if err := database.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=4").Scan(&applied); err != nil {
		return fmt.Errorf("read video migration state: %w", err)
	}
	if applied > 0 {
		return migrateEbooks(database)
	}
	tx, err := database.Begin()
	if err != nil {
		return fmt.Errorf("begin video migration: %w", err)
	}
	statements := []string{
		`ALTER TABLE items ADD COLUMN duration REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE items ADD COLUMN video_codec TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN audio_codec TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE items ADD COLUMN chapters_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE items ADD COLUMN audio_tracks_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE items ADD COLUMN subtitle_tracks_json TEXT NOT NULL DEFAULT '[]'`,
		`CREATE TABLE IF NOT EXISTS video_progress (item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE, position REAL NOT NULL DEFAULT 0, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply video migration: %w", err)
		}
	}
	if _, err := tx.Exec("INSERT INTO schema_migrations(version,name) VALUES (4,'video')"); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit video migration: %w", err)
	}
	return migrateEbooks(database)
}

func migrateEbooks(database *sql.DB) error {
	var applied int
	if err := database.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=5").Scan(&applied); err != nil {
		return fmt.Errorf("read ebook migration state: %w", err)
	}
	if applied > 0 {
		return nil
	}
	tx, err := database.Begin()
	if err != nil {
		return fmt.Errorf("begin ebook migration: %w", err)
	}
	statements := []string{
		`CREATE TABLE IF NOT EXISTS ebook_progress (item_id INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE, chapter INTEGER NOT NULL DEFAULT 0, cfi TEXT NOT NULL DEFAULT '', percent REAL NOT NULL DEFAULT 0, font_size INTEGER NOT NULL DEFAULT 18, line_height REAL NOT NULL DEFAULT 1.75, margin INTEGER NOT NULL DEFAULT 76, theme TEXT NOT NULL DEFAULT 'dark' CHECK(theme IN ('light','dark','sepia')), updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS ebook_annotations (id INTEGER PRIMARY KEY, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, chapter INTEGER NOT NULL, cfi TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('bookmark','highlight','note')), text TEXT NOT NULL DEFAULT '', color TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE INDEX IF NOT EXISTS idx_ebook_annotations_item_chapter ON ebook_annotations(item_id,chapter,id)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply ebook migration: %w", err)
		}
	}
	if _, err := tx.Exec("INSERT INTO schema_migrations(version,name) VALUES(5,'ebooks')"); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ebook migration: %w", err)
	}
	return nil
}
