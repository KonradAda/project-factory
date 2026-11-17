package main

import (
	"strings"
	"testing"
)

func TestProjectProfile(t *testing.T) {
	if n := (ProjectProfile{Kind: "zly"}).normalized(); !n.empty() || n.kickoffNote() != "" {
		t.Fatal("nieznany rodzaj i puste pola = brak dopisku")
	}
	web := ProjectProfile{Kind: "web", Backend: " Python + FastAPI "}.normalized()
	note := web.kickoffNote()
	for _, want := range []string{"interfejsem WWW", "Backend: Python + FastAPI", "zaproponuj (domyślnie React + TypeScript + Vite)", "frontend/"} {
		if !strings.Contains(note, want) {
			t.Fatalf("brak %q w:\n%s", want, note)
		}
	}
	cli := ProjectProfile{Kind: "cli"}.normalized().kickoffNote()
	if strings.Contains(cli, "frontend/") {
		t.Fatalf("CLI nie powinno dostać wskazówek o frontendzie:\n%s", cli)
	}
	if mem := projectMemoryTemplate("X", "pomysł", web); !strings.Contains(mem, "## Stack\n- Rodzaj:") {
		t.Fatalf("stack powinien trafić do CLAUDE.md:\n%s", mem)
	}
	if mem := projectMemoryTemplate("X", "pomysł", ProjectProfile{}); !strings.Contains(mem, "## Stack\n(do uzupełnienia)") {
		t.Fatal("bez profilu stack zostaje do uzupełnienia")
	}
}

func TestMigrateStandardsAddsCodeStructureOnce(t *testing.T) {
	if !strings.Contains(defaultStandards, "### Struktura kodu") {
		t.Fatal("domyślny standard powinien mieć sekcję Struktura kodu")
	}
	if migrateStandards(defaultStandards) != defaultStandards {
		t.Fatal("aktualny standard nie powinien się zmieniać")
	}
	old := strings.Replace(defaultStandards, codeStructureSection, "", 1)
	old = strings.ReplaceAll(old, "\n", "\r\n") // zapis z Windows
	m := migrateStandards(old)
	if strings.Count(m, "### Struktura kodu") != 1 || strings.Index(m, "### Struktura kodu") > strings.Index(m, "### Przenośność") {
		t.Fatalf("sekcja powinna trafić raz, przed Przenośnością:\n%s", m)
	}
	if migrateStandards(m) != m {
		t.Fatal("migracja powinna być idempotentna")
	}
	if got := migrateStandards("## Własny standard\n"); !strings.Contains(got, "### Struktura kodu") {
		t.Fatal("bez sekcji Przenośność – dopisz na końcu")
	}
}

func TestReviewerPromptMigrationAddsStructureItem(t *testing.T) {
	cur := defaultPrompts["reviewer"]
	if !strings.Contains(cur, reviewerStructureItem) {
		t.Fatal("domyślny prompt recenzenta powinien mieć punkt 9")
	}
	old := strings.Replace(cur, reviewerStructureItem, "", 1)
	if m := migratePrompt(old); strings.Count(m, "9. struktura kodu") != 1 {
		t.Fatalf("migracja powinna dodać punkt 9 dokładnie raz")
	}
	if migratePrompt(cur) != cur {
		t.Fatal("aktualny prompt nie powinien się zmieniać")
	}
}
