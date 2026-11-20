package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- Usuwanie projektu ----

// DeleteProject zatrzymuje agentów i zadania w tle projektu, po czym usuwa: stan i logi (data/projects/<id>),
// worktree zadań, zapisy sesji Claude CLI z uruchomień tego projektu, a gdy deleteCode – także katalog z kodem.
// Kodu projektu zewnętrznego (edytowanego w miejscu) Fabryka nigdy nie usuwa.
func (a *App) DeleteProject(pid string, deleteCode bool) (string, error) {
	s := a.store(pid)
	if s == nil {
		return "", fmt.Errorf("brak projektu")
	}
	if s.Snapshot().Project.Busy != "" {
		return "", fmt.Errorf("orkiestrator właśnie pracuje – poczekaj, aż skończy, i spróbuj ponownie")
	}
	// zatrzymanie: silnik (wszystkie zadania) i zadania w tle
	a.engine.Stop(pid)
	for _, j := range s.Snapshot().Jobs {
		if j.Status == "running" {
			a.cancelJob(j.ID)
		}
	}
	for i := 0; i < 100 && a.engine.IsRunning(pid); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if a.engine.IsRunning(pid) {
		return "", fmt.Errorf("nie udało się zatrzymać agentów – spróbuj za chwilę")
	}
	// orkiestrator nie może zacząć nowej tury w trakcie usuwania
	om := a.orchLock(pid)
	om.Lock()
	defer om.Unlock()
	gm := a.gitLock(pid)
	gm.Lock()
	defer gm.Unlock()

	var st State
	s.mu.Lock()
	s.deleted = true
	b := s.st
	s.mu.Unlock()
	st = State{Project: b.Project, Runs: b.Runs}
	ws := a.workspace(st)

	a.storesMu.Lock()
	delete(a.stores, pid)
	a.storesMu.Unlock()

	var warn []string
	// worktree zadań równoległych (gałęzie factory/task-* znikają razem z repo albo zostają w repo zewnętrznym – sprzątamy je)
	wtRoot := filepath.Join(a.wsDir, ".worktrees", wsKey(st))
	if _, err := os.Stat(filepath.Join(ws, ".git")); err == nil {
		_ = removeAllRetry(wtRoot)
		_, _ = gitRun(ws, "worktree", "prune")
		if !deleteCode || filepath.IsAbs(st.Project.Workspace) {
			if out, err := gitRun(ws, "for-each-ref", "--format=%(refname:short)", "refs/heads/factory/"); err == nil {
				for _, br := range strings.Fields(out) {
					_, _ = gitRun(ws, "branch", "-D", br)
				}
			}
		}
	}
	if err := removeAllRetry(wtRoot); err != nil {
		warn = append(warn, "worktree: "+err.Error())
	}
	// sesje Claude CLI – tylko te z uruchomień tego projektu (w katalogu zewnętrznym mogą być Twoje własne sesje)
	ids := map[string]bool{st.Project.OrchSession: true}
	for _, r := range st.Runs {
		ids[r.SessionID] = true
	}
	for id := range ids {
		if id == "" {
			continue
		}
		for p := findClaudeSession(ws, id); p != ""; p = findClaudeSession(ws, id) {
			if err := os.Remove(p); err != nil {
				break
			}
		}
	}
	if err := removeAllRetry(filepath.Join(a.dataDir, "projects", pid)); err != nil {
		warn = append(warn, "dane: "+err.Error())
	}
	external := filepath.IsAbs(st.Project.Workspace)
	if deleteCode && !external && st.Project.Workspace != "" {
		if err := removeAllRetry(ws); err != nil {
			warn = append(warn, "kod: "+err.Error())
		}
	}
	gitLocks.Delete(pid)
	a.orchMu.Delete(pid)
	a.hub.Pub("changed", map[string]any{"projectId": pid, "deleted": true})

	msg := "Projekt usunięty."
	switch {
	case external:
		msg += " Kod zewnętrzny został na miejscu: " + ws
	case !deleteCode:
		msg += " Kod został w " + ws
	}
	if len(warn) > 0 {
		msg += " Nie wszystko udało się usunąć (" + strings.Join(warn, "; ") + ") – zamknij programy używające tych plików i usuń je ręcznie."
	}
	return msg, nil
}

// removeAllRetry – na Windows pliki bywają chwilę zablokowane przez właśnie zamknięty proces.
func removeAllRetry(p string) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = os.RemoveAll(p); err == nil {
			return nil
		}
		// pliki tylko do odczytu (np. obiekty git) blokują RemoveAll na Windows
		_ = filepath.WalkDir(p, func(f string, d fs.DirEntry, _ error) error {
			_ = os.Chmod(f, 0o666)
			return nil
		})
		time.Sleep(300 * time.Millisecond)
	}
	return err
}

// ---- Import istniejącego projektu ----

type importReq struct {
	Name   string `json:"name"`
	Source string `json:"source"` // adres repo git albo ścieżka do folderu
	Mode   string `json:"mode"`   // folder: "inplace" (praca w oryginalnym katalogu) | "copy" (kopia w workspaces/)
	Goal   string `json:"goal"`   // co użytkownik chce zmienić/rozwinąć
}

// skipOnCopy – katalogi odtwarzalne, których nie kopiujemy (agenci odtworzą środowisko według docs/SETUP.md).
var skipOnCopy = map[string]bool{"node_modules": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true,
	".pytest_cache": true, ".mypy_cache": true, ".gradle": true, ".cache": true}

func (a *App) ImportProject(in importReq) (*ProjectStore, error) {
	in.Name, in.Source, in.Goal = strings.TrimSpace(in.Name), strings.TrimSpace(in.Source), strings.TrimSpace(in.Goal)
	src := strings.Trim(in.Source, `"`)
	if in.Name == "" || src == "" {
		return nil, fmt.Errorf("podaj nazwę i źródło (adres repozytorium albo folder)")
	}
	newDir := func() string {
		slug := slugify(in.Name)
		ws := slug
		for i := 2; ; i++ {
			if _, err := os.Stat(filepath.Join(a.wsDir, ws)); os.IsNotExist(err) {
				return ws
			}
			ws = fmt.Sprintf("%s-%d", slug, i)
		}
	}

	var ws, kind string
	switch {
	case remoteURLRe.MatchString(src):
		ws, kind = newDir(), "repozytorium "+src
		out, err := gitRunTimeout(a.wsDir, 15*time.Minute, "clone", "--", src, ws)
		if err != nil {
			_ = removeAllRetry(filepath.Join(a.wsDir, ws))
			return nil, fmt.Errorf("git clone nie powiódł się: %s", trunc(strings.TrimSpace(out), 600))
		}
	default:
		abs, err := filepath.Abs(src)
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("nie ma takiego folderu: %s (albo adres repozytorium jest nieprawidłowy)", abs)
		}
		if within(a.root, abs) {
			return nil, fmt.Errorf("ten folder jest częścią Fabryki – wskaż projekt spoza niej")
		}
		for _, st := range a.allStores() {
			if strings.EqualFold(filepath.Clean(a.workspace(st.Snapshot())), filepath.Clean(abs)) {
				return nil, fmt.Errorf("ten folder jest już projektem %q", st.Snapshot().Project.Name)
			}
		}
		_, hasGit := os.Stat(filepath.Join(abs, ".git"))
		if in.Mode == "copy" {
			ws, kind = newDir(), "kopia folderu "+abs
			dst := filepath.Join(a.wsDir, ws)
			if hasGit == nil { // repo: klon lokalny – historia + zacommitowane pliki; niezacommitowane zmiany dokopiowujemy
				out, err := gitRunTimeout(a.wsDir, 15*time.Minute, "clone", "--no-local", "--", abs, ws)
				if err != nil {
					_ = removeAllRetry(dst)
					return nil, fmt.Errorf("git clone: %s", trunc(strings.TrimSpace(out), 600))
				}
				_, _ = gitRun(dst, "remote", "remove", "origin") // origin wskazywałby na lokalny folder
				if err := copyDirty(abs, dst); err != nil {
					return nil, err
				}
			} else if err := copyTree(abs, dst); err != nil {
				_ = removeAllRetry(dst)
				return nil, fmt.Errorf("kopiowanie: %v", err)
			}
		} else {
			if hasGit != nil {
				if top, err := gitRun(abs, "rev-parse", "--show-toplevel"); err == nil {
					return nil, fmt.Errorf("folder jest częścią większego repozytorium (%s) – wskaż jego katalog główny albo wybierz kopię", strings.TrimSpace(top))
				}
			}
			ws, kind = abs, "folder "+abs+" (edycja w miejscu)"
		}
	}

	dir := ws
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(a.wsDir, ws)
	}
	notes, err := prepareImported(dir)
	if err != nil {
		return nil, err
	}

	id := newID()
	st := &State{Project: Project{
		ID: id, Name: in.Name, Idea: in.Goal, Phase: "interview", Workspace: ws, Source: in.Source,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}}
	s := &ProjectStore{st: st, path: filepath.Join(a.dataDir, "projects", id, "state.json"), app: a}
	a.storesMu.Lock()
	a.stores[id] = s
	a.storesMu.Unlock()
	goal := in.Goal
	if goal == "" {
		goal = "(nie podano – zapytaj)"
	}
	s.Update(func(st *State) {
		st.AddMessage("system", "📥 Zaimportowano "+kind+"."+notes, 0, "")
		if in.Goal != "" {
			st.AddMessage("user", in.Goal, 0, "")
		}
	})

	importKick(a, id, fmt.Sprintf("Zaimportowano istniejący projekt %q (%s) – katalog roboczy zawiera jego kod.\n"+
		"Co użytkownik chce zrobić:\n%s\n\n"+
		"1. SKAN: poznaj projekt – README, struktura katalogów, stack i wersje, punkty wejścia, główne moduły, dane i konfiguracja, "+
		"komendy budowania/uruchomienia/testów. Uruchom istniejące testy (tryb cichy), żeby znać stan wyjściowy. Czytaj oszczędnie (Glob/Grep, fragmenty plików).\n"+
		"2. PAMIĘĆ PROJEKTU – tak jak przy projekcie od zera, bo z niej korzystają wszyscy agenci:\n"+
		"   - CLAUDE.md: krótki indeks według Standardu projektu (cel, stack, komendy, konwencje, linki do docs/). Jeśli już istnieje – "+
		"uzupełnij brakujące sekcje, NIE usuwaj istniejącej treści.\n"+
		"   - docs/ARCHITECTURE.md: struktura, moduły i przepływ danych istniejącego kodu (jeśli plik istnieje – uzupełnij).\n"+
		"   - docs/SETUP.md: rzeczywiste kroki instalacji, uruchomienia i testów, które ustaliłeś.\n"+
		"   - docs/PROGRESS.md: sekcja „Stan w chwili importu” – co działa, wynik testów, znane braki i dług techniczny.\n"+
		"   - docs/DECISIONS.md: najważniejsze decyzje widoczne w kodzie (stack, biblioteki, wzorce).\n"+
		"   NIE zmieniaj kodu aplikacji.\n"+
		"3. Napisz użytkownikowi zwięźle, co to za projekt i w jakim jest stanie (co działa, czego brakuje względem Standardu), "+
		"a potem rozpocznij wywiad o planowanych zmianach (numerowane pytania z proponowanymi odpowiedziami).", in.Name, kind, goal))
	return s, nil
}

// importKick – pierwsza tura orkiestratora po imporcie (podmieniana w testach).
var importKick = func(a *App, pid, prompt string) { go a.OrchestratorTurn(pid, "chat", prompt) }

// skippedImportNote – informacja o dużych plikach pominiętych przy imporcie (zostały nieśledzone).
func skippedImportNote(skipped []skippedPath) []string {
	if len(skipped) == 0 {
		return nil
	}
	var ps []string
	for _, s := range skipped {
		ps = append(ps, s.String())
	}
	return []string{"pominięto duże, nowe pliki (zostały poza gitem – dopisz je do .gitignore albo dodaj ręcznie): " + strings.Join(ps, ", ")}
}

// prepareImported – repo git z czystym stanem wyjściowym, żeby commity Fabryki zawierały tylko pracę agentów.
func prepareImported(dir string) (string, error) {
	var notes []string
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if _, err := os.Stat(filepath.Join(dir, ".gitignore")); os.IsNotExist(err) {
			_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(defaultGitignore), 0o644)
			notes = append(notes, "dodano domyślny .gitignore")
		}
		if out, err := gitRun(dir, "init"); err != nil {
			return "", fmt.Errorf("git init: %s", strings.TrimSpace(out))
		}
		skipped := gitCommitWith(dir, "Import do Fabryki – stan wyjściowy", nil, importCommitLimits)
		notes = append(notes, "utworzono lokalne repozytorium git")
		notes = append(notes, skippedImportNote(skipped)...)
	} else if out, _ := gitRun(dir, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		skipped := gitCommitWith(dir, "Import do Fabryki – niezacommitowane zmiany sprzed importu", nil, importCommitLimits)
		notes = append(notes, "niezacommitowane zmiany zapisano w commicie „Import do Fabryki”")
		notes = append(notes, skippedImportNote(skipped)...)
	}
	if currentBranch(dir) == "HEAD" {
		return "", fmt.Errorf("repozytorium jest w stanie „detached HEAD” – przełącz je na gałąź i spróbuj ponownie")
	}
	// szkielet pamięci projektu jak przy projekcie od zera – tylko brakujące pliki, istniejących nie ruszamy
	var added []string
	for rel, body := range map[string]string{"docs/PROGRESS.md": "# Postęp\n\n", "docs/SETUP.md": setupTemplate, "docs/DECISIONS.md": decisionsTemplate} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if os.WriteFile(p, []byte(body), 0o644) == nil {
				added = append(added, rel)
			}
		}
	}
	if len(added) > 0 {
		sort.Strings(added)
		gitCommit(dir, "Import do Fabryki – szablony dokumentacji")
		notes = append(notes, "dodano szablony "+strings.Join(added, ", "))
	}
	if len(notes) == 0 {
		return "", nil
	}
	return " " + strings.ToUpper(notes[0][:1]) + notes[0][1:] + joinRest(notes[1:]) + ".", nil
}

func joinRest(n []string) string {
	if len(n) == 0 {
		return ""
	}
	return ", " + strings.Join(n, ", ")
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() && rel != "." && skipOnCopy[d.Name()] {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyOne(p, target)
	})
}

// copyDirty – dokopiowuje zmienione i nowe (nieignorowane) pliki z repo źródłowego do klonu.
func copyDirty(src, dst string) error {
	out, err := gitRun(src, "ls-files", "-mo", "--exclude-standard", "-z")
	if err != nil {
		return nil
	}
	for _, rel := range strings.Split(out, "\x00") {
		if rel == "" {
			continue
		}
		if err := copyOne(filepath.Join(src, rel), filepath.Join(dst, rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func copyOne(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
