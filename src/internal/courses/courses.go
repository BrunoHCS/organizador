// Package courses detects local video courses and applies optional course.json overrides.
package courses

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type Item struct {
	ID             int64   `json:"id"`
	Path           string  `json:"path"`
	Name           string  `json:"name"`
	Extension      string  `json:"extension"`
	Type           string  `json:"type"`
	Size           int64   `json:"size"`
	Duration       float64 `json:"duration,omitempty"`
	VideoCodec     string  `json:"videoCodec,omitempty"`
	AudioCodec     string  `json:"audioCodec,omitempty"`
	Chapters       string  `json:"chapters,omitempty"`
	SubtitleTracks string  `json:"subtitleTracks,omitempty"`
}

type Subtitle struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Lesson struct {
	Item      Item       `json:"item"`
	Title     string     `json:"title"`
	Subtitles []Subtitle `json:"subtitles"`
}

type Module struct {
	Path      string   `json:"path"`
	Title     string   `json:"title"`
	Lessons   []Lesson `json:"lessons"`
	Materials []Item   `json:"materials"`
}

type Course struct {
	ID          string   `json:"id"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	CoverID     int64    `json:"coverId,omitempty"`
	Order       int      `json:"-"`
	LessonCount int      `json:"lessonCount"`
	Duration    float64  `json:"duration"`
	Modules     []Module `json:"modules,omitempty"`
	Materials   []Item   `json:"materials,omitempty"`
}

type metadata struct {
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Cover       string             `json:"cover"`
	Order       int                `json:"order"`
	Modules     []metadataOverride `json:"modules"`
	Lessons     []metadataOverride `json:"lessons"`
}

type metadataOverride struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Order int    `json:"order"`
}

// NaturalLess compares filenames with numeric chunks in human order (aula 2 before aula 10).
func NaturalLess(a, b string) bool {
	left, right := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(left) && j < len(right) {
		if unicode.IsDigit(left[i]) && unicode.IsDigit(right[j]) {
			li, rj := i, j
			for li < len(left) && unicode.IsDigit(left[li]) {
				li++
			}
			for rj < len(right) && unicode.IsDigit(right[rj]) {
				rj++
			}
			ls, rs := strings.TrimLeft(string(left[i:li]), "0"), strings.TrimLeft(string(right[j:rj]), "0")
			if len(ls) != len(rs) {
				return len(ls) < len(rs)
			}
			if ls != rs {
				return ls < rs
			}
			if li-i != rj-j {
				return li-i < rj-j
			}
			i, j = li, rj
			continue
		}
		if left[i] != right[j] {
			return left[i] < right[j]
		}
		i++
		j++
	}
	return len(left)-i < len(right)-j
}

// Detect groups catalog items into courses. The first folder is the default course
// boundary; common collection folders such as "Cursos" add one level of grouping.
func Detect(root string, items []Item) ([]Course, error) {
	byCourse := map[string][]Item{}
	byCourseItems := map[string][]Item{}
	subtitlesByKey := map[string][]Subtitle{}
	for _, item := range items {
		coursePath, valid := coursePathFor(item.Path)
		if !valid {
			continue
		}
		byCourseItems[coursePath] = append(byCourseItems[coursePath], item)
		if item.Type == "video" {
			byCourse[coursePath] = append(byCourse[coursePath], item)
		}
		if isSubtitle(item.Extension) {
			key := subtitleKey(item.Path)
			subtitlesByKey[key] = append(subtitlesByKey[key], Subtitle{ID: item.ID, Name: item.Name})
		}
	}

	courses := make([]Course, 0, len(byCourse))
	for coursePath, videos := range byCourse {
		meta := metadata{}
		if coursePath != "" {
			metadataPath := filepath.Join(root, filepath.FromSlash(coursePath), "curso.json")
			if data, err := os.ReadFile(metadataPath); err == nil {
				if err := json.Unmarshal(data, &meta); err != nil {
					return nil, errors.New("curso.json inválido em " + coursePath)
				}
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
		courseID := base64.RawURLEncoding.EncodeToString([]byte(coursePath))
		if courseID == "" {
			courseID = "root"
		}
		course := Course{Path: coursePath, ID: courseID, Order: meta.Order, Modules: []Module{}}
		course.Title = meta.Title
		if course.Title == "" {
			course.Title = filepath.Base(coursePath)
			if coursePath == "" {
				course.Title = "Vídeos sem curso"
			}
		}
		course.Description = meta.Description
		moduleMap := map[string]*Module{}
		lessonOverrides := overrideMap(meta.Lessons)
		moduleOverrides := overrideMap(meta.Modules)
		courseItems := byCourseItems[coursePath]
		for _, video := range videos {
			rel := video.Path
			if coursePath != "" {
				rel = strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(video.Path), coursePath), "/")
			}
			dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
			if dir == "." {
				dir = ""
			}
			modulePath := dir
			module := moduleMap[modulePath]
			if module == nil {
				module = &Module{Path: modulePath, Title: filepath.Base(modulePath), Lessons: []Lesson{}, Materials: []Item{}}
				if modulePath == "" {
					module.Title = "Aulas"
				}
				moduleMap[modulePath] = module
			}
			title := video.Name
			if override, ok := lessonOverrides[filepath.ToSlash(rel)]; ok && override.Title != "" {
				title = override.Title
			}
			lesson := Lesson{Item: video, Title: title, Subtitles: append([]Subtitle(nil), subtitlesByKey[subtitleKey(video.Path)]...)}
			sort.Slice(lesson.Subtitles, func(i, j int) bool { return NaturalLess(lesson.Subtitles[i].Name, lesson.Subtitles[j].Name) })
			module.Lessons = append(module.Lessons, lesson)
			course.LessonCount++
			course.Duration += video.Duration
		}
		for _, item := range courseItems {
			if item.Type == "video" || isSubtitle(item.Extension) || strings.EqualFold(item.Name, "curso.json") {
				continue
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(item.Path), coursePath), "/")
			if coursePath == "" {
				rel = filepath.ToSlash(item.Path)
			}
			modulePath := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
			if modulePath == "." {
				modulePath = ""
			}
			module := moduleMap[modulePath]
			if module != nil {
				module.Materials = append(module.Materials, item)
			}
			course.Materials = append(course.Materials, item)
		}
		for i := range meta.Modules {
			modulePath := filepath.ToSlash(filepath.Clean(meta.Modules[i].Path))
			if modulePath == "." {
				modulePath = ""
			}
			if module := moduleMap[modulePath]; module != nil {
				if meta.Modules[i].Title != "" {
					module.Title = meta.Modules[i].Title
				}
			}
		}
		for _, module := range moduleMap {
			sort.SliceStable(module.Lessons, func(i, j int) bool {
				left := lessonOverrides[relativeItemPath(coursePath, module.Lessons[i].Item.Path)].Order
				right := lessonOverrides[relativeItemPath(coursePath, module.Lessons[j].Item.Path)].Order
				if left != 0 && right != 0 && left != right {
					return left < right
				}
				if left != 0 && right == 0 {
					return true
				}
				if right != 0 && left == 0 {
					return false
				}
				return NaturalLess(module.Lessons[i].Item.Name, module.Lessons[j].Item.Name)
			})
			sort.Slice(module.Materials, func(i, j int) bool { return NaturalLess(module.Materials[i].Name, module.Materials[j].Name) })
			course.Modules = append(course.Modules, *module)
		}
		sort.SliceStable(course.Modules, func(i, j int) bool {
			left := moduleOverrides[course.Modules[i].Path].Order
			right := moduleOverrides[course.Modules[j].Path].Order
			if left != 0 && right != 0 && left != right {
				return left < right
			}
			if left != 0 && right == 0 {
				return true
			}
			if right != 0 && left == 0 {
				return false
			}
			return NaturalLess(course.Modules[i].Path, course.Modules[j].Path)
		})
		for _, item := range courseItems {
			if item.Type != "photo" {
				continue
			}
			if meta.Cover != "" {
				clean := filepath.ToSlash(filepath.Clean(meta.Cover))
				if clean != ".." && !strings.HasPrefix(clean, "../") && filepath.ToSlash(filepath.Join(coursePath, clean)) == filepath.ToSlash(item.Path) {
					course.CoverID = item.ID
				}
			} else if coursePath != "" && strings.HasPrefix(filepath.ToSlash(item.Path), coursePath+"/") {
				base := strings.ToLower(item.Name)
				if base == "capa.jpg" || base == "capa.png" || base == "cover.jpg" || base == "cover.png" || base == "thumbnail.jpg" {
					course.CoverID = item.ID
				}
			}
		}
		sort.Slice(course.Materials, func(i, j int) bool { return NaturalLess(course.Materials[i].Name, course.Materials[j].Name) })
		if course.CoverID != 0 {
			filtered := course.Materials[:0]
			for _, item := range course.Materials {
				if item.ID != course.CoverID {
					filtered = append(filtered, item)
				}
			}
			course.Materials = filtered
			for i := range course.Modules {
				materials := course.Modules[i].Materials[:0]
				for _, item := range course.Modules[i].Materials {
					if item.ID != course.CoverID {
						materials = append(materials, item)
					}
				}
				course.Modules[i].Materials = materials
			}
		}
		courses = append(courses, course)
	}
	sort.SliceStable(courses, func(i, j int) bool {
		if courses[i].Order != 0 && courses[j].Order != 0 && courses[i].Order != courses[j].Order {
			return courses[i].Order < courses[j].Order
		}
		if courses[i].Order != 0 && courses[j].Order == 0 {
			return true
		}
		if courses[j].Order != 0 && courses[i].Order == 0 {
			return false
		}
		return NaturalLess(courses[i].Title, courses[j].Title)
	})
	return courses, nil
}

func coursePathFor(itemPath string) (string, bool) {
	clean := filepath.ToSlash(filepath.Clean(itemPath))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	parts := strings.Split(clean, "/")
	coursePath := ""
	if len(parts) > 1 {
		coursePath = parts[0]
		if isCollection(parts[0]) && len(parts) > 2 {
			coursePath = strings.Join(parts[:2], "/")
		}
	}
	return coursePath, true
}

func subtitleKey(itemPath string) string {
	dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(itemPath)))
	base := strings.TrimSuffix(filepath.Base(itemPath), filepath.Ext(itemPath))
	if isSubtitle(filepath.Ext(itemPath)) {
		parts := strings.Split(base, ".")
		if len(parts) > 1 && languageTag(parts[len(parts)-1]) {
			base = strings.Join(parts[:len(parts)-1], ".")
		}
	}
	return strings.ToLower(strings.TrimSuffix(dir+"/"+base, "/"))
}

func languageTag(value string) bool {
	value = strings.ToLower(value)
	if len(value) < 2 || len(value) > 5 {
		return false
	}
	letters := 0
	for _, r := range value {
		if r >= 'a' && r <= 'z' {
			letters++
			continue
		}
		if r == '-' {
			continue
		}
		return false
	}
	return letters >= 2
}

func overrideMap(entries []metadataOverride) map[string]metadataOverride {
	result := map[string]metadataOverride{}
	for _, entry := range entries {
		clean := filepath.ToSlash(filepath.Clean(entry.Path))
		if clean != ".." && !strings.HasPrefix(clean, "../") {
			result[clean] = entry
		}
	}
	return result
}

func relativeItemPath(coursePath, itemPath string) string {
	if coursePath == "" {
		return filepath.ToSlash(itemPath)
	}
	return strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(itemPath), coursePath), "/")
}

func isCollection(name string) bool {
	switch strings.ToLower(name) {
	case "cursos", "courses", "treinamentos", "trainings", "videoaulas", "classes":
		return true
	default:
		return false
	}
}

func isSubtitle(extension string) bool {
	switch strings.ToLower(extension) {
	case ".srt", ".vtt", ".ass", ".ssa", ".sub", ".smi":
		return true
	default:
		return false
	}
}
