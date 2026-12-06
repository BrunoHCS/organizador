package reader

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEPUBFixture(t *testing.T, opfHref string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "study.epub")
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entries := map[string]string{
		"mimetype":                "application/epub+zip",
		"META-INF/container.xml":  `<container><rootfiles><rootfile full-path="EPUB/package.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"EPUB/package.opf":        `<package><metadata><dc:title xmlns:dc="x">Guia de Estudos</dc:title><dc:creator xmlns:dc="x">Ana Autora</dc:creator><meta name="cover" content="cover"/></metadata><manifest><item id="nav" href="Text/nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="cover" href="Images/cover.jpg" media-type="image/jpeg"/><item id="chapter-one" href="` + opfHref + `" media-type="application/xhtml+xml"/><item id="toc" href="toc.ncx" media-type="application/x-dtbncx+xml"/></manifest><spine toc="toc"><itemref idref="chapter-one"/></spine></package>`,
		"EPUB/Text/nav.xhtml":     `<html><body><nav epub:type="toc"><ol><li><a href="chapter.xhtml#start">Capítulo inicial</a></li></ol></nav></body></html>`,
		"EPUB/toc.ncx":            `<ncx><navMap><navPoint><navLabel><text>Início</text></navLabel><content src="Text/chapter.xhtml"/></navPoint></navMap></ncx>`,
		"EPUB/Text/chapter.xhtml": `<html><body><h1>Prefácio</h1><p id="start">Conteúdo pesquisável para leitura.</p><p>Outro parágrafo importante.</p><script>texto proibido</script></body></html>`,
		"EPUB/Images/cover.jpg":   "imagem de capa",
	}
	if opfHref != "Text/chapter.xhtml" {
		delete(entries, "EPUB/Text/chapter.xhtml")
		entries["EPUB/secret.xhtml"] = `<html><body><p>fora</p></body></html>`
	}
	for name, contents := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestEPUBMetadataTOCContentAndSearch(t *testing.T) {
	filename := writeEPUBFixture(t, "Text/chapter.xhtml")
	metadata, err := ReadMetadata(filename)
	if err != nil || metadata.Title != "Guia de Estudos" || metadata.Author != "Ana Autora" {
		t.Fatalf("package metadata = %#v, error = %v", metadata, err)
	}
	if count, err := ChapterCount(filename); err != nil || count != 1 {
		t.Fatalf("chapter count = %d, error = %v", count, err)
	}
	book, err := Inspect(filename)
	if err != nil {
		t.Fatal(err)
	}
	if book.Metadata.Title != "Guia de Estudos" || book.Metadata.Author != "Ana Autora" {
		t.Fatalf("metadata = %#v", book.Metadata)
	}
	if len(book.TOC) != 1 || book.TOC[0].Title != "Capítulo inicial" || book.TOC[0].Chapter != 0 {
		t.Fatalf("table of contents = %#v", book.TOC)
	}
	if !strings.Contains(book.TOC[0].CFI, "[block-1]") {
		t.Fatalf("table of contents did not resolve its fragment: %q", book.TOC[0].CFI)
	}
	blocks, err := ChapterBlocks(filename, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 || blocks[0].Text != "Prefácio" || strings.Contains(strings.Join(blockTexts(blocks), " "), "proibido") {
		t.Fatalf("chapter blocks = %#v", blocks)
	}
	if !strings.HasPrefix(blocks[1].CFI, "epubcfi(/6/2[chapter-one]!") {
		t.Fatalf("chapter locator = %q", blocks[1].CFI)
	}
	results, err := Search(filename, "pesquisável")
	if err != nil || len(results) != 1 || results[0].Chapter != 0 || !strings.Contains(results[0].Snippet, "pesquisável") {
		t.Fatalf("search results = %#v, error = %v", results, err)
	}
	cover, contentType, err := Cover(filename)
	if err != nil || contentType != "image/jpeg" || string(cover) != "imagem de capa" {
		t.Fatalf("cover = %q (%s), error = %v", cover, contentType, err)
	}
}

func TestEPUBRejectsChapterPathTraversal(t *testing.T) {
	filename := writeEPUBFixture(t, "../../../secret.xhtml")
	if _, err := Inspect(filename); err == nil {
		t.Fatal("expected an EPUB chapter path traversal error")
	}
}

func blockTexts(blocks []Block) []string {
	texts := make([]string, len(blocks))
	for index, block := range blocks {
		texts[index] = block.Text
	}
	return texts
}
