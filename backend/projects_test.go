package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noKick(t *testing.T) *[]string {
	var got []string
	old := importKick
	importKick = func(_ *App, _ string, prompt string) { got = append(got, prompt) }
	t.Cleanup(func() { importKick = old })
	return &got
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestImportInPlaceDirtyRepoAndDelete(t *testing.T) {
	kicks := noKick(t)
	a := NewApp(t.TempDir())
	if err := a.Load(); err != nil {
		t.Fatal(err)
	}
	ext := t.TempDir()
	gitRun(ext, "init", "-q", "-b", "main")
	write(t, filepath.Join(ext, "main.go"), "package main\n")
	gitCommit(ext, "start")
	write(t, filepath.Join(ext, "wip.txt"), "w toku\n")

	s, err := a.ImportProject(importReq{Name: "Zewn", Source: ext, Mode: "inplace", Goal: "dodaj API"})
	if err != nil {
		t.Fatal(err)
	}
	st := s.Snapshot()
	if a.workspace(st) != ext || st.Project.Source != ext || len(*kicks) != 1 || !strings.Contains((*kicks)[0], "dodaj API") {
		t.Fatalf("projekt: %+v kicks=%d", st.Project, len(*kicks))
	}
	if out, _ := gitRun(ext, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Fatalf("po imporcie repo powinno być czyste: %s", out)
	}
	for _, f := range []string{"docs/PROGRESS.md", "docs/SETUP.md", "docs/DECISIONS.md"} {
		if !exists(filepath.Join(ext, f)) {
			t.Fatalf("brak szablonu %s", f)
		}
	}
	if !strings.Contains((*kicks)[0], "CLAUDE.md") || !strings.Contains((*kicks)[0], "docs/SETUP.md") {
		t.Fatal("pierwsza tura orkiestratora powinna zlecić zbudowanie pamięci projektu")
	}
	if _, err := a.ImportProject(importReq{Name: "Drugi", Source: ext}); err == nil {
		t.Fatal("ten sam folder nie powinien dać się zaimportować dwa razy")
	}
	if !strings.Contains(boardContext(st), "ZAIMPORTOWANY") {
		t.Fatal("brak informacji o imporcie w kontekście orkiestratora")
	}
	gitRun(ext, "branch", "factory/task-1")

	pid := st.Project.ID
	msg, err := a.DeleteProject(pid, true) // kod zewnętrzny i tak zostaje
	if err != nil {
		t.Fatal(err)
	}
	if a.store(pid) != nil || exists(filepath.Join(a.dataDir, "projects", pid)) {
		t.Fatal("stan projektu nie został usunięty")
	}
	if !exists(filepath.Join(ext, "main.go")) || !strings.Contains(msg, "zewnętrzny") {
		t.Fatalf("kod zewnętrzny musi zostać: %s", msg)
	}
	if out, _ := gitRun(ext, "branch", "--list", "factory/*"); strings.TrimSpace(out) != "" {
		t.Fatalf("gałęzie zadań powinny zniknąć: %s", out)
	}
	s.Update(func(st *State) { st.Project.Name = "spóźniony zapis" })
	if exists(filepath.Join(a.dataDir, "projects", pid)) {
		t.Fatal("spóźniony zapis odtworzył stan usuniętego projektu")
	}
}

func TestImportCopyAndDeleteWithCode(t *testing.T) {
	noKick(t)
	a := NewApp(t.TempDir())
	if err := a.Load(); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir() // folder bez gita
	write(t, filepath.Join(src, "app.py"), "print(1)\n")
	os.MkdirAll(filepath.Join(src, "node_modules", "x"), 0o755)
	write(t, filepath.Join(src, "node_modules", "x", "i.js"), "x")

	s, err := a.ImportProject(importReq{Name: "Kopia App", Source: src, Mode: "copy"})
	if err != nil {
		t.Fatal(err)
	}
	ws := a.workspace(s.Snapshot())
	if !strings.HasPrefix(ws, a.wsDir) || !exists(filepath.Join(ws, "app.py")) || exists(filepath.Join(ws, "node_modules")) ||
		!exists(filepath.Join(ws, ".gitignore")) || !exists(filepath.Join(ws, ".git")) {
		t.Fatalf("zła kopia w %s", ws)
	}
	if exists(filepath.Join(src, ".git")) {
		t.Fatal("oryginał nie powinien zostać zmieniony")
	}
	// kopia repo z niezacommitowaną zmianą
	repo := t.TempDir()
	gitRun(repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(repo, "a.txt"), "1\n")
	os.MkdirAll(filepath.Join(repo, "docs"), 0o755)
	write(t, filepath.Join(repo, "docs", "DECISIONS.md"), "moje decyzje\n")
	gitCommit(repo, "a")
	write(t, filepath.Join(repo, "a.txt"), "2\n")
	s2, err := a.ImportProject(importReq{Name: "Kopia App", Source: repo, Mode: "copy"})
	if err != nil {
		t.Fatal(err)
	}
	ws2 := a.workspace(s2.Snapshot())
	if b, _ := os.ReadFile(filepath.Join(ws2, "a.txt")); string(b) != "2\n" || ws2 == ws {
		t.Fatalf("kopia repo: %q w %s", b, ws2)
	}
	if b, _ := os.ReadFile(filepath.Join(ws2, "docs", "DECISIONS.md")); string(b) != "moje decyzje\n" {
		t.Fatalf("istniejący dokument został nadpisany: %q", b)
	}
	if out, _ := gitRun(ws2, "remote"); strings.TrimSpace(out) != "" {
		t.Fatalf("kopia nie powinna mieć origin: %s", out)
	}

	if _, err := a.DeleteProject(s.Snapshot().Project.ID, true); err != nil {
		t.Fatal(err)
	}
	if exists(ws) {
		t.Fatal("kod w workspaces powinien zostać usunięty")
	}
	if _, err := a.DeleteProject(s2.Snapshot().Project.ID, false); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(ws2, "a.txt")) {
		t.Fatal("bez zaznaczenia kod ma zostać")
	}
}

func TestImportRejectsSubfolderOfRepo(t *testing.T) {
	noKick(t)
	a := NewApp(t.TempDir())
	_ = a.Load()
	repo := t.TempDir()
	gitRun(repo, "init", "-q")
	sub := filepath.Join(repo, "sub")
	os.MkdirAll(sub, 0o755)
	if _, err := a.ImportProject(importReq{Name: "x", Source: sub}); err == nil || !strings.Contains(err.Error(), "większego") {
		t.Fatalf("oczekiwany błąd podfolderu repo, jest %v", err)
	}
}
