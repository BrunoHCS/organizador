// Package reader reads EPUB metadata and text without extracting archive entries.
package reader

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	maxEPUBSize  = 256 << 20
	maxEntrySize = 32 << 20
	maxTotalSize = 512 << 20
	maxResults   = 100
)

type Metadata struct {
	Title  string `json:"title"`
	Author string `json:"author"`
}

type Chapter struct {
	Index      int    `json:"index"`
	Title      string `json:"title"`
	BlockCount int    `json:"blockCount"`
	StartBlock int    `json:"startBlock"`
	CFI        string `json:"cfi"`
}

type Block struct {
	Index    int    `json:"index"`
	Tag      string `json:"tag"`
	ID       string `json:"id"`
	Text     string `json:"text"`
	CFI      string `json:"cfi"`
	SourceID string `json:"-"`
}

type TOCEntry struct {
	Title   string `json:"title"`
	Chapter int    `json:"chapter"`
	CFI     string `json:"cfi"`
}

type Book struct {
	Metadata    Metadata   `json:"metadata"`
	Chapters    []Chapter  `json:"chapters"`
	TOC         []TOCEntry `json:"toc"`
	TotalBlocks int        `json:"totalBlocks"`
	CoverName   string     `json:"-"`
}

// ReadMetadata reads only the package document, making shelf refreshes cheap.
func ReadMetadata(filePath string) (Metadata, error) {
	archive, err := openArchive(filePath)
	if err != nil {
		return Metadata{}, err
	}
	defer archive.Close()
	pkg, _, err := readPackage(archive)
	if err != nil {
		return Metadata{}, err
	}
	if pkg.metadata.Title == "" {
		pkg.metadata.Title = strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	}
	return pkg.metadata, nil
}

// ChapterCount reads the spine size without parsing the chapter contents.
func ChapterCount(filePath string) (int, error) {
	archive, err := openArchive(filePath)
	if err != nil {
		return 0, err
	}
	defer archive.Close()
	pkg, _, err := readPackage(archive)
	if err != nil {
		return 0, err
	}
	return len(pkg.spine), nil
}

type SearchResult struct {
	Chapter int    `json:"chapter"`
	Title   string `json:"title"`
	CFI     string `json:"cfi"`
	Snippet string `json:"snippet"`
}

type manifestItem struct {
	id, href, mediaType, properties string
}

type navLink struct {
	href, label string
}

type parsedPackage struct {
	metadata Metadata
	coverID  string
	items    map[string]manifestItem
	spine    []manifestItem
	navItem  manifestItem
	ncxItem  manifestItem
}

// Inspect reads the package document and builds a text index for an EPUB.
func Inspect(filePath string) (Book, error) {
	archive, err := openArchive(filePath)
	if err != nil {
		return Book{}, err
	}
	defer archive.Close()
	pkg, opfPath, err := readPackage(archive)
	if err != nil {
		return Book{}, err
	}
	book := Book{Metadata: pkg.metadata}
	if book.Metadata.Title == "" {
		book.Metadata.Title = strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	}
	hrefs := make(map[string]int, len(pkg.spine))
	anchors := make(map[string]string)
	for index, item := range pkg.spine {
		data, readErr := readEntry(archive, archivePath(opfPath, item.href))
		if readErr != nil {
			return Book{}, fmt.Errorf("read EPUB chapter %q: %w", item.href, readErr)
		}
		blocks, parseErr := parseBlocks(data)
		if parseErr != nil {
			return Book{}, fmt.Errorf("parse EPUB chapter %q: %w", item.href, parseErr)
		}
		title := strings.TrimSuffix(filepath.Base(item.href), filepath.Ext(item.href))
		for _, block := range blocks {
			if strings.HasPrefix(block.Tag, "h") && block.Text != "" {
				title = block.Text
				break
			}
		}
		for blockIndex := range blocks {
			blocks[blockIndex].CFI = contentCFI(item.id, index, blockIndex, 0)
			if blocks[blockIndex].SourceID != "" {
				anchors[normalizedHref(archivePath(opfPath, item.href))+"#"+blocks[blockIndex].SourceID] = blocks[blockIndex].CFI
			}
		}
		firstCFI := contentCFI(item.id, index, 0, 0)
		if len(blocks) > 0 {
			firstCFI = blocks[0].CFI
		}
		book.Chapters = append(book.Chapters, Chapter{Index: index, Title: title, BlockCount: len(blocks), StartBlock: book.TotalBlocks, CFI: firstCFI})
		book.TotalBlocks += len(blocks)
		hrefs[normalizedHref(archivePath(opfPath, item.href))] = index
	}
	if len(book.Chapters) == 0 {
		return Book{}, errors.New("EPUB package has no readable chapters")
	}
	if pkg.navItem.id != "" {
		if data, readErr := readEntry(archive, archivePath(opfPath, pkg.navItem.href)); readErr == nil {
			book.TOC = parseNavDocument(data, archivePath(opfPath, pkg.navItem.href), hrefs, anchors, pkg.spine)
		}
	}
	if len(book.TOC) == 0 && pkg.ncxItem.id != "" {
		if data, readErr := readEntry(archive, archivePath(opfPath, pkg.ncxItem.href)); readErr == nil {
			book.TOC = parseNCX(data, archivePath(opfPath, pkg.ncxItem.href), hrefs, anchors, pkg.spine)
		}
	}
	if len(book.TOC) == 0 {
		for _, chapter := range book.Chapters {
			book.TOC = append(book.TOC, TOCEntry{Title: chapter.Title, Chapter: chapter.Index, CFI: contentCFI(pkg.spine[chapter.Index].id, chapter.Index, 0, 0)})
		}
	}
	book.CoverName = ""
	if item, ok := pkg.items[pkg.coverID]; ok {
		book.CoverName = archivePath(opfPath, item.href)
	}
	return book, nil
}

// ChapterBlocks returns the plain text blocks for a spine chapter.
func ChapterBlocks(filePath string, chapterIndex int) ([]Block, error) {
	archive, err := openArchive(filePath)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	pkg, opfPath, err := readPackage(archive)
	if err != nil {
		return nil, err
	}
	if chapterIndex < 0 || chapterIndex >= len(pkg.spine) {
		return nil, errors.New("chapter index out of range")
	}
	item := pkg.spine[chapterIndex]
	data, err := readEntry(archive, archivePath(opfPath, item.href))
	if err != nil {
		return nil, err
	}
	blocks, err := parseBlocks(data)
	if err != nil {
		return nil, err
	}
	for index := range blocks {
		blocks[index].CFI = contentCFI(item.id, chapterIndex, index, 0)
	}
	return blocks, nil
}

// Cover returns the EPUB cover bytes and a safe image content type.
func Cover(filePath string) ([]byte, string, error) {
	archive, err := openArchive(filePath)
	if err != nil {
		return nil, "", err
	}
	defer archive.Close()
	pkg, opfPath, err := readPackage(archive)
	if err != nil {
		return nil, "", err
	}
	item, ok := pkg.items[pkg.coverID]
	if !ok || pkg.coverID == "" {
		return nil, "", errors.New("EPUB cover not found")
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(item.mediaType, ";")[0]))
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return nil, "", errors.New("unsupported EPUB cover image type")
	}
	data, err := readEntry(archive, archivePath(opfPath, item.href))
	return data, contentType, err
}

// Search finds the first matching excerpt in each relevant spine block.
func Search(filePath, query string) ([]SearchResult, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return nil, errors.New("search query is empty")
	}
	book, err := Inspect(filePath)
	if err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0)
	for _, chapter := range book.Chapters {
		blocks, blockErr := ChapterBlocks(filePath, chapter.Index)
		if blockErr != nil {
			return nil, blockErr
		}
		for _, block := range blocks {
			at := strings.Index(strings.ToLower(block.Text), needle)
			if at < 0 {
				continue
			}
			start := max(0, at-65)
			end := min(len(block.Text), at+len(needle)+95)
			for start > 0 && !utf8.RuneStart(block.Text[start]) {
				start--
			}
			for end < len(block.Text) && !utf8.RuneStart(block.Text[end]) {
				end++
			}
			results = append(results, SearchResult{Chapter: chapter.Index, Title: chapter.Title, CFI: block.CFI, Snippet: block.Text[start:end]})
			if len(results) >= maxResults {
				return results, nil
			}
			break
		}
	}
	return results, nil
}

func openArchive(filePath string) (*zip.ReadCloser, error) {
	absolutePath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, err
	}
	stat, err := os.Stat(absolutePath)
	if err != nil {
		return nil, err
	}
	if stat.Size() < 0 || stat.Size() > maxEPUBSize {
		return nil, errors.New("EPUB exceeds the supported size limit")
	}
	archive, err := zip.OpenReader(absolutePath)
	if err != nil {
		return nil, fmt.Errorf("open EPUB archive: %w", err)
	}
	var totalSize uint64
	for _, entry := range archive.File {
		totalSize += entry.UncompressedSize64
		if totalSize > maxTotalSize {
			_ = archive.Close()
			return nil, errors.New("EPUB expands beyond the supported size limit")
		}
	}
	return archive, nil
}

func readEntry(archive *zip.ReadCloser, name string) ([]byte, error) {
	clean := path.Clean(name)
	if name == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(name, "\\") {
		return nil, errors.New("invalid EPUB archive path")
	}
	for _, entry := range archive.File {
		if path.Clean(entry.Name) != clean {
			continue
		}
		if entry.UncompressedSize64 > maxEntrySize {
			return nil, errors.New("EPUB entry exceeds the supported size limit")
		}
		file, err := entry.Open()
		if err != nil {
			return nil, err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxEntrySize+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxEntrySize {
			return nil, errors.New("EPUB entry exceeds the supported size limit")
		}
		return data, nil
	}
	return nil, fmt.Errorf("EPUB entry %q not found", clean)
}

func readPackage(archive *zip.ReadCloser) (parsedPackage, string, error) {
	containerData, err := readEntry(archive, "META-INF/container.xml")
	if err != nil {
		return parsedPackage{}, "", err
	}
	var container struct {
		Rootfiles []struct {
			FullPath string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(containerData, &container); err != nil || len(container.Rootfiles) == 0 {
		return parsedPackage{}, "", errors.New("invalid EPUB container document")
	}
	opfPath := path.Clean(container.Rootfiles[0].FullPath)
	if opfPath == "." || opfPath == ".." || strings.HasPrefix(opfPath, "../") || strings.HasPrefix(opfPath, "/") || strings.Contains(opfPath, "\\") {
		return parsedPackage{}, "", errors.New("invalid EPUB package path")
	}
	data, err := readEntry(archive, opfPath)
	if err != nil {
		return parsedPackage{}, "", err
	}
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	pkg := parsedPackage{items: map[string]manifestItem{}}
	spineIDs := []string{}
	var current manifestItem
	section := ""
	for {
		token, tokenErr := decoder.Token()
		if tokenErr == io.EOF {
			break
		}
		if tokenErr != nil {
			return parsedPackage{}, "", tokenErr
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "metadata", "manifest", "spine":
				section = value.Name.Local
			case "item":
				current = manifestItem{id: attr(value, "id"), href: attr(value, "href"), mediaType: attr(value, "media-type"), properties: attr(value, "properties")}
				if strings.Contains(" "+current.properties+" ", " nav ") {
					pkg.navItem = current
				}
				if strings.Contains(" "+current.properties+" ", " cover-image ") {
					pkg.coverID = current.id
				}
			case "itemref":
				if section == "spine" {
					spineIDs = append(spineIDs, attr(value, "idref"))
				}
			case "meta":
				name, property, content := attr(value, "name"), attr(value, "property"), attr(value, "content")
				if name == "cover" {
					pkg.coverID = content
				}
				if property == "cover-image" {
					pkg.coverID = attr(value, "refines")
					pkg.coverID = strings.TrimPrefix(pkg.coverID, "#")
				}
			case "title", "creator":
				if section == "metadata" {
					current = manifestItem{id: value.Name.Local}
				}
			}
		case xml.CharData:
			valueText := strings.TrimSpace(string(value))
			if current.id == "title" && valueText != "" {
				pkg.metadata.Title = valueText
				current = manifestItem{}
			} else if current.id == "creator" && valueText != "" {
				if pkg.metadata.Author != "" {
					pkg.metadata.Author += ", "
				}
				pkg.metadata.Author += valueText
				current = manifestItem{}
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "item":
				if current.id != "" && current.href != "" {
					pkg.items[current.id] = current
				}
				current = manifestItem{}
			case "metadata", "manifest", "spine":
				section = ""
			}
		}
	}
	for _, id := range spineIDs {
		item, ok := pkg.items[id]
		if ok && strings.HasPrefix(item.mediaType, "application/xhtml+xml") {
			pkg.spine = append(pkg.spine, item)
		}
	}
	if tocID := spineTOCID(data); tocID != "" {
		pkg.ncxItem = pkg.items[tocID]
	}
	if len(pkg.spine) == 0 {
		return parsedPackage{}, "", errors.New("EPUB spine is empty")
	}
	return pkg, opfPath, nil
}

func attr(element xml.StartElement, name string) string {
	for _, attribute := range element.Attr {
		if attribute.Name.Local == name {
			return attribute.Value
		}
	}
	return ""
}

func spineTOCID(data []byte) string {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return ""
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == "spine" {
			return attr(start, "toc")
		}
	}
}

func archivePath(opfPath, href string) string {
	href = strings.TrimSpace(href)
	if at := strings.IndexAny(href, "?#"); at >= 0 {
		href = href[:at]
	}
	decoded, err := url.PathUnescape(href)
	if err == nil {
		href = decoded
	}
	base := path.Dir(opfPath)
	joined := path.Clean(path.Join(base, href))
	if joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") || strings.Contains(href, "\\") {
		return ""
	}
	return joined
}

func normalizedHref(href string) string {
	if at := strings.IndexAny(href, "?#"); at >= 0 {
		href = href[:at]
	}
	if decoded, err := url.PathUnescape(href); err == nil {
		href = decoded
	}
	return path.Clean(href)
}

func parseBlocks(data []byte) ([]Block, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	blocks := []Block{}
	var activeTag string
	var activeID string
	var content strings.Builder
	skipDepth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			tag := strings.ToLower(value.Name.Local)
			if tag == "script" || tag == "style" {
				skipDepth++
				continue
			}
			if skipDepth > 0 {
				continue
			}
			if activeTag == "" && isTextBlock(tag) {
				activeTag = tag
				activeID = attr(value, "id")
				content.Reset()
			}
			if activeTag != "" && (tag == "br" || tag == "hr") {
				content.WriteByte(' ')
			}
		case xml.CharData:
			if activeTag == "" || skipDepth > 0 {
				continue
			}
			text := strings.TrimSpace(string(value))
			if text == "" {
				continue
			}
			if content.Len() > 0 {
				content.WriteByte(' ')
			}
			content.WriteString(text)
		case xml.EndElement:
			tag := strings.ToLower(value.Name.Local)
			if tag == "script" || tag == "style" {
				if skipDepth > 0 {
					skipDepth--
				}
				continue
			}
			if skipDepth == 0 && activeTag != "" && tag == activeTag {
				text := strings.Join(strings.Fields(content.String()), " ")
				if text != "" {
					index := len(blocks)
					blocks = append(blocks, Block{Index: index, Tag: activeTag, ID: fmt.Sprintf("block-%d", index), Text: text, SourceID: activeID})
				}
				activeTag = ""
				activeID = ""
				content.Reset()
			}
		}
	}
	return blocks, nil
}

func isTextBlock(tag string) bool {
	return tag == "p" || tag == "h1" || tag == "h2" || tag == "h3" || tag == "h4" || tag == "h5" || tag == "h6" || tag == "li" || tag == "blockquote" || tag == "pre" || tag == "dt" || tag == "dd"
}

func contentCFI(idref string, spineIndex, blockIndex, offset int) string {
	idref = strings.NewReplacer("^", "^^", "]", "^]", "[", "^[").Replace(idref)
	return fmt.Sprintf("epubcfi(/6/%d[%s]!/4/2/%d[block-%d]:%d)", (spineIndex+1)*2, idref, (blockIndex+1)*2, blockIndex, max(0, offset))
}

func parseNavDocument(data []byte, navPath string, hrefs map[string]int, anchors map[string]string, spine []manifestItem) []TOCEntry {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	links := []navLink{}
	navDepth := 0
	anchorDepth := 0
	var current navLink
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch value := token.(type) {
		case xml.StartElement:
			if value.Name.Local == "nav" {
				navDepth++
			}
			if navDepth > 0 && value.Name.Local == "a" {
				anchorDepth++
				if anchorDepth == 1 {
					current = navLink{href: attr(value, "href")}
				}
			}
		case xml.CharData:
			if anchorDepth > 0 {
				text := strings.TrimSpace(string(value))
				if text != "" {
					if current.label != "" {
						current.label += " "
					}
					current.label += text
				}
			}
		case xml.EndElement:
			if value.Name.Local == "a" && anchorDepth > 0 {
				anchorDepth--
				if anchorDepth == 0 {
					links = append(links, current)
				}
			}
			if value.Name.Local == "nav" && navDepth > 0 {
				navDepth--
			}
		}
	}
	for index := range links {
		links[index].href = archiveLinkPath(navPath, links[index].href)
	}
	return makeTOC(links, hrefs, anchors, spine)
}

func parseNCX(data []byte, ncxPath string, hrefs map[string]int, anchors map[string]string, spine []manifestItem) []TOCEntry {
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	stack := []int{}
	links := []navLink{}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "navPoint":
				links = append(links, navLink{})
				stack = append(stack, len(links)-1)
			case "content":
				if len(stack) > 0 {
					links[stack[len(stack)-1]].href = attr(value, "src")
				}
			}
		case xml.CharData:
			if len(stack) > 0 {
				text := strings.TrimSpace(string(value))
				if text != "" {
					index := stack[len(stack)-1]
					links[index].label += text
				}
			}
		case xml.EndElement:
			if value.Name.Local == "navPoint" && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	for index := range links {
		links[index].href = archiveLinkPath(ncxPath, links[index].href)
	}
	return makeTOC(links, hrefs, anchors, spine)
}

func makeTOC(links []navLink, hrefs map[string]int, anchors map[string]string, spine []manifestItem) []TOCEntry {
	entries := []TOCEntry{}
	seen := map[string]bool{}
	for _, item := range links {
		filePath, fragment, _ := strings.Cut(item.href, "#")
		filePath = normalizedHref(filePath)
		chapter, ok := hrefs[filePath]
		if !ok || strings.TrimSpace(item.label) == "" || len(spine) <= chapter {
			continue
		}
		key := fmt.Sprintf("%d:%s", chapter, item.label)
		if seen[key] {
			continue
		}
		seen[key] = true
		cfi := contentCFI(spine[chapter].id, chapter, 0, 0)
		if anchorCFI := anchors[filePath+"#"+fragment]; fragment != "" && anchorCFI != "" {
			cfi = anchorCFI
		}
		entries = append(entries, TOCEntry{Title: strings.TrimSpace(item.label), Chapter: chapter, CFI: cfi})
	}
	return entries
}

func archiveLinkPath(base, href string) string {
	fragment := ""
	if index := strings.Index(href, "#"); index >= 0 {
		fragment = href[index+1:]
		href = href[:index]
	}
	filePath := archivePath(base, href)
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}
	if filePath != "" && fragment != "" {
		return filePath + "#" + fragment
	}
	return filePath
}
