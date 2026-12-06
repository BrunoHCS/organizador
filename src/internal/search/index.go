// Package search maintains the local full-text index used by the catalog.
package search

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ContentIndexLimit is the fixed cap for extracted PDF/EPUB text per file.
const ContentIndexLimit = 1 << 20

type Execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type Document struct {
	ID                                                   int64
	Name, Title, Author, Tags, Metadata, Content, Status string
	IndexedBytes                                         int
}

func Index(ctx context.Context, database Execer, doc Document) error {
	if _, err := database.ExecContext(ctx, "DELETE FROM search_index WHERE rowid=?", doc.ID); err != nil {
		return err
	}
	if _, err := database.ExecContext(ctx, "INSERT INTO search_index(rowid,item_id,name,title,author,tags,metadata,content) VALUES(?,?,?,?,?,?,?,?)", doc.ID, doc.ID, doc.Name, doc.Title, doc.Author, doc.Tags, doc.Metadata, doc.Content); err != nil {
		return err
	}
	if doc.Status != "" {
		_, err := database.ExecContext(ctx, `INSERT INTO content_index_status(item_id,status,indexed_bytes,updated_at) VALUES(?,?,?,CURRENT_TIMESTAMP) ON CONFLICT(item_id) DO UPDATE SET status=excluded.status,indexed_bytes=excluded.indexed_bytes,updated_at=CURRENT_TIMESTAMP`, doc.ID, doc.Status, doc.IndexedBytes)
		return err
	}
	_, err := database.ExecContext(ctx, "DELETE FROM content_index_status WHERE item_id=?", doc.ID)
	return err
}

// FTSQuery converts user input into quoted terms joined with AND, preventing
// operators and punctuation in the input from changing the SQL/FTS expression.
func FTSQuery(input string) string {
	var terms []string
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		terms = append(terms, `"`+strings.ReplaceAll(current.String(), `"`, `""`)+`"`)
		current.Reset()
	}
	for _, char := range input {
		if unicode.IsLetter(char) || unicode.IsNumber(char) || char == '_' {
			current.WriteRune(char)
		} else {
			flush()
		}
	}
	flush()
	if len(terms) == 0 {
		return ""
	}
	return strings.Join(terms, " AND ")
}

func ContentStatus(kind string) string {
	switch kind {
	case "pdf", "ebook":
		return "indexed"
	default:
		return ""
	}
}

func TruncateContent(text string) (string, bool, int) {
	bytes := len(text)
	if bytes <= ContentIndexLimit {
		return text, false, bytes
	}
	end := ContentIndexLimit
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end], true, end
}
