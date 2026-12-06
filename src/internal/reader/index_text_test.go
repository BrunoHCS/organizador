package reader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractPDFTextAndEnforceContentLimit(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "searchable.pdf")
	data := []byte("%PDF-1.4\n1 0 obj << /Length 90 >>\nstream\nBT /F1 12 Tf (Termo pesquisável dentro do PDF) Tj ET\nendstream\nendobj\n%%EOF")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	text, exceeded, err := ExtractPDFText(filename, 100)
	if err != nil || exceeded || !strings.Contains(text, "Termo pesquisável dentro do PDF") {
		t.Fatalf("PDF text = %q, exceeded=%v, error=%v", text, exceeded, err)
	}
	text, exceeded, err = ExtractPDFText(filename, 12)
	if err != nil || !exceeded || len(text) > 12 {
		t.Fatalf("limited PDF text = %q, exceeded=%v, error=%v", text, exceeded, err)
	}
}

func TestExtractEPUBSpineTextAndEnforceContentLimit(t *testing.T) {
	filename := writeEPUBFixture(t, "Text/chapter.xhtml")
	text, exceeded, err := ExtractEPUBText(filename, 1000)
	if err != nil || exceeded || !strings.Contains(text, "Conteúdo pesquisável para leitura") {
		t.Fatalf("EPUB text = %q, exceeded=%v, error=%v", text, exceeded, err)
	}
	text, exceeded, err = ExtractEPUBText(filename, 24)
	if err != nil || !exceeded || len(text) > 24 {
		t.Fatalf("limited EPUB text = %q, exceeded=%v, error=%v", text, exceeded, err)
	}
}

func TestReadPDFMetadata(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "metadata.pdf")
	if err := os.WriteFile(filename, []byte("%PDF-1.4\n<< /Title (Guia local) /Author (Ana Autora) >>"), 0600); err != nil {
		t.Fatal(err)
	}
	metadata, err := ReadPDFMetadata(filename)
	if err != nil || metadata.Title != "Guia local" || metadata.Author != "Ana Autora" {
		t.Fatalf("PDF metadata = %#v, error=%v", metadata, err)
	}
}
