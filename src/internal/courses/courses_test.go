package courses

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNaturalSortOrdersNumberedLessons(t *testing.T) {
	values := []string{"Aula 10.mp4", "Aula 2.mp4", "Aula 1.mp4", "Aula 02.mp4"}
	for i := 0; i < len(values); i++ {
		for j := i + 1; j < len(values); j++ {
			if NaturalLess(values[j], values[i]) {
				values[i], values[j] = values[j], values[i]
			}
		}
	}
	want := []string{"Aula 1.mp4", "Aula 2.mp4", "Aula 02.mp4", "Aula 10.mp4"}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("natural sort = %#v, want %#v", values, want)
	}
}

func TestDetectCourseModulesMaterialsSubtitlesAndOverrides(t *testing.T) {
	root := t.TempDir()
	courseDir := filepath.Join(root, "Cursos", "Química")
	if err := os.MkdirAll(courseDir, 0755); err != nil {
		t.Fatal(err)
	}
	metadata := `{"title":"Química orgânica","description":"Aulas preparatórias","order":2,"modules":[{"path":"Módulo 10","title":"Reações","order":1},{"path":"Módulo 2","title":"Fundamentos","order":2}],"lessons":[{"path":"Módulo 2/Aula 2.mp4","title":"Ligações químicas","order":1}]}`
	if err := os.WriteFile(filepath.Join(courseDir, "curso.json"), []byte(metadata), 0600); err != nil {
		t.Fatal(err)
	}
	items := []Item{
		{ID: 1, Path: "Cursos/Química/Módulo 2/Aula 10.mp4", Name: "Aula 10.mp4", Extension: ".mp4", Type: "video", Duration: 90},
		{ID: 2, Path: "Cursos/Química/Módulo 2/Aula 2.mp4", Name: "Aula 2.mp4", Extension: ".mp4", Type: "video", Duration: 60},
		{ID: 3, Path: "Cursos/Química/Módulo 2/Aula 2.pt-BR.srt", Name: "Aula 2.pt-BR.srt", Extension: ".srt", Type: "other"},
		{ID: 4, Path: "Cursos/Química/Módulo 2/Resumo.pdf", Name: "Resumo.pdf", Extension: ".pdf", Type: "pdf"},
		{ID: 5, Path: "Cursos/Química/Módulo 10/Aula 1.mp4", Name: "Aula 1.mp4", Extension: ".mp4", Type: "video", Duration: 120},
	}
	result, err := Detect(root, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 {
		t.Fatalf("detected %d courses, want 1", len(result))
	}
	course := result[0]
	if course.Title != "Química orgânica" || course.Description != "Aulas preparatórias" || course.LessonCount != 3 || course.Duration != 270 {
		t.Fatalf("course metadata = %#v", course)
	}
	if len(course.Modules) != 2 || course.Modules[0].Title != "Reações" || course.Modules[1].Title != "Fundamentos" {
		t.Fatalf("module ordering/labels = %#v", course.Modules)
	}
	if len(course.Modules[1].Lessons) != 2 || course.Modules[1].Lessons[0].Title != "Ligações químicas" {
		t.Fatalf("lesson ordering/override = %#v", course.Modules[1].Lessons)
	}
	if len(course.Modules[1].Lessons[0].Subtitles) != 1 || course.Modules[1].Lessons[0].Subtitles[0].ID != 3 {
		t.Fatalf("lesson subtitle association = %#v", course.Modules[1].Lessons[0].Subtitles)
	}
	if len(course.Modules[1].Materials) != 1 || course.Modules[1].Materials[0].ID != 4 {
		t.Fatalf("module materials = %#v", course.Modules[1].Materials)
	}
}

func TestDetectRejectsInvalidCourseMetadata(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Curso")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "curso.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Detect(root, []Item{{ID: 1, Path: "Curso/Aula.mp4", Name: "Aula.mp4", Type: "video"}})
	if err == nil {
		t.Fatal("expected invalid curso.json to return an error")
	}
}
