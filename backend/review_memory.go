package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Pamięć z review – tak, żeby nie rosła bez końca i nie gubiła informacji:
//   - docs/REVIEW_NOTES.md – uwagi drobne (dług techniczny). Gdy plik przekroczy notesMaxBytes, najstarsze wpisy
//     są PRZENOSZONE (nie usuwane) do docs/archive/REVIEW_NOTES.md – bieżący plik zostaje mały, historia jest kompletna.
//   - docs/REVIEW_LESSONS.md – krótkie, ogólne lekcje z odrzuceń (błędy, które mogą się powtórzyć w innych zadaniach).
//     Dołączane do polecenia developera, żeby ten sam typ błędu nie wracał. Nadmiar też trafia do archiwum.

const (
	notesMaxBytes  = 40_000 // po przekroczeniu – archiwizacja najstarszych wpisów
	notesKeepBytes = 25_000 // tyle najnowszych wpisów zostaje w bieżącym pliku
	lessonsMax     = 40     // tyle lekcji w bieżącym pliku; starsze → archiwum
	lessonsPrompt  = 6_000  // limit znaków lekcji w poleceniu developera
)

const (
	notesRel          = "docs/REVIEW_NOTES.md"
	notesArchiveRel   = "docs/archive/REVIEW_NOTES.md"
	lessonsRel        = "docs/REVIEW_LESSONS.md"
	lessonsArchiveRel = "docs/archive/REVIEW_LESSONS.md"
)

const lessonsHeader = "# Lekcje z code review\n" +
	"Ogólne zasady wyciągnięte z odrzuceń w tym projekcie – developer sprawdza swój kod pod ich kątem przed oddaniem zadania.\n" +
	"Prowadzi Fabryka (z werdyktów recenzenta i testera); orkiestrator porządkuje listę przy podsumowaniu.\n\n"

func wsPath(ws, rel string) string { return filepath.Join(ws, filepath.FromSlash(rel)) }

// appendToArchive – dopisuje treść do pliku archiwum (tworzy go z nagłówkiem).
func appendToArchive(ws, rel, header, body string) error {
	p := wsPath(ws, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		body = header + body
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(body)
	return err
}

// rotateReviewNotes – przenosi najstarsze wpisy REVIEW_NOTES.md do archiwum, gdy plik jest za duży.
func rotateReviewNotes(ws string) {
	p := wsPath(ws, notesRel)
	b, err := os.ReadFile(p)
	if err != nil || len(b) <= notesMaxBytes {
		return
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	parts := strings.Split(text, "\n## ")
	head := strings.TrimRight(parts[0], "\n")
	secs := parts[1:]
	// od najnowszych: ile wpisów mieści się w notesKeepBytes (co najmniej jeden)
	keepFrom, size := len(secs), 0
	for i := len(secs) - 1; i >= 0; i-- {
		size += len(secs[i]) + 4
		if size > notesKeepBytes && keepFrom < len(secs) {
			break
		}
		keepFrom = i
	}
	if keepFrom == 0 {
		return
	}
	var old strings.Builder
	for _, s := range secs[:keepFrom] {
		old.WriteString("\n## " + strings.TrimRight(s, "\n") + "\n")
	}
	if err := appendToArchive(ws, notesArchiveRel, "# Archiwum uwag drobnych z review i testów\nStarsze wpisy przeniesione z docs/REVIEW_NOTES.md (czytaj tylko w razie potrzeby – Grep po nazwie pliku).\n", old.String()); err != nil {
		return // bez archiwum nie skracamy – nic nie może zginąć
	}
	const pointer = "Starsze wpisy: docs/archive/REVIEW_NOTES.md."
	if !strings.Contains(head, pointer) {
		head += "\n" + pointer
	}
	var cur strings.Builder
	cur.WriteString(head + "\n")
	for _, s := range secs[keepFrom:] {
		cur.WriteString("\n## " + strings.TrimRight(s, "\n") + "\n")
	}
	_ = os.WriteFile(p, []byte(cur.String()), 0o644)
}

func normLesson(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Trim(s, " -.*")), " "))
}

// appendLesson – dopisuje lekcję (bez duplikatów); nadmiar najstarszych przenosi do archiwum.
func appendLesson(ws, lesson string, taskID int) {
	lesson = oneLine(strings.TrimSpace(lesson))
	if len([]rune(lesson)) < 12 {
		return
	}
	p := wsPath(ws, lessonsRel)
	b, _ := os.ReadFile(p)
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	if text == "" {
		text = lessonsHeader
	}
	var head []string
	var items []string
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if strings.HasPrefix(l, "- ") {
			items = append(items, l)
		} else if len(items) == 0 {
			head = append(head, l)
		}
	}
	n := normLesson(lesson)
	for _, it := range items {
		body := strings.TrimPrefix(it, "- ")
		if i := strings.LastIndex(body, " (#"); i > 0 {
			body = body[:i]
		}
		if normLesson(body) == n {
			return
		}
	}
	items = append(items, fmt.Sprintf("- %s (#%d)", lesson, taskID))
	if len(items) > lessonsMax {
		old := items[:len(items)-lessonsMax]
		if appendToArchive(ws, lessonsArchiveRel, "# Archiwum lekcji z code review\n\n", strings.Join(old, "\n")+"\n") == nil {
			items = items[len(items)-lessonsMax:]
		}
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(strings.TrimRight(strings.Join(head, "\n"), "\n")+"\n\n"+strings.Join(items, "\n")+"\n"), 0o644)
}

// lessonsSection – lekcje z review do polecenia developera (pusty tekst, gdy brak).
func lessonsSection(ws string) string {
	b, err := os.ReadFile(wsPath(ws, lessonsRel))
	if err != nil {
		return ""
	}
	var items []string
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if strings.HasPrefix(l, "- ") {
			items = append(items, l)
		}
	}
	if len(items) == 0 {
		return ""
	}
	body := strings.Join(items, "\n")
	if r := []rune(body); len(r) > lessonsPrompt {
		body = "…\n" + string(r[len(r)-lessonsPrompt:]) // najnowsze są na końcu
	}
	return "\n## Lekcje z wcześniejszych review w tym projekcie\n" +
		"Te błędy już się tu zdarzały – przed werdyktem sprawdź swój kod pod kątem każdej z nich:\n" + body + "\n"
}
