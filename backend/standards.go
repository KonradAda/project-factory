package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// "Standard projektu" – wspólne zasady struktury i przenośności projektów budowanych przez Fabrykę.
// Trzymany w data/prompts/standards.md (edytowalny w Ustawieniach) i dołączany do promptu systemowego każdej roli.

const standardsKey = "standards"

func (a *App) standardsPath() string { return filepath.Join(a.promptsDir, standardsKey+".md") }

const (
	orchPauseLine     = "- {\"type\":\"pause\"} / {\"type\":\"resume\"} – wstrzymanie / wznowienie realizacji (np. gdy użytkownik mówi \"jedziemy dalej\")\n"
	orchActionsFooter = "Blok akcji nie jest pokazywany użytkownikowi – w tekście krótko napisz, co zrobiłeś.\n"
)

// promptMigrations – zamiany w zapisanych promptach ról (data/prompts/<rola>.md) przy przejściu na "Standard projektu".
// Działają tylko na fragmentach, których użytkownik nie zmienił – edytowane fragmenty zostają bez zmian.
var promptMigrations = [][2]string{
	{legacyCommonRules, commonRules},
	// zadania w tle (tylko prompt orkiestratora)
	{orchPauseLine + orchActionsFooter, orchPauseLine + backgroundActionLine + "\n" + orchActionsFooter + backgroundSection},
	// v3 → v4: orkiestrator najpierw omawia, zmiany na tablicy z czatu wymagają akceptacji użytkownika
	{"- Odpowiadasz na pytania użytkownika o postęp, przyjmujesz zmiany wymagań i przekładasz je na zadania (akcje add_task/update_task/cancel_task).\n",
		orchDiscussFirst},
	// v2 → v3: zasada oszczędnych wyników komend
	{"- Komunikujesz się po polsku. Kod, nazwy i komentarze w kodzie – zgodnie z konwencją projektu (domyślnie angielski).\n",
		"- Komunikujesz się po polsku. Kod, nazwy i komentarze w kodzie – zgodnie z konwencją projektu (domyślnie angielski).\n" + quietOutputRule + "\n"},
	{"- Gdy zmienia się sposób uruchamiania/testowania – zaktualizuj CLAUDE.md (i README).",
		"- Gdy zmienia się sposób instalacji/uruchamiania/testowania albo konfiguracja – zaktualizuj docs/SETUP.md, wzór konfiguracji (*.example),\n  skrypty w scripts/ i komendy w CLAUDE.md. Trzymaj się \"Standardu projektu\"."},
	{"Wynik zapisujesz jako dokumenty w docs/ (np. docs/analysis/<temat>.md) i aktualizujesz docs/SPEC.md oraz CLAUDE.md, jeśli trzeba.",
		"Wynik zapisujesz jako dokumenty w docs/ (np. docs/analysis/<temat>.md) i aktualizujesz docs/SPEC.md, docs/ARCHITECTURE.md, docs/DECISIONS.md\noraz indeks w CLAUDE.md (link do nowego dokumentu), jeśli trzeba."},
	{"  7. konwencje projektu (CLAUDE.md), martwy kod, zbędne pliki.\n",
		"  7. konwencje projektu (CLAUDE.md), martwy kod, zbędne pliki,\n  8. przenośność (\"Standard projektu\"): ścieżka bezwzględna, sekret lub ustawienie komputera w commitowanym pliku, nowy klucz konfiguracji\n     bez wpisu w *.example i docs/SETUP.md, nowa zależność bez wersji/locka, zmiana uruchamiania bez aktualizacji docs/SETUP.md – to uwagi major.\n"},
	// v5: oszczędne czytanie dokumentów (po zasadzie cichych wyników) i samokontrola developera przed oddaniem
	{quietOutputRule + "\n", quietOutputRule + "\n" + docsReadingRule + "\n"},
	// v6: struktura kodu – punkt 9 listy kontrolnej recenzenta
	{reviewerPortabilityTail, reviewerPortabilityTail + reviewerStructureItem},
	{"- Przed zakończeniem: zbuduj projekt / uruchom linter i istniejące testy, upewnij się, że przechodzą.\n",
		"- Przed zakończeniem: zbuduj projekt / uruchom linter i istniejące testy, upewnij się, że przechodzą.\n" + devSelfReview + "\n"},
}

func migratePrompt(text string) string {
	// pliki zapisane na Windows mogą mieć CRLF – porównujemy po normalizacji
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	out := norm
	for _, m := range promptMigrations {
		if !strings.Contains(out, m[1]) {
			out = strings.Replace(out, m[0], m[1], 1)
		}
	}
	if out == norm {
		return text
	}
	return out
}

const reviewerPortabilityTail = "     bez wpisu w *.example i docs/SETUP.md, nowa zależność bez wersji/locka, zmiana uruchamiania bez aktualizacji docs/SETUP.md – to uwagi major.\n"

// migrateStandards – dokłada do zapisanego standardu sekcje dodane w nowszych wersjach (przed "### Przenośność").
// Sekcja trafia tylko raz: gdy jest już nagłówek "### Struktura kodu", plik zostaje bez zmian.
func migrateStandards(text string) string {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	if strings.Contains(norm, "### Struktura kodu") {
		return text
	}
	const anchor = "\n### Przenośność\n"
	if strings.Contains(norm, anchor) {
		return strings.Replace(norm, anchor, codeStructureSection+anchor, 1)
	}
	return strings.TrimRight(norm, "\n") + "\n" + codeStructureSection
}

// ensureStandards – zapisuje domyślny standard (gdy brak) i migruje zapisane prompty ról.
func (a *App) ensureStandards() {
	if b, err := os.ReadFile(a.standardsPath()); os.IsNotExist(err) {
		_ = os.WriteFile(a.standardsPath(), []byte(defaultStandards), 0o644)
	} else if err == nil {
		if m := migrateStandards(string(b)); m != string(b) {
			_ = os.WriteFile(a.standardsPath(), []byte(m), 0o644)
		}
	}
	for _, r := range roleNames {
		p := a.promptPath(r)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if m := migratePrompt(string(b)); m != string(b) {
			_ = os.WriteFile(p, []byte(m), 0o644)
		}
	}
}

// systemPromptFile – plik promptu systemowego dla roli: prompt roli + "Standard projektu".
// Nazwa zawiera skrót treści, więc równoległe uruchomienia nie nadpisują pliku, który właśnie czyta inny agent.
func (a *App) systemPromptFile(role string) string {
	rolePrompt, err := os.ReadFile(a.promptPath(role))
	if err != nil {
		return a.promptPath(role)
	}
	std, _ := os.ReadFile(a.standardsPath())
	text := strings.TrimRight(string(rolePrompt), "\r\n \t") + "\n"
	if s := strings.TrimSpace(string(std)); s != "" {
		text += "\n" + s + "\n"
	}
	if normalizePermissionMode(a.config().PermissionMode) == permissionAuto {
		text += "\n" + permissionRuleAuto + "\n"
	}
	sum := sha256.Sum256([]byte(text))
	dir := filepath.Join(a.dataDir, "cache", "prompts")
	p := filepath.Join(dir, role+"-"+hex.EncodeToString(sum[:6])+".md")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return a.promptPath(role)
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
		return a.promptPath(role)
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		if _, err2 := os.Stat(p); err2 != nil {
			return a.promptPath(role)
		}
	}
	// stare wersje tej roli nie są już potrzebne
	if old, _ := filepath.Glob(filepath.Join(dir, role+"-*.md")); len(old) > 0 {
		for _, o := range old {
			if o != p {
				_ = os.Remove(o)
			}
		}
	}
	return p
}

// Szablony plików nowego projektu.

func projectMemoryTemplate(name, idea string, prof ProjectProfile) string {
	stack := "(do uzupełnienia)\n"
	if s := prof.stackLines(); s != "" {
		stack = s
	}
	return "# " + name + `

> Krótki indeks projektu – czytany automatycznie przez każdego agenta. Szczegóły są w docs/ (linki niżej).

## Cel
` + idea + `

## Stan
Faza: wywiad z użytkownikiem.

## Stack
` + stack + `
## Komendy
- Setup (nowy komputer): ` + "`./scripts/setup.ps1`" + ` – szczegóły w docs/SETUP.md
- Uruchomienie: (do uzupełnienia)
- Testy: (do uzupełnienia)

## Konwencje
(do uzupełnienia)

## Dokumentacja
- [docs/SETUP.md](docs/SETUP.md) – instalacja i konfiguracja na nowym komputerze
- [docs/SPEC.md](docs/SPEC.md) – specyfikacja
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) – struktura i moduły
- [docs/DECISIONS.md](docs/DECISIONS.md) – kluczowe decyzje
- [docs/PROGRESS.md](docs/PROGRESS.md) – postęp prac
`
}

const setupTemplate = `# Instalacja i uruchomienie

## Wymagania
(do uzupełnienia: narzędzia i wersje, usługi zewnętrzne, konta/klucze)

## Instalacja
` + "```powershell\n./scripts/setup.ps1\n```" + `

## Konfiguracja
(do uzupełnienia: pliki lokalne tworzone ze wzorów *.example i opis każdego klucza)

## Uruchomienie
(do uzupełnienia)

## Testy
(do uzupełnienia)

## Typowe problemy
`

const decisionsTemplate = "# Kluczowe decyzje\n\nFormat: **data – decyzja** – powód; odrzucone opcje.\n\n"

const defaultGitignore = `# zależności i środowiska
node_modules/
.venv/
venv/
__pycache__/

# buildy
dist/
build/
*.egg-info/

# cache narzędzi
.pytest_cache/
.ruff_cache/
.mypy_cache/
.cache/

# lokalne ustawienia i sekrety (commitowane są tylko wzory *.example)
.env
.env.*
!.env.example
*.local.*
!*.local.*.example

# IDE i system
.idea/
.vscode/
.DS_Store
Thumbs.db

# logi
*.log
`

const defaultGitattributes = `* text=auto
*.ps1 text eol=crlf
*.cmd text eol=crlf
*.bat text eol=crlf
*.sh text eol=lf
`

// claudeMDLimit – rozmiar CLAUDE.md, powyżej którego orkiestrator dostaje polecenie odchudzenia (plik czyta każdy agent przy każdym uruchomieniu).
const claudeMDLimit = 6 * 1024

func claudeMDSizeNote(ws string) string {
	fi, err := os.Stat(filepath.Join(ws, "CLAUDE.md"))
	if err != nil || fi.Size() <= claudeMDLimit {
		return ""
	}
	return fmt.Sprintf("\n\n[UWAGA FABRYKI] CLAUDE.md ma %d KB (limit ok. %d KB), a czyta go każdy agent przy każdym uruchomieniu. "+
		"Odchudź go: zostaw cel, stan (max 5 linii), komendy, konwencje, kluczowe zasady i linki; resztę przenieś BEZ USUWANIA treści "+
		"do właściwych plików w docs/ (DECISIONS, ARCHITECTURE, SETUP, ORCHESTRATOR_NOTES lub nowy plik tematyczny z linkiem w CLAUDE.md).",
		fi.Size()/1024, claudeMDLimit/1024)
}

// archiveOrchestratorNotes – przed zapisaniem nowych notatek dopisuje dotychczasowe do docs/HISTORY.md (archiwum, nikt go nie czyta automatycznie).
func archiveOrchestratorNotes(ws string) {
	b, err := os.ReadFile(filepath.Join(ws, "docs", "ORCHESTRATOR_NOTES.md"))
	if err != nil || strings.TrimSpace(string(b)) == "" {
		return
	}
	p := filepath.Join(ws, "docs", "HISTORY.md")
	isNew := false
	if _, err := os.Stat(p); err != nil {
		isNew = true
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if isNew {
		_, _ = f.WriteString("# Historia – archiwum notatek orkiestratora\n\nWcześniejsze notatki z sesji orkiestratora (najstarsze u góry). Nie jest czytany automatycznie – zaglądaj tu, gdy potrzebny jest kontekst dawnych ustaleń.\n")
	}
	_, _ = fmt.Fprintf(f, "\n---\n\n## Notatki zarchiwizowane %s\n\n%s\n", time.Now().Format("2006-01-02 15:04"), strings.TrimSpace(string(b)))
}
