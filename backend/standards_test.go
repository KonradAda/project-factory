package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// legacyPrompt odtwarza domyślny prompt roli sprzed "Standardu projektu".
func legacyPrompt(role string) string {
	p := defaultPrompts[role]
	for i := len(promptMigrations) - 1; i >= 0; i-- {
		p = strings.Replace(p, promptMigrations[i][1], promptMigrations[i][0], 1)
	}
	return p
}

func TestMigratePromptUpgradesLegacyDefaults(t *testing.T) {
	for _, r := range roleNames {
		old := legacyPrompt(r)
		if old == defaultPrompts[r] {
			t.Fatalf("%s: stary prompt nie różni się od nowego – migracja nic nie testuje", r)
		}
		if got := migratePrompt(old); got != defaultPrompts[r] {
			t.Errorf("%s: po migracji prompt różni się od domyślnego", r)
		}
		// CRLF (plik edytowany na Windows)
		if got := migratePrompt(strings.ReplaceAll(old, "\n", "\r\n")); got != defaultPrompts[r] {
			t.Errorf("%s: migracja nie działa dla CRLF", r)
		}
		// idempotencja
		if got := migratePrompt(defaultPrompts[r]); got != defaultPrompts[r] {
			t.Errorf("%s: migracja zmienia już zmigrowany prompt", r)
		}
	}
}

func TestMigratePromptKeepsUserEdits(t *testing.T) {
	custom := "# Moja rola\nWłasne zasady.\n"
	if got := migratePrompt(custom); got != custom {
		t.Errorf("zmieniono prompt użytkownika: %q", got)
	}
}

func TestSystemPromptFileAppendsStandards(t *testing.T) {
	root := t.TempDir()
	a := NewApp(root)
	if err := os.MkdirAll(a.promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(a.promptPath("developer"), []byte("ROLA\n"), 0o644)
	_ = os.WriteFile(a.standardsPath(), []byte("STANDARD\n"), 0o644)
	p1 := a.systemPromptFile("developer")
	b, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "ROLA\n\nSTANDARD\n" {
		t.Fatalf("treść: %q", b)
	}
	// zmiana standardu = nowy plik, stary usunięty
	_ = os.WriteFile(a.standardsPath(), []byte("STANDARD 2\n"), 0o644)
	p2 := a.systemPromptFile("developer")
	if p1 == p2 {
		t.Fatal("ta sama ścieżka po zmianie treści")
	}
	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Error("stara wersja nie została usunięta")
	}
	if filepath.Dir(p2) != filepath.Join(root, "data", "cache", "prompts") {
		t.Errorf("nieoczekiwany katalog: %s", p2)
	}
}

func TestArchiveOrchestratorNotesAppends(t *testing.T) {
	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, "docs"), 0o755)
	archiveOrchestratorNotes(ws) // brak notatek – nic się nie dzieje
	if _, err := os.Stat(filepath.Join(ws, "docs", "HISTORY.md")); err == nil {
		t.Fatal("HISTORY.md utworzony bez notatek")
	}
	notes := filepath.Join(ws, "docs", "ORCHESTRATOR_NOTES.md")
	_ = os.WriteFile(notes, []byte("pierwsze"), 0o644)
	archiveOrchestratorNotes(ws)
	_ = os.WriteFile(notes, []byte("drugie"), 0o644)
	archiveOrchestratorNotes(ws)
	b, _ := os.ReadFile(filepath.Join(ws, "docs", "HISTORY.md"))
	s := string(b)
	if strings.Count(s, "# Historia") != 1 || !strings.Contains(s, "pierwsze") || !strings.Contains(s, "drugie") ||
		strings.Index(s, "pierwsze") > strings.Index(s, "drugie") {
		t.Fatalf("zła treść archiwum:\n%s", s)
	}
}

func TestClaudeMDSizeNote(t *testing.T) {
	ws := t.TempDir()
	_ = os.WriteFile(filepath.Join(ws, "CLAUDE.md"), []byte("krótki"), 0o644)
	if claudeMDSizeNote(ws) != "" {
		t.Error("ostrzeżenie dla małego pliku")
	}
	_ = os.WriteFile(filepath.Join(ws, "CLAUDE.md"), []byte(strings.Repeat("x", claudeMDLimit+1)), 0o644)
	if claudeMDSizeNote(ws) == "" {
		t.Error("brak ostrzeżenia dla dużego pliku")
	}
}

func TestFollowupPromptOnlyNewEntries(t *testing.T) {
	task := &Task{ID: 7, Title: "X", Attempts: 1, Comments: []Comment{
		{Author: "developer", Text: "✅ zrobione v1"},
		{Author: "reviewer", Text: "❌ stara uwaga"},
		{Author: "developer", Text: "✅ poprawione v2"},
		{Author: "reviewer", Text: "❌ NOWA UWAGA"},
	}}
	dev := followupPrompt(task, "developer", 2)
	if !strings.Contains(dev, "NOWA UWAGA") || strings.Contains(dev, "stara uwaga") || strings.Contains(dev, "poprawione v2") {
		t.Errorf("developer – zła historia:\n%s", dev)
	}
	rev := followupPrompt(task, "reviewer", 1)
	if strings.Contains(rev, "zrobione") || strings.Contains(rev, "poprawione v2") || strings.Contains(rev, "stara uwaga") {
		t.Errorf("reviewer widzi samoocenę developera albo własny werdykt:\n%s", rev)
	}
	if !strings.Contains(rev, verdictInstruction) {
		t.Error("brak instrukcji werdyktu")
	}
}

func TestCanResumeStage(t *testing.T) {
	task := &Task{Comments: make([]Comment, 3)}
	ok := StageSession{ID: "s", Context: 50_000, Comments: 2}
	if !canResumeStage("developer", task, ok) || canResumeStage("tester", task, ok) {
		t.Error("rola")
	}
	if canResumeStage("developer", task, StageSession{ID: "s", Context: resumeContextLimit + 1}) {
		t.Error("za duży kontekst")
	}
	task.Conflicts = []string{"a.go"}
	if canResumeStage("developer", task, ok) {
		t.Error("konflikt scalania – powinien być świeży start")
	}
}
