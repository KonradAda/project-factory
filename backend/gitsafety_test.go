package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tracked(t *testing.T, dir string) map[string]bool {
	t.Helper()
	out, err := gitRun(dir, "ls-files")
	if err != nil {
		t.Fatal(out)
	}
	m := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		m[l] = true
	}
	return m
}

func manyFiles(t *testing.T, dir string, n int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		write(t, filepath.Join(dir, fmt.Sprintf("f%d.py", i)), "x\n")
	}
}

func bigFile(t *testing.T, p string, size int64) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func systemMessages(a *App, pid string) []string {
	var out []string
	for _, m := range a.store(pid).Snapshot().Messages {
		if m.Author == "system" {
			out = append(out, m.Text)
		}
	}
	return out
}

// Scenariusz z audiobook-api: duży nieśledzony folder w katalogu głównym nie trafia do commitu
// „aktualizacja dokumentów”, a zmiany w docs/ i plikach śledzonych – tak.
func TestDocsCommitSkipsLargeUntrackedFolder(t *testing.T) {
	a, pid, ws := newTestProject(t)
	manyFiles(t, filepath.Join(ws, ".nano", "lib"), 600)
	_ = os.MkdirAll(filepath.Join(ws, "docs"), 0o755)
	write(t, filepath.Join(ws, "docs", "SPEC.md"), "# Spec\n")
	write(t, filepath.Join(ws, "CLAUDE.md"), "# Pamięć\n")
	write(t, filepath.Join(ws, "app.txt"), "zmienione\n")
	write(t, filepath.Join(ws, "luzny.py"), "print(1)\n") // nowy plik spoza dokumentów – nie w tym commicie

	if _, err := a.ensureWorktree(pid, 1); err != nil {
		t.Fatal(err)
	}
	tr := tracked(t, ws)
	for _, f := range []string{"docs/SPEC.md", "CLAUDE.md"} {
		if !tr[f] {
			t.Errorf("%s powinien być zacommitowany", f)
		}
	}
	if tr["luzny.py"] {
		t.Error("commit dokumentów nie powinien brać nowych plików spoza dokumentacji")
	}
	for f := range tr {
		if strings.HasPrefix(f, ".nano/") {
			t.Fatalf(".nano/ trafiło do gita: %s", f)
		}
	}
	if st, _ := gitRun(ws, "status", "--porcelain", "--", "app.txt"); strings.TrimSpace(st) != "" {
		t.Errorf("zmiana w pliku śledzonym niezacommitowana: %q", st)
	}
	msgs := systemMessages(a, pid)
	if len(msgs) != 1 || !strings.Contains(msgs[0], ".nano/ (600 plików") || !strings.Contains(msgs[0], ".gitignore") {
		t.Fatalf("brak ostrzeżenia o .nano/: %q", msgs)
	}

	// kolejny commit z tym samym folderem nie powtarza ostrzeżenia
	write(t, filepath.Join(ws, "docs", "SPEC.md"), "# Spec v2\n")
	a.reportSkipped(pid, commitDocsIfDirty(ws))
	if n := len(systemMessages(a, pid)); n != 1 {
		t.Fatalf("ostrzeżenie powtórzone (%d)", n)
	}
}

func TestGitCommitGuard(t *testing.T) {
	_, _, ws := newTestProject(t)
	manyFiles(t, filepath.Join(ws, "venvx"), 501)            // za dużo plików
	bigFile(t, filepath.Join(ws, "data", "a.dat"), 6<<20)    // dwa pliki < 10 MB,
	bigFile(t, filepath.Join(ws, "data", "b.dat"), 15<<20+1) // ale ten > 10 MB – pomijany sam
	bigFile(t, filepath.Join(ws, "assets", "x.bin"), 9<<20)  // folder > 20 MB łącznie
	bigFile(t, filepath.Join(ws, "assets", "y.bin"), 9<<20)
	bigFile(t, filepath.Join(ws, "assets", "z.bin"), 9<<20)
	manyFiles(t, filepath.Join(ws, "src"), 50)                     // zwykły kod – idzie
	manyFiles(t, filepath.Join(ws, "node_modules", "pkg"), 3)      // stałe wykluczenie
	bigFile(t, filepath.Join(ws, "model.safetensors"), 1<<10)      // stałe wykluczenie
	if out, err := gitRun(ws, "rm", "-q", "app.txt"); err != nil { // usunięcie pliku śledzonego
		t.Fatal(out)
	}

	skipped := gitCommit(ws, "test")
	got := map[string]bool{}
	for _, s := range skipped {
		got[s.Path] = true
	}
	for _, p := range []string{"venvx/", "assets/", "data/b.dat"} {
		if !got[p] {
			t.Errorf("%s powinno być pominięte, pominięto: %v", p, skipped)
		}
	}
	if len(skipped) != 3 {
		t.Errorf("pominięto za dużo: %v", skipped)
	}
	tr := tracked(t, ws)
	if !tr["src/f0.py"] || !tr["src/f49.py"] || !tr["data/a.dat"] {
		t.Error("zwykłe nowe pliki powinny być zacommitowane")
	}
	if tr["app.txt"] || tr["node_modules/pkg/f0.py"] || tr["model.safetensors"] || tr["data/b.dat"] {
		t.Errorf("w gicie są pliki, których nie powinno być: %v", tr)
	}
	if ex, _ := os.ReadFile(filepath.Join(ws, ".git", "info", "exclude")); !strings.Contains(string(ex), excludeMarker) {
		t.Error("brak stałych wykluczeń w .git/info/exclude")
	}
}

func TestStandardExcludesInWorktree(t *testing.T) {
	a, pid, _ := newTestProject(t)
	wt, err := a.ensureWorktree(pid, 1)
	if err != nil {
		t.Fatal(err)
	}
	manyFiles(t, filepath.Join(wt, ".venv-tts", "lib"), 2)
	manyFiles(t, filepath.Join(wt, "pkg", "__pycache__"), 2)
	write(t, filepath.Join(wt, "pkg", "mod.py"), "x = 1\n")
	gitCommit(wt, "etap")
	tr := tracked(t, wt)
	if !tr["pkg/mod.py"] || tr[".venv-tts/lib/f0.py"] || tr["pkg/__pycache__/f0.py"] {
		t.Fatalf("wykluczenia nie działają w worktree: %v", tr)
	}
}

func TestPublishSizeProblems(t *testing.T) {
	_, _, ws := newTestProject(t)
	oldLimit := githubFileLimit
	githubFileLimit = 1 << 20
	defer func() { githubFileLimit = oldLimit }()

	if p := publishSizeProblems(ws, "main"); len(p) != 0 {
		t.Fatalf("czyste repo zgłoszone: %v", p)
	}
	write(t, filepath.Join(ws, "duzy.txt"), strings.Repeat("abcdefgh\n", 200_000)) // ~1,7 MB
	gitRun(ws, "add", "duzy.txt")
	gitRun(ws, "commit", "-q", "-m", "duży plik")
	gitRun(ws, "rm", "-q", "duzy.txt")
	gitRun(ws, "commit", "-q", "-m", "usunięty, ale został w historii")
	p := publishSizeProblems(ws, "main")
	if len(p) != 1 || !strings.Contains(p[0], "duzy.txt") {
		t.Fatalf("oczekiwano zgłoszenia duzy.txt: %v", p)
	}
}

func TestIsFactoryDoc(t *testing.T) {
	for f, want := range map[string]bool{
		"CLAUDE.md": true, "docs/SPEC.md": true, "docs/a/b.png": true, ".gitignore": true,
		"src/README.md": false, "main.go": false, ".nano/x.md": false,
	} {
		if isFactoryDoc(f) != want {
			t.Errorf("isFactoryDoc(%q) != %v", f, want)
		}
	}
}
