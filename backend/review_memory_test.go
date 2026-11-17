package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// sekcje "## ..." z pliku (bez nagłówka)
func sections(t *testing.T, p string) []string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	parts := strings.Split(string(b), "\n## ")
	var out []string
	for _, s := range parts[1:] {
		out = append(out, strings.TrimRight(s, "\n"))
	}
	return out
}

func TestRotateReviewNotesKeepsEverything(t *testing.T) {
	ws := t.TempDir()
	var want []string
	for i := 0; i < 150; i++ {
		lines := []string{fmt.Sprintf("- [minor] src/f%d.py:1: problem %d %s", i, i, strings.Repeat("x", 300))}
		appendReviewNotes(ws, fmt.Sprintf("#%d Zadanie (Code reviewer)", i), lines)
	}
	cur := sections(t, wsPath(ws, notesRel))
	arch := sections(t, wsPath(ws, notesArchiveRel))
	if fi, _ := os.Stat(wsPath(ws, notesRel)); fi.Size() > notesMaxBytes {
		t.Fatalf("bieżący plik za duży: %d", fi.Size())
	}
	if len(arch) == 0 || len(cur) == 0 {
		t.Fatalf("archiwum %d, bieżące %d", len(arch), len(cur))
	}
	all := append(append([]string{}, arch...), cur...)
	if len(all) != 150 {
		t.Fatalf("zginęły wpisy: %d z 150", len(all))
	}
	for i, s := range all { // kolejność chronologiczna zachowana, każdy wpis kompletny
		if !strings.Contains(s, fmt.Sprintf("#%d Zadanie", i)) || !strings.Contains(s, fmt.Sprintf("problem %d %s", i, strings.Repeat("x", 300))) {
			t.Fatalf("wpis %d uszkodzony: %.80s", i, s)
		}
		want = append(want, s)
	}
	b, _ := os.ReadFile(wsPath(ws, notesRel))
	if !strings.HasPrefix(string(b), "# Uwagi drobne") || strings.Count(string(b), "docs/archive/REVIEW_NOTES.md") != 1 {
		t.Fatalf("nagłówek/odnośnik do archiwum: %.200s", b)
	}
}

func TestLessonsDedupArchiveAndPrompt(t *testing.T) {
	ws := t.TempDir()
	if lessonsSection(ws) != "" {
		t.Fatal("bez pliku nie powinno być sekcji")
	}
	appendLesson(ws, "Walidacja regexem: fullmatch zamiast $.", 3)
	appendLesson(ws, "  walidacja   regexem: FULLMATCH zamiast $ ", 5) // duplikat
	appendLesson(ws, "krótko", 6)                                      // za krótka – pomijana
	b, _ := os.ReadFile(wsPath(ws, lessonsRel))
	if strings.Count(string(b), "- ") != 1 || !strings.Contains(string(b), "(#3)") || !strings.HasPrefix(string(b), "# Lekcje") {
		t.Fatalf("lekcje: %s", b)
	}
	for i := 0; i < lessonsMax+5; i++ {
		appendLesson(ws, fmt.Sprintf("Zasada numer %d dotycząca kodu", i), 10+i)
	}
	var cur, arch []string
	for _, p := range []struct {
		rel string
		dst *[]string
	}{{lessonsRel, &cur}, {lessonsArchiveRel, &arch}} {
		b, _ := os.ReadFile(wsPath(ws, p.rel))
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "- ") {
				*p.dst = append(*p.dst, l)
			}
		}
	}
	if len(cur) != lessonsMax || len(cur)+len(arch) != lessonsMax+6 {
		t.Fatalf("bieżące %d, archiwum %d", len(cur), len(arch))
	}
	sec := lessonsSection(ws)
	if !strings.Contains(sec, "Lekcje z wcześniejszych review") || !strings.Contains(sec, fmt.Sprintf("Zasada numer %d", lessonsMax+4)) {
		t.Fatalf("sekcja: %.300s", sec)
	}
}

func TestPromptMigrationV5(t *testing.T) {
	for _, role := range roleNames {
		def := defaultPrompts[role]
		if strings.Count(def, docsReadingRule) != 1 {
			t.Fatalf("%s: zasada o dokumentach %d razy", role, strings.Count(def, docsReadingRule))
		}
		if migratePrompt(def) != def {
			t.Fatalf("%s: migracja zmienia aktualny domyślny prompt", role)
		}
	}
	if strings.Count(defaultPrompts["developer"], devSelfReview) != 1 {
		t.Fatal("brak samokontroli w domyślnym prompcie developera")
	}
	// zapisany prompt sprzed v5 (np. data/prompts/developer.md) – migracja dodaje obie zasady raz i jest idempotentna
	old := strings.Replace(strings.Replace(defaultPrompts["developer"], devSelfReview+"\n", "", 1), docsReadingRule+"\n", "", 1)
	if strings.Contains(old, devSelfReview) || strings.Contains(old, docsReadingRule) {
		t.Fatal("zły stan wyjściowy testu")
	}
	m := migratePrompt(strings.ReplaceAll(old, "\n", "\r\n"))
	if strings.Count(m, devSelfReview) != 1 || strings.Count(m, docsReadingRule) != 1 || migratePrompt(m) != m {
		t.Fatalf("migracja developera:\n%s", m)
	}
	// prawdziwe pliki z data/prompts (jeśli są) też się migrują
	files, _ := filepath.Glob(filepath.Join("..", "data", "prompts", "*.md"))
	sort.Strings(files)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		role := strings.TrimSuffix(filepath.Base(f), ".md")
		if _, ok := defaultPrompts[role]; !ok {
			continue
		}
		m := migratePrompt(string(b))
		if strings.Count(m, docsReadingRule) != 1 {
			t.Errorf("%s: po migracji zasada o dokumentach występuje %d razy", f, strings.Count(m, docsReadingRule))
		}
		if role == "developer" && strings.Count(m, devSelfReview) != 1 {
			t.Errorf("%s: brak samokontroli po migracji", f)
		}
	}
}
